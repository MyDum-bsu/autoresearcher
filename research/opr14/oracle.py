"""Independent adverse-scenario DP and completion LP for small instances.

Every point used by the DP stores an actual attack. Thus scanning all early
choices gives a checkable lower bound even without trusting the hull algorithm.
The upper bound is checked by game.check_plan. See the report for exactness.
"""

from dataclasses import dataclass
from fractions import Fraction as Q
from functools import lru_cache
from itertools import combinations, product

from .game import Early, Group, Instance, Vector, play, require, total


@dataclass(frozen=True)
class Attack:
    value: Q
    delta: Vector


@dataclass(frozen=True)
class Point:
    spent: Q
    score: Q
    row: tuple[Q, ...]


def _slope(a: Point, b: Point) -> Q:
    return (b.score - a.score) / (b.spent - a.spent)


@lru_cache(maxsize=8192)
def _curve(items: tuple[tuple[Q, Q], ...], need: int) -> tuple[Point, ...]:
    """Upper concave hull of attacks at nominal/upper level and prefix expenditure."""
    zero = (Q(0),) * len(items)
    if not need:
        return (Point(Q(0), Q(0), zero),)
    levels = {z for c, d in items for z in (c, c + d)}
    order = sorted((i for i, (_, d) in enumerate(items) if d), key=lambda i: -items[i][1])
    points = {}
    for level in sorted(levels):
        row = list(zero)
        spend = Q(0)
        score = need * level - total(max(0, level - c) for c, _ in items)
        # Raising the threshold shortfall of the highest D item first.
        for i in [None, *order]:
            if i is not None:
                c, d = items[i]
                z = min(Q(1), max(Q(0), (level - c) / d))
                if not z:
                    continue
                row[i] = z
                spend += z
                score += z * d
            if spend not in points or score > points[spend].score:
                points[spend] = Point(spend, score, tuple(row))
    hull = []
    for t in sorted(points):
        p = points[t]
        if hull and p.score <= hull[-1].score:
            continue
        while len(hull) > 1 and _slope(hull[-2], hull[-1]) <= _slope(hull[-1], p):
            hull.pop()
        hull.append(p)
    return tuple(hull)


def attack(x: Instance, early: Early) -> Attack:
    """Maximize the realized bottom-quota sums over one shared attack budget."""
    rows, edges = [], []
    score = Q(0)
    for j, (g, s) in enumerate(zip(x.groups, early, strict=True)):
        g.check(s)
        indices = tuple(i for i in range(len(g.items)) if i not in s)
        items = tuple(g.items[i][1:] for i in indices)
        hull = _curve(items, g.quota - len(s))
        rows.append([Q(0)] * len(g.items))
        score += total(g.items[i][0] for i in s) + hull[0].score
        for a, b in zip(hull, hull[1:], strict=False):
            edges.append((_slope(a, b), j, indices, a, b))
    left = x.gamma
    for slope, j, indices, a, b in sorted(edges, key=lambda edge: -edge[0]):
        if not left:
            break
        amount = min(left, b.spent - a.spent)
        t = amount / (b.spent - a.spent)
        left -= amount
        score += slope * amount
        for i, u, v in zip(indices, a.row, b.row, strict=True):
            rows[j][i] = u + t * (v - u)
    delta = tuple(tuple(row) for row in rows)
    _, value = play(x, early, delta)
    require(value == score, "hull mismatch", x, early, delta, value, score)
    return Attack(score, delta)


def choices(g: Group):
    for k in range(g.quota + 1):
        yield from combinations(range(len(g.items)), k)


def exhaustive(x: Instance) -> tuple[Q, Early]:
    return min((attack(x, s).value, s) for s in product(*(choices(g) for g in x.groups)))


