"""Exact integration, adversarial, and determinism tests for Program B (P5, P6, P7, H-O8-1)."""

from __future__ import annotations

import csv
import io
import json
import subprocess
import sys
from fractions import Fraction as F
from pathlib import Path

import pytest

from domains.ogu_aro import OguAroDomainAdapter
from domains.ogu_aro.program_b import p6_ldr_sparsity as p6
from domains.ogu_aro.program_b import p7_causal_lifting as p7
from engine.certificates import verify_certificate

ROOT = Path(__file__).resolve().parents[3]
P5_CHECKER = ROOT / "research/counterexamples/P5-causal-local-affine-gap/checks/check_p5_causal_gluing.py"
P5_RESULTS = ROOT / "research/counterexamples/P5-causal-local-affine-gap/results.json"
P6_CSV = ROOT / "domains/ogu_aro/program_b/p6_sparsity_phase.csv"
P7_CSV = ROOT / "domains/ogu_aro/program_b/p7_lifting_phase.csv"


def _run_py(script_or_mod: list[str], *, optimize: bool = False) -> bytes:
    flags = ["-B", "-O"] if optimize else ["-B"]
    return subprocess.check_output([sys.executable, *flags, *script_or_mod], cwd=ROOT)


# ---------------------------------------------------------------------------
# P5: 3-Stage Causal Local Affine Feasibility & Projection Gluing
# ---------------------------------------------------------------------------


def test_p5_counterexample_graveyard_and_projection_gluing():
    adapter = OguAroDomainAdapter()
    witness_ids = {w["id"] for w in adapter.list_graveyard_witnesses()}
    assert "P5-causal-local-affine-gap" in witness_ids

    lean_decls = set(adapter.list_verified_lean_decls())
    expected_p5_decls = {
        "AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_of_product_or_simplex_projection",
        "AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_on_simplex_product",
        "AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_of_fiber_retraction",
        "AroProofs.BridgeP5CausalLocalAffine.exists_simple_support_causal_local_affine_gap",
    }
    assert expected_p5_decls.issubset(lean_decls)

    out_b = _run_py([str(P5_CHECKER)], optimize=False)
    out_bo = _run_py([str(P5_CHECKER)], optimize=True)
    assert out_b == out_bo

    payload = json.loads(out_b.decode("utf-8"))
    recorded = json.loads(P5_RESULTS.read_text(encoding="utf-8"))
    assert payload == recorded
    assert payload["verdict"] == "REFUTED"
    assert payload["support_geometry"]["is_simple"] is True
    assert payload["sympy_certificate"]["quadrants_certified"] == 4
    assert payload["sympy_certificate"]["pinned_slope_v_T"] == "1"
    assert payload["sympy_certificate"]["pinned_slope_v_B"] == "-1"
    assert all(v["feasible"] is True for v in payload["per_vertex_causal_local_affine"].values())
    assert all(
        row["causal_gluing_lp_status"] == "infeasible"
        for row in payload["causal_gluing_infeasibility"]
    )
    assert payload["simplex_product_positive_control"]["causal_gluing_lp_status"] == "optimal"


# ---------------------------------------------------------------------------
# P6: Lu-Sturt LDR Sparsity Dichotomy & Two-Gap Separation
# ---------------------------------------------------------------------------


