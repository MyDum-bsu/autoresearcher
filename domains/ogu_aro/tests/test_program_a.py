"""Integration tests for domains.ogu_aro.program_a — Program A exact oracles."""

from fractions import Fraction as F
from itertools import combinations

from domains.ogu_aro import OguAroDomainAdapter
from engine.certificates import verify_certificate


def test_memory_packing_matches_controller():
    assert 'P1-memory-merge-loss' in {w['id'] for w in OguAroDomainAdapter().list_graveyard_witnesses()}
    from domains.ogu_aro.program_a.memory_tradeoff import MemoryProblem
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
    assert 'AroProofs.BridgeO4SubmodularSubclass.diminishing_returns_of_nested_revelation' in OguAroDomainAdapter().list_verified_lean_decls()
    from domains.ogu_aro.program_a.certified_scheduler import ScheduleProblem, optimize
    weights = (F(1, 2), F(3), F(3, 4), F(2), F(1, 10))
    problem = ScheduleProblem((weights,))
    result = optimize(problem, 2)
    oracle = min(sum(w for t, w in enumerate(weights) if t not in r) for r in combinations(range(5), 2))
    assert verify_certificate(result.certificate).valid
    assert result.certificate.lower_bound == oracle == result.certificate.upper_bound
    assert set(result.schedule) == {1, 3}
    assert result.nodes < 10
