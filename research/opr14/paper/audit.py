"""Local cross-check of the rendered manuscript against the evidence in this tree.

The inventory is taken from the PDF and its annotations. Read-only by default.
Use --write to refresh it, --sources DIR to rehash the twelve external PDFs.
An anchor checks presence, identity and provenance. It does not certify a proof.
"""

import argparse
import csv
import hashlib
import io
import json
import math
import re
import subprocess
from collections import Counter, defaultdict
from fractions import Fraction as Q
from itertools import groupby
from pathlib import Path
from statistics import median

PAPER = Path(__file__).resolve().parent
ROOT = PAPER.parent
RECEIPTS = ROOT / "receipts"
NOTE = ROOT / "OPR14_TECHNICAL_REPORT.md"
PDF = PAPER / "main.pdf"
AUDIT = PAPER / "audit"


def require(condition, *description):
    if not condition:
        raise ValueError(*description)


def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()


def receipt(stem):
    return json.loads((RECEIPTS / (stem + ".json")).read_text())


def poppler(*cmd):
    return subprocess.check_output(cmd, encoding="utf-8")


def flat(s):
    return " ".join(s.split())


class Ledger:
    def __init__(self):
        raw = poppler("pdftotext", "-layout", PDF, "-")
        self.pages = dict(enumerate(raw.strip().split("\f"), 1))
        self.plain = {i: flat(p) for i, p in self.pages.items()}
        self.expected = {}
        self.rows = {}

    def find(self, text):
        hits = [i for i, s in self.plain.items() if text in s]
        require(len(hits) == 1, "Expected one page", text, hits)
        return hits[0]

    def add(self, key, page, claim):
        require(page in self.pages and claim and key and key not in self.expected, key, page)
        self.expected[key] = page, claim

    def resolve(self, key, evidence):
        require(key in self.expected and key not in self.rows and evidence, key, evidence)
        self.rows[key] = key, *self.expected[key], evidence

    def number(self, key, excerpt, evidence):
        self.add("num-" + key, self.find(excerpt), excerpt)
        self.resolve("num-" + key, evidence)

    def export(self, write):
        require(self.expected and self.expected.keys() == self.rows.keys(), "Missing anchors")
        buf = io.StringIO()
        out = csv.writer(buf, lineterminator="\n")
        out.writerow(("id", "pdf_page", "rendered_anchor", "evidence"))
        out.writerows(self.rows[k] for k in sorted(self.rows))
        files = {
            "ledger.csv": buf.getvalue(),
            "expected.txt": "".join(k + "\n" for k in self.expected),
            "resolved.txt": "".join(k + "\n" for k in sorted(self.rows)),
        }
        # Pin sources, receipts and rendered files without hashing the ledger into itself.
        paths = [
            NOTE,
            *RECEIPTS.glob("*.*"),
            *PAPER.glob("*.pdf"),
            *PAPER.glob("*.tex"),
            *PAPER.glob("*.csv"),
            *PAPER.glob("*.py"),
            *ROOT.glob("*.py"),
            ROOT / "PROBLEM_SPEC.md",
            ROOT / "GRAVEYARD.md",
            ROOT / "SHARPNESS.md",
        ]
        files["sha256.txt"] = "".join(
            f"{digest(p)}  {p.relative_to(ROOT)}\n" for p in sorted(paths)
        )
        for name, content in files.items():
            path = AUDIT / name
            if write:
                path.parent.mkdir(exist_ok=True)
                path.write_text(content)
            require(content.encode() == path.read_bytes(), f"Stale {name}")
        print(f"{len(self.pages)} pages. {len(self.expected)} anchors cross-checked.")


