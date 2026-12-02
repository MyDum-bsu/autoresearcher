"""Exact circuit envelope for a terminal-only box-control problem with one state reading.

Generator matrices are tuples of *columns*, already propagated to terminal time
and scaled to unit boxes. Rows include hard inequalities followed by the cost
row with right hand side eta (i.e. the final component of b must be zero).
See research/ASTRA_S1_ENVELOPE.md. Intended as a small exact reference, not a
floating-point production solver.
"""
from dataclasses import dataclass
from fractions import Fraction as Q
from itertools import combinations

from verification.oracles.exact_lp import solve_exact_lp


def dot(x, y):
    return sum((a * b for a, b in zip(x, y, strict=True)), Q(0))


def support(cols, row):
    return sum((abs(dot(row, col)) for col in cols), Q(0))


def _reduce(rows, n):
    """RREF, using only the first n columns for pivot selection."""
    a = [list(map(Q, row)) for row in rows]
    k = 0
    for j in range(n):
        i = next((i for i in range(k, len(a)) if a[i][j]), None)
        if i is None:
            continue
        a[k], a[i] = a[i], a[k]
        p = a[k][j]
        a[k] = [v / p for v in a[k]]
        for i in range(len(a)):
            if i != k and (s := a[i][j]):
                a[i] = [v - s * w for v, w in zip(a[i], a[k], strict=True)]
        k += 1
    return k, a


def multipliers(rows, suffix):
    """Enumerate vertices on simplex faces, not sign strings or prefix corners."""
    m = len(rows)
    cuts = [tuple(dot(r, c) for r in rows) for c in suffix]
    rank, _ = _reduce(cuts, m)
    result = set()
    for size in range(1, min(m, rank + 1) + 1):
        for face in combinations(range(m), size):
            for cross in combinations(cuts, size - 1):
                system = [[1] * size + [1]]
                system += [[c[i] for i in face] + [0] for c in cross]
                pivots, a = _reduce(system, size)
                if pivots != size or min(row[-1] for row in a) <= 0:
                    continue
                lam = [Q(0)] * m
                for i, row in zip(face, a, strict=True):
                    lam[i] = row[-1]
                result.add(tuple(lam))
    return tuple(sorted(result))


def box_rows(size):
    for j in range(size):
        for s in (-1, 1):
            yield tuple(s * (j == k) for k in range(size))


@dataclass(frozen=True)
class Blocks:
    p0: tuple
    prefix_control: tuple
    prefix_noise: tuple
    suffix_control: tuple
    suffix_noise: tuple
    rows: tuple
    b: tuple

    def __post_init__(self):
        vecs = (self.p0, *self.prefix_control, *self.prefix_noise,
                *self.suffix_control, *self.suffix_noise, *self.rows)
        if (not self.p0 or not self.rows or len(self.b) != len(self.rows)
                or self.b[-1] != 0 or any(len(v) != len(self.p0) for v in vecs)):
            raise ValueError('inconsistent block dimensions or nonzero cost offset')
        if any(type(x) not in (Q, int) for v in (*vecs, self.b) for x in v):
            raise TypeError('provide exact rational input only')

    def master(self):
        """Return all (M,d) for M(a,eta)<=d, including the hard domain."""
        v = [support(self.suffix_noise, r) for r in self.rows]
        out = []
        for lam in multipliers(self.rows, self.suffix_control):
            t = tuple(dot(lam, col) for col in zip(*self.rows, strict=True))
            rhs = (dot(lam, self.b) - dot(lam, v) - dot(t, self.p0)
                   - support(self.prefix_noise, t) + support(self.suffix_control, t))
            out.append((tuple(dot(t, c) for c in self.prefix_control) + (-lam[-1],), rhs))
        out.extend((row + (0,), 1) for row in box_rows(len(self.prefix_control)))
        return tuple(out)

    def recover(self, x, eta):
        """First feasible basis at measured propagated nominal-plus-deviation x."""
        g = len(self.suffix_control)
        row_rhs = [(tuple(dot(r, c) for c in self.suffix_control),
                    b + eta * (i == len(self.b) - 1) - support(self.suffix_noise, r) - dot(r, x))
                   for i, (r, b) in enumerate(zip(self.rows, self.b, strict=True))]
        row_rhs.extend((row, 1) for row in box_rows(g))
        for basis in combinations(row_rhs, g):
            k, a = _reduce([(*row, b) for row, b in basis], g)
            u = tuple(r[-1] for r in a)
            if k == g and all(dot(row, u) <= b for row, b in row_rhs):
                return u
        raise ValueError('empty action fiber at supplied observation and level')


@dataclass(frozen=True)
class EnvelopeCertificate:
    prefix: tuple
    lower: Q
    upper: Q
    dual: tuple


def certify(model):
    """Optimize and then check original master primal and dual rows exactly."""
    M, b = zip(*model.master(), strict=True)
    c = (0,) * len(model.prefix_control) + (1,)
    prim = solve_exact_lp(c, A_ub=M, b_ub=b, free_vars=range(len(c)))
    if prim.status == 'infeasible':
        raise ValueError('empty hard domain')
    dual = solve_exact_lp(b, A_eq=tuple(zip(*M, strict=True)), b_eq=[-j for j in c])
    z, y = prim.x, dual.x
    if prim.status != 'optimal' or dual.status != 'optimal' or z is None or y is None:
        raise ArithmeticError('expected a finite attained LP pair')
    L, U = -dot(b, y), z[-1]
    if (min(y) < 0 or any(dot(y, col) != -j for col, j in zip(zip(*M, strict=True), c, strict=True))
            or any(dot(z, row) > rhs for row, rhs in zip(M, b, strict=True)) or L != U):
        raise ArithmeticError('inexact primal/dual envelope certificate')
    return EnvelopeCertificate(z[:-1], L, U, y)
