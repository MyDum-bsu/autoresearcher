import OPR14.Cover
import Mathlib.Data.Nat.Choose.Factorization
import Mathlib.Data.Nat.GCD.BigOperators
import Mathlib.Data.Fintype.EquivFin
import Mathlib.Algebra.Order.BigOperators.GroupWithZero.Finset

/-! A polynomial supply of distinct primes and an inverse with no
unintended prime divisors, including primes outside the triple. -/
set_option autoImplicit false
namespace OPR14.Encoding
noncomputable section
open Finset

def primesTo (n : ℕ) := (range (n+1)).filter Nat.Prime

theorem count_bound {r : ℕ} (hr : 4 ≤ r) : 2^r ≤ (2*r)^(primesTo (2*r)).card := by
  let f := fun p => p ^ r.centralBinom.factorization p
  have prod : ∏ p ∈ primesTo (2*r), f p = r.centralBinom := by
    refine Eq.trans (prod_filter_of_ne ?_) (Nat.prod_pow_factorization_centralBinom r)
    intro p _ ne
    by_contra bad
    exact ne (by simp [f,Nat.factorization_eq_zero_of_not_prime _ bad])
  have low : 2^r ≤ r.centralBinom := by
    have hh := Nat.four_pow_lt_mul_centralBinom r hr
    rw [show (4:ℕ) = 2*2 by norm_num,mul_pow] at hh
    by_contra! gt
    exact hh.not_ge (Nat.mul_le_mul Nat.lt_two_pow_self.le gt.le)
  rw [← prod] at low
  exact low.trans (prod_le_pow_card _ _ _ fun _ _ =>
    Nat.pow_factorization_choose_le (by omega : 0 < 2*r))

theorem many_primes (u : ℕ) (hu : 3 ≤ u) :
    2*u < (primesTo (32*u^2)).card := by
  have hr : 4 ≤ 16*u^2 := by nlinarith
  have bound := count_bound hr
  rw [show 2*(16*u^2) = 32*u^2 by ring] at bound
  have step : 32*u^2 < 2^(8*u) := by
    calc
      32*u^2 ≤ 32*(2^u)^2 := Nat.mul_le_mul_left _ (Nat.pow_le_pow_left Nat.lt_two_pow_self.le _)
      _ = 2^(5+u*2) := by rw [pow_add,pow_mul];norm_num
      _ < _ := Nat.pow_lt_pow_right (by decide) (by omega)
  by_contra! le
  have bad := bound.trans (Nat.pow_le_pow_right (by positivity) le)
  have smaller := Nat.pow_lt_pow_left step (by omega : 2*u ≠ 0)
  rw [← pow_mul,show 8*u*(2*u) = 16*u^2 by ring] at smaller
  exact smaller.not_ge bad

variable {ν : Type} [DecidableEq ν] {V : Finset ν} {p : ν → ℕ} {u : ℕ}

structure Primes (V : Finset ν) (u : ℕ) (p : ν → ℕ) : Prop where
  size : V.card ≤ u
  large : 3 ≤ u
  prime : ∀ j ∈ V, (p j).Prime
  distinct : Set.InjOn p V
  lower : ∀ j ∈ V, u < p j
  upper : ∀ j ∈ V, p j ≤ 32*u^2

theorem primes_exist (hu : 3 ≤ u) (hs : V.card ≤ u) : ∃ p, Primes V u p := by
  let H := primesTo (32*u^2) \ range (u+1)
  have he : Fintype.card V ≤ Fintype.card H := by
    rw [Fintype.card_coe,Fintype.card_coe]
    apply le_trans _ (le_card_sdiff _ _)
    rw [card_range]
    have count := many_primes u hu
    omega
  obtain ⟨f⟩ := Function.Embedding.nonempty_of_card_le he
  let p := fun j => if h : j ∈ V then (f ⟨j,h⟩).val else 0
  have prop (j) (h : j ∈ V) : p j ∈ H := by
    rw [show p j = _ from dite_eq_left h]
    exact (f ⟨j,h⟩).prop
  refine ⟨p,hs,hu,?_,?_,?_,?_⟩
  · exact fun j hj => (mem_filter.mp (mem_sdiff.mp (prop j hj)).1).2
  · intro i hi j hj eq
    change i ∈ V at hi
    change j ∈ V at hj
    simp only [p,dite_eq_left hi,dite_eq_left hj] at eq
    exact congrArg Subtype.val (f.injective (Subtype.ext eq))
  · intro j hj
    have hn := (mem_sdiff.mp (prop j hj)).2
    simp only [mem_range] at hn
    omega
  · intro j hj
    exact Nat.le_of_lt_succ (mem_range.mp (mem_filter.mp (mem_sdiff.mp (prop j hj)).1).1)

