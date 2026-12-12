"""Small replay checks for the accelerated scheme and the matching relaxation family."""

from fractions import Fraction as Q

import pytest

from .algorithms import static_bound
from .cases import cases
from .check_relaxation import check_curve, controls, geometric, revealed_lp, sharp
from .game import Group, Instance, check_plan
from .oracle import attack, exhaustive
from .relaxation import _one_scale, fast_fptas, relax, retention, round_at, rounded


def test_controls():
    controls()


@pytest.mark.parametrize("n", [1, 2, 3, 4, 7, 12, 22])
def test_geometric(n):
    # Lean enumerates (17) in decreasing width order, including D_0 = 0.
    widths = [n ** (n - 1 - j) * (n - 1) ** j for j in range(n)] + [0]
    group = geometric(n).groups[0]
    assert tuple(reversed(group.items)) == tuple(
        (widths[j] - widths[j + 1], 0, widths[j]) for j in range(n)
    )
    assert Q(sharp(n)) * retention(n) == 1


def test_sweep_charge_can_exceed_the_binary_optimum():
    # Appendix A.2. Treating W as a lower bound on every game would fail here.
    x = Instance((Group(((1, 0, 1),), 1), Group(((1, 0, 2), (4, 1, 1)), 1)), 1)
    f = relax(x)
    v, _ = exhaustive(x)
    plans = list(rounded(x, f))
    assert [check_plan(x, plan) for plan in plans] == [2, 2]
    w = min(plan.upper for plan in plans)
    assert f.value == v == Q(3, 2) < w == 2
    assert w <= f.value / retention(x.n)
    assert fast_fptas(x, Q(1, 3)).upper == w
    assert fast_fptas(x, Q(1, 4)).upper < w
    # A long rational tolerance needs its own encoding length even near 1/3.
    below = Q(1, 3) - Q(1, 1 << 256)
    assert float(below) == float(Q(1, 3))
    plan = fast_fptas(x, below)
    assert v <= check_plan(x, plan) <= plan.upper <= (1 + below) * v < w


def test_reject_invalid_scope():
    x = geometric(2)
    f = relax(x)
    with pytest.raises(ValueError):
        round_at(x, f, 1)
    with pytest.raises(ValueError):
        fast_fptas(x, 0)
    with pytest.raises(TypeError):
        fast_fptas(x, 0.25)


@pytest.mark.parametrize(
    ("name", "x", "eps"),
    (
        (name, x, eps)
        for i, (name, x, eps) in enumerate(cases())
        if not name.startswith("random-")
        or i % 23 == 0
        or name in {"random-0239", "random-0524", "random-0400", "random-0205"}
    ),
)
def test_clairvoyant_and_binary_bounds(name, x, eps):
    f = relax(x)
    assert revealed_lp(x) == f.value, name
    v, _ = exhaustive(x)
    rounded, _ = check_curve(x, f, interior=True)
    assert f.value <= v <= rounded.upper <= f.value / retention(x.n), name
    plans = [fast_fptas(x, eps)]
    if x.gamma and v:
        plans.append(_one_scale(x, eps, f.value, static_bound(x)))
    for p in plans:
        assert v <= attack(x, p.early).value <= check_plan(x, p) <= p.upper <= (1 + eps) * v, name
