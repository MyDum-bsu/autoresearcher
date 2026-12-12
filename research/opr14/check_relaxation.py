"""Exact attempts to refute the single-scale algorithm and the finite-n LP bound."""

import json
from collections import Counter
from fractions import Fraction as Q
from hashlib import sha256
from itertools import combinations_with_replacement, product
from random import Random

from verification.oracles.exact_lp import solve_exact_lp

from .algorithms import static_bound
from .cases import cases
from .game import Group, Instance, check_plan, require, total
from .oracle import attack, exact_completion_lp, exhaustive
from .relaxation import (
    Fractional,
    _charge,
    _one_scale,
    _refill,
    fast_fptas,
    relax,
    retention,
    round_at,
    thresholds,
)
from .scaling import DESIGNS, balanced_game


def revealed_lp(x: Instance) -> Q:
    """Maximize the sum of cheapest costs with BOTH stages chosen after observation.

    Variables are deviations, shortfalls, and one cutoff per group. The scenario
    alone gives a lower bound independently of simplex optimality and the scan.
    """
    n, m = x.n, len(x.groups)
    rows, rhs = [[1] * n + [0] * (n + m)], [x.gamma]
    i = 0
    for j, g in enumerate(x.groups):
        for a, c, d in g.items:
            unit = [0] * (2 * n + m)
            unit[i] = 1
            price = [0] * len(unit)
            price[n + i] = -1
            price[2 * n + j] = 1
            late = price.copy()
            late[i] = -d
            rows.extend((unit, price, late))
            rhs.extend((1, a, c))
            i += 1
    costs = [0] * n + [1] * n + [-g.quota for g in x.groups]
    res = solve_exact_lp(costs, A_ub=rows, b_ub=rhs)
    require(res.status == "optimal", "revealed LP", res)
    delta = res.x[:n]
    require(all(0 <= z <= 1 for z in delta) and total(delta) <= x.gamma, delta)
    it = iter(delta)
    v = Q(0)
    for g in x.groups:
        prices = sorted(min(a, c + d * next(it)) for a, c, d in g.items)
        v += total(prices[: g.quota])
    require(-res.objective == v, "direct lower bound", v, res)
    return v


def geometric(n: int) -> Instance:
    """Integer form. At n=1 use one unit of either price."""
    prev = 0
    items = []
    for i in range(n):
        d = n**i * (n - 1) ** (n - 1 - i)
        items.append((d - prev, 0, d))
        prev = d
    return Instance((Group(tuple(items), n),), 1)


def full_cost(x, plan):
    # Single full group, zero nominal prices, budget one.
    early = frozenset(plan.early[0])
    items = x.groups[0].items
    bill = total(items[i][0] for i in early)
    return bill + max((d for i, (_, _, d) in enumerate(items) if i not in early), default=Q(0))


def sharp(n):
    x = geometric(n)
    v = Q(n ** (n - 1))
    f = relax(x)
    require(f.value == retention(n) * v, "geometric", n, f.value, v)
    # Even after full revelation the uniform attack already forces this LP cost.
    uniform = total(min(a, d / n) for a, _, d in x.groups[0].items)
    require(uniform == f.value, uniform, f)
    if n <= 6:
        require(exhaustive(x)[0] == v and revealed_lp(x) == uniform, "small geometric", n)
    # The suffixes are the cheapest first decisions at each last late index.
    items = x.groups[0].items
    for k in range(n + 1):
        price = Q(0) if not k else items[k - 1][2]
        require(price + total(a for a, _, _ in items[k:]) == v, k, n)
    best = check_curve(x, f)[0]
    require(check_plan(x, best) == v == full_cost(x, best), "threshold tightness", n, best)
    fast = fast_fptas(x, Q(1, 5))
    require(v <= full_cost(x, fast) <= check_plan(x, fast) <= fast.upper <= Q(6, 5) * v, fast)
    return str(v / f.value)


def controls():
    # C8. An arbitrary LP optimum is not in the form required by threshold rounding.
    x = Instance((Group(((1, 2, 0),) * 2, 1),), 1)
    y = ((Q(0), Q(0)),)
    f = Fractional(((Q(1, 2), Q(1, 2)),), Q(0), y, Q(1))
    require(revealed_lp(x) == f.value == _charge(x, f.theta, f.early, y), "C8")
    try:
        round_at(x, f, Q(1, 2))
    except ValueError as error:
        require(error.args[0] == "insufficient remaining mass", error)
    else:
        raise RuntimeError("C8 should fail without refill")
    require(check_plan(x, round_at(x, relax(x), Q(1, 2))) == 1, "C8 repair")
    # C9. Four thirds fails at three items.
    require(sharp(3) == "27/19" and Q(27, 19) > Q(4, 3), "C9")
    # C10. Clipping widths changes the relaxation, even with one item.
    w = Instance((Group(((1, 0, 2),), 1),), Q(1, 2))
    wrong = Instance((Group(((1, 0, 1),), 1),), Q(1, 2))
    require(relax(w).value == revealed_lp(w) == 1 > relax(wrong).value == Q(1, 2), "C10")


