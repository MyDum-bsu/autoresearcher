"""Exact worst-case policy ratios for the two specified implementations.

Run as python -B -m research.opr14.sharpness. See SHARPNESS.md for the
predictions and the technical note, Appendix A, for proofs. No numerical solvers.
"""

import json
from fractions import Fraction as Q
from math import lcm

from .algorithms import fptas, static_bound
from .game import Group, Instance, Plan, check_plan, play, require, total
from .oracle import attack, exhaustive
from .relaxation import fast_fptas, relax, retention, rounded


def basic(n: int, eps: Q, shift: int) -> dict:
    """Across the bucket cap. Shift 2 misses by one, shift 1 fits by one."""
    r = Q(n + 1) / eps
    require(n >= 6 and 0 < eps <= 1 and r.denominator == 1 and shift in (1, 2), n, eps, shift)
    h = int(r) + shift
    m = n - 2
    big = m * h
    items = ((m * (h - 2 * shift - 2), 0, big), (2 * big, 0, big)) + ((m, 1, 1),) * m
    x = Instance((Group(items, n),), 1)
    lower = big + m
    # Spend one on item 1. Even knowing prices before both decisions costs lower.
    delta = ((0, 1) + (0,) * m,)
    require(
        total(min(a, c + d * v) for (a, c, d), v in zip(items, delta[0], strict=True)) == lower, x
    )
    late = Plan(((),), Q(big), ((Q(1),) * n,), Q(lower))
    require(check_plan(x, late) == play(x, late.early, delta)[1] == lower, x)
    if n <= 8:
        require(exhaustive(x)[0] == lower, "basic exhaustive", n, eps)
    require(static_bound(x).upper == 2 * m * r, x)
    p = fptas(x, eps)
    selected = tuple(range(2, n)) if shift == 2 else ()
    require(p.early == (selected,) and p.theta == big, "basic decision", x, p)
    # Under a full quota, the worst extra charge is the largest deferred width.
    deferred = [i for i in range(n) if i not in selected]
    value = total(items[i][0] for i in selected) + total(items[i][1] for i in deferred)
    value += max(items[i][2] for i in deferred)
    require(value == attack(x, p.early).value == play(x, p.early, delta)[1], "basic attack", x)
    expected = Q(h + m, h + 1) if shift == 2 else Q(1)
    charged = big + m * Q(m, 1 if shift == 2 else 2)
    require(value / lower == expected and value == check_plan(x, p) <= p.upper == charged, x, p)
    require(lower <= value <= charged <= (1 + eps) * lower, x, p)
    fast = fast_fptas(x, eps)
    require(check_plan(x, fast) == fast.upper == attack(x, fast.early).value == lower, x, fast)
    return {
        "n": n,
        "epsilon": str(eps),
        "shift": shift,
        "cap_residual": int(2 * r + n + 1 - 2 * h - m),
        "L": str(lower),
        "J": str(value),
        "U": str(charged),
        "J/V": str(expected),
        "J-L": str(value - lower),
        "U-L": str(charged - lower),
        "tolerance": str(eps * lower),
        "fast_J": str(fast.upper),
    }