theorem inverse {P T : ℕ} (big : 1 < P) (cop : P.Coprime T) :
    ∃ b : ℕ, 0 < b ∧ b < P ∧ b*T ≡ 1 [MOD P] := by
  let mul : Fin P → Fin P := fun i => ⟨i.val*T % P,Nat.mod_lt _ (by omega)⟩
  have inj : Function.Injective mul := by
    intro i j eq
    have h : i.val*T ≡ j.val*T [MOD P] := congrArg Fin.val eq
    exact Fin.ext ((Nat.ModEq.cancel_right_of_coprime cop h).eq_of_lt_of_lt i.isLt j.isLt)
  obtain ⟨b,hb⟩ := Finite.surjective_of_injective inj ⟨1,big⟩
  have mod : b.val*T ≡ 1 [MOD P] := by
    show b.val*T % P = 1 % P
    rw [Nat.mod_eq_of_lt big]
    exact congrArg Fin.val hb
  have pos : 0 < b.val := by
    by_contra! zero
    rw [show b.val = 0 by omega,zero_mul] at mod
    have := mod.eq_of_lt_of_lt (by omega) big
    omega
  exact ⟨_,pos,b.isLt,mod⟩

omit [DecidableEq ν] in
/-- At most one forbidden shift for each prime external to the product,
and no forbidden shift for an incident prime. -/
theorem avoid (ps : Primes V u p) {P T b : ℕ} (hb : 0 < b)
    (hb' : b < P) (inv : b*T ≡ 1 [MOD P]) :
    ∃ k, 0 < k ∧ k ≤ (V.card+1)*P ∧ k*T ≡ 1 [MOD P] ∧
      ∀ j ∈ V, (p j).Coprime k := by
  let shifts := range (V.card+1)
  let f := fun i => b+i*P
  let bad := fun j => shifts.filter (fun i => p j ∣ f i)
  have same (i) : f i ≡ b [MOD P] := by
    simp [f]
  have unit (i) : f i*T ≡ 1 [MOD P] := ((same i).mul_right T).trans inv
  have small (j) (hj : j ∈ V) : (bad j).card ≤ 1 := by
    apply card_le_one.mpr
    intro i hi l hl
    obtain ⟨isi,dvi⟩ := mem_filter.mp hi
    obtain ⟨lsl,dvl⟩ := mem_filter.mp hl
    have notin : ¬p j ∣ P := by
      intro dvd
      exact (ps.prime j hj).not_dvd_one
        (((unit i).dvd_iff dvd).mp (dvd_mul_of_dvd_left dvi _))
    have eq : b+i*P ≡ b+l*P [MOD p j] :=
      (Nat.modEq_zero_iff_dvd.mpr dvi).trans (Nat.modEq_zero_iff_dvd.mpr dvl).symm
    have cut := Nat.ModEq.add_left_cancel (Nat.ModEq.refl b) eq
    have equal := Nat.ModEq.cancel_right_of_coprime
      ((ps.prime j hj).coprime_iff_not_dvd.mpr notin) cut
    have limit := ps.size.trans_lt (ps.lower j hj)
    exact equal.eq_of_lt_of_lt ((Nat.le_of_lt_succ (mem_range.mp isi)).trans_lt limit)
      ((Nat.le_of_lt_succ (mem_range.mp lsl)).trans_lt limit)
  have count : (V.biUnion bad).card < shifts.card := by
    refine lt_of_le_of_lt card_biUnion_le ((sum_le_sum small).trans_lt ?_)
    simp [shifts]
  obtain ⟨i,hi,good⟩ := exists_mem_notMem_of_card_lt_card count
  have hin := Nat.le_of_lt_succ (mem_range.mp hi)
  have hiP := Nat.mul_le_mul_right P hin
  refine ⟨f i,by dsimp [f];omega,by rw [add_mul,one_mul];dsimp [f];omega,unit i,?_⟩
  intro j hj
  exact (ps.prime j hj).coprime_iff_not_dvd.mpr fun dvd =>
    good (mem_biUnion.mpr ⟨j,hj,mem_filter.mpr ⟨hi,dvd⟩⟩)

end
end OPR14.Encoding
