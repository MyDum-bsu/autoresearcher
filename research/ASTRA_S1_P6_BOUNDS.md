# Support vs. value on the original scalar durable-stock model

This is a direct bound for `p6_ldr_sparsity.py`, **not** for the high-dimensional perishable variant. Normalize to zero lower demand, unit upper demand, integer `1≤G=T−k≤T`, positive time-independent costs `c,h`, no capacity or backlog, zero initial inventory. Date `j` (one-based) orders before demand `z_j∈[0,1]`; the horizon has a single shared `Σz≤G`. Write `D_j=Σ_{i≤j} z_i`, `X_j` for cumulative production, `I_j=X_j−D_j`. Minimize `c X_T + h Σ I_j` in the worst case. Let `V_s` be the best affine rule with **at most** `s` nonzero raw strictly causal slope entries, *optimized over all supports*, including the intercept for free. This is different from imposing a prescribed lag mask.

**Blind-column bound.** Put `b_j(s)=min(G,max(1,j−s))`. At each date along the zero-demand path every feasible rule with at most `s` slopes must have `X_j(0)≥b_j(s)`. Indeed, among the first `j` demand columns at most `s` appear with nonzero coefficients in orders through `j`. Date `j`'s own column is always blind. Choose up to `G` of these blind columns and set them to one, all other demands zero. All orders through `j` are unchanged; no backlog forces the bound on `X_j(0)`. The test paths may differ with `j`: the inferred inequalities **all hold on the same zero path**, so their holding costs can be summed. This gives

```
V_s ≥ max(V_ARO, c b_T(s) + h Σ_j b_j(s)).
```

For `s=0` the blind bound is sharp: use `X_j=min(j,G)` regardless of observations; zero demand maximizes cost. This static policy is also an upper bound for any `s`.

**Sparse upper certificate.** With `s≥T−1`, use `X_j=1+D_{j−1}` (`X_1=1`, then order last demand); `I_j=1−z_j`. Its worst cost is exactly `B=c+hT+(c−h)_+ min(G,T−1)`; the maximizing path fills early slots when `c>h` and sets the last slot to zero. The feasible upper is `min(B,V_0)`. The adaptive optimum is `V_ARO=c+hT+(c−h)_+(G−1)`. For the upper side of the latter take the monotone cumulative cap `X_j=min(G,1+D_{j−1})`. Then `I_j≤1−z_j`, `1≤X_T≤G` and `D_T≥X_T−1`, so `J≤(c−h)X_T+h(T+1)`. For the lower side **any** feasible causal policy must produce at least `min(G,1+D_{j−1})` cumulatively at each path prefix (test the largest admissible current demand). The all-zero path attains the bound for `c≤h`; for `c≥h` take `(0^(T−G),1^(G−1),0)`. Thus for `G<T` the one-lag witness is within `(c−h)_+` of the full affine optimum, uniformly in `T`. For `G=T` the one-lag rule attains `V_ARO`. Bounds apply to the continuum, not just binary simulation.

**Strong coupling.** Fix `c,h>0` and `G/T` bounded away from zero and one. Since `B=O(T)`, every bounded-factor optimal affine rule (hence every exact affine optimizer) costs `O(T)`. Write `w=max(0,T−s)`. The blind bound includes `h Σ_{i=1}^w min(G,i)`. If `w≥G` this is at least `hG(G+1)/2`, impossible for large `T`. Otherwise `hw(w+1)/2≤V_s` so `s≥T−O(√T)`. Explicitly compare the displayed lower to any proposed threshold to exclude `s`. In particular, for fixed relative tolerance `ε>0`, eventually `T−O(√T) ≤ s_min((1+ε)V_dense) ≤ T−1`, because `V_dense≥hT+c` and `B−V_dense≤(c−h)_+`. This sandwiches the *near-optimal* raw support to first order for this family. It does **not** prove that an exact optimizer for general `c>h` must be quadratic; the unconditional exact upper on its number of slopes is `T(T−1)/2`. Static (`s=0`) can lose order `T²` in cost on the same family. Changing basis to a running sum changes what is counted.

## A final-period demand buffer restores exact sparse affine recourse

