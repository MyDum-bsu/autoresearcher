import AroProofs.BridgeO2LiftedADR
import AroProofs.BridgeP7CausalLiftingO8

/-! A concrete growing dictionary for P7. The input is a stream of observed scalars
(vector observations can be flattened). At prefix length `j` retain the raw ADR
coordinates and the first `k` knots in each of `r` generator projections. No
vertices, sign cells or triangulations occur in the policy representation.
Nesting gives a value inequality, not exactness or convergence. -/
namespace AroProofs.P7GeneratorHierarchy
open BridgeFormalV2
noncomputable section

abbrev Feature (j r k : ℕ) := Fin j ⊕ (Fin r × Fin k)

structure Dictionary (d r : ℕ) where
  direction : (j : Fin (d+1)) → Fin r → Vec j.val →ₗ[ℝ] ℝ
  knot : Fin (d+1) → Fin r → ℕ → ℝ

variable {d r k k₂ m : ℕ}

/-- Each extra coordinate is zero on one closed half-space and affine on the other. -/
def phi (G : Dictionary d r) (k : ℕ) (j : Fin (d+1)) (x : Vec j.val) :
    Feature j.val r k → ℝ
  | .inl i => x i
  | .inr (a, b) => max 0 (G.direction j a x - G.knot j a b.val)

theorem feature_dimension_bound (j : Fin (d+1)) :
    Fintype.card (Feature j.val r k) = j.val + r*k ∧
    Fintype.card (Feature j.val r k) ≤ d + r*k := by
  simp [Feature, Nat.le_of_lt_succ j.isLt]

def observedPrefix (j : Fin (d+1)) (x : Vec d) : Vec j.val :=
  fun i => x (i.castLE (Nat.le_of_lt_succ j.isLt))

/-- An O2-style affine readout, with one map for each observable prefix. -/
structure Rule (d r k m : ℕ) where
  bias : Fin (d+1) → Vec m
  weight : (j : Fin (d+1)) → (Feature j.val r k → ℝ) →ₗ[ℝ] Vec m

def policy (G : Dictionary d r) (p : Rule d r k m) (x : Vec d) (j : Fin (d+1)) :=
  p.bias j + p.weight j (phi G k j (observedPrefix j x))

theorem lifted_policy_causal (G : Dictionary d r) (p : Rule d r k m)
    (x y : Vec d) (j : Fin (d+1)) (h : ∀ i : Fin d, i.val < j.val → x i = y i) :
    policy G p x j = policy G p y j := by
  have he : observedPrefix j x = observedPrefix j y := funext fun i => h _ i.isLt
  simp only [policy, he]

def restrictFeatures (h : k ≤ k₂) (j r : ℕ) :
    (Feature j r k₂ → ℝ) →ₗ[ℝ] (Feature j r k → ℝ) where
  toFun f := Sum.elim (fun i => f (.inl i)) (fun ab => f (.inr (ab.1, ab.2.castLE h)))
  map_add' _ _ := by funext i; cases i <;> rfl
  map_smul' _ _ := by funext i; cases i <;> rfl

theorem policy_embedding (G : Dictionary d r) (p : Rule d r k m) (h : k ≤ k₂) :
    ∃ q : Rule d r k₂ m, policy G q = policy G p := by
  refine ⟨⟨p.bias, fun j => (p.weight j).comp (restrictFeatures h j.val r)⟩, ?_⟩
  funext x j
  change p.bias j + p.weight j _ = p.bias j + p.weight j _
  congr 2
  funext i
  cases i <;> rfl

/-- Arbitrary path constraints and path cost may couple all decisions.
A single rule must satisfy the epigraph on the entire uncertainty set. -/
def levels (G : Dictionary d r) (k : ℕ) (Ξ : Set (Vec d))
    (ok : Vec d → Block (d+1) m → Prop) (cost : Vec d → Block (d+1) m → ℝ) : Set ℝ :=
  {η | ∃ p : Rule d r k m, ∀ x ∈ Ξ, ok x (policy G p x) ∧ cost x (policy G p x) ≤ η}

theorem worst_case_monotone (G : Dictionary d r) (Ξ : Set (Vec d))
    (ok : Vec d → Block (d+1) m → Prop) (cost : Vec d → Block (d+1) m → ℝ)
    (h : k ≤ k₂) (hne : (levels G k Ξ ok cost).Nonempty) (hb : BddBelow (levels G k₂ Ξ ok cost)) :
    sInf (levels G k₂ Ξ ok cost) ≤ sInf (levels G k Ξ ok cost) := by
  apply csInf_le_csInf hb hne
  rintro η ⟨p, hp⟩
  obtain ⟨q, hq⟩ := policy_embedding G p h
  exact ⟨q, by simpa only [hq] using hp⟩

end
end AroProofs.P7GeneratorHierarchy
