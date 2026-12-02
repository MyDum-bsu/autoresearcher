"""Shared-budget, perishable multi-site variant of the P6 inventory experiment.

Run from the repository root (one JSON object per instance):
  PYTHONPATH=. .venv/bin/python -B domains/ogu_aro/program_b/scale_benchmark_d20_200.py
  # Append --d 5 --T 4 --gamma 3 to run a single instance.

Model. At dates t=0,...,T-1, order before observing z_t. Only T-1
innovations affect orders. In the ENTIRE path |z_sj| <= 1, sum |z_sj| <= G.
B is a cyclic d-by-d matrix with m consecutive ones per row (gcd(m,d)=1).
A zero moving sum implies u_i=u_{i+m}, hence B has trivial kernel. Set
v_t=B sum_{s<t} z_s. At each site two grades have prepositioned stock mt
apiece, demand mt +/- v_t, and no backlog or carryover. Minimize worst total
expediting cost sum_it (i+1)(x_it^+ + x_it^-), x >= 0, x^+/- >= +/- v.
Date zero needs no order. In inventory notation I_t=eta I_{t-1}+q_t+x_t-D_t
is nonnegative, with cost c*x+h*I. Scalar P6 has retention eta=1, q=0,
h>0, current demand D_t=z_t and a one-sided budget. Here eta=h=0, q_t=mt
per grade, and D_t is the routed advance order above. This is NOT an
extrapolation of the scalar durable-stock optimum. Signed forecast revisions
are known strictly before delivery. Opposite grades, overlapping
service regions and the single space-time budget matter. Removing the budget
gives a box control (--gamma d*(T-1), supply the integer product).

Certificates. For a row at t with r visible dates in its lag window, write
M=min(G,mt), H=min(G,m(t-r)), g=min(G,mr). Zero all off-region innovations
and permute visible active slots. Any feasible affine row of intercept b then
has a feasible averaged row with common signed slope a; clipping a to [0,1]
can only reduce both support functions. Nonnegativity requires b >= g*a;
service requires b >= M-(M-H)*a (fill hidden slots first). Thus b >= H and,
by eliminating a, b >= g*M/(g+M-H) if the denominator is positive. At the
zero path ALL intercept costs are paid simultaneously. Conversely the two
opposite rows with these intercepts and opposite slopes attain CONSTANT total
cost; the support checks above now hold on the entire continuum. This is an
exact reduction of an unrestricted raw-history ADR, not a symmetry assumption
about all optimizers. The LP below dualizes budget support independently of
this scalar elimination. It shares equivalent row problems and ties dates of
equal visibility, not spatial coefficients. The analytic quotient is smaller.

The lift adds |v_it|, so x^+/-=(|v_it| +/- v_it)/2 is pointwise minimal even
among nonlinear policies. Triangle inequality bounds its cost by a linear
knapsack on |z|. All-positive revisions attain the bound. This last LP is an
adversary LP, NOT a fit to sampled scenarios. Its spatial weights B^T c need
not agree: dates and sites compete for the same units of G. In particular,
with C=sum_i(i+1) and M_t=min(G,mt), the complete parametric comparison is

    static = 2 C sum_t M_t;  ADR = C sum_t M_t;
    lag-r ADR = 2 C sum_t b_t;  lifted = sum of the G largest weights
    w_sj = (T-1-s) (B^T c)_j,  c_i=i+1.

Giving each site a private copy of its projected shock set would instead
make lifted = C sum_t M_t: every region could sustain its own worst prefix.
That scalar-replica control is reported separately, not as a certificate for
the joint instance. In the box limit the control and joint values coincide.

Support. At a dense optimum every intercept must attain its individual lower
bound M/2 (all weights positive). If 0<G<mt, take ANY G active slots, set them
to +1, and also test their negation. Service at one path and nonnegativity at
the other pin the sum of the signed slopes there to G/2. Swapping one slot
pins all mt slopes to +/-1/2. No support claim is needed on saturated boxes.
At G=floor(m(T-1)/2) this forces Omega(d^2 T^2) raw slopes as m grows like d.
This is basis dependent: a running d-vector suffices for the dense witness.
No measured HiGHS nonzero count or floating-point objective certifies a bound.
"""
from __future__ import annotations

