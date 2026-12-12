"""All 613 policy comparisons run by default. The CLI adds LP/MIP and H checks."""

from dataclasses import replace
from fractions import Fraction as Q
from math import prod
from random import Random

import pytest

from .algorithms import (
    _convolve,
    _fill,
    _group_dp,
    _knots,
    _options,
    exact,
    fptas,
    static_bound,
)
from .cases import cases
from .falsify_opr14 import controls
from .game import Group, Instance, Plan, check_plan, complete, play
from .oracle import attack, exact_completion_lp, exhaustive
from .reductions import anchors, encode, narrow_gap

CORPUS = tuple(cases())


@pytest.mark.parametrize(
    ("x", "eps"), [(x, e) for _, x, e in CORPUS], ids=[label for label, _, _ in CORPUS]
)
def test_exact_and_fptas(x, eps):
    opt, _ = exhaustive(x)
    safe = static_bound(x)
    assert opt <= check_plan(x, safe) <= safe.upper <= x.n * opt
    p = exact(x)
    assert opt == attack(x, p.early).value == check_plan(x, p) == p.upper
    a = fptas(x, eps)
    worst = attack(x, a.early)
    assert worst.value == exact_completion_lp(x, a.early)
    assert opt <= worst.value <= check_plan(x, a) <= a.upper <= (1 + eps) * opt
    assert play(x, a.early, worst.delta)[1] == worst.value


def test_corpus_contract():
    assert len(CORPUS) == len({x for _, x, _ in CORPUS}) == 613
    assert sum(name.startswith("random-") for name, _, _ in CORPUS) == 576


def test_knot_ablation_and_information():
    g = Group(((2, 0, 1), (2, 0, 1)), 1)
    x = Instance((g,), 1)
    o = next(_options(g))
    assert Q(1, 2) in set(_knots(o))
    assert min(t + _fill(g, o, t)[0] for t in (Q(0), Q(1))) == 1
    assert exact(x).upper == Q(1, 2)
    assert complete(x, ((),), ((0, 0),))[0] == ((0,),)
    assert complete(x, ((),), ((1, 0),))[0] == ((1,),)
    assert controls()["binary"] == "0"


def test_fast_transition_against_definition():
    rng = Random(2771)
    for n in range(1, 38):
        for _ in range(24):
            prev = [rng.randrange(17) for _ in range(n)]
            row = [rng.randrange(13) for _ in range(rng.randint(1, n))]
            expected = [
                max((prev[b - i] + row[i], -i) for i in range(min(b + 1, len(row))))
                for b in range(n)
            ]
            value, via = _convolve(prev, row)
            assert [(v, -i) for v, i in zip(value, via, strict=True)] == expected


def test_bucket_backtracking_and_saturation():
    # If every early item is free the argmax first buys all three. Drop two.
    g = Group(((0, 5, 9),) * 3, 1)
    assert _group_dp(g, Q(2), Q(0), 0, recover=True) == (0, (0,), (0, 0, 0))
    # One partial unit is trimmed. Backtracking must not return rounded mass.
    g = Group(((10, 0, 3),) * 2, 1)
    assert _group_dp(g, Q(1), Q(2), 0, recover=True) == (0, (), (Q(2, 3), Q(1, 3)))
    assert _group_dp(g, Q(1), Q(0), 2) is None
    assert _group_dp(g, Q(1), Q(0), 3) == 3


def test_shared_mass_denominator():
    # At zero local spend the first seven masses are theta/p. Trimming the
    # last item retains the common denominator once and every local prime.
    primes = (11, 13, 17, 19, 23, 29, 31)
    q = 1 << 256
    theta = Q(q + 1, q)
    g = Group(tuple((10, 0, d) for d in (*primes, 1)), 1)
    used, picked, mass = _group_dp(g, theta, theta, 0, recover=True)
    assert used == 0 and picked == ()
    assert mass[:-1] == tuple(theta / p for p in primes)
    assert sum(mass) == 1
    assert mass[-1].denominator == q * prod(primes)


def test_flag_and_anchor():
    x, b = anchors(((2, 2), (2, 1), (2, 1)), 1, Q(1))
    assert b == 44
    assert attack(x, ((1,),)).value == b
    for s in ((0,), (3,), (0, 1, 2)):
        assert attack(x, (s,)).value > b
    assert encode(3, ((0, 1, 2),)).target == 57


def test_integral_threshold_lost_in_double():
    x, b, gap = narrow_gap(12)
    assert (x.n, b, gap) == (105, 2708, Q(2, 50708377254535))
    assert float(b + gap) == b < b + gap


def test_reject_malformed_data_and_evidence():
    g = Group(((1, 0, 1), (1, 0, 1)), 1)
    x = Instance((g,), 1)
    p = Plan(((),), Q(1, 2), ((Q(1, 2), Q(1, 2)),), Q(1, 2))
    assert check_plan(x, p) == Q(1, 2)
    for bad in (
        replace(p, upper=0),
        replace(p, theta=-1),
        replace(p, mass=((1, 1),)),
        replace(p, early=((0, 0),)),
        replace(p, mass=()),
        replace(p, early=((0,),)),
    ):
        with pytest.raises(ValueError):
            check_plan(x, bad)
    with pytest.raises(TypeError):
        fptas(x, 0.1)
    for eps in (0, -1, 2):
        with pytest.raises(ValueError):
            fptas(x, eps)
    for row in ((2, 0), (1, 1), (-1, 0), (0,)):
        with pytest.raises(ValueError):
            play(x, ((),), (row,))
    with pytest.raises(ValueError):
        Group(((1, 2, 3),), 0)
    with pytest.raises(ValueError):
        Instance((), 1)
    with pytest.raises(ValueError):
        Group(((1, 2, -1),), 1)
    with pytest.raises(TypeError):
        Instance((g,), 0.5)
