"""Matched memory bounds for a persistent, intermittently visible parameter.

Hidden linear dynamics h[0]=0, h[t+1]=h[t]+theta with theta'=theta.
The observation is theta initially and zero thereafter. No interim controls
or external writable state are available. Terminal loss is |h[T]-u+w|,
|u| <= T*a, theta in [-a,a], w in [-d,d]. Thus the unavoidable full-history
cost is d. Memory is charged *between* observations, including the last
cut before selecting u. The clock is public. This is a family-specific
answer, not a covering theorem for arbitrary partially observed systems.
"""

from dataclasses import dataclass
from fractions import Fraction
from math import ceil

from engine.certificates import TwoSidedCertificate, make_certificate, verify_certificate

from . import rational


@dataclass(frozen=True)
class MemoryProblem:
    horizon: int
    radius: Fraction
    disturbance: Fraction

    def __post_init__(self):
        if type(self.horizon) is not int or self.horizon < 1:
            raise ValueError("positive horizon required")
        for name in ("radius", "disturbance"):
            value = rational(getattr(self, name))
            if value < 0:
                raise ValueError("negative radius")
            object.__setattr__(self, name, value)

    @staticmethod
    def cells(bits: int) -> int:
        if type(bits) is not int or bits < 0:
            raise ValueError("nonnegative integer bits required")
        return 1 << bits

    def loss(self, bits: int) -> Fraction:
        return self.horizon * self.radius / self.cells(bits)

    def min_bits(self, epsilon: Fraction) -> int | None:
        epsilon = rational(epsilon)
        if epsilon < 0:
            raise ValueError("negative tolerance")
        if self.radius == 0:
            return 0
        if epsilon == 0:
            return None  # No finite alphabet represents a nondegenerate interval exactly.
        cells = ceil(self.horizon * self.radius / epsilon)
        return (cells - 1).bit_length()

    def encode(self, theta: Fraction, bits: int) -> int:
        theta, n = rational(theta), self.cells(bits)
        if abs(theta) > self.radius:
            raise ValueError("parameter outside box")
        if not self.radius:
            return 0
        return min(n - 1, (theta + self.radius) * n // (2 * self.radius))

    def update(self, t: int, z: int, y: Fraction, bits: int) -> int:
        """Initialize from y[0]; later readings never restore erased bits."""
        if type(t) is not int or not 0 <= t < self.horizon:
            raise ValueError("invalid observation date")
        if t == 0:
            return self.encode(y, bits)
        if rational(y) != 0 or type(z) is not int or not 0 <= z < self.cells(bits):
            raise ValueError("invalid memory transition")
        return z

    def control(self, z: int, bits: int) -> Fraction:
        n = self.cells(bits)
        if type(z) is not int or not 0 <= z < n:
            raise ValueError("invalid memory symbol")
        return self.horizon * self.radius * (2 * z + 1 - n) / n

    def packing_point(self, i: int, bits: int) -> Fraction:
        """N+1 histories in N states: some two share the terminal action."""
        n = self.cells(bits)
        if type(i) is not int or not 0 <= i <= n:
            raise ValueError("invalid packing index")
        return self.radius * (2 * i - n) / n

    def certificate(self, bits: int) -> TwoSidedCertificate:
        # Adjacent packing points have the smallest target separation. At
        # least one merged target costs half this distance (triangle bound).
        lo = self.horizon * (self.packing_point(1, bits) - self.packing_point(0, bits)) / 2
        # Equal cells are translates; the two endpoints of the first closed
        # cell suffice even when the quantizer assigns a boundary to its right.
        u = self.control(0, bits)
        hi = max(abs(self.horizon * self.packing_point(i, bits) - u) for i in (0, 1))
        d = self.disturbance
        cert = make_certificate(d + lo, d + hi, d + hi, 0, "policy_class_exactness",
                                "adversarial_bound", "recursive midpoint controller")
        if not verify_certificate(cert).valid:
            raise ArithmeticError("memory packing/cover mismatch")
        return cert
