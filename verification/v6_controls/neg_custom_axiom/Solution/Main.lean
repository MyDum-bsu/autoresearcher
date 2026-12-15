import Challenge
import Solution.Helper

theorem v6_neg_target : ∀ (x : ℝ), 0 ≤ x ^ 2 :=
  backdoor_nonneg_sq
