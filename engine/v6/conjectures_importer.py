"""Track 3 frontier problem importer for google-deepmind/formal-conjectures & erdosproblems.com.

Supports offline curated starter generation AND optional live fetch/filter against
research/v6/do_not_duplicate_2026_12.json so solved/claimed problems are never admitted.
Every problem explicitly declares its `strategy` (`evolutionary_witness` vs `lean_proof_search`)
so symbolic/analytic conjectures are never routed to fake numerical probes (P1-7).
"""

from __future__ import annotations

import argparse
import json
import pathlib
import re
import urllib.request
from typing import Any

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
DEFAULT_DND_PATH = REPO_ROOT / "research/v6/do_not_duplicate_2026_12.json"
DEFAULT_TRACK3_OUT = REPO_ROOT / "research/v6/tracks/track3_frontier_formal_conjectures.json"

# P1-9: Normalize all Unicode hyphens/dashes/minus signs -> ASCII '-' and smart quotes -> ASCII '\''.
_UNICODE_DASH_RE = re.compile(r"[\u2010-\u2015\u2212\ufe58\ufe63\uff0d]")
_UNICODE_APOS_RE = re.compile(r"[\u2018\u2019\u02bc]")


def normalize_dnd_text(text: str) -> str:
    """Normalize Unicode dashes/apostrophes and collapse whitespace before DND matching."""
    t = _UNICODE_DASH_RE.sub("-", text)
    t = _UNICODE_APOS_RE.sub("'", t)
    return " ".join(t.strip().split())