def inventory():
    data = receipt("lean")
    index = (ROOT / "lean/Inventory.lean").read_text()
    names = re.findall(r"^#print axioms (OPR14\.\S+)$", index, re.M)
    require(len(set(names)) == len(names) == data["theorem_count"] == 304, "Lean inventory")
    modules = re.findall(r"^import (OPR14\.\S+)$", index, re.M)
    require(len(modules) == 43 and sorted(data["lake_modules"]) == modules, "Lake modules")
    require(set(data["rejected_mutations"]) == set("HPAGWRF"), "Mutation list")
    control = data["vacuity_control"]
    require(
        control["legacy_singleton_proof"] == "accepted"
        and control["singleton_substitution"] == "rejected"
        and control["fixed_instances"] == ["integer_reduction", "joint"],
        "Singleton substitution control",
    )
    for path, sha in data["source_sha256"].items():
        require(digest(ROOT / "lean" / path) == sha, "Changed Lean source", path)
    log = RECEIPTS / "axioms.txt"
    require(digest(log) == data["print_axioms_sha256"], "Raw output")
    for name, line in zip(names, log.read_text().splitlines(), strict=True):
        require(line.startswith("'" + name + "' "), "Missing axiom output", name)
        deps = re.search(r"depends on axioms: \[(.*)\]$", line)
        if deps:
            require(set(deps[1].split(", ")) <= {"propext", "Classical.choice", "Quot.sound"}, name)
        else:
            require(line.endswith("does not depend on any axioms"), name)
    return set(names)


# Only cite verified subclaims. In particular no machine model is attributed to Lean.
STATEMENTS = {
    "H": (
        "Encoding.Code.correct Encoding.fixed_budget Encoding.integer_reduction Encoding.joint",
        "§3.2 for the complexity reduction",
    ),
    "P": ("Scan.game_exact Scan.knots_count Scan.option_count", "§4 for XP and bit costs"),
    "A": ("Buckets.game_approximation Fast.accelerated", "§5 for runtime and bit costs"),
    "R": (
        "Relax.gap Relax.policy_gap Relax.sweep_exists Relax.sweep_bound "
        "Relax.sharp_integer Relax.uniform_gap",
        "§5.4 for limit and runtime",
    ),
    "Pprime": ("", "§4.1, widths.py and receipts/widths.json"),
    "1": ("Buckets.game_iff_price Buckets.observation_policy", "§2, GHW p. 5"),
    "2": ("game_iff_cover Encoding.code_exists Encoding.Code.den_bounds", "§3.1"),
    "3": ("signed_attack first_iff rational_budget", "§3.2"),
    "4": ("Scan.greedy_optimal Scan.greedy_affine", "§4"),
    "5": ("Buckets.Static.lower Buckets.Static.attain", "§5.1"),
    "6": ("Buckets.dp_attained Buckets.dp_dominates Buckets.Packed.trim", "§5.2"),
    "7": ("", "§5.3 and test_opr14.py/test_fast_transition_against_definition"),
    "8": ("Gap.no_instance Gap.yes_instance", "§6 for prime choice and asymptotics"),
    "10": (
        "Fast.accelerated_sweep",
        "Finite-size upper bound only. Appendix A, sharpness.py and receipts/sharpness.json",
    ),
    "9": ("", "§7.1, oracle.py and receipts/falsification.json"),
}
EQUATIONS = [
    "Buckets.observation_policy",
    "exact_and_approximate",
    "Buckets.game_iff_price",
    "support_equal",
    "game_iff_cover",
    "Encoding.triple_inverse",
    "Encoding.integer_reduction",
    "signed_attack",
    "paper §4, algorithms.py/exact",
    "Buckets.offer_spec",
    "Buckets.dp_attained",
    "Buckets.round_all",
    "paper §5.3, algorithms.py/_convolve",
    "Relax.estimate_exists",
    "Relax.gap",
    "Relax.feasible_threshold",
    "Relax.sharp_integer",
    "Fast.witness",
    "paper §7.1, oracle.py",
    "paper Appendix A, algorithms.py and relaxation.py",
    "paper §A.1, sharpness.py/basic",
    "paper §A.2, sharpness.py/paired",
    "paper §A.3, sharpness.py/paired",
]


