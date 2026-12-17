"""Pluggable scientific evaluators with exact rational/integer certification for Autoresearcher v6.

Evaluators (problem-specific, zero misrouting, zero float-tolerance cheating):
  1. robust_polytope           (Track 1: BSU MOU / ARO budgeted-uncertainty polytopes & LDR gap)
  2. delsarte_kissing          (Track 2A: Kissing numbers tau_5..tau_7 & sphere packing Delsarte bounds)
  3. frankl_entropy            (Track 2B: Frankl union-closed sets exact rational-interval entropy check)
  4. ramsey_coloring           (Track 2C: Exact integer symmetric 2-coloring K_r / K_s clique counter)
  5. hadamard_paf              (Track 2C: Exact integer periodic-autocorrelation Hadamard witness)
  6. lonely_runner             (Track 2D: Exact rational interval-sweep Lonely Runner verifier for n runners)
  7. formal_conjecture_witness (Track 3: Per-problem bounded witness/counterexample dispatcher)

Compatibility aliases:
  - ramsey_hadamard_lr -> hadamard_paf (with honest order = 4 * block_len metadata)
  - formal_conjectures -> formal_conjecture_witness
"""

from __future__ import annotations

import json
import math
import pathlib
import random
from dataclasses import dataclass
from fractions import Fraction
from functools import lru_cache
from typing import Any

import numpy as np
import sympy as sp
from scipy.optimize import linprog

from engine.v6.evolve.lean_cert_emit import (
    emit_combinatorial_lean_cert,
    emit_delsarte_lean_cert,
    emit_erdos36_lean_cert,
    emit_frankl_lean_cert,
    emit_lonely_runner_lean_cert,
    emit_ramsey_lean_cert,
    emit_robust_polytope_lean_cert,
)


@dataclass
class EvalResult:
    fitness: float
    descriptor: tuple[int, ...]
    certified: bool
    rational_cert: dict[str, Any]
    metadata: dict[str, Any]
    lean_cert_source: str = ""


class BaseEvaluator:
    name: str = "base"
    genome_dim: int = 6

    def random_genome(self, rng: random.Random) -> list[float]:
        return [rng.uniform(0.0, 1.0) for _ in range(self.genome_dim)]

    def mutate(self, genome: list[float], rng: random.Random, scale: float = 0.2) -> list[float]:
        return [x + rng.gauss(0.0, scale) for x in genome]

    def crossover(self, g1: list[float], g2: list[float], rng: random.Random) -> list[float]:
        return [a if rng.random() < 0.5 else b for a, b in zip(g1, g2, strict=True)]

    def evaluate(self, genome: list[float]) -> EvalResult:
        raise NotImplementedError


# ---------------------------------------------------------------------------
# 1. Track 2A: Delsarte Kissing Number & Sphere Packing (Exact Rational Sturm)
# ---------------------------------------------------------------------------


@lru_cache(maxsize=32)
def _normalized_gegenbauer_polys_cached(dim: int, max_deg: int) -> tuple[sp.Symbol, tuple[sp.Poly, ...]]:
    """Compute normalized Gegenbauer polynomials P_k^{(d)}(x) with P_k(1) = 1 in exact Q[x]."""
    x = sp.Symbol("x")
    alpha = sp.Rational(dim - 2, 2)
    polys: list[sp.Poly] = []
    c_prev2 = sp.Integer(1)
    c_prev1 = 2 * alpha * x
    for k in range(max_deg + 1):
        if k == 0:
            ck = c_prev2
        elif k == 1:
            ck = c_prev1
        else:
            ck = sp.simplify(
                (2 * (k + alpha - 1) * x * c_prev1 - (k + 2 * alpha - 2) * c_prev2) / k
            )
            c_prev2, c_prev1 = c_prev1, ck
        val1 = sp.simplify(ck.subs(x, 1))
        pk = sp.Poly(sp.expand(ck / val1), x, domain="QQ")
        polys.append(pk)
    return x, tuple(polys)


def _normalized_gegenbauer_polys(dim: int, max_deg: int, x: sp.Symbol | None = None) -> list[sp.Poly]:
    sym, polys = _normalized_gegenbauer_polys_cached(dim, max_deg)
    if x is not None and x != sym:
        return [sp.Poly(p.as_expr().subs(sym, x), x, domain="QQ") for p in polys]
    return list(polys)


def certify_delsarte_polynomial_exact(
    dim: int, raw_coeffs: list[float], max_denom: int = 500
) -> tuple[bool, dict[str, Any]]:
    """Convert candidate Gegenbauer coefficients to exact Rationals and certify via Sturm's theorem:
      (1) c_0 > 0 and c_k >= 0 for all k,
      (2) f(t) = sum_k c_k P_k^{(d)}(t) < 0 for ALL t in [-1, 1/2] (exact QQ Sturm root count == 0),
      (3) Compute exact rational monomial form and Delsarte upper bound f(1) / c_0.
    """
    deg = len(raw_coeffs) - 1
    x, polys = _normalized_gegenbauer_polys_cached(dim, deg)

    q_coeffs: list[Fraction] = []
    for idx, val in enumerate(raw_coeffs):
        v = max(0.0, float(val))
        if idx == 0:
            v = max(1e-4, v)
        q_coeffs.append(Fraction(v).limit_denominator(max_denom))

    if q_coeffs[0] <= 0 or any(c < 0 for c in q_coeffs):
        return False, {"reason": "negative_coefficient"}

    expr = sp.Integer(0)
    for c, poly in zip(q_coeffs, polys, strict=True):
        if c != 0:
            expr += sp.Rational(c.numerator, c.denominator) * poly.as_expr()
    f_poly = sp.Poly(sp.expand(expr), x, domain="QQ")

    half = sp.Rational(1, 2)
    root_count = -1
    for step in range(4):
        e_m1 = sp.Rational(f_poly.eval(-1))
        e_half = sp.Rational(f_poly.eval(half))
        root_count = int(f_poly.count_roots(-1, half))
        if e_m1 < 0 and e_half < 0 and root_count == 0:
            break
        margin = Fraction(1, 100) * (step + 1)
        if e_m1 >= 0 or e_half >= 0:
            bump = max(float(e_m1), float(e_half), 0.0) + 0.01
            margin = max(margin, Fraction(bump).limit_denominator(max_denom) + Fraction(1, max_denom))
        if margin >= q_coeffs[0]:
            return False, {"reason": "nonpositivity_violated"}
        q_coeffs[0] = q_coeffs[0] - margin
        f_poly = sp.Poly(
            sp.expand(f_poly.as_expr() - sp.Rational(margin.numerator, margin.denominator)),
            x,
            domain="QQ",
        )
    else:
        e_m1 = sp.Rational(f_poly.eval(-1))
        e_half = sp.Rational(f_poly.eval(half))
        root_count = int(f_poly.count_roots(-1, half))
        if not (e_m1 < 0 and e_half < 0 and root_count == 0):
            return False, {"reason": "sturm_roots_present_on_interval"}

    # Exact monomial coefficients [a_0, a_1, ..., a_d] in ascending degree order.
    all_c = f_poly.all_coeffs()
    mono_coeffs = [Fraction(int(c.p), int(c.q)) for c in reversed(all_c)]
    sample_pts = [Fraction(-1), Fraction(-1, 2), Fraction(0), Fraction(1, 4), Fraction(1, 2)]
    sample_evals: dict[str, str] = {}
    for pt in sample_pts:
        val = sum(a * (pt**k) for k, a in enumerate(mono_coeffs))
        if val > 0 or (pt in (Fraction(-1), Fraction(1, 2)) and val >= 0):
            return False, {"reason": "sample_point_sign_failed", "point": str(pt), "value": str(val)}
        sample_evals[str(pt)] = str(val)

    f_at_1 = sum(q_coeffs, Fraction(0))
    if sum(mono_coeffs, Fraction(0)) != f_at_1:
        return False, {"reason": "monomial_sum_mismatch"}
    bound_exact = f_at_1 / q_coeffs[0]
    cert = {
        "dim": dim,
        "degree": deg,
        "gegenbauer_coeffs": [str(c) for c in q_coeffs],
        "monomial_coeffs": [str(a) for a in mono_coeffs],
        "f_at_1": str(f_at_1),
        "c0": str(q_coeffs[0]),
        "delsarte_bound_exact": str(bound_exact),
        "delsarte_bound_float": round(float(bound_exact), 6),
        "delsarte_bound_floor": int(math.floor(bound_exact)),
        "endpoint_m1": str(e_m1),
        "endpoint_half": str(e_half),
        "sample_evals": sample_evals,
        "sturm_root_count_m1_half": root_count,
        "sturm_root_verified": True,
        "certificate_scope": "lean_rational_sample_check_plus_external_sturm",
        "continuous_domain_proof_in_lean": False,
        "provenance_note": (
            "Continuous-domain nonpositivity on [-1, 1/2] beyond the 5 sampled rational points "
            "is audited externally by SymPy exact QQ[x] Sturm sequences and requires an in-Lean "
            "Sturm/interval proof for full kernel closure."
        ),
    }
    return True, cert


