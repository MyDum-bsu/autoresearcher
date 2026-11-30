"""Regression tests for the OGU-ARO domain adapter."""

import copy
import hashlib
import json
import os
import shutil
import subprocess
import sys
from fractions import Fraction
from pathlib import Path

import pytest
import yaml

from domains.ogu_aro.domain_adapter import OguAroDomainAdapter

from .operating_contract import TestOperatingContract as TestOperatingContract

SHA0 = "0" * 64
SHA1 = "1" * 64


def file_sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write_inventory(root: Path, text: str) -> None:
    target = root / "verification/lean/AroProofs/Inventory.lean"
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(text, encoding="utf-8")


def write_corpus(
    root: Path, manifest_rows: list[tuple[str, str]] | None = None, omitted=None
) -> None:
    corpus = root / "corpus"
    corpus.mkdir(parents=True, exist_ok=True)
    rows = manifest_rows if manifest_rows is not None else []
    (corpus / "MANIFEST.md").write_text(
        "".join(f"{digest}  {path}\n" for digest, path in rows), encoding="utf-8"
    )
    (corpus / "public-omitted-pdfs.json").write_text(
        json.dumps({} if omitted is None else omitted), encoding="utf-8"
    )


def valid_omitted(digest: str) -> dict:
    return {"page_count": 3, "sha256": digest}


def test_inventory_baseline_has_named_anchors():
    declarations = OguAroDomainAdapter().list_verified_lean_decls()
    assert len(declarations) >= 86
    assert len(declarations) == len(set(declarations))
    assert "AroProofs.Aroform.one_d_exactness" in declarations
    assert "AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex" in declarations
    assert "AroProofs.BridgeO2LiftedADR.exists_bridge_2d_separable_strict_gap" in declarations


def test_inventory_injected_root_is_dynamic_and_ignores_comments(tmp_path):
    write_inventory(
        tmp_path,
        """-- #print axioms Fake.Commented
#print axioms Zeta.first_result
/- #print axioms Fake.Block -/
#print axioms Alpha._private'_name
#print axioms Zeta.second_result
""",
    )
    adapter = OguAroDomainAdapter(tmp_path)
    assert adapter.list_verified_lean_decls() == [
        "Zeta.first_result",
        "Alpha._private'_name",
        "Zeta.second_result",
    ]
    write_inventory(tmp_path, "#print axioms Newly.added\n")
    assert adapter.list_verified_lean_decls() == ["Newly.added"]


def test_inventory_rejects_duplicates_and_empty(tmp_path):
    write_inventory(tmp_path, "#print axioms A.b\n#print axioms A.b\n")
    with pytest.raises(ValueError, match="duplicate"):
        OguAroDomainAdapter(tmp_path).list_verified_lean_decls()
    write_inventory(tmp_path, "-- no declarations\n")
    with pytest.raises(ValueError, match="empty"):
        OguAroDomainAdapter(tmp_path).list_verified_lean_decls()


def test_corpus_anchor_known_roots_present_omitted_and_intake_only():
    adapter = OguAroDomainAdapter()
    assert adapter.check_corpus_anchor("corpus/our_papers/A4_Дмитрук_2022.pdf")
    assert adapter.check_corpus_anchor("corpus/02_BenTal_Goryashko_etal_2004.pdf")
    assert adapter.check_corpus_anchor("corpus/intake/2608.22999.pdf")
    assert adapter.check_corpus_anchor("corpus/tex_src/07_Xu_Burer_2017/arlp.tex")


def test_corpus_anchor_rejects_unknown_escape_and_noncanonical_paths(tmp_path):
    write_corpus(tmp_path)
    adapter = OguAroDomainAdapter(tmp_path)
    bad = [
        "corpus/unknown.pdf",
        str(tmp_path / "host.pdf"),
        "corpus/../secret.pdf",
        "corpus//x.pdf",
        "corpus/x.pdf/",
        "corpus\\x.pdf",
        "corpus/\x00.pdf",
        "corpus",
        "outside/x.pdf",
        "",
    ]
    assert not any(adapter.check_corpus_anchor(path) for path in bad)


