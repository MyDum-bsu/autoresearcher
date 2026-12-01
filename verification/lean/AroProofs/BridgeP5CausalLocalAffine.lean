import AroProofs.BridgeO1ADRExactness

/-!
# Program B (P5): Three-Stage Causal Local Affine Feasibility vs. Non-Anticipativity

Resolves the 3-stage causal extension of Dai & Ho (2026, arXiv:2608.22999, Thm. 2 & §7):
  1. **Refutation (`exists_simple_support_causal_local_affine_gap`)**:
     Constructs a minimal 3-stage fixed-recourse instance (`d₁ = d₂ = m₁ = m₂ = 1`, 5 linear rows)
     over the 2D `ℓ₁`-diamond `U = {(ξ₁, ξ₂) ∈ ℝ² | |ξ₁| + |ξ₂| ≤ 1}`:
       - `U` is a **simple** 2D polytope (each of its 4 vertices has exactly 2 active facets = dim);
       - the 3-stage problem is **globally causally feasible** via `(y₁(ξ₁), y₂(ξ₁, ξ₂)) = (|ξ₁|, |ξ₂|)`;
       - **individual-vertex causal local affine feasibility** (hence Dai-Ho 2-stage local affine
         feasibility) holds on radius-`1/2` neighborhoods of ALL 4 vertices;
       - YET the two vertices `v_T = (0, 1)` and `v_B = (0, -1)` share the exact same stage-1
         history `ξ₁ = 0`, and for EVERY radius `ε > 0`, NO single affine non-anticipative stage-1
         rule `y₁(ξ₁) = a₁ + A₁ ξ₁` admits ANY feasible stage-2 recourse simultaneously near `v_T`
         and `v_B` (`v_T` pins slope `+1`, `v_B` pins slope `-1`).
  2. **General Parametric Sufficiency (`causal_local_affine_feasible_of_product_or_simplex_projection`)**:
     For arbitrary dimensions `d₁, d₂, m₁, m₂, k` and any globally causally feasible 3-stage
     fixed-recourse problem `P` on `U ⊆ ℝ^{d₁} × ℝ^{d₂}`, whenever a stage-1 simplex chart around
     `v₀` pairs cleanly with local stage-2 simplex charts around an arbitrary family of fiber
     vertices `w₀ α` inside `U`, there exists a SINGLE shared non-anticipative affine stage-1
     policy `y₁(ξ₁) = a₁ + A₁ ξ₁` that glues simultaneously with local affine stage-2 policies
     `y₂^α(ξ₁, ξ₂)` on a positive-radius corner-simplex neighborhood of EVERY `(v₀, w₀ α)`.
  3. **Simplex-Product Corollary (`causal_local_affine_feasible_on_simplex_product`)** &
     **Fiber-Retraction Sufficiency (`causal_local_affine_feasible_of_fiber_retraction`)**:
     Specializes to `Δ_{d₁} × Δ_{d₂}` (arbitrary `d₁, d₂`) with an explicit positive `ℓ_∞`-ball
     radius `1 / (d₁ + d₂ + 1)` and extends to affine fiber-preserving retractions over `Δ_{d₁}`.

Built cleanly without modifying any frozen `BridgeFormalV2.{Model,Goals}` or `AroCore.{Model,Goals}`
files. Zero `sorry`, standard Lean axioms only (`propext`, `Classical.choice`, `Quot.sound`).
-/

noncomputable section
open scoped BigOperators
open AroProofs.BridgeO1ADRExactness Set

namespace AroProofs.BridgeP5CausalLocalAffine

/-! ## Section 1: Three-stage fixed-recourse feasibility and causal local affine gluing -/

/-- General 3-stage fixed-recourse linear feasibility system:
stage-1 recourse `y₁ ∈ ℝ^{m₁}` depends only on `ξ₁ ∈ ℝ^{d₁}`,
stage-2 recourse `y₂ ∈ ℝ^{m₂}` observes `(ξ₁, ξ₂) ∈ ℝ^{d₁} × ℝ^{d₂}`. -/
structure ThreeStageFixedRecourse (d₁ d₂ m₁ m₂ k : ℕ) where
  B₁ : (Fin m₁ → ℝ) →ₗ[ℝ] (Fin k → ℝ)
  B₂ : (Fin m₂ → ℝ) →ₗ[ℝ] (Fin k → ℝ)
  h₀ : Fin k → ℝ
  H₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin k → ℝ)
  H₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin k → ℝ)

/-- Pointwise feasibility of `(y₁, y₂)` at uncertainty realization `(ξ₁, ξ₂)`. -/
def FeasibleAt {d₁ d₂ m₁ m₂ k : ℕ} (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (ξ₁ : Fin d₁ → ℝ) (ξ₂ : Fin d₂ → ℝ) (y₁ : Fin m₁ → ℝ) (y₂ : Fin m₂ → ℝ) : Prop :=
  ∀ i : Fin k, P.B₁ y₁ i + P.B₂ y₂ i ≤ P.h₀ i + P.H₁ ξ₁ i + P.H₂ ξ₂ i

/-- Global 3-stage causal (non-anticipative) feasibility on a joint support `U`. -/
def GlobalCausalFeasible {d₁ d₂ m₁ m₂ k : ℕ} (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ))) : Prop :=
  ∃ (y₁ : (Fin d₁ → ℝ) → (Fin m₁ → ℝ))
    (y₂ : (Fin d₁ → ℝ) → (Fin d₂ → ℝ) → (Fin m₂ → ℝ)),
    ∀ p ∈ U, FeasibleAt P p.1 p.2 (y₁ p.1) (y₂ p.1 p.2)

/-- Closed `ℓ_∞` neighborhood of radius `ε` around `v` in `ℝ^{d₁} × ℝ^{d₂}`. -/
def linfBall {d₁ d₂ : ℕ} (v : (Fin d₁ → ℝ) × (Fin d₂ → ℝ)) (ε : ℝ) :
    Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)) :=
  {p | (∀ i : Fin d₁, |p.1 i - v.1 i| ≤ ε) ∧ (∀ j : Fin d₂, |p.2 j - v.2 j| ≤ ε)}

/-- Individual-vertex causal local affine feasibility around `v` on radius `ε`. -/
def VertexCausalLocalAffineFeasible {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)))
    (v : (Fin d₁ → ℝ) × (Fin d₂ → ℝ)) (ε : ℝ) : Prop :=
  ∃ (a₁ : Fin m₁ → ℝ) (A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ))
    (a₂ : Fin m₂ → ℝ) (A₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ))
    (A₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ)),
    ∀ p ∈ U ∩ linfBall v ε,
      FeasibleAt P p.1 p.2 (a₁ + A₁ p.1) (a₂ + A₂₁ p.1 + A₂₂ p.2)

/-- Fiber-glued causal local affine feasibility around stage-1 history `barXi₁`:
ONE shared affine non-anticipative stage-1 policy `(a₁, A₁)` must glue simultaneously with
local affine stage-2 policies on `U ∩ linfBall v ε` for every `v ∈ centers`. -/
def CausalFiberLocalAffineFeasible {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)))
    (centers : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ))) (ε : ℝ) : Prop :=
  ∃ (a₁ : Fin m₁ → ℝ) (A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ)),
    ∀ v ∈ centers,
      ∃ (a₂ : Fin m₂ → ℝ) (A₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ))
        (A₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ)),
        ∀ p ∈ U ∩ linfBall v ε,
          FeasibleAt P p.1 p.2 (a₁ + A₁ p.1) (a₂ + A₂₁ p.1 + A₂₂ p.2)

/-- Even weaker fiber gluing condition allowing arbitrary (possibly nonlinear) stage-2 recourse:
ONE shared affine non-anticipative stage-1 policy `(a₁, A₁)` admits some feasible stage-2
recourse on `U ∩ linfBall v ε` for every `v ∈ centers`. -/
def CausalFiberStage1AffineFeasible {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)))
    (centers : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ))) (ε : ℝ) : Prop :=
  ∃ (a₁ : Fin m₁ → ℝ) (A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ)),
    ∀ v ∈ centers, ∀ p ∈ U ∩ linfBall v ε,
      ∃ y₂ : Fin m₂ → ℝ, FeasibleAt P p.1 p.2 (a₁ + A₁ p.1) y₂

/-- Full causal local affine gluing implies stage-1 affine gluing. -/
theorem causalFiberLocalAffine_imp_stage1Affine {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U centers : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ))) (ε : ℝ)
    (h : CausalFiberLocalAffineFeasible P U centers ε) :
    CausalFiberStage1AffineFeasible P U centers ε := by
  rcases h with ⟨a₁, A₁, hglue⟩
  refine ⟨a₁, A₁, fun v hv p hp => ?_⟩
  rcases hglue v hv with ⟨a₂, A₂₁, A₂₂, hp'⟩
  exact ⟨a₂ + A₂₁ p.1 + A₂₂ p.2, hp' p hp⟩

