"""Tests for engine.certificates: exact two-sided certificate verification."""

import dataclasses
from fractions import Fraction

import pytest

from engine.certificates import (
    CANONICAL_TAXONOMY,
    HEURISTIC_METHOD_MARKERS,
    VALID_LOWER_METHODS,
    CertificateVerdict,
    TwoSidedCertificate,
    make_certificate,
    verify_certificate,
)


def exact_cert(**overrides):
    """A valid exact certificate: L == policy == U, zero residual."""
    kwargs = dict(
        lower_bound=Fraction(7, 2),
        upper_bound=Fraction(7, 2),
        policy_value=Fraction(7, 2),
        tolerance=Fraction(0),
        taxonomy="exact_reformulation",
        lower_method="exact_lp",
        upper_method="replay_exact",
    )
    kwargs.update(overrides)
    return TwoSidedCertificate(**kwargs)


def test_canonical_taxonomy_exactly_four_classes():
    assert CANONICAL_TAXONOMY == frozenset(
        {
            "exact_reformulation",
            "policy_class_exactness",
            "ldr_sparsity",
            "feasibility_and_stability",
        }
    )


def test_heuristic_markers_never_valid_lower_methods():
    for marker in ("heuristic", "greedy", "sampling", "monte_carlo", "empirical", "best_seen", "local_search", "simulated_annealing", "llm"):
        assert marker in HEURISTIC_METHOD_MARKERS
        assert marker not in VALID_LOWER_METHODS


def test_valid_exact_certificate_passes_zero_gap():
    verdict = verify_certificate(exact_cert())
    assert verdict.valid
    assert verdict.reasons == ()
    assert verdict.optimality_gap == Fraction(0)
    assert verdict.solver_tolerance == Fraction(0)


def test_valid_approximate_certificate_within_tolerance():
    cert = exact_cert(
        lower_bound=Fraction(3),
        upper_bound=Fraction(4),
        policy_value=Fraction(7, 2),
        tolerance=Fraction(2),
        lower_method="certified_relaxation",
    )
    verdict = verify_certificate(cert)
    assert verdict.valid
    assert verdict.optimality_gap == Fraction(1)
    # gap and solver tolerance stay separate fields
    assert verdict.solver_tolerance == Fraction(0)


def test_gap_and_solver_tolerance_are_separate_fields():
    cert = exact_cert(
        lower_bound=Fraction(3),
        upper_bound=Fraction(4),
        policy_value=Fraction(7, 2),
        tolerance=Fraction(2),
        solver_tolerance=Fraction(1, 1000),
        lower_method="relaxation_lp",
    )
    verdict = verify_certificate(cert)
    assert verdict.valid
    assert verdict.optimality_gap == Fraction(1)
    assert verdict.solver_tolerance == Fraction(1, 1000)
    assert verdict.optimality_gap != verdict.solver_tolerance


def test_bound_inversion_rejected():
    cert = exact_cert(lower_bound=Fraction(5), upper_bound=Fraction(3), tolerance=Fraction(10))
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "bound_inversion" in verdict.reasons


def test_tolerance_exceeded_rejected():
    cert = exact_cert(
        lower_bound=Fraction(0),
        upper_bound=Fraction(10),
        policy_value=Fraction(5),
        tolerance=Fraction(1),
    )
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "tolerance_exceeded" in verdict.reasons


@pytest.mark.parametrize("method", ["heuristic", "monte_carlo"])
def test_heuristic_lower_method_rejected_precisely(method):
    verdict = verify_certificate(exact_cert(lower_method=method))
    assert not verdict.valid
    assert "heuristic_lower_bound" in verdict.reasons
    assert "invalid_lower_method" not in verdict.reasons


def test_unknown_lower_method_rejected():
    verdict = verify_certificate(exact_cert(lower_method="vibes"))
    assert not verdict.valid
    assert "invalid_lower_method" in verdict.reasons


def test_invalid_taxonomy_rejected():
    verdict = verify_certificate(exact_cert(taxonomy="approximate_optimization"))
    assert not verdict.valid
    assert "invalid_taxonomy" in verdict.reasons


def test_policy_below_lower_rejected():
    cert = exact_cert(
        lower_bound=Fraction(3),
        upper_bound=Fraction(4),
        policy_value=Fraction(2),
        tolerance=Fraction(5),
    )
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "policy_below_lower" in verdict.reasons


def test_policy_above_upper_rejected():
    cert = exact_cert(
        lower_bound=Fraction(3),
        upper_bound=Fraction(4),
        policy_value=Fraction(9),
        tolerance=Fraction(5),
    )
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "policy_above_upper" in verdict.reasons


