"""YES instances with a strictly suboptimal policy within 3/Q of optimum.

A separate stress test of the reduction-to-exactness argument for an FPTAS
that returns only a first decision. All costs and the common budget are
integers. Each comparison comes with a feasible attack and a feasible plan.
"""

import json
from fractions import Fraction as Q
from heapq import heappop, heappush

from .falsify_opr14 import anchor_attack
from .game import Plan, check_plan, require, total
from .oracle import exhaustive
from .reductions import anchors, narrow_gap


def balance(m: int, k: int) -> tuple[int, ...]:
    """Split one largest reciprocal in half at each step, preserving mass k."""
    require(k >= 1 and 2 * k <= m, "infeasible balancing problem")
    heap = [2] * (2 * k)
    while len(heap) < m:
        value = 2 * heappop(heap)
        heappush(heap, value)
        heappush(heap, value)
    require(max(heap) <= 2 * m and total(Q(1, d) for d in heap) == k, "balancing")
    return tuple(heap)


def policy_gap(t: int) -> dict:
    seed, _, six_over_q = narrow_gap(t)
    raw = seed.groups[0]
    m, k = seed.n - 1, raw.quota - 1
    width = raw.items[-1][2]
    ds = tuple(int(d / width) for _, _, d in raw.items[:-1])
    error = six_over_q / 6
    require(ds[0] == min(ds) == 3 and total(Q(1, d) for d in ds) == k + error, "CRT")
    balanced = balance(m, k)
    ordinary = tuple((d, 1) for d in ds + balanced)
    x, b = anchors(ordinary, m - k, Q(1))
    scale = x.groups[0].items[-1][2]
    good, bad = tuple(range(m)), tuple(range(m, 2 * m))
    y = [Q(0)] * m + [Q(1, d) for d in balanced] + [Q(1)]
    v = [Q(1, d) for d in ds] + [Q(0)] * m + [Q(1)]
    v[0] -= error
    for early, mass, eta, excess in ((good, y, 0, 0), (bad, v, -3, 3 * error)):
        lower = anchor_attack(x, ordinary, early, eta)
        upper = check_plan(x, Plan((early,), scale, (tuple(mass),), b + excess))
        require(lower == upper == b + excess, "unmatched policy bounds", t, early)
    if m <= 6:
        require(exhaustive(x)[0] == b, "unexpected optimum", t)
    return {
        "t": t,
        "n": x.n,
        "V": b,
        "suboptimal_gap": str(3 * error),
        "within_1_over_n": 3 * error * x.n <= b,
        "lost_in_binary64": float(b + 3 * error) == b,
    }


def suite() -> list[dict]:
    return [policy_gap(t) for t in (2, 3, 4, 5, 6, 8, 12, 16, 24, 32)]


if __name__ == "__main__":
    print(json.dumps(suite(), sort_keys=True, indent=2))