Now allow the **original raw** demands `lo_j+Δ z_j` with `lo_j≥0`, uniform `Δ>0`, `T≥2`, `1≤G<T` and `c≥h>0`. Normalize *cumulative* production by subtracting cumulative deterministic demand and dividing by `Δ`. A negative normalized **increment** is legal if the actual raw order is nonnegative. This distinction reverses the inherited conclusion on a tested instance.

**Terminal-buffer theorem.** Put `α=2h/(c+h)` and `δ*=Δ(1−α)`. If `lo_T≥δ*`, there is a strictly causal, unrestricted-optimal affine rule with **at most `2T−3` raw slope entries**, for every integer budget `G`, including `G=T−floor(T/2)`. Its value is

```
c Σ lo_j + Δ [cG + h(T−G+1)].
```

For `j<T` keep `X_j=1+D_{j−1}` in normalized cumulative units. For `j=T` set `X_T=G+α(D_{T−1}−G+1)`. This affine function majorizes `min(G,1+D_{T−1})` by considering the two sides of `D_{T−1}=G−1`; hence there is no terminal backlog. Its final normalized order is `(1−α)(G−1−D_{T−2})+α z_{T−1}≥−(1−α)`. The raw buffer makes this order nonnegative; all earlier raw orders are nonnegative. The choice of `α` cancels the coefficient of `D_{T−1}` in normalized total cost:

```
(c+h)X_T + h(T−1−2D_{T−1}−z_T) = cG+h(T−G+1)−h z_T.
```

Every path with `z_T=0` attains the upper. The path `(0^(T−G),1^(G−1),0)` gives the matching universal lower as above: feasible *raw* cumulative production minus cumulative offsets must cover the maximum admissible demand at each indistinguishable prefix. The first `T−1` dates use at most `T−2` lag slopes, the final row at most `T−1` slopes, and shifting/scaling the demand basis changes only intercepts or nonzero scales. The blind-column proof also applies after subtracting deterministic baseline costs: changing a blind normalized demand changes no raw order. Thus at fixed positive costs under strong coupling the minimum support of an **exact** optimal LDR in this buffered subfamily is between `T−O(√T)` and `2T−3`, in particular `Θ(T)` even for `c>h`.

Below the sufficient threshold, set `θ=min(1,lo_T/δ*)` (`θ=1` if `δ*=0`) and mix the final increment with the lag order `z_{T−1}` in proportions `θ : 1−θ`. All hard rows remain feasible; the lower production bound follows from the same final-order inequality. The two policies' worst costs coincide on a common maximizing path with `D_{T−1}=G,z_T=0` in the sense that **each attains its own maximum there**. Therefore the mixed policy's exact worst cost exceeds the universal ARO lower by `Δ(1−θ)(c−h)`. This encloses the dense LDR optimum even when exactness is undecided. The capped adaptive policy still attains the universal lower. We do **not** assert necessity of this buffer threshold.

**Refuted test in the parent.** With `T=4,G=2,c=10,h=1,Δ=2,lo=(2,3,1,5)` the threshold is `18/11<5`. Exact value `156`; the parent `test_program_b.py` expected a dense lower bound `2046/13>156`. The terminal rule gives a constructive disproof on the *same* input and observation schedule. This is not a change of benchmark or a solver-tolerance dispute.

**Scope check.** `G=1` gives an exact static optimum `c+hT` for *all* positive `c,h`: produce one unit on date one and never again. Thus a blanket assertion that all tail slopes are necessary for all `c>h` and all budgets fails, already at `T=2,k=1` in the half-budget schedule. This does not refute a quadratic exact-support lower bound for an asymptotic interior-budget subfamily. Finite entry knockouts on enumerated horizons are not a proof of that asymptotic result. The parent dataclass accepted negative `d_lo`; the current inventory model rejects them. Nonnegativity of raw orders is not invariant under arbitrary translation. The result above makes no affine-normalization claim for arbitrary offsets.

Replay `domains/ogu_aro/tests/test_p6_support_frontier.py`: it enumerates **all** causal masks at `T=3` and computes their worst-case-optimal values by an independent exact LP, rather than checking the formula against itself.
