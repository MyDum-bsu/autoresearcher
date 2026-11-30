"""Exact integration and adversarial controls for the Program A projection."""

import subprocess
import sys
from dataclasses import replace
from fractions import Fraction as F
from itertools import combinations, product
from pathlib import Path

import pytest

from domains.ogu_aro import OguAroDomainAdapter
from domains.ogu_aro.program_a.certified_scheduler import (
    AdaptivePolicy, ImpulseRegister, ScheduleProblem, optimize, verify_search,
)
from domains.ogu_aro.program_a.memory_tradeoff import MemoryProblem
from engine.certificates import verify_certificate
from verification.oracles.exact_lp import solve_exact_lp

ROOT = Path(__file__).resolve().parents[3]


def test_memory_packing_matches_controller():
    assert "P1-memory-merge-loss" in {
        w["id"] for w in OguAroDomainAdapter().list_graveyard_witnesses()
    }
    for t in (2, 3, 5, 10):
        p = MemoryProblem(t, F(2, 3), F(1, 5))
        for b in range(5):
            eps = t * F(2, 3) / 2**b
            assert p.min_bits(eps) == b
            assert p.loss(b) == eps
            assert p.min_bits(eps * F(99, 100)) == b + 1
            for sign in (-1, 1):
                theta = sign * F(2, 3)
                assert abs(t * theta - p.control(p.encode(theta, b), b)) == eps


def test_global_certificate_and_pruning():
    name = "AroProofs.BridgeO4SubmodularSubclass.diminishing_returns_of_nested_revelation"
    assert name in OguAroDomainAdapter().list_verified_lean_decls()
    weights = (F(1, 2), F(3), F(3, 4), F(2), F(1, 10))
    problem = ScheduleProblem((weights,))
    result = optimize(problem, 2)
    oracle = min(sum(w for t, w in enumerate(weights) if t not in r) for r in combinations(range(5), 2))
    assert verify_certificate(result.certificate).valid
    assert result.certificate.lower_bound == oracle == result.certificate.upper_bound
    assert set(result.schedule) == {1, 3}
    assert result.nodes < 10


def test_recursive_cover_packing_and_high_precision_boundary():
    p = MemoryProblem(5, F(3, 7), F(1, 11))
    for bits in range(5):
        n = 2**bits
        cert = p.certificate(bits)
        assert cert.lower_bound == cert.upper_bound == p.disturbance + p.loss(bits)
        grid = [p.packing_point(i, bits) for i in range(n+1)]
        assert (grid[0], grid[-1]) == (-p.radius, p.radius)
        assert min(b-a for a, b in combinations(grid, 2))*p.horizon == 2*p.loss(bits)
        for a, b in zip(grid, grid[1:]):
            for theta, w in product((a, (2*a+b)/3, b), (-p.disturbance, p.disturbance)):
                z = p.update(0, 0, theta, bits)
                for t in range(1, p.horizon):
                    z = p.update(t, z, 0, bits)
                assert 0 <= z < n
                assert abs(p.horizon*theta - p.control(z, bits) + w) <= cert.upper_bound
    assert p.min_bits(0) is None
    assert MemoryProblem(1, 0, 0).min_bits(0) == 0
    assert p.min_bits(p.horizon*p.radius / 2**100) == 100
    with pytest.raises(ValueError):
        p.min_bits(-1)
    with pytest.raises(ValueError):
        p.encode(1, 3)


def test_ltv_projection_against_original_dynamics():
    plant = ImpulseRegister((1, -2, F(1, 3), -3), (1, 2, -3, 4), (2, -1, -3, 2),
                            (2, 2, 1, 1), (1, 2, 1, 2), ((1, 1, 1, 1), (1, 0, 2, 1)))
    p = plant.project()
    assert p.rows == ((4, 2, 9, 4), (4, 0, 18, 4))
    for r in range(5):
        values = []
        for dates in combinations(range(4), r):
            every_corner = product(*[(-rho, rho) for rho in plant.noise_radius])
            hi = max(plant.replay(dates, w) for w in every_corner)
            assert p.value(dates) == hi
            values.append(hi)
        result = optimize(p, r)
        assert verify_search(p, r, result)
        assert result.certificate.lower_bound == min(values)
        assert AdaptivePolicy(p, r).certificate.upper_bound == min(values)
    with pytest.raises(ValueError):
        replace(plant, control_cap=(0, 0, 0, 0))
    with pytest.raises(ValueError):
        ScheduleProblem(((0.1,),))


