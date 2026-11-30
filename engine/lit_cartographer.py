"""Stage 0 literature and gap cartography for Autoresearcher v3.

The cartographer is offline-first. With ``live=False`` it performs only local
SHA-256-anchored corpus/catalog lookups and returns an explicit dry-run plan
for every external operation; it makes no network calls. Live operation is an
opt-in fail-closed path with a hard EUR budget ledger (default cap EUR 3/day).
"""

from __future__ import annotations

import argparse
import dataclasses
import hashlib
import json
import math
import os
import re
import sys
import time
from pathlib import Path
from typing import Any, Callable, Iterable, Mapping

from engine.spec_schema import ProblemSpec, load_problem_spec

DEFAULT_DEEP_RESEARCH_MODEL = "deep-research-preview-04-2026"
MAX_DEEP_RESEARCH_MODEL = "deep-research-max-preview-04-2026"
GEMINI_SEARCH_MODEL = "gemini-4-neon"
GEMINI_EXTRACT_MODEL = "gemini-4-hydrogen"
DEFAULT_BUDGET_EUR = 3.0
HARD_DAILY_BUDGET_EUR = 3.0

# Conservative internal budget reserves in EUR per 1,000 characters processed.
# They are ledger reserves, not a claim of vendor list prices.
GEMINI_EUR_PER_1K_CHARS: dict[str, float] = {
    DEFAULT_DEEP_RESEARCH_MODEL: 0.004,
    MAX_DEEP_RESEARCH_MODEL: 0.008,
    GEMINI_SEARCH_MODEL: 0.0015,
    GEMINI_EXTRACT_MODEL: 0.0005,
}
GEMINI_FIXED_EUR_PER_CALL: dict[str, float] = {
    DEFAULT_DEEP_RESEARCH_MODEL: 0.05,
    MAX_DEEP_RESEARCH_MODEL: 0.10,
    GEMINI_SEARCH_MODEL: 0.005,
    GEMINI_EXTRACT_MODEL: 0.001,
}

_SHA256_ROW_RE = re.compile(r"^([a-f0-9]{64})\s{2,}(corpus/\S+)\s*$")
_WORD_RE = re.compile(r"[a-z0-9]+")
_DEEP_RESEARCH_MODELS = frozenset({DEFAULT_DEEP_RESEARCH_MODEL, MAX_DEEP_RESEARCH_MODEL})
_GEMINI_MODELS = frozenset(GEMINI_EUR_PER_1K_CHARS)


class CartographyError(RuntimeError):
    """Base cartography failure."""


class CartographyBudgetError(CartographyError):
    """Raised when the configured or projected EUR budget is exceeded."""


class LiveExecutionError(CartographyError):
    """Raised when fail-closed live execution cannot be performed."""


def _nonblank(value: Any) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _words(text: str) -> frozenset[str]:
    return frozenset(_WORD_RE.findall(text.lower()))


def _jsonable(value: Any) -> Any:
    if dataclasses.is_dataclass(value):
        return _jsonable(dataclasses.asdict(value))
    if isinstance(value, Mapping):
        return {str(k): _jsonable(v) for k, v in value.items()}
    if isinstance(value, (list, tuple, frozenset, set)):
        return [_jsonable(v) for v in value]
    if isinstance(value, Path):
        return value.as_posix()
    return value


