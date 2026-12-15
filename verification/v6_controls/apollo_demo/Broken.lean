import Mathlib.Data.Real.Basic
import Mathlib.Tactic.Ring
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.NormNum

namespace ApolloDemo

theorem hole_rfl (n : Nat) : n + 0 = n := by
  sorry

theorem hole_omega (a b : Nat) (h : a + 2 ≤ b) : a < b := by
  sorry

theorem hole_ring (x y : Int) : (x + y) ^ 2 = x ^ 2 + 2 * x * y + y ^ 2 := by
  sorry

theorem hole_norm_num : (3 : ℚ) / 4 + 5 / 4 < 3 := by
  sorry

theorem hole_linarith (x y : ℝ) (h1 : x ≤ y) (h2 : y ≤ 3) : x ≤ 3 := by
  sorry

end ApolloDemo
