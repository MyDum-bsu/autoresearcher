"""Regression tests for engine.dossier_builder (Stage 6 dossier + anchor lint).

Fixtures build complete throwaway repository roots inside tmp_path: the real
Lean inventory and literature catalog are copied in, corpus anchors are pinned
through a fixture manifest exactly like domains/ogu_aro/tests does, and the
manuscript files live under papers/test-paper/. One additional test exercises
grounding against the real repository root of this worktree.
"""

import hashlib
import json
import shutil
from pathlib import Path

import pytest
import yaml

from engine.dossier_builder import (
    AnchorLintVerdict,
    DossierVerdict,
    ManuscriptHygieneVerdict,
    anchor_lint,
    manuscript_hygiene_lint,
    scaffold_dossier,
    validate_dossier,
)
from engine.spec_schema import load_problem_spec

REPO_ROOT = Path(__file__).resolve().parents[2]

GROUNDED_LEAN = "AroProofs.Aroform.one_d_exactness"
GROUNDED_CORPUS = "corpus/02_BenTal_Goryashko_etal_2004.pdf"
GROUNDED_CITEPDF_SHA = "3ff5e8479fac4326cd4369ac01cefc30fd468681fa4a99af846eb05a4db44f3a"
GROUNDED_BIB = "bn99"
PAPER_ID = "test-paper"

ARTIFACTS = (
    "theory_and_algorithm",
    "necessity_matrix",
    "phase_diagram_csv_pdf",
    "applicability_verdict",
    "english_manuscript_pdf",
    "frontier_spawns",
)


# ---------------------------------------------------------------------------
# fixture builders
# ---------------------------------------------------------------------------


def build_tmp_repo(root: Path) -> Path:
    """Create a minimal but complete repository root inside ``root``."""
    root.mkdir(parents=True, exist_ok=True)

    inventory_dst = root / "verification/lean/AroProofs/Inventory.lean"
    inventory_dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(REPO_ROOT / "verification/lean/AroProofs/Inventory.lean", inventory_dst)

    catalog_dst = root / "research/literature/catalog.json"
    catalog_dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(REPO_ROOT / "research/literature/catalog.json", catalog_dst)

    corpus = root / "corpus"
    corpus.mkdir(parents=True, exist_ok=True)
    pdf_bytes = b"%PDF-1.4 fixture corpus bytes for pinning\n"
    (corpus / "02_BenTal_Goryashko_etal_2004.pdf").write_bytes(pdf_bytes)
    digest = hashlib.sha256(pdf_bytes).hexdigest()
    (corpus / "MANIFEST.md").write_text(f"{digest}  {GROUNDED_CORPUS}\n", encoding="utf-8")
    (corpus / "public-omitted-pdfs.json").write_text("{}", encoding="utf-8")

    paper = root / "papers" / PAPER_ID
    paper.mkdir(parents=True, exist_ok=True)
    (paper / "main.tex").write_text("\\documentclass{article}\n", encoding="utf-8")
    (paper / "main.pdf").write_bytes(b"%PDF-1.4 fixture manuscript\n")
    return root


