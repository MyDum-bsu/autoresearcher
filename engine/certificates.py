"""Certified two-sided [L, U] bounds with exact rational arithmetic.

Every certified bound in the autoresearcher is a pair of exact rational
numbers ``lower_bound <= upper_bound`` bracketing the optimal value,
together with the value of a concrete feasible policy. Equality of L and
U (zero residual gap) is the only way to certify an exact value; any
positive residual is an approximation certificate whose width must not
exceed the declared tolerance.

The optimality gap ``upper_bound - lower_bound`` is a mathematical
quantity and is kept strictly separate from the numerical solver
tolerance, which measures floating-point or lattice noise of the tool
that produced the bound. Numerical noise may never exceed the declared
total tolerance.

Verification is deterministic, uses only exact ``fractions.Fraction``
arithmetic, and fails closed: any heuristic or unknown lower-bound
method is rejected, and malformed inputs yield an invalid verdict
rather than an exception. This module contains no ``assert``
statements; it is correct under ``python3 -O``.
"""

from __future__ import annotations

import dataclasses
import math
from fractions import Fraction
from typing import Any

CANONICAL_TAXONOMY = frozenset(
    {
        "exact_reformulation",
        "policy_class_exactness",
        "ldr_sparsity",
        "feasibility_and_stability",
    }
)

VALID_LOWER_METHODS = frozenset(
    {
        "exact_lp",
        "exact_rational",
        "relaxation_lp",
        "dual_lp",
        "dual_witness",
        "adversarial_bound",
        "bellman_exact",
        "lean4",
        "symbolic",
        "z3_exact",
        "combinatorial_exact",
        "certified_relaxation",
        "finite_vertex_lp",
    }
)

# Methods that can never certify a mathematical lower bound. They are
# checked first so that the rejection reason is precise: a heuristic
# primal/dual value masquerading as a certified bound is a category
# error, not merely an unknown method.
HEURISTIC_METHOD_MARKERS = frozenset(
    {
        "heuristic",
        "greedy",
        "sampling",
        "monte_carlo",
        "empirical",
        "best_seen",
        "local_search",
        "simulated_annealing",
        "llm",
    }
)


@dataclasses.dataclass(frozen=True)
class TwoSidedCertificate:
    """An exact-rational two-sided bound certificate.

    The frozen dataclass is directly constructible with
    ``fractions.Fraction`` fields. Use :func:`make_certificate` to
    coerce int/str inputs exactly and to reject non-finite floats.
    """

    lower_bound: Fraction
    upper_bound: Fraction
    policy_value: Fraction
    tolerance: Fraction
    taxonomy: str
    lower_method: str
    upper_method: str
    solver_tolerance: Fraction = Fraction(0)


@dataclasses.dataclass(frozen=True)
class CertificateVerdict:
    """Outcome of certificate verification.

    ``optimality_gap`` is the mathematical residual
    ``upper_bound - lower_bound`` whenever it is computable;
    ``solver_tolerance`` is the declared numerical noise of the solver.
    The two are separate fields on purpose: conflating numerical noise
    with mathematical residual is a verification error.
    """

    valid: bool
    reasons: tuple[str, ...]
    optimality_gap: Fraction | None
    solver_tolerance: Fraction | None


def _coerce_fraction(value: Any, field_name: str) -> Fraction:
    """Coerce int/str/Fraction (and finite float) exactly to Fraction.

    Raises ValueError for nan/inf floats, booleans, non-parseable
    strings, and unsupported types. Never raises anything else.
    """
    if isinstance(value, Fraction):
        return value
    if isinstance(value, bool):
        raise ValueError(f"{field_name}: boolean is not a rational bound")
    if isinstance(value, int):
        return Fraction(value)
    if isinstance(value, float):
        if math.isnan(value) or math.isinf(value):
            raise ValueError(f"{field_name}: non-finite float input rejected")
        # Exact binary expansion of a finite float; deterministic.
        return Fraction(value)
    if isinstance(value, str):
        text = value.strip()
        if not text:
            raise ValueError(f"{field_name}: blank string is not a rational")
        try:
            return Fraction(text)
        except (ValueError, ZeroDivisionError) as exc:
            raise ValueError(
                f"{field_name}: non-parseable rational string {value!r}"
            ) from exc
    raise ValueError(
        f"{field_name}: unsupported type {type(value).__name__} for rational bound"
    )


