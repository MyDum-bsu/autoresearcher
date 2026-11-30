"""End-to-end offline wiring test for the Stage 0-6 orchestrator."""

import json
import shutil
import subprocess
import sys
from pathlib import Path

from engine.orchestrator import CartographerOrchestrator

REPO_ROOT = Path(__file__).resolve().parents[2]
SPEC = REPO_ROOT / "domains/ogu_aro/problem_specs/tier1_ogu_aro_bridge.yaml"


def test_orchestrator_end_to_end_offline_on_tier1_spec(tmp_path):
    out = tmp_path / "run"
    result = CartographerOrchestrator(REPO_ROOT).run_spec(SPEC, out, live=False)
    assert result.spec_id == "tier1_ogu_aro_bridge"
    assert result.stage_order == (
        "spec_schema", "lit_cartographer", "phase_sweep", "hypothesis_tree_graveyard",
        "anti_toy_gate", "certificates_domain_adapter", "referee_panel", "dossier_builder",
    )
    assert (out / "stage0_cartography.json").is_file()
    assert (out / "phase_map.csv").is_file()
    assert (out / "phase_summary.json").is_file()
    assert (out / "hypothesis_tree.json").is_file()
    assert (out / "stage4_domain_adapter.json").is_file()
    assert (out / "dossier" / "certificates.json").is_file()
    assert (out / "orchestration_report.json").is_file()
    report = json.loads((out / "orchestration_report.json").read_text())
    assert report["referee_verdict"]["decision"] == "REJECT"
    assert any("missing_theorem_evidence" in x for x in report["referee_verdict"]["blocking_issues"])
    assert result.dossier_valid is False


def test_orchestrator_cli_offline(tmp_path):
    out = tmp_path / "cli-run"
    proc = subprocess.run(
        [sys.executable, "-B", "-m", "engine.orchestrator", "--spec", str(SPEC), "--out", str(out)],
        cwd=REPO_ROOT,
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    assert json.loads(proc.stdout)["spec_id"] == "tier1_ogu_aro_bridge"
