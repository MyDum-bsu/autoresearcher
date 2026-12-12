"""Fractional lower bound, common-threshold rounding and a faster FPTAS.

Only the preliminary relaxation uses fractional early purchases. Every Plan
returned by this module has binary early purchases and exact residual quotas.
"""

from collections.abc import Iterator
from dataclasses import dataclass
from fractions import Fraction as Q
from itertools import chain
from math import ceil

from .algorithms import _fill, _knots, _length, _Option, _search, static_bound
from .game import Group, Instance, Number, Plan, Vector, rational, require, total


@dataclass(frozen=True)
class Fractional:
    early: Vector
    theta: Q
    mass: Vector
    value: Q


def retention(n: int) -> Q:
    """Sharp lower bound for the relaxed value divided by the binary optimum."""
    require(n >= 1, n)
    return 1 - Q(n - 1, n) ** n


def _clipped(g: Group) -> _Option:
    # Only the marginal prices are clipped. Segment lengths use the original width.
    parts = sorted(
        (min(a, c + high * d), i, high, d)
        for i, (a, c, d) in enumerate(g.items)
        for high in (False, True)
    )
    return _Option((), Q(0), g.quota, tuple(parts))


def _refill(g: Group, late: tuple[Q, ...]) -> tuple[Q, ...]:
    """Given late masses, saturate early capacities by ascending first price."""
    left = g.quota - total(late)
    require(left >= 0, "overfilled late mass")
    early = [Q(0)] * len(g.items)
    for i in sorted(range(len(g.items)), key=lambda j: g.items[j][0]):
        early[i] = min(left, 1 - late[i])
        left -= early[i]
    require(left == 0, "underfilled early mass")
    return tuple(early)


def _charge(x: Instance, price: Q, early: Vector, mass: Vector) -> Q:
    cost = x.gamma * price
    for g, row, y in zip(x.groups, early, mass, strict=True):
        for (a, c, d), first, late in zip(g.items, row, y, strict=True):
            cost += a * first + c * late + max(0, d * late - price)
    return cost


def relax(x: Instance) -> Fractional:
    """Solve the LP relaxation by one sorted list per group."""
    menus = tuple(_clipped(g) for g in x.groups)
    events = {t for menu in menus for t in _knots(menu)}

    def score(t: Q) -> Q:
        return x.gamma * t + total(_fill(g, o, t)[0] for g, o in zip(x.groups, menus, strict=True))

    value, price = min((score(t), t) for t in events)
    early, mass = [], []
    for g, o in zip(x.groups, menus, strict=True):
        _, _, z = _fill(g, o, price)
        y = tuple(
            Q(0) if a <= c else min(v, _length(d, False, price)) if a < c + d else v
            for (a, c, d), v in zip(g.items, z, strict=True)
        )
        mass.append(y)
        early.append(_refill(g, y))
    result = Fractional(tuple(early), price, tuple(mass), value)
    require(_charge(x, price, result.early, result.mass) == value, "relaxed charge", x, result)
    return result


def thresholds(f: Fractional) -> list[Q]:
    """Left endpoints, with strict early inequality. Positive mass one is never excluded."""
    return sorted({Q(0)} | {v for row in f.early for v in row if v < 1})


def round_at(x: Instance, f: Fractional, r: Number) -> Plan:
    """Apply a shared threshold to a refilled solution and trim late mass."""
    r = rational(r)
    require(r < 1, "threshold must be below one")
    scale = 1 / (1 - r)
    early, mass, binary = [], [], []
    for g, row, y in zip(x.groups, f.early, f.mass, strict=True):
        picked = tuple(i for i, a in enumerate(row) if a > r)
        early.append(picked)
        binary.append(tuple(Q(int(a > r)) for a in row))
        left = Q(g.quota - len(picked))
        require(left >= 0, "too many purchases", f, r)
        late = []
        for a, b in zip(row, y, strict=True):
            take = Q(0) if a > r else min(left, Q(1), scale * b)
            late.append(take)
            left -= take
        require(left == 0, "insufficient remaining mass", f, r)
        mass.append(tuple(late))
    price = scale * f.theta if any(any(row) for row in mass) else Q(0)
    charge = _charge(x, price, tuple(binary), tuple(mass))
    return Plan(tuple(early), price, tuple(mass), charge)


def rounded(x: Instance, f: Fractional) -> Iterator[Plan]:
    for r in thresholds(f):
        yield round_at(x, f, r)


def fast_fptas(x: Instance, epsilon: Number) -> Plan:
    """Use a single estimate of the optimum and O(1/epsilon) trial prices."""
    eps = rational(epsilon)
    require(0 < eps <= 1, "epsilon must lie in (0,1]")
    safe = static_bound(x)
    if not x.gamma or not safe.upper:
        return safe
    f = relax(x)
    incumbent = min(chain((safe,), rounded(x, f)), key=lambda p: p.upper)
    if incumbent.upper <= (1 + eps) * f.value:
        return incumbent
    return _one_scale(x, eps, f.value, incumbent)


def _one_scale(x: Instance, eps: Q, lower: Q, incumbent: Plan) -> Plan:
    require(lower > 0, "positive incumbent but zero relaxation")
    n = x.n
    tau = eps * lower / (2 * n)
    cap = ceil(4 * n / eps) + 2 * n
    return _search(x, incumbent, cap, (tau,), n)
