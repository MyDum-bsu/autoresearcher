# ASTRA S1: one-closure envelopes and two inventory support frontiers

**Local candidate, not an attestation.** For the frozen one-closure control problem, the finite envelope preserves feasibility at **each prefix and each cost level**. For scalar durable inventory, a terminal demand buffer can make a linear-size affine rule exactly optimal even when production is more expensive than holding. In the separate multi-site perishable model, by contrast, a quadratic number of raw-history coefficients in both site count and horizon can be necessary. These are results about three different models. Only the frozen envelope result below is formalized in Lean.

## 1. One exact state reading: eliminate recourse before taking prefix support

The decision maker commits a prefix control block, observes the closure state, then chooses **one** suffix block before any suffix noise. The objective is to minimize a signed terminal linear cost subject to hard terminal rows. The frozen model has linear dynamics, independent box noise across dates, and a nonempty control box. No inverse, stabilizability assumption or optimal-affine-policy assumption is used.

**Kernel result.** At a fixed closure state, Fourier–Motzkin elimination of the tightened suffix inequalities retains exactly the states and levels with a feasible joint suffix block. Projected rows have nonpositive level coefficients: a zero coefficient is a hard feasibility constraint, not a cost bound to divide by. Each resulting row is affine in the observed state. Its largest prefix deviation is the sum of its generator supports and is attained at a corner chosen for **that row**. Thus the prefix and the level alone can certify the existence of a Borel suffix policy. In particular the optimized feasible *level sets* agree, including when empty.

**Declaration map.** All names below are relative to `AroProofs.BridgeZonotopeEnvelope` in [`BridgeZonotopeEnvelope.lean`](../verification/lean/AroProofs/BridgeZonotopeEnvelope.lean). [`Inventory.lean`](../verification/lean/AroProofs/Inventory.lean) imports the module and audits its public theorems.

| Construction (definitions) | Theorems and their conclusions |
|---|---|
| `Row` (`coeff`, `slope`, `level`, `offset`); `Row.value`, `Row.tail`, `Row.pair` | `Row.value_cons` isolates the leading coordinate; `Row.pair_value` evaluates a lower/upper comparison after eliminating it. |
| `step`, `project` | `step_exact` eliminates one scalar, including one-sided or missing bounds. `project_exact` eliminates a finite block by iteration. `project_level_nonpos` preserves nonpositive level coefficients. |
| `terminal`, `frozenRows` | `frozen_level_nonpos` specializes the sign invariant. `frozen_project_exact` identifies the projected system at the observed state with existence of an admissible tightened suffix block. |
| `prefixSupport` | `prefix_support_attained` bounds every prefix noise block and exhibits a maximizing corner for each linear functional. |
| `EnvelopeAt`, `envelopeLevels` | `envelopeAt_iff_vertex` and `envelopeAt_iff_policy` are pointwise equivalences to corner recourse and to existence of a Borel deviation policy. `envelope_eq_vertex`, `envelope_eq_aro`, `envelope_eq_source` identify the three corresponding level sets with the envelope. |
| `nominalFloor` | `nominalFloor_le` bounds the committed prefix contribution from below. `two_sided_certificate` puts a primal `U` in the source level set and gives a lower bound on **every** feasible level using nonnegative projected-row weights with weighted level coefficient `−1`. It does not assert that arbitrary weights attain the optimum. |

Private declarations: `interval_witness` selects a scalar between two finite bound sets. `controlColumn` and `boxRow` encode a propagated control coordinate and a scalar box inequality; `terminal_value`, `box_value`, and `frozen_spec` identify the compiled constraints with the original tightened ones. `corner_apply` expands a linear functional on a corner, and `value_translate` splits a projected row into nominal and deviation terms. No new theorem is declared by the inventory itself.

**Rational implementation, not a verified Lean extraction.** [The circuit-envelope derivation](ASTRA_S1_ENVELOPE.md) and [`zonotope_envelope.py`](../domains/ogu_aro/program_b/zonotope_envelope.py) give an alternative finite projection. Write `p(a)` for the propagated nominal, `K,S,F` for the centered prefix-noise, suffix-control and future-noise images, `R` for hard and cost rows, `b` for their constant bounds, and `v_i=h_F(R_i)`. At the sign-cell vertices of the normalized multiplier simplex, with `t=Rᵀλ` and `s=λ_cost`, the test is

