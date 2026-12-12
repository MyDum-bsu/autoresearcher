import OPR14.Approximation

/-! From one local DP certificate to an indexed early subset and a late
vector, and back. Costs on early positions include no late penalty. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

abbrev Index (u : Group) := Fin u.items.length
def earlyCost (u : Group) (S : Finset (Index u)) := ∑ i ∈ S, (u.items.get i).early
def paid (u : Group) (θ : ℝ) (y : Index u → ℝ) :=
  ∑ i, lateCost (u.items.get i).nominal (u.items.get i).width θ (y i)

def earlyFlag : Choice → Bool
  | .buy => true
  | .late _ => false

def latePart : Choice → ℝ
  | .buy => 0
  | .late y => y

variable {u : Group} {S : Finset (Index u)} {θ z : ℝ}

def ch (S : Finset (Index u)) (y : Index u → ℝ) (i : Index u) : Choice :=
  if i ∈ S then .buy else .late (y i)

theorem separate (f : Index u → Choice) (valid : ∀ i, (f i).Valid) :
    ∃ S : Finset (Index u), ∃ y : Index u → ℝ, Box univ y ∧
      (∀ i ∈ S, y i = 0) ∧ f = ch S y := by
  let S := univ.filter (fun i => earlyFlag (f i) = true)
  refine ⟨S,fun i => latePart (f i),?_,?_,?_⟩
  · intro i _
    have h := valid i
    change 0 ≤ latePart (f i) ∧ latePart (f i) ≤ 1
    cases e : f i with
    | buy => exact ⟨le_rfl,zero_le_one⟩
    | late y => rw [e] at h; exact h
  · intro i hi
    have h := (mem_filter.mp hi).2
    change latePart (f i) = 0
    cases e : f i with
    | buy => rfl
    | late y => simp [e,earlyFlag] at h
  · funext i
    simp only [ch,S,mem_filter,mem_univ,true_and]
    cases f i <;> simp [earlyFlag,latePart]

theorem ch_spec {y : Index u → ℝ} (ht : 0 ≤ θ) (hy : Box univ y)
    (off : ∀ i ∈ S, y i = 0) :
    (∀ i, (ch S y i).Valid) ∧ (∑ i, (ch S y i).mass) = (S.card : ℝ) + ∑ i, y i ∧
    (∑ i, (ch S y i).cost (u.items.get i) θ) = earlyCost u S + paid u θ y := by
  refine ⟨?_,?_,?_⟩
  · intro i
    unfold ch
    split
    · exact ⟨zero_le_one,le_rfl⟩
    · exact hy i (mem_univ _)
  · have part (i) : (ch S y i).mass = (if i ∈ S then (1:ℝ) else 0) + y i := by
      by_cases h : i ∈ S
      · simp [ch,h,off i h,Choice.mass]
      · simp [ch,h,Choice.mass]
    simp_rw [part]
    rw [sum_add_distrib,sum_ite_mem,univ_inter,sum_const,nsmul_eq_mul,mul_one]
  · have part (i) : (ch S y i).cost (u.items.get i) θ =
        (if i ∈ S then (u.items.get i).early else 0) +
          lateCost (u.items.get i).nominal (u.items.get i).width θ (y i) := by
      by_cases h : i ∈ S
      · simp [ch,h,off i h,Choice.cost,lateCost,max_eq_left (neg_nonpos.mpr ht)]
      · simp [ch,h,Choice.cost]
    simp_rw [part]
    rw [sum_add_distrib,sum_ite_mem,univ_inter]
    rfl

theorem packed_iff (u : Group) (ht : 0 ≤ θ) (z : ℝ) :
    Packed θ u.items u.quota z ↔
    ∃ S : Finset (Index u), S.card ≤ u.quota ∧ ∃ y : Index u → ℝ, Box univ y ∧
      (∀ i ∈ S, y i = 0) ∧ (∑ i, y i) = ((u.quota-S.card : ℕ):ℝ) ∧
      earlyCost u S + paid u θ y = z := by
  constructor
  · intro h
    obtain ⟨f,hf,hm,hc⟩ := h.to_vector
    obtain ⟨S,y,hy,off,rfl⟩ := separate (u:=u) f hf
    obtain ⟨_,mass,cost⟩ := ch_spec ht hy off
    have hs : S.card ≤ u.quota := by
      have le : (S.card:ℝ) ≤ u.quota := by
        have h0 : 0 ≤ ∑ i, y i := sum_nonneg fun i hi => (hy i hi).1
        linarith
      exact_mod_cast le
    exact ⟨S,hs,y,hy,off,by rw [Nat.cast_sub hs]; linarith,cost.symm.trans hc⟩
  · rintro ⟨S,hs,y,hy,off,hm,rfl⟩
    obtain ⟨valid,mass,cost⟩ := ch_spec ht hy off
    have pack := Packed.of_vector θ u.items (ch S y) valid
    rw [cost,mass,hm,Nat.cast_sub hs,add_sub_cancel] at pack
    exact pack

end
end OPR14.Buckets
