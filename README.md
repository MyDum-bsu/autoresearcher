# Autoresearcher: Optimal Guaranteed Control and Adaptive Robust Optimization

## 2-Minute Reading Map

| If you want to ... | Read ... |
|---|---|
| Reproduce the 55-target OPR-02 advisor demo | [Presentation (RU)](docs/ADVISOR_DEMO_RU.md) · [English source](docs/ADVISOR_DEMO_EN.md) · [`scripts/advisor_demo.sh`](scripts/advisor_demo.sh) |
| Run or resume a bounded local research card | [v4 engine and review handoff](docs/V4_ENGINE.md) |
| Identify the next paper and its open claims | [Publication roadmap](docs/ROADMAP.md) |
| Compare models, information patterns and notions of exactness | [Unified mathematical foundation](docs/FOUNDATIONS.md) (planned in AR3-05); the [bridge correspondence](research/claims/bridge-transfer-v1/correspondence.md) is available now |
| Inspect the statements checked by Lean | [Declaration inventory](verification/lean/AroProofs/Inventory.lean) |
| Trace the dependencies of a result | [Mathematical atlas](research/atlas/ATLAS.md) |
| Test a proposed condition for affine exactness | [T1-T7 falsification battery](verification/falsifiers/battery_t1_t7.py) |
| Replay a case in which an assumption fails | [Counterexamples and certificates](research/counterexamples/) |
| Identify a primary source by its file digest | [Corpus manifest](corpus/MANIFEST.md) |

## 86-Theorem Verified Results Table

This historical table covers **86 declarations in 13 imported modules, with 0 `sorry`**; its line ranges refer to the inventory at that milestone. The current inventory contains 154 `#print axioms` commands. The [advisor declaration map](docs/ADVISOR_DEMO_EN.md) explains why the 55-target demonstration is a different count. The axiom audit permits only `propext`, `Classical.choice` and `Quot.sound`.

