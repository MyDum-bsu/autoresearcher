"""Stage 5 adversarial referee panel (D-76 zero-mock 3-family gate).

Offline deterministic checks always run first and consume zero tokens, emitting
``REJECT`` on blocking violations or ``NEEDS_LIVE_REFEREE`` otherwise (never
``ACCEPT``). Live ``live_3family`` review executes Google ``gemini-4-neon``
(with ``grounded_search=True``), OpenAI ``gpt-6.2-astra``, and Anthropic
``claude-opus-5.5`` (reserved strictly as the 3rd independent referee family),
plus Gemini VLM PDF audit, bounded by a EUR 3/day aggregate ledger.
Deprecated ``gemini-4-carbon`` is rejected fail-closed.
"""

from __future__ import annotations

import argparse
import base64
import dataclasses
import hashlib
import hmac
import json
import math
import os
import re
import sys
from fractions import Fraction
from pathlib import Path
from typing import Any, Iterable, Mapping

from engine.anti_toy_gate import evaluate_anti_toy
from engine.certificates import make_certificate, verify_certificate
from engine.dossier_builder import (
    _load_lean_declarations,
    anchor_lint,
    manuscript_hygiene_lint,
)

try:
    from pypdf import PdfReader
except ImportError:  # pragma: no cover - repository dependency is expected.
    PdfReader = None  # type: ignore[assignment]

DEFAULT_FORMALIST_MODEL = "gemini-4-neon"
DEFAULT_EDITOR_MODEL = "gemini-4-neon"
DEFAULT_VLM_MODEL = "gemini-4-neon"
DEFAULT_GOOGLE_REFEREE_MODEL = "gemini-4-neon"
DEFAULT_OPENAI_REFEREE_MODEL = "gpt-6.2-astra"
DEFAULT_ANTHROPIC_REFEREE_MODEL = "claude-opus-5.5"
DEFAULT_REVIEW_TIMEOUT_SEC = 120.0
HARD_DAILY_BUDGET_EUR = 3.0
MIN_LIVE_CRITIQUE_CHARS = 200
MIN_VENUE_SCORE = 8.0
MAX_VENUE_SCORE = 10.0

MODE_OFFLINE = "offline_deterministic"
MODE_LIVE_3FAMILY = "live_3family"
VALID_DECISIONS = frozenset({"ACCEPT", "REJECT", "NEEDS_LIVE_REFEREE"})
REQUIRED_3FAMILY_MODELS: dict[str, str] = {
    "google": DEFAULT_GOOGLE_REFEREE_MODEL,
    "openai": DEFAULT_OPENAI_REFEREE_MODEL,
    "anthropic": DEFAULT_ANTHROPIC_REFEREE_MODEL,
}

CANONICAL_TAXONOMY_TERMS = (
    "exact_reformulation",
    "policy_class_exactness",
    "ldr_sparsity",
    "feasibility_and_stability",
)
BLOCKING_SEVERITIES = frozenset({"P0", "P1"})
LATEX_HYGIENE_RE = re.compile(
    r"undefined (?:references|citations)|Citation .* undefined|Reference .* undefined",
    re.IGNORECASE,
)
PLACEHOLDER_RE = re.compile(r"\b(?:TODO|FIXME|placeholder|replace this example|replace with measured evidence)\b", re.IGNORECASE)
LEAN_EVIDENCE_RE = re.compile(r"lean:([A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)+)")
_BANNED_CARBON_RE = re.compile(r"gemini-4-carbon", re.IGNORECASE)
_VENUE_SCORE_RE = re.compile(
    r"^\s*VENUE_SCORE\s*:\s*([0-9]+(?:\.[0-9]+)?)(?:\s*/\s*10(?:\.0+)?)?\s*$",
    re.IGNORECASE,
)
_STRICT_FINDING_RE = re.compile(r"^(P0|P1|P2)\s+([A-Za-z0-9_.-]+)\s*:\s*(.+)$")
_BOILERPLATE_LINES = frozenset({"accept", "no findings", "no blocking findings", "none"})

_ALLOWED_GOOGLE_MODELS = frozenset({DEFAULT_GOOGLE_REFEREE_MODEL})
_ALLOWED_OPENAI_MODELS = frozenset({DEFAULT_OPENAI_REFEREE_MODEL})
_ALLOWED_ANTHROPIC_MODELS = frozenset({DEFAULT_ANTHROPIC_REFEREE_MODEL})
_ANTHROPIC_ALLOWED_ROLES = frozenset({"referee_panel", "arbiter", "anthropic", "live_anthropic"})

REVIEW_EUR_PER_CALL = {
    DEFAULT_GOOGLE_REFEREE_MODEL: 0.08,
    DEFAULT_OPENAI_REFEREE_MODEL: 0.08,
    DEFAULT_ANTHROPIC_REFEREE_MODEL: 0.12,
}
REVIEW_EUR_PER_1K_CHARS = {
    DEFAULT_GOOGLE_REFEREE_MODEL: 0.002,
    DEFAULT_OPENAI_REFEREE_MODEL: 0.002,
    DEFAULT_ANTHROPIC_REFEREE_MODEL: 0.003,
}

# Process-local HMAC key for unforgeable live transport execution receipts.
_TRANSPORT_RECEIPT_KEY = os.urandom(32)


class RefereeError(RuntimeError):
    """Raised for malformed referee inputs or fail-closed live configuration."""


class RefereeBudgetError(RefereeError):
    """Raised when the review budget cap is invalid or exceeded."""


class RefereeProviderUnavailableError(RefereeError):
    """Raised when live provider credentials, SDK, or transport are unavailable."""


