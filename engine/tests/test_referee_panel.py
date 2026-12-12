"""Offline positive and negative controls for the adversarial referee panel."""

import json
import shutil
from pathlib import Path

import pytest

from engine.dossier_builder import _minimal_pdf_bytes
from engine.referee_panel import (
    DEFAULT_ANTHROPIC_REFEREE_MODEL,
    DEFAULT_EDITOR_MODEL,
    DEFAULT_FORMALIST_MODEL,
    DEFAULT_GOOGLE_REFEREE_MODEL,
    DEFAULT_OPENAI_REFEREE_MODEL,
    DEFAULT_VLM_MODEL,
    AnthropicReviewClient,
    FamilyReview,
    GeminiReviewClient,
    OpenAIReviewClient,
    RefereeBudgetError,
    RefereeError,
    RefereePanel,
    RefereeReport,
    RefereeVerdict,
    ReviewBudgetLedger,
    build_verdict,
    validate_referee_model,
)

REPO_ROOT = Path(__file__).resolve().parents[2]
LEAN = "AroProofs.Aroform.one_d_exactness"
CORPUS = "corpus/02_BenTal_Goryashko_etal_2004.pdf"


def write_valid_dossier(d: Path):
    d.mkdir(parents=True)
    taxonomy = ["exact_reformulation", "policy_class_exactness", "ldr_sparsity", "feasibility_and_stability"]
    (d / "taxonomy.json").write_text(json.dumps({"taxonomy": taxonomy}), encoding="utf-8")
    (d / "01_positive_theory.md").write_text(
        f"# Theory\n\nGrounded evidence lean:{LEAN}; see \\cite{{bn99}} and {CORPUS}.\n",
        encoding="utf-8",
    )
    claim = {
        "kind": "positive_theorem",
        "taxonomy": "exact_reformulation",
        "is_parametric": True,
        "parameter_quantification": "all n",
        "approximate": True,
        "certificate": {"lower_bound": 0, "upper_bound": 0, "tolerance": 0},
    }
    (d / "anti_toy_claims.json").write_text(json.dumps({"claims": [claim]}), encoding="utf-8")
    cert = {
        "lower_bound": "0", "upper_bound": "0", "policy_value": "0", "tolerance": "0",
        "taxonomy": "exact_reformulation", "lower_method": "exact_lp", "upper_method": "replay",
    }
    (d / "certificates.json").write_text(json.dumps({"certificates": [cert]}), encoding="utf-8")
    inv = {"hypotheses": [{"id": "H1", "assumptions": ["box"], "status": "proved", "evidence": f"lean:{LEAN}"}]}
    (d / "theorem_inventory.json").write_text(json.dumps(inv), encoding="utf-8")
    rows = [{"hypothesis_id": "H1", "dropped_assumption": "box", "outcome": "witness", "witness_id": "D1"}]
    (d / "02_assumption_necessity.json").write_text(json.dumps(rows), encoding="utf-8")
    (d / "fig_phase_map.pdf").write_bytes(_minimal_pdf_bytes())
    return d


def test_offline_valid_dossier_emits_needs_live_referee_never_accept(tmp_path):
    verdict = RefereePanel(REPO_ROOT).review(write_valid_dossier(tmp_path / "dossier"))
    assert verdict.mode == "offline_deterministic"
    assert verdict.decision == "NEEDS_LIVE_REFEREE"
    assert verdict.blocking_issues == ()
    assert verdict.family_reviews == ()