CURATED_STARTER_PROBLEMS: list[dict[str, Any]] = [
    {
        "id": "fc-erdos-0001",
        "title": "Erdos #1: Distinct Subset Sums Lower Bound",
        "source": "erdosproblems.com/1",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.1",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "If A subset {1..N} has all 2^n subset sums distinct, prove N >= c * 2^n.",
        "priority": 1,
        "tags": ["erdos", "additive-combinatorics", "subset-sums"],
    },
    {
        "id": "fc-erdos-0003",
        "title": "Erdos #3: Large Sets Contain Arbitrarily Long Arithmetic Progressions",
        "source": "erdosproblems.com/3",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.3",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Any set A of positive integers with divergent reciprocal sum contains k-term arithmetic progressions for every k.",
        "priority": 2,
        "tags": ["erdos", "arithmetic-progressions", "number-theory"],
    },
    {
        "id": "fc-erdos-0009",
        "title": "Erdos #9: Upper Density of Odd Integers Not of the Form p + 2^k + 2^l",
        "source": "erdosproblems.com/9",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.9",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Determine whether the set of odd integers not expressible as p + 2^k + 2^l has positive upper density.",
        "priority": 2,
        "tags": ["erdos", "primes", "powers-of-two"],
    },
    {
        "id": "fc-erdos-0023",
        "title": "Erdos #23: Making Triangle-Free Graphs on 5n Vertices Bipartite",
        "source": "erdosproblems.com/23",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.23",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"n_scale": 2},
        "summary": "Every triangle-free graph on 5n vertices can be made bipartite by deleting at most n^2 edges.",
        "priority": 1,
        "tags": ["erdos", "graph-theory", "flag-algebras"],
    },
    {
        "id": "fc-erdos-0028",
        "title": "Erdos-Turan #28: Unbounded Representation Function of Additive Bases",
        "source": "erdosproblems.com/28",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.28",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "If A + A covers all sufficiently large integers, then the representation count r_{A+A}(n) is unbounded.",
        "priority": 1,
        "tags": ["erdos", "additive-bases", "number-theory"],
    },
    {
        "id": "fc-erdos-0030",
        "title": "Erdos #30: Error Term in Maximal Sidon Set Size h(N)",
        "source": "erdosproblems.com/30",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.30",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "Determine whether the largest Sidon subset of {1..N} satisfies h(N) = N^(1/2) + O_eps(N^eps).",
        "priority": 1,
        "tags": ["erdos", "sidon-sets", "combinatorics"],
    },
    {
        "id": "fc-erdos-0036",
        "title": "Erdos #36: Minimum Overlap Problem Sharp Constant",
        "source": "erdosproblems.com/36",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.36",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"bins": 8},
        "summary": "Strictly improve either endpoint of the minimum overlap interval in the December 2026 record registry.",
        "priority": 1,
        "tags": ["erdos", "minimum-overlap", "step-functions", "LP"],
    },
    {
        "id": "fc-erdos-0041",
        "title": "Erdos #41: Triple-Sum Sidon (B_3) Sets Growth Rate",
        "source": "erdosproblems.com/41",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.41",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "For infinite B_3 sets of positive integers, determine whether lim inf |A cap [1,N]| / N^(1/3) = 0.",
        "priority": 2,
        "tags": ["erdos", "B3-sets", "additive-combinatorics"],
    },
    {
        "id": "fc-erdos-0043",
        "title": "Erdos #43: Disjoint Sidon Sets with Disjoint Difference Sets",
        "source": "erdosproblems.com/43",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.43",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "Bound |A|^2 + |B|^2 for Sidon sets A, B in {1..N} with (A-A) cap (B-B) = {0}.",
        "priority": 1,
        "tags": ["erdos", "sidon-sets", "difference-sets"],
    },
    {
        "id": "fc-erdos-0053",
        "title": "Erdos #53: Sum-Product Conjecture Exponent",
        "source": "erdosproblems.com/53",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.53",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "For any finite integer set A, prove max(|A+A|, |AA|) >> |A|^(2 - eps) for every eps > 0.",
        "priority": 2,
        "tags": ["erdos", "sum-product", "incidence-geometry"],
    },
    {
        "id": "fc-erdos-0060",
        "title": "Erdos #60: Supersaturation of 4-Cycles Beyond ex(n, C_4)",
        "source": "erdosproblems.com/60",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.60",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"num_vertices": 7},
        "summary": "Does every n-vertex graph with ex(n, C_4) + 1 edges contain >> n^(1/2) copies of C_4?",
        "priority": 1,
        "tags": ["erdos", "extremal-graph-theory", "C4"],
    },
    {
        "id": "fc-erdos-0090",
        "title": "Erdos #90: Planar Unit Distance Problem",
        "source": "erdosproblems.com/90",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.90",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Any n points in R^2 determine at most O(n^(1 + c / log log n)) unit distances.",
        "priority": 2,
        "tags": ["erdos", "discrete-geometry", "unit-distances"],
    },
    {
        "id": "fc-erdos-0136",
        "title": "Erdos #136: Erdos-Gyarfas Generalized Ramsey Number f(n, 4, 5)",
        "source": "erdosproblems.com/136",
        "formal_conjectures_ref": "FormalConjectures.ErdosProblems.136",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"num_vertices": 7, "num_colors": 7},
        "summary": "Determine the asymptotic ratio f(n, 4, 5) / n for edge-colorings of K_n where every K_4 sees >= 5 colors.",
        "priority": 1,
        "tags": ["erdos", "ramsey", "colorings"],
    },
    {
        "id": "fc-kakeya-d4",
        "title": "Kakeya d=4: Minkowski and Hausdorff Dimension of Besicovitch Sets in R^4",
        "source": "google-deepmind/formal-conjectures",
        "formal_conjectures_ref": "FormalConjectures.OpenProblems.KakeyaD4",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Resolve whether every Besicovitch set in R^d for d >= 4 (starting at Kakeya d=4) has full Hausdorff and Minkowski dimension d.",
        "priority": 2,
        "tags": ["harmonic-analysis", "kakeya", "d>=4"],
    },
    {
        "id": "fc-hadwiger-nelson",
        "title": "Hadwiger-Nelson Problem (6 vs 7): Chromatic Number of the Unit Distance Graph in R^2",
        "source": "google-deepmind/formal-conjectures",
        "formal_conjectures_ref": "FormalConjectures.OpenProblems.HadwigerNelson",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Resolve whether chi(R^2) is 6-colorable or 7-colorable (6 vs 7) via finite unit-distance subgraph SAT witnesses or explicit colorings.",
        "priority": 1,
        "tags": ["discrete-geometry", "chromatic-number", "SAT"],
    },
    {
        "id": "fc-singmaster",
        "title": "Singmaster Conjecture: Uniform Multiplicity Bound in Pascal's Triangle",
        "source": "google-deepmind/formal-conjectures",
        "formal_conjectures_ref": "FormalConjectures.OpenProblems.Singmaster",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "Prove there is an absolute constant C bounding the number of times any integer t > 1 appears as a binomial coefficient.",
        "priority": 2,
        "tags": ["number-theory", "binomial-coefficients", "diophantine"],
    },
    {
        "id": "fc-zaremba",
        "title": "Zaremba Conjecture: Bounded Partial Quotients for Every Denominator q",
        "source": "google-deepmind/formal-conjectures",
        "formal_conjectures_ref": "FormalConjectures.OpenProblems.Zaremba",
        "status": "open",
        "strategy": "evolutionary_witness",
        "evaluator": "formal_conjecture_witness",
        "params": {"dim": 6},
        "summary": "For every integer q >= 2, there exists coprime a < q whose continued fraction partial quotients are all at most 5.",
        "priority": 1,
        "tags": ["number-theory", "continued-fractions", "witness-search"],
    },
    {
        "id": "fc-littlewood",
        "title": "Littlewood Conjecture on Simultaneous Diophantine Approximation",
        "source": "google-deepmind/formal-conjectures",
        "formal_conjectures_ref": "FormalConjectures.OpenProblems.Littlewood",
        "status": "open",
        "strategy": "lean_proof_search",
        "evaluator": "lean_proof_search",
        "params": {},
        "summary": "For all real alpha, beta, lim inf_{n -> inf} n * ||n*alpha|| * ||n*beta|| = 0.",
        "priority": 2,
        "tags": ["diophantine-approximation", "dynamics"],
    },
]


