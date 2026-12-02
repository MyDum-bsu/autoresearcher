"""Small full-policy LP falsifier: no substitution of the analytic policy in the LP."""
from fractions import Fraction as F
from itertools import combinations, product

import pytest

from domains.ogu_aro.program_b.p6_support_frontier import support_bounds, terminal_buffer_rule
from verification.oracles.exact_lp import solve_exact_lp


def solve_mask(T, G, c, h, mask):
    # A vertex of the box with one integer cardinality cap is binary:
    # two fractional entries allow a transfer, one cannot bind the cap alone.
    cols = [(t, None) for t in range(T)] + list(mask)
    m, rhs = [], []
    for z in product((0, 1), repeat=T):
        if sum(z) > G:
            continue
        cumulative = [0]*len(cols)
        cost = [0]*len(cols)
        holding_offset = 0
        for j in range(T):
            order = [int(t == j)*(1 if s is None else z[s]) for t, s in cols]
            m.append([-v for v in order]+[0]); rhs.append(0)
            cumulative = [a+b for a,b in zip(cumulative,order,strict=True)]
            demand = sum(z[:j+1])
            m.append([-v for v in cumulative]+[0]); rhs.append(-demand)
            cost = [u+c*v+h*w for u,v,w in zip(cost,order,cumulative,strict=True)]
            holding_offset += h*demand
        m.append(cost+[-1]); rhs.append(holding_offset)
    result = solve_exact_lp([0]*len(cols)+[1], A_ub=m, b_ub=rhs, free_vars=range(len(cols)+1))
    assert result.status == 'optimal'
    return result.objective


@pytest.mark.parametrize(('T','G','c','h'), [(2,1,10,1),(3,2,10,1),(3,2,1,3),(3,3,3,1)])
def test_all_masks(T, G, c, h):
    slots = [(t,s) for t in range(T) for s in range(t)]
    for budget in range(len(slots)+1):
        # Every smaller support is contained in a mask with this cardinality.
        optimum = min(solve_mask(T, G, c, h, mask) for mask in combinations(slots,budget))
        interval = support_bounds(T,G,budget,c,h)
        assert interval.lower <= optimum <= interval.upper
        if budget == 0 or G == 1 or (budget >= T-1 and (c<=h or G==T)):
            assert interval.lower == optimum == interval.upper


def test_nontrivial_support_exclusion():
    T, G = 120, 60
    upper = support_bounds(T, G, T-1).upper
    assert support_bounds(T,G,60).lower > upper
    assert upper-support_bounds(T,G,T-1).aro == 9


@pytest.mark.parametrize(('T','G','delta','buffer'), [
    (4,2,2,5), (6,3,1,F(9,11)), (5,3,2,F(3,4)), (3,1,1,0), (4,3,1,0)])
def test_raw_terminal_buffer(T, G, delta, buffer):
    lo = (2,3,1,5) if (T,G,buffer) == (4,2,5) else (1,)*(T-1)+(buffer,)
    rule = terminal_buffer_rule(lo,delta,G)
    worst = None
    for z in product((0,1),repeat=T):
        if sum(z)>G:
            continue
        demand = tuple(base+delta*x for base,x in zip(lo,z,strict=True))
        stock = cost = 0
        for j in range(T):
            raw = rule.order(demand[:j]); stock += raw-demand[j]
            assert stock >= 0 and raw >= 0
            cost += 10*raw + stock
        worst = cost if worst is None else max(worst,cost)
    assert rule.lower <= worst == rule.upper
    if buffer >= F(9,11)*delta:
        assert rule.lower == rule.upper
    if lo == (2,3,1,5):
        assert rule.upper == 156 < F(2046,13)  # refuted AR3-08 dense lower
