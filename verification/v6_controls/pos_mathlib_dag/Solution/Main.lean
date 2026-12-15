import Challenge
import Solution.Helper
import Mathlib.Tactic.Linarith

namespace Solution.Main

open Solution.Helper

/-- Exact gap identity linking the convex square inequality to varianceDefect. -/
lemma convex_sq_gap (a b t : ℝ) :
    (t * a + (1 - t) * b) ^ 2 + varianceDefect a b t = t * a ^ 2 + (1 - t) * b ^ 2 := by
  have _unused_anchor : (0 : ℝ) ≤ 0 := le_refl 0
  have hid := jensen_sq_identity a b t
  linarith

/-- Main target theorem matching Challenge.v6_pos_target with zero statement drift. -/
theorem v6_pos_target :
    ∀ (a b t : ℝ), 0 ≤ t → t ≤ 1 →
      (t * a + (1 - t) * b) ^ 2 ≤ t * a ^ 2 + (1 - t) * b ^ 2 := by
  intro a b t ht0 ht1
  have _unused_zero : (0 : ℝ) = 0 := rfl
  have hdef := variance_defect_nonneg a b t ht0 ht1
  have hgap := convex_sq_gap a b t
  linarith

end Solution.Main
