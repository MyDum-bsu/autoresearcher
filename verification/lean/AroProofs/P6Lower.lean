import AroProofs.P6Model

namespace AroProofs.P6
noncomputable section
open Finset

/-- With one unit of budget left, the current order must cover a unit demand:
complete the observed prefix with a one and then zeros. -/
private theorem prefix_unit {T G i : ℕ} {X : Policy} {z : Path}
    (ca : Causal T X) (cv : Covers T G X) (hi : i < T)
    (box : ∀ k < i, 0 ≤ z k ∧ z k ≤ 1) (room : D i z + 1 ≤ G) :
    D i z + 1 ≤ X (i+1) z := by
  let w : Path := fun k => if k < i then z k else if k = i then 1 else 0
  have eqp : ∀ k < i, z k = w k := fun k hk => by simp [w, hk]
  have ds : D (i+1) w = D i z + 1 := by
    simp only [D, sum_range_succ]
    rw [sum_congr rfl (fun k hk => (eqp k (mem_range.mp hk)).symm)]
    simp [w]
  have dt : D (i+1) w = D T w := by
    apply sum_subset (range_mono hi)
    intro k _ hk
    have hki : i < k := by simpa [Nat.succ_le_iff] using hk
    simp [w, not_lt.mpr hki.le, ne_of_gt hki]
  have aw : Adm T G w := by
    refine ⟨?_, dt ▸ ds ▸ room⟩
    intro k _
    by_cases hk : k < i
    · simpa [w, hk] using box k hk
    · by_cases he : k = i <;> simp [w, hk, he]
  rw [ca i hi z w eqp, ← ds]
  exact cv w aw i hi

/-- Place `m` ones immediately before the last slot. Its cumulative demand
is `q`, so every slot (including the last) can still be tested with a one. -/
private theorem late_lower {T G m : ℕ} {c h : ℝ} {X : Policy}
    (hm : m < G) (hGT : G ≤ T) (hc : 0 ≤ c) (hh : 0 ≤ h)
    (ca : Causal T X) (cv : Covers T G X) :
    ∃ z, Adm T G z ∧ c * ((m : ℝ) + 1) + h * ((T : ℝ) - m) ≤ J T c h X z := by
  let q (i : ℕ) := min m (i - (T - 1 - m))
  let z : Path := fun i => (q (i+1) : ℝ) - q i
  have dz (n : ℕ) : D n z = (q n : ℝ) := by
    induction n with
    | zero => simp [D, q]
    | succ n ih => rw [D, sum_range_succ, ← D, ih]; dsimp [z]; ring
  have box (i : ℕ) : 0 ≤ z i ∧ z i ≤ 1 := by
    have h₁ : q i ≤ q (i+1) := by dsimp [q]; omega
    have h₂ : q (i+1) ≤ q i + 1 := by dsimp [q]; omega
    dsimp [z]
    constructor
    · exact sub_nonneg.mpr (by exact_mod_cast h₁)
    · apply sub_le_iff_le_add.mpr
      rw [add_comm (1 : ℝ)]; exact_mod_cast h₂
  have room (i : ℕ) : D i z + 1 ≤ G := by
    rw [dz]; exact_mod_cast (show q i + 1 ≤ G by dsimp [q]; omega)
  have prod_le (i : ℕ) (hi : i < T) := prefix_unit ca cv hi (fun k _ => box k) (room i)
  have endq : q (T-1) = m := by dsimp [q]; omega
  have endT : T - 1 + 1 = T := by omega
  have terminal := prod_le (T-1) (by omega)
  rw [dz, endq, endT] at terminal
  have total : D T z = (m : ℝ) := by rw [dz]; congr 1; dsimp [q]; omega
  refine ⟨z, ⟨fun k _ => box k, total ▸ (by exact_mod_cast hm.le)⟩, ?_⟩
  have inv : ∑ i ∈ range T, (1 - z i) ≤ ∑ i ∈ range T, (X (i+1) z - D (i+1) z) := by
    apply sum_le_sum
    intro i hi
    have hp := prod_le i (mem_range.mp hi)
    rw [D, sum_range_succ, ← D]; linarith
  rw [sum_sub_distrib, show (∑ i ∈ range T, z i) = (m : ℝ) from total] at inv
  simp only [sum_const, card_range, nsmul_eq_mul, mul_one] at inv
  exact add_le_add (mul_le_mul_of_nonneg_left terminal hc) (mul_le_mul_of_nonneg_left inv hh)

/-- Universal adaptive lower witness. Coverage and causality suffice: no
assumption about the sign of normalized production increments is needed. -/
theorem adaptive_lower {T G : ℕ} {c h : ℝ} {X : Policy}
    (hG : 1 ≤ G) (hGT : G ≤ T) (hc : 0 ≤ c) (hh : 0 ≤ h)
    (ca : Causal T X) (cv : Covers T G X) :
    ∃ z, Adm T G z ∧ c + h * T + max 0 (c-h) * ((G : ℝ)-1) ≤ J T c h X z := by
  by_cases le : c ≤ h
  · simpa [max_eq_left (sub_nonpos.mpr le)] using
      (late_lower (m := 0) (by omega) hGT hc hh ca cv)
  · obtain ⟨z, az, hz⟩ := late_lower (m := G-1) (by omega) hGT hc hh ca cv
    refine ⟨z, az, ?_⟩
    rw [Nat.cast_sub hG, Nat.cast_one] at hz
    rw [max_eq_right (sub_nonneg.mpr (le_of_not_ge le))]; linarith

end
end AroProofs.P6
