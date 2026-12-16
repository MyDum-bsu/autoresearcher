"""Minimal-root Bubblewrap (`bwrap`) sandbox and pre-compile Lean static screen (P0-2, SEC-10).

Mirrors the T04 Go verifier (`internal/v6/verifier/verifier.go` and `static.go`):
- Minimal rootfs allowlist: `--tmpfs /`, `--ro-bind /usr /usr`, host-layout-matched
  `/bin`, `/lib`, `/lib64`, `--ro-bind-try /etc/ld.so.{cache,conf}`, deterministic UTC
  `/etc/localtime` symlink into `/usr/share/zoneinfo/UTC`, ONLY the exact resolved Elan
  toolchain subtree and Mathlib `.olean` subtrees RO (NEVER `/home`, `$HOME`, `/etc/*`,
  `/root/*`, `/proc`, `/sys`, `$HOME/.ssh`, `$ELAN_HOME` outside `toolchains/<name>`,
  repo checkout, `.git`, ancestors, relative paths, or symlinked bind roots), `--dev /dev`,
  `--proc /proc`, `--tmpfs /tmp`, `--tmpfs /var/tmp`, explicit stage RO/RW binds,
  `--clearenv` + scrubbed env, validated `LEAN_NUM_THREADS`, explicit timeout +
  process-group kill, and `--json-status-fd` container lifecycle verification.
- Fails closed unconditionally if `bwrap` is absent, fails to start, or exits without
  reporting sandboxed child lifecycle status (NEVER falls back to unsandboxed host run).
- Pre-compile static forbidden-meta scanner covering Lean 4 Unicode/`!`/`?`/`»`
  identifiers, guillemet-unwrapped attributes/constants, `{...}` inside ALL double-quoted
  strings (including multiline and multi-arg macros), and `sorryAx`/`Lean.ofReduceBool`/
  `Lean.trustCompiler`.
"""

from __future__ import annotations

import json
import os
import pathlib
import pwd
import re
import select
import shutil
import signal
import stat
import subprocess
import tempfile
import threading
import time
import unicodedata
from collections.abc import Sequence
from dataclasses import dataclass, field

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
DEFAULT_LEAN_ROOT = REPO_ROOT / "verification/lean"
MAX_TOOL_OUTPUT_BYTES = 2 << 20  # 2 MiB, matching T04 maxToolOutputBytes

VALID_LEAN_THREADS_RE = re.compile(r"^[1-9][0-9]{0,2}\Z")
_CHAR_LIT_RE = re.compile(r"'(?:\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|.)|[^'\\\n])'")
_LEAN_IDENT_CATEGORIES = frozenset({"Lm", "Lo", "Mn", "Mc", "Nd", "Nl", "No", "So"})

WORD_SORRY_RE = re.compile(r"\b(?:sorry|admit)\b")
STATIC_FORBIDDEN_RULES: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("sorry_ax", re.compile(r"\bsorryAx\b")),
    ("of_reduce_bool", re.compile(r"\b(?:Lean\.)?ofReduceBool\b")),
    ("trust_compiler", re.compile(r"\b(?:Lean\.)?trustCompiler\b")),
    ("axiom", re.compile(r"\baxiom\b")),
    ("native_decide", re.compile(r"\bnative_decide\b")),
    ("unsafe", re.compile(r"\bunsafe\b")),
    ("partial", re.compile(r"\b(?:partial|partial_fixpoint)\b")),
    ("implemented_by", re.compile(r"\bimplemented_by\b")),
    ("extern", re.compile(r"\bextern\b")),
    ("include_str", re.compile(r"\binclude_str\b")),
    (
        "meta_exec",
        re.compile(
            r"\b(?:initialize|builtin_initialize|elab|elab_rules|run_cmd|run_elab"
            r"|syntax|macro|macro_rules)\b|#eval\b"
        ),
    ),
    (
        "meta_attr",
        re.compile(
            r"(?:@|attribute\s*)\[[^\]]*\b(?:command_elab|term_elab|tactic"
            r"|builtin_command_elab|builtin_term_elab|builtin_tactic"
            r"|init|builtin_init|macro|builtin_macro)\b[^\]]*\]"
        ),
    ),
)

_INTERP_STRING_PREFIXES: tuple[str, ...] = (
    "s!",
    "m!",
    "f!",
    "v!",
    "println!",
    "panic!",
    "throwError",
    "dbg_trace",
    "logInfo",
    "logWarning",
    "logError",
)
_MULTIARG_INTERP_RE = re.compile(
    r"\b(?:throwErrorAt|logInfoAt|logWarningAt|logErrorAt|dbg_trace)\b[^;:\n]*$"
)


class SandboxError(RuntimeError):
    """Raised when mandatory bwrap isolation cannot be established or verified."""


class SandboxTimeoutError(SandboxError, TimeoutError):
    """Raised when a sandboxed subprocess exceeds its timeout and is killed."""


class StaticForbiddenError(ValueError):
    """Raised when pre-compile static screening rejects forbidden Lean constructs."""

    def __init__(
        self,
        message: str,
        *,
        findings: list[str] | None = None,
        sorry_count: int = 0,
    ) -> None:
        super().__init__(message)
        self.findings: list[str] = list(findings or [])
        self.sorry_count: int = sorry_count


@dataclass(frozen=True)
class SandboxSpec:
    """Mount and environment specification for one minimal-root bwrap invocation."""

    work_dir: str = ""
    tmp_dir: str = ""
    lean_path: str = ""
    sysroot: str = ""
    lean_root: str = ""
    ro_binds: tuple[str, ...] = ()
    rw_binds: tuple[str, ...] = ()
    status_fd: int = 0
    lean_num_threads: str | None = None