def paired(k: int, eps: Q, *, reverse: bool = False, premium: Q = Q(0)) -> dict:
    """A tight early exit, a reordered pair, or a strict marginal comparison."""
    require(k >= 2 and 0 < eps <= 1 and 0 <= premium <= Q(1, 2 * k), k, eps, premium)
    widths = [k**i * (k - 1) ** (k - 1 - i) for i in range(k)]
    t, b = widths[0], widths[-1]
    relaxed = retention(k) * b
    z = max(Q(0), (b - relaxed) / eps - relaxed)
    scale = lcm(z.denominator, premium.denominator)
    initial = (b + z) * scale
    lp = (relaxed + z) * scale
    groups = [Group((((t + z) * scale, z * scale, t * scale),), 1)]
    # Raise each later primary to the alternative nominal price. Spend the rest on item 1.
    spent = Q(0)
    delta = []
    masses = [(Q(1),)]
    excess = Q(0)
    step = -1 if reverse else 1
    for d in widths[1:]:
        a = d // k
        items = ((a * scale, 0, d * scale), (2 * b * scale, (a + premium) * scale, t * scale))
        groups.append(Group(items[::step], 1))
        fraction = (a + premium) / d
        delta.append((fraction, Q(0))[::step])
        spent += fraction
        r = Q(t, d)
        masses.append((r, 1 - r)[::step])
        excess += premium * (1 - r) * scale
    x = Instance(tuple(groups), 1)
    move = ((1 - spent,), *delta)
    # One uniform scenario lower-bounds the LP. It can be loose for the binary game.
    uniform = ((Q(1, k),),) + ((Q(1, k), Q(0))[::step],) * (k - 1)
    require(
        all(q.denominator == 1 for g in x.groups for item in g.items for q in item),
        "integer data",
        k,
    )

    def bound(scenario, forced=None):
        require(
            total(map(total, scenario)) <= 1 and all(0 <= v <= 1 for row in scenario for v in row),
            k,
        )
        result = Q(0)
        for j, (group, row) in enumerate(zip(x.groups, scenario, strict=True)):
            if j == forced:
                result += min(a for a, _, _ in group.items)
            else:
                result += min(
                    min(a, c + d * v) for (a, c, d), v in zip(group.items, row, strict=True)
                )
        return result

    require(bound(uniform) == lp, k, eps)
    lower = lp + excess
    if premium:
        require(bound(move) < lower, "O14-C11", k)
        # Condition on any one group with an early purchase.
        for j in range(k):
            scenario = list(uniform)
            if j:
                scenario[j] = (Q(0), Q(0))
                scenario[0] = (Q(2, k),)
            require(bound(scenario, j) >= lower, "conditional lower bound", k, j)
    waiting = Plan(((),) * k, Q(t * scale), tuple(masses), lower)
    require(lower == lp + excess == check_plan(x, waiting) == play(x, waiting.early, move)[1], x)
    if k <= 5:
        require(exhaustive(x)[0] == lower, "paired exhaustive", k, eps)
    f = relax(x)
    require(f.value == lp and f.theta == t * scale, k, eps, f)
    plans = list(rounded(x, f))
    static = static_bound(x)
    sol = fast_fptas(x, eps)
    early = ((0,),) + ((int(reverse),),) * (k - 1)
    require(static.upper == initial and static.early == early, k, eps, static)
    if reverse and not premium:
        require(len(plans) == 1 and sol.early == waiting.early and sol.upper == lower, k, eps, sol)
    else:
        require(len(plans) == k and sol == static, k, eps, sol)
        require(all(check_plan(x, p) == p.upper == initial for p in plans), k, eps, plans)
        require(initial / lp == min(1 + eps, Q(b) / relaxed), k, eps)
    value = play(x, sol.early, move)[1]
    require(value == check_plan(x, sol) == sol.upper == attack(x, sol.early).value, k, eps, sol)
    require(lower <= value <= (1 + eps) * lower, k, eps)
    return {
        "k": k,
        "epsilon": str(eps),
        "reverse": reverse,
        "premium": str(premium),
        "scale": scale,
        "L": str(lower),
        "LP": str(lp),
        "J": str(value),
        "U": str(sol.upper),
        "J/V": str(value / lower),
        "U-L": str(sol.upper - lower),
        "tolerance": str(eps * lower),
        "thresholds": len(plans),
    }


def below(k: int) -> dict:
    """Run the unmodified public method just below the transition with no cost shift."""
    t = (k - 1) ** (k - 1)
    b = k ** (k - 1)
    eps = 1 / retention(k) - 1 - Q(1, 10000)
    groups = [Group(((t, 0, t),), 1)]
    for i in range(1, k):
        d = k**i * (k - 1) ** (k - 1 - i)
        groups.append(Group(((d // k, 0, d), (2 * b, d // k, t)), 1))
    x = Instance(tuple(groups), 1)
    f = relax(x)
    v = b * retention(k)
    require(f.value == v and (1 + eps) * v < b == static_bound(x).upper, k)
    require(all(p.upper == b for p in rounded(x, f)), k)
    p = fast_fptas(x, eps)
    j = attack(x, p.early).value
    require(v <= j <= check_plan(x, p) <= p.upper <= (1 + eps) * v < b, "below transition", k, p)
    return {
        "k": k,
        "epsilon": str(eps),
        "L": str(v),
        "J": str(j),
        "U": str(p.upper),
        "J/V": str(j / v),
        "U-L": str(p.upper - v),
        "tolerance": str(eps * v),
    }


def suite():
    # S1 includes nonintegral reciprocal tolerances and every eligible shift-2
    # case on the indicated list. The shift-1 controls straddle the same limit.
    s1 = []
    for n in (6, 7, 8, 9, 10, 11, 12, 14, 17, 24, 32, 47):
        for eps in (Q(1), Q(1, 2), Q(2, 3), Q(1, 4), Q(3, 4), Q(7, 9), Q(1, 10), Q(1, 32)):
            if (
                (n > 14 and eps < Q(1, 2))
                or (n > 7 and eps < Q(1, 5))
                or ((n + 1) / eps).denominator != 1
            ):
                continue
            s1.append(basic(n, eps, 2))
            if n <= 14:
                s1.append(basic(n, eps, 1))
    s2 = []
    sizes = (2, 3, 4, 5, 6, 8, 10, 16, 32, 64)
    for k in sizes:
        boundary = 1 / retention(k) - 1
        for eps in (Q(1), Q(1, 2), Q(1, 4), Q(1, 10), Q(1, 7777), boundary, boundary - Q(1, 10000)):
            s2.append(paired(k, eps))
            s2.append(paired(k, eps, reverse=True))
        s2.append(paired(k, Q(1, 4), reverse=True, premium=Q(1, 2 * k)))
        if k == 2:
            s2.append(paired(k, Q(1), reverse=True, premium=Q(1, 4)))
    return {"basic": s1, "paired": s2, "below": [below(k) for k in sizes]}


if __name__ == "__main__":
    print(json.dumps(suite(), sort_keys=True, indent=2))