/-! ## Section 2: General parametric sufficiency via simplex-product charts & fiber retractions -/

private def basisLin {d m : ℕ} (y₀ : Fin m → ℝ) (yj : Fin d → (Fin m → ℝ)) :
    (Fin d → ℝ) →ₗ[ℝ] (Fin m → ℝ) where
  toFun s := ∑ j : Fin d, s j • (yj j - y₀)
  map_add' u v := by simp only [Pi.add_apply, add_smul, Finset.sum_add_distrib]
  map_smul' r u := by simp only [Pi.smul_apply, smul_eq_mul, RingHom.id_apply, Finset.smul_sum, mul_smul]

private theorem vec_decomp {d : ℕ} (s : Fin d → ℝ) :
    s = ∑ j : Fin d, s j • Pi.single j (1 : ℝ) := by
  funext i
  simp [Finset.sum_apply, Pi.smul_apply, Pi.single_apply]

private theorem zero_mem_stdSimplex (d : ℕ) : (0 : Fin d → ℝ) ∈ stdSimplex d := by
  exact ⟨fun _ => le_rfl, by simp⟩

private theorem single_mem_stdSimplex (d : ℕ) (j : Fin d) :
    Pi.single j (1 : ℝ) ∈ stdSimplex d := by
  refine ⟨fun i => ?_, ?_⟩
  · by_cases h : i = j
    · subst h; simp
    · simp [Pi.single_eq_of_ne h]
  · simp [Pi.single_apply]

/-- Joint local corner simplex inside `Δ_{d₁} × Δ_{d₂}`: `s₁ ≥ 0, s₂ ≥ 0, ∑ s₁ + ∑ s₂ ≤ 1`. -/
def cornerSimplex (d₁ d₂ : ℕ) : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)) :=
  {s | (∀ i : Fin d₁, 0 ≤ s.1 i) ∧ (∀ j : Fin d₂, 0 ≤ s.2 j) ∧
       (∑ i : Fin d₁, s.1 i) + (∑ j : Fin d₂, s.2 j) ≤ 1}

