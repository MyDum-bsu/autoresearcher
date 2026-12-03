import AroProofs.P6Model

/-! Terminal-buffer certificate in normalized cumulative coordinates. Only the raw
orders, not necessarily the normalized increments, must be nonnegative. -/
namespace AroProofs.P6
noncomputable section
open Finset

def buffered (T G : ℕ) (α : ℝ) : Policy := fun n z =>
  if n = 0 then 0 else if n = T then (G : ℝ) + α * (D (T-1) z - (G : ℝ) + 1)
  else 1 + D (n-1) z

private theorem demand_succ (i : ℕ) (z : Path) : D (i+1) z = D i z + z i := by
  simp [D, sum_range_succ]

theorem buffered_zero (T G : ℕ) (α : ℝ) (z : Path) : buffered T G α 0 z = 0 := by
  simp [buffered]

private theorem before {T i : ℕ} (hi : i+1 < T) (G : ℕ) (α : ℝ) (z : Path) :
    buffered T G α (i+1) z = 1 + D i z := by
  simp [buffered, ne_of_lt hi]

private theorem terminal (i G : ℕ) (α : ℝ) (z : Path) :
    buffered (i+1) G α (i+1) z = G + α * (D i z - G + 1) := by
  simp [buffered]

theorem buffered_causal (T G : ℕ) (α : ℝ) : Causal T (buffered T G α) := by
  intro i hi z w heq
  have hd : D i z = D i w := sum_congr rfl fun k hk => heq k (mem_range.mp hk)
  rcases lt_or_eq_of_le (Nat.succ_le_of_lt hi) with h | rfl
  · rw [before h, before h, hd]
  · rw [terminal, terminal, hd]

theorem buffered_covers {T G : ℕ} {α : ℝ} (ha : 0 ≤ α) (hb : α ≤ 1) :
    Covers T G (buffered T G α) := by
  intro z hz i hi
  have hlag : D (i+1) z ≤ 1 + D i z := by
    rw [demand_succ]; linarith [(hz.1 i hi).2]
  rcases lt_or_eq_of_le (Nat.succ_le_of_lt hi) with h | rfl
  · rwa [before h]
  · rw [terminal]
    -- The terminal level is a convex combination of two coverage bounds.
    nlinarith [mul_nonneg ha (sub_nonneg.mpr hlag),
      mul_nonneg (sub_nonneg.mpr hb) (sub_nonneg.mpr hz.2)]

theorem buffered_inc_before {T G i : ℕ} {α : ℝ} {z : Path} (hz : Adm T G z)
    (hi : i+1 < T) : 0 ≤ buffered T G α (i+1) z - buffered T G α i z := by
  rw [before hi]
  cases i with
  | zero => simp [buffered_zero, D]
  | succ k =>
    rw [before (i := k) (by omega), demand_succ]
    linarith [(hz.1 k (by omega)).1]

theorem buffered_inc_terminal {T G i : ℕ} {α : ℝ} {z : Path} (hT : 2 ≤ T)
    (hz : Adm T G z) (ha : 0 ≤ α) (hb : α ≤ 1) (hi : i+1 = T) :
    -(1-α) ≤ buffered T G α (i+1) z - buffered T G α i z := by
  subst T
  obtain ⟨k, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (show i ≠ 0 by omega)
  rw [terminal, before (i := k) (by omega), demand_succ]
  have hbudget := hz.2
  rw [demand_succ, demand_succ] at hbudget
  have hk := (hz.1 k (by omega)).1
  have hlast := (hz.1 (k+1) (by omega)).1
  have hprefix : D k z ≤ G := by linarith
  nlinarith [mul_nonneg (sub_nonneg.mpr hb) (sub_nonneg.mpr hprefix), mul_nonneg ha hk]

/-- Translating each normalized increment by its deterministic demand yields a
nonnegative raw order, including at the possibly decreasing terminal step. -/
theorem buffered_raw_nonneg {T G : ℕ} {α Δ : ℝ} {lo z : Path} (hT : 2 ≤ T)
    (hz : Adm T G z) (ha : 0 ≤ α) (hb : α ≤ 1) (hΔ : 0 ≤ Δ)
    (hlo : ∀ i < T, 0 ≤ lo i) (hbuffer : Δ * (1-α) ≤ lo (T-1))
    (i : ℕ) (hi : i < T) :
    0 ≤ lo i + Δ * (buffered T G α (i+1) z - buffered T G α i z) := by
  rcases lt_or_eq_of_le (Nat.succ_le_of_lt hi) with h | h
  · exact add_nonneg (hlo i hi) (mul_nonneg hΔ (buffered_inc_before hz h))
  · have ht := mul_le_mul_of_nonneg_left (buffered_inc_terminal hT hz ha hb h) hΔ
    rw [show T-1 = i by omega] at hbuffer
    linarith only [ht, hbuffer]

/-- Pathwise cancellation: admissibility is not needed for the cost identity. -/
theorem buffered_cost_of_balance {T G : ℕ} {c h α : ℝ} (hT : 0 < T)
    (hα : (c+h)*α = 2*h) (z : Path) :
    J T c h (buffered T G α) z = c*G + h*((T : ℝ)-G+1) - h*z (T-1) := by
  obtain ⟨n, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (Nat.ne_of_gt hT)
  have hsum : (∑ i ∈ range n, (buffered (n+1) G α (i+1) z - D (i+1) z)) = n - D n z := by
    calc
      _ = ∑ i ∈ range n, (1 - z i) := by
        apply sum_congr rfl
        intro i hi
        rw [before (by have := mem_range.mp hi; omega), demand_succ]
        ring
      _ = _ := by simp [sum_sub_distrib, D]
  rw [J, sum_range_succ, hsum, terminal, demand_succ]
  simp only [Nat.cast_succ, Nat.add_one_sub_one]
  linarith only [congrArg (fun t : ℝ => (D n z - (G : ℝ) + 1) * t) hα]

theorem buffered_cost {T G : ℕ} {c h : ℝ} (hT : 0 < T) (hh : 0 < h) (hc : h ≤ c)
    (z : Path) : J T c h (buffered T G (2*h/(c+h))) z =
      c*G + h*((T : ℝ)-G+1) - h*z (T-1) := by
  apply buffered_cost_of_balance hT
  field_simp [show c+h ≠ 0 by linarith]

end
end AroProofs.P6