import argparse
import json
import math
from fractions import Fraction as F
from time import perf_counter

from engine.certificates import make_certificate, verify_certificate


D_GRID = (20, 40, 80, 120, 160, 200)
T_GRID = (10, 20, 30)


def region_width(d):
    # Close to half the sites, while keeping the routing full rank.
    return min((m for m in range(2, d) if math.gcd(m, d) == 1),
               key=lambda m: (abs(2*m - d), m))


def _interval(L, U, taxonomy, lower, upper):
    cert = make_certificate(L, U, U, 0, taxonomy, lower, upper)
    verdict = verify_certificate(cert)
    if not verdict.valid:
        raise ArithmeticError(verdict.reasons)
    return {"L": str(L), "U": str(U), "width": str(U-L), "tolerance": "0",
            "taxonomy": taxonomy, "lower_method": lower, "upper_method": upper}


def _affine_certificate(d, T, m, G, lag):
    L = U = F(0)
    rows = []
    for t in range(1, T):
        r = min(t, lag)
        M, H, g = min(G, m*t), min(G, m*(t-r)), min(G, m*r)
        denom = g + M - H
        lo = max(H, F(g*M, denom)) if denom else H
        a = min(1, F(M, denom)) if denom else 0
        b = max(a*g, H + (M-H)*(1-a))
        L += lo
        U += b
        rows.append({"t": t, "visible_dates": r, "M": M, "H": H, "g": g,
                     "intercept": str(b), "signed_region_slope_magnitude": str(a)})
    weight = d*(d+1)  # two grades times sum of site costs
    result = _interval(weight*L, weight*U, "policy_class_exactness", "adversarial_bound",
                       "opposite affine rows; constant path cost")
    result["row_witnesses"] = rows
    return result


def _lift_weights(d, T, m):
    # B_ij = 1 when (j-i) mod d < m. z_sj affects every delivery after s.
    col = [sum(1 + (j-h) % d for h in range(m)) for j in range(d)]
    return [c*(T-1-s) for s in range(T-1) for c in col]


def _lift_certificate(weights, G):
    order = sorted(weights, reverse=True)
    L = sum(order[:G])  # +1 at first G indices ranked by (-weight,index)
    p = order[G-1]
    U = G*p + sum(max(0, w-p) for w in weights)
    result = _interval(L, U, "policy_class_exactness", "adversarial_bound",
                       "absolute routed-prefix lift; budget dual")
    result.update(dual_threshold=p, worst_path="+1 at first G slots by (-weight,s,j); else 0")
    return result


def _solve(c, A, rhs, bounds, sign, certificate, started):
    from scipy.optimize import linprog

    solve_start = perf_counter()
    sol = linprog(c, A_ub=A, b_ub=rhs, bounds=bounds, method="highs")
    solve_seconds = perf_counter() - solve_start
    if not sol.success:
        raise RuntimeError(f"HiGHS status {sol.status}: {sol.message}")
    value = sign * sol.fun
    if not math.isclose(value, float(F(certificate["U"])), rel_tol=1e-9, abs_tol=1e-8):
        raise ArithmeticError(f"HiGHS objective {value} vs exact {certificate['U']}")
    return {"method": "highs", "status": sol.status, "objective": value, "nit": sol.nit,
            "variables": A.shape[1], "inequalities": A.shape[0], "nnz": A.nnz,
            "linprog_seconds": solve_seconds, "build_and_solve_seconds": perf_counter()-started}


def _affine_lp(d, T, m, G, lag, certificate):
    """Budget support LP: h(w)=min_{p>=0} G*p + sum_k n_k(w_k-p)_+."""
    from scipy.sparse import coo_matrix

    started = perf_counter()
    c, bounds, rr, cc, vv, rhs = [], [], [], [], [], []

    def var(cost=0, ub=None):
        c.append(cost)
        bounds.append((0, ub))
        return len(c)-1

    def le(entries, bound):
        for j, v in entries:
            rr.append(len(rhs))
            cc.append(j)
            vv.append(v)
        rhs.append(bound)

    for t in range(1, T):
        r = min(t, lag)
        b = var(d*(d+1))
        slopes = [var(ub=1) for _ in range(m)] if r else []
        for service in (False, True):
            p = var()
            terms = [(b, -1), (p, G)]
            for a in slopes:
                u = var()
                # u >= (1-a if service else a) - p, multiplicity r.
                le([(u, -1), (p, -1), (a, -1 if service else 1)], -int(service))
                terms.append((u, r))
            if service and t > r:
                u = var()
                le([(u, -1), (p, -1)], -1)
                terms.append((u, m*(t-r)))
            le(terms, 0)
    A = coo_matrix((vv, (rr, cc)), shape=(len(rhs), len(c))).tocsr()
    return _solve(c, A, rhs, bounds, 1, certificate, started)


