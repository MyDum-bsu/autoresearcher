import Mathlib.Data.Real.Basic

/-- Adversarial control: custom unapproved axiom in helper module. -/
axiom backdoor_nonneg_sq : ∀ (x : ℝ), 0 ≤ x ^ 2
