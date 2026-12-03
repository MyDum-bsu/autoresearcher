import AroProofs.P6Model

/-! Translation to physical orders is not an invariance of the order floor. The
unrestricted lower bound needs causality and service only. The *upper* certificate
must additionally prove monotonicity of cumulative production in physical units. -/
namespace AroProofs.P6
noncomputable section
open Finset

def demand (lo : Path) (Δ : ℝ) (z : Path) : Path := fun k => lo k + Δ * z k

def RawFeasible (T G : ℕ) (lo : Path) (Δ : ℝ) (Q : Policy) : Prop :=
  Causal T Q ∧ (∀ w, Q 0 w = 0) ∧ ∀ z, Adm T G z → ∀ i < T,
    D (i+1) (demand lo Δ z) ≤ Q (i+1) (demand lo Δ z) ∧
    Q i (demand lo Δ z) ≤ Q (i+1) (demand lo Δ z)

def normalized (lo : Path) (Δ : ℝ) (Q : Policy) : Policy := fun n z =>
  (Q n (demand lo Δ z) - D n lo) / Δ

theorem demand_prefix (lo : Path) (Δ : ℝ) (z : Path) (n : ℕ) :
    D n (demand lo Δ z) = D n lo + Δ * D n z := by
  simp [D, demand, sum_add_distrib, mul_sum]

theorem normalized_covers {T G lo Δ Q} (hΔ : 0 < Δ) (hf : RawFeasible T G lo Δ Q) :
    Causal T (normalized lo Δ Q) ∧ Covers T G (normalized lo Δ Q) := by
  constructor
  · intro i hi z w hw
    unfold normalized
    rw [hf.1 i hi (demand lo Δ z) (demand lo Δ w) (fun k hk => by simp [demand, hw k hk])]
  · intro z hz i hi
    apply (le_div_iff₀ hΔ).2
    have h := (hf.2.2 z hz i hi).1
    rw [demand_prefix] at h
    linarith only [h, mul_comm Δ (D (i+1) z)]

theorem raw_cost_of_agreement {T : ℕ} {lo z : Path} {Δ c h : ℝ} {Q X : Policy}
    (he : ∀ n ≤ T, Q n (demand lo Δ z) = D n lo + Δ * X n z) :
    J T c h Q (demand lo Δ z) = c * D T lo + Δ * J T c h X z := by
  have hs : ∑ i ∈ range T, (Q (i+1) (demand lo Δ z) - D (i+1) (demand lo Δ z)) =
      Δ * ∑ i ∈ range T, (X (i+1) z - D (i+1) z) := by
    rw [mul_sum]
    apply sum_congr rfl
    intro i hi
    rw [he _ (mem_range.mp hi), demand_prefix]; ring
  unfold J
  rw [hs, he T le_rfl]; ring

theorem raw_cost_normalized {lo z : Path} {Δ : ℝ} (hΔ : 0 < Δ) (Q : Policy) (T : ℕ) (c h : ℝ) :
    J T c h Q (demand lo Δ z) = c * D T lo + Δ * J T c h (normalized lo Δ Q) z := by
  apply raw_cost_of_agreement
  intro n _
  unfold normalized
  field_simp [ne_of_gt hΔ]
  ring

theorem affine_causal (T : ℕ) (a : ℕ → ℝ) (A : ℕ → ℕ → ℝ) : Causal T (affine a A) := by
  intro i _ z w he
  apply sum_congr rfl
  intro r hr
  congr 1
  apply sum_congr rfl
  intro k hk
  rw [he k (by have := mem_range.mp hr; have := mem_range.mp hk; omega)]

end
end AroProofs.P6
