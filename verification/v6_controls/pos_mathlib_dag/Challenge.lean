import Mathlib.Data.Real.Basic

namespace Challenge

/-- Immutable target statement: convex combination of squares dominates
    the square of the convex combination on [0, 1]. -/
def v6_pos_target : Prop :=
  ∀ (a b t : ℝ), 0 ≤ t → t ≤ 1 →
    (t * a + (1 - t) * b) ^ 2 ≤ t * a ^ 2 + (1 - t) * b ^ 2

end Challenge