def check_curve(x, f, *, interior=False):
    """Test every breakpoint and optionally the midpoint of each interval."""
    first = Q(0)
    for g, row, y in zip(x.groups, f.early, f.mass, strict=True):
        partial = 0
        for (a, _, _), u, v in zip(g.items, row, y, strict=True):
            require(u >= 0 and v >= 0 and u + v <= 1, "capacity", u, v)
            first += a * u
            partial += int(u > 0 and u + v < 1)
        require(total(row) + total(y) == g.quota and partial <= 1, "refill", row, y)
    require(_charge(x, f.theta, f.early, f.mass) == f.value, f)
    points = thresholds(f)
    if interior:
        points += [(a + b) / 2 for a, b in zip(points, points[1:] + [Q(1)], strict=True)]
    plans = []
    for r in points:
        plan = round_at(x, f, r)
        paid = total(g.items[i][0] for g, s in zip(x.groups, plan.early, strict=True) for i in s)
        require(
            check_plan(x, plan) == plan.upper <= paid + (f.value - first) / (1 - r),
            "bad capped fill",
            f,
            r,
        )
        plans.append(plan)
    best = min(plans, key=lambda p: p.upper)
    require(retention(x.n) * best.upper <= f.value, "threshold bound", best, f)
    return best, len(points)


def arbitrary():
    rng = Random(140519)
    noninteger = 0
    checked = 0
    for _ in range(1200):
        n = rng.randint(1, 11)
        p = rng.randint(1, n)
        den = rng.randint(2, 12)
        items = tuple(tuple(rng.randint(0, 12) for _ in range(3)) for _ in range(n))
        g = Group(items, p)
        x = Instance((g,), Q(rng.randint(0, 13), 5))
        samples = Counter(i // den for i in rng.sample(range(n * den), p * den))
        y = tuple(Q(rng.randint(0, samples[i]), den) for i in range(n))
        row = _refill(g, y)
        price = Q(rng.randint(0, 23), 4)
        noninteger += total(row).denominator != 1
        f = Fractional((row,), price, (y,), _charge(x, price, (row,), (y,)))
        checked += check_curve(x, f, interior=True)[1]
    require(noninteger > 500, "few fractional totals")
    return {"vectors": 1200, "noninteger_early": noninteger, "rounds": checked}


def small():
    yield from cases()
    items = tuple(product((0, 2, 4), (0, 1), (0, 3, 7)))
    for i, pair in enumerate(combinations_with_replacement(items, 2)):
        for quota, gamma in product((1, 2, None), (0, Q(1, 3), 1, Q(3, 2), 2)):
            groups = (Group(pair, quota),) if quota else tuple(Group((v,), 1) for v in pair)
            yield f"grid:{i}/{quota}/{gamma}", Instance(groups, gamma), Q(1, 7)


def suite():
    controls()
    counts = Counter()
    digest = sha256()
    largest = {}
    for name, x, eps in small():
        grid = name.startswith("grid:")
        tag = "grid" if grid else "corpus"
        counts[tag] += 1
        v, _ = exhaustive(x)
        f = relax(x)
        first, steps = check_curve(x, f)
        counts["rounds"] += steps
        require(revealed_lp(x) == f.value <= v <= first.upper, "LP", name, f, v)
        counts["strict_relaxation"] += f.value < v
        counts["zero"] += v == 0
        fast = fast_fptas(x, eps)
        safe = static_bound(x)
        # Force a price scan even on inputs that pass the early exit.
        plans = [("fast", fast)]
        if f.value and x.gamma:
            plans.append(("scan", _one_scale(x, eps, f.value, safe)))
        for kind, plan in plans:
            val = attack(x, plan.early).value
            require(v <= val <= check_plan(x, plan) <= plan.upper <= (1 + eps) * v, kind, name)
            if not grid and kind == "fast":
                require(val == exact_completion_lp(x, plan.early), name)
            counts[kind] += 1
            counts[kind + "_strict"] += val > v
            digest.update(repr((name, kind, f, v, val, plan)).encode())
            if v:
                for label, ratio in (
                    ("gap", v / f.value),
                    (kind + "_policy", val / v),
                    (kind + "_upper", plan.upper / v),
                ):
                    if label not in largest or ratio > largest[label][0]:
                        largest[label] = (ratio, name)
    require(counts["grid"] == 2565 and counts["corpus"] == 613, counts)
    large = {}
    for name, pairs, gamma, eps in DESIGNS:
        x, opt = balanced_game(pairs, gamma)
        f = relax(x)
        p = fast_fptas(x, eps)
        v = opt.upper
        require(f.value == v == attack(x, p.early).value == check_plan(x, p) == p.upper, name)
        large[name] = str(p.upper / v)
    return {
        "counts": dict(counts),
        "maxima": {k: [str(r), name] for k, (r, name) in largest.items()},
        "witness_sha256": digest.hexdigest(),
        "arbitrary": arbitrary(),
        "sharp_by_n": {str(n): sharp(n) for n in range(1, 33)},
        "larger_upper_ratios": large,
    }


if __name__ == "__main__":
    print(json.dumps(suite(), sort_keys=True, indent=2))
