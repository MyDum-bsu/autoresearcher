"""Deterministic Lean 4 environment, LSP JSON-RPC client, and sorry-hole inspector.

Preserves the pre-cached verification/lean/.lake/packages Mathlib 4 tree (NEVER runs lake update)
and communicates with `lean --server` via standard LSP Content-Length JSON-RPC 2.0 framing.
"""

from __future__ import annotations

import json
import os
import pathlib
import re
import shutil
import subprocess
import time
from dataclasses import dataclass
from typing import Any

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
DEFAULT_LEAN_ROOT = REPO_ROOT / "verification/lean"


@dataclass
class SorryHole:
    index: int
    line: int
    col: int
    start_offset: int
    end_offset: int
    context_line: str


def find_lean_root(hint: pathlib.Path | None = None) -> pathlib.Path:
    candidates: list[pathlib.Path] = []
    if hint is not None:
        candidates.append(hint)
    candidates.append(DEFAULT_LEAN_ROOT)
    cur = pathlib.Path.cwd().resolve()
    for p in [cur, *cur.parents]:
        candidates.append(p / "verification/lean")
    for c in candidates:
        if (c / "lakefile.toml").is_file():
            return c.resolve()
    raise FileNotFoundError("Could not locate verification/lean/lakefile.toml")


def resolve_lean_bin(lean_root: pathlib.Path) -> str:
    elan_home = pathlib.Path(os.environ.get("ELAN_HOME") or (pathlib.Path.home() / ".elan"))
    tc_file = lean_root / "lean-toolchain"
    if tc_file.is_file():
        tc = tc_file.read_text(encoding="utf-8").strip()
        dir_name = tc.replace("/", "--").replace(":", "---")
        cand = elan_home / "toolchains" / dir_name / "bin" / "lean"
        if cand.is_file():
            return str(cand)
    shim = elan_home / "bin" / "lean"
    if shim.is_file():
        return str(shim)
    found = shutil.which("lean")
    if found:
        return found
    raise FileNotFoundError("lean executable not found")


def build_lean_env(
    lean_root: pathlib.Path | None = None,
    extra_lib_dirs: list[pathlib.Path] | None = None,
) -> tuple[str, dict[str, str]]:
    root = find_lean_root(lean_root)
    lean_bin = resolve_lean_bin(root)
    parts: list[str] = []
    if extra_lib_dirs:
        parts.extend(str(p.resolve()) for p in extra_lib_dirs)
    local_lib = root / ".lake/build/lib/lean"
    if local_lib.is_dir():
        parts.append(str(local_lib))
    pkgs_dir = (root / ".lake/packages").resolve()
    if pkgs_dir.is_dir():
        for pkg in sorted(pkgs_dir.iterdir()):
            lib = pkg / ".lake/build/lib/lean"
            if lib.is_dir():
                parts.append(str(lib))
    sysroot = subprocess.check_output([lean_bin, "--print-prefix"], text=True).strip()
    parts.append(str(pathlib.Path(sysroot) / "lib/lean"))

    env = os.environ.copy()
    env["LEAN_PATH"] = os.pathsep.join(parts)
    env["LAKE_NO_CACHE"] = "true"
    return lean_bin, env


def strip_comments_preserve_offsets(text: str) -> str:
    """Replace comments and string literals with spaces while keeping exact character offsets."""
    chars = list(text)
    n = len(text)
    i = 0
    depth = 0
    in_str = False
    while i < n:
        ch = text[i]
        nxt = text[i + 1] if i + 1 < n else ""
        if depth > 0:
            if ch == "/" and nxt == "-":
                chars[i] = chars[i + 1] = " "
                depth += 1
                i += 2
            elif ch == "-" and nxt == "/":
                chars[i] = chars[i + 1] = " "
                depth -= 1
                i += 2
            else:
                if ch != "\n":
                    chars[i] = " "
                i += 1
            continue
        if in_str:
            if ch == "\\" and i + 1 < n:
                chars[i] = " "
                if nxt != "\n":
                    chars[i + 1] = " "
                i += 2
            elif ch == '"':
                chars[i] = " "
                in_str = False
                i += 1
            else:
                if ch != "\n":
                    chars[i] = " "
                i += 1
            continue
        if ch == '"':
            chars[i] = " "
            in_str = True
            i += 1
        elif ch == "/" and nxt == "-":
            chars[i] = chars[i + 1] = " "
            depth = 1
            i += 2
        elif ch == "-" and nxt == "-":
            while i < n and text[i] != "\n":
                chars[i] = " "
                i += 1
        else:
            i += 1
    return "".join(chars)


