# Buying a reading and keeping its information

**Status: unattested_draft (human attestation pending).** A closure is an opportunity to measure and then correct a control block. Its date, its reading, and the memory carried forward from it are three different objects. The [parent specification](domains/ogu_aro/problem_specs/tier2a_closure_scheduling.yaml) asks when either the schedule or the memory can be optimized without access to unrevealed data.

```
past readings and actions -> buy or skip -> new reading only if bought
       ^                                      |
       |                                      v
  next decision <- retained symbol <- causal action / memory update
```

## Information value

For minimization, a schedule has one feasible cost level for each bound a single causal policy can guarantee on every admissible disturbance path. Extra readings can be ignored. Consequently the levels expand as the schedule grows, although the gain `G(R) = V(empty) - V(R)` need not have diminishing returns. Use gain differences only when the values are finite.

**O4, one closure.** A constant suffix embeds open loop in state and deviation feedback. In the frozen model the gain vanishes with no hard terminal rows and a signed linear cost, or when all propagated prefix deviations lie in the kernels of the terminal constraint and cost rows. At a specified level, the decisive test is feasibility with adjustable corner controls versus infeasibility with a shared suffix. The strict scalar witness admits level 2 with a read; all open-loop levels are at least 4. These are statements about levels, not an assumption of value attainment.

**O4, two possible dates.** The four inclusions form a diamond: empty to either singleton to their union. For both scalar controls the preferred singleton is strictly better than the other, but the preference reverses between the two plants. In the four-state shift the value sequence in that order is `(1,1,1,0)`. A first reading cancels only the first impulse: a second unobserved impulse can still set the maximum. Cancelling both gains one. The gain defect is **+1**. The [four-schedule checker](research/counterexamples/O4-supermodular-synergy/checks/check_o4_synergy.py) combines exact corner relaxations with continuous-box policies.

**H-O4-2.** In a product of independent action sets with additive payoff, sum the local lower bounds and concatenate local minimizers. Attainment identifies the *closed epigraph*; counting read/skip terms gives the modular identity. A different sufficient condition is a representation by a concave response to a sum of nonnegative weights. A common increment then buys less at a larger base; the gain is submodular. A single-peaked weight profile composed with a nondecreasing response gives interval sublevels for singleton *cost*. These are distinct arguments: the last needs no concavity, and concavity without a radius representation is not a scheduling test.

## History, a last state, or a statistic?

**G1.** Subtract the known within-block nominal trajectory from the next measured state to obtain its stage deviation. Recursively add it back to recover state history from deviation history under the translated policy. The two feasible-level sets agree on the *same joint trajectory set*, even when it is correlated. This is not permission to reveal raw individual disturbances at the controller.

**H-G1-1.** For arbitrary closure count, for each history policy and each closure, a measurable left inverse on that policy's reachable histories suffices. Compose the history rule with the decoder; induction preserves every realized trajectory. The reverse translation simply ignores older states. For a recursive information game one can dispense with recovering the entire history: if action sets, next-reading sets, update and terminal rows depend only on the statistic, choose one action per viable time/statistic pair backwards from the terminal level. This deterministic selection is not a general measurable selection result. Without a sufficient last state, the correlated two-closure witness attains level 0 with history while every memoryless level is at least 2.

## Two constructive algorithms

**P2: schedule plus policy.** Work in an impulse register with cancellable reads, immutable previous residual slots, independent box impulses and nonnegative weights on terminal magnitudes. Project the propagated radius of slot `i` onto each row `j` to obtain `M[j,i]`. Cancel when read and use zero otherwise. Conversely, on each skipped date an endpoint can reinforce the already chosen control. One path attains all the required skipped magnitudes. Hence `v(R) = max_j sum_{i outside R} M[j,i]`; even if the decision to read uses past readings, the adversarial path has a realized feasible set of dates and costs at least the best fixed value.

At each binary prefix mix the rows with simplex multipliers. From the mixed cost with no more purchases subtract the largest remaining budget-many mixed weights: this bounds **every** completion from below. Use the resulting completion as a candidate, but compute its **unmixed** maximum for the upper bound. Branch or prune against the incumbent. The saved prefix cover supplies global `L` and the schedule/causal policy supplies `U`. [Search and cover replay](domains/ogu_aro/program_a/certified_scheduler.py) do not rely on a heuristic schedule as a lower witness. Bellman optimization with an independently traversed upper policy checks adaptive scheduling on the same family; it is not an equivalence theorem for general decision-dependent information.

**P1: retention.** The only informative reading is initially `theta` in `[-a,a]`; a hidden integrator accumulates `T theta`. With clock but no free writable state, retain the index of one of `2^b` equal intervals. Output `T` times its midpoint: worst target error `Ta/2^b`. Conversely `2^b+1` equally spaced parameters force a collision; half their minimum target separation is the same lower bound for any encoding. Independent terminal noise of radius `d` adds exactly `d` to both witnesses. Thus the least bit count is the smallest nonnegative `b` with `2^b epsilon >= Ta`. Handle a zero radius by zero bits, and zero tolerance on a nondegenerate interval by the absence of any finite solution. [Packing points and causal controller](domains/ogu_aro/program_a/memory_tradeoff.py) use exact rationals, including threshold inversion.

