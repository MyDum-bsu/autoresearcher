import OPR14.Anchors
import Mathlib.Data.Nat.ModEq
import Mathlib.Data.Nat.Prime.Basic
import Mathlib.Algebra.BigOperators.Group.Finset.Piecewise

/-! Prime-local projection of the reciprocal gadget. Each selected term can
be included independently. There is no common denominator in the game data. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

/-- After multiplying x by p, the remaining denominator is a unit modulo p
and the residue is b. No primality is needed for the addition law. -/
def Projects (p : ℕ) (x : ℝ) (b : ℕ) : Prop :=
  ∃ q a : ℕ, p.Coprime q ∧ (p : ℝ) * q * x = a ∧ a ≡ q*b [MOD p]

namespace Projects
variable {p b c d k : ℕ} {x y : ℝ}

theorem zero (p : ℕ) : Projects p 0 0 :=
  ⟨1,0,Nat.coprime_one_right _,by simp,by simp; exact Nat.ModEq.refl _⟩

theorem add (hx : Projects p x b) (hy : Projects p y c) : Projects p (x+y) (b+c) := by
  obtain ⟨q,a,hq,ex,mx⟩ := hx
  obtain ⟨s,f,hs,ey,my⟩ := hy
  refine ⟨q*s,a*s+f*q,hq.mul_right hs,?_,?_⟩
  · push_cast
    linear_combination s*ex + q*ey
  · have hm := (mx.mul_right s).add (my.mul_right q)
    rwa [show q*b*s + s*c*q = q*s*(b+c) by ring] at hm

theorem sum {ι : Type} (R : Finset ι) {r : ι → ℝ} {w : ι → ℕ}
    (h : ∀ i ∈ R, Projects p (r i) (w i)) :
    Projects p (∑ i ∈ R, r i) (∑ i ∈ R, w i) := by
  classical
  induction R using Finset.induction_on with
  | empty => simpa using zero p
  | @insert i s hi ih =>
    rw [sum_insert hi,sum_insert hi]
    exact (h i (mem_insert_self _ _)).add (ih fun j hj => h j (mem_insert_of_mem hj))

theorem whole (h : Projects p (k : ℝ) b) : p ∣ b := by
  obtain ⟨q,a,hq,ha,hm⟩ := h
  have he : p*q*k = a := by exact_mod_cast ha
  have hz : a ≡ 0 [MOD p] := Nat.modEq_zero_iff_dvd.mpr (by
    rw [← he, Nat.mul_assoc]; exact Nat.dvd_mul_right _ _)
  have h0 : q*b ≡ q*0 [MOD p] := by simpa using hm.symm.trans hz
  exact Nat.modEq_zero_iff_dvd.mp (Nat.ModEq.cancel_left_of_coprime hq h0)

/-- Nonincident triples, correction copies and half-weight fillers. -/
theorem unaffected (hc : p.Coprime d) (hd : (d : ℝ)*x = 1) : Projects p x 0 := by
  refine ⟨d,p,hc,?_,?_⟩
  · rw [mul_assoc,hd,mul_one]
  · rw [mul_zero]
    exact Nat.modEq_zero_iff_dvd.mpr (dvd_refl p)

/-- A forced copy has k=1. An incident triple uses the product of its
inverse and the other two primes. -/
theorem marked (hp : p.Prime) (hk : k ≡ 1 [MOD p])
    (hd : (p : ℝ)*k*x = 1) : Projects p x 1 := by
  have hc : p.Coprime k := by
    rw [hp.coprime_iff_not_dvd]
    intro dvd
    have bad := hk.symm.trans (Nat.modEq_zero_iff_dvd.mpr dvd)
    have := bad.eq_of_lt_of_lt hp.one_lt hp.pos
    omega
  exact ⟨k,1,hc,by simpa using hd,by simpa using hk.symm⟩

/-- The modular inverse identity for one incident prime. The other terms
of the triple sum vanish modulo that prime. -/
theorem incident {P T a u : ℕ} (hp : p.Prime) (hk : k*T = a*P+1)
    (prod : P = p*u) (unit : T ≡ u [MOD p])
    (hd : (k : ℝ)*P*x = 1) : Projects p x 1 := by
  have hP : a*P ≡ 0 [MOD p] := Nat.modEq_zero_iff_dvd.mpr (by
    rw [prod,mul_left_comm]; exact Nat.dvd_mul_right _ _)
  have inv : k*u ≡ 1 [MOD p] := by
    have hh := unit.symm.mul_left k
    rw [hk] at hh
    exact hh.trans (by simpa using hP.add_right 1)
  apply marked hp inv
  rw [prod] at hd
  push_cast at hd ⊢
  linear_combination hd