def _write_json_atomic(path: Path, payload: Mapping[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f".{path.name}.tmp")
    tmp.write_text(json.dumps(_jsonable(payload), indent=2, sort_keys=True) + "\n", encoding="utf-8")
    tmp.replace(path)


def _repo_rel(path: Path, repo_root: Path) -> str:
    try:
        return path.resolve().relative_to(repo_root.resolve()).as_posix()
    except (OSError, ValueError):
        return path.name


@dataclasses.dataclass(frozen=True)
class BudgetEntry:
    operation: str
    model: str
    estimated_eur: float
    input_chars: int
    output_chars: int


@dataclasses.dataclass(frozen=True)
class BudgetLedger:
    """Fail-closed EUR ledger for one cartography run."""

    cap_eur: float = DEFAULT_BUDGET_EUR
    entries: tuple[BudgetEntry, ...] = ()

    def __post_init__(self) -> None:
        if (
            isinstance(self.cap_eur, bool)
            or not isinstance(self.cap_eur, (int, float))
            or not math.isfinite(float(self.cap_eur))
            or float(self.cap_eur) < 0
            or float(self.cap_eur) > HARD_DAILY_BUDGET_EUR
        ):
            raise CartographyBudgetError(
                f"budget cap must be finite within [0, {HARD_DAILY_BUDGET_EUR}], got {self.cap_eur!r}"
            )

    @property
    def spent_eur(self) -> float:
        return round(sum(entry.estimated_eur for entry in self.entries), 8)

    @property
    def remaining_eur(self) -> float:
        return round(float(self.cap_eur) - self.spent_eur, 8)

    def estimate(self, model: str, input_text: str, output_chars: int = 0) -> float:
        if model not in _GEMINI_MODELS:
            raise CartographyBudgetError(f"no budget reserve rate for model {model!r}")
        chars = len(input_text) + max(0, int(output_chars))
        return GEMINI_FIXED_EUR_PER_CALL[model] + (chars / 1000.0) * GEMINI_EUR_PER_1K_CHARS[model]

    def charge(self, operation: str, model: str, input_text: str, output_chars: int = 0) -> "BudgetLedger":
        estimated = self.estimate(model, input_text, output_chars)
        if self.spent_eur + estimated > float(self.cap_eur) + 1e-12:
            raise CartographyBudgetError(
                f"budget_exceeded: operation {operation!r} would cost EUR {estimated:.6f}; "
                f"spent EUR {self.spent_eur:.6f} of cap EUR {float(self.cap_eur):.6f}"
            )
        entry = BudgetEntry(
            operation=operation,
            model=model,
            estimated_eur=round(estimated, 8),
            input_chars=len(input_text),
            output_chars=max(0, int(output_chars)),
        )
        return BudgetLedger(cap_eur=self.cap_eur, entries=(*self.entries, entry))

    def to_dict(self) -> dict[str, Any]:
        return {
            "cap_eur": float(self.cap_eur),
            "spent_eur": self.spent_eur,
            "remaining_eur": self.remaining_eur,
            "entries": [dataclasses.asdict(entry) for entry in self.entries],
        }


@dataclasses.dataclass(frozen=True)
class LiteratureHit:
    """Normalized literature/corpus evidence item."""

    source: str
    title: str
    authors: tuple[str, ...] = ()
    year: int | None = None
    arxiv_id: str | None = None
    doi: str | None = None
    venue: str = ""
    abstract: str = ""
    url: str = ""
    corpus_path: str | None = None
    sha256: str | None = None
    physical_pages: tuple[int, ...] = ()
    catalog_id: str | None = None

    def identity_key(self) -> str:
        if self.doi:
            return "doi:" + self.doi.strip().lower()
        if self.arxiv_id:
            return "arxiv:" + re.sub(r"v\d+$", "", self.arxiv_id.strip().lower())
        normalized = " ".join(_WORD_RE.findall(self.title.lower()))
        if normalized:
            return "title:" + normalized
        if self.corpus_path:
            return "corpus:" + self.corpus_path
        return "source:" + self.source

    def merge(self, other: "LiteratureHit") -> "LiteratureHit":
        sources = sorted({*self.source.split("+"), *other.source.split("+")})
        return LiteratureHit(
            source="+".join(sources),
            title=self.title or other.title,
            authors=self.authors or other.authors,
            year=self.year if self.year is not None else other.year,
            arxiv_id=self.arxiv_id or other.arxiv_id,
            doi=self.doi or other.doi,
            venue=self.venue or other.venue,
            abstract=self.abstract if len(self.abstract) >= len(other.abstract) else other.abstract,
            url=self.url or other.url,
            corpus_path=self.corpus_path or other.corpus_path,
            sha256=self.sha256 or other.sha256,
            physical_pages=tuple(sorted(set(self.physical_pages) | set(other.physical_pages))),
            catalog_id=self.catalog_id or other.catalog_id,
        )


@dataclasses.dataclass(frozen=True)
class CartographyResult:
    spec_id: str
    mode: str
    local_hits: tuple[LiteratureHit, ...]
    external_hits: tuple[LiteratureHit, ...]
    deep_research: dict[str, Any] | None
    search_verification: dict[str, Any] | None
    extraction: dict[str, Any] | None
    execution_plan: tuple[dict[str, Any], ...]
    budget: dict[str, Any]

    def to_dict(self) -> dict[str, Any]:
        return _jsonable(dataclasses.asdict(self))


def load_corpus_manifest(repo_root: Path) -> dict[str, str]:
    """Parse ``corpus/MANIFEST.md`` as path -> sha256, ignoring prose/comments."""
    manifest = repo_root / "corpus" / "MANIFEST.md"
    rows: dict[str, str] = {}
    try:
        lines = manifest.read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError) as exc:
        raise CartographyError(f"missing_or_unreadable_corpus_manifest: {manifest.name}") from exc
    for line in lines:
        match = _SHA256_ROW_RE.match(line.strip())
        if match:
            digest, rel = match.groups()
            if rel in rows and rows[rel] != digest:
                raise CartographyError(f"conflicting_corpus_manifest_digest:{rel}")
            rows[rel] = digest
    if not rows:
        raise CartographyError("empty_corpus_manifest")
    return rows