def proofs(book):
    names = inventory()
    for pg, raw in book.pages.items():
        for title, n in re.findall(
            r"^(Theorem|Lemma|Corollary|Proposition) ([HPAR]′?|\d+)"
            r"(?=\. (?:Fix|Put|For|The initial)| \()",
            raw,
            re.M,
        ):
            book.add("result-" + n.replace("′", "prime"), pg, f"{title} {n}")
        for n in re.findall(r" {4,}\((\d+)\) *$", raw, re.M):
            book.add("eq-" + n, pg, f"({n})")
        for label, n in re.findall(r"^(Table|Figure) (\d+)\.", raw, re.M):
            book.add(label.lower() + "-" + n, pg, label + " " + n)

    def lean(key):
        full = "OPR14." + key
        require(full in names, "Missing proof", full)
        return full

    for label, (keys, explanation) in STATEMENTS.items():
        parts = [lean(key) for key in keys.split()]
        book.resolve("result-" + label, " | ".join([*parts, explanation]))
    for i, item in enumerate(EQUATIONS, 1):
        book.resolve(f"eq-{i}", item if item.startswith("paper ") else lean(item))
    book.number("lean", "304 named theorems", "receipts/axioms.txt")
    book.number("modules", "43 modules", "receipts/lean.json, lake_modules")
    book.number("controls", "Seven controls", "receipts/lean.json, rejected_mutations")
    book.number("singleton", "The singleton control proves", "receipts/lean.json, vacuity_control")
    book.number("model", "Cost model.", "§§1, 4, 5.3–5.5, algorithms.py and relaxation.py")
    book.number("scale", "This LCM divides", "§5.3 and algorithms.py/_group_dp")
    book.number("incumbent", "The search keeps or improves", lean("Fast.accelerated_sweep"))
    book.number("common", "Encoding.joint instantiates", lean("Encoding.joint"))


def tables(book):
    raw = receipt("falsification")
    for stage, expected in (
        (
            "H1",
            "families duplicates isolated empty triple_choices covers "
            "outside_prime_conflicts expanded_multiplicities",
        ),
        ("H2", "instances early_choices equal LP_checks bought_anchor bought_forced negative_k"),
    ):
        for key in expected.split():
            value = f"{raw[stage][key]:,}"
            pg, _ = book.expected["table-1"]
            require(value in book.plain[pg], stage, key, value)
            book.add("num-" + key, pg, f"{stage} {key} = {value}")
            book.resolve("num-" + key, f"receipts/falsification.json {stage}.{key}")

    book.resolve("table-1", "receipts/falsification.json H1 and H2")
    table = RECEIPTS / "benchmark.csv"
    rows = list(csv.DictReader(table.read_text().splitlines()))
    counts = Counter()
    runs = defaultdict(list)
    for row in rows:
        v, j, f, u, eps, r, t = (
            Q(row[k]) for k in ("V=P", "J_A", "F_A", "U_A", "epsilon", "J_A-V", "tolerance")
        )
        require(0 <= v <= j <= f <= u <= (1 + eps) * v and 0 < eps <= 1, row)
        require(r == j - v and t == eps * v, row)
        counts.update(
            cases=1,
            random=row["id"].startswith("random-"),
            zero=v == 0,
            zero_budget=Q(row["gamma"]) == 0,
            multi=int(row["groups"]) > 1,
            strict_policy=j > v,
            strict_certificate=f > v,
            strict_bound=u > v,
        )
        runs[eps].append((v, j, u))
    require(len({r["id"] for r in rows}) == len(rows) == 613, "Corpus")
    pa = raw["PA"]
    for key, value in counts.items():
        require(pa["counts"][key] == value, key)
    require(len(runs) == 7, "Tolerances")
    for i, (eps, group) in enumerate(sorted(runs.items()), 1):
        zeros = sum(v == 0 for v, _, _ in group)
        policy = max(j / v for v, j, _ in group if v)
        upper = max(u / v for v, _, u in group if v)
        expected = [len(group), zeros, str(policy), str(upper)]
        require(expected == pa["by_eps_count_zero_policy_bound"][str(eps)], eps)
        book.number(
            f"eps-{i}", " ".join(map(str, [eps, *expected, 1 + eps])), "receipts/benchmark.csv"
        )
    book.resolve("table-2", "Recomputed from " + digest(table))
    bounds = list(csv.DictReader((RECEIPTS / "bounds.csv").read_text().splitlines()))
    shares = defaultdict(list)
    for r, b in zip(rows, bounds, strict=True):
        require(
            r["id"] == b["id"] and r["V=P"] == b["L"] and r["tolerance"] == b["tolerance"],
            "row identity",
            b["id"],
        )
        v, tol = Q(b["L"]), Q(b["tolerance"])
        for policy in ("P", "A", "fast"):
            j, f, u, lower, upper = (Q(b[policy + "_" + k]) for k in ("J", "F", "U", "J-L", "U-L"))
            require(v <= j <= f <= u <= v + tol and (lower, upper) == (j - v, u - v), b["id"])
            if policy == "P":
                require(u == v, b["id"])
            elif tol:
                shares[policy + "-policy"].append((lower / tol, b["id"]))
                shares[policy + "-bound"].append((upper / tol, b["id"]))
    for kind, observations in shares.items():
        ratio, name = max(observations)
        book.number("share-" + kind, str(ratio), "receipts/bounds.csv " + name + " " + kind)
    book.number("slack", "random-0036", "receipts/bounds.csv, A_J-L = 0")
    book.number("negative", "V = −1", "§10, one item with negative first price")
    book.number("full", "largest permitted deferred width", "§10, full quota at budget one")
    larger = receipt("scaling")
    require(len(larger) == 6 and larger[2]["early_sets"] == 7**32, "Large designs")
    for i, row in enumerate(larger, 1):
        v = Q(row["U_A/V"])
        require(Q(row["J_A/V"]) == 1 <= Q(row["F_A/V"]) <= v <= 1 + Q(row["epsilon"]), row)
        ceil = math.ceil(10000 * v)
        gamma = "10−45" if Q(row["gamma"]) == Q(1, 10**45) else row["gamma"]
        fields = [
            row["n"],
            row["groups"],
            row["max_quota"],
            gamma,
            row["epsilon"],
            "0" if row["P_checked"] else "—",
            f"{ceil // 10000}.{ceil % 10000:04d}",
        ]
        book.number(
            "large-" + str(i), " ".join(map(str, fields)), "receipts/scaling.json " + row["name"]
        )
    book.resolve("table-3", "receipts/scaling.json and analytical witnesses in §7.4")
    book.resolve("table-4", "§§1–7, 9 and GRAVEYARD.md")
    timing = receipt("timing")
    require(timing["results"]["input_receipt_sha256"] == digest(table), "Timed corpus")
    for path, sha in timing["results"]["source_sha256"].items():
        require(digest(ROOT / path) == sha, "Stale timings", path)
    for key, trials in timing["measurements"]["seconds"].items():
        require(
            len(trials) == 3 and median(trials) == timing["measurements"]["median_seconds"][key],
            key,
        )
        book.number("time-" + key, f"{median(trials):.2f} s for", "receipts/timing.json " + key)
    require(
        timing["results"]["fast_branches"]
        == {"static_exact": 110, "within_tolerance": 500, "DP": 3},
        "Paths",
    )
    book.number("branches", "110 static cases and 500", "receipts/timing.json fast_branches")


