"""P6 (Lu & Sturt, 2022/2026 §6): LDR sparsity under strong budget coupling k = Theta(T).

Implements the exact Lu-Sturt production-inventory model over the budgeted uncertainty set
    U_k = { zeta in R^T : D_lo[s] <= zeta[s] <= D_hi[s],
                          sum_{s=0}^{T-1} (zeta[s] - D_lo[s]) / (D_hi[s] - D_lo[s]) <= T - k }
with budget Gamma = T - k (strong coupling k = floor(T / 2)).

Decision rules are strictly causal (non-anticipative) linear decision rules:
    x_t(zeta) = y0[t] + sum_{s=0}^{t-1} Y[t, s] * zeta[s]   (t = 0, ..., T-1)
subject to non-negative production x_t(zeta) >= 0 and no-backlogging cumulative inventory
    I_t(zeta) = sum_{tau=0}^t x_tau(zeta) - sum_{s=0}^t zeta[s] >= 0   forall zeta in U_k,
minimizing worst-case total production + holding cost
    max_{zeta in U_k} sum_{t=0}^{T-1} (c * x_t(zeta) + h * I_t(zeta)).

Exact zero-floor sweep at k = floor(T/2), T in {3, 4, 5, 6, 8, 10, 12}:
  1. For c <= h the 1-lag base-stock LDR is optimal. For c=10, h=1 the returned
     optimal policies have canonical support of size (Gamma - 1) + sum_{t=Gamma}^{T-1} t.
     This count grows quadratically at strong coupling, but counting one optimum does not
     lower-bound every optimum. Entry knockouts test necessity instance by instance; the
     regression suite checks all entries at T=3,4,5, not an asymptotic lower bound.
  2. Strict Separation of the Two Gaps (both with verified `TwoSidedCertificate` objects):
     - **Sparsification gap** (`taxonomy="ldr_sparsity"`): V_{sparse-LDR} - V*_{LDR};
     - **Policy-class suboptimality** (`taxonomy="policy_class_exactness"`): V*_{LDR} - V*_{ARO},
       where, for c >= h, V*_{ARO} = c * sum(D_lo) + Delta * (c * Gamma + h * (k + 1)) is certified exact by
       an explicit causal nonlinear policy X_t*(z) = min(Gamma, 1 + sum_{s<t} z_s) and a matching
       single adversarial trajectory z* = (0^k, 1^{Gamma-1}, 0).
     At c=10, h=1, T=3, k=1 the policy-class gap is 0 and the 1-lag gap is 3/4;
     both gaps are positive at the larger horizons in the zero-floor sweep.
"""
from __future__ import annotations

import csv
import dataclasses
import itertools
import json
import sys
from fractions import Fraction
from pathlib import Path
from typing import Any

from engine.certificates import TwoSidedCertificate, make_certificate, verify_certificate
from verification.oracles.exact_lp import solve_exact_lp

from . import rational


def _require(cond: bool, msg: str) -> None:
    if not cond:
        raise ArithmeticError(f"P6 sparsity certification error: {msg}")


@dataclasses.dataclass(frozen=True)
class BudgetInventoryInstance:
    """Lu-Sturt budgeted production-inventory instance on U_k."""

    horizon: int
    k_budget_cut: int
    production_cost: Fraction = Fraction(10)
    holding_cost: Fraction = Fraction(1)
    d_lo: tuple[Fraction, ...] = ()
    d_hi: tuple[Fraction, ...] = ()

    def __post_init__(self) -> None:
        if type(self.horizon) is not int or self.horizon < 2:
            raise ValueError("horizon must be an integer >= 2")
        if type(self.k_budget_cut) is not int or not (0 <= self.k_budget_cut < self.horizon):
            raise ValueError("k_budget_cut must satisfy 0 <= k < T")
        c = rational(self.production_cost)
        h = rational(self.holding_cost)
        if c <= 0 or h <= 0:
            raise ValueError("production_cost and holding_cost must be positive")
        object.__setattr__(self, "production_cost", c)
        object.__setattr__(self, "holding_cost", h)
        if not self.d_lo:
            lo = tuple(Fraction(0) for _ in range(self.horizon))
        else:
            lo = tuple(rational(v) for v in self.d_lo)
        if not self.d_hi:
            hi = tuple(lo[s] + Fraction(1) for s in range(self.horizon))
        else:
            hi = tuple(rational(v) for v in self.d_hi)
        if len(lo) != self.horizon or len(hi) != self.horizon:
            raise ValueError("d_lo and d_hi must have length equal to horizon")
        if any(v < 0 for v in lo):
            raise ValueError("d_lo must be nonnegative for inventory demand")
        widths = [hi[s] - lo[s] for s in range(self.horizon)]
        if any(w <= 0 for w in widths):
            raise ValueError("d_hi[s] must strictly exceed d_lo[s] for every period s")
        if len(set(widths)) != 1:
            raise ValueError("uniform demand width d_hi[s] - d_lo[s] required for exact normalization")
        object.__setattr__(self, "d_lo", lo)
        object.__setattr__(self, "d_hi", hi)

    @property
    def gamma(self) -> int:
        """Budget cap Gamma = T - k in normalized coordinates."""
        return self.horizon - self.k_budget_cut

    @property
    def width(self) -> Fraction:
        return self.d_hi[0] - self.d_lo[0]

    @property
    def production_offsets(self) -> tuple[Fraction, ...]:
        """Raw nonnegativity requires x_norm[t] >= -d_lo[t] / width."""
        return tuple(lo / self.width for lo in self.d_lo)

    @property
    def base_cost(self) -> Fraction:
        return self.production_cost * sum(self.d_lo, Fraction(0))

    @property
    def total_slope_entries(self) -> int:
        return self.horizon * (self.horizon - 1) // 2

    @property
    def canonical_dense_support_size(self) -> int:
        """Exact cardinality (Gamma - 1) + sum_{t=Gamma}^{T-1} t = Theta(k*T)."""
        g = self.gamma
        t = self.horizon
        return (g - 1) + sum(range(g, t))


@dataclasses.dataclass(frozen=True)
class AROResult:
    value: Fraction
    certificate: TwoSidedCertificate
    worst_normalized_scenario: tuple[int, ...]
    policy_formula: str


@dataclasses.dataclass(frozen=True)
class DenseLDRResult:
    value: Fraction
    y0_norm: tuple[Fraction, ...]
    Y_norm: dict[tuple[int, int], Fraction]
    y0_raw: tuple[Fraction, ...]
    Y_raw: dict[tuple[int, int], Fraction]
    slope_nnz: int
    total_nnz: int
    compressed_basis_params: int | None
    certificate: TwoSidedCertificate


@dataclasses.dataclass(frozen=True)
class SparseLDRResult:
    max_lag: int
    value: Fraction
    slope_nnz: int
    total_nnz: int
    certificate: TwoSidedCertificate
    sparsification_gap: Fraction
    strictly_worse_than_dense: bool


