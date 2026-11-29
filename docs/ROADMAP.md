# Publication Roadmap and Open Problems

The central question is what can be transferred from optimal guaranteed control (OGU) to adaptive robust optimization (ARO) when decisions use the same observations at the same times. The four levels distinguish foundations, a bridge paper, two parallel research programs, and longer-horizon work. Paper numbers identify intended manuscripts, not accepted publications. The [Lean inventory](../verification/lean/AroProofs/Inventory.lean) records formal statements; the [atlas](../research/atlas/ATLAS.md) records dependencies and refutations.

## Level 0: Unified Mathematical Foundation

**Status: planned in AR3-05.** [FOUNDATIONS.md](FOUNDATIONS.md) will fix the dynamics, uncertainty sets, observation history, policy class, objective direction and order of quantifiers. The current [single-closure correspondence](../research/claims/bridge-transfer-v1/correspondence.md) gives the source and target models side by side. Each proposed result must declare which of the following questions it answers.

| Claim class | What must be established | What does not follow |
|---|---|---|
| `exact_reformulation` | At each objective level, translate feasible policies in both directions while preserving the observations available at each decision. | A finite LP reformulation does not imply that its solution is an affine policy. |
| `policy_class_exactness` | Under stated assumptions, restricting the policy class preserves the optimal value or the full epigraph. Specify which equality is proved. | Agreement on a sample or existence of a feasible affine policy does not prove optimality. |
| `ldr_sparsity` | Within the specified class of linear decision rules (LDR), an optimizer exists with a stated bound on the number of nonzero coefficients. | A sparse optimal LDR need not be optimal among all causal policies. |
| `feasibility_and_stability` | Establish causal feasibility and specify the perturbations, neighbourhood and margin over which it persists. | Local feasibility is neither global feasibility nor equality of optimal values. |

**Certificate requirement.** Every reported numerical optimal value must carry a two-sided `[L, U]` certificate for the same instance and information pattern. For minimization, justify $L$ by a valid relaxation, dual witness or adversarial bound, and $U$ by a feasible causal policy with verified worst-case cost. For reward maximization the policy supplies the lower bound. Record the instance, both witnesses, their checker and the residual $U-L$; only equality certifies the exact value. To certify a strict loss from restricting a minimization problem, the restricted lower bound must exceed the unrestricted upper bound. Overlapping intervals do not establish equality. The [A4 enclosures](../verification/oracles/wave4-a4-closures/outcome.md) illustrate the distinction.

## Level 1: Paper 1 - The OGU / Two-Stage ARO Bridge and Transfer Boundaries

**Status: approximately 90% proved** as a planning estimate for the mathematical core, not a measured completion rate for the manuscript. The intended location is `papers/tier1-ogu-aro-bridge/`. For one state measurement and fixed recourse, F1/F2 preserve the observed deviation and translate policies; F3 eliminates future disturbances by support tightening; F4 gives an equivalent finite vertex LP. The remaining publication work is to match each theorem's assumptions to the source model and state where transfer stops.

| Boundary evidence | Consequence for the paper |
|---|---|
| [D1](../research/counterexamples/D1-baseline/) and [D2](../research/counterexamples/D2-structured/) | Preserve observation fibres. A policy that distinguishes merged histories, or chooses different continuations for different pairs of histories, is not a policy on the original cell. |
| [E-rank1](../research/counterexamples/E-rank1/) and [A-S1](../research/counterexamples/astra-probe-AS1/) | Low rank alone does not ensure a feasible continuation. Contrast the singleton cell with no feasible action against the positive coordinate-separable subclass. |
| [Transfer controls](../research/claims/bridge-transfer-v1/methods-and-boundaries.md) | Separate the general epigraph theorem from the four certified A4 instances. Neither the theorem nor these instances guarantee optimality of an arbitrary affine restriction. |

## Level 2A: Paper 2 - Information Value, Closure Scheduling and Minimal Memory

**Program A (`P2 + P1 + P4`): open.** Let $V(R)$ be the minimum worst-case cost with observations at dates $R$, and let $G(R)=V(\varnothing)-V(R)$. Adding an observation cannot hurt if the controller can ignore it. This does not tell us which date to choose, or whether two individually worthless observations are valuable together.

