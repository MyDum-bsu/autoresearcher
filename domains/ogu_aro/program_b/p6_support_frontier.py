"""Support-sensitive certified bounds for AR3-08's scalar durable inventory.

Normalized [0,1] demands, sum(z)<=gamma, strictly causal nonnegative orders,
zero initial inventory, nonnegative inventory after each delivery. The terminal
buffer extension allows nonnegative deterministic demand offsets and one common
positive width. See research/ASTRA_S1_P6_BOUNDS.md.
"""
from dataclasses import dataclass
from fractions import Fraction as F


@dataclass(frozen=True)
class SupportBounds:
    lower: F
    upper: F
    upper_witness: str
    aro: F


def support_bounds(T: int, gamma: int, s: int, c=10, h=1) -> SupportBounds:
    if (type(T) is not int or type(gamma) is not int or type(s) is not int
            or not 1 <= gamma <= T or not 0 <= s <= T*(T-1)//2):
        raise ValueError('invalid horizon, budget or raw slope count')
    if any(type(v) not in (int, F) or v <= 0 for v in (c, h)):
        raise ValueError('positive exact costs required')
    c, h = F(c), F(h)
    # On the zero path, orders through date t cannot distinguish a change
    # in a demand column which no such order reads.
    required = [min(gamma, max(1, j-s)) for j in range(1, T+1)]
    blind = c*required[-1] + h*sum(required)
    base = c+h*T+max(0, c-h)*min(gamma, T-1)
    aro = c+h*T+max(0, c-h)*(gamma-1)
    static = c*gamma+h*sum(min(j, gamma) for j in range(1, T+1))
    upper, witness = static, 'static'
    if s >= T-1 and base <= static:
        upper, witness = base, 'one_lag'
    lower = max(aro, blind)
    if lower > upper:
        raise ArithmeticError('inconsistent analytic bounds')
    return SupportBounds(lower, upper, witness, aro)


@dataclass(frozen=True)
class TerminalBufferRule:
    """Offsets in raw demand units. theta interpolates two feasible cumulative plans."""
    lo: tuple
    width: F
    gamma: int
    c: F
    h: F
    theta: F
    lower: F
    upper: F

    def order(self, history):
        """Raw production at the current date; history consists of past RAW demands."""
        t = len(history)
        if not 0 <= t < len(self.lo):
            raise ValueError('not a decision date')
        z = [(x-self.lo[j])/self.width for j,x in enumerate(history)]
        if any(not 0 <= x <= 1 for x in z) or sum(z) > self.gamma:
            raise ValueError('observation outside the budget')
        if t == 0:
            normalized = 1
        elif t < len(self.lo)-1:
            normalized = z[-1]
        else:
            a = 2*self.h/(self.c+self.h)
            tangent = (1-a)*(self.gamma-1-sum(z[:-1])) + a*z[-1]
            normalized = (1-self.theta)*z[-1] + self.theta*tangent
        return self.lo[t] + self.width*normalized


def terminal_buffer_rule(lo, width, gamma, c=10, h=1):
    """Two-sided raw dense-LDR interval; at the buffer threshold the rule is ARO-optimal."""
    lo = tuple(lo)
    if (len(lo) < 2 or any(type(x) not in (int, F) for x in (*lo,width,c,h))
            or min(lo) < 0 or not 0 < h <= c or width <= 0
            or type(gamma) is not int or not 1 <= gamma < len(lo)):
        raise ValueError('require nonnegative offsets, exact width>0, c>=h>0 and 1<=G<T')
    c,h,width = map(F,(c,h,width))
    threshold = width*(c-h)/(c+h)
    theta = min(F(1), lo[-1]/threshold) if threshold else F(1)
    lower = c*sum(lo) + width*(c*gamma+h*(len(lo)-gamma+1))
    upper = lower + width*(1-theta)*(c-h)
    return TerminalBufferRule(lo,width,gamma,c,h,theta,lower,upper)
