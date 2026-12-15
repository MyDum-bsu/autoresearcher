import Challenge
import Mathlib.Tactic.Linarith

/-- Adversarial control: adds an unapproved extra hypothesis (0 <= x), weakening Challenge.v6_neg_target. -/
theorem v6_neg_target : ∀ (x : ℝ), 0 ≤ x → 0 ≤ x ^ 2 := by
  intro x hx
  nlinarith