@dataclass(frozen=True)
class SandboxResult:
    """Outcome of a single sandboxed command execution."""

    returncode: int
    stdout: str
    stderr: str
    elapsed_ms: float
    timed_out: bool = False
    output_truncated: bool = False
    sandbox_enforced: bool = True


@dataclass(frozen=True)
class SandboxedLeanContext:
    """Resolved standalone Lean toolchain and Mathlib `.olean` subtrees for bwrap."""

    lean_root: pathlib.Path
    lean_bin: str
    toolchain_dir: str
    sysroot: str
    olean_dirs: tuple[str, ...]
    extra_lib_dirs: tuple[str, ...]
    lean_path: str
    ro_binds: tuple[str, ...] = field(default_factory=tuple)


# ---------------------------------------------------------------------------
# Pre-compile Lean lexer & forbidden-meta static scanner (mirrors T04 static.go)
# ---------------------------------------------------------------------------


def _is_ident_prev(ch: str) -> bool:
    """Return True if `ch` can precede a prime `'` or `r\"...\"` inside a Lean 4 identifier."""
    if not ch:
        return False
    return (
        ch.isalnum()
        or ch in ("_", "'", "!", "?", "»")
        or unicodedata.category(ch) in _LEAN_IDENT_CATEGORIES
    )


class _LeanLexer:
    """Modular Lean 4 lexer supporting offset-preserving, guillemet, and brace modes."""

    def __init__(
        self,
        src: str,
        *,
        preserve_offsets: bool = False,
        preserve_all_braces: bool = False,
        unwrap_guillemets: bool = False,
    ) -> None:
        self.src = src
        self.n = len(src)
        self.pos = 0
        self.preserve_offsets = preserve_offsets
        self.preserve_all_braces = preserve_all_braces
        self.unwrap_guillemets = unwrap_guillemets
        self.out: list[str] = []

    def _emit_masked_span(self, start: int, end: int) -> None:
        for idx in range(start, end):
            ch = self.src[idx]
            if ch == "\n":
                self.out.append("\n")
            elif self.preserve_offsets:
                self.out.append(" ")

    def _emit_char_or_space(self, ch: str) -> None:
        if ch == "\n":
            self.out.append("\n")
        elif self.preserve_offsets:
            self.out.append(" ")

    def strip_code(self, stop_at_brace: bool) -> None:
        brace_depth = 1 if stop_at_brace else 0
        while self.pos < self.n:
            if self._try_consume_token():
                continue
            ch = self.src[self.pos]
            self.out.append(ch)
            self.pos += 1
            if stop_at_brace:
                if ch == "{":
                    brace_depth += 1
                elif ch == "}":
                    brace_depth -= 1
                    if brace_depth == 0:
                        return

    def _try_consume_token(self) -> bool:
        src = self.src
        pos = self.pos
        if src.startswith("/-", pos):
            self._skip_block_comment()
            return True
        if src.startswith("--", pos):
            self._skip_line_comment()
            return True
        if src[pos] == "«":
            self._skip_guillemet()
            return True
        if self._try_skip_char_lit():
            return True
        if self._try_skip_raw_string():
            return True
        if src[pos] == '"':
            self._consume_quote()
            return True
        return False

    def _consume_quote(self) -> None:
        if self.preserve_all_braces or self._is_interp_prefix():
            self._strip_interp_string()
            return
        self._skip_string()

    def _skip_block_comment(self) -> None:
        depth = 1
        start = self.pos
        self.pos += 2
        self._emit_masked_span(start, self.pos)
        while self.pos < self.n and depth > 0:
            if self.src.startswith("/-", self.pos):
                depth += 1
                self._emit_masked_span(self.pos, self.pos + 2)
                self.pos += 2
            elif self.src.startswith("-/", self.pos):
                depth -= 1
                self._emit_masked_span(self.pos, self.pos + 2)
                self.pos += 2
            else:
                self._emit_char_or_space(self.src[self.pos])
                self.pos += 1

    def _skip_line_comment(self) -> None:
        start = self.pos
        while self.pos < self.n and self.src[self.pos] != "\n":
            self.pos += 1
        self._emit_masked_span(start, self.pos)

    def _skip_guillemet(self) -> None:
        if self.unwrap_guillemets:
            self.out.append(" ")
            self.pos += 1
            while self.pos < self.n:
                ch = self.src[self.pos]
                if ch == "»":
                    self.out.append(" ")
                    self.pos += 1
                    return
                self.out.append(ch)
                self.pos += 1
            return

        self.out.append("«")
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "»":
                self.out.append("»")
                self.pos += 1
                return
            self._emit_char_or_space(ch)
            self.pos += 1

    def _try_skip_char_lit(self) -> bool:
        if self.src[self.pos] != "'":
            return False
        if self.pos > 0 and _is_ident_prev(self.src[self.pos - 1]):
            return False
        m = _CHAR_LIT_RE.match(self.src, self.pos)
        if not m:
            return False
        if self.preserve_offsets:
            self._emit_masked_span(self.pos, m.end())
        else:
            self.out.extend("''")
        self.pos = m.end()
        return True

    def _match_raw_string_header(self) -> tuple[int, int, bool]:
        if self.src[self.pos] != "r":
            return 0, 0, False
        if self.pos > 0 and _is_ident_prev(self.src[self.pos - 1]):
            return 0, 0, False
        j = self.pos + 1
        while j < self.n and self.src[j] == "#":
            j += 1
        if j >= self.n or self.src[j] != '"':
            return 0, 0, False
        hashes = j - (self.pos + 1)
        header_end = j + 1
        return hashes, header_end, True

    def _try_skip_raw_string(self) -> bool:
        hashes, header_end, ok = self._match_raw_string_header()
        if not ok:
            return False
        if self.preserve_offsets:
            self._emit_masked_span(self.pos, header_end)
        self.pos = header_end
        closing = '"' + ("#" * hashes)
        while self.pos < self.n:
            if self.src.startswith(closing, self.pos):
                if self.preserve_offsets:
                    self._emit_masked_span(self.pos, self.pos + len(closing))
                else:
                    self.out.extend('""')
                self.pos += len(closing)
                return True
            self._emit_char_or_space(self.src[self.pos])
            self.pos += 1
        if not self.preserve_offsets:
            self.out.extend('""')
        return True

    def _consume_escape(self) -> None:
        end = min(self.pos + 2, self.n)
        self._emit_masked_span(self.pos, end)
        self.pos = end

    def _skip_string(self) -> None:
        self.out.append(" " if self.preserve_offsets else '"')
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "\\":
                self._consume_escape()
            elif ch == '"':
                self.out.append(" " if self.preserve_offsets else '"')
                self.pos += 1
                return
            else:
                self._emit_char_or_space(ch)
                self.pos += 1

    def _is_interp_prefix(self) -> bool:
        # Skip whitespace including newlines between macro names (dbg_trace / println! / throwError)
        # and the opening quote, and also recognize multi-arg macros (throwErrorAt stx "...").
        idx = len(self.out) - 1
        while idx >= 0 and self.out[idx] in (" ", "\t", "\n", "\r"):
            idx -= 1
        if idx < 0:
            return False
        start_slice = max(0, idx - 16)
        tail = "".join(self.out[start_slice : idx + 1])
        for pfx in _INTERP_STRING_PREFIXES:
            if not tail.endswith(pfx):
                continue
            start = len(tail) - len(pfx)
            if start == 0:
                if start_slice == 0 or not _is_ident_prev(self.out[start_slice - 1]):
                    return True
            elif not _is_ident_prev(tail[start - 1]):
                return True
        stmt_window = "".join(self.out[max(0, idx - 96) : idx + 1])
        return bool(_MULTIARG_INTERP_RE.search(stmt_window))

    def _strip_interp_string(self) -> None:
        self.out.append(" " if self.preserve_offsets else '"')
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "\\":
                self._consume_escape()
            elif ch == '"':
                self.out.append(" " if self.preserve_offsets else '"')
                self.pos += 1
                return
            elif ch == "{":
                self.out.append("{")
                self.pos += 1
                self.strip_code(stop_at_brace=True)
            else:
                self._emit_char_or_space(ch)
                self.pos += 1


