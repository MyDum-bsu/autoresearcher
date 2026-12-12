import OPR14.Anchors

/-! Sharp additive bounds for the two near-equality constructions. The
slack in this file is measured relative to the integer threshold of H. -/
set_option autoImplicit false
namespace OPR14.Gap
noncomputable section
open Finset

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]
variable {O S : Finset ι} {A Q : Finset κ} {h d r : ι → ℝ} {M g L z : ℝ} {P : ℕ}

def Holds (O S : Finset ι) (A Q : Finset κ) (h d : ι → ℝ) (g M L : ℝ) (P : ℕ) (z : ℝ) :=
    First O S A Q g (L-1) (M*g+L*P-(∑ i ∈ O, h i)+z) (P+A.card)
      (fun i => L-h i*d i) (fun i => M*d i) (fun _ => 0) (fun _ => M)

theorem necessary (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (hq : Q ⊆ A) (win : Holds O S A Q h d g M L P z) :
    (∑ i ∈ S, (h i-1)) + Q.card * (L-1-M) ≤ z := by
  have bounds (i) (hi : i ∈ O \ S) : 0 ≤ h i + 0*r i ∧ h i + 0*r i ≤ 3 := by
    have := data.flags i (mem_sdiff.mp hi).1
    constructor <;> linarith
  simpa only [zero_mul,zero_add] using attack_bound data hs hq win 0
    (by linarith [data.level]) bounds

theorem nonnegative (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (hq : Q ⊆ A) (win : Holds O S A Q h d g M L P z) : 0 ≤ z := by
  refine le_trans (add_nonneg ?_ ?_) (necessary data hs hq win)
  · exact sum_nonneg fun i hi => sub_nonneg.mpr (data.flags i (hs hi)).1
  · exact mul_nonneg (Nat.cast_nonneg _) (by linarith [data.level])

/-- A surplus of Δ in reciprocal mass can be removed at its cheapest
remaining discount t, if one minimizing coordinate can absorb it. -/
theorem policy_value (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (opt : ∀ i ∈ S, h i = 1)
    {j : ι} (hj : j ∈ O \ S) {t Δ : ℝ}
    (price : h j * d j = t) (room : M ≤ L-t)
    (cheapest : ∀ i ∈ O \ S, 0 ≤ h i - t*r i)
    (cut : 0 ≤ Δ ∧ Δ ≤ r j)
    (mass : (∑ i ∈ O \ S, r i) = (P:ℝ) - S.card + Δ) :
    Holds O S A ∅ h d g M L P z ↔ t*Δ ≤ z := by
  let R := O \ S
  have sub : R ⊆ O := sdiff_subset
  have hM : 0 ≤ M := by linarith [data.scale]
  have hd : 0 ≤ d j := by
    have hr := data.reciprocals j (sub hj)
    by_contra! hn
    linarith [mul_nonpos_of_nonpos_of_nonneg hn.le hr.1]
  have ht : 0 ≤ t := price ▸ mul_nonneg (by linarith [(data.flags j (sub hj)).1]) hd
  have hopt : (∑ i ∈ S, h i) = (S.card : ℝ) := by
    calc
      _ = ∑ _i ∈ S, (1:ℝ) := sum_congr rfl opt
      _ = _ := by simp
  constructor
  · intro win
    have feasible (i) (hi : i ∈ R) : 0 ≤ h i + -t*r i ∧ h i + -t*r i ≤ 3 := by
      rw [neg_mul,← sub_eq_add_neg]
      have lt1 := (data.flags i (sub hi)).2
      have lt2 := mul_nonneg ht (data.reciprocals i (sub hi)).1
      exact ⟨cheapest i hi, by linarith⟩
    have le := attack_bound data hs (empty_subset A) win (-t) (by linarith) feasible
    rw [mass,sum_sub_distrib,hopt,sum_const,nsmul_eq_mul,card_empty,Nat.cast_zero] at le
    linarith
  · intro bound δ α scenario
    obtain ⟨hδ,_,budget⟩ := scenario
    let y := fun i => r i - if i = j then Δ else 0
    have hy : Box R y := by
      intro i hi
      have hr := data.reciprocals i (sub hi)
      by_cases he : i = j
      · subst i
        simp only [y,ite_true]
        exact ⟨sub_nonneg.mpr cut.2,by linarith [cut.1,hr.2.1]⟩
      · simpa only [y,ite_eq_right he,sub_zero] using And.intro hr.1 hr.2.1
    have ysum : (∑ i ∈ R, y i) = (P:ℝ) - S.card := by
      dsimp only [y,R]
      rw [sum_sub_distrib,sum_ite_eq',ite_eq_left hj,mass,add_sub_cancel_right]
    have hsP : S.card ≤ P := by
      have good : 0 ≤ (P:ℝ) - S.card := ysum ▸ sum_nonneg fun i hi => (hy i hi).1
      exact_mod_cast sub_nonneg.mp good
    let f := fun i => L-h i*d i + M*d i*δ i
    have residual : (∑ i ∈ R, y i) = ((P-S.card:ℕ):ℝ) := by rwa [Nat.cast_sub hsP]
    obtain ⟨T,hT,ct,comp⟩ := round_purchase f _ residual hy
    have val : (∑ i ∈ R, f i*r i) =
        L * (∑ i ∈ R, r i) - (∑ i ∈ R, h i) + M * ∑ i ∈ R, δ i := by
      rw [mul_sum,mul_sum,← sum_sub_distrib,← sum_add_distrib]
      refine sum_congr rfl fun i hi => ?_
      have inv := (data.reciprocals i (sub hi)).2.2
      dsimp [f]
      linear_combination (M*δ i-h i) * inv
    have corr : (∑ i ∈ R, f i*y i) = (∑ i ∈ R, f i*r i) - f j*Δ := by
      simp only [y,mul_sub,mul_ite,mul_zero,sum_sub_distrib,sum_ite_eq',ite_eq_left (show j ∈ R from hj)]
    have lower : L-t ≤ f j := by
      dsimp [f]
      rw [price]
      exact le_add_of_nonneg_right (mul_nonneg (mul_nonneg hM hd) (hδ j (sub hj)).1)
    have splitH : (∑ i ∈ R, h i) + S.card = ∑ i ∈ O, h i := by
      rw [← hopt]
      exact sum_sdiff hs
    have hsub : (∑ i ∈ R, δ i) ≤ ∑ i ∈ O, δ i :=
      sum_le_sum_of_subset_of_nonneg sub (fun i hi _ => (hδ i hi).1)
    have scaled := mul_le_mul_of_nonneg_left
      (show (∑ i ∈ R, δ i) + (∑ j ∈ A, α j) ≤ g by linarith) hM
    refine ⟨T,A,hT,by simp,by simp only [card_empty]; omega,?_⟩
    simp only [card_empty,Nat.cast_zero,add_zero,zero_add,← mul_sum]
    rw [corr,val] at comp
    change (∑ i ∈ R, r i) = _ at mass
    rw [mass] at comp
    have correction := mul_le_mul_of_nonneg_right lower cut.1
    dsimp only [f] at comp correction
    linarith

end
end OPR14.Gap