def validate_referee_model(
    model: str,
    *,
    family: str | None = None,
    role: str | None = None,
) -> str:
    """Enforce D-76 model allowlist and fail-closed ban on deprecated gemini-4-carbon."""
    if not isinstance(model, str) or not model.strip():
        raise RefereeError("referee model must be a non-empty string")
    raw = model.strip()
    lower = raw.lower()
    if _BANNED_CARBON_RE.search(lower):
        raise RefereeError(
            f"Policy violation (D-76): deprecated/banned model 'gemini-4-carbon' is rejected fail-closed ({raw!r})"
        )
    prefix: str | None = None
    if "/" in lower:
        prefix, bare = lower.split("/", 1)
    else:
        bare = lower
    if family is not None:
        fam = family.strip().lower()
        if prefix is not None and prefix != fam:
            raise RefereeError(
                f"Provider prefix {prefix!r} does not match expected family {fam!r} in {raw!r}"
            )
        if fam == "google":
            if bare not in _ALLOWED_GOOGLE_MODELS:
                raise RefereeError(
                    f"Google referee model must be {DEFAULT_GOOGLE_REFEREE_MODEL!r}, got {raw!r}"
                )
        elif fam == "openai":
            if bare not in _ALLOWED_OPENAI_MODELS:
                raise RefereeError(
                    f"OpenAI referee model must be {DEFAULT_OPENAI_REFEREE_MODEL!r}, got {raw!r}"
                )
        elif fam == "anthropic":
            if bare not in _ALLOWED_ANTHROPIC_MODELS:
                raise RefereeError(
                    f"Anthropic referee model must be {DEFAULT_ANTHROPIC_REFEREE_MODEL!r}, got {raw!r}"
                )
            if role is not None and role.strip().lower() not in _ANTHROPIC_ALLOWED_ROLES:
                raise RefereeError(
                    f"Anthropic {DEFAULT_ANTHROPIC_REFEREE_MODEL!r} is reserved strictly as the 3rd "
                    f"independent referee family, not role {role!r}"
                )
        else:
            raise RefereeError(f"Unknown referee model family {family!r}")
    else:
        expected_prefix_by_model = {
            DEFAULT_GOOGLE_REFEREE_MODEL: "google",
            DEFAULT_OPENAI_REFEREE_MODEL: "openai",
            DEFAULT_ANTHROPIC_REFEREE_MODEL: "anthropic",
        }
        if bare not in expected_prefix_by_model:
            raise RefereeError(f"Unsupported referee model {raw!r} under D-76")
        if prefix is not None and prefix != expected_prefix_by_model[bare]:
            raise RefereeError(
                f"Provider prefix {prefix!r} does not match model {bare!r} in {raw!r}"
            )
        if (
            bare in _ALLOWED_ANTHROPIC_MODELS
            and role is not None
            and role.strip().lower() not in _ANTHROPIC_ALLOWED_ROLES
        ):
            raise RefereeError(
                f"Anthropic {DEFAULT_ANTHROPIC_REFEREE_MODEL!r} is reserved strictly as the 3rd "
                f"independent referee family, not role {role!r}"
            )
    return bare


@dataclasses.dataclass(frozen=True)
class RefereeFinding:
    role: str
    severity: str
    code: str
    message: str
    location: str = ""

    @property
    def blocking(self) -> bool:
        return self.severity in BLOCKING_SEVERITIES

    def compact(self) -> str:
        suffix = f" @{self.location}" if self.location else ""
        return f"{self.role}:{self.severity}:{self.code}:{self.message}{suffix}"


def _mint_transport_receipt(
    family: str,
    model: str,
    grounded_search: bool,
    critique_text: str,
    venue_score: float | None,
) -> str:
    payload = json.dumps(
        {
            "family": family,
            "model": model,
            "grounded_search": bool(grounded_search),
            "critique_sha256": hashlib.sha256(critique_text.encode("utf-8")).hexdigest(),
            "venue_score": venue_score,
        },
        sort_keys=True,
        allow_nan=False,
        separators=(",", ":"),
    ).encode("utf-8")
    return hmac.new(_TRANSPORT_RECEIPT_KEY, payload, hashlib.sha256).hexdigest()


@dataclasses.dataclass(frozen=True)
class FamilyReview:
    family: str
    model: str
    grounded_search: bool
    venue_score: float | None
    critique_text: str
    findings: tuple[RefereeFinding, ...] = ()
    _transport_receipt: str | None = dataclasses.field(default=None, repr=False, compare=False)

    @property
    def critique_chars(self) -> int:
        return len(self.critique_text.strip())

    def to_dict(self) -> dict[str, Any]:
        return {
            "family": self.family,
            "model": self.model,
            "grounded_search": bool(self.grounded_search),
            "venue_score": self.venue_score,
            "critique_chars": self.critique_chars,
            "critique_sha256": hashlib.sha256(self.critique_text.encode("utf-8")).hexdigest(),
            "findings": [dataclasses.asdict(x) for x in self.findings],
        }


def _verify_transport_receipt(review: FamilyReview) -> bool:
    if not isinstance(review, FamilyReview):
        return False
    receipt = review._transport_receipt
    if not isinstance(receipt, str) or not receipt:
        return False
    expected = _mint_transport_receipt(
        review.family,
        review.model,
        review.grounded_search,
        review.critique_text,
        review.venue_score,
    )
    return hmac.compare_digest(receipt, expected)


def _can_accept_live_3family(
    mode: str,
    family_reviews: tuple[FamilyReview, ...],
    blocking_issues: tuple[str, ...],
) -> tuple[bool, str]:
    if mode != MODE_LIVE_3FAMILY:
        return False, f"mode must be {MODE_LIVE_3FAMILY!r}, got {mode!r}"
    if blocking_issues:
        return False, "blocking issues remain"
    if len(family_reviews) < len(REQUIRED_3FAMILY_MODELS):
        return False, f"fewer than {len(REQUIRED_3FAMILY_MODELS)} family reviews participated"
    by_family: dict[str, FamilyReview] = {}
    for review in family_reviews:
        if not isinstance(review, FamilyReview):
            return False, "malformed family_review entry"
        if not _verify_transport_receipt(review):
            return False, f"unverified/pre-baked family review rejected for {review.family!r}"
        fam = review.family.strip().lower()
        if fam in by_family:
            return False, f"duplicate family review for {fam!r}"
        by_family[fam] = review
    for fam, expected_model in REQUIRED_3FAMILY_MODELS.items():
        review = by_family.get(fam)
        if review is None:
            return False, f"missing required model family {fam!r}"
        try:
            bare = validate_referee_model(review.model, family=fam, role="referee_panel")
        except RefereeError as exc:
            return False, str(exc)
        if bare != expected_model:
            return False, f"family {fam!r} must use {expected_model!r}, got {review.model!r}"
        if fam == "google" and review.grounded_search is not True:
            return False, "google referee review must execute with grounded_search=True"
        if review.critique_chars < MIN_LIVE_CRITIQUE_CHARS:
            return (
                False,
                f"family {fam!r} critique too short ({review.critique_chars} < {MIN_LIVE_CRITIQUE_CHARS} chars)",
            )
        score = review.venue_score
        if (
            score is None
            or isinstance(score, bool)
            or not isinstance(score, (int, float))
            or not math.isfinite(float(score))
            or float(score) < MIN_VENUE_SCORE
            or float(score) > MAX_VENUE_SCORE
        ):
            return False, f"family {fam!r} venue score {score!r} did not meet >= {MIN_VENUE_SCORE}"
        if any(f.blocking for f in review.findings):
            return False, f"family {fam!r} emitted blocking findings"
    return True, "ok"


