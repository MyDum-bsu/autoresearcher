"""Stage 5 adversarial referee panel.

Offline deterministic checks always run first and consume zero tokens. Live
cross-family Gemini review and VLM audits are strictly opt-in, fail closed when
credentials/SDK/rubrics are absent, and are bounded by a EUR 3/day ledger.
"""

from __future__ import annotations

import argparse
import base64
import dataclasses
import hashlib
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
from engine.dossier_builder import _load_lean_declarations, anchor_lint

try:
    from pypdf import PdfReader
except ImportError:  # pragma: no cover - repository dependency is expected.
    PdfReader = None  # type: ignore[assignment]

DEFAULT_FORMALIST_MODEL = "gemini-4-carbon"
DEFAULT_EDITOR_MODEL = "gemini-4-carbon"
DEFAULT_VLM_MODEL = "gemini-4-neon"
DEFAULT_REVIEW_TIMEOUT_SEC = 120.0
HARD_DAILY_BUDGET_EUR = 3.0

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

REVIEW_EUR_PER_CALL = {
    DEFAULT_FORMALIST_MODEL: 0.08,
    DEFAULT_EDITOR_MODEL: 0.08,
    DEFAULT_VLM_MODEL: 0.04,
}
REVIEW_EUR_PER_1K_CHARS = {
    DEFAULT_FORMALIST_MODEL: 0.002,
    DEFAULT_EDITOR_MODEL: 0.002,
    DEFAULT_VLM_MODEL: 0.001,
}


class RefereeError(RuntimeError):
    """Raised for malformed referee inputs or fail-closed live configuration."""


class RefereeBudgetError(RefereeError):
    """Raised when the review budget cap is invalid or exceeded."""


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


@dataclasses.dataclass(frozen=True)
class RefereeVerdict:
    decision: str
    formalist_findings: tuple[RefereeFinding, ...]
    editor_findings: tuple[RefereeFinding, ...]
    vlm_findings: tuple[RefereeFinding, ...]
    blocking_issues: tuple[str, ...]

    def to_dict(self) -> dict[str, Any]:
        return {
            "decision": self.decision,
            "formalist_findings": [dataclasses.asdict(x) for x in self.formalist_findings],
            "editor_findings": [dataclasses.asdict(x) for x in self.editor_findings],
            "vlm_findings": [dataclasses.asdict(x) for x in self.vlm_findings],
            "blocking_issues": list(self.blocking_issues),
        }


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
        if model not in REVIEW_EUR_PER_CALL:
            raise RefereeBudgetError(f"no review budget rate for model {model!r}")
        estimated = REVIEW_EUR_PER_CALL[model] + ((prompt_chars + output_chars) / 1000.0) * REVIEW_EUR_PER_1K_CHARS[model]
        if self.spent_eur + estimated > float(self.cap_eur) + 1e-12:
            raise RefereeBudgetError(
                f"budget_exceeded: {operation} would exceed EUR {float(self.cap_eur):.6f}"
            )
        return ReviewBudgetLedger(
            cap_eur=self.cap_eur,
            entries=(*self.entries, ReviewBudgetEntry(operation, model, round(estimated, 8))),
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


class GeminiReviewClient:
    """Minimal lazy google-genai wrapper for live referee calls."""

    def __init__(
        self,
        *,
        api_key: str | None = None,
        client: Any = None,
        timeout_sec: float = DEFAULT_REVIEW_TIMEOUT_SEC,
    ) -> None:
        if not math.isfinite(float(timeout_sec)) or float(timeout_sec) < 120.0:
            raise RefereeError("live referee timeout must be finite and at least 120 seconds")
        self.timeout_sec = float(timeout_sec)
        if client is not None:
            self.client = client
            return
        key = (api_key if api_key is not None else os.environ.get("GEMINI_API_KEY", "")).strip()
        if not key:
            raise RefereeError("GEMINI_API_KEY missing; live referee review is fail-closed")
        try:
            from google import genai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise RefereeError("google-genai SDK is required for live referee review") from exc
        self.client = genai.Client(api_key=key)

    def review_text(self, prompt: str, *, model: str, thinking_level: str = "high") -> str:
        models = getattr(self.client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise RefereeError("google-genai client lacks models.generate_content")
        response = models.generate_content(
            model=model,
            contents=prompt,
            config={
                "timeout": self.timeout_sec,
                "thinking_config": {"thinking_level": thinking_level},
            },
        )
        if isinstance(response, str):
            return response
        text = getattr(response, "text", None)
        if isinstance(text, str) and text.strip():
            return text
        if isinstance(response, Mapping):
            for key in ("output_text", "text", "answer"):
                if isinstance(response.get(key), str) and response[key].strip():
                    return response[key]
        raise RefereeError("live referee response had no text output")


    def review_pdf(
        self,
        prompt: str,
        pdf_bytes: bytes,
        *,
        model: str,
        thinking_level: str = "high",
    ) -> str:
        """Send an actual PDF payload to Gemini for visual/page audit."""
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
            model=model,
            contents=[prompt, pdf_part],
            config={
                "timeout": self.timeout_sec,
                "thinking_config": {"thinking_level": thinking_level},
            },
        )
        if isinstance(response, str):
            return response
        text = getattr(response, "text", None)
        if isinstance(text, str) and text.strip():
            return text
        if isinstance(response, Mapping):
            for key in ("output_text", "text", "answer"):
                if isinstance(response.get(key), str) and response[key].strip():
                    return response[key]
        raise RefereeError("live VLM response had no text output")


def _live_findings_from_text(role: str, text: str) -> tuple[RefereeFinding, ...]:
    """Parse strict line-based live findings; malformed severity lines fail closed."""
    findings: list[RefereeFinding] = []
    for line_number, raw in enumerate(text.splitlines(), start=1):
        line = raw.strip()
        if not line:
            continue
        match = re.match(r"^(P0|P1|P2)\s+([A-Za-z0-9_.-]+)\s*:\s*(.+)$", line)
        if match:
            severity, code, message = match.groups()
            findings.append(_finding(role, severity, code, message.strip(), f"live_line:{line_number}"))
        elif line.lower() in {"accept", "no findings", "no blocking findings"}:
            continue
        else:
            findings.append(
                _finding(role, "P1", "malformed_live_review_line", "Live referee output was not in the strict rubric format", f"live_line:{line_number}")
            )
    return tuple(findings)


def _run_live_text_review(
    *,
    role: str,
    model: str,
    rubric_name: str,
    dossier: Path,
    repo_root: Path,
    client: Any,
    ledger: ReviewBudgetLedger,
) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
    rubrics = load_rubrics(repo_root)
    digest_lines = []
    for path in sorted(dossier.rglob("*"), key=lambda p: p.relative_to(dossier).as_posix()):
        if path.is_file():
            digest_lines.append(
                f"{path.relative_to(dossier).as_posix()} sha256={hashlib.sha256(path.read_bytes()).hexdigest()}"
            )
    prompt = (
        f"You are the {role}. Apply this rubric verbatim and output only lines of the form "
        "'P0 code: message', 'P1 code: message', 'P2 code: message', or 'NO FINDINGS'.\n\n"
        f"RUBRIC {rubric_name}:\n{rubrics[rubric_name]}\n\n"
        "DOSSIER FILE DIGESTS:\n" + "\n".join(digest_lines) + "\n\n"
        "DOSSIER MARKDOWN:\n" + _markdown_text(dossier)
    )
    ledger = ledger.charge(f"{role}_live_review", model, len(prompt))
    reviewer = client if isinstance(client, GeminiReviewClient) else GeminiReviewClient(client=client)
    text = reviewer.review_text(prompt, model=model, thinking_level="high")
    return _live_findings_from_text(role, text), ledger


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
    ) -> tuple[tuple[RefereeFinding, ...], ReviewBudgetLedger]:
        dossier = _require_dossier(dossier_dir)
        ledger = ReviewBudgetLedger(cap_eur=budget_eur)
        findings: list[RefereeFinding] = []
        findings.extend(self._check_taxonomy_distinction(dossier))
        findings.extend(self._check_assumption_necessity(dossier))
        findings.extend(self._check_latex_hygiene(dossier))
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

    def _check_latex_hygiene(self, dossier: Path) -> list[RefereeFinding]:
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
) -> RefereeVerdict:
    formalist = tuple(formalist_findings)
    editor = tuple(editor_findings)
    vlm = tuple(vlm_findings)
    blocking = tuple(sorted({item.compact() for item in (*formalist, *editor, *vlm) if item.blocking}))
    return RefereeVerdict(
        decision="REJECT" if blocking else "ACCEPT",
        formalist_findings=formalist,
        editor_findings=editor,
        vlm_findings=vlm,
        blocking_issues=blocking,
    )