def extract_sorry_holes(text: str) -> list[SorryHole]:
    """Return exact line/col/offset locations of all active `sorry` or `admit` holes."""
    masked = strip_comments_preserve_offsets(text)
    lines = text.splitlines()
    holes: list[SorryHole] = []
    for idx, m in enumerate(re.finditer(r"\b(?:sorry|admit)\b", masked)):
        start, end = m.start(), m.end()
        line_no = text.count("\n", 0, start) + 1
        line_start = text.rfind("\n", 0, start) + 1
        col_no = start - line_start
        ctx_line = lines[line_no - 1] if 0 <= line_no - 1 < len(lines) else ""
        holes.append(
            SorryHole(
                index=idx,
                line=line_no,
                col=col_no,
                start_offset=start,
                end_offset=end,
                context_line=ctx_line,
            )
        )
    return holes


def check_lean_file(
    lean_file: pathlib.Path,
    *,
    lean_root: pathlib.Path | None = None,
    extra_lib_dirs: list[pathlib.Path] | None = None,
    timeout: float = 120.0,
) -> dict[str, Any]:
    """Run Lean compiler directly against a single file and collect structured diagnostics."""
    lean_bin, env = build_lean_env(lean_root=lean_root, extra_lib_dirs=extra_lib_dirs)
    t0 = time.perf_counter()
    proc = subprocess.run(
        [lean_bin, "--json", str(lean_file)],
        env=env,
        capture_output=True,
        text=True,
        timeout=timeout,
    )
    elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
    diagnostics: list[dict[str, Any]] = []
    raw_lines: list[str] = []
    for line in (proc.stdout + "\n" + proc.stderr).splitlines():
        s = line.strip()
        if not s:
            continue
        if s.startswith("{") and s.endswith("}"):
            try:
                diagnostics.append(json.loads(s))
                continue
            except json.JSONDecodeError:
                pass
        raw_lines.append(s)
    return {
        "ok": proc.returncode == 0,
        "returncode": proc.returncode,
        "elapsed_ms": elapsed_ms,
        "diagnostics": diagnostics,
        "raw_output": "\n".join(raw_lines),
    }