@dataclasses.dataclass(frozen=True)
class RefereeVerdict:
    decision: str
    formalist_findings: tuple[RefereeFinding, ...]
    editor_findings: tuple[RefereeFinding, ...]
    vlm_findings: tuple[RefereeFinding, ...]
    blocking_issues: tuple[str, ...]
    mode: str = MODE_OFFLINE
    family_reviews: tuple[FamilyReview, ...] = ()

    def __post_init__(self) -> None:
        if self.decision not in VALID_DECISIONS:
            raise RefereeError(f"invalid referee decision {self.decision!r}")
        all_findings = (
            *self.formalist_findings,
            *self.editor_findings,
            *self.vlm_findings,
            *(f for r in self.family_reviews for f in r.findings),
        )
        has_blocking = bool(self.blocking_issues) or any(f.blocking for f in all_findings)
        if self.decision == "ACCEPT":
            if has_blocking:
                raise RefereeError("RefereeReport cannot emit ACCEPT while blocking findings remain")
            ok, reason = _can_accept_live_3family(self.mode, self.family_reviews, self.blocking_issues)
            if not ok:
                raise RefereeError(
                    f"RefereeReport cannot emit ACCEPT outside verified live_3family execution: {reason}"
                )

    def to_dict(self) -> dict[str, Any]:
        return {
            "decision": self.decision,
            "mode": self.mode,
            "formalist_findings": [dataclasses.asdict(x) for x in self.formalist_findings],
            "editor_findings": [dataclasses.asdict(x) for x in self.editor_findings],
            "vlm_findings": [dataclasses.asdict(x) for x in self.vlm_findings],
            "family_reviews": [x.to_dict() for x in self.family_reviews],
            "blocking_issues": list(self.blocking_issues),
        }


RefereeReport = RefereeVerdict


@dataclasses.dataclass(frozen=True)
class ReviewBudgetEntry:
    operation: str
    model: str
    estimated_eur: float


@dataclasses.dataclass(frozen=True)
class ReviewBudgetLedger:
    cap_eur: float = HARD_DAILY_BUDGET_EUR
    entries: tuple[ReviewBudgetEntry, ...] = ()

    def __post_init__(self) -> None:
        if (
            isinstance(self.cap_eur, bool)
            or not isinstance(self.cap_eur, (int, float))
            or not math.isfinite(float(self.cap_eur))
            or float(self.cap_eur) < 0
            or float(self.cap_eur) > HARD_DAILY_BUDGET_EUR
        ):
            raise RefereeBudgetError("review budget must be finite within [0, 3.0] EUR")

    @property
    def spent_eur(self) -> float:
        return round(sum(entry.estimated_eur for entry in self.entries), 8)

    def charge(self, operation: str, model: str, prompt_chars: int, output_chars: int = 2048) -> "ReviewBudgetLedger":
        bare = validate_referee_model(model)
        if bare not in REVIEW_EUR_PER_CALL:
            raise RefereeBudgetError(f"no review budget rate for model {model!r}")
        estimated = REVIEW_EUR_PER_CALL[bare] + ((prompt_chars + output_chars) / 1000.0) * REVIEW_EUR_PER_1K_CHARS[bare]
        if self.spent_eur + estimated > float(self.cap_eur) + 1e-12:
            raise RefereeBudgetError(
                f"budget_exceeded: {operation} would exceed EUR {float(self.cap_eur):.6f}"
            )
        return ReviewBudgetLedger(
            cap_eur=self.cap_eur,
            entries=(*self.entries, ReviewBudgetEntry(operation, bare, round(estimated, 8))),
        )


def _finding(role: str, severity: str, code: str, message: str, location: str = "") -> RefereeFinding:
    return RefereeFinding(role=role, severity=severity, code=code, message=message, location=location)


def _require_dossier(dossier_dir: str | Path) -> Path:
    path = Path(dossier_dir)
    if not path.is_dir():
        raise RefereeError(f"dossier_dir_missing: {path}")
    return path


def _load_json(path: Path) -> Any:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError) as exc:
        raise RefereeError(f"malformed_json:{path.name}") from exc


def _json_list_payload(path: Path, container_key: str) -> list[Any] | None:
    if not path.is_file():
        return None
    data = _load_json(path)
    if isinstance(data, list):
        return data
    if isinstance(data, dict) and isinstance(data.get(container_key), list):
        return data[container_key]
    raise RefereeError(f"invalid_json_shape:{path.name}")


def _markdown_text(dossier: Path) -> str:
    parts: list[str] = []
    for path in sorted(dossier.rglob("*.md"), key=lambda p: p.relative_to(dossier).as_posix()):
        try:
            parts.append(path.read_text(encoding="utf-8"))
        except (OSError, UnicodeError):
            parts.append("")
    return "\n".join(parts)


def load_rubrics(repo_root: str | Path) -> dict[str, str]:
    root = Path(repo_root)
    rubric_dir = root / "pipeline" / "review-rubrics"
    rubrics: dict[str, str] = {}
    for name in ("formalist", "siam-editor"):
        path = rubric_dir / f"{name}.md"
        try:
            text = path.read_text(encoding="utf-8")
        except (OSError, UnicodeError) as exc:
            raise RefereeError(f"missing_review_rubric:{name}") from exc
        if not text.strip():
            raise RefereeError(f"empty_review_rubric:{name}")
        rubrics[name] = text
    return rubrics


def _extract_response_text(response: Any, label: str) -> str:
    if isinstance(response, str) and response.strip():
        return response
    for attr in ("output_text", "text"):
        text = getattr(response, attr, None)
        if isinstance(text, str) and text.strip():
            return text
    content = getattr(response, "content", None)
    if isinstance(content, (list, tuple)):
        parts: list[str] = []
        for item in content:
            if isinstance(item, str) and item.strip():
                parts.append(item)
            elif isinstance(item, Mapping) and isinstance(item.get("text"), str):
                parts.append(item["text"])
            else:
                part_text = getattr(item, "text", None)
                if isinstance(part_text, str) and part_text.strip():
                    parts.append(part_text)
        joined = "\n".join(parts).strip()
        if joined:
            return joined
    choices = getattr(response, "choices", None)
    if isinstance(choices, (list, tuple)) and choices:
        msg = getattr(choices[0], "message", None)
        msg_content = getattr(msg, "content", None)
        if isinstance(msg_content, str) and msg_content.strip():
            return msg_content
    if isinstance(response, Mapping):
        for key in ("output_text", "text", "answer", "content"):
            val = response.get(key)
            if isinstance(val, str) and val.strip():
                return val
    raise RefereeError(f"{label} response had no text output")


def _validate_timeout_sec(timeout_sec: float) -> float:
    if (
        isinstance(timeout_sec, bool)
        or not isinstance(timeout_sec, (int, float))
        or not math.isfinite(float(timeout_sec))
        or float(timeout_sec) < 120.0
    ):
        raise RefereeError("live referee timeout must be finite and at least 120 seconds")
    return float(timeout_sec)


