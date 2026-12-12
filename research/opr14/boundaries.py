"""Independent rational LP checks and symbolic attempts to violate the boundaries."""

import json
from fractions import Fraction as Q
from itertools import product

import z3

from domains.ogu_aro import OguAroDomainAdapter

from .game import Group, Instance, play, require
from .oracle import attack


def rational_grid() -> int:
    """All 180 two-item fixed-early games, including ties and saturating budgets."""
    adapter = OguAroDomainAdapter()
    count = 0
    for a, b, c, d in product((0, 1), (0, 1, 3), (0, 1), (0, 1, 3)):
        for g in (0, Q(1, 3), 1, Q(3, 2), 2):
            x = Instance((Group(((5, a, b), (5, c, d)), 1),), g)
            result = adapter.run_oracle(
                "exact_lp",
                [0, 0, -1],
                A_ub=[[1, 1, 0], [1, 0, 0], [0, 1, 0], [-b, 0, 1], [0, -d, 1]],
                b_ub=[g, 1, 1, a, c],
            )
            require(result.status == "optimal", x, result)
            z1, z2, score = result.x
            _, realized = play(x, ((),), ((z1, z2),))
            require(-result.objective == score == realized == attack(x, ((),)).value, x, result)
            count += 1
    require(count == 180, "empty LP grid")
    return count


def symbolic() -> dict:
    """All SMT queries are encoded here over exact reals. Unknown is a failure."""
    checks = {}

    def test(name, *formula):
        s = z3.SolverFor("QF_NRA")
        s.add(*formula)
        status = s.check()
        if status == z3.sat:
            raise ArithmeticError(name, s.model().sexpr(), s.sexpr())
        require(status == z3.unsat, name, status, s.sexpr())
        checks[name] = str(status)

    q, z, gap, margin = z3.Reals("q z gap margin")
    test(
        "H_signed_attacks",
        q >= 0,
        z >= 0,
        margin > 0,
        z + q * margin + gap <= 0,
        z + q * margin - gap <= 0,
        z3.Or(gap != 0, q != 0, z != 0),
    )
    a, b, u, v, t = z3.Reals("a b u v t")
    test(
        "P_affine_min",
        t >= 0,
        t <= 1,
        z3.If(t * a + (1 - t) * b <= t * u + (1 - t) * v, t * a + (1 - t) * b, t * u + (1 - t) * v)
        < t * z3.If(a <= u, a, u) + (1 - t) * z3.If(b <= v, b, v),
    )
    c, d, x, r, y = z3.Reals("c d x r y")
    test(
        "A_inverse",
        c >= 0,
        d >= 0,
        x >= 0,
        r >= 0,
        y >= 0,
        y <= 1,
        z3.Xor(
            c * y + z3.If(d * y > r, d * y - r, 0) <= x, z3.And(c * y <= x, (c + d) * y <= x + r)
        ),
    )
    price = z3.Real("larger_price")
    test(
        "A_round_charge",
        price >= r,
        d >= 0,
        y >= 0,
        z3.If(d * y > price, d * y - price, 0) > z3.If(d * y > r, d * y - r, 0),
    )
    return checks


if __name__ == "__main__":
    print(json.dumps({"exact_lp": rational_grid(), "z3": symbolic()}, sort_keys=True, indent=2))
