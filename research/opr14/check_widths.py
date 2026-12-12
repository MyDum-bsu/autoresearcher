"""Adversarial checks for the extension of P and its rejected parent."""

import json
from collections import Counter
from fractions import Fraction as Q
from hashlib import sha256
from itertools import combinations_with_replacement, product

from .algorithms import _fill, _knots, _options
from .cases import cases
from .game import Group, Instance, check_plan, require
from .oracle import attack, exhaustive
from .widths import _events, _local, exact_widths


def counterexample():
    g = Group(((9, 0, 1), (9, 0, 3), (9, 0, 3)), 2)
    x = Instance((g,), Q(5, 2))
    v, _ = exhaustive(x)
    restricted = min(x.gamma * t + _local(g, t, allow_partial=False)[0] for t in set(_events(g)))
    require(restricted == Q(15, 4) > v == Q(7, 2), "C7", v, restricted)
    require(_local(g, Q(1), allow_partial=False)[0] == 2, "endpoints at true price")
    require(_local(g, Q(1))[0] == 1, "fraction at true price")
    return x


def population():
    yield "C7", counterexample()
    for label, x, _ in cases():
        yield "corpus:" + label, x
    pool = list(product((3,), (0, 1), (0, 1, 3)))
    for i, row in enumerate(combinations_with_replacement(pool, 3)):
        for quota, gamma in product((1, 2, 3), (0, Q(1, 2), 1, Q(3, 2), Q(5, 2), 3)):
            yield f"grid:{i}/{quota}/{gamma}", Instance((Group(row, quota),), gamma)


def suite():
    counts = Counter()
    digest = sha256()
    for label, x in population():
        counts[label.partition(":")[0]] += 1
        use_quota = set()
        for g in x.groups:
            use_quota.add(g.quota <= len({d for _, _, d in g.items if d}))
            candidates = set(_events(g))
            options = list(_options(g))
            actual = {k for o in options for k in _knots(o)}
            require(actual <= candidates, "omitted knot", g, actual - candidates)
            counts["group_knot_sets"] += 1
            counts["local_choices"] += len(options)
            # Include a non-event price and a price above all widths.
            for t in sorted({Q(0), Q(1, 3), max(candidates) + 1, max(candidates) / 2}):
                ref = min(_fill(g, o, t)[0] for o in options)
                test = _local(g, t)[0]
                require(ref == test, "local", label, g, t, ref, test)
                counts["fixed_prices"] += 1
        counts["using_both"] += len(use_quota) == 2
        v, _ = exhaustive(x)
        for mixed in (False, True):
            plan = exact_widths(x, mixed=mixed)
            require(
                v == plan.upper == check_plan(x, plan) == attack(x, plan.early).value,
                label,
                x,
                plan,
                v,
            )
            digest.update(repr((label, v, mixed, plan)).encode())
            counts["solutions"] += 1
    require(counts["solutions"] == 2 * (1 + 613 + 1008) and counts["using_both"] > 0, counts)
    return {"checks": dict(counts), "solution_sha256": digest.hexdigest()}


if __name__ == "__main__":
    print(json.dumps(suite(), sort_keys=True, indent=2))
