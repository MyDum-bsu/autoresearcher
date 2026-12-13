# Publication Roadmap and Open Problems

The central question is what can be transferred from optimal guaranteed control (OGU) to adaptive robust optimization (ARO) when decisions use the same observations at the same times. The four levels distinguish foundations, a bridge paper, two parallel research programs, and longer-horizon work. Paper numbers identify intended manuscripts, not accepted publications. The [Lean inventory](../verification/lean/AroProofs/Inventory.lean) records formal statements; the [atlas](../research/atlas/ATLAS.md) records dependencies and refutations.

## Level 0: Unified Mathematical Foundation

**Status: draft foundation fixed; human attestation pending.** [FOUNDATIONS.md](FOUNDATIONS.md) fixes the dynamics, uncertainty sets, observation history, policy class, objective direction and order of quantifiers, and contains 30 distinct resolved `lean:` tokens in its inventory map. The current [single-closure correspondence](../research/claims/bridge-transfer-v1/correspondence.md) gives the source and target models side by side. Each proposed result must declare which of the following questions it answers.

| Claim class | What must be established | What does not follow |
|---|---|---|
| `exact_reformulation` | At each objective level, translate feasible policies in both directions while preserving the observations available at each decision. | A finite LP reformulation does not imply that its solution is an affine policy. |
| `policy_class_exactness` | Under stated assumptions, restricting the policy class preserves the optimal value or the full epigraph. Specify which equality is proved. | Agreement on a sample or existence of a feasible affine policy does not prove optimality. |
| `ldr_sparsity` | Within the specified class of linear decision rules (LDR), an optimizer exists with a stated bound on the number of nonzero coefficients. | A sparse optimal LDR need not be optimal among all causal policies. |
| `feasibility_and_stability` | Establish causal feasibility and specify the perturbations, neighbourhood and margin over which it persists. | Local feasibility is neither global feasibility nor equality of optimal values. |

**Certificate requirement.** Every reported numerical optimal value must carry a two-sided `[L, U]` certificate for the same instance and information pattern. For minimization, justify $L$ by a valid relaxation, dual witness or adversarial bound, and $U$ by a feasible causal policy with verified worst-case cost. For reward maximization the policy supplies the lower bound. Record the instance, both witnesses, their checker and the residual $U-L$; only equality certifies the exact value. To certify a strict loss from restricting a minimization problem, the restricted lower bound must exceed the unrestricted upper bound. Overlapping intervals do not establish equality. The [A4 enclosures](../verification/oracles/wave4-a4-closures/outcome.md) illustrate the distinction.

## Level 1: Paper 1 - The OGU / Two-Stage ARO Bridge and Transfer Boundaries

**Status: unattested manuscript draft.** The Paper 1 location is [papers/tier1-ogu-aro-bridge/main.tex](../papers/tier1-ogu-aro-bridge/main.tex), with the existing [main.pdf](../papers/tier1-ogu-aro-bridge/main.pdf), [dossier inventory](../papers/dossiers/tier1-ogu-aro-bridge/theorem_inventory.json), and [offline referee report](../papers/dossiers/tier1-ogu-aro-bridge/referee_report.json). The manuscript prints 44 distinct inventoried declaration names; at the Paper 1 snapshot they resolved in an 86-entry inventory, while the current [Inventory.lean](../verification/lean/AroProofs/Inventory.lean) contains 94 names. For one state measurement and fixed recourse, F1/F2 preserve the observed deviation and translate policies; F3 eliminates future disturbances by support tightening; F4 gives an equivalent finite vertex LP. The remaining publication work is independent review, source comparison, and human attestation.

