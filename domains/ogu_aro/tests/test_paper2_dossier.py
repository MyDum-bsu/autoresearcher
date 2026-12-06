import json
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

from engine.dossier_builder import anchor_lint, validate_dossier
from engine.referee_panel import RefereePanel
from learn.export_notebooklm_bundle import NotebookLMExportError, export_notebooklm_bundle

from domains.ogu_aro.program_a.sharpness import check

ROOT = Path(__file__).resolve().parents[3]
DOSSIER = ROOT / 'papers/dossiers/tier2a-closure-scheduling'
EXPECTED_LEAKS = {
    'manuscript_leak:graveyard_id:papers/tier2a-closure-scheduling/main.tex',
    'manuscript_leak:physical_pages:papers/tier2a-closure-scheduling/main.tex',
    'manuscript_leak:repo_internal_path:papers/tier2a-closure-scheduling/main.tex',
    'manuscript_leak:run_id:papers/tier2a-closure-scheduling/main.tex',
    'manuscript_leak:sha256_hash:papers/tier2a-closure-scheduling/main.tex',
    'manuscript_leak:unattested_draft:papers/tier2a-closure-scheduling/main.tex',
}


def test_paper2_dossier(tmp_path):
    structure = validate_dossier(DOSSIER, ROOT)
    assert not structure.valid
    assert set(structure.violations) == EXPECTED_LEAKS
    lint = anchor_lint(DOSSIER, ROOT)
    assert lint.checked > 0 and lint.valid and not lint.violations
    actual = RefereePanel(ROOT).review(DOSSIER, live=False).to_dict()
    assert actual['mode'] == 'offline_deterministic'
    assert actual['decision'] == 'REJECT'
    assert len(actual['blocking_issues']) == len(EXPECTED_LEAKS)
    assert all('manuscript_pipeline_leak' in issue for issue in actual['blocking_issues'])
    stored = json.loads((DOSSIER / 'referee_report.json').read_text())
    assert stored == {**actual, 'anchor_lint': '100%', 'anchors_checked': lint.checked}
    # Strict export must fail closed when the linked manuscript contains pipeline artifact leaks
    with pytest.raises(NotebookLMExportError, match='manuscript_leak'):
        export_notebooklm_bundle(DOSSIER, tmp_path / 'strict_bundle', repo_root=ROOT)
    # Explicit draft export (require_valid=False) matches the stored manifest deterministically
    exported = export_notebooklm_bundle(DOSSIER, tmp_path / 'bundle', repo_root=ROOT, require_valid=False)
    assert exported.manifest_path.read_bytes() == (DOSSIER / 'notebooklm_manifest.json').read_bytes()


def test_paper2_dossier_clean_manuscript_emits_needs_live_referee(tmp_path):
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
    paper_dir = repo / 'papers/tier2a-closure-scheduling'
    paper_dir.mkdir(parents=True, exist_ok=True)
    (paper_dir / 'main.tex').write_text(
        '\\documentclass{article}\n\\begin{document}\nClean scheduling manuscript.\n\\end{document}\n',
        encoding='utf-8',
    )
    shutil.copyfile(ROOT / 'papers/tier2a-closure-scheduling/main.pdf', paper_dir / 'main.pdf')
    dossier_copy = tmp_path / 'dossier'
    shutil.copytree(DOSSIER, dossier_copy)
    (dossier_copy / '05_manuscript_link.md').write_text(
        '# Manuscript Link\n\n'
        '- [main.tex](papers/tier2a-closure-scheduling/main.tex)\n'
        '- [main.pdf](papers/tier2a-closure-scheduling/main.pdf)\n',
        encoding='utf-8',
    )
    for md in ('01_positive_theory.md', '02_assumption_necessity.md', '03_phase_diagram.md', '04_applicability_verdict.md'):
        (dossier_copy / md).write_text(
            '# Section\n\nGrounded lean:AroProofs.Aroform.one_d_exactness; '
            'taxonomy: exact_reformulation, policy_class_exactness, ldr_sparsity, feasibility_and_stability.\n',
            encoding='utf-8',
        )
    assert validate_dossier(dossier_copy, repo).valid
    actual = RefereePanel(repo).review(dossier_copy, live=False).to_dict()
    assert actual['mode'] == 'offline_deterministic'
    assert actual['decision'] == 'NEEDS_LIVE_REFEREE', actual['blocking_issues']
    assert actual['blocking_issues'] == []
    exported = export_notebooklm_bundle(dossier_copy, tmp_path / 'clean_bundle', repo_root=repo)
    assert exported.manifest_path.is_file()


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
