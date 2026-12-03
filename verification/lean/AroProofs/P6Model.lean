import Mathlib.Algebra.BigOperators.Group.Finset.Basic
import Mathlib.Algebra.BigOperators.Ring.Finset
import Mathlib.Data.Finset.Prod
import Mathlib.Basic.Real.Basic
import Mathlib.Algebra.Order.BigOperators.Group.Finset
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.Positivity
import Mathlib.Tactic.NormNum
import Mathlib.Tactic.Ring
import Mathlib.Tactic.FieldSimp

/-! Scalar durable inventory only. `X n z` is cumulative production after `n` orders;
`z i` is the demand innovation in slot `i` (zero based). Coordinates beyond `T`
are irrelevant. The order in slot `i` may use only slots strictly before `i`. -/
namespace AroProofs.P6
noncomputable section
open Finset
abbrev Path := ℕ → ℝ
abbrev Policy := ℕ → Path → ℝ
def D (n : ℕ) (z : Path) : ℝ := ∑ i ∈ range n, z i
def Adm (T G : ℕ) (z : Path) : Prop := (∀ i < T, 0 ≤ z i ∧ z i ≤ 1) ∧ D T z ≤ G
def Causal (T : ℕ) (X : Policy) : Prop := ∀ i < T, ∀ z w : Path,
  (∀ k < i, z k = w k) → X (i+1) z = X (i+1) w
def Covers (T G : ℕ) (X : Policy) : Prop := ∀ z, Adm T G z → ∀ i < T, D (i+1) z ≤ X (i+1) z
def Feasible (T G : ℕ) (X : Policy) : Prop := Causal T X ∧ Covers T G X ∧
  (∀ z, X 0 z = 0) ∧ ∀ z, Adm T G z → ∀ i < T, X i z ≤ X (i+1) z
def J (T : ℕ) (c h : ℝ) (X : Policy) (z : Path) : ℝ :=
  c * X T z + h * ∑ i ∈ range T, (X (i+1) z - D (i+1) z)
/-- An attained maximum, without undefined extended-real extrema. -/
def Worst (T G : ℕ) (c h : ℝ) (X : Policy) (v : ℝ) : Prop :=
  (∀ z, Adm T G z → J T c h X z ≤ v) ∧ ∃ z, Adm T G z ∧ J T c h X z = v
/-- Strictly causal order map in the raw coordinate basis. -/
def affine (a : ℕ → ℝ) (A : ℕ → ℕ → ℝ) : Policy := fun n z =>
  ∑ i ∈ range n, (a i + ∑ k ∈ range i, A i k * z k)
def support (T : ℕ) (A : ℕ → ℕ → ℝ) : Finset (ℕ × ℕ) :=
  ((range T ×ˢ range T).filter fun p => p.2 < p.1 ∧ A p.1 p.2 ≠ 0)
end
end AroProofs.P6
