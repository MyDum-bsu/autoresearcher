"""Bind the offline Lean controls and inventory to the sources used by pytest."""

import json

from .lean import check


def test_singleton_substitution_control():
    modules, _, _ = check.inspect_sources()
    record = json.loads((check.RECEIPTS / "lean.json").read_text())
    result = record["vacuity_control"]
    assert result["legacy_singleton_proof"] == "accepted"
    assert result["singleton_substitution"] == "rejected"
    assert result["fixed_instances"] == ["integer_reduction", "joint"]
    probe = check.vacuity_probe(modules)
    assert check.sha(probe.encode()) == result["probe_sha256"]
    assert probe.splitlines()[result["proof_line"] - 1].strip() == "exact singleton_answer X ha hb"
    assert "let z := w.encode a b" in probe
    assert set(record["rejected_mutations"]) == set("HPAGWRF")


def test_build_and_axiom_inventory():
    modules, names, order = check.inspect_sources()
    record = json.loads((check.RECEIPTS / "lean.json").read_text())
    assert record["lake_modules"] == list(order)
    assert check.INVENTORY.read_text() == check.inventory_text(modules, names)
    for file, digest in record["source_sha256"].items():
        assert check.sha((check.HERE / file).read_bytes()) == digest, file
    log = (check.RECEIPTS / "axioms.txt").read_bytes()
    assert check.sha(log) == record["print_axioms_sha256"]
    axioms = check.check_output(log.decode(), names)
    assert len(axioms) == record["theorem_count"]
    assert set().union(*axioms.values()) == set(record["axioms_used"]) <= check.ALLOWED
