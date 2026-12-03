# OPR-02: What must a causal decision remember? — Propositions and proof chains

## 1. One closure: preserve every feasible prefix–level pair

For a fixed prefix a and level η, the order is: for each observable prefix deviation, there exists one suffix action such that every future disturbance satisfies every row. Tighten each row against future noise, project out the *joint* suffix action, then take prefix support on each resulting row. A projected row with zero coefficient on η can exclude a prefix at every cost. In `AroProofs.BridgeZonotopeEnvelope`, `project_exact` eliminates suffix coordinates and `envelopeAt_iff_policy` identifies the envelope at (a,η) with existence of a deviation policy. Allowing the prefix to vary gives `envelope_eq_source` and `envelope_eq_aro`: the original guaranteed-control and adjustable-robust models admit exactly the same cost levels. This does not make the policy globally affine.

`verification/lean/AroProofs/BridgeZonotopeEnvelope.lean:272–273`

```
theorem envelopeAt_iff_policy (D : Data) (a : D.ControlBlock D.r) (η : ℝ) :
    EnvelopeAt D a η ↔ ∃ y : D.DeviationPolicy, D.AROBound a y η := by
```

## 2. Scalar P6: a lower and an upper bound on the *same* optimum

Let bⱼ = min(G, max(1, j−s)). Among the first j demand slots at least bⱼ can be set to one without changing orders through j on the zero path: at most s columns are read and the current slot is unread. A policy that never runs short must therefore produce Xⱼ(0) ≥ bⱼ. Different test paths justify different j, but all these reserves are charged on the *one* zero path. Hence c b_T + hΣ bⱼ is a lower bound for the minimum worst cost V_s over all permitted masks (c,h ≥ 0).

Without a support restriction, order up to Xⱼ = min(G, 1 + Dⱼ₋₁), with D₀ = 0. Any causal policy must cover the continuation taking the maximum remaining demand now. This forces the same cumulative lower target; a worst path for the capped rule gives a matching lower bound. `AroProofs.P6.adaptive_value` gives V_ad = c + hT + max(0,c−h)(G−1). `AroProofs.P6.sparse_bracket` takes the larger of V_ad and the blind-column lower bound. A static schedule Xⱼ = min(j,G) supplies an upper bound; for s ≥ T−1 one may also use Xⱼ = 1 + Dⱼ₋₁, paying at most c + hT + max(0,c−h) min(G,T−1). A nonzero bracket width is not a measured policy loss.

`verification/lean/AroProofs/P6SupportFrontier.lean:49–50`

```
theorem adaptive_value {T G : ℕ} {c h : ℝ} (hG : 1 ≤ G) (hGT : G ≤ T) (hc : 0 ≤ c) (hh : 0 ≤ h) :
    sInf (Levels T G c h (fun _ => True)) = c + h*T + max 0 (c-h)*((G : ℝ)-1) := by
```

## 3. A sufficient floor for an exactly optimal affine rule

Change raw demands to dⱼ = ℓⱼ + Δzⱼ. Assume nonnegative offsets, Δ > 0, 1 ≤ G < T and c ≥ h > 0. Write α = 2h/(c+h). Keep the uncapped normalized target through T−1, then use X_T = G + α(D_{T−1}−G+1). The worst possible normalized terminal **increment** is bounded below by −(1−α). If ℓ_T ≥ Δ(1−α), the physical final order stays nonnegative. The terminal target covers the remaining demand; substituting it into the cost cancels the coefficient of D_{T−1}. The resulting cost is L − Δh z_T, where L = cΣℓⱼ + Δ[cG + h(T−G+1)]. Thus z_T = 0 attains L. For any competitor a path with G−1 late unit innovations followed by zero forces at least L by causal coverage. `AroProofs.P6.terminal_buffer_exact` supplies both sides and a raw affine witness with at most 2T−3 slopes. The floor is sufficient, not necessary.

`verification/lean/AroProofs/P6SupportFrontier.lean:95–98`

```
theorem terminal_buffer_exact {T G : ℕ} {c h Δ : ℝ} {lo : Path}
    (hG : 1 ≤ G) (hGT : G < T) (hh : 0 < h) (hc : h ≤ c) (hΔ : 0 < Δ)
    (hlo : ∀ i < T, 0 ≤ lo i) (hbuf : Δ*(1-2*h/(c+h)) ≤ lo (T-1)) :
    RawOptimal T G (2*T-3) c h lo Δ (c*D T lo + Δ*(c*G + h*((T : ℝ)-G+1))) := by
```
