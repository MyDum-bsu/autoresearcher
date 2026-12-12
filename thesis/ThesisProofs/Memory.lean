import Mathlib.Basic.Real.Basic
import Mathlib.Tactic.FieldSimp
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.Positivity
import Mathlib.Tactic.Ring
import Mathlib.Data.Fintype.Pigeonhole

/-! A terminal controller can use the clock and one of n messages. Any
sequence of clock-dependent recodings factors through its terminal message.
The lower bound even allows arbitrary (possibly discontinuous) encoders. -/
namespace ThesisProofs.Memory
noncomputable section

def finiteLevels (n T : ℕ) (a δ : ℝ) : Set ℝ :=
  {η | ∃ (code : ℝ → Fin n) (read : Fin n → ℝ),
    ∀ θ, |θ| ≤ a → ∀ w, |w| ≤ δ → |(T : ℝ) * θ + w - read (code θ)| ≤ η}

def fullLevels (T : ℕ) (a δ : ℝ) : Set ℝ :=
  {η | ∃ u : ℝ → ℝ, ∀ θ, |θ| ≤ a → ∀ w, |w| ≤ δ → |(T : ℝ) * θ + w - u θ| ≤ η}

/-- The midpoint decoder covers the closed interval, including both endpoints. -/
private theorem midpoint (n : ℕ) (hn : 0 < n) (l r x : ℝ)
    (hl : l ≤ x) (hu : x ≤ l + 2 * n * r) :
    ∃ i : Fin n, |x - (l + (2 * (i.val : ℝ) + 1) * r)| ≤ r := by
  induction n with
  | zero => omega
  | succ n ih =>
    by_cases h : l + 2 * n * r ≤ x
    · refine ⟨Fin.last n, ?_⟩
      simp only [Fin.val_last]
      rw [Nat.cast_succ] at hu
      apply abs_le.mpr
      constructor <;> linarith
    · have hp : 0 < n := Nat.pos_of_ne_zero (by
        intro hz
        subst n
        simp only [Nat.cast_zero, mul_zero, zero_mul, add_zero] at h
        exact h hl)
      obtain ⟨i, hi⟩ := ih hp (le_of_not_ge h)
      exact ⟨i.castSucc, hi⟩

private theorem optimal (n T : ℕ) (hn : 0 < n) (a δ : ℝ) (ha : 0 ≤ a) (hd : 0 ≤ δ) :
    IsLeast (finiteLevels n T a δ) (δ + (T : ℝ) * (a / n)) := by
  let r := a / n
  have hn' : 0 < (n : ℝ) := by exact_mod_cast hn
  have hr : 0 ≤ r := div_nonneg ha hn'.le
  have hnr : (n : ℝ) * r = a := mul_div_cancel₀ _ hn'.ne'
  have ht : 0 ≤ (T : ℝ) := Nat.cast_nonneg _
  constructor
  · let center (i : Fin n) := -a + (2 * (i.val : ℝ) + 1) * r
    have pick : ∀ θ : ℝ, ∃ i : Fin n, |θ| ≤ a → |θ - center i| ≤ r := by
      intro θ
      by_cases hθ : |θ| ≤ a
      · obtain ⟨i, hi⟩ := midpoint n hn (-a) r θ (abs_le.mp hθ).1
          (by linarith [(abs_le.mp hθ).2])
        exact ⟨i, fun _ => hi⟩
      · exact ⟨⟨0, hn⟩, fun h => False.elim (hθ h)⟩
    choose code hc using pick
    refine ⟨code, fun i => T * center i, ?_⟩
    intro θ hθ w hw
    rw [show (T : ℝ) * θ + w - T * center (code θ) = w + T * (θ - center (code θ)) by ring]
    apply (abs_add_le _ _).trans
    rw [abs_mul, abs_of_nonneg ht]
    exact add_le_add hw (mul_le_mul_of_nonneg_left (hc θ hθ) ht)
  · rintro η ⟨code, read, cost⟩
    let grid (i : Fin (n + 1)) := -a + 2 * i.val * r
    have valid (i : Fin (n + 1)) : |grid i| ≤ a := by
      have hle : (i.val : ℝ) ≤ (n : ℝ) := by exact_mod_cast Nat.le_of_lt_succ i.isLt
      have hge : 0 ≤ (i.val : ℝ) := Nat.cast_nonneg _
      apply abs_le.mpr
      dsimp [grid]
      constructor <;> linarith [mul_nonneg hge hr, mul_le_mul_of_nonneg_right hle hr]
    have collision (i j : Fin (n + 1)) (hlt : i < j)
        (heq : code (grid i) = code (grid j)) : δ + (T : ℝ) * r ≤ η := by
      have step : (i.val : ℝ) + 1 ≤ (j.val : ℝ) := by
        exact_mod_cast Nat.succ_le_of_lt (show i.val < j.val from hlt)
      have dist : 2 * r ≤ grid j - grid i := by
        dsimp [grid]
        linarith [mul_le_mul_of_nonneg_right step hr]
      have left := (abs_le.mp (cost (grid i) (valid i) (-δ) (by simp [abs_of_nonneg hd]))).1
      have right := (abs_le.mp (cost (grid j) (valid j) δ (by simp [abs_of_nonneg hd]))).2
      rw [heq] at left
      linarith [mul_le_mul_of_nonneg_left dist ht]
    obtain ⟨i, j, hne, heq⟩ := Fintype.exists_ne_map_eq_of_card_lt
      (f := fun i => code (grid i)) (by simp)
    rcases lt_or_gt_of_ne hne with h | h
    · exact collision i j h heq
    · exact collision j i h heq.symm

theorem exact_memory (k T : ℕ) (a δ : ℝ) (ha : 0 ≤ a) (hd : 0 ≤ δ) :
    IsLeast (finiteLevels (2 ^ k) T a δ) (δ + (T : ℝ) * a / (2 ^ k : ℝ)) ∧
    IsLeast (fullLevels T a δ) δ := by
  constructor
  · simpa [mul_div_assoc] using optimal (2 ^ k) T (by positivity) a δ ha hd
  · constructor
    · refine ⟨fun θ => T * θ, ?_⟩
      intro θ _ w hw
      simpa using hw
    · rintro η ⟨u, h⟩
      have hp := (abs_le.mp (h 0 (by simpa) δ (by simp [abs_of_nonneg hd]))).2
      have hm := (abs_le.mp (h 0 (by simpa) (-δ) (by simp [abs_of_nonneg hd]))).1
      linarith

end
end ThesisProofs.Memory
