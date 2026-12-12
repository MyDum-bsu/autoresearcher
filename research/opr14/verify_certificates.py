"""Check the archived experiments with Python's standard library alone.

Run directly or under -O. No imports from the experiment or external solvers.
Items are numbered consecutively starting at zero, group by group. The one
bits in a mask are early purchases. Each attack covers a list of legal masks.
"""

import argparse
import csv
import io
import json
from fractions import Fraction as Q
from pathlib import Path

HERE = Path(__file__).resolve().parent / "receipts"


def require(condition, *details):
    if not condition:
        raise ValueError(*details)


def number(s):
    require(isinstance(s, str), "rational expected", s)
    q = Q(s)
    require(q >= 0 and str(q) == s, "noncanonical or negative", s)
    return q


def check(data, ref):
    name = data["id"]
    eps = number(data["epsilon"])
    gamma = number(data["gamma"])
    require(
        name == ref["id"]
        and 0 < eps <= 1
        and eps == Q(ref["epsilon"])
        and gamma == Q(ref["gamma"]),
        name,
    )
    quotas = []
    costs = []
    for quota, items in data["groups"]:
        require(type(quota) is int and 1 <= quota <= len(items), name, "quota")
        quotas.append((quota, range(len(costs), len(costs) + len(items))))
        costs.extend((number(a), number(c), number(d)) for a, c, d in items)
    n = len(costs)
    require(1 <= n == int(ref["n"]) <= 9 and len(quotas) == int(ref["groups"]), name, "dimensions")
    early = {mask: frozenset(i for i in range(n) if mask & (1 << i)) for mask in range(1 << n)}
    legal = {
        mask: s for mask, s in early.items() if all(len(s.intersection(g)) <= p for p, g in quotas)
    }

    # A feasible attack at every legal first decision lower-bounds the optimum.
    lower = {}
    for values, masks in data["attacks"]:
        delta = list(map(number, values))
        require(len(delta) == n and sum(delta) <= gamma and max(delta) <= 1, name, "attack")
        late = [c + d * t for (_, c, d), t in zip(costs, delta, strict=True)]
        for mask in masks:
            require(
                type(mask) is int and mask in legal and mask not in lower, name, "early set", mask
            )
            s = legal[mask]
            value = sum((costs[i][0] for i in s), Q(0))
            for p, g in quotas:
                r = p - len(s.intersection(g))
                value += sum(sorted(late[i] for i in g if i not in s)[:r])
            lower[mask] = value
    require(legal.keys() == lower.keys(), name, "missing attack")
    optimum = min(lower.values())
    require(optimum == Q(ref["V=P"]), name, "global lower bound")

    # A feasible mass vector and price upper-bound every scenario for that mask.
    def charge(mask, theta, mass):
        t = number(theta)
        y = list(map(number, mass))
        s = legal[mask]
        require(len(y) == n and max(y) <= 1 and all(y[i] == 0 for i in s), name, "mass")
        for p, g in quotas:
            require(sum(y[i] for i in g) + len(s.intersection(g)) == p, name, "residual")
        return gamma * t + sum(
            a * int(i in s) + c * y[i] + max(Q(0), d * y[i] - t)
            for i, (a, c, d) in enumerate(costs)
        )

    results = {}
    for key in ("P", "A", "fast"):
        p = data[key]
        mask = p["mask"]
        require(type(mask) is int and mask in legal, name, "policy", key)
        # Auxiliary tight certificate proves the actual worst cost of the returned
        # policy even if the algorithm itself charged more.
        j = lower[mask]
        require(j == charge(mask, p["tight_theta"], p["tight_mass"]), name, "unmatched attack", key)
        f = charge(mask, p["theta"], p["mass"])
        u = number(p["upper"])
        require(optimum <= j <= f <= u <= (1 + eps) * optimum, name, "ratio", key)
        results[key] = (j, f, u)
    require(results["P"][-1] == optimum, name, "global upper bound")
    j, f, u = results["A"]
    require(
        (j, f, u, j - optimum, eps * optimum)
        == tuple(Q(ref[k]) for k in ("J_A", "F_A", "U_A", "J_A-V", "tolerance")),
        name,
        "reported result",
    )
    return len(lower), optimum, results


def verify(*, write_bounds=False):
    table = io.StringIO()
    bounds = csv.writer(table, lineterminator="\n")
    fields = ["id", "epsilon", "L", "tolerance"]
    for key in ("P", "A", "fast"):
        fields.extend(f"{key}_{field}" for field in ("J", "F", "U", "J-L", "U-L"))
    bounds.writerow(fields)
    with (HERE / "benchmark.csv").open(encoding="utf8", newline="") as csv_file:
        rows = list(csv.DictReader(csv_file))
    require(len(rows) == len({r["id"] for r in rows}) == 613, "benchmark population")
    seen = set()
    count = zeros = 0
    ratios = {}
    strict = dict.fromkeys(("P", "A", "fast"), 0)
    with (HERE / "certificates.jsonl").open(encoding="utf8") as stream:
        for row, line in zip(rows, stream, strict=True):
            d = json.loads(line)
            instance = json.dumps([d["gamma"], d["groups"]])
            require(instance not in seen, row["id"], "duplicate instance")
            seen.add(instance)
            masks, v, results = check(d, row)
            count += masks
            zeros += v == 0
            amounts = [d["id"], d["epsilon"], v, Q(d["epsilon"]) * v]
            for label, (j, charge, u) in results.items():
                amounts.extend((j, charge, u, j - v, u - v))
                strict[label] += j > v
                if v:
                    for measure, cost in (("policy", j), ("bound", u)):
                        key = label + "_" + measure
                        if key not in ratios or cost / v > Q(ratios[key]["ratio"]):
                            ratios[key] = {
                                "ratio": str(cost / v),
                                "id": d["id"],
                                "epsilon": d["epsilon"],
                            }
            bounds.writerow(amounts)
    require((count, zeros) == (32743, 57), "population totals")
    timed = json.loads((HERE / "timing.json").read_text())["results"]
    require(ratios == timed["maxima"] and strict == timed["strict_policy"], "aggregate mismatch")
    target = HERE / "bounds.csv"
    if write_bounds:
        target.write_bytes(table.getvalue().encode())
    require(target.read_bytes() == table.getvalue().encode(), "stale per-policy bounds")
    return {
        "instances": len(seen),
        "early_sets": count,
        "zero": zeros,
        "strict_policy": strict,
        "maxima": ratios,
    }


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument(
        "--write-bounds", action="store_true", help="refresh bounds.csv after all rational checks"
    )
    print(json.dumps(verify(write_bounds=cli.parse_args().write_bounds), indent=2, sort_keys=True))
