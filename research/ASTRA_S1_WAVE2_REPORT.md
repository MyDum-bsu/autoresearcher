# OPR-02 | Scalar P6 support frontier — local verification

**Result.** For the scalar durable-stock model the support-sensitive bracket, both endpoint witnesses, the unrestricted adaptive value, and sufficient terminal-buffer exactness now have kernel proofs. On the refuted parent instance the dense and unrestricted values are both **156**, strictly below **2046/13**. This is a local candidate, not an independent review or owner attestation. The candidate is the commit containing this report; its parent is `7992b099812ee3c28570a4426fcd32e6afcd915e`.

## What the kernel establishes

The entry point is [`P6SupportFrontier.lean`](../verification/lean/AroProofs/P6SupportFrontier.lean); all names below are in `AroProofs.P6`. `Levels` takes the infimum over feasible worst-cost epigraph bounds; `Worst` additionally supplies an attaining path. Dates are zero-indexed; `X (i+1)` cannot read the current demand `z i`. Integer `1 ≤ G ≤ T` bounds **one** sum of real, not necessarily binary, demands.

| Declaration | Interpretation |
|---|---|
| `blind_column_lower`, `sparse_bracket` | At the common zero path, cumulative production through date `j` is at least `min(G,max(1,j−s))`. Bounds on the best value range over **all** masks with at most `s` raw entries. |
| `static_value`, `lag_worst`, `lag_affine`, `lag_support_card` | Static is sharp at `s=0`. Replacing last demand uses exactly `T−1` slopes and has worst cost `c+hT+(c−h)₊ min(G,T−1)`. It need not be an optimal lag-mask policy. |
| `adaptive_lower`, `capped_feasible`, `adaptive_value` | The causal cap attains `c+hT+(c−h)₊(G−1)`. The lower bound uses only service and indistinguishable prefixes, not affinity or positive normalized increments. |
| `bufferRawAffine_eq`, `bufferRawSupport_le`, `terminal_buffer_exact` | For `1 ≤ G < T`, `Δ>0`, `c≥h>0`, nonnegative offsets and `lo_T ≥ Δ(1−2h/(c+h))`, an explicit affine map of **raw past demands** uses at most `2T−3` slopes. Its raw orders are nonnegative, service holds, and its attained cost equals the universal lower bound `c Σ lo + Δ[cG+h(T−G+1)]`. |
| `refuted_parent_c83f2a6` | For `(T,G,c,h,Δ,lo)=(4,2,10,1,2,(2,3,1,5))`, the theorem asserts `RawOptimal … 156` **and** `156 < 2046/13`, not merely the arithmetic inequality. The witness costs `156−2z₄` on each path (one-based indexing). |

The pre-existing **one-closure envelope** formalizes a projected prefix–cost-level feasible set, not inventory. The **perishable multi-site** scale data measure a prescribed lag-minus-dense gap and a dense-minus-lifted gap, **not** the width of a scalar support bracket. The perishable theory, scalar asymptotics and below-floor interpolation have paper proofs, not Wave 2 kernel receipts. No necessity of the terminal floor or exact quadratic-support lower bound for unbuffered scalar P6 is claimed.

## Verification receipts

| Check | Local outcome |
|---|---|
| Requested default / three-target `lake build` | Both exit 0 (2,393 / 2,389 jobs); Lean `4.35.0-rc2`, Mathlib `c58b47adb340faa641e363aef2a460dc534bf172`. No P6 source warnings. Lake warns about manifest metadata despite the matching revision; four older source modules replay linter/deprecation warnings. No warning suppression or dependency update. |
| Live `lake env lean AroProofs/Inventory.lean` | All **34/34 new public theorems** found by name, 154 total named inventory results; axiom sets restricted to `propext`, `Classical.choice`, `Quot.sound`. [Verbatim P6 lines](ASTRA_S1_P6_AXIOMS.txt), SHA-256 `357cf71db3fb2b2f13bac3fc125624bc657267d658ff5c0970502d87cbfdad92`. Comment/string-stripped scan of all 57 project Lean sources: no active `sorry`, `sorryAx`, `admit` or `axiom`. |
| Frozen-core checks | `make verify-lean` passed. Local G3 with the pinned toolchain: frozen files intact, C1–C4/C6 compiled, C5 rejected `−2` in place of `−3`, C6Negative rejected the incompatible suffix equality. Episode regressions: 8 references accepted and 5 negative controls rejected. Initial unpinned episode subprocess timed out; pinning the toolchain in its scratch directory resolved it without changing a gate. |
| Falsification | Graveyard replayed 14 entries. `pipeline.check_falsification` found byte-identical Graveyard and battery outputs under `-B`/`-B -O`. `make verify-falsifiers`: T1–T7 **7/7**, falsifier unit tests **17/17**, each in both modes. Calibration, not a proof of P6. |
| Domain regressions | `python -B -m pytest -q domains/ogu_aro/tests`: **102 passed**, including exhaustive small-mask rational LP controls, the parent regression and the 18-instance scale grid. No existing test or frozen spec was changed. |
| Manuscript and data | [English PDF](../papers/paper_s1_envelope_and_support/main.pdf), 12 pages; two independent output directories produced byte-identical PDFs. Final pdfLaTeX log: no warnings, unresolved references or overfull boxes. All pages rasterized. Rebuilding the two tables and six PDF/SVG/PNG figure assets twice produced byte-identical files. Scale input SHA-256 `6adde094cf1e89c2a4546ccdc35b86f5b3f392865ba5898041af573aa9fc38eb`; manuscript PDF SHA-256 `aa1256585603671f9ca91def0ae8acdf3f1d5e177b2c6b3203f079b276d0b125`. |

## Replay

At the candidate commit, with the repository Python environment, local Mathlib cache, TeX Live (including PGFPlots) and Poppler:

```sh
set -eu
export TMPDIR="$HOME/.cache/astra-s1/replay" SOURCE_DATE_EPOCH=0 FORCE_SOURCE_DATE=1
mkdir -p "$TMPDIR"
export ELAN_TOOLCHAIN=leanprover/lean4:v4.35.0-rc2
python -B -m domains.ogu_aro.graveyard_witnesses.replay
python -B -m pipeline.check_falsification
make verify-falsifiers verify-lean
python -B -m pytest -q domains/ogu_aro/tests
(cd verification/lean && lake build && lake build AroProofs.BridgeZonotopeEnvelope AroProofs.P6SupportFrontier AroProofs.Inventory && lake env lean AroProofs/Inventory.lean > "$TMPDIR/inventory.log")
grep "^'AroProofs.P6\." "$TMPDIR/inventory.log" | diff - research/ASTRA_S1_P6_AXIOMS.txt
python -B verification/gates/verify_claim.py --gate=g3 --base-ref 7992b099812ee3c28570a4426fcd32e6afcd915e --json
paper=papers/paper_s1_envelope_and_support
python -B "$paper/build_figures_and_tables.py"
(cd "$paper" && for pass in 1 2 3; do pdflatex -no-shell-escape -halt-on-error -interaction=batchmode -output-directory="$TMPDIR" main.tex; done)
cmp "$TMPDIR/main.pdf" "$paper/main.pdf"
```

Independent offline L1 and cross-family semantic review should use the exact candidate commit. Nothing was submitted, published or pushed.