def test_p6_sparsity_dichotomy_and_entry_necessity():
    # 1. Structural O(T)-sparse subclass (c <= h): 1-lag Markov base-stock LDR is globally exact
    for T in (3, 4, 5, 6, 8, 10, 12):
        inst = p6.BudgetInventoryInstance(
            horizon=T,
            k_budget_cut=T // 2,
            production_cost=F(1),
            holding_cost=F(1),
        )
        rep = p6.certify_gap_separation(inst, include_full_tradeoff=(T <= 4))
        assert verify_certificate(rep.aro.certificate).valid
        assert verify_certificate(rep.dense_ldr.certificate).valid
        assert verify_certificate(rep.sparse_1lag_ldr.certificate).valid
        assert rep.aro.value == F(T + 1)
        assert rep.dense_ldr.value == F(T + 1)
        assert rep.sparse_1lag_ldr.value == F(T + 1)
        assert rep.policy_class_suboptimality == 0
        assert rep.sparsification_gap_1lag == 0
        assert rep.dense_ldr.slope_nnz == T - 1
        assert rep.sparse_1lag_ldr.slope_nnz == T - 1

    # 2. Dense Omega(T^2) lower-bound regime (c > h): strict two-gap separation & entry necessity
    expected_dense = {
        3: (F(22), F(22), F(91, 4), 3),
        4: (F(23), F(308, 13), F(1271, 52), 6),
        5: (F(33), F(438, 13), F(3246, 91), 9),
        6: (F(34), F(6895, 193), F(17231, 455), 14),
        8: (F(45), F(50742, 1061), F(495081, 9520), 25),
    }
    for T, (exp_aro, exp_ldr, exp_1lag, exp_nnz) in expected_dense.items():
        inst = p6.BudgetInventoryInstance(
            horizon=T,
            k_budget_cut=T // 2,
            production_cost=F(10),
            holding_cost=F(1),
        )
        rep = p6.certify_gap_separation(inst, include_full_tradeoff=(T <= 5))
        assert verify_certificate(rep.aro.certificate).valid
        assert verify_certificate(rep.dense_ldr.certificate).valid
        assert verify_certificate(rep.sparse_1lag_ldr.certificate).valid
        assert rep.dense_ldr.certificate.taxonomy == "policy_class_exactness"
        assert rep.sparse_1lag_ldr.certificate.taxonomy == "ldr_sparsity"
        assert rep.aro.value == exp_aro
        assert rep.dense_ldr.value == exp_ldr
        assert rep.sparse_1lag_ldr.value == exp_1lag
        assert rep.dense_ldr.slope_nnz == exp_nnz == inst.canonical_dense_support_size
        assert rep.sparsification_gap_certified_positive is True
        if T == 3:
            # Strict separation witness: zero policy-class suboptimality, strictly positive sparsification gap!
            assert rep.policy_class_suboptimality == 0
            assert rep.policy_gap_certified_positive is False
            assert rep.sparsification_gap_1lag == F(3, 4)
        else:
            assert rep.policy_class_suboptimality > 0
            assert rep.policy_gap_certified_positive is True
            assert rep.sparsification_gap_1lag > 0

    # Exact knockout proof that EVERY entry of S*(T, k) is strictly necessary for T in {3, 4, 5}
    for T, exp_nec in ((3, 3), (4, 6), (5, 9)):
        inst = p6.BudgetInventoryInstance(
            horizon=T,
            k_budget_cut=T // 2,
            production_cost=F(10),
            holding_cost=F(1),
        )
        nec = p6.certify_entry_necessity(inst)
        assert nec["strictly_necessary_count"] == exp_nec == nec["canonical_support_size"]
        for entry in nec["necessary_entries"]:
            assert F(entry["strict_loss"]) > 0

    # Non-unit demand box: raw nonnegativity permits negative normalized increments.
    # For this exact input the terminal buffer refutes the parent's dense 2046/13.
    inst_scaled = p6.BudgetInventoryInstance(
        horizon=4,
        k_budget_cut=2,
        production_cost=F(10),
        holding_cost=F(1),
        d_lo=(F(2), F(3), F(1), F(5)),
        d_hi=(F(4), F(5), F(3), F(7)),
    )
    rep_scaled = p6.certify_gap_separation(inst_scaled, include_full_tradeoff=False)
    assert rep_scaled.aro.value == F(156)
    assert rep_scaled.dense_ldr.value == rep_scaled.aro.value < F(2046, 13)
    assert rep_scaled.sparse_1lag_ldr.value == F(4131, 26)
    assert rep_scaled.policy_class_suboptimality == 0
    assert rep_scaled.sparsification_gap_1lag == F(75, 26)