def test_corpus_anchor_manifest_and_missing_pdf_controls(tmp_path):
    write_corpus(tmp_path)
    corpus = tmp_path / "corpus"
    present = corpus / "present.pdf"
    present.write_bytes(b"pinned")
    digest = file_sha256(present)
    missing = "corpus/missing.pdf"
    write_corpus(
        tmp_path,
        [(digest, "corpus/present.pdf"), (SHA0, missing)],
    )
    adapter = OguAroDomainAdapter(tmp_path)
    assert adapter.check_corpus_anchor("corpus/present.pdf")
    assert not adapter.check_corpus_anchor(missing)
    write_corpus(
        tmp_path,
        [(digest, "corpus/present.pdf"), (SHA0, missing)],
        omitted={missing: valid_omitted(SHA0)},
    )
    assert adapter.check_corpus_anchor(missing)
    assert not adapter.check_corpus_anchor("corpus/unrecorded.pdf")
    unrecorded = corpus / "unrecorded.pdf"
    unrecorded.write_bytes(b"exists")
    assert not adapter.check_corpus_anchor("corpus/unrecorded.pdf")


def test_corpus_anchor_omitted_only_intake_and_hash_controls(tmp_path):
    write_corpus(tmp_path)
    intake = tmp_path / "corpus/intake/omitted.pdf"
    intake.parent.mkdir(parents=True)
    digest = hashlib.sha256(b"omitted").hexdigest()
    write_corpus(tmp_path, omitted={"corpus/intake/omitted.pdf": valid_omitted(digest)})
    adapter = OguAroDomainAdapter(tmp_path)
    assert adapter.check_corpus_anchor("corpus/intake/omitted.pdf")
    intake.write_bytes(b"omitted")
    assert adapter.check_corpus_anchor("corpus/intake/omitted.pdf")
    intake.write_bytes(b"mutated")
    assert not adapter.check_corpus_anchor("corpus/intake/omitted.pdf")


def test_corpus_anchor_conflicting_and_malformed_pins(tmp_path):
    path = "corpus/intake/dual.pdf"
    write_corpus(
        tmp_path,
        [(SHA0, path)],
        omitted={path: valid_omitted(SHA1)},
    )
    adapter = OguAroDomainAdapter(tmp_path)
    assert not adapter.check_corpus_anchor(path)

    for malformed in (
        {"page_count": 0, "sha256": SHA0},
        {"page_count": True, "sha256": SHA0},
        {"page_count": 2, "sha256": "not-a-digest"},
        {"page_count": 2},
    ):
        write_corpus(tmp_path, [(SHA0, path)], omitted={path: malformed})
        with pytest.raises(ValueError, match="omitted"):
            adapter.check_corpus_anchor(path)


def test_corpus_anchor_rejects_non_pdf_omission_directory_and_symlink_escape(tmp_path):
    nonpdf = "corpus/intake/not-a-pdf.txt"
    write_corpus(tmp_path, omitted={nonpdf: valid_omitted(SHA0)})
    adapter = OguAroDomainAdapter(tmp_path)
    assert not adapter.check_corpus_anchor(nonpdf)

    recorded_dir = "corpus/recorded-dir.pdf"
    (tmp_path / "corpus/recorded-dir.pdf").mkdir()
    write_corpus(tmp_path, [(SHA0, recorded_dir)])
    assert not adapter.check_corpus_anchor(recorded_dir)

    outside = tmp_path / "outside.pdf"
    outside.write_bytes(b"outside")
    escape = tmp_path / "corpus/escape.pdf"
    escape.symlink_to(outside)
    write_corpus(tmp_path, [(file_sha256(outside), "corpus/escape.pdf")])
    assert not adapter.check_corpus_anchor("corpus/escape.pdf")

    broken = tmp_path / "corpus/broken.pdf"
    broken.symlink_to(tmp_path / "missing-target.pdf")
    write_corpus(tmp_path, [(SHA0, "corpus/broken.pdf")])
    assert not adapter.check_corpus_anchor("corpus/broken.pdf")


