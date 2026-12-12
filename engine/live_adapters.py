"""Modular live provider runners for Autoresearcher v4 heavy discovery tasks (D-76).

Implements strict typed interfaces and dependency-injected runners for:
  - OpenAI ``gpt-6.3-astra`` (``high``) via ``pi`` CLI: conjecture proposal,
    Lean 4 proof synthesis, benchmark synthesis, and OpenAI seat in 3-family review.
  - Google ``gemini-4-neon`` (``high``/``xhigh``) via ``agy`` CLI or Gemini API:
    grounded literature novelty check, hostile mathematical formalist audit,
    Lean-vs-LaTeX parity verification, and Google seat + VLM audit in 3-family review.
  - Anthropic ``claude-opus-5.5`` (``high``) strictly as the 3rd independent family
    referee/arbiter inside ``live_3family`` audits (standalone use forbidden).

Invariants enforced fail-closed:
  - Reject deprecated ``gemini-4-carbon`` and engineering-only ``zcode`` on science adapters.
  - Process-group isolation (``start_new_session=True`` + ``os.killpg(..., SIGKILL)``),
    GNU ``timeout`` backstop, monotonic wall-clock deadlines, and stdout/stderr byte ceilings.
  - Zero secret leakage in logs, errors, argv records, or checkpoints.
"""

from __future__ import annotations

import contextlib
import dataclasses
import hashlib
import math
import os
import re
import selectors
import shutil
import signal
import subprocess
import tempfile
import time
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path
from typing import Any, Protocol

REPO = Path(__file__).resolve().parents[1]
STATE = Path.home() / ".local/state/autoresearcher"

MODEL_OPENAI_ASTRA = "gpt-6.3-astra"
MODEL_GOOGLE_NEON = "gemini-4-neon"
MODEL_ANTHROPIC_OPUS = "claude-opus-5.5"

DEFAULT_TIMEOUT_SEC = 120.0
MAX_TIMEOUT_SEC = 1800.0
DEFAULT_MAX_OUTPUT_BYTES = 8 * 1024 * 1024

ASTRA_ALLOWED_ROLES = frozenset(
    {
        "conjecture_propose",
        "conjecture_refine",
        "lean_proof_synthesis",
        "benchmark_synthesis",
        "referee_panel",
        "cross_family_audit",
        "live_3family_referee",
    }
)
NEON_ALLOWED_ROLES = frozenset(
    {
        "literature_novelty_check",
        "formalist_audit",
        "lean_latex_parity",
        "referee_panel",
        "cross_family_audit",
        "live_3family_referee",
    }
)
OPUS_ALLOWED_ROLES = frozenset({"referee_panel", "live_3family_referee", "arbiter"})

SENSITIVE_ENV_VARS: tuple[str, ...] = (
    "OPENAI_API_KEY",
    "GEMINI_API_KEY",
    "GOOGLE_API_KEY",
    "ANTHROPIC_API_KEY",
    "ANTHROPIC_AUTH_TOKEN",
    "ANTHROPIC_OAUTH_TOKEN",
    "OPENROUTER_API_KEY",
    "DEEPSEEK_API_KEY",
    "GITHUB_TOKEN",
    "GH_TOKEN",
    "AI_GATEWAY_API_KEY",
    "AWS_SECRET_ACCESS_KEY",
    "AWS_BEARER_TOKEN_BEDROCK",
)

_BANNED_CARBON_RE = re.compile(r"gemini-4-carbon", re.IGNORECASE)
_ENGINEERING_ZCODE_RE = re.compile(r"zcode", re.IGNORECASE)

# Assemble secret-detection regexes via concatenation so repo public-hygiene scanners
# never mistake the detector patterns themselves for leaked credentials.
_SECRET_PATTERNS: tuple[re.Pattern[str], ...] = (
    re.compile(r"s" + r"k-(?:proj-|ant-)?[A-Za-z0-9_-]{12,}"),
    re.compile(r"AI" + r"za[0-9A-Za-z_-]{20,}"),
    re.compile(r"gh" + r"[pousr]_[A-Za-z0-9]{16,}"),
    re.compile(r"github_" + r"pat_[A-Za-z0-9_]{16,}"),
    re.compile(r"xo" + r"x[baprs]-[A-Za-z0-9-]{10,}"),
    re.compile(r"AK" + r"IA[0-9A-Z]{16}"),
    re.compile(r"-----BEGIN [A-Z0-9 ]*PRI" + r"VATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRI" + r"VATE KEY-----"),
    re.compile(r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}"),
    re.compile(r"https?://[^/\s:@]+:[^/\s:@]+@[^\s]+"),
    re.compile(
        r"(?i)\b(?:api[_-]?key|auth[_-]?token|access[_-]?token|oauth[_-]?token|bearer[_-]?token|secret[_-]?key|password)\s*[=:]\s*['\"]?[^\s'\",;]{6,}['\"]?"
    ),
)

_SECRET_FLAG_NAMES = frozenset(
    {
        "--api-key",
        "--apikey",
        "--token",
        "--auth-token",
        "--bearer",
        "--secret",
        "--password",
    }
)

_SENSITIVE_KEY_RE = re.compile(
    r"(?i)(?:^|_)(?:api_?key|secret|password|passwd|auth_?token|access_?token|oauth_?token|bearer_?token|api_?token|private_?key|credential)(?:$|_)"
)


class LiveAdapterError(RuntimeError):
    """Base error for live provider adapter failures."""


class BannedModelError(LiveAdapterError):
    """Raised when an identifier is excluded from the live science adapters."""


class AdapterPolicyError(LiveAdapterError):
    """Raised when model, provider, reasoning level, or role violates D-76 policy."""


