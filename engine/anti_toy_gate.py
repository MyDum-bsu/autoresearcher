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
import re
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

MIN_SCALABILITY_DIMENSION = 20

_DIMENSION_KEYS = ("n", "d", "T")
_SCALABILITY_FLAG_KEYS = (
    "claims_scalability",
    "high_dimensional",
    "claims_high_dimensional",
    "scalability_claim",
)
_SCALABILITY_CLAIM_TYPES = frozenset({"scalability", "high_dimensional", "high_dimensional_scaling"})
_SCALABILITY_TEXT_KEYS = (
    "statement",
    "title",
    "summary",
    "description",
    "claim",
    "parameter_quantification",
    "structure_class",
)
_SCALABILITY_CLAIM_RE = re.compile(
    r"\b(?:scalab\w*|scal(?:ing|es)\s+(?:to|with|in|well)|high[- ]dimension\w*|large[- ]scale|curse of dimensionality)\b",
    re.IGNORECASE,
)
_EXPLICIT_TESTED_DIM_KEYS = ("tested_dimension", "max_tested_dimension", "max_tested_d")
_DIM_MAPPING_PRIORITY_KEYS = ("d", "state_dim", "dim", "dimension", "state", "n")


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


def _is_scalability_claim(claim: Mapping) -> bool:
    """True when a positive claim asserts high-dimensionality or scalability."""
    for flag_key in _SCALABILITY_FLAG_KEYS:
        if claim.get(flag_key):
            return True
    claim_type = claim.get("claim_type")
    if isinstance(claim_type, str) and claim_type.strip().lower() in _SCALABILITY_CLAIM_TYPES:
        return True
    tags = claim.get("tags")
    if isinstance(tags, (list, tuple, set, frozenset)):
        for tag in tags:
            if isinstance(tag, str) and tag.strip().lower() in _SCALABILITY_CLAIM_TYPES:
                return True
    for text_key in _SCALABILITY_TEXT_KEYS:
        text = claim.get(text_key)
        if isinstance(text, str) and _SCALABILITY_CLAIM_RE.search(text):
            return True
    return False


def _int_max_from_value(value: Any) -> int | None:
    if _is_int_pin(value):
        return value
    if isinstance(value, (list, tuple, set, frozenset)) and len(value) > 0:
        items = list(value)
        if all(_is_int_pin(item) for item in items):
            return max(items)
    return None


def _extract_tested_dimension(claim: Mapping) -> int | None:
    """Extract the maximum tested spatial/state dimension d, or None if missing/invalid."""
    for key in _EXPLICIT_TESTED_DIM_KEYS:
        if key in claim:
            return _int_max_from_value(claim[key])
    if "tested_dimensions" in claim:
        tested = claim["tested_dimensions"]
        if isinstance(tested, Mapping):
            for key in _DIM_MAPPING_PRIORITY_KEYS:
                if key in tested:
                    return _int_max_from_value(tested[key])
            return None
        return _int_max_from_value(tested)
    dims = claim.get("dimensions")
    if isinstance(dims, Mapping):
        for key in _DIM_MAPPING_PRIORITY_KEYS:
            if key in dims:
                return _int_max_from_value(dims[key])
    if "d" in claim:
        return _int_max_from_value(claim["d"])
    return None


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

    if _is_scalability_claim(claim):
        tested_d = _extract_tested_dimension(claim)
        if tested_d is None or tested_d < MIN_SCALABILITY_DIMENSION:
            reasons.append("toy_dimension_scaling_claim")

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
