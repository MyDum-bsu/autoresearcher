"""Tests for engine.anti_toy_gate: anti-toy and generalization discipline."""

from engine.anti_toy_gate import CANONICAL_TAXONOMY, AntiToyVerdict, evaluate_anti_toy


def positive_claim(**overrides):
    claim = {
        "kind": "positive_theorem",
        "taxonomy": "policy_class_exactness",
        "is_parametric": True,
        "parameter_quantification": "for all n >= 1",
    }
    claim.update(overrides)
    return claim


def counterexample_claim(**overrides):
    claim = {
        "kind": "counterexample",
        "minimal_dimension": 2,
        "refuted_hypothesis_id": "H-adr-exactness",
        "verification": "exact_rational",
    }
    claim.update(overrides)
    return claim


def test_hardcoded_2x2_positive_claim_rejected():
    claim = positive_claim(
        is_parametric=False,
        parameter_quantification=None,
        dimensions={"n": 2, "d": 2, "T": 2},
    )
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert verdict.classification == "positive_rejected"
    assert "fixed_dimension_claim" in verdict.reasons


def test_parametric_arbitrary_n_theorem_passes():
    verdict = evaluate_anti_toy(positive_claim())
    assert verdict.passed
    assert verdict.classification == "positive_parametric_theorem"
    assert verdict.reasons == ()


def test_parametric_flag_alone_passes_generality():
    claim = positive_claim(parameter_quantification=None)
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_structure_class_alone_passes_generality():
    claim = positive_claim(
        is_parametric=False,
        parameter_quantification=None,
        structure_class="totally unimodular constraint matrices",
    )
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_parametric_but_fully_pinned_dimensions_hardcoded():
    claim = positive_claim(
        is_parametric=True,
        parameter_quantification=None,
        structure_class=None,
        dimensions={"n": 2, "d": 2, "T": 2},
    )
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert "hardcoded_dimensions" in verdict.reasons


def test_parametric_with_pinned_dimensions_but_quantification_passes():
    claim = positive_claim(
        is_parametric=True,
        parameter_quantification="for all n >= 1",
        dimensions={"n": 2, "d": 2, "T": 2},
    )
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_missing_taxonomy_rejected():
    claim = positive_claim()
    del claim["taxonomy"]
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert "missing_taxonomy" in verdict.reasons


def test_noncanonical_taxonomy_rejected():
    verdict = evaluate_anti_toy(positive_claim(taxonomy="approximate_optimization"))
    assert not verdict.passed
    assert "missing_taxonomy" in verdict.reasons


def test_all_canonical_taxonomies_accepted():
    for taxonomy in sorted(CANONICAL_TAXONOMY):
        verdict = evaluate_anti_toy(positive_claim(taxonomy=taxonomy))
        assert verdict.passed, taxonomy


def test_approximate_claim_without_certificate_rejected():
    claim = positive_claim(approximate=True)
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert "missing_two_sided_bounds" in verdict.reasons


def test_approximate_claim_with_certificate_passes():
    claim = positive_claim(
        approximate=True,
        certificate={"lower_bound": "3/2", "upper_bound": "2", "tolerance": "1/2"},
    )
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_algorithmic_claim_type_requires_certificate():
    claim = positive_claim(claim_type="algorithmic")
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert "missing_two_sided_bounds" in verdict.reasons


def test_certificate_missing_one_key_rejected():
    claim = positive_claim(
        approximate=True,
        certificate={"lower_bound": "3/2", "upper_bound": "2"},
    )
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert "missing_two_sided_bounds" in verdict.reasons


def test_counterexample_without_minimality_rejected():
    claim = counterexample_claim(minimal_dimension=None, refuted_hypothesis_id=None)
    verdict = evaluate_anti_toy(claim)
    assert not verdict.passed
    assert verdict.classification == "counterexample_rejected"
    assert "missing_minimality" in verdict.reasons


def test_counterexample_numerical_float_verification_rejected():
    verdict = evaluate_anti_toy(counterexample_claim(verification="numerical_float"))
    assert not verdict.passed
    assert "inexact_witness" in verdict.reasons


def test_valid_counterexample_passes():
    verdict = evaluate_anti_toy(counterexample_claim())
    assert verdict.passed
    assert verdict.classification == "counterexample_exact"
    assert verdict.reasons == ()