class DelsarteKissingEvaluator(BaseEvaluator):
    name = "delsarte_kissing"

    def __init__(self, dim: int = 5, degree: int = 6) -> None:
        self.dim = max(3, int(dim))
        self.degree = max(4, min(8, int(degree)))
        self.genome_dim = self.degree + 1
        x = sp.Symbol("x")
        polys = _normalized_gegenbauer_polys(self.dim, self.degree, x)
        self._grid = np.linspace(-1.0, 0.5, 160)
        self._basis = np.array(
            [[float(p.as_expr().subs(x, float(t))) for t in self._grid] for p in polys],
            dtype=np.float64,
        )
        a_ub = self._basis[1:, :].T
        b_ub = np.full(len(self._grid), -1.0 - 5e-4, dtype=np.float64)
        bounds = [(0.0, None)] * (self.genome_dim - 1)
        res = linprog(c=np.ones(self.genome_dim - 1), A_ub=a_ub, b_ub=b_ub, bounds=bounds, method="highs")
        if res.success and res.x is not None:
            self._lp_seed = [1.0, *[float(v) for v in res.x]]
        else:
            self._lp_seed = [1.0] + [1.5] * (self.genome_dim - 1)

    def random_genome(self, rng: random.Random) -> list[float]:
        return [
            max(0.0, v * rng.uniform(0.85, 1.25) + rng.uniform(0.0, 0.08))
            for v in self._lp_seed
        ]

    def mutate(self, genome: list[float], rng: random.Random, scale: float = 0.12) -> list[float]:
        out = [max(0.0, x * (1.0 + rng.gauss(0.0, scale))) for x in genome]
        out[0] = max(0.2, out[0])
        return out

    def evaluate(self, genome: list[float]) -> EvalResult:
        coeffs = [max(0.0, float(x)) for x in genome]
        coeffs[0] = max(0.1, coeffs[0])
        vals = np.dot(np.array(coeffs, dtype=np.float64), self._basis)
        max_grid = float(np.max(vals))
        adj = list(coeffs)
        if max_grid > 0:
            if max_grid + 1e-3 >= adj[0]:
                return EvalResult(
                    fitness=-1000.0 - 100.0 * max_grid,
                    descriptor=(0, min(9, int(sum(coeffs)))),
                    certified=False,
                    rational_cert={"reason": "grid_infeasible", "max_grid": round(max_grid, 6)},
                    metadata={"max_grid": round(max_grid, 6), "dim": self.dim},
                )
            adj[0] = adj[0] - (max_grid + 1e-3)

        ok, cert = certify_delsarte_polynomial_exact(self.dim, adj)
        if not ok:
            return EvalResult(
                fitness=-500.0,
                descriptor=(0, min(9, int(sum(adj)))),
                certified=False,
                rational_cert=cert,
                metadata={"dim": self.dim},
            )
        bound = float(cert["delsarte_bound_float"])
        fitness = round(200.0 - bound, 6)
        nz = sum(1 for c in cert["gegenbauer_coeffs"] if Fraction(c) > 0)
        lean_src = emit_delsarte_lean_cert(cert, self.dim)
        return EvalResult(
            fitness=fitness,
            descriptor=(1, min(9, nz)),
            certified=True,
            rational_cert=cert,
            metadata={"bound": bound, "bound_floor": cert["delsarte_bound_floor"], "dim": self.dim},
            lean_cert_source=lean_src,
        )


# ---------------------------------------------------------------------------
# 2. Track 1: Robust Optimization / Budgeted-Uncertainty Polytope Evaluator
# ---------------------------------------------------------------------------


class RobustPolytopeEvaluator(BaseEvaluator):
    """Evaluates linear decision rules (LDR) & exact rational primal-dual [L, U] bounds
    on a budgeted-uncertainty polytope (Track 1: P5/P6/P7/O8/OPR-14)."""

    name = "robust_polytope"

    def __init__(self, dim: int = 4, budget: float = 2.0) -> None:
        self.dim = max(2, min(10, int(dim)))
        self.budget = float(min(self.dim, max(1.0, float(budget))))
        self.genome_dim = self.dim + 1
        self._cost = [Fraction(i + 1, self.dim) for i in range(self.dim)]
        self._gamma = int(min(self.dim, round(self.budget)))
        self._vertices = self._enumerate_budget_vertices(self.dim, self._gamma)

    @staticmethod
    def _enumerate_budget_vertices(d: int, gamma: int) -> list[tuple[int, ...]]:
        verts: list[tuple[int, ...]] = []
        for mask in range(1 << d):
            if bin(mask).count("1") <= gamma:
                verts.append(tuple(1 if (mask >> i) & 1 else 0 for i in range(d)))
        return verts

    def random_genome(self, rng: random.Random) -> list[float]:
        return [rng.uniform(0.0, 2.0)] + [rng.uniform(0.0, 1.5) for _ in range(self.dim)]

    def evaluate(self, genome: list[float]) -> EvalResult:
        q_b = Fraction(float(genome[0])).limit_denominator(1000)
        q_y = [Fraction(float(v)).limit_denominator(1000) for v in genome[1 : self.dim + 1]]

        min_slack = Fraction(10**9)
        worst_cost = Fraction(-10**9)
        for w in self._vertices:
            demand = Fraction(sum(w))
            recourse = q_b + sum(yi * wi for yi, wi in zip(q_y, w, strict=True))
            slack = recourse - demand
            if slack < min_slack:
                min_slack = slack
            cost = q_b + sum(
                (ci + Fraction(1, 2)) * yi * wi for ci, yi, wi in zip(self._cost, q_y, w, strict=True)
            )
            if cost > worst_cost:
                worst_cost = cost

        # Exact dual lower bound: minimum cost of meeting demand at the cheapest gamma coordinates.
        # Since every vertex with sum(w) = gamma demands >= gamma units and marginal cost is >= 1,
        # exact primal feasibility at every vertex requires worst_cost >= dual_lower.
        dual_lower = Fraction(self._gamma)
        if min_slack < 0:
            q_b = q_b - min_slack
            worst_cost = worst_cost - min_slack
            min_slack = Fraction(0)

        # Re-verify every vertex explicitly in exact Fraction arithmetic (zero assumption!).
        all_feasible = True
        rechecked_worst = Fraction(-10**9)
        for w in self._vertices:
            demand = Fraction(sum(w))
            recourse = q_b + sum(yi * wi for yi, wi in zip(q_y, w, strict=True))
            if recourse < demand:
                all_feasible = False
                break
            cost = q_b + sum(
                (ci + Fraction(1, 2)) * yi * wi for ci, yi, wi in zip(self._cost, q_y, w, strict=True)
            )
            if cost > rechecked_worst:
                rechecked_worst = cost

        gap = rechecked_worst - dual_lower
        certified = all_feasible and (dual_lower <= rechecked_worst)
        sparsity = sum(1 for yi in q_y if yi != 0)
        cert = {
            "dim": self.dim,
            "budget": self._gamma,
            "vertex_count": len(self._vertices),
            "intercept_b": str(q_b),
            "slopes_y": [str(yi) for yi in q_y],
            "lower_bound": str(dual_lower),
            "upper_bound": str(rechecked_worst),
            "adaptivity_gap": str(gap),
            "ldr_sparsity": sparsity,
            "exact_rational_verified": certified,
            "certificate_scope": "lean_rational_bound_summary_plus_python_vertex_check",
        }
        lean_src = emit_robust_polytope_lean_cert(cert) if certified else ""
        fitness = round(50.0 - float(gap) - 0.1 * sparsity, 6) if certified else -500.0
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if certified else 0, min(9, sparsity)),
            certified=certified,
            rational_cert=cert,
            metadata={"bound": round(float(rechecked_worst), 6), "gap": round(float(gap), 6), "dim": self.dim},
            lean_cert_source=lean_src,
        )


