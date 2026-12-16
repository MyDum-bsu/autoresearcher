# Autoresearcher: Optimal Guaranteed Control and Adaptive Robust Optimization

[![CI: Google Cloud Build](https://img.shields.io/badge/CI-Google_Cloud_Build-4285F4?logo=googlecloud&logoColor=white)](cloudbuild.yaml)

This repository studies when a guaranteed control problem can be reformulated as adaptive robust optimization without changing the controller’s information. It pairs **SymPy exact-grid falsification (T1–T7)**, **exact rational LP and Bellman oracles**, the offline **Autoresearcher v5** Go engine, and a **174-entry `#print axioms` Lean 4 inventory (22 imported proof modules, `0 sorry`)**, alongside the **OPR-14** two-stage selection development (`research/opr14/`) and the revised 81-page BSU master's thesis (`thesis/`).

## Novelty screening and proof archives

[Autoresearcher v6.1](docs/V61_ENGINE.md) checks candidate claims against exact record thresholds and the arXiv Atom feed before launching a proof search. The Go CLI also exports offline proof explorers and reports research costs from SQLite.

## Offline research engine

[Autoresearcher v5](docs/V5_ENGINE.md) freezes one problem, checks priority and attacks the claim before synthesis. The [worked examples](examples/v5/) cover two-stage selection, minimum overlap and Lean 4. The controller preserves refutations and binds independent review to the replayed evidence. A local run has no publication authority.

## v4 verification cycle

![Autoresearcher v4 — Falsify-First Research Loop with a Lean 4 Kernel Boundary](docs/architecture-sketchnote.png)

<details>
<summary>Text / Mermaid verification cycle diagram</summary>

```mermaid
flowchart LR
    subgraph ZoneA["Zone A: Empirical / Search (evidence, not proof)"]
        intake["1. intake (problem spec + full Git SHA)"]
        literature_pin["2. literature_pin (PDF page + SHA-256)"]
        graveyard["Graveyard Filter (entry: 14 witnesses, -B == -B -O)"]
        falsify_first["3. falsify_first (14 witnesses + T1-T7 SymPy grids)"]
        oracles["Exact Oracles (Fraction simplex in falsify_first; Finite Bellman M0 CI gate)"]
        conjecture_refine["4. conjecture_refine (lookup refuted prior; refine = new child node)"]
        intake -->|"advance"| literature_pin
        literature_pin -->|"advance"| graveyard
        graveyard -->|"into falsify"| falsify_first
        falsify_first -.-> oracles
        falsify_first -->|"controls OK"| conjecture_refine
    end

    subgraph ZoneB["Zone B: Formal Kernel (Lean 4)"]
        lean_proof["5. lean_proof (named theorem checks; CI G3 audits 174 Inventory entries, 0 sorry)"]
        frozen["Frozen core (AroCore + BridgeFormalV2 Model/Goals, pinned SHA-256)"]
        lean_proof --- frozen
    end

    subgraph ZoneC["Zone C: Review & Owner"]
        cross_family_audit["6. cross_family_audit (same SHA, distinct L1/L2 receipts, distinct author/reviewer families)"]
        study_guide["7. study_guide"]
        ready_for_attestation["8. ready_for_attestation"]
        attested["attested (owner only)"]
        cross_family_audit -->|"receipts OK"| study_guide
        study_guide -->|"advance"| ready_for_attestation
        ready_for_attestation -.->|"owner decision"| attested
    end

    refuted["refuted (terminal)"]

    conjecture_refine -->|"statement only, no oracle data"| lean_proof
    conjecture_refine -->|"refuted prior"| refuted
    lean_proof -->|"55/55 OPR-02 receipt"| cross_family_audit
```

</details>

## 2-Minute Reading Map

| If you want to ... | Read ... |
|---|---|
| Run the offline v5 research engine | [Autoresearcher v5 guide](docs/V5_ENGINE.md) · [Worked examples](examples/v5/) |
| Inspect OPR-14 two-stage selection bounds | [OPR-14 overview](research/opr14/README.md) · [Sharpness trials](research/opr14/SHARPNESS.md) |
| Review the revised 81-page BSU master's thesis | [Referee response and replay](thesis/REFEREE_RESPONSE_CHANGELOG.md) · [Thesis PDF](thesis/main.pdf) |
| Reproduce the 55-target OPR-02 advisor demo | [Presentation (RU)](docs/ADVISOR_DEMO_RU.md) · [English source](docs/ADVISOR_DEMO_EN.md) · [`scripts/advisor_demo.sh`](scripts/advisor_demo.sh) |
| Run or resume a bounded local research card | [v4 engine and review handoff](docs/V4_ENGINE.md) |
| Identify the next paper and its open claims | [Publication roadmap](docs/ROADMAP.md) |
| Compare models, information patterns and notions of exactness | [Unified mathematical foundation](docs/FOUNDATIONS.md) · [bridge correspondence](research/claims/bridge-transfer-v1/correspondence.md) |
| Inspect the statements checked by Lean | [Declaration inventory](verification/lean/AroProofs/Inventory.lean) |
| Trace the dependencies of a result | [Mathematical atlas](research/atlas/ATLAS.md) |
| Test a proposed condition for affine exactness | [T1-T7 falsification battery](verification/falsifiers/battery_t1_t7.py) |
| Replay a case in which an assumption fails | [Counterexamples and certificates](research/counterexamples/) |
| Identify a primary source by its file digest | [Corpus manifest](corpus/MANIFEST.md) |

## Lean 4 Declaration Inventory (174 entries, 0 sorry)

[`verification/lean/AroProofs/Inventory.lean`](verification/lean/AroProofs/Inventory.lean) directly imports **22 proof modules** and audits **174 unique Lean 4 declarations**, one per `#print axioms` command. There are **60 tracked `.lean` files** under `verification/lean/`, including controls and inventories but excluding Lake dependencies and build outputs. Separately, [`thesis/ThesisAudit.lean`](thesis/ThesisAudit.lean) adds **11** thesis-specific declarations (`185` total in the offline thesis kernel replay), and [`research/opr14/lean/Inventory.lean`](research/opr14/lean/Inventory.lean) covers **43** OPR-14 modules (**304** named theorems). All sources contain **0 `sorry`**, **0 `admit`**, and **0 custom axioms**; audited declarations depend only on `{propext, Classical.choice, Quot.sound}`.

[Gate G3](verification/gates/verify_claim.py) checks every printed dependency and requires 55 declarations by name. The [advisor checker](scripts/verify_lean_axioms.sh) separately checks the 55-name OPR-02 bundle (including six private envelope helpers), six P5 zonotope results, ten P6 timing results and four P7 generator results.

| Track | Imported module | Declarations | What is proved |
|---|---|---:|---|
| P6 (scalar durable stock) | [P6SupportFrontier](verification/lean/AroProofs/P6SupportFrontier.lean) | [34](verification/lean/AroProofs/Inventory.lean#L25-L58) | Blind lower bounds, static and adaptive values, sparse-support brackets, terminal-buffer exactness, and formal refutation of parent conjecture `c83f2a6`. |
| F1/F2 | [BridgeF1F2](verification/lean/AroProofs/BridgeF1F2.lean) | [10](verification/lean/AroProofs/Inventory.lean#L73-L82) | Prefix and suffix dynamics, observation fibres, and translation of policies in both directions; the source and two-stage fixed-recourse problems have equal epigraph levels. |
| P1-P3 | [Aroform](verification/lean/AroProofs/Aroform.lean) | [5](verification/lean/AroProofs/Inventory.lean#L85-L89) | Information monotonicity, the sum-and-difference norm identity, scalar affine exactness and two path identities. |
| F3 | [BridgeF3Draft](verification/lean/AroProofs/BridgeF3Draft.lean) | [4](verification/lean/AroProofs/Inventory.lean#L92-L95) | An attained support bound eliminates future box disturbances from each robust row without relaxation. |
| F4: corners | [BridgeF4CornerLP](verification/lean/AroProofs/BridgeF4CornerLP.lean) | [4](verification/lean/AroProofs/Inventory.lean#L98-L101) | A Borel right inverse and a policy construction identify the finite corner linear program (LP) with the adaptive and source epigraphs. |
| F4: extreme points | [BridgeF4ExtremeLP](verification/lean/AroProofs/BridgeF4ExtremeLP.lean) | [5](verification/lean/AroProofs/Inventory.lean#L102-L106) | The zonotope has finitely many vertices; the extreme-vertex LP gives the same attainable levels as the corner LP. |
| F4: one-closure envelope | [BridgeZonotopeEnvelope](verification/lean/AroProofs/BridgeZonotopeEnvelope.lean) | [15](verification/lean/AroProofs/Inventory.lean#L110-L124) | Exact suffix coordinate projection, prefix zonotope support attainment, equivalence to vertex/ARO/source epigraphs, nominal floor, and two-sided certificates. |
| G2 | [BridgeG2ConicSupport](verification/lean/AroProofs/BridgeG2ConicSupport.lean) | [7](verification/lean/AroProofs/Inventory.lean#L127-L133) | Compact-set support tightening, box and conic special cases, and the obstruction to a finite vertex representation of the Euclidean disk. |
| O4, part 1 | [BridgeO4ClosureValue](verification/lean/AroProofs/BridgeO4ClosureValue.lean) | [7](verification/lean/AroProofs/Inventory.lean#L136-L142) | A single observation cannot worsen optimal cost. A shared-corner LP characterizes strict gain; both zero-gain conditions and a strict witness are proved. |
| G1 | [BridgeG1Multistage](verification/lean/AroProofs/BridgeG1Multistage.lean) | [6](verification/lean/AroProofs/Inventory.lean#L145-L150) | The policy translation extends to observation histories. A two-closure witness separates history from current-state policies. |
| O1, part 1 | [BridgeO1ADRExactness](verification/lean/AroProofs/BridgeO1ADRExactness.lean) | [7](verification/lean/AroProofs/Inventory.lean#L153-L159) | Affine decision rules (ADR) are exact on a simplex. Affine dependence between vertices constrains recourse; scalar bridge exactness does not extend to every two-dimensional bridge. |
| O8, Cycle 01 | [BridgeO8QuantifierGap](verification/lean/AroProofs/BridgeO8QuantifierGap.lean) | [7](verification/lean/AroProofs/Inventory.lean#L162-L168) | Causal, prefix-maximin and full-maximin levels form a hierarchy. A prefix gap can vanish while a full-information gap persists. |
| O4/O7, Cycle 02 | [BridgeO4Scheduling](verification/lean/AroProofs/BridgeO4Scheduling.lean) | [8](verification/lean/AroProofs/Inventory.lean#L171-L178) | Inclusion orders the four two-date schedules, but neither singleton always dominates. Observations can be complements or substitutes. |
| O1/O2/O5, Cycle 03 | [BridgeO1FullRankRecourse](verification/lean/AroProofs/BridgeO1FullRankRecourse.lean) | [8](verification/lean/AroProofs/Inventory.lean#L181-L188) | Support inequalities, exactness for diagonal bridge data, a full-rank shear with a strict ADR gap, and a family with a linearly growing additive gap. |
| O2/O5 lifted ADR, Cycle 04 | [BridgeO2LiftedADR](verification/lean/AroProofs/BridgeO2LiftedADR.lean) | [8](verification/lean/AroProofs/Inventory.lean#L191-L198) | Lifted-rule inclusions and affine dependencies; a dimension-dependent cross-polytope gap; failure of separable rules on a square; exactness with one diagonal hinge on a two-dimensional box. |
| Program A: G1 | [BridgeG1MarkovSufficiency](verification/lean/AroProofs/BridgeG1MarkovSufficiency.lean) | [3](verification/lean/AroProofs/Inventory.lean#L201-L203) | Markov = history sufficiency via measurable reconstruction and information-state compression, plus positive loss when distinct targets merge. |
| Program A: O4 | [BridgeO4SubmodularSubclass](verification/lean/AroProofs/BridgeO4SubmodularSubclass.lean) | [5](verification/lean/AroProofs/Inventory.lean#L206-L210) | Disjoint-support modularity, concave weighted-radius diminishing returns (submodular gain), and single-closure quasiconvexity. |
| Program B: O1 (P5) | [BridgeP5CausalLocalAffine](verification/lean/AroProofs/BridgeP5CausalLocalAffine.lean) | [4](verification/lean/AroProofs/Inventory.lean#L213-L216) | Three-stage causal local affine feasibility vs. non-anticipativity: simplex-product and fiber-retraction sufficiency, plus a 2D `ℓ₁`-diamond refutation witness. |
| Program B: O8 & O2/O5 (P7) | [BridgeP7CausalLiftingO8](verification/lean/AroProofs/BridgeP7CausalLiftingO8.lean) | [7](verification/lean/AroProofs/Inventory.lean#L227-L235) | Parametric 1D quantifier-gap identity and `n`-D suffix coverage (`H-O8-1`, 3 targets), plus nested causal lifting hierarchy, `O(1/m)` breakpoint convergence, and `d`-D Kuhn PWA exactness (`P7`, 4 targets). |
| P5: prefix zonotopes | [P5ZonotopeExactness](verification/lean/AroProofs/P5ZonotopeExactness.lean) | [6](verification/lean/AroProofs/Inventory.lean#L219-L224) | If one corner maximizes all residual rows and the transported cost, affine recourse attains every adaptive level. Feasible corner tables and a measurable decoder give a Borel Markov rule when observations and transitions are action-independent. |
| P6: coupled timing | [P6CoupledAdaptivityGap](verification/lean/AroProofs/P6CoupledAdaptivityGap.lean) | [10](verification/lean/AroProofs/Inventory.lean#L61-L70) | On the beacon/pulse family, static cost is `d` and adaptive cost is `1` for dimension `d ≥ 2` and purchase budget `r ≥ 2`: the additive gap is `d − 1`. For `r = 1`, the purchase date is fixed before any observation; both costs are `d`. |
| P7: generator hierarchy | [P7GeneratorHierarchy](verification/lean/AroProofs/P7GeneratorHierarchy.lean) | [4](verification/lean/AroProofs/Inventory.lean#L238-L241) | At prefix length `j`, the lifted policy uses `j + r·k` features and is causal. Embedding a policy at a higher level cannot increase the optimal worst-case cost when the level sets are nonempty and bounded below. |
| **Total** | **22 modules** | **174** | **0 `sorry`, 0 custom axioms (`propext`, `Classical.choice`, `Quot.sound` only).** |

### Exact Oracles, Counterexamples and Falsifiers

These are executable checks on specified instances, not additional Lean declarations. A rational interval certifies its endpoints, not an exact optimum unless the endpoints coincide. A falsifier that passes on a finite family is not a proof on a larger class.

| Evidence | What the checker distinguishes |
|---|---|
| [P6 coupled scheduling solver](domains/ogu_aro/program_b/coupled_adaptivity_solver.py) | Deterministic primal-dual column-and-constraint generation (C&CG) for the beacon/pulse family. At `d ∈ {20, 50, 100, 200}`, the checker replays a feasible policy and a lower-bound certificate: the adaptive interval `[L, U]` is `[1, 1]` for `r ≥ 2` and `[d, d]` for `r = 1`. |
| [P7 ring frontier benchmark](domains/ogu_aro/program_b/frontier_benchmark_d200.py) | Compares open-loop (M0), affine and lifted policies on coupled integrator rings at the same four dimensions. At horizon 8 and budgets 1–3 it checks matching rational bounds for each class on optimal-for-P7, uniform and greedy schedules. |
| [OPR-14 certificate & sharpness replay](research/opr14/README.md) | Independent exact-rational checker across 613 instances and 32,743 early sets for continuous two-stage selection, plus 244 sharpness trials and tie-policy bounds. |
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

| Area | Role in v3/v4/v5 |
|---|---|
| [cmd/ar-v5/](cmd/ar-v5/) and [internal/v5/](internal/v5/) | Offline Go v5 research engine: frozen specifications, deterministic search/Lean adapters, content-addressed journal, and Ed25519 review gates. |
| [engine/](engine/) | Domain-independent execution of the bounded resumable research cycle, graveyard memory, hypothesis tree, and referee panel. |
| [domains/ogu_aro/](domains/ogu_aro/) | The OGU/ARO model, Program A/B checks, graveyard witnesses, and domain-specific sweeps. |
| [papers/](papers/) and [thesis/](thesis/) | Manuscript drafts, dossiers, and the revised 81-page BSU master's thesis with offline Lean replay. The roadmap lists publication targets, not publications. |
| [verification/](verification/) | Exact oracles, falsifiers, deterministic gates, Lean sources and generated blueprint. |
| [corpus/](corpus/) | Primary literature with SHA-256 identities; the public mirror omits some third-party PDFs. |
| [research/](research/) | Claims, counterexamples, atlas, literature catalogue and Russian study guides. |
| [pipeline/](pipeline/) | Research stages and independent review protocol. |
| [learn/](learn/) | Study-pack preparation and LearnHarness integration. |

The pre-v3 archives remain available at Git tag `archive/v2-pre-v3-clean`. Archived evidence is historical; active claims must point to a current checker, a proof target or a physical page of a hash-identified source. Independent review and human attestation are separate from machine verification.

## Reproducing the Checks

Run from the repository root with Git, Make, Python 3.12, PyYAML, SymPy, pypdf, pytest, NumPy and SciPy. For the live atlas audit and Lean-backed engine tests, use `elan` with the version in [lean-toolchain](verification/lean/lean-toolchain) and the dependencies in [lake-manifest.json](verification/lean/lake-manifest.json). On a fresh checkout, populate the Mathlib cache before running the offline gates:

```sh
(cd verification/lean && lake exe cache get && LEAN_NUM_THREADS=1 lake build AroProofs.Inventory BridgeFormalV2.Model BridgeFormalV2.Goals)
```

```sh
make verify-public-hygiene
make verify-corpus verify-m0 verify-transfer verify-counterexamples verify-falsifiers verify-lean verify-literature verify-discovery verify-remote verify-run02 verify-learn verify-engine
python3 -B verification/gates/verify_guides.py --no-style
LEAN_NUM_THREADS=1 make verify-atlas
```

`verify-lean` checks sources and negative controls (`BridgeFormalV2` only, 10 targets); it is not the live kernel audit. In Google Cloud Build CI ([`cloudbuild.yaml`](cloudbuild.yaml); setup runbook in [`docs/CLOUD_BUILD_CI.md`](docs/CLOUD_BUILD_CI.md)):

- **`python-verify`** (`python:3.12-slim-bookworm`, installing `pyyaml`, `sympy`, `pypdf`, `pytest`, `numpy`, `scipy`) runs `make verify-public-hygiene` (`-B` and `-B -O`), read-only `git archive` `verify-m0` and `verify-counterexamples`, `make verify-corpus verify-transfer verify-falsifiers verify-lean verify-literature verify-discovery verify-remote verify-run02 verify-learn`, `verify_guides.py --no-style` (and `--self-test`, `-B` and `-B -O`), plus the pure-Python `pytest` suite across `engine` and `domains` (`-B` and `-B -O`).
- **`lean-verify`** (`python:3.12-slim-bookworm` + `elan` pinned to `verification/lean/lean-toolchain`) hydrates the Mathlib cache (`lake exe cache get || true`), builds `AroProofs.Inventory`, `BridgeFormalV2.Model`, and `BridgeFormalV2.Goals` with `LEAN_NUM_THREADS=1`, then runs `LEAN_NUM_THREADS=1 make verify-lean verify-lean-compile verify-atlas verify-claim` plus the Lean-backed `test_ogu_live_controls_and_lean_receipt` (`scripts/verify_lean_axioms.sh` 55/55 OPR-02 check) under `-B` and `-B -O`.
- **`scripts/verify_lean_axioms.sh`** is also the standalone local OPR-02 advisor demo and the v4 engine's `lean_proof` stage gate.

The portable guide command checks structure and anchors without an external Russian style linter. With that linter configured, `make verify-guides` also checks style.

See [CITATION.cff](CITATION.cff) for citation metadata and [LICENSE](LICENSE) for the repository license. Third-party corpus materials retain their original licenses.