end Projects

variable {ι ν : Type} [DecidableEq ι]
def Cover (V : Finset ν) (E : Finset ι) (I : ν → Finset ι) : Prop :=
  ∃ X ⊆ E, ∀ j ∈ V, (X ∩ I j).card = 1

/-- A single projection row forces one selected edge. -/
theorem single_hit {R F I : Finset ι} {p n : ℕ} {r : ι → ℝ}
    (hp : 1 < p) (hf : F ⊆ R) (hfc : F.card = p-1) (hi : I.card < p)
    (dis : Disjoint F I)
    (row : ∀ i ∈ R, Projects p (r i) (if i ∈ F ∪ I then 1 else 0))
    (integral : (∑ i ∈ R, r i) = n) : (R ∩ I).card = 1 := by
  have proj := Projects.sum R (w:=fun i => if i ∈ F ∪ I then 1 else 0) row
  rw [integral,sum_ite_mem] at proj
  have key : R ∩ (F ∪ I) = F ∪ (R ∩ I) := by
    ext i
    simp only [mem_inter,mem_union]
    exact ⟨fun h => h.2.elim Or.inl (fun hi' => Or.inr ⟨h.1,hi'⟩),
      fun h => h.elim (fun h' => ⟨hf h',Or.inl h'⟩) (fun h' => ⟨h'.1,Or.inr h'.2⟩)⟩
  have hd := proj.whole
  simp only [sum_const,smul_eq_mul,mul_one,key,
             card_union_of_disjoint (dis.mono_right inter_subset_right),hfc] at hd
  have small : (R ∩ I).card < p := (card_le_card inter_subset_right).trans_lt hi
  have eq := Nat.eq_of_dvd_of_lt_two_mul (by omega) hd (by omega)
  omega

/-- Local hypotheses on the emitted items, one row per universe element. -/
structure Rows (V : Finset ν) (O E : Finset ι) (I F : ν → Finset ι)
    (p : ν → ℕ) (h r : ι → ℝ) : Prop where
  prime : ∀ j ∈ V, (p j).Prime
  forced : ∀ j ∈ V, ∀ i ∈ F j, i ∈ O ∧ h i ≠ 1
  count : ∀ j ∈ V, (F j).card = p j - 1
  inc : ∀ j ∈ V, I j ⊆ E
  small : ∀ j ∈ V, (I j).card < p j
  separate : ∀ j ∈ V, Disjoint (F j) (I j)
  project : ∀ j ∈ V, ∀ i ∈ O, Projects (p j) (r i) (if i ∈ F j ∪ I j then 1 else 0)

theorem cover_of_target {V : Finset ν} {O E : Finset ι} {I F : ν → Finset ι}
    {p : ν → ℕ} {h r : ι → ℝ} {W : ℕ} (rows : Rows V O E I F p h r)
    (hr : ∀ i ∈ O, 0 ≤ r i) (sol : Target O h r W) : Cover V E I := by
  obtain ⟨R,sub,keep,weight⟩ := sol
  rw [sum_sub_distrib,sum_const,nsmul_eq_mul,mul_one] at weight
  have hqty : (W : ℝ) ≤ R.card := by
    have h0 : (0:ℝ) ≤ ∑ i ∈ R, r i := sum_nonneg fun i hi => hr i (sub hi)
    linarith
  have hw : W ≤ R.card := by exact_mod_cast hqty
  have value : (∑ i ∈ R, r i) = ((R.card-W : ℕ) : ℝ) := by
    rw [Nat.cast_sub hw]
    linarith
  refine ⟨R ∩ E,inter_subset_right,?_⟩
  intro j hj
  rw [inter_assoc, inter_eq_right.mpr (rows.inc j hj)]
  have hf : F j ⊆ R := by
    intro i hi
    exact keep i (rows.forced j hj i hi).1 (rows.forced j hj i hi).2
  exact single_hit (rows.prime j hj).one_lt hf (rows.count j hj)
    (rows.small j hj) (rows.separate j hj) (fun i hi => rows.project j hj i (sub hi)) value

end
end OPR14