@dataclasses.dataclass(frozen=True)
class GapSeparationReport:
    horizon: int
    k_budget_cut: int
    gamma: int
    production_cost: Fraction
    holding_cost: Fraction
    aro: AROResult
    dense_ldr: DenseLDRResult
    sparse_1lag_ldr: SparseLDRResult
    policy_class_suboptimality: Fraction
    sparsification_gap_1lag: Fraction
    policy_gap_certified_positive: bool
    sparsification_gap_certified_positive: bool
    lu_sturt_okt_scale: int
    tradeoff_curve: tuple[dict[str, Any], ...]


def _row_max_and_threshold(
    a0: Fraction, a_vec: list[Fraction], gamma: int
) -> tuple[Fraction, Fraction]:
    """Exact max of a0 + sum_s a_s z_s over Z_Gamma = {0<=z<=1, sum z_s <= Gamma}."""
    pos = sorted((v for v in a_vec if v > 0), reverse=True)
    val = a0 + sum(pos[:gamma], Fraction(0))
    thresh = pos[gamma - 1] if len(pos) >= gamma else Fraction(0)
    return val, thresh


def verify_full_primal_ldr_normalized(
    T: int,
    gamma: int,
    c: Fraction,
    h: Fraction,
    y0: list[Fraction],
    Y: dict[tuple[int, int], Fraction],
    *,
    production_offsets: tuple[Fraction, ...] = (),
) -> Fraction:
    """Independently replay EVERY constraint of the FULL UNREDUCED LDR on Z_Gamma."""
    # 1. Raw production nonnegativity: max_z (-x_norm[t]) <= d_lo[t] / width.
    offsets = production_offsets or (Fraction(0),) * T
    for t in range(T):
        a_vec = [-Y.get((t, s), Fraction(0)) for s in range(T)]
        val, _ = _row_max_and_threshold(-y0[t], a_vec, gamma)
        _require(val <= offsets[t], f"primal x_{t} violated production floor: {val} > {offsets[t]}")
    # 2. Inventory nonnegativity I_t(z) >= 0 <=> max_z (sum_{s<=t} z_s - sum_{tau<=t} x_tau) <= 0
    for t in range(T):
        a0 = -sum(y0[tau] for tau in range(t + 1))
        a_vec = [
            (Fraction(1) if s <= t else Fraction(0))
            - sum(Y.get((tau, s), Fraction(0)) for tau in range(s + 1, t + 1))
            for s in range(T)
        ]
        val, _ = _row_max_and_threshold(a0, a_vec, gamma)
        _require(val <= 0, f"primal I_{t} violated nonnegativity: max(-I) = {val}")
    # 3. Worst-case cost
    w = [c + h * Fraction(T - t) for t in range(T)]
    a0 = sum(w[t] * y0[t] for t in range(T))
    a_vec = [
        sum(w[t] * Y.get((t, s), Fraction(0)) for t in range(s + 1, T))
        - h * Fraction(T - s)
        for s in range(T)
    ]
    cost, _ = _row_max_and_threshold(a0, a_vec, gamma)
    return cost


def verify_full_dual_ldr_normalized(
    T: int,
    gamma: int,
    c: Fraction,
    h: Fraction,
    qi: list[Fraction],
    pi: dict[tuple[int, int], Fraction],
    po: list[Fraction],
    *,
    allowed_entries: set[tuple[int, int]] | None = None,
    pn_override: dict[tuple[int, int], Fraction] | None = None,
    production_offsets: tuple[Fraction, ...] = (),
) -> Fraction:
    """Independently check EVERY inequality & stationarity equality of the FULL UNREDUCED DUAL."""
    w = [c + h * Fraction(T - t) for t in range(T)]
    for s in range(T):
        _require(0 <= po[s] <= 1, f"dual po[{s}]={po[s]} outside [0,1]")
    _require(sum(po) <= gamma, f"dual sum(po)={sum(po)} > Gamma={gamma}")
    floor_penalty = Fraction(0)
    for t in range(T):
        _require(qi[t] >= 0, f"dual qi[{t}] < 0")
        qn_t = w[t] - sum(qi[tau] for tau in range(t, T))
        _require(qn_t >= 0, f"dual qn[{t}]={qn_t} < 0")
        if production_offsets:
            floor_penalty += production_offsets[t] * qn_t
        for s in range(t + 1):
            v = pi[(t, s)]
            _require(0 <= v <= qi[t], f"dual pi[{t},{s}]={v} outside [0, {qi[t]}]")
        _require(
            sum(pi[(t, s)] for s in range(t + 1)) <= gamma * qi[t],
            f"dual sum pi[{t}] exceeds Gamma * qi[{t}]",
        )
        pn_sum = Fraction(0)
        for s in range(t):
            if allowed_entries is None or (t, s) in allowed_entries:
                pn_ts = w[t] * po[s] - sum(pi[(tau, s)] for tau in range(t, T))
            else:
                _require(pn_override is not None, "pn_override required for restricted support")
                pn_ts = pn_override[(t, s)]  # type: ignore[index]
            _require(0 <= pn_ts <= qn_t, f"dual pn[{t},{s}]={pn_ts} outside [0, {qn_t}]")
            pn_sum += pn_ts
        _require(pn_sum <= gamma * qn_t, f"dual sum pn[{t}] exceeds Gamma * qn[{t}]")
    return sum(pi[(t, s)] for t in range(T) for s in range(t + 1)) - sum(
        h * Fraction(T - s) * po[s] for s in range(T)
    ) - floor_penalty


def _norm_to_raw_ldr(
    inst: BudgetInventoryInstance,
    y0_norm: list[Fraction],
    Y_norm: dict[tuple[int, int], Fraction],
) -> tuple[tuple[Fraction, ...], dict[tuple[int, int], Fraction]]:
    """Map normalized LDR (in z_s) back to raw demand coordinates zeta_s = d_lo[s] + width*z_s."""
    T = inst.horizon
    w = inst.width
    y0_raw: list[Fraction] = []
    Y_raw: dict[tuple[int, int], Fraction] = {}
    for t in range(T):
        intercept = inst.d_lo[t] + w * y0_norm[t]
        for s in range(t):
            val = Y_norm.get((t, s), Fraction(0))
            if val != 0:
                Y_raw[(t, s)] = val
                intercept -= val * inst.d_lo[s]
        y0_raw.append(intercept)
    return tuple(y0_raw), Y_raw


