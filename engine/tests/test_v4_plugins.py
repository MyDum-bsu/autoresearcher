"""v4 plugin contracts and live replay of the pinned OPR-02 checks."""

from __future__ import annotations

from functools import partial
from pathlib import Path
from subprocess import CompletedProcess

import pytest

from engine.domain_spec import DomainPlugin, get_plugin
from engine.study_guide_exporter import export_opr02
from engine.workflow_graph import run_bounded_command

ROOT = Path(__file__).resolve().parents[2]
bounded = partial(run_bounded_command, timeout_sec=75)


@pytest.mark.parametrize(("name", "anchor"), [
    ("rlvr_verifiers", "verifiers/z3_intensional.py"), ("discrete_search", "CayleyPy"),
])
def test_starters_describe_contracts_without_evidence(name, anchor):
    plugin = get_plugin(name, ROOT)
    assert isinstance(plugin, DomainPlugin)
    assert plugin.name == name and plugin.problem_families
    assert plugin.extract_witnesses() == []
    assert anchor in plugin.export_study_brief()
    for stage in (plugin.run_falsifiers, plugin.run_formal_verifier):
        with pytest.raises(NotImplementedError):
            stage(lambda *a, **kw: pytest.fail("a starter must not execute an external checker"))


def test_registry_rejects_unknown_domains():
    with pytest.raises(ValueError, match="unknown domain"):
        get_plugin("../ogu_aro", ROOT)


def test_ogu_witnesses_and_export():
    plugin = get_plugin("ogu_aro", ROOT)
    assert set(plugin.problem_families) == {
        path.stem for path in (ROOT / "domains/ogu_aro/problem_specs").glob("*.yaml")
    }
    rows = {r["id"]: r for r in plugin.extract_witnesses()}
    assert "156 < 2046/13" in rows["c83f2a6/156"]["witness"]
    assert rows["A-S1"]["status"] != "refuted"
    assert plugin.export_study_brief() == export_opr02(ROOT)


def test_ogu_live_controls_and_lean_receipt():
    plugin = get_plugin("ogu_aro", ROOT)
    calls = []

    def record(argv: list[str], *, cwd: Path):
        assert isinstance(argv, list) and cwd == ROOT
        calls.append(argv)
        return bounded(argv, cwd=cwd)

    controls = plugin.run_falsifiers(record)
    assert controls["status"] == "controls_reproduced"
    assert [r["case_id"] for r in controls["cases"]] == [f"T{i}" for i in range(1, 8)]
    assert {"D1", "O1-fullrank-shear-gap", "O8-sion-gap"} <= controls["witness_sha256"].keys()
    assert len(calls) == 4 and sum("-O" in argv for argv in calls) == 2
    calls.clear()
    assert plugin.run_formal_verifier(record) == {
        "status": "local_kernel_check", "bundle": "OPR-02", "declarations_checked": 55,
    }
    assert len(calls) == 1 and "pytest" not in " ".join(calls[0])


def test_ogu_fails_closed_on_bad_receipts():
    plugin = get_plugin("ogu_aro", ROOT)

    def failure(argv, *, cwd):
        return CompletedProcess(argv, 1, stdout="55/55 named theorems")

    def empty(argv, *, cwd):
        return CompletedProcess(argv, 0, stdout=b"")

    for check in (plugin.run_falsifiers, plugin.run_formal_verifier):
        with pytest.raises(RuntimeError, match="exited with 1"):
            check(failure)
        with pytest.raises(ValueError, match="missing"):
            check(empty)

    def incomplete(argv, *, cwd):
        return CompletedProcess(argv, 0, stdout="D1 " + "a" * 64 + "\n")

    with pytest.raises(ValueError, match="incomplete Graveyard"):
        plugin.run_falsifiers(incomplete)
