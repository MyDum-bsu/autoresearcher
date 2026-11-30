"""Exact closure synthesis for LTV impulse registers with terminal box support.

At date t the register holds (w_t, past residuals). Before seeing its state
the controller may spend one observation. Then it writes e_t = w_t + u_t
and the register shifts. Both w_t and u_t range over [-1,1]. The terminal
cost is max_j sum_t A[j,t]*|e_t|, equivalently finitely many linear rows.
Time-dependent nonnegative impulse weights include independent blocks and
shared bottlenecks (see README). No claim is made for arbitrary LTV matrices.

For an observed date use u=-w_t; otherwise use zero. For *any* alternative
causal policy an adversary can choose the skipped w_t endpoint with the same
sign as u_t: u_t is fixed before that disturbance is seen. Thus every skipped
coordinate can be forced to magnitude >=1 on ONE path, also for adaptive
scheduling. This gives the support projection used by both solvers.
"""

from dataclasses import dataclass
from fractions import Fraction as F
from functools import cache
from typing import Iterable

from engine.certificates import TwoSidedCertificate, make_certificate, verify_certificate
from verification.oracles.exact_lp import solve_exact_lp

from . import rational


@dataclass(frozen=True)
class ImpulseRegister:
    """LTV synthesis input in physical units (one locked error per date).

    Existing slots propagate by a[t]; the new slot equals B[t]*u+E[t]*w.
    A measurement reveals w[t] before u[t]. Past slots may also be read;
    none can be rewritten. Terminal rows weight magnitudes oldest first.
    """

    propagation: tuple[F, ...]
    control_gain: tuple[F, ...]
    noise_gain: tuple[F, ...]
    control_cap: tuple[F, ...]
    noise_radius: tuple[F, ...]
    terminal_rows: tuple[tuple[F, ...], ...]

    def __post_init__(self):
        rows = ScheduleProblem(self.terminal_rows)
        object.__setattr__(self, "terminal_rows", rows.rows)
        for field in ("propagation", "control_gain", "noise_gain", "control_cap", "noise_radius"):
            data = tuple(map(rational, getattr(self, field)))
            if len(data) != rows.horizon:
                raise ValueError("LTV coefficient horizon mismatch")
            object.__setattr__(self, field, data)
        for b, e, cap, rho in zip(self.control_gain, self.noise_gain,
                                   self.control_cap, self.noise_radius):
            if min(cap, rho) < 0 or abs(b)*cap < abs(e)*rho:
                raise ValueError("impulse register requires cancellable observed impulses")

    def project(self) -> "ScheduleProblem":
        suffix = F(1)
        scales = []
        for a, e, rho in reversed(tuple(zip(self.propagation, self.noise_gain, self.noise_radius))):
            scales.append(abs(suffix * e) * rho)
            suffix *= a
        return ScheduleProblem(tuple(tuple(c*s for c, s in zip(row, reversed(scales)))
                                     for row in self.terminal_rows))

    def replay(self, schedule, noise) -> F:
        dates, noise = tuple(schedule), tuple(map(rational, noise))
        self.project().value(dates)
        if len(noise) != len(self.noise_radius):
            raise ValueError("wrong disturbance horizon")
        slots = ()
        for t, w in enumerate(noise):
            if abs(w) > self.noise_radius[t]:
                raise ValueError("noise outside LTV box")
            b, ew = self.control_gain[t], self.noise_gain[t]*w
            u = -ew/b if t in dates and b else F(0)
            if abs(u) > self.control_cap[t]:
                raise ArithmeticError("inadmissible physical control")
            slots = (*(self.propagation[t]*x for x in slots), b*u + ew)
        return ScheduleProblem(self.terminal_rows).cost(slots)


@dataclass(frozen=True)
class ScheduleProblem:
    rows: tuple[tuple[F, ...], ...]

    def __post_init__(self):
        rows = tuple(tuple(map(rational, row)) for row in self.rows)
        if not rows or not rows[0] or any(len(row) != len(rows[0]) or min(row) < 0 for row in rows):
            raise ValueError("expected nonempty rectangular, nonnegative impulse rows")
        object.__setattr__(self, "rows", rows)

    @property
    def horizon(self) -> int:
        return len(self.rows[0])

    def cost(self, residuals: Iterable[F]) -> F:
        residuals = tuple(map(rational, residuals))
        if len(residuals) != self.horizon:
            raise ValueError("wrong terminal register length")
        return max(sum(a * abs(e) for a, e in zip(row, residuals)) for row in self.rows)

    def value(self, schedule: Iterable[int]) -> F:
        dates = tuple(schedule)
        if any(type(t) is not int or not 0 <= t < self.horizon for t in dates):
            raise ValueError("invalid closure date")
        if len(set(dates)) != len(dates):
            raise ValueError("duplicate closure date")
        return self.cost(int(t not in dates) for t in range(self.horizon))

    def replay(self, schedule: Iterable[int], noise: Iterable[F]) -> F:
        dates, noise = tuple(schedule), tuple(map(rational, noise))
        self.value(dates)
        if len(noise) != self.horizon or any(abs(w) > 1 for w in noise):
            raise ValueError("noise outside trajectory box")
        # Newest residual is shifted into register position zero at each date.
        register = ()
        for t, w in enumerate(noise):
            u = -w if t in dates else F(0)
            register = (u + w, *register)
        return self.cost(reversed(register))


