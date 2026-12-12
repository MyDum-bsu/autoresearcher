import OPR14.Triples
import Mathlib.Data.Finset.Sigma

/-! A bounded family of unit fractions whose excess over an integer is
the reciprocal of a product of many distinct primes. -/
set_option autoImplicit false
namespace OPR14.Gap
noncomputable section
open Finset Encoding

abbrev Copy := Σ _ : ℕ, ℕ

def modulus (R : Finset ℕ) := ∏ p ∈ R, p
def cofactor (R : Finset ℕ) (p : ℕ) := modulus (R.erase p)
def numerator (R : Finset ℕ) (b : ℕ → ℕ) := ∑ p ∈ R, b p * cofactor R p
def copies (R : Finset ℕ) (b : ℕ → ℕ) : Finset Copy := R.sigma (fun p => range (b p))

variable {R : Finset ℕ} {b : ℕ → ℕ}

/-- Any bounded distinct odd primes containing three suffice. -/
theorem odd_supply (t : ℕ) (ht : 2 ≤ t) :
    ∃ R : Finset ℕ, R.card = t ∧ 3 ∈ R ∧
      ∀ p ∈ R, Nat.Prime p ∧ 3 ≤ p ∧ p ≤ 32*(t+1)^2 := by
  let V := range (t-1)
  obtain ⟨p,ps⟩ := primes_exist (u:=t+1) (V:=V) (by omega)
    (by rw [show V = range (t-1) from rfl,card_range];omega)
  have fresh : 3 ∉ V.image p := by
    intro h
    obtain ⟨i,hi,eq⟩ := mem_image.mp h
    have := ps.lower i hi
    omega
  refine ⟨insert 3 (V.image p),?_,mem_insert_self _ _,?_⟩
  · rw [card_insert_of_notMem fresh,card_image_of_injOn ps.distinct]
    dsimp only [V]
    rw [card_range]
    omega
  · intro q hq
    rcases mem_insert.mp hq with rfl|h
    · exact ⟨Nat.prime_three,le_rfl,by nlinarith⟩
    obtain ⟨i,hi,rfl⟩ := mem_image.mp h
    exact ⟨ps.prime i hi,by have := ps.lower i hi;omega,ps.upper i hi⟩

theorem modulus_dvd {x : ℕ} (hp : ∀ p ∈ R, Nat.Prime p) (ht : ∀ p ∈ R, p ∣ x) :
    modulus R ∣ x := by
  induction R using Finset.induction_on with
  | empty => simp [modulus]
  | @insert q R fresh ih =>
    have hq := hp q (mem_insert_self _ _)
    have prime (p) (hi : p ∈ R) := hp p (mem_insert_of_mem hi)
    have cop : Nat.Coprime q (modulus R) := by
      apply Nat.Coprime.prod_right
      exact fun p hi => (Nat.coprime_primes hq (prime p hi)).mpr fun h => fresh (h ▸ hi)
    unfold modulus
    rw [prod_insert fresh]
    exact cop.mul_dvd_of_dvd_of_dvd (ht q (mem_insert_self _ _))
      (ih prime fun p hi => ht p (mem_insert_of_mem hi))

theorem choose_counts (hp : ∀ p ∈ R, Nat.Prime p) :
    ∃ b : ℕ → ℕ, ∀ p ∈ R, 0 < b p ∧ b p < p ∧ b p * cofactor R p ≡ 1 [MOD p] := by
  have inv (p) (hi : p ∈ R) : ∃ n, 0 < n ∧ n < p ∧ n * cofactor R p ≡ 1 [MOD p] := by
    apply inverse (hp p hi).one_lt
    apply Nat.Coprime.prod_right
    intro q hq
    obtain ⟨ne,mem⟩ := mem_erase.mp hq
    exact (Nat.coprime_primes (hp p hi) (hp q mem)).mpr (Ne.symm ne)
  choose! b hb using inv
  exact ⟨b,hb⟩

