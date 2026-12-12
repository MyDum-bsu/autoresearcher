"""Complement to P using subset sums of reciprocal widths. Exact arithmetic only."""

from collections.abc import Iterator
from fractions import Fraction as Q
from math import lcm

from .algorithms import _fill, _knots, _options
from .game import Group, Instance, Plan, require, total


def _events(g: Group) -> Iterator[Q]:
    """Enumerate supersets of all possible interior crossings, in decreasing width order."""
    yield Q(0)
    slopes = {Q(0)}
    for d in sorted((d for _, _, d in g.items if d), reverse=True):
        yield d
        # The first realization of a slope has largest possible minimum width.
        new = {s + 1 / d for s in slopes} - slopes
        for s in new:
            for h in range(1, g.quota + 1):
                t = h / s
                if t >= d:
                    break
                yield t
        slopes.update(new)


def _local(g: Group, theta: Q, *, allow_partial: bool = True):
    """At a fixed price, try each possible exceptional item and an all-endpoint fill.

    Keys are exact scaled masses. At equal mass only the cheapest assignment
    matters. The base-four digits record skip, low endpoint, late unit or buy.
    """
    caps = [theta / d if theta < d else Q(1) for _, _, d in g.items]
    scale = lcm(*(u.denominator for u in caps))
    unit = lcm(theta.denominator, *(v.denominator for row in g.items for v in row))
    charge = int(unit * theta)
    data = [tuple(int(unit * z) for z in row) for row in g.items]
    steps = []
    for (a, c, d), u in zip(data, caps, strict=True):
        upper = int(scale * u)
        full = c * scale + max(0, d - charge) * scale
        options = [(scale, a * scale, 3) if a * scale <= full else (scale, full, 2)]
        if 0 < upper < scale:
            options.append((upper, c * upper, 1))
        steps.append(options)
    target = scale * g.quota
    best = None
    pivots = range(-1, len(data) if allow_partial and scale > 1 else 0)
    for pivot in pivots:
        dp = {0: (0, 0)}
        for i, options in enumerate(steps):
            if i == pivot:
                continue
            after = dp.copy()
            for mass, (paid, choices) in dp.items():
                for amount, cost, digit in options:
                    new = mass + amount
                    if new > target:
                        continue
                    candidate = (paid + cost, choices | (digit << (2 * i)))
                    if new not in after or candidate < after[new]:
                        after[new] = candidate
            dp = after
        for mass, (paid, choices) in dp.items():
            left = target - mass
            if left > scale or (pivot < 0 and left):
                continue
            if left:
                _, c, d = data[pivot]
                paid += c * left + max(0, d * left - charge * scale)
            result = paid, choices, pivot, left
            if best is None or result < best:
                best = result
    require(best is not None, "missing full allocation")
    paid, choices, pivot, left = best
    digits = tuple((choices >> (2 * i)) & 3 for i in range(len(data)))
    early = tuple(i for i, v in enumerate(digits) if v == 3)
    y = [(Q(0), caps[i], Q(1), Q(0))[v] for i, v in enumerate(digits)]
    if pivot >= 0:
        y[pivot] = Q(left, scale)
    return Q(paid, scale * unit), early, tuple(y)


def exact_widths(x: Instance, *, mixed: bool = True) -> Plan:
    """Exact in n^O(1+max_j min(quota_j, distinct positive widths_j)) operations.

    With mixed=False, use the reciprocal-sum method in every group. The number
    of distinct reciprocal subset sums can itself be exponentially large.
    """
    prices = set()
    menus = []
    for g in x.groups:
        distinct = len({d for _, _, d in g.items if d})
        if mixed and g.quota <= distinct:
            menu = tuple(_options(g))
            for opt in menu:
                prices.update(_knots(opt))
            menus.append(menu)
        else:
            prices.update(_events(g))
            menus.append(None)
    best = None
    for t in sorted(prices):
        parts = [
            _local(g, t) if menu is None else min(_fill(g, opt, t) for opt in menu)
            for g, menu in zip(x.groups, menus, strict=True)
        ]
        cost = t * x.gamma + total(paid for paid, _, _ in parts)
        if best is None or cost < best.upper:
            best = Plan(tuple(s for _, s, _ in parts), t, tuple(y for _, _, y in parts), cost)
    require(best is not None, "missing price zero")
    return best
