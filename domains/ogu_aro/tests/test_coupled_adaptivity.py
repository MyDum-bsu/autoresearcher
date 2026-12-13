"""Independent finite minimax oracles for the coupled timing gap and its boundary."""
from dataclasses import replace
from fractions import Fraction
from functools import cache
from importlib.util import find_spec
from itertools import combinations, product
from pathlib import Path
import re

import pytest


PROOFS = Path(__file__).resolve().parents[3] / "verification/lean/AroProofs"
MODULE = "P6CoupledAdaptivityGap"


def test_budget_one_obstruction_in_kernel_inventory():
    source = PROOFS / f"{MODULE}.lean"
    assert source.is_file(), "Missing proof of the one-closure information boundary"
    text = source.read_text()
    assert not re.search(r"\b(sorry|admit|axiom|sorryAx)\b", text)
    names = re.findall(r"^theorem (\w+)", text, re.M)
    assert {"one_closure_is_static", "one_closure_levels_eq"} <= set(names)
    entries = re.findall(rf"^#print axioms AroProofs\.{MODULE}\.(\w+)$",
                         (PROOFS / "Inventory.lean").read_text(), re.M)
    assert sorted(entries) == sorted(names)


@pytest.mark.parametrize("d", [2, 20, 50, 100, 200])
def test_one_closure_exact_coupled_game(d):
    # t=1: x=a*e0; t=2: x'=ones(d,d) @ x + b*e0; terminal signed
    # rows +/- (sum(x') - u + c). Minimize their maximum for box signs.
    histories = []
    for a, b, c in product((-1, 1), repeat=3):
        x = (a,) + (0,) * (d - 1)
        y = tuple(sum(x) + (b if j == 0 else 0) for j in range(d))
        assert x[1] == 0 and y[1] == a  # off-diagonal transfer
        histories.append((x, y, sum(y) + c))

    def cost(read):
        cells = {}
        for x, y, target in histories:
            first = read(1, ())
            second = not first and read(2, ())  # no prior reading on this branch
            observation = x if first else y if second else ()
            cells.setdefault(observation, []).append(target)
        # Midpoint control is feasible in [-(d+2),d+2]; the two endpoints
        # force the same radius for every common control in the cell.
        return max((max(ts) - min(ts)) // 2 for ts in cells.values())

    static = [cost(lambda t, _, date=date: t == date) for date in (None, 1, 2)]
    adaptive = [cost(lambda t, _, bits=bits: bits[t-1])
                for bits in product((False, True), repeat=2)]
    assert static == [d + 2, 2, 1]
    assert set(adaptive) == set(static)
    assert min(static) - min(adaptive) == 0


def solver():
    name = 'domains.ogu_aro.program_b.coupled_adaptivity_solver'
    assert find_spec(name) is not None, 'Missing certified schedule solver'
    from domains.ogu_aro.program_b import coupled_adaptivity_solver
    return coupled_adaptivity_solver


def oracle(d, r):
    # Enumerate purchase decisions on observation histories, not noise paths.
    # For a fixed schedule constrain only the read decisions, never the controls.
    tags = range(r + 1)
    paths = tuple(product(tags, (-1, 1)))

    @cache
    def bellman(t, remaining, cell, fixed):
        if t == len(tags):
            value = 0  # No windows remain after the last settlement.
        else:
            choices = (t in fixed,) if fixed is not None else range(1 + int(remaining > 0))
            values = []
            for buy in choices:
                groups = {}
                for j, b in cell:
                    pulse = b if t == j else 0
                    groups.setdefault(pulse if buy else None, []).append((j, b))
                peak = 0
                for group in groups.values():
                    targets = [(d-1) * (b if t == j else 0) + e
                               for j, b in group for e in (-1, 1)]
                    # The midpoint is in the control box; both extremes share u.
                    radius = Fraction(max(targets)-min(targets), 2)
                    peak = max(peak, radius, bellman(t+1, remaining-buy, tuple(group), fixed))
                values.append(peak)
            value = min(values)
        return value

    def opening(beacon, fixed):
        cells = [tuple(p for p in paths if p[0] == j) for j in tags] if beacon else [paths]
        return max(bellman(0, r-beacon, cell, fixed) for cell in cells)

    return (min(opening(b, None) for b in (0, 1)),
            min(opening(b, dates) for b in (0, 1) for k in range(r-b+1)
                for dates in combinations(tags, k)))


@pytest.mark.parametrize('d', [2, 20, 50, 100, 200])
@pytest.mark.parametrize('r', [1, 2, 3])
def test_certified_timing_gap(d, r):
    mod = solver()
    cert = mod.solve(d, r)
    adaptive, static = oracle(d, r)
    assert cert.verify() and cert == mod.solve(d, r)
    assert cert.L <= adaptive <= cert.U and cert.L == cert.U == adaptive
    assert cert.static_value == static
    assert cert.gain == static - cert.U == (d-1 if r >= 2 else 0)
    assert cert.buy_beacon == (r >= 2)
    for tag, dates in enumerate(cert.policy):
        assert len(dates) + int(cert.buy_beacon) <= r
        for t, s in product(range(r+1), (-1, 1)):
            leaves = (s if tag == t else 0,) * (d-1)
            x = (0, *leaves) if t in dates else None
            u = cert.action(tag if cert.buy_beacon else None, t, x)
            assert max(abs(sum(leaves)-u+e) for e in (-1, 1)) <= cert.U
    assert cert.relative_gap == (cert.U-cert.L)/max(abs(cert.L), 1e-12)
    assert not replace(cert, L=cert.L+1).verify()
    assert not replace(cert, policy=tuple((0,)*(r+1) for _ in range(r+1))).verify()
    assert not replace(cert, dual=()).verify()
    assert not replace(cert, buy_beacon=not cert.buy_beacon).verify()
    assert not replace(cert, adaptive_search=replace(cert.adaptive_search, cuts=())).verify()
    assert not replace(cert, static_value=cert.static_value+1).verify()


def test_pre_read_information_is_enforced():
    blind = solver().solve(2, 1)
    with pytest.raises(ValueError):
        blind.action(0, 0, (0, 1))  # tag not purchased
    adaptive = solver().solve(2, 2)
    with pytest.raises(ValueError):
        adaptive.action(None, 0, (0, 1))  # beacon missing
    with pytest.raises(ValueError):
        adaptive.action(0, 1, (0, 0))  # unpurchased window


def test_lean_positive_family_and_gap_registered():
    inventory = (PROOFS / 'Inventory.lean').read_text()
    script = (PROOFS.parents[2] / 'scripts/verify_lean_axioms.sh').read_text()
    names = re.findall(rf'^#print axioms AroProofs\.{MODULE}\.(\w+)$', inventory, re.M)
    assert {'coupling_witness', 'adaptive_minimum', 'static_minimum', 'strict_dimension_gap',
            'one_purchase_minimum'} <= set(names)
    assert all(f'``AroProofs.{MODULE}.{name}' in script for name in names)


@pytest.mark.parametrize('d,r', [(1,2), (2,0), (2,-1), (0,0), (None,2), (2,None), (2,True), (2,1.5)])
def test_outside_strict_family(d, r):
    with pytest.raises(ValueError):
        solver().solve(d,r)
