#!/usr/bin/env python3
"""Exact rational LP + SymPy checker for Counterexample P5-causal-local-affine-gap.

Refutes the naive 3-stage causal extension of Dai & Ho (2026, arXiv:2608.22999 Thm. 2):
  "Simplicity of the full 3-stage support polytope U implies existence of a causal
   (non-anticipative) locally affine feasible policy whenever the problem is globally
   causally feasible."

Minimal 3-stage fixed-recourse witness on the 2D l1-diamond
    U = {(xi_1, xi_2) in R^2 : |xi_1| + |xi_2| <= 1}:
  - Stage 1 (observes xi_1 only): y_1(xi_1) in R
  - Stage 2 (observes xi_1, xi_2): y_2(xi_1, xi_2) in R
  - 5 fixed-recourse linear inequalities:
      (1) -y_1       <= 1 - 2*xi_1 - xi_2
      (2) -y_1       <= 1 + 2*xi_1 + xi_2
      (3) -y_2       <= -xi_2
      (4) -y_2       <=  xi_2
      (5)  y_1 + y_2 <=  1

Certified facts (zero floating-point error, zero `assert` statements, safe on read-only FS):
  1. U is a simple 2D polytope: all 4 vertices v_T=(0,1), v_B=(0,-1), v_R=(1,0), v_L=(-1,0)
     have degree 2 = dim(U), so Dai-Ho's 2-stage local affine feasibility holds globally.
  2. Global 3-stage causal feasibility holds via (y_1*(xi_1), y_2*(xi_1, xi_2)) = (|xi_1|, |xi_2|).
  3. Individual-vertex causal local affine feasibility holds on radius-1/2 neighborhoods of
     ALL 4 vertices: v_T uses (xi_1, xi_2), v_B uses (-xi_1, -xi_2), v_R uses (xi_1, 1-xi_1),
     v_L uses (-xi_1, 1+xi_1).
  4. NO causal locally affine feasible policy exists around the shared stage-1 history xi_1 = 0:
     v_T = (0, 1) uniquely pins intercept a = 0 and slope b = +1 on every neighborhood, while
     v_B = (0, -1) uniquely pins a = 0 and slope b = -1, giving an exact rational LP infeasibility
     for every radius delta > 0 and symbolic contradiction b_T - b_B = 2 != 0.

Behaves identically under `python3 -B` and `python3 -B -O`.
"""
from __future__ import annotations

import json
import pathlib
import sys
from fractions import Fraction
from typing import Any

import sympy as sp

REPO_ROOT = pathlib.Path(__file__).resolve().parents[4]
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from verification.oracles.exact_lp import solve_exact_lp  # noqa: E402


def _require(cond: bool, msg: str) -> None:
    if not cond:
        raise RuntimeError(f"P5 causal local affine counterexample check failed: {msg}")


def _verify_simple_diamond() -> dict[str, Any]:
    """Verify via exact rational linear algebra that U = {|xi1| + |xi2| <= 1} is simple."""
    # Halfspaces: a1*xi1 + a2*xi2 <= 1
    facets = [
        (Fraction(1), Fraction(1), Fraction(1)),
        (Fraction(1), Fraction(-1), Fraction(1)),
        (Fraction(-1), Fraction(1), Fraction(1)),
        (Fraction(-1), Fraction(-1), Fraction(1)),
    ]
    vertices: list[tuple[Fraction, Fraction]] = []
    for i in range(len(facets)):
        for j in range(i + 1, len(facets)):
            a1, b1, c1 = facets[i]
            a2, b2, c2 = facets[j]
            det = a1 * b2 - a2 * b1
            if det == 0:
                continue
            x1 = (c1 * b2 - c2 * b1) / det
            x2 = (a1 * c2 - a2 * c1) / det
            if all(fa * x1 + fb * x2 <= fc for fa, fb, fc in facets):
                pt = (x1, x2)
                if pt not in vertices:
                    vertices.append(pt)
    vertices.sort()
    expected_verts = [
        (Fraction(-1), Fraction(0)),
        (Fraction(0), Fraction(-1)),
        (Fraction(0), Fraction(1)),
        (Fraction(1), Fraction(0)),
    ]
    _require(vertices == expected_verts, f"Unexpected diamond vertices: {vertices}")

    degrees: dict[str, int] = {}
    for v in vertices:
        active = sum(1 for fa, fb, fc in facets if fa * v[0] + fb * v[1] == fc)
        _require(active == 2, f"Vertex {v} has active facet count {active} != 2")
        degrees[f"({v[0]},{v[1]})"] = active

    # Verify two distinct vertices share stage-1 history xi_1 = 0
    shared_xi1 = [v for v in vertices if v[0] == 0]
    _require(len(shared_xi1) == 2, f"Expected 2 vertices at xi_1=0, got {shared_xi1}")
    return {
        "dimension": 2,
        "vertex_count": len(vertices),
        "facet_count": len(facets),
        "vertex_degrees": degrees,
        "is_simple": True,
        "shared_stage1_history": "0",
        "shared_stage1_vertices": [[str(v[0]), str(v[1])] for v in shared_xi1],
    }