def test_negative_tolerance_rejected():
    verdict = verify_certificate(exact_cert(tolerance=Fraction(-1)))
    assert not verdict.valid
    assert "negative_tolerance" in verdict.reasons


def test_solver_tolerance_exceeding_tolerance_rejected():
    cert = exact_cert(tolerance=Fraction(1, 10), solver_tolerance=Fraction(1, 5))
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "solver_tolerance_exceeds_tolerance" in verdict.reasons


def test_negative_solver_tolerance_rejected():
    verdict = verify_certificate(exact_cert(solver_tolerance=Fraction(-1)))
    assert not verdict.valid
    assert "negative_solver_tolerance" in verdict.reasons


def test_blank_upper_method_rejected():
    verdict = verify_certificate(exact_cert(upper_method="   "))
    assert not verdict.valid
    assert "invalid_upper_method" in verdict.reasons


def test_all_valid_lower_methods_accepted():
    for method in sorted(VALID_LOWER_METHODS):
        verdict = verify_certificate(exact_cert(lower_method=method))
        assert verdict.valid, method


def test_multiple_violations_collected_together():
    cert = exact_cert(
        lower_bound=Fraction(9),
        upper_bound=Fraction(3),
        tolerance=Fraction(-2),
        taxonomy="nonsense",
        lower_method="greedy",
    )
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "bound_inversion" in verdict.reasons
    assert "negative_tolerance" in verdict.reasons
    assert "invalid_taxonomy" in verdict.reasons
    assert "heuristic_lower_bound" in verdict.reasons
    assert len(verdict.reasons) >= 4


def test_factory_coerces_int_and_str_exactly():
    cert = make_certificate(
        lower_bound=3,
        upper_bound="7/2",
        policy_value="3.5",
        tolerance="1/2",
        taxonomy="exact_reformulation",
        lower_method="exact_rational",
        upper_method="replay_exact",
    )
    assert cert.lower_bound == Fraction(3)
    assert cert.upper_bound == Fraction(7, 2)
    assert cert.policy_value == Fraction(7, 2)
    assert cert.tolerance == Fraction(1, 2)
    assert cert.solver_tolerance == Fraction(0)


@pytest.mark.parametrize("bad", [float("nan"), float("inf"), float("-inf")])
def test_factory_rejects_nonfinite_floats(bad):
    with pytest.raises(ValueError):
        make_certificate(
            lower_bound=bad,
            upper_bound=1,
            policy_value=1,
            tolerance=0,
            taxonomy="exact_reformulation",
            lower_method="exact_lp",
            upper_method="replay_exact",
        )


def test_factory_rejects_nonparseable_inputs():
    for bad in ("not-a-number", "", None, object()):
        with pytest.raises(ValueError):
            make_certificate(
                lower_bound=bad,
                upper_bound=1,
                policy_value=1,
                tolerance=0,
                taxonomy="exact_reformulation",
                lower_method="exact_lp",
                upper_method="replay_exact",
            )


def test_malformed_certificate_inputs_do_not_crash():
    for bad in (None, "certificate", 42, object()):
        verdict = verify_certificate(bad)
        assert not verdict.valid
        assert verdict.reasons == ("malformed_certificate",)
        assert verdict.optimality_gap is None


def test_malformed_certificate_wrong_field_types():
    cert = TwoSidedCertificate(
        lower_bound=3.5,  # float, not Fraction
        upper_bound=Fraction(7, 2),
        policy_value=Fraction(7, 2),
        tolerance=Fraction(0),
        taxonomy="exact_reformulation",
        lower_method="exact_lp",
        upper_method="replay_exact",
    )
    verdict = verify_certificate(cert)
    assert not verdict.valid
    assert "malformed_certificate" in verdict.reasons


def test_determinism_repeated_verification_identical():
    cert = exact_cert(
        lower_bound=Fraction(1),
        upper_bound=Fraction(2),
        policy_value=Fraction(3, 2),
        tolerance=Fraction(2),
    )
    first = verify_certificate(cert)
    for _ in range(5):
        again = verify_certificate(cert)
        assert again == first
        assert again.reasons == first.reasons


def test_verdict_is_frozen_dataclass():
    verdict = verify_certificate(exact_cert())
    assert isinstance(verdict, CertificateVerdict)
    with pytest.raises(dataclasses.FrozenInstanceError):
        verdict.valid = False  # type: ignore[misc]