def load_literature_catalog(repo_root: Path) -> list[dict[str, Any]]:
    path = repo_root / "research" / "literature" / "catalog.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError) as exc:
        raise CartographyError("missing_or_malformed_literature_catalog") from exc
    papers = data.get("papers") if isinstance(data, dict) else None
    if not isinstance(papers, list):
        raise CartographyError("missing_or_malformed_literature_catalog")
    return [paper for paper in papers if isinstance(paper, dict)]


def _paper_to_hit(paper: Mapping[str, Any], *, source: str, pages: Iterable[int] = ()) -> LiteratureHit:
    return LiteratureHit(
        source=source,
        title=str(paper.get("title") or ""),
        authors=tuple(str(a) for a in paper.get("authors") or [] if str(a).strip()),
        year=paper.get("year") if type(paper.get("year")) is int else None,
        arxiv_id=paper.get("arxiv_id") if _nonblank(paper.get("arxiv_id")) else None,
        doi=str(paper["doi"]).lower() if _nonblank(paper.get("doi")) else None,
        venue=str(paper.get("venue") or ""),
        abstract=str(paper.get("abstract") or ""),
        corpus_path=paper.get("corpus_path") if _nonblank(paper.get("corpus_path")) else None,
        sha256=paper.get("pdf_sha256") if _nonblank(paper.get("pdf_sha256")) else None,
        physical_pages=tuple(sorted({int(p) for p in pages if type(p) is int and p > 0})),
        catalog_id=paper.get("id") if _nonblank(paper.get("id")) else None,
    )


def deduplicate_hits(hits: Iterable[LiteratureHit]) -> tuple[LiteratureHit, ...]:
    """Dedup by DOI, then version-stripped arXiv id, then normalized title."""
    merged: dict[str, LiteratureHit] = {}
    for hit in hits:
        key = hit.identity_key()
        merged[key] = merged[key].merge(hit) if key in merged else hit
    return tuple(sorted(merged.values(), key=lambda h: (h.identity_key(), h.source, h.title)))