class AdapterTimeoutError(LiveAdapterError):
    """Raised when an isolated subprocess or provider call exceeds its wall-clock deadline."""

    def __init__(
        self,
        message: str,
        *,
        timeout_sec: float,
        stdout_sha256: str = "",
        stderr_sha256: str = "",
    ) -> None:
        super().__init__(redact_secrets(message))
        self.timeout_sec = timeout_sec
        self.stdout_sha256 = stdout_sha256
        self.stderr_sha256 = stderr_sha256


class AdapterOutputLimitError(LiveAdapterError):
    """Raised when combined stdout/stderr or provider output exceeds its byte ceiling."""


class AdapterUnavailableError(LiveAdapterError):
    """Raised fail-closed when CLI executable, SDK, or credentials are unavailable."""


def _sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _validate_positive_timeout(timeout_sec: float) -> float:
    if (
        isinstance(timeout_sec, bool)
        or not isinstance(timeout_sec, (int, float))
        or not math.isfinite(float(timeout_sec))
        or float(timeout_sec) <= 0.0
        or float(timeout_sec) > MAX_TIMEOUT_SEC
    ):
        raise ValueError(f"invalid timeout_sec: {timeout_sec!r}")
    return float(timeout_sec)


def _validate_max_output_bytes(max_output_bytes: int) -> int:
    if (
        isinstance(max_output_bytes, bool)
        or not isinstance(max_output_bytes, int)
        or max_output_bytes < 1
        or max_output_bytes > DEFAULT_MAX_OUTPUT_BYTES
    ):
        raise ValueError(f"invalid max_output_bytes: {max_output_bytes!r}")
    return max_output_bytes


def _active_env_secrets() -> tuple[str, ...]:
    secrets: list[str] = []
    for key in SENSITIVE_ENV_VARS:
        val = os.environ.get(key, "").strip()
        if len(val) >= 6:
            secrets.append(val)
    return tuple(secrets)


def redact_secrets(text: str, *, extra_secrets: Sequence[str] = ()) -> str:
    """Scrub API keys, bearer tokens, private keys, basic-auth URLs, and active env secrets."""
    if not isinstance(text, str) or not text:
        return "" if not isinstance(text, str) else text
    scrubbed = text
    candidates = [s for s in (*_active_env_secrets(), *extra_secrets) if isinstance(s, str) and len(s) >= 6]
    for secret in sorted(set(candidates), key=len, reverse=True):
        scrubbed = scrubbed.replace(secret, "<REDACTED>")
    for pattern in _SECRET_PATTERNS:
        scrubbed = pattern.sub("<REDACTED>", scrubbed)
    return scrubbed


def sanitize_argv_for_log(
    argv: Sequence[str],
    *,
    extra_secrets: Sequence[str] = (),
    max_arg_chars: int = 256,
) -> tuple[str, ...]:
    """Produce a compact, secret-free command representation suitable for logs and checkpoints."""
    out: list[str] = []
    redact_next = False
    for raw in argv:
        arg = str(raw)
        if redact_next:
            out.append("<REDACTED>")
            redact_next = False
            continue
        lower = arg.lower()
        if lower in _SECRET_FLAG_NAMES:
            out.append(arg)
            redact_next = True
            continue
        matched_eq = False
        for flag in _SECRET_FLAG_NAMES:
            if lower.startswith(flag + "="):
                out.append(f"{arg.split('=', 1)[0]}=<REDACTED>")
                matched_eq = True
                break
        if matched_eq:
            continue
        cleaned = redact_secrets(arg, extra_secrets=extra_secrets)
        if len(cleaned) > max_arg_chars:
            digest = _sha256_bytes(arg.encode("utf-8", errors="replace"))[:12]
            out.append(f"<arg len={len(arg)} sha256={digest}>")
        else:
            out.append(cleaned)
    return tuple(out)


def sanitize_checkpoint_data(value: Any, *, extra_secrets: Sequence[str] = ()) -> Any:
    """Recursively scrub secrets from checkpoint payloads without altering hashes or counters."""
    if isinstance(value, str):
        return redact_secrets(value, extra_secrets=extra_secrets)
    if isinstance(value, Mapping):
        clean: dict[str, Any] = {}
        for k, v in value.items():
            key_str = str(k)
            if _SENSITIVE_KEY_RE.search(key_str) and not key_str.endswith("_sha256"):
                clean[key_str] = "<REDACTED>"
            else:
                clean[key_str] = sanitize_checkpoint_data(v, extra_secrets=extra_secrets)
        return clean
    if isinstance(value, list):
        return [sanitize_checkpoint_data(item, extra_secrets=extra_secrets) for item in value]
    if isinstance(value, tuple):
        return [sanitize_checkpoint_data(item, extra_secrets=extra_secrets) for item in value]
    return value


def assert_not_banned_model(model: str) -> None:
    """Reject deprecated models and unsupported engineering routes before live calls."""
    if not isinstance(model, str) or not model.strip():
        raise AdapterPolicyError("model identifier must be a non-empty string")
    raw = model.strip()
    if _BANNED_CARBON_RE.search(raw):
        raise BannedModelError(
            f"Policy violation (D-76): deprecated/banned model 'gemini-4-carbon' is rejected fail-closed ({raw!r})"
        )
    if _ENGINEERING_ZCODE_RE.search(raw):
        raise BannedModelError(
            "Unconfigured engineering provider 'zcode' is unsupported on live science adapters "
            f"({raw!r})"
        )