def strip_lean_comments_and_strings(
    text: str,
    *,
    preserve_offsets: bool = False,
    preserve_all_braces: bool = False,
    unwrap_guillemets: bool = False,
) -> str:
    """Strip Lean comments, strings, raw strings, char literals, and guillemets.

    Preserves newlines and executable `{...}` expressions inside interpolated strings.
    When `preserve_all_braces=True`, preserves `{...}` inside ALL double-quoted strings.
    When `unwrap_guillemets=True`, unwraps `«...»` identifiers for forbidden-token scanning.
    When `preserve_offsets=True`, the returned string has exact 1-to-1 length with `text`.
    """
    lexer = _LeanLexer(
        text,
        preserve_offsets=preserve_offsets,
        preserve_all_braces=preserve_all_braces,
        unwrap_guillemets=unwrap_guillemets,
    )
    lexer.strip_code(stop_at_brace=False)
    return "".join(lexer.out)


def scan_static_forbidden(src: str) -> tuple[int, list[str]]:
    """Return `(sorry_count, forbidden_labels)` over union of prefix-aware & all-brace passes.

    Running both passes (each with `unwrap_guillemets=True`) ensures:
    - An unbalanced `"{"` plain string cannot desync quote parity and hide subsequent `#eval`
      (caught by Pass 1), AND
    - Arbitrary multiline or multi-arg interpolated strings (e.g. `dbg_trace\\n "{...}"`,
      `throwErrorAt stx "{...}"`, custom macros) cannot hide `sorry` / `native_decide` / meta
      constructs (caught by Pass 2).
    """
    pass1 = strip_lean_comments_and_strings(
        src,
        preserve_offsets=False,
        preserve_all_braces=False,
        unwrap_guillemets=True,
    )
    pass2 = strip_lean_comments_and_strings(
        src,
        preserve_offsets=False,
        preserve_all_braces=True,
        unwrap_guillemets=True,
    )
    sorry_count = max(
        len(WORD_SORRY_RE.findall(pass1)),
        len(WORD_SORRY_RE.findall(pass2)),
    )
    forbidden: list[str] = []
    for label, pattern in STATIC_FORBIDDEN_RULES:
        if pattern.search(pass1) or pattern.search(pass2):
            forbidden.append(label)
    return sorry_count, forbidden


def assert_static_safe(
    src: str,
    *,
    allow_sorry: bool = True,
    label: str = "candidate",
) -> int:
    """Fail closed with `StaticForbiddenError` if forbidden Lean constructs are present.

    When `allow_sorry=True` (default for APOLLO hole repair / LSP goal inspection),
    `sorry`/`admit` holes are permitted while all meta/axiom/sorryAx/ofReduceBool/
    trustCompiler/eval/include_str/unsafe/partial/extern/implemented_by/native_decide
    constructs are unconditionally rejected. Returns the detected `sorry_count`.
    """
    sorry_count, forbidden = scan_static_forbidden(src)
    reasons = list(forbidden)
    if not allow_sorry and sorry_count > 0:
        reasons.insert(0, f"sorry({sorry_count})")
    if reasons:
        raise StaticForbiddenError(
            f"{label} rejected by pre-compile static screen: {', '.join(reasons)}",
            findings=reasons,
            sorry_count=sorry_count,
        )
    return sorry_count


# ---------------------------------------------------------------------------
# Minimal-root bwrap allowlist, toolchain resolution & execution (mirrors T04)
# ---------------------------------------------------------------------------


