"""Historical names, scope boundaries, and deterministic read-only export."""

import json
from pathlib import Path
from xml.etree import ElementTree

import pytest

from engine.graveyard_memory import GraveyardMemory

ROOT = Path(__file__).resolve().parents[2]
REGISTRY = "domains/ogu_aro/graveyard_witnesses/registry.json"


@pytest.fixture(scope="module")
def memory():
    return GraveyardMemory(ROOT)


def test_entire_executable_registry_is_addressable(memory):
    for witness in json.loads((ROOT / REGISTRY).read_text())["witnesses"]:
        record = memory.lookup(witness["id"])
        assert record["minimal_dimensions"] == witness["minimal_dimensions"]
        assert record["checks"] == witness["checks"]
        assert record["witness"]
        if record["id"] != "A-S1":
            assert record["claim"] == witness["refuted_hypothesis"]
            assert record["status"] == "refuted"


@pytest.mark.parametrize(("key", "canonical"), [
    ("D1-baseline", "D1"), ("D1-E1", "D1"), ("D2-P1-v1", "D2"),
    ("D2-P2", "D2-P2-v1"), ("D2-C1-v1", "E-rank1"),
    (" O1 ", "O1-fullrank-shear-gap"), ("H-O1-1", "O1-fullrank-shear-gap"),
    ("H-O2-1", "O2-separable-lifting-gap"), ("O4", "O4-supermodular-synergy"),
    ("o8", "O8-sion-gap"), ("hyp-o8-1d-sion-zero-gap", "O8-sion-gap"),
    ("T2", "T2-xu-burer-soc"), ("T3", "T3-chen-zhang"),
    ("T4", "T4-gtw25"), ("T5", "T5-beg18"), ("c83f2a6", "c83f2a6/156"),
])
def test_historical_names(memory, key, canonical):
    assert memory.lookup(key) == memory.lookup(canonical)
    assert memory.lookup(key)["id"] == canonical


def test_p6_is_the_same_durable_instance_not_a_lag_bound(memory):
    record = memory.lookup("c83f2a6/156")
    assert record["instance"] == {
        "T": 4, "G": 2, "c": 10, "h": 1, "delta": 2, "lo": [2, 3, 1, 5],
    }
    assert "156 < 2046/13" in record["witness"]
    path, decl = record["evidence"][0].split("#")
    assert f"theorem {decl} :" in (ROOT / path).read_text()
    assert "one-lag value 4131/26" in record["witness"]


def test_o1_and_o8_match_historical_witness_values(memory):
    base = ROOT / "research/counterexamples"
    o1 = memory.lookup("O1")
    shear = json.loads((base / o1["id"] / "results.json").read_text())["fullrank_shear_witness"]
    assert f'ADR={shear["V_ADR"]} > ARO={shear["V_ARO"]}' in o1["witness"]
    o8 = memory.lookup("O8")
    gap = json.loads((base / o8["id"] / "results.json").read_text())
    assert f'V({{1}})={gap["V_r1"]}' in o8["witness"]
    assert gap["V_mm_full"] == gap["V_mm_prefix"]
    assert f'V_mm_prefix=V_mm_full={gap["V_mm_full"]}' in o8["witness"]


def test_priors_exclude_controls_children_and_open_targets(memory):
    block = ElementTree.fromstring(memory.refuted_priors())
    assert block.tag == "refuted_priors"
    ids = [prior.attrib["id"] for prior in block]
    assert ids == sorted(key for key, node in memory.frontier_graph()["nodes"].items()
                         if node["status"] == "refuted")
    assert "rank-one-necessity" in ids and "c83f2a6/156" in ids
    for key, status in {
        "A-S1": "positive_probe", "E-R1-child-v1": "unproved_sketch",
        "T1": "oracle_verified", "T6": "oracle_verified", "T7": "oracle_verified",
        "conj-o8-quantifier-gap": "open", "H-O8-1": "lean_proved", "H-O4-1": "lean_proved",
        "terminal_buffer_exact": "lean_proved",
    }.items():
        record = memory.lookup(key)
        assert record["id"] not in ids and record["status"] == status
    assert memory.lookup("O1-not-a-known-lemma") is None
    assert memory.lookup("") is None


def test_frontier_is_reproducible_and_resolves_to_local_evidence(memory):
    graph = memory.frontier_graph()
    assert json.loads(memory.to_json()) == graph
    assert memory.to_json() == GraveyardMemory(ROOT).to_json()
    assert memory.refuted_priors() == GraveyardMemory(ROOT).refuted_priors()
    for key, record in graph["nodes"].items():
        assert memory.lookup(key) == record
        assert record["evidence"]
        for ref in record["evidence"]:
            assert (ROOT / ref.partition("#")[0]).is_file(), ref
    edges = {(e["source"], e["relation"], e["target"]) for e in graph["edges"]}
    assert {end for src, _, dst in edges for end in (src, dst)} == set(graph["nodes"])
    assert ("E-R1-child-v1", "repairs", "E-rank1") in edges
    assert ("terminal_buffer_exact", "supplies_counterexample_to", "c83f2a6/156") in edges
    assert ("O1-fullrank-shear-gap", "constrains", "conj-o1-adr-exactness-char") in edges
    memory.lookup("D2")["checks"].clear()
    graph["edges"].clear()
    assert memory.lookup("D2")["checks"] and memory.frontier_graph()["edges"]
