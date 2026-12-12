"""Test both sides of the two approximation decisions with exact costs."""

from fractions import Fraction as Q
from itertools import product

import pytest

from .game import Group, Instance, play
from .oracle import attack, choices, exact_completion_lp
from .relaxation import relax, retention
from .sharpness import basic, below, paired


def test_single_attack_control():
    x = Instance((Group(((4, 0, 4),), 1), Group(((16, 5, 4), (4, 0, 8)), 1)), 1)
    move = ((Q(3, 8),), (0, Q(5, 8)))
    assert play(x, ((), ()), move)[1] == Q(13, 2)
    assert play(x, ((), (1,)), move)[1] == Q(11, 2)
    costs = []
    for early in product(*(choices(g) for g in x.groups)):
        value = exact_completion_lp(x, early)
        assert value == attack(x, early).value
        costs.append(value)
    assert costs == [Q(13, 2), 20, 8, 10, 20, 8]
    assert relax(x).value == 6 < min(costs)
    row = paired(2, Q(1), reverse=True, premium=Q(1, 4))
    assert row["L"] == "13/2" and row["LP"] == "6" and row["J"] == "8"


@pytest.mark.parametrize(("n", "eps"), [(6, Q(1)), (7, Q(2, 3)), (8, Q(3, 4)), (9, Q(1, 7))])
def test_one_bucket(n, eps):
    fits = basic(n, eps, 1)
    misses = basic(n, eps, 2)
    assert fits["cap_residual"] == 1 and fits["J/V"] == "1"
    assert misses["cap_residual"] == -1
    assert Q(misses["J/V"]) == 1 + eps * (n - 3) / (n + 1 + 3 * eps)


@pytest.mark.parametrize("k", (2, 3, 5, 12))
@pytest.mark.parametrize("eps", (Q(1), Q(1, 3), Q(1, 7777)))
def test_tight_policy(k, eps):
    primary = paired(k, eps)
    flipped = paired(k, eps, reverse=True)
    strict = paired(k, eps, reverse=True, premium=Q(1, 2 * k))
    assert Q(primary["J/V"]) == min(1 + eps, 1 / retention(k))
    assert Q(flipped["J/V"]) == 1 < Q(strict["J/V"]) < Q(primary["J/V"])
    assert Q(strict["L"]) > Q(strict["LP"])


@pytest.mark.parametrize("k", (2, 3, 6))
def test_dp_below_the_threshold(k):
    row = below(k)
    assert Q(row["U"]) <= (1 + Q(row["epsilon"])) * Q(row["L"]) < k ** (k - 1)