# ---------------------------------------------------------------------------
# 3. Track 2B: Frankl Union-Closed Sets (Exact Rational Interval Arithmetic)
# ---------------------------------------------------------------------------


@lru_cache(maxsize=8)
def _ln2_interval(terms: int = 12) -> tuple[Fraction, Fraction]:
    """Provable exact rational enclosure [lo, hi] containing ln(2) using t = 1/3."""
    t = Fraction(1, 3)
    t2 = t * t
    lo = Fraction(0)
    p = t
    for k in range(terms):
        lo += Fraction(2, 2 * k + 1) * p
        p *= t2
    tail = Fraction(2, 2 * terms + 1) * p / (Fraction(1) - t2)
    return lo, lo + tail


def _neg_ln_interval(u: Fraction, terms: int = 10) -> tuple[Fraction, Fraction]:
    """Provable exact rational enclosure [lo, hi] containing -ln(u) for u in (0, 1]."""
    if u <= 0 or u > 1:
        raise ValueError(f"u must lie in (0, 1], got {u}")
    if u == 1:
        return Fraction(0), Fraction(0)
    m = 0
    r = u
    while r <= Fraction(1, 2):
        r *= 2
        m += 1
    t = (Fraction(1) - r) / (Fraction(1) + r)
    t2 = t * t
    lo_r = Fraction(0)
    p = t
    for k in range(terms):
        lo_r += Fraction(2, 2 * k + 1) * p
        p *= t2
    tail_r = Fraction(2, 2 * terms + 1) * p / (Fraction(1) - t2)
    hi_r = lo_r + tail_r
    ln2_lo, ln2_hi = _ln2_interval(max(12, terms + 2))
    return m * ln2_lo + lo_r, m * ln2_hi + hi_r


def _entropy_ln_interval(u: Fraction, terms: int = 10) -> tuple[Fraction, Fraction]:
    """Provable exact rational enclosure [lo, hi] containing H_ln(u) = -u ln u - (1-u) ln(1-u)."""
    if u <= 0 or u >= 1:
        return Fraction(0), Fraction(0)
    lu_lo, lu_hi = _neg_ln_interval(u, terms=terms)
    l1_lo, l1_hi = _neg_ln_interval(Fraction(1) - u, terms=terms)
    return u * lu_lo + (Fraction(1) - u) * l1_lo, u * lu_hi + (Fraction(1) - u) * l1_hi


def certify_frankl_threshold_exact(q_p: Fraction, grid_steps: int = 12, terms: int = 10) -> tuple[bool, dict[str, Any]]:
    """Certify Gilmer's entropy inequality H(x + y - xy) >= (H(x) + H(y)) / 2 on (0, p]^2
    using ONLY exact rational polynomial & interval arithmetic in `fractions.Fraction`."""
    if not (Fraction(0) < q_p < Fraction(1, 2)):
        return False, {"candidate_p": str(q_p), "reason": "p_out_of_range", "certified_gilmer_condition": False}

    # Exact algebraic condition from Gilmer / Boppana: p^2 - 3*p + 1 >= 0 <=> p <= (3 - sqrt(5))/2.
    diag_poly = q_p * q_p - 3 * q_p + 1

    # Provable rational-interval check on exact rational grid points in (0, p]^2 (including exact corner (p, p)).
    pts = [q_p * Fraction(k, grid_steps) for k in range(1, grid_steps + 1)]
    ent_cache = {u: _entropy_ln_interval(u, terms=terms) for u in pts}

    min_ratio_lo: Fraction | None = None
    min_ratio_hi: Fraction | None = None
    worst_pair = (q_p, q_p)
    for i, x in enumerate(pts):
        hx_lo, hx_hi = ent_cache[x]
        for y in pts[i:]:
            hy_lo, hy_hi = ent_cache[y]
            z = x + y - x * y
            hz_lo, hz_hi = _entropy_ln_interval(z, terms=terms)
            r_lo = (2 * hz_lo) / (hx_hi + hy_hi)
            r_hi = (2 * hz_hi) / (hx_lo + hy_lo)
            if min_ratio_lo is None or r_lo < min_ratio_lo:
                min_ratio_lo = r_lo
                min_ratio_hi = r_hi
                worst_pair = (x, y)

    assert min_ratio_lo is not None and min_ratio_hi is not None
    certified = (diag_poly >= 0) and (min_ratio_lo >= Fraction(1))
    cert = {
        "candidate_p": str(q_p),
        "candidate_p_float": round(float(q_p), 6),
        "gilmer_diag_poly": str(diag_poly),
        "min_entropy_ratio_lo": str(min_ratio_lo),
        "min_entropy_ratio_hi": str(min_ratio_hi),
        "min_entropy_ratio_lo_float": round(float(min_ratio_lo), 6),
        "worst_pair": [str(worst_pair[0]), str(worst_pair[1])],
        "interval_terms": terms,
        "certified_gilmer_condition": certified,
        "certificate_scope": "lean_rational_grid_check_only",
        "continuous_domain_proof_in_lean": False,
        "provenance_note": (
            "Exact Fraction interval arithmetic checks H(x + y - x*y) >= (H(x) + H(y)) / 2 "
            "on a finite rational grid in (0, p]^2 alongside p^2 - 3*p + 1 >= 0; continuous-domain "
            "validity beyond the sampled grid points requires an in-Lean interval/analytic proof."
        ),
    }
    return certified, cert