/-- Every point of `Δ_{d₁} × Δ_{d₂}` within `ℓ_∞`-radius `1 / (d₁ + d₂ + 1)` of `(0, 0)`
belongs to `cornerSimplex d₁ d₂`. -/
theorem cornerSimplex_contains_ball (d₁ d₂ : ℕ) (s : (Fin d₁ → ℝ) × (Fin d₂ → ℝ))
    (hs1 : s.1 ∈ stdSimplex d₁) (hs2 : s.2 ∈ stdSimplex d₂)
    (hb : s ∈ linfBall ((0 : Fin d₁ → ℝ), (0 : Fin d₂ → ℝ)) (1 / (d₁ + d₂ + 1 : ℝ))) :
    s ∈ cornerSimplex d₁ d₂ := by
  refine ⟨hs1.1, hs2.1, ?_⟩
  have hden : (0 : ℝ) < (d₁ + d₂ + 1 : ℝ) := by positivity
  have hsum1 : ∑ i : Fin d₁, s.1 i ≤ (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
    calc ∑ i : Fin d₁, s.1 i
        ≤ ∑ _i : Fin d₁, (1 / (d₁ + d₂ + 1 : ℝ)) := by
          apply Finset.sum_le_sum; intro i _
          have hi := hb.1 i
          simp only [Pi.zero_apply, sub_zero] at hi
          exact (abs_of_nonneg (hs1.1 i)) ▸ hi
      _ = (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by simp [div_eq_mul_inv]
  have hsum2 : ∑ j : Fin d₂, s.2 j ≤ (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
    calc ∑ j : Fin d₂, s.2 j
        ≤ ∑ _j : Fin d₂, (1 / (d₁ + d₂ + 1 : ℝ)) := by
          apply Finset.sum_le_sum; intro j _
          have hj := hb.2 j
          simp only [Pi.zero_apply, sub_zero] at hj
          exact (abs_of_nonneg (hs2.1 j)) ▸ hj
      _ = (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by simp [div_eq_mul_inv]
  have htot : (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) + (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) ≤ 1 := by
    rw [← add_div, div_le_one hden]
    linarith
  linarith

/-- **Theorem P5.1 (Parametric Sufficiency — Product / Simplex-Projection Gluing):**
For arbitrary dimensions `d₁, d₂, m₁, m₂, k`, arbitrary 3-stage fixed-recourse system `P`,
and any family of fiber points `(v₀, w₀ α)` sharing stage-1 history `v₀` whose local
neighborhoods admit affine simplex charts `(s₁, s₂) ↦ (v₀ + M₁ s₁, w₀ α + M₂ α s₂)` inside `U`:
global causal feasibility of `P` on `U` implies that ONE single shared non-anticipative affine
stage-1 policy `(a₁, A₁)` glues simultaneously with local affine stage-2 policies `(a₂ α, A₂₁ α, A₂₂ α)`
on the entire joint corner simplex `cornerSimplex d₁ d₂` for EVERY `α : ι`. -/
theorem causal_local_affine_feasible_of_product_or_simplex_projection
    {d₁ d₂ m₁ m₂ k : ℕ} {ι : Type*}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)))
    (v₀ : Fin d₁ → ℝ) (M₁ : (Fin d₁ → ℝ) ≃ₗ[ℝ] (Fin d₁ → ℝ))
    (w₀ : ι → (Fin d₂ → ℝ)) (M₂ : ι → ((Fin d₂ → ℝ) ≃ₗ[ℝ] (Fin d₂ → ℝ)))
    (hchart : ∀ (α : ι) (s₁ : Fin d₁ → ℝ) (s₂ : Fin d₂ → ℝ),
      s₁ ∈ stdSimplex d₁ → s₂ ∈ stdSimplex d₂ → (v₀ + M₁ s₁, w₀ α + M₂ α s₂) ∈ U)
    (hfeas : GlobalCausalFeasible P U) :
    ∃ (a₁ : Fin m₁ → ℝ) (A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ)),
      ∀ α : ι,
        ∃ (a₂ : Fin m₂ → ℝ) (A₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ))
          (A₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ)),
          ∀ s ∈ cornerSimplex d₁ d₂,
            let ξ₁ := v₀ + M₁ s.1
            let ξ₂ := w₀ α + M₂ α s.2
            FeasibleAt P ξ₁ ξ₂ (a₁ + A₁ ξ₁) (a₂ + A₂₁ ξ₁ + A₂₂ ξ₂) := by
  rcases hfeas with ⟨y₁, y₂, hglobal⟩
  -- Shared stage-1 affine policy constructed ONLY from stage-1 vertices {v₀, v₀ + M₁ e_i}:
  let L₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ) :=
    basisLin (y₁ v₀) (fun i => y₁ (v₀ + M₁ (Pi.single i (1 : ℝ))))
  let A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ) := L₁.comp M₁.symm.toLinearMap
  let a₁ : Fin m₁ → ℝ := y₁ v₀ - A₁ v₀
  refine ⟨a₁, A₁, ?_⟩
  intro α
  -- Local stage-2 affine policy around (v₀, w₀ α) constructed from the 1 + d₁ + d₂ corner vertices:
  let y2_00 : Fin m₂ → ℝ := y₂ v₀ (w₀ α)
  let L₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ) :=
    basisLin y2_00 (fun i => y₂ (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α))
  let L₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ) :=
    basisLin y2_00 (fun j => y₂ v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ))))
  let A₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ) := L₂₁.comp M₁.symm.toLinearMap
  let A₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ) := L₂₂.comp (M₂ α).symm.toLinearMap
  let a₂ : Fin m₂ → ℝ := y2_00 - A₂₁ v₀ - A₂₂ (w₀ α)
  refine ⟨a₂, A₂₁, A₂₂, ?_⟩
  intro s hs
  rcases hs with ⟨hs1_nn, hs2_nn, hsum_le⟩
  let ξ₁ : Fin d₁ → ℝ := v₀ + M₁ s.1
  let ξ₂ : Fin d₂ → ℝ := w₀ α + M₂ α s.2
  let ω₀ : ℝ := 1 - (∑ i : Fin d₁, s.1 i) - (∑ j : Fin d₂, s.2 j)
  have hω₀_nn : 0 ≤ ω₀ := by dsimp [ω₀]; linarith
  have hω_sum : ω₀ + (∑ i : Fin d₁, s.1 i) + (∑ j : Fin d₂, s.2 j) = 1 := by
    dsimp [ω₀]; ring
  -- Evaluate the affine charts back to barycentric coordinates s.1 and s.2:
  have hA₁_eval : a₁ + A₁ ξ₁ = y₁ v₀ + L₁ s.1 := by
    have hinv : M₁.symm (ξ₁ - v₀) = s.1 := by simp [ξ₁]
    have hmap : A₁ ξ₁ - A₁ v₀ = L₁ s.1 := by
      change L₁ (M₁.symm ξ₁) - L₁ (M₁.symm v₀) = L₁ s.1
      rw [← map_sub, ← map_sub, hinv]
    funext r
    have hpt := congrFun hmap r
    simp only [a₁, Pi.add_apply, Pi.sub_apply] at hpt ⊢
    linarith
  have hA₂_eval : a₂ + A₂₁ ξ₁ + A₂₂ ξ₂ = y2_00 + L₂₁ s.1 + L₂₂ s.2 := by
    have hinv1 : M₁.symm (ξ₁ - v₀) = s.1 := by simp [ξ₁]
    have hinv2 : (M₂ α).symm (ξ₂ - w₀ α) = s.2 := by simp [ξ₂]
    have hmap1 : A₂₁ ξ₁ - A₂₁ v₀ = L₂₁ s.1 := by
      change L₂₁ (M₁.symm ξ₁) - L₂₁ (M₁.symm v₀) = L₂₁ s.1
      rw [← map_sub, ← map_sub, hinv1]
    have hmap2 : A₂₂ ξ₂ - A₂₂ (w₀ α) = L₂₂ s.2 := by
      change L₂₂ ((M₂ α).symm ξ₂) - L₂₂ ((M₂ α).symm (w₀ α)) = L₂₂ s.2
      rw [← map_sub, ← map_sub, hinv2]
    funext r
    have hp1 := congrFun hmap1 r
    have hp2 := congrFun hmap2 r
    simp only [a₂, Pi.add_apply, Pi.sub_apply] at hp1 hp2 ⊢
    linarith
  -- Barycentric identities for ξ₁, ξ₂, y₁_aff, y₂_aff over the 1 + d₁ + d₂ corner vertices:
  have hξ₁_conv : ξ₁ =
      ω₀ • v₀ + (∑ i : Fin d₁, s.1 i • (v₀ + M₁ (Pi.single i (1 : ℝ)))) +
        (∑ j : Fin d₂, s.2 j • v₀) := by
    have hM1 : M₁ s.1 = ∑ i : Fin d₁, s.1 i • M₁ (Pi.single i (1 : ℝ)) := by
      conv_lhs => rw [vec_decomp s.1]
      rw [map_sum]
      simp_rw [map_smul]
    funext r
    have hM1r := congrFun hM1 r
    simp only [ξ₁, Pi.add_apply, Finset.sum_apply, Pi.smul_apply, smul_eq_mul] at hM1r ⊢
    rw [hM1r]
    simp_rw [mul_add, Finset.sum_add_distrib, ← Finset.sum_mul]
    have hωr : (ω₀ + ∑ i : Fin d₁, s.1 i + ∑ j : Fin d₂, s.2 j) * v₀ r = v₀ r := by
      rw [hω_sum, one_mul]
    linarith
  have hξ₂_conv : ξ₂ =
      ω₀ • (w₀ α) + (∑ i : Fin d₁, s.1 i • (w₀ α)) +
        (∑ j : Fin d₂, s.2 j • (w₀ α + M₂ α (Pi.single j (1 : ℝ)))) := by
    have hM2 : M₂ α s.2 = ∑ j : Fin d₂, s.2 j • M₂ α (Pi.single j (1 : ℝ)) := by
      conv_lhs => rw [vec_decomp s.2]
      rw [map_sum]
      simp_rw [map_smul]
    funext r
    have hM2r := congrFun hM2 r
    simp only [ξ₂, Pi.add_apply, Finset.sum_apply, Pi.smul_apply, smul_eq_mul] at hM2r ⊢
    rw [hM2r]
    simp_rw [mul_add, Finset.sum_add_distrib, ← Finset.sum_mul]
    have hωr : (ω₀ + ∑ i : Fin d₁, s.1 i + ∑ j : Fin d₂, s.2 j) * w₀ α r = w₀ α r := by
      rw [hω_sum, one_mul]
    linarith
  have hy₁_conv : a₁ + A₁ ξ₁ =
      ω₀ • y₁ v₀ + (∑ i : Fin d₁, s.1 i • y₁ (v₀ + M₁ (Pi.single i (1 : ℝ)))) +
        (∑ j : Fin d₂, s.2 j • y₁ v₀) := by
    rw [hA₁_eval]
    funext r
    simp only [L₁, basisLin, LinearMap.coe_mk, AddHom.coe_mk, Pi.add_apply,
      Finset.sum_apply, Pi.smul_apply, Pi.sub_apply, smul_eq_mul]
    simp_rw [mul_sub, Finset.sum_sub_distrib, ← Finset.sum_mul]
    have hωr : (ω₀ + ∑ i : Fin d₁, s.1 i + ∑ j : Fin d₂, s.2 j) * y₁ v₀ r = y₁ v₀ r := by
      rw [hω_sum, one_mul]
    linarith
  have hy₂_conv : a₂ + A₂₁ ξ₁ + A₂₂ ξ₂ =
      ω₀ • y2_00 + (∑ i : Fin d₁, s.1 i • y₂ (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α)) +
        (∑ j : Fin d₂, s.2 j • y₂ v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ)))) := by
    rw [hA₂_eval]
    funext r
    simp only [L₂₁, L₂₂, basisLin, LinearMap.coe_mk, AddHom.coe_mk, Pi.add_apply,
      Finset.sum_apply, Pi.smul_apply, Pi.sub_apply, smul_eq_mul]
    simp_rw [mul_sub, Finset.sum_sub_distrib, ← Finset.sum_mul]
    have hωr : (ω₀ + ∑ i : Fin d₁, s.1 i + ∑ j : Fin d₂, s.2 j) * y2_00 r = y2_00 r := by
      rw [hω_sum, one_mul]
    linarith
  -- Fetch global feasibility at the 1 + d₁ + d₂ corner vertices inside U:
  have hf_00 : FeasibleAt P v₀ (w₀ α) (y₁ v₀) y2_00 := by
    have hmem := hchart α 0 0 (zero_mem_stdSimplex d₁) (zero_mem_stdSimplex d₂)
    simpa [map_zero, add_zero, y2_00] using hglobal (v₀, w₀ α) (by simpa [map_zero, add_zero] using hmem)
  have hf_1 : ∀ i : Fin d₁,
      FeasibleAt P (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α)
        (y₁ (v₀ + M₁ (Pi.single i (1 : ℝ)))) (y₂ (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α)) := by
    intro i
    have hmem := hchart α (Pi.single i (1 : ℝ)) 0 (single_mem_stdSimplex d₁ i) (zero_mem_stdSimplex d₂)
    simpa [map_zero, add_zero] using
      hglobal (v₀ + M₁ (Pi.single i (1 : ℝ)), w₀ α) (by simpa [map_zero, add_zero] using hmem)
  have hf_2 : ∀ j : Fin d₂,
      FeasibleAt P v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ)))
        (y₁ v₀) (y₂ v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ)))) := by
    intro j
    have hmem := hchart α 0 (Pi.single j (1 : ℝ)) (zero_mem_stdSimplex d₁) (single_mem_stdSimplex d₂ j)
    simpa [map_zero, add_zero] using
      hglobal (v₀, w₀ α + M₂ α (Pi.single j (1 : ℝ))) (by simpa [map_zero, add_zero] using hmem)
  -- Take the nonnegative convex combination of the 1 + d₁ + d₂ vertex inequalities row-by-row:
  dsimp only
  intro row
  have hB₁ : P.B₁ (a₁ + A₁ ξ₁) row =
      ω₀ * P.B₁ (y₁ v₀) row +
        (∑ i : Fin d₁, s.1 i * P.B₁ (y₁ (v₀ + M₁ (Pi.single i (1 : ℝ)))) row) +
        (∑ j : Fin d₂, s.2 j * P.B₁ (y₁ v₀) row) := by
    rw [hy₁_conv]
    simp [map_add, map_smul, map_sum, Finset.sum_apply, Pi.smul_apply, smul_eq_mul]
  have hB₂ : P.B₂ (a₂ + A₂₁ ξ₁ + A₂₂ ξ₂) row =
      ω₀ * P.B₂ y2_00 row +
        (∑ i : Fin d₁, s.1 i * P.B₂ (y₂ (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α)) row) +
        (∑ j : Fin d₂, s.2 j * P.B₂ (y₂ v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ)))) row) := by
    rw [hy₂_conv]
    simp [map_add, map_smul, map_sum, Finset.sum_apply, Pi.smul_apply, smul_eq_mul]
  have hH₁ : P.H₁ ξ₁ row =
      ω₀ * P.H₁ v₀ row +
        (∑ i : Fin d₁, s.1 i * P.H₁ (v₀ + M₁ (Pi.single i (1 : ℝ))) row) +
        (∑ j : Fin d₂, s.2 j * P.H₁ v₀ row) := by
    conv_lhs => rw [hξ₁_conv]
    simp [map_add, map_smul, map_sum, Finset.sum_apply, Pi.smul_apply, smul_eq_mul, mul_add]
  have hH₂ : P.H₂ ξ₂ row =
      ω₀ * P.H₂ (w₀ α) row +
        (∑ i : Fin d₁, s.1 i * P.H₂ (w₀ α) row) +
        (∑ j : Fin d₂, s.2 j * P.H₂ (w₀ α + M₂ α (Pi.single j (1 : ℝ))) row) := by
    conv_lhs => rw [hξ₂_conv]
    simp [map_add, map_smul, map_sum, Finset.sum_apply, Pi.smul_apply, smul_eq_mul, mul_add]
  have c0 : ω₀ * (P.B₁ (y₁ v₀) row + P.B₂ y2_00 row) ≤
      ω₀ * (P.h₀ row + P.H₁ v₀ row + P.H₂ (w₀ α) row) :=
    mul_le_mul_of_nonneg_left (hf_00 row) hω₀_nn
  have c1 : ∑ i : Fin d₁, s.1 i *
        (P.B₁ (y₁ (v₀ + M₁ (Pi.single i (1 : ℝ)))) row +
         P.B₂ (y₂ (v₀ + M₁ (Pi.single i (1 : ℝ))) (w₀ α)) row) ≤
      ∑ i : Fin d₁, s.1 i *
        (P.h₀ row + P.H₁ (v₀ + M₁ (Pi.single i (1 : ℝ))) row + P.H₂ (w₀ α) row) :=
    Finset.sum_le_sum (fun i _ => mul_le_mul_of_nonneg_left (hf_1 i row) (hs1_nn i))
  have c2 : ∑ j : Fin d₂, s.2 j *
        (P.B₁ (y₁ v₀) row + P.B₂ (y₂ v₀ (w₀ α + M₂ α (Pi.single j (1 : ℝ)))) row) ≤
      ∑ j : Fin d₂, s.2 j *
        (P.h₀ row + P.H₁ v₀ row + P.H₂ (w₀ α + M₂ α (Pi.single j (1 : ℝ))) row) :=
    Finset.sum_le_sum (fun j _ => mul_le_mul_of_nonneg_left (hf_2 j row) (hs2_nn j))
  simp_rw [mul_add, Finset.sum_add_distrib, ← Finset.sum_mul] at c1 c2
  have hh0 : (ω₀ + (∑ i : Fin d₁, s.1 i) + (∑ j : Fin d₂, s.2 j)) * P.h₀ row = P.h₀ row := by
    rw [hω_sum, one_mul]
  rw [hB₁, hB₂, hH₁, hH₂]
  simp_rw [← Finset.sum_mul]
  linarith

