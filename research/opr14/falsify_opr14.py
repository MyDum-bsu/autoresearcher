"""Try to break the reductions, oracle and algorithms before proving anything.

Use python -B -m research.opr14.falsify_opr14 from the repository root.
All scientific comparisons are exact. Optional floating checks are diagnostics.
"""

import argparse
import json
from collections import Counter
from fractions import Fraction as Q
from hashlib import sha256
from itertools import combinations, combinations_with_replacement, product
from math import ceil, lcm, prod
from pathlib import Path
from random import Random

from .cases import cases
from .game import Group, Instance, Plan, check_plan, play, require, total
from .oracle import attack, choices, completion_lp, exact_completion_lp, exhaustive, ghw_milp
from .reductions import Ordinary, anchors, encode, expected, narrow_gap


def modular() -> dict:
    """Adversarial selections. No coupling of correction copies to a triple flag."""
    rng = Random(1702602)
    counts = Counter()
    for h in (3, 6, 9, 12):
        pool = list(combinations(range(h), 3))
        for trial in range(24):
            edges = tuple(rng.choices(pool, k=trial % 8))
            if trial % 4 == 1:
                edges += tuple((i, i + 1, i + 2) for i in range(0, h, 3))
            if trial % 4 == 2:
                edges += (pool[0], pool[0])
            code = encode(h, edges)
            ps, blocks, w = code.primes, code.blocks, code.target
            unit = lcm(2, *ps, *(b.denominator for b in blocks))
            prime_product = prod(ps)
            counts["families"] += 1
            counts["duplicates"] += len(set(edges)) < len(edges)
            counts["isolated"] += len({i for e in edges for i in e}) < h
            counts["empty"] += not edges
            require((unit // 2) % prime_product == 0, "filler residue")
            for e, b in zip(edges, blocks, strict=True):
                require((unit // b.inverse) % prime_product == 0, "correction residue")
                require(
                    Q(1, b.denominator) + Q(b.copies, b.inverse) == total(Q(1, ps[i]) for i in e),
                    "block",
                    e,
                    b,
                )
                counts["outside_prime_conflicts"] += b.inverse > b.product
                counts["largest_d"] = max(counts["largest_d"], b.denominator)
            for p in ps:
                require((unit // p) % p != 0, "p squared")
            base = sum((p - 1) * (unit // p) for p in ps)
            forced = sum(p - 1 for p in ps)
            for flags in product((0, 1), repeat=len(edges)):
                counts["triple_choices"] += 1
                cover = sorted(
                    i for f, e in zip(flags, edges, strict=True) if f for i in e
                ) == list(range(h))
                active = [b for f, b in zip(flags, blocks, strict=True) if f]
                numerator = base + sum(unit // b.denominator for b in active)
                # Perturb every correction count independently, even for absent triples.
                wild = (
                    numerator
                    + sum(rng.randint(0, b.copies) * (unit // b.inverse) for b in blocks)
                    + rng.randint(0, 2 * w) * (unit // 2)
                )
                require(cover == (wild % prime_product == 0), "H1 soundness", h, edges, flags)
                if cover:
                    counts["covers"] += 1
                    numerator += sum(b.copies * (unit // b.inverse) for b in active)
                    require(numerator == h * unit, "reciprocal", h, edges, flags)
                    weight = forced + sum(b.copies + 1 for b in active) - h
                    require(0 <= 2 * (w - weight) <= 2 * w, "fill", h, edges, flags)
    require(
        counts["families"] == 96
        and min(
            counts[k]
            for k in ("covers", "outside_prime_conflicts", "duplicates", "empty", "isolated")
        )
        > 0,
        counts,
    )
    # Smallest nontrivial X3C YES family, expanded through H2. Try every
    # correction count and every filler count at fixed triple flag.
    code = encode(3, ((0, 1, 2),))
    items = tuple(code.ordinary())
    b = code.blocks[0]
    forced = sum(p - 1 for p in code.primes)
    for sel, cor, fill in product(range(2), range(b.copies + 1), range(2 * code.target + 1)):
        weight = total(1 - Q(1, p) for p, h in items[:forced])
        weight += sel * (1 - Q(1, b.denominator)) + cor * (1 - Q(1, b.inverse)) + Q(fill, 2)
        counts["expanded_multiplicities"] += 1
        if weight != code.target:
            continue
        require(sel == 1, "spurious expanded solution", sel, cor, fill)
        s = tuple(range(forced + 1 + cor, code.target)) + tuple(
            range(code.target + fill, len(items))
        )
        x, bound = anchors(items, code.target, Q(1))
        require(attack(x, (s,)).value == bound, "expanded H1-H2", s)
        counts["expanded_winners"] += 1
    require(counts["expanded_winners"] > 0, "no expansion")
    return dict(counts)


def anchor_attack(x: Instance, items: tuple[Ordinary, ...], s: tuple[int, ...], eta: int) -> Q:
    """Try the same attack for all anchor purchase counts, including negative k."""
    scale = x.groups[0].items[-1][2]
    ordinary = tuple(
        (h + Q(eta, d)) / scale if i not in s else Q(0) for i, (d, h) in enumerate(items)
    )
    j = ceil(x.gamma)
    row = ordinary + ((x.gamma - total(ordinary)) / j,) * j
    return play(x, (s,), (row,))[1]


def gadget_grid(floating: bool) -> dict:
    counts = Counter()
    grid = list(product((2, 3, 6), (1, 2)))
    for g in (Q(1, 17), Q(1), Q(18, 17), Q(3, 2), Q(2)):
        for m in range(1, 4):
            for items in combinations_with_replacement(grid, m):
                for w in range(m + 1):
                    x, bound = anchors(items, w, g)
                    counts["instances"] += 1
                    for s in choices(x.groups[0]):
                        value = attack(x, (s,)).value
                        q = sum(i >= m for i in s)
                        k = m - w - (len(s) - q)
                        counts["early_choices"] += 1
                        counts["negative_k"] += k < 0
                        counts["bought_anchor"] += q > 0
                        counts["bought_forced"] += any(i < m and items[i][1] == 2 for i in s)
                        hit = expected(items, w, s)
                        require(
                            value >= bound and (value == bound) == hit,
                            "H2",
                            items,
                            g,
                            w,
                            s,
                            value,
                            bound,
                            hit,
                        )
                        counts["equal"] += hit
                        gap = k - total(Q(1, d) for i, (d, _) in enumerate(items) if i not in s)
                        z = sum(h - 1 for i, (_, h) in enumerate(items) if i in s)
                        for sign in (-1, 1):
                            low = anchor_attack(x, items, s, sign)
                            penalty = q * (x.groups[0].items[0][0] - x.groups[0].items[-1][2])
                            require(
                                bound + z + penalty + sign * gap <= low <= value,
                                "attack",
                                items,
                                g,
                                w,
                                s,
                                low,
                                value,
                            )
                        if floating and (hit or counts["early_choices"] % 31 == 0):
                            ref = completion_lp(x, (s,))
                            require(abs(ref - float(value)) < 1e-7, "LP replay", x, s, ref, value)
                            counts["LP_checks"] += 1
    require(
        counts["instances"] == 1495 and counts["equal"] > 0 and counts["negative_k"] > 0,
        "incomplete H2",
        counts,
    )
    return dict(counts)


def near_threshold() -> list[dict]:
    results = []
    for t in (2, 3, 4, 5, 6, 8, 12, 16, 24, 32):
        x, b, gap = narrow_gap(t)
        m = x.n - 1
        scale = x.groups[0].items[-1][2]
        ordinary = tuple((int(d / scale), 2) for _, _, d in x.groups[0].items[:-1])
        low = anchor_attack(x, ordinary, (), -6)
        y = [Q(1, d) for d, _ in ordinary] + [Q(1)]
        y[0] -= gap / 6
        upper = check_plan(x, Plan(((),), scale, (tuple(y),), b + gap))
        require(low == upper == b + gap, "gap", t, low, b, gap, upper)
        if m <= 6:
            require(exhaustive(x)[0] == b + gap, "gap enumeration")
        results.append(
            {"t": t, "n": x.n, "b": b, "gap": str(gap), "lost_in_binary64": float(low) == b}
        )
    return results


def controls() -> dict:
    """Deliberately wrong variants, retained in GRAVEYARD.md."""
    pair = Group(((2, 0, 1), (2, 0, 1)), 1)
    x = Instance((pair,), 1)
    value, early = exhaustive(x)
    binary = max(play(x, early, (r,))[1] for r in ((0, 0), (1, 0), (0, 1)))
    committed = min(max(row[i] for row in ((1, 0), (0, 1))) for i in (0, 1))
    require(value == Q(1, 2) and binary == 0 and committed == 1, "chronology")
    single = Group(((2, 0, 1),), 1)
    shared = exhaustive(Instance((single, single), 1))[0]
    require(shared == 1 and 2 * exhaustive(Instance((single,), 1))[0] == 2, "global")
    # Remove the forced discount on one item, keeping the intended forced label.
    weakened = ((2, 1), (2, 1), (2, 1))
    game, bound = anchors(weakened, 1, Q(1))
    require(
        attack(game, ((0,),)).value == bound and not expected(((2, 2), (2, 1), (2, 1)), 1, (0,)),
        "flag ablation",
    )
    return {
        "adaptive": str(value),
        "binary": str(binary),
        "committed": str(committed),
        "shared": str(shared),
        "reset": 2,
        "no_forced_premium": bound,
    }


def compare(floating: bool, *, timings: dict | None = None, csv_path=None) -> dict:
    """Check [V,J(S),F,upper] and every epsilon individually. Report exact ratios."""
    import csv
    from math import comb
    from time import process_time_ns

    from .algorithms import exact, fptas, static_bound

    counters = Counter()
    seen = set()
    epsilons = {}
    digest = sha256()
    rows = []
    worst = {}
    max_error = 0.0
    diagnostics = {}
    nanos = Counter()
    for label, x, eps in cases():
        require(x not in seen, "duplicate input", label)
        seen.add(x)
        t0 = process_time_ns()
        v, s = exhaustive(x)
        t1 = process_time_ns()
        p = exact(x)
        t2 = process_time_ns()
        a = fptas(x, eps)
        t3 = process_time_ns()
        nanos.update(oracle=t1 - t0, P=t2 - t1, A=t3 - t2)
        u = static_bound(x)
        exact_response = attack(x, p.early)
        response = attack(x, a.early)
        require(exact_completion_lp(x, a.early) == response.value, "direct rational LP", label)
        counters["exact_response_LPs"] += 1
        f = check_plan(x, a)
        require(v == exact_response.value == check_plan(x, p) == p.upper, "P", label, x, v, p)
        require(v <= check_plan(x, u) <= u.upper <= x.n * v, "U", label, x, v, u)
        require(v <= response.value <= f <= a.upper <= (1 + eps) * v, "A", label, x, v, a, response)
        require(play(x, a.early, response.delta)[1] == response.value, "bad policy replay", label)
        digest.update(repr((label, x, eps, v, s, p, exact_response, a, response)).encode())
        counters.update(
            cases=1,
            random=label.startswith("random-"),
            multi=len(x.groups) > 1,
            zero=v == 0,
            zero_budget=x.gamma == 0,
            strict_policy=response.value > v,
            strict_certificate=f > v,
            strict_bound=a.upper > v,
            enumerated=prod(
                sum(comb(len(g.items), i) for i in range(g.quota + 1)) for g in x.groups
            ),
        )
        stat = epsilons.setdefault(str(eps), [0, 0, Q(1), Q(1)])
        stat[0] += 1
        stat[1] += int(v == 0)
        if v:
            stat[2] = max(stat[2], response.value / v)
            stat[3] = max(stat[3], a.upper / v)
            for name, val in (("policy", response.value), ("certificate", f), ("bound", a.upper)):
                ratio = val / v
                if name not in worst or ratio > worst[name][0]:
                    worst[name] = (ratio, label, eps, v, val)
        rows.append(
            (
                label,
                x.n,
                len(x.groups),
                x.gamma,
                eps,
                v,
                response.value,
                f,
                a.upper,
                response.value - v,
                eps * v,
            )
        )
        if floating and label not in ("tiny-budget", "near-integer", "huge", "tiny-cost", "dyadic"):
            milp, residual, fractional = ghw_milp(x)
            ref = completion_lp(x, a.early)
            if abs(milp - float(v)) >= 1e-7 or max(residual, fractional) >= 1e-7:
                direct = min(
                    exact_completion_lp(x, t) for t in product(*(choices(g) for g in x.groups))
                )
                require(v == direct, "exact disagreement", label, v, direct)
                retry, second, relaxed = ghw_milp(x, presolve=False)
                diagnostics[label] = {
                    "default": milp,
                    "row": residual,
                    "integrality": fractional,
                    "exact": str(direct),
                    "no_presolve": retry,
                    "retry_row": second,
                    "retry_integrality": relaxed,
                }
                milp, residual = retry, max(second, relaxed)
            errors = abs(milp - float(v)), abs(ref - float(response.value))
            require(
                max(errors) < 1e-7 and residual < 1e-7,
                "diagnostic mismatch after replay",
                label,
                errors,
                x,
                v,
                milp,
                residual,
            )
            max_error = max(max_error, *errors)
            counters["MILP_and_LP_checks"] += 1
    require(
        counters["cases"] >= 512 and counters["zero"] > 0 and counters["strict_policy"] > 0,
        "incomplete coverage",
        counters,
    )
    if csv_path is not None:
        with csv_path.open("w", encoding="utf8", newline="") as out:
            writer = csv.writer(out, lineterminator="\n")
            writer.writerow(
                (
                    "id",
                    "n",
                    "groups",
                    "gamma",
                    "epsilon",
                    "V=P",
                    "J_A",
                    "F_A",
                    "U_A",
                    "J_A-V",
                    "tolerance",
                )
            )
            writer.writerows(rows)
    if timings is not None:
        timings.update({name: round(t / 1e9, 4) for name, t in nanos.items()})
    return {
        "counts": dict(counters),
        "witness_digest": digest.hexdigest(),
        "by_eps_count_zero_policy_bound": {
            k: [a, b, str(c), str(d)] for k, (a, b, c, d) in epsilons.items()
        },
        "worst_ratio_case_eps_opt_cost": {k: list(map(str, v)) for k, v in worst.items()},
        "max_abs_float_error_after_replay": max_error if floating else None,
        "replayed_float_disagreements": diagnostics,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--part", choices=["h", "pa", "all"], default="all")
    parser.add_argument("--scipy", action="store_true")
    parser.add_argument("--csv", type=Path)
    parser.add_argument("--output", type=Path, help="write JSON separately from solver logs")
    parser.add_argument("--timing", action="store_true", help="include process CPU seconds")
    args = parser.parse_args()
    report = {}
    if args.part in ("h", "all"):
        report.update(
            H1=modular(),
            H2=gadget_grid(args.scipy),
            gaps=near_threshold(),
            negative_controls=controls(),
        )
    if args.part in ("pa", "all"):
        timings = {} if args.timing else None
        report.update(PA=compare(args.scipy, timings=timings, csv_path=args.csv))
        if timings is not None:
            report["cpu_seconds"] = timings
    receipt = json.dumps(report, indent=2, sort_keys=True)
    if args.output is None:
        print(receipt)
    else:
        args.output.write_text(receipt + "\n", encoding="utf8")


if __name__ == "__main__":
    main()
