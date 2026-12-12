import OPR14.Vectors

/-! Strong duality for the sole budget constraint, by an explicit
maximizing vector. The fractional last coordinate includes integral budgets. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

theorem support_equal {ι : Type} [Fintype ι] (z : ι → ℝ)
    {g : ℝ} (hg : 0 ≤ g) (hz : ∀ i, 0 ≤ z i) :
    ∃ θ ≥ (0:ℝ), ∃ δ : ι → ℝ, Box univ δ ∧ ∑ i, δ i ≤ g ∧
      g*θ + ∑ i, max 0 (z i - θ) = ∑ i, z i * δ i := by
  classical
  by_cases full : (Fintype.card ι:ℝ) ≤ g
  · refine ⟨0,le_rfl,fun _ => 1,fun _ _ => ⟨zero_le_one,le_rfl⟩,by simpa using full,?_⟩
    simp [max_eq_right (hz _)]
  let k := ⌊g⌋₊
  have lo : (k:ℝ) ≤ g := Nat.floor_le hg
  have hi : g < (k:ℝ)+1 := Nat.lt_floor_add_one g
  have small : k < (univ : Finset ι).card := by
    rw [card_univ]
    exact_mod_cast lo.trans_lt (lt_of_not_ge full)
  obtain ⟨S,c,_,size,head,tail⟩ := price_cut (R:=univ) (fun i => -z i) k small.le
  have rem : (univ \ S).Nonempty := by
    apply card_pos.mp
    rw [card_sdiff_of_subset (subset_univ _),size]
    omega
  obtain ⟨r,hr,top⟩ := (univ \ S).exists_max_image z rem
  have nr := (mem_sdiff.mp hr).2
  have hθ := tail r (mem_univ _) nr
  have pos : 0 ≤ g-k := sub_nonneg.mpr lo
  have one : g-k ≤ 1 := by linarith
  let δ (i : ι) := (if i ∈ S then (1:ℝ) else 0) + (if i = r then g-k else 0)
  refine ⟨z r,hz r,δ,?_,?_,?_⟩
  · intro i _
    by_cases e : i = r
    · subst i
      simp [δ,nr,pos,one]
    · by_cases h : i ∈ S <;> simp [δ,e,h]
  · simp only [δ,sum_add_distrib,sum_ite_mem,univ_inter,sum_const,nsmul_eq_mul,
      mul_one,size,sum_ite_eq',mem_univ,ite_true]
    linarith
  · have split (i : ι) :
        max 0 (z i-z r) = if i ∈ S then z i-z r else 0 := by
      by_cases h : i ∈ S
      · rw [ite_eq_left h,max_eq_right (by linarith [head i h] : 0 ≤ z i-z r)]
      · rw [ite_eq_right h,max_eq_left (sub_nonpos.mpr
          (top _ (mem_sdiff.mpr ⟨mem_univ i,h⟩)))]
    simp_rw [split]
    simp only [δ,mul_add,mul_ite,mul_one,mul_zero,sum_add_distrib,sum_ite_mem,
      univ_inter,sum_ite_eq',mem_univ,ite_true,sum_sub_distrib,sum_const,nsmul_eq_mul,size]
    ring

end
end OPR14
