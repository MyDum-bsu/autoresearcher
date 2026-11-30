"""Anti-Toy & Generalization Gate.

Minimal fixed-size counterexamples are admissible scientific objects:
a small exact witness that kills a general conjecture is a result, not
a toy. Positive theory, by contrast, must be parametric, structural or
asymptotic — a hardcoded low-dimensional positive instance proves
nothing general and is rejected.

The gate is deterministic, uses no randomness, no wall-clock time and
no ``assert`` statements; it is correct under ``python3 -O``.
"""

from __future__ import annotations

import dataclasses
from collections.abc import Mapping
from typing import Any

# Duplicated from engine.certificates on purpose: the gate must not
# depend on the certificate module, and the canonical taxonomy is a
# frozen scientific constant.
CANONICAL_TAXONOMY = frozenset(
    {
        "exact_reformulation",
        "policy_class_exactness",
        "ldr_sparsity",
        "feasibility_and_stability",
    }
)

POSITIVE_KIND = "positive_theorem"
COUNTEREXAMPLE_KIND = "counterexample"

EXACT_WITNESS_VERIFICATIONS = frozenset({"exact_rational", "symbolic", "lean4"})

APPROXIMATE_CLAIM_TYPES = frozenset({"approximate", "algorithmic", "heuristic"})

REQUIRED_CERTIFICATE_KEYS = ("lower_bound", "upper_bound", "tolerance")

_DIMENSION_KEYS = ("n", "d", "T")


@dataclasses.dataclass(frozen=True)
class AntiToyVerdict:
    """Outcome of the anti-toy gate.

    ``reasons`` carries only violation codes (empty when passed) and
    ``classification`` is a stable snake_case label of the outcome.
    """

    passed: bool
    reasons: tuple[str, ...]
    classification: str


def _nonblank_str(value: Any) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _is_int_pin(value: Any) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def _dimensions_fully_pinned(dimensions: Any) -> bool:
    """True when every present n/d/T key is pinned to a concrete int."""
    if not isinstance(dimensions, Mapping):
        return False
    present = [key for key in _DIMENSION_KEYS if key in dimensions]
    if not present:
        return False
    return all(_is_int_pin(dimensions[key]) for key in present)


def _has_generality(claim: Mapping) -> bool:
    """Generality holds iff the claim is parametric, quantified or structural."""
    if claim.get("is_parametric"):
        return True
    if _nonblank_str(claim.get("parameter_quantification")):
        return True
    if _nonblank_str(claim.get("structure_class")):
        return True
    return False


def _minimal_dimension_valid(value: Any) -> bool:
    if _is_int_pin(value) and value > 0:
        return True
    if isinstance(value, Mapping) and len(value) > 0:
        return True
    return False


def _evaluate_positive(claim: Mapping) -> AntiToyVerdict:
    reasons: list[str] = []

    taxonomy = claim.get("taxonomy")
    if not _nonblank_str(taxonomy) or taxonomy not in CANONICAL_TAXONOMY:
        reasons.append("missing_taxonomy")

    parametric = bool(claim.get("is_parametric"))
    quantified = _nonblank_str(claim.get("parameter_quantification"))
    structural = _nonblank_str(claim.get("structure_class"))

    if parametric:
        # Even a self-declared parametric claim is rejected when every
        # dimension key is pinned to a fixed integer and no quantifier
        # or structural class rescues generality.
        if not quantified and not structural and _dimensions_fully_pinned(claim.get("dimensions")):
            reasons.append("hardcoded_dimensions")
    elif not quantified and not structural:
        reasons.append("fixed_dimension_claim")

    approximate = bool(claim.get("approximate")) or claim.get("claim_type") in APPROXIMATE_CLAIM_TYPES
    if approximate:
        certificate = claim.get("certificate")
        ok = isinstance(certificate, Mapping) and all(
            key in certificate for key in REQUIRED_CERTIFICATE_KEYS
        )
        if not ok:
            reasons.append("missing_two_sided_bounds")

    return AntiToyVerdict(
        passed=not reasons,
        reasons=tuple(reasons),
        classification="positive_parametric_theorem" if not reasons else "positive_rejected",
    )


def _evaluate_counterexample(claim: Mapping) -> AntiToyVerdict:
    reasons: list[str] = []

    has_minimality = _minimal_dimension_valid(claim.get("minimal_dimension")) or _nonblank_str(
        claim.get("refuted_hypothesis_id")
    )
    if not has_minimality:
        reasons.append("missing_minimality")

    if claim.get("verification") not in EXACT_WITNESS_VERIFICATIONS:
        reasons.append("inexact_witness")

    return AntiToyVerdict(
        passed=not reasons,
        reasons=tuple(reasons),
        classification="counterexample_exact" if not reasons else "counterexample_rejected",
    )


def evaluate_anti_toy(claim: Mapping) -> AntiToyVerdict:
    """Evaluate a scientific claim against the anti-toy gate.

    ``claim`` is a mapping with a ``kind`` of ``positive_theorem`` or
    ``counterexample``. Deterministic; collects all violation codes.
    """
    if not isinstance(claim, Mapping):
        return AntiToyVerdict(
            passed=False,
            reasons=("unknown_kind",),
            classification="unknown_kind",
        )

    kind = claim.get("kind")
    if kind == POSITIVE_KIND:
        return _evaluate_positive(claim)
    if kind == COUNTEREXAMPLE_KIND:
        return _evaluate_counterexample(claim)
    return AntiToyVerdict(
        passed=False,
        reasons=("unknown_kind",),
        classification="unknown_kind",
    )