theorem carry (hp : ∀ p ∈ R, Nat.Prime p) (h3 : 3 ∈ R)
    (hb : ∀ p ∈ R, 0 < b p ∧ b p < p ∧ b p * cofactor R p ≡ 1 [MOD p]) :
    ∃ k : ℕ, numerator R b = modulus R*k + 1 := by
  have pos : 1 ≤ numerator R b := by
    have oth : 0 < cofactor R 3 :=
      prod_pos fun p hi => (hp p (mem_erase.mp hi).2).pos
    exact (Nat.mul_pos (hb 3 h3).1 oth).trans_le
      (single_le_sum (f:=fun p => b p * cofactor R p) (fun _ _ => Nat.zero_le _) h3)
  have dv : modulus R ∣ numerator R b - 1 := by
    apply modulus_dvd hp
    intro p hi
    have vanish : (∑ q ∈ R.erase p, b q * cofactor R q) ≡ 0 [MOD p] := by
      apply Nat.modEq_zero_iff_dvd.mpr
      exact dvd_sum fun q hq => dvd_mul_of_dvd_right
        (dvd_prod_of_mem (fun x : ℕ => x) (mem_erase.mpr ⟨Ne.symm (mem_erase.mp hq).1,hi⟩)) _
    have row := vanish.add (hb p hi).2.2
    rw [sum_erase_add _ _ hi,zero_add] at row
    exact (Nat.modEq_iff_dvd' pos).mp row.symm
  obtain ⟨k,hk⟩ := dv
  exact ⟨k,by omega⟩

theorem mass_scaled (hp : ∀ p ∈ R, Nat.Prime p) (b : ℕ → ℕ) :
    (modulus R : ℝ) * (∑ i ∈ copies R b, (1:ℝ)/i.fst) = numerator R b := by
  unfold copies numerator
  rw [sum_sigma,mul_sum,Nat.cast_sum]
  refine sum_congr rfl fun p hi => ?_
  have h : modulus R = p * cofactor R p := (mul_prod_erase R (fun i => i) hi).symm
  have pos : (p:ℝ) ≠ 0 := Nat.cast_ne_zero.mpr (hp p hi).ne_zero
  dsimp only
  rw [h,sum_const,card_range,nsmul_eq_mul,Nat.cast_mul,Nat.cast_mul]
  field_simp

/-- The large number Q appears only in the gap. The number of distinct
labels and every denominator carried by a label are polynomial in t. -/
theorem fractions (t : ℕ) (ht : 2 ≤ t) :
    ∃ (O : Finset Copy) (Q k : ℕ), 3^t ≤ Q ∧ 0 < k ∧ 3*k < O.card ∧
      O.card ≤ t * (32*(t+1)^2) ∧ (⟨3,0⟩ : Copy) ∈ O ∧
      (∀ i ∈ O, 3 ≤ i.fst ∧ i.fst ≤ 32*(t+1)^2) ∧
      (∑ i ∈ O, (1:ℝ)/i.fst) = k + 1/(Q:ℝ) := by
  obtain ⟨R,card,h3,primes⟩ := odd_supply t ht
  have hp : ∀ p ∈ R, Nat.Prime p := fun p hi => (primes p hi).1
  obtain ⟨b,hb⟩ := choose_counts hp
  obtain ⟨k,hk⟩ := carry hp h3 hb
  let Q := modulus R
  let O := copies R b
  have large : 3^t ≤ Q := by
    rw [← card,← prod_const]
    exact prod_le_prod fun p hi => (primes p hi).2.1
  have nine : 9 ≤ Q := (Nat.pow_le_pow_right (by decide : 0 < 3) ht).trans large
  have realQ : (9:ℝ) ≤ Q := by exact_mod_cast nine
  have positive : (0:ℝ) < Q := by linarith
  have mass : (∑ i ∈ O, (1:ℝ)/i.fst) = k + 1/(Q:ℝ) := by
    apply mul_left_cancel₀ positive.ne'
    change (modulus R:ℝ) * (∑ i ∈ copies R b, (1:ℝ)/i.fst) = _
    rw [mass_scaled hp,hk,Nat.cast_add,Nat.cast_one,Nat.cast_mul,mul_add,
      mul_div_cancel₀ _ positive.ne']
  have one : (⟨3,0⟩ : Copy) ∈ O := mem_sigma.mpr ⟨h3,mem_range.mpr (hb 3 h3).1⟩
  have bounds (i : Copy) (hi : i ∈ O) := (primes i.fst (mem_sigma.mp hi).1).2
  have lower : (1:ℝ)/3 ≤ (k:ℝ)+1/Q := by
    rw [← mass]
    have h := single_le_sum (f:=fun i : Copy => (1:ℝ)/i.fst)
      (fun i _ => by positivity) one
    simpa only [Nat.cast_ofNat] using h
  have upper : (k:ℝ)+1/Q ≤ O.card • ((1:ℝ)/3) := by
    rw [← mass]
    exact sum_le_card_nsmul _ _ _ fun i hi => one_div_le_one_div_of_le (by norm_num)
      (by exact_mod_cast (bounds i hi).1)
  rw [nsmul_eq_mul] at upper
  have kpos : (0:ℝ) < k := by linarith [one_div_le_one_div_of_le (by norm_num) realQ]
  have ksmall : 3*(k:ℝ) < O.card := by linarith [one_div_pos.mpr positive]
  refine ⟨O,Q,k,large,by exact_mod_cast kpos,by exact_mod_cast ksmall,?_,one,bounds,mass⟩
  unfold O copies
  rw [card_sigma,← card]
  refine (sum_le_card_nsmul _ _ (32*(R.card+1)^2) ?_).trans (by rw [smul_eq_mul])
  intro p hi
  rw [card_range,card]
  exact (hb p hi).2.1.le.trans (primes p hi).2.2

end
end OPR14.Gap
