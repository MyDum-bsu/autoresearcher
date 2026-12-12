"""Explicit H1 / H2 constructions. Multiplicities keep the stress suite small."""

from collections.abc import Iterator
from dataclasses import dataclass
from fractions import Fraction as Q
from itertools import chain, repeat
from math import ceil, gcd, isqrt, prod

from .game import Group, Instance, rational, require, total

type Ordinary = tuple[int, int]  # denominator, flag (2 forces the item to remain)
type Triple = tuple[int, int, int]


def primes_above(u: int, count: int) -> tuple[int, ...]:
    result = []
    for n in range(u + 1, 32 * u * u + 1):
        if all(n % d for d in range(2, isqrt(n) + 1)):
            result.append(n)
            if len(result) == count:
                return tuple(result)
    raise ArithmeticError("prime bound", u, count)


@dataclass(frozen=True)
class Block:
    product: int
    inverse: int
    copies: int

    @property
    def denominator(self) -> int:
        return self.product * self.inverse


@dataclass(frozen=True)
class Encoding:
    primes: tuple[int, ...]
    blocks: tuple[Block, ...]
    target: int

    def ordinary(self) -> Iterator[Ordinary]:
        """Expand only for small examples. Every copy is an independent indexed item."""
        for p in self.primes:
            yield from repeat((p, 2), p - 1)
        for b in self.blocks:
            yield b.denominator, 1
            yield from repeat((b.inverse, 1), b.copies)
        yield from repeat((2, 1), 2 * self.target)


def encode(h: int, edges: tuple[Triple, ...]) -> Encoding:
    require(h >= 3 and h % 3 == 0, "universe")
    u = max(h, len(edges))
    ps = primes_above(u, h)
    blocks = []
    for edge in edges:
        require(len(edge) == len(set(edge)) == 3 and set(edge) <= set(range(h)), "edge")
        p = prod(ps[j] for j in edge)
        t = sum(p // ps[j] for j in edge)
        residue = pow(t, -1, p)
        k = next(b for b in range(residue, (h + 1) * p + 1, p) if all(gcd(b, q) == 1 for q in ps))
        a, rem = divmod(k * t - 1, p)
        require(rem == 0 and 0 <= a < k, "inverse", p, t, k, a)
        blocks.append(Block(p, k, a))
    w = sum(p - 1 for p in ps) + sum(1 + b.copies for b in blocks)
    return Encoding(ps, tuple(blocks), w)


def anchors(ordinary: tuple[Ordinary, ...], w: int, gamma: Q) -> tuple[Instance, int]:
    """Map a residual-weight instance to the original, unscaled game."""
    g = rational(gamma)
    m = len(ordinary)
    require(g > 0 and m > 0 and 0 <= w <= m, "gadget parameters")
    require(all(type(d) is int and d >= 2 and h in (1, 2) for d, h in ordinary), "denominator")
    scale = 4 * m * g.denominator
    level = scale + 2 * max(d for d, _ in ordinary) + 2
    bound = g * scale + level * (m - w) - sum(h for _, h in ordinary)
    require(bound.denominator == 1 and bound >= 0, "threshold")
    first = level - 1
    items = tuple(
        chain(
            ((first, level - h * d, scale * d) for d, h in ordinary),
            repeat((first, 0, scale), ceil(g)),
        )
    )
    return Instance((Group(items, ceil(g) + m - w),), g), int(bound)


def expected(ordinary: tuple[Ordinary, ...], w: int, s: tuple[int, ...]) -> bool:
    return (
        all(i < len(ordinary) and ordinary[i][1] == 1 for i in s)
        and total(1 - Q(1, d) for i, (d, _) in enumerate(ordinary) if i not in s) == w
    )


def narrow_gap(t: int) -> tuple[Instance, int, Q]:
    """Generate integer instances whose gap to the decision threshold is 6/product."""
    require(t >= 2, "at least two primes")
    # The bound for primes_above takes count <= u, so use a direct trial loop here.
    ps = []
    for p in range(3, 32 * (t + 1) ** 2 + 1, 2):
        if all(p % d for d in range(3, isqrt(p) + 1, 2)):
            ps.append(p)
        if len(ps) == t:
            break
    require(len(ps) == t, "prime count")
    product = prod(ps)
    ordinary = tuple((p, 2) for p in ps for _ in range(pow(product // p, -1, p)))
    k = total(Q(1, d) for d, _ in ordinary) - Q(1, product)
    require(k.denominator == 1 and k > 0, "CRT")
    x, b = anchors(ordinary, len(ordinary) - int(k), Q(1))
    return x, b, Q(6, product)
