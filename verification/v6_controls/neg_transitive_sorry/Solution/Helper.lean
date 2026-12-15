import Mathlib.Data.Real.Basic

/-- Adversarial control: hidden sorry inside an imported helper lemma. -/
lemma hidden_sorry_lemma (x : ℝ) : 0 ≤ x ^ 2 := by
  sorry