def sanitize_lean_num_threads(val: str | None) -> str | None:
    if val is not None and VALID_LEAN_THREADS_RE.match(val):
        return val
    return None


def _user_home_dirs() -> set[str]:
    homes: set[str] = set()
    env_home = os.environ.get("HOME", "")
    if env_home:
        homes.add(os.path.normpath(os.path.abspath(env_home)))
        homes.add(os.path.normpath(os.path.realpath(env_home)))
    try:
        pw_dir = pwd.getpwuid(os.getuid()).pw_dir
        if pw_dir:
            homes.add(os.path.normpath(os.path.abspath(pw_dir)))
            homes.add(os.path.normpath(os.path.realpath(pw_dir)))
    except KeyError:
        pass
    return homes


def _elan_home_dirs() -> set[str]:
    dirs: set[str] = set()
    for home in _user_home_dirs():
        elan = os.path.join(home, ".elan")
        dirs.add(os.path.normpath(elan))
        dirs.add(os.path.normpath(os.path.realpath(elan)))
    elan_env = os.environ.get("ELAN_HOME", "")
    if elan_env:
        dirs.add(os.path.normpath(os.path.abspath(elan_env)))
        dirs.add(os.path.normpath(os.path.realpath(elan_env)))
    return dirs


def _is_same_or_subpath(candidate: str, parent: str) -> bool:
    cand = os.path.normpath(candidate)
    par = os.path.normpath(parent)
    if par == "/":
        return cand.startswith("/")
    return cand == par or cand.startswith(par + "/")


def _is_same_or_ancestor(candidate: str, target: str) -> bool:
    return _is_same_or_subpath(target, candidate)


def _is_inside_allowed_elan_toolchain(candidate: str, elan_dir: str) -> bool:
    tc_root = os.path.normpath(os.path.join(elan_dir, "toolchains"))
    if not candidate.startswith(tc_root + "/"):
        return False
    tail = candidate[len(tc_root) + 1 :]
    first_seg = tail.split("/", 1)[0]
    return bool(first_seg) and first_seg not in (".", "..")


def _protected_project_roots(lean_root: str | pathlib.Path | None) -> set[str]:
    roots: set[str] = {
        os.path.normpath(str(REPO_ROOT)),
        os.path.normpath(str(REPO_ROOT.resolve())),
        os.path.normpath(str(DEFAULT_LEAN_ROOT)),
        os.path.normpath(str(DEFAULT_LEAN_ROOT.resolve())),
    }
    if lean_root is not None and str(lean_root):
        lr_abs = os.path.normpath(os.path.abspath(str(lean_root)))
        lr_real = os.path.normpath(os.path.realpath(lr_abs))
        roots.add(lr_abs)
        roots.add(lr_real)
    return roots


def _is_forbidden_resolved_path(
    cand: str,
    *,
    homes: set[str],
    elan_dirs: set[str],
    protected_roots: set[str],
) -> bool:
    if cand in ("", "/", "/home"):
        return True
    if _is_same_or_subpath(cand, "/proc") or _is_same_or_subpath(cand, "/sys"):
        return True
    if _is_same_or_subpath(cand, "/root"):
        return True
    if _is_same_or_subpath(cand, "/etc") and cand not in ("/etc/ld.so.cache", "/etc/ld.so.conf"):
        return True
    if ".git" in pathlib.Path(cand).parts:
        return True
    for home in homes:
        if _is_same_or_ancestor(cand, home):
            return True
        for sens in (".ssh", ".gnupg", ".aws", ".config"):
            if _is_same_or_subpath(cand, os.path.join(home, sens)):
                return True
    for elan_dir in elan_dirs:
        if _is_same_or_subpath(cand, elan_dir) and not _is_inside_allowed_elan_toolchain(
            cand, elan_dir
        ):
            return True
    for prot in protected_roots:
        if _is_same_or_ancestor(cand, prot):
            return True
    return False


def is_forbidden_host_bind(
    path: str | pathlib.Path,
    *,
    lean_root: str | pathlib.Path | None = None,
) -> bool:
    """Return True if binding `path` would expose broad/sensitive host dirs, symlinks, or repo root."""
    raw = str(path)
    if not raw or "\x00" in raw:
        return True
    abs_p = os.path.normpath(os.path.abspath(raw))
    real_p = os.path.normpath(os.path.realpath(abs_p))
    homes = _user_home_dirs()
    elan_dirs = _elan_home_dirs()
    protected_roots = _protected_project_roots(lean_root)
    return _is_forbidden_resolved_path(
        abs_p, homes=homes, elan_dirs=elan_dirs, protected_roots=protected_roots
    ) or _is_forbidden_resolved_path(
        real_p, homes=homes, elan_dirs=elan_dirs, protected_roots=protected_roots
    )


def _validate_bind_path(
    raw: str,
    *,
    label: str,
    lean_root: str | pathlib.Path | None = None,
) -> str:
    """Require an absolute, symlink-free, non-forbidden host path for bwrap binds."""
    if not raw or "\x00" in raw:
        raise SandboxError(f"empty or invalid {label} bind path")
    if not os.path.isabs(raw):
        raise SandboxError(f"refusing relative {label} bind path: {raw!r}")
    norm_p = os.path.normpath(raw)
    if os.path.islink(norm_p) or os.path.normpath(os.path.realpath(norm_p)) != norm_p:
        raise SandboxError(f"refusing symlinked {label} bind path: {raw!r}")
    if is_forbidden_host_bind(norm_p, lean_root=lean_root):
        raise SandboxError(f"refusing forbidden host {label} bind: {norm_p}")
    return norm_p