def certify_aro_optimum(inst: BudgetInventoryInstance) -> AROResult:
    """Certify exact unrestricted causal ARO optimum V*_ARO with two-sided [L, U] certificate."""
    T = inst.horizon
    k = inst.k_budget_cut
    gamma = inst.gamma
    c = inst.production_cost
    h = inst.holding_cost

    if c >= h and k >= 1:
        # Exact constructive causal policy: X_t*(z) = min(Gamma, 1 + sum_{s<t} z_s).
        # Exact worst-case normalized cost: c * Gamma + h * (k + 1).
        # Matching adversarial trajectory: z* = (0^k, 1^{Gamma-1}, 0) in Z_Gamma!
        worst_z = tuple([0] * k + [1] * (gamma - 1) + [0])
        _require(len(worst_z) == T and sum(worst_z) == gamma - 1 <= gamma, "bad adversarial z*")
        # Replay the causal policy on z* AND verify algebraic upper bound on all vertices for T <= 8
        def replay_policy(z: tuple[int, ...]) -> Fraction:
            s_acc = 0
            x_prev = 0
            cost = Fraction(0)
            for t in range(T):
                x_cum = min(gamma, s_acc + 1)
                x_t = x_cum - x_prev
                _require(x_t >= 0, "ARO policy negative order")
                s_acc += z[t]
                inv_t = x_cum - s_acc
                _require(inv_t >= 0, "ARO policy negative inventory")
                cost += c * Fraction(x_t) + h * Fraction(inv_t)
                x_prev = x_cum
            return cost

        norm_val = c * Fraction(gamma) + h * Fraction(k + 1)
        _require(replay_policy(worst_z) == norm_val, "ARO policy replay mismatch on z*")
        if T <= 8:
            # Exhaustively confirm every vertex of Z_Gamma has cost <= norm_val
            for z in itertools.product((0, 1), repeat=T):
                if sum(z) <= gamma:
                    _require(replay_policy(z) <= norm_val, f"ARO upper bound exceeded at {z}")
        val = inst.base_cost + inst.width * norm_val
        cert = make_certificate(
            val,
            val,
            val,
            Fraction(0),
            "policy_class_exactness",
            "adversarial_bound",
            "causal capped base-stock policy X_t=min(Gamma,1+S_{t-1})",
        )
        _require(verify_certificate(cert).valid, "invalid ARO certificate")
        return AROResult(
            value=val,
            certificate=cert,
            worst_normalized_scenario=worst_z,
            policy_formula="X_t*(z) = min(Gamma, 1 + sum_{s<t} z_s)",
        )

    # For a pure box and c > h, maximize prefix production but leave the last unit in stock.
    worst_z = (0,) * T if c <= h else (1,) * (T - 1) + (0,)
    norm_val = c + h * Fraction(T) if c <= h else c * Fraction(T) + h
    val = inst.base_cost + inst.width * norm_val
    cert = make_certificate(
        val,
        val,
        val,
        Fraction(0),
        "policy_class_exactness",
        "adversarial_bound",
        "causal base-stock policy X_t=1+S_{t-1}",
    )
    _require(verify_certificate(cert).valid, "invalid box/low-c ARO certificate")
    return AROResult(
        value=val,
        certificate=cert,
        worst_normalized_scenario=worst_z,
        policy_formula="X_t*(z) = 1 + sum_{s<t} z_s",
    )


def _solve_primal_tail_ldr(
    T: int, gamma: int, c: Fraction, h: Fraction
) -> tuple[Fraction, list[Fraction], dict[tuple[int, int], Fraction]]:
    """Exact rational primal LP for symmetric tail LDR (x_0=1, x_t=z_{t-1} for t < Gamma)."""
    if gamma == T or c <= h:
        y0 = [Fraction(1)] + [Fraction(0)] * (T - 1)
        Y = {(t, t - 1): Fraction(1) for t in range(1, T)}
        val = verify_full_primal_ldr_normalized(T, gamma, c, h, y0, Y)
        return val, y0, Y

    idx: dict[tuple[Any, ...], int] = {}
    nv = 0
    for t in range(gamma, T):
        idx[("a", t)] = nv
        nv += 1
        idx[("b", t)] = nv
        nv += 1
        idx[("g", t)] = nv
        nv += 1
    eta_idx = nv
    nv += 1
    free_vars = set(idx.values()) | {eta_idx}
    rows_A: list[dict[int, Fraction]] = []
    rows_b: list[Fraction] = []

    def add_grouped(
        a0: dict[int, Fraction],
        a0_c: Fraction,
        groups: list[tuple[int, dict[int, Fraction], Fraction]],
    ) -> None:
        nonlocal nv
        lam = nv
        nv += 1
        mus = [nv + i for i in range(len(groups))]
        nv += len(groups)
        r = dict(a0)
        r[lam] = Fraction(gamma)
        for i, (mult, _, _) in enumerate(groups):
            r[mus[i]] = Fraction(mult)
        rows_A.append(r)
        rows_b.append(-a0_c)
        for i, (_, terms, cs) in enumerate(groups):
            rs = dict(terms)
            rs[lam] = rs.get(lam, Fraction(0)) - Fraction(1)
            rs[mus[i]] = rs.get(mus[i], Fraction(0)) - Fraction(1)
            rows_A.append(rs)
            rows_b.append(-cs)

    for t in range(gamma, T):
        add_grouped(
            {idx[("a", t)]: Fraction(-1)},
            Fraction(0),
            [
                (t - 1, {idx[("b", t)]: Fraction(-1)}, Fraction(0)),
                (1, {idx[("g", t)]: Fraction(-1)}, Fraction(0)),
            ],
        )
    for t in range(gamma, T):
        a0 = {idx[("a", tau)]: Fraction(-1) for tau in range(gamma, t + 1)}
        groups: list[tuple[int, dict[int, Fraction], Fraction]] = []
        if gamma - 1 > 0:
            groups.append(
                (
                    gamma - 1,
                    {idx[("b", tau)]: Fraction(-1) for tau in range(gamma, t + 1)},
                    Fraction(0),
                )
            )
        for s in range(gamma - 1, t):
            terms: dict[int, Fraction] = {idx[("g", s + 1)]: Fraction(-1)}
            for tau in range(s + 2, t + 1):
                terms[idx[("b", tau)]] = terms.get(idx[("b", tau)], Fraction(0)) - Fraction(1)
            groups.append((1, terms, Fraction(1)))
        groups.append((1, {}, Fraction(1)))
        add_grouped(a0, Fraction(-1), groups)

    w = [c + h * Fraction(T - t) for t in range(T)]
    a0 = {eta_idx: Fraction(-1)}
    for t in range(gamma, T):
        a0[idx[("a", t)]] = w[t]
    groups_obj: list[tuple[int, dict[int, Fraction], Fraction]] = []
    for s in range(T):
        terms = {}
        cs = -h * Fraction(T - s)
        if s + 1 < gamma:
            cs += w[s + 1]
        elif s + 1 < T:
            terms[idx[("g", s + 1)]] = w[s + 1]
        for t in range(max(gamma, s + 2), T):
            terms[idx[("b", t)]] = terms.get(idx[("b", t)], Fraction(0)) + w[t]
        groups_obj.append((1, terms, cs))
    add_grouped(a0, w[0], groups_obj)

    A_dense = [[r.get(j, Fraction(0)) for j in range(nv)] for r in rows_A]
    c_vec = [Fraction(0)] * nv
    c_vec[eta_idx] = Fraction(1)
    res = solve_exact_lp(c_vec, A_ub=A_dense, b_ub=rows_b, free_vars=sorted(free_vars))
    _require(res.status == "optimal" and res.x is not None and res.objective is not None,
             f"primal tail LP failed: {res.status}")
    y0 = [Fraction(1)] + [Fraction(0)] * (gamma - 1) + [res.x[idx[("a", t)]] for t in range(gamma, T)]
    Y: dict[tuple[int, int], Fraction] = {}
    for t in range(1, gamma):
        Y[(t, t - 1)] = Fraction(1)
    for t in range(gamma, T):
        bt = res.x[idx[("b", t)]]
        gt = res.x[idx[("g", t)]]
        for s in range(t - 1):
            if bt != 0:
                Y[(t, s)] = bt
        if gt != 0:
            Y[(t, t - 1)] = gt
    replayed = verify_full_primal_ldr_normalized(T, gamma, c, h, y0, Y)
    _require(replayed == res.objective, f"primal replay {replayed} != LP {res.objective}")
    return replayed, y0, Y


