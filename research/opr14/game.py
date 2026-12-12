"""Exact encoding of GHW (2MRS-C). Group-local item indices start at zero."""

from collections.abc import Iterable
from dataclasses import dataclass
from fractions import Fraction as Q

type Number = int | Q
type Item = tuple[Q, Q, Q]
type Early = tuple[tuple[int, ...], ...]
type Vector = tuple[tuple[Q, ...], ...]


def require(condition: bool, *evidence: object) -> None:
    """Checks that also run in optimized Python."""
    if not condition:
        raise ValueError(*evidence)


def rational(x: Number) -> Q:
    if type(x) not in (int, Q):
        raise TypeError("use integers or fractions.Fraction", x)
    require(x >= 0, "negative game parameter", x)
    return Q(x)


@dataclass(frozen=True)
class Group:
    items: tuple[Item, ...]
    quota: int

    def __post_init__(self):
        items = tuple((rational(a), rational(c), rational(d)) for a, c, d in self.items)
        require(type(self.quota) is int and 1 <= self.quota <= len(items), "quota", self.quota)
        object.__setattr__(self, "items", items)

    def check(self, early: tuple[int, ...]) -> None:
        require(
            len(early) <= self.quota
            and len(early) == len(set(early))
            and all(type(i) is int and 0 <= i < len(self.items) for i in early),
            "infeasible early subset",
            early,
        )


@dataclass(frozen=True)
class Instance:
    groups: tuple[Group, ...]
    gamma: Q

    def __post_init__(self):
        groups = tuple(self.groups)
        require(bool(groups) and all(isinstance(g, Group) for g in groups), "groups")
        object.__setattr__(self, "groups", groups)
        object.__setattr__(self, "gamma", rational(self.gamma))

    @property
    def n(self) -> int:
        return sum(len(g.items) for g in self.groups)


@dataclass(frozen=True)
class Plan:
    """Only early is executed ex ante. The other fields certify an upper bound."""

    early: Early
    theta: Q
    mass: Vector
    upper: Q


def total(v: Iterable[Number]) -> Q:
    return sum(v, Q(0))


def check_plan(x: Instance, plan: Plan) -> Q:
    """Check the GHW rows and return their unrounded charge, independently of the solver."""
    cost = rational(plan.theta) * x.gamma
    for g, early, mass in zip(x.groups, plan.early, plan.mass, strict=True):
        g.check(early)
        require(len(early) + total(mass) == g.quota, "mass", mass)
        for i, ((a, c, d), y) in enumerate(zip(g.items, mass, strict=True)):
            require(rational(y) <= 1 and (i not in early or y == 0), "conflict", i, y)
            cost += a if i in early else c * y + max(0, d * y - plan.theta)
    require(cost <= rational(plan.upper), "invalid upper bound", cost, plan)
    return cost


def complete(x: Instance, early: Early, prices: Vector) -> tuple[Early, Q]:
    """Execute the binary policy using just the observed second prices. Include early cost."""
    result = []
    cost = Q(0)
    for g, s, row in zip(x.groups, early, prices, strict=True):
        g.check(s)
        require(len(row) == len(g.items), "price dimension")
        order = sorted((rational(c), i) for i, c in enumerate(row) if i not in s)
        picked = order[: g.quota - len(s)]
        result.append(tuple(i for _, i in picked))
        cost += total(g.items[i][0] for i in s) + total(c for c, _ in picked)
    return tuple(result), cost


def play(x: Instance, early: Early, delta: Vector) -> tuple[Early, Q]:
    """Check nature's move, then hide deviations from the response function."""
    prices = []
    spent = Q(0)
    for g, row in zip(x.groups, delta, strict=True):
        require(all(rational(z) <= 1 for z in row), "deviation cap")
        spent += total(row)
        prices.append(tuple(c + d * z for (_, c, d), z in zip(g.items, row, strict=True)))
    require(spent <= x.gamma, "shared budget", spent)
    return complete(x, early, tuple(prices))