| Boundary evidence | Consequence for the paper |
|---|---|
| [D1](../research/counterexamples/D1-baseline/) and [D2](../research/counterexamples/D2-structured/) | Preserve observation fibres. A policy that distinguishes merged histories, or chooses different continuations for different pairs of histories, is not a policy on the original cell. |
| [E-rank1](../research/counterexamples/E-rank1/) and [A-S1](../research/counterexamples/astra-probe-AS1/) | Low rank alone does not ensure a feasible continuation. Contrast the singleton cell with no feasible action against the positive coordinate-separable subclass. |
| [Transfer controls](../research/claims/bridge-transfer-v1/methods-and-boundaries.md) | Separate the general epigraph theorem from the four certified A4 instances. Neither the theorem nor these instances guarantee optimality of an arbitrary affine restriction. |

## Level 2A: Paper 2 - Information Value, Closure Scheduling and Minimal Memory

**Status: scoped draft milestones complete; independent review and human attestation pending.** The paper links are [main.tex](../papers/tier2a-closure-scheduling/main.tex) and [main.pdf](../papers/tier2a-closure-scheduling/main.pdf). The dossier links are the [theorem inventory](../papers/dossiers/tier2a-closure-scheduling/theorem_inventory.json), [offline referee report](../papers/dossiers/tier2a-closure-scheduling/referee_report.json), frozen [phase data](../papers/dossiers/tier2a-closure-scheduling/phase_map.csv), frozen [memory data](../papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv), and [phase-diagram note](../papers/dossiers/tier2a-closure-scheduling/03_phase_diagram.md). The scoped Lean milestone is 29 declaration names in five modules: 7 in `BridgeO4ClosureValue`, 8 in `BridgeO4Scheduling`, 5 in `BridgeO4SubmodularSubclass`, 6 in `BridgeG1Multistage`, and 3 in `BridgeG1MarkovSufficiency`. Of these, 8 are new for the subclass and Markov-sufficiency modules and 21 were already present. These are Lean declarations only; the Python generators and checkers are deterministic evidence, not kernel-certified mathematics.

| Scoped milestone | Exact practical boundary |
|---|---|
| P1: matched memory alphabet | Applies to the persistent scalar parameter family with one informative initial reading, later zero readings/reset retention, terminal control, and bounded terminal disturbance. The exact law measures retained alphabet size in bits; it is not runtime complexity, not a general POMDP covering theorem, and not prior-free transfer. |
| P2: certified closure schedules | Applies to the rational impulse-register family with pre-reading decisions, exact current-slot closure, sufficient cancellation authority, rectangular paths, and nonnegative terminal absolute-row structure. Prefix/candidate counters are exact structural counts, not elapsed-time or asymptotic-complexity claims. Dense cross-slot recourse, noisy endogenous observations, continuous sampling times, and insufficient cancellation authority remain outside the certificate. |
| Source verification | Dmitruk (2025) is used only as bibliographic context until full-text verification is completed; no theorem-level overlap or priority conclusion is drawn from its abstract. |
| Review state | Offline mechanical consistency checks do not imply independent cross-family acceptance. Human attestation remains pending. |

## Level 2B: Paper 3 - Causal Affine Policies and Lifting

**Program B (`P4 + P5 + P6 + P7 + O8`): open.** A small policy representation, a feasible policy and an exact optimal policy answer different questions. P4 supplies the common certificate requirement. The [literature catalogue](../research/literature/catalog.json) binds the source results to physical pages and PDF digests; the proposed extensions are not results of those papers.