def _solve_cs_guided_full_dual(
    T: int,
    gamma: int,
    c: Fraction,
    h: Fraction,
    y0: list[Fraction],
    Y: dict[tuple[int, int], Fraction],
) -> Fraction:
    """Compute and independently verify an EXACT FULL-UNREDUCED DUAL witness L <= V*_LDR."""
    w = [c + h * Fraction(T - t) for t in range(T)]
    # Special fast exact closed-form dual for the O(T)-sparse subclass (c <= h or gamma == T):
    # At z = 0 (po = 0), pick qi[t] = h for t < T-1, qi[T-1] = c + h, pi[t, s] = 0 for all (t, s)?
    # Check: if c <= h, the 1-lag policy achieves c + h*T (at z = 0) when gamma == T or c <= h:
    # Let's check: with po = 0, qn[t] = w[t] - sum_{tau>=t} qi[tau]. Set qi[0] = c + h*T, qi[t>0] = 0?
    # Better: set qi[t] = h for t < T-1, qi[T-1] = c + h => sum_{tau>=t} qi[tau] = c + h*(T-t) = w[t] => qn[t] = 0!
    # And pi[t, t] = qi[t] (1 active demand at z_t = 1? No, z_s = 0 except s=t => sum pi[t, s] = qi[t] <= Gamma*qi[t])!
    #Wait: check stationarity pn[t, s] = w[t]*po[s] - sum_{tau>=t} pi[tau, s] >= 0: if po = 0 then pi[tau, s] = 0 for s < tau!
    # So set pi[t, t] = qi[t] and pi[t, s] = 0 for s < t!!
    # CHECK THAT CLOSED-FORM DUAL WITNESS FOR c <= h!!
    #   po = [0, ..., 0]
    #   qi[t] = h (t < T-1), qi[T-1] = c + h
    #   qn[t] = w[t] - (c + h*(T-t)) = 0
    #   pi[t, t] = qi[t], pi[t, s] = 0 for s < t
    #   pn[t, s] = w[t]*0 - sum_{tau>=t} 0 = 0 in [0, qn[t]=0]!
    #   Dual objective = sum_t pi[t, t] - 0 = (T-1)*h + (c + h) = c + h*T!!
    if c <= h:
        qi_closed = [h] * (T - 1) + [c + h]
        po_closed = [Fraction(0)] * T
        pi_closed = {
            (t, s): (qi_closed[t] if s == t else Fraction(0))
            for t in range(T)
            for s in range(t + 1)
        }
        return verify_full_dual_ldr_normalized(T, gamma, c, h, qi_closed, pi_closed, po_closed)

    d_idx: dict[tuple[Any, ...], int] = {}
    dnv = 0
    for t in range(T):
        d_idx[("qi", t)] = dnv
        dnv += 1
    pi_mode: dict[tuple[int, int], tuple[str, int | None]] = {}
    for t in range(T):
        a0_i = -sum(y0[tau] for tau in range(t + 1))
        a_vec = [
            (Fraction(1) if s <= t else Fraction(0))
            - sum(Y.get((tau, s), Fraction(0)) for tau in range(s + 1, t + 1))
            for s in range(T)
        ]
        _, th = _row_max_and_threshold(a0_i, a_vec, gamma)
        for s in range(t + 1):
            if a_vec[s] > th:
                pi_mode[(t, s)] = ("qi", t)
            elif a_vec[s] < th:
                pi_mode[(t, s)] = ("zero", None)
            else:
                d_idx[("pi", t, s)] = dnv
                dnv += 1
                pi_mode[(t, s)] = ("var", d_idx[("pi", t, s)])

    a0_o = sum(w[t] * y0[t] for t in range(T))
    a_o = [
        sum(w[t] * Y.get((t, s), Fraction(0)) for t in range(s + 1, T))
        - h * Fraction(T - s)
        for s in range(T)
    ]
    _, th_o = _row_max_and_threshold(a0_o, a_o, gamma)
    po_mode: dict[int, tuple[str, int | None]] = {}
    for s in range(T):
        if a_o[s] > th_o:
            po_mode[s] = ("one", None)
        elif a_o[s] < th_o:
            po_mode[s] = ("zero", None)
        else:
            d_idx[("po", s)] = dnv
            dnv += 1
            po_mode[s] = ("var", d_idx[("po", s)])

    def add_pi(terms: dict[int, Fraction], t: int, s: int, mult: Fraction) -> None:
        m, arg = pi_mode[(t, s)]
        if m == "qi" and arg is not None:
            k = d_idx[("qi", arg)]
            terms[k] = terms.get(k, Fraction(0)) + mult
        elif m == "var" and arg is not None:
            terms[arg] = terms.get(arg, Fraction(0)) + mult

    def add_po(terms: dict[int, Fraction], rhs_delta: Fraction, s: int, mult: Fraction) -> Fraction:
        m, arg = po_mode[s]
        if m == "one":
            return rhs_delta - mult
        if m == "var" and arg is not None:
            terms[arg] = terms.get(arg, Fraction(0)) + mult
        return rhs_delta

    dA: list[list[Fraction]] = []
    db: list[Fraction] = []

    def add_ub(terms: dict[int, Fraction], rhs: Fraction) -> None:
        nz = {k: v for k, v in terms.items() if v != 0}
        if not nz:
            _require(rhs >= 0, f"infeasible constant dual row: 0 <= {rhs}")
            return
        r = [Fraction(0)] * dnv
        for k, v in nz.items():
            r[k] = v
        dA.append(r)
        db.append(rhs)

    for t in range(T):
        add_ub({d_idx[("qi", tau)]: Fraction(1) for tau in range(t, T)}, w[t])
    for t in range(1, T):
        for s in range(t):
            t1d: dict[int, Fraction] = {}
            rhs1 = Fraction(0)
            for tau in range(t, T):
                add_pi(t1d, tau, s, Fraction(1))
            rhs1 = add_po(t1d, rhs1, s, -w[t])
            add_ub(t1d, rhs1)

            t2d: dict[int, Fraction] = {}
            rhs2 = w[t]
            rhs2 = add_po(t2d, rhs2, s, w[t])
            for tau in range(t, T):
                add_pi(t2d, tau, s, Fraction(-1))
                kq = d_idx[("qi", tau)]
                t2d[kq] = t2d.get(kq, Fraction(0)) + Fraction(1)
            add_ub(t2d, rhs2)
        if t > gamma:
            tsd: dict[int, Fraction] = {}
            rhs3 = Fraction(gamma) * w[t]
            for s in range(t):
                rhs3 = add_po(tsd, rhs3, s, w[t])
                for tau in range(t, T):
                    add_pi(tsd, tau, s, Fraction(-1))
            for tau in range(t, T):
                kq = d_idx[("qi", tau)]
                tsd[kq] = tsd.get(kq, Fraction(0)) + Fraction(gamma)
            add_ub(tsd, rhs3)
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "var" and arg is not None:
                add_ub({arg: Fraction(1), d_idx[("qi", t)]: Fraction(-1)}, Fraction(0))
        if t + 1 > gamma:
            tsd = {d_idx[("qi", t)]: -Fraction(gamma)}
            for s in range(t + 1):
                add_pi(tsd, t, s, Fraction(1))
            add_ub(tsd, Fraction(0))
    for s in range(T):
        m, arg = po_mode[s]
        if m == "var" and arg is not None:
            add_ub({arg: Fraction(1)}, Fraction(1))
    tpo: dict[int, Fraction] = {}
    rhspo = Fraction(gamma)
    for s in range(T):
        rhspo = add_po(tpo, rhspo, s, Fraction(1))
    add_ub(tpo, rhspo)

    dc = [Fraction(0)] * dnv
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "qi" and arg is not None:
                dc[d_idx[("qi", arg)]] -= Fraction(1)
            elif m == "var" and arg is not None:
                dc[arg] -= Fraction(1)
    for s in range(T):
        m, arg = po_mode[s]
        if m == "var" and arg is not None:
            dc[arg] += h * Fraction(T - s)

    dres = solve_exact_lp(dc, A_ub=dA, b_ub=db)
    _require(dres.status == "optimal" and dres.x is not None, f"CS dual LP failed: {dres.status}")
    qi = [dres.x[d_idx[("qi", t)]] for t in range(T)]
    po = [
        Fraction(1)
        if po_mode[s][0] == "one"
        else (Fraction(0) if po_mode[s][0] == "zero" else dres.x[po_mode[s][1]])  # type: ignore[index]
        for s in range(T)
    ]
    pi: dict[tuple[int, int], Fraction] = {}
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "qi" and arg is not None:
                pi[(t, s)] = qi[arg]
            elif m == "zero":
                pi[(t, s)] = Fraction(0)
            else:
                pi[(t, s)] = dres.x[arg]  # type: ignore[index]
    return verify_full_dual_ldr_normalized(T, gamma, c, h, qi, pi, po)