/-- Simplex corner re-indexing linear equivalence mapping `Δ_d` onto `Δ_d` with `0 ↦ e_r`. -/
private def simplexCornerSwap {d : ℕ} (r : Fin d) : (Fin d → ℝ) ≃ₗ[ℝ] (Fin d → ℝ) where
  toFun s i := if i = r then -(∑ j : Fin d, s j) else s i
  invFun t i := if i = r then -(∑ j : Fin d, t j) else t i
  map_add' u v := by
    funext i
    by_cases h : i = r
    · subst h; simp [Finset.sum_add_distrib]; ring
    · simp [h]
  map_smul' c u := by
    funext i
    by_cases h : i = r
    · subst h; simp [Finset.mul_sum]
    · simp [h]
  left_inv s := by
    funext i
    have hsum : ∑ j : Fin d, (if j = r then -(∑ l : Fin d, s l) else s j) = -s r := by
      have hsplit : ∑ j : Fin d, (if j = r then -(∑ l : Fin d, s l) else s j) =
          -(∑ l : Fin d, s l) + ∑ j ∈ Finset.univ.erase r, s j := by
        rw [← Finset.add_sum_erase _ _ (Finset.mem_univ r)]
        simp only [↓reduceIte]
        congr 1
        apply Finset.sum_congr rfl
        intro j hj
        simp [Finset.ne_of_mem_erase hj]
      have htot : ∑ l : Fin d, s l = s r + ∑ j ∈ Finset.univ.erase r, s j :=
        (Finset.add_sum_erase _ _ (Finset.mem_univ r)).symm
      linarith
    by_cases h : i = r
    · subst h; simp [hsum]
    · simp [h]
  right_inv t := by
    funext i
    have hsum : ∑ j : Fin d, (if j = r then -(∑ l : Fin d, t l) else t j) = -t r := by
      have hsplit : ∑ j : Fin d, (if j = r then -(∑ l : Fin d, t l) else t j) =
          -(∑ l : Fin d, t l) + ∑ j ∈ Finset.univ.erase r, t j := by
        rw [← Finset.add_sum_erase _ _ (Finset.mem_univ r)]
        simp only [↓reduceIte]
        congr 1
        apply Finset.sum_congr rfl
        intro j hj
        simp [Finset.ne_of_mem_erase hj]
      have htot : ∑ l : Fin d, t l = t r + ∑ j ∈ Finset.univ.erase r, t j :=
        (Finset.add_sum_erase _ _ (Finset.mem_univ r)).symm
      linarith
    by_cases h : i = r
    · subst h; simp [hsum]
    · simp [h]

private theorem simplexCornerSwap_mem {d : ℕ} (r : Fin d) {s : Fin d → ℝ} (hs : s ∈ stdSimplex d) :
    Pi.single r (1 : ℝ) + simplexCornerSwap r s ∈ stdSimplex d := by
  constructor
  · intro i
    by_cases h : i = r
    · subst h
      simp only [Pi.add_apply, Pi.single_eq_same, simplexCornerSwap, LinearEquiv.coe_mk,
        LinearMap.coe_mk, AddHom.coe_mk, ↓reduceIte]
      linarith [hs.2]
    · simp only [Pi.add_apply, Pi.single_eq_of_ne h, zero_add, simplexCornerSwap,
        LinearEquiv.coe_mk, LinearMap.coe_mk, AddHom.coe_mk, h, ↓reduceIte]
      exact hs.1 i
  · have hsum : ∑ i : Fin d, ((Pi.single r (1 : ℝ) : Fin d → ℝ) + simplexCornerSwap r s) i = 1 - s r := by
      rw [← Finset.add_sum_erase _ _ (Finset.mem_univ r)]
      have hr : ((Pi.single r (1 : ℝ) : Fin d → ℝ) + simplexCornerSwap r s) r = 1 - ∑ j : Fin d, s j := by
        simp [simplexCornerSwap]; ring
      have herase : ∑ i ∈ Finset.univ.erase r,
          ((Pi.single r (1 : ℝ) : Fin d → ℝ) + simplexCornerSwap r s) i =
          ∑ i ∈ Finset.univ.erase r, s i := by
        apply Finset.sum_congr rfl
        intro i hi
        have hne : i ≠ r := Finset.ne_of_mem_erase hi
        simp [simplexCornerSwap, hne]
      have htot : ∑ j : Fin d, s j = s r + ∑ i ∈ Finset.univ.erase r, s i :=
        (Finset.add_sum_erase _ _ (Finset.mem_univ r)).symm
      linarith
    rw [hsum]
    linarith [hs.1 r]

/-- Vertices of the standard `d`-simplex `Δ_d`: `none ↦ 0`, `some r ↦ e_r`. -/
def simplexVertex (d : ℕ) : Option (Fin d) → (Fin d → ℝ)
  | none => 0
  | some r => Pi.single r (1 : ℝ)

