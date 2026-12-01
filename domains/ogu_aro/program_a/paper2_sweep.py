"""Write Paper 2's exact tables to an existing output directory."""

import argparse
import csv
import json
import subprocess
import sys
from fractions import Fraction
from math import comb
from pathlib import Path

from .memory_tradeoff import MemoryProblem
from .sweep import instances, sweep

ROOT = Path(__file__).resolve().parents[3]
O4 = ROOT / "research/counterexamples/O4-supermodular-synergy/checks/check_o4_synergy.py"


def phase_rows():
    """One budget comparison per row, followed by three independent lattice controls."""
    projections = {}
    for row in sweep():
        t, r, regime = row["T"], row["r"], row["regime"]
        if t not in projections:
            projections[t] = {name: plant.project() for name, plant in instances(t)}
        value = projections[t][regime].value
        i, j = t - 2, t - 1
        v0, vi, vj, vij = (value(s) for s in ((), (i,), (j,), (i, j)))
        exhaustive = comb(t, r)
        if row["brute_policy_evals"] != exhaustive:
            raise ArithmeticError("incomplete size-r enumeration")
        yield {
            "T": t, "r": r, "regime": regime, "pair_i": i, "pair_j": j,
            "V_empty": v0, "V_i": vi, "V_j": vj, "V_ij": vij,
            "defect": vi + vj - v0 - vij,
            **{k: row[k] for k in ("L", "U", "gap", "brute_value", "adaptive_L", "adaptive_U",
                                   "uniform_L", "uniform_U", "greedy_L", "greedy_U",
                                   "full_info_L", "full_info_U", "bb_nodes", "bb_policy_evals")},
            "chosen_dates": row["offline_schedule"].strip("(),").replace(", ", ";"),
            "uniform_dates": row["uniform_schedule"].strip("(),").replace(", ", ";"),
            "greedy_dates": row["greedy_schedule"].strip("(),").replace(", ", ";"),
            "binomial": exhaustive, "prefix_difference": exhaustive - row["bb_nodes"],
            "policy_evals_saved": exhaustive - row["bb_policy_evals"],
        }

    controls = json.loads(subprocess.check_output([sys.executable, "-B", str(O4)], cwd=ROOT))
    for name in ("submodular_early_dominance_1d", "late_dominance_1d", "supermodular_synergy_4d"):
        control = controls[name]
        v = control["V"]
        yield {"T": 3, "regime": name, "pair_i": 1, "pair_j": 2, "V_empty": v["empty"],
               "V_i": v["r1"], "V_j": v["r2"], "V_ij": v["r12"],
               "defect": control["submodularity_defect"]}


def memory_rows():
    for t in (1, 3, 5, 10):
        problem = MemoryProblem(t, Fraction(1), Fraction(1, 5))
        tolerances = {problem.loss(b) for b in range(9)} | {Fraction(1, 20)}
        for eps in sorted(tolerances, reverse=True):
            bits = problem.min_bits(eps)
            cert = problem.certificate(bits)
            loss = cert.upper_bound - problem.disturbance
            previous = problem.loss(bits - 1) if bits else None
            if cert.lower_bound != cert.upper_bound or loss > eps or (bits and previous <= eps):
                raise ArithmeticError("bit threshold not bracketed")
            yield {"T": t, "a": problem.radius, "d": problem.disturbance, "epsilon": eps,
                   "bits": bits, "L": cert.lower_bound, "U": cert.upper_bound,
                   "loss_L": cert.lower_bound - problem.disturbance, "loss_U": loss,
                   "loss_one_bit_less": "" if previous is None else previous,
                   "dyadic_boundary": int(loss == eps), "loss_display": float(loss)}


def write_csv(path, rows):
    with path.open("w", encoding="ascii", newline="") as output:
        first = next(rows)
        writer = csv.DictWriter(output, first.keys(), lineterminator="\n")
        writer.writeheader()
        writer.writerow(first)
        writer.writerows(rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    out = parser.parse_args().out
    write_csv(out / "phase_map.csv", phase_rows())
    write_csv(out / "memory_tradeoff.csv", memory_rows())


if __name__ == "__main__":
    main()