def make_certificate(
    lower_bound: Any,
    upper_bound: Any,
    policy_value: Any,
    tolerance: Any,
    taxonomy: str,
    lower_method: str,
    upper_method: str,
    solver_tolerance: Any = Fraction(0),
) -> TwoSidedCertificate:
    """Build a :class:`TwoSidedCertificate` with exact coercion.

    int/str/Fraction inputs are coerced to ``fractions.Fraction``
    exactly. Float inputs that are nan or inf are rejected;
    non-parseable inputs raise ValueError.
    """
    return TwoSidedCertificate(
        lower_bound=_coerce_fraction(lower_bound, "lower_bound"),
        upper_bound=_coerce_fraction(upper_bound, "upper_bound"),
        policy_value=_coerce_fraction(policy_value, "policy_value"),
        tolerance=_coerce_fraction(tolerance, "tolerance"),
        taxonomy=taxonomy,
        lower_method=lower_method,
        upper_method=upper_method,
        solver_tolerance=_coerce_fraction(solver_tolerance, "solver_tolerance"),
    )


def _is_well_typed(cert: Any) -> bool:
    """Defensive structural check: correct dataclass, Fraction fields."""
    if not isinstance(cert, TwoSidedCertificate):
        return False
    for field in ("lower_bound", "upper_bound", "policy_value", "tolerance", "solver_tolerance"):
        if isinstance(getattr(cert, field), bool) or not isinstance(getattr(cert, field), Fraction):
            return False
    for field in ("taxonomy", "lower_method", "upper_method"):
        if not isinstance(getattr(cert, field), str):
            return False
    return True


def verify_certificate(cert: Any) -> CertificateVerdict:
    """Verify a two-sided certificate, collecting all violation reasons.

    Deterministic, exact, fail-closed. Malformed inputs yield
    ``valid=False`` with reason ``malformed_certificate`` instead of
    raising. No ``assert`` is used anywhere; correct under ``python -O``.
    """
    if not _is_well_typed(cert):
        return CertificateVerdict(
            valid=False,
            reasons=("malformed_certificate",),
            optimality_gap=None,
            solver_tolerance=None,
        )

    reasons: list[str] = []

    if cert.tolerance < 0:
        reasons.append("negative_tolerance")

    if not (cert.lower_bound <= cert.upper_bound):
        reasons.append("bound_inversion")

    if cert.policy_value < cert.lower_bound:
        reasons.append("policy_below_lower")

    if cert.policy_value > cert.upper_bound:
        reasons.append("policy_above_upper")

    if cert.upper_bound - cert.lower_bound > cert.tolerance:
        reasons.append("tolerance_exceeded")

    if cert.taxonomy not in CANONICAL_TAXONOMY:
        reasons.append("invalid_taxonomy")

    # Heuristic markers are checked first so the rejection reason is
    # precise: a heuristic value is not merely unknown, it is a
    # category error when presented as a mathematical lower bound.
    if cert.lower_method in HEURISTIC_METHOD_MARKERS:
        reasons.append("heuristic_lower_bound")
    elif cert.lower_method not in VALID_LOWER_METHODS:
        reasons.append("invalid_lower_method")

    if not cert.upper_method.strip():
        reasons.append("invalid_upper_method")

    if cert.solver_tolerance < 0:
        reasons.append("negative_solver_tolerance")

    if cert.solver_tolerance > cert.tolerance:
        reasons.append("solver_tolerance_exceeds_tolerance")

    return CertificateVerdict(
        valid=not reasons,
        reasons=tuple(reasons),
        optimality_gap=cert.upper_bound - cert.lower_bound,
        solver_tolerance=cert.solver_tolerance,
    )