def collect_local_evidence(spec: ProblemSpec, repo_root: Path) -> tuple[LiteratureHit, ...]:
    """Collect SHA-256-anchored seed corpus evidence and deterministic catalog hits."""
    manifest = load_corpus_manifest(repo_root)
    catalog = load_literature_catalog(repo_root)
    by_corpus_path = {
        str(paper.get("corpus_path")): paper
        for paper in catalog
        if _nonblank(paper.get("corpus_path"))
    }
    hits: list[LiteratureHit] = []

    for anchor in spec.seed_literature.get("anchors", []):
        if not isinstance(anchor, Mapping) or "path" not in anchor:
            continue
        rel = str(anchor["path"])
        pinned = manifest.get(rel)
        expected = str(anchor.get("sha256") or "")
        if pinned is None:
            raise CartographyError(f"unanchored_seed_corpus:{rel}")
        if pinned != expected:
            raise CartographyError(f"seed_corpus_sha256_mismatch:{rel}")
        paper = by_corpus_path.get(rel, {})
        pages = anchor.get("physical_pages") if isinstance(anchor.get("physical_pages"), list) else ()
        hit = _paper_to_hit(
            {
                "title": paper.get("title") or Path(rel).stem,
                "authors": paper.get("authors") or [],
                "year": paper.get("year"),
                "arxiv_id": paper.get("arxiv_id"),
                "doi": paper.get("doi"),
                "venue": paper.get("venue") or "pinned corpus",
                "abstract": paper.get("abstract") or "",
                "corpus_path": rel,
                "pdf_sha256": expected,
                "id": paper.get("id"),
            },
            source="corpus_manifest" if not paper else "corpus_manifest+catalog",
            pages=pages,
        )
        hits.append(hit)

    query_text = "\n".join(
        str(q) for q in (spec.seed_literature.get("queries") or {}).values() if _nonblank(q)
    )
    query_words = _words(query_text + "\n" + spec.central_question.get("question", ""))
    for paper in catalog:
        haystack = "\n".join(
            str(paper.get(key) or "") for key in ("title", "abstract", "venue", "techniques", "key_results")
        )
        overlap = query_words & _words(haystack)
        if len(overlap) >= 2:
            hits.append(_paper_to_hit(paper, source="catalog"))
    return deduplicate_hits(hits)


def parse_deep_research_payload(payload: Any) -> dict[str, Any]:
    """Normalize plausible Gemini Interactions API response payloads.

    The parser accepts SDK objects, mappings, or JSON strings and recursively
    extracts human-readable output text plus citation/url records without
    treating transport metadata as scientific evidence.
    """
    if isinstance(payload, str):
        try:
            payload = json.loads(payload)
        except json.JSONDecodeError:
            return {"status": "completed", "text": payload, "citations": []}
    if dataclasses.is_dataclass(payload):
        payload = dataclasses.asdict(payload)
    elif not isinstance(payload, (dict, list)) and hasattr(payload, "to_dict"):
        payload = payload.to_dict()
    elif not isinstance(payload, (dict, list)) and hasattr(payload, "__dict__"):
        payload = {
            key: value for key, value in vars(payload).items() if not key.startswith("_")
        }

    texts: list[str] = []
    citations: list[dict[str, str]] = []
    status = "completed"

    def visit(obj: Any, key_path: tuple[str, ...] = ()) -> None:
        nonlocal status
        if isinstance(obj, str):
            leaf = key_path[-1].lower() if key_path else ""
            if leaf in {"output_text", "text", "answer", "summary", "content"} and obj.strip():
                if obj.strip() not in texts:
                    texts.append(obj.strip())
            return
        if isinstance(obj, list):
            for item in obj:
                visit(item, key_path)
            return
        if not isinstance(obj, dict):
            return
        raw_status = obj.get("status") or obj.get("state")
        if isinstance(raw_status, str) and raw_status.strip():
            status = raw_status.strip().lower()
        if key_path and key_path[-1].lower() in {"citation", "citations", "source", "sources", "grounding_chunk"}:
            web = obj.get("web") if isinstance(obj.get("web"), dict) else {}
            url = obj.get("url") or obj.get("uri") or web.get("uri")
            title = obj.get("title") or web.get("title") or ""
            if _nonblank(url):
                record = {"url": str(url), "title": str(title or "")}
                if record not in citations:
                    citations.append(record)
        for key, value in obj.items():
            if isinstance(value, str) and key.lower() in {"output_text", "text", "answer", "summary"}:
                if value.strip() and value.strip() not in texts:
                    texts.append(value.strip())
            else:
                visit(value, (*key_path, str(key)))

    visit(payload)
    return {"status": status, "text": "\n\n".join(texts), "citations": citations}


