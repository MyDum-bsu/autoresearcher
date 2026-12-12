"""Positive and deliberately corrupted exact witness archives."""

import csv
import json
from fractions import Fraction as Q

import pytest

from .cases import cases
from .verify_certificates import HERE, check, verify


def test_archived_inputs():
    lines = (HERE / "certificates.jsonl").read_text().splitlines()
    for line, (name, x, eps) in zip(lines, cases(), strict=True):
        d = json.loads(line)
        assert (d["id"], Q(d["epsilon"]), Q(d["gamma"])) == (name, eps, x.gamma)
        for (quota, items), g in zip(d["groups"], x.groups, strict=True):
            assert quota == g.quota
            assert tuple(tuple(map(Q, row)) for row in items) == g.items


def test_archived_results():
    results = verify()
    assert results["early_sets"] == 32743
    assert results["strict_policy"] == {"P": 0, "A": 35, "fast": 30}


@pytest.fixture
def observation():
    row = next(
        r
        for r in csv.DictReader((HERE / "benchmark.csv").read_text().splitlines())
        if r["id"] == "observe"
    )
    data = next(
        json.loads(line)
        for line in (HERE / "certificates.jsonl").read_text().splitlines()
        if json.loads(line)["id"] == "observe"
    )
    assert check(data, row)[1] == Q(1, 2)
    return data, row


def test_missing_early_choice(observation):
    data, row = observation
    data["attacks"].pop()
    with pytest.raises(ValueError, match="missing attack"):
        check(data, row)


def test_overspent_attack(observation):
    data, row = observation
    data["attacks"][0][0] = ["1", "1"]
    with pytest.raises(ValueError, match="attack"):
        check(data, row)


def test_overlapping_sets(observation):
    data, row = observation
    data["P"]["mask"] = 1
    with pytest.raises(ValueError, match="mass"):
        check(data, row)


def test_extra_capacity(observation):
    data, row = observation
    data["A"]["mass"] = ["1", "1"]
    with pytest.raises(ValueError, match="residual"):
        check(data, row)


def test_worst_response_must_match(observation):
    data, row = observation
    data["fast"]["tight_theta"] = "1"
    with pytest.raises(ValueError, match="unmatched attack"):
        check(data, row)


def test_violated_bound(observation):
    data, row = observation
    data["fast"]["upper"] = "1"
    with pytest.raises(ValueError, match="ratio"):
        check(data, row)