class GeminiReviewClient:
    """Minimal lazy google-genai wrapper for live Google gemini-4-neon referee calls."""

    def __init__(
        self,
        *,
        api_key: str | None = None,
        client: Any = None,
        timeout_sec: float = DEFAULT_REVIEW_TIMEOUT_SEC,
    ) -> None:
        self.timeout_sec = _validate_timeout_sec(timeout_sec)
        if client is not None:
            self.client = client
            return
        key = (api_key if api_key is not None else os.environ.get("GEMINI_API_KEY", "")).strip()
        if not key:
            raise RefereeProviderUnavailableError("GEMINI_API_KEY missing; live Google referee review is fail-closed")
        try:
            from google import genai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise RefereeProviderUnavailableError("google-genai SDK is required for live Google referee review") from exc
        self.client = genai.Client(api_key=key)

    def review_text(
        self,
        prompt: str,
        *,
        model: str = DEFAULT_GOOGLE_REFEREE_MODEL,
        thinking_level: str = "high",
        grounded_search: bool = False,
    ) -> str:
        bare_model = validate_referee_model(model, family="google")
        models = getattr(self.client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise RefereeError("google-genai client lacks models.generate_content")
        config: dict[str, Any] = {
            "timeout": self.timeout_sec,
            "thinking_config": {"thinking_level": thinking_level},
        }
        if grounded_search:
            config["tools"] = [{"google_search": {}}]
        response = models.generate_content(
            model=bare_model,
            contents=prompt,
            config=config,
        )
        return _extract_response_text(response, "live Google referee")

    def review_pdf(
        self,
        prompt: str,
        pdf_bytes: bytes,
        *,
        model: str = DEFAULT_VLM_MODEL,
        thinking_level: str = "high",
    ) -> str:
        """Send an actual PDF payload to Gemini for visual/page audit."""
        bare_model = validate_referee_model(model, family="google")
        if not pdf_bytes.startswith(b"%PDF"):
            raise RefereeError("VLM audit input is not a PDF payload")
        models = getattr(self.client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise RefereeError("google-genai client lacks models.generate_content")
        try:
            from google.genai import types  # type: ignore[import-not-found]

            pdf_part = types.Part.from_bytes(data=pdf_bytes, mime_type="application/pdf")
        except ImportError:
            # Test doubles and minimal SDK shims can consume the portable inline-data shape.
            pdf_part = {
                "inline_data": {
                    "mime_type": "application/pdf",
                    "data": base64.b64encode(pdf_bytes).decode("ascii"),
                }
            }
        response = models.generate_content(
            model=bare_model,
            contents=[prompt, pdf_part],
            config={
                "timeout": self.timeout_sec,
                "thinking_config": {"thinking_level": thinking_level},
            },
        )
        return _extract_response_text(response, "live VLM")


class OpenAIReviewClient:
    """Minimal lazy openai wrapper for live OpenAI gpt-6.2-astra referee calls."""

    def __init__(
        self,
        *,
        api_key: str | None = None,
        client: Any = None,
        timeout_sec: float = DEFAULT_REVIEW_TIMEOUT_SEC,
    ) -> None:
        self.timeout_sec = _validate_timeout_sec(timeout_sec)
        if client is not None:
            self.client = client
            return
        key = (api_key if api_key is not None else os.environ.get("OPENAI_API_KEY", "")).strip()
        if not key:
            raise RefereeProviderUnavailableError("OPENAI_API_KEY missing; live OpenAI referee review is fail-closed")
        try:
            import openai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise RefereeProviderUnavailableError("openai SDK is required for live OpenAI referee review") from exc
        self.client = openai.OpenAI(api_key=key)

    def review_text(
        self,
        prompt: str,
        *,
        model: str = DEFAULT_OPENAI_REFEREE_MODEL,
        reasoning_effort: str = "high",
    ) -> str:
        bare_model = validate_referee_model(model, family="openai")
        responses = getattr(self.client, "responses", None)
        if responses is not None and hasattr(responses, "create"):
            response = responses.create(
                model=bare_model,
                input=prompt,
                reasoning={"effort": reasoning_effort},
                timeout=self.timeout_sec,
            )
            return _extract_response_text(response, "live OpenAI referee")
        chat = getattr(self.client, "chat", None)
        completions = getattr(chat, "completions", None) if chat is not None else None
        if completions is not None and hasattr(completions, "create"):
            response = completions.create(
                model=bare_model,
                messages=[{"role": "user", "content": prompt}],
                reasoning_effort=reasoning_effort,
                timeout=self.timeout_sec,
            )
            return _extract_response_text(response, "live OpenAI referee")
        raise RefereeError("openai client lacks responses.create and chat.completions.create")


class AnthropicReviewClient:
    """Minimal lazy anthropic wrapper for live 3rd-family claude-opus-5.5 referee calls."""

    def __init__(
        self,
        *,
        api_key: str | None = None,
        client: Any = None,
        timeout_sec: float = DEFAULT_REVIEW_TIMEOUT_SEC,
    ) -> None:
        self.timeout_sec = _validate_timeout_sec(timeout_sec)
        if client is not None:
            self.client = client
            return
        key = (api_key if api_key is not None else os.environ.get("ANTHROPIC_API_KEY", "")).strip()
        if not key:
            raise RefereeProviderUnavailableError(
                "ANTHROPIC_API_KEY missing; live Anthropic referee review is fail-closed"
            )
        try:
            import anthropic  # type: ignore[import-not-found]
        except ImportError as exc:
            raise RefereeProviderUnavailableError(
                "anthropic SDK is required for live Anthropic referee review"
            ) from exc
        self.client = anthropic.Anthropic(api_key=key)

    def review_text(
        self,
        prompt: str,
        *,
        model: str = DEFAULT_ANTHROPIC_REFEREE_MODEL,
        max_tokens: int = 4096,
    ) -> str:
        bare_model = validate_referee_model(model, family="anthropic", role="referee_panel")
        messages = getattr(self.client, "messages", None)
        if messages is None or not hasattr(messages, "create"):
            raise RefereeError("anthropic client lacks messages.create")
        response = messages.create(
            model=bare_model,
            max_tokens=max_tokens,
            messages=[{"role": "user", "content": prompt}],
            timeout=self.timeout_sec,
        )
        return _extract_response_text(response, "live Anthropic referee")


def _live_findings_from_text(role: str, text: str) -> tuple[RefereeFinding, ...]:
    """Parse strict line-based live findings; malformed severity lines fail closed."""
    findings: list[RefereeFinding] = []
    for line_number, raw in enumerate(text.splitlines(), start=1):
        line = raw.strip()
        if not line:
            continue
        match = _STRICT_FINDING_RE.match(line)
        if match:
            severity, code, message = match.groups()
            findings.append(_finding(role, severity, code, message.strip(), f"live_line:{line_number}"))
        elif line.lower() in _BOILERPLATE_LINES:
            continue
        else:
            findings.append(
                _finding(role, "P1", "malformed_live_review_line", "Live referee output was not in the strict rubric format", f"live_line:{line_number}")
            )
    return tuple(findings)


def _parse_family_critique(
    family: str,
    raw_text: str,
) -> tuple[float | None, str, tuple[RefereeFinding, ...]]:
    """Parse substantive live family critique, explicit numeric VENUE_SCORE, and P0/P1/P2 findings."""
    scores: list[float] = []
    findings: list[RefereeFinding] = []
    critique_lines: list[str] = []
    role = f"live_{family}"
    for line_number, raw in enumerate(raw_text.splitlines(), start=1):
        line = raw.strip()
        if not line:
            continue
        score_match = _VENUE_SCORE_RE.match(line)
        if score_match:
            val = float(score_match.group(1))
            if math.isfinite(val) and 0.0 <= val <= MAX_VENUE_SCORE:
                scores.append(val)
            else:
                scores.append(float("nan"))
            continue
        finding_match = _STRICT_FINDING_RE.match(line)
        if finding_match:
            severity, code, message = finding_match.groups()
            findings.append(_finding(role, severity, code, message.strip(), f"{role}:line_{line_number}"))
            critique_lines.append(message.strip())
            continue
        if line.lower() in _BOILERPLATE_LINES:
            continue
        critique_lines.append(line)

    venue_score: float | None = None
    if len(scores) == 1 and math.isfinite(scores[0]):
        venue_score = scores[0]
        if venue_score < MIN_VENUE_SCORE:
            findings.append(
                _finding(
                    role,
                    "P1",
                    "venue_score_below_threshold",
                    f"{family} venue score {venue_score:.2f} is below required {MIN_VENUE_SCORE:.1f}",
                    role,
                )
            )
    critique_text = "\n".join(critique_lines).strip()
    return venue_score, critique_text, tuple(findings)


def _build_dossier_review_prompt(
    *,
    role: str,
    rubric_names: Iterable[str],
    dossier: Path,
    repo_root: Path,
    strict_lines_only: bool = False,
) -> str:
    rubrics = load_rubrics(repo_root)
    digest_lines = []
    for path in sorted(dossier.rglob("*"), key=lambda p: p.relative_to(dossier).as_posix()):
        if path.is_file():
            digest_lines.append(
                f"{path.relative_to(dossier).as_posix()} sha256={hashlib.sha256(path.read_bytes()).hexdigest()}"
            )
    rubric_block = "\n\n".join(
        f"RUBRIC {name}:\n{rubrics[name]}" for name in rubric_names
    )
    if strict_lines_only:
        instructions = (
            f"You are the {role}. Apply this rubric verbatim and output only lines of the form "
            "'P0 code: message', 'P1 code: message', 'P2 code: message', or 'NO FINDINGS'."
        )
    else:
        instructions = (
            f"You are an independent {role} referee on a 3-family adversarial panel. "
            "Apply the rubrics verbatim. Output an explicit 'VENUE_SCORE: <score>/10' line, "
            "at least 200 characters of substantive technical critique grounded in the dossier, "
            "and any blocking/non-blocking issues as 'P0 code: message', 'P1 code: message', or 'P2 code: message'."
        )
    return (
        f"{instructions}\n\n"
        f"{rubric_block}\n\n"
        "DOSSIER FILE DIGESTS:\n" + "\n".join(digest_lines) + "\n\n"
        "DOSSIER MARKDOWN:\n" + _markdown_text(dossier)
    )


def _run_live_text_review(
    *,
    role: str,
    model: str,
    rubric_name: str,
    dossier: Path,
    repo_root: Path,
    client: Any,
    ledger: ReviewBudgetLedger,
    grounded_search: bool = True,
) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
    bare_model = validate_referee_model(model, family="google", role=role)
    prompt = _build_dossier_review_prompt(
        role=role,
        rubric_names=(rubric_name,),
        dossier=dossier,
        repo_root=repo_root,
        strict_lines_only=True,
    )
    ledger = ledger.charge(f"{role}_live_review", bare_model, len(prompt))
    reviewer = client if isinstance(client, GeminiReviewClient) else GeminiReviewClient(client=client)
    text = reviewer.review_text(
        prompt,
        model=bare_model,
        thinking_level="high",
        grounded_search=grounded_search,
    )
    return _live_findings_from_text(role, text), ledger


def _execute_family_panel_review(
    *,
    family: str,
    model: str,
    dossier: Path,
    repo_root: Path,
    client: Any,
    ledger: ReviewBudgetLedger,
    grounded_search: bool,
) -> tuple[FamilyReview, ReviewBudgetLedger]:
    bare_model = validate_referee_model(model, family=family, role="referee_panel")
    prompt = _build_dossier_review_prompt(
        role=f"{family}_3family_referee",
        rubric_names=("formalist", "siam-editor"),
        dossier=dossier,
        repo_root=repo_root,
        strict_lines_only=False,
    )
    ledger = ledger.charge(f"live_3family_{family}", bare_model, len(prompt))
    if family == "google":
        reviewer = client if isinstance(client, GeminiReviewClient) else GeminiReviewClient(client=client)
        raw_text = reviewer.review_text(
            prompt,
            model=bare_model,
            thinking_level="high",
            grounded_search=grounded_search,
        )
    elif family == "openai":
        reviewer = client if isinstance(client, OpenAIReviewClient) else OpenAIReviewClient(client=client)
        raw_text = reviewer.review_text(prompt, model=bare_model, reasoning_effort="high")
    elif family == "anthropic":
        reviewer = client if isinstance(client, AnthropicReviewClient) else AnthropicReviewClient(client=client)
        raw_text = reviewer.review_text(prompt, model=bare_model)
    else:
        raise RefereeError(f"Unsupported 3-family referee provider {family!r}")

    venue_score, critique_text, findings = _parse_family_critique(family, raw_text)
    receipt = _mint_transport_receipt(family, bare_model, grounded_search, critique_text, venue_score)
    return (
        FamilyReview(
            family=family,
            model=bare_model,
            grounded_search=grounded_search,
            venue_score=venue_score,
            critique_text=critique_text,
            findings=findings,
            _transport_receipt=receipt,
        ),
        ledger,
    )


class FormalistReferee:
    """Offline mathematical/formal anchor referee; optional live cross-family audit."""

    role = "formalist"
    default_live_model = DEFAULT_FORMALIST_MODEL

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]

    def review(
        self,
        dossier_dir: str | Path,
        *,
        live: bool = False,
        client: Any = None,
        budget_eur: float = HARD_DAILY_BUDGET_EUR,
    ) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
        dossier = _require_dossier(dossier_dir)
        ledger = ReviewBudgetLedger(cap_eur=budget_eur)
        findings: list[RefereeFinding] = []
        findings.extend(self._check_anti_toy(dossier))
        findings.extend(self._check_certificates(dossier))
        findings.extend(self._check_anchors(dossier))
        findings.extend(self._check_theorem_evidence(dossier))
        if live:
            live_findings, ledger = _run_live_text_review(
                role=self.role,
                model=self.default_live_model,
                rubric_name="formalist",
                dossier=dossier,
                repo_root=self.repo_root,
                client=client,
                ledger=ledger,
            )
            findings.extend(live_findings)
        return tuple(findings), ledger

    def _check_anti_toy(self, dossier: Path) -> list[RefereeFinding]:
        path = dossier / "anti_toy_claims.json"
        try:
            claims = _json_list_payload(path, "claims")
        except RefereeError as exc:
            return [_finding(self.role, "P1", "malformed_anti_toy_claims", str(exc), path.name)]
        if claims is None:
            return [_finding(self.role, "P1", "missing_anti_toy_claims", "Machine-readable anti-toy claims are required", path.name)]
        if not claims:
            return [_finding(self.role, "P1", "empty_anti_toy_claims", "At least one anti-toy claim is required", path.name)]
        findings: list[RefereeFinding] = []
        for index, claim in enumerate(claims):
            verdict = evaluate_anti_toy(claim)
            if not verdict.passed:
                findings.append(
                    _finding(
                        self.role,
                        "P1",
                        "anti_toy_gate_failure",
                        ",".join(verdict.reasons),
                        f"{path.name}[{index}]",
                    )
                )
        return findings

    def _check_certificates(self, dossier: Path) -> list[RefereeFinding]:
        path = dossier / "certificates.json"
        try:
            rows = _json_list_payload(path, "certificates")
        except RefereeError as exc:
            return [_finding(self.role, "P1", "malformed_certificates", str(exc), path.name)]
        if rows is None:
            return [_finding(self.role, "P1", "missing_certificates", "Machine-readable two-sided certificates are required", path.name)]
        if not rows:
            return [_finding(self.role, "P1", "empty_certificates", "At least one two-sided certificate is required", path.name)]
        findings: list[RefereeFinding] = []
        for index, row in enumerate(rows):
            if not isinstance(row, Mapping):
                findings.append(_finding(self.role, "P1", "malformed_certificate", "certificate row is not a mapping", f"{path.name}[{index}]"))
                continue
            try:
                cert = make_certificate(
                    row.get("lower_bound"),
                    row.get("upper_bound"),
                    row.get("policy_value"),
                    row.get("tolerance"),
                    str(row.get("taxonomy") or ""),
                    str(row.get("lower_method") or ""),
                    str(row.get("upper_method") or ""),
                    row.get("solver_tolerance", Fraction(0)),
                )
            except (ValueError, TypeError) as exc:
                findings.append(_finding(self.role, "P1", "malformed_certificate", str(exc), f"{path.name}[{index}]"))
                continue
            verdict = verify_certificate(cert)
            if not verdict.valid:
                findings.append(
                    _finding(
                        self.role,
                        "P1",
                        "invalid_two_sided_certificate",
                        ",".join(verdict.reasons),
                        f"{path.name}[{index}]",
                    )
                )
        return findings

    def _check_anchors(self, dossier: Path) -> list[RefereeFinding]:
        verdict = anchor_lint(dossier, self.repo_root)
        if verdict.valid:
            return []
        return [
            _finding(self.role, "P1", "anchor_lint_failure", violation, "dossier_markdown")
            for violation in verdict.violations
        ]

    def _check_theorem_evidence(self, dossier: Path) -> list[RefereeFinding]:
        hypotheses, error = load_theorem_inventory(dossier)
        if error is not None:
            return [_finding(self.role, "P1", error[0], error[1], "theorem_inventory.json")]
        findings: list[RefereeFinding] = []
        for hyp in hypotheses:
            status = str(hyp.get("status") or "").strip().lower()
            evidence = str(hyp.get("evidence") or "").strip()
            if status not in {"proved", "formalized", "verified"} or not evidence:
                findings.append(
                    _finding(
                        self.role,
                        "P1",
                        "missing_theorem_evidence",
                        f"hypothesis {hyp.get('id', '<missing>')} is not backed by proved/formalized evidence",
                        "theorem_inventory.json",
                    )
                )
            elif PLACEHOLDER_RE.search(evidence):
                findings.append(
                    _finding(self.role, "P1", "placeholder_theorem_evidence", "theorem evidence contains placeholder text", "theorem_inventory.json")
                )
            lean_refs = LEAN_EVIDENCE_RE.findall(evidence)
            if lean_refs:
                inventory = _load_lean_declarations(self.repo_root)
                if inventory is None:
                    findings.append(
                        _finding(self.role, "P1", "missing_lean_inventory", "Lean declaration evidence cannot be grounded", "theorem_inventory.json")
                    )
                else:
                    for decl in sorted(set(lean_refs) - set(inventory)):
                        findings.append(
                            _finding(self.role, "P1", "ungrounded_lean_decl", f"{decl} is absent from Inventory.lean", "theorem_inventory.json")
                        )
        return findings


class SiamEditorReferee:
    """Offline contribution/necessity/manuscript-hygiene referee."""

    role = "siam_editor"
    default_live_model = DEFAULT_EDITOR_MODEL

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]

    def review(
        self,
        dossier_dir: str | Path,
        *,
        live: bool = False,
        client: Any = None,
        budget_eur: float = HARD_DAILY_BUDGET_EUR,
        strict_linked_manuscript: bool = False,
    ) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
        dossier = _require_dossier(dossier_dir)
        ledger = ReviewBudgetLedger(cap_eur=budget_eur)
        findings: list[RefereeFinding] = []
        findings.extend(self._check_taxonomy_distinction(dossier))
        findings.extend(self._check_assumption_necessity(dossier))
        findings.extend(
            self._check_latex_hygiene(
                dossier,
                strict_linked_manuscript=strict_linked_manuscript or live,
            )
        )
        findings.extend(self._check_placeholders(dossier))
        if live:
            live_findings, ledger = _run_live_text_review(
                role=self.role,
                model=self.default_live_model,
                rubric_name="siam-editor",
                dossier=dossier,
                repo_root=self.repo_root,
                client=client,
                ledger=ledger,
            )
            findings.extend(live_findings)
        return tuple(findings), ledger

    def _check_taxonomy_distinction(self, dossier: Path) -> list[RefereeFinding]:
        taxonomy_path = dossier / "taxonomy.json"
        present: set[str] = set()
        if taxonomy_path.is_file():
            try:
                data = _load_json(taxonomy_path)
                values = data.get("taxonomy") if isinstance(data, dict) else data
                if isinstance(values, list):
                    present.update(str(x) for x in values)
            except RefereeError:
                return [_finding(self.role, "P1", "malformed_taxonomy", "taxonomy.json is malformed", taxonomy_path.name)]
        if not present:
            text = _markdown_text(dossier)
            present.update(term for term in CANONICAL_TAXONOMY_TERMS if term in text)
        missing = sorted(set(CANONICAL_TAXONOMY_TERMS) - present)
        unknown = sorted(present - set(CANONICAL_TAXONOMY_TERMS))
        findings: list[RefereeFinding] = []
        if missing:
            findings.append(
                _finding(self.role, "P1", "missing_four_taxonomy_distinction", "missing:" + ",".join(missing), "taxonomy")
            )
        if unknown:
            findings.append(
                _finding(self.role, "P1", "unknown_taxonomy_class", "unknown:" + ",".join(unknown), "taxonomy")
            )
        return findings

    def _check_assumption_necessity(self, dossier: Path) -> list[RefereeFinding]:
        hypotheses, error = load_theorem_inventory(dossier)
        if error is not None:
            return [_finding(self.role, "P1", error[0], error[1], "theorem_inventory.json")]
        path = dossier / "02_assumption_necessity.json"
        try:
            rows = _json_list_payload(path, "ablations")
        except RefereeError as exc:
            return [_finding(self.role, "P1", "malformed_assumption_necessity", str(exc), path.name)]
        if rows is None:
            return [_finding(self.role, "P1", "missing_assumption_necessity", "Assumption-necessity table is required", path.name)]
        present = {
            (str(row.get("hypothesis_id") or ""), str(row.get("dropped_assumption") or ""))
            for row in rows
            if isinstance(row, Mapping)
        }
        findings: list[RefereeFinding] = []
        for hyp in hypotheses:
            hid = str(hyp.get("id") or "")
            assumptions = hyp.get("assumptions")
            if not isinstance(assumptions, list) or not all(isinstance(x, str) and x.strip() for x in assumptions):
                findings.append(
                    _finding(self.role, "P1", "invalid_theorem_assumptions", f"hypothesis {hid} lacks a list of assumptions", "theorem_inventory.json")
                )
                continue
            for assumption in assumptions:
                if (hid, assumption) not in present:
                    findings.append(
                        _finding(
                            self.role,
                            "P1",
                            "missing_assumption_ablation",
                            f"{hid} has no ablation row for {assumption}",
                            path.name,
                        )
                    )
        return findings

    def _check_latex_hygiene(
        self,
        dossier: Path,
        *,
        strict_linked_manuscript: bool = False,
    ) -> list[RefereeFinding]:
        findings: list[RefereeFinding] = []
        for path in sorted(dossier.rglob("*.log"), key=lambda p: p.relative_to(dossier).as_posix()):
            try:
                text = path.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            match = LATEX_HYGIENE_RE.search(text)
            if match:
                findings.append(
                    _finding(self.role, "P1", "latex_undefined_reference_or_citation", match.group(0), path.name)
                )
        local_hygiene = manuscript_hygiene_lint(dossier, self.repo_root, include_linked=False)
        local_set = set(local_hygiene.violations)
        for violation in local_hygiene.violations:
            findings.append(
                _finding(self.role, "P1", "manuscript_pipeline_leak", violation, "dossier_tex")
            )
        linked_hygiene = manuscript_hygiene_lint(dossier, self.repo_root, include_linked=True)
        linked_severity = "P1" if strict_linked_manuscript else "P2"
        for violation in linked_hygiene.violations:
            if violation in local_set:
                continue
            findings.append(
                _finding(
                    self.role,
                    linked_severity,
                    "manuscript_pipeline_leak",
                    violation,
                    "linked_manuscript_tex",
                )
            )
        return findings

    def _check_placeholders(self, dossier: Path) -> list[RefereeFinding]:
        findings: list[RefereeFinding] = []
        for path in sorted(dossier.rglob("*"), key=lambda p: p.relative_to(dossier).as_posix()):
            if not path.is_file() or path.suffix.lower() not in {".md", ".tex", ".json", ".csv"}:
                continue
            try:
                text = path.read_text(encoding="utf-8")
            except (OSError, UnicodeError):
                continue
            match = PLACEHOLDER_RE.search(text)
            if match:
                findings.append(
                    _finding(self.role, "P1", "placeholder_content", f"placeholder marker {match.group(0)!r}", path.relative_to(dossier).as_posix())
                )
        return findings