class LeanLSPClient:
    """Minimal deterministic LSP JSON-RPC 2.0 client over stdio to `lean --server`."""

    def __init__(self, lean_root: pathlib.Path | None = None) -> None:
        self.lean_root = find_lean_root(lean_root)
        self.lean_bin, self.env = build_lean_env(self.lean_root)
        self.proc: subprocess.Popen[bytes] | None = None
        self._req_id = 0

    def __enter__(self) -> LeanLSPClient:
        self.start()
        return self

    def __exit__(self, *_exc: object) -> None:
        self.close()

    def start(self) -> None:
        self.proc = subprocess.Popen(
            [self.lean_bin, "--server"],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            env=self.env,
            cwd=str(self.lean_root),
        )
        self.request(
            "initialize",
            {
                "processId": os.getpid(),
                "rootUri": self.lean_root.as_uri(),
                "capabilities": {},
            },
        )
        self.notify("initialized", {})

    def _send(self, payload: dict[str, Any]) -> None:
        assert self.proc is not None and self.proc.stdin is not None
        body = json.dumps(payload).encode("utf-8")
        header = f"Content-Length: {len(body)}\r\n\r\n".encode("ascii")
        self.proc.stdin.write(header + body)
        self.proc.stdin.flush()

    def _read_message(self, timeout_sec: float = 30.0) -> dict[str, Any] | None:
        import select

        assert self.proc is not None and self.proc.stdout is not None
        fd = self.proc.stdout.fileno()
        headers: dict[str, str] = {}
        line_buf = bytearray()
        deadline = time.monotonic() + timeout_sec
        while True:
            rem = max(0.05, deadline - time.monotonic())
            ready, _, _ = select.select([fd], [], [], rem)
            if not ready:
                return None
            ch = os.read(fd, 1)
            if not ch:
                return None
            line_buf.extend(ch)
            if line_buf.endswith(b"\r\n"):
                line = line_buf[:-2].decode("ascii", errors="replace")
                line_buf.clear()
                if line == "":
                    break
                if ":" in line:
                    k, v = line.split(":", 1)
                    headers[k.strip().lower()] = v.strip()
        length = int(headers.get("content-length", "0"))
        if length <= 0:
            return None
        body = bytearray()
        while len(body) < length:
            rem = max(0.05, deadline - time.monotonic())
            ready, _, _ = select.select([fd], [], [], rem)
            if not ready:
                return None
            chunk = os.read(fd, length - len(body))
            if not chunk:
                return None
            body.extend(chunk)
        return json.loads(body.decode("utf-8"))

    def notify(self, method: str, params: dict[str, Any]) -> None:
        self._send({"jsonrpc": "2.0", "method": method, "params": params})

    def request(
        self, method: str, params: dict[str, Any], timeout_sec: float = 30.0
    ) -> tuple[dict[str, Any] | None, list[dict[str, Any]]]:
        self._req_id += 1
        rid = self._req_id
        self._send({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
        notifications: list[dict[str, Any]] = []
        deadline = time.monotonic() + timeout_sec
        while time.monotonic() < deadline:
            msg = self._read_message(timeout_sec=max(0.2, deadline - time.monotonic()))
            if msg is None:
                break
            if msg.get("id") == rid:
                return msg, notifications
            notifications.append(msg)
        return None, notifications

    def inspect_goals(
        self, lean_file: pathlib.Path, timeout_sec: float = 30.0
    ) -> dict[str, Any]:
        """Open a Lean file over LSP and extract exact plain-text goal states at each sorry."""
        text = lean_file.read_text(encoding="utf-8")
        holes = extract_sorry_holes(text)
        uri = lean_file.resolve().as_uri()
        t0 = time.perf_counter()
        self.notify(
            "textDocument/didOpen",
            {
                "textDocument": {
                    "uri": uri,
                    "languageId": "lean4",
                    "version": 1,
                    "text": text,
                }
            },
        )
        goals: list[dict[str, Any]] = []
        diagnostics: list[dict[str, Any]] = []
        for hole in holes:
            resp, notes = self.request(
                "$/lean/plainGoal",
                {
                    "textDocument": {"uri": uri},
                    "position": {"line": hole.line - 1, "character": hole.col},
                },
                timeout_sec=timeout_sec,
            )
            for n in notes:
                if n.get("method") == "textDocument/publishDiagnostics":
                    diagnostics.extend(n.get("params", {}).get("diagnostics", []))
            goal_rendered = ""
            if resp and isinstance(resp.get("result"), dict):
                goal_rendered = str(resp["result"].get("rendered", ""))
            goals.append(
                {
                    "index": hole.index,
                    "line": hole.line,
                    "col": hole.col,
                    "goal": goal_rendered,
                }
            )
        elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
        return {
            "file": str(lean_file),
            "sorry_count": len(holes),
            "goals": goals,
            "diagnostics": diagnostics,
            "elapsed_ms": elapsed_ms,
        }

    def close(self) -> None:
        if self.proc is None:
            return
        try:
            self.notify("exit", {})
        except Exception:
            pass
        try:
            self.proc.terminate()
            self.proc.wait(timeout=3)
        except Exception:
            self.proc.kill()
        self.proc = None
