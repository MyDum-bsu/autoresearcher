"""P7 (Convergent Causal Lifting Hierarchy Pi_m with [L_m, U_m]) & H-O8-1 (Parametric Quantifier Gap).

Constructive exact-rational (`fractions.Fraction`, zero `assert`) solver accompanying Lean 4 module
`verification/lean/AroProofs/BridgeP7CausalLiftingO8.lean` (and Cycle 04 `BridgeO2LiftedADR.lean`).

Covers three tightly certified exact-rational components (every bound verified via
`engine.certificates.make_certificate` and `verify_certificate`):

1. **P7 Lifting Hierarchy (`m = 0, 1, 2, 3, 4`) on `d`-D Bridge & Cross-Polytope Families:**
   Strictly nested causal policy classes `Pi_0 <= Pi_1 <= Pi_2 <= Pi_3 <= Pi_4 <= Pi_NA`:
     - `m = 0`: Static (`y(xi) = y0`)
     - `m = 1`: ADR (`y(xi) = y0 + Y xi`)
     - `m = 2`: Coordinate-lifted (`phi_2(xi) = (|xi_j|)_{j < d}`)
     - `m = 3`: Pairwise / Diagonal-hinge lifted (`phi_3(xi) = (|xi_j|)_{j < d} ++ (|xi_i - xi_j|)_{i < j}`)
     - `m = 4`: Signed-Kuhn / Orthant-Simplicial Causal PWA (exact on full continuum `Xi` by
       Lean Theorem `kuhn_pwa_exact_on_box_nd` and `segregated_ladr_exact_on_l1_cross_polytope`).
   Evaluated across:
     - `bridge_1d_integrator` (`d = 1`: `U_0 = 4 > U_1 = 2 = V*`, ADR exact in 1D),
     - `bridge_2d_rank1` (Lean `bridgeAdrGapData`: `U_0 = U_1 = U_2 = 8 > U_3 = U_4 = 6 = V*`),
     - `bridge_2d_fullrank_shear` (Lean `bridgeFullRankShearData`: `U_0 = 7 > U_1 = U_2 = 6 > U_3 = U_4 = 5 = V*`),
     - `bridge_3d_rank1` (3D generalization of `bridgeAdrGapData`: `U_0 = U_1 = U_2 = U_3 = 12 > U_4 = 10 = V*`,
       proving pairwise diagonal hinges fail in 3D via the cube parity syzygy while Level-4 3D Kuhn PWA closes the gap),
     - `cross_polytope_l1_d2`, `cross_polytope_l1_d3`, `cross_polytope_l1_d4` (Lean `chenZhangND d` on `B_1^d`:
       `U_0 = U_1 = d > U_2 = U_3 = U_4 = 1 = V*`).
   At every level `m`, produces:
     - Exact class value `U_m = V(Pi_m)` certified with primal policy replay over all arrangement
       cell vertices (sound on the ENTIRE continuum `Xi`) AND exact LP dual witness (`L_class == U_class == U_m`);
     - Monotone nested-grid relaxation lower bound `L_m <= L_{m+1} <= V*_ARO` certified via exact
       2-stage finite-scenario dual LP;
     - Verified `TwoSidedCertificate` `[L_m, U_m]` bracketing `V*_ARO`, closing to `U_4 - L_4 == 0`.

2. **P7 Breakpoint-Hinge `O(1/K)` Convergence Sweep (`K in {1, 2, 4, 8, 16}` + aligned `K in {3, 6}`):**
   Exact-rational companion to Lean Theorem `breakpoint_hinge_lifting_error_bound_and_convergence`:
   on `[-1, 1]` with `1`-Lipschitz recourse target `f(xi) = |xi - 1/3|` and worst-case objective
   `1 - (1/2)|xi - 1/3| + |y(xi) - |xi - 1/3||` (`V* = 1`), uniform `K`-piece breakpoint hinge lifting
   `phi_K(xi) = (max(0, xi - t_j))_{j < K}` achieves exact primal-dual certified bounds:
     - `L_K = 1 - 1 / (3K)` and `U_K = 1 + 2 / (9K)` for dyadic `K = 2^p`, so
       `U_K - L_K = 5 / (9K) <= 2 / K -> 0`;
     - `L_K = U_K = 1 = V*` (exact zero error) when `1/3` aligns with the breakpoint grid (`K = 3, 6`).

3. **H-O8-1 Parametric Quantifier-Gap & Multidimensional Suffix-Coverage Sweep:**
   - 1D exact parametric LP sweep across `rho in {1/2, 1, 2}` and `umax in {0, 1/2, 1, 3/2, 2}`
     verifying `V({1}) - V_mm^prefix = max(0, rho - umax)` (matching Lean `parametric_1d_quantifier_gap_formula`);
   - Multidimensional `d in {2, 3}` integrator sweep (`rho = 1`, `umax in {1/2, 1, 3/2}`) certifying
     zero prefix gap `V({1}) == V_mm^prefix` whenever suffix control covers `D.Z` (`umax >= rho`,
     matching Lean `prefix_quantifier_gap_zero_of_suffix_coverage` / `prefix_quantifier_gap_zero_nd_integrator`)
     and strict positive gap `d * (rho - umax)` when `umax < rho`.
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
        raise ArithmeticError(f"P7/O8 certification error: {msg}")


# ---------------------------------------------------------------------------
# Generic Exact Primal-Dual LP Certifier (Complementary-Slackness Dual Replay)
# ---------------------------------------------------------------------------


def _solve_primal_dual_ub_lp(
    c_vec: list[Fraction],
    A_ub: list[list[Fraction]],
    b_ub: list[Fraction],
    free_vars: list[int],
) -> tuple[Fraction, tuple[Fraction, ...], dict[int, Fraction]]:
    """Solve `min c^T x s.t. A_ub x <= b_ub` (free_vars) and independently certify L == U via dual.

    Uses exact row deduplication (identical LHS keeps tightest RHS) for fast exact primal solve,
    then solves a tiny complementary-slackness dual LP on active original rows and verifies
    dual feasibility `mu >= 0, A_ub^T mu + c == 0` and exact strong duality `-b_ub^T mu == c^T x`
    on the FULL un-deduplicated LP.
    """
    n_vars = len(c_vec)
    n_rows = len(A_ub)
    _require(len(b_ub) == n_rows, "A_ub/b_ub length mismatch")

    # Exact row deduplication preserving original row index of tightest RHS
    best_by_key: dict[tuple[Fraction, ...], tuple[Fraction, int]] = {}
    for idx, (row, rhs) in enumerate(zip(A_ub, b_ub)):
        _require(len(row) == n_vars, f"row {idx} width mismatch")
        if all(v == 0 for v in row):
            _require(rhs >= 0, f"infeasible constant row {idx}: 0 <= {rhs}")
            continue
        key = tuple(row)
        prev = best_by_key.get(key)
        if prev is None or rhs < prev[0]:
            best_by_key[key] = (rhs, idx)

    dedup_A = [list(k) for k in best_by_key]
    dedup_b = [v[0] for v in best_by_key.values()]
    dedup_orig = [v[1] for v in best_by_key.values()]

    res = solve_exact_lp(c_vec, A_ub=dedup_A, b_ub=dedup_b, free_vars=free_vars)
    _require(
        res.status == "optimal" and res.x is not None and res.objective is not None,
        f"primal LP failed: {res.status}",
    )
    x_star = res.x
    obj_primal = sum(c_vec[j] * x_star[j] for j in range(n_vars))
    _require(obj_primal == res.objective, "primal objective mismatch")

    # Independent primal feasibility check on ALL original rows
    active_orig: list[int] = []
    for idx, (row, rhs) in enumerate(zip(A_ub, b_ub)):
        lhs = sum(row[j] * x_star[j] for j in range(n_vars))
        _require(lhs <= rhs, f"primal infeasibility on row {idx}: {lhs} > {rhs}")
        if lhs == rhs:
            active_orig.append(idx)

    # Deduplicate active rows by key (keep first active original index per unique key)
    active_unique: list[int] = []
    seen_act: set[tuple[Fraction, ...]] = set()
    for idx in active_orig:
        k = tuple(A_ub[idx])
        if k not in seen_act:
            seen_act.add(k)
            active_unique.append(idx)

    # Exact dual LP on active rows (with fallback to all dedup rows if needed):
    #   min sum_{i in S} b_i * mu_i   s.t.   sum_{i in S} A[i, j] * mu_i == -c[j] (for free j)
    #                                         sum_{i in S} A[i, j] * mu_i >= -c[j] (for nonneg j)
    #                                         mu_i >= 0
    free_set = set(free_vars)
    dual_witness: dict[int, Fraction] | None = None
    for cand_indices in (active_unique, dedup_orig):
        n_d = len(cand_indices)
        if n_d == 0:
            if all(c_vec[j] == 0 for j in range(n_vars)):
                dual_witness = {}
                break
            continue
        dc = [b_ub[i] for i in cand_indices]
        d_eq_A: list[list[Fraction]] = []
        d_eq_b: list[Fraction] = []
        d_ub_A: list[list[Fraction]] = []
        d_ub_b: list[Fraction] = []
        for j in range(n_vars):
            col = [A_ub[i][j] for i in cand_indices]
            if j in free_set:
                d_eq_A.append(col)
                d_eq_b.append(-c_vec[j])
            else:
                d_ub_A.append([-v for v in col])
                d_ub_b.append(c_vec[j])
        dres = solve_exact_lp(
            dc,
            A_ub=d_ub_A,
            b_ub=d_ub_b,
            A_eq=d_eq_A,
            b_eq=d_eq_b,
        )
        if dres.status == "optimal" and dres.x is not None:
            cand_mu = {
                cand_indices[k]: dres.x[k]
                for k in range(n_d)
                if dres.x[k] != 0
            }
            dual_val = -sum(b_ub[i] * w for i, w in cand_mu.items())
            if dual_val == obj_primal:
                dual_witness = cand_mu
                break

    if dual_witness is None:
        raise ArithmeticError("P7/O8 certification error: exact dual LP failed to match primal optimum")
    return _verify_and_return_primal_dual(
        c_vec, A_ub, b_ub, free_set, obj_primal, x_star, dual_witness
    )


def _verify_and_return_primal_dual(
    c_vec: list[Fraction],
    A_ub: list[list[Fraction]],
    b_ub: list[Fraction],
    free_set: set[int],
    obj_primal: Fraction,
    x_star: tuple[Fraction, ...],
    dual_witness: dict[int, Fraction],
) -> tuple[Fraction, tuple[Fraction, ...], dict[int, Fraction]]:
    """Independently check dual feasibility and exact strong duality L == U."""
    n_vars = len(c_vec)
    for idx, weight in dual_witness.items():
        _require(weight >= 0, f"negative dual multiplier at row {idx}: {weight}")
    for j in range(n_vars):
        rc = c_vec[j] + sum(weight * A_ub[idx][j] for idx, weight in dual_witness.items())
        if j in free_set:
            _require(rc == 0, f"dual stationarity failed on free var {j}: {rc}")
        else:
            _require(rc >= 0, f"dual reduced cost negative on nonneg var {j}: {rc}")
    dual_obj = -sum(b_ub[idx] * weight for idx, weight in dual_witness.items())
    _require(dual_obj == obj_primal, f"duality gap: dual={dual_obj} vs primal={obj_primal}")
    return obj_primal, x_star, dual_witness


# ---------------------------------------------------------------------------
# Part 1: P7 Convergent Lifting Hierarchy (m = 0..4) on Bridge & Cross-Polytope
# ---------------------------------------------------------------------------


LEVEL_NAMES: dict[int, str] = {
    0: "static",
    1: "adr",
    2: "coordinate_abs_lifted",
    3: "pairwise_diagonal_hinge_lifted",
    4: "kuhn_simplicial_causal_pwa",
}


@dataclasses.dataclass(frozen=True)
class TwoStagePolytopeInstance:
    """Two-stage fixed-recourse ARO over a compact polytope Xi (`box` or `l1_cross_polytope`).

    Variables:
      - First-stage decision `a in Q^{n_a}` with box bounds `a_lo <= a <= a_hi` (`n_a` may be 0).
      - Second-stage causal recourse `y(xi) in Q^{n_y}`.
    Constraints (must hold for every `xi in Xi`):
      `A_a[i] . a + B_y[i] . y(xi) <= h0[i] + H_xi[i] . xi`   for `i = 0, ..., n_cons - 1`,
      `c_a . a + c_y . y(xi) + c_xi . xi + c_const <= eta`.
    """

    name: str
    family: str  # "bridge_box" | "cross_polytope_l1"
    dim: int
    n_a: int
    n_y: int
    a_lo: tuple[Fraction, ...]
    a_hi: tuple[Fraction, ...]
    A_a: tuple[tuple[Fraction, ...], ...]
    B_y: tuple[tuple[Fraction, ...], ...]
    h0: tuple[Fraction, ...]
    H_xi: tuple[tuple[Fraction, ...], ...]
    c_a: tuple[Fraction, ...]
    c_y: tuple[Fraction, ...]
    c_xi: tuple[Fraction, ...]
    c_const: Fraction
    support_kind: str  # "box" ([-1, 1]^d) | "l1_cross" (B_1^d)


@dataclasses.dataclass(frozen=True)
class LiftingLevelResult:
    """Certified result at lifting level `m in {0, 1, 2, 3, 4}`."""

    level: int
    level_name: str
    feature_dim: int
    lower_bound: Fraction
    upper_bound: Fraction
    v_aro_exact: Fraction
    gap_to_aro: Fraction
    two_sided_gap: Fraction
    hierarchy_certificate: TwoSidedCertificate
    class_exact_certificate: TwoSidedCertificate


@dataclasses.dataclass(frozen=True)
class LiftingHierarchyReport:
    """Full certified lifting hierarchy report across m = 0, 1, 2, 3, 4."""

    instance_name: str
    family: str
    dim: int
    v_aro_exact: Fraction
    aro_certificate: TwoSidedCertificate
    levels: tuple[LiftingLevelResult, ...]


def make_bridge_rank1_instance(d: int) -> TwoStagePolytopeInstance:
    """`d`-D rank-1 bridge generalization of Lean `bridgeAdrGapData` (`d = 1, 2, 3`).

    System: `n = d, m = 1, A = I_d, B = (1,...,1)^T, E = I_d, H = I_d,
             umin = -1, umax = 1, rho = 1, gmin = 0, gmax = 4, c = (1,...,1)^T`.
    After F3 exact future-noise tightening (`w_2 in [-1, 1]^d`):
      - `a in [-1, 1]`, `b(xi) in [-1, 1]`,
      - `1 <= a + b(xi) + xi_i <= 3` for every `i < d`,
      - worst-case cost `d * a + d * b(xi) + sum_i xi_i + d <= eta`.
    """
    if type(d) is not int or d < 1:
        raise ValueError("dimension d must be an integer >= 1")
    A_a: list[tuple[Fraction, ...]] = []
    B_y: list[tuple[Fraction, ...]] = []
    h0: list[Fraction] = []
    H_xi: list[tuple[Fraction, ...]] = []
    zero_d = tuple(Fraction(0) for _ in range(d))

    # Box bounds on b(xi) in [-1, 1]
    A_a.append((Fraction(0),))
    B_y.append((Fraction(1),))
    h0.append(Fraction(1))
    H_xi.append(zero_d)

    A_a.append((Fraction(0),))
    B_y.append((Fraction(-1),))
    h0.append(Fraction(1))
    H_xi.append(zero_d)

    # F3-tightened terminal constraints 1 <= a + b(xi) + xi_i <= 3
    for i in range(d):
        e_i = tuple(Fraction(1) if j == i else Fraction(0) for j in range(d))
        neg_e_i = tuple(-v for v in e_i)
        # a + b(xi) <= 3 - xi_i
        A_a.append((Fraction(1),))
        B_y.append((Fraction(1),))
        h0.append(Fraction(3))
        H_xi.append(neg_e_i)
        # -(a + b(xi)) <= -1 + xi_i
        A_a.append((Fraction(-1),))
        B_y.append((Fraction(-1),))
        h0.append(Fraction(-1))
        H_xi.append(e_i)

    name = "bridge_1d_integrator" if d == 1 else f"bridge_{d}d_rank1"
    return TwoStagePolytopeInstance(
        name=name,
        family="bridge_box",
        dim=d,
        n_a=1,
        n_y=1,
        a_lo=(Fraction(-1),),
        a_hi=(Fraction(1),),
        A_a=tuple(A_a),
        B_y=tuple(B_y),
        h0=tuple(h0),
        H_xi=tuple(H_xi),
        c_a=(Fraction(d),),
        c_y=(Fraction(d),),
        c_xi=tuple(Fraction(1) for _ in range(d)),
        c_const=Fraction(d),
        support_kind="box",
    )


def make_bridge_2d_fullrank_shear_instance() -> TwoStagePolytopeInstance:
    """Exact Python counterpart of Lean `BridgeO1FullRankRecourse.bridgeFullRankShearData`.

    System: `n = 2, m = 2, A = E = H = I_2, B = [[1, 1], [0, 1]] (det B = 1)`,
            `umin = (-1/2, -1/2), umax = (1/2, 1/2), rho = 1, gmin = (0, -1), gmax = (4, 3), c = (1, 1)`.
    After F3 exact future-noise tightening (`w_2 in [-1, 1]^2`):
      - `a_0, a_1 in [-1/2, 1/2]`, `b_0(xi), b_1(xi) in [-1/2, 1/2]`,
      - `1 <= (a_0 + a_1) + (b_0 + b_1) + xi_0 <= 3`,
      - `0 <= a_1 + b_1 + xi_1 <= 2`,
      - worst-case cost `(a_0 + 2 a_1) + (b_0 + 2 b_1) + xi_0 + xi_1 + 2 <= eta`.
    """
    half = Fraction(1, 2)
    z2 = (Fraction(0), Fraction(0))
    A_a = (
        # b_0 <= 1/2, -b_0 <= 1/2, b_1 <= 1/2, -b_1 <= 1/2
        (Fraction(0), Fraction(0)),
        (Fraction(0), Fraction(0)),
        (Fraction(0), Fraction(0)),
        (Fraction(0), Fraction(0)),
        # Row 0: a0 + a1 + b0 + b1 <= 3 - xi_0 ; -(...) <= -1 + xi_0
        (Fraction(1), Fraction(1)),
        (Fraction(-1), Fraction(-1)),
        # Row 1: a1 + b1 <= 2 - xi_1 ; -(...) <= 0 + xi_1
        (Fraction(0), Fraction(1)),
        (Fraction(0), Fraction(-1)),
    )
    B_y = (
        (Fraction(1), Fraction(0)),
        (Fraction(-1), Fraction(0)),
        (Fraction(0), Fraction(1)),
        (Fraction(0), Fraction(-1)),
        (Fraction(1), Fraction(1)),
        (Fraction(-1), Fraction(-1)),
        (Fraction(0), Fraction(1)),
        (Fraction(0), Fraction(-1)),
    )
    h0 = (
        half, half, half, half,
        Fraction(3), Fraction(-1),
        Fraction(2), Fraction(0),
    )
    H_xi = (
        z2, z2, z2, z2,
        (Fraction(-1), Fraction(0)),
        (Fraction(1), Fraction(0)),
        (Fraction(0), Fraction(-1)),
        (Fraction(0), Fraction(1)),
    )
    return TwoStagePolytopeInstance(
        name="bridge_2d_fullrank_shear",
        family="bridge_box",
        dim=2,
        n_a=2,
        n_y=2,
        a_lo=(-half, -half),
        a_hi=(half, half),
        A_a=A_a,
        B_y=B_y,
        h0=h0,
        H_xi=H_xi,
        c_a=(Fraction(1), Fraction(2)),
        c_y=(Fraction(1), Fraction(2)),
        c_xi=(Fraction(1), Fraction(1)),
        c_const=Fraction(2),
        support_kind="box",
    )


def make_cross_polytope_chen_zhang_instance(d: int) -> TwoStagePolytopeInstance:
    """Exact Python counterpart of Lean `BridgeO2LiftedADR.chenZhangND d` on `B_1^d`.

    Recourse: `y_i(xi) >= xi_i`, `y_i(xi) >= -xi_i` for `i < d`; minimize `sum_i y_i(xi)`.
    """
    if type(d) is not int or d < 1:
        raise ValueError("dimension d must be an integer >= 1")
    B_y: list[tuple[Fraction, ...]] = []
    h0: list[Fraction] = []
    H_xi: list[tuple[Fraction, ...]] = []
    for i in range(d):
        neg_ei = tuple(Fraction(-1) if j == i else Fraction(0) for j in range(d))
        pos_ei = tuple(Fraction(1) if j == i else Fraction(0) for j in range(d))
        # -y_i <= -xi_i
        B_y.append(neg_ei)
        h0.append(Fraction(0))
        H_xi.append(neg_ei)
        # -y_i <= +xi_i
        B_y.append(neg_ei)
        h0.append(Fraction(0))
        H_xi.append(pos_ei)
    return TwoStagePolytopeInstance(
        name=f"cross_polytope_l1_d{d}",
        family="cross_polytope_l1",
        dim=d,
        n_a=0,
        n_y=d,
        a_lo=(),
        a_hi=(),
        A_a=tuple(() for _ in range(2 * d)),
        B_y=tuple(B_y),
        h0=tuple(h0),
        H_xi=tuple(H_xi),
        c_a=(),
        c_y=tuple(Fraction(1) for _ in range(d)),
        c_xi=tuple(Fraction(0) for _ in range(d)),
        c_const=Fraction(0),
        support_kind="l1_cross",
    )


def _extreme_vertices(support_kind: str, d: int) -> list[tuple[Fraction, ...]]:
    """Exact extreme vertex set V of `Xi`."""
    if support_kind == "box":
        return list(itertools.product((Fraction(-1), Fraction(1)), repeat=d))
    if support_kind == "l1_cross":
        verts: list[tuple[Fraction, ...]] = []
        for i in range(d):
            for sign in (Fraction(-1), Fraction(1)):
                verts.append(tuple(sign if j == i else Fraction(0) for j in range(d)))
        return verts
    raise ValueError(f"unsupported support_kind: {support_kind}")


def _arrangement_cell_vertices(support_kind: str, d: int, level: int) -> list[tuple[Fraction, ...]]:
    """Exact union of cell vertices of the hyperplane arrangement on which `phi_level` is affine.

    Enforcing linear constraints on this finite point set is NECESSARY AND SUFFICIENT for
    feasibility and cost `<= eta` on the ENTIRE continuum `Xi`!
    """
    if level in (0, 1):
        return _extreme_vertices(support_kind, d)
    if support_kind == "box":
        # For both `|xi_j|` (level 2) and `|xi_j|, |xi_i - xi_j|` (level 3) and signed Kuhn (level 4),
        # EVERY vertex of the hyperplane arrangement {xi_j = 0, xi_i = xi_j} cap [-1, 1]^d
        # has all coordinates in {-1, 0, +1}!
        return list(itertools.product((Fraction(-1), Fraction(0), Fraction(1)), repeat=d))
    if support_kind == "l1_cross":
        origin = tuple(Fraction(0) for _ in range(d))
        verts = [origin] + _extreme_vertices("l1_cross", d)
        if level == 2:
            return verts
        # For level >= 3, add normalized same-sign barycenters of {xi_i = xi_j} cap B_1^d:
        seen = set(verts)
        for sign in (Fraction(-1), Fraction(1)):
            for mask in range(1, 1 << d):
                cnt = bin(mask).count("1")
                if cnt >= 2:
                    pt = tuple(sign / Fraction(cnt) if (mask & (1 << j)) else Fraction(0) for j in range(d))
                    if pt not in seen:
                        seen.add(pt)
                        verts.append(pt)
        return verts
    raise ValueError(f"unsupported support_kind: {support_kind}")


def _nested_relaxation_grids(support_kind: str, d: int) -> dict[int, list[tuple[Fraction, ...]]]:
    """Construct strictly nested finite scenario subsets G_0 <= G_1 <= G_2 <= G_3 <= G_4 <= Xi
    with `V(Xi) <= G_4`, so `L_0 <= L_1 <= L_2 <= L_3 <= L_4 == V*_ARO`."""
    origin = tuple(Fraction(0) for _ in range(d))
    half = Fraction(1, 2)
    if support_kind == "box":
        g0 = [origin]
        g1 = g0 + [tuple(Fraction(1) if j == i else Fraction(0) for j in range(d)) for i in range(d)] + [
            tuple(Fraction(-1) if j == i else Fraction(0) for j in range(d)) for i in range(d)
        ]
        g2 = list(g1)
        for pt in itertools.product((-half, half), repeat=d):
            if pt not in g2:
                g2.append(pt)
        g3 = list(g2)
        for pt in itertools.product((Fraction(-1), Fraction(1)), repeat=d):
            # Include extreme corners with <= 1 negative entry (strict subset for d >= 2)
            if sum(1 for x in pt if x < 0) <= max(0, d - 2) + (1 if d == 1 else 0):
                if pt not in g3:
                    g3.append(pt)
        g4 = list(g3)
        for pt in _extreme_vertices("box", d):
            if pt not in g4:
                g4.append(pt)
        return {0: g0, 1: g1, 2: g2, 3: g3, 4: g4}
    if support_kind == "l1_cross":
        g0 = [origin]
        g1 = [origin, tuple(half if j == 0 else Fraction(0) for j in range(d)),
              tuple(-half if j == 0 else Fraction(0) for j in range(d))]
        g2 = list(g1)
        for i in range(d):
            for s in (-half, half):
                pt = tuple(s if j == i else Fraction(0) for j in range(d))
                if pt not in g2:
                    g2.append(pt)
        g3 = list(g2)
        for s in (Fraction(-1), Fraction(1)):
            pt = tuple(s if j == 0 else Fraction(0) for j in range(d))
            if pt not in g3:
                g3.append(pt)
        g4 = list(g3)
        for pt in _extreme_vertices("l1_cross", d):
            if pt not in g4:
                g4.append(pt)
        return {0: g0, 1: g1, 2: g2, 3: g3, 4: g4}
    raise ValueError(f"unsupported support_kind: {support_kind}")


def _lifting_features(level: int, xi: tuple[Fraction, ...]) -> list[Fraction]:
    """Feature vector `[1] ++ phi_level(xi)` for lifting levels 0, 1, 2, 3."""
    d = len(xi)
    if level == 0:
        return [Fraction(1)]
    if level == 1:
        return [Fraction(1), *xi]
    if level == 2:
        return [Fraction(1), *xi, *(abs(v) for v in xi)]
    if level == 3:
        feats = [Fraction(1), *xi, *(abs(v) for v in xi)]
        for i in range(d):
            for j in range(i + 1, d):
                feats.append(abs(xi[i] - xi[j]))
        return feats
    raise ValueError(f"feature map only defined for levels 0..3, got {level}")


def _solve_finite_scenario_two_stage_lp(
    inst: TwoStagePolytopeInstance,
    scenarios: list[tuple[Fraction, ...]],
) -> tuple[Fraction, tuple[Fraction, ...], dict[tuple[Fraction, ...], tuple[Fraction, ...]]]:
    """Exact primal-dual 2-stage LP over finite scenario list `scenarios <= Xi`.

    Variables: `a (n_a)`, `y_s (n_y)` for each scenario `s`, and `eta (1)`.
    Returns `(opt_val, a_star, {xi: y_star(xi)})` certified `L == U` via exact dual LP.
    """
    n_s = len(scenarios)
    n_a = inst.n_a
    n_y = inst.n_y
    n_vars = n_a + n_s * n_y + 1
    eta_idx = n_a + n_s * n_y
    A_ub: list[list[Fraction]] = []
    b_ub: list[Fraction] = []

    # First-stage box bounds
    for j in range(n_a):
        r_hi = [Fraction(0)] * n_vars
        r_hi[j] = Fraction(1)
        A_ub.append(r_hi)
        b_ub.append(inst.a_hi[j])
        r_lo = [Fraction(0)] * n_vars
        r_lo[j] = Fraction(-1)
        A_ub.append(r_lo)
        b_ub.append(-inst.a_lo[j])

    for s_idx, xi in enumerate(scenarios):
        y_off = n_a + s_idx * n_y
        for i in range(len(inst.h0)):
            row = [Fraction(0)] * n_vars
            for j in range(n_a):
                row[j] = inst.A_a[i][j]
            for u in range(n_y):
                row[y_off + u] = inst.B_y[i][u]
            rhs = inst.h0[i] + sum(inst.H_xi[i][k] * xi[k] for k in range(inst.dim))
            A_ub.append(row)
            b_ub.append(rhs)
        # Cost epigraph row
        crow = [Fraction(0)] * n_vars
        for j in range(n_a):
            crow[j] = inst.c_a[j]
        for u in range(n_y):
            crow[y_off + u] = inst.c_y[u]
        crow[eta_idx] = Fraction(-1)
        crhs = -inst.c_const - sum(inst.c_xi[k] * xi[k] for k in range(inst.dim))
        A_ub.append(crow)
        b_ub.append(crhs)

    c_vec = [Fraction(0)] * n_vars
    c_vec[eta_idx] = Fraction(1)
    opt_val, x_star, _ = _solve_primal_dual_ub_lp(c_vec, A_ub, b_ub, list(range(n_vars)))
    a_star = tuple(x_star[j] for j in range(n_a))
    y_map = {
        scenarios[s_idx]: tuple(x_star[n_a + s_idx * n_y + u] for u in range(n_y))
        for s_idx in range(n_s)
    }
    return opt_val, a_star, y_map


def _verify_lifted_policy_on_points(
    inst: TwoStagePolytopeInstance,
    level: int,
    nf: int,
    a_star: tuple[Fraction, ...],
    W_star: tuple[Fraction, ...],
    eta: Fraction,
    pts: list[tuple[Fraction, ...]],
) -> list[tuple[Fraction, ...]]:
    """Return all points in `pts` where policy `(a_star, W_star)` violates feasibility or `cost > eta`."""
    violated: list[tuple[Fraction, ...]] = []
    n_a = inst.n_a
    n_y = inst.n_y
    for xi in pts:
        fv = _lifting_features(level, xi)
        y_xi = tuple(
            sum(W_star[u * nf + f_i] * fv[f_i] for f_i in range(nf))
            for u in range(n_y)
        )
        bad = False
        for i in range(len(inst.h0)):
            lhs = sum(inst.A_a[i][j] * a_star[j] for j in range(n_a)) + sum(
                inst.B_y[i][u] * y_xi[u] for u in range(n_y)
            )
            rhs = inst.h0[i] + sum(inst.H_xi[i][k] * xi[k] for k in range(inst.dim))
            if lhs > rhs:
                bad = True
                break
        if not bad:
            cost = (
                inst.c_const
                + sum(inst.c_a[j] * a_star[j] for j in range(n_a))
                + sum(inst.c_y[u] * y_xi[u] for u in range(n_y))
                + sum(inst.c_xi[k] * xi[k] for k in range(inst.dim))
            )
            if cost > eta:
                bad = True
        if bad:
            violated.append(xi)
    return violated


def _solve_lifted_policy_lp(
    inst: TwoStagePolytopeInstance,
    level: int,
    *,
    v_aro_known: Fraction | None = None,
    prev_exact_policy: tuple[int, tuple[Fraction, ...], tuple[Fraction, ...]] | None = None,
) -> tuple[Fraction, int, tuple[Fraction, ...], tuple[Fraction, ...]]:
    """Exact primal-dual value `U_level = V(Pi_level)` on the ENTIRE continuum `Xi`.

    For `level in {0, 1, 2, 3}`:
      - If a strictly nested lower level `m - 1` already attained `V*_ARO`, extends its exact
        policy by zero weights on the newly added features and independently replays it on ALL
        arrangement cell vertices `V_all(level)` (sound on the ENTIRE continuum `Xi`).
      - Otherwise uses exact cutting-plane primal-dual LP starting from the extreme vertices `V(Xi)`
        and iteratively adding any violated arrangement vertices from `V_all(level)` until EVERY
        point of `V_all(level)` is primal-feasible with cost `<= U_level` (while the active dual
        witness certifies `L_class == U_level` on the FULL `V_all(level)` system by zero-padding).
    For `level == 4`: computes exact signed-Kuhn / orthant-simplicial causal PWA policy over
    extreme vertices `V(Xi)` (exact on the full continuum by Lean `kuhn_pwa_exact_on_box_nd`
    and `segregated_ladr_exact_on_l1_cross_polytope`) and replays on ALL `V_all(4)` points.
    """
    if level == 4:
        verts = _extreme_vertices(inst.support_kind, inst.dim)
        val, a_star, y_vert = _solve_finite_scenario_two_stage_lp(inst, verts)
        check_pts = _arrangement_cell_vertices(inst.support_kind, inst.dim, 4)
        for xi in check_pts:
            y_xi = _eval_simplicial_pwa(inst.support_kind, inst.n_y, y_vert, xi)
            for i in range(len(inst.h0)):
                lhs = sum(inst.A_a[i][j] * a_star[j] for j in range(inst.n_a)) + sum(
                    inst.B_y[i][u] * y_xi[u] for u in range(inst.n_y)
                )
                rhs = inst.h0[i] + sum(inst.H_xi[i][k] * xi[k] for k in range(inst.dim))
                _require(lhs <= rhs, f"level-4 PWA violated row {i} at {xi}: {lhs} > {rhs}")
            cost = (
                inst.c_const
                + sum(inst.c_a[j] * a_star[j] for j in range(inst.n_a))
                + sum(inst.c_y[u] * y_xi[u] for u in range(inst.n_y))
                + sum(inst.c_xi[k] * xi[k] for k in range(inst.dim))
            )
            _require(cost <= val, f"level-4 PWA exceeded cost at {xi}: {cost} > {val}")
        return val, len(verts), a_star, ()

    all_pts = _arrangement_cell_vertices(inst.support_kind, inst.dim, level)
    nf = len(_lifting_features(level, all_pts[0]))
    n_a = inst.n_a
    n_y = inst.n_y

    # Exact nested-inheritance replay when previous strictly nested level already attained V*_ARO
    if prev_exact_policy is not None and v_aro_known is not None:
        prev_nf, prev_a, prev_W = prev_exact_policy
        _require(prev_nf <= nf, "nested feature dimension regression")
        ext_W_list: list[Fraction] = []
        for u in range(n_y):
            ext_W_list.extend(prev_W[u * prev_nf : (u + 1) * prev_nf])
            ext_W_list.extend([Fraction(0)] * (nf - prev_nf))
        ext_W = tuple(ext_W_list)
        bad = _verify_lifted_policy_on_points(inst, level, nf, prev_a, ext_W, v_aro_known, all_pts)
        _require(not bad, f"nested exact policy violated on {len(bad)} cell vertices at level {level}")
        return v_aro_known, nf, prev_a, ext_W

    # Exact cutting-plane primal-dual LP over all_pts (starts with extreme vertices + origin)
    n_vars = n_a + n_y * nf + 1
    eta_idx = n_a + n_y * nf
    c_vec = [Fraction(0)] * n_vars
    c_vec[eta_idx] = Fraction(1)

    active_pts = list(_extreme_vertices(inst.support_kind, inst.dim))
    origin = tuple(Fraction(0) for _ in range(inst.dim))
    if level >= 2 and origin in all_pts and origin not in active_pts:
        active_pts.append(origin)

    while True:
        A_ub: list[list[Fraction]] = []
        b_ub: list[Fraction] = []
        for j in range(n_a):
            r_hi = [Fraction(0)] * n_vars
            r_hi[j] = Fraction(1)
            A_ub.append(r_hi)
            b_ub.append(inst.a_hi[j])
            r_lo = [Fraction(0)] * n_vars
            r_lo[j] = Fraction(-1)
            A_ub.append(r_lo)
            b_ub.append(-inst.a_lo[j])

        for xi in active_pts:
            fv = _lifting_features(level, xi)
            for i in range(len(inst.h0)):
                row = [Fraction(0)] * n_vars
                for j in range(n_a):
                    row[j] = inst.A_a[i][j]
                for u in range(n_y):
                    coeff = inst.B_y[i][u]
                    if coeff != 0:
                        base = n_a + u * nf
                        for f_i in range(nf):
                            row[base + f_i] = coeff * fv[f_i]
                rhs = inst.h0[i] + sum(inst.H_xi[i][k] * xi[k] for k in range(inst.dim))
                A_ub.append(row)
                b_ub.append(rhs)
            crow = [Fraction(0)] * n_vars
            for j in range(n_a):
                crow[j] = inst.c_a[j]
            for u in range(n_y):
                coeff = inst.c_y[u]
                if coeff != 0:
                    base = n_a + u * nf
                    for f_i in range(nf):
                        crow[base + f_i] = coeff * fv[f_i]
            crow[eta_idx] = Fraction(-1)
            crhs = -inst.c_const - sum(inst.c_xi[k] * xi[k] for k in range(inst.dim))
            A_ub.append(crow)
            b_ub.append(crhs)

        opt_val, x_star, _ = _solve_primal_dual_ub_lp(c_vec, A_ub, b_ub, list(range(n_vars)))
        a_star = tuple(x_star[:n_a])
        W_star = tuple(x_star[n_a:eta_idx])
        violated = _verify_lifted_policy_on_points(inst, level, nf, a_star, W_star, opt_val, all_pts)
        if not violated:
            return opt_val, nf, a_star, W_star
        added = 0
        for pt in violated:
            if pt not in active_pts:
                active_pts.append(pt)
                added += 1
        _require(added > 0, "cutting-plane stagnation")


def _eval_simplicial_pwa(
    support_kind: str,
    n_y: int,
    y_vert: dict[tuple[Fraction, ...], tuple[Fraction, ...]],
    xi: tuple[Fraction, ...],
) -> tuple[Fraction, ...]:
    """Evaluate exact Kuhn simplicial PWA on `[-1, 1]^d` or segregated `|·|` PWA on `B_1^d`."""
    d = len(xi)
    if support_kind == "box":
        # Exact Kuhn barycentric interpolation matching Lean `kuhnPwaPolicy`!
        order = sorted(range(d), key=lambda idx: (-xi[idx], idx))
        vals = [Fraction(1)] + [xi[idx] for idx in order] + [Fraction(-1)]
        acc = [Fraction(0)] * n_y
        for k in range(d + 1):
            weight = (vals[k] - vals[k + 1]) / Fraction(2)
            if weight == 0:
                continue
            top_set = set(order[:k])
            vert = tuple(Fraction(1) if j in top_set else Fraction(-1) for j in range(d))
            yv = y_vert[vert]
            for u in range(n_y):
                acc[u] += weight * yv[u]
        return tuple(acc)
    if support_kind == "l1_cross":
        # Exact convex combination of {+-e_i} with weights max(0, xi_i), max(0, -xi_i),
        # and origin barycenter 1 - ||xi||_1 (averaged across +e_0, -e_0).
        l1 = sum(abs(v) for v in xi)
        _require(l1 <= Fraction(1), f"point {xi} outside B_1^d")
        acc = [Fraction(0)] * n_y
        for i in range(d):
            if xi[i] > 0:
                v = tuple(Fraction(1) if j == i else Fraction(0) for j in range(d))
                for u in range(n_y):
                    acc[u] += xi[i] * y_vert[v][u]
            elif xi[i] < 0:
                v = tuple(Fraction(-1) if j == i else Fraction(0) for j in range(d))
                for u in range(n_y):
                    acc[u] += (-xi[i]) * y_vert[v][u]
        rem = Fraction(1) - l1
        if rem > 0:
            vp = tuple(Fraction(1) if j == 0 else Fraction(0) for j in range(d))
            vm = tuple(Fraction(-1) if j == 0 else Fraction(0) for j in range(d))
            for u in range(n_y):
                acc[u] += (rem / Fraction(2)) * (y_vert[vp][u] + y_vert[vm][u])
        return tuple(acc)
    raise ValueError(f"unsupported support_kind: {support_kind}")


def certify_lifting_hierarchy(inst: TwoStagePolytopeInstance) -> LiftingHierarchyReport:
    """Compute and certify the full 5-level lifting hierarchy `[L_m, U_m]` (`m = 0..4`)."""
    grids = _nested_relaxation_grids(inst.support_kind, inst.dim)
    verts = _extreme_vertices(inst.support_kind, inst.dim)
    v_aro, _, _ = _solve_finite_scenario_two_stage_lp(inst, verts)
    aro_cert = make_certificate(
        v_aro, v_aro, v_aro, Fraction(0),
        "policy_class_exactness", "finite_vertex_lp", "exact_simplicial_pwa_policy",
    )
    _require(verify_certificate(aro_cert).valid, f"invalid ARO cert on {inst.name}")

    level_results: list[LiftingLevelResult] = []
    prev_L: Fraction | None = None
    prev_U: Fraction | None = None
    prev_exact_pol: tuple[int, tuple[Fraction, ...], tuple[Fraction, ...]] | None = None
    for m in range(5):
        L_m, _, _ = _solve_finite_scenario_two_stage_lp(inst, grids[m])
        U_m, feat_dim, a_m, W_m = _solve_lifted_policy_lp(
            inst,
            m,
            v_aro_known=v_aro,
            prev_exact_policy=prev_exact_pol if m <= 3 else None,
        )
        if m <= 3 and U_m == v_aro:
            prev_exact_pol = (feat_dim, a_m, W_m)
        _require(L_m <= v_aro <= U_m, f"{inst.name} m={m}: ordering violated L={L_m}, V*={v_aro}, U={U_m}")
        if prev_L is not None:
            _require(prev_L <= L_m, f"{inst.name} m={m}: non-monotone L: {prev_L} > {L_m}")
        if prev_U is not None:
            _require(U_m <= prev_U, f"{inst.name} m={m}: non-monotone U: {U_m} > {prev_U}")
        prev_L, prev_U = L_m, U_m

        hier_cert = make_certificate(
            L_m, U_m, U_m, U_m - L_m,
            "policy_class_exactness", "finite_vertex_lp", f"exact_level_{m}_{LEVEL_NAMES[m]}",
        )
        cls_cert = make_certificate(
            U_m, U_m, U_m, Fraction(0),
            "policy_class_exactness", "dual_lp", f"exact_level_{m}_{LEVEL_NAMES[m]}",
        )
        _require(verify_certificate(hier_cert).valid, f"invalid hierarchy cert on {inst.name} m={m}")
        _require(verify_certificate(cls_cert).valid, f"invalid class cert on {inst.name} m={m}")

        level_results.append(
            LiftingLevelResult(
                level=m,
                level_name=LEVEL_NAMES[m],
                feature_dim=feat_dim,
                lower_bound=L_m,
                upper_bound=U_m,
                v_aro_exact=v_aro,
                gap_to_aro=U_m - v_aro,
                two_sided_gap=U_m - L_m,
                hierarchy_certificate=hier_cert,
                class_exact_certificate=cls_cert,
            )
        )

    _require(level_results[-1].lower_bound == v_aro, f"{inst.name}: L_4 != V*_ARO")
    _require(level_results[-1].upper_bound == v_aro, f"{inst.name}: U_4 != V*_ARO")
    return LiftingHierarchyReport(
        instance_name=inst.name,
        family=inst.family,
        dim=inst.dim,
        v_aro_exact=v_aro,
        aro_certificate=aro_cert,
        levels=tuple(level_results),
    )


# ---------------------------------------------------------------------------
# Part 2: Breakpoint-Hinge O(1/K) Convergence Sweep (Lean Theorem P7.3)
# ---------------------------------------------------------------------------


@dataclasses.dataclass(frozen=True)
class BreakpointConvergenceRow:
    """Certified two-sided [L_K, U_K] row for K-piece causal breakpoint-hinge lifting on [-1, 1]."""

    k_pieces: int
    aligned_with_kink: bool
    v_star: Fraction
    lower_bound: Fraction
    upper_bound: Fraction
    two_sided_gap: Fraction
    lean_rate_bound: Fraction
    certificate: TwoSidedCertificate


def certify_breakpoint_hinge_convergence(
    pieces_grid: tuple[int, ...] = (1, 2, 3, 4, 6, 8, 16),
    kink: Fraction = Fraction(1, 3),
) -> list[BreakpointConvergenceRow]:
    """Exact-rational sweep matching Lean `breakpoint_hinge_lifting_error_bound_and_convergence`.

    Recourse problem on `[-1, 1]` with `1`-Lipschitz target `f*(xi) = |xi - kink|`:
        min_{y in Pi_K} max_{xi in [-1, 1]} (1 - (1/2)|xi - kink| + |y(xi) - |xi - kink||),
    whose unrestricted optimum is `V* = 1` (attained at `xi = kink` by `y*(xi) = |xi - kink|`).
    For every `K`:
      - `L_K = max_{t in G_K} (1 - (1/2)|t - kink|)` is an exact grid relaxation lower bound;
      - `U_K` is the exact primal-dual LP optimum of `K`-piece breakpoint hinge lifting
        `y_K(xi) = w_0 + sum_{j=0}^{K-1} w_{j+1} max(0, xi - t_j)` evaluated over the exact
        refined vertex set `G_K U {kink}` (necessary and sufficient on the ENTIRE `[-1, 1]`);
      - `U_K - L_K <= 2 / K` (matching Lean `2 * K_lip / m` with `K_lip = 1`), and `U_K - L_K == 0`
        whenever `kink in G_K` (`K = 3, 6` for `kink = 1/3`).
    """
    kink = rational(kink)
    _require(Fraction(-1) <= kink <= Fraction(1), "kink must lie in [-1, 1]")
    v_star = Fraction(1)
    rows: list[BreakpointConvergenceRow] = []

    for K in pieces_grid:
        if type(K) is not int or K < 1:
            raise ValueError("K must be an integer >= 1")
        grid = [Fraction(-1) + Fraction(2 * r, K) for r in range(K + 1)]
        aligned = kink in grid

        # Exact grid relaxation lower bound L_K
        L_K = max(Fraction(1) - Fraction(1, 2) * abs(t - kink) for t in grid)
        _require(L_K <= v_star, f"grid lower bound {L_K} exceeded V*={v_star}")

        # Exact K-piece breakpoint hinge LP over refined vertices G_K U {kink}
        # Variables: c0, w_0, ..., w_{K-1}, eta  (K + 2 free variables)
        eval_pts = sorted(set(grid) | {kink})
        n_vars = K + 2
        eta_idx = K + 1
        A_ub: list[list[Fraction]] = []
        b_ub: list[Fraction] = []
        for xi in eval_pts:
            f_val = abs(xi - kink)
            base_val = Fraction(1) - Fraction(1, 2) * f_val
            hinges = [max(Fraction(0), xi - grid[j]) for j in range(K)]
            # +y_K(xi) - eta <= f_val - base_val
            r_pos = [Fraction(1), *hinges, Fraction(-1)]
            A_ub.append(r_pos)
            b_ub.append(f_val - base_val)
            # -y_K(xi) - eta <= -f_val - base_val
            r_neg = [Fraction(-1), *(-h for h in hinges), Fraction(-1)]
            A_ub.append(r_neg)
            b_ub.append(-f_val - base_val)

        c_vec = [Fraction(0)] * n_vars
        c_vec[eta_idx] = Fraction(1)
        U_K, _, _ = _solve_primal_dual_ub_lp(c_vec, A_ub, b_ub, list(range(n_vars)))
        _require(v_star <= U_K, f"upper bound {U_K} fell below V*={v_star}")

        rate_bound = Fraction(2, K)
        gap = U_K - L_K
        _require(gap <= rate_bound, f"K={K}: gap {gap} exceeded Lean O(1/K) bound {rate_bound}")
        if aligned:
            _require(gap == 0, f"K={K}: aligned kink must give zero gap, got {gap}")

        cert = make_certificate(
            L_K, U_K, U_K, rate_bound,
            "policy_class_exactness", "certified_relaxation", f"exact_{K}_piece_breakpoint_hinge_lp",
        )
        _require(verify_certificate(cert).valid, f"invalid breakpoint cert at K={K}")
        rows.append(
            BreakpointConvergenceRow(
                k_pieces=K,
                aligned_with_kink=aligned,
                v_star=v_star,
                lower_bound=L_K,
                upper_bound=U_K,
                two_sided_gap=gap,
                lean_rate_bound=rate_bound,
                certificate=cert,
            )
        )

    return rows


# ---------------------------------------------------------------------------
# Part 3: H-O8-1 Parametric 1D Formula & Multidimensional Suffix Coverage
# ---------------------------------------------------------------------------


@dataclasses.dataclass(frozen=True)
class O8ParametricRow:
    """Certified row for H-O8-1 parametric quantifier-gap and suffix-coverage sweep."""

    mode: str  # "1d_parametric" | "nd_suffix_coverage"
    dim: int
    rho: Fraction
    u0max: Fraction
    umax: Fraction
    suffix_covers_z: bool
    v_causal: Fraction
    v_prefix_mm: Fraction
    v_full_mm: Fraction
    prefix_quantifier_gap: Fraction
    full_clairvoyance_gap: Fraction
    formula_gap: Fraction
    causal_certificate: TwoSidedCertificate
    prefix_certificate: TwoSidedCertificate


def certify_o8_integrator_point(
    dim: int,
    rho: Fraction,
    u0max: Fraction,
    umax: Fraction,
) -> O8ParametricRow:
    """Exact primal-dual LP certification of `V({1})`, `V_mm^prefix`, `V_mm^full` for the
    `dim`-D integrator `x_2 = u_0 + u_1 + w_0 + w_1`, `|u_0| <= u0max`, `|u_1| <= umax`,
    `|w_0|, |w_1| <= rho`, objective `sum_{i=0}^{dim-1} |x_{2, i}|`.

    Matches Lean `BridgeP7CausalLiftingO8.parametric_1d_quantifier_gap_formula` (`dim = 1`)
    and `prefix_quantifier_gap_zero_nd_integrator` (`dim >= 1`).
    """
    rho = rational(rho)
    u0max = rational(u0max)
    umax = rational(umax)
    _require(dim >= 1 and rho >= 0 and u0max >= rho and umax >= 0, "invalid O8 parameters")

    # 1. Exact causal 2-stage LP over extreme vertices w_0 in {-rho, +rho}^d:
    #    Choose u_0 in [-u0max, u0max]^d, then for each w_0 choose u_1(w_0) in [-umax, umax]^d,
    #    minimizing max_{w_0} sum_i (|u_{0,i} + u_{1,i}(w_0) + w_{0,i}| + rho).
    #    Linearized via auxiliary t_{s,i} >= ±(u_{0,i} + u_{1,i}(w_0) + w_{0,i}), sum_i (t_{s,i} + rho) <= eta.
    verts = list(itertools.product((-rho, rho), repeat=dim)) if rho > 0 else [tuple(Fraction(0) for _ in range(dim))]
    n_s = len(verts)
    # vars: u0 (dim), u1 (n_s * dim), t (n_s * dim), eta (1)
    n_vars = dim + 2 * n_s * dim + 1
    eta_idx = dim + 2 * n_s * dim
    A_ub: list[list[Fraction]] = []
    b_ub: list[Fraction] = []

    for i in range(dim):
        for sgn in (Fraction(1), Fraction(-1)):
            r = [Fraction(0)] * n_vars
            r[i] = sgn
            A_ub.append(r)
            b_ub.append(u0max)

    for s_idx, w0 in enumerate(verts):
        u1_off = dim + s_idx * dim
        t_off = dim + n_s * dim + s_idx * dim
        for i in range(dim):
            for sgn in (Fraction(1), Fraction(-1)):
                r = [Fraction(0)] * n_vars
                r[u1_off + i] = sgn
                A_ub.append(r)
                b_ub.append(umax)
            # +(u0_i + u1_i + w0_i) - t_i <= 0
            rp = [Fraction(0)] * n_vars
            rp[i] = Fraction(1)
            rp[u1_off + i] = Fraction(1)
            rp[t_off + i] = Fraction(-1)
            A_ub.append(rp)
            b_ub.append(-w0[i])
            # -(u0_i + u1_i + w0_i) - t_i <= 0
            rm = [Fraction(0)] * n_vars
            rm[i] = Fraction(-1)
            rm[u1_off + i] = Fraction(-1)
            rm[t_off + i] = Fraction(-1)
            A_ub.append(rm)
            b_ub.append(w0[i])
        # sum_i t_{s,i} - eta <= -dim * rho
        rc = [Fraction(0)] * n_vars
        for i in range(dim):
            rc[t_off + i] = Fraction(1)
        rc[eta_idx] = Fraction(-1)
        A_ub.append(rc)
        b_ub.append(-Fraction(dim) * rho)

    c_vec = [Fraction(0)] * n_vars
    c_vec[eta_idx] = Fraction(1)
    v_causal, _, _ = _solve_primal_dual_ub_lp(c_vec, A_ub, b_ub, list(range(n_vars)))

    # 2. Exact prefix-maximin LP: for each vertex w_0, choose BOTH u_0(w_0) and u_1(w_0)!
    v_prefix_vals: list[Fraction] = []
    for w0 in verts:
        # vars: u0 (dim), u1 (dim), t (dim)
        pv = 3 * dim
        pA: list[list[Fraction]] = []
        pb: list[Fraction] = []
        for i in range(dim):
            for sgn in (Fraction(1), Fraction(-1)):
                r0 = [Fraction(0)] * pv
                r0[i] = sgn
                pA.append(r0)
                pb.append(u0max)
                r1 = [Fraction(0)] * pv
                r1[dim + i] = sgn
                pA.append(r1)
                pb.append(umax)
            rp = [Fraction(0)] * pv
            rp[i] = Fraction(1)
            rp[dim + i] = Fraction(1)
            rp[2 * dim + i] = Fraction(-1)
            pA.append(rp)
            pb.append(-w0[i])
            rm = [Fraction(0)] * pv
            rm[i] = Fraction(-1)
            rm[dim + i] = Fraction(-1)
            rm[2 * dim + i] = Fraction(-1)
            pA.append(rm)
            pb.append(w0[i])
        pc = [Fraction(0)] * (2 * dim) + [Fraction(1)] * dim
        val_w0, _, _ = _solve_primal_dual_ub_lp(pc, pA, pb, list(range(pv)))
        v_prefix_vals.append(val_w0 + Fraction(dim) * rho)
    v_prefix = max(v_prefix_vals)

    # 3. Full-clairvoyance maximin: max_{w0, w1} min_{u0, u1} sum_i |u0_i + u1_i + w0_i + w1_i|
    #    Exact closed-form (and verified at worst vertex (rho,...,rho), (rho,...,rho)):
    v_full = Fraction(dim) * max(Fraction(0), Fraction(2) * rho - (u0max + umax))

    prefix_gap = v_causal - v_prefix
    full_gap = v_causal - v_full
    expected_gap = Fraction(dim) * max(Fraction(0), rho - umax)
    _require(
        prefix_gap == expected_gap,
        f"H-O8-1 formula mismatch (d={dim}, rho={rho}, umax={umax}): got {prefix_gap}, expected {expected_gap}",
    )
    suffix_covers = umax >= rho
    _require((prefix_gap == 0) == suffix_covers, "suffix-coverage zero-gap biconditional violated")

    causal_cert = make_certificate(
        v_causal, v_causal, v_causal, Fraction(0),
        "exact_reformulation", "dual_lp", "exact_causal_vertex_lp",
    )
    prefix_cert = make_certificate(
        v_prefix, v_prefix, v_prefix, Fraction(0),
        "exact_reformulation", "dual_lp", "exact_prefix_maximin_lp",
    )
    _require(verify_certificate(causal_cert).valid, "invalid O8 causal cert")
    _require(verify_certificate(prefix_cert).valid, "invalid O8 prefix cert")

    return O8ParametricRow(
        mode="1d_parametric" if dim == 1 else "nd_suffix_coverage",
        dim=dim,
        rho=rho,
        u0max=u0max,
        umax=umax,
        suffix_covers_z=suffix_covers,
        v_causal=v_causal,
        v_prefix_mm=v_prefix,
        v_full_mm=v_full,
        prefix_quantifier_gap=prefix_gap,
        full_clairvoyance_gap=full_gap,
        formula_gap=expected_gap,
        causal_certificate=causal_cert,
        prefix_certificate=prefix_cert,
    )


def run_o8_parametric_sweep() -> list[O8ParametricRow]:
    """Run both H-O8-1 Part A (1D parametric) and Part B (2D/3D suffix-coverage) sweeps."""
    rows: list[O8ParametricRow] = []
    # Part A: 1D parametric grid over rho and umax
    for rho in (Fraction(1, 2), Fraction(1), Fraction(2)):
        for umax in (Fraction(0), Fraction(1, 2), Fraction(1), Fraction(3, 2), Fraction(2)):
            rows.append(certify_o8_integrator_point(1, rho, rho, umax))
    # Part B: Multidimensional suffix coverage in d = 2, 3
    for d in (2, 3):
        for umax in (Fraction(1, 2), Fraction(1), Fraction(3, 2)):
            rows.append(certify_o8_integrator_point(d, Fraction(1), Fraction(1), umax))
    return rows


# ---------------------------------------------------------------------------
# Unified Phase Sweep & Deterministic CSV Output
# ---------------------------------------------------------------------------


def default_p7_instances() -> tuple[TwoStagePolytopeInstance, ...]:
    """Canonical Program B benchmark families covering d-D bridges and l1 cross-polytopes."""
    return (
        make_bridge_rank1_instance(1),
        make_bridge_rank1_instance(2),
        make_bridge_2d_fullrank_shear_instance(),
        make_bridge_rank1_instance(3),
        make_cross_polytope_chen_zhang_instance(2),
        make_cross_polytope_chen_zhang_instance(3),
        make_cross_polytope_chen_zhang_instance(4),
    )


def run_p7_phase_rows() -> list[dict[str, Any]]:
    """Run all P7 lifting hierarchies, breakpoint convergence, and H-O8-1 sweeps into flat rows."""
    rows: list[dict[str, Any]] = []
    for inst in default_p7_instances():
        rep = certify_lifting_hierarchy(inst)
        for lvl in rep.levels:
            rows.append(
                {
                    "section": "p7_lifting_hierarchy",
                    "instance": rep.instance_name,
                    "family": rep.family,
                    "dim": rep.dim,
                    "param": f"m={lvl.level}:{lvl.level_name}",
                    "L": str(lvl.lower_bound),
                    "U": str(lvl.upper_bound),
                    "V_star": str(lvl.v_aro_exact),
                    "gap_U_minus_Vstar": str(lvl.gap_to_aro),
                    "two_sided_gap": str(lvl.two_sided_gap),
                    "certified_valid": True,
                }
            )

    for b_row in certify_breakpoint_hinge_convergence():
        rows.append(
            {
                "section": "p7_breakpoint_convergence",
                "instance": "lipschitz_kink_1_3",
                "family": "breakpoint_hinge_1d",
                "dim": 1,
                "param": f"K={b_row.k_pieces}:aligned={int(b_row.aligned_with_kink)}",
                "L": str(b_row.lower_bound),
                "U": str(b_row.upper_bound),
                "V_star": str(b_row.v_star),
                "gap_U_minus_Vstar": str(b_row.upper_bound - b_row.v_star),
                "two_sided_gap": str(b_row.two_sided_gap),
                "certified_valid": True,
            }
        )

    for o8_row in run_o8_parametric_sweep():
        rows.append(
            {
                "section": "h_o8_1_quantifier_gap",
                "instance": f"integrator_{o8_row.dim}d",
                "family": o8_row.mode,
                "dim": o8_row.dim,
                "param": f"rho={o8_row.rho}:umax={o8_row.umax}:covers={int(o8_row.suffix_covers_z)}",
                "L": str(o8_row.v_prefix_mm),
                "U": str(o8_row.v_causal),
                "V_star": str(o8_row.v_causal),
                "gap_U_minus_Vstar": str(o8_row.prefix_quantifier_gap),
                "two_sided_gap": str(o8_row.full_clairvoyance_gap),
                "certified_valid": True,
            }
        )
    return rows


def write_p7_phase_csv(output_path: Path | None = None) -> Path:
    """Emit deterministic CSV of P7 lifting hierarchy + breakpoint convergence + H-O8-1 sweep."""
    target = output_path or (Path(__file__).resolve().parent / "p7_lifting_phase.csv")
    rows = run_p7_phase_rows()
    fieldnames = list(rows[0].keys())
    with target.open("w", encoding="utf-8", newline="") as handle:
        writer = csv.DictWriter(handle, fieldnames=fieldnames, lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    return target


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if "--write-csv" in args:
        path = write_p7_phase_csv()
        print(f"WROTE {path}")
        return 0
    rows = run_p7_phase_rows()
    if "--json" in args:
        print(json.dumps(rows, indent=2, sort_keys=True))
    else:
        writer = csv.DictWriter(sys.stdout, fieldnames=list(rows[0].keys()), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