def _check_constraints(
    xi1: Fraction, xi2: Fraction, y1: Fraction, y2: Fraction
) -> list[Fraction]:
    """Return slacks (must all be <= 0) for the 5 fixed-recourse inequalities."""
    return [
        -y1 - (Fraction(1) - Fraction(2) * xi1 - xi2),
        -y1 - (Fraction(1) + Fraction(2) * xi1 + xi2),
        -y2 - (-xi2),
        -y2 - xi2,
        (y1 + y2) - Fraction(1),
    ]


def _verify_vertex_local_affine_lp() -> dict[str, Any]:
    """Certify per-vertex causal local affine feasibility via exact rational LP on each star."""
    # Each vertex neighborhood is a triangle (local simplex) inside U with radius 1/2:
    #   v_T = (0, 1):  conv{(0, 1), (1/2, 1/2), (-1/2, 1/2)}
    #   v_B = (0, -1): conv{(0, -1), (1/2, -1/2), (-1/2, -1/2)}
    #   v_R = (1, 0):  conv{(1, 0), (0, 1), (0, -1)}
    #   v_L = (-1, 0): conv{(-1, 0), (0, 1), (0, -1)}
    patches: dict[str, list[tuple[Fraction, Fraction]]] = {
        "v_T": [
            (Fraction(0), Fraction(1)),
            (Fraction(1, 2), Fraction(1, 2)),
            (Fraction(-1, 2), Fraction(1, 2)),
        ],
        "v_B": [
            (Fraction(0), Fraction(-1)),
            (Fraction(1, 2), Fraction(-1, 2)),
            (Fraction(-1, 2), Fraction(-1, 2)),
        ],
        "v_R": [
            (Fraction(1), Fraction(0)),
            (Fraction(0), Fraction(1)),
            (Fraction(0), Fraction(-1)),
        ],
        "v_L": [
            (Fraction(-1), Fraction(0)),
            (Fraction(0), Fraction(1)),
            (Fraction(0), Fraction(-1)),
        ],
    }
    # Variables: [a1, b1, a2, c21, c22] for causal affine y1(xi1)=a1+b1*xi1, y2=a2+c21*xi1+c22*xi2
    # Since constraints are linear in (xi1, xi2, y1, y2), feasibility on the 3 triangle vertices
    # implies feasibility on the entire convex triangle neighborhood!
    summary: dict[str, Any] = {}
    for name, pts in patches.items():
        A_ub: list[list[Fraction]] = []
        b_ub: list[Fraction] = []
        for x1, x2 in pts:
            # (1) -(a1 + b1*x1) <= 1 - 2*x1 - x2
            A_ub.append([Fraction(-1), -x1, Fraction(0), Fraction(0), Fraction(0)])
            b_ub.append(Fraction(1) - Fraction(2) * x1 - x2)
            # (2) -(a1 + b1*x1) <= 1 + 2*x1 + x2
            A_ub.append([Fraction(-1), -x1, Fraction(0), Fraction(0), Fraction(0)])
            b_ub.append(Fraction(1) + Fraction(2) * x1 + x2)
            # (3) -(a2 + c21*x1 + c22*x2) <= -x2
            A_ub.append([Fraction(0), Fraction(0), Fraction(-1), -x1, -x2])
            b_ub.append(-x2)
            # (4) -(a2 + c21*x1 + c22*x2) <= x2
            A_ub.append([Fraction(0), Fraction(0), Fraction(-1), -x1, -x2])
            b_ub.append(x2)
            # (5) (a1 + b1*x1) + (a2 + c21*x1 + c22*x2) <= 1
            A_ub.append([Fraction(1), x1, Fraction(1), x1, x2])
            b_ub.append(Fraction(1))

        # Minimize and maximize slope b1 to prove exact slope pinning at v_T and v_B
        res_min = solve_exact_lp(
            [Fraction(0), Fraction(1), Fraction(0), Fraction(0), Fraction(0)],
            A_ub=A_ub,
            b_ub=b_ub,
            free_vars=[0, 1, 2, 3, 4],
        )
        res_max = solve_exact_lp(
            [Fraction(0), Fraction(-1), Fraction(0), Fraction(0), Fraction(0)],
            A_ub=A_ub,
            b_ub=b_ub,
            free_vars=[0, 1, 2, 3, 4],
        )
        _require(
            res_min.status == "optimal" and res_max.status == "optimal"
            and res_min.objective is not None and res_max.objective is not None
            and res_min.x is not None,
            f"Patch {name} local affine LP failed",
        )
        b_min = res_min.objective
        b_max = -res_max.objective
        a1, b1, a2, c21, c22 = res_min.x
        for x1, x2 in pts:
            slacks = _check_constraints(x1, x2, a1 + b1 * x1, a2 + c21 * x1 + c22 * x2)
            _require(all(s <= 0 for s in slacks), f"Patch {name} replay failed at {(x1, x2)}")
        summary[name] = {
            "feasible": True,
            "stage1_intercept": str(a1),
            "stage1_slope_interval": [str(b_min), str(b_max)],
            "witness_policy": {
                "a1": str(a1),
                "b1": str(b1),
                "a2": str(a2),
                "c21": str(c21),
                "c22": str(c22),
            },
        }

    _require(
        summary["v_T"]["stage1_slope_interval"] == ["1", "1"],
        f"Expected v_T slope uniquely pinned to +1, got {summary['v_T']}",
    )
    _require(
        summary["v_B"]["stage1_slope_interval"] == ["-1", "-1"],
        f"Expected v_B slope uniquely pinned to -1, got {summary['v_B']}",
    )
    return summary