| Open target | Evidence and next decisive test |
|---|---|
| Closure scheduling (`H-O4-2`) | [Cycle 02](../research/counterexamples/O4-supermodular-synergy/) rules out universal diminishing returns. Identify a structural subclass in which $G$ is submodular or the single-date cost is quasiconvex. Test the condition against both signs of the scheduling defect before attempting a proof. |
| Minimal memory (`H-G1-1`) | The [G1 proof](../verification/lean/AroProofs/BridgeG1Multistage.lean) separates current state from history, and [Run-02](../research/discovery/run02/manifest.json) contrasts injective and merged observations. Establish when the observed state determines the relevant history at every closure. For a fixed model and observation class, bound $b^\star(\varepsilon,T)$, the least memory in bits needed to stay within $\varepsilon$ of the full-history value at horizon $T$. |
| Certified `[L, U]` scheduler | For a fixed admissible family of schedules, exhibit a schedule and a causal policy for $U$; bound the optimum **over all admissible schedules** from below by $L$. Report the residual, not just the value of the best schedule visited. A claimed $\varepsilon$-optimal schedule requires $U-L\leq\varepsilon$. |

## Level 2B: Paper 3 - Causal Affine Policies and Lifting

**Program B (`P4 + P5 + P6 + P7 + O8`): open.** A small policy representation, a feasible policy and an exact optimal policy answer different questions. P4 supplies the common certificate requirement. The [literature catalogue](../research/literature/catalog.json) binds the source results to physical pages and PDF digests; the proposed extensions are not results of those papers.

| Open target | What would resolve it |
|---|---|
| P5: Dai-Ho three-stage causal local affine feasibility | Extend the two-stage local feasibility question (`dh26`, physical pp. 1, 6) to a third decision stage. Neighbouring scenarios with the same observed prefix must admit the **same** affine action there. Produce compatible local rules under explicit assumptions or a pair of incompatible continuations. |
| P6: Lu-Sturt budget-coupled LDR sparsity | The box-uncertainty result (`ls22`, physical pp. 1, 8) concerns sparsity within LDR. Determine whether a bound on the support of an optimal LDR survives a shared uncertainty budget across dates; compare with the dense LDR optimum, not the unrestricted optimum. |
| P7: convergent causal lifting hierarchy | [Cycle 04](../verification/lean/AroProofs/BridgeO2LiftedADR.lean) proves two-dimensional diagonal-hinge exactness; [separable lifting](../research/counterexamples/O2-separable-lifting-gap/) can fail. Construct nested feature sets using only information available at each date. Prove convergence of certified upper and lower bounds to a common value under explicit regularity conditions; nesting alone gives no such guarantee. |
| O8: parametric quantifier gap (`H-O8-1`) | For the scalar integrator, [Run-02](../research/discovery/run02/manifest.json) tests the prefix-gap formula $\max(0,\rho-u_{1,\max})$. Prove or refute it across the parameter regime, then test when suffix control can offset the observed deviation in higher dimension. Keep the prefix gap distinct from the full-trajectory gap in [Cycle 01](../verification/lean/AroProofs/BridgeO8QuantifierGap.lean). |

## Level 3: Long-Horizon Frontier

| Track | Status and entry criterion |
|---|---|
| P3 | Open beyond the near-term programs. Fix a long-horizon instance family and specify which assumptions of the finite-horizon bridge remain uniform in $T$. |
| P8-P9 | Exploratory. Before promoting either direction, identify a mathematical claim class, a benchmark with known bounds, and a counterexample that would exclude the proposed extension. |
| P10-P11 | Exploratory. Distinguish a bound valid for every horizon from a finite run of the scheduler or lifting hierarchy; retain the dependence on horizon, memory and tolerance. |
| Paper 4: methodology | Planned. Document how falsification, two-sided certificates, proof checking and independent review interact. A replay must recover both a positive result and a rejected conjecture without treating the author's narrative as evidence. |

Update a row when its evidence changes: link a new exact witness, a checked declaration, or a counterexample with the failed assumption. Test proposed affine exactness conditions against the [T1-T7 battery](../verification/falsifiers/battery_t1_t7.py) before proof synthesis. Keep a refuted parent visible when narrowing its assumptions. A formal result is not automatically independently reviewed or human-attested.
