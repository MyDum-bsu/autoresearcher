"""Small exact ablations supplementing the O4, G1, D1, D2 and P1 witnesses."""

from fractions import Fraction as F
from itertools import product

from sympy import Interval, symbols

from .certified_scheduler import ScheduleProblem, optimize, verify_search
from .memory_tradeoff import MemoryProblem


def check():
    controls = (0, 1)
    local = min(u + 1 - v for u, v in product(controls, repeat=2))
    tied = min(u + 1 - u for u in controls)
    if (local, tied) != (0, 1):
        raise ArithmeticError("tied controls no longer separate the product")
    actions = Interval.Lopen(0, 1)
    if actions.inf != 0 or actions.contains(0):
        raise ArithmeticError("the open endpoint should be an unattained infimum")

    def defect(f, u, v):
        return f(u + v) + f(0) - f(u) - f(v)

    def capped(x):
        return min(x, 1)

    if (defect(lambda x: x*x, 1, 1), defect(capped, 1, 1), defect(capped, 2, -1)) != (2, -1, 1):
        raise ArithmeticError("missing concavity or sign ablation")
    for weights, f in (((1, 0, 1), lambda x: x), ((0, 1, 0), lambda x: -x)):
        left, middle, right = (-f(w) for w in weights)
        if middle <= max(left, right):
            raise ArithmeticError("singleton sublevel hole not reproduced")

    # With one observed impulse of radius 1 and cap 1/2, clipping is
    # attainable; the endpoint w=1 bounds every admissible policy from below.
    cap = F(1, 2)
    residual = Interval(1-cap, 1+cap)
    if residual.inf != cap or residual.contains(0):
        raise ArithmeticError("saturation ablation failed")
    unit = (-1, 1)
    # Two impulses never occur together. Adding their supports is invalid.
    joint_paths = [(w, 0) for w in unit] + [(0, w) for w in unit]
    if max(abs(u) + abs(v) for u, v in joint_paths) != 1:
        raise ArithmeticError("joint support control failed")
    if ScheduleProblem(((1, 1),)).value(()) != 2:
        raise ArithmeticError("rectangular control failed")
    # Compare legal locked slots with two different changes in chronology.
    impulse = symbols("w", real=True)
    free_read_control = -impulse
    if (impulse + free_read_control != 0
            or ScheduleProblem(((1,),)).value(()) != 1):
        raise ArithmeticError("a free read lets a zero-budget policy cancel")
    old_slot = impulse  # first action zero; only the next slot may normally be written
    feedback = -old_slot
    if (old_slot + feedback != 0
            or ScheduleProblem(((1, 0),)).value((1,)) != 1):
        raise ArithmeticError("timing/writeback separation failed")
    # For a negative coefficient the adversary need not take an endpoint:
    # any |u|<=1 admits w=-u, while -|w+u| is everywhere nonpositive.
    if max(-abs(w) for w in (-1, 0, 1)) != 0 or max(-abs(w) for w in unit) != -1:
        raise ArithmeticError("nonnegative-row ablation failed")
    p = ScheduleProblem(((1, 0), (0, 1)))
    result = optimize(p, 1)
    if not verify_search(p, 1, result) or len(result.leaves) < 2:
        raise ArithmeticError("integrality gap requires a nontrivial cover")
    # A free writable real register stores theta verbatim, even with b=0.
    # The identities are affine on the entire interval, not a grid estimate.
    problem = MemoryProblem(3, 1, 0)
    theta = symbols("theta", real=True)
    register = theta
    target = sum(theta for _ in range(problem.horizon))
    if target - problem.horizon*register != 0 or problem.certificate(0).lower_bound != 3:
        raise ArithmeticError("uncharged memory control failed")
    terminal_noise = -theta
    if theta + terminal_noise != 0 or MemoryProblem(1, 1, 1).certificate(0).lower_bound != 2:
        raise ArithmeticError("correlated terminal disturbance control failed")


if __name__ == "__main__":
    check()
    print("Program A sharpness controls passed")