def spawn_spec_dict(spec_id: str, parent: str = "tier1_ogu_aro_bridge") -> dict:
    """A strictly valid child problem spec honouring the parent-link convention."""
    return {
        "spec_id": spec_id,
        "tier": "L2A",
        "domain": "ogu_aro",
        "title": f"Frontier spawn {spec_id} of the closure territory",
        "model_family": {
            "dynamics": "x[t+1] = A x[t] + B u[t] + E w[t]; fixed recourse, box controls.",
            "information": "Fix the first block before noise; observe the state at one closure.",
            "uncertainty": "Independent continuous boxes across times.",
            "cost": "Minimize the worst signed terminal cost.",
        },
        "central_question": {
            "question": "Does the exact closure survive this frontier variation?",
            "targets": [
                f"parent: {parent} - extend the closure question to {spec_id}",
                "F5: test the frontier variant of the policy correspondence.",
            ],
            "sweep": {
                "horizon": 8,
                "closure_range": {"first": 1, "last": 7, "step": 1},
            },
            "boundary_witnesses": ["D1"],
        },
        "result_taxonomy": ["exact_reformulation"],
        "certificate_requirement": {
            "direction": "maximize_reward",
            "lower": "Certify a feasible policy on every observation fibre.",
            "upper": "Verify a relaxation dual with nonnegative multipliers.",
            "epsilon": "1/1000000",
            "acceptance": "Retain rational witnesses and the [L, U] interval per point.",
        },
        "seed_literature": {
            "anchors": [
                {
                    "path": GROUNDED_CORPUS,
                    "sha256": GROUNDED_CITEPDF_SHA,
                    "physical_pages": [3, 4, 5],
                }
            ],
            "queries": {
                "arxiv": '"adjustable robust" frontier variant',
                "semantic_scholar": "adjustable robust optimization frontier variant",
            },
        },
        "compute_budget": {
            "max_colab_cu": 1,
            "max_daily_eur": 2,
            "max_lakatos_iters": 4,
            "max_lean_targets": 4,
        },
        "termination_criteria": {
            "artifacts": list(ARTIFACTS),
            "referee": "ACCEPT",
            "decisive_test": "Every closure in the range is accounted for.",
        },
    }


def write_spawn(spawn_dir: Path, spec: dict) -> Path:
    spawn_dir.mkdir(parents=True, exist_ok=True)
    target = spawn_dir / f"{spec['spec_id']}.yaml"
    target.write_text(yaml.safe_dump(spec, sort_keys=True, allow_unicode=True), encoding="utf-8")
    return target


def write_valid_spawns(dossier: Path, ids=("spawn_alpha", "spawn_beta")) -> None:
    spawn_dir = dossier / "06_frontier_spawns"
    for spec_id in ids:
        write_spawn(spawn_dir, spawn_spec_dict(spec_id))


def write_valid_dossier(dossier: Path) -> Path:
    """Write a fully valid dossier (valid against the fixture repo root)."""
    dossier.mkdir(parents=True, exist_ok=True)
    (dossier / "01_positive_theory.md").write_text(
        "# Positive theory\n\n"
        f"The exactness result lean:{GROUNDED_LEAN} grounds the theory; see \\cite{{{GROUNDED_BIB}}}.\n"
        f"Primary evidence: {GROUNDED_CORPUS} pages 3-5.\n",
        encoding="utf-8",
    )
    (dossier / "02_assumption_necessity.md").write_text(
        "# Assumption necessity\n\nEvery dropped assumption is explained below.\n",
        encoding="utf-8",
    )
    rows = [
        {
            "hypothesis_id": "H1",
            "dropped_assumption": "box-independence",
            "outcome": "witness",
            "witness_id": "D1",
        },
        {
            "hypothesis_id": "H1",
            "dropped_assumption": "fixed-recourse",
            "outcome": "unresolved",
            "note": "Frontier question.",
        },
    ]
    (dossier / "02_assumption_necessity.json").write_text(
        json.dumps(rows, indent=2) + "\n", encoding="utf-8"
    )
    (dossier / "03_phase_diagram.md").write_text(
        "# Phase diagram\n\nRegions of exactness and strictness.\n", encoding="utf-8"
    )
    (dossier / "phase_map.csv").write_text(
        "region,regime,evidence\n1d_box,exact,one_d_exactness\n2d_fullrank,strict,shear witness\n",
        encoding="utf-8",
    )
    (dossier / "fig_phase_map.pdf").write_bytes(b"%PDF-1.4 fixture figure\n")
    (dossier / "04_applicability_verdict.md").write_text(
        "# Applicability verdict\n\nApplies to fixed-recourse box-independent models.\n",
        encoding="utf-8",
    )
    (dossier / "05_manuscript_link.md").write_text(
        "# Manuscript link\n\n"
        f"- [manuscript source](papers/{PAPER_ID}/main.tex)\n"
        f"- [manuscript pdf](papers/{PAPER_ID}/main.pdf)\n",
        encoding="utf-8",
    )
    write_valid_spawns(dossier)
    return dossier


