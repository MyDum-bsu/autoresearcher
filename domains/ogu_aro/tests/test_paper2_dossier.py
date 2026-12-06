import json
import subprocess
import sys
from pathlib import Path

from engine.dossier_builder import anchor_lint, validate_dossier
from engine.referee_panel import RefereePanel
from learn.export_notebooklm_bundle import export_notebooklm_bundle

from domains.ogu_aro.program_a.sharpness import check

ROOT = Path(__file__).resolve().parents[3]
DOSSIER = ROOT / 'papers/dossiers/tier2a-closure-scheduling'


def test_paper2_dossier(tmp_path):
    structure = validate_dossier(DOSSIER, ROOT)
    assert structure.valid, structure.violations
    lint = anchor_lint(DOSSIER, ROOT)
    assert lint.checked > 0 and lint.valid and not lint.violations
    actual = RefereePanel(ROOT).review(DOSSIER, live=False).to_dict()
    assert actual['mode'] == 'offline_deterministic'
    assert actual['decision'] == 'NEEDS_LIVE_REFEREE', actual['blocking_issues']
    assert actual['blocking_issues'] == []
    stored = json.loads((DOSSIER / 'referee_report.json').read_text())
    assert stored == {**actual, 'anchor_lint': '100%', 'anchors_checked': lint.checked}
    exported = export_notebooklm_bundle(DOSSIER, tmp_path / 'bundle', repo_root=ROOT)
    assert exported.manifest_path.read_bytes() == (DOSSIER / 'notebooklm_manifest.json').read_bytes()


def test_paper2_measured_artifacts(tmp_path):
    check()
    subprocess.run(
        [sys.executable, '-B', '-m', 'domains.ogu_aro.program_a.paper2_sweep', str(tmp_path)],
        cwd=ROOT,
        check=True,
    )
    paper = ROOT / 'papers/tier2a-closure-scheduling'
    for name in ('phase_map.csv', 'memory_tradeoff.csv'):
        assert (tmp_path / name).read_bytes() == (DOSSIER / name).read_bytes() == (paper / name).read_bytes()
    for name in ('fig_phase_map.tex', 'fig_phase_map.pdf'):
        assert (DOSSIER / name).read_bytes() == (paper / name).read_bytes()
