"""Exact schedule C&CG for the finite beacon/pulse family in P6CoupledAdaptivityGap.

At one of r+1 windows all d-1 leaves carry a common sign. Buying the initial
head reading reveals the window, not the sign. The settlement head sums the
leaves, subtracts the action, then adds an independent sign. Its absolute
value is charged immediately. The next load erases this head. All numbers in
the optimization and its checker are exact; no solver or network required.
For one purchase the empty initial history forces a fixed date. The exact
certificate then records equality rather than a fictitious timing gain.
"""
from __future__ import annotations

from dataclasses import dataclass
from fractions import Fraction


def _parameters(d: int, r: int) -> bool:
    return type(d) is int and type(r) is int and d >= 2 and r >= 1


Dates = tuple[int, ...]
Policy = tuple[Dates, ...]


def _peak(d: int, dates: Dates, tag: int) -> int:
    """Separation oracle for one row: both active signs and innovations.

    A read uses sum(leaves), a skip uses zero. Inactive windows cost one.
    """
    return max(abs(target - (target if tag in dates else 0) + innovation)
               for target in (1-d, d-1) for innovation in (-1, 1))


@dataclass(frozen=True)
class Search:
    """Generated adversarial tag rows, in insertion order (one master per separation)."""
    cuts: Dates
    master_solves: int
    separated_rows: int


def _generate(d: int, r: int, beacon: bool) -> tuple[Policy, Search]:
    """Binary schedule master with an exact cardinality presolve.

    For generated tags, a level below d forces x[tag]=1: otherwise the two
    extreme rows at that tag force level d. With a beacon these columns live
    in separate recourse blocks; without it all cuts share one date budget.
    At level 1 these forced columns suffice. If they exceed capacity the
    restricted master itself already has lower bound d. Price only the
    column for the first worst violating tag, adding its two extreme rows.
    """
    tags = range(r+1)
    cuts: list[int] = []
    separated = 0
    while True:
        if beacon:
            active = set(cuts)
            rows = tuple((j,) if j in active else () for j in tags)
            level = 1
        else:
            dates = tuple(cuts[:r])
            rows = (dates,) * len(tags)
            level = d if len(cuts) > r else 1
        costs = [_peak(d, rows[j], j) for j in tags]
        separated += len(costs)
        worst = max(costs)
        if worst <= level:
            return rows, Search(tuple(cuts), len(cuts)+1, separated)
        cuts.append(costs.index(worst))