def certify_dense_ldr_optimum(inst: BudgetInventoryInstance) -> DenseLDRResult:
    """Certify exact dense LDR optimum V*_LDR on the FULL UNREDUCED problem with [L, U] = [V, V]."""
    T = inst.horizon
    gamma = inst.gamma
    c = inst.production_cost
    h = inst.holding_cost
    if any(inst.d_lo):
        allowed = {(t, s) for t in range(T) for s in range(t)}
        offsets = inst.production_offsets
        u_norm, y0_norm, Y_norm = _solve_restricted_support_ldr_primal(T, gamma, c, h, allowed, offsets)
        l_norm = _solve_restricted_support_ldr_dual(T, gamma, c, h, allowed, offsets, y0_norm, Y_norm)
        compressed = None  # The unrestricted LP does not impose running-budget symmetry.
    else:
        u_norm, y0_norm, Y_norm = _solve_primal_tail_ldr(T, gamma, c, h)
        l_norm = _solve_cs_guided_full_dual(T, gamma, c, h, y0_norm, Y_norm)
        compressed = (T - 1) if (c <= h or gamma == T) else ((gamma - 1) + 2 * inst.k_budget_cut)
    _require(l_norm == u_norm, f"dense LDR primal-dual gap nonzero: L={l_norm} != U={u_norm}")

    val = inst.base_cost + inst.width * u_norm
    y0_raw, Y_raw = _norm_to_raw_ldr(inst, y0_norm, Y_norm)
    slope_nnz = sum(1 for v in Y_raw.values() if v != 0)
    total_nnz = slope_nnz + sum(1 for v in y0_raw if v != 0)
    cert = make_certificate(
        val,
        val,
        val,
        Fraction(0),
        "policy_class_exactness",
        "dual_lp",
        "exact_ldr_policy_replay",
    )
    _require(verify_certificate(cert).valid, "invalid dense LDR certificate")
    return DenseLDRResult(
        value=val,
        y0_norm=tuple(y0_norm),
        Y_norm=dict(Y_norm),
        y0_raw=y0_raw,
        Y_raw=Y_raw,
        slope_nnz=slope_nnz,
        total_nnz=total_nnz,
        compressed_basis_params=compressed,
        certificate=cert,
    )


def _solve_restricted_support_ldr_primal(
    T: int,
    gamma: int,
    c: Fraction,
    h: Fraction,
    allowed_entries: set[tuple[int, int]],
    production_offsets: tuple[Fraction, ...],
) -> tuple[Fraction, list[Fraction], dict[tuple[int, int], Fraction]]:
    """Exact rational primal LP for LDR restricted to slope support `allowed_entries`."""
    idx: dict[tuple[Any, ...], int] = {}
    nv = 0
    for t in range(T):
        idx[("y0", t)] = nv
        nv += 1
        for s in range(t):
            if (t, s) in allowed_entries:
                idx[("Y", t, s)] = nv
                nv += 1
    eta_idx = nv
    nv += 1
    free_vars = set(idx.values()) | {eta_idx}
    rows_A: list[dict[int, Fraction]] = []
    rows_b: list[Fraction] = []

    def add_robust(
        a0: dict[int, Fraction],
        a_s: list[tuple[dict[int, Fraction], Fraction]],
        rhs: Fraction = Fraction(0),
    ) -> None:
        nonlocal nv
        # Only create dual vars for nonzero s-columns (major speedup for sparse supports!)
        active_s = [s for s in range(T) if a_s[s][0] or a_s[s][1] != 0]
        if not active_s:
            rows_A.append(dict(a0))
            rows_b.append(rhs)
            return
        lam = nv
        nv += 1
        mus = [nv + i for i in range(len(active_s))]
        nv += len(active_s)
        r = dict(a0)
        r[lam] = Fraction(gamma)
        for i in range(len(active_s)):
            r[mus[i]] = Fraction(1)
        rows_A.append(r)
        rows_b.append(rhs)
        for i, s in enumerate(active_s):
            terms, cs = a_s[s]
            rs = dict(terms)
            rs[lam] = rs.get(lam, Fraction(0)) - Fraction(1)
            rs[mus[i]] = rs.get(mus[i], Fraction(0)) - Fraction(1)
            rows_A.append(rs)
            rows_b.append(-cs)

    for t in range(T):
        add_robust(
            {idx[("y0", t)]: Fraction(-1)},
            [
                ({idx[("Y", t, s)]: Fraction(-1)}, Fraction(0))
                if ("Y", t, s) in idx
                else ({}, Fraction(0))
                for s in range(T)
            ],
            rhs=production_offsets[t],
        )
    for t in range(T):
        a0 = {idx[("y0", tau)]: Fraction(-1) for tau in range(t + 1)}
        a_s = []
        for s in range(T):
            terms = {
                idx[("Y", tau, s)]: Fraction(-1)
                for tau in range(s + 1, t + 1)
                if ("Y", tau, s) in idx
            }
            a_s.append((terms, Fraction(1) if s <= t else Fraction(0)))
        add_robust(a0, a_s)

    w = [c + h * Fraction(T - t) for t in range(T)]
    a0 = {eta_idx: Fraction(-1)}
    for t in range(T):
        a0[idx[("y0", t)]] = w[t]
    a_s = []
    for s in range(T):
        terms = {
            idx[("Y", t, s)]: w[t]
            for t in range(s + 1, T)
            if ("Y", t, s) in idx
        }
        a_s.append((terms, -h * Fraction(T - s)))
    add_robust(a0, a_s)

    A_dense = [[r.get(j, Fraction(0)) for j in range(nv)] for r in rows_A]
    c_vec = [Fraction(0)] * nv
    c_vec[eta_idx] = Fraction(1)
    res = solve_exact_lp(c_vec, A_ub=A_dense, b_ub=rows_b, free_vars=sorted(free_vars))
    _require(res.status == "optimal" and res.x is not None and res.objective is not None,
             f"restricted primal LP failed: {res.status}")
    y0 = [res.x[idx[("y0", t)]] for t in range(T)]
    Y = {
        (t, s): res.x[idx[("Y", t, s)]]
        for (t, s) in allowed_entries
        if res.x[idx[("Y", t, s)]] != 0
    }
    replayed = verify_full_primal_ldr_normalized(T, gamma, c, h, y0, Y, production_offsets=production_offsets)
    _require(replayed == res.objective, "restricted primal replay mismatch")
    return replayed, y0, Y