def _verify_gluing_infeasibility_lp() -> list[dict[str, Any]]:
    """Certify via exact rational LP that NO shared affine y1(xi1)=a+b*xi1 glues v_T and v_B."""
    # Even allowing COMPLETELY ARBITRARY (unrestricted nonlinear!) stage-2 recourse y2_k
    # at each test point (xi1_k, xi2_k), the shared affine stage-1 rule is INFEASIBLE
    # for every radius delta in (0, 1].
    radii = [Fraction(1, 2), Fraction(1, 4), Fraction(1, 10), Fraction(1, 100)]
    results: list[dict[str, Any]] = []
    for delta in radii:
        pts = [
            (Fraction(0), Fraction(1)),
            (delta, Fraction(1) - delta),
            (Fraction(0), Fraction(-1)),
            (-delta, Fraction(-1) + delta),
        ]
        # Variables: [a, b, y2_0, y2_1, y2_2, y2_3]
        n_vars = 2 + len(pts)
        A_ub: list[list[Fraction]] = []
        b_ub: list[Fraction] = []
        for idx_pt, (x1, x2) in enumerate(pts):
            y2_col = 2 + idx_pt
            # (1) -(a + b*x1) <= 1 - 2*x1 - x2
            r1 = [Fraction(0)] * n_vars
            r1[0] = Fraction(-1)
            r1[1] = -x1
            A_ub.append(r1)
            b_ub.append(Fraction(1) - Fraction(2) * x1 - x2)
            # (2) -(a + b*x1) <= 1 + 2*x1 + x2
            r2 = [Fraction(0)] * n_vars
            r2[0] = Fraction(-1)
            r2[1] = -x1
            A_ub.append(r2)
            b_ub.append(Fraction(1) + Fraction(2) * x1 + x2)
            # (3) -y2 <= -x2
            r3 = [Fraction(0)] * n_vars
            r3[y2_col] = Fraction(-1)
            A_ub.append(r3)
            b_ub.append(-x2)
            # (4) -y2 <= x2
            r4 = [Fraction(0)] * n_vars
            r4[y2_col] = Fraction(-1)
            A_ub.append(r4)
            b_ub.append(x2)
            # (5) a + b*x1 + y2 <= 1
            r5 = [Fraction(0)] * n_vars
            r5[0] = Fraction(1)
            r5[1] = x1
            r5[y2_col] = Fraction(1)
            A_ub.append(r5)
            b_ub.append(Fraction(1))

        # Test feasibility of exact rational LP (minimize 0)
        res = solve_exact_lp(
            [Fraction(0)] * n_vars,
            A_ub=A_ub,
            b_ub=b_ub,
            free_vars=list(range(n_vars)),
        )
        _require(
            res.status == "infeasible",
            f"Expected infeasible causal gluing at delta={delta}, got {res.status}",
        )
        results.append({"delta": str(delta), "causal_gluing_lp_status": res.status})
    return results


