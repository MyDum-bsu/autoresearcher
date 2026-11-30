"""Offline regression tests for Stage 0 literature cartography."""

import json
from pathlib import Path

import pytest

from engine.lit_cartographer import (
    DEFAULT_DEEP_RESEARCH_MODEL,
    MAX_DEEP_RESEARCH_MODEL,
    BudgetLedger,
    CartographyBudgetError,
    LiteratureHit,
    deduplicate_hits,
    parse_deep_research_payload,
    run_cartography,
)

REPO_ROOT = Path(__file__).resolve().parents[2]
SPEC = REPO_ROOT / "domains/ogu_aro/problem_specs/tier1_ogu_aro_bridge.yaml"


def hit(title, **kw):
    return LiteratureHit(source=kw.pop("source", "test"), title=title, **kw)


def test_offline_cartography_has_corpus_hits_dry_run_plan_and_zero_network():
    result = run_cartography(SPEC, repo_root=REPO_ROOT, live=False)
    assert result.mode == "offline_dry_run"
    assert result.external_hits == ()
    assert result.deep_research is None
    assert result.budget["spent_eur"] == 0.0
    paths = {h.corpus_path for h in result.local_hits if h.corpus_path}
    assert "corpus/our_papers/A4_Дмитрук_2022.pdf" in paths
    assert "corpus/02_BenTal_Goryashko_etal_2004.pdf" in paths
    ops = {row["operation"] for row in result.execution_plan}
    assert {"arxiv_search", "semantic_scholar_search", "openalex_search", "gemini_deep_research"} <= ops
    deep = next(row for row in result.execution_plan if row["operation"] == "gemini_deep_research")
    assert deep["model"] == DEFAULT_DEEP_RESEARCH_MODEL
    assert deep["background"] is True


def test_deep_research_max_is_explicit_opt_in():
    result = run_cartography(SPEC, repo_root=REPO_ROOT, deep_research_max=True)
    deep = next(row for row in result.execution_plan if row["operation"] == "gemini_deep_research")
    assert deep["model"] == MAX_DEEP_RESEARCH_MODEL


def test_deduplicates_by_doi_arxiv_and_normalized_title():
    rows = [
        hit("Affine Rules in Robust Optimization", doi="10.1/ABC", source="a"),
        hit("Affine rules in robust optimization!", doi="10.1/abc", source="b"),
        hit("Different title", arxiv_id="2401.00001v3", source="a"),
        hit("Different title", arxiv_id="2401.00001", source="b"),
        hit("Exact   Reformulation", source="a"),
        hit("exact reformulation", source="b"),
    ]
    out = deduplicate_hits(rows)
    assert len(out) == 3
    assert any("a" in h.source and "b" in h.source for h in out)


def test_budget_ledger_rejects_cap_above_three_and_overspend():
    with pytest.raises(CartographyBudgetError):
        BudgetLedger(3.01)
    with pytest.raises(CartographyBudgetError):
        run_cartography(SPEC, repo_root=REPO_ROOT, budget_eur=3.01)
    ledger = BudgetLedger(0.051)
    with pytest.raises(CartographyBudgetError, match="budget_exceeded"):
        ledger.charge("deep", DEFAULT_DEEP_RESEARCH_MODEL, "x" * 1000, output_chars=1000)


def test_deep_research_payload_parses_output_and_citations():
    payload = {
        "status": "completed",
        "response": {"output_text": "Gap summary", "citations": [{"title": "Paper", "uri": "https://example.test/x"}]},
    }
    parsed = parse_deep_research_payload(payload)
    assert parsed["status"] == "completed"
    assert "Gap summary" in parsed["text"]
    assert parsed["citations"] == [{"url": "https://example.test/x", "title": "Paper"}]


def test_live_is_fail_closed_on_budget_before_gemini(monkeypatch):
    import research.literature.radar as radar

    for name in ("search_arxiv", "search_semantic_scholar", "search_openalex"):
        monkeypatch.setattr(radar, name, lambda *a, **k: [])

    class Gemini:
        def run_deep_research(self, prompt, *, model):
            return {"status": "completed", "text": "x", "citations": []}

        def generate_text(self, prompt, **kwargs):
            return {"status": "completed", "text": "x", "citations": []}

    with pytest.raises(CartographyBudgetError):
        run_cartography(SPEC, repo_root=REPO_ROOT, live=True, budget_eur=0.01, gemini_client=Gemini())


def test_mocked_live_deep_research_and_model_payloads(monkeypatch, tmp_path):
    import research.literature.radar as radar

    class R:
        def __init__(self, source):
            self.title = "External"
            self.authors = ["A"]
            self.year = 2026
            self.arxiv_id = "2601.00001"
            self.doi = None
            self.venue = source
            self.abstract = ""
            self.url = ""
            self.sources = [source]

    monkeypatch.setattr(radar, "search_arxiv", lambda *a, **k: [R("arxiv")])
    monkeypatch.setattr(radar, "search_semantic_scholar", lambda *a, **k: [])
    monkeypatch.setattr(radar, "search_openalex", lambda *a, **k: [])

    calls = []

    class Gemini:
        def run_deep_research(self, prompt, *, model):
            calls.append(("deep", model))
            return {"status": "completed", "text": "Deep output", "citations": []}

        def generate_text(self, prompt, **kwargs):
            calls.append(("generate", kwargs["model"], kwargs.get("use_search_grounding", False)))
            return {"status": "completed", "text": "ok", "citations": []}

    out = tmp_path / "cartography.json"
    result = run_cartography(
        SPEC,
        repo_root=REPO_ROOT,
        live=True,
        deep_research_max=True,
        gemini_client=Gemini(),
        out_path=out,
    )
    assert result.mode == "live"
    assert calls[0] == ("deep", MAX_DEEP_RESEARCH_MODEL)
    assert ("generate", "gemini-4-neon", True) in calls
    assert any(row[1] == "gemini-4-hydrogen" for row in calls if row[0] == "generate")
    assert result.budget["spent_eur"] > 0
    assert json.loads(out.read_text())["mode"] == "live"
