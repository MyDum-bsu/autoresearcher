import Challenge
import Mathlib.Tactic.Ring
import Mathlib.Tactic.Linarith

namespace Solution.Helper

/-- Exact Jensen variance defect for the quadratic map on [0, 1]. -/
def varianceDefect (a b t : ℝ) : ℝ :=
  t * (1 - t) * (a - b) ^ 2

/-- Product of convex weights t and (1 - t) is nonnegative on [0, 1]. -/
lemma weight_prod_nonneg (t : ℝ) (ht0 : 0 ≤ t) (ht1 : t ≤ 1) : 0 ≤ t * (1 - t) := by
  have h1 : 0 ≤ 1 - t := by linarith
  exact mul_nonneg ht0 h1

/-- Any real square of a difference is nonnegative. -/
lemma sq_diff_nonneg (a b : ℝ) : 0 ≤ (a - b) ^ 2 := by
  exact sq_nonneg (a - b)

/-- The Jensen variance defect is nonnegative for every t in [0, 1]. -/
lemma variance_defect_nonneg (a b t : ℝ) (ht0 : 0 ≤ t) (ht1 : t ≤ 1) :
    0 ≤ varianceDefect a b t := by
  unfold varianceDefect
  have hw := weight_prod_nonneg t ht0 ht1
  have hs := sq_diff_nonneg a b
  exact mul_nonneg hw hs

/-- Exact algebraic decomposition of the quadratic convexity gap. -/
lemma jensen_sq_identity (a b t : ℝ) :
    t * a ^ 2 + (1 - t) * b ^ 2 - (t * a + (1 - t) * b) ^ 2 = varianceDefect a b t := by
  unfold varianceDefect
  ring

end Solution.Helper