def _verify_sympy_symbolic_proof() -> dict[str, Any]:
    """Symbolically certify (a) global causal feasibility and (b) universal gluing obstruction."""
    xi1, xi2 = sp.symbols("xi1 xi2", real=True)
    a, b = sp.symbols("a b", real=True)
    delta = sp.symbols("delta", positive=True)

    # 1. Global causal policy y1 = |xi1|, y2 = |xi2| on all 4 quadrants of U:
    #    Check algebraic identities for each sign quadrant (s1, s2) in {+1, -1}^2 where
    #    u1 = s1*xi1 >= 0, u2 = s2*xi2 >= 0, u1 + u2 <= 1:
    u1, u2 = sp.symbols("u1 u2", nonnegative=True)
    quadrant_checks = 0
    for s1 in (1, -1):
        for s2 in (1, -1):
            x1 = s1 * u1
            x2 = s2 * u2
            y1 = u1
            y2 = u2
            # Slack for (1): y1 - (2*x1 + x2 - 1) = (1 - u1 - u2) + (1 - s1)*2*u1 + (1 - s2)*u2 >= 0
            e1 = sp.simplify(y1 - (2 * x1 + x2 - 1) - (1 - u1 - u2))
            # Slack for (2): y1 - (-2*x1 - x2 - 1) = (1 - u1 - u2) + (1 + s1)*2*u1 + (1 + s2)*u2 >= 0
            e2 = sp.simplify(y1 - (-2 * x1 - x2 - 1) - (1 - u1 - u2))
            # Both e1, e2 must be nonnegative linear combinations of u1, u2
            for expr in (e1, e2):
                poly = sp.Poly(expr, u1, u2)
                coeffs = poly.coeffs()
                _require(all(c >= 0 for c in coeffs), f"Negative quadrant slack coeff: {expr}")
            _require(sp.simplify(y2 - x2) in (0, 2 * u2), "Constraint (3) failed")
            _require(sp.simplify(y2 + x2) in (0, 2 * u2), "Constraint (4) failed")
            _require(sp.simplify(1 - (y1 + y2) - (1 - u1 - u2)) == 0, "Constraint (5) failed")
            quadrant_checks += 1

    # 2. Universal symbolic slope obstruction for arbitrary delta > 0:
    #    At v_T = (0, 1): 0 <= a <= 0 => a = 0
    #    At p_T = (delta, 1 - delta): delta <= a + b*delta <= delta
    #    At p_B = (-delta, -1 + delta): delta <= a - b*delta <= delta
    lo_T = sp.simplify(2 * delta + (1 - delta) - 1)
    hi_T = sp.simplify(1 - (1 - delta))
    lo_B = sp.simplify(-2 * (-delta) - (-1 + delta) - 1)
    hi_B = sp.simplify(1 + (-1 + delta))
    _require(lo_T == delta and hi_T == delta, f"Unexpected p_T bounds: {lo_T}, {hi_T}")
    _require(lo_B == delta and hi_B == delta, f"Unexpected p_B bounds: {lo_B}, {hi_B}")

    sol_T = sp.solve([sp.Eq(a, 0), sp.Eq(a + b * delta, delta)], [a, b], dict=True)
    sol_B = sp.solve([sp.Eq(a, 0), sp.Eq(a - b * delta, delta)], [a, b], dict=True)
    _require(len(sol_T) == 1 and sol_T[0][b] == 1, f"Unexpected sol_T: {sol_T}")
    _require(len(sol_B) == 1 and sol_B[0][b] == -1, f"Unexpected sol_B: {sol_B}")
    slope_gap = sp.simplify(sol_T[0][b] - sol_B[0][b])
    _require(slope_gap == 2, f"Unexpected slope gap: {slope_gap}")

    return {
        "global_causal_policy": {"y1": "|xi1|", "y2": "|xi2|"},
        "quadrants_certified": quadrant_checks,
        "pinned_slope_v_T": str(sol_T[0][b]),
        "pinned_slope_v_B": str(sol_B[0][b]),
        "slope_incompatibility_gap": str(slope_gap),
    }


