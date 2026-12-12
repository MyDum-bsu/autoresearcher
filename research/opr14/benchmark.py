"""Time the three algorithms on the frozen inputs with exact rescoring outside the timer."""

import argparse
import csv
import json
import platform
from fractions import Fraction as Q
from hashlib import sha256
from pathlib import Path
from statistics import median
from time import process_time_ns

from .algorithms import exact, fptas, static_bound
from .cases import cases
from .game import check_plan, require
from .oracle import attack
from .relaxation import fast_fptas, relax, rounded

HERE = Path(__file__).parent
RECEIPT = HERE / "receipts" / "benchmark.csv"
ORDER = ("P", "A", "fast")
REPEATS = 3


def run():
    with RECEIPT.open(encoding="utf8", newline="") as stream:
        inputs = list(csv.DictReader(stream))
    population = tuple(cases())
    require(len(population) == len(inputs) == 613, "changed population")
    tests = {
        "P": lambda x, _eps: exact(x),
        "A": fptas,
        "fast": fast_fptas,
    }
    durations = {key: [] for key in tests}
    baseline = {}
    for j in range(REPEATS):
        for key in ORDER[j:] + ORDER[:j]:
            method = tests[key]
            start = process_time_ns()
            results = [method(x, eps) for _, x, eps in population]
            durations[key].append(process_time_ns() - start)
            require(results == baseline.setdefault(key, results), "policy drift", key)
    digest = sha256()
    maxima = {}
    strict = dict.fromkeys(ORDER, 0)
    branches = {"static_exact": 0, "within_tolerance": 0, "DP": 0}
    for i, ((name, x, eps), ref) in enumerate(zip(population, inputs, strict=True)):
        v = Q(ref["V=P"])
        require(name == ref["id"] and Q(ref["epsilon"]) == eps, name)
        safe = static_bound(x)
        if not x.gamma or not safe.upper:
            branches["static_exact"] += 1
        else:
            f = relax(x)
            inc = min(safe.upper, *(p.upper for p in rounded(x, f)))
            branches["within_tolerance" if inc <= (1 + eps) * f.value else "DP"] += 1
        for key in ORDER:
            p = baseline[key][i]
            value = attack(x, p.early).value
            unrounded = check_plan(x, p)
            require(v <= value <= unrounded <= p.upper <= (1 + eps) * v, name, key)
            if key == "P":
                require(v == p.upper, name)
            if key == "A":
                require(
                    (value, unrounded, p.upper) == tuple(Q(ref[k]) for k in ("J_A", "F_A", "U_A")),
                    name,
                )
            strict[key] += value > v
            digest.update(repr((key, name, p, v, value, unrounded)).encode())
            if v:
                for measure, numerator in (("policy", value), ("bound", p.upper)):
                    label = f"{key}_{measure}"
                    ratio = numerator / v
                    if label not in maxima or ratio > Q(maxima[label]["ratio"]):
                        maxima[label] = {"id": name, "epsilon": str(eps), "ratio": str(ratio)}
    cpu = Path("/proc/cpuinfo")
    model = "unknown"
    if cpu.exists():
        model = next(
            (
                s.split(":", 1)[1].strip()
                for s in cpu.read_text().splitlines()
                if s.startswith("model name")
            ),
            model,
        )
    return {
        "measurements": {
            "python": platform.python_version(),
            "machine": platform.machine(),
            "cpu": model,
            "seconds": {k: [x / 1e9 for x in v] for k, v in durations.items()},
            "median_seconds": {k: median(v) / 1e9 for k, v in durations.items()},
            "method": "Three process_time_ns trials. Rotate P, A, fast. Plan construction only.",
        },
        "results": {
            "cases": len(population),
            "maxima": maxima,
            "strict_policy": strict,
            "fast_branches": branches,
            "input_receipt_sha256": sha256(RECEIPT.read_bytes()).hexdigest(),
            "plans_sha256": digest.hexdigest(),
            "source_sha256": {
                p.name: sha256(p.read_bytes()).hexdigest()
                for p in sorted(HERE.glob("*.py"))
                if p.stem in {"algorithms", "relaxation", "game", "cases", "oracle", "benchmark"}
            },
        },
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="compare all deterministic fields")
    args = parser.parse_args()
    record = run()
    if args.check:
        data = json.loads((HERE / "receipts" / "timing.json").read_text())
        require(data["results"] == record["results"], "timed output changed")
    print(json.dumps(record, sort_keys=True, indent=2))
