"""Exact price scan and FPTAS for GHW continuous two-stage selection.

Both return an executable early decision and an exact cost certificate.
Use game.complete to respond to observed prices. No floating arithmetic.
"""

from collections import deque
from collections.abc import Iterable
from dataclasses import dataclass
from fractions import Fraction as Q
from itertools import combinations
from math import ceil, lcm

from .game import Group, Instance, Number, Plan, rational, require, total


@dataclass(frozen=True)
class _Option:
    early: tuple[int, ...]
    paid: Q
    need: int
    segments: tuple[tuple[Q, int, bool, Q], ...]


def _options(g: Group):
    for count in range(g.quota + 1):
        for s in combinations(range(len(g.items)), count):
            # The low segment precedes the high segment even at zero width.
            parts = sorted(
                (c + high * d, i, high, d)
                for i, (_, c, d) in enumerate(g.items)
                if i not in s
                for high in (False, True)
            )
            yield _Option(s, total(g.items[i][0] for i in s), g.quota - count, tuple(parts))


def _length(d: Q, high: bool, theta: Q) -> Q:
    u = theta / d if theta < d else Q(1)
    return 1 - u if high else u


def _knots(option: _Option):
    ends = sorted({Q(0)} | {d for _, _, _, d in option.segments})
    yield from ends
    if not option.need:
        return
    for a, b in zip(ends, ends[1:], strict=False):
        left = right = Q(0)
        for _, _, high, d in option.segments:
            left += _length(d, high, a)
            right += _length(d, high, b)
            if left < option.need < right:
                yield a + (b - a) * (option.need - left) / (right - left)
            if left >= option.need:
                break


def _fill(g: Group, option: _Option, theta: Q) -> tuple[Q, tuple[int, ...], tuple[Q, ...]]:
    y = [Q(0)] * len(g.items)
    cost, left = option.paid, Q(option.need)
    for price, i, high, d in option.segments:
        if not left:
            break
        take = min(left, _length(d, high, theta))
        cost += price * take
        left -= take
        y[i] += take
    require(left == 0, "unfilled quota")
    return cost, option.early, tuple(y)


def exact(x: Instance) -> Plan:
    """Theorem P. Polynomial for each fixed maximum quota. Exponential in general."""
    options = [tuple(_options(g)) for g in x.groups]
    knots = {t for group in options for o in group for t in _knots(o)}
    best = None
    for t in sorted(knots):
        parts = [
            min(_fill(g, o, t) for o in opts) for g, opts in zip(x.groups, options, strict=True)
        ]
        cost = x.gamma * t + total(v for v, _, _ in parts)
        if best is None or cost < best.upper:
            best = Plan(tuple(s for _, s, _ in parts), t, tuple(y for _, _, y in parts), cost)
    if best is None:
        raise ArithmeticError("missing zero knot")
    return best


def static_bound(x: Instance) -> Plan:
    """Feasible initial bound U. Its certificate may cost strictly less."""
    early, mass = [], []
    cost, theta = Q(0), Q(0)
    for g in x.groups:
        weights = [min(a, c + min(1, x.gamma) * d) for a, c, d in g.items]
        chosen = sorted(range(len(weights)), key=weights.__getitem__)[: g.quota]
        s = tuple(sorted(i for i in chosen if weights[i] == g.items[i][0]))
        late = set(chosen) - set(s)
        cost += total(weights[i] for i in chosen)
        if x.gamma < 1:
            theta = max(theta, max((g.items[i][2] for i in late), default=Q(0)))
        early.append(s)
        mass.append(tuple(Q(int(i in late)) for i in range(len(g.items))))
    return Plan(tuple(early), theta, tuple(mass), cost)