@pytest.fixture()
def fixture_repo(tmp_path):
    repo = build_tmp_repo(tmp_path / "repo")
    dossier = write_valid_dossier(tmp_path / "dossier")
    return repo, dossier


# ---------------------------------------------------------------------------
# spec sanity: fixture spawns must pass the strict engine schema themselves
# ---------------------------------------------------------------------------


def test_fixture_spawn_spec_passes_strict_schema(tmp_path):
    spec = spawn_spec_dict("spawn_alpha")
    target = write_spawn(tmp_path, spec)
    loaded = load_problem_spec(target)
    assert loaded.spec_id == "spawn_alpha"
    assert loaded.central_question["targets"][0].startswith("parent: tier1_ogu_aro_bridge")


# ---------------------------------------------------------------------------
# validate_dossier positives
# ---------------------------------------------------------------------------


def test_valid_dossier_passes_validate_dossier(fixture_repo):
    repo, dossier = fixture_repo
    verdict = validate_dossier(dossier, repo)
    assert isinstance(verdict, DossierVerdict)
    assert verdict.valid, verdict.violations
    assert verdict.violations == ()


def test_valid_dossier_passes_anchor_lint(fixture_repo):
    repo, dossier = fixture_repo
    verdict = anchor_lint(dossier, repo)
    assert isinstance(verdict, AnchorLintVerdict)
    assert verdict.valid, verdict.violations
    assert verdict.violations == ()
    assert verdict.checked > 0


def test_validate_dossier_raises_for_missing_dir(tmp_path):
    with pytest.raises(ValueError):
        validate_dossier(tmp_path / "nonexistent", tmp_path)
    file_path = tmp_path / "afile"
    file_path.write_text("x", encoding="utf-8")
    with pytest.raises(ValueError):
        validate_dossier(file_path, tmp_path)


# ---------------------------------------------------------------------------
# validate_dossier: missing artifacts
# ---------------------------------------------------------------------------


def test_missing_artifacts_each_detected(tmp_path):
    dossier = tmp_path / "dossier"
    dossier.mkdir()
    verdict = validate_dossier(dossier, tmp_path)
    assert not verdict.valid
    expected = {
        "missing_01_positive_theory",
        "missing_02_assumption_necessity_md",
        "missing_02_assumption_necessity_json",
        "missing_03_phase_diagram",
        "missing_phase_map_csv",
        "missing_fig_phase_map_pdf",
        "missing_04_applicability_verdict",
        "missing_05_manuscript_link",
        "missing_06_frontier_spawns",
    }
    assert expected <= set(verdict.violations)