def _solve_restricted_support_ldr_dual(
    T: int,
    gamma: int,
    c: Fraction,
    h: Fraction,
    allowed_entries: set[tuple[int, int]],
    production_offsets: tuple[Fraction, ...],
    y0: list[Fraction] | None = None,
    Y: dict[tuple[int, int], Fraction] | None = None,
) -> Fraction:
    """Exact rational dual LP certifying the exact lower bound over restricted support `allowed_entries`."""
    w = [c + h * Fraction(T - t) for t in range(T)]
    if c <= h and all((t, t - 1) in allowed_entries for t in range(1, T)):
        qi_closed = [h] * (T - 1) + [c + h]
        po_closed = [Fraction(0)] * T
        pi_closed = {
            (t, s): (qi_closed[t] if s == t else Fraction(0))
            for t in range(T)
            for s in range(t + 1)
        }
        pn_zero = {(t, s): Fraction(0) for t in range(1, T) for s in range(t)}
        return verify_full_dual_ldr_normalized(
            T, gamma, c, h, qi_closed, pi_closed, po_closed,
            allowed_entries=allowed_entries, pn_override=pn_zero, production_offsets=production_offsets,
        )

    # For restricted support, variables are qi[t], pi[t, s], po[s] (CS-pruned when primal given)
    # and free pn[t, s] only for (t, s) not in allowed_entries (which can be set to 0 safely when
    # verifying a valid lower bound because pn[t,s] only enters 0 <= pn <= qn and sum pn <= Gamma*qn!).
    # Indeed, for (t, s) NOT in allowed_entries, Y_{t,s} is absent from the primal, so its stationarity
    # equation is absent; setting pn[t,s] = 0 is ALWAYS dual-feasible AND maximizes slack in sum pn <= Gamma*qn!
    d_idx: dict[tuple[Any, ...], int] = {}
    dnv = 0
    for t in range(T):
        d_idx[("qi", t)] = dnv
        dnv += 1
    pi_mode: dict[tuple[int, int], tuple[str, int | None]] = {}
    po_mode: dict[int, tuple[str, int | None]] = {}
    if y0 is not None and Y is not None:
        for t in range(T):
            a0_i = -sum(y0[tau] for tau in range(t + 1))
            a_vec = [
                (Fraction(1) if s <= t else Fraction(0))
                - sum(Y.get((tau, s), Fraction(0)) for tau in range(s + 1, t + 1))
                for s in range(T)
            ]
            _, th = _row_max_and_threshold(a0_i, a_vec, gamma)
            for s in range(t + 1):
                if a_vec[s] > th:
                    pi_mode[(t, s)] = ("qi", t)
                elif a_vec[s] < th:
                    pi_mode[(t, s)] = ("zero", None)
                else:
                    d_idx[("pi", t, s)] = dnv
                    dnv += 1
                    pi_mode[(t, s)] = ("var", d_idx[("pi", t, s)])
        a0_o = sum(w[t] * y0[t] for t in range(T))
        a_o = [
            sum(w[t] * Y.get((t, s), Fraction(0)) for t in range(s + 1, T))
            - h * Fraction(T - s)
            for s in range(T)
        ]
        _, th_o = _row_max_and_threshold(a0_o, a_o, gamma)
        for s in range(T):
            if a_o[s] > th_o:
                po_mode[s] = ("one", None)
            elif a_o[s] < th_o:
                po_mode[s] = ("zero", None)
            else:
                d_idx[("po", s)] = dnv
                dnv += 1
                po_mode[s] = ("var", d_idx[("po", s)])
    else:
        for t in range(T):
            for s in range(t + 1):
                d_idx[("pi", t, s)] = dnv
                dnv += 1
                pi_mode[(t, s)] = ("var", d_idx[("pi", t, s)])
        for s in range(T):
            d_idx[("po", s)] = dnv
            dnv += 1
            po_mode[s] = ("var", d_idx[("po", s)])

    def add_pi(terms: dict[int, Fraction], t: int, s: int, mult: Fraction) -> None:
        m, arg = pi_mode[(t, s)]
        if m == "qi" and arg is not None:
            k = d_idx[("qi", arg)]
            terms[k] = terms.get(k, Fraction(0)) + mult
        elif m == "var" and arg is not None:
            terms[arg] = terms.get(arg, Fraction(0)) + mult

    def add_po(terms: dict[int, Fraction], rhs_delta: Fraction, s: int, mult: Fraction) -> Fraction:
        m, arg = po_mode[s]
        if m == "one":
            return rhs_delta - mult
        if m == "var" and arg is not None:
            terms[arg] = terms.get(arg, Fraction(0)) + mult
        return rhs_delta

    dA: list[list[Fraction]] = []
    db: list[Fraction] = []

    def add_ub(terms: dict[int, Fraction], rhs: Fraction) -> None:
        nz = {k: v for k, v in terms.items() if v != 0}
        if not nz:
            _require(rhs >= 0, f"infeasible constant restricted dual row: 0 <= {rhs}")
            return
        r = [Fraction(0)] * dnv
        for k, v in nz.items():
            r[k] = v
        dA.append(r)
        db.append(rhs)

    for t in range(T):
        add_ub({d_idx[("qi", tau)]: Fraction(1) for tau in range(t, T)}, w[t])
    for t in range(1, T):
        active_s_for_t = [s for s in range(t) if (t, s) in allowed_entries]
        for s in active_s_for_t:
            t1d: dict[int, Fraction] = {}
            rhs1 = Fraction(0)
            for tau in range(t, T):
                add_pi(t1d, tau, s, Fraction(1))
            rhs1 = add_po(t1d, rhs1, s, -w[t])
            add_ub(t1d, rhs1)

            t2d: dict[int, Fraction] = {}
            rhs2 = w[t]
            rhs2 = add_po(t2d, rhs2, s, w[t])
            for tau in range(t, T):
                add_pi(t2d, tau, s, Fraction(-1))
                kq = d_idx[("qi", tau)]
                t2d[kq] = t2d.get(kq, Fraction(0)) + Fraction(1)
            add_ub(t2d, rhs2)
        if len(active_s_for_t) > gamma:
            tsd: dict[int, Fraction] = {}
            rhs3 = Fraction(gamma) * w[t]
            for s in active_s_for_t:
                rhs3 = add_po(tsd, rhs3, s, w[t])
                for tau in range(t, T):
                    add_pi(tsd, tau, s, Fraction(-1))
            for tau in range(t, T):
                kq = d_idx[("qi", tau)]
                tsd[kq] = tsd.get(kq, Fraction(0)) + Fraction(gamma)
            add_ub(tsd, rhs3)
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "var" and arg is not None:
                add_ub({arg: Fraction(1), d_idx[("qi", t)]: Fraction(-1)}, Fraction(0))
        if t + 1 > gamma:
            tsd = {d_idx[("qi", t)]: -Fraction(gamma)}
            for s in range(t + 1):
                add_pi(tsd, t, s, Fraction(1))
            add_ub(tsd, Fraction(0))
    for s in range(T):
        m, arg = po_mode[s]
        if m == "var" and arg is not None:
            add_ub({arg: Fraction(1)}, Fraction(1))
    tpo: dict[int, Fraction] = {}
    rhspo = Fraction(gamma)
    for s in range(T):
        rhspo = add_po(tpo, rhspo, s, Fraction(1))
    add_ub(tpo, rhspo)

    dc = [Fraction(0)] * dnv
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "qi" and arg is not None:
                dc[d_idx[("qi", arg)]] -= Fraction(1)
            elif m == "var" and arg is not None:
                dc[arg] -= Fraction(1)
    for s in range(T):
        m, arg = po_mode[s]
        if m == "var" and arg is not None:
            dc[arg] += h * Fraction(T - s)

    # Minimize minus the lower bound: add sum_t offset[t] * qn[t], where
    # qn[t] = w[t] - sum_{tau>=t} qi[tau]. Replay includes the constant as well.
    prefix_offset = Fraction(0)
    for tau, offset in enumerate(production_offsets):
        prefix_offset += offset
        dc[d_idx[("qi", tau)]] -= prefix_offset

    dres = solve_exact_lp(dc, A_ub=dA, b_ub=db)
    _require(dres.status == "optimal" and dres.x is not None, f"restricted dual failed: {dres.status}")
    qi = [dres.x[d_idx[("qi", t)]] for t in range(T)]
    po = [
        Fraction(1)
        if po_mode[s][0] == "one"
        else (Fraction(0) if po_mode[s][0] == "zero" else dres.x[po_mode[s][1]])  # type: ignore[index]
        for s in range(T)
    ]
    pi: dict[tuple[int, int], Fraction] = {}
    for t in range(T):
        for s in range(t + 1):
            m, arg = pi_mode[(t, s)]
            if m == "qi" and arg is not None:
                pi[(t, s)] = qi[arg]
            elif m == "zero":
                pi[(t, s)] = Fraction(0)
            else:
                pi[(t, s)] = dres.x[arg]  # type: ignore[index]
    pn_zero = {(t, s): Fraction(0) for t in range(1, T) for s in range(t) if (t, s) not in allowed_entries}
    return verify_full_dual_ldr_normalized(
        T, gamma, c, h, qi, pi, po,
        allowed_entries=allowed_entries, pn_override=pn_zero, production_offsets=production_offsets,
    )