def test_rejects_ungrounded_lean_decl(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    (d / "01_positive_theory.md").write_text("lean:Fake.Ungrounded\n", encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d)
    assert verdict.decision == "REJECT"
    assert any("ungrounded_lean_decl" in x for x in verdict.blocking_issues)


def test_rejects_ungrounded_lean_decl_in_theorem_inventory_evidence(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    inv = json.loads((d / "theorem_inventory.json").read_text(encoding="utf-8"))
    inv["hypotheses"][0]["evidence"] = "lean:Fake.InventoryEvidence"
    (d / "theorem_inventory.json").write_text(json.dumps(inv), encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d)
    assert verdict.decision == "REJECT"
    assert any("ungrounded_lean_decl" in x for x in verdict.blocking_issues)


def test_rejects_missing_assumption_ablation(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    (d / "02_assumption_necessity.json").write_text("[]", encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d)
    assert verdict.decision == "REJECT"
    assert any("missing_assumption_ablation" in x for x in verdict.blocking_issues)


def test_rejects_invalid_two_sided_certificate(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    bad = {
        "lower_bound": "2", "upper_bound": "1", "policy_value": "1", "tolerance": "10",
        "taxonomy": "exact_reformulation", "lower_method": "exact_lp", "upper_method": "replay",
    }
    (d / "certificates.json").write_text(json.dumps({"certificates": [bad]}), encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d)
    assert verdict.decision == "REJECT"
    assert any("invalid_two_sided_certificate" in x for x in verdict.blocking_issues)


def test_rejects_latex_undefined_citation_in_log(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    (d / "main.log").write_text("Citation foo on page 1 undefined\n", encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d)
    assert verdict.decision == "REJECT"
    assert any("latex_undefined_reference_or_citation" in x for x in verdict.blocking_issues)


def test_default_live_models_purge_carbon_and_enforce_d76_canon():
    assert DEFAULT_FORMALIST_MODEL == "gemini-4-neon"
    assert DEFAULT_EDITOR_MODEL == "gemini-4-neon"
    assert DEFAULT_VLM_MODEL == "gemini-4-neon"
    assert DEFAULT_GOOGLE_REFEREE_MODEL == "gemini-4-neon"
    assert DEFAULT_OPENAI_REFEREE_MODEL == "gpt-6.3-astra"
    assert DEFAULT_ANTHROPIC_REFEREE_MODEL == "claude-opus-5.5"
    assert RefereeReport is RefereeVerdict

    for banned in ("gemini-4-carbon", "GEMINI-4-CARBON", "google/gemini-4-carbon"):
        with pytest.raises(RefereeError, match="gemini-4-carbon"):
            validate_referee_model(banned)
        with pytest.raises(RefereeError):
            ReviewBudgetLedger().charge("formalist_live_review", banned, 100)

    # Anthropic claude-opus-5.5 is banned for standalone formalist/editor roles, allowed only for 3-family referee
    with pytest.raises(RefereeError):
        validate_referee_model("claude-opus-5.5", family="anthropic", role="formalist")
    assert validate_referee_model("claude-opus-5.5", family="anthropic", role="referee_panel") == "claude-opus-5.5"

    # Cross-provider spoofing prefix rejected fail-closed
    with pytest.raises(RefereeError):
        validate_referee_model("openai/gemini-4-neon", family="google")
    with pytest.raises(RefereeError):
        validate_referee_model("openai/gemini-4-neon")
    with pytest.raises(RefereeError):
        GeminiReviewClient(client=object(), timeout_sec=True)  # type: ignore[arg-type]


def _substantive_review(score: str = "8.5", extra_lines: str = "") -> str:
    body = (
        "Formalist and editorial evaluation: every theorem statement in the dossier is anchored "
        "to verified Lean 4 declarations with zero custom axioms, the two-sided bounds match "
        "exact rational certificates, and the assumption-necessity table supplies executable "
        "counterexamples for each dropped hypothesis without toy-dimension extrapolation."
    )
    assert len(body) >= 200
    parts = [f"VENUE_SCORE: {score}/10", body]
    if extra_lines:
        parts.append(extra_lines)
    return "\n".join(parts)


class _StubGeminiTransport:
    def __init__(self, text_response: str, pdf_response: str = "NO FINDINGS") -> None:
        self.text_response = text_response
        self.pdf_response = pdf_response
        self.calls: list[dict] = []
        self.models = self

    def generate_content(self, *, model: str, contents, config: dict):
        self.calls.append({"model": model, "contents": contents, "config": config})
        if isinstance(contents, list):
            return type("Resp", (), {"text": self.pdf_response})()
        return type("Resp", (), {"text": self.text_response})()


class _StubOpenAITransport:
    def __init__(self, text_response: str) -> None:
        self.text_response = text_response
        self.calls: list[dict] = []
        self.responses = self

    def create(self, *, model: str, input: str, reasoning: dict | None = None, timeout: float | None = None):
        self.calls.append({"model": model, "input": input, "reasoning": reasoning, "timeout": timeout})
        return type("Resp", (), {"output_text": self.text_response})()


class _StubAnthropicTransport:
    def __init__(self, text_response: str) -> None:
        self.text_response = text_response
        self.calls: list[dict] = []
        self.messages = self

    def create(self, *, model: str, max_tokens: int, messages: list, timeout: float | None = None):
        self.calls.append({"model": model, "max_tokens": max_tokens, "messages": messages, "timeout": timeout})
        block = type("Block", (), {"text": self.text_response})()
        return type("Resp", (), {"content": [block]})()


def test_banned_carbon_rejected_before_transport_call():
    stub_g = _StubGeminiTransport(_substantive_review())
    with pytest.raises(RefereeError, match="gemini-4-carbon"):
        GeminiReviewClient(client=stub_g).review_text("audit", model="gemini-4-carbon", grounded_search=True)
    with pytest.raises(RefereeError, match="gemini-4-carbon"):
        GeminiReviewClient(client=stub_g).review_pdf("audit", b"%PDF-1.4\n", model="gemini-4-carbon")
    assert stub_g.calls == []

    stub_o = _StubOpenAITransport(_substantive_review())
    with pytest.raises(RefereeError):
        OpenAIReviewClient(client=stub_o).review_text("audit", model="gemini-4-carbon")
    with pytest.raises(RefereeError):
        OpenAIReviewClient(client=stub_o).review_text("audit", model="unauthorized-openai-model")
    assert stub_o.calls == []

    stub_a = _StubAnthropicTransport(_substantive_review())
    with pytest.raises(RefereeError):
        AnthropicReviewClient(client=stub_a).review_text("audit", model="gemini-4-carbon")
    with pytest.raises(RefereeError):
        AnthropicReviewClient(client=stub_a).review_text("audit", model="unauthorized-anthropic-model")
    assert stub_a.calls == []


def test_prebaked_family_reviews_and_direct_accept_forgery_are_blocked(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    critique = "X" * 240
    prebaked = (
        FamilyReview(family="google", model="gemini-4-neon", grounded_search=True, venue_score=9.0, critique_text=critique),
        FamilyReview(family="openai", model="gpt-6.3-astra", grounded_search=False, venue_score=9.0, critique_text=critique),
        FamilyReview(family="anthropic", model="claude-opus-5.5", grounded_search=False, venue_score=9.0, critique_text=critique),
    )

    # Caller-supplied family_reviews= injection into RefereePanel.review is explicitly forbidden
    with pytest.raises(RefereeError, match="family_reviews"):
        RefereePanel(REPO_ROOT).review(d, live=True, family_reviews=prebaked)
    with pytest.raises(RefereeError, match="family_reviews"):
        RefereePanel(REPO_ROOT).review(d, live=False, family_reviews=())

    # build_verdict with prebaked reviews (no live transport receipt) MUST NEVER emit ACCEPT
    verdict = build_verdict((), (), (), mode="live_3family", family_reviews=prebaked)
    assert verdict.decision == "NEEDS_LIVE_REFEREE"

    # Direct RefereeReport / RefereeVerdict instantiation cannot forge ACCEPT
    with pytest.raises(RefereeError):
        RefereeReport(
            decision="ACCEPT",
            mode="offline_deterministic",
            formalist_findings=(),
            editor_findings=(),
            vlm_findings=(),
            blocking_issues=(),
        )
    with pytest.raises(RefereeError):
        RefereeReport(
            decision="ACCEPT",
            mode="live_3family",
            formalist_findings=(),
            editor_findings=(),
            vlm_findings=(),
            blocking_issues=(),
            family_reviews=prebaked,
        )


def test_live_3family_without_credentials_fails_closed_to_needs_live_referee(tmp_path, monkeypatch):
    for key in ("GEMINI_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"):
        monkeypatch.delenv(key, raising=False)
    d = write_valid_dossier(tmp_path / "dossier")
    verdict = RefereePanel(REPO_ROOT).review(d, live=True)
    assert verdict.mode == "live_3family"
    assert verdict.decision == "NEEDS_LIVE_REFEREE"


def test_live_3family_invalid_dossier_without_credentials_still_rejects(tmp_path, monkeypatch):
    for key in ("GEMINI_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"):
        monkeypatch.delenv(key, raising=False)
    d = write_valid_dossier(tmp_path / "dossier")
    (d / "01_positive_theory.md").write_text("lean:Fake.Ungrounded\n", encoding="utf-8")
    verdict = RefereePanel(REPO_ROOT).review(d, live=True)
    assert verdict.decision == "REJECT"
    assert any("ungrounded_lean_decl" in x for x in verdict.blocking_issues)


def test_live_3family_transport_boundary_accepts_only_when_all_invariants_hold(tmp_path):
    d = write_valid_dossier(tmp_path / "dossier")
    g = _StubGeminiTransport(_substantive_review("8.0"))
    o = _StubOpenAITransport(_substantive_review("8.5"))
    a = _StubAnthropicTransport(_substantive_review("9.0"))

    verdict = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=g,
        openai_client=o,
        anthropic_client=a,
    )
    assert verdict.mode == "live_3family"
    assert verdict.decision == "ACCEPT"
    assert verdict.blocking_issues == ()
    assert len(verdict.family_reviews) == 3
    assert {r.family for r in verdict.family_reviews} == {"google", "openai", "anthropic"}

    # Verify exact transport-boundary contract (grounded_search=True for Google Neon, Astra, Opus)
    text_calls = [c for c in g.calls if isinstance(c["contents"], str)]
    assert len(text_calls) == 1
    assert text_calls[0]["model"] == "gemini-4-neon"
    assert text_calls[0]["config"].get("tools") == [{"google_search": {}}]
    pdf_calls = [c for c in g.calls if isinstance(c["contents"], list)]
    assert len(pdf_calls) == 1
    assert pdf_calls[0]["model"] == "gemini-4-neon"
    assert len(o.calls) == 1 and o.calls[0]["model"] == "gpt-6.3-astra"
    assert len(a.calls) == 1 and a.calls[0]["model"] == "claude-opus-5.5"


def test_live_3family_rejects_short_critique_low_score_missing_score_and_partial_panel(tmp_path, monkeypatch):
    for key in ("GEMINI_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"):
        monkeypatch.delenv(key, raising=False)
    d = write_valid_dossier(tmp_path / "dossier")

    # 1. Critique under 200 chars -> NEEDS_LIVE_REFEREE (never ACCEPT)
    short_review = "VENUE_SCORE: 9.0/10\n" + ("A" * 199)
    verdict_short = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=_StubGeminiTransport(short_review),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert verdict_short.decision == "NEEDS_LIVE_REFEREE"

    # 2. Missing explicit numeric score -> NEEDS_LIVE_REFEREE (never ACCEPT)
    no_score = "Substantive critique without numeric score. " * 10
    verdict_no_score = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(no_score),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert verdict_no_score.decision == "NEEDS_LIVE_REFEREE"

    # 3. Venue score below 8.0 (boundary 7.9) -> REJECT (never ACCEPT)
    verdict_low = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(_substantive_review("7.9")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert verdict_low.decision == "REJECT"
    assert any("venue_score_below_threshold" in x for x in verdict_low.blocking_issues)

    # 4. Blocking P1 finding despite score >= 8.0 -> REJECT
    verdict_p1 = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0", "P1 novelty_overlap: Duplicates prior theorem")),
    )
    assert verdict_p1.decision == "REJECT"
    assert any("novelty_overlap" in x for x in verdict_p1.blocking_issues)

    # 5. Only 2 of 3 families present -> NEEDS_LIVE_REFEREE (never ACCEPT)
    verdict_two = RefereePanel(REPO_ROOT).review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=None,
    )
    assert verdict_two.decision == "NEEDS_LIVE_REFEREE"

    # 6. Budget cap exceeded -> RefereeBudgetError
    with pytest.raises(RefereeBudgetError):
        RefereePanel(REPO_ROOT).review(
            d,
            live=True,
            budget_eur=0.05,
            google_client=_StubGeminiTransport(_substantive_review("9.0")),
            openai_client=_StubOpenAITransport(_substantive_review("9.0")),
            anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
        )


def test_live_3family_blocks_accept_when_dossier_has_toy_scaling_or_manuscript_leak(tmp_path):
    # Toy-dimension scaling claim -> REJECT even if all 3 live reviewers score 9.5/10
    d1 = write_valid_dossier(tmp_path / "d_toy")
    toy_claim = {
        "kind": "positive_theorem",
        "taxonomy": "exact_reformulation",
        "is_parametric": True,
        "parameter_quantification": "scalable high-dimensional algorithm",
        "claims_scalability": True,
        "dimensions": {"d": 8, "T": 10},
        "approximate": True,
        "certificate": {"lower_bound": 0, "upper_bound": 0, "tolerance": 0},
    }
    (d1 / "anti_toy_claims.json").write_text(json.dumps({"claims": [toy_claim]}), encoding="utf-8")
    v1 = RefereePanel(REPO_ROOT).review(
        d1,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.5")),
        openai_client=_StubOpenAITransport(_substantive_review("9.5")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.5")),
    )
    assert v1.decision == "REJECT"
    assert any("toy_dimension_scaling_claim" in x for x in v1.blocking_issues)

    # Pipeline artifact leak inside dossier .tex -> REJECT both offline and live
    d2 = write_valid_dossier(tmp_path / "d_leak")
    (d2 / "main.tex").write_text("Status: unattested\\_draft; run domains.ogu_aro.foo\n", encoding="utf-8")
    v2_off = RefereePanel(REPO_ROOT).review(d2, live=False)
    assert v2_off.decision == "REJECT"
    assert any("manuscript_pipeline_leak" in x for x in v2_off.blocking_issues)
    v2_live = RefereePanel(REPO_ROOT).review(
        d2,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.5")),
        openai_client=_StubOpenAITransport(_substantive_review("9.5")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.5")),
    )
    assert v2_live.decision == "REJECT"
    assert any("manuscript_pipeline_leak" in x for x in v2_live.blocking_issues)


def test_live_3family_edge_cases_boundaries_linked_manuscript_and_idempotency(tmp_path):
    d = write_valid_dossier(tmp_path / "d_edge")

    # 1. Exact boundary: 200-char critique and 8.0 score -> ACCEPT; repeated invocation identical
    exact_200 = "VENUE_SCORE: 8.0\n" + ("B" * 200)
    panel = RefereePanel(REPO_ROOT)
    v_a = panel.review(
        d,
        mode="live_3family",
        google_client=_StubGeminiTransport(exact_200),
        openai_client=_StubOpenAITransport(exact_200),
        anthropic_client=_StubAnthropicTransport(exact_200),
    )
    v_b = panel.review(
        d,
        mode="live_3family",
        google_client=_StubGeminiTransport(exact_200),
        openai_client=_StubOpenAITransport(exact_200),
        anthropic_client=_StubAnthropicTransport(exact_200),
    )
    assert v_a.decision == "ACCEPT"
    assert v_a.to_dict() == v_b.to_dict()

    # 2. Conflicting mode/live flags rejected fail-closed
    with pytest.raises(RefereeError):
        panel.review(d, live=True, mode="offline_deterministic")
    with pytest.raises(RefereeError):
        panel.review(d, mode="unknown_mode")

    # 3. Google without grounded_search=True MUST NEVER emit ACCEPT
    v_ungrounded = panel.review(
        d,
        live=True,
        google_grounded_search=False,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert v_ungrounded.decision == "NEEDS_LIVE_REFEREE"

    # 4. Boilerplate-padded critique and conflicting/out-of-range scores MUST NEVER emit ACCEPT
    boilerplate = "VENUE_SCORE: 9.0/10\n" + ("NO FINDINGS\n" * 40)
    v_boiler = panel.review(
        d,
        live=True,
        google_client=_StubGeminiTransport(boilerplate),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert v_boiler.decision == "NEEDS_LIVE_REFEREE"

    conflicting_scores = "VENUE_SCORE: 9.0/10\nVENUE_SCORE: 4.0/10\n" + ("C" * 220)
    v_conflict = panel.review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(conflicting_scores),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.0")),
    )
    assert v_conflict.decision == "NEEDS_LIVE_REFEREE"

    out_of_range = "VENUE_SCORE: 15.0/10\n" + ("D" * 220)
    v_oor = panel.review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.0")),
        openai_client=_StubOpenAITransport(_substantive_review("9.0")),
        anthropic_client=_StubAnthropicTransport(out_of_range),
    )
    assert v_oor.decision == "NEEDS_LIVE_REFEREE"

    # 5. Linked manuscript with pipeline leaks: P1 blocking REJECT in BOTH offline and live_3family
    paper_dir = tmp_path / "repo" / "papers" / "leaky-paper"
    paper_dir.mkdir(parents=True)
    (paper_dir / "main.tex").write_text("See physical pp.~2--6 and Run-02.\n", encoding="utf-8")
    (paper_dir / "main.pdf").write_bytes(_minimal_pdf_bytes())
    # Copy lean inventory & catalog into tmp_path/repo so anchor_lint works
    inv_dst = tmp_path / "repo" / "verification/lean/AroProofs/Inventory.lean"
    inv_dst.parent.mkdir(parents=True)
    shutil.copyfile(REPO_ROOT / "verification/lean/AroProofs/Inventory.lean", inv_dst)
    cat_dst = tmp_path / "repo" / "research/literature/catalog.json"
    cat_dst.parent.mkdir(parents=True)
    shutil.copyfile(REPO_ROOT / "research/literature/catalog.json", cat_dst)
    corpus_dst = tmp_path / "repo" / "corpus"
    corpus_dst.mkdir(parents=True)
    shutil.copyfile(REPO_ROOT / "corpus/MANIFEST.md", corpus_dst / "MANIFEST.md")
    shutil.copyfile(REPO_ROOT / "corpus/public-omitted-pdfs.json", corpus_dst / "public-omitted-pdfs.json")
    rubric_dst = tmp_path / "repo" / "pipeline/review-rubrics"
    rubric_dst.mkdir(parents=True)
    shutil.copyfile(REPO_ROOT / "pipeline/review-rubrics/formalist.md", rubric_dst / "formalist.md")
    shutil.copyfile(REPO_ROOT / "pipeline/review-rubrics/siam-editor.md", rubric_dst / "siam-editor.md")
    (d / "05_manuscript_link.md").write_text(
        "- [tex](papers/leaky-paper/main.tex)\n- [pdf](papers/leaky-paper/main.pdf)\n",
        encoding="utf-8",
    )
    repo_panel = RefereePanel(tmp_path / "repo")
    v_linked_off = repo_panel.review(d, live=False)
    assert v_linked_off.decision == "REJECT"
    assert any(f.code == "manuscript_pipeline_leak" and f.severity == "P1" for f in v_linked_off.editor_findings)
    assert any("manuscript_pipeline_leak" in x for x in v_linked_off.blocking_issues)
    v_linked_live = repo_panel.review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.5")),
        openai_client=_StubOpenAITransport(_substantive_review("9.5")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.5")),
    )
    assert v_linked_live.decision == "REJECT"
    assert any("manuscript_pipeline_leak" in x for x in v_linked_live.blocking_issues)

    # Sanitizing the linked manuscript restores NEEDS_LIVE_REFEREE offline and ACCEPT under live_3family
    (paper_dir / "main.tex").write_text(
        "\\documentclass{article}\n\\begin{document}\nClean theorem statement.\n\\end{document}\n",
        encoding="utf-8",
    )
    v_clean_off = repo_panel.review(d, live=False)
    assert v_clean_off.decision == "NEEDS_LIVE_REFEREE"
    assert v_clean_off.blocking_issues == ()
    v_clean_live = repo_panel.review(
        d,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("9.5")),
        openai_client=_StubOpenAITransport(_substantive_review("9.5")),
        anthropic_client=_StubAnthropicTransport(_substantive_review("9.5")),
    )
    assert v_clean_live.decision == "ACCEPT"

    # 6. OpenAI chat.completions transport fallback also works with gpt-6.3-astra
    class _StubOpenAIChatTransport:
        def __init__(self, text_response: str) -> None:
            self.text_response = text_response
            self.calls: list[dict] = []
            self.chat = type("Chat", (), {"completions": self})()

        def create(self, *, model: str, messages: list, reasoning_effort: str | None = None, timeout: float | None = None):
            self.calls.append({"model": model, "messages": messages, "reasoning_effort": reasoning_effort})
            msg = type("Msg", (), {"content": self.text_response})()
            choice = type("Choice", (), {"message": msg})()
            return type("Resp", (), {"choices": [choice]})()

    chat_o = _StubOpenAIChatTransport(_substantive_review("8.5"))
    d_clean = write_valid_dossier(tmp_path / "d_chat")
    v_chat = panel.review(
        d_clean,
        live=True,
        google_client=_StubGeminiTransport(_substantive_review("8.5")),
        openai_client=chat_o,
        anthropic_client=_StubAnthropicTransport(_substantive_review("8.5")),
    )
    assert v_chat.decision == "ACCEPT"
    assert len(chat_o.calls) == 1 and chat_o.calls[0]["model"] == "gpt-6.3-astra"
