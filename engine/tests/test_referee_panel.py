"""Offline positive and negative controls for the adversarial referee panel."""

import json
import shutil
from pathlib import Path

import pytest

from engine.dossier_builder import _minimal_pdf_bytes
from engine.referee_panel import (
    DEFAULT_FORMALIST_MODEL,
    DEFAULT_VLM_MODEL,
    RefereePanel,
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


def test_positive_control_accepts_valid_dossier(tmp_path):
    verdict = RefereePanel(REPO_ROOT).review(write_valid_dossier(tmp_path / "dossier"))
    assert verdict.decision == "ACCEPT"
    assert verdict.blocking_issues == ()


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


def test_default_live_models_are_carbon_and_neon():
    assert DEFAULT_FORMALIST_MODEL == "gemini-4-carbon"
    assert DEFAULT_VLM_MODEL == "gemini-4-neon"