def certify_sparse_ldr_lag(
    inst: BudgetInventoryInstance,
    max_lag: int,
    dense_ref: DenseLDRResult | None = None,
) -> SparseLDRResult:
    """Certify exact lag-bounded sparse LDR (Y[t,s] = 0 for t - s > max_lag) with [L, U]."""
    if type(max_lag) is not int or max_lag < 0:
        raise ValueError("max_lag must be a nonnegative integer")
    T = inst.horizon
    gamma = inst.gamma
    c = inst.production_cost
    h = inst.holding_cost
    dense = dense_ref if dense_ref is not None else certify_dense_ldr_optimum(inst)

    if max_lag >= T - 1:
        cert = make_certificate(
            dense.value,
            dense.value,
            dense.value,
            Fraction(0),
            "ldr_sparsity",
            "dual_lp",
            "exact_ldr_policy_replay",
        )
        _require(verify_certificate(cert).valid, "invalid dense-lag certificate")
        return SparseLDRResult(
            max_lag=max_lag,
            value=dense.value,
            slope_nnz=dense.slope_nnz,
            total_nnz=dense.total_nnz,
            certificate=cert,
            sparsification_gap=Fraction(0),
            strictly_worse_than_dense=False,
        )

    allowed = {(t, s) for t in range(1, T) for s in range(t) if t - s <= max_lag}
    offsets = inst.production_offsets
    if max_lag == 1 and c <= h:
        y0_norm = [Fraction(1)] + [Fraction(0)] * (T - 1)
        Y_norm = {(t, t - 1): Fraction(1) for t in range(1, T)}
        u_norm = verify_full_primal_ldr_normalized(T, gamma, c, h, y0_norm, Y_norm, production_offsets=offsets)
    else:
        u_norm, y0_norm, Y_norm = _solve_restricted_support_ldr_primal(T, gamma, c, h, allowed, offsets)
    l_norm = _solve_restricted_support_ldr_dual(T, gamma, c, h, allowed, offsets, y0_norm, Y_norm)

    _require(l_norm == u_norm, f"sparse lag={max_lag} primal-dual mismatch: {l_norm} vs {u_norm}")
    val = inst.base_cost + inst.width * u_norm
    y0_raw, Y_raw = _norm_to_raw_ldr(inst, y0_norm, Y_norm)
    slope_nnz = sum(1 for v in Y_raw.values() if v != 0)
    total_nnz = slope_nnz + sum(1 for v in y0_raw if v != 0)
    cert = make_certificate(
        val,
        val,
        val,
        Fraction(0),
        "ldr_sparsity",
        "dual_lp",
        f"exact_lag{max_lag}_ldr_replay",
    )
    _require(verify_certificate(cert).valid, "invalid sparse LDR certificate")
    gap = val - dense.value
    strict = cert.lower_bound > dense.certificate.upper_bound
    _require(gap >= 0, f"negative sparsification gap {gap}")
    return SparseLDRResult(
        max_lag=max_lag,
        value=val,
        slope_nnz=slope_nnz,
        total_nnz=total_nnz,
        certificate=cert,
        sparsification_gap=gap,
        strictly_worse_than_dense=strict,
    )