def experiments(book):
    data = receipt("falsification")
    pa = data["PA"]
    for key, text in (
        ("random", "{:,} seeded cases"),
        ("multi", "{:,} multigroup"),
        ("zero", "{:,} zero optima"),
        ("zero_budget", "{:,} zero budgets"),
        ("enumerated", "{:,} early sets"),
        ("MILP_and_LP_checks", "On {:,} cases SciPy"),
    ):
        book.number(key, text.format(pa["counts"][key]), "receipts/falsification.json PA." + key)
    for key, text, evidence in (
        ("named", "37 named", "cases.py and receipts/benchmark.csv"),
        ("strict", "35, 216 and 232", "receipts/benchmark.csv"),
        ("adversary", "1/2. This follows", "receipts/falsification.json negative_controls"),
        ("replay", "14 registered witnesses", "receipts/modes.json and replay.py"),
        ("z3", "Four real-arithmetic", "receipts/boundaries.json"),
        ("lp", "180 two-item", "receipts/boundaries.json"),
        ("deque", "on 888 arrays", "test_opr14.py, 37 times 24"),
        ("grid-h", "seed 1702602", "falsify_opr14.py"),
        ("grid-pa", "seed 260216465", "cases.py"),
        ("oracle", "absolute policy residual 67/36", "receipts/benchmark.csv random-0205"),
        ("example", "19/3", "check_relaxation.py, sharp(3)"),
        ("slope", "O14-C7 and a grid", "GRAVEYARD.md and check_widths.py"),
        ("separate", "respective optima are 2/3 and 1/2", "§9.2, explicit equal-price witnesses"),
    ):
        book.number(key, text, evidence)
    for name, values in pa["replayed_float_disagreements"].items():
        require(abs(float(Q(values["exact"])) - values["default"]) > 1e-7, name)
        book.number(name, name, "receipts/falsification.json PA.replayed_float_disagreements")
    require(pa["max_abs_float_error_after_replay"] < 1.14e-13, "Tolerance drift")
    book.number(
        "float", "1.14 · 10−13", "receipts/falsification.json PA.max_abs_float_error_after_replay"
    )
    for label, source, records, key in (
        ("threshold", "falsification", data["gaps"], "gap"),
        ("policy", "policy_gap", receipt("policy_gap"), "suboptimal_gap"),
    ):
        row = next(x for x in records if x["t"] == 12)
        require(row["lost_in_binary64"], label)
        book.number(label, row[key], f"receipts/{source}.json t=12")
    for file, section, checks in (
        (
            "widths",
            "checks",
            "grid group_knot_sets local_choices fixed_prices solutions using_both",
        ),
        ("relaxation", "counts", "fast grid rounds strict_relaxation zero scan fast_strict"),
        ("relaxation", "arbitrary", "vectors rounds noninteger_early"),
        ("polytopes", "counts", "early_sets thresholds instances strict zero"),
    ):
        records = receipt(file)[section]
        needle = {
            "widths": "Follow-up for P",
            "relaxation": "accelerated policy was",
            "polytopes": "late-cost inequality per vertex",
        }[file]
        page = book.find(needle)
        for key in checks.split():
            value = f"{records[key]:,}"
            pages = [
                i
                for i in (page, page + 1, page - 1)
                if re.search(rf"(?<!\d){value}(?!\d)", book.plain[i])
            ]
            require(pages, key, value)
            tag = f"num-{file}-{section}-{key}"
            book.add(tag, pages[0], f"{key} = {value}")
            book.resolve(tag, f"receipts/{file}.json {section}.{key}")
    for key in ("fast_policy", "fast_upper"):
        v, identifier = receipt("relaxation")["maxima"][key]
        book.number(key, v + " at " + identifier, "receipts/relaxation.json maxima." + key)
    book.number("geometric", "every size through 32", "check_relaxation.py, sharp")
    book.number("hulls", "240 seeded convex hulls", "check_polytopes.py, instances")