def test_p6_phase_csv_integrity_and_high_horizon_certification():
    csv_text = P6_CSV.read_text(encoding="utf-8")
    rows = list(csv.DictReader(io.StringIO(csv_text)))
    assert len(rows) == 14  # 7 horizons x 2 regimes
    horizons_dense = [int(r["T"]) for r in rows if r["regime"] == "dense_omega_t2"]
    assert horizons_dense == [3, 4, 5, 6, 8, 10, 12]

    # Live-verify T = 10 dense LDR + ARO + 1-lag exact rational values match CSV
    inst10 = p6.BudgetInventoryInstance(horizon=10, k_budget_cut=5, production_cost=F(10), holding_cost=F(1))
    rep10 = p6.certify_gap_separation(inst10, include_full_tradeoff=False)
    row10 = next(r for r in rows if r["regime"] == "dense_omega_t2" and int(r["T"]) == 10)
    assert F(row10["V_ARO_L"]) == F(row10["V_ARO_U"]) == rep10.aro.value == F(56)
    assert F(row10["V_LDR_L"]) == F(row10["V_LDR_U"]) == rep10.dense_ldr.value == F(3421925, 57181)
    assert F(row10["V_1lag_L"]) == F(row10["V_1lag_U"]) == rep10.sparse_1lag_ldr.value == F(65)
    assert int(row10["dense_slope_nnz"]) == 39 == inst10.canonical_dense_support_size

    # Verify T = 12 row monotonicity & exact canonical Omega(T^2) support scaling
    row12 = next(r for r in rows if r["regime"] == "dense_omega_t2" and int(r["T"]) == 12)
    assert F(row12["V_ARO_L"]) == F(row12["V_ARO_U"]) == F(67)
    assert F(row12["V_LDR_L"]) == F(row12["V_LDR_U"]) == F(6092332, 84937)
    assert F(row12["V_1lag_L"]) == F(row12["V_1lag_U"]) == F(76)
    assert int(row12["dense_slope_nnz"]) == 56
    assert F(row12["policy_class_suboptimality"]) == F(401553, 84937)
    assert F(row12["sparsification_gap_1lag"]) == F(362880, 84937)


# ---------------------------------------------------------------------------
# P7: Convergent Causal Lifting Hierarchy [L_m, U_m] & Breakpoint O(1/K) Rate
# ---------------------------------------------------------------------------


def test_p7_lifting_hierarchy_monotone_convergence_and_separation():
    lean_decls = set(OguAroDomainAdapter().list_verified_lean_decls())
    expected_p7_decls = {
        "AroProofs.BridgeP7CausalLiftingO8.nested_lifted_adr_hierarchy_monotone",
        "AroProofs.BridgeP7CausalLiftingO8.nested_grid_relaxation_lower_bounds_monotone",
        "AroProofs.BridgeP7CausalLiftingO8.breakpoint_hinge_lifting_error_bound_and_convergence",
        "AroProofs.BridgeP7CausalLiftingO8.kuhn_pwa_exact_on_box_nd",
    }
    assert expected_p7_decls.issubset(lean_decls)

    expected_u_by_name = {
        "bridge_1d_integrator": (F(4), F(2), F(2), F(2), F(2)),
        "bridge_2d_rank1": (F(8), F(8), F(8), F(6), F(6)),
        "bridge_2d_fullrank_shear": (F(7), F(6), F(6), F(5), F(5)),
        "bridge_3d_rank1": (F(12), F(12), F(12), F(12), F(10)),
        "cross_polytope_l1_d2": (F(2), F(2), F(1), F(1), F(1)),
        "cross_polytope_l1_d3": (F(3), F(3), F(1), F(1), F(1)),
        "cross_polytope_l1_d4": (F(4), F(4), F(1), F(1), F(1)),
    }

    for inst in p7.default_p7_instances():
        rep = p7.certify_lifting_hierarchy(inst)
        assert verify_certificate(rep.aro_certificate).valid
        assert len(rep.levels) == 5
        us = tuple(lvl.upper_bound for lvl in rep.levels)
        ls = tuple(lvl.lower_bound for lvl in rep.levels)
        assert us == expected_u_by_name[inst.name]
        # Monotone convergence: L_0 <= ... <= L_4 == V* == U_4 <= ... <= U_0
        for m in range(4):
            assert ls[m] <= ls[m + 1] <= rep.v_aro_exact
            assert rep.v_aro_exact <= us[m + 1] <= us[m]
        assert ls[-1] == rep.v_aro_exact == us[-1]
        for lvl in rep.levels:
            assert verify_certificate(lvl.hierarchy_certificate).valid
            assert verify_certificate(lvl.class_exact_certificate).valid
            assert lvl.class_exact_certificate.lower_bound == lvl.upper_bound
            assert lvl.class_exact_certificate.upper_bound == lvl.upper_bound

    # Explicit 3D Level-3 vs Level-4 separation (pairwise diagonal hinges fail in 3D, Kuhn closes!)
    rep_3d = p7.certify_lifting_hierarchy(p7.make_bridge_rank1_instance(3))
    assert rep_3d.levels[3].upper_bound == F(12) > F(10) == rep_3d.levels[4].upper_bound