class GeminiDeepResearchClient:
    """Small fail-closed wrapper around the google-genai Interactions API.

    ``client`` may be injected in tests. Without an injected client the SDK is
    imported lazily only for live execution and ``GEMINI_API_KEY`` is mandatory.
    """

    def __init__(
        self,
        *,
        api_key: str | None = None,
        client: Any = None,
        timeout_sec: float = 120.0,
        poll_interval_sec: float = 1.0,
        sleep_fn: Callable[[float], None] = time.sleep,
        monotonic_fn: Callable[[], float] = time.monotonic,
    ) -> None:
        if (
            not isinstance(timeout_sec, (int, float))
            or isinstance(timeout_sec, bool)
            or not math.isfinite(float(timeout_sec))
            or float(timeout_sec) <= 0
        ):
            raise LiveExecutionError("deep research timeout must be finite and positive")
        self.timeout_sec = float(timeout_sec)
        self.poll_interval_sec = max(0.0, float(poll_interval_sec))
        self.sleep_fn = sleep_fn
        self.monotonic_fn = monotonic_fn
        if client is not None:
            self.client = client
            return
        key = (api_key if api_key is not None else os.environ.get("GEMINI_API_KEY", "")).strip()
        if not key:
            raise LiveExecutionError("GEMINI_API_KEY missing; live Gemini execution is fail-closed")
        try:
            from google import genai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise LiveExecutionError("google-genai SDK is required for live Gemini execution") from exc
        self.client = genai.Client(api_key=key)

    def start_interaction(self, prompt: str, *, model: str) -> Any:
        if model not in _DEEP_RESEARCH_MODELS:
            raise LiveExecutionError(f"unsupported deep research model {model!r}")
        interactions = getattr(self.client, "interactions", None)
        if interactions is None or not hasattr(interactions, "create"):
            raise LiveExecutionError("google-genai client lacks interactions.create")
        return interactions.create(model=model, input=prompt, background=True)

    @staticmethod
    def _interaction_name(interaction: Any) -> str:
        if isinstance(interaction, Mapping):
            name = interaction.get("name") or interaction.get("id")
        else:
            name = getattr(interaction, "name", None) or getattr(interaction, "id", None)
        if not _nonblank(name):
            raise LiveExecutionError("deep research interaction did not return a name/id")
        return str(name)

    def poll_interaction(self, interaction: Any) -> dict[str, Any]:
        interactions = getattr(self.client, "interactions", None)
        if interactions is None or not hasattr(interactions, "get"):
            raise LiveExecutionError("google-genai client lacks interactions.get")
        name = self._interaction_name(interaction)
        deadline = self.monotonic_fn() + self.timeout_sec
        current: Any = interaction
        while True:
            current = interactions.get(name)
            parsed = parse_deep_research_payload(current)
            if parsed["status"] in {"completed", "succeeded", "success", "done"}:
                return parsed
            if parsed["status"] in {"failed", "cancelled", "canceled", "error"}:
                raise LiveExecutionError(f"deep research interaction {name} ended as {parsed['status']}")
            if self.monotonic_fn() >= deadline:
                raise LiveExecutionError(f"deep research interaction {name} timed out")
            self.sleep_fn(self.poll_interval_sec)

    def run_deep_research(self, prompt: str, *, model: str) -> dict[str, Any]:
        return self.poll_interaction(self.start_interaction(prompt, model=model))

    def generate_text(
        self,
        prompt: str,
        *,
        model: str,
        use_search_grounding: bool = False,
        thinking_level: str | None = None,
    ) -> dict[str, Any]:
        models = getattr(self.client, "models", None)
        if models is None or not hasattr(models, "generate_content"):
            raise LiveExecutionError("google-genai client lacks models.generate_content")
        config: dict[str, Any] = {}
        if use_search_grounding:
            config["tools"] = [{"google_search": {}}]
        if thinking_level:
            config["thinking_config"] = {"thinking_level": thinking_level}
        kwargs = {"model": model, "contents": prompt}
        if config:
            kwargs["config"] = config
        response = models.generate_content(**kwargs)
        return parse_deep_research_payload(response)