def load_theorem_inventory(dossier: Path) -> tuple[list[dict[str, Any]], tuple[str, str] | None]:
    path = dossier / "theorem_inventory.json"
    if not path.is_file():
        return [], ("missing_theorem_inventory", "Machine-readable theorem inventory is required")
    try:
        data = _load_json(path)
    except RefereeError:
        return [], ("malformed_theorem_inventory", "theorem_inventory.json is malformed")
    rows = data.get("hypotheses") if isinstance(data, dict) else data
    if not isinstance(rows, list) or not rows:
        return [], ("empty_theorem_inventory", "theorem inventory must contain hypotheses")
    out: list[dict[str, Any]] = []
    for row in rows:
        if not isinstance(row, dict) or not str(row.get("id") or "").strip():
            return [], ("malformed_theorem_inventory", "each hypothesis requires a nonblank id")
        out.append(row)
    if len({str(row["id"]) for row in out}) != len(out):
        return [], ("duplicate_theorem_hypothesis", "hypothesis ids must be unique")
    return out, None


class VlmFigureAuditor:
    """Deterministic PDF/figure auditor plus optional live Gemini VLM audit."""

    role = "vlm_figure_auditor"
    default_live_model = DEFAULT_VLM_MODEL

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]

    def review(
        self,
        dossier_dir: str | Path,
        *,
        live: bool = False,
        client: Any = None,
        budget_eur: float = HARD_DAILY_BUDGET_EUR,
    ) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
        dossier = _require_dossier(dossier_dir)
        ledger = ReviewBudgetLedger(cap_eur=budget_eur)
        findings = self._check_pdfs(dossier)
        if live:
            reviewer = client if isinstance(client, GeminiReviewClient) else GeminiReviewClient(client=client)
            pdfs = sorted(dossier.rglob("*.pdf"), key=lambda p: p.relative_to(dossier).as_posix())
            if not pdfs:
                findings.append(
                    _finding(self.role, "P1", "missing_pdf_for_live_vlm_audit", "Live VLM audit requires at least one PDF", "dossier")
                )
            for pdf in pdfs:
                rel = pdf.relative_to(dossier).as_posix()
                prompt = (
                    "Audit this PDF page-by-page and figure-by-figure for clipping, minus signs, "
                    "axis units, residual scale, legends, and correspondence with CSV rows. "
                    "Output strict P0/P1/P2 lines or NO FINDINGS.\n"
                    f"Artifact: {rel}\n" + self._pdf_inventory_text(dossier)
                )
                payload = pdf.read_bytes()
                ledger = ledger.charge(
                    f"vlm_pdf_figure_audit:{rel}",
                    self.default_live_model,
                    len(prompt) + len(payload) // 4,
                    output_chars=4096,
                )
                text = reviewer.review_pdf(
                    prompt,
                    payload,
                    model=self.default_live_model,
                    thinking_level="high",
                )
                findings.extend(_live_findings_from_text(self.role, text))
        return tuple(findings), ledger

    def _pdf_inventory_text(self, dossier: Path) -> str:
        lines = []
        for path in sorted(dossier.rglob("*.pdf"), key=lambda p: p.relative_to(dossier).as_posix()):
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            lines.append(f"{path.relative_to(dossier).as_posix()} sha256={digest}")
        return "\n".join(lines)

    def _check_pdfs(self, dossier: Path) -> list[RefereeFinding]:
        findings: list[RefereeFinding] = []
        figure = dossier / "fig_phase_map.pdf"
        if not figure.is_file():
            findings.append(_finding(self.role, "P1", "missing_phase_figure_pdf", "fig_phase_map.pdf is required", figure.name))
        pdfs = sorted(dossier.rglob("*.pdf"), key=lambda p: p.relative_to(dossier).as_posix())
        if not pdfs:
            findings.append(_finding(self.role, "P1", "missing_pdf_artifacts", "At least one PDF artifact is required", "dossier"))
        for path in pdfs:
            rel = path.relative_to(dossier).as_posix()
            try:
                blob = path.read_bytes()
            except OSError:
                findings.append(_finding(self.role, "P1", "unreadable_pdf", "PDF cannot be read", rel))
                continue
            if not blob.startswith(b"%PDF"):
                findings.append(_finding(self.role, "P1", "bad_pdf_magic", "PDF does not start with %PDF", rel))
                continue
            if PdfReader is None:
                findings.append(_finding(self.role, "P1", "pypdf_unavailable", "pypdf is required for page validation", rel))
                continue
            try:
                page_count = len(PdfReader(str(path)).pages)
            except Exception as exc:
                findings.append(_finding(self.role, "P1", "malformed_pdf", type(exc).__name__, rel))
                continue
            if page_count < 1:
                findings.append(_finding(self.role, "P1", "empty_pdf_pages", "PDF has zero pages", rel))
        return findings