SUPPLEMENTAL_DND_ENTRIES: tuple[dict[str, Any], ...] = (
    {
        "id": "wowii-conj-402",
        "title": "WOWII conjecture 402",
        "status": "CLAIMED_2026",
        "policy": "do not duplicate",
        "attribution": "google-deepmind/formal-conjectures #10209, #10549",
        "aliases": [
            "wowii-conj-402",
            "wowii-402",
            "WOWII conjecture 402",
            "WOWII #402",
            "Written on the Wall II conjecture 402",
        ],
        "patterns": [
            r"\b(?:wowii|written\s+on\s+the\s+wall\s+ii)[-\s]*(?:conj(?:ecture)?\.?[-\s]*)?#?0*402\b",
        ],
        "open_exceptions": [],
    },
)


def load_dnd_registry(path: pathlib.Path = DEFAULT_DND_PATH) -> dict[str, Any]:
    reg = json.loads(path.read_text(encoding="utf-8"))
    entries = list(reg.get("entries", []))
    seen_ids = {str(e.get("id", "")) for e in entries}
    for extra in SUPPLEMENTAL_DND_ENTRIES:
        if extra["id"] not in seen_ids:
            entries.append(dict(extra))
            seen_ids.add(extra["id"])
    reg["entries"] = entries
    return reg


def _strip_allowed_spans(text: str, exceptions: list[str]) -> str:
    """Remove ONLY exact matched allowed exception spans so compound queries never fail open."""
    residual = normalize_dnd_text(text)
    if not exceptions or not residual:
        return residual
    sorted_exc = sorted(
        (n for e in exceptions if (n := normalize_dnd_text(e))),
        key=lambda s: (-len(s), s),
    )
    for exc in sorted_exc:
        pat = re.compile(
            rf"(?<![a-z0-9]){re.escape(exc)}(?![a-z0-9])",
            flags=re.IGNORECASE | re.ASCII,
        )
        while True:
            nxt = normalize_dnd_text(pat.sub(" ", residual))
            if nxt == residual:
                break
            residual = nxt
            if not residual:
                return ""
    return residual


def match_dnd(query: str, registry: dict[str, Any]) -> dict[str, Any] | None:
    """Return matching Do-Not-Duplicate entry if query (after stripping exact allowed spans) is blocked."""
    normalized = normalize_dnd_text(query)
    if not normalized:
        return None
    for entry in registry.get("entries", []):
        residual = _strip_allowed_spans(normalized, list(entry.get("open_exceptions", [])))
        if not residual:
            continue
        res_lower = residual.lower()
        for alias in entry.get("aliases", []):
            al = normalize_dnd_text(alias).lower()
            if not al:
                continue
            if res_lower == al or re.search(
                rf"(?<![a-z0-9]){re.escape(al)}(?![a-z0-9])",
                res_lower,
                flags=re.ASCII,
            ):
                return entry
        for pat in entry.get("patterns", []):
            if re.search(pat, residual, flags=re.IGNORECASE | re.ASCII):
                return entry
    return None