| Track | Imported module | Declarations | What is proved |
|---|---|---:|---|
| F1/F2 | [BridgeF1F2](verification/lean/AroProofs/BridgeF1F2.lean) | [10](verification/lean/AroProofs/Inventory.lean#L16-L25) | Prefix and suffix dynamics, observation fibres, and translation of policies in both directions; the source and two-stage fixed-recourse problems have equal epigraph levels. |
| P1-P3 | [Aroform](verification/lean/AroProofs/Aroform.lean) | [5](verification/lean/AroProofs/Inventory.lean#L28-L32) | Information monotonicity, the sum-and-difference norm identity, scalar affine exactness and two path identities. |
| F3 | [BridgeF3Draft](verification/lean/AroProofs/BridgeF3Draft.lean) | [4](verification/lean/AroProofs/Inventory.lean#L35-L38) | An attained support bound eliminates future box disturbances from each robust row without relaxation. |
| F4: corners | [BridgeF4CornerLP](verification/lean/AroProofs/BridgeF4CornerLP.lean) | [4](verification/lean/AroProofs/Inventory.lean#L41-L44) | A Borel right inverse and a policy construction identify the finite corner linear program (LP) with the adaptive and source epigraphs. |
| F4: extreme points | [BridgeF4ExtremeLP](verification/lean/AroProofs/BridgeF4ExtremeLP.lean) | [5](verification/lean/AroProofs/Inventory.lean#L45-L49) | The zonotope has finitely many vertices; the extreme-vertex LP gives the same attainable levels as the corner LP. |
| G2 | [BridgeG2ConicSupport](verification/lean/AroProofs/BridgeG2ConicSupport.lean) | [7](verification/lean/AroProofs/Inventory.lean#L52-L58) | Compact-set support tightening, box and conic special cases, and the obstruction to a finite vertex representation of the Euclidean disk. |
| O4, part 1 | [BridgeO4ClosureValue](verification/lean/AroProofs/BridgeO4ClosureValue.lean) | [7](verification/lean/AroProofs/Inventory.lean#L61-L67) | A single observation cannot worsen optimal cost. A shared-corner LP characterizes strict gain; both zero-gain conditions and a strict witness are proved. |
| G1 | [BridgeG1Multistage](verification/lean/AroProofs/BridgeG1Multistage.lean) | [6](verification/lean/AroProofs/Inventory.lean#L70-L75) | The policy translation extends to observation histories. A two-closure witness separates history from current-state policies. |
| O1, part 1 | [BridgeO1ADRExactness](verification/lean/AroProofs/BridgeO1ADRExactness.lean) | [7](verification/lean/AroProofs/Inventory.lean#L78-L84) | Affine decision rules (ADR) are exact on a simplex. Affine dependence between vertices constrains recourse; scalar bridge exactness does not extend to every two-dimensional bridge. |
| O8, Cycle 01 | [BridgeO8QuantifierGap](verification/lean/AroProofs/BridgeO8QuantifierGap.lean) | [7](verification/lean/AroProofs/Inventory.lean#L87-L93) | Causal, prefix-maximin and full-maximin levels form a hierarchy. A prefix gap can vanish while a full-information gap persists. |
| O4/O7, Cycle 02 | [BridgeO4Scheduling](verification/lean/AroProofs/BridgeO4Scheduling.lean) | [8](verification/lean/AroProofs/Inventory.lean#L96-L103) | Inclusion orders the four two-date schedules, but neither singleton always dominates. Observations can be complements or substitutes. |
| O1/O2/O5, Cycle 03 | [BridgeO1FullRankRecourse](verification/lean/AroProofs/BridgeO1FullRankRecourse.lean) | [8](verification/lean/AroProofs/Inventory.lean#L106-L113) | Support inequalities, exactness for diagonal bridge data, a full-rank shear with a strict ADR gap, and a family with a linearly growing additive gap. |
| O2/O5 lifted ADR, Cycle 04 | [BridgeO2LiftedADR](verification/lean/AroProofs/BridgeO2LiftedADR.lean) | [8](verification/lean/AroProofs/Inventory.lean#L116-L123) | Lifted-rule inclusions and affine dependencies; a dimension-dependent cross-polytope gap; failure of separable rules on a square; exactness with one diagonal hinge on a two-dimensional box. |
| **Total** | **13 modules** | **86** | **F4 contributes nine targets across its two modules.** |

### Exact Oracles, Counterexamples and Falsifiers

These checks are distinct from the 86 declarations. A rational interval certifies its endpoints, not an exact optimum unless the endpoints coincide. A falsifier that passes on a finite family is not a proof on a larger class.

| Evidence | What the checker distinguishes |
|---|---|
| [M0](verification/oracles/m0/pilot/README.md) | Full policy enumeration versus an independent Bellman recursion on observation cells; exact primal and dual certificates for the open-loop A4 model. |
| [A4, closures `r=67` and `r=104`](verification/oracles/wave4-a4-closures/outcome.md) | Four two-sided rational enclosures: two closure dates for each of the printed and reconstructed coefficient sets. The [transfer checker](research/claims/bridge-transfer-v1/check.py) replays 32 positive and negative controls. |
| [D1](research/counterexamples/D1-baseline/) | Merging distinct disturbance prefixes at one observed state can destroy information needed for optimal continuation. |
| [D2](research/counterexamples/D2-structured/) | Pairwise compatible continuations need not have a common feasible action. |
| [E-rank1](research/counterexamples/E-rank1/) | Even when the residual constraint matrix has rank at most one, pairwise compatibility is vacuous in a singleton cell; its only prefix may have no feasible continuation. |
| [A-S1](research/counterexamples/astra-probe-AS1/) | A positive boundary case: with coordinate-separable rank-two residual rows, the checker tests when individually feasible, pairwise compatible prefixes admit a common action. |
| [O8-sion-gap](research/counterexamples/O8-sion-gap/) | A one-dimensional box instance separates causal cost (2) from maximin cost (0). |
| [O4-supermodular-synergy](research/counterexamples/O4-supermodular-synergy/) | Two observations together yield a gain of 1 although neither alone yields a gain. Diminishing returns therefore fail in general. |
| [O1-fullrank-shear-gap](research/counterexamples/O1-fullrank-shear-gap/) | An invertible recourse matrix does not ensure affine exactness: the adaptive cost is 5 and the best affine cost is 6. |
| [O2-separable-lifting-gap](research/counterexamples/O2-separable-lifting-gap/) | Separable features preserve the strict gaps on the shear and rank-one examples. One interaction feature closes both. |
| [T2-T5 counterexample family](verification/falsifiers/battery_t1_t7.py) | Four negative controls: a temporal network on a ball, a cross-polytope, a violated structural condition and a separating family. These cases are in the battery rather than a ninth counterexample directory. |
| [T1-T7 battery](verification/falsifiers/battery_t1_t7.py) | T1, T6 and T7 test positive bridge, box and simplex instances alongside the four negative controls. |
| [Run-02 falsifiers](research/discovery/run02/run02_falsify.py) | Five probes vary the schedule (O4), available memory (G1), uncertainty geometry (G2), recourse matrix (O1) and order of decisions (O8). The [manifest](research/discovery/run02/manifest.json) specifies the tested regimes. |

## Research Question and Architecture

When can an optimal guaranteed control (OGU) problem be written as adaptive robust optimization (ARO) **without changing what the controller observes**? With one measurement, the controller chooses an initial control block, observes the current state, then commits to a second block. The bridge preserves that information pattern; it does not grant access to the disturbance history. An exact reformulation need not admit an optimal affine policy. The [roadmap](docs/ROADMAP.md) uses this distinction to separate proved results from publication targets.

| Area | Role in v3 |
|---|---|
| `engine/` (planned) | Domain-independent execution of the research cycle. |
| `domains/ogu_aro/` (planned) | The OGU/ARO model, its assumptions and its domain-specific checks. |
| `papers/` (planned) | Manuscripts organized by publication level; the roadmap records their intended scope. |
| [verification/](verification/) | Exact oracles, falsifiers, deterministic gates, Lean sources and generated blueprint. |
| [corpus/](corpus/) | Primary literature with SHA-256 identities; the public mirror omits some third-party PDFs. |
| [research/](research/) | Claims, counterexamples, atlas, literature catalogue and Russian study guides. |
| [pipeline/](pipeline/) | Research stages and independent review protocol. |
| [learn/](learn/) | Study-pack preparation and LearnHarness integration. |

The pre-v3 archives remain available at Git tag `archive/v2-pre-v3-clean`. Archived evidence is historical; active claims must point to a current checker, a proof target or a physical page of a hash-identified source. Independent review and human attestation are separate from machine verification.

## Reproducing the Checks

Run from the repository root with Git, Make, Python 3.12, PyYAML, SymPy and pypdf. For the live atlas audit, use `elan` with the version in [lean-toolchain](verification/lean/lean-toolchain) and the dependencies in [lake-manifest.json](verification/lean/lake-manifest.json). On a fresh checkout, populate the Mathlib cache before running the offline gates:

```sh
(cd verification/lean && lake exe cache get && LEAN_NUM_THREADS=1 lake build AroProofs.Inventory BridgeFormalV2.Model BridgeFormalV2.Goals)
```

```sh
make verify-public-hygiene
make verify-corpus verify-m0 verify-transfer verify-counterexamples verify-falsifiers verify-lean verify-literature verify-discovery verify-remote verify-run02 verify-learn
python3 -B verification/gates/verify_guides.py --no-style
LEAN_NUM_THREADS=1 make verify-atlas
```

`verify-lean` checks sources and negative controls; it is not the live kernel audit. For the separate compiler and claim gates, run `LEAN_NUM_THREADS=1 make verify-lean-compile verify-claim`. The portable guide command checks structure and anchors without an external Russian style linter. With that linter configured, `make verify-guides` also checks style.

See [CITATION.cff](CITATION.cff) for citation metadata and [LICENSE](LICENSE) for the repository license. Third-party corpus materials retain their original licenses.