| Open target | What would resolve it |
|---|---|
| P5: Dai-Ho three-stage causal local affine feasibility | Extend the two-stage local feasibility question (`dh26`, physical pp. 1, 6) to a third decision stage. Neighbouring scenarios with the same observed prefix must admit the **same** affine action there. Produce compatible local rules under explicit assumptions or a pair of incompatible continuations. |
| P6: Lu-Sturt budget-coupled LDR sparsity | The box-uncertainty result (`ls22`, physical pp. 1, 8) concerns sparsity within LDR. Determine whether a bound on the support of an optimal LDR survives a shared uncertainty budget across dates; compare with the dense LDR optimum, not the unrestricted optimum. |
| P7: convergent causal lifting hierarchy | [Cycle 04](../verification/lean/AroProofs/BridgeO2LiftedADR.lean) proves two-dimensional diagonal-hinge exactness; [separable lifting](../research/counterexamples/O2-separable-lifting-gap/) can fail. Construct nested feature sets using only information available at each date. Prove convergence of certified upper and lower bounds to a common value under explicit regularity conditions; nesting alone gives no such guarantee. |
| O8: parametric quantifier gap (`H-O8-1`) | For the scalar integrator, [Run-02](../research/discovery/run02/manifest.json) tests the prefix-gap formula $\max(0,\rho-u_{1,\max})$. Prove or refute it across the parameter regime, then test when suffix control can offset the observed deviation in higher dimension. Keep the prefix gap distinct from the full-trajectory gap in [Cycle 01](../verification/lean/AroProofs/BridgeO8QuantifierGap.lean). |

The [observation and lifting paper](../papers/paper_s1_envelope_and_support/main.pdf) separates general theorems from the certified ring benchmark. Its formal index does not close the broader convergence and sparsity questions above. See the [operator runbook](AUTONOMOUS_DISCOVERY_RUNBOOK.md) for local replay and synchronization.

<!-- begin verified frontier -->
### Kernel-checked frontier statements

- `AroProofs.P5ZonotopeExactness.adr_additive_gap`
- `AroProofs.P5ZonotopeExactness.adr_exact_of_generator_alignment`
- `AroProofs.P5ZonotopeExactness.adr_relative_gap`
- `AroProofs.P5ZonotopeExactness.corner_defect_zero`
- `AroProofs.P5ZonotopeExactness.corner_markov_selection`
- `AroProofs.P5ZonotopeExactness.transport_level`
- `AroProofs.P6CoupledAdaptivityGap.adaptive_minimum`
- `AroProofs.P6CoupledAdaptivityGap.coupling_witness`
- `AroProofs.P6CoupledAdaptivityGap.load_reset`
- `AroProofs.P6CoupledAdaptivityGap.one_closure_is_static`
- `AroProofs.P6CoupledAdaptivityGap.one_closure_levels_eq`
- `AroProofs.P6CoupledAdaptivityGap.one_purchase_minimum`
- `AroProofs.P6CoupledAdaptivityGap.rollout_inputs_ok`
- `AroProofs.P6CoupledAdaptivityGap.static_minimum`
- `AroProofs.P6CoupledAdaptivityGap.strict_dimension_gap`
- `AroProofs.P6CoupledAdaptivityGap.window_head`
- `AroProofs.P7GeneratorHierarchy.feature_dimension_bound`
- `AroProofs.P7GeneratorHierarchy.lifted_policy_causal`
- `AroProofs.P7GeneratorHierarchy.policy_embedding`
- `AroProofs.P7GeneratorHierarchy.worst_case_monotone`

<!-- end verified frontier -->

## Level 3: Long-Horizon Frontier

| Track | Status and entry criterion |
|---|---|
| P3 | Open beyond the near-term programs. Fix a long-horizon instance family and specify which assumptions of the finite-horizon bridge remain uniform in $T$. |
| P8-P9 | Exploratory. Before promoting either direction, identify a mathematical claim class, a benchmark with known bounds, and a counterexample that would exclude the proposed extension. |
| P10-P11 | Exploratory. Distinguish a bound valid for every horizon from a finite run of the scheduler or lifting hierarchy; retain the dependence on horizon, memory and tolerance. |
| Paper 4: methodology | Planned. Document how falsification, two-sided certificates, proof checking and independent review interact. A replay must recover both a positive result and a rejected conjecture without treating the author's narrative as evidence. |

Update a row when its evidence changes: link a new exact witness, a checked declaration, or a counterexample with the failed assumption. Test proposed affine exactness conditions against the [T1-T7 battery](../verification/falsifiers/battery_t1_t7.py) before proof synthesis. Keep a refuted parent visible when narrowing its assumptions. A formal result is not automatically independently reviewed or human-attested.
