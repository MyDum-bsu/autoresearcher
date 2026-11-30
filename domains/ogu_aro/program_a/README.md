# Program A: when a measurement is worth keeping

## Which histories can be merged?

At a scheduled closure, if the last state admits a measurable decoder for
the **reachable history of the policy being translated**, run that history's
rule on the decoded prefix. Initially there is just one empty history.
Induction gives the same controls and terminal rows on every disturbance
trajectory. Off-path decoder values do not matter; measurability does.
Conversely, history can always ignore all but the last state. This compares
whole feasible epigraphs, not just optima that might not be attained.

A different compression need not recover the prefix itself. In the
finite-horizon information-state game, admissible actions, possible next
readings, the recursive update and the terminal rows factor through the
statistic. Bellman feasibility then chooses **one** witness action for each
viable stage/statistic pair, not separate actions for indistinguishable
paths. This deterministic result does not supply a Borel selector on an
arbitrary measurable space.

## A matched memory law

The hidden state is `(theta,h)`, initially `(theta,0)`. Each step adds the
unchanging `theta` to `h`; only the initial sensor reading reveals `theta`.
All later readings are zero. Only a terminal control is allowed. With
`|theta| <= a`, `|w| <= d` the worst loss is `|T theta-u+w|`.
Full history attains `d` with `u=T theta`. The clock and current reading are
free; all retained information, including past readings, costs memory.

With `N=2^b` symbols, divide `[-a,a]` into equal intervals. Store the index
on the first reading, preserve it through every reset and return `T` times
the midpoint. Its exact worst cost is `d+Ta/N`, reached at an outer
endpoint. For the opposite bound use **N+1** equally spaced parameters,
including both endpoints. Two share a terminal symbol regardless of
encoding, even if the encoder does not use intervals. Their targets differ
by at least `2Ta/N`. A common action misses one by at least `Ta/N`; on that
same path choose the terminal disturbance of the adverse sign. Consequently
the least bit count is `(ceil(Ta/epsilon)-1).bit_length()` for positive
`a,epsilon`. Zero radius needs no memory. Exact recovery on a nondegenerate
interval is impossible with finite memory; two possible signs need one bit.

This answers the tractability/accuracy question in Dave, Venkatesh and
Malikopoulos, *Approximate Information States for Worst-Case Control and
Learning in Uncertain Systems*, IEEE TAC 70(1), 2025, **for this family**,
not for general POMDPs. The question appears in section VI, physical p. 12 of
arXiv:2301.05089v2 (the domain pack's `dvm24` preprint, SHA-256
`1d3c1d3d4e0e0ba07ba138f3e9e53015b1fd9ec7da08d2f5d9c8f0faccd49842`).
The bounds here follow from the packing and the controller, not from a bound
attributed to the paper. Bits measure alphabet size, not CPU time.

## What the scheduler certifies

`ImpulseRegister` takes rational time-varying propagation, input and
disturbance gains, box radii, control bounds and nonnegative terminal rows.
At date `i` the current disturbance occupies the measurable input slot. The
choice to read is made **before** observing it. After the control, the new
slot contains `B_i u_i+E_i w_i`; older slots are scaled by `a_i`. An
observed impulse must be cancellable within the control box. The signed
linear epigraph rows are represented compactly by a maximum of weighted
absolute sums. Arbitrary dense inter-slot recourse is not covered.

Propagating one uncancelled impulse to the terminal register gives
`A[j,i] = C[j,i] rho_i |E_i prod_{t>i} a_t|`. For a schedule `R`, observe
and cancel (`u=-E_i w_i/B_i`, or zero for a zero impulse); otherwise use
zero. Conversely, on any skipped date the controller's action is fixed on
the premeasurement history. Pick the disturbance endpoint that reinforces
it. Subsequent observations cannot undo that error. The choices can be
made successively on **one** trajectory, so the optimal worst cost is
`max_j sum_{i not in R} A[j,i]`. On the adversarial trajectory of *any*
adaptive schedule the same lower bound applies for its realized set of
dates; conversely fixed schedules are admissible adaptive policies.

At each branch-and-bound prefix relax remaining binary dates to `[0,1]`.
For a simplex mixture of rows, subtract the sum of the largest remaining
budget-many mixed weights from the value with no more closures. The exact
dual LP maximizes this lower bound (one row has a closed form). Rounding
to those dates gives a feasible schedule, **not** the lower witness.
Each fathomed prefix retains its row mixture. `verify_search` checks the
primal policy cost and that the disjoint binary prefixes cover every
budget-feasible leaf, recalculating bounds without calling simplex.
`verify_certificate` then checks the exact rational interval. The adaptive
Bellman solver separately chooses whether to pay on the prior history;
ties can depend on a previous sign. A second recursion replays its policy
over both sign cells, with the remaining budget carried on each branch.

```
python3 -B -m domains.ogu_aro.program_a.sweep
python3 -B -m domains.ogu_aro.graveyard_witnesses.replay P1-memory-merge-loss
```

`phase.csv` records the 24 horizon/budget/regime combinations in the card.
`L,U` cover the joint optimum, `adaptive_L,U` the pathwise optimum.
Uniform and greedy intervals certify their **fixed** schedules, not global
optimality. Full information relaxes the budget. `bb_nodes` counts all
visited search prefixes, `bb_policy_evals` counts distinct incumbent
candidates costed, and `brute_policy_evals` counts all size-`r` schedules
actually evaluated. Monotonicity (ignore extra readings) makes this last
comparison exact even for an at-most budget. Counters are not runtime.

At `T=10,r=2` the independent case visits 1 node versus 45 schedules;
the shared bottleneck visits 19. At `T=10,r=1` the bottleneck visits 19
nodes versus 10 schedules. The CSV stores the dual covers for both, not
just the favorable cases. The sweep's memory column uses a separate
persistent-parameter plant with `a=1,d=1/5,epsilon=1/20`.

## Assumption boundaries

| Prediction | Decisive test or construction | Scope |
|---|---|---|
| Current-state merging is always harmless | `P1-memory-merge-loss`: same last reading, opposite target, `[1,1]` vs `[0,0]` | Refuted; distinguish payoff-relevant histories, not necessarily all histories. |
| Disjoint block payoffs give modular savings | Independent attained block minima sum on the product; one-row sweep | Retained for additive objectives. Block-diagonal dynamics alone do not imply additive payoffs. |
| Increasing concave response to additive revealed radius gives diminishing returns | Add the same nonnegative radius at two ordered starting radii. A capped response `min(x,1)` gives a strictly negative two-unit defect. | Requires a radius law as well as concavity. Monotonicity alone is insufficient. |
| A scalar closure cost has interval sublevels | Impulse sizes increase to a peak then decrease; apply the increasing response before subtracting from the open-loop baseline. | No universal ordering of dates; the old scalar early/late contrasts remain. |
| Every schedule gain is submodular | Two independent residuals under a shared maximum: missing either peak costs 1, clearing both costs 0. | Refuted; Cycle 02's four-state LTI counterexample is unchanged. |

Before proof, the twelve existing Graveyard witnesses and T1--T7 replayed
identically with and without Python assertions. The Cycle 02 witness evidence
digest was `26116e8475c932d1eaf9cd4203fc157780d67abc353d74905167fe10ce7c8f66`.
The scalar merge LP returned 1; the capped-radius marginal comparison held
on 1,296 triples (weights `1..3`, caps `1,2,3,4,6,9`, binary inclusion per
summand). Finite checks calibrate the predictions, not the Lean proofs.
