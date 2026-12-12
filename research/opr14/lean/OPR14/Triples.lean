import OPR14.Primes

/-! Arithmetic of each three-element set. The exposed denominator is a
product involving only its three labels and a single bounded inverse. -/
set_option autoImplicit false
namespace OPR14.Encoding
noncomputable section
open Finset

variable {ν : Type} [DecidableEq ν] {V R : Finset ν} {p : ν → ℕ} {u : ℕ}

def product (p : ν → ℕ) (R : Finset ν) := ∏ i ∈ R, p i
def other (p : ν → ℕ) (R : Finset ν) (j : ν) := ∏ i ∈ R.erase j, p i
def total (p : ν → ℕ) (R : Finset ν) := ∑ i ∈ R, other p R i
def primeBound (u : ℕ) := 32*u^2
def tripleBound (u : ℕ) := (primeBound u)^3
def multiplierBound (u : ℕ) := (u+1)*tripleBound u

theorem product_at {j : ν} (hj : j ∈ R) :
    product p R = p j * other p R j := (mul_prod_erase R p hj).symm

theorem total_at {j : ν} (hj : j ∈ R) :
    total p R ≡ other p R j [MOD p j] := by
  have vanishes : (∑ i ∈ R.erase j, other p R i) ≡ 0 [MOD p j] := by
    apply Nat.modEq_zero_iff_dvd.mpr
    exact dvd_sum fun i hi => dvd_prod_of_mem p
      (mem_erase.mpr ⟨Ne.symm (mem_erase.mp hi).1,hj⟩)
  have h := vanishes.add_right (other p R j)
  rw [sum_erase_add _ _ hj,zero_add] at h
  exact h

omit [DecidableEq ν] in
theorem external (ps : Primes V u p) (sub : R ⊆ V) {j : ν} (hj : j ∈ V)
    (no : j ∉ R) : (p j).Coprime (product p R) := by
  apply Nat.Coprime.prod_right
  intro i hi
  exact (Nat.coprime_primes (ps.prime j hj) (ps.prime i (sub hi))).mpr
    fun eq => no ((ps.distinct hj (sub hi) eq).symm ▸ hi)

theorem invertible (ps : Primes V u p) (sub : R ⊆ V) :
    (product p R).Coprime (total p R) := by
  apply Nat.Coprime.prod_left
  intro j hj
  have hp := ps.prime j (sub hj)
  have ho : (p j).Coprime (other p R j) :=
    external ps ((erase_subset _ _).trans sub) (sub hj) (notMem_erase j _)
  rw [hp.coprime_iff_not_dvd] at ho ⊢
  exact fun h => ho (((total_at hj).dvd_iff (dvd_refl _)).mp h)

omit [DecidableEq ν] in
theorem product_bounds (ps : Primes V u p) (sub : R ⊆ V) (three : R.card = 3) :
    1 < product p R ∧ product p R ≤ tripleBound u := by
  have pos : 0 < product p R := prod_pos fun i hi => (ps.prime i (sub hi)).pos
  obtain ⟨j,hj⟩ := card_pos.mp (show 0 < R.card by omega)
  exact ⟨(ps.prime j (sub hj)).one_lt.trans_le (Nat.le_of_dvd pos (dvd_prod_of_mem p hj)),
    (prod_le_pow_card R p (primeBound u) fun i hi => ps.upper _ (sub hi)).trans
      (by rw [three];exact le_rfl)⟩

theorem total_small (ps : Primes V u p) (sub : R ⊆ V) (three : R.card = 3) :
    total p R < product p R := by
  have le (i) (hi : i ∈ R) : 4 * other p R i ≤ product p R := by
    rw [product_at hi]
    exact Nat.mul_le_mul_right _ (by have := ps.large; have := ps.lower i (sub hi);omega)
  have bound := sum_le_sum le
  rw [← mul_sum,sum_const,smul_eq_mul,three] at bound
  have hp := (product_bounds ps sub three).1
  unfold total
  omega

theorem product_mass (ps : Primes V u p) (sub : R ⊆ V) :
    (product p R:ℝ) * (∑ i ∈ R, (1:ℝ)/p i) = total p R := by
  rw [mul_sum,total,Nat.cast_sum]
  refine sum_congr rfl fun i hi => ?_
  have hp : (p i:ℝ) ≠ 0 := by exact_mod_cast (ps.prime i (sub hi)).ne_zero
  rw [product_at hi,Nat.cast_mul]
  field_simp

structure Inverse (V R : Finset ν) (p : ν → ℕ) (k a : ℕ) : Prop where
  positive : 0 < k
  bound : k ≤ (V.card+1) * product p R
  avoid : ∀ j ∈ V, (p j).Coprime k
  identity : k * total p R = a * product p R + 1
  copies : a < k

theorem triple_inverse (ps : Primes V u p) (sub : R ⊆ V) (three : R.card = 3) :
    ∃ k a : ℕ, Inverse V R p k a := by
  have big := (product_bounds ps sub three).1
  obtain ⟨b,hb,hb',unit⟩ := inverse big (invertible ps sub)
  obtain ⟨k,hk,hk',he,avoidance⟩ := avoid ps hb hb' unit
  have lower : 1 ≤ k*total p R := by
    by_contra! bad
    have := he.eq_of_lt_of_lt (by omega) big
    omega
  have dvd := (Nat.modEq_iff_dvd' lower).mp he.symm
  obtain ⟨a,ha⟩ := dvd
  have eq : k*total p R = a*product p R+1 := by rw [mul_comm a];omega
  refine ⟨k,a,hk,hk',avoidance,eq,?_⟩
  have lt := Nat.mul_le_mul_left k (total_small ps sub three).le
  by_contra! ak
  have := Nat.mul_le_mul_right (product p R) ak
  omega

omit [DecidableEq ν] in
theorem translate_cover {ι ε : Type} [DecidableEq ι] [DecidableEq ε]
    (E : Finset ε) (I : ν → Finset ε) (f : ε → ι) (inj : Function.Injective f) :
    Cover V (E.image f) (fun j => (I j).image f) ↔ Cover V E I := by
  constructor
  · rintro ⟨Y,hY,hit⟩
    obtain ⟨X,hX,rfl⟩ := subset_image_iff.mp hY
    refine ⟨X,hX,fun j hj => ?_⟩
    simpa only [← image_inter _ _ inj,card_image_of_injective _ inj] using hit j hj
  · rintro ⟨X,hX,hit⟩
    refine ⟨X.image f,image_mono f hX,fun j hj => ?_⟩
    rw [← image_inter _ _ inj,card_image_of_injective _ inj,hit j hj]

end
end OPR14.Encoding