def sharpness(book):
    rows = receipt("sharpness")
    source = "receipts/sharpness.json"
    for series in rows.values():
        for row in series:
            v, j, u, eps, tol = map(Q, (row[k] for k in ("L", "J", "U", "epsilon", "tolerance")))
            require(0 < v <= j <= u <= v + tol and tol == eps * v, "approximation band", row)
            require(Q(row["U-L"]) == u - v and Q(row["J/V"]) == j / v, row)
    basic = rows["basic"]
    require(Counter(r["shift"] for r in basic) == {2: 48, 1: 35}, "S1")
    for row in basic:
        n, eps, shift = row["n"], Q(row["epsilon"]), row["shift"]
        expected = 1 + eps * (n - 3) / (n + 1 + 3 * eps) if shift == 2 else 1
        require(Q(row["J/V"]) == expected and row["cap_residual"] == 3 - 2 * shift, row)
        require(row["fast_J"] == row["L"] and Q(row["J-L"]) == Q(row["J"]) - Q(row["L"]), row)
    require(
        any(r["n"] == 47 and r["epsilon"] == "1" and r["J/V"] == "95/51" for r in basic),
        "S1 example",
    )
    require(
        any(
            r["n"] == 6
            and r["epsilon"] == "1"
            and r["L"] == "40"
            and r["J"] == "52"
            and r["cap_residual"] == -1
            for r in basic
        ),
        "price example",
    )
    book.number("sharp-six", "Six-item calculation", source + " basic n=6")
    require(
        any(
            r["k"] == 2
            and r["epsilon"] == "1/3"
            and r["L"] == "3/2"
            and r["J"] == "2"
            and r["J/V"] == "4/3"
            for r in rows["paired"]
        ),
        "pair example",
    )
    book.number("sharp-three", "Three-item calculation", source + " paired k=2")
    variants = Counter()
    exact_band = 0
    for row in rows["paired"]:
        k, eps, premium = row["k"], Q(row["epsilon"]), Q(row["premium"])
        rho = 1 / (1 - Q(k - 1, k) ** k)
        if premium:
            variants["premium"] += 1
            increment = premium * row["scale"] * sum(1 - Q(k - 1, k) ** i for i in range(1, k))
            require(Q(row["L"]) == Q(row["LP"]) + increment, row)
        elif row["reverse"]:
            variants["flipped"] += 1
            require(row["J/V"] == "1", row)
        else:
            variants["original"] += 1
            require(Q(row["J/V"]) == min(1 + eps, rho), row)
            exact_band += Q(row["J/V"]) == 1 + eps
    require(
        variants == {"flipped": 70, "premium": 11, "original": 70} and exact_band == 56, variants
    )
    require(sum(r["thresholds"] for r in rows["paired"]) == 1272, "S2 thresholds")
    require(
        any(r["epsilon"] == "1/7777" and r["J/V"] == "7778/7777" for r in rows["paired"]),
        "tight small epsilon",
    )
    require(len(rows["below"]) == 10 and max(r["k"] for r in rows["below"]) == 64, "S2 sizes")
    for row in rows["below"]:
        k = row["k"]
        require(row["J/V"] == "1" and Q(row["U"]) < k ** (k - 1), row)
        require(Q(row["epsilon"]) == 1 / (1 - Q(k - 1, k) ** k) - 1 - Q(1, 10000), row)
    for key, needle in (
        ("basic", "48 original and 35"),
        ("ratio", "95/51"),
        ("paired", "70 primary-first trials"),
        ("attained", "56 trials"),
        ("small", "1/7777"),
        ("flipped", "70 reversed ties"),
        ("premium", "11 positive premiums"),
        ("count", "1,272 threshold certificates"),
        ("below", "ten more unshifted"),
    ):
        book.number("sharp-" + key, needle, source)
    book.number("c11", "O14-C11", "GRAVEYARD.md and test_sharpness.py/test_single_attack_control")