def test_corpus_anchor_rejects_duplicate_manifest_targets(tmp_path):
    write_corpus(tmp_path, [(SHA0, "corpus/a.pdf"), (SHA1, "corpus/a.pdf")])
    with pytest.raises(ValueError, match="duplicate"):
        OguAroDomainAdapter(tmp_path).check_corpus_anchor("corpus/a.pdf")


def test_problem_specs_lists_and_loads_four_specs():
    adapter = OguAroDomainAdapter()
    expected = [
        "tier1_ogu_aro_bridge",
        "tier2a_closure_scheduling",
        "tier2b_causal_adr_lifting",
        "tier3_frontier_nonrectangular",
    ]
    assert adapter.list_problem_specs() == expected
    required = {
        "spec_id",
        "tier",
        "domain",
        "model_family",
        "central_question",
        "certificate_requirement",
        "seed_literature",
        "compute_budget",
        "termination_criteria",
    }
    for spec_id in expected:
        spec = adapter.load_problem_spec(spec_id)
        assert required <= spec.keys()
        assert spec["spec_id"] == spec_id
        assert spec["domain"] == "ogu_aro"


def test_problem_spec_rejects_invalid_unknown_and_mismatched_ids(tmp_path):
    adapter = OguAroDomainAdapter(tmp_path)
    for bad in ("../x", "Bad", "missing_spec"):
        with pytest.raises(ValueError):
            adapter.load_problem_spec(bad)

    specs_dir = tmp_path / "domains/ogu_aro/problem_specs"
    specs_dir.mkdir(parents=True)
    data = {
        "spec_id": "other_id",
        "tier": "L1",
        "domain": "ogu_aro",
        "model_family": {},
        "central_question": {},
        "certificate_requirement": {},
        "seed_literature": {},
        "compute_budget": {},
        "termination_criteria": {},
    }
    (specs_dir / "controlled.yaml").write_text(yaml.safe_dump(data), encoding="utf-8")
    assert adapter.list_problem_specs() == ["controlled"]
    with pytest.raises(ValueError, match="spec_id"):
        adapter.load_problem_spec("controlled")


def test_problem_spec_rejects_unusable_compute_budget(tmp_path):
    original = OguAroDomainAdapter().load_problem_spec("tier1_ogu_aro_bridge")
    specs_dir = tmp_path / "domains/ogu_aro/problem_specs"
    specs_dir.mkdir(parents=True)
    target = specs_dir / "tier1_ogu_aro_bridge.yaml"
    adapter = OguAroDomainAdapter(tmp_path)
    mutations = (
        ("cloud_cap", {"max_vertex_gemini_eur_per_day": 4}),
        ("colab_nan", {"max_colab_cu": float("nan")}),
        ("lean_targets_bool", {"max_lean_targets": True}),
        ("missing_lakatos", {}),
    )
    for label, changes in mutations:
        spec = copy.deepcopy(original)
        if label == "missing_lakatos":
            spec["compute_budget"].pop("max_lakatos_iterations")
        else:
            spec["compute_budget"].update(changes)
        target.write_text(yaml.safe_dump(spec), encoding="utf-8")
        with pytest.raises(ValueError, match="invalid_compute_budget"):
            adapter.load_problem_spec("tier1_ogu_aro_bridge")


def test_problem_spec_rejects_unsafe_symlink_path(tmp_path):
    spec = OguAroDomainAdapter().load_problem_spec("tier1_ogu_aro_bridge")
    outside = tmp_path / "outside.yaml"
    outside.write_text(yaml.safe_dump(spec), encoding="utf-8")
    specs_dir = tmp_path / "domains/ogu_aro/problem_specs"
    specs_dir.mkdir(parents=True)
    (specs_dir / "tier1_ogu_aro_bridge.yaml").symlink_to(outside)
    with pytest.raises(ValueError, match="unsafe_problem_spec_path"):
        OguAroDomainAdapter(tmp_path).load_problem_spec("tier1_ogu_aro_bridge")


