"""Program A: constructive exact oracles for specified minimax subclasses."""

from fractions import Fraction


def rational(x: int | str | Fraction) -> Fraction:
    """Reject rounded inputs rather than certifying their binary approximations."""
    if isinstance(x, bool) or not isinstance(x, (int, str, Fraction)):
        raise ValueError("expected an exact rational")
    return Fraction(x)
