"""Deterministic Lean 4 environment, sandboxed LSP JSON-RPC client, and sorry-hole inspector.

Preserves the pre-cached verification/lean/.lake/packages Mathlib 4 tree (NEVER runs lake update),
executes all candidate Lean checks and `lean --server` sessions inside the minimal-root `bwrap`
sandbox (`engine/v6/sandbox.py`) with a scrubbed environment (ZERO `os.environ.copy()`), and
screens candidate Lean source for forbidden meta/axiom/unsafe constructs before invoking Lean.
"""

from __future__ import annotations

import json
import logging
import os
import pathlib
import re
import select
import subprocess
import tempfile
import threading
import time
from dataclasses import dataclass
from typing import Any

from engine.v6.path_guard import reject_symlink_chain
from engine.v6.sandbox import (
    DEFAULT_LEAN_ROOT,
    REPO_ROOT,
    SandboxSpec,
    SandboxTimeoutError,
    assert_static_safe,
    build_scrubbed_lean_env,
    resolve_lean_toolchain,
    resolve_sandboxed_lean_context,
    run_sandboxed_tool,
    start_sandboxed_popen,
    strip_lean_comments_and_strings,
    terminate_process_group,
)

logger = logging.getLogger(__name__)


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
    lean_bin, _ = resolve_lean_toolchain(lean_root)
    return lean_bin


def build_lean_env(
    lean_root: pathlib.Path | None = None,
    extra_lib_dirs: list[pathlib.Path] | None = None,
    *,
    bwrap_override: str | pathlib.Path | None = None,
) -> tuple[str, dict[str, str]]:
    """Resolve the sandboxed Lean binary and return a minimal scrubbed environment dict."""
    root = find_lean_root(lean_root)
    ctx = resolve_sandboxed_lean_context(
        root,
        extra_lib_dirs=extra_lib_dirs,
        bwrap_override=bwrap_override,
    )
    return ctx.lean_bin, build_scrubbed_lean_env(ctx)


def strip_comments_preserve_offsets(text: str) -> str:
    """Replace comments and non-interpolated string literals with spaces, preserving offsets.

    Executable `{...}` expressions inside interpolated strings (`s!"..."`, `m!"..."`, etc.)
    are preserved at their exact original character offsets.
    """
    return strip_lean_comments_and_strings(text, preserve_offsets=True)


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
    allow_sorry: bool = True,
    bwrap_override: str | pathlib.Path | None = None,
) -> dict[str, Any]:
    """Screen and compile a single Lean file inside minimal-root `bwrap`."""
    reject_symlink_chain(lean_file, "lean_file")
    source = lean_file.read_text(encoding="utf-8")
    assert_static_safe(source, allow_sorry=allow_sorry, label=str(lean_file))

    root = find_lean_root(lean_root)
    ctx = resolve_sandboxed_lean_context(
        root,
        extra_lib_dirs=extra_lib_dirs,
        bwrap_override=bwrap_override,
    )

    with tempfile.TemporaryDirectory(prefix="ar-v6-lean-chk-") as stage_root_str:
        stage_root = pathlib.Path(stage_root_str)
        src_dir = stage_root / "src"
        tmp_dir = stage_root / "tmp"
        src_dir.mkdir(parents=True, exist_ok=True)
        tmp_dir.mkdir(parents=True, exist_ok=True)
        staged_file = src_dir / lean_file.name
        staged_file.write_text(source, encoding="utf-8")

        spec = SandboxSpec(
            work_dir=str(tmp_dir),
            tmp_dir=str(tmp_dir),
            lean_path=ctx.lean_path,
            sysroot=ctx.sysroot,
            lean_root=str(root),
            ro_binds=(*ctx.ro_binds, str(src_dir)),
            rw_binds=(str(tmp_dir),),
        )
        t0 = time.perf_counter()
        try:
            res = run_sandboxed_tool(
                spec,
                ctx.lean_bin,
                ["--json", str(staged_file)],
                timeout=timeout,
                bwrap_override=bwrap_override,
            )
        except SandboxTimeoutError as exc:
            elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
            return {
                "ok": False,
                "returncode": -9,
                "timed_out": True,
                "sandbox_enforced": True,
                "elapsed_ms": elapsed_ms,
                "diagnostics": [{"severity": "error", "data": str(exc)}],
                "raw_output": str(exc),
            }

    diagnostics: list[dict[str, Any]] = []
    raw_lines: list[str] = []
    for line in (res.stdout + "\n" + res.stderr).splitlines():
        s = line.strip()
        if not s:
            continue
        if s.startswith("{") and s.endswith("}"):
            try:
                parsed = json.loads(s)
            except json.JSONDecodeError:
                raw_lines.append(s)
            else:
                if isinstance(parsed, dict):
                    diagnostics.append(parsed)
                else:
                    raw_lines.append(s)
                continue
        raw_lines.append(s)

    ok = res.returncode == 0 and not res.output_truncated
    return {
        "ok": ok,
        "returncode": res.returncode,
        "timed_out": False,
        "output_truncated": res.output_truncated,
        "sandbox_enforced": res.sandbox_enforced,
        "elapsed_ms": res.elapsed_ms,
        "diagnostics": diagnostics,
        "raw_output": "\n".join(raw_lines),
    }


