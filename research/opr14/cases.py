"""Fixed test populations. No dependence on the implementation or oracle."""

from collections.abc import Iterator
from fractions import Fraction as Q
from random import Random

from .game import Group, Instance
from .reductions import anchors, narrow_gap

SEED = 260216465
RANDOM_COUNT = 576
type Case = tuple[str, Instance, Q]


def named_cases() -> Iterator[Case]:
    a = (2, 0, 1)
    b = (10, 1, 2)
    hard = [
        ("single", 0, [(1, [(7, 3, 10)])]),
        ("observe", 1, [(1, [a, a])]),
        ("shared", 1, [(1, [a]), (1, [a])]),
        ("level-crossing", 1, [(1, [(3, 0, 3), (4, 0, 2)])]),
        ("equal-prefix", Q(5, 3), [(2, [b, b, (9, 3, 0), (2, 5, 1)])]),
        ("all-free", 1, [(2, [(0, 0, 0)] * 4)]),
        ("free-recourse", Q(1, 3), [(1, [(99, 0, 0), b]), (1, [(0, 5, 7), a])]),
        ("excess-early", 1, [(1, [(0, 2, 5)] * 4), (2, [b, b, b])]),
        ("zero-nominal", Q(1, 7), [(2, [(7, 0, d) for d in (13, 11, 7, 5, 3, 2)])]),
        ("zero-width", 2, [(3, [(3, 1, 0), (2, 3, 0), (2, 1, 0), (3, 2, 0)])]),
        ("full", Q(3, 2), [(4, [(5, 1, 6), (4, 3, 2), (3, 2, 9), b])]),
        ("saturated", 100, [(3, [a, b, (0, 0, 1)]), (1, [b, b])]),
        ("early-ties", Q(1, 2), [(2, [(1, 3, 5), (1, 3, 1), (1, 0, 2), (1, 1, 0)])]),
        ("high-tie", Q(2, 5), [(2, [(3, 1, 1), (3, 2, 0), (3, 0, 2), (3, 1, 1)])]),
        ("three-groups", Q(4, 3), [(1, [a, b]), (1, [b, (5, 0, 3)]), (2, [b, b, a])]),
        ("coprime", 1, [(2, [(12, Q(1, p), p) for p in (2, 3, 5, 7, 11)])]),
        ("tiny-budget", Q(1, 10**45), [(1, [(1, 0, 3), (2, 0, 1)])]),
        ("near-integer", 1 + Q(1, 10**42), [(1, [a, b]), (1, [a, a])]),
        ("huge", 1, [(1, [(10**120, 0, 10**90), (10**82, 1, 10**100), b])]),
        ("tiny-cost", Q(3, 8), [(1, [(1, Q(1, 10**120), 0), (2, 0, 3)])]),
        ("dyadic", Q(3, 2), [(2, [(2**70, 0, 2**78), (2**50, 1, 2**74), b])]),
        ("zero-budget", 0, [(1, [a, b]), (1, [(2, 4, 1)])]),
        ("long-tie", 1, [(2, [a] * 9)]),
        ("common-C", Q(1, 2), [(3, [(3, i % 2, i + 1) for i in range(6)])]),
    ]
    for j, (label, g, parts) in enumerate(hard):
        yield label, Instance(tuple(Group(tuple(row), p) for p, row in parts), g), Q(1, 2 + j % 5)
    for i, g in enumerate((Q(1, 17), Q(1), Q(18, 17), Q(3, 2), Q(2))):
        for j, items in enumerate((((2, 2), (2, 1), (2, 1)), ((2, 2), (3, 1), (6, 1), (5, 2)))):
            x, _ = anchors(items, j + 1, g)
            yield f"anchors-{i}-{j}", x, Q(1, 4)
    for t in range(2, 5):
        yield f"gap-{t}", narrow_gap(t)[0], Q(1, 3)


def cases(count: int = RANDOM_COUNT) -> Iterator[Case]:
    yield from named_cases()
    rng = Random(SEED)
    for i in range(count):
        groups = []
        ng = (1, 2, 1, 3)[i % 4]
        regime = (i // 4) % 6
        common = rng.randint(1, 13)
        for _ in range(ng):
            n = rng.randint(2, {1: 7, 2: 4, 3: 3}[ng])
            p = rng.randint(1, n)
            if regime == 1:
                p = min(p, 2)
            items = []
            for _ in range(n):
                a, c, d = rng.randint(0, 18), rng.randint(0, 10), rng.randint(0, 24)
                if regime == 1:
                    a, c, d = a % 4, c % 3, d % 3
                elif regime == 2:
                    a = common
                elif regime == 3:
                    a, c, d = (
                        Q(a, rng.randint(1, 9)),
                        Q(c, rng.randint(1, 9)),
                        Q(d, rng.randint(1, 9)),
                    )
                elif regime == 4:
                    c, d = 0, rng.choice((2, 3, 5, 7, 11, 13))
                elif regime == 5:
                    a, c, d = a + 1, c % 3, d * 3
                items.append((a, c, d))
            groups.append(Group(tuple(items), p))
        gamma = rng.choice((0, Q(1, 7), Q(1, 3), Q(2, 3), 1, 1, Q(5, 4), Q(7, 3), 3, Q(17, 5)))
        eps = rng.choice((Q(1), Q(1, 2), Q(1, 3), Q(1, 4), Q(1, 5), Q(2, 7)))
        yield f"random-{i:04d}", Instance(tuple(groups), gamma), eps