def _convolve(prev: list[int], row: list[int]) -> tuple[list[int], list[int]]:
    """Max-plus convolution with a piecewise affine row, retaining argmax indices.

    On [lo,hi] with row[l]=s*l+t, maximize prev[j]-s*j for b-hi <= j <= b-lo.
    Prefer the smallest current spend on ties. There are O(1) runs per item.
    """
    limit = len(prev)
    best = [-1] * limit
    via = [0] * limit
    lo = 0
    while lo < len(row):
        slope = row[lo + 1] - row[lo] if lo + 1 < len(row) else 0
        hi = lo
        while hi + 1 < len(row) and row[hi + 1] - row[hi] == slope:
            hi += 1
        intercept = row[lo] - slope * lo
        window = deque()
        for b in range(lo, limit):
            j = b - lo
            score = prev[j] - slope * j
            while window and window[-1][0] <= score:
                window.pop()
            window.append((score, j))
            while window[0][1] < b - hi:
                window.popleft()
            value = window[0][0] + slope * b + intercept
            if value > best[b]:
                best[b] = value
                via[b] = b - window[0][1]
        lo = hi + 1
    return best, via


def _group_dp(g: Group, tau: Q, theta: Q, limit: int, *, recover: bool = False):
    """Minimum buckets to reach quota or None. A shared denominator preserves all mass."""
    data = []
    scale = 1
    for a, c, d in g.items:
        # The late mass is min(1, alpha*b, beta*b+offset). Omit vacuous lines.
        alpha = tau / c if c else None
        beta = tau / (c + d) if c + d else Q(0)
        offset = theta / (c + d) if c + d else Q(1)
        scale = lcm(scale, alpha.denominator if alpha else 1, beta.denominator, offset.denominator)
        data.append((ceil(a / tau), alpha, beta, offset))
    dp = [0] * (limit + 1)
    trace = []
    for early, alpha, beta, offset in data:
        slope = int(scale * alpha) if alpha else None
        rise, free = int(scale * beta), int(scale * offset)
        row = []
        for b in range(limit + 1):
            amount = (
                scale
                if b >= early
                else min(scale, rise * b + free, scale if slope is None else slope * b)
            )
            row.append(amount)
            # More buckets add nothing and the previous DP uses an at-most budget.
            if amount == scale:
                break
        dp, via = _convolve(dp, row)
        if recover:
            trace.append((via, row, early))
    target = g.quota * scale
    if dp[-1] < target:
        return None
    used = next(b for b, m in enumerate(dp) if m >= target)
    if not recover:
        return used
    b = used
    mass = [Q(0)] * len(g.items)
    picked = []
    for i in reversed(range(len(trace))):
        via, row, early = trace[i]
        take = via[b]
        b -= take
        if take >= early:
            picked.append(i)
        else:
            mass[i] = Q(row[take], scale)
    selected = tuple(sorted(picked)[: g.quota])
    left = Q(g.quota - len(selected))
    for i, v in enumerate(mass):
        mass[i] = min(left, v)
        left -= mass[i]
    require(left == 0, "bad backtracking", g, used)
    return used, selected, tuple(mass)


def fptas(x: Instance, epsilon: Number) -> Plan:
    """Theorem A. Arbitrary quotas, rational 0 < epsilon <= 1. Return a binary policy."""
    eps = rational(epsilon)
    require(0 < eps <= 1, "epsilon must lie in (0,1]")
    safe = static_bound(x)
    if not x.gamma or not safe.upper:
        return safe
    n = x.n
    cap = ceil(2 * (n + 1) / eps) + n + 1
    scales = (eps * safe.upper / ((1 << j) * (n + 1)) for j in range((n - 1).bit_length() + 1))
    return _search(x, safe, cap, scales, 1)


def _search(x: Instance, safe: Plan, cap: int, scales: Iterable[Q], stride: int) -> Plan:
    """Price scan shared by A and its single-scale variant. Keep a strict improvement only."""
    best = safe.upper
    winner = None
    for tau in scales:
        for k in range(0, cap + 1, stride):
            limit = min(cap, ceil(best / tau) - 1)
            if k > limit:
                break
            theta = k * tau / x.gamma
            used = k
            budgets = []
            for g in x.groups:
                b = _group_dp(g, tau, theta, limit - used)
                if b is None:
                    break
                budgets.append(b)
                used += b
            else:
                best = used * tau
                winner = tau, theta, budgets
    if winner is None:
        return safe
    tau, theta, budgets = winner
    early, mass = [], []
    for g, b in zip(x.groups, budgets, strict=True):
        sol = _group_dp(g, tau, theta, b, recover=True)
        require(sol is not None and sol[0] == b, "inconsistent trace")
        early.append(sol[1])
        mass.append(sol[2])
    return Plan(tuple(early), theta, tuple(mass), best)