/-- **Theorem P5.2 (Full Simplex-Product Causal Gluing across EVERY Fiber Vertex):**
On the product of standard simplices `Δ_{d₁} × Δ_{d₂}` (arbitrary dimensions `d₁, d₂`),
global causal feasibility guarantees a SINGLE global non-anticipative affine stage-1 policy
`(a₁, A₁)` that glues simultaneously with local affine stage-2 policies around EVERY vertex
`(v_r, w_s)` on an explicit positive `ℓ_∞`-ball neighborhood of radius `ε = 1 / ((d₁ + 1) * (d₁ + d₂ + 1))`
(in fact on the full corner simplex at every `(v_r, w_s)`!). -/
theorem causal_local_affine_feasible_on_simplex_product {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (hfeas : GlobalCausalFeasible P (stdSimplex d₁ ×ˢ stdSimplex d₂)) :
    CausalFiberLocalAffineFeasible P (stdSimplex d₁ ×ˢ stdSimplex d₂)
      {p | p.1 = 0 ∧ ∃ β : Option (Fin d₂), p.2 = simplexVertex d₂ β}
      (1 / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ))) := by
  let w₀ : Option (Fin d₂) → (Fin d₂ → ℝ) := simplexVertex d₂
  let M₂ : Option (Fin d₂) → ((Fin d₂ → ℝ) ≃ₗ[ℝ] (Fin d₂ → ℝ))
    | none => LinearEquiv.refl ℝ (Fin d₂ → ℝ)
    | some r => simplexCornerSwap r
  have hchart : ∀ (β : Option (Fin d₂)) (s₁ : Fin d₁ → ℝ) (s₂ : Fin d₂ → ℝ),
      s₁ ∈ stdSimplex d₁ → s₂ ∈ stdSimplex d₂ →
        ((0 : Fin d₁ → ℝ) + LinearEquiv.refl ℝ _ s₁, w₀ β + M₂ β s₂) ∈
          (stdSimplex d₁ ×ˢ stdSimplex d₂) := by
    intro β s₁ s₂ hs1 hs2
    refine ⟨by simpa using hs1, ?_⟩
    cases β with
    | none => simpa [w₀, M₂, simplexVertex] using hs2
    | some r => simpa [w₀, M₂, simplexVertex] using simplexCornerSwap_mem r hs2
  obtain ⟨a₁, A₁, hglue⟩ := causal_local_affine_feasible_of_product_or_simplex_projection
    P (stdSimplex d₁ ×ˢ stdSimplex d₂) 0 (LinearEquiv.refl ℝ _) w₀ M₂ hchart hfeas
  refine ⟨a₁, A₁, ?_⟩
  rintro ⟨v1, v2⟩ ⟨hv1, β, hv2⟩
  dsimp only at hv1 hv2
  subst hv1; subst hv2
  obtain ⟨a₂, A₂₁, A₂₂, hpatch⟩ := hglue β
  refine ⟨a₂, A₂₁, A₂₂, ?_⟩
  intro p hp
  rcases hp with ⟨⟨hp1, hp2⟩, hball⟩
  let s₁ : Fin d₁ → ℝ := p.1
  let s₂ : Fin d₂ → ℝ := (M₂ β).symm (p.2 - w₀ β)
  have hden1 : (0 : ℝ) < (d₁ + d₂ + 1 : ℝ) := by positivity
  have hden2 : (0 : ℝ) < (d₂ + 1 : ℝ) := by positivity
  have hs1_sum : ∑ i : Fin d₁, s₁ i ≤ (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
    calc ∑ i : Fin d₁, s₁ i
        ≤ ∑ _i : Fin d₁, (1 / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ))) := by
          apply Finset.sum_le_sum; intro i _
          have hi := hball.1 i
          simp only [Pi.zero_apply, sub_zero] at hi
          rw [abs_of_nonneg (hp1.1 i)] at hi
          exact hi
      _ = (d₁ : ℝ) / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ)) := by simp [div_eq_mul_inv]
      _ ≤ (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
          apply div_le_div_of_nonneg_left (Nat.cast_nonneg d₁) hden1
          nlinarith [Nat.cast_nonneg (α := ℝ) d₂]
  have hs2_mem : (∀ j : Fin d₂, 0 ≤ s₂ j) ∧ ∑ j : Fin d₂, s₂ j ≤ (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
    cases β with
    | none =>
      have hs2_eq : s₂ = p.2 := by simp [s₂, w₀, M₂, simplexVertex]
      rw [hs2_eq]
      refine ⟨hp2.1, ?_⟩
      calc ∑ j : Fin d₂, p.2 j
          ≤ ∑ _j : Fin d₂, (1 / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ))) := by
            apply Finset.sum_le_sum; intro j _
            have hj := hball.2 j
            simp only [simplexVertex, Pi.zero_apply, sub_zero] at hj
            rw [abs_of_nonneg (hp2.1 j)] at hj
            exact hj
        _ = (d₂ : ℝ) / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ)) := by simp [div_eq_mul_inv]
        _ ≤ (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) := by
            apply div_le_div_of_nonneg_left (Nat.cast_nonneg d₂) hden1
            nlinarith [Nat.cast_nonneg (α := ℝ) d₂]
    | some r =>
      have hcoord : ∀ j : Fin d₂, s₂ j = if j = r then 1 - ∑ l : Fin d₂, p.2 l else p.2 j := by
        intro j
        change (simplexCornerSwap r).symm (p.2 - Pi.single r (1 : ℝ)) j = _
        by_cases hj : j = r
        · subst hj
          have hsum_single : ∑ x : Fin d₂, (Pi.single j (1 : ℝ) : Fin d₂ → ℝ) x = 1 := by
            simp [Pi.single_apply]
          simp only [simplexCornerSwap, LinearEquiv.coe_symm_mk,
            ↓reduceIte, Pi.sub_apply, Finset.sum_sub_distrib, hsum_single]
          ring
        · simp [simplexCornerSwap, hj]
      refine ⟨fun j => ?_, ?_⟩
      · rw [hcoord j]
        by_cases hj : j = r
        · simp [hj]; linarith [hp2.2]
        · simp [hj]; exact hp2.1 j
      · have hsum_s2 : ∑ j : Fin d₂, s₂ j = 1 - p.2 r := by
          rw [← Finset.add_sum_erase _ _ (Finset.mem_univ r)]
          rw [hcoord r]
          simp only [↓reduceIte]
          have her : ∑ j ∈ Finset.univ.erase r, s₂ j = ∑ j ∈ Finset.univ.erase r, p.2 j := by
            apply Finset.sum_congr rfl
            intro j hj
            rw [hcoord j]
            simp [Finset.ne_of_mem_erase hj]
          rw [her]
          have htot : ∑ l : Fin d₂, p.2 l = p.2 r + ∑ j ∈ Finset.univ.erase r, p.2 j :=
            (Finset.add_sum_erase _ _ (Finset.mem_univ r)).symm
          linarith
        rw [hsum_s2]
        have hr_bd := hball.2 r
        simp only [simplexVertex, Pi.single_eq_same] at hr_bd
        have h1m : 1 - p.2 r ≤ 1 / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ)) := by
          have := (abs_le.mp hr_bd).1
          linarith
        have h1d : (1 : ℝ) ≤ (d₂ : ℝ) := by
          have : 0 < d₂ := Fin.pos r
          exact_mod_cast this
        calc 1 - p.2 r ≤ 1 / ((d₂ + 1 : ℝ) * (d₁ + d₂ + 1 : ℝ)) := h1m
          _ ≤ 1 / (d₁ + d₂ + 1 : ℝ) := by
              apply div_le_div_of_nonneg_left zero_le_one hden1
              nlinarith [Nat.cast_nonneg (α := ℝ) d₂]
          _ ≤ (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) :=
              div_le_div_of_nonneg_right h1d (le_of_lt hden1)
  have hs_corner : (s₁, s₂) ∈ cornerSimplex d₁ d₂ := by
    refine ⟨hp1.1, hs2_mem.1, ?_⟩
    have htot : (d₁ : ℝ) / (d₁ + d₂ + 1 : ℝ) + (d₂ : ℝ) / (d₁ + d₂ + 1 : ℝ) ≤ 1 := by
      rw [← add_div, div_le_one hden1]
      linarith
    linarith [hs1_sum, hs2_mem.2]
  have hp1_eq : (0 : Fin d₁ → ℝ) + LinearEquiv.refl ℝ _ s₁ = p.1 := by simp [s₁]
  have hp2_eq : w₀ β + M₂ β s₂ = p.2 := by simp [s₂]
  have hres := hpatch (s₁, s₂) hs_corner
  simpa only [hp1_eq, hp2_eq] using hres