def figures(book):
    with (PAPER / "phase.csv").open(encoding="utf8", newline="") as data:
        rows = list(csv.DictReader(data))
    fig = PAPER / "fig_phase_map.pdf"
    plotted = flat(poppler("pdftotext", "-layout", fig, "-"))
    for row in rows:
        require(row["label"] in plotted and row["method"] in plotted, row)
        tag = "phase-" + row["id"]
        book.add(tag, book.find("Figure 1. Scope"), row["label"])
        book.resolve(tag, "phase.csv row " + row["id"] + " | §§1, 3–5")
    book.resolve(
        "figure-1", f"fig_phase_map.pdf {digest(fig)} | phase.csv {digest(PAPER / 'phase.csv')}"
    )
    gap = PAPER / "fig_gap.pdf"
    tex = (PAPER / "gap-data.tex").read_text()
    points = re.findall(r"([\d.]+)/([\d.]+)", tex)
    ratios = receipt("relaxation")["sharp_by_n"]
    require(len(points) == len(ratios) == 32, "Number of points")
    for n, (x, y) in enumerate(points, 1):
        ratio = Q(ratios[str(n)])
        require(ratio * (1 - Q(n - 1, n) ** n) == 1, "Wrong gap", n)
        require(abs(float(x) - math.log2(n)) < 1e-7 and abs(Q(y) + 1 - ratio) < Q(1, 10**7), n)
        book.add(f"point-{n}", book.find("Figure 2. Ratios"), f"n={n}, V/LP={ratio}")
        book.resolve(f"point-{n}", "receipts/relaxation.json sharp_by_n and equation (17)")
    book.resolve("figure-2", f"fig_gap.pdf {digest(gap)} | receipts/relaxation.json")
    book.number("limit", "1.582", "§5.4 and gap-data.tex, rounded e/(e−1)")


