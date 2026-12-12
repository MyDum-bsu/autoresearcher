"""Small replay checks for the accelerated scheme and the matching relaxation family."""

from fractions import Fraction as Q

import pytest

from .algorithms import static_bound
from .cases import cases
from .check_relaxation import check_curve, controls, geometric, revealed_lp, sharp
from .game import check_plan
from .oracle import attack, exhaustive
from .relaxation import _one_scale, fast_fptas, relax, retention, round_at


def test_controls():
    controls()


@pytest.mark.parametrize("n", [1, 2, 3, 4, 7, 12, 22])
def test_geometric(n):
    assert Q(sharp(n)) * retention(n) == 1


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