def test_p7_breakpoint_hinge_o_1_over_k_convergence():
    rows = p7.certify_breakpoint_hinge_convergence()
    by_k = {r.k_pieces: r for r in rows}
    # Dyadic refinements: exact O(1/K) rate 5 / (9 * K) <= 2 / K
    for K in (1, 2, 4, 8, 16):
        r = by_k[K]
        assert verify_certificate(r.certificate).valid
        assert r.lower_bound == F(1) - F(1, 3 * K)
        assert r.upper_bound == F(1) + F(2, 9 * K)
        assert r.two_sided_gap == F(5, 9 * K) <= r.lean_rate_bound
    # Strict monotone shrinking along dyadic chain
    dyadic = [by_k[K] for K in (1, 2, 4, 8, 16)]
    for a, b in zip(dyadic, dyadic[1:]):
        assert a.lower_bound < b.lower_bound < F(1) < b.upper_bound < a.upper_bound
    # Exact zero error at finite breakpoint alignment (kink = 1/3 on grid for K = 3, 6)
    for K in (3, 6):
        r = by_k[K]
        assert r.aligned_with_kink is True
        assert r.lower_bound == F(1) == r.upper_bound
        assert r.two_sided_gap == 0


# ---------------------------------------------------------------------------
# H-O8-1: Parametric Quantifier-Gap Identity & Multidimensional Suffix Coverage
# ---------------------------------------------------------------------------


def test_h_o8_1_parametric_quantifier_gap_and_suffix_coverage():
    lean_decls = set(OguAroDomainAdapter().list_verified_lean_decls())
    expected_o8_decls = {
        "AroProofs.BridgeP7CausalLiftingO8.parametric_1d_quantifier_gap_formula",
        "AroProofs.BridgeP7CausalLiftingO8.prefix_quantifier_gap_zero_of_suffix_coverage",
        "AroProofs.BridgeP7CausalLiftingO8.prefix_quantifier_gap_zero_nd_integrator",
    }
    assert expected_o8_decls.issubset(lean_decls)

    rows = p7.run_o8_parametric_sweep()
    assert len(rows) == 15 + 6
    for r in rows:
        assert verify_certificate(r.causal_certificate).valid
        assert verify_certificate(r.prefix_certificate).valid
        assert r.prefix_quantifier_gap == F(r.dim) * max(F(0), r.rho - r.umax)
        if r.umax >= r.rho:
            assert r.suffix_covers_z is True
            assert r.prefix_quantifier_gap == 0
            assert r.v_causal == r.v_prefix_mm == F(r.dim) * r.rho
            assert r.full_clairvoyance_gap == F(r.dim) * r.rho
        else:
            assert r.suffix_covers_z is False
            assert r.prefix_quantifier_gap == F(r.dim) * (r.rho - r.umax) > 0


def test_p7_phase_csv_replays_byte_identically_in_b_and_bo():
    expected = P7_CSV.read_bytes()
    out_b = _run_py(["-m", "domains.ogu_aro.program_b.p7_causal_lifting"], optimize=False)
    out_bo = _run_py(["-m", "domains.ogu_aro.program_b.p7_causal_lifting"], optimize=True)
    assert out_b == expected
    assert out_bo == expected
    assert len(expected.splitlines()) == 1 + 7 * 5 + 7 + 21


def test_p6_and_p7_input_validation_fails_closed():
    with pytest.raises(ValueError):
        p6.BudgetInventoryInstance(horizon=1, k_budget_cut=0)
    with pytest.raises(ValueError):
        p6.BudgetInventoryInstance(horizon=4, k_budget_cut=4)
    with pytest.raises(ValueError):
        p6.BudgetInventoryInstance(horizon=3, k_budget_cut=1, production_cost=F(0))
    with pytest.raises(ValueError):
        p7.make_bridge_rank1_instance(0)
    with pytest.raises(ValueError):
        p7.make_cross_polytope_chen_zhang_instance(0)