def test_counterexample_minimal_dimension_mapping_accepted():
    claim = counterexample_claim(minimal_dimension={"n": 2, "T": 2}, refuted_hypothesis_id=None)
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_counterexample_refuted_hypothesis_id_alone_suffices():
    claim = counterexample_claim(minimal_dimension=None)
    verdict = evaluate_anti_toy(claim)
    assert verdict.passed


def test_counterexample_exact_verification_methods_accepted():
    for method in ("exact_rational", "symbolic", "lean4"):
        verdict = evaluate_anti_toy(counterexample_claim(verification=method))
        assert verdict.passed, method


def test_unknown_kind_rejected():
    verdict = evaluate_anti_toy({"kind": "vibe_check", "taxonomy": "exact_reformulation"})
    assert not verdict.passed
    assert verdict.classification == "unknown_kind"


def test_missing_kind_rejected():
    verdict = evaluate_anti_toy({})
    assert not verdict.passed
    assert verdict.classification == "unknown_kind"


def test_non_mapping_claim_rejected():
    verdict = evaluate_anti_toy("not a claim")
    assert not verdict.passed
    assert verdict.classification == "unknown_kind"


def test_verdict_type_and_determinism():
    claim = positive_claim()
    first = evaluate_anti_toy(claim)
    assert isinstance(first, AntiToyVerdict)
    for _ in range(3):
        assert evaluate_anti_toy(claim) == first


def test_scalability_claim_rejects_toy_dimensions_below_20():
    # Explicit flag with d=19 (boundary below 20) rejected even when T is large
    v_19 = evaluate_anti_toy(
        positive_claim(claims_scalability=True, dimensions={"d": 19, "T": 200})
    )
    assert not v_19.passed
    assert "toy_dimension_scaling_claim" in v_19.reasons

    # Missing tested dimension on scalability claim fails closed
    v_missing = evaluate_anti_toy(positive_claim(high_dimensional=True))
    assert not v_missing.passed
    assert "toy_dimension_scaling_claim" in v_missing.reasons

    # dimensions={"n": 200} alone is NOT evidence of tested spatial/state dimension d >= 20
    v_n_only = evaluate_anti_toy(
        {
            "kind": "positive_theorem",
            "taxonomy": "policy_class_exactness",
            "is_parametric": True,
            "parameter_quantification": "for all n >= 1",
            "claims_scalability": True,
            "dimensions": {"n": 200},
        }
    )
    assert not v_n_only.passed
    assert "toy_dimension_scaling_claim" in v_n_only.reasons

    v_tested_n_only = evaluate_anti_toy(
        positive_claim(claims_scalability=True, tested_dimensions={"n": 200, "T": 100})
    )
    assert not v_tested_n_only.passed
    assert "toy_dimension_scaling_claim" in v_tested_n_only.reasons

    v_d19_n200 = evaluate_anti_toy(
        positive_claim(claims_scalability=True, dimensions={"d": 19, "n": 200})
    )
    assert not v_d19_n200.passed
    assert "toy_dimension_scaling_claim" in v_d19_n200.reasons

    # Prose scalability/high-dimensional claim with d=4 rejected
    v_prose = evaluate_anti_toy(
        positive_claim(
            statement="Our method provides high-dimensional scalability for multistage ARO.",
            tested_dimensions=[2, 4, 8],
        )
    )
    assert not v_prose.passed
    assert "toy_dimension_scaling_claim" in v_prose.reasons

    # Invalid / boolean / negative dimension fails closed
    for bad_dim in (True, False, 0, -25, "25"):
        v_bad = evaluate_anti_toy(
            positive_claim(claims_scalability=True, tested_dimension=bad_dim)
        )
        assert not v_bad.passed, bad_dim
        assert "toy_dimension_scaling_claim" in v_bad.reasons


def test_scalability_claim_passes_at_and_above_dimension_20():
    # Boundary d=20 passes
    v_20 = evaluate_anti_toy(
        positive_claim(claims_scalability=True, dimensions={"d": 20, "T": 10})
    )
    assert v_20.passed, v_20.reasons

    # Tested dimension list containing >= 20 passes
    v_grid = evaluate_anti_toy(
        positive_claim(
            statement="High-dimensional scaling certified across the d=20..200 grid.",
            tested_dimensions=[20, 40, 80, 120, 160, 200],
        )
    )
    assert v_grid.passed, v_grid.reasons

    # Explicit tested_dimension=20 passes
    v_explicit = evaluate_anti_toy(
        positive_claim(claim_type="scalability", tested_dimension=20)
    )
    assert v_explicit.passed, v_explicit.reasons