def test_corpus_anchor_rejects_malformed_manifest_digest(tmp_path):
    path = "corpus/intake/pinned.pdf"
    write_corpus(
        tmp_path,
        [("not-a-digest", path)],
        omitted={path: valid_omitted(SHA0)},
    )
    with pytest.raises(ValueError, match="invalid_manifest_digest"):
        OguAroDomainAdapter(tmp_path).check_corpus_anchor(path)


def test_graveyard_registry_returns_known_entries():
    witnesses = OguAroDomainAdapter().list_graveyard_witnesses()
    ids = [witness["id"] for witness in witnesses]
    assert len(ids) == len(set(ids))
    assert {"D1", "D2", "E-rank1", "T2-xu-burer-soc", "T5-beg18"} <= set(ids)
    d1 = next(witness for witness in witnesses if witness["id"] == "D1")
    assert d1["refuted_hypothesis"]
    assert d1["minimal_dimensions"]["horizon"] == 2
    assert d1["checks"][0]["script"].startswith("research/counterexamples/")
    t2 = next(witness for witness in witnesses if witness["id"] == "T2-xu-burer-soc")
    assert t2["checks"] == [
        {"module": "verification.falsifiers.battery_t1_t7", "function": "run_t2"}
    ]


def test_run_oracle_exact_lp_and_unknown_callable():
    adapter = OguAroDomainAdapter()
    result = adapter.run_oracle("exact_lp", [-1], A_ub=[[2]], b_ub=[1])
    assert result.status == "optimal"
    assert result.objective == Fraction(-1, 2)
    with pytest.raises(ValueError, match="unknown_oracle"):
        adapter.run_oracle("not_registered")


def test_run_oracle_a4_check_real_pinned_json():
    root = OguAroDomainAdapter().root
    manifest = json.loads(
        (root / "verification/oracles/m0/pilot/inputs/a4_printed.json").read_text()
    )
    certificate = json.loads(
        (root / "verification/oracles/m0/artifacts/a4_printed.certificate.json").read_text()
    )
    result = OguAroDomainAdapter().run_oracle("a4_check", manifest, certificate)
    assert result["certificate_validity"] == "valid"


def test_run_oracle_finite_bellman_valid_fixture():
    instance = {
        "schema_version": 1,
        "instance_id": "strict_gain",
        "first_actions": ["-1/1", "0/1", "1/1"],
        "second_actions": ["-1/1", "0/1", "1/1"],
        "prefix_gain": "1/1",
        "paths": [["-1/1", "0/1"], ["1/1", "0/1"]],
        "terminal_interval": None,
    }
    result = OguAroDomainAdapter().run_oracle("finite_bellman", instance, "prefix")
    assert result["result"] == "optimal"
    assert result["value"] == "0/1"


def test_falsifier_battery_actual_ids_and_pass():
    cases = OguAroDomainAdapter().run_falsifier_battery()
    assert [case["case_id"] for case in cases] == [f"T{i}" for i in range(1, 8)]
    assert all(case["passed"] for case in cases)


def test_falsifier_battery_rejects_empty_or_failed_battery(monkeypatch):
    from verification.falsifiers import battery_t1_t7

    monkeypatch.setattr(battery_t1_t7, "run_battery", lambda: [])
    with pytest.raises(ValueError, match="invalid_falsifier_battery"):
        OguAroDomainAdapter().run_falsifier_battery()


REPO_ROOT = Path(__file__).resolve().parents[3]
REAL_SPEC_IDS = [
    "tier1_ogu_aro_bridge",
    "tier2a_closure_scheduling",
    "tier2b_causal_adr_lifting",
    "tier3_frontier_nonrectangular",
]


