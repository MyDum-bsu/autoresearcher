# OPR-02: What must a causal decision remember? — Traps and counterexamples

**Swapping a decision and a universal quantifier changes the answer.** At a single observation let the hard rows demand u ≥ 1 and u ≤ −1 with u ∈ [−1,1]. Each row admits an action; no action meets both. Eliminating each row's private copy of u would declare a false feasible level. Similarly, coupled prefix/future disturbances need conditional future sets, not marginal boxes.

**A negative normalized increment need not be a negative order.** Keep the refuted parent `c83f2a6`: (T,G,c,h,Δ) = (4,2,10,1,2), ℓ = (2,3,1,5). The sufficient floor is 18/11, less than 5. On innovations (1,1,0,0) the final normalized increment is −9/11, but the raw order is 5 − 18/11 = 37/11. Forbidding that normalized decrement would change the feasible policies.

The buffered rule costs at most 10·11 + 2(10·2 + 1·3) = 156, with equality at zero terminal innovation. No causal feasible policy beats 156 in the worst case. `AroProofs.P6.refuted_parent_c83f2a6` states both raw optimality and **156 < 2046/13**. Subtracting gives 18/13, a contradiction to the proposed *dense lower bound*, not a dense-minus-adaptive gap. A finite rational LP regression checks this instance separately; it is not a kernel proof of the LP solver.

`verification/lean/AroProofs/P6SupportFrontier.lean:138–139`

```
theorem refuted_parent_c83f2a6 :
    RawOptimal 4 2 5 10 1 refutedOffsets 2 156 ∧ (156 : ℝ) < 2046/13 := by
```