def test_empty_markdown_artifacts_detected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "01_positive_theory.md").write_text("   \n", encoding="utf-8")
    (dossier / "04_applicability_verdict.md").write_text("", encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    assert "empty_01_positive_theory" in verdict.violations
    assert "empty_04_applicability_verdict" in verdict.violations


# ---------------------------------------------------------------------------
# validate_dossier: necessity matrix
# ---------------------------------------------------------------------------


def _write_necessity(dossier: Path, rows) -> None:
    (dossier / "02_assumption_necessity.json").write_text(json.dumps(rows), encoding="utf-8")


def test_necessity_bad_outcome_rejected(fixture_repo):
    repo, dossier = fixture_repo
    _write_necessity(
        dossier,
        [{"hypothesis_id": "H1", "dropped_assumption": "a", "outcome": "maybe"}],
    )
    verdict = validate_dossier(dossier, repo)
    assert "invalid_necessity_row:0:bad_outcome" in verdict.violations


def test_necessity_duplicate_rows_rejected(fixture_repo):
    repo, dossier = fixture_repo
    row = {"hypothesis_id": "H1", "dropped_assumption": "a", "outcome": "unresolved"}
    _write_necessity(dossier, [dict(row), dict(row)])
    verdict = validate_dossier(dossier, repo)
    assert "duplicate_necessity_row:H1:a" in verdict.violations


def test_necessity_witness_requires_witness_id(fixture_repo):
    repo, dossier = fixture_repo
    _write_necessity(
        dossier,
        [{"hypothesis_id": "H1", "dropped_assumption": "a", "outcome": "witness"}],
    )
    verdict = validate_dossier(dossier, repo)
    assert "invalid_necessity_row:0:witness_requires_witness_id" in verdict.violations


def test_necessity_unknown_key_and_blank_fields_rejected(fixture_repo):
    repo, dossier = fixture_repo
    _write_necessity(
        dossier,
        [{"hypothesis_id": " ", "dropped_assumption": "a", "outcome": "unresolved", "zz": 1}],
    )
    verdict = validate_dossier(dossier, repo)
    assert "invalid_necessity_row:0:unknown_key:zz" in verdict.violations
    assert "invalid_necessity_row:0:blank_hypothesis_id" in verdict.violations


def test_necessity_empty_and_malformed_json_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "02_assumption_necessity.json").write_text("[]", encoding="utf-8")
    assert "empty_necessity_json" in validate_dossier(dossier, repo).violations
    (dossier / "02_assumption_necessity.json").write_text("{not json", encoding="utf-8")
    assert "malformed_02_assumption_necessity_json" in validate_dossier(dossier, repo).violations
    (dossier / "02_assumption_necessity.json").write_text('{"a": 1}', encoding="utf-8")
    assert "invalid_necessity_json_shape" in validate_dossier(dossier, repo).violations


# ---------------------------------------------------------------------------
# validate_dossier: phase map artifacts
# ---------------------------------------------------------------------------


def test_phase_csv_ragged_columns_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "phase_map.csv").write_text("a,b,c\n1,2,3\n4,5\n", encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    assert "ragged_phase_map_csv" in verdict.violations


def test_phase_csv_without_data_rows_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "phase_map.csv").write_text("a,b,c\n", encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    assert "missing_phase_map_data_rows" in verdict.violations


def test_phase_csv_empty_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "phase_map.csv").write_text("", encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    assert "empty_phase_map_csv" in verdict.violations


def test_fig_pdf_bad_magic_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "fig_phase_map.pdf").write_bytes(b"not a pdf at all")
    verdict = validate_dossier(dossier, repo)
    assert "bad_fig_phase_map_magic" in verdict.violations


def test_fig_pdf_empty_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "fig_phase_map.pdf").write_bytes(b"")
    verdict = validate_dossier(dossier, repo)
    assert "empty_fig_phase_map_pdf" in verdict.violations


# ---------------------------------------------------------------------------
# validate_dossier: manuscript link
# ---------------------------------------------------------------------------


def test_manuscript_link_to_nonexistent_files_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "05_manuscript_link.md").write_text(
        "- [tex](papers/ghost-paper/main.tex)\n- [pdf](papers/ghost-paper/main.pdf)\n",
        encoding="utf-8",
    )
    verdict = validate_dossier(dossier, repo)
    assert "missing_manuscript_files:ghost-paper" in verdict.violations


def test_manuscript_link_id_mismatch_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "05_manuscript_link.md").write_text(
        f"- [tex](papers/{PAPER_ID}/main.tex)\n- [pdf](papers/other-paper/main.pdf)\n",
        encoding="utf-8",
    )
    verdict = validate_dossier(dossier, repo)
    assert "manuscript_link_id_mismatch" in verdict.violations


def test_manuscript_link_missing_pdf_link_rejected(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "05_manuscript_link.md").write_text(
        f"- [tex](papers/{PAPER_ID}/main.tex)\n", encoding="utf-8"
    )
    verdict = validate_dossier(dossier, repo)
    assert "missing_manuscript_pdf_link" in verdict.violations