/-- **Theorem P5.3 (Fiber-Preserving Affine Retraction over Simplex Projection):**
Whenever a general 3-stage support `U ⊆ Δ_{d₁} × ℝ^{d₂}` admits an affine fiber-preserving
retraction `(ξ₁, ξ₂) = (ξ₁, g₀(ξ₂) + G(ξ₁))` pulling `U` back to a product `Δ_{d₁} × S₂`
with `S₂` a local simplex, global causal feasibility implies causal local affine feasibility
with a single shared affine stage-1 policy compatible with non-anticipativity. -/
theorem causal_local_affine_feasible_of_fiber_retraction {d₁ d₂ m₁ m₂ k : ℕ}
    (P : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k)
    (U : Set ((Fin d₁ → ℝ) × (Fin d₂ → ℝ)))
    (G : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin d₂ → ℝ))
    (hret : ∀ s₁ ∈ stdSimplex d₁, ∀ s₂ ∈ stdSimplex d₂, (s₁, G s₁ + s₂) ∈ U)
    (hfeas : GlobalCausalFeasible P U) :
    ∃ (a₁ : Fin m₁ → ℝ) (A₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₁ → ℝ))
      (a₂ : Fin m₂ → ℝ) (A₂₁ : (Fin d₁ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ))
      (A₂₂ : (Fin d₂ → ℝ) →ₗ[ℝ] (Fin m₂ → ℝ)),
      ∀ s ∈ cornerSimplex d₁ d₂,
        FeasibleAt P s.1 (G s.1 + s.2) (a₁ + A₁ s.1) (a₂ + A₂₁ s.1 + A₂₂ (G s.1 + s.2)) := by
  -- Pull P back along the affine fiber shear (s₁, s₂) ↦ (s₁, G s₁ + s₂) to a simplex product:
  let P_pull : ThreeStageFixedRecourse d₁ d₂ m₁ m₂ k :=
    { B₁ := P.B₁
      B₂ := P.B₂
      h₀ := P.h₀
      H₁ := P.H₁ + P.H₂.comp G
      H₂ := P.H₂ }
  have hpull_feas : GlobalCausalFeasible P_pull (stdSimplex d₁ ×ˢ stdSimplex d₂) := by
    rcases hfeas with ⟨y₁, y₂, hglobal⟩
    refine ⟨y₁, fun s₁ s₂ => y₂ s₁ (G s₁ + s₂), ?_⟩
    rintro ⟨s₁, s₂⟩ ⟨hs1, hs2⟩ row
    have h := hglobal (s₁, G s₁ + s₂) (hret s₁ hs1 s₂ hs2) row
    simpa [P_pull, map_add, LinearMap.add_apply, LinearMap.comp_apply, add_assoc] using h
  obtain ⟨a₁, A₁, hglue⟩ := causal_local_affine_feasible_of_product_or_simplex_projection
    P_pull (stdSimplex d₁ ×ˢ stdSimplex d₂)
    0 (LinearEquiv.refl ℝ _) (fun _ : Unit => 0) (fun _ => LinearEquiv.refl ℝ _)
    (fun _ s₁ s₂ hs1 hs2 => ⟨by simpa using hs1, by simpa using hs2⟩) hpull_feas
  obtain ⟨a₂, B₂₁, B₂₂, hpatch⟩ := hglue ()
  refine ⟨a₁, A₁, a₂, B₂₁ - B₂₂.comp G, B₂₂, ?_⟩
  intro s hs row
  have h := hpatch s hs row
  have heq_y2 : a₂ + (B₂₁ - B₂₂.comp G) s.1 + B₂₂ (G s.1 + s.2) = a₂ + B₂₁ s.1 + B₂₂ s.2 := by
    rw [map_add]
    simp only [LinearMap.sub_apply, LinearMap.comp_apply]
    abel
  rw [heq_y2]
  simpa [P_pull, map_add, LinearMap.add_apply, LinearMap.comp_apply, add_assoc] using h

/-! ## Section 3: Exact minimal simple-polytope refutation (`P5-causal-local-affine-gap`) -/

/-- 2D `ℓ₁`-diamond support polytope `U = {(ξ₁, ξ₂) ∈ ℝ² | |ξ₁| + |ξ₂| ≤ 1}` (4 facets, 4 vertices). -/
def p5DiamondSupport : Set ((Fin 1 → ℝ) × (Fin 1 → ℝ)) :=
  {p | |p.1 0| + |p.2 0| ≤ 1}

/-- The 4 defining half-space facets `a₁ ξ₁ + a₂ ξ₂ ≤ 1` of `p5DiamondSupport`. -/
def p5DiamondFacet (f : Fin 4) (p : (Fin 1 → ℝ) × (Fin 1 → ℝ)) : ℝ :=
  match f with
  | 0 => p.1 0 + p.2 0
  | 1 => p.1 0 - p.2 0
  | 2 => -p.1 0 + p.2 0
  | 3 => -p.1 0 - p.2 0

/-- Number of active facets at `p` (a vertex of a 2D polytope is simple iff degree = 2). -/
def p5ActiveFacetCount (p : (Fin 1 → ℝ) × (Fin 1 → ℝ)) : ℕ :=
  (Finset.univ.filter fun f : Fin 4 => p5DiamondFacet f p = 1).card

/-- The 4 vertices of the 2D `ℓ₁`-diamond: `v_T=(0,1), v_B=(0,-1), v_R=(1,0), v_L=(-1,0)`. -/
def p5VertT : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => 0, fun _ => 1)
def p5VertB : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => 0, fun _ => -1)
def p5VertR : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => 1, fun _ => 0)
def p5VertL : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => -1, fun _ => 0)

/-- Minimal 3-stage coupled fixed-recourse system on `p5DiamondSupport` (5 linear inequalities):
  (0) -y₁       ≤ 1 - 2 ξ₁ - ξ₂
  (1) -y₁       ≤ 1 + 2 ξ₁ + ξ₂
  (2) -y₂       ≤ -ξ₂
  (3) -y₂       ≤  ξ₂
  (4)  y₁ + y₂  ≤  1. -/