class FranklEntropyEvaluator(BaseEvaluator):
    """Evolves finite entropy inequality parameters with exact Fraction interval verification."""

    name = "frankl_entropy"
    genome_dim = 4

    def random_genome(self, rng: random.Random) -> list[float]:
        return [rng.uniform(0.35, 0.42), rng.uniform(0.05, 0.45), rng.uniform(0.5, 1.5), rng.uniform(0.1, 0.9)]

    def evaluate(self, genome: list[float]) -> EvalResult:
        p_raw = min(0.499, max(0.05, float(genome[0])))
        q_p = Fraction(p_raw).limit_denominator(2000)
        certified, cert = certify_frankl_threshold_exact(q_p)
        p_val = float(q_p)
        ratio_lo = float(cert.get("min_entropy_ratio_lo_float", 0.0))
        fitness = round(p_val if certified else p_val - 5.0 * max(0.0, 1.0 - ratio_lo), 6)
        lean_src = emit_frankl_lean_cert(cert) if certified else ""
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if certified else 0, min(9, int(p_val * 20))),
            certified=certified,
            rational_cert=cert,
            metadata={"bound": round(p_val, 6), "min_ratio_lo": ratio_lo},
            lean_cert_source=lean_src,
        )


# ---------------------------------------------------------------------------
# 4. Track 2C: Ramsey Coloring Clique Counter (Exact Integer Bitmask Check)
# ---------------------------------------------------------------------------


def count_monochromatic_cliques(adj: list[int], k: int) -> int:
    """Count exact number of k-cliques in an undirected graph represented by bitmask adjacency."""
    n = len(adj)
    if k <= 0:
        return 1
    if k == 1:
        return n
    if k == 2:
        return sum(mask.bit_count() for mask in adj) // 2

    def rec(candidates: int, depth: int) -> int:
        if depth == 1:
            return candidates.bit_count()
        if candidates.bit_count() < depth:
            return 0
        total = 0
        c = candidates
        while c:
            lsb = c & -c
            v = lsb.bit_length() - 1
            c ^= lsb
            nxt = c & adj[v]
            if nxt.bit_count() >= depth - 1:
                total += rec(nxt, depth - 1)
        return total

    return rec((1 << n) - 1, k)


class RamseyColoringEvaluator(BaseEvaluator):
    """Exact symmetric 2-coloring graph clique checker for R(r, s) on N vertices."""

    name = "ramsey_coloring"

    def __init__(self, ramsey_r: int = 5, ramsey_s: int = 5, num_vertices: int = 20) -> None:
        self.ramsey_r = max(3, int(ramsey_r))
        self.ramsey_s = max(3, int(ramsey_s))
        self.num_vertices = max(max(self.ramsey_r, self.ramsey_s), int(num_vertices))
        self.genome_dim = self.num_vertices * (self.num_vertices - 1) // 2

    def random_genome(self, rng: random.Random) -> list[float]:
        return [1.0 if rng.random() < 0.5 else -1.0 for _ in range(self.genome_dim)]

    def mutate(self, genome: list[float], rng: random.Random, scale: float = 0.2) -> list[float]:
        out = list(genome)
        flips = max(1, int(round(scale * max(2, self.genome_dim // 20))))
        for _ in range(flips):
            idx = rng.randrange(len(out))
            out[idx] = -1.0 if out[idx] >= 0 else 1.0
        return out

    def evaluate(self, genome: list[float]) -> EvalResult:
        n = self.num_vertices
        red_adj = [0] * n
        blue_adj = [0] * n
        idx = 0
        for u in range(n):
            for v in range(u + 1, n):
                is_red = genome[idx] >= 0.0 if idx < len(genome) else False
                idx += 1
                if is_red:
                    red_adj[u] |= 1 << v
                    red_adj[v] |= 1 << u
                else:
                    blue_adj[u] |= 1 << v
                    blue_adj[v] |= 1 << u

        red_cliques = count_monochromatic_cliques(red_adj, self.ramsey_r)
        blue_cliques = count_monochromatic_cliques(blue_adj, self.ramsey_s)
        total_cliques = red_cliques + blue_cliques
        certified = total_cliques == 0
        cert: dict[str, Any] = {
            "ramsey_r": self.ramsey_r,
            "ramsey_s": self.ramsey_s,
            "num_vertices": n,
            "red_cliques": red_cliques,
            "blue_cliques": blue_cliques,
            "total_monochromatic_cliques": total_cliques,
            "exact_integer_verified": certified,
            "certificate_scope": "lean_kernel_complete_witness_check",
        }
        if certified:
            cert["red_adj_rows"] = [
                [bool((red_adj[u] >> v) & 1) for v in range(n)]
                for u in range(n)
            ]
        lean_src = emit_ramsey_lean_cert(cert) if certified else ""
        fitness = float(-total_cliques)
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if certified else 0, min(9, int(math.log1p(total_cliques)))),
            certified=certified,
            rational_cert=cert,
            metadata={
                "bound": total_cliques,
                "ramsey_r": self.ramsey_r,
                "ramsey_s": self.ramsey_s,
                "num_vertices": n,
            },
            lean_cert_source=lean_src,
        )


# ---------------------------------------------------------------------------
# 5. Track 2C: Hadamard Periodic Autocorrelation Evaluator (Exact Integer)
# ---------------------------------------------------------------------------


class HadamardPAFEvaluator(BaseEvaluator):
    """FFT-accelerated + exact integer periodic-autocorrelation evaluator for 4-sequence Hadamard matrices."""

    name = "hadamard_paf"

    def __init__(self, block_len: int = 7, target_order: int | None = None) -> None:
        if target_order is not None and int(target_order) > 0:
            self.target_order: int | None = int(target_order)
            if block_len <= 0:
                block_len = max(1, self.target_order // 4)
        else:
            self.target_order = None
        self.block_len = max(1, int(block_len))
        self.genome_dim = 4 * self.block_len

    def random_genome(self, rng: random.Random) -> list[float]:
        return [1.0 if rng.random() < 0.5 else -1.0 for _ in range(self.genome_dim)]

    def mutate(self, genome: list[float], rng: random.Random, scale: float = 0.2) -> list[float]:
        out = list(genome)
        flips = max(1, int(round(scale * 4)))
        for _ in range(flips):
            idx = rng.randrange(len(out))
            out[idx] = -1.0 if out[idx] >= 0 else 1.0
        return out

    def evaluate(self, genome: list[float]) -> EvalResult:
        bits = [1 if x >= 0 else -1 for x in genome[: self.genome_dim]]
        n = self.block_len
        actual_order = 4 * n
        seqs = [np.array(bits[k * n : (k + 1) * n], dtype=np.int64) for k in range(4)]
        psd = sum(np.abs(np.fft.rfft(s)) ** 2 for s in seqs)
        fft_err = float(np.max(np.abs(psd - 4.0 * n)))

        exact_energy = 0
        for s in range(1, n):
            paf = sum(int(np.dot(seq, np.roll(seq, s))) for seq in seqs)
            exact_energy += paf * paf

        matches_target = self.target_order is None or actual_order == self.target_order
        certified = (exact_energy == 0) and matches_target
        cert: dict[str, Any] = {
            "order": actual_order,
            "target_order": self.target_order if self.target_order is not None else actual_order,
            "block_len": n,
            "exact_energy": exact_energy,
            "fft_max_residual": round(fft_err, 6),
            "matches_target_order": matches_target,
            "exact_integer_verified": certified,
            "certificate_scope": "lean_kernel_complete_witness_check",
        }
        if certified:
            cert["sequences"] = [[int(v) for v in seq.tolist()] for seq in seqs]
        lean_src = emit_combinatorial_lean_cert(cert, name=f"Hadamard{actual_order}") if certified else ""
        fitness = float(-exact_energy)
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if certified else 0, min(9, int(math.log1p(exact_energy)))),
            certified=certified,
            rational_cert=cert,
            metadata={
                "bound": exact_energy,
                "order": actual_order,
                "target_order": cert["target_order"],
            },
            lean_cert_source=lean_src,
        )


# Backwards-compatible alias
RamseyHadamardLREvaluator = HadamardPAFEvaluator


# ---------------------------------------------------------------------------
# 6. Track 2D: Lonely Runner Exact Rational Interval-Sweep Evaluator
# ---------------------------------------------------------------------------


def _frac_dist_to_int(x: Fraction) -> Fraction:
    fl = math.floor(x)
    rem = x - fl
    return rem if rem <= Fraction(1, 2) else Fraction(1) - rem


def verify_lonely_runner_instance_exact(
    n_runners: int, velocities: list[int]
) -> tuple[bool, Fraction | None, Fraction, Fraction]:
    """Exact rational interval-sweep over [0, 1) for n runners (1 stationary + n-1 moving speeds).

    Returns (loneliness_verified, witness_time, exact_min_dist, free_measure).
    If witness_time is None, NO t in [0, 1) satisfies min_i ||t * v_i|| >= 1/n!
    """
    gap = Fraction(1, n_runners)
    forbidden: list[tuple[Fraction, Fraction]] = []
    for v in velocities:
        if v <= 0:
            raise ValueError(f"velocities must be positive integers, got {v}")
        # Forbidden open intervals where ||t * v|| < 1/n on [0, 1).
        forbidden.append((Fraction(0), min(Fraction(1), gap / v)))
        forbidden.append((max(Fraction(0), Fraction(1) - gap / v), Fraction(1)))
        for m in range(1, v):
            lo = max(Fraction(0), (Fraction(m) - gap) / v)
            hi = min(Fraction(1), (Fraction(m) + gap) / v)
            if lo < hi:
                forbidden.append((lo, hi))

    forbidden.sort()
    merged: list[tuple[Fraction, Fraction]] = []
    for lo, hi in forbidden:
        # Forbidden sets are OPEN intervals (lo, hi): touching endpoints (lo == prev_hi) leave the point free!
        if not merged or lo >= merged[-1][1]:
            merged.append((lo, hi))
        elif hi > merged[-1][1]:
            merged[-1] = (merged[-1][0], hi)

    # Free closed intervals are gaps between merged open forbidden intervals (including endpoints).
    free_intervals: list[tuple[Fraction, Fraction]] = []
    cursor = Fraction(0)
    for lo, hi in merged:
        if lo >= cursor:
            free_intervals.append((cursor, lo))
        if hi > cursor:
            cursor = hi
    if cursor <= Fraction(1):
        free_intervals.append((cursor, Fraction(1)))

    # Exclude trivial boundary point 0 and 1 if covered by open intervals around 0/1.
    valid_candidates: list[tuple[Fraction, Fraction]] = []
    free_measure = Fraction(0)
    for a, b in free_intervals:
        # Check whether closed interval [a, b] lies outside all open forbidden intervals.
        if a == 0 and b == 0:
            continue
        if a == 1 and b == 1:
            continue
        free_measure += b - a
        valid_candidates.append((a, b))

    best_t: Fraction | None = None
    best_dist = Fraction(-1)
    for a, b in valid_candidates:
        t_cand = (a + b) / 2
        if t_cand == 0 or t_cand == 1:
            continue
        d = min(_frac_dist_to_int(t_cand * v) for v in velocities)
        if d >= gap and d > best_dist:
            best_dist = d
            best_t = t_cand

    if best_t is not None:
        return True, best_t, best_dist, free_measure
    return False, None, Fraction(0), Fraction(0)


class LonelyRunnerEvaluator(BaseEvaluator):
    """Exact rational Lonely Runner evaluator for n runners (1 stationary + n-1 moving integer speeds)."""

    name = "lonely_runner"

    def __init__(self, n_runners: int = 11, max_speed: int = 28) -> None:
        self.n_runners = max(3, int(n_runners))
        self.moving_count = self.n_runners - 1
        self.max_speed = max(self.moving_count + 4, int(max_speed))
        self.genome_dim = self.moving_count

    def random_genome(self, rng: random.Random) -> list[float]:
        chosen = sorted(rng.sample(range(1, self.max_speed + 1), self.moving_count))
        return [float(v) for v in chosen]

    def mutate(self, genome: list[float], rng: random.Random, scale: float = 0.2) -> list[float]:
        out = [float(x) for x in genome]
        idx = rng.randrange(len(out))
        step = max(1, int(round(scale * 6)))
        out[idx] = float(max(1, min(self.max_speed, int(round(out[idx])) + rng.choice([-step, step]))))
        return out

    def _decode_distinct_speeds(self, genome: list[float]) -> list[int]:
        used: set[int] = set()
        speeds: list[int] = []
        for raw in genome[: self.moving_count]:
            v = max(1, min(self.max_speed, int(round(raw))))
            while v in used:
                v = (v % self.max_speed) + 1
            used.add(v)
            speeds.append(v)
        return sorted(speeds)

    def evaluate(self, genome: list[float]) -> EvalResult:
        speeds = self._decode_distinct_speeds(genome)
        ok, t_star, exact_min_dist, free_measure = verify_lonely_runner_instance_exact(self.n_runners, speeds)
        gap = Fraction(1, self.n_runners)
        cert: dict[str, Any] = {
            "n_runners": self.n_runners,
            "required_gap": str(gap),
            "velocities": speeds,
            "witness_time": str(t_star) if t_star is not None else "",
            "exact_min_distance": str(exact_min_dist),
            "exact_min_distance_float": round(float(exact_min_dist), 6),
            "free_measure": str(free_measure),
            "counterexample_found": not ok,
            "exact_rational_verified": ok,
            "certificate_scope": "fixed_integer_distance_witness_only",
        }
        lean_src = emit_lonely_runner_lean_cert(cert) if ok else ""
        # Reward tighter (harder) verified velocity tuples; huge reward if a counterexample were found.
        fitness = 1000.0 if not ok else round(1.0 - float(free_measure), 6)
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if ok else 0, min(9, int(float(exact_min_dist) * self.n_runners * 2))),
            certified=ok,
            rational_cert=cert,
            metadata={
                "bound": round(float(exact_min_dist), 6),
                "n_runners": self.n_runners,
                "free_measure": round(float(free_measure), 6),
            },
            lean_cert_source=lean_src,
        )