# ---------------------------------------------------------------------------
# validate_dossier: frontier spawns
# ---------------------------------------------------------------------------


def test_spawn_count_one_rejected(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    for path in spawn_dir.glob("*.yaml"):
        path.unlink()
    write_spawn(spawn_dir, spawn_spec_dict("spawn_alpha"))
    verdict = validate_dossier(dossier, repo)
    assert "spawn_count_out_of_range:1" in verdict.violations


def test_spawn_count_five_rejected(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    for path in spawn_dir.glob("*.yaml"):
        path.unlink()
    for index in range(5):
        write_spawn(spawn_dir, spawn_spec_dict(f"spawn_n{index}"))
    verdict = validate_dossier(dossier, repo)
    assert "spawn_count_out_of_range:5" in verdict.violations


def test_spawn_invalid_schema_rejected(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    write_spawn(spawn_dir, {"spec_id": "spawn_broken", "tier": "L2A"})
    verdict = validate_dossier(dossier, repo)
    invalid = [v for v in verdict.violations if v.startswith("invalid_spawn_spec:spawn_broken:")]
    assert invalid, verdict.violations


def test_spawn_spec_id_must_equal_file_stem(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    spec = spawn_spec_dict("spawn_gamma")
    spec["spec_id"] = "spawn_wrong_name"
    target = spawn_dir / "spawn_gamma.yaml"
    target.write_text(yaml.safe_dump(spec, sort_keys=True), encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    invalid = [v for v in verdict.violations if v.startswith("invalid_spawn_spec:spawn_gamma:")]
    assert invalid, verdict.violations


def test_spawn_missing_parent_link_rejected(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    spec = spawn_spec_dict("spawn_orphan")
    spec["central_question"]["targets"] = ["F5: no parent link at all."]
    write_spawn(spawn_dir, spec)
    verdict = validate_dossier(dossier, repo)
    assert "spawn_missing_parent_link:spawn_orphan" in verdict.violations


def test_spawn_blank_parent_id_rejected(fixture_repo):
    repo, dossier = fixture_repo
    spawn_dir = dossier / "06_frontier_spawns"
    spec = spawn_spec_dict("spawn_blankparent")
    spec["central_question"]["targets"][0] = "parent:   "
    # keep targets unique after mutation
    write_spawn(spawn_dir, spec)
    verdict = validate_dossier(dossier, repo)
    assert "spawn_missing_parent_link:spawn_blankparent" in verdict.violations


# ---------------------------------------------------------------------------
# anchor_lint: negative controls
# ---------------------------------------------------------------------------


def _overwrite_theory(dossier: Path, text: str) -> None:
    (dossier / "01_positive_theory.md").write_text(text, encoding="utf-8")


def test_anchor_lint_rejects_fabricated_lean_decl(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(dossier, "Fake evidence lean:AroProofs.Fake.nonexistent_theorem here.\n")
    verdict = anchor_lint(dossier, repo)
    assert not verdict.valid
    assert "ungrounded_lean_decl:AroProofs.Fake.nonexistent_theorem" in verdict.violations


def test_anchor_lint_rejects_broken_file_link(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(dossier, "See [the ghost](papers/ghost/main.tex) for details.\n")
    verdict = anchor_lint(dossier, repo)
    assert "broken_file_link:papers/ghost/main.tex" in verdict.violations


def test_anchor_lint_rejects_noncanonical_link(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(dossier, "See [escape](../secret.txt) and [abs](/etc/passwd).\n")
    verdict = anchor_lint(dossier, repo)
    assert "broken_file_link:../secret.txt" in verdict.violations
    assert "broken_file_link:/etc/passwd" in verdict.violations


def test_anchor_lint_rejects_fabricated_corpus_anchor(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(dossier, "Evidence in corpus/99_Fabricated_2099.pdf page 1.\n")
    verdict = anchor_lint(dossier, repo)
    assert "ungrounded_corpus_anchor:corpus/99_Fabricated_2099.pdf" in verdict.violations


def test_anchor_lint_rejects_fabricated_bib_key(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(dossier, "As shown in \\cite{zz99fabricated} and \\cite{bn99,zz99fabricated}.\n")
    verdict = anchor_lint(dossier, repo)
    assert "ungrounded_bib_anchor:zz99fabricated" in verdict.violations
    assert "ungrounded_bib_anchor:bn99" not in verdict.violations


def test_anchor_lint_ignores_external_and_fragment_links(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(
        dossier,
        "See [web](https://example.org/x.pdf), [mail](mailto:a@b.c), [frag](#sec), "
        "![image](missing_image.png).\n",
    )
    verdict = anchor_lint(dossier, repo)
    assert verdict.valid, verdict.violations


def test_anchor_lint_fragment_suffix_on_file_links(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(
        dossier,
        f"Grounded [tex](papers/{PAPER_ID}/main.tex#sec) but [ghost](papers/ghost/x.tex#s).\n",
    )
    verdict = anchor_lint(dossier, repo)
    assert "broken_file_link:papers/ghost/x.tex" in verdict.violations
    assert f"broken_file_link:papers/{PAPER_ID}/main.tex" not in verdict.violations


def test_anchor_lint_missing_reference_data_fails_closed(tmp_path):
    repo = build_tmp_repo(tmp_path / "repo")
    dossier = write_valid_dossier(tmp_path / "dossier")
    (repo / "verification/lean/AroProofs/Inventory.lean").unlink()
    verdict = anchor_lint(dossier, repo)
    assert not verdict.valid
    assert "missing_lean_inventory" in verdict.violations
    assert not any(v.startswith("ungrounded_lean_decl:") for v in verdict.violations)

    repo2 = build_tmp_repo(tmp_path / "repo2")
    (repo2 / "research/literature/catalog.json").write_text("{broken", encoding="utf-8")
    verdict2 = anchor_lint(dossier, repo2)
    assert not verdict2.valid
    assert "missing_literature_catalog" in verdict2.violations
    assert not any(v.startswith("ungrounded_bib_anchor:") for v in verdict2.violations)


def test_anchor_lint_duplicates_counted_in_checked(fixture_repo):
    repo, dossier = fixture_repo
    _overwrite_theory(
        dossier,
        "lean:AroProofs.Fake.x lean:AroProofs.Fake.x lean:AroProofs.Fake.x\n",
    )
    verdict = anchor_lint(dossier, repo)
    lean_violations = [v for v in verdict.violations if v == "ungrounded_lean_decl:AroProofs.Fake.x"]
    assert len(lean_violations) == 1
    lean_checked = 3  # three occurrences counted
    assert verdict.checked >= lean_checked


# ---------------------------------------------------------------------------
# anchor_lint against the real repository root
# ---------------------------------------------------------------------------


def test_anchor_lint_real_repo_grounding(tmp_path):
    dossier = tmp_path / "dossier"
    dossier.mkdir()
    (dossier / "01_positive_theory.md").write_text(
        f"Grounded: lean:{GROUNDED_LEAN}, \\cite{{{GROUNDED_BIB}}}, {GROUNDED_CORPUS}.\n"
        "Ungrounded: lean:AroProofs.Fake.nope, \\cite{zz99fabricated}, corpus/99_Fabricated_2099.pdf.\n",
        encoding="utf-8",
    )
    verdict = anchor_lint(dossier, REPO_ROOT)
    assert "ungrounded_lean_decl:AroProofs.Fake.nope" in verdict.violations
    assert "ungrounded_bib_anchor:zz99fabricated" in verdict.violations
    assert "ungrounded_corpus_anchor:corpus/99_Fabricated_2099.pdf" in verdict.violations
    assert f"ungrounded_lean_decl:{GROUNDED_LEAN}" not in verdict.violations
    assert f"ungrounded_bib_anchor:{GROUNDED_BIB}" not in verdict.violations
    assert f"ungrounded_corpus_anchor:{GROUNDED_CORPUS}" not in verdict.violations
    assert verdict.checked == 6


# ---------------------------------------------------------------------------
# scaffold
# ---------------------------------------------------------------------------


def test_scaffold_creates_structure_in_empty_dir(tmp_path):
    target = tmp_path / "dossier"
    scaffold_dossier(target, paper_id=PAPER_ID)
    for name in (
        "01_positive_theory.md",
        "02_assumption_necessity.md",
        "02_assumption_necessity.json",
        "03_phase_diagram.md",
        "phase_map.csv",
        "fig_phase_map.pdf",
        "04_applicability_verdict.md",
        "05_manuscript_link.md",
    ):
        assert (target / name).is_file(), name
    assert (target / "06_frontier_spawns").is_dir()
    assert (target / "fig_phase_map.pdf").read_bytes().startswith(b"%PDF")
    rows = json.loads((target / "02_assumption_necessity.json").read_text(encoding="utf-8"))
    assert len(rows) == 1 and rows[0]["outcome"] == "unresolved"
    link_text = (target / "05_manuscript_link.md").read_text(encoding="utf-8")
    assert f"papers/{PAPER_ID}/main.tex" in link_text
    assert f"papers/{PAPER_ID}/main.pdf" in link_text


def test_scaffold_refuses_non_empty_dir(tmp_path):
    target = tmp_path / "dossier"
    target.mkdir()
    (target / "stale.txt").write_text("x", encoding="utf-8")
    with pytest.raises(ValueError):
        scaffold_dossier(target, paper_id=PAPER_ID)


def test_scaffold_output_fails_closed_until_manuscript_and_spawns(tmp_path):
    repo = build_tmp_repo(tmp_path / "repo")
    # remove the manuscript so the scaffold link dangles
    shutil.rmtree(repo / "papers")
    target = tmp_path / "dossier"
    scaffold_dossier(target, paper_id=PAPER_ID)
    verdict = validate_dossier(target, repo)
    assert not verdict.valid
    assert f"missing_manuscript_files:{PAPER_ID}" in verdict.violations
    assert "spawn_count_out_of_range:0" in verdict.violations
    # structural artifacts of the scaffold itself must NOT be flagged
    unexpected = [v for v in verdict.violations if v.startswith(("missing_01", "missing_02", "missing_03", "missing_04", "ragged", "bad_fig", "empty_"))]
    assert unexpected == [], unexpected


def test_scaffold_with_explicit_spawns_and_manuscript_passes(tmp_path):
    repo = build_tmp_repo(tmp_path / "repo")
    target = tmp_path / "dossier"
    spawns = [spawn_spec_dict("spawn_alpha"), spawn_spec_dict("spawn_beta")]
    scaffold_dossier(target, paper_id=PAPER_ID, spawn_specs=spawns)
    verdict = validate_dossier(target, repo)
    assert verdict.valid, verdict.violations


def test_scaffold_spawn_text_and_bad_specs_rejected(tmp_path):
    target = tmp_path / "dossier"
    spec_text = yaml.safe_dump(spawn_spec_dict("spawn_alpha"), sort_keys=True)
    scaffold_dossier(target, paper_id=PAPER_ID, spawn_specs=[spec_text])
    assert (target / "06_frontier_spawns/spawn_alpha.yaml").is_file()
    with pytest.raises(ValueError):
        scaffold_dossier(tmp_path / "d2", paper_id=PAPER_ID, spawn_specs=[{"tier": "L1"}])
    with pytest.raises(ValueError):
        scaffold_dossier(tmp_path / "d3", paper_id=PAPER_ID, spawn_specs=[42])
    with pytest.raises(ValueError):
        scaffold_dossier(tmp_path / "d4", paper_id="bad/id")


# ---------------------------------------------------------------------------
# manuscript_hygiene_lint: LaTeX pipeline artifact leak rejection
# ---------------------------------------------------------------------------


def test_manuscript_hygiene_lint_passes_clean_manuscript_and_ignores_comments(fixture_repo):
    repo, dossier = fixture_repo
    clean_tex = (
        "\\documentclass{article}\n"
        "% internal comment with sha 4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420\n"
        "\\begin{document}\n"
        "We prove exactness with 100\\% precision; see \\cite{bn99}, pp.~12--15.\n"
        "\\end{document}\n"
    )
    (repo / "papers" / PAPER_ID / "main.tex").write_text(clean_tex, encoding="utf-8")
    verdict = manuscript_hygiene_lint(dossier, repo)
    assert isinstance(verdict, ManuscriptHygieneVerdict)
    assert verdict.valid, verdict.violations
    assert verdict.checked == 1
    dossier_verdict = validate_dossier(dossier, repo)
    assert dossier_verdict.valid, dossier_verdict.violations


@pytest.mark.parametrize(
    "snippet,expected_code",
    [
        ("Status: unattested_draft", "unattested_draft"),
        ("Status: \\texttt{unattested\\_draft}", "unattested_draft"),
        (
            "Digest: 4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420.",
            "sha256_hash",
        ),
        (
            "Split digest: 4f26e650ec6c86e7058e9a2228d8b12b\\,d20fbcd1f8a4ba0c45a3cae8135ec420.",
            "sha256_hash",
        ),
        ("Run python -m domains.ogu_aro.program_a.paper2_sweep.", "repo_internal_path"),
        ("Evaluated by engine.referee_panel.", "repo_internal_path"),
        ("These are stable executable Graveyard IDs.", "graveyard_id"),
        ("The distinct Run-02 observation-map experiment.", "run_id"),
        ("See \\cite[physical pp.~2--6]{a4}.", "physical_pages"),
        ("See preprint physical p.~12.", "physical_pages"),
    ],
)
def test_manuscript_hygiene_lint_rejects_each_pipeline_artifact_leak(fixture_repo, snippet, expected_code):
    repo, dossier = fixture_repo
    tex_path = repo / "papers" / PAPER_ID / "main.tex"
    tex_path.write_text(f"\\documentclass{{article}}\n\\begin{{document}}\n{snippet}\n\\end{{document}}\n", encoding="utf-8")

    direct = manuscript_hygiene_lint(tex_path, repo)
    assert not direct.valid
    assert any(f"manuscript_leak:{expected_code}:" in v for v in direct.violations), direct.violations

    via_dossier = manuscript_hygiene_lint(dossier, repo)
    assert not via_dossier.valid
    assert any(f"manuscript_leak:{expected_code}:" in v for v in via_dossier.violations), via_dossier.violations

    # validate_dossier MUST reject linked manuscript leaks by default (no opt-in flag required)
    default_verdict = validate_dossier(dossier, repo)
    assert not default_verdict.valid
    assert any(f"manuscript_leak:{expected_code}:" in v for v in default_verdict.violations), default_verdict.violations


def test_validate_dossier_rejects_leak_in_local_dossier_tex_by_default(fixture_repo):
    repo, dossier = fixture_repo
    (dossier / "draft_appendix.tex").write_text("See Run-02 and Graveyard IDs.\n", encoding="utf-8")
    verdict = validate_dossier(dossier, repo)
    assert not verdict.valid
    assert any("manuscript_leak:run_id:" in v for v in verdict.violations)
    assert any("manuscript_leak:graveyard_id:" in v for v in verdict.violations)


def test_manuscript_hygiene_lint_raises_on_missing_path(tmp_path):
    with pytest.raises(ValueError):
        manuscript_hygiene_lint(tmp_path / "does_not_exist.tex", tmp_path)
