#!/usr/bin/env python3
"""
Lean 4 verifier for BridgeFormalV2 (10 F1/F2 declarations).

Modes:
  --mode=static   Strip Lean comments (-- and nested /- ... -/) AND non-interpolated
                  string literals (while preserving executable `{...}` expressions
                  inside interpolated strings `s!"..."`, `m!"..."`, etc.) across all
                  modules, then verify: 5/5 modules present, 0 sorry/admit/axiom/
                  native_decide/unsafe/partial/partial_fixpoint, and 10/10 expected
                  targets declared & listed in `#print axioms` inside Inventory.lean.
  --mode=compile  Fresh offline `lean --root=... -o` compilation of all 5 modules
                  against hydrated .lake/packages .oleans with scrubbed env & timeouts
                  + strict duplicate-rejecting `#print axioms` audit.
  --self-test     Run negative unit self-tests proving commented-out declarations,
                  string-hidden declarations, interpolated `sorry`/`native_decide`,
                  `unsafe`/`partial`, and duplicate `#print axioms` overwrites are
                  all rejected.
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[2]
LEAN_ROOT = ROOT / "verification/lean"
ALLOWED_AXIOMS = {"propext", "Classical.choice", "Quot.sound"}

LEAN_PREFIX_TIMEOUT_SEC = 30
LEAN_COMPILE_TIMEOUT_SEC = 300
_VALID_THREADS_RE = re.compile(r"^[1-9][0-9]{0,2}$")

MODULES = [
    "BridgeFormalV2/Model.lean",
    "BridgeFormalV2/Goals.lean",
    "BridgeFormalV2/Proofs/Dynamics.lean",
    "BridgeFormalV2/Proofs/Policies.lean",
    "BridgeFormalV2/Proofs/Inventory.lean",
]

STATIC_FORBIDDEN_TOKENS = (
    "sorry",
    "admit",
    "axiom",
    "native_decide",
    "unsafe",
    "partial",
    "partial_fixpoint",
)

_CHAR_LIT_RE = re.compile(r"'(?:\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|.)|[^'\\\n])'")
_INTERP_STRING_PREFIXES = (
    "s!",
    "m!",
    "f!",
    "v!",
    "println!",
    "panic!",
    "throwError",
    "dbg_trace",
)


def _is_ident_prev(ch: str) -> bool:
    return ("a" <= ch <= "z") or ("A" <= ch <= "Z") or ("0" <= ch <= "9") or ch in ("_", "'")


class _LeanLexer:
    """Modular Lean 4 lexer preserving `{...}` expressions inside interpolated strings."""

    def __init__(self, src: str) -> None:
        self.src = src
        self.n = len(src)
        self.pos = 0
        self.out: list[str] = []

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
        if self._is_interp_prefix():
            self._strip_interp_string()
            return
        self._skip_string()

    def _skip_block_comment(self) -> None:
        depth = 1
        self.pos += 2
        while self.pos < self.n and depth > 0:
            if self.src.startswith("/-", self.pos):
                depth += 1
                self.pos += 2
            elif self.src.startswith("-/", self.pos):
                depth -= 1
                self.pos += 2
            else:
                if self.src[self.pos] == "\n":
                    self.out.append("\n")
                self.pos += 1

    def _skip_line_comment(self) -> None:
        while self.pos < self.n and self.src[self.pos] != "\n":
            self.pos += 1

    def _skip_guillemet(self) -> None:
        self.out.append("«")
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "»":
                self.out.append("»")
                self.pos += 1
                return
            if ch == "\n":
                self.out.append("\n")
            self.pos += 1

    def _try_skip_char_lit(self) -> bool:
        if self.src[self.pos] != "'":
            return False
        if self.pos > 0 and (_is_ident_prev(self.src[self.pos - 1]) or self.src[self.pos - 1] == "»"):
            return False
        m = _CHAR_LIT_RE.match(self.src, self.pos)
        if not m:
            return False
        self.out.extend("''")
        self.pos = m.end()
        return True

    def _try_skip_raw_string(self) -> bool:
        if self.src[self.pos] != "r":
            return False
        if self.pos > 0 and _is_ident_prev(self.src[self.pos - 1]):
            return False
        j = self.pos + 1
        while j < self.n and self.src[j] == "#":
            j += 1
        if j >= self.n or self.src[j] != '"':
            return False
        hashes = j - (self.pos + 1)
        self.pos = j + 1
        closing = '"' + ("#" * hashes)
        while self.pos < self.n:
            if self.src.startswith(closing, self.pos):
                self.out.extend('""')
                self.pos += len(closing)
                return True
            if self.src[self.pos] == "\n":
                self.out.append("\n")
            self.pos += 1
        self.out.extend('""')
        return True

    def _consume_escape(self) -> None:
        if self.pos + 1 < self.n and self.src[self.pos + 1] == "\n":
            self.out.append("\n")
        self.pos = min(self.pos + 2, self.n)

    def _skip_string(self) -> None:
        self.out.append('"')
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "\\":
                self._consume_escape()
            elif ch == '"':
                self.out.append('"')
                self.pos += 1
                return
            else:
                if ch == "\n":
                    self.out.append("\n")
                self.pos += 1

    def _is_interp_prefix(self) -> bool:
        idx = len(self.out) - 1
        while idx >= 0 and self.out[idx] in (" ", "\t"):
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
        return False

    def _strip_interp_string(self) -> None:
        self.out.append('"')
        self.pos += 1
        while self.pos < self.n:
            ch = self.src[self.pos]
            if ch == "\\":
                self._consume_escape()
            elif ch == '"':
                self.out.append('"')
                self.pos += 1
                return
            elif ch == "{":
                self.out.append("{")
                self.pos += 1
                self.strip_code(stop_at_brace=True)
            else:
                if ch == "\n":
                    self.out.append("\n")
                self.pos += 1


def strip_lean_comments_and_strings(text: str) -> str:
    """Strip Lean comments, non-interpolated strings, raw strings, char literals, and guillemets.

    Preserves newlines and executable `{...}` expressions inside interpolated strings
    (`s!"..."`, `m!"..."`, `f!"..."`, etc.).
    """
    lexer = _LeanLexer(text)
    lexer.strip_code(stop_at_brace=False)
    return "".join(lexer.out)


def _scrubbed_lean_env(lean_path: str | None = None) -> dict[str, str]:
    """Construct a minimal scrubbed environment for Lean subprocesses (no `os.environ.copy()`)."""
    home = os.environ.get("HOME") or str(pathlib.Path.home())
    elan_home = os.environ.get("ELAN_HOME") or os.path.join(home, ".elan")
    path_parts = [os.path.join(elan_home, "bin"), "/usr/local/bin", "/usr/bin", "/bin"]
    env: dict[str, str] = {
        "PATH": os.pathsep.join(path_parts),
        "HOME": home,
        "ELAN_HOME": elan_home,
        "LANG": "C.UTF-8",
        "LC_ALL": "C.UTF-8",
        "LAKE_NO_CACHE": "true",
        "TMPDIR": tempfile.gettempdir(),
    }
    tc_file = LEAN_ROOT / "lean-toolchain"
    if tc_file.is_file():
        env["ELAN_TOOLCHAIN"] = tc_file.read_text(encoding="utf-8").strip()
    threads = os.environ.get("LEAN_NUM_THREADS", "")
    if _VALID_THREADS_RE.match(threads):
        env["LEAN_NUM_THREADS"] = threads
    if lean_path is not None:
        env["LEAN_PATH"] = lean_path
    return env


def load_expected_targets() -> tuple[list[dict[str, str]], set[str]]:
    expected = json.loads(
        (LEAN_ROOT / "manifests/expected-theorems-v2.json").read_text(encoding="utf-8")
    )
    targets = expected["targets"]
    allowlist = set(expected.get("axiomAllowlist", ALLOWED_AXIOMS))
    return targets, allowlist


def parse_print_axioms_detailed(output: str) -> tuple[dict[str, set[str]], dict[str, int]]:
    """Parse Lean `#print axioms` output, unioning axioms and counting duplicate entries."""
    axioms_by_thm: dict[str, set[str]] = {}
    counts: dict[str, int] = {}
    pat = re.compile(
        r"^[ \t]*'([^']+)'\s+(?:depends on axioms:\s+\[([^\]]*)\]|does not depend on any axioms)",
        flags=re.M,
    )
    for m in pat.finditer(output):
        name = m.group(1)
        if m.group(2) is not None:
            found = {a.strip() for a in m.group(2).split(",") if a.strip()}
            axioms_by_thm.setdefault(name, set()).update(found)
        else:
            axioms_by_thm.setdefault(name, set())
        counts[name] = counts.get(name, 0) + 1
    return axioms_by_thm, counts


def audit_axiom_output(
    output: str,
    targets: list[dict[str, str]],
    allowlist: set[str],
) -> list[str]:
    """Fail-closed audit of `#print axioms` stdout: rejects duplicates and disallowed axioms."""
    axioms_by_thm, counts = parse_print_axioms_detailed(output)
    if not axioms_by_thm:
        return ["Empty axiom inventory output"]
    errors: list[str] = []
    for name, count in sorted(counts.items()):
        if count > 1:
            errors.append(f"Duplicate #print axioms entry for '{name}' (seen {count} times)")
    expected_decls = {t["declaration"] for t in targets}
    for t in targets:
        decl = t["declaration"]
        if decl not in axioms_by_thm:
            errors.append(f"Missing theorem in axiom audit: {decl}")
            continue
        disallowed = axioms_by_thm[decl] - allowlist
        if disallowed:
            errors.append(f"Disallowed axioms on {decl}: {sorted(disallowed)}")
    for name, ax_set in sorted(axioms_by_thm.items()):
        if name in expected_decls:
            continue
        disallowed = ax_set - allowlist
        if disallowed:
            errors.append(f"Disallowed axioms on {name}: {sorted(disallowed)}")
    return errors


def audit_static_contents(
    contents: dict[str, str],
    targets: list[dict[str, str]],
    allowlist: set[str],
) -> list[str]:
    errors: list[str] = []
    if len(targets) != 10:
        errors.append(f"Expected 10 targets, found {len(targets)}")
    if allowlist > ALLOWED_AXIOMS:
        errors.append(f"Unexpected axiomAllowlist: {allowlist}")

    stripped: dict[str, str] = {}
    for rel in MODULES:
        if rel not in contents:
            errors.append(f"Missing Lean module: {rel}")
            continue
        stripped[rel] = strip_lean_comments_and_strings(contents[rel])
    if errors:
        return errors

    for rel in MODULES:
        clean = stripped[rel]
        for forbidden in STATIC_FORBIDDEN_TOKENS:
            if re.search(rf"\b{forbidden}\b", clean):
                errors.append(f"Forbidden token '{forbidden}' found in {rel}")

    proofs_blob = (
        stripped["BridgeFormalV2/Proofs/Dynamics.lean"]
        + "\n"
        + stripped["BridgeFormalV2/Proofs/Policies.lean"]
    )
    inv_clean = stripped["BridgeFormalV2/Proofs/Inventory.lean"]

    for t in targets:
        decl = t["declaration"]
        short = decl.split(".")[-1]
        if not re.search(rf"\btheorem\s+{re.escape(short)}\b", proofs_blob):
            errors.append(f"Missing theorem declaration '{short}' for {decl}")
        if (
            not re.search(rf"#print\s+axioms\s+{re.escape(decl)}\b", inv_clean)
            and not re.search(rf"#print\s+axioms\s+{re.escape(short)}\b", inv_clean)
        ):
            errors.append(f"Missing '#print axioms' entry in Inventory.lean for {decl}")
    return errors


def load_module_contents() -> dict[str, str]:
    contents: dict[str, str] = {}
    for rel in MODULES:
        p = LEAN_ROOT / rel
        if p.is_file():
            contents[rel] = p.read_text(encoding="utf-8")
    return contents


def run_static() -> int:
    targets, allowlist = load_expected_targets()
    contents = load_module_contents()
    errors = audit_static_contents(contents, targets, allowlist)
    if errors:
        for err in errors:
            print(f"LEAN STATIC AUDIT FAILED: {err}", file=sys.stderr)
        return 1
    print(
        f"LEAN 4 BRIDGEFORMALV2 STATIC AUDIT OK: {len(MODULES)}/5 modules present, "
        f"0 sorry/admit/axiom/native_decide/unsafe/partial, {len(targets)}/10 targets declared "
        "& audited (comments & non-interpolated strings stripped)"
    )
    return 0


def _expect(cond: bool, msg: str) -> None:
    if not cond:
        raise RuntimeError(f"Self-test failed: {msg}")


def run_self_test() -> int:
    targets, allowlist = load_expected_targets()
    base = load_module_contents()
    _expect(audit_static_contents(base, targets, allowlist) == [], "Baseline static audit failed")

    # Negative 1: comment out a theorem declaration with `--`
    c1 = dict(base)
    c1["BridgeFormalV2/Proofs/Dynamics.lean"] = c1["BridgeFormalV2/Proofs/Dynamics.lean"].replace(
        "theorem expansion", "-- theorem expansion", 1
    )
    _expect(
        bool(audit_static_contents(c1, targets, allowlist)),
        "Commented theorem (-- ) accepted!",
    )

    # Negative 2: comment out a theorem declaration inside nested `/- /- ... -/ -/`
    c2 = dict(base)
    c2["BridgeFormalV2/Proofs/Policies.lean"] = c2["BridgeFormalV2/Proofs/Policies.lean"].replace(
        "theorem epigraph_equality", "/- /- nested -/ theorem epigraph_equality -/", 1
    )
    _expect(
        bool(audit_static_contents(c2, targets, allowlist)),
        "Nested block-comment theorem accepted!",
    )

    # Negative 3: comment out `#print axioms` in Inventory.lean
    c3 = dict(base)
    c3["BridgeFormalV2/Proofs/Inventory.lean"] = re.sub(
        r"(#print\s+axioms\s+\S+)", r"-- \1", c3["BridgeFormalV2/Proofs/Inventory.lean"], count=1
    )
    _expect(
        bool(audit_static_contents(c3, targets, allowlist)),
        "Commented #print axioms accepted!",
    )

    # Negative 4: active `sorry` must fail
    c4 = dict(base)
    c4["BridgeFormalV2/Proofs/Dynamics.lean"] += "\nprivate lemma bad : True := by sorry\n"
    _expect(bool(audit_static_contents(c4, targets, allowlist)), "Active sorry was accepted!")

    # Negative 5: theorem name hidden inside a string literal (with escaped quotes!) must fail
    c5 = dict(base)
    c5["BridgeFormalV2/Proofs/Dynamics.lean"] = c5["BridgeFormalV2/Proofs/Dynamics.lean"].replace(
        "theorem expansion", 'def fake := "escaped \\" theorem expansion \\""', 1
    )
    _expect(bool(audit_static_contents(c5, targets, allowlist)), "String-hidden theorem accepted!")

    # Negative 6: `#print axioms` hidden inside a string literal must fail
    c6 = dict(base)
    c6["BridgeFormalV2/Proofs/Inventory.lean"] = re.sub(
        r"(#print\s+axioms\s+\S+)",
        r'def fake := "\1"',
        c6["BridgeFormalV2/Proofs/Inventory.lean"],
        count=1,
    )
    _expect(
        bool(audit_static_contents(c6, targets, allowlist)),
        "String-hidden #print axioms accepted!",
    )

    # Negative 7 & 8: Lean 4 raw string literals `r#*"..."#*` hiding theorem & `#print axioms`
    c7_raw = dict(base)
    c7_raw["BridgeFormalV2/Proofs/Dynamics.lean"] = c7_raw[
        "BridgeFormalV2/Proofs/Dynamics.lean"
    ].replace("theorem expansion", 'def fakeRaw := r##"inner "# theorem expansion"##', 1)
    _expect(bool(audit_static_contents(c7_raw, targets, allowlist)), "Raw-string theorem accepted!")

    c8_raw = dict(base)
    c8_raw["BridgeFormalV2/Proofs/Inventory.lean"] = re.sub(
        r"(#print\s+axioms\s+\S+)",
        r'def fakeRaw := r#"\1"#',
        c8_raw["BridgeFormalV2/Proofs/Inventory.lean"],
        count=1,
    )
    _expect(
        bool(audit_static_contents(c8_raw, targets, allowlist)),
        "Raw-string #print axioms accepted!",
    )

    # Negative 9: modified axiom (`private axiom` / `protected axiom` / `local axiom`) must fail
    c9_ax = dict(base)
    c9_ax["BridgeFormalV2/Proofs/Dynamics.lean"] += "\nprivate axiom fake_ax : False\n"
    _expect(bool(audit_static_contents(c9_ax, targets, allowlist)), "private axiom was accepted!")

    # Negative 10 & 11: French-quoted `«...»` hiding theorem or `#print axioms` must fail
    c10_guil = dict(base)
    c10_guil["BridgeFormalV2/Proofs/Dynamics.lean"] = c10_guil[
        "BridgeFormalV2/Proofs/Dynamics.lean"
    ].replace("theorem expansion", "def «theorem expansion» := True", 1)
    _expect(
        bool(audit_static_contents(c10_guil, targets, allowlist)),
        "French-quoted theorem accepted!",
    )

    c11_guil = dict(base)
    c11_guil["BridgeFormalV2/Proofs/Inventory.lean"] = re.sub(
        r"(#print\s+axioms\s+\S+)",
        r"def «\1» := True",
        c11_guil["BridgeFormalV2/Proofs/Inventory.lean"],
        count=1,
    )
    _expect(
        bool(audit_static_contents(c11_guil, targets, allowlist)),
        "French-quoted #print accepted!",
    )

    # Negative 12 & 13: char literals `'«'`/`'»'` or `'\"'` must NOT swallow code between them!
    c12_char = dict(base)
    c12_char["BridgeFormalV2/Proofs/Dynamics.lean"] += (
        "\ndef cOpen := '«'\nprivate axiom hidden_by_char : False\ndef cClose := '»'\n"
    )
    _expect(
        bool(audit_static_contents(c12_char, targets, allowlist)),
        "Char '«' hid private axiom!",
    )

    c13_char = dict(base)
    c13_char["BridgeFormalV2/Proofs/Dynamics.lean"] += (
        "\ndef q1 := '\"'\nprivate axiom hidden_by_quote_char : False\ndef q2 := '\"'\n"
    )
    _expect(
        bool(audit_static_contents(c13_char, targets, allowlist)),
        "Char '\"' hid private axiom!",
    )

    # Negative 14 (SEC-07): interpolated string `{...}` expressions hiding sorry / native_decide
    for label, snippet in (
        ("interp-sorry", '\ndef badInterp := s!"prefix {sorry} suffix"\n'),
        ("interp-native-decide", '\ndef badInterpND := m!"val {by native_decide}"\n'),
        ("interp-nested", '\ndef badNested := s!"outer {s!"inner {sorry}"}"\n'),
        ("interp-escaped-bs", '\ndef badBs := s!"\\\\{sorry}"\n'),
    ):
        c_interp = dict(base)
        c_interp["BridgeFormalV2/Proofs/Dynamics.lean"] += snippet
        _expect(
            bool(audit_static_contents(c_interp, targets, allowlist)),
            f"Interpolated forbidden construct ({label}) was accepted!",
        )

    # Negative 15 (SEC-07): native_decide / unsafe / partial / partial_fixpoint in static mode
    for tok, snippet in (
        ("native_decide", "\ntheorem nd : 1 = 1 := by native_decide\n"),
        ("unsafe", "\nunsafe def badU : Nat := 0\n"),
        ("partial", "\npartial def badP (n : Nat) : Nat := badP n\n"),
        ("partial_fixpoint", "\ndef badPF (n : Nat) : Option Nat := badPF n partial_fixpoint\n"),
    ):
        c_tok = dict(base)
        c_tok["BridgeFormalV2/Proofs/Policies.lean"] += snippet
        errs = audit_static_contents(c_tok, targets, allowlist)
        _expect(
            any(tok in e for e in errs),
            f"Forbidden token '{tok}' was NOT flagged in static mode: {errs}",
        )

    # Negative 16 (SEC-07): duplicate `#print axioms` overwrite MUST be rejected (no last-write-wins)
    clean_inv = "\n".join(
        f"'{t['declaration']}' depends on axioms: [propext, Classical.choice, Quot.sound]"
        for t in targets
    )
    _expect(
        audit_axiom_output(clean_inv, targets, allowlist) == [],
        "Baseline clean #print axioms output failed audit!",
    )
    first_decl = targets[0]["declaration"]
    dup_overwrite_list = (
        f"'{first_decl}' depends on axioms: [propext, sorryAx]\n" + clean_inv
    )
    dup_overwrite_none = (
        f"'{first_decl}' depends on axioms: [propext, sorryAx]\n"
        f"'{first_decl}' does not depend on any axioms\n"
        + clean_inv
    )
    dup_benign = f"'{first_decl}' depends on axioms: [propext]\n" + clean_inv
    for label, text, expect_sorry in (
        ("dup-list-overwrite", dup_overwrite_list, True),
        ("dup-no-axioms-overwrite", dup_overwrite_none, True),
        ("dup-benign", dup_benign, False),
    ):
        ax_errs = audit_axiom_output(text, targets, allowlist)
        _expect(
            any("Duplicate #print axioms" in e for e in ax_errs),
            f"Duplicate #print axioms ({label}) was NOT rejected: {ax_errs}",
        )
        if expect_sorry:
            _expect(
                any("sorryAx" in e for e in ax_errs),
                f"Duplicate #print axioms ({label}) erased sorryAx: {ax_errs}",
            )

    # Scrubbed env check: secret variable in os.environ must NEVER appear in _scrubbed_lean_env()
    prev_secret = os.environ.get("ARO_VERIFY_LEAN_SECRET_CANARY")
    os.environ["ARO_VERIFY_LEAN_SECRET_CANARY"] = "SHOULD_NOT_LEAK"
    try:
        scrubbed = _scrubbed_lean_env()
        _expect(
            "ARO_VERIFY_LEAN_SECRET_CANARY" not in scrubbed,
            "Scrubbed Lean env leaked unrelated environment variable!",
        )
    finally:
        if prev_secret is None:
            os.environ.pop("ARO_VERIFY_LEAN_SECRET_CANARY", None)
        else:
            os.environ["ARO_VERIFY_LEAN_SECRET_CANARY"] = prev_secret

    # Positive controls: `sorry`/`native_decide` inside comments, plain/raw strings, escaped interp
    c_ok = dict(base)
    c_ok["BridgeFormalV2/Proofs/Dynamics.lean"] += (
        "\n-- sorry native_decide unsafe partial in comment\ndef x' := '\\''\n"
        'def msg := "sorry native_decide \\"ok\\""\ndef raw := r#"sorry partial "ok""#\n'
        'def esc := s!"escaped \\{sorry\\} \\{native_decide\\}"\n'
    )
    _expect(audit_static_contents(c_ok, targets, allowlist) == [], "Benign comment/string failed!")

    print(
        "LEAN STATIC AUDIT SELF-TEST OK: 16/16 negative control groups rejected "
        "(comments + nested + strings + raw strings + guillemets + char literals + "
        "interpolated sorry/native_decide + unsafe/partial/partial_fixpoint + "
        "duplicate #print axioms overwrite + scrubbed env), 1/1 benign control OK"
    )
    return 0


def build_lean_path(out_lib: pathlib.Path) -> str:
    lake_pkgs = (LEAN_ROOT / ".lake").resolve() / "packages"
    if not lake_pkgs.is_dir():
        raise FileNotFoundError(f"Prebuilt Lean packages not found at {lake_pkgs}")
    parts = [str(out_lib)]
    for pkg in sorted(lake_pkgs.iterdir()):
        lib = pkg / ".lake/build/lib/lean"
        if lib.is_dir():
            parts.append(str(lib))
    proc = subprocess.run(
        ["lean", "--print-prefix"],
        env=_scrubbed_lean_env(),
        capture_output=True,
        text=True,
        timeout=LEAN_PREFIX_TIMEOUT_SEC,
        check=True,
    )
    sysroot = proc.stdout.strip()
    parts.append(str(pathlib.Path(sysroot) / "lib/lean"))
    return os.pathsep.join(parts)


def run_compile() -> int:
    targets, allowlist = load_expected_targets()
    with tempfile.TemporaryDirectory(prefix="aro-lean-verify-") as tmp:
        out_lib = pathlib.Path(tmp) / "lib"
        out_lib.mkdir(parents=True, exist_ok=True)
        try:
            env = _scrubbed_lean_env(lean_path=build_lean_path(out_lib))
        except (subprocess.TimeoutExpired, subprocess.CalledProcessError, FileNotFoundError) as exc:
            print(f"LEAN COMPILE ENV FAILED: {exc}", file=sys.stderr)
            return 1

        inventory_stdout = ""
        for rel in MODULES:
            src = LEAN_ROOT / rel
            olean = out_lib / pathlib.Path(rel).with_suffix(".olean")
            olean.parent.mkdir(parents=True, exist_ok=True)
            try:
                proc = subprocess.run(
                    ["lean", f"--root={LEAN_ROOT}", "-o", str(olean), str(src)],
                    cwd=str(LEAN_ROOT),
                    env=env,
                    capture_output=True,
                    text=True,
                    timeout=LEAN_COMPILE_TIMEOUT_SEC,
                )
            except subprocess.TimeoutExpired:
                print(
                    f"LEAN COMPILE TIMED OUT on {rel} after {LEAN_COMPILE_TIMEOUT_SEC}s",
                    file=sys.stderr,
                )
                return 1
            if proc.returncode != 0:
                print(f"LEAN COMPILE FAILED on {rel} (exit {proc.returncode}):", file=sys.stderr)
                print(proc.stdout, file=sys.stderr)
                print(proc.stderr, file=sys.stderr)
                return 1
            if rel.endswith("Inventory.lean"):
                inventory_stdout = proc.stdout

    errors = audit_axiom_output(inventory_stdout, targets, allowlist)
    if errors:
        for err in errors:
            print(f"LEAN AUDIT FAILED: {err}", file=sys.stderr)
        return 1

    print(
        f"LEAN 4 BRIDGEFORMALV2 COMPILE OK: {len(MODULES)}/5 modules compiled, "
        f"{len(targets)}/10 targets audited, axioms subset of {sorted(allowlist)}"
    )
    return 0


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=("static", "compile"), default="static")
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args()
    if args.self_test:
        return run_self_test()
    return run_static() if args.mode == "static" else run_compile()


if __name__ == "__main__":
    sys.exit(main())
