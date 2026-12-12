import OPR14.Capacity
import Mathlib.Algebra.Order.Archimedean.Real.Basic
import Mathlib.Data.Finset.Lattice.Fold

/-! The max-plus recurrence maximizes mass. It rounds only prices and
individual monetary charges. Feasibility is tested against the exact quota. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

def charge (τ : ℝ) (b : ℕ) : ℝ := b * τ

theorem charge_add (τ : ℝ) (a b : ℕ) :
    charge τ (a+b) = charge τ a + charge τ b := by
  unfold charge
  rw [Nat.cast_add, add_mul]

variable {θ t τ q z : ℝ} {xs : List Item} {b k : ℕ}

theorem charge_nonneg (ht : 0 ≤ τ) (b : ℕ) : 0 ≤ charge τ b :=
  mul_nonneg (Nat.cast_nonneg b) ht

theorem charge_le (ht : 0 < τ) :
    charge τ b ≤ charge τ k ↔ b ≤ k := by
  unfold charge
  rw [mul_le_mul_iff_left₀ ht,Nat.cast_le]

/-- The ceiling of the charge in bucket units. -/
def up (τ z : ℝ) : ℕ := ⌈z/τ⌉₊

theorem up_bounds (ht : 0 < τ) (hz : 0 ≤ z) :
    z ≤ charge τ (up τ z) ∧ charge τ (up τ z) ≤ z+τ := by
  refine ⟨(div_le_iff₀ ht).mp (Nat.le_ceil (z/τ)),?_⟩
  have h := mul_le_mul_of_nonneg_right
    (Nat.ceil_lt_add_one (div_nonneg hz ht.le)).le ht.le
  rw [add_mul,div_mul_cancel₀ _ ht.ne',one_mul] at h
  exact h

theorem budgets_nonempty (b : ℕ) : (range (b+1)).Nonempty :=
  ⟨0,mem_range.mpr (Nat.zero_lt_succ b)⟩

def dp (θ τ : ℝ) : List Item → ℕ → ℝ
  | [], _ => 0
  | i::rest,b => (range (b+1)).sup' (budgets_nonempty b)
      (fun a => (offer i θ (charge τ a)).mass + dp θ τ rest (b-a))

/-- Every DP entry comes from actual item choices at that price. -/
theorem dp_attained (ht : 0 ≤ θ) (hu : 0 < τ) (xs : List Item) (b : ℕ) :
    ∃ z ≤ charge τ b, Packed θ xs (dp θ τ xs b) z := by
  induction xs generalizing b with
  | nil => exact ⟨0,charge_nonneg hu.le _,Packed.nil⟩
  | cons i xs ih =>
    rw [dp]
    obtain ⟨a,ha,eq⟩ := exists_mem_eq_sup' (budgets_nonempty b)
      (fun a => (offer i θ (charge τ a)).mass + dp θ τ xs (b-a))
    rw [eq]
    have hab : a ≤ b := Nat.le_of_lt_succ (mem_range.mp ha)
    obtain ⟨hx,hc,_⟩ := offer_spec i ht (charge_nonneg hu.le a)
    obtain ⟨z,hz,pack⟩ := ih (b-a)
    refine ⟨_,?_,Packed.cons hx pack⟩
    exact (add_le_add hc hz).trans (by rw [← charge_add,Nat.add_sub_of_le hab])

theorem dp_step (θ τ : ℝ) (i : Item) (xs : List Item) (a b : ℕ) :
    (offer i θ (charge τ a)).mass + dp θ τ xs b ≤ dp θ τ (i::xs) (a+b) := by
  rw [dp]
  have ha : a ∈ range (a+b+1) := mem_range.mpr (by omega)
  have h := le_sup' (fun j => (offer i θ (charge τ j)).mass + dp θ τ xs (a+b-j)) ha
  simpa only [Nat.add_sub_cancel_left] using h

/-- A larger dual price and at most one extra bucket per item preserve
the entire target mass. No multiplicative slack is allowed on demand. -/
theorem dp_dominates (ht : 0 ≤ θ) (hu : 0 < τ) (inc : θ ≤ t)
    (h : Packed θ xs q z) :
    ∃ b : ℕ, charge τ b ≤ z + xs.length*τ ∧ q ≤ dp t τ xs b := by
  induction h with
  | nil => exact ⟨0,by simp [charge],le_rfl⟩
  | @cons i items x q z hx _ ih =>
    obtain ⟨b,hb,ge⟩ := ih
    let a := up τ (x.cost i θ)
    obtain ⟨lower,upper⟩ := up_bounds hu (cost_nonneg i θ hx)
    have hmax := (offer_spec i (ht.trans inc) (charge_nonneg hu.le a)).2.2
      x hx ((cost_price i x inc).trans lower)
    refine ⟨a+b,?_,(add_le_add hmax ge).trans (dp_step _ _ _ _ _ _)⟩
    rw [charge_add,List.length_cons,Nat.cast_succ]
    dsimp [a]
    linarith

structure Group where
  items : List Item
  quota : ℕ

def reaches (θ τ : ℝ) (u : Group) (b : ℕ) : Prop := (u.quota : ℝ) ≤ dp θ τ u.items b

/-- Least budget reaching the quota, with K+1 denoting failure. -/
def need (θ τ : ℝ) (K : ℕ) (u : Group) : ℕ := by
  classical
  exact if h : ∃ b ≤ K, reaches θ τ u b then Nat.find h else K+1

theorem need_le {K : ℕ} {u : Group} (hb : b ≤ K) (hr : reaches θ τ u b) :
    need θ τ K u ≤ b := by
  classical
  have h : ∃ a ≤ K, reaches θ τ u a := ⟨b,hb,hr⟩
  unfold need
  rw [dite_eq_left h]
  exact Nat.find_min' h ⟨hb,hr⟩

theorem need_pack (ht : 0 ≤ θ) (hu : 0 < τ) {K : ℕ} {u : Group}
    (h : need θ τ K u ≤ K) :
    ∃ z ≤ charge τ (need θ τ K u), Packed θ u.items u.quota z := by
  classical
  have hn : reaches θ τ u (need θ τ K u) := by
    unfold need at h ⊢
    split
    · rename_i yes
      exact (Nat.find_spec yes).2
    · rename_i no
      rw [dite_eq_right no] at h
      omega
  obtain ⟨z,hz,full⟩ := dp_attained ht hu u.items (need θ τ K u)
  obtain ⟨c,hc,fill⟩ := full.trim ht u.quota hn
  exact ⟨c,hc.trans hz,fill⟩

inductive Certificate (θ : ℝ) : List Group → ℝ → Prop
  | nil : Certificate θ [] 0
  | cons {u : Group} {us : List Group} {c z : ℝ}
      (h : Packed θ u.items u.quota c) (tail : Certificate θ us z) :
      Certificate θ (u::us) (c+z)

def count : List Group → ℕ
  | [] => 0
  | u::us => u.items.length + count us

def spend (θ τ : ℝ) (K : ℕ) : List Group → ℕ
  | [] => 0
  | u::us => need θ τ K u + spend θ τ K us

variable {us : List Group} {K : ℕ}

theorem Certificate.nonneg (h : Certificate θ us z) : 0 ≤ z := by
  induction h with
  | nil => exact le_rfl
  | cons packed _ ih => exact add_nonneg packed.nonneg.2 ih

theorem spend_feasible (ht : 0 ≤ θ) (hu : 0 < τ) (le : spend θ τ K us ≤ K) :
    ∃ z ≤ charge τ (spend θ τ K us), Certificate θ us z := by
  induction us with
  | nil => exact ⟨0,charge_nonneg hu.le _,Certificate.nil⟩
  | cons u us ih =>
    rw [spend] at le ⊢
    obtain ⟨c,hc,first⟩ := need_pack ht hu
      (show need θ τ K u ≤ K by omega)
    obtain ⟨z,hz,rest⟩ := ih (by omega)
    exact ⟨c+z,by rw [charge_add]; exact add_le_add hc hz,Certificate.cons first rest⟩

theorem spend_bound (ht : 0 ≤ θ) (hu : 0 < τ) (inc : θ ≤ t) (h : Certificate θ us z)
    (fit : z + count us*τ ≤ charge τ K) :
    charge τ (spend t τ K us) ≤ z + count us*τ := by
  induction h with
  | nil => simp [charge,count,spend]
  | @cons u us c z packed tail ih =>
    rw [count,Nat.cast_add,add_mul] at fit ⊢
    have hc := packed.nonneg.2
    have hz := tail.nonneg
    have n1 := mul_nonneg (Nat.cast_nonneg (α:=ℝ) u.items.length) hu.le
    have n2 := mul_nonneg (Nat.cast_nonneg (α:=ℝ) (count us)) hu.le
    obtain ⟨b,hb,reach⟩ := dp_dominates ht hu inc packed
    have hbK : b ≤ K := (charge_le hu).mp (by linarith)
    have first := (charge_le hu).mpr (need_le (u:=u) hbK (θ:=t) (τ:=τ) reach)
    have rest := ih (by linarith)
    rw [spend,charge_add]
    linarith

end
end OPR14.Buckets
