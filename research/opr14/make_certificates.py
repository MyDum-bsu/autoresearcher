"""Export exact two-sided witnesses for the 613 benchmark instances.

The reader is an independent standard-library program in verify_certificates.py.
This generator may use any search heuristic. Each output is checked separately.
"""

import argparse
import json
from collections import defaultdict
from fractions import Fraction as Q
from itertools import product
from pathlib import Path

from .algorithms import _fill, _knots, _options, exact, fptas
from .cases import cases
from .game import Early, Instance, Plan, require, total
from .oracle import attack, choices
from .relaxation import fast_fptas

FILE = Path(__file__).with_name("receipts") / "certificates.jsonl"


def flatten(rows):
    return [str(v) for row in rows for v in row]


def bits(x: Instance, early: Early) -> int:
    offset = mask = 0
    for g, s in zip(x.groups, early, strict=True):
        mask |= sum(1 << (offset + i) for i in s)
        offset += len(g.items)
    return mask


def fixed(x: Instance, early: Early):
    """Produce an optimal dual certificate with the desired early set held fixed."""
    options = [
        next(o for o in _options(g) if o.early == s) for g, s in zip(x.groups, early, strict=True)
    ]

    def solve(price):
        parts = [_fill(g, o, price) for g, o in zip(x.groups, options, strict=True)]
        return (
            price * x.gamma + total(cost for cost, _, _ in parts),
            price,
            tuple(row for _, _, row in parts),
        )

    return min(solve(price) for price in {p for o in options for p in _knots(o)})


def record(name: str, x: Instance, eps: Q):
    # Several early choices can use the same lower witness.
    attacks = defaultdict(list)
    for s in product(*(choices(g) for g in x.groups)):
        attacks[attack(x, s).delta].append(bits(x, s))

    def pack(p: Plan):
        value, t, y = fixed(x, p.early)
        require(value == attack(x, p.early).value, "fixed", name, p)
        return {
            "mask": bits(x, p.early),
            "theta": str(p.theta),
            "mass": flatten(p.mass),
            "upper": str(p.upper),
            "tight_theta": str(t),
            "tight_mass": flatten(y),
        }

    return {
        "id": name,
        "epsilon": str(eps),
        "gamma": str(x.gamma),
        "groups": [[g.quota, [list(map(str, item)) for item in g.items]] for g in x.groups],
        "attacks": [[flatten(delta), sorted(masks)] for delta, masks in attacks.items()],
        "P": pack(exact(x)),
        "A": pack(fptas(x, eps)),
        "fast": pack(fast_fptas(x, eps)),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="regenerate the JSON Lines archive")
    args = parser.parse_args()
    lines = []
    for i, (label, x, eps) in enumerate(cases(), 1):
        lines.append(json.dumps(record(label, x, eps), separators=(",", ":")) + "\n")
        if i % 100 == 0:
            print("Computed", i, flush=True)
    data = "".join(lines).encode()
    if args.write:
        FILE.write_bytes(data)
    require(FILE.read_bytes() == data, "stale certificate archive")
    print(f"{len(lines)} instances, {len(data)} bytes.")


if __name__ == "__main__":
    main()