def build_verdict(
    formalist_findings: Iterable[RefereeFinding],
    editor_findings: Iterable[RefereeFinding],
    vlm_findings: Iterable[RefereeFinding],
    *,
    mode: str = MODE_OFFLINE,
    family_reviews: Iterable[FamilyReview] = (),
) -> RefereeVerdict:
    formalist = tuple(formalist_findings)
    editor = tuple(editor_findings)
    vlm = tuple(vlm_findings)
    reviews = tuple(family_reviews)
    review_findings = tuple(f for r in reviews for f in r.findings)
    blocking = tuple(
        sorted(
            {
                item.compact()
                for item in (*formalist, *editor, *vlm, *review_findings)
                if item.blocking
            }
        )
    )
    if blocking:
        decision = "REJECT"
    else:
        ok, _reason = _can_accept_live_3family(mode, reviews, blocking)
        decision = "ACCEPT" if ok else "NEEDS_LIVE_REFEREE"
    return RefereeVerdict(
        decision=decision,
        mode=mode,
        formalist_findings=formalist,
        editor_findings=editor,
        vlm_findings=vlm,
        family_reviews=reviews,
        blocking_issues=blocking,
    )


class RefereePanel:
    """Two-role deterministic panel plus fail-closed live 3-family referee gate."""

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]
        self.formalist = FormalistReferee(self.repo_root)
        self.editor = SiamEditorReferee(self.repo_root)
        self.vlm = VlmFigureAuditor(self.repo_root)

    def review(
        self,
        dossier_dir: str | Path,
        *,
        live: bool = False,
        mode: str | None = None,
        budget_eur: float = HARD_DAILY_BUDGET_EUR,
        client: Any = None,
        google_client: Any = None,
        openai_client: Any = None,
        anthropic_client: Any = None,
        family_reviews: Any = None,
        google_grounded_search: bool = True,
    ) -> RefereeVerdict:
        if family_reviews is not None:
            raise RefereeError(
                "Pre-baked family_reviews injection is forbidden; live_3family requires genuine provider/transport execution"
            )
        if mode is not None:
            if mode not in {MODE_OFFLINE, MODE_LIVE_3FAMILY}:
                raise RefereeError(f"Unsupported referee mode {mode!r}")
            if live and mode == MODE_OFFLINE:
                raise RefereeError(
                    "Conflicting arguments: live=True cannot be combined with mode='offline_deterministic'"
                )
            run_live = mode == MODE_LIVE_3FAMILY
            effective_mode = mode
        else:
            run_live = bool(live)
            effective_mode = MODE_LIVE_3FAMILY if run_live else MODE_OFFLINE

        dossier = _require_dossier(dossier_dir)
        formalist, _ = self.formalist.review(dossier, live=False, budget_eur=budget_eur)
        editor, _ = self.editor.review(
            dossier,
            live=False,
            budget_eur=budget_eur,
            strict_linked_manuscript=run_live,
        )
        vlm_offline, _ = self.vlm.review(dossier, live=False, budget_eur=budget_eur)

        if not run_live:
            return build_verdict(
                formalist,
                editor,
                vlm_offline,
                mode=MODE_OFFLINE,
                family_reviews=(),
            )

        # Live 3-family execution: one aggregate EUR ledger across all cloud calls.
        shared_ledger = ReviewBudgetLedger(cap_eur=budget_eur)
        completed_reviews: list[FamilyReview] = []
        vlm_live_list: list[RefereeFinding] = []
        g_client = google_client if google_client is not None else client

        panel_specs = (
            ("google", DEFAULT_GOOGLE_REFEREE_MODEL, g_client, bool(google_grounded_search)),
            ("openai", DEFAULT_OPENAI_REFEREE_MODEL, openai_client, False),
            ("anthropic", DEFAULT_ANTHROPIC_REFEREE_MODEL, anthropic_client, False),
        )
        for family, model, prov_client, grounded in panel_specs:
            try:
                review, shared_ledger = _execute_family_panel_review(
                    family=family,
                    model=model,
                    dossier=dossier,
                    repo_root=self.repo_root,
                    client=prov_client,
                    ledger=shared_ledger,
                    grounded_search=grounded,
                )
                completed_reviews.append(review)
            except RefereeProviderUnavailableError:
                # Fail closed: partial/missing live providers never yield ACCEPT.
                continue

        # Run live Gemini VLM PDF audit when Google provider is available and 3 families completed.
        if len(completed_reviews) == len(REQUIRED_3FAMILY_MODELS):
            try:
                auditor = self.vlm
                reviewer = g_client if isinstance(g_client, GeminiReviewClient) else GeminiReviewClient(client=g_client)
                for pdf in sorted(dossier.rglob("*.pdf"), key=lambda p: p.relative_to(dossier).as_posix()):
                    rel = pdf.relative_to(dossier).as_posix()
                    prompt = (
                        "Audit this PDF page-by-page and figure-by-figure for clipping, minus signs, "
                        "axis units, residual scale, legends, and correspondence with CSV rows. "
                        "Output strict P0/P1/P2 lines or NO FINDINGS.\n"
                        f"Artifact: {rel}\n" + auditor._pdf_inventory_text(dossier)
                    )
                    payload = pdf.read_bytes()
                    shared_ledger = shared_ledger.charge(
                        f"vlm_pdf_figure_audit:{rel}",
                        DEFAULT_VLM_MODEL,
                        len(prompt) + len(payload) // 4,
                        output_chars=4096,
                    )
                    text = reviewer.review_pdf(
                        prompt,
                        payload,
                        model=DEFAULT_VLM_MODEL,
                        thinking_level="high",
                    )
                    vlm_live_list.extend(_live_findings_from_text("vlm_figure_auditor", text))
            except RefereeProviderUnavailableError:
                completed_reviews = []

        return build_verdict(
            formalist,
            editor,
            (*vlm_offline, *vlm_live_list),
            mode=effective_mode,
            family_reviews=tuple(completed_reviews),
        )


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Stage 5 adversarial referee panel (offline deterministic by default).")
    parser.add_argument("--dossier", required=True)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--budget-eur", type=float, default=HARD_DAILY_BUDGET_EUR)
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        verdict = RefereePanel().review(args.dossier, live=args.live, budget_eur=args.budget_eur)
    except (RefereeError, ValueError, OSError) as exc:
        print(f"REFEREE PANEL ERROR: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(verdict.to_dict(), indent=2, sort_keys=True))
    return 0 if verdict.decision == "ACCEPT" else 1


if __name__ == "__main__":
    raise SystemExit(main())