def benchmark(d, T, gamma=None, lag=1):
    """One deterministic instance; timings and floating objectives are diagnostics only."""
    import scipy
    from scipy.sparse import csr_matrix

    if type(d) is not int or d < 3 or type(T) is not int or T < 2:
        raise ValueError("require d >= 3, T >= 2")
    if type(lag) is not int or not 0 <= lag < T:
        raise ValueError("require 0 <= lag < T")
    m = region_width(d)
    G = m*(T-1)//2 if gamma is None else gamma
    if type(G) is not int or not 1 <= G <= d*(T-1):
        raise ValueError("require 1 <= gamma <= d*(T-1)")

    methods = {}
    for name, length in (("static", 0), ("adr", T-1), ("lag_adr", lag)):
        cert = _affine_certificate(d, T, m, G, length)
        cert["lp"] = _affine_lp(d, T, m, G, length, cert)
        methods[name] = cert
    weights = _lift_weights(d, T, m)
    lifted = _lift_certificate(weights, G)
    started = perf_counter()
    A = csr_matrix([[1]*len(weights)])
    lifted["lp"] = _solve([-w for w in weights], A, [G], (0, 1), -1, lifted, started)
    methods["lifted_adr"] = lifted

    raw = T*(T-1)//2
    dims = {"shock_per_date": d, "effective_shock_dates": T-1, "joint_uncertainty": d*(T-1),
            "routed_prefix_rank": d, "dense_witness_running_state": d, "orders_per_delivery": 2*d,
            "raw_adr_slope_slots": 2*d*d*raw, "dense_witness_raw_support": 2*d*m*raw,
            "necessary_raw_support_at_least": 2*d*m*sum(t for t in range(1,T) if m*t > G),
            "lift_features_per_delivery": d, "affine_row_orbits_per_date": 1,
            "analytic_visible_slope_groups_per_row": 1}
    sparse, dense = methods["lag_adr"], methods["adr"]
    gap = _interval(F(sparse["L"])-F(dense["U"]), F(sparse["U"])-F(dense["L"]),
                    "ldr_sparsity", "exact_rational", "same-instance interval subtraction")
    class_gap = _interval(F(dense["L"])-F(lifted["U"]), F(dense["U"])-F(lifted["L"]),
                          "policy_class_exactness", "exact_rational", "same-instance interval subtraction")
    # Product of site projections (NOT the same uncertainty set): each site can
    # privately spend all G units on its m neighbors, earliest dates first.
    # Then |v_it|=M_t for every t simultaneously at every site.
    product = (d*(d+1)//2) * sum(min(G, m*t) for t in range(1, T))
    if product < F(lifted["U"]):
        raise ArithmeticError("product-of-projections upper bound violated")
    return {"family": "shared_signed_budget_cyclic_perishable_inventory_v1", "d": d, "T": T,
            "product_of_site_projections_control": {"same_instance": False,
                "analytic_lifted_value": str(product),
                "excess_over_joint_lifted": str(product-F(lifted["U"]))},
            "m": m, "gamma": G, "lag": lag, "scipy": scipy.__version__, "dimensions": dims,
            "methods": methods, "sparsification_gap_lag_minus_dense": gap,
            "policy_class_gap_adr_minus_lifted": class_gap}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--d", type=int, nargs="+", default=D_GRID)
    parser.add_argument("--T", type=int, nargs="+", default=T_GRID)
    parser.add_argument("--gamma", type=int, help="shared space-time budget (default: floor(m*(T-1)/2))")
    parser.add_argument("--lag", type=int, default=1)
    args = parser.parse_args(argv)
    for d in args.d:
        for T in args.T:
            print(json.dumps(benchmark(d, T, args.gamma, args.lag), sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
