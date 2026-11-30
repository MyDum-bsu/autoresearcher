"""Replay Program A's fixed grid; emit exact deterministic CSV to stdout."""

import csv
import json
import sys
from fractions import Fraction as F
from itertools import combinations

from engine.certificates import make_certificate, verify_certificate

from .certified_scheduler import AdaptivePolicy, ImpulseRegister, greedy, optimize, uniform
from .memory_tradeoff import MemoryProblem


def instances(t):
    # A single row sums independent block costs. In the second instance,
    # two terminal rows share small early impulses but have distinct peaks.
    a = tuple((-1)**i for i in range(t))
    b = tuple(1+i%2 for i in range(t))
    e = tuple(1+i%3 for i in range(t))
    data = (a, b, e, (1,)*t, tuple(F(1, v) for v in e))
    yield "decoupled", ImpulseRegister(*data, (tuple(F(i+1, t) for i in range(t)),))
    shared = tuple(F(i+1, 4*t*t) for i in range(t-2))
    yield "shift_bottleneck", ImpulseRegister(*data, ((*shared, 1, 0), (*shared, 0, 1)))


def sweep():
    for t in (3, 4, 5, 6, 8, 10):
        for regime, dynamics in instances(t):
            problem = dynamics.project()
            for r in (1, 2):
                search = optimize(problem, r)
                adaptive = AdaptivePolicy(problem, r)
                enumerated = [problem.value(s) for s in combinations(range(t), r)]
                lower = search.certificate.lower_bound
                if lower != min(enumerated) or lower != adaptive.certificate.lower_bound:
                    raise ArithmeticError("independent scheduling oracles disagree")
                row = {"T": t, "r": r, "regime": regime, "offline_schedule": str(search.schedule),
                       "L": lower, "U": search.certificate.upper_bound,
                       "gap": search.certificate.upper_bound - lower,
                       "bb_nodes": search.nodes, "bb_policy_evals": search.schedule_evaluations,
                       "brute_policy_evals": len(enumerated), "brute_value": min(enumerated),
                       "dual_cover": json.dumps([
                           ["".join(map(str, prefix)), list(map(str, weights))]
                           for prefix, weights in search.leaves], separators=(",", ":")),
                       "adaptive_L": adaptive.certificate.lower_bound,
                       "adaptive_U": adaptive.certificate.upper_bound}
                for name, dates in (("uniform", uniform(problem, r)), ("greedy", greedy(problem, r)),
                                    ("full_info", tuple(range(t)))):
                    # Fixed schedule: lower endpoint adversary vs constructive
                    # upper on the continuous box, attained by all-ones noise.
                    lo = problem.value(dates)
                    hi = dynamics.replay(dates, dynamics.noise_radius)
                    cert = make_certificate(lo, hi, hi, 0, "policy_class_exactness",
                                            "adversarial_bound", "observe and cancel")
                    if not verify_certificate(cert).valid:
                        raise ArithmeticError("fixed-schedule certificate mismatch")
                    row.update({f"{name}_schedule": str(dates), f"{name}_L": lo, f"{name}_U": hi})
                memory = MemoryProblem(t, F(1), F(1, 5))
                b = memory.min_bits(F(1, 20))
                mem_cert = memory.certificate(b)
                row.update(memory_eps="1/20", memory_bits=b, memory_L=mem_cert.lower_bound,
                           memory_U=mem_cert.upper_bound, memory_history_value=memory.disturbance)
                yield row


def main():
    writer = None
    for row in sweep():
        if writer is None:
            writer = csv.DictWriter(sys.stdout, list(row), lineterminator="\n")
            writer.writeheader()
        writer.writerow(row)


if __name__ == "__main__":
    main()