def _paper_record_to_hit(record: Any) -> LiteratureHit:
    return LiteratureHit(
        source="+".join(sorted(getattr(record, "sources", []) or ["external"])),
        title=str(getattr(record, "title", "")),
        authors=tuple(str(a) for a in getattr(record, "authors", []) or ()),
        year=getattr(record, "year", None),
        arxiv_id=getattr(record, "arxiv_id", None),
        doi=getattr(record, "doi", None),
        venue=str(getattr(record, "venue", "") or ""),
        abstract=str(getattr(record, "abstract", "") or ""),
        url=str(getattr(record, "url", "") or ""),
    )


def build_execution_plan(spec: ProblemSpec, *, deep_research_max: bool = False) -> tuple[dict[str, Any], ...]:
    model = MAX_DEEP_RESEARCH_MODEL if deep_research_max else DEFAULT_DEEP_RESEARCH_MODEL
    queries = spec.seed_literature.get("queries", {})
    return (
        {
            "operation": "arxiv_search",
            "query": queries.get("arxiv", ""),
            "cost_eur": 0.0,
            "network": "live_only",
        },
        {
            "operation": "semantic_scholar_search",
            "query": queries.get("semantic_scholar", ""),
            "cost_eur": 0.0,
            "network": "live_only",
        },
        {
            "operation": "openalex_search",
            "query": queries.get("semantic_scholar", ""),
            "cost_eur": 0.0,
            "network": "live_only",
        },
        {
            "operation": "gemini_deep_research",
            "model": model,
            "background": True,
            "cost_eur": "budgeted_live_only",
            "network": "live_only",
        },
        {
            "operation": "gemini_search_grounded_verification",
            "model": GEMINI_SEARCH_MODEL,
            "grounding": "google_search",
            "cost_eur": "budgeted_live_only",
            "network": "live_only",
        },
        {
            "operation": "gemini_fast_extraction",
            "model": GEMINI_EXTRACT_MODEL,
            "cost_eur": "budgeted_live_only",
            "network": "live_only",
        },
    )