def write_real_snapshot(root: Path) -> None:
    domain_dir = root / "domains/ogu_aro"
    spec_dir = domain_dir / "problem_specs"
    spec_dir.mkdir(parents=True)
    for source in sorted((REPO_ROOT / "domains/ogu_aro/problem_specs").glob("*.yaml")):
        shutil.copyfile(source, spec_dir / source.name)

    registry_dir = domain_dir / "graveyard_witnesses"
    registry_dir.mkdir(parents=True, exist_ok=True)
    registry_source = REPO_ROOT / "domains/ogu_aro/graveyard_witnesses/registry.json"
    shutil.copyfile(registry_source, registry_dir / "registry.json")

    registry = json.loads(registry_source.read_text(encoding="utf-8"))
    fixture_paths = {
        check["script"]
        for witness in registry["witnesses"]
        for check in witness["checks"]
        if "script" in check
    }
    fixture_paths.update(
        arg
        for witness in registry["witnesses"]
        for check in witness["checks"]
        for arg in check.get("args", [])
    )
    for rel in sorted(fixture_paths):
        target = root / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(REPO_ROOT / rel, target)

    (root / "corpus/our_papers").mkdir(parents=True, exist_ok=True)
    shutil.copyfile(REPO_ROOT / "corpus/MANIFEST.md", root / "corpus/MANIFEST.md")
    shutil.copyfile(
        REPO_ROOT / "corpus/public-omitted-pdfs.json",
        root / "corpus/public-omitted-pdfs.json",
    )
    shutil.copyfile(
        REPO_ROOT / "corpus/our_papers/A4_Дмитрук_2022.pdf",
        root / "corpus/our_papers/A4_Дмитрук_2022.pdf",
    )


def mutated_real_spec_snapshot(tmp_path: Path, spec_id: str = "tier1_ogu_aro_bridge"):
    root = tmp_path / "snapshot"
    root.mkdir(parents=True)
    write_real_snapshot(root)
    path = root / "domains/ogu_aro/problem_specs" / f"{spec_id}.yaml"
    data = yaml.safe_load(path.read_text(encoding="utf-8"))
    return root, path, data