For a worked example, at `T=10, a=1, d=1/5`, retaining eight bits gives total cost `153/640`, versus `1/5` for full history. Retaining seven misses the specified excess tolerance `1/20`. The [measured table](papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv) gives both bounds and the adjacent smaller alphabet, not only the smallest successful controller.

## Source scope

The [A4 extraction ledger](research/claims/bridge-transfer-v1/sources.json) identifies physical pp. 2-6 of the original 2022 article (SHA-256 `4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420`); its chronology is a source assumption. The [catalogue](research/literature/catalog.json) identifies \cite{a2-dmitruk18,a4-dmitruk22,dvm24}. Section VI on physical p. 12 of arXiv:2301.05089v2, SHA-256 `1d3c1d3d4e0e0ba07ba138f3e9e53015b1fd9ec7da08d2f5d9c8f0faccd49842`, asks for the tractability versus approximation-quality trade-off. Our answer measures retained alphabet size for the persistent-parameter family; it is not a general solution to that question. Journal and preprint pagination differ.

The [nine bibliographic records](papers/tier2a-closure-scheduling/references.bib) pin publication identities by DOI. In particular the 2023 Dmitruk record is the single-author volume 224 article; the 2026 Vayanos issue follows online publication in 2025. Full-text verification of Dmitruk (2025) beyond its bibliographic abstract remains open. No novelty or theorem comparison is inferred from its title, or from the related DDID, selection and sensor-scheduling records.

## Formal inventory (and what is not formalized)

The entries below are the five modules in the [frozen declaration inventory](verification/lean/AroProofs/Inventory.lean). Within each module the names refer to the precise statements above, not to the Python implementations. P1 and P2 additionally require the analytic arguments in the manuscript and exact certificate replay.

[BridgeO4ClosureValue](verification/lean/AroProofs/BridgeO4ClosureValue.lean):

- `lean:AroProofs.BridgeO4ClosureValue.openLoop_subset_aro`
- `lean:AroProofs.BridgeO4ClosureValue.openLoop_subset_source`
- `lean:AroProofs.BridgeO4ClosureValue.zero_gain_of_unconstrained_terminal`
- `lean:AroProofs.BridgeO4ClosureValue.zero_gain_of_prefix_in_terminal_kernel`
- `lean:AroProofs.BridgeO4ClosureValue.openLoop_eq_shared_corner_lp`
- `lean:AroProofs.BridgeO4ClosureValue.strict_gain_iff_corner_separation`
- `lean:AroProofs.BridgeO4ClosureValue.exists_strict_value_of_measurement_gap`

[BridgeO4Scheduling](verification/lean/AroProofs/BridgeO4Scheduling.lean):

- `lean:AroProofs.BridgeO4Scheduling.schedEmpty_subset_schedR1`
- `lean:AroProofs.BridgeO4Scheduling.schedEmpty_subset_schedR2`
- `lean:AroProofs.BridgeO4Scheduling.schedR1_subset_schedR12`
- `lean:AroProofs.BridgeO4Scheduling.schedR2_subset_schedR12`
- `lean:AroProofs.BridgeO4Scheduling.sched_collapse_of_unconstrained_terminal`
- `lean:AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy`
- `lean:AroProofs.BridgeO4Scheduling.exists_strict_submodular_and_early_dominance`
- `lean:AroProofs.BridgeO4Scheduling.exists_strict_late_dominance`

[BridgeO4SubmodularSubclass](verification/lean/AroProofs/BridgeO4SubmodularSubclass.lean):

- `lean:AroProofs.BridgeO4SubmodularSubclass.separable_epigraph`
- `lean:AroProofs.BridgeO4SubmodularSubclass.separable_gain_modular`
- `lean:AroProofs.BridgeO4SubmodularSubclass.diminishing_returns_of_nested_revelation`
- `lean:AroProofs.BridgeO4SubmodularSubclass.nested_gain_submodular`
- `lean:AroProofs.BridgeO4SubmodularSubclass.single_closure_quasiconvex`

[BridgeG1Multistage](verification/lean/AroProofs/BridgeG1Multistage.lean):

- `lean:AroProofs.BridgeG1Multistage.multistage_stage_split`
- `lean:AroProofs.BridgeG1Multistage.multistage_forward_policy`
- `lean:AroProofs.BridgeG1Multistage.multistage_reverse_policy`
- `lean:AroProofs.BridgeG1Multistage.multistage_history_epigraph_eq_aro`
- `lean:AroProofs.BridgeG1Multistage.multistage_markov_subset_history`
- `lean:AroProofs.BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2`

[BridgeG1MarkovSufficiency](verification/lean/AroProofs/BridgeG1MarkovSufficiency.lean):

- `lean:AroProofs.BridgeG1MarkovSufficiency.multistage_markov_eq_history_of_injective`
- `lean:AroProofs.BridgeG1MarkovSufficiency.info_state_sufficiency_eq_history`
- `lean:AroProofs.BridgeG1MarkovSufficiency.merged_targets_force_loss`
