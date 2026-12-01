# Applicability Verdict

## Canonical claim taxonomy

| Taxonomy term | Meaning in this dossier | Non-implication |
|---|---|---|
| `exact_reformulation` | Feasible levels or epigraphs are preserved by translating admissible policies in both directions under the same observation chronology. | A reformulation of adjustable recourse does not by itself identify the optimal memory alphabet or a small policy class. |
| `policy_class_exactness` | A stated restriction, such as fixed rather than adaptive schedules in the register family or Markov rather than history policies under a decoder hypothesis, preserves the optimal value or epigraph being claimed. | Equality for this family is not equality for arbitrary partially observed or adaptively measured systems. |
| `ldr_sparsity` | Support bounds within an explicitly defined class of linear decision rules. | Paper 2 proves no LDR-sparsity theorem; neither a sparse schedule nor a small memory alphabet is a sparse LDR optimizer. |
| `feasibility_and_stability` | Causal feasibility together with a specified perturbation neighbourhood and margin. | The exact zero residuals and bit thresholds here are not continuity, robustness-margin, or stability results. |

## Conditions under which the positive statements apply

The scheduler result is for the rational time-varying impulse-register family described in [domains/ogu_aro/program_a/README.md](domains/ogu_aro/program_a/README.md): exact state closure of the current disturbance slot, the read decision before that reading, control sufficient to cancel an observed impulse within its bound, rectangular admissible paths, no rewriting of old slots, and a terminal maximum of nonnegative weighted absolute residuals. Under those conditions a skipped-date endpoint attack and an observe-and-cancel policy meet exactly. Fixed schedules are therefore value-equivalent to adaptive schedules in this restricted family, and a finite prefix cover can certify the global schedule optimum.

The branch-and-bound certificate is valid because every fathomed binary prefix retains a row mixture whose recomputed fractional relaxation bounds all descendants, while the incumbent is a feasible schedule evaluated by its exact maximum row cost. The counters measure visited prefixes and distinct candidate evaluations only. They do not establish asymptotic runtime, worst-case complexity, or a universal ordering of closure dates.

The memory result is for the persistent scalar parameter family with `theta in [-a,a]`, one informative initial reading, later readings identically zero, no interim actions or free writable registers, a public clock, bounded terminal disturbance, and terminal control. Interval covering and parameter packing both give excess loss `Ta/2^b`. This is a matched alphabet-size law for that family. It is not a prior-free general memory theorem, not a covering theorem for arbitrary POMDPs, and not a statement about computation time.

The Markov sufficiency result requires a measurable decoder for the reachable prefix of the policy being translated, or a recursively updated statistic in a finite-horizon game through which admissible actions, possible readings, updates, and the terminal test factor. Off-path decoder values do not matter. Without such reachability or factorization, payoff-relevant histories can merge; the stable `P1-memory-merge-loss` witness and the correlated two-closure counterfamily remain decisive.

The scheduling structure result applies only to its proved subclasses: additive product blocks with attained local minima, or a concave response to total revealed weight, with monotone unimodality only for the separate interval-sublevel statement. There is no universal diminishing-returns law and no universal early-versus-late date order.

## Boundaries and non-transfer

- Do not transfer the exact register projection to dense cross-slot recourse, insufficient cancellation authority, endogenous noisy measurements, continuous sampling times, or nonrectangular dependence without rebuilding both lower and upper witnesses.
- Do not infer submodularity, quasiconvexity, greedy optimality, or adaptivity gaps outside the stated subclasses. The shared-peak and four-state witnesses preserve strict positive defects, while the scalar controls preserve negative defects.
- Do not read bit count as runtime. The tractability statement concerns the size of the retained alphabet, and convergence or computational complexity of general memory/scheduler synthesis is not established.
- Do not treat the exact bit law as prior-free general transfer. It uses the persistent scalar parameter, box radius, reset/observation protocol, terminal control bound, and terminal additive disturbance stated in the model.
- Do not use the scheduler counters as evidence of asymptotic speedup. The `r=1` shared-peak case shows more visited prefixes than exhaustive schedules.
- Do not interpret finite exact certificates as `feasibility_and_stability` margins; no perturbation neighbourhood for model mismatch is certified here.
- Do not interpret any result in this dossier as an `ldr_sparsity` claim.

## Frontier ranking

The child specifications [adaptive_ddid.yaml](papers/dossiers/tier2a-closure-scheduling/06_frontier_spawns/adaptive_ddid.yaml), [noisy_closures.yaml](papers/dossiers/tier2a-closure-scheduling/06_frontier_spawns/noisy_closures.yaml), and [sampled_closures.yaml](papers/dossiers/tier2a-closure-scheduling/06_frontier_spawns/sampled_closures.yaml) are ranked inside their target lists. Adaptive decision-dependent information discovery is first because the present register already isolates pre-reading decisions and exact sign cells. Noisy finite-alphabet closures are second because they extend the matched bit law by bounded sensor error. Sampled continuous closures are third because intersample reachability requires a new continuous-time upper witness before equality can be asserted.

This verdict states applicability boundaries only. It is not independent cross-family review, not human attestation, and not a claim that the Python implementations are kernel-certified.