def validate_live_model_policy(
    *,
    provider: str,
    model: str,
    reasoning_level: str,
    role: str,
    third_family_referee: bool = False,
) -> tuple[str, str]:
    """Validate D-76 live model, provider, reasoning level, and role separation."""
    if not isinstance(provider, str) or not provider.strip():
        raise AdapterPolicyError("provider must be a non-empty string")
    assert_not_banned_model(provider)
    assert_not_banned_model(model)

    prov = provider.strip().lower()
    raw_model = model.strip()
    lower_model = raw_model.lower()
    if "/" in lower_model:
        prefix, bare = lower_model.split("/", 1)
    else:
        prefix, bare = None, lower_model

    if not isinstance(reasoning_level, str) or not reasoning_level.strip():
        raise AdapterPolicyError("reasoning_level must be a non-empty string")
    effort = reasoning_level.strip().lower()

    if not isinstance(role, str) or not role.strip():
        raise AdapterPolicyError("role must be a non-empty string")
    norm_role = role.strip().lower()

    if prov == "openai":
        if prefix is not None and prefix != "openai":
            raise AdapterPolicyError(f"Provider prefix {prefix!r} does not match 'openai' in {raw_model!r}")
        if bare != MODEL_OPENAI_ASTRA:
            raise AdapterPolicyError(f"OpenAI live adapter requires {MODEL_OPENAI_ASTRA!r}, got {raw_model!r}")
        if effort != "high":
            raise AdapterPolicyError(f"OpenAI {MODEL_OPENAI_ASTRA!r} requires reasoning_level='high', got {reasoning_level!r}")
        if norm_role not in ASTRA_ALLOWED_ROLES:
            raise AdapterPolicyError(f"Role {role!r} is not permitted for OpenAI {MODEL_OPENAI_ASTRA!r}")
        return "openai", bare

    if prov == "google":
        if prefix is not None and prefix != "google":
            raise AdapterPolicyError(f"Provider prefix {prefix!r} does not match 'google' in {raw_model!r}")
        if bare != MODEL_GOOGLE_NEON:
            raise AdapterPolicyError(f"Google live adapter requires {MODEL_GOOGLE_NEON!r}, got {raw_model!r}")
        if effort not in {"high", "xhigh"}:
            raise AdapterPolicyError(
                f"Google {MODEL_GOOGLE_NEON!r} requires reasoning_level in {{'high', 'xhigh'}}, got {reasoning_level!r}"
            )
        if norm_role not in NEON_ALLOWED_ROLES:
            raise AdapterPolicyError(f"Role {role!r} is not permitted for Google {MODEL_GOOGLE_NEON!r}")
        return "google", bare

    if prov == "anthropic":
        if prefix is not None and prefix != "anthropic":
            raise AdapterPolicyError(f"Provider prefix {prefix!r} does not match 'anthropic' in {raw_model!r}")
        if bare != MODEL_ANTHROPIC_OPUS:
            raise AdapterPolicyError(f"Anthropic live adapter requires {MODEL_ANTHROPIC_OPUS!r}, got {raw_model!r}")
        if effort != "high":
            raise AdapterPolicyError(f"Anthropic {MODEL_ANTHROPIC_OPUS!r} requires reasoning_level='high', got {reasoning_level!r}")
        if norm_role not in OPUS_ALLOWED_ROLES or third_family_referee is not True:
            raise AdapterPolicyError(
                f"Anthropic {MODEL_ANTHROPIC_OPUS!r} is strictly reserved as the 3rd independent "
                f"family referee/arbiter (third_family_referee=True, role in {sorted(OPUS_ALLOWED_ROLES)}), "
                f"got role={role!r}, third_family_referee={third_family_referee!r}"
            )
        return "anthropic", bare

    raise AdapterPolicyError(f"Unsupported live provider {provider!r} under D-76")


@dataclasses.dataclass(frozen=True)
class SubprocessCapture:
    """Bounded subprocess execution capture with redacted argv and raw byte digests."""

    argv: tuple[str, ...]
    returncode: int
    stdout: str
    stderr: str
    stdout_sha256: str
    stderr_sha256: str
    elapsed_sec: float
    output_bytes: int


CommandRunnerFn = Callable[..., SubprocessCapture]