` t·p(a) + λ·(v−b) + h_K(t) − h_S(t) ≤ s η `.

Future noise tightens each row separately; suffix control must satisfy the rows **jointly**. Prefix support acts on their combined normal. Separation gives necessity and sufficiency; linearity of suffix support on each sign cell reduces the check to its vertices. A first-feasible-basis selector recovers a causal suffix. With `l` rows, `g` suffix columns and `ρ=rank(RG)` for suffix matrix `G`, at most `Σ_{j=1}^{min(l,ρ+1)} binom(l,j) binom(g,j−1)` candidate systems need testing. This count is independent of the number of prefix noise generators; evaluating supports is not. Neither this count, the Python enumerator, nor equality of its row list with the Lean projection is a kernel theorem.

**Independent checks.** For chronological three-dimensional rotation dynamics, order `(r,q)=(1,1),(2,1),(2,2),(3,1)`, the exact `[L,U]=[v,v]` values against the corner LP were `v=(−2,−3,−13/4,−13/4)` at noise scale `1/4` and `v=(−1,−2,−3/2,−3/2)` at `1/2`. A mixed multiplier gives `[1/2,1/2]` where the cost unit alone gives `−1`; incompatible hard rows produce an empty domain, not a finite certificate. A 120-dimensional cube example has `2^120` true prefix vertices but five suffix-fan multipliers. This last check counts multipliers, not runtime for solving an exponential reference LP.

## 2. P6: a lower bound for *any* support, not just a lag mask

See [the derivations](ASTRA_S1_P6_BOUNDS.md) and [`p6_support_frontier.py`](../domains/ogu_aro/program_b/p6_support_frontier.py). Demand `z_j∈[0,1]` has a single integer budget `Σ z_j≤G`; the order at date `j` sees only earlier demands. Initial stock is zero; backlog and negative raw orders are forbidden. With positive production and holding costs `c,h`, minimize worst-case `c X_T+h Σ I_j`, where `X` is cumulative production. Let `V_s` optimize over **all** masks with at most `s` nonzero raw causal slopes, intercepts free.

* **Blind-column lower bound.** Put `b_j=min(G,max(1,j−s))`. At most `s` columns can influence orders through date `j`, and the current demand is always blind. Raising `b_j` blind demands from zero to one leaves those orders unchanged. Hence `X_j(0)≥b_j`; even though the test paths differ, the conclusions hold on the **same zero path**. Thus `V_s≥max(V_ARO, c b_T+h Σ b_j)`.
* **Upper witnesses.** At `s=0`, static `X_j=min(j,G)` attains the blind bound: `V_0=cG+h Σ min(j,G)`. Static remains feasible at all larger supports. At `s≥T−1`, the last-demand rule `X_j=1+D_{j−1}`, `D_j=Σ_{i≤j}z_i`, gives `V_s≤min(V_0,B)`, `B=c+hT+(c−h)_+ min(G,T−1)`. The unrestricted adaptive optimum is `V_ARO=c+hT+(c−h)_+(G−1)`, attained by the capped rule `min(G,1+D_{j−1})`. Therefore lag one is exact for `c≤h` or `G=T` and within `(c−h)_+` of dense affine for `G<T`. For `G=1`, static is exact.
* **Strong coupling.** For fixed `c,h>0` and `G/T` bounded away from 0 and 1, static costs order `T²`; lag one costs order `T`. Writing `w=max(0,T−s)`, the blind lower contains `h Σ_{i=1}^w min(G,i)`. Any bounded-factor optimal affine rule must have `s≥T−O(√T)`. For fixed positive relative tolerance the minimal near-optimal support lies between this lower bound and `T−1` for sufficiently large `T`. Example: at `(T,G,c,h)=(120,60,10,1)`, certified bounds are `[6030,6030]` at `s=0`, `[2490,6030]` at `60`, and `[661,670]` at `119`. Widths `0,3540,9` are reported as such; the last two are not equalities.
* **Terminal-buffer exactness.** For raw demands `lo_j+Δz_j`, `lo_j≥0`, common `Δ>0`, `T≥2`, `1≤G<T`, `c≥h>0`, set `α=2h/(c+h)`. If `lo_T≥δ*=Δ(1−α)`, an affine policy with at most `2T−3` slopes attains unrestricted value `L=U=c Σ lo_j+Δ[cG+h(T−G+1)]`. Its normalized cumulative last order target is `X_T=G+α(D_{T−1}−G+1)`; a normalized final increment may be negative while the raw order is nonnegative. Combined with the blind bound after baseline subtraction, the minimum exact raw support is `Θ(T)` under strong coupling in this buffered subfamily. Below the sufficient threshold, mix the terminal rule with lag one using `θ=min(1,lo_T/δ*)` (`θ=1` if `δ*=0`); the resulting upper exceeds the universal lower by exactly `Δ(1−θ)(c−h)`. No necessity of the threshold is implied.