def filter_problems(
    problems: list[dict[str, Any]], registry: dict[str, Any]
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    admitted: list[dict[str, Any]] = []
    blocked: list[dict[str, Any]] = []
    for prob in problems:
        probe_text = f"{prob.get('id', '')} {prob.get('title', '')} {prob.get('summary', '')}"
        hit = match_dnd(probe_text, registry)
        if hit is not None:
            blocked.append({"problem_id": prob.get("id"), "blocked_by": hit["id"]})
        else:
            admitted.append(prob)
    return admitted, blocked


def fetch_remote_formal_conjectures(limit: int = 25, timeout: int = 10) -> list[dict[str, Any]]:
    """Best-effort live fetcher for google-deepmind/formal-conjectures directory listing."""
    api_url = (
        "https://api.github.com/repos/google-deepmind/formal-conjectures/"
        "contents/FormalConjectures/ErdosProblems"
    )
    req = urllib.request.Request(api_url, headers={"User-Agent": "autoresearcher-v6"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        items = json.loads(resp.read().decode("utf-8"))
    fetched: list[dict[str, Any]] = []
    for item in items:
        name = str(item.get("name", ""))
        m = re.fullmatch(r"(\d+)\.lean", name)
        if not m:
            continue
        num = int(m.group(1))
        fetched.append(
            {
                "id": f"fc-erdos-{num:04d}",
                "title": f"Erdos #{num}: Formal Conjectures Lean 4 Target",
                "source": f"erdosproblems.com/{num}",
                "formal_conjectures_ref": f"FormalConjectures.ErdosProblems.{num}",
                "status": "open",
                "strategy": "lean_proof_search",
                "evaluator": "lean_proof_search",
                "params": {},
                "summary": f"Lean 4 formal conjecture imported from FormalConjectures/ErdosProblems/{name}.",
                "priority": 2,
                "tags": ["erdos", "formal-conjectures", "lean4"],
            }
        )
        if len(fetched) >= limit:
            break
    return fetched


def build_track3_pack(
    dnd_path: pathlib.Path = DEFAULT_DND_PATH,
    out_path: pathlib.Path = DEFAULT_TRACK3_OUT,
    fetch_live: bool = False,
) -> dict[str, Any]:
    registry = load_dnd_registry(dnd_path)
    candidates = list(CURATED_STARTER_PROBLEMS)
    live_added = 0
    if fetch_live:
        seen = {p["id"] for p in candidates}
        try:
            for item in fetch_remote_formal_conjectures():
                if item["id"] not in seen:
                    candidates.append(item)
                    seen.add(item["id"])
                    live_added += 1
        except Exception:
            live_added = 0

    admitted, blocked = filter_problems(candidates, registry)
    pack = {
        "schema_version": "ar-v6.track.v1",
        "id": "track3",
        "name": "Track 3: Formal Conjectures & Open Erdos Lean 4 Frontier",
        "description": (
            "Curated and importer-managed queue of open problems from google-deepmind/formal-conjectures "
            "and erdosproblems.com, fail-closed filtered against do_not_duplicate_2026_12.json."
        ),
        "dnd_registry_date": registry.get("as_of_date", "2026-12-14"),
        "live_fetched_count": live_added,
        "filtered_out_count": len(blocked),
        "problems": admitted,
    }
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(pack, indent=2) + "\n", encoding="utf-8")
    return pack


def main() -> int:
    parser = argparse.ArgumentParser(description="Build & filter Track 3 formal-conjectures pack.")
    parser.add_argument("--dnd", type=pathlib.Path, default=DEFAULT_DND_PATH)
    parser.add_argument("--out", type=pathlib.Path, default=DEFAULT_TRACK3_OUT)
    parser.add_argument("--fetch-live", action="store_true")
    args = parser.parse_args()
    pack = build_track3_pack(dnd_path=args.dnd, out_path=args.out, fetch_live=args.fetch_live)
    print(
        json.dumps(
            {
                "track": pack["id"],
                "admitted": len(pack["problems"]),
                "filtered_out": pack["filtered_out_count"],
                "out": str(args.out),
            }
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