# ---------------------------------------------------------------------------
# 7. Track 3: Per-Problem Formal Conjectures Witness / Counterexample Evaluator
# ---------------------------------------------------------------------------


def project_exact_half_mean_step(raw: list[float], max_denom: int = 500) -> list[Fraction]:
    """Project raw values onto [0, 1]^n with EXACT rational mean = 1/2 (zero tolerance)."""
    n = len(raw)
    if n == 0:
        return []
    qs = [
        min(Fraction(1), max(Fraction(0), Fraction(float(v)).limit_denominator(max_denom)))
        for v in raw
    ]
    target = Fraction(n, 2)
    for _ in range(n + 2):
        diff = target - sum(qs, Fraction(0))
        if diff == 0:
            break
        if diff > 0:
            active = [i for i in range(n) if qs[i] < Fraction(1)]
            if not active:
                break
            delta = diff / len(active)
            for i in active:
                qs[i] = min(Fraction(1), qs[i] + delta)
        else:
            active = [i for i in range(n) if qs[i] > Fraction(0)]
            if not active:
                break
            delta = diff / len(active)
            for i in active:
                qs[i] = max(Fraction(0), qs[i] + delta)
    return qs


def _continued_fraction_max_pq(a: int, q: int) -> int:
    max_pq = 0
    num, den = a, q
    while num != 0:
        pq, rem = divmod(den, num)
        if pq > max_pq:
            max_pq = pq
        den, num = num, rem
    return max_pq