**Refuted parent (`c83f2a6`).** On the unchanged input `T=4,G=2,c=10,h=1,Δ=2,lo=(2,3,1,5)`, the dense affine and unrestricted optima are both **156**; the former purported dense lower `2046/13` exceeds a feasible policy's cost. The optimum under the prescribed one-lag mask is `4131/26`, giving a **sparsification gap of `75/26`** and a **policy-class gap of zero**. The primal and dual now enforce the raw production floor. The old expectation is retained as a strict counterexample in the tests. Exhaustive small-mask checks and finite entry knockouts do not prove quadratic necessary support for general zero-floor scalar P6.

## 3. Scaling certificates: perishable multi-site instance, not scalar P6

[`scale_benchmark_d20_200.py`](../domains/ogu_aro/program_b/scale_benchmark_d20_200.py) uses a cyclic width-`m` routing matrix `B` with `gcd(m,d)=1`, site costs `c_i=i+1` (zero-based), two opposite delivery grades, no carryover, and one **shared** space-time signed budget `|z_sj|≤1, Σ|z_sj|≤G`. At delivery `t` the routed prefix `v_t=B Σ_{s<t} z_s` is known. Every grade order must cover its signed shortfall and be nonnegative. Replacing the joint budget by independent copies for each site is a different instance.

Let `C=Σ c_i`, `M=min(G,mt)`. Static costs `2C Σ_t M`; dense raw-history affine costs `C Σ_t M`. With `r` visible dates at `t`, let `H=min(G,m(t−r))`, `g=min(G,mr)`. A grade-row intercept is at least `b=max(H,gM/(g+M−H))` (use `H` for a zero denominator). This follows by testing nonnegativity on one sign and service on the other; all lower intercepts are paid on the zero path. Opposite affine slopes achieve the bound with constant total cost, giving `2C Σ_t b` for the lag mask. For the lift, `x⁺/⁻=(|v|±v)/2` is pointwise minimal even among nonlinear rules. Its exact worst cost is the sum of the `G` largest weights `(T−1−s)(Bᵀc)_j`: all-positive shocks attain the knapsack upper. The first gap (lag minus dense) measures sparsification; the second (dense minus lift) measures a change of policy class.

**All 72 rational intervals.** Each objective entry `v` denotes the exact interval **`[v,v]`**; residual and declared tolerance are zero. The scale grid uses `G=floor(m(T−1)/2)`, `m=9,19,39,59,79,99` for successive `d`, and lag one. The [CSV](ASTRA_S1_SCALE.csv) also records support bounds, LP sizes, iterations and machine-dependent timings. HiGHS objectives check the formulas numerically; neither solver tolerances nor timings certify these intervals.

| d | T | G | Static | Lag-one affine | Dense affine | Absolute-value lift |
|---:|---:|---:|---:|---:|---:|---:|
| 20 | 10 | 40 | 121800 | 106890 | 60900 | 36441 |
| 20 | 20 | 85 | 527100 | 493290 | 263550 | 157964 |
| 20 | 30 | 130 | 1215900 | 1163190 | 607950 | 364604 |
| 40 | 10 | 85 | 1008600 | 884780 | 504300 | 313114 |
| 40 | 20 | 180 | 4354200 | 4074580 | 2177100 | 1352727 |
| 40 | 30 | 275 | 10036800 | 9601380 | 5018400 | 3120036 |
| 80 | 10 | 175 | 8197200 | 7189560 | 4098600 | 2589810 |
| 80 | 20 | 370 | 35348400 | 33077160 | 17674200 | 11175467 |
| 80 | 30 | 565 | 81453600 | 77918760 | 40726800 | 25763026 |
| 120 | 10 | 265 | 27805800 | 24386340 | 13902900 | 8835952 |
| 120 | 20 | 560 | 119862600 | 112159740 | 59931300 | 38111613 |
| 120 | 30 | 855 | 276170400 | 264184140 | 138085200 | 87849928 |
| 160 | 10 | 355 | 66074400 | 57947120 | 33037200 | 21057121 |
| 160 | 20 | 750 | 284776800 | 266474320 | 142388400 | 90805677 |
| 160 | 30 | 1145 | 656107200 | 627629520 | 328053600 | 209298143 |
| 200 | 10 | 445 | 129243000 | 113343900 | 64621500 | 41258880 |
| 200 | 20 | 940 | 556971000 | 521172900 | 278485500 | 177900416 |
| 200 | 30 | 1435 | 1283184000 | 1227486900 | 641592000 | 410029816 |

