"""Scope and attainment tests for the polyhedral transfer in the report."""

from fractions import Fraction as Q
from itertools import islice

import pytest

from .check_polytopes import check, fixed, fractional, instances
from .relaxation import retention


@pytest.mark.parametrize("data", tuple(islice(instances(), 7)))
def test_sharp(data):
    lower, opt, cost, _, _ = check(*data)
    assert lower == retention(len(data[1])) * opt
    assert cost == opt


def test_convexity_is_needed():
    c = (2, 2)
    vertices = ((0, 1), (1, 0))
    assert max(min(v) for v in vertices) == 0
    assert fractional(c, 1, vertices)[0] == fixed(c, 1, vertices, ()) == Q(1, 2)