@lru_cache(maxsize=1)
def erdos36_registered_upper_bound() -> Fraction:
    """Load the exact registered Erdos #36 upper record bound from the DND registry."""
    candidates: list[pathlib.Path] = []
    for start in (pathlib.Path(__file__).resolve().parent, pathlib.Path.cwd().resolve()):
        cur = start
        while True:
            cand = cur / "research" / "v6" / "do_not_duplicate_2026_12.json"
            if cand not in candidates:
                candidates.append(cand)
            if cur.parent == cur:
                break
            cur = cur.parent
    for dnd_path in candidates:
        if dnd_path.is_file():
            reg = json.loads(dnd_path.read_text(encoding="utf-8"))
            for entry in reg.get("entries", []):
                if entry.get("id") == "dnd-erdos36-dec2026-records":
                    for rec in entry.get("records", []):
                        upper = rec.get("upper")
                        if isinstance(upper, str) and upper.strip():
                            return Fraction(upper.strip())
    raise RuntimeError("could not load registered Erdos #36 upper bound from do_not_duplicate_2026_12.json")


def _eval_erdos36_max_overlap(scaled: list[Fraction]) -> Fraction:
    """Compute exact Erdos #36 overlap M(f) = 2 * sup_t int_0^1 f(x)(1 - f(x+t)) dx.

    Since f is piecewise constant on n uniform bins in [0, 1] with mean 1/2
    (corresponding to A, B partitioning {1..2N} with |A|=|B|=N), the convolution
    is piecewise linear between grid shifts s/n, so the exact supremum over all
    real shifts t equals max_s (2/n) * sum_{0 <= i, i+s < n} f_i (1 - f_{i+s}).
    For constant f == 1/2, M(f) == 1/2; every valid f satisfies M(f) > 0.3806.
    """
    n = len(scaled)
    max_overlap = Fraction(0)
    for shift in range(-n + 1, n):
        acc = Fraction(0)
        for i in range(n):
            j = i + shift
            if 0 <= j < n:
                acc += scaled[i] * (Fraction(1) - scaled[j])
        val = (2 * acc) / n
        if val > max_overlap:
            max_overlap = val
    return max_overlap


SUPPORTED_FORMAL_WITNESS_PROBLEMS = frozenset(
    {
        "fc-erdos-0001",
        "fc-erdos-0023",
        "fc-erdos-0030",
        "fc-erdos-0036",
        "fc-erdos-0041",
        "fc-erdos-0043",
        "fc-erdos-0053",
        "fc-erdos-0060",
        "fc-erdos-0136",
        "fc-zaremba",
    }
)


