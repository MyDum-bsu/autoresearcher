import AroProofs.P6Model

namespace AroProofs.P6
noncomputable section
open Finset

/-- In raw demand units the newest observation has terminal coefficient `α`,
while all older observations have coefficient `α - 1`. -/
def bufferRawSlope (T : ℕ) (α : ℝ) (i k : ℕ) : ℝ :=
  if k < i then
    if i + 1 = T then (if k = i - 1 then α else α - 1)
    else (if k = i - 1 then 1 else 0)
  else 0

/-- Subtract the deterministic offsets of precisely the raw observations used. -/
def bufferRawIntercept (lo : Path) (Δ α : ℝ) (G T i : ℕ) : ℝ :=
  lo i + Δ * (if i = 0 then 1 else if i + 1 = T then (1 - α) * (G - 1 : ℝ) else 0)
    - ∑ k ∈ range i, bufferRawSlope T α i k * lo k

private theorem rawOrder (lo z : Path) (Δ α : ℝ) (G T i : ℕ) :
    bufferRawIntercept lo Δ α G T i +
      ∑ k ∈ range i, bufferRawSlope T α i k * (lo k + Δ * z k) =
    lo i + Δ * ((if i = 0 then 1 else if i + 1 = T then (1 - α) * (G - 1 : ℝ) else 0)
      + ∑ k ∈ range i, bufferRawSlope T α i k * z k) := by
  unfold bufferRawIntercept
  simp only [mul_add, sum_add_distrib, Finset.mul_sum]
  simp_rw [show ∀ a b : ℝ, a * (Δ * b) = Δ * (a * b) by intros; ring]
  ring

private theorem slopeSum (T m : ℕ) (α : ℝ) (z : Path) :
    (∑ k ∈ range (m+1), bufferRawSlope T α (m+1) k * z k) =
      if m+1+1 = T then (α - 1) * D m z + α * z m else z m := by
  rw [sum_range_succ]
  by_cases h : m+1+1 = T
  · simp only [ite_eq_left h, D, Finset.mul_sum]
    congr 1
    · apply sum_congr rfl
      intro k hk
      have hkm := mem_range.mp hk
      simp [bufferRawSlope, h, show k < m+1 by omega, Nat.ne_of_lt hkm]
    · simp [bufferRawSlope, h]
  · rw [ite_eq_right h]
    have hzero : (∑ k ∈ range m, bufferRawSlope T α (m+1) k * z k) = 0 := by
      apply sum_eq_zero
      intro k hk
      have hkm := mem_range.mp hk
      simp [bufferRawSlope, h, show k < m+1 by omega, Nat.ne_of_lt hkm]
    rw [hzero]
    simp [bufferRawSlope, h]

/-- Exact evaluation on the actual demand history, including the empty prefix. -/
theorem bufferRawAffine_eq (lo z : Path) (Δ α : ℝ) (G T : ℕ) (hT : 2 ≤ T)
    (n : ℕ) (hn : n ≤ T) :
    affine (bufferRawIntercept lo Δ α G T) (bufferRawSlope T α) n (fun k => lo k + Δ * z k) =
      D n lo + Δ * (if n = 0 then 0 else if n = T then
        (G : ℝ) + α * (D (T-1) z - (G : ℝ) + 1) else 1 + D (n-1) z) := by
  induction n with
  | zero => simp [affine, D]
  | succ i ih =>
    have prev := ih (by omega)
    unfold affine at prev ⊢
    rw [sum_range_succ, prev, rawOrder]
    have dstep (j : ℕ) (x : Path) : D (j+1) x = D j x + x j := sum_range_succ ..
    rw [dstep i lo]
    cases i with
    | zero => simp [show 1 ≠ T by omega, D]
    | succ m =>
      rw [slopeSum]
      have hprev : m+1 ≠ T := by omega
      by_cases hlast : m+1+1 = T
      · subst T
        simp [dstep]
        ring
      · simp [hprev, hlast, dstep]
        ring

/-- Previous-slot entries before the final row and all entries in the final row
suffice, even when special parameter choices cancel some coefficients. -/
theorem bufferRawSupport_le (T : ℕ) (hT : 2 ≤ T) (α : ℝ) :
    (support T (bufferRawSlope T α)).card ≤ 2*T - 3 := by
  let lag := (range (T-2)).image (fun k => (k+1,k))
  let last := (range (T-1)).image (fun k => (T-1,k))
  have sub : support T (bufferRawSlope T α) ⊆ lag ∪ last := by
    rintro ⟨i,k⟩ hp
    obtain ⟨hbox, hki, hnz⟩ := mem_filter.mp hp
    have hi := mem_range.mp (mem_product.mp hbox).1
    by_cases h : i+1 = T
    · apply mem_union_right
      exact mem_image.mpr ⟨k, mem_range.mpr (by omega), Prod.ext (by change T-1 = i; omega) rfl⟩
    · have hk : k = i-1 := by
        by_contra hn
        simp [bufferRawSlope, hki, h, hn] at hnz
      apply mem_union_left
      exact mem_image.mpr ⟨k, mem_range.mpr (by omega), Prod.ext (by change k+1 = i; omega) rfl⟩
  calc
    _ ≤ (lag ∪ last).card := card_le_card sub
    _ ≤ lag.card + last.card := card_union_le ..
    _ ≤ (T-2) + (T-1) := Nat.add_le_add (by simpa [lag] using
      (card_image_le (s := range (T-2)) (f := fun k => (k+1,k)))) (by simpa [last] using
      (card_image_le (s := range (T-1)) (f := fun k => (T-1,k))))
    _ = _ := by omega

#print axioms bufferRawAffine_eq
#print axioms bufferRawSupport_le

end
end AroProofs.P6