def _verify_simplex_product_positive_control() -> dict[str, Any]:
    """Positive control: on product of simplices [0,1]x[0,1], shared-xi1 vertices DO glue."""
    # Vertices sharing xi_1 = 0 are (0, 0) and (0, 1).
    # Global feasible policy on [0,1]^2 for the same linear constraints with scaled RHS:
    #   y1 >= xi1, y2 >= xi2, y1 + y2 <= 2
    # Wait: test a nontrivial problem with vertex targets at (0,0),(1,0),(0,1),(1,1):
    #   y1(0)=0, y1(1)=1 => shared affine y1(xi1) = xi1 glues cleanly across BOTH (0,0) and (0,1)!
    pts = [
        (Fraction(0), Fraction(0)),
        (Fraction(1), Fraction(0)),
        (Fraction(0), Fraction(1)),
        (Fraction(1), Fraction(1)),
    ]
    # Constraints: y1 >= xi1, y2 >= xi2, y1 + y2 <= 2
    # Local corner simplex at (0,0): conv{(0,0),(1,0),(0,1)}
    # Local corner simplex at (0,1): conv{(0,1),(1,1),(0,0)}
    # Shared stage-1 rule y1(xi1) = a1 + b1*xi1, plus local affine y2^A and y2^B:
    # Vars: [a1, b1, a2A, c1A, c2A, a2B, c1B, c2B]
    A_ub: list[list[Fraction]] = []
    b_ub: list[Fraction] = []
    patches = [
        (0, [(Fraction(0), Fraction(0)), (Fraction(1), Fraction(0)), (Fraction(0), Fraction(1))]),
        (1, [(Fraction(0), Fraction(1)), (Fraction(1), Fraction(1)), (Fraction(0), Fraction(0))]),
    ]
    for p_idx, p_verts in patches:
        off = 2 + 3 * p_idx
        for x1, x2 in p_verts:
            # -y1 <= -x1
            r1 = [Fraction(0)] * 8
            r1[0] = Fraction(-1)
            r1[1] = -x1
            A_ub.append(r1)
            b_ub.append(-x1)
            # -y2 <= -x2
            r2 = [Fraction(0)] * 8
            r2[off] = Fraction(-1)
            r2[off + 1] = -x1
            r2[off + 2] = -x2
            A_ub.append(r2)
            b_ub.append(-x2)
            # y1 + y2 <= 2
            r3 = [Fraction(0)] * 8
            r3[0] = Fraction(1)
            r3[1] = x1
            r3[off] = Fraction(1)
            r3[off + 1] = x1
            r3[off + 2] = x2
            A_ub.append(r3)
            b_ub.append(Fraction(2))
    res = solve_exact_lp([Fraction(0)] * 8, A_ub=A_ub, b_ub=b_ub, free_vars=list(range(8)))
    _require(res.status == "optimal" and res.x is not None, "Simplex product positive control failed")
    return {
        "support": "[0,1] x [0,1]",
        "shared_stage1_vertices": [["0", "0"], ["0", "1"]],
        "causal_gluing_lp_status": res.status,
        "shared_stage1_rule": {"a1": str(res.x[0]), "b1": str(res.x[1])},
    }


def check() -> dict[str, Any]:
    geometry = _verify_simple_diamond()
    local_patches = _verify_vertex_local_affine_lp()
    gluing_infeas = _verify_gluing_infeasibility_lp()
    sympy_cert = _verify_sympy_symbolic_proof()
    positive_ctrl = _verify_simplex_product_positive_control()
    return {
        "counterexample_id": "P5-causal-local-affine-gap",
        "target_frontier": "P5-dai-ho-3stage-causal-local-affine",
        "verdict": "REFUTED",
        "support_geometry": geometry,
        "per_vertex_causal_local_affine": local_patches,
        "causal_gluing_infeasibility": gluing_infeas,
        "sympy_certificate": sympy_cert,
        "simplex_product_positive_control": positive_ctrl,
    }


def main() -> None:
    print(json.dumps(check(), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
