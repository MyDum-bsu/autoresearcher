import OPR14.Scheme
import OPR14.Purchase
import Mathlib.Algebra.BigOperators.Fin
import Mathlib.Data.Finset.Powerset

/-! Coordinate views of the list recurrence. Each position has its own
index even if all item records (or group records) happen to agree. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

variable {θ q z : ℝ} {xs : List Item} {us : List Group}

theorem Packed.to_vector (h : Packed θ xs q z) :
    ∃ f : Fin xs.length → Choice, (∀ i, (f i).Valid) ∧
      ∑ i, (f i).mass = q ∧ ∑ i, (f i).cost (xs.get i) θ = z := by
  induction h with
  | nil => exact ⟨fun _ => .buy,fun _ => ⟨zero_le_one,le_rfl⟩,by simp,by simp⟩
  | @cons i xs x q z hx _ ih =>
    obtain ⟨f,hf,hm,hc⟩ := ih
    let v : Fin (xs.length+1) → Choice := Fin.cons x f
    refine ⟨v,?_,?_,?_⟩
    · intro a
      refine Fin.cases ?_ ?_ a
      · exact hx
      · intro b
        simpa [v] using hf b
    · erw [Fin.sum_univ_succ]
      simp only [v,Fin.cons_zero,Fin.cons_succ,hm]
    · erw [Fin.sum_univ_succ]
      simp only [v,Fin.cons_zero,Fin.cons_succ,List.get_cons_zero]
      exact congrArg (_ + ·) hc

theorem Packed.of_vector (θ : ℝ) (xs : List Item) (f : Fin xs.length → Choice)
    (valid : ∀ i, (f i).Valid) :
    Packed θ xs (∑ i, (f i).mass) (∑ i, (f i).cost (xs.get i) θ) := by
  induction xs with
  | nil => simp; exact Packed.nil
  | cons i xs ih =>
    erw [Fin.sum_univ_succ,Fin.sum_univ_succ]
    exact Packed.cons (valid 0) (ih (fun j => f j.succ) fun j => valid j.succ)

theorem Certificate.to_vector (h : Certificate θ us z) :
    ∃ c : Fin us.length → ℝ, (∀ j, Packed θ (us.get j).items (us.get j).quota (c j)) ∧
      ∑ j, c j = z := by
  induction h with
  | nil => exact ⟨0,fun j => Fin.elim0 j,by simp⟩
  | @cons u us c z h _ ih =>
    obtain ⟨f,hf,hs⟩ := ih
    let v : Fin (us.length+1) → ℝ := Fin.cons c f
    refine ⟨v,?_,?_⟩
    · intro a
      refine Fin.cases ?_ ?_ a
      · exact h
      · intro b
        change Packed θ (us.get b).items (us.get b).quota (v b.succ)
        simpa [v] using hf b
    · erw [Fin.sum_univ_succ]
      simp only [v,Fin.cons_zero,Fin.cons_succ,hs]

theorem Certificate.of_vector (θ : ℝ) (us : List Group) (c : Fin us.length → ℝ)
    (pack : ∀ j, Packed θ (us.get j).items (us.get j).quota (c j)) :
    Certificate θ us (∑ j, c j) := by
  induction us with
  | nil => simp; exact Certificate.nil
  | cons u us ih =>
    erw [Fin.sum_univ_succ]
    exact Certificate.cons (pack 0) (ih (fun j => c j.succ) fun j => pack j.succ)

theorem count_sum (us : List Group) :
    count us = ∑ j : Fin us.length, (us.get j).items.length := by
  induction us with
  | nil => simp [count]
  | cons u us ih =>
    erw [count,Fin.sum_univ_succ,ih]
    rfl

def WellFormed (us : List Group) : Prop := ∀ u ∈ us, u.quota ≤ u.items.length

theorem WellFormed.get (h : WellFormed us) (i : Fin us.length) :
    (us.get i).quota ≤ (us.get i).items.length := h _ (List.get_mem _ _)

end
end OPR14.Buckets