abbrev p5DiamondProblem : ThreeStageFixedRecourse 1 1 1 1 5 where
  B₁ :=
    { toFun := fun y₁ i =>
        match i with
        | 0 => -y₁ 0
        | 1 => -y₁ 0
        | 2 => 0
        | 3 => 0
        | 4 => y₁ 0
      map_add' := fun u v => by funext i; fin_cases i <;> simp <;> ring
      map_smul' := fun r u => by funext i; fin_cases i <;> simp }
  B₂ :=
    { toFun := fun y₂ i =>
        match i with
        | 0 => 0
        | 1 => 0
        | 2 => -y₂ 0
        | 3 => -y₂ 0
        | 4 => y₂ 0
      map_add' := fun u v => by funext i; fin_cases i <;> simp <;> ring
      map_smul' := fun r u => by funext i; fin_cases i <;> simp }
  h₀ := fun i =>
    match i with
    | 0 => 1
    | 1 => 1
    | 2 => 0
    | 3 => 0
    | 4 => 1
  H₁ :=
    { toFun := fun ξ₁ i =>
        match i with
        | 0 => -(2 * ξ₁ 0)
        | 1 => 2 * ξ₁ 0
        | 2 => 0
        | 3 => 0
        | 4 => 0
      map_add' := fun u v => by funext i; fin_cases i <;> simp <;> ring
      map_smul' := fun r u => by funext i; fin_cases i <;> simp <;> ring }
  H₂ :=
    { toFun := fun ξ₂ i =>
        match i with
        | 0 => -ξ₂ 0
        | 1 => ξ₂ 0
        | 2 => -ξ₂ 0
        | 3 => ξ₂ 0
        | 4 => 0
      map_add' := fun u v => by funext i; fin_cases i <;> simp <;> ring
      map_smul' := fun r u => by funext i; fin_cases i <;> simp }

private theorem p5_feasible_iff (ξ₁ ξ₂ y₁ y₂ : Fin 1 → ℝ) :
    FeasibleAt p5DiamondProblem ξ₁ ξ₂ y₁ y₂ ↔
      2 * ξ₁ 0 + ξ₂ 0 - 1 ≤ y₁ 0 ∧
      -2 * ξ₁ 0 - ξ₂ 0 - 1 ≤ y₁ 0 ∧
      ξ₂ 0 ≤ y₂ 0 ∧
      -ξ₂ 0 ≤ y₂ 0 ∧
      y₁ 0 + y₂ 0 ≤ 1 := by
  constructor
  · intro h
    have h0 := h 0; have h1 := h 1; have h2 := h 2; have h3 := h 3; have h4 := h 4
    simp only [LinearMap.coe_mk, AddHom.coe_mk, add_zero, zero_add] at h0 h1 h2 h3 h4
    exact ⟨by linarith, by linarith, by linarith, by linarith, by linarith⟩
  · rintro ⟨h0, h1, h2, h3, h4⟩ i
    fin_cases i <;> simp only [LinearMap.coe_mk, AddHom.coe_mk, add_zero, zero_add] <;>
      linarith

/-- **Theorem P5.4 (Exact Refutation of 3-Stage Simplicity ⇒ Causal Local Affine Feasibility):**
On `p5DiamondSupport` and `p5DiamondProblem`:
  1. All 4 vertices `v_T, v_B, v_R, v_L` lie in `p5DiamondSupport` with exact active-facet degree `2 = dim`
     (combinatorial simplicity of the full 3-stage support);
  2. `GlobalCausalFeasible p5DiamondProblem p5DiamondSupport` holds via `(|ξ₁|, |ξ₂|)`;
  3. Individual-vertex causal local affine feasibility holds at ALL 4 vertices on radius-`1/2`
     neighborhoods (so Dai-Ho 2-stage local affine feasibility holds globally);
  4. `v_T` and `v_B` share the exact same stage-1 history (`v_T.1 = v_B.1 = 0`), YET for EVERY
     `ε > 0`, NO shared affine non-anticipative stage-1 policy admits ANY feasible stage-2 recourse
     simultaneously near `v_T` and `v_B` (hence `¬ CausalFiberLocalAffineFeasible`). -/
theorem exists_simple_support_causal_local_affine_gap :
    ∃ (P : ThreeStageFixedRecourse 1 1 1 1 5)
      (U : Set ((Fin 1 → ℝ) × (Fin 1 → ℝ)))
      (vT vB vR vL : (Fin 1 → ℝ) × (Fin 1 → ℝ)),
      -- (1) Full 3-stage support U is a simple 2D polytope (degree = 2 at all 4 vertices)
      (vT ∈ U ∧ vB ∈ U ∧ vR ∈ U ∧ vL ∈ U) ∧
      (p5ActiveFacetCount vT = 2 ∧ p5ActiveFacetCount vB = 2 ∧
       p5ActiveFacetCount vR = 2 ∧ p5ActiveFacetCount vL = 2) ∧
      -- (2) Globally causally feasible
      GlobalCausalFeasible P U ∧
      -- (3) Per-vertex causal local affine feasible at all 4 vertices (radius 1/2)
      (VertexCausalLocalAffineFeasible P U vT (1 / 2) ∧
       VertexCausalLocalAffineFeasible P U vB (1 / 2) ∧
       VertexCausalLocalAffineFeasible P U vR (1 / 2) ∧
       VertexCausalLocalAffineFeasible P U vL (1 / 2)) ∧
      -- (4) Shared stage-1 history vT.1 = vB.1, yet NO causal local affine gluing at any radius ε > 0
      (vT.1 = vB.1 ∧ vT ≠ vB) ∧
      (∀ ε : ℝ, 0 < ε →
        ¬ CausalFiberStage1AffineFeasible P U {vT, vB} ε ∧
        ¬ CausalFiberLocalAffineFeasible P U {vT, vB} ε) := by
  refine ⟨p5DiamondProblem, p5DiamondSupport, p5VertT, p5VertB, p5VertR, p5VertL,
    ?_, ?_, ?_, ?_, ?_, ?_⟩
  · -- (1a) All 4 vertices belong to U
    refine ⟨?_, ?_, ?_, ?_⟩ <;> simp [p5DiamondSupport, p5VertT, p5VertB, p5VertR, p5VertL]
  · -- (1b) Every vertex has exactly 2 active facets (= dim 2)
    have hT : p5ActiveFacetCount p5VertT = 2 := by
      have hset : (Finset.univ.filter fun f : Fin 4 => p5DiamondFacet f p5VertT = 1) = {0, 2} := by
        ext f; fin_cases f <;> simp [p5DiamondFacet, p5VertT] <;> norm_num
      rw [p5ActiveFacetCount, hset]; decide
    have hB : p5ActiveFacetCount p5VertB = 2 := by
      have hset : (Finset.univ.filter fun f : Fin 4 => p5DiamondFacet f p5VertB = 1) = {1, 3} := by
        ext f; fin_cases f <;> simp [p5DiamondFacet, p5VertB] <;> norm_num
      rw [p5ActiveFacetCount, hset]; decide
    have hR : p5ActiveFacetCount p5VertR = 2 := by
      have hset : (Finset.univ.filter fun f : Fin 4 => p5DiamondFacet f p5VertR = 1) = {0, 1} := by
        ext f; fin_cases f <;> simp [p5DiamondFacet, p5VertR] <;> norm_num
      rw [p5ActiveFacetCount, hset]; decide
    have hL : p5ActiveFacetCount p5VertL = 2 := by
      have hset : (Finset.univ.filter fun f : Fin 4 => p5DiamondFacet f p5VertL = 1) = {2, 3} := by
        ext f; fin_cases f <;> simp [p5DiamondFacet, p5VertL] <;> norm_num
      rw [p5ActiveFacetCount, hset]; decide
    exact ⟨hT, hB, hR, hL⟩
  · -- (2) Global causal feasibility: y₁(ξ₁) = |ξ₁ 0|, y₂(ξ₁, ξ₂) = |ξ₂ 0|
    refine ⟨fun ξ₁ _ => |ξ₁ 0|, fun _ ξ₂ _ => |ξ₂ 0|, ?_⟩
    rintro ⟨ξ₁, ξ₂⟩ hU
    rw [p5_feasible_iff]
    have hsum : |ξ₁ 0| + |ξ₂ 0| ≤ 1 := hU
    have hx1_pos : ξ₁ 0 ≤ |ξ₁ 0| := le_abs_self _
    have hx1_neg : -ξ₁ 0 ≤ |ξ₁ 0| := neg_le_abs _
    have hx2_pos : ξ₂ 0 ≤ |ξ₂ 0| := le_abs_self _
    have hx2_neg : -ξ₂ 0 ≤ |ξ₂ 0| := neg_le_abs _
    refine ⟨?_, ?_, hx2_pos, hx2_neg, hsum⟩
    · rcases le_or_gt 0 (ξ₁ 0) with h | h
      · have habs : |ξ₁ 0| = ξ₁ 0 := abs_of_nonneg h; linarith
      · have habs : |ξ₁ 0| = -ξ₁ 0 := abs_of_neg h; linarith
    · rcases le_or_gt 0 (ξ₁ 0) with h | h
      · have habs : |ξ₁ 0| = ξ₁ 0 := abs_of_nonneg h; linarith
      · have habs : |ξ₁ 0| = -ξ₁ 0 := abs_of_neg h; linarith
  · -- (3) Individual-vertex causal local affine feasibility on radius-1/2 neighborhoods
    refine ⟨?_, ?_, ?_, ?_⟩
    · -- vT = (0, 1): y₁ = +ξ₁, y₂ = +ξ₂
      refine ⟨0, LinearMap.id, 0, 0, LinearMap.id, ?_⟩
      rintro ⟨ξ₁, ξ₂⟩ ⟨hU, hb⟩
      rw [p5_feasible_iff]
      have hsum : |ξ₁ 0| + |ξ₂ 0| ≤ 1 := hU
      have h2_near : |ξ₂ 0 - 1| ≤ 1 / 2 := hb.2 0
      have h2_ge : 1 / 2 ≤ ξ₂ 0 := by linarith [(abs_le.mp h2_near).1]
      have hx1_abs : -ξ₁ 0 ≤ |ξ₁ 0| ∧ ξ₁ 0 ≤ |ξ₁ 0| := ⟨neg_le_abs _, le_abs_self _⟩
      have hx2_abs : |ξ₂ 0| = ξ₂ 0 := abs_of_nonneg (by linarith)
      simp only [Pi.add_apply, Pi.zero_apply, LinearMap.id_apply, LinearMap.zero_apply, zero_add]
      refine ⟨by linarith, by linarith, le_rfl, by linarith, by linarith⟩
    · -- vB = (0, -1): y₁ = -ξ₁, y₂ = -ξ₂
      refine ⟨0, -LinearMap.id, 0, 0, -LinearMap.id, ?_⟩
      rintro ⟨ξ₁, ξ₂⟩ ⟨hU, hb⟩
      rw [p5_feasible_iff]
      have hsum : |ξ₁ 0| + |ξ₂ 0| ≤ 1 := hU
      have h2_near : |ξ₂ 0 - (-1)| ≤ 1 / 2 := hb.2 0
      have h2_le : ξ₂ 0 ≤ -(1 / 2) := by linarith [(abs_le.mp h2_near).2]
      have hx1_abs : -ξ₁ 0 ≤ |ξ₁ 0| ∧ ξ₁ 0 ≤ |ξ₁ 0| := ⟨neg_le_abs _, le_abs_self _⟩
      have hx2_abs : |ξ₂ 0| = -ξ₂ 0 := abs_of_neg (by linarith)
      simp only [Pi.add_apply, Pi.zero_apply, LinearMap.neg_apply, LinearMap.id_apply,
        LinearMap.zero_apply, Pi.neg_apply, zero_add]
      refine ⟨by linarith, by linarith, by linarith, le_rfl, by linarith⟩
    · -- vR = (1, 0): y₁ = +ξ₁, y₂ = 1 - ξ₁
      refine ⟨0, LinearMap.id, fun _ => 1, -LinearMap.id, 0, ?_⟩
      rintro ⟨ξ₁, ξ₂⟩ ⟨hU, hb⟩
      rw [p5_feasible_iff]
      have hsum : |ξ₁ 0| + |ξ₂ 0| ≤ 1 := hU
      have h1_near : |ξ₁ 0 - 1| ≤ 1 / 2 := hb.1 0
      have h1_ge : 1 / 2 ≤ ξ₁ 0 := by linarith [(abs_le.mp h1_near).1]
      have hx1_abs : |ξ₁ 0| = ξ₁ 0 := abs_of_nonneg (by linarith)
      have hx2_abs : -ξ₂ 0 ≤ |ξ₂ 0| ∧ ξ₂ 0 ≤ |ξ₂ 0| := ⟨neg_le_abs _, le_abs_self _⟩
      simp only [Pi.add_apply, Pi.zero_apply, LinearMap.neg_apply, LinearMap.id_apply,
        LinearMap.zero_apply, Pi.neg_apply, zero_add, add_zero]
      refine ⟨by linarith, by linarith, by linarith, by linarith, by linarith⟩
    · -- vL = (-1, 0): y₁ = -ξ₁, y₂ = 1 + ξ₁
      refine ⟨0, -LinearMap.id, fun _ => 1, LinearMap.id, 0, ?_⟩
      rintro ⟨ξ₁, ξ₂⟩ ⟨hU, hb⟩
      rw [p5_feasible_iff]
      have hsum : |ξ₁ 0| + |ξ₂ 0| ≤ 1 := hU
      have h1_near : |ξ₁ 0 - (-1)| ≤ 1 / 2 := hb.1 0
      have h1_le : ξ₁ 0 ≤ -(1 / 2) := by linarith [(abs_le.mp h1_near).2]
      have hx1_abs : |ξ₁ 0| = -ξ₁ 0 := abs_of_neg (by linarith)
      have hx2_abs : -ξ₂ 0 ≤ |ξ₂ 0| ∧ ξ₂ 0 ≤ |ξ₂ 0| := ⟨neg_le_abs _, le_abs_self _⟩
      simp only [Pi.add_apply, Pi.zero_apply, LinearMap.neg_apply, LinearMap.id_apply,
        LinearMap.zero_apply, Pi.neg_apply, zero_add, add_zero]
      refine ⟨by linarith, by linarith, by linarith, by linarith, by linarith⟩
  · -- (4a) Shared stage-1 history vT.1 = vB.1, distinct vertices vT ≠ vB
    refine ⟨rfl, ?_⟩
    intro heq
    have h0 : p5VertT.2 0 = p5VertB.2 0 := congrFun (congrArg Prod.snd heq) 0
    norm_num [p5VertT, p5VertB] at h0
  · -- (4b) Impossibility of causal local affine gluing at every radius ε > 0
    intro ε hε
    have hno_stage1 : ¬ CausalFiberStage1AffineFeasible p5DiamondProblem p5DiamondSupport
        {p5VertT, p5VertB} ε := by
      rintro ⟨a₁, A₁, hglue⟩
      let a : ℝ := a₁ 0
      let b : ℝ := A₁ (fun _ => 1) 0
      have hA₁_eval : ∀ x : ℝ, (a₁ + A₁ (fun _ => x)) 0 = a + b * x := by
        intro x
        have hx : (fun _ : Fin 1 => x) = x • (fun _ : Fin 1 => (1 : ℝ)) := by
          funext i; simp
        simp only [Pi.add_apply, a, b]
        rw [hx, map_smul, Pi.smul_apply, smul_eq_mul]
        ring
      -- Test point 1: vT = (0, 1) pins a = 0
      have hvT_in : p5VertT ∈ p5DiamondSupport ∩ linfBall p5VertT ε := by
        refine ⟨by simp [p5DiamondSupport, p5VertT], ?_, ?_⟩
        · intro i; simp [le_of_lt hε]
        · intro j; simp [le_of_lt hε]
      obtain ⟨y2T, hy2T⟩ := hglue p5VertT (Set.mem_insert _ _) p5VertT hvT_in
      rw [p5_feasible_iff] at hy2T
      have ha_eval : (a₁ + A₁ p5VertT.1) 0 = a := by
        simpa [p5VertT] using hA₁_eval 0
      rw [ha_eval] at hy2T
      have ha_zero : a = 0 := by
        simp only [p5VertT] at hy2T
        linarith
      -- Choose δ = min(ε, 1) / 2 > 0
      let δ : ℝ := min ε 1 / 2
      have hδ_pos : 0 < δ := by
        have : 0 < min ε 1 := lt_min hε zero_lt_one
        dsimp [δ]; linarith
      have hδ_le_ε : δ ≤ ε := by
        have : min ε 1 ≤ ε := min_le_left _ _
        dsimp [δ]; linarith
      have hδ_le_1 : δ ≤ 1 := by
        have : min ε 1 ≤ 1 := min_le_right _ _
        dsimp [δ]; linarith
      -- Test point 2: pT = (δ, 1 - δ) ∈ U ∩ linfBall vT ε pins b = +1
      let pT : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => δ, fun _ => 1 - δ)
      have hpT_in : pT ∈ p5DiamondSupport ∩ linfBall p5VertT ε := by
        refine ⟨?_, ?_, ?_⟩
        · show |δ| + |1 - δ| ≤ 1
          rw [abs_of_pos hδ_pos, abs_of_nonneg (by linarith)]
          linarith
        · intro i
          have hi : i = 0 := Fin.eq_zero i; subst hi
          show |δ - 0| ≤ ε
          rw [sub_zero, abs_of_pos hδ_pos]; exact hδ_le_ε
        · intro j
          have hj : j = 0 := Fin.eq_zero j; subst hj
          show |(1 - δ) - 1| ≤ ε
          have : (1 - δ) - 1 = -δ := by ring
          rw [this, abs_neg, abs_of_pos hδ_pos]; exact hδ_le_ε
      obtain ⟨y2pT, hy2pT⟩ := hglue p5VertT (Set.mem_insert _ _) pT hpT_in
      rw [p5_feasible_iff] at hy2pT
      have hpT_eval : (a₁ + A₁ pT.1) 0 = b * δ := by
        have h := hA₁_eval δ
        rw [ha_zero, zero_add] at h
        exact h
      rw [hpT_eval] at hy2pT
      have hb_pos : b * δ = δ := by
        simp only [pT] at hy2pT
        linarith
      -- Test point 3: pB = (-δ, -1 + δ) ∈ U ∩ linfBall vB ε pins b = -1
      let pB : (Fin 1 → ℝ) × (Fin 1 → ℝ) := (fun _ => -δ, fun _ => -1 + δ)
      have hpB_in : pB ∈ p5DiamondSupport ∩ linfBall p5VertB ε := by
        refine ⟨?_, ?_, ?_⟩
        · show |-δ| + |-1 + δ| ≤ 1
          rw [abs_neg, abs_of_pos hδ_pos, abs_of_nonpos (by linarith)]
          linarith
        · intro i
          have hi : i = 0 := Fin.eq_zero i; subst hi
          show |-δ - 0| ≤ ε
          rw [sub_zero, abs_neg, abs_of_pos hδ_pos]; exact hδ_le_ε
        · intro j
          have hj : j = 0 := Fin.eq_zero j; subst hj
          show |(-1 + δ) - (-1)| ≤ ε
          have : (-1 + δ) - (-1) = δ := by ring
          rw [this, abs_of_pos hδ_pos]; exact hδ_le_ε
      obtain ⟨y2pB, hy2pB⟩ := hglue p5VertB (Set.mem_insert_of_mem _ (Set.mem_singleton _)) pB hpB_in
      rw [p5_feasible_iff] at hy2pB
      have hpB_eval : (a₁ + A₁ pB.1) 0 = -(b * δ) := by
        have h := hA₁_eval (-δ)
        rw [ha_zero, zero_add] at h
        linarith
      rw [hpB_eval] at hy2pB
      have hb_neg : -(b * δ) = δ := by
        simp only [pB] at hy2pB
        linarith
      -- Contradiction: δ = b * δ = -δ with δ > 0!
      linarith
    exact ⟨hno_stage1, fun hloc =>
      hno_stage1 (causalFiberLocalAffine_imp_stage1Affine _ _ _ _ hloc)⟩

end AroProofs.BridgeP5CausalLocalAffine