@dataclass(frozen=True)
class Certificate:
    d: int
    r: int
    # If buying the beacon, use policy[tag]; otherwise use the common dates.
    # At a purchased window apply sum(leaves),
    # otherwise zero. Static incumbent does not buy the beacon.
    buy_beacon: bool
    policy: Policy
    static_dates: Dates
    # Pairs (settlement innovation, multiplier) on opposite epigraph rows.
    dual: tuple[tuple[int, Fraction], ...]
    L: int
    U: int
    static_value: int
    relative_gap: Fraction
    gain: int
    adaptive_search: Search
    static_search: Search

    def dates(self, tag: int | None) -> Dates:
        """Choose purchases from the beacon alone, before any window reading."""
        if not self.buy_beacon:
            if tag is not None:
                raise ValueError('unpaid beacon')
            return self.policy[0]
        if type(tag) is not int or not 0 <= tag <= self.r:
            raise ValueError('expected a purchased beacon tag')
        return self.policy[tag]

    def action(self, tag: int | None, window: int, observation: tuple[int, ...] | None) -> int:
        """Executable causal upper rule. A skipped input cannot supply a reading."""
        if type(window) is not int or not 0 <= window <= self.r:
            raise ValueError('unknown window')
        if window not in self.dates(tag):
            if observation is not None:
                raise ValueError('unpaid observation')
            return 0
        if observation is None or len(observation) != self.d:
            raise ValueError('expected a full purchased state')
        return sum(observation[1:])

    def verify(self) -> bool:
        """Replay the primal in physical coordinates and check the dual, without solving."""
        if (not _parameters(self.d, self.r) or not isinstance(self.relative_gap, Fraction)
                or any(type(v) is not int for v in (self.L, self.U, self.static_value, self.gain))):
            return False
        d, r = self.d, self.r
        tags = range(r+1)

        def valid(dates: Dates, budget: int) -> bool:
            return (isinstance(dates, tuple) and len(dates) <= budget
                    and all(type(t) is int and t in tags for t in dates)
                    and len(set(dates)) == len(dates))

        if (type(self.buy_beacon) is not bool or not isinstance(self.policy, tuple)
                or len(self.policy) != len(tags) or not valid(self.static_dates, r)
                or not all(valid(dates, r-int(self.buy_beacon)) for dates in self.policy)
                or (not self.buy_beacon and len(set(self.policy)) != 1)):
            return False
        # The exact masters price the first missed tag. Until all r+1 cuts
        # are present that tag can still violate the restricted-master level.
        for trace in (self.static_search, self.adaptive_search):
            if (not isinstance(trace, Search) or trace.cuts != tuple(tags)
                    or trace.master_solves != len(tags)+1
                    or trace.separated_rows != trace.master_solves*len(tags)):
                return False
        # At any active tag, fix the sign and the common pre-innovation action.
        # Dual combination of the signed epigraph rows must eliminate both.
        if (not isinstance(self.dual, tuple) or not self.dual
                or not all(isinstance(row, tuple) and len(row) == 2 for row in self.dual)
                or any(type(e) is not int or e not in (-1, 1)
                       or not isinstance(w, Fraction) or w < 0 for e, w in self.dual)
                or sum(w for _, w in self.dual) != 1 or sum(e*w for e, w in self.dual) != 0):
            return False
        U = static_U = 0
        for j in tags:
            tag = j if self.buy_beacon else None
            dates = self.dates(tag)
            for t in tags:
                for b in (-1, 1):
                    x = (0,) + ((b if t == j else 0),) * (d-1)
                    target = sum(x[1:])  # A[0,1:d] = 1
                    u = self.action(tag, t, x if t in dates else None)
                    if abs(u) > d-1:
                        return False
                    fixed_u = target if t in self.static_dates else 0
                    for e in (-1, 1):
                        U = max(U, abs(target-u+e))
                        static_U = max(static_U, abs(target-fixed_u+e))
        # Static lower certificate: r+1 distinct generated tags, only r
        # available dates. At a missed tag use (+1,+1) and (-1,-1);
        # identical prior readings force the same action. Half the target
        # separation lower-bounds the maximum absolute error.
        static_L = sum(w*e*((d-1)*e+e) for e, w in self.dual)
        # At r=1 even an adaptive policy has a fixed purchase date: before
        # that purchase its observation history is empty (one_purchase_minimum).
        # Thus the missed-tag pair is a valid adaptive witness too. Otherwise
        # hold the active pulse fixed and vary only the future innovation.
        adaptive_L = static_L if r == 1 else sum(w*e*e for e, w in self.dual)
        return (static_L == self.static_value == static_U and adaptive_L == self.L <= self.U == U
                and self.relative_gap == (U-self.L)/max(Fraction(abs(self.L)), Fraction(1, 10**12))
                and self.gain == self.static_value-U == (d-1 if r >= 2 else 0))


def solve(d: int, r: int = 2) -> Certificate:
    """Construct and check the two-sided certificate; runtime work counts are deterministic."""
    if not _parameters(d, r):
        raise ValueError('expected integer dimension >= 2 and purchase budget >= 1')
    fixed, static = _generate(d, r, False)
    buy_beacon = r >= 2
    policy, adaptive = _generate(d, r, True) if buy_beacon else (fixed, static)
    U = max(_peak(d, dates, j) for j, dates in enumerate(policy))
    static_value = max(_peak(d, dates, j) for j, dates in enumerate(fixed))
    dual = ((-1, Fraction(1, 2)), (1, Fraction(1, 2)))
    # Price the opposite signed rows; the lower witness does not use the incumbent.
    radius = 1 if buy_beacon else d
    L = int(sum(e*(e*radius)*w for e, w in dual))
    cert = Certificate(d, r, buy_beacon, policy, fixed[0], dual, L, U, static_value,
                       Fraction(U-L, L), static_value-U, adaptive, static)
    if not cert.verify():
        raise ArithmeticError('schedule certificate failed independent replay')
    return cert


if __name__ == '__main__':
    from time import perf_counter_ns
    for dim in (20, 50, 100, 200):
        start = perf_counter_ns()
        c = solve(dim)
        print(f'd={dim} r={c.r} [{c.L},{c.U}] static={c.static_value} gain={c.gain} '
              f'master_solves={c.adaptive_search.master_solves+c.static_search.master_solves} '
              f'elapsed_ns={perf_counter_ns()-start}')
