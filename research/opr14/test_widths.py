"""Boundary cases for the additional reciprocal-width algorithm."""

from fractions import Fraction as Q

from .algorithms import _knots, _options, exact
from .check_widths import counterexample
from .game import Group, Instance, check_plan, play
from .oracle import attack
from .widths import _events, exact_widths


def test_partial_is_necessary():
    x = counterexample()
    for mixed in (True, False):
        p = exact_widths(x, mixed=mixed)
        assert p.upper == Q(7, 2) == check_plan(x, p)
        assert p.theta == 1
        assert play(x, p.early, ((Q(1, 2), 1, 1),))[1] == Q(7, 2)
        assert Q(2, 3) in p.mass[0]


def test_coincident_slopes_and_mixed_choice():
    # 1/3 + 1/6 = 1/2. A slope can arise at more than one minimum width.
    a = Group(tuple((5, i % 2, d) for i, d in enumerate((0, 2, 3, 6, 6))), 4)
    b = Group(((7, 0, 3), (4, 1, 2), (5, 3, 5)), 1)
    x = Instance((a, b), Q(5, 3))
    for g in x.groups:
        assert {k for o in _options(g) for k in _knots(o)} <= set(_events(g))
    v = exact(x).upper
    for mixed in (True, False):
        p = exact_widths(x, mixed=mixed)
        assert p.upper == v == check_plan(x, p) == attack(x, p.early).value


def test_two_widths_unbounded_quota_family():
    # The common price is 4r. The paired comparison masses are 1/3 and 2/3.
    r = 12
    rows = ((3, 10, 6 * r),) + ((8 * r, 0, 12 * r), (8 * r, 0, 6 * r)) * r
    x = Instance((Group(rows, r + 1),), 1)
    p = exact_widths(x)
    cost = check_plan(x, p)
    delta = ((Q(0),) + (Q(1, 3 * r), Q(2, 3 * r)) * r,)
    # Even if stages could be chosen after observing this attack,
    # the cheapest combined prices are 3 and then r copies of 4.
    assert cost == p.upper == 3 + 4 * r == play(x, p.early, delta)[1]
    assert p.early == ((0,),)