def test_real_spec_snapshot_rejects_unknown_witness_empty_axis_and_reversed_range(tmp_path):
    mutations = (
        (
            "unknown_boundary_witness",
            lambda spec: spec["central_question"]["boundary_witnesses"].append(
                "unknown-witness"
            ),
        ),
        (
            "invalid_sweep",
            lambda spec: spec["central_question"]["sweep"].update({"horizon": []}),
        ),
        (
            "invalid_sweep_range",
            lambda spec: spec["central_question"]["sweep"].update(
                {"closure_range": {"first": 5, "last": 1, "step": 1}}
            ),
        ),
    )
    for match, mutate in mutations:
        root, path, spec = mutated_real_spec_snapshot(tmp_path / match)
        mutate(spec)
        path.write_text(yaml.safe_dump(spec, allow_unicode=True), encoding="utf-8")
        with pytest.raises(ValueError, match=match):
            OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_real_spec_snapshot_rejects_wrong_digest_page_bounds_and_missing_artifact(tmp_path):
    mutations = (
        (
            "corpus_anchor_digest_mismatch|untrusted_corpus_anchor",
            lambda spec: spec["seed_literature"]["anchors"][0].update({"sha256": SHA0}),
        ),
        (
            "corpus_anchor_page_out_of_bounds",
            lambda spec: spec["seed_literature"]["anchors"][0].update({"physical_pages": [999]}),
        ),
        (
            "invalid_termination_artifacts",
            lambda spec: spec["termination_criteria"]["artifacts"].remove("frontier_spawns"),
        ),
    )
    for match, mutate in mutations:
        root, path, spec = mutated_real_spec_snapshot(tmp_path / match.replace("|", "_"))
        mutate(spec)
        path.write_text(yaml.safe_dump(spec, allow_unicode=True), encoding="utf-8")
        with pytest.raises(ValueError, match=match):
            OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_real_spec_snapshot_rejects_duplicate_yaml_key(tmp_path):
    root, path, _spec = mutated_real_spec_snapshot(tmp_path)
    text = path.read_text(encoding="utf-8")
    path.write_text(text.replace("tier: L1\n", "tier: L1\ntier: L1\n", 1), encoding="utf-8")
    with pytest.raises(ValueError, match="duplicate key"):
        OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_problem_spec_rejects_symlinked_parent_directory(tmp_path):
    root, _path, _spec = mutated_real_spec_snapshot(tmp_path)
    specs_dir = root / "domains/ogu_aro/problem_specs"
    moved = root / "outside-problem-specs"
    specs_dir.rename(moved)
    specs_dir.symlink_to(moved, target_is_directory=True)
    with pytest.raises(ValueError, match="unsafe"):
        OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_registry_rejects_wrong_battery_function_before_running(tmp_path, monkeypatch):
    root = tmp_path / "snapshot"
    root.mkdir(parents=True)
    write_real_snapshot(root)
    registry_path = root / "domains/ogu_aro/graveyard_witnesses/registry.json"
    registry = json.loads(registry_path.read_text(encoding="utf-8"))
    row = next(row for row in registry["witnesses"] if row["id"] == "T2-xu-burer-soc")
    row["checks"][0]["function"] = "run_t3"
    registry_path.write_text(json.dumps(registry), encoding="utf-8")

    from verification.falsifiers import battery_t1_t7

    def forbidden_run():
        raise AssertionError("wrong battery case executed")

    monkeypatch.setattr(battery_t1_t7, "run_t3", forbidden_run)
    with pytest.raises(ValueError, match="invalid_module_witness_check"):
        OguAroDomainAdapter(root).list_graveyard_witnesses()


def run_domain_cli(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [sys.executable, "-B", "-m", "domains.ogu_aro", *args],
        cwd=REPO_ROOT,
        capture_output=True,
        text=True,
        timeout=60,
    )


def test_domain_cli_validates_all_specs_and_selected_ids():
    completed = run_domain_cli()
    assert completed.returncode == 0, completed.stderr
    summary = json.loads(completed.stdout)
    assert summary == {"checked_anchors": 8, "spec_ids": REAL_SPEC_IDS}
    for spec_id in REAL_SPEC_IDS:
        one = run_domain_cli(spec_id)
        assert one.returncode == 0, one.stderr
        assert json.loads(one.stdout)["spec_id"] == spec_id
    unknown = run_domain_cli("not_a_registered_spec")
    assert unknown.returncode != 0 and "unknown_problem_spec" in unknown.stderr


def test_pipeline_check_falsification_end_to_end_offline():
    completed = subprocess.run(
        [sys.executable, "-B", "-m", "pipeline.check_falsification"],
        cwd=REPO_ROOT,
        capture_output=True,
        text=True,
        timeout=240,
    )
    assert completed.returncode == 0, completed.stderr
    replay_line = "domains.ogu_aro.graveyard_witnesses.replay: -B and -B -O byte-identical"
    battery_line = "domains.ogu_aro.run_falsifier_battery: -B and -B -O byte-identical"
    assert replay_line in completed.stdout
    assert battery_line in completed.stdout


def write_minimal_replay_fixture(root: Path) -> dict:
    checks_dir = root / "research/counterexamples/W-mini/checks"
    checks_dir.mkdir(parents=True)
    (checks_dir / "check.py").write_text(
        "import json\nprint(json.dumps({'ok': True}))\n", encoding="utf-8"
    )
    return {
        "script": "research/counterexamples/W-mini/checks/check.py",
        "args": [],
    }