def _dedup_clean_paths(items: Sequence[str | pathlib.Path]) -> list[str]:
    seen: set[str] = set()
    out: list[str] = []
    for item in items:
        s = str(item)
        if not s:
            continue
        cleaned = os.path.normpath(s)
        if cleaned not in seen:
            seen.add(cleaned)
            out.append(cleaned)
    return out


def resolve_bwrap_bin(override: str | pathlib.Path | None = None) -> str:
    """Locate executable `bwrap` binary or fail closed with `SandboxError`."""
    if override is not None and str(override):
        p = str(override)
        try:
            st = os.stat(p)
        except OSError as exc:
            raise SandboxError(f"bwrap sandbox binary unavailable at {p}: {exc}") from exc
        if stat.S_ISDIR(st.st_mode) or (st.st_mode & 0o111) == 0:
            raise SandboxError(f"bwrap sandbox binary not executable: {p}")
        return p

    default_bwrap = "/usr/bin/bwrap"
    try:
        st = os.stat(default_bwrap)
        if not stat.S_ISDIR(st.st_mode) and (st.st_mode & 0o111) != 0:
            return default_bwrap
    except OSError:
        pass

    found = shutil.which("bwrap")
    if found:
        return found
    raise SandboxError("mandatory Linux kernel sandbox bwrap not found in PATH")


def resolve_toolchain_dir_for_bin(lean_bin: str | pathlib.Path) -> tuple[str, str]:
    """Resolve `lean_bin` through symlinks and return `(real_lean_bin, toolchain_dir)`."""
    real_lean = os.path.abspath(os.path.realpath(str(lean_bin)))
    bin_dir = os.path.dirname(real_lean)
    tc_dir = os.path.normpath(os.path.dirname(bin_dir))
    if tc_dir in ("/usr", "/"):
        return real_lean, ""
    if is_forbidden_host_bind(tc_dir):
        raise SandboxError(f"refusing to bind broad host directory {tc_dir!r} for lean toolchain")
    if not os.path.isdir(os.path.join(tc_dir, "lib", "lean")):
        raise SandboxError(
            f"resolved lean binary {real_lean!r} is not inside a standalone toolchain subtree "
            f"(missing {tc_dir}/lib/lean)"
        )
    return real_lean, tc_dir


def resolve_lean_toolchain(lean_root: pathlib.Path) -> tuple[str, str]:
    """Resolve `(real_lean_bin, toolchain_dir)` matching `lean-toolchain` strictly."""
    elan_home_str = os.environ.get("ELAN_HOME", "")
    if not elan_home_str:
        homes = sorted(_user_home_dirs())
        if homes:
            elan_home_str = os.path.join(homes[0], ".elan")
    elan_home = pathlib.Path(elan_home_str) if elan_home_str else None

    tc_file = lean_root / "lean-toolchain"
    if elan_home is not None and tc_file.is_file():
        tc = tc_file.read_text(encoding="utf-8").strip()
        dir_name = tc.replace("/", "--").replace(":", "---")
        cand = elan_home / "toolchains" / dir_name / "bin" / "lean"
        if cand.is_file():
            return resolve_toolchain_dir_for_bin(cand)

    if elan_home is not None:
        shim = elan_home / "bin" / "lean"
        if shim.is_file():
            return resolve_toolchain_dir_for_bin(shim)

    found = shutil.which("lean")
    if found:
        return resolve_toolchain_dir_for_bin(found)
    raise FileNotFoundError("lean executable not found")


def collect_mathlib_olean_dirs(lean_root: pathlib.Path) -> list[str]:
    """Collect exact resolved `.olean` library subtrees under `lean_root/.lake`."""
    dirs: list[str] = []
    local_build = lean_root / ".lake" / "build" / "lib" / "lean"
    if local_build.exists():
        resolved = os.path.realpath(str(local_build))
        if os.path.isdir(resolved) and not is_forbidden_host_bind(resolved, lean_root=lean_root):
            dirs.append(resolved)

    pkgs_link = lean_root / ".lake" / "packages"
    if pkgs_link.exists():
        pkgs_dir = os.path.realpath(str(pkgs_link))
        if os.path.isdir(pkgs_dir):
            for name in sorted(os.listdir(pkgs_dir)):
                pkg_path = os.path.join(pkgs_dir, name)
                if not os.path.isdir(pkg_path):
                    continue
                lib = os.path.join(pkg_path, ".lake", "build", "lib", "lean")
                if os.path.exists(lib):
                    resolved = os.path.realpath(lib)
                    if os.path.isdir(resolved) and not is_forbidden_host_bind(
                        resolved, lean_root=lean_root
                    ):
                        dirs.append(resolved)
    return _dedup_clean_paths(dirs)


def append_host_root_layout_args(args: list[str]) -> list[str]:
    """Append `/usr` RO bind, host-matched `/bin`/`/lib`/`/lib64`, ld.so cache, and UTC zone."""
    args.extend(["--ro-bind", "/usr", "/usr"])
    for p in ("/bin", "/lib", "/lib64"):
        try:
            st = os.lstat(p)
        except OSError:
            continue
        if stat.S_ISLNK(st.st_mode):
            try:
                target = os.readlink(p)
            except OSError:
                target = ""
            if target:
                args.extend(["--symlink", target, p])
        elif stat.S_ISDIR(st.st_mode):
            args.extend(["--ro-bind", p, p])
    args.extend(
        [
            "--ro-bind-try",
            "/etc/ld.so.cache",
            "/etc/ld.so.cache",
            "--ro-bind-try",
            "/etc/ld.so.conf",
            "/etc/ld.so.conf",
        ]
    )
    if os.path.exists("/usr/share/zoneinfo/UTC"):
        args.extend(["--symlink", "/usr/share/zoneinfo/UTC", "/etc/localtime"])
    return args


