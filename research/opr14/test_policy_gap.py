"""A near-optimal binary policy can lose a strict threshold decision."""

import json
from fractions import Fraction as Q
from pathlib import Path

from .policy_gap import balance, suite


def test_balancing():
    for m in range(2, 61):
        for k in range(1, m // 2 + 1):
            row = balance(m, k)
            assert len(row) == m and min(row) >= 2 and max(row) <= 2 * m
            assert sum(Q(1, d) for d in row) == k


def test_wrong_policy():
    rows = suite()
    assert rows == json.loads((Path(__file__).parent / "receipts/policy_gap.json").read_text())
    assert all(Q(d["suboptimal_gap"]) > 0 and d["within_1_over_n"] for d in rows)
    row = next(d for d in rows if d["t"] == 12)
    assert (row["n"], row["V"]) == (209, 100468)
    assert Q(row["suboptimal_gap"]) == Q(1, 50708377254535)
    assert row["lost_in_binary64"]