def run_isolated_subprocess(
    argv: Sequence[str],
    *,
    cwd: Path,
    timeout_sec: float,
    max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
    stdin: str = "",
    scratch: Path | None = None,
    env: Mapping[str, str] | None = None,
) -> SubprocessCapture:
    """Run a shell-free command with process-group isolation, timeout, and output byte cap."""
    timeout_val = _validate_positive_timeout(timeout_sec)
    cap_bytes = _validate_max_output_bytes(max_output_bytes)
    if not argv or isinstance(argv, (str, bytes)) or not all(isinstance(a, str) and a != "" for a in argv):
        raise ValueError("expected a non-empty sequence of non-empty string arguments")
    cwd_path = Path(cwd).resolve()
    if not cwd_path.is_dir():
        raise ValueError(f"working directory does not exist: {cwd_path}")

    scratch_dir = (scratch or (STATE / "tmp")).expanduser().resolve()
    scratch_dir.mkdir(parents=True, exist_ok=True, mode=0o700)

    proc_env = {**os.environ, "TMPDIR": str(scratch_dir), "TEMP": str(scratch_dir), "TMP": str(scratch_dir)}
    if env is not None:
        proc_env.update({str(k): str(v) for k, v in env.items()})

    redacted_argv = sanitize_argv_for_log(argv)
    start = time.monotonic()
    end = start + timeout_val
    out, err = bytearray(), bytearray()

    exe = argv[0]
    if os.path.sep in exe:
        if not Path(exe).is_file():
            raise AdapterUnavailableError(f"executable not found: {exe!r}")
    elif shutil.which(exe, path=proc_env.get("PATH")) is None:
        raise AdapterUnavailableError(f"executable not found: {exe!r}")

    timeout_bin = shutil.which("timeout")
    if timeout_bin is not None:
        guarded: list[str] = [timeout_bin, "--signal=KILL", "--", f"{timeout_val + 0.1:.6f}s", *argv]
    else:
        guarded = list(argv)

    with tempfile.TemporaryFile(dir=scratch_dir) as input_file:
        if stdin:
            input_file.write(stdin.encode("utf-8"))
            input_file.seek(0)
        try:
            proc = subprocess.Popen(
                guarded,
                cwd=cwd_path,
                env=proc_env,
                stdin=input_file,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                start_new_session=True,
            )
        except FileNotFoundError as exc:
            raise AdapterUnavailableError(f"executable not found: {argv[0]!r}") from exc
        if proc.stdout is None or proc.stderr is None:
            raise LiveAdapterError("isolated subprocess failed to open stdout/stderr pipes")
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stdout, selectors.EVENT_READ, out)
                sel.register(proc.stderr, selectors.EVENT_READ, err)
                while sel.get_map():
                    remaining = end - time.monotonic()
                    if remaining <= 0:
                        raise AdapterTimeoutError(
                            f"isolated command timed out after {timeout_val:.3f}s: {redacted_argv[0]}",
                            timeout_sec=timeout_val,
                            stdout_sha256=_sha256_bytes(bytes(out)),
                            stderr_sha256=_sha256_bytes(bytes(err)),
                        )
                    for key, _ in sel.select(remaining):
                        block = os.read(key.fd, 65536)
                        if block:
                            key.data.extend(block)
                            if len(out) + len(err) > cap_bytes:
                                raise AdapterOutputLimitError(
                                    f"isolated command output exceeded byte ceiling ({len(out) + len(err)} > {cap_bytes})"
                                )
                        else:
                            sel.unregister(key.fd)
                remaining = max(0.0, end - time.monotonic())
                try:
                    code = proc.wait(timeout=remaining)
                except subprocess.TimeoutExpired as exc:
                    raise AdapterTimeoutError(
                        f"isolated command wait timed out after {timeout_val:.3f}s: {redacted_argv[0]}",
                        timeout_sec=timeout_val,
                        stdout_sha256=_sha256_bytes(bytes(out)),
                        stderr_sha256=_sha256_bytes(bytes(err)),
                    ) from exc
            out_bytes = bytes(out)
            err_bytes = bytes(err)
            return SubprocessCapture(
                argv=redacted_argv,
                returncode=code,
                stdout=out_bytes.decode("utf-8", errors="replace"),
                stderr=err_bytes.decode("utf-8", errors="replace"),
                stdout_sha256=_sha256_bytes(out_bytes),
                stderr_sha256=_sha256_bytes(err_bytes),
                elapsed_sec=round(time.monotonic() - start, 6),
                output_bytes=len(out_bytes) + len(err_bytes),
            )
        finally:
            with contextlib.suppress(ProcessLookupError, PermissionError):
                os.killpg(proc.pid, signal.SIGKILL)
            with contextlib.suppress(OSError):
                proc.stdout.close()
            with contextlib.suppress(OSError):
                proc.stderr.close()
            with contextlib.suppress(subprocess.TimeoutExpired, OSError):
                proc.wait(timeout=0.5)


@dataclasses.dataclass(frozen=True)
class ProviderRequest:
    """Strict typed request passed into any live provider adapter."""

    role: str
    prompt: str
    system_prompt: str = ""
    timeout_sec: float = DEFAULT_TIMEOUT_SEC
    max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES
    max_tokens: int = 4096
    reasoning_level: str | None = None
    grounded_search: bool = False
    third_family_referee: bool = False

    def __post_init__(self) -> None:
        if not isinstance(self.role, str) or not self.role.strip():
            raise ValueError("ProviderRequest.role must be a non-empty string")
        if not isinstance(self.prompt, str) or not self.prompt.strip():
            raise ValueError("ProviderRequest.prompt must be a non-empty string")
        _validate_positive_timeout(self.timeout_sec)
        _validate_max_output_bytes(self.max_output_bytes)
        if isinstance(self.max_tokens, bool) or not isinstance(self.max_tokens, int) or self.max_tokens < 1:
            raise ValueError(f"invalid max_tokens: {self.max_tokens!r}")


@dataclasses.dataclass(frozen=True)
class ProviderResponse:
    """Strict typed response emitted by any live provider adapter."""

    provider: str
    family: str
    model: str
    reasoning_level: str
    role: str
    transport: str
    text: str
    stdout_sha256: str
    stderr_sha256: str
    exit_code: int
    elapsed_sec: float
    grounded_search: bool = False
    estimated_tokens: int = 0
    redacted_command: tuple[str, ...] = ()

    def to_checkpoint_record(self) -> dict[str, Any]:
        """Return a compact, secret-free dictionary safe to persist in checkpoint.json."""
        return sanitize_checkpoint_data(
            {
                "provider": self.provider,
                "family": self.family,
                "model": self.model,
                "reasoning_level": self.reasoning_level,
                "role": self.role,
                "transport": self.transport,
                "stdout_sha256": self.stdout_sha256,
                "stderr_sha256": self.stderr_sha256,
                "exit_code": self.exit_code,
                "elapsed_sec": self.elapsed_sec,
                "grounded_search": bool(self.grounded_search),
                "estimated_tokens": self.estimated_tokens,
                "redacted_command": list(self.redacted_command),
            }
        )