def _drain_pipe(stream: object) -> None:
    if stream is None or not hasattr(stream, "read"):
        return
    try:
        while stream.read(4096):
            continue
    except OSError as exc:
        logger.debug("LeanLSPClient stderr drain stopped: %s", exc)
        return


class LeanLSPClient:
    """Minimal deterministic LSP JSON-RPC 2.0 client over stdio to sandboxed `lean --server`."""

    def __init__(
        self,
        lean_root: pathlib.Path | None = None,
        *,
        bwrap_override: str | pathlib.Path | None = None,
    ) -> None:
        self.lean_root = find_lean_root(lean_root)
        self._bwrap_override = bwrap_override
        self._ctx = resolve_sandboxed_lean_context(
            self.lean_root,
            bwrap_override=bwrap_override,
        )
        self.lean_bin = self._ctx.lean_bin
        self.env = build_scrubbed_lean_env(self._ctx)
        self.proc: subprocess.Popen[bytes] | None = None
        self._status_fd: int | None = None
        self._stage_tmp: tempfile.TemporaryDirectory[str] | None = None
        self._work_dir: pathlib.Path | None = None
        self._stderr_thread: threading.Thread | None = None
        self._req_id = 0
        self._cleanup_errors: list[str] = []

    def _record_cleanup_error(self, stage: str, exc: BaseException) -> None:
        detail = f"{stage}: {type(exc).__name__}: {exc}"
        self._cleanup_errors.append(detail)
        logger.debug("LeanLSPClient cleanup warning: %s", detail)

    def __enter__(self) -> LeanLSPClient:
        self.start()
        return self

    def __exit__(self, *_exc: object) -> None:
        self.close()

    def start(self) -> None:
        self._stage_tmp = tempfile.TemporaryDirectory(prefix="ar-v6-lsp-")
        stage_root = pathlib.Path(self._stage_tmp.name)
        work_dir = stage_root / "work"
        tmp_dir = stage_root / "tmp"
        work_dir.mkdir(parents=True, exist_ok=True)
        tmp_dir.mkdir(parents=True, exist_ok=True)
        self._work_dir = work_dir

        spec = SandboxSpec(
            work_dir=str(work_dir),
            tmp_dir=str(tmp_dir),
            lean_path=self._ctx.lean_path,
            sysroot=self._ctx.sysroot,
            lean_root=str(self.lean_root),
            ro_binds=self._ctx.ro_binds,
            rw_binds=(str(work_dir), str(tmp_dir)),
        )
        try:
            proc, status_fd = start_sandboxed_popen(
                spec,
                self.lean_bin,
                ["--server"],
                bwrap_override=self._bwrap_override,
            )
        except Exception:
            self._cleanup_stage()
            raise

        self.proc = proc
        self._status_fd = status_fd
        self._stderr_thread = threading.Thread(
            target=_drain_pipe,
            args=(proc.stderr,),
            daemon=True,
        )
        self._stderr_thread.start()

        try:
            init_resp, _ = self.request(
                "initialize",
                {
                    # Inside --unshare-pid, host PID is invisible; null disables parent-PID polling
                    # while bwrap --die-with-parent enforces kernel lifecycle cleanup.
                    "processId": None,
                    "rootUri": work_dir.as_uri(),
                    "capabilities": {},
                },
            )
            if init_resp is None:
                raise RuntimeError("Lean LSP server failed to respond to initialize request")
            self.notify("initialized", {})
        except Exception:
            self.close()
            raise

    def _send(self, payload: dict[str, Any]) -> None:
        if self.proc is None or self.proc.stdin is None:
            raise RuntimeError("LeanLSPClient is not started")
        body = json.dumps(payload).encode("utf-8")
        header = f"Content-Length: {len(body)}\r\n\r\n".encode("ascii")
        self.proc.stdin.write(header + body)
        self.proc.stdin.flush()

    def _read_message(self, timeout_sec: float = 30.0) -> dict[str, Any] | None:
        if self.proc is None or self.proc.stdout is None:
            raise RuntimeError("LeanLSPClient is not started")
        fd = self.proc.stdout.fileno()
        headers: dict[str, str] = {}
        line_buf = bytearray()
        deadline = time.monotonic() + timeout_sec
        while True:
            rem = deadline - time.monotonic()
            if rem <= 0:
                return None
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
            rem = deadline - time.monotonic()
            if rem <= 0:
                return None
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
        while True:
            rem = deadline - time.monotonic()
            if rem <= 0:
                break
            msg = self._read_message(timeout_sec=rem)
            if msg is None:
                break
            if msg.get("id") == rid:
                return msg, notifications
            notifications.append(msg)
        return None, notifications

    def inspect_goals(
        self, lean_file: pathlib.Path, timeout_sec: float = 30.0
    ) -> dict[str, Any]:
        """Screen and open a Lean file over sandboxed LSP to extract goal states at each sorry."""
        reject_symlink_chain(lean_file, "lean_file")
        text = lean_file.read_text(encoding="utf-8")
        assert_static_safe(text, allow_sorry=True, label=str(lean_file))
        if self._work_dir is None:
            raise RuntimeError("LeanLSPClient is not started")

        holes = extract_sorry_holes(text)
        uri = (self._work_dir / lean_file.name).as_uri()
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
        try:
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
        finally:
            try:
                self.notify("textDocument/didClose", {"textDocument": {"uri": uri}})
            except (OSError, RuntimeError) as exc:
                self._record_cleanup_error("didClose", exc)
        elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
        return {
            "file": str(lean_file),
            "sorry_count": len(holes),
            "goals": goals,
            "diagnostics": diagnostics,
            "elapsed_ms": elapsed_ms,
            "sandbox_enforced": True,
        }

    def _cleanup_stage(self) -> None:
        if self._stage_tmp is not None:
            try:
                self._stage_tmp.cleanup()
            except OSError as exc:
                self._record_cleanup_error("stage_cleanup", exc)
            self._stage_tmp = None
        self._work_dir = None

    def close(self) -> None:
        if self.proc is not None:
            try:
                self.notify("exit", {})
            except (OSError, RuntimeError) as exc:
                self._record_cleanup_error("exit_notify", exc)
            terminate_process_group(self.proc, timeout=3.0)
            for stream in (self.proc.stdin, self.proc.stdout, self.proc.stderr):
                if stream is not None:
                    try:
                        stream.close()
                    except OSError as exc:
                        self._record_cleanup_error("stream_close", exc)
            self.proc = None
        if self._stderr_thread is not None:
            self._stderr_thread.join(timeout=1.0)
            self._stderr_thread = None
        if self._status_fd is not None:
            try:
                os.close(self._status_fd)
            except OSError as exc:
                self._record_cleanup_error("status_fd_close", exc)
            self._status_fd = None
        self._cleanup_stage()
