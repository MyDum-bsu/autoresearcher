"""Program B: causal affine gluing (P5), budget-coupled LDR sparsity (P6),
convergent causal lifting hierarchies (P7), and parametric quantifier gaps (H-O8-1)."""

from __future__ import annotations

from fractions import Fraction


def rational(value: int | str | Fraction) -> Fraction:
    """Coerce exact integer/string/Fraction inputs to Fraction, rejecting bool/float."""
    if isinstance(value, bool):
        raise ValueError("boolean is not a rational number")
    if isinstance(value, Fraction):
        return value
    if isinstance(value, (int, str)):
        return Fraction(value)
    raise ValueError(f"unsupported non-exact type: {type(value).__name__}")