**Necessary support is not state dimension.** When `0<G<mt`, testing arbitrary `G` active slots at both signs at a dense optimum forces each in-region slope to `±1/2` by a one-slot exchange. Thus the smallest dense-optimal raw support is at least `2dm Σ_{t:mt>G} t` and at most `2dm Σ_{t=1}^{T−1} t` by construction. These are the two raw-support columns repeated on each policy row of the CSV; they do **not** count that row's fitted nonzeros. With `m` proportional to `d` at half budget this is `Θ(d²T²)`, yet the dense witness uses a running state of dimension `d`. At `(200,30)` the support bracket is `[13068000,17226000]`, lag minus dense is `585894900` and dense minus lift is `231562184`. The reduced LPs are not solves of an unreduced problem with millions of free slopes.

## 4. Reproduction and limits of the evidence

From the repository root, with the local pinned Lean/Mathlib environment and the Python test dependencies:

```sh
(cd verification/lean && lake build && lake build AroProofs.BridgeZonotopeEnvelope AroProofs.Inventory)
python -B -m domains.ogu_aro.graveyard_witnesses.replay
python -B -m pipeline.check_falsification
make verify-falsifiers
python -B -m pytest -q domains/ogu_aro/tests/{test_zonotope_envelope,test_p6_support_frontier,test_astra_s1_frontier}.py
python -B -m pytest -q domains/ogu_aro/tests/test_program_b.py
python -B -m domains.ogu_aro.program_b.scale_benchmark_d20_200
```

**Lean receipt.** With Lean `4.35.0-rc2`, the default build (2383 jobs) and the named two-module build (2379 jobs) both exited 0. The default libraries now build their existing submodules rather than looking for absent root modules. All **21** new theorems (15 public, 6 private) have named `#print axioms` results containing only `propext`, `Classical.choice`, and `Quot.sound`. Neither target contains `sorry`, and the build output has no `sorryAx`. The frozen model and goals were unchanged. Lake emits a manifest warning, but the local Mathlib checkout and manifest both resolve to the configured commit `c58b47adb340faa641e363aef2a460dc534bf172`; no dependency update was required. The unified C1–C4 and C6 targets built. C5 was rejected at the attempted change of source bound from `−2` to `−3`; C6Negative was rejected at the attempted incompatible suffix equality, not at an import.

The three new test files passed **30/30**, both normally and with optimized Python (`-B -O`); the inherited Program B suite passed **8/8** normally. The Graveyard and T1–T7 replay matched across interpreter modes (calibration, not a proof). The grid test recomputes all 18 instances and compares the exact endpoints, dimensions and support counts against the CSV; deliberately it does not compare timings. The small scenario LP and single-entry knockout in the multi-site tests are numerical controls, whereas the scalar mask LP and chronological envelope LP use rational arithmetic. A separate P7 control shows that value exactness does not imply nested policy classes: interpolating the endpoint values of `|x|` on one simplex gives `1`, not `0`, at its center.

**Boundaries.** A shared prefix/future budget, coarse observation, nonconvex suffix controls, or a nonpolyhedral action set can invalidate the envelope argument or its finite representation. There is no universal speedup or claim about a generic multistage system. The scalar bounds count slopes in the raw basis, not arbitrary compressed features, and assume the stated cost, demand, and feasibility conventions. The scale experiment uses past signed revisions and perishable stock; it cannot settle the zero-floor durable-stock exact-support question. No Python implementation, complexity bound, inventory theorem, or benchmark is presented as Lean-verified. Independent offline candidate review and owner attestation are separate from these local checks.
