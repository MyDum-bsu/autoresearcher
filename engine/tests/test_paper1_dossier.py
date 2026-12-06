import json
import shutil
from pathlib import Path

from engine.dossier_builder import anchor_lint, validate_dossier
from engine.referee_panel import RefereePanel


ROOT = Path(__file__).resolve().parents[2]
DOSSIER = ROOT / 'papers/dossiers/tier1-ogu-aro-bridge'
EXPECTED_LEAKS = {
    'manuscript_leak:physical_pages:papers/tier1-ogu-aro-bridge/main.tex',
    'manuscript_leak:repo_internal_path:papers/tier1-ogu-aro-bridge/main.tex',
    'manuscript_leak:sha256_hash:papers/tier1-ogu-aro-bridge/main.tex',
    'manuscript_leak:unattested_draft:papers/tier1-ogu-aro-bridge/main.tex',
}


def test_paper1_dossier():
    structure = validate_dossier(DOSSIER, ROOT)
    assert not structure.valid
    assert set(structure.violations) == EXPECTED_LEAKS
    anchors = anchor_lint(DOSSIER, ROOT)
    assert anchors.checked > 0 and anchors.valid and not anchors.violations
    report = RefereePanel(ROOT).review(DOSSIER, live=False).to_dict()
    assert report['mode'] == 'offline_deterministic'
    assert report['decision'] == 'REJECT'
    assert len(report['blocking_issues']) == len(EXPECTED_LEAKS)
    assert all('manuscript_pipeline_leak' in issue for issue in report['blocking_issues'])
    assert report == json.loads((DOSSIER / 'referee_report.json').read_text())


def test_paper1_dossier_clean_manuscript_emits_needs_live_referee(tmp_path):
    repo = tmp_path / 'repo'
    for rel in (
        'verification/lean/AroProofs/Inventory.lean',
        'research/literature/catalog.json',
        'corpus/MANIFEST.md',
        'corpus/public-omitted-pdfs.json',
    ):
        dst = repo / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(ROOT / rel, dst)
    paper_dir = repo / 'papers/tier1-ogu-aro-bridge'
    paper_dir.mkdir(parents=True, exist_ok=True)
    (paper_dir / 'main.tex').write_text(
        '\\documentclass{article}\n\\begin{document}\nClean theorem manuscript.\n\\end{document}\n',
        encoding='utf-8',
    )
    shutil.copyfile(ROOT / 'papers/tier1-ogu-aro-bridge/main.pdf', paper_dir / 'main.pdf')
    dossier_copy = tmp_path / 'dossier'
    shutil.copytree(DOSSIER, dossier_copy)
    # Remove markdown link targets that only exist in the full repo; keep manuscript link & grounded Lean/bib/corpus
    (dossier_copy / '05_manuscript_link.md').write_text(
        '# Manuscript Link\n\n'
        '- [main.tex](papers/tier1-ogu-aro-bridge/main.tex)\n'
        '- [main.pdf](papers/tier1-ogu-aro-bridge/main.pdf)\n',
        encoding='utf-8',
    )
    for md in ('01_positive_theory.md', '02_assumption_necessity.md', '03_phase_diagram.md', '04_applicability_verdict.md'):
        (dossier_copy / md).write_text(
            '# Section\n\nGrounded lean:AroProofs.Aroform.one_d_exactness; '
            'taxonomy: exact_reformulation, policy_class_exactness, ldr_sparsity, feasibility_and_stability.\n',
            encoding='utf-8',
        )
    assert validate_dossier(dossier_copy, repo).valid
    report = RefereePanel(repo).review(dossier_copy, live=False).to_dict()
    assert report['mode'] == 'offline_deterministic'
    assert report['decision'] == 'NEEDS_LIVE_REFEREE', report['blocking_issues']
    assert report['blocking_issues'] == []