def test_replay_environment_excludes_caller_environment(tmp_path, monkeypatch):
    from domains.ogu_aro.graveyard_witnesses import replay as replay_module

    root = tmp_path / "root"
    check = write_minimal_replay_fixture(root)
    monkeypatch.setenv("AR3_SECRET_TEST_VALUE", "must-not-leak")
    captured = {}

    def fake_check_output(argv, **kwargs):
        captured["argv"] = argv
        captured["env"] = kwargs["env"]
        return b'{"ok": true}\n'

    monkeypatch.setattr(replay_module.subprocess, "check_output", fake_check_output)
    result = replay_module.replay(check, root, tmp_path / "scratch")
    assert result == {"ok": True}
    assert Path(captured["argv"][0]).is_absolute()
    assert captured["env"] == {
        "PYTHONPATH": str(root.resolve()),
        "PYTHONHASHSEED": "0",
        "PATH": os.defpath,
        "LC_ALL": "C.UTF-8",
    }
    assert "AR3_SECRET_TEST_VALUE" not in captured["env"]


def test_replay_rejects_symlinked_fixture_before_copy_or_subprocess(tmp_path, monkeypatch):
    from domains.ogu_aro.graveyard_witnesses import replay as replay_module

    root = tmp_path / "root"
    check = write_minimal_replay_fixture(root)
    outside = tmp_path / "outside.json"
    outside.write_text("{}", encoding="utf-8")
    (root / "research/counterexamples/W-mini/checks/escape.json").symlink_to(outside)

    def forbidden_call(*args, **kwargs):
        raise AssertionError("symlinked fixture reached subprocess")

    monkeypatch.setattr(replay_module.subprocess, "check_output", forbidden_call)
    with pytest.raises(ValueError, match="unsafe_witness_fixture_symlink"):
        replay_module.replay(check, root, tmp_path / "scratch")


def test_real_spec_snapshot_rejects_overlapping_omission_page_count(tmp_path):
    root, _path, spec = mutated_real_spec_snapshot(tmp_path)
    anchor = spec["seed_literature"]["anchors"][0]
    omitted_path = root / "corpus/public-omitted-pdfs.json"
    omitted = json.loads(omitted_path.read_text(encoding="utf-8"))
    omitted[anchor["path"]] = {"page_count": 999, "sha256": anchor["sha256"]}
    omitted_path.write_text(json.dumps(omitted), encoding="utf-8")

    with pytest.raises(ValueError, match="conflicting_corpus_page_receipt"):
        OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_real_spec_snapshot_rejects_nested_tier_list_and_infinite_epsilon(tmp_path):
    mutations = (
        (
            "invalid_problem_spec_tier",
            lambda spec: spec.update({"tier": [["L1"]]}),
        ),
        (
            "invalid_certificate_epsilon",
            lambda spec: spec["certificate_requirement"].update({"epsilon": float("inf")}),
        ),
    )
    for match, mutate in mutations:
        root, path, spec = mutated_real_spec_snapshot(tmp_path / match)
        mutate(spec)
        path.write_text(yaml.safe_dump(spec, allow_unicode=True), encoding="utf-8")
        with pytest.raises(ValueError, match=match):
            OguAroDomainAdapter(root).load_problem_spec("tier1_ogu_aro_bridge")


def test_registry_keeps_d2_dual_checks_and_a_s1_probe_distinct():
    rows = OguAroDomainAdapter().list_graveyard_witnesses()
    d2 = next(row for row in rows if row["id"] == "D2")
    assert [check["script"] for check in d2["checks"]] == [
        "research/counterexamples/D2-structured/checks/trajectory_check_v2.py",
        "research/counterexamples/D2-structured/checks/certificate_check_v2.py",
    ]
    probe = next(row for row in rows if row["id"] == "A-S1")
    assert probe["checks"][0]["script"] == (
        "research/counterexamples/astra-probe-AS1/checks/check.py"
    )
    assert "positive coordinate-separable probe" in probe["refuted_hypothesis"]
    assert probe["checks"][0]["script"] not in {
        check["script"] for check in d2["checks"]
    }
