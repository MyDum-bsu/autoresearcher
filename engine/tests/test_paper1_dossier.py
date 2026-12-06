import json
from pathlib import Path

from engine.dossier_builder import anchor_lint, validate_dossier
from engine.referee_panel import RefereePanel


ROOT = Path(__file__).resolve().parents[2]
DOSSIER = ROOT / 'papers/dossiers/tier1-ogu-aro-bridge'


def test_paper1_dossier():
    structure = validate_dossier(DOSSIER, ROOT)
    assert structure.valid, structure.violations
    anchors = anchor_lint(DOSSIER, ROOT)
    assert anchors.checked > 0 and anchors.valid and not anchors.violations
    report = RefereePanel(ROOT).review(DOSSIER, live=False).to_dict()
    assert report['mode'] == 'offline_deterministic'
    assert report['decision'] == 'NEEDS_LIVE_REFEREE', report['blocking_issues']
    assert report['blocking_issues'] == []
    assert report == json.loads((DOSSIER / 'referee_report.json').read_text())