def run_cartography(
    spec_path: str | Path,
    *,
    repo_root: str | Path | None = None,
    live: bool = False,
    budget_eur: float = DEFAULT_BUDGET_EUR,
    deep_research_max: bool = False,
    out_path: str | Path | None = None,
    fetch_fn: Any = None,
    sleep_fn: Callable[[float], None] = time.sleep,
    gemini_client: Any = None,
    max_results_per_api: int = 10,
) -> CartographyResult:
    """Run Stage 0. Offline mode is deterministic and performs zero network I/O."""
    root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]
    spec = load_problem_spec(spec_path)
    BudgetLedger(cap_eur=float(budget_eur))  # validate caller cap before spec-level tightening
    ledger = BudgetLedger(cap_eur=min(float(budget_eur), float(spec.compute_budget.max_daily_eur)))
    local_hits = collect_local_evidence(spec, root)
    plan = build_execution_plan(spec, deep_research_max=deep_research_max)

    if not live:
        result = CartographyResult(
            spec_id=spec.spec_id,
            mode="offline_dry_run",
            local_hits=local_hits,
            external_hits=(),
            deep_research=None,
            search_verification=None,
            extraction=None,
            execution_plan=plan,
            budget=ledger.to_dict(),
        )
    else:
        from research.literature.radar import (
            deduplicate_records,
            search_arxiv,
            search_openalex,
            search_semantic_scholar,
        )

        queries = spec.seed_literature.get("queries", {})
        model = MAX_DEEP_RESEARCH_MODEL if deep_research_max else DEFAULT_DEEP_RESEARCH_MODEL
        if hasattr(gemini_client, "run_deep_research") and hasattr(gemini_client, "generate_text"):
            client = gemini_client
        else:
            # Constructing the client first is intentional: a missing key or SDK
            # must fail closed before even free academic network egress starts.
            client = GeminiDeepResearchClient(client=gemini_client)
        records = []
        records.extend(
            search_arxiv(
                str(queries.get("arxiv", "")),
                max_results=max_results_per_api,
                fetch_fn=fetch_fn,
                sleep_fn=sleep_fn,
            )
        )
        records.extend(
            search_semantic_scholar(
                str(queries.get("semantic_scholar", "")),
                max_results=max_results_per_api,
                fetch_fn=fetch_fn,
                sleep_fn=sleep_fn,
            )
        )
        records.extend(
            search_openalex(
                str(queries.get("semantic_scholar", "")),
                max_results=max_results_per_api,
                fetch_fn=fetch_fn,
                sleep_fn=sleep_fn,
            )
        )
        external_hits = tuple(_paper_record_to_hit(r) for r in deduplicate_records(records))

        prompt = (
            "Produce a gap cartography for the following mathematical problem specification. "
            "Separate source results from conjectured extensions.\n\n"
            f"Title: {spec.title}\nQuestion: {spec.central_question.get('question', '')}\n"
            f"Targets: {json.dumps(spec.central_question.get('targets', []), ensure_ascii=False)}"
        )
        ledger = ledger.charge("gemini_deep_research", model, prompt, output_chars=4096)
        deep = client.run_deep_research(prompt, model=model)

        verification_prompt = "Verify whether the cartography citations support the claimed source results:\n" + deep.get("text", "")
        ledger = ledger.charge(
            "gemini_search_grounded_verification", GEMINI_SEARCH_MODEL, verification_prompt, output_chars=2048
        )
        verification = client.generate_text(
            verification_prompt,
            model=GEMINI_SEARCH_MODEL,
            use_search_grounding=True,
        )
        extraction_prompt = "Extract deduplicated bibliographic records and unresolved gaps as strict JSON:\n" + deep.get("text", "")
        ledger = ledger.charge("gemini_fast_extraction", GEMINI_EXTRACT_MODEL, extraction_prompt, output_chars=2048)
        extraction = client.generate_text(extraction_prompt, model=GEMINI_EXTRACT_MODEL)
        result = CartographyResult(
            spec_id=spec.spec_id,
            mode="live",
            local_hits=local_hits,
            external_hits=external_hits,
            deep_research=deep,
            search_verification=verification,
            extraction=extraction,
            execution_plan=plan,
            budget=ledger.to_dict(),
        )

    if out_path is not None:
        _write_json_atomic(Path(out_path), result.to_dict())
    return result


class LiteratureCartographer:
    """Object-oriented facade used by the orchestrator and tests."""

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]

    def run(self, spec_path: str | Path, **kwargs: Any) -> CartographyResult:
        kwargs.setdefault("repo_root", self.repo_root)
        return run_cartography(spec_path, **kwargs)


LitCartographer = LiteratureCartographer


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Stage 0 literature/gap cartography (offline by default).")
    parser.add_argument("--spec", required=True, help="Path to a validated problem spec YAML.")
    parser.add_argument("--live", action="store_true", help="Opt in to network/Gemini execution.")
    parser.add_argument("--budget-eur", type=float, default=DEFAULT_BUDGET_EUR)
    parser.add_argument("--deep-research-max", action="store_true")
    parser.add_argument("--out", default=None, help="Optional cartography JSON output path.")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        result = run_cartography(
            args.spec,
            live=bool(args.live),
            budget_eur=float(args.budget_eur),
            deep_research_max=bool(args.deep_research_max),
            out_path=args.out,
        )
    except (CartographyError, ValueError, OSError) as exc:
        print(f"LIT CARTOGRAPHER ERROR: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result.to_dict(), indent=2, sort_keys=True, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
