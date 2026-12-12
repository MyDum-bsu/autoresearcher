import Mathlib.Algebra.BigOperators.Group.Finset.Basic
import Mathlib.Algebra.BigOperators.Ring.Finset
import Mathlib.Basic.Real.Basic
import Mathlib.Algebra.Order.BigOperators.Group.Finset
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.Positivity
import Mathlib.Tactic.NormNum
import Mathlib.Tactic.Ring
import Mathlib.Tactic.LinearCombination
import Mathlib.Tactic.FieldSimp

/-!
The decision problem from PROBLEM_SPEC.md restricted to one group with common
early cost. Two disjoint lists of labels share a single quota and a single
relative budget. The distinction between lists confers no separate quota.
Prices on already bought items remain in the uncertainty set.
-/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]

def Box (O : Finset ι) (δ : ι → ℝ) : Prop :=
  ∀ i ∈ O, 0 ≤ δ i ∧ δ i ≤ 1

def Respond (O S : Finset ι) (A Q : Finset κ) (C B : ℝ) (p : ℕ)
    (f : ι → ℝ) (a : κ → ℝ) (T : Finset ι) (U : Finset κ) : Prop :=
  T ⊆ O \ S ∧ U ⊆ A \ Q ∧ S.card + Q.card + T.card + U.card = p ∧
    ((S.card : ℝ) + Q.card) * C + (∑ i ∈ T, f i) + (∑ j ∈ U, a j) ≤ B

def Scenario (O : Finset ι) (A : Finset κ) (g : ℝ)
    (δ : ι → ℝ) (α : κ → ℝ) : Prop :=
  Box O δ ∧ Box A α ∧ (∑ i ∈ O, δ i) + (∑ j ∈ A, α j) ≤ g

def First (O S : Finset ι) (A Q : Finset κ) (g C B : ℝ) (p : ℕ)
    (c D : ι → ℝ) (ca Da : κ → ℝ) : Prop :=
  ∀ δ α, Scenario O A g δ α →
    ∃ T U, Respond O S A Q C B p (fun i => c i + D i * δ i) (fun j => ca j + Da j * α j) T U

def Wins (O : Finset ι) (A : Finset κ) (g C B : ℝ) (p : ℕ)
    (c D : ι → ℝ) (ca Da : κ → ℝ) : Prop :=
  ∃ S ⊆ O, ∃ Q ⊆ A, S.card + Q.card ≤ p ∧ First O S A Q g C B p c D ca Da

def Reduction (O : Finset ι) (A : Finset κ) (h d : ι → ℝ) (g M L : ℝ) (P : ℕ) : Prop :=
  Wins O A g (L-1) (M*g + L*P - ∑ i ∈ O, h i) (P + A.card)
    (fun i => L - h i*d i) (fun i => M*d i) (fun _ => 0) (fun _ => M)

def Target (O : Finset ι) (h r : ι → ℝ) (W : ℕ) : Prop :=
  ∃ R ⊆ O, (∀ i ∈ O, h i ≠ 1 → i ∈ R) ∧ ∑ i ∈ R, (1 - r i) = (W : ℝ)

/-- The local continuous charge after eliminating the slack in GHW (2MRS-C). -/
def lateCost (c D θ y : ℝ) : ℝ := c*y + max 0 (D*y-θ)

structure Item where
  early : ℝ
  nominal : ℝ
  width : ℝ
  early_nonneg : 0 ≤ early
  nominal_nonneg : 0 ≤ nominal
  width_nonneg : 0 ≤ width

/-- A binary early decision or the fractional comparison mass on a remaining item. -/
inductive Choice
  | buy
  | late (y : ℝ)

def Choice.mass : Choice → ℝ
  | .buy => 1
  | .late y => y

def Choice.cost (i : Item) (θ : ℝ) : Choice → ℝ
  | .buy => i.early
  | .late y => lateCost i.nominal i.width θ y

def Choice.Valid (x : Choice) : Prop := 0 ≤ x.mass ∧ x.mass ≤ 1

end
end OPR14
