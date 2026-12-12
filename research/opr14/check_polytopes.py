"""Test the sharp bound on GKZ's LP with arbitrary nonnegative price polytopes."""

import json
from collections import Counter
from fractions import Fraction as Q
from hashlib import sha256
from itertools import combinations
from random import Random

from verification.oracles.exact_lp import solve_exact_lp

from .check_relaxation import geometric
from .game import Group, require, total
from .relaxation import _refill, retention


def fractional(c, p, vertices):
    """Minimize early cost plus simultaneous fractional late cost, GKZ (29)-(34)."""
    n = len(c)
    rows = [[int(k % n == i) for k in range(2 * n)] + [0] for i in range(n)]
    rows.extend([0] * n + list(v) + [-1] for v in vertices)
    res = solve_exact_lp(
        [*c, *([0] * n), 1],
        A_ub=rows,
        b_ub=[1] * n + [0] * len(vertices),
        A_eq=[[1] * (2 * n) + [0]],
        b_eq=[p],
    )
    require(res.status == "optimal", res)
    y = res.x[n : 2 * n]
    g = Group(tuple((a, 0, 0) for a in c), p)
    x = _refill(g, y)
    require(all(a >= 0 and b >= 0 and a + b <= 1 for a, b in zip(x, y, strict=True)), x, y)
    require(total(x) + total(y) == p, x, y, p)
    t = max(total(a * b for a, b in zip(v, y, strict=True)) for v in vertices)
    price = total(a * b for a, b in zip(c, x, strict=True))
    require(price + t == res.objective, res)
    return price + t, x, y, t


def fixed(c, p, vertices, early):
    """Maximize the minimum cost over all convex combinations of the quoted prices."""
    first = total(c[i] for i in early)
    if len(early) == p:
        return first
    m = len(vertices)
    rest = [i for i in range(len(c)) if i not in early]
    q = p - len(early)
    rows = [[-total(v[i] for i in s) for v in vertices] + [1] for s in combinations(rest, q)]
    res = solve_exact_lp(
        [0] * m + [-1], A_ub=rows, b_ub=[0] * len(rows), A_eq=[[1] * m + [0]], b_eq=[1]
    )
    require(res.status == "optimal", res)
    prob = res.x[:m]
    require(min(prob) >= 0 and total(prob) == 1, prob)
    realized = sorted(total(b * v[i] for b, v in zip(prob, vertices, strict=True)) for i in rest)
    require(total(realized[:q]) == -res.objective, res)
    return first - res.objective


def instances():
    yield "GKZ14", (10, 1), 2, ((0, 0), (1, 0), (0, 2))
    for n in range(1, 7):
        items = geometric(n).groups[0].items
        costs = tuple(a for a, _, _ in items)
        vertices = [tuple(Q(i == j) * d for i, (_, _, d) in enumerate(items)) for j in range(n)]
        yield f"tight-{n}", costs, n, vertices
    rng = Random(141912)
    for k in range(240):
        n = 1 + k % 6
        p = rng.randint(1, n)
        m = rng.randint(1, 7)
        costs = tuple(Q(rng.randrange(9), rng.randint(1, 4)) for _ in range(n))
        vertices = [
            tuple(Q(rng.randrange(16), rng.randint(1, 5)) for _ in range(n)) for _ in range(m)
        ]
        yield f"seeded-{k}", costs, p, vertices


def check(name, c, p, vertices):
    n = len(c)
    lower, x, y, t = fractional(c, p, vertices)
    exact = {s: fixed(c, p, vertices, s) for k in range(p + 1) for s in combinations(range(n), k)}
    v = min(exact.values())
    trials = {}
    for r in sorted({Q(0)} | {a for a in x if a < 1}):
        early = tuple(i for i in range(n) if x[i] > r)
        late = tuple(Q(0) if i in early else min(Q(1), y[i] / (1 - r)) for i in range(n))
        require(len(early) <= p <= len(early) + total(late), name, early, late)
        bill = max(total(a * b for a, b in zip(w, late, strict=True)) for w in vertices)
        require(bill <= t / (1 - r), name)
        upper = total(c[i] for i in early) + bill
        require(exact[early] <= upper, name, exact, early, upper)
        trials[r] = upper
    best = min(trials.values())
    require(retention(n) * best <= lower <= v <= best, name, lower, v, best)
    if name == "GKZ14" or name.startswith("tight-"):
        require(lower == retention(n) * v, name)
    return lower, v, best, len(exact), len(trials)


def suite():
    counts = Counter()
    digest = sha256()
    max_random = (Q(0), "")
    for data in instances():
        name = data[0]
        lower, v, best, decisions, rounds = check(*data)
        counts["instances"] += 1
        counts["early_sets"] += decisions
        counts["thresholds"] += rounds
        counts["strict"] += lower < v
        counts["zero"] += v == 0
        if lower and name.startswith("seeded-"):
            max_random = max(max_random, (v / lower, name))
        digest.update(repr((name, lower, v, best, decisions, rounds)).encode())
    require(counts["instances"] == 247, counts)
    return {
        "counts": dict(counts),
        "witness_sha256": digest.hexdigest(),
        "seeded_maximum": [str(max_random[0]), max_random[1]],
    }


if __name__ == "__main__":
    print(json.dumps(suite(), sort_keys=True, indent=2))