# Files are optional offline copies. Physical page ranges refer to these specific PDFs.
SOURCES = [
    ("GHW", "ghw", "2–5, 11–20, 24"),
    ("PW", "pw1", "1–2, 5, 14, 34"),
    ("GKZ", "journal", "5, 15–16, 18–22, 28–29"),
    ("GLW", "two", "2–4"),
    ("CGKZ", "prior", "2–5"),
    ("JKZ", "rec", "1–2"),
    ("LBGKP", "tcs", "1–3, 10"),
    ("W", "rats", "5, 8–11"),
    ("X3C", "x3c", "4"),
    ("HET", "note", "1"),
    ("OR24", "or24-public", "58"),
    ("SIG25", "sigopt-public", "32"),
]


def citations(book, local):
    ref = NOTE.read_text().split("## Source ledger\n")[1]
    meta = receipt("priority")
    known = {}
    pg = book.find("Source ledger")
    printed = re.findall(r"^[0-9a-f]{64}$", book.pages[pg], re.M)
    items = re.findall(r"^\*\*(\w+)\.\*\* (.*)\n.(\w{64}).$", ref, re.M)
    require(len(printed) == len(items) == len(SOURCES), "Source count")
    for (label, stem, pages), (key, row, sha), pdfhash in zip(SOURCES, items, printed, strict=True):
        require(label == key and sha == pdfhash and pages in row, label)
        nums = set()
        for section in pages.split(", "):
            pair = list(map(int, section.split("–")))
            nums.update(range(pair[0], pair[-1] + 1))
        if local:
            src = local / (stem + ".pdf")
            require(digest(src) == sha, "Source hash", src)
            info = poppler("pdfinfo", src)
            require(int(re.search(r"Pages:\s+(\d+)", info)[1]) >= max(nums), stem)
        if label == "GHW":
            require(meta["GHW_version_check"]["pdf"]["sha256"] == sha, "GHW version")
        for link in re.findall(r"\]\((https://[^)]+)\)", row):
            known[link] = (label, nums, f"{label} PDF pp. {pages} | {sha}")
    metadata = set()
    for query, counts in (("forward_search", [2, 0]), ("GKZ_forward_search", [13, 11])):
        for engine, count in zip(("OpenAlex", "Semantic Scholar"), counts, strict=True):
            value = meta[query][engine]
            require(len(value["records"]) == count, query, engine)
            metadata.add(value["url"])
    metadata.update(x["doi"] for x in meta["GKZ_forward_search"]["OpenAlex"]["records"])
    snapshot = meta["arxiv_oai_screen"]
    require(snapshot["distinct_records"] == sum(snapshot["datestamps"].values()) == 20804, "OAI")
    require(len(snapshot["hits"]) == 28, "OAI hits")
    book.number(
        "priority", "20,804 distinct identifiers", "receipts/priority.json arxiv_oai_screen"
    )
    book.number("hits", "matched 28 records", "receipts/priority.json arxiv_oai_screen.hits")
    book.number("ghw-search", "first ten results", "receipts/priority.json Crossref_title_screen")
    book.number("gkz-search", "13 and 11 records", "receipts/priority.json GKZ_forward_search")
    # PDF links wrapped across lines have adjacent annotations for the same citation.
    links = re.findall(r"^\s*(\d+)\s+Annotation\s+(\S+)$", poppler("pdfinfo", "-url", PDF), re.M)
    unique = [entry for entry, _ in groupby(links)]
    original = re.findall(r"\]\((https://[^)]+)\)", NOTE.read_text())
    require([s for _, s in unique] == original, "Dropped or altered links")
    for i, (page, url) in enumerate(unique, 1):
        key = f"cite-{i}"
        book.add(key, int(page), url)
        root, _, p = url.partition("#page=")
        if root in known:
            label, allowed, description = known[root]
            if p:
                require(int(p) in allowed, label, p)
                description += f" | link p. {p}"
            book.resolve(key, description)
        else:
            require(url in metadata, "Ambiguous external source", url)
            book.resolve(key, "receipts/priority.json, metadata only")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--write", action="store_true")
    cli.add_argument("--sources", type=Path, help="directory with the PDFs listed in SOURCES")
    args = cli.parse_args()
    book = Ledger()
    proofs(book)
    tables(book)
    experiments(book)
    sharpness(book)
    figures(book)
    citations(book, args.sources)
    book.export(args.write)


if __name__ == "__main__":
    main()