def _append_validated_binds(args: list[str], spec: SandboxSpec) -> None:
    lean_root_hint = spec.lean_root or None
    for raw in _dedup_clean_paths(spec.ro_binds):
        clean = _validate_bind_path(raw, label="RO", lean_root=lean_root_hint)
        args.extend(["--ro-bind", clean, clean])
    for raw in _dedup_clean_paths(spec.rw_binds):
        clean = _validate_bind_path(raw, label="RW", lean_root=lean_root_hint)
        args.extend(["--bind", clean, clean])


def _append_scrubbed_env_args(args: list[str], spec: SandboxSpec, bin_path: str) -> None:
    args.append("--clearenv")
    path_val = "/usr/bin:/bin"
    bin_dir = os.path.dirname(bin_path)
    if bin_dir and bin_dir not in (".", "/usr/bin", "/bin"):
        path_val = f"{bin_dir}:{path_val}"
    args.extend(
        [
            "--setenv",
            "PATH",
            path_val,
            "--setenv",
            "LANG",
            "C.UTF-8",
            "--setenv",
            "LC_ALL",
            "C.UTF-8",
            "--setenv",
            "TZ",
            "UTC",
            "--setenv",
            "LAKE_NO_CACHE",
            "true",
        ]
    )
    if spec.tmp_dir:
        args.extend(["--setenv", "HOME", spec.tmp_dir, "--setenv", "TMPDIR", spec.tmp_dir])
    if spec.lean_path:
        args.extend(["--setenv", "LEAN_PATH", spec.lean_path])
    if spec.sysroot:
        args.extend(["--setenv", "LEAN_SYSROOT", spec.sysroot])

    raw_threads = (
        spec.lean_num_threads
        if spec.lean_num_threads is not None
        else os.environ.get("LEAN_NUM_THREADS")
    )
    clean_threads = sanitize_lean_num_threads(raw_threads)
    if clean_threads is not None:
        args.extend(["--setenv", "LEAN_NUM_THREADS", clean_threads])


def build_bwrap_args(
    spec: SandboxSpec,
    bin_path: str,
    tool_args: Sequence[str] = (),
) -> list[str]:
    """Construct the minimal-root bubblewrap argv mirroring T04 `buildBwrapArgs`."""
    lean_root_hint = spec.lean_root or None
    if spec.work_dir:
        _validate_bind_path(spec.work_dir, label="work_dir", lean_root=lean_root_hint)
    if spec.tmp_dir:
        _validate_bind_path(spec.tmp_dir, label="tmp_dir", lean_root=lean_root_hint)

    args: list[str] = [
        "--unshare-net",
        "--unshare-ipc",
        "--unshare-uts",
        "--unshare-pid",
        "--die-with-parent",
        "--new-session",
        "--tmpfs",
        "/",
    ]
    append_host_root_layout_args(args)
    args.extend(
        [
            "--dev",
            "/dev",
            "--proc",
            "/proc",
            "--tmpfs",
            "/tmp",
            "--tmpfs",
            "/var/tmp",
        ]
    )
    if spec.status_fd > 0:
        args.extend(["--json-status-fd", str(spec.status_fd)])

    _append_validated_binds(args, spec)
    _append_scrubbed_env_args(args, spec, bin_path)

    if spec.work_dir:
        args.extend(["--chdir", spec.work_dir])

    args.append("--")
    args.append(bin_path)
    args.extend(tool_args)
    return args


def parse_bwrap_status_fd(raw: bytes) -> tuple[bool, bool]:
    """Parse concatenated JSON status objects from `bwrap --json-status-fd`."""
    text = raw.decode("utf-8", errors="replace")
    decoder = json.JSONDecoder()
    idx = 0
    n = len(text)
    has_child_pid = False
    has_exit_code = False
    while idx < n:
        while idx < n and text[idx].isspace():
            idx += 1
        if idx >= n:
            break
        try:
            doc, next_idx = decoder.raw_decode(text, idx)
        except json.JSONDecodeError:
            break
        idx = next_idx
        if isinstance(doc, dict):
            child_pid = doc.get("child-pid")
            if isinstance(child_pid, int) and child_pid > 0:
                has_child_pid = True
            if "exit-code" in doc and doc["exit-code"] is not None:
                has_exit_code = True
    return has_child_pid, has_exit_code


