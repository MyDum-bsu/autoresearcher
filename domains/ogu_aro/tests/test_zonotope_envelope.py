"""Cross-check the projected model against a chronological corner LP on exact data."""
from fractions import Fraction as F
from itertools import product

import pytest

from domains.ogu_aro.program_b.zonotope_envelope import Blocks, certify, dot, multipliers
from verification.oracles.exact_lp import solve_exact_lp


def rotation(v, power):
    for _ in range(power):
        v = (v[-1], *v[:-1])
    return v


def corners(n):
    return product((-1, 1), repeat=n)


def test_mixed_normal_and_hard_domain():
    # x=0, terminal (u,u), hard x >= 1/2; cost y. Unit cost row gives -1.
    m = Blocks((0, 0), (), (), ((1, 1),), (), ((-1, 0), (0, 1)), (-F(1, 2), 0))
    assert (F(1, 2), F(1, 2)) in multipliers(m.rows, m.suffix_control)
    c = certify(m)
    assert c.lower == c.upper == F(1, 2)
    assert m.recover((0, 0), c.upper) == (F(1, 2),)
    with pytest.raises(ValueError, match='fiber'):
        m.recover((0, 0), F(1, 3))
    # Hard rows u>=1 and u<=-1 are individually feasible and the cost is zero.
    bad = Blocks((0,), (), (), ((1,),), (), ((-1,), (1,), (0,)), (-1, -1, 0))
    with pytest.raises(ValueError, match='hard domain'):
        certify(bad)


def compare_corner_lp(r, q, w):
    # A rotates coordinates, B=e_1, E=w*(1,1,0); |u|,|noise|<=1.
    n = 3
    N = r+q
    B, E = (1, 0, 0), (w, w, 0)
    rows, b = ((1, -1, 1), (-1, 1, -1), (1, 2, -1)), (3, 3, 0)
    P, K, G, Fcols = (tuple(rotation(col, N-1-t) for t in dates)
                      for col, dates in ((B, range(r)), (E, range(r)),
                                         (B, range(r, N)), (E, range(r, N))))
    m = Blocks((0,)*n, P, K, G, Fcols, rows, b)
    sol = certify(m)
    # Independent coefficient construction: propagate trajectories in time, not
    # by using the generator/rotation expansion. Maximize each future row over
    # actual suffix signs. Each prefix observation gets ONE joint suffix block.
    def run(u, noise):
        x = (0,)*n
        for a, z in zip(u, noise, strict=True):
            x = tuple(h+bb*a+ee*z for h, bb, ee in zip(rotation(x, 1), B, E, strict=True))
        return x

    columns = [run([int(j == i) for j in range(N)], [0]*N) for i in range(N)]
    scenarios = list(corners(r))
    width = r + q*len(scenarios)
    M, rhs = [], []
    for j, prefix in enumerate(scenarios):
        x = run(sol.prefix+(0,)*q, prefix+(0,)*q)
        u = m.recover(x, sol.upper)
        traj = [run(sol.prefix+u, prefix+suffix) for suffix in corners(q)]
        for i, row in enumerate(rows):
            cost = int(i == len(rows)-1)
            assert max(dot(row, y) for y in traj) <= b[i] + cost*sol.upper
            pref = [dot(row, col) for col in columns[:r]]
            cont = [dot(row, col) for col in columns[r:]]
            M.append(pref + [0]*(j*q) + cont + [0]*(q*(len(scenarios)-j-1)) + [-cost])
            rhs.append(b[i] - max(dot(row, run([0]*N, prefix+z)) for z in corners(q)))
    for i in range(width):
        for s in (-1, 1):
            M.append([s*int(i == j) for j in range(width)] + [0]); rhs.append(1)
    ref = solve_exact_lp([0]*width+[1], A_ub=M, b_ub=rhs, free_vars=range(width+1))
    assert ref.status == 'optimal' and ref.objective == sol.lower == sol.upper
    return sol.lower


@pytest.mark.parametrize(('r', 'q'), [(1, 1), (2, 1), (2, 2), (3, 1)])
@pytest.mark.parametrize('w', [F(1, 4), F(1, 2)])
def test_singular_input_columns_not_equal_n3(r, q, w):
    compare_corner_lp(r, q, w)


def test_prefix_corners_vs_small_suffix_fan():
    # With r=n commuting cyclic shifts of e1, the propagated prefix noise
    # image is a full n-cube (2^n *true* vertices, not just raw corners).
    n = 120
    K = tuple(rotation((1,)+(0,)*(n-1), t) for t in range(n))
    assert len(set(K)) == n and all(sum(k) == 1 for k in K)
    H = tuple(1+(i % 3) for i in range(n))
    c = tuple(1+(i % 5) for i in range(n))
    B = ((1,)*n,)
    row_set = (H, tuple(-x for x in H), c)
    assert len(multipliers(row_set, B)) == 5


def test_vertical_zero_width_degenerate_columns():
    m = Blocks((1,), (), ((2,),), ((0,),), ((3,),), ((-1,),), (0,))
    assert certify(m).lower == 4  # max -(1+k+f)
    assert m.recover((1,), 4) in ((-1,), (1,))