class RefereePanel:
    """Two-role adversarial panel plus deterministic/VLM figure audit."""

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
        budget_eur: float = HARD_DAILY_BUDGET_EUR,
        client: Any = None,
    ) -> RefereeVerdict:
        if live:
            # One aggregate ledger across all cloud calls prevents independent
            # sub-reviewers from multiplying the daily cap.
            shared_ledger = ReviewBudgetLedger(cap_eur=budget_eur)
            formalist, _offline_formalist_ledger = self.formalist.review(
                dossier_dir, live=False, budget_eur=budget_eur, client=client
            )
            live_formalist, shared_ledger = _run_live_text_review(
                role="formalist",
                model=DEFAULT_FORMALIST_MODEL,
                rubric_name="formalist",
                dossier=_require_dossier(dossier_dir),
                repo_root=self.repo_root,
                client=client,
                ledger=shared_ledger,
            )
            editor_offline, _ = self.editor.review(dossier_dir, live=False, budget_eur=budget_eur)
            live_editor, shared_ledger = _run_live_text_review(
                role="siam_editor",
                model=DEFAULT_EDITOR_MODEL,
                rubric_name="siam-editor",
                dossier=_require_dossier(dossier_dir),
                repo_root=self.repo_root,
                client=client,
                ledger=shared_ledger,
            )
            vlm_offline, _ = self.vlm.review(dossier_dir, live=False, budget_eur=budget_eur)
            # Keep VLM live audit separate but still charge through the shared ledger.
            auditor = self.vlm
            dossier = _require_dossier(dossier_dir)
            reviewer = client if isinstance(client, GeminiReviewClient) else GeminiReviewClient(client=client)
            vlm_live_list: list[RefereeFinding] = []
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
            vlm_live = tuple(vlm_live_list)
            return build_verdict(
                (*formalist, *live_formalist),
                (*editor_offline, *live_editor),
                (*vlm_offline, *vlm_live),
            )
        formalist, _ = self.formalist.review(dossier_dir, live=False, budget_eur=budget_eur)
        editor, _ = self.editor.review(dossier_dir, live=False, budget_eur=budget_eur)
        vlm, _ = self.vlm.review(dossier_dir, live=False, budget_eur=budget_eur)
        return build_verdict(formalist, editor, vlm)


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
