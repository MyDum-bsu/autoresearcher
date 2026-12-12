"""Larger games with an exact two-sided witness, independent of both algorithms."""

import json
from fractions import Fraction as Q
from math import comb, prod

from .algorithms import exact, fptas
from .game import Group, Instance, Plan, check_plan, play, require, total
from .oracle import attack

# Each entry gives the number of complementary pairs in each group.
DESIGNS = (
    ("many-small", (1,) * 12, Q(1, 7), Q(1, 3)),
    ("many-ties", (1,) * 21, Q(1), Q(1, 2)),
    ("many-fractional", (1,) * 32, Q(43, 7), Q(1)),
    ("one-large", (24,), Q(1), Q(1, 3)),
    ("mixed", (1, 2, 3, 5, 8, 13), Q(15, 2), Q(1, 2)),
    ("large-tiny-budget", (15, 16, 17), Q(1, 10**45), Q(1)),
)


def balanced_game(pairs: tuple[int, ...], gamma: Q) -> tuple[Instance, Plan]:
    """Uniform price 4 on late options is attainable simultaneously across groups."""
    k = sum(pairs)
    require(0 < gamma <= k and min(pairs) > 0, pairs, gamma)
    theta = Q(4 * k) / gamma
    groups, early, mass, delta = [], [], [], []
    for j, r in enumerate(pairs):
        fee = Q(4) - Q(1, j + 1)
        items = [(fee, 10, 2)]
        amounts = [Q(0)]
        for i in range(r):
            y = Q(i + 1, 2 * i + 3 + j % 5)
            for v in (y, 1 - y):
                items.append((8 * k + 1, 0, theta / v))
                amounts.append(v)
        groups.append(Group(tuple(items), r + 1))
        mass.append(tuple(amounts))
        early.append((0,))
        delta.append(tuple(gamma * v / k for v in amounts))
    x = Instance(tuple(groups), gamma)
    v = total(g.items[0][0] for g in x.groups) + 4 * k
    optimum = Plan(tuple(early), theta, tuple(mass), v)
    require(check_plan(x, optimum) == v == play(x, optimum.early, tuple(delta))[1], "witness")
    # In this scenario, even a buyer choosing the stage after observation must pay v.
    lower = Q(0)
    for g, row in zip(x.groups, delta, strict=True):
        prices = [min(a, c + d * z) for (a, c, d), z in zip(g.items, row, strict=True)]
        lower += total(sorted(prices)[: g.quota])
    require(lower == v, "clairvoyant lower bound", x, lower, v)
    return x, optimum


def assess(name: str, pairs: tuple[int, ...], gamma: Q, eps: Q) -> dict:
    x, optimum = balanced_game(pairs, gamma)
    v = optimum.upper
    p_checked = max(pairs) == 1
    if p_checked:
        p = exact(x)
        require(p.upper == v == check_plan(x, p) == attack(x, p.early).value, name, p, v)
    a = fptas(x, eps)
    cost = attack(x, a.early).value
    certificate = check_plan(x, a)
    require(v <= cost <= certificate <= a.upper <= (1 + eps) * v, name, a, v, cost)
    return {
        "name": name,
        "n": x.n,
        "groups": len(x.groups),
        "max_quota": max(pairs) + 1,
        "early_sets": prod(
            sum(comb(len(g.items), i) for i in range(g.quota + 1)) for g in x.groups
        ),
        "gamma": str(gamma),
        "epsilon": str(eps),
        "V": str(v),
        "P_checked": p_checked,
        "J_A/V": str(cost / v),
        "F_A/V": str(certificate / v),
        "U_A/V": str(a.upper / v),
    }


if __name__ == "__main__":
    print(json.dumps([assess(*d) for d in DESIGNS], sort_keys=True, indent=2))
