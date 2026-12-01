# Which assumptions do the work?

Each row changes the named condition; the other columns identify a construction and the first conclusion that fails. Conditions sufficient for a theorem need not be necessary for a particular plant.

| Claim | Condition under test | Witness | Consequence |
|---|---|---|---|
| O4 | Terminal rows cannot impose a trade between prefixes | `O4-supermodular-synergy` | Removing the no-row hypothesis allows strict gain. In the shift, four terminal rows couple the two errors; excluding either reading costs 1 instead of 0. Rows alone do not guarantee gain. |
| O4 | The closure date can be chosen using structure rather than a universal order | `O4-supermodular-synergy` | The scalar integrator prefers the early singleton (2 versus 3); the contraction prefers the late singleton (0 versus 1). |
| H-O4-2 | Additive block payoffs | `O4-supermodular-synergy` | A shared maximum replaces the sum. For two unit peaks the gain is zero on singletons and one on the pair. |
| H-O4-2 | Product action set | `sharpness:tied-controls` | Two binary actions minimize u+1-v at (0,1); tying u=v raises the minimum from 0 to 1. |
| H-O4-2 | Attainment for the closed product epigraph | `sharpness:open-endpoint` | One block with actions (0,1] and identity cost has infimum 0 but does not admit level 0. |
| H-O4-2 | Concavity on nonnegative revealed radius | `sharpness:convex-response` | Squaring the total of two unit weights gives marginal gains 1 then 3. At the same weights a capped linear response gives 1 then 0. |
| H-O4-2 | Nonnegative increments | `sharpness:signed-radius` | For f(x)=min(x,1) on the real line, weights 2 and -1 give a positive defect of 1. This is a set-function ablation, not a monotone physical gain. |
| H-O4-2 | Monotonicity for submodularity alone | `Lean: nested gain` | The Lean nested-gain theorem uses concavity and nonnegative weights, not monotonicity. Monotonicity is used separately for the direction of physical gain. |
| H-O4-2 | Single-peaked weights for the singleton cost | `sharpness:two-peaks` | With weights (1,0,1) and the identity response, the middle date is strictly worse than both endpoints. |
| H-O4-2 | Nondecreasing singleton response | `sharpness:reversed-peak` | Even with weights (0,1,0), the response f(x)=-x makes the middle cost strictly larger. |
| G1 | Only resolved observations enter the translation | `D1` | Three disturbance prefixes, four paths, one measured state. At level 3/2 the prefix policy is feasible but no state-cell action works. Raw noise prefixes are not observed deviations. |
| H-G1-1 | Reachable history decodable from the last state | `G1 Markov gap` | At k=2 the correlated reset plant attains level 0 with history; every Markov level is at least 2. The separate Run-02 LP gives 0 versus 1 after projecting two signs to their sum. |
| H-G1-1 | One admissible continuation on each statistic cell | `D2` | Three prefixes admit a continuation on every pair at level 1; combining rows from all three gives the contradiction 0 <= -1. |
| H-G1-1 | The statistic preserves payoff-relevant predictions | `P1-memory-merge-loss` | Two opposite targets with the same last reading require different actions for level 0. Forgetting the sign is not a sufficient-statistic update. |
| P1 | All retained information is charged | `sharpness:free-register` | One free real register can copy the first reading. At T=3, a=1, d=0 it reduces the nominal zero-bit cost from 3 to 0. |
| P1 | A whole interval of possible targets | `P1-memory-merge-loss` | With only two possible signs, one bit gives zero loss. The positive interval lower bound for every finite alphabet does not transfer. |
| P1 | The last reading erases the parameter | `G1 Markov gap` | The injective Run-02 reading retains the first sign, so the optimal current-only action already matches history. Erasure, not time by itself, creates memory demand. |
| P1 | An adverse terminal disturbance is available on each parameter path | `sharpness:correlated-terminal` | For T=a=d=1 impose w=-theta. The zero action now incurs zero cost on every path; adding d to the packing loss is invalid. |
| P2 | Read decision before the impulse is disclosed | `sharpness:free-reading` | With one unit impulse and no reads, its sign forces unit cost. A free reading before a skip would allow exact cancellation at zero budget. |
| P2 | Enough control authority to cancel a read impulse | `sharpness:saturation` | For one unit impulse and cap 1/2 the endpoint residual is at least 1/2 even on a read; clipping matches it. |
| P2 | Past residual slots cannot be rewritten | `sharpness:writeback` | Skip a unit impulse and buy the next reading when the new impulse is zero. A later actuator on the old slot can undo its error, which the locked-slot projection counts as 1. |
| P2 | Rectangular disturbance choices | `sharpness:joint-paths` | Two unit impulses never occur together. With zero controls and no reads their absolute sum costs at most 1, below the summed marginal supports of 2. |
| P2 | Nonnegative terminal magnitude weights | `sharpness:signed-row` | For one skipped slot with cost -\|w+u\| and unit bounds, w=-u forces cost 0. Substituting unit magnitude would incorrectly predict -1. |
| P2 | Cover every admissible schedule at the same pathwise budget | `prefix-cover` | With two independent unit peaks and one read, the root mixture attains only 1/2, while the integral optimum is 1. Deleting a prefix invalidates the global certificate. |

## Replay key

- `O4-supermodular-synergy`, `D1`, `D2` and `P1-memory-merge-loss`: `python3 -B -m domains.ogu_aro.graveyard_witnesses.replay ID` at repository root. The [registry](domains/ogu_aro/graveyard_witnesses/registry.json) names the original whole-trajectory checkers and dimensions. These are the smallest constructions replayed here, not global minimality theorems.
- `G1 Markov gap`: lean:AroProofs.BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2 for the correlated reset; `make verify-run02` executes the distinct [two-sign observation-map probe](research/discovery/run02/run02_falsify.py).
- `sharpness:*`: `python3 -B -m domains.ogu_aro.program_a.sharpness` replays the [scalar and binary ablations](domains/ogu_aro/program_a/sharpness.py); the labels name the constructions, not additional Graveyard entries.
- `prefix-cover`: the [negative control](domains/ogu_aro/tests/test_program_a.py) removes a covered prefix and substitutes a false global lower bound: `pytest -q domains/ogu_aro/tests/test_program_a.py -k forged_global_bound`.
- The redundant monotonicity assumption is absent from lean:AroProofs.BridgeO4SubmodularSubclass.nested_gain_submodular. Distinguish the formal sufficient conditions from necessary conditions for an individual instance.