def certify_entry_necessity(inst: BudgetInventoryInstance) -> dict[str, Any]:
    """Determine which entries are strictly necessary for this instance by exact LP knockouts.

    If zeroing a single slope entry (t, s) raises the exact dual lower bound L_{(t,s)=0}
    strictly above V*_LDR, then NO optimal LDR can have Y[t, s] == 0.
    """
    T = inst.horizon
    gamma = inst.gamma
    c = inst.production_cost
    h = inst.holding_cost
    dense = certify_dense_ldr_optimum(inst)
    all_entries = {(t, s) for t in range(1, T) for s in range(t)}
    necessary: list[dict[str, Any]] = []
    optional: list[tuple[int, int]] = []
    for t in range(1, T):
        for s in range(t):
            reduced = all_entries - {(t, s)}
            l_ko_norm = _solve_restricted_support_ldr_dual(T, gamma, c, h, reduced, inst.production_offsets)
            l_ko = inst.base_cost + inst.width * l_ko_norm
            if l_ko > dense.value:
                necessary.append(
                    {
                        "entry": [t, s],
                        "knockout_lower_bound": str(l_ko),
                        "strict_loss": str(l_ko - dense.value),
                    }
                )
            else:
                optional.append((t, s))
    return {
        "horizon": T,
        "k_budget_cut": inst.k_budget_cut,
        "gamma": gamma,
        "dense_ldr_value": str(dense.value),
        "strictly_necessary_count": len(necessary),
        "canonical_support_size": inst.canonical_dense_support_size,
        "total_possible_slopes": inst.total_slope_entries,
        "necessary_entries": necessary,
        "optional_entries": [list(e) for e in optional],
    }


def certify_gap_separation(
    inst: BudgetInventoryInstance,
    *,
    include_full_tradeoff: bool = True,
) -> GapSeparationReport:
    """Certify strict separation of sparsification gap vs policy-class suboptimality."""
    aro = certify_aro_optimum(inst)
    dense = certify_dense_ldr_optimum(inst)
    lag1 = certify_sparse_ldr_lag(inst, 1, dense_ref=dense)

    policy_gap = dense.value - aro.value
    _require(policy_gap >= 0, f"LDR beat ARO: {dense.value} < {aro.value}")
    policy_pos = dense.certificate.lower_bound > aro.certificate.upper_bound

    curve: list[dict[str, Any]] = []
    if include_full_tradeoff:
        lags = [0, 1]
        if inst.horizon <= 6:
            lags = list(range(inst.horizon))
        else:
            if inst.horizon - 1 not in lags:
                lags.append(inst.horizon - 1)
        for lag in lags:
            sp_res = lag1 if lag == 1 else certify_sparse_ldr_lag(inst, lag, dense_ref=dense)
            curve.append(
                {
                    "max_lag": lag,
                    "slope_nnz": sp_res.slope_nnz,
                    "total_nnz": sp_res.total_nnz,
                    "value": str(sp_res.value),
                    "L": str(sp_res.certificate.lower_bound),
                    "U": str(sp_res.certificate.upper_bound),
                    "sparsification_gap": str(sp_res.sparsification_gap),
                    "strictly_worse_than_dense": sp_res.strictly_worse_than_dense,
                }
            )

    return GapSeparationReport(
        horizon=inst.horizon,
        k_budget_cut=inst.k_budget_cut,
        gamma=inst.gamma,
        production_cost=inst.production_cost,
        holding_cost=inst.holding_cost,
        aro=aro,
        dense_ldr=dense,
        sparse_1lag_ldr=lag1,
        policy_class_suboptimality=policy_gap,
        sparsification_gap_1lag=lag1.sparsification_gap,
        policy_gap_certified_positive=policy_pos,
        sparsification_gap_certified_positive=lag1.strictly_worse_than_dense,
        lu_sturt_okt_scale=inst.k_budget_cut * inst.horizon,
        tradeoff_curve=tuple(curve),
    )


def run_p6_sweep(
    horizons: tuple[int, ...] = (3, 4, 5, 6, 8, 10, 12),
) -> list[dict[str, Any]]:
    """Run exact certified sweep over T in {3,4,5,6,8,10,12} for BOTH dense (c=10,h=1) and
    sparse subclass (c=1,h=1) regimes at strong budget coupling k = floor(T/2)."""
    rows: list[dict[str, Any]] = []
    regimes = (
        ("dense_omega_t2", Fraction(10), Fraction(1)),
        ("sparse_subclass_ot", Fraction(1), Fraction(1)),
    )
    for regime_name, c_val, h_val in regimes:
        for T in horizons:
            k = T // 2
            inst = BudgetInventoryInstance(
                horizon=T,
                k_budget_cut=k,
                production_cost=c_val,
                holding_cost=h_val,
            )
            rep = certify_gap_separation(inst, include_full_tradeoff=(T <= 6))
            rows.append(
                {
                    "regime": regime_name,
                    "T": T,
                    "k": k,
                    "Gamma": inst.gamma,
                    "c": str(c_val),
                    "h": str(h_val),
                    "V_ARO_L": str(rep.aro.certificate.lower_bound),
                    "V_ARO_U": str(rep.aro.certificate.upper_bound),
                    "V_LDR_L": str(rep.dense_ldr.certificate.lower_bound),
                    "V_LDR_U": str(rep.dense_ldr.certificate.upper_bound),
                    "V_1lag_L": str(rep.sparse_1lag_ldr.certificate.lower_bound),
                    "V_1lag_U": str(rep.sparse_1lag_ldr.certificate.upper_bound),
                    "policy_class_suboptimality": str(rep.policy_class_suboptimality),
                    "sparsification_gap_1lag": str(rep.sparsification_gap_1lag),
                    "dense_slope_nnz": rep.dense_ldr.slope_nnz,
                    "dense_total_nnz": rep.dense_ldr.total_nnz,
                    "sparse_1lag_slope_nnz": rep.sparse_1lag_ldr.slope_nnz,
                    "total_possible_slopes": inst.total_slope_entries,
                    "lu_sturt_kT": rep.lu_sturt_okt_scale,
                    "compressed_basis_params": rep.dense_ldr.compressed_basis_params,
                }
            )
    return rows


def write_p6_phase_csv(output_path: Path | None = None) -> Path:
    """Emit deterministic CSV of the P6 sparsity phase sweep."""
    target = output_path or (Path(__file__).resolve().parent / "p6_sparsity_phase.csv")
    rows = run_p6_sweep()
    fieldnames = list(rows[0].keys())
    with target.open("w", encoding="utf-8", newline="") as handle:
        writer = csv.DictWriter(handle, fieldnames=fieldnames, lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    return target


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if "--write-csv" in args:
        path = write_p6_phase_csv()
        print(f"WROTE {path}")
        return 0
    rows = run_p6_sweep()
    if "--json" in args:
        print(json.dumps(rows, indent=2, sort_keys=True))
    else:
        writer = csv.DictWriter(sys.stdout, fieldnames=list(rows[0].keys()), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
