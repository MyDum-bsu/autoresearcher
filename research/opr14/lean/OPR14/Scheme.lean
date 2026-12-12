import OPR14.DP

/-! Finite search over common charges and geometric guesses, and a
multiplicative guarantee against a feasible comparator in (2MRS-C). -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

def step (n : ℕ) (ε G : ℝ) : ℝ := ε*G/(n+1)
def cap (n : ℕ) (ε : ℝ) : ℕ := ⌈2*((n : ℝ)+1)/ε⌉₊ + n + 1
def price (g τ : ℝ) (k : ℕ) := charge τ k / g
def score (us : List Group) (g τ : ℝ) (K k : ℕ) :=
  k + spend (price g τ k) τ K us

variable {θ τ z g V U ε G : ℝ} {us : List Group} {K k d : ℕ}

theorem step_pos (n : ℕ) (he : 0 < ε) (hG : 0 < G) : 0 < step n ε G := by
  unfold step
  positivity

theorem step_error (n : ℕ) (ε G : ℝ) :
    ((n : ℝ)+1) * step n ε G = ε*G := by
  unfold step
  rw [mul_div_cancel₀ _ (by positivity : (n : ℝ)+1 ≠ 0)]

theorem cap_room (n : ℕ) (he : 0 < ε) (hG : 0 < G) :
    2*G + ((n : ℝ)+1)*step n ε G ≤ charge (step n ε G) (cap n ε) := by
  have hu := step_pos n he hG
  have lower := mul_le_mul_of_nonneg_right (Nat.le_ceil (2*((n:ℝ)+1)/ε)) hu.le
  have eq : (2*((n:ℝ)+1)/ε)*step n ε G = 2*G := by
    unfold step
    field_simp
  rw [eq] at lower
  unfold charge cap
  rw [Nat.cast_add,Nat.cast_add,Nat.cast_one]
  linarith

