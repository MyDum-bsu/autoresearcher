import AroProofs.P6Model

/-! Blind-column lower certificate and its sharp static endpoint for normalized stock. -/
namespace AroProofs.P6
noncomputable section
open Finset

/-- The number of blind unit demands that the budget can accommodate at date `n`. -/
def blindBound (G s n : ℕ) : ℕ := min G (max 1 (n - s))

private def pulse (K : Finset ℕ) : Path := fun k => if k ∈ K then 1 else 0

private theorem pulse_total {K : Finset ℕ} {n : ℕ} (hK : K ⊆ range n) :
    D n (pulse K) = K.card := by
  simp only [D, pulse, sum_boole, filter_mem_eq_of_subset hK]

/-- Although the certifying pulse depends on `i`, all lower bounds are on the same path. -/
theorem blind_column_lower {T G s : ℕ} {a : ℕ → ℝ} {A : ℕ → ℕ → ℝ}
    (hf : Feasible T G (affine a A)) (hs : (support T A).card ≤ s)
    {i : ℕ} (hi : i < T) :
    (blindBound G s (i+1) : ℝ) ≤ affine a A (i+1) 0 := by
  classical
  let rows := support (i+1) A
  let seen := rows.image Prod.snd
  let blind := range (i+1) \ seen
  have hrows : rows ⊆ support T A := by
    intro p hp
    simp only [rows, support, mem_filter, mem_product, mem_range] at hp ⊢
    exact ⟨⟨by omega, by omega⟩, hp.2⟩
  have hseen : seen.card ≤ s := card_image_le.trans ((card_le_card hrows).trans hs)
  have hlast : i ∈ blind := by
    refine mem_sdiff.mpr ⟨mem_range.mpr (by omega), ?_⟩
    rintro hiSeen
    obtain ⟨p, hp, he⟩ := mem_image.mp hiSeen
    simp only [rows, support, mem_filter, mem_product, mem_range] at hp
    change p.2 = i at he
    omega
  have hcount := le_card_sdiff seen (range (i+1))
  rw [card_range] at hcount
  change i+1 - seen.card ≤ blind.card at hcount
  have hpos := card_pos.mpr (show blind.Nonempty from ⟨_, hlast⟩)
  obtain ⟨K, hK, hk⟩ := exists_subset_card_eq
    (show blindBound G s (i+1) ≤ blind.card by unfold blindBound; omega)
  have hkRange : K ⊆ range (i+1) := fun _ hx => (mem_sdiff.mp (hK hx)).1
  have hadm : Adm T G (pulse K) := by
    constructor
    · intro k _
      by_cases h : k ∈ K <;> simp [pulse, h]
    · rw [pulse_total (hkRange.trans (range_mono (by omega))), hk]
      exact_mod_cast (min_le_left G (max 1 (i+1-s)))
  have heq : affine a A (i+1) (pulse K) = affine a A (i+1) 0 := by
    apply sum_congr rfl
    intro r hr
    apply congrArg (a r + ·)
    apply sum_congr rfl
    intro k hkr
    by_cases hA : A r k = 0
    · simp [hA]
    · have hp : (r,k) ∈ rows := by
        simp only [mem_range] at hr hkr
        simp only [rows, support, mem_filter, mem_product, mem_range]
        exact ⟨⟨hr, by omega⟩, hkr, hA⟩
      have hn : k ∉ K := fun h => (mem_sdiff.mp (hK h)).2 (mem_image_of_mem Prod.snd hp)
      simp [pulse, hn]
  have hcover := hf.2.1 _ hadm i hi
  rwa [pulse_total hkRange, hk, heq] at hcover

/-- Cost certificate obtained without exchanging a sum with a pathwise maximum. -/
theorem blind_zero_cost_lower {T G s : ℕ} {c h : ℝ} {a : ℕ → ℝ} {A : ℕ → ℕ → ℝ}
    (hT : 0 < T) (hc : 0 ≤ c) (hh : 0 ≤ h) (hf : Feasible T G (affine a A))
    (hs : (support T A).card ≤ s) :
    c * blindBound G s T + h * ∑ i ∈ range T, (blindBound G s (i+1) : ℝ) ≤
      J T c h (affine a A) 0 := by
  obtain ⟨t, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (Nat.ne_of_gt hT)
  simp only [J, D, Pi.zero_apply, sum_const_zero, sub_zero]
  exact add_le_add (mul_le_mul_of_nonneg_left (blind_column_lower hf hs (by omega)) hc)
    (mul_le_mul_of_nonneg_left (sum_le_sum fun i hi => blind_column_lower hf hs (mem_range.mp hi)) hh)

/-- Cumulative production for the policy that orders one in each of the first `G` slots. -/
def staticStock (G : ℕ) : Policy := fun n _ => (min n G : ℕ)

theorem staticStock_affine (G : ℕ) :
    staticStock G = affine (fun i => if i < G then 1 else 0) 0 := by
  funext n z
  induction n with
  | zero => simp [staticStock, affine]
  | succ n ih =>
    simp only [staticStock, affine, Pi.zero_apply, zero_mul, sum_const_zero, add_zero] at ih ⊢
    rw [sum_range_succ, ← ih]
    split_ifs with hn
    · have h1 : n+1 ≤ G := by omega
      simp [min_eq_left h1, min_eq_left hn.le]
    · have h1 : G ≤ n := by omega
      simp [min_eq_right h1, min_eq_right (show G ≤ n+1 by omega)]

theorem staticStock_support (T : ℕ) : support T 0 = ∅ := by simp [support]

theorem staticStock_feasible (T G : ℕ) : Feasible T G (staticStock G) := by
  refine ⟨fun _ _ _ _ _ => rfl, ?_, by simp [staticStock], ?_⟩
  · intro z hz i hi
    change D (i+1) z ≤ ((min (i+1) G : ℕ) : ℝ)
    rw [Nat.cast_min]
    apply le_min
    · calc D (i+1) z ≤ ∑ _k ∈ range (i+1), (1 : ℝ) :=
            sum_le_sum fun k hk => (hz.1 k (by have := mem_range.mp hk; omega)).2
           _ = _ := by simp
    · exact le_trans (sum_le_sum_of_subset_of_nonneg (range_mono (show i+1 ≤ T by omega))
        (fun k hk _ => (hz.1 k (mem_range.mp hk)).1)) hz.2
  · intro z _ i _
    unfold staticStock
    exact_mod_cast (min_le_min_right G (Nat.le_succ i))

/-- No demand attains the worst cost of the static rule. Its production is deterministic,
so only the holding-cost sign matters. -/
theorem staticStock_worst (T G : ℕ) (c h : ℝ) (hh : 0 ≤ h) :
    Worst T G c h (staticStock G)
      (c * (min T G : ℕ) + h * ∑ i ∈ range T, ((min (i+1) G : ℕ) : ℝ)) := by
  constructor
  · intro z hz
    unfold J staticStock
    apply add_le_add le_rfl
    apply mul_le_mul_of_nonneg_left _ hh
    apply sum_le_sum
    intro i hi
    apply sub_le_self
    exact sum_nonneg fun k hk => (hz.1 k (by have := mem_range.mp hi; have := mem_range.mp hk; omega)).1
  · exact ⟨0, by simp [Adm, D], by simp [J, staticStock, D]⟩

end
end AroProofs.P6