class FormalConjectureWitnessEvaluator(BaseEvaluator):
    """Dispatches per-problem combinatorial witness / counterexample checks for Track 3.

    Fail-closed contract (P1-7):
      - ZERO generic dummy probes: every supported problem_id maps to a genuine mathematical
        combinatorial/number-theoretic objective.
      - Unsupported/analytic/symbolic problems (Kakeya d>=4, Hadwiger-Nelson 6 vs 7, Singmaster,
        Littlewood, etc.) MUST use `strategy="lean_proof_search"` and are explicitly REJECTED here.
    """

    name = "formal_conjecture_witness"

    def __init__(self, problem_id: str = "", dim: int = 8, params: dict[str, Any] | None = None) -> None:
        pid = problem_id.strip().lower()
        if pid not in SUPPORTED_FORMAL_WITNESS_PROBLEMS:
            raise ValueError(
                f"Unsupported problem_id={problem_id!r} for formal_conjecture_witness; "
                f"analytic/symbolic conjectures must use strategy='lean_proof_search' "
                f"(supported combinatorial IDs: {sorted(SUPPORTED_FORMAL_WITNESS_PROBLEMS)})"
            )
        self.problem_id = pid
        self.params = dict(params or {})
        self.dim = max(4, int(self.params.get("bins", self.params.get("dim", dim))))
        if self.problem_id == "fc-erdos-0023":
            n_scale = max(1, min(2, int(self.params.get("n_scale", 2))))
            verts = 5 * n_scale
            self.genome_dim = verts * (verts - 1) // 2
        elif self.problem_id in ("fc-erdos-0060", "fc-erdos-0136"):
            verts = max(5, min(10, int(self.params.get("num_vertices", 7))))
            self.genome_dim = verts * (verts - 1) // 2
        elif self.problem_id == "fc-erdos-0043":
            self.genome_dim = 2 * min(8, max(4, self.dim))
        else:
            self.genome_dim = self.dim

    def random_genome(self, rng: random.Random) -> list[float]:
        return [rng.uniform(0.0, 1.0) for _ in range(self.genome_dim)]

    def _eval_erdos36(self, genome: list[float]) -> EvalResult:
        n = self.dim
        raw = [min(1.0, max(0.0, float(x))) for x in genome[:n]]
        scaled = project_exact_half_mean_step(raw, max_denom=500)
        max_overlap = _eval_erdos36_max_overlap(scaled)

        exact_mean = sum(scaled, Fraction(0)) / n
        step_valid = (
            len(scaled) == n
            and all(Fraction(0) <= q <= Fraction(1) for q in scaled)
            and exact_mean == Fraction(1, 2)
        )
        record_upper = erdos36_registered_upper_bound()
        # SEC-13: certify ONLY when max_overlap strictly improves the registered record bound.
        strictly_improves_record = step_valid and (max_overlap < record_upper)
        certified = strictly_improves_record
        cert = {
            "problem": "fc-erdos-0036",
            "bins": n,
            "step_values": [str(q) for q in scaled],
            "exact_mean": str(exact_mean),
            "exact_max_overlap": str(max_overlap),
            "max_overlap_float": round(float(max_overlap), 6),
            "registered_record_upper": str(record_upper),
            "step_function_valid": step_valid,
            "strictly_improves_record": strictly_improves_record,
            "lemma_queue": [
                "step_function_bounds_0_1",
                "step_function_integral_half",
                "convolution_sup_upper_bound",
            ],
            "exact_rational_verified": certified,
            "certificate_scope": "lean_rational_mean_check_plus_python_convolution",
        }
        lean_src = emit_erdos36_lean_cert(cert) if certified else ""
        fitness = round(1.0 - float(max_overlap), 6) if step_valid else -100.0
        return EvalResult(
            fitness=fitness,
            descriptor=(1 if certified else 0, min(9, int(float(max_overlap) * 20))),
            certified=certified,
            rational_cert=cert,
            metadata={
                "bound": round(float(max_overlap), 6),
                "registered_record_upper": round(float(record_upper), 6),
                "problem_id": "fc-erdos-0036",
            },
            lean_cert_source=lean_src,
        )

    def _eval_erdos1_subset_sums(self, genome: list[float]) -> EvalResult:
        k = min(8, max(4, self.dim))
        max_n = int(self.params.get("max_n", 1 << (k - 1)))
        elems: list[int] = []
        used: set[int] = set()
        for v in genome[:k]:
            x = max(1, min(max_n, int(round(v * max_n))))
            while x in used:
                x = (x % max_n) + 1
            used.add(x)
            elems.append(x)
        elems.sort()
        sums = {0}
        collisions = 0
        for e in elems:
            nxt = set(sums)
            for s in sums:
                if (s + e) in nxt:
                    collisions += 1
                nxt.add(s + e)
            sums = nxt
        all_distinct = len(sums) == (1 << len(elems))
        ratio = Fraction(max(elems), 1 << (len(elems) - 1))
        # Open asymptotic conjecture: finite witness is exploratory, not a proof/counterexample.
        return EvalResult(
            fitness=round(1.0 / max(1e-6, float(ratio)) if all_distinct else -float(collisions + 1), 6),
            descriptor=(1 if all_distinct else 0, min(9, collisions)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "elements": elems,
                "distinct_subset_sums": all_distinct,
                "collision_count": collisions,
                "ratio_N_over_2pow_k_minus_1": str(ratio),
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "ratio": round(float(ratio), 6)},
        )

    def _eval_sidon(self, genome: list[float]) -> EvalResult:
        k = min(10, max(4, self.dim))
        n_max = int(self.params.get("max_n", k * k))
        vals: list[int] = []
        used: set[int] = set()
        for v in genome[:k]:
            x = max(1, min(n_max, int(round(v * n_max))))
            while x in used:
                x = (x % n_max) + 1
            used.add(x)
            vals.append(x)
        vals.sort()
        pair_sums: set[int] = set()
        collisions = 0
        for i, a in enumerate(vals):
            for b in vals[i:]:
                s = a + b
                if s in pair_sums:
                    collisions += 1
                pair_sums.add(s)
        is_sidon = collisions == 0
        return EvalResult(
            fitness=round(float(len(vals)) / math.sqrt(max(vals)) if is_sidon else -float(collisions), 6),
            descriptor=(1 if is_sidon else 0, min(9, collisions)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "elements": vals,
                "is_sidon": is_sidon,
                "pair_sum_collisions": collisions,
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "collisions": collisions},
        )

    def _eval_zaremba(self, genome: list[float]) -> EvalResult:
        q = max(2, int(round(abs(genome[0]) * 500)) + 2)
        best_max_pq = 10**9
        witness_a = 1
        for a in range(1, q):
            if math.gcd(a, q) != 1:
                continue
            mpq = _continued_fraction_max_pq(a, q)
            if mpq < best_max_pq:
                best_max_pq = mpq
                witness_a = a
                if best_max_pq <= 5:
                    break
        counterexample = best_max_pq > 5
        return EvalResult(
            fitness=100.0 if counterexample else float(best_max_pq),
            descriptor=(1 if counterexample else 0, min(9, best_max_pq)),
            certified=counterexample,
            rational_cert={
                "problem": self.problem_id,
                "denominator_q": q,
                "best_numerator_a": witness_a,
                "min_max_partial_quotient": best_max_pq,
                "counterexample_found": counterexample,
                "reason": "counterexample_found" if counterexample else "no_counterexample_for_q",
            },
            metadata={"problem_id": self.problem_id, "denominator_q": q},
        )

    def _eval_sum_product(self, genome: list[float]) -> EvalResult:
        k = min(10, max(4, self.dim))
        elems = sorted({max(1, int(round(abs(x) * 40)) + 1) for x in genome[:k]})
        sumset = {a + b for a in elems for b in elems}
        prodset = {a * b for a in elems for b in elems}
        mx = max(len(sumset), len(prodset))
        exp_est = math.log(mx) / math.log(max(2, len(elems))) if len(elems) > 1 else 0.0
        return EvalResult(
            fitness=round(-exp_est, 6),
            descriptor=(0, min(9, int(exp_est * 4))),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "elements": elems,
                "sumset_size": len(sumset),
                "prodset_size": len(prodset),
                "empirical_exponent": round(exp_est, 6),
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "exponent": round(exp_est, 6)},
        )

    def _eval_erdos23_triangle_free_bipartization(self, genome: list[float]) -> EvalResult:
        """Exact triangle-free graph bipartization evaluator on 5n vertices (Erdos #23)."""
        n_scale = max(1, min(2, int(self.params.get("n_scale", 2))))
        num_v = 5 * n_scale
        adj = [0] * num_v
        edges: list[tuple[int, int]] = []
        idx = 0
        for u in range(num_v):
            for v in range(u + 1, num_v):
                present = (genome[idx] >= 0.5) if idx < len(genome) else False
                idx += 1
                if present:
                    adj[u] |= 1 << v
                    adj[v] |= 1 << u
                    edges.append((u, v))

        triangles = count_monochromatic_cliques(adj, 3)
        # Exact minimum edge deletions to make bipartite = |E| - MaxCut(G).
        best_cut = 0
        for mask in range(1 << (num_v - 1)):
            cut = sum(1 for u, v in edges if ((mask >> u) & 1) != ((mask >> v) & 1))
            if cut > best_cut:
                best_cut = cut
        min_deletions = len(edges) - best_cut
        bound_n2 = n_scale * n_scale
        counterexample = (triangles == 0) and (min_deletions > bound_n2)
        fitness = (
            100.0 + float(min_deletions - bound_n2)
            if counterexample
            else (float(min_deletions - bound_n2) if triangles == 0 else -10.0 * float(triangles))
        )
        return EvalResult(
            fitness=round(fitness, 6),
            descriptor=(1 if triangles == 0 else 0, min(9, min_deletions)),
            certified=counterexample,
            rational_cert={
                "problem": self.problem_id,
                "n_scale": n_scale,
                "num_vertices": num_v,
                "edge_count": len(edges),
                "triangle_count": triangles,
                "min_bipartite_edge_deletions": min_deletions,
                "conjectured_upper_bound_n_sq": bound_n2,
                "counterexample_found": counterexample,
                "reason": "counterexample_found" if counterexample else "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "min_deletions": min_deletions, "triangles": triangles},
        )

    def _eval_b3_set(self, genome: list[float]) -> EvalResult:
        """Exact B_3 (distinct triple-sum) set evaluator for Erdos #41."""
        k = min(8, max(4, self.dim))
        n_max = int(self.params.get("max_n", k**3))
        vals: list[int] = []
        used: set[int] = set()
        for v in genome[:k]:
            x = max(1, min(n_max, int(round(abs(v) * n_max))))
            while x in used:
                x = (x % n_max) + 1
            used.add(x)
            vals.append(x)
        vals.sort()
        triple_sums: set[int] = set()
        collisions = 0
        m = len(vals)
        for i in range(m):
            for j in range(i, m):
                for l in range(j, m):
                    s = vals[i] + vals[j] + vals[l]
                    if s in triple_sums:
                        collisions += 1
                    triple_sums.add(s)
        is_b3 = collisions == 0
        density_ratio = float(m) / (float(max(vals)) ** (1.0 / 3.0))
        return EvalResult(
            fitness=round(density_ratio if is_b3 else -float(collisions), 6),
            descriptor=(1 if is_b3 else 0, min(9, collisions)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "elements": vals,
                "is_b3_set": is_b3,
                "triple_sum_collisions": collisions,
                "density_over_n_cbrt": round(density_ratio, 6),
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "collisions": collisions},
        )

    def _eval_disjoint_sidon_pair(self, genome: list[float]) -> EvalResult:
        """Exact disjoint-difference Sidon pair (A, B) evaluator for Erdos #43."""
        k = min(8, max(4, self.dim))
        n_max = int(self.params.get("max_n", k * k))

        def decode_set(slice_vals: list[float]) -> list[int]:
            out: list[int] = []
            used: set[int] = set()
            for v in slice_vals:
                x = max(1, min(n_max, int(round(abs(v) * n_max))))
                while x in used:
                    x = (x % n_max) + 1
                used.add(x)
                out.append(x)
            return sorted(out)

        set_a = decode_set(genome[:k])
        set_b = decode_set(genome[k : 2 * k] if len(genome) >= 2 * k else genome[:k])

        def sidon_collisions(xs: list[int]) -> int:
            seen: set[int] = set()
            cols = 0
            for i, a in enumerate(xs):
                for b in xs[i:]:
                    s = a + b
                    if s in seen:
                        cols += 1
                    seen.add(s)
            return cols

        diff_a = {abs(a1 - a2) for i, a1 in enumerate(set_a) for a2 in set_a[i + 1 :]}
        diff_b = {abs(b1 - b2) for i, b1 in enumerate(set_b) for b2 in set_b[i + 1 :]}
        shared_diffs = len(diff_a & diff_b)
        total_violations = sidon_collisions(set_a) + sidon_collisions(set_b) + shared_diffs
        valid = total_violations == 0
        score = float(len(set_a) ** 2 + len(set_b) ** 2) / float(max(max(set_a), max(set_b)))
        return EvalResult(
            fitness=round(score if valid else -float(total_violations), 6),
            descriptor=(1 if valid else 0, min(9, total_violations)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "set_A": set_a,
                "set_B": set_b,
                "shared_nonzero_differences": shared_diffs,
                "total_violations": total_violations,
                "valid_disjoint_sidon_pair": valid,
                "score_sq_over_N": round(score, 6),
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "violations": total_violations},
        )

    def _eval_c4_supersaturation(self, genome: list[float]) -> EvalResult:
        """Exact 4-cycle count evaluator on n-vertex graphs (Erdos #60)."""
        num_v = max(5, min(10, int(self.params.get("num_vertices", 7))))
        adj = [0] * num_v
        edge_count = 0
        idx = 0
        for u in range(num_v):
            for v in range(u + 1, num_v):
                if idx < len(genome) and genome[idx] >= 0.5:
                    adj[u] |= 1 << v
                    adj[v] |= 1 << u
                    edge_count += 1
                idx += 1
        # Exact number of C_4 copies = (1/2) * sum_{u < v} C(|N(u) cap N(v)|, 2).
        c4_double = 0
        for u in range(num_v):
            for v in range(u + 1, num_v):
                cn = (adj[u] & adj[v]).bit_count()
                c4_double += cn * (cn - 1) // 2
        c4_count = c4_double // 2
        # Reward dense graphs with minimal C_4 copies (testing supersaturation threshold).
        fitness = float(edge_count) - 0.5 * float(c4_count)
        return EvalResult(
            fitness=round(fitness, 6),
            descriptor=(min(9, edge_count // 2), min(9, c4_count)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "num_vertices": num_v,
                "edge_count": edge_count,
                "c4_count": c4_count,
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "edge_count": edge_count, "c4_count": c4_count},
        )

    def _eval_erdos_gyarfas_k4(self, genome: list[float]) -> EvalResult:
        """Exact Erdos-Gyarfas f(n, 4, 5) edge-coloring evaluator (every K_4 sees >= 5 colors)."""
        num_v = max(5, min(10, int(self.params.get("num_vertices", 7))))
        num_colors = max(5, int(self.params.get("num_colors", num_v)))
        edge_color: dict[tuple[int, int], int] = {}
        idx = 0
        for u in range(num_v):
            for v in range(u + 1, num_v):
                raw = genome[idx] if idx < len(genome) else 0.0
                col = int(abs(raw) * num_colors) % num_colors
                edge_color[(u, v)] = col
                idx += 1

        violating_k4 = 0
        for a in range(num_v):
            for b in range(a + 1, num_v):
                for c in range(b + 1, num_v):
                    for d in range(c + 1, num_v):
                        cols = {
                            edge_color[(a, b)],
                            edge_color[(a, c)],
                            edge_color[(a, d)],
                            edge_color[(b, c)],
                            edge_color[(b, d)],
                            edge_color[(c, d)],
                        }
                        if len(cols) < 5:
                            violating_k4 += 1
        used_colors = len(set(edge_color.values()))
        valid = violating_k4 == 0
        fitness = float(-used_colors) if valid else -100.0 - float(violating_k4)
        return EvalResult(
            fitness=round(fitness, 6),
            descriptor=(1 if valid else 0, min(9, violating_k4)),
            certified=False,
            rational_cert={
                "problem": self.problem_id,
                "num_vertices": num_v,
                "used_colors": used_colors,
                "violating_k4_subgraphs": violating_k4,
                "satisfies_k4_5color_condition": valid,
                "conjecture_resolved": False,
                "reason": "bounded_exploratory_witness_only",
            },
            metadata={"problem_id": self.problem_id, "violating_k4": violating_k4},
        )

    def evaluate(self, genome: list[float]) -> EvalResult:
        pid = self.problem_id.lower()
        if pid == "fc-erdos-0036":
            return self._eval_erdos36(genome)
        if pid == "fc-erdos-0001":
            return self._eval_erdos1_subset_sums(genome)
        if pid == "fc-erdos-0023":
            return self._eval_erdos23_triangle_free_bipartization(genome)
        if pid == "fc-erdos-0030":
            return self._eval_sidon(genome)
        if pid == "fc-erdos-0041":
            return self._eval_b3_set(genome)
        if pid == "fc-erdos-0043":
            return self._eval_disjoint_sidon_pair(genome)
        if pid == "fc-erdos-0053":
            return self._eval_sum_product(genome)
        if pid == "fc-erdos-0060":
            return self._eval_c4_supersaturation(genome)
        if pid == "fc-erdos-0136":
            return self._eval_erdos_gyarfas_k4(genome)
        if pid == "fc-zaremba":
            return self._eval_zaremba(genome)
        raise ValueError(
            f"Unsupported problem_id={self.problem_id!r} for formal_conjecture_witness; "
            "route symbolic/analytic problems to strategy='lean_proof_search'"
        )


# Backwards-compatible alias
FormalConjecturesEvaluator = FormalConjectureWitnessEvaluator


def make_evaluator(
    problem: str,
    dim: int = 5,
    *,
    problem_id: str = "",
    params: dict[str, Any] | None = None,
) -> BaseEvaluator:
    p = dict(params or {})
    eff_dim = int(p.get("dim", dim))

    if problem == "lean_proof_search":
        raise ValueError(
            f"Problem {problem_id or problem!r} uses strategy='lean_proof_search' and must be routed "
            "to the Lean/APOLLO proof-search stage, not numerical witness evolution"
        )
    if problem == "delsarte_kissing":
        return DelsarteKissingEvaluator(dim=eff_dim, degree=int(p.get("degree", 6)))
    if problem == "robust_polytope":
        return RobustPolytopeEvaluator(dim=max(2, eff_dim), budget=float(p.get("budget", 2.0)))
    if problem == "frankl_entropy":
        return FranklEntropyEvaluator()
    if problem == "ramsey_coloring":
        return RamseyColoringEvaluator(
            ramsey_r=int(p.get("ramsey_r", 5)),
            ramsey_s=int(p.get("ramsey_s", 5)),
            num_vertices=int(p.get("num_vertices", max(10, eff_dim))),
        )
    if problem in ("hadamard_paf", "ramsey_hadamard_lr"):
        target_order = int(p["target_order"]) if p.get("target_order") is not None else None
        if "block_len" in p:
            bl = int(p["block_len"])
        elif target_order is not None:
            bl = max(1, target_order // 4)
        else:
            bl = max(1, eff_dim)
        return HadamardPAFEvaluator(block_len=bl, target_order=target_order)
    if problem == "lonely_runner":
        return LonelyRunnerEvaluator(
            n_runners=int(p.get("n_runners", max(3, eff_dim))),
            max_speed=int(p.get("max_speed", 28)),
        )
    if problem in ("formal_conjecture_witness", "formal_conjectures"):
        return FormalConjectureWitnessEvaluator(problem_id=problem_id, dim=max(4, eff_dim), params=p)

    choices = [
        "delsarte_kissing",
        "robust_polytope",
        "frankl_entropy",
        "ramsey_coloring",
        "hadamard_paf",
        "lonely_runner",
        "formal_conjecture_witness",
        "ramsey_hadamard_lr",
        "formal_conjectures",
    ]
    raise ValueError(f"Unknown evaluator {problem!r}; choices: {choices}")
