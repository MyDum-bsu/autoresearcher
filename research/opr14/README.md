# OPR-14 · Continuous two-stage selection

[Technical note (PDF)](paper/main.pdf) · [Markdown](OPR14_TECHNICAL_REPORT.md) ·
[LaTeX](paper/main.tex) · [Study guide](guide/01-intuition-and-map.md)

The buyer commits to some items, observes all late prices, then completes
each quota. One continuous **relative** budget couples all groups. The
[frozen specification](PROBLEM_SPEC.md) fixes this order and the test
predictions. The [Graveyard](GRAVEYARD.md) preserves eleven failed shortcuts
and two numerical discrepancies. None of H, P or A failed an exact test.

| Claim | Conclusion | Where to check |
|---|---|---|
| H | Strong NP-completeness for every fixed positive rational budget, one group with the quota in the input, a common first price and integer data | [§3](paper/main.pdf#page=3), [code correctness](lean/OPR14/Hardness.lean), [integer game](lean/OPR14/Flat.lean) |
| P | Polynomial time for bounded local quotas, with the degree depending on the quota bound | [§4](paper/main.pdf#page=5), [price scan](algorithms.py), [exactness](lean/OPR14/Exact.lean) |
| P′ | A group with few distinct positive widths can instead use exact mass tables | [§4.1](paper/main.pdf#page=7), [implementation](widths.py) |
| A | Binary policies within $1+\epsilon$ for arbitrary quotas, accelerated to $O(n^2/\epsilon^2)$ arithmetic operations | [§5](paper/main.pdf#page=8), [basic DP](algorithms.py), [accelerated DP](relaxation.py), [bound](lean/OPR14/Accelerated.lean) |
| R | The sharp worst-case ratio of binary optimum to fractional LP at size $n$ is $1/(1-(1-1/n)^n)$ | [§5.4](paper/main.pdf#page=10), [threshold policy](lean/OPR14/Relaxed.lean), [integer attainment](lean/OPR14/Geometric.lean) |

The [cost model](paper/main.pdf#page=2) counts exact rational operations,
comparisons, rounding, gcd, lcm and indexing at unit cost. For costs and
budget with at most $\ell$ bits per numerator or denominator and a tolerance
encoded in $\ell_\epsilon$ bits, put
$\mathcal L=n\ell+\ell_\epsilon+\log(2n/\epsilon)$. The accelerated
scheme operates on $O(\mathcal L)$-bit numbers. With schoolbook arithmetic
it uses $O(n^2\mathcal L^2/\epsilon^2)$ bit operations.

Integer input data can give policy costs separated by a fraction with
exponentially large denominator. [Proposition 8](paper/main.pdf#page=12)
and its [Lean witnesses](lean/OPR14/Separation.lean) explain why the usual
integer-objective objection to H and A together does not apply.

## First check without installing packages

Run all commands below from the repository root. The first command needs
only Python 3.12 and the files in this directory.

```sh
python3.12 -I -S -B research/opr14/verify_certificates.py
```

The [reader](verify_certificates.py) independently enumerates legal early
masks, checks one feasible attack per mask, and computes the cheapest
binary response to it. The smallest such cost lower-bounds the optimum.
A feasible price and mass certificate for P matches that lower bound.
A second tight certificate also pins down each approximate policy's
actual worst cost, including policies whose rounded charge is loose.
The [archive](receipts/certificates.jsonl) covers 613 distinct instances
and 32,743 early sets. [Per-policy bounds](receipts/bounds.csv) give
$L=V$, $J$, $F$, $U$, both residuals and the allowance $\epsilon L$.

| Solver | Largest observed $J/V$ at $V>0$ | $\epsilon$ there | Cases with $J>V$ | Median CPU seconds for 613 plans |
|---|---:|---:|---:|---:|
| P | 1 | any | 0 | 9.22 |
| A | 2132/1663 | 1 | 35 | 20.42 |
| Accelerated A | 652093/599936 | 1/4 | 30 | 0.74 |

Every row passed $V\le J\le F\le U\le (1+\epsilon)V$, including 57
zero optima. The [measurements](receipts/timing.json) use three passes
on CPython 3.12.3 and an AMD EPYC 7B12, excluding verification. The
accelerated method needed its DP in only three of these cases. Separate
[stress tests](receipts/relaxation.json) forced the single-scale search
on 1,803 cases. The timings and ratios describe these inputs only.

## Actual worst-case ratios

[Appendix A](paper/main.pdf#page=23) proves that, over all sizes at fixed
rational $0<\epsilon\le1$, the supremum of the returned policy ratio
$J/V$ for $V>0$ is $1+\epsilon$ for the basic scheme and
$\min(1+\epsilon,e/(e-1))$ for the accelerated one. The proof uses the
implementations' tie rules. This is a paper analysis of the algorithms.
The [predictions](SHARPNESS.md), [244 additional trials](receipts/sharpness.json)
and [checker](sharpness.py) include one-bucket changes, reordered and
perturbed costs and near-boundary DP runs. These trials are separate
from the sample above.

## Use a policy

A group contains triples $(C_i,c_i,D_i)$ and its quota. Supply integers
or `fractions.Fraction`. Indices start at zero within each group.

```python
from fractions import Fraction as Q
from research.opr14.algorithms import exact, fptas
from research.opr14.game import Group, Instance, check_plan, complete
from research.opr14.relaxation import fast_fptas
from research.opr14.widths import exact_widths

x = Instance((Group(((2, 0, 1), (2, 0, 1)), 1),), 1)
p = exact(x)
assert p.upper == exact_widths(x).upper == Q(1, 2)
assert complete(x, p.early, ((1, 0),)) == (((1,),), 0)
for solve in (fptas, fast_fptas):
    plan = solve(x, Q(1, 4))
    assert p.upper <= check_plan(x, plan) <= plan.upper <= Q(5, 8)
```

Execute only `plan.early` before observation. Call `game.complete` on
observed **prices**, or `game.play` to validate a simulated deviation
vector. `plan.mass` and `plan.theta` certify the bound. The exact methods
can take exponential time without their parameter restrictions.

## Reproduce the CPU experiments

```sh
python3.12 -m venv tmp/opr14-env
. tmp/opr14-env/bin/activate
python -m pip install -r research/opr14/requirements.txt
export OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1
python -B -m pytest -q research/opr14
python -B -m research.opr14.replay
python -B -m research.opr14.make_certificates
python -B -m research.opr14.benchmark --check
```

* [Replay](replay.py) runs the repository Graveyard, T1–T7 and nine
  experiment outputs under normal and optimized Python. It compares
  bytes, including the floating diagnostics. Use the pinned environment
  for that comparison. [modes.json](receipts/modes.json) is a historical
  record at the original falsification commit. The expanded suite has
  744 pytest cases.
* For a single run use `python -B -m research.opr14.falsify_opr14 --scipy --output tmp/opr14.json --csv tmp/opr14.csv`.
  The [scenario oracle](oracle.py) and a rational LP check the policy.
  The SciPy LP and MILP serve as diagnostics on 608 cases. The exact
  checks settle both disagreements with default presolve.
* The archive generator compares bytes by default. The timing command
  compares only deterministic results and prints new measurements.

## Recheck the Lean development

The offline checker uses `~/.elan/bin`, the [pinned compiler](lean/lean-toolchain)
and a built dependency cache matching the repository's
[Lake manifest](../../verification/lean/lake-manifest.json).
Set `ARO_LEAN_LAKE_DIR` to the hydrated `.lake` directory if it is
elsewhere. The checker reads its `packages` subdirectory, verifies the
package revisions and compiles the local sources in a fresh directory.

```sh
python -B research/opr14/lean/check.py --list
python -B research/opr14/lean/check.py --lake-only
```

The first command prints the [inventory](lean/Inventory.lean). The second
runs `lake build OPR14`, checks `#print axioms` and tests the statements.
The [receipt](receipts/lean.json) and [raw output](receipts/axioms.txt)
cover 43 modules and 304 named theorems. The only reported axioms are
`propext`, `Classical.choice` and `Quot.sound`. The `--lake-only` run
excludes the separate `leanchecker` replay.

The [singleton control](lean/controls/Vacuity.lean) proves the former
existential claim by choosing a one-item game after deciding exact cover.
It checks both current statements against (7). Lean must reject the old
proof for `Encoding.integer_reduction`. Seven further controls change
individual conclusions and check where and why each proof fails.

[§8](paper/main.pdf#page=17) maps the formal statements to the paper.
The [game](lean/OPR14/Game.lean) has binary decisions with observation
of prices. The repository's frozen linear-control model is separate.
For every valid code, `Code.encode` fixes the integer game used by both
`integer_reduction` and [`joint`](lean/OPR14/Joint.lean). The sweep bound
applies to its own least certificate, even when its charge exceeds the
binary optimum. `Relax.sharp_integer` verifies every row of (17) and
both optimal values for all $n\ge1$. NP membership, construction time,
operation and bit bounds, P′, the limiting ratio and correspondence
with Python are paper arguments.

## Check the paper

Use Poppler 24.02 for the PDF audit. The byte-for-byte build used Pandoc
3.9, pdfTeX 1.40.25 (TeX Live 2023, Debian), TikZ, `standalone` and the
packages and fonts in [template.tex](paper/template.tex). Pandoc 3.9 is
also available in the `pypandoc_binary==1.17` wheel under
`pypandoc/files`. The PDF build disables shell escape.

```sh
python -B research/opr14/paper/build.py --check
python -B research/opr14/paper/audit.py
(cd research/opr14 && sha256sum -c paper/audit/sha256.txt)
python -B -m learn.build_pack guide --track opr-14 --guides-root research/opr14 --validate-gate --no-style
```

The [ledger](paper/audit/ledger.csv) and [layout check](paper/audit/visual.md)
identify 243 rendered anchors and describe each page. For an optional
rehash of the twelve cited external PDFs pass `--sources DIR` to `audit.py`.
The filenames in source-ledger order are `ghw.pdf`, `pw1.pdf`, `journal.pdf`,
`two.pdf`, `prior.pdf`, `rec.pdf`, `tcs.pdf`, `rats.pdf`, `x3c.pdf`, `note.pdf`,
`or24-public.pdf` and `sigopt-public.pdf`. These PDFs are external to
this work.

## Status

Local candidate as of 12 December 2026. [§9.1](paper/main.pdf#page=20)
compares the decision orders in GHW and the 3 December commitment paper.
The [search record](receipts/priority.json) documents the finite literature
screen and the supplied starting arguments. The independent review of
`881203e` predates this revision. Priority, independent review of the
revised candidate and owner attestation remain open.