def test_adaptive_schedule_is_pre_observation_and_pathwise():
    p = ScheduleProblem(((5, 1, 1, 1),))
    policy = AdaptivePolicy(p, 2)
    paths = {}
    for noise in product((-1, 0, 1), repeat=4):
        dates, cost = policy.trajectory(noise)
        assert len(dates) <= 2
        assert cost <= policy.certificate.upper_bound
        for t in range(4):
            key = (t, tuple((i, noise[i]) for i in dates if i < t))
            assert paths.setdefault(key, t in dates) == (t in dates)
    assert policy.trajectory((1, 0, 0, 0))[0] == (0, 1)
    assert policy.trajectory((-1, 0, 0, 0))[0] == (0, 3)


def test_synergy_and_forged_global_bound():
    def defect(p):
        return p.value((0,)) + p.value((1,)) - p.value(()) - p.value((0, 1))

    assert defect(ScheduleProblem(((1, 2),))) == 0
    p = ScheduleProblem(((1, 0), (0, 1)))
    assert defect(p) == 1
    result = optimize(p, 1)
    assert result.nodes > 1  # fractional root has a strict integrality gap
    assert verify_search(p, 1, result)
    assert not verify_search(p, 1, replace(result, leaves=result.leaves[1:]))
    assert not verify_search(p, 1, replace(result, leaves=(((), (F(1, 2), F(1, 2))),)))
    assert not verify_search(p, 1, replace(result, leaves=(((), (2.0, -1.0)),)))


def test_strict_diminishing_returns_on_scalar_capped_revelations():
    # Scalar terminal h = w0+w1, with a single final |u|<=1 after the
    # selected readings. Distinct observed cells get distinct LP variables.
    values = []
    box = tuple(product((-1, 1), repeat=2))
    for dates in ((), (0,), (1,), (0, 1)):
        cells = sorted({tuple(w[t] for t in dates) for w in box})
        rows, rhs = [], []
        for w in box:
            j = cells.index(tuple(w[t] for t in dates))
            for sign in (-1, 1):
                unit = [sign*int(i == j) for i in range(len(cells))]
                rows.extend(([*unit, 0], [*unit, -1]))
                rhs.extend((1, sign*sum(w)))
        lp = solve_exact_lp([0]*len(cells) + [1], A_ub=rows, b_ub=rhs,
                            free_vars=range(len(cells)))
        # Continuous-box upper witness: clip the observed sum to [-1,1].
        upper = 2 - len(dates) + max(0, len(dates)-1)
        assert lp.status == "optimal" and lp.objective == upper
        values.append(upper)
    empty, first, second, both = values
    assert first + second - empty - both == -1


def test_all_binary_three_date_two_row_plants():
    for data in product((0, 1), repeat=6):
        p = ScheduleProblem((data[:3], data[3:]))
        for r in range(4):
            oracle = min(
                max(sum(row[i] for i in range(3) if i not in s) for row in p.rows)
                for size in range(r+1) for s in combinations(range(3), size)
            )
            fixed = optimize(p, r)
            adaptive = AdaptivePolicy(p, r)
            replay = max(adaptive.trajectory(w)[1] for w in product((-1, 1), repeat=3))
            assert verify_search(p, r, fixed)
            assert fixed.certificate.lower_bound == oracle == replay == adaptive.certificate.upper_bound


def test_pipeline_replays_measured_csv_in_both_modes():
    csv = (ROOT / "domains/ogu_aro/program_a/phase.csv").read_bytes()
    for flags in ([], ["-O"]):
        actual = subprocess.check_output(
            [sys.executable, "-B", *flags, "-m", "domains.ogu_aro.program_a.sweep"], cwd=ROOT
        )
        assert actual == csv
    assert len(csv.splitlines()) == 1 + 6*2*2