def completion_lp(x: Instance, early: Early) -> float:
    """Independent diagnostic. Include a row for every JOINT binary completion."""
    from scipy.optimize import linprog

    first = Q(0)
    remaining, blocks = [], []
    for g, s in zip(x.groups, early, strict=True):
        g.check(s)
        first += total(g.items[i][0] for i in s)
        start = len(remaining)
        remaining.extend((c, d) for i, (_, c, d) in enumerate(g.items) if i not in s)
        blocks.append(combinations(range(start, len(remaining)), g.quota - len(s)))
    n = len(remaining)
    rows, rhs = [[1] * n + [0]], [float(x.gamma)]
    for joint in product(*blocks):
        chosen = {i for block in joint for i in block}
        rows.append([-float(d) if i in chosen else 0 for i, (_, d) in enumerate(remaining)] + [1])
        rhs.append(float(total(remaining[i][0] for i in chosen)))
    result = linprog(
        [0] * n + [-1], A_ub=rows, b_ub=rhs, bounds=[(0, 1)] * n + [(None, None)], method="highs-ds"
    )
    require(result.success, "completion LP failed", result.message)
    return float(first) - result.fun


def exact_completion_lp(x: Instance, early: Early) -> Q:
    """One rational inequality per possible joint binary response. Tiny instances only."""
    from verification.oracles.exact_lp import solve_exact_lp

    # Keep even the unused columns. This provides a direct transcription of the game.
    first = Q(0)
    prices, blocks = [], []
    for g, s in zip(x.groups, early, strict=True):
        g.check(s)
        first += total(g.items[i][0] for i in s)
        start = len(prices)
        prices.extend((c, d) for _, c, d in g.items)
        blocks.append(
            combinations([start + i for i in range(len(g.items)) if i not in s], g.quota - len(s))
        )
    rows = [[1] * x.n + [0]]
    rhs = [x.gamma]
    for j in range(x.n):
        rows.append([int(i == j) for i in range(x.n)] + [0])
        rhs.append(1)
    for choice in product(*blocks):
        chosen = {i for s in choice for i in s}
        rows.append([-d if i in chosen else 0 for i, (_, d) in enumerate(prices)] + [1])
        rhs.append(total(prices[i][0] for i in chosen))
    result = solve_exact_lp([0] * x.n + [-1], A_ub=rows, b_ub=rhs)
    require(result.status == "optimal", "rational LP failed", result)
    row = result.x[:-1]
    start = 0
    delta = []
    for g in x.groups:
        delta.append(row[start : start + len(g.items)])
        start += len(g.items)
    value = play(x, early, tuple(delta))[1]
    require(value == first - result.objective, "invalid rational scenario", result, value)
    return value


def ghw_milp(x: Instance, *, presolve: bool = True) -> tuple[float, float, float]:
    """SciPy/HiGHS cross-check of (2MRS-C). Never use a float as an exact answer."""
    import numpy as np
    from scipy.optimize import Bounds, LinearConstraint, milp

    n = x.n
    objective = np.zeros(3 * n + 1)
    objective[-1] = float(x.gamma)
    rows, lower, upper = [], [], []
    start = 0
    for g in x.groups:
        quota = np.zeros_like(objective)
        for i, (a, c, d) in enumerate(g.items, start):
            objective[i], objective[n + i], objective[2 * n + i] = float(a), float(c), 1
            quota[i] = quota[n + i] = 1
            pair = np.zeros_like(objective)
            pair[i] = pair[n + i] = 1
            charge = np.zeros_like(objective)
            charge[n + i] = float(d)
            charge[2 * n + i] = charge[-1] = -1
            rows.extend([pair, charge])
            lower.extend([0, -np.inf])
            upper.extend([1, 0])
        start += len(g.items)
        rows.append(quota)
        lower.append(g.quota)
        upper.append(g.quota)
    result = milp(
        objective,
        integrality=[1] * n + [0] * (2 * n + 1),
        bounds=Bounds(0, [1] * (2 * n) + [np.inf] * (n + 1)),
        constraints=LinearConstraint(rows, lower, upper),
        options={"mip_rel_gap": 0.0, "presolve": presolve},
    )
    require(result.success, "MILP failed", result.message)
    activity = np.array(rows) @ result.x
    violation = max(0.0, max(activity - upper), max(lower - activity))
    nonintegral = max(abs(result.x[:n] - np.rint(result.x[:n])))
    return float(result.fun), float(violation), float(nonintegral)