def _budget(p: ScheduleProblem, r: int):
    if type(r) is not int or not 0 <= r <= p.horizon:
        raise ValueError("invalid observation budget")


def uniform(p: ScheduleProblem, r: int) -> tuple[int, ...]:
    _budget(p, r)
    return tuple((2*i + 1) * p.horizon // (2*r) for i in range(r))


def greedy(p: ScheduleProblem, r: int) -> tuple[int, ...]:
    _budget(p, r)
    chosen = ()
    for _ in range(r):
        i = min((p.value((*chosen, i)), i) for i in range(p.horizon) if i not in chosen)[1]
        chosen += (i,)
    return tuple(sorted(chosen))


def _support_bound(p, r, prefix, lam):
    """Dual certificate for this prefix, evaluated without the LP solver."""
    if len(lam) != len(p.rows) or min(lam) < 0 or sum(lam) != 1:
        raise ValueError("invalid dual row mixture")
    weights = tuple(sum(l * a for l, a in zip(lam, col)) for col in zip(*p.rows))
    left = r - sum(prefix)
    if left < 0:
        raise ValueError("over-budget prefix")
    # Maximizing the saving on [0,1]^suffix, sum(s)<=left fills largest
    # weights first. Subtracting it from a row mixture bounds ALL descendants.
    ordered = sorted(range(len(prefix), p.horizon), key=lambda i: (-weights[i], i))
    completion = tuple(i for i, taken in enumerate(prefix) if taken) + tuple(ordered[:left])
    return sum((w for i, w in enumerate(weights) if i not in completion), F(0)), completion


def _dual(p, r, prefix):
    """Optimize the simplex mixture via the dual of the fractional schedule LP."""
    m, t, left = len(p.rows), len(prefix), r - sum(prefix)
    h = p.horizon - t
    if m == 1:
        return (F(1),)
    # min -sum_j base_j lambda_j + left*p + sum_i q_i
    # subject to p+q_i >= sum_j lambda_j A_ji and lambda in the simplex.
    base = [sum(row) - sum(a for a, taken in zip(row, prefix) if taken) for row in p.rows]
    constraints = [
        [*(row[t+i] for row in p.rows), -1, *(-int(i == k) for k in range(h))]
        for i in range(h)
    ]
    lp = solve_exact_lp([*(-b for b in base), left, *([1]*h)], A_ub=constraints,
                        b_ub=[0]*h, A_eq=[[1]*m + [0]*(1+h)], b_eq=[1])
    if lp.status != "optimal" or lp.x is None:
        raise ArithmeticError("fractional schedule dual failed")
    lam = lp.x[:m]
    if _support_bound(p, r, prefix, lam)[0] != -lp.objective:
        raise ArithmeticError("dual support residual")
    return lam


@dataclass(frozen=True)
class SearchResult:
    schedule: tuple[int, ...]
    certificate: TwoSidedCertificate
    leaves: tuple[tuple[tuple[int, ...], tuple[F, ...]], ...]
    nodes: int
    schedule_evaluations: int


def _exact(lo, hi, lower_method, upper_method):
    cert = make_certificate(lo, hi, hi, 0, "policy_class_exactness", lower_method, upper_method)
    verdict = verify_certificate(cert)
    if not verdict.valid:
        raise ValueError(f"invalid exact certificate: {verdict.reasons}")
    return cert


def verify_search(p: ScheduleProblem, r: int, result: SearchResult) -> bool:
    """Replay the disjoint prefix cover and primal schedule, not just L <= U."""
    _budget(p, r)
    if not isinstance(result, SearchResult):
        return False
    cert = result.certificate
    if (not verify_certificate(cert).valid or not isinstance(result.schedule, tuple)
            or len(result.schedule) > r
            or any(type(i) is not int or not 0 <= i < p.horizon for i in result.schedule)
            or len(set(result.schedule)) != len(result.schedule)):
        return False
    if p.value(result.schedule) != cert.upper_bound or cert.policy_value != cert.upper_bound:
        return False
    leaves = {}
    for prefix, lam in result.leaves:
        if (not isinstance(prefix, tuple) or len(prefix) > p.horizon
                or any(type(i) is not int or i not in (0, 1) for i in prefix)
                or sum(prefix) > r or prefix in leaves or not isinstance(lam, tuple)
                or len(lam) != len(p.rows) or not all(isinstance(x, F) for x in lam)
                or min(lam) < 0 or sum(lam) != 1):
            return False
        leaves[prefix] = lam
    visited = set()

    def covered(prefix):
        if prefix in leaves:
            visited.add(prefix)
            return _support_bound(p, r, prefix, leaves[prefix])[0] >= cert.lower_bound
        if len(prefix) == p.horizon:
            return False
        return covered((*prefix, 0)) and (sum(prefix) == r or covered((*prefix, 1)))

    return covered(()) and len(visited) == len(leaves)


def optimize(p: ScheduleProblem, r: int) -> SearchResult:
    """Branch on measurement bits. Every pruned subtree keeps a dual witness."""
    _budget(p, r)
    nodes, leaves = 0, []
    upper, chosen = None, ()
    values = {}

    def visit(prefix):
        nonlocal nodes, upper, chosen
        nodes += 1
        lam = _dual(p, r, prefix)
        lower, schedule = _support_bound(p, r, prefix, lam)
        schedule = tuple(sorted(schedule))
        if schedule not in values:
            values[schedule] = p.value(schedule)
        if upper is None or values[schedule] < upper:
            upper, chosen = values[schedule], schedule
        if lower >= upper:
            leaves.append((prefix, lam))
            return
        if len(prefix) == p.horizon:
            raise ArithmeticError("non-tight leaf")
        first = int(len(prefix) in schedule)
        for take in (first, 1-first):
            if sum(prefix) + take <= r:
                visit((*prefix, take))

    visit(())
    lower = min(_support_bound(p, r, prefix, lam)[0] for prefix, lam in leaves)
    result = SearchResult(chosen, _exact(lower, upper, "dual_lp", "observe and cancel"),
                          tuple(leaves), nodes, len(values))
    if not verify_search(p, r, result):
        raise ArithmeticError("incomplete branch-and-bound certificate")
    return result


class AdaptivePolicy:
    """Bellman synthesis before the current reading, with pathwise budget.

    The state contains the vector of row-wise accumulated skipped radii.
    These are upper bounds, simultaneously attainable by the adverse signs.
    Equal decisions can use the sign of the *previous* observed disturbance.
    """

    def __init__(self, p: ScheduleProblem, r: int):
        _budget(p, r)
        self.problem, self.budget = p, r

        @cache
        def dp(t, remaining, unpaid):
            if t == p.horizon:
                return max(unpaid)
            skip = dp(t+1, remaining, self._skip(t, unpaid))
            return min(skip, dp(t+1, remaining-1, unpaid)) if remaining else skip

        self._dp = dp
        self.initial = (F(0),)*len(p.rows)
        value = dp(0, r, self.initial)
        # The upper replay propagates the policy over both sign regions at
        # every reveal; no skipped disturbance ever enters the decision rule.
        @cache
        def worst(t, remaining, unpaid, positive):
            if t == p.horizon:
                return max(unpaid)
            if self.observe(t, remaining, unpaid, positive):
                return max(worst(t+1, remaining-1, unpaid, sign) for sign in (False, True))
            return worst(t+1, remaining, self._skip(t, unpaid), positive)

        self.certificate = _exact(value, worst(0, r, self.initial, True),
                                  "bellman_exact", "pre-observation sign-tree replay")

    def _skip(self, t, unpaid):
        return tuple(x + row[t] for x, row in zip(unpaid, self.problem.rows))

    def observe(self, t, remaining, unpaid, previous_positive):
        if not remaining:
            return False
        skip = self._dp(t+1, remaining, self._skip(t, unpaid))
        take = self._dp(t+1, remaining-1, unpaid)
        return take < skip or (take == skip and previous_positive)

    def trajectory(self, noise) -> tuple[tuple[int, ...], F]:
        noise = tuple(map(rational, noise))
        if len(noise) != self.problem.horizon or any(abs(w) > 1 for w in noise):
            raise ValueError("noise outside trajectory box")
        remaining, unpaid, positive = self.budget, self.initial, True
        dates = []
        for t in range(self.problem.horizon):
            if self.observe(t, remaining, unpaid, positive):
                dates.append(t)
                remaining -= 1
                positive = noise[t] >= 0
            else:
                unpaid = self._skip(t, unpaid)
        return tuple(dates), self.problem.replay(dates, noise)