theorem score_feasible (hg : 0 < g) (hu : 0 < τ) (fit : score us g τ K k ≤ K) :
    0 ≤ price g τ k ∧ ∃ c, Certificate (price g τ k) us c ∧
      g * price g τ k + c ≤ charge τ (score us g τ K k) := by
  have hp : 0 ≤ price g τ k := div_nonneg (charge_nonneg hu.le k) hg.le
  unfold score at fit ⊢
  obtain ⟨c,hc,hcert⟩ := spend_feasible hp hu (K:=K) (us:=us) (by omega)
  refine ⟨hp,c,hcert,?_⟩
  rw [charge_add,show g * price g τ k = charge τ k from mul_div_cancel₀ _ hg.ne']
  exact add_le_add le_rfl hc

theorem round_all (hg : 0 < g) (ht : 0 ≤ θ) (hu : 0 < τ)
    (cert : Certificate θ us z)
    (fit : g*θ+z+((count us : ℝ)+1)*τ ≤ charge τ K) :
    ∃ k ≤ K, score us g τ K k ≤ K ∧
      charge τ (score us g τ K k) ≤ g*θ+z+((count us : ℝ)+1)*τ := by
  let k := up τ (g*θ)
  have hgθ := mul_nonneg hg.le ht
  have hz := cert.nonneg
  have lo : g*θ ≤ charge τ k := (up_bounds hu hgθ).1
  have hi : charge τ k ≤ g*θ+τ := (up_bounds hu hgθ).2
  have hp : θ ≤ price g τ k := (le_div_iff₀ hg).mpr (by rw [mul_comm];exact lo)
  have room : z + count us*τ ≤ charge τ K := by linarith
  have key := spend_bound ht hu hp cert room
  have cost : charge τ (score us g τ K k) ≤ g*θ+z+((count us : ℝ)+1)*τ := by
    rw [score,charge_add]
    linarith
  have ks := (charge_le hu).mp (cost.trans fit)
  refine ⟨k,?_,ks,cost⟩
  unfold score at ks
  omega

theorem good_guess (hg : 0 < g) (ht : 0 ≤ θ) (he : 0 < ε) (hG : 0 < G)
    (cert : Certificate θ us z) (lo : G ≤ g*θ+z) (hi : g*θ+z ≤ 2*G) :
    let n := count us
    let τ := step n ε G
    let K := cap n ε
    ∃ k ≤ K, score us g τ K k ≤ K ∧ charge τ (score us g τ K k) ≤ (1+ε)*(g*θ+z) := by
  dsimp only
  have room := cap_room (count us) he hG
  obtain ⟨k,hk,fit,cost⟩ := round_all hg ht (step_pos _ he hG) cert
    ((add_le_add hi le_rfl).trans room)
  rw [step_error] at cost
  exact ⟨k,hk,fit,by linarith [mul_le_mul_of_nonneg_left lo he.le]⟩

theorem dyadic (pos : 0 ≤ V) (le : V ≤ U) (hi : U ≤ (2:ℝ)^d*V) :
    ∃ j ≤ d, U/(2:ℝ)^j ≤ V ∧ V ≤ 2*(U/(2:ℝ)^j) := by
  induction d with
  | zero =>
    simp only [pow_zero,one_mul] at hi
    exact ⟨0,le_rfl,by simpa using hi,by simp; linarith⟩
  | succ d ih =>
    by_cases cut : U ≤ (2:ℝ)^d*V
    · obtain ⟨j,hj,h⟩ := ih cut
      exact ⟨j,Nat.le_succ_of_le hj,h⟩
    · refine ⟨d+1,le_rfl,(div_le_iff₀ (by positivity)).mpr (by rw [mul_comm];exact hi),?_⟩
      rw [← mul_div_assoc,pow_succ]
      exact (le_div_iff₀ (by positivity)).mpr (by linarith)

def unitAt (us : List Group) (ε U : ℝ) (j : ℕ) := step (count us) ε (U/2^j)

def trials (us : List Group) (g ε U : ℝ) (d : ℕ) : Finset (ℕ × ℕ) :=
  let K := cap (count us) ε
  ((range (d+1)) ×ˢ (range (K+1))).filter
    (fun x => score us g (unitAt us ε U x.1) K x.2 ≤ K)

def bound (us : List Group) (g ε U : ℝ) (x : ℕ × ℕ) : ℝ :=
  let τ := unitAt us ε U x.1
  charge τ (score us g τ (cap (count us) ε) x.2)

/-- The minimum over the computed grid is attainable up to its charged
upper bound and is within the requested factor of the comparator. No
hypothesis on how the group optima change with the price is needed. -/
theorem scheme (hg : 0 < g) (ht : 0 ≤ θ) (he : 0 < ε) (hU : 0 < U)
    (cert : Certificate θ us z) (low : g*θ+z ≤ U)
    (high : U ≤ count us*(g*θ+z)) (depth : count us ≤ 2^d) :
    ∃ x ∈ trials us g ε U d,
      (∀ w ∈ trials us g ε U d, bound us g ε U x ≤ bound us g ε U w) ∧
      (∃ t ≥ (0 : ℝ), ∃ c, Certificate t us c ∧ g*t + c ≤ bound us g ε U x) ∧
      bound us g ε U x ≤ (1+ε)*(g*θ+z) := by
  have hv := add_nonneg (mul_nonneg hg.le ht) cert.nonneg
  have limit : (count us : ℝ) ≤ (2 : ℝ)^d := by exact_mod_cast depth
  obtain ⟨j,hj,lo,hi⟩ := dyadic hv low (high.trans (mul_le_mul_of_nonneg_right limit hv))
  have guess : 0 < U/(2:ℝ)^j := by positivity
  obtain ⟨k,hk,fit,value⟩ := good_guess hg ht he guess cert lo hi
  have found : (j,k) ∈ trials us g ε U d :=
    mem_filter.mpr ⟨mem_product.mpr ⟨mem_range.mpr (Nat.lt_succ_of_le hj),
      mem_range.mpr (Nat.lt_succ_of_le hk)⟩,fit⟩
  obtain ⟨x,hx,least⟩ := (trials us g ε U d).exists_min_image (bound us g ε U) ⟨_,found⟩
  have pos : 0 < unitAt us ε U x.1 := step_pos _ he (by positivity)
  have safe : score us g (unitAt us ε U x.1) (cap (count us) ε) x.2 ≤ cap (count us) ε :=
    (mem_filter.mp hx).2
  obtain ⟨hp,c,cert',cost⟩ := score_feasible hg pos safe
  exact ⟨x,hx,least,⟨_,hp,c,cert',cost⟩,(least _ found).trans value⟩

end
end OPR14.Buckets