class LiveProviderAdapter(Protocol):
    provider: str
    family: str
    model: str

    def invoke(
        self,
        request: ProviderRequest,
        *,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse: ...


def _estimate_tokens(prompt: str, output: str) -> int:
    return max(1, (len(prompt) + len(output)) // 4)


def _extract_sdk_text(response: Any, label: str) -> str:
    if isinstance(response, str) and response.strip():
        return response
    for attr in ("output_text", "text"):
        val = getattr(response, attr, None)
        if isinstance(val, str) and val.strip():
            return val
    content = getattr(response, "content", None)
    if isinstance(content, (list, tuple)):
        parts: list[str] = []
        for item in content:
            if isinstance(item, str) and item.strip():
                parts.append(item)
            elif isinstance(item, Mapping) and isinstance(item.get("text"), str):
                parts.append(item["text"])
            else:
                text_val = getattr(item, "text", None)
                if isinstance(text_val, str) and text_val.strip():
                    parts.append(text_val)
        joined = "\n".join(parts).strip()
        if joined:
            return joined
    raise LiveAdapterError(f"{label} returned empty response text")


class _AstraRefereeClientBridge:
    """Adapter bridge satisfying engine.referee_panel.OpenAIReviewClient's client protocol."""

    def __init__(self, adapter: PiAstraAdapter, *, timeout_sec: float) -> None:
        self._adapter = adapter
        self._timeout_sec = max(DEFAULT_TIMEOUT_SEC, _validate_positive_timeout(timeout_sec))
        self.responses = self

    def create(
        self,
        *,
        model: str,
        input: str,  # noqa: A002 - matches OpenAI Responses API parameter name
        reasoning: Mapping[str, Any] | None = None,
        timeout: float | None = None,
    ) -> Any:
        effort = str((reasoning or {}).get("effort", self._adapter.reasoning_level))
        validate_live_model_policy(
            provider="openai",
            model=model,
            reasoning_level=effort,
            role="live_3family_referee",
        )
        req = ProviderRequest(
            role="live_3family_referee",
            prompt=input,
            reasoning_level=effort,
            timeout_sec=min(self._timeout_sec, float(timeout)) if timeout is not None else self._timeout_sec,
        )
        resp = self._adapter.invoke(req)
        return type("AstraRefereeResp", (), {"output_text": resp.text})()


class PiAstraAdapter:
    """OpenAI gpt-6.3-astra (high) subprocess runner via ``pi`` CLI."""

    provider = "openai"
    family = "openai"

    def __init__(
        self,
        *,
        model: str = MODEL_OPENAI_ASTRA,
        reasoning_level: str = "high",
        pi_bin: str = "pi",
        command_runner: CommandRunnerFn | None = None,
        cwd: Path | None = None,
    ) -> None:
        _, bare = validate_live_model_policy(
            provider="openai",
            model=model,
            reasoning_level=reasoning_level,
            role="conjecture_propose",
        )
        self.model = bare
        self.reasoning_level = reasoning_level.strip().lower()
        self.pi_bin = pi_bin
        self._command_runner = command_runner or run_isolated_subprocess
        self._default_cwd = (cwd or REPO).resolve()

    def build_argv(self, request: ProviderRequest, prompt_arg: str) -> list[str]:
        effort = (request.reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="openai",
            model=self.model,
            reasoning_level=effort,
            role=request.role,
        )
        argv = [
            self.pi_bin,
            "--print",
            "--no-session",
            "--no-tools",
            "--no-extensions",
            "--no-mcp",
            "--no-skills",
            "--no-context-files",
            "--provider",
            "openai",
            "--model",
            self.model,
            "--thinking",
            effort,
            "--mode",
            "text",
        ]
        if request.system_prompt.strip():
            argv.extend(["--system-prompt", request.system_prompt])
        argv.extend(["--", prompt_arg])
        return argv

    def invoke(
        self,
        request: ProviderRequest,
        *,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        effort = (request.reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="openai",
            model=self.model,
            reasoning_level=effort,
            role=request.role,
        )
        run_cwd = (cwd or self._default_cwd).resolve()
        scratch_dir = (scratch or (STATE / "tmp")).expanduser().resolve()
        prompt_bytes = request.prompt.encode("utf-8")
        tmp_prompt_path: Path | None = None
        try:
            if len(prompt_bytes) > 65536:
                scratch_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
                with tempfile.NamedTemporaryFile(
                    mode="wb", prefix="astra-prompt-", suffix=".txt", dir=scratch_dir, delete=False
                ) as handle:
                    handle.write(prompt_bytes)
                    tmp_prompt_path = Path(handle.name)
                prompt_arg = f"@{tmp_prompt_path}"
            else:
                prompt_arg = request.prompt
            argv = self.build_argv(request, prompt_arg)
            capture = self._command_runner(
                argv,
                cwd=run_cwd,
                timeout_sec=request.timeout_sec,
                max_output_bytes=request.max_output_bytes,
                stdin="",
                scratch=scratch_dir,
            )
        finally:
            if tmp_prompt_path is not None:
                tmp_prompt_path.unlink(missing_ok=True)

        if capture.returncode != 0:
            safe_err = redact_secrets(capture.stderr.strip()[:400])
            raise LiveAdapterError(
                f"pi Astra invocation failed (exit={capture.returncode}, role={request.role}): {safe_err}"
            )
        if not capture.stdout.strip():
            raise LiveAdapterError(f"pi Astra invocation returned empty output (role={request.role})")
        return ProviderResponse(
            provider=self.provider,
            family=self.family,
            model=self.model,
            reasoning_level=effort,
            role=request.role,
            transport="pi_cli",
            text=capture.stdout,
            stdout_sha256=capture.stdout_sha256,
            stderr_sha256=capture.stderr_sha256,
            exit_code=capture.returncode,
            elapsed_sec=capture.elapsed_sec,
            grounded_search=False,
            estimated_tokens=_estimate_tokens(request.prompt, capture.stdout),
            redacted_command=sanitize_argv_for_log(capture.argv),
        )

    def propose_conjecture(
        self,
        prompt: str,
        *,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="conjecture_propose",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=self.reasoning_level,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def synthesize_lean_proof(
        self,
        prompt: str,
        *,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="lean_proof_synthesis",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=self.reasoning_level,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def synthesize_benchmark(
        self,
        prompt: str,
        *,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="benchmark_synthesis",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=self.reasoning_level,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def as_referee_client(self, *, timeout_sec: float = DEFAULT_TIMEOUT_SEC) -> _AstraRefereeClientBridge:
        return _AstraRefereeClientBridge(self, timeout_sec=timeout_sec)


class _NeonRefereeClientBridge:
    """Adapter bridge satisfying engine.referee_panel.GeminiReviewClient's client protocol."""

    def __init__(self, adapter: NeonAdapter, *, timeout_sec: float) -> None:
        self._adapter = adapter
        self._timeout_sec = max(DEFAULT_TIMEOUT_SEC, _validate_positive_timeout(timeout_sec))
        self.models = self

    def generate_content(self, *, model: str, contents: Any, config: Mapping[str, Any] | None = None) -> Any:
        cfg = dict(config or {})
        thinking = cfg.get("thinking_config")
        effort = (
            str(thinking.get("thinking_level", self._adapter.reasoning_level))
            if isinstance(thinking, Mapping)
            else self._adapter.reasoning_level
        )
        validate_live_model_policy(
            provider="google",
            model=model,
            reasoning_level=effort,
            role="live_3family_referee",
        )
        tools = cfg.get("tools")
        grounded = isinstance(tools, (list, tuple)) and any(
            isinstance(item, Mapping) and "google_search" in item for item in tools
        )
        timeout_val = float(cfg.get("timeout", self._timeout_sec))
        if isinstance(contents, list):
            # Multimodal PDF VLM audit: forward directly via Gemini API client when available.
            text = self._adapter.invoke_multimodal(
                contents=contents,
                reasoning_level=effort,
                timeout_sec=min(self._timeout_sec, timeout_val),
                max_output_bytes=DEFAULT_MAX_OUTPUT_BYTES,
            )
            return type("NeonRefereeResp", (), {"text": text})()
        req = ProviderRequest(
            role="live_3family_referee",
            prompt=str(contents),
            reasoning_level=effort,
            grounded_search=grounded,
            timeout_sec=min(self._timeout_sec, timeout_val),
        )
        resp = self._adapter.invoke(req)
        return type("NeonRefereeResp", (), {"text": resp.text})()


class NeonAdapter:
    """Google gemini-4-neon (high/xhigh) runner via ``agy`` CLI or Gemini API."""

    provider = "google"
    family = "google"

    def __init__(
        self,
        *,
        model: str = MODEL_GOOGLE_NEON,
        reasoning_level: str = "high",
        backend: str = "agy",
        agy_bin: str = "agy",
        command_runner: CommandRunnerFn | None = None,
        api_client: Any = None,
        api_key: str | None = None,
        cwd: Path | None = None,
    ) -> None:
        _, bare = validate_live_model_policy(
            provider="google",
            model=model,
            reasoning_level=reasoning_level,
            role="literature_novelty_check",
        )
        norm_backend = backend.strip().lower()
        if norm_backend not in {"agy", "gemini_api"}:
            raise ValueError(f"unsupported Neon backend {backend!r}; expected 'agy' or 'gemini_api'")
        self.model = bare
        self.reasoning_level = reasoning_level.strip().lower()
        self.backend = norm_backend
        self.agy_bin = agy_bin
        self._command_runner = command_runner or run_isolated_subprocess
        self._api_client = api_client
        self._api_key = api_key
        self._default_cwd = (cwd or REPO).resolve()

    def _resolve_gemini_sdk_client(self) -> Any:
        if self._api_client is not None:
            return self._api_client
        key = (
            self._api_key
            if self._api_key is not None
            else (os.environ.get("GEMINI_API_KEY") or os.environ.get("GOOGLE_API_KEY") or "")
        ).strip()
        if not key:
            raise AdapterUnavailableError(
                "GEMINI_API_KEY missing; live Google gemini-4-neon API execution is fail-closed"
            )
        try:
            from google import genai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise AdapterUnavailableError(
                "google-genai SDK is required for live Google gemini-4-neon API execution"
            ) from exc
        self._api_client = genai.Client(api_key=key)
        return self._api_client

    def build_agy_argv(self, request: ProviderRequest) -> list[str]:
        effort = (request.reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="google",
            model=self.model,
            reasoning_level=effort,
            role=request.role,
        )
        prompt_parts: list[str] = []
        if request.system_prompt.strip():
            prompt_parts.append(request.system_prompt.strip())
        if request.grounded_search:
            prompt_parts.append("Use grounded web/literature verification and cite exact sources.")
        prompt_parts.append(request.prompt)
        full_prompt = "\n\n".join(prompt_parts)
        return [
            self.agy_bin,
            "--print",
            "--model",
            self.model,
            "--effort",
            effort,
            "--output-format",
            "text",
            "--disable-slash-commands",
            "--print-timeout",
            f"{max(1, math.ceil(request.timeout_sec))}s",
            "--",
            full_prompt,
        ]

    def invoke_multimodal(
        self,
        *,
        contents: Sequence[Any],
        reasoning_level: str | None = None,
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
    ) -> str:
        effort = (reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="google",
            model=self.model,
            reasoning_level=effort,
            role="live_3family_referee",
        )
        _validate_positive_timeout(timeout_sec)
        cap = _validate_max_output_bytes(max_output_bytes)
        client = self._resolve_gemini_sdk_client()
        models = getattr(client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise LiveAdapterError("Gemini API client lacks models.generate_content")
        try:
            response = models.generate_content(
                model=self.model,
                contents=list(contents),
                config={
                    "timeout": timeout_sec,
                    "thinking_config": {"thinking_level": effort},
                },
            )
        except Exception as exc:
            raise LiveAdapterError(f"Gemini multimodal audit failed: {redact_secrets(str(exc))}") from exc
        text = _extract_sdk_text(response, "Gemini multimodal")
        if len(text.encode("utf-8")) > cap:
            raise AdapterOutputLimitError("Gemini multimodal response exceeded output byte ceiling")
        return text

    def invoke(
        self,
        request: ProviderRequest,
        *,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        effort = (request.reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="google",
            model=self.model,
            reasoning_level=effort,
            role=request.role,
        )
        if self.backend == "agy":
            argv = self.build_agy_argv(request)
            run_cwd = (cwd or self._default_cwd).resolve()
            capture = self._command_runner(
                argv,
                cwd=run_cwd,
                timeout_sec=request.timeout_sec,
                max_output_bytes=request.max_output_bytes,
                stdin="",
                scratch=scratch,
            )
            if capture.returncode != 0:
                safe_err = redact_secrets(capture.stderr.strip()[:400])
                raise LiveAdapterError(
                    f"agy Neon invocation failed (exit={capture.returncode}, role={request.role}): {safe_err}"
                )
            if not capture.stdout.strip():
                raise LiveAdapterError(f"agy Neon invocation returned empty output (role={request.role})")
            return ProviderResponse(
                provider=self.provider,
                family=self.family,
                model=self.model,
                reasoning_level=effort,
                role=request.role,
                transport="agy_cli",
                text=capture.stdout,
                stdout_sha256=capture.stdout_sha256,
                stderr_sha256=capture.stderr_sha256,
                exit_code=capture.returncode,
                elapsed_sec=capture.elapsed_sec,
                grounded_search=bool(request.grounded_search),
                estimated_tokens=_estimate_tokens(request.prompt, capture.stdout),
                redacted_command=sanitize_argv_for_log(capture.argv),
            )

        # Gemini API transport
        client = self._resolve_gemini_sdk_client()
        models = getattr(client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise LiveAdapterError("Gemini API client lacks models.generate_content")
        prompt_text = (
            f"{request.system_prompt.strip()}\n\n{request.prompt}"
            if request.system_prompt.strip()
            else request.prompt
        )
        config: dict[str, Any] = {
            "timeout": request.timeout_sec,
            "thinking_config": {"thinking_level": effort},
        }
        if request.grounded_search:
            config["tools"] = [{"google_search": {}}]
        start = time.monotonic()
        try:
            raw_resp = models.generate_content(
                model=self.model,
                contents=prompt_text,
                config=config,
            )
        except TimeoutError as exc:
            raise AdapterTimeoutError(
                f"Gemini API request timed out after {request.timeout_sec:.3f}s",
                timeout_sec=request.timeout_sec,
            ) from exc
        except Exception as exc:
            raise LiveAdapterError(f"Gemini API call failed: {redact_secrets(str(exc))}") from exc
        elapsed = round(time.monotonic() - start, 6)
        text = _extract_sdk_text(raw_resp, "Gemini API")
        out_bytes = text.encode("utf-8")
        if len(out_bytes) > request.max_output_bytes:
            raise AdapterOutputLimitError(
                f"Gemini API response exceeded byte ceiling ({len(out_bytes)} > {request.max_output_bytes})"
            )
        return ProviderResponse(
            provider=self.provider,
            family=self.family,
            model=self.model,
            reasoning_level=effort,
            role=request.role,
            transport="gemini_api",
            text=text,
            stdout_sha256=_sha256_bytes(out_bytes),
            stderr_sha256=_sha256_bytes(b""),
            exit_code=0,
            elapsed_sec=elapsed,
            grounded_search=bool(request.grounded_search),
            estimated_tokens=_estimate_tokens(prompt_text, text),
            redacted_command=("gemini_api", self.model, f"effort={effort}"),
        )

    def check_literature_novelty(
        self,
        prompt: str,
        *,
        grounded_search: bool = True,
        reasoning_level: str | None = None,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="literature_novelty_check",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=reasoning_level or self.reasoning_level,
                grounded_search=grounded_search,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def run_formalist_audit(
        self,
        prompt: str,
        *,
        reasoning_level: str | None = None,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="formalist_audit",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=reasoning_level or self.reasoning_level,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def verify_lean_latex_parity(
        self,
        prompt: str,
        *,
        reasoning_level: str | None = None,
        system_prompt: str = "",
        timeout_sec: float = DEFAULT_TIMEOUT_SEC,
        max_output_bytes: int = DEFAULT_MAX_OUTPUT_BYTES,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        return self.invoke(
            ProviderRequest(
                role="lean_latex_parity",
                prompt=prompt,
                system_prompt=system_prompt,
                timeout_sec=timeout_sec,
                max_output_bytes=max_output_bytes,
                reasoning_level=reasoning_level or self.reasoning_level,
            ),
            cwd=cwd,
            scratch=scratch,
        )

    def as_referee_client(self, *, timeout_sec: float = DEFAULT_TIMEOUT_SEC) -> _NeonRefereeClientBridge:
        return _NeonRefereeClientBridge(self, timeout_sec=timeout_sec)


class _OpusRefereeClientBridge:
    """Adapter bridge satisfying engine.referee_panel.AnthropicReviewClient's client protocol."""

    def __init__(self, adapter: OpusArbiterAdapter, *, timeout_sec: float) -> None:
        self._adapter = adapter
        self._timeout_sec = max(DEFAULT_TIMEOUT_SEC, _validate_positive_timeout(timeout_sec))
        self.messages = self

    def create(
        self,
        *,
        model: str,
        max_tokens: int,
        messages: Sequence[Mapping[str, Any]],
        timeout: float | None = None,
    ) -> Any:
        validate_live_model_policy(
            provider="anthropic",
            model=model,
            reasoning_level=self._adapter.reasoning_level,
            role="live_3family_referee",
            third_family_referee=True,
        )
        prompt = "\n\n".join(str(m.get("content", "")) for m in messages if isinstance(m, Mapping)).strip()
        req = ProviderRequest(
            role="live_3family_referee",
            prompt=prompt,
            max_tokens=int(max_tokens),
            reasoning_level=self._adapter.reasoning_level,
            timeout_sec=min(self._timeout_sec, float(timeout)) if timeout is not None else self._timeout_sec,
            third_family_referee=True,
        )
        resp = self._adapter.invoke(req)
        block = type("OpusContentBlock", (), {"text": resp.text})()
        return type("OpusRefereeResp", (), {"content": [block]})()


class OpusArbiterAdapter:
    """Anthropic claude-opus-5.5 (high) strictly for 3rd-family live_3family referee/arbiter."""

    provider = "anthropic"
    family = "anthropic"

    def __init__(
        self,
        *,
        model: str = MODEL_ANTHROPIC_OPUS,
        reasoning_level: str = "high",
        api_client: Any = None,
        api_key: str | None = None,
    ) -> None:
        _, bare = validate_live_model_policy(
            provider="anthropic",
            model=model,
            reasoning_level=reasoning_level,
            role="live_3family_referee",
            third_family_referee=True,
        )
        self.model = bare
        self.reasoning_level = reasoning_level.strip().lower()
        self._api_client = api_client
        self._api_key = api_key

    def _resolve_anthropic_client(self) -> Any:
        if self._api_client is not None:
            return self._api_client
        key = (
            self._api_key
            if self._api_key is not None
            else os.environ.get("ANTHROPIC_API_KEY", "")
        ).strip()
        if not key:
            raise AdapterUnavailableError(
                "ANTHROPIC_API_KEY missing; live 3rd-family Anthropic claude-opus-5.5 arbiter is fail-closed"
            )
        try:
            import anthropic  # type: ignore[import-not-found]
        except ImportError as exc:
            raise AdapterUnavailableError(
                "anthropic SDK is required for live 3rd-family Anthropic claude-opus-5.5 arbiter"
            ) from exc
        self._api_client = anthropic.Anthropic(api_key=key)
        return self._api_client

    def invoke(
        self,
        request: ProviderRequest,
        *,
        cwd: Path | None = None,
        scratch: Path | None = None,
    ) -> ProviderResponse:
        del cwd, scratch
        effort = (request.reasoning_level or self.reasoning_level).strip().lower()
        validate_live_model_policy(
            provider="anthropic",
            model=self.model,
            reasoning_level=effort,
            role=request.role,
            third_family_referee=request.third_family_referee,
        )
        client = self._resolve_anthropic_client()
        messages_api = getattr(client, "messages", None)
        if messages_api is None or not hasattr(messages_api, "create"):
            raise LiveAdapterError("Anthropic API client lacks messages.create")
        prompt_text = (
            f"{request.system_prompt.strip()}\n\n{request.prompt}"
            if request.system_prompt.strip()
            else request.prompt
        )
        start = time.monotonic()
        try:
            raw_resp = messages_api.create(
                model=self.model,
                max_tokens=request.max_tokens,
                messages=[{"role": "user", "content": prompt_text}],
                timeout=request.timeout_sec,
            )
        except TimeoutError as exc:
            raise AdapterTimeoutError(
                f"Anthropic API request timed out after {request.timeout_sec:.3f}s",
                timeout_sec=request.timeout_sec,
            ) from exc
        except Exception as exc:
            raise LiveAdapterError(f"Anthropic API call failed: {redact_secrets(str(exc))}") from exc
        elapsed = round(time.monotonic() - start, 6)
        text = _extract_sdk_text(raw_resp, "Anthropic API")
        out_bytes = text.encode("utf-8")
        if len(out_bytes) > request.max_output_bytes:
            raise AdapterOutputLimitError(
                f"Anthropic API response exceeded byte ceiling ({len(out_bytes)} > {request.max_output_bytes})"
            )
        return ProviderResponse(
            provider=self.provider,
            family=self.family,
            model=self.model,
            reasoning_level=effort,
            role=request.role,
            transport="anthropic_api",
            text=text,
            stdout_sha256=_sha256_bytes(out_bytes),
            stderr_sha256=_sha256_bytes(b""),
            exit_code=0,
            elapsed_sec=elapsed,
            grounded_search=False,
            estimated_tokens=_estimate_tokens(prompt_text, text),
            redacted_command=("anthropic_api", self.model, f"effort={effort}"),
        )

    def as_referee_client(self, *, timeout_sec: float = DEFAULT_TIMEOUT_SEC) -> _OpusRefereeClientBridge:
        return _OpusRefereeClientBridge(self, timeout_sec=timeout_sec)


@dataclasses.dataclass(frozen=True)
class LiveAdapterBundle:
    """Validated bundle of independent heavy-math and 3-family referee adapters."""

    astra: PiAstraAdapter
    neon: NeonAdapter
    opus: OpusArbiterAdapter | None = None

    def __post_init__(self) -> None:
        if not isinstance(self.astra, PiAstraAdapter):
            raise AdapterPolicyError("LiveAdapterBundle.astra must be a PiAstraAdapter")
        if not isinstance(self.neon, NeonAdapter):
            raise AdapterPolicyError("LiveAdapterBundle.neon must be a NeonAdapter")
        if self.opus is not None and not isinstance(self.opus, OpusArbiterAdapter):
            raise AdapterPolicyError("LiveAdapterBundle.opus must be an OpusArbiterAdapter or None")
        families = [self.astra.family, self.neon.family]
        if self.opus is not None:
            families.append(self.opus.family)
        if len(set(families)) != len(families):
            raise AdapterPolicyError(f"LiveAdapterBundle requires distinct model families, got {families!r}")
