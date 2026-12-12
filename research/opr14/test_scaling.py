"""Large instances with a global lower bound verified in one scenario."""

from fractions import Fraction as Q

import pytest

from .scaling import DESIGNS, assess


@pytest.mark.parametrize("design", DESIGNS, ids=[d[0] for d in DESIGNS])
def test_global_sandwich(design):
    result = assess(*design)
    assert Q(result["J_A/V"]) <= Q(result["F_A/V"]) <= Q(result["U_A/V"]) <= 1 + design[-1]
    assert result["P_checked"] == (result["max_quota"] == 2)
    assert result["early_sets"] > 10**10