def _kill_process_group(pid: int) -> None:
    try:
        os.killpg(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    except OSError:
        try:
            os.kill(pid, signal.SIGKILL)
        except OSError:
            pass


def terminate_process_group(proc: subprocess.Popen[bytes], *, timeout: float = 3.0) -> None:
    """Gracefully terminate a sandboxed process group, escalating to SIGKILL on timeout."""
    if proc.poll() is not None:
        return
    try:
        os.killpg(proc.pid, signal.SIGTERM)
    except ProcessLookupError:
        return
    except OSError:
        try:
            proc.terminate()
        except OSError:
            pass
    try:
        proc.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        _kill_process_group(proc.pid)
        try:
            proc.wait(timeout=3.0)
        except subprocess.TimeoutExpired:
            pass


def _read_bounded_stream(
    stream: object,
    limit: int,
    buf: bytearray,
    overflow_flag: threading.Event,
    on_overflow: object,
) -> None:
    if stream is None or not hasattr(stream, "read"):
        return
    try:
        while True:
            chunk = stream.read(16384)
            if not chunk:
                break
            if overflow_flag.is_set():
                continue
            rem = limit - len(buf)
            if len(chunk) > rem:
                if rem > 0:
                    buf.extend(chunk[:rem])
                if not overflow_flag.is_set():
                    overflow_flag.set()
                    if callable(on_overflow):
                        on_overflow()
            else:
                buf.extend(chunk)
    except OSError:
        pass


def _spawn_bwrap_process(
    spec: SandboxSpec,
    bin_path: str,
    tool_args: Sequence[str],
    *,
    bwrap_override: str | pathlib.Path | None,
    stdin_mode: int,
) -> tuple[subprocess.Popen[bytes], int]:
    """Create status pipe, build validated bwrap args, and launch child in a new session."""
    bwrap_bin = resolve_bwrap_bin(bwrap_override)
    status_r, status_w = os.pipe()
    parent_env = {"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}

    run_spec = SandboxSpec(
        work_dir=spec.work_dir,
        tmp_dir=spec.tmp_dir,
        lean_path=spec.lean_path,
        sysroot=spec.sysroot,
        lean_root=spec.lean_root,
        ro_binds=spec.ro_binds,
        rw_binds=spec.rw_binds,
        status_fd=status_w,
        lean_num_threads=spec.lean_num_threads,
    )
    try:
        bwrap_args = build_bwrap_args(run_spec, bin_path, tool_args)
    except Exception:
        os.close(status_r)
        os.close(status_w)
        raise

    try:
        proc = subprocess.Popen(
            [bwrap_bin, *bwrap_args],
            stdin=stdin_mode,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            env=parent_env,
            start_new_session=True,
            pass_fds=(status_w,),
        )
    except OSError as exc:
        os.close(status_r)
        os.close(status_w)
        raise SandboxError(f"start {bwrap_bin}: {exc}") from exc

    os.close(status_w)
    return proc, status_r


def _read_status_fd_all(status_r: int, status_buf: bytearray) -> None:
    try:
        with os.fdopen(status_r, "rb", closefd=True) as fh:
            while len(status_buf) < MAX_TOOL_OUTPUT_BYTES:
                chunk = fh.read(4096)
                if not chunk:
                    break
                status_buf.extend(chunk)
    except OSError:
        pass


def _finalize_sandbox_result(
    proc: subprocess.Popen[bytes],
    *,
    bin_path: str,
    timeout: float,
    timed_out: bool,
    overflowed: bool,
    stdout_str: str,
    stderr_str: str,
    status_bytes: bytes,
    elapsed_ms: float,
) -> SandboxResult:
    if timed_out:
        raise SandboxTimeoutError(
            f"sandboxed command timed out after {timeout}s: {os.path.basename(bin_path)}"
        )
    has_child_pid, has_exit_code = parse_bwrap_status_fd(status_bytes)
    if overflowed and has_child_pid:
        rc = proc.returncode if proc.returncode is not None else -9
        return SandboxResult(
            returncode=rc,
            stdout=stdout_str,
            stderr=stderr_str,
            elapsed_ms=elapsed_ms,
            timed_out=False,
            output_truncated=True,
            sandbox_enforced=True,
        )
    if not has_child_pid or not has_exit_code:
        detail = stderr_str.strip() or stdout_str.strip() or f"exit={proc.returncode}"
        raise SandboxError(f"bwrap failed before sandboxed process exit: {detail}")
    return SandboxResult(
        returncode=proc.returncode if proc.returncode is not None else 1,
        stdout=stdout_str,
        stderr=stderr_str,
        elapsed_ms=elapsed_ms,
        timed_out=False,
        output_truncated=False,
        sandbox_enforced=True,
    )


def run_sandboxed_tool(
    spec: SandboxSpec,
    bin_path: str,
    tool_args: Sequence[str] = (),
    *,
    timeout: float = 120.0,
    bwrap_override: str | pathlib.Path | None = None,
    max_output_bytes: int = MAX_TOOL_OUTPUT_BYTES,
) -> SandboxResult:
    """Execute `bin_path` inside minimal-root `bwrap` with timeout & process-group kill.

    Fails closed with `SandboxError` if `bwrap` is absent, cannot start, or fails before
    reporting container child lifecycle on `--json-status-fd`.
    """
    t0 = time.perf_counter()
    proc, status_r = _spawn_bwrap_process(
        spec,
        bin_path,
        tool_args,
        bwrap_override=bwrap_override,
        stdin_mode=subprocess.DEVNULL,
    )
    stdout_buf = bytearray()
    stderr_buf = bytearray()
    status_buf = bytearray()
    overflow_ev = threading.Event()
    on_overflow = lambda: _kill_process_group(proc.pid)

    t_out = threading.Thread(
        target=_read_bounded_stream,
        args=(proc.stdout, max_output_bytes, stdout_buf, overflow_ev, on_overflow),
        daemon=True,
    )
    t_err = threading.Thread(
        target=_read_bounded_stream,
        args=(proc.stderr, max_output_bytes, stderr_buf, overflow_ev, on_overflow),
        daemon=True,
    )
    t_st = threading.Thread(target=_read_status_fd_all, args=(status_r, status_buf), daemon=True)
    t_out.start()
    t_err.start()
    t_st.start()

    timed_out = False
    try:
        proc.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        timed_out = True
        _kill_process_group(proc.pid)
        try:
            proc.wait(timeout=5.0)
        except subprocess.TimeoutExpired:
            pass

    for th in (t_out, t_err, t_st):
        th.join(timeout=2.0)
    for stream in (proc.stdout, proc.stderr):
        if stream is not None:
            stream.close()

    return _finalize_sandbox_result(
        proc,
        bin_path=bin_path,
        timeout=timeout,
        timed_out=timed_out,
        overflowed=overflow_ev.is_set(),
        stdout_str=stdout_buf.decode("utf-8", errors="replace"),
        stderr_str=stderr_buf.decode("utf-8", errors="replace"),
        status_bytes=bytes(status_buf),
        elapsed_ms=round((time.perf_counter() - t0) * 1000.0, 2),
    )


def _await_bwrap_child_pid(status_r: int, startup_timeout: float) -> bool:
    deadline = time.monotonic() + startup_timeout
    status_raw = bytearray()
    while True:
        rem = deadline - time.monotonic()
        if rem <= 0:
            return False
        ready, _, _ = select.select([status_r], [], [], rem)
        if not ready:
            return False
        chunk = os.read(status_r, 4096)
        if not chunk:
            return False
        status_raw.extend(chunk)
        has_child_pid, _ = parse_bwrap_status_fd(bytes(status_raw))
        if has_child_pid:
            return True


def start_sandboxed_popen(
    spec: SandboxSpec,
    bin_path: str,
    tool_args: Sequence[str] = (),
    *,
    bwrap_override: str | pathlib.Path | None = None,
    startup_timeout: float = 15.0,
) -> tuple[subprocess.Popen[bytes], int]:
    """Start a long-lived sandboxed process (e.g. `lean --server`) and verify `child-pid`.

    Returns `(proc, status_read_fd)`. Fails closed with `SandboxError` if `bwrap` is
    absent or fails before spawning the sandboxed child.
    """
    proc, status_r = _spawn_bwrap_process(
        spec,
        bin_path,
        tool_args,
        bwrap_override=bwrap_override,
        stdin_mode=subprocess.PIPE,
    )
    if _await_bwrap_child_pid(status_r, startup_timeout):
        return proc, status_r

    _kill_process_group(proc.pid)
    err_out = ""
    if proc.stderr is not None:
        try:
            err_out = proc.stderr.read().decode("utf-8", errors="replace").strip()
        except OSError:
            err_out = ""
    try:
        proc.wait(timeout=3.0)
    except subprocess.TimeoutExpired:
        pass
    os.close(status_r)
    raise SandboxError(
        f"bwrap failed before starting sandboxed server: {err_out or 'no child-pid reported'}"
    )


def resolve_sandboxed_lean_context(
    lean_root: pathlib.Path,
    *,
    extra_lib_dirs: Sequence[pathlib.Path] | None = None,
    bwrap_override: str | pathlib.Path | None = None,
) -> SandboxedLeanContext:
    """Resolve Lean toolchain + Mathlib `.olean` subtrees and probe `--print-prefix` in bwrap."""
    root = lean_root.resolve()
    lean_bin, toolchain_dir = resolve_lean_toolchain(root)
    olean_dirs = collect_mathlib_olean_dirs(root)

    extra_clean: list[str] = []
    if extra_lib_dirs:
        for d in extra_lib_dirs:
            raw_d = str(d)
            if not os.path.isabs(raw_d):
                raise SandboxError(f"refusing relative extra_lib_dir bind: {raw_d!r}")
            norm_d = os.path.normpath(raw_d)
            if os.path.islink(norm_d) or os.path.normpath(os.path.realpath(norm_d)) != norm_d:
                raise SandboxError(f"refusing symlinked extra_lib_dir bind: {raw_d!r}")
            if is_forbidden_host_bind(norm_d, lean_root=root):
                raise SandboxError(f"refusing forbidden extra_lib_dir bind: {norm_d}")
            extra_clean.append(norm_d)
    extra_clean = _dedup_clean_paths(extra_clean)

    prefix_ro = (toolchain_dir,) if toolchain_dir else ()
    with tempfile.TemporaryDirectory(prefix="ar-v6-lean-prefix-") as tmp:
        res = run_sandboxed_tool(
            SandboxSpec(
                work_dir=tmp,
                tmp_dir=tmp,
                lean_root=str(root),
                ro_binds=prefix_ro,
                rw_binds=(tmp,),
            ),
            lean_bin,
            ["--print-prefix"],
            timeout=30.0,
            bwrap_override=bwrap_override,
        )
    if res.returncode != 0 or res.output_truncated:
        detail = "output_truncated" if res.output_truncated else (res.stderr or res.stdout).strip()
        raise SandboxError(f"sandboxed lean --print-prefix failed (exit={res.returncode}): {detail}")

    sysroot = res.stdout.strip()
    parts = [*extra_clean, *olean_dirs, os.path.join(sysroot, "lib", "lean")]
    lean_path = os.pathsep.join(parts)
    ro_binds = tuple(_dedup_clean_paths([*(prefix_ro), *olean_dirs, *extra_clean]))
    return SandboxedLeanContext(
        lean_root=root,
        lean_bin=lean_bin,
        toolchain_dir=toolchain_dir,
        sysroot=sysroot,
        olean_dirs=tuple(olean_dirs),
        extra_lib_dirs=tuple(extra_clean),
        lean_path=lean_path,
        ro_binds=ro_binds,
    )


def build_scrubbed_lean_env(
    ctx: SandboxedLeanContext,
    *,
    tmp_dir: str | pathlib.Path | None = None,
) -> dict[str, str]:
    """Return a minimal scrubbed env dict (NEVER calls `os.environ.copy()`)."""
    path_val = "/usr/bin:/bin"
    bin_dir = os.path.dirname(ctx.lean_bin)
    if bin_dir and bin_dir not in (".", "/usr/bin", "/bin"):
        path_val = f"{bin_dir}:{path_val}"
    env: dict[str, str] = {
        "PATH": path_val,
        "LANG": "C.UTF-8",
        "LC_ALL": "C.UTF-8",
        "TZ": "UTC",
        "LAKE_NO_CACHE": "true",
        "LEAN_PATH": ctx.lean_path,
    }
    if ctx.sysroot:
        env["LEAN_SYSROOT"] = ctx.sysroot
    if tmp_dir is not None and str(tmp_dir):
        env["HOME"] = str(tmp_dir)
        env["TMPDIR"] = str(tmp_dir)
    threads = sanitize_lean_num_threads(os.environ.get("LEAN_NUM_THREADS"))
    if threads is not None:
        env["LEAN_NUM_THREADS"] = threads
    return env
