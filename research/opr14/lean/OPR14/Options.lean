import OPR14.Pairs
import OPR14.Decisions

/-! One option per legal local early set. The proof bounds the number
of options by the sum of local binomial coefficients and the size of
each option's cut set by twice the group size. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset OPR14.Buckets

def nom (u : Group) := fun i : Index u => (u.items.get i).nominal
def width (u : Group) := fun i : Index u => (u.items.get i).width

def earlySets (u : Group) : Finset (Finset (Index u)) :=
  (range (u.quota+1)).biUnion fun s => powersetCard s univ

theorem early_mem (u : Group) (S : Finset (Index u)) :
    S ∈ earlySets u ↔ S.card ≤ u.quota := by
  simp only [earlySets,mem_biUnion,mem_range,mem_powersetCard,subset_univ,true_and]
  exact ⟨fun ⟨s,lt,eq⟩ => by omega,fun h => ⟨_,Nat.lt_succ_of_le h,rfl⟩⟩

theorem raw_sorted (u : Group) (a : ℝ) (S : Finset (Index u)) :
    ∃ ts, Sorted ts ∧ ∃ ss, Paired (nom u) (width u) a (univ \ S) ss ∧ ss.Perm ts := by
  obtain ⟨ss,h⟩ := paired_exists (nom u) (width u) a (univ \ S)
  obtain ⟨ts,p,q⟩ := sorted_exists ss
  exact ⟨ts,q,ss,h,p⟩

def localOption (u : Group) (a : ℝ) (S : Finset (Index u)) : OptionData :=
  ⟨earlyCost u S,(u.quota-S.card : ℕ),Classical.choose (raw_sorted u a S)⟩

def options (u : Group) (a : ℝ) : Finset OptionData := by
  classical
  exact (earlySets u).image (localOption u a)

variable {u : Group} {a b θ z : ℝ} {o : OptionData}

theorem option_mem :
    o ∈ options u a ↔ ∃ S ∈ earlySets u, localOption u a S = o := by
  classical
  exact mem_image

theorem options_nonempty (u : Group) (a : ℝ) : (options u a).Nonempty :=
  ⟨_,option_mem.mpr ⟨∅,(early_mem _ _).mpr (by simp),rfl⟩⟩

theorem option_count (u : Group) (a : ℝ) :
    (options u a).card ≤ ∑ s ∈ range (u.quota+1), u.items.length.choose s := by
  classical
  unfold options earlySets
  refine card_image_le.trans (card_biUnion_le.trans ?_)
  simp [card_powersetCard,Index]

theorem option_size (h : o ∈ options u a) : o.events.card ≤ 2*u.items.length := by
  obtain ⟨S,_,rfl⟩ := option_mem.mp h
  obtain ⟨_,ss,p,perm⟩ := Classical.choose_spec (raw_sorted u a S)
  refine (cuts_size _ _).trans ?_
  simp only [localOption,← perm.length_eq,p.size]
  exact Nat.mul_le_mul_left _ ((card_le_univ _).trans (by simp [Index]))

theorem option_valid (h : o ∈ options u a) (fit : u.quota ≤ u.items.length)
    (cell : Stratum (width u) a b) : o.Valid a b := by
  obtain ⟨S,_,rfl⟩ := option_mem.mp h
  obtain ⟨sort,ss,p,perm⟩ := Classical.choose_spec (raw_sorted u a S)
  refine ⟨sort,fun s hs => p.lengths cell s (perm.mem_iff.mpr hs),Nat.cast_nonneg _,?_⟩
  intro t _ _
  simp only [localOption,← perm_capacity perm,p.room,card_sdiff_of_subset (subset_univ _),
    card_univ,Index,Fintype.card_fin,Nat.cast_le]
  omega

theorem restricted_sum {ι : Type} [DecidableEq ι] [Fintype ι]
    {S : Finset ι} {y : ι → ℝ} (off : ∀ i ∈ S, y i = 0) :
    ∑ i ∈ univ \ S, y i = ∑ i, y i := by
  rw [sum_sdiff_eq_sub (subset_univ _),sum_eq_zero off,sub_zero]

theorem early_encode (cell : Stratum (width u) a b) (ha : a ≤ θ) (hb : θ ≤ b)
    (h : Packed θ u.items u.quota z) :
    ∃ o ∈ options u a, ∃ w, Filled θ o.parts o.quota w ∧ o.fee+w = z := by
  have ht := cell.1.trans ha
  obtain ⟨S,hs,y,hy,off,mass,cost⟩ := (packed_iff _ ht _).mp h
  obtain ⟨_,ss,p,perm⟩ := Classical.choose_spec (raw_sorted u a S)
  have box : Box (univ \ S) y := fun i _ => hy i (mem_univ _)
  have fill := perm_filled perm (p.encode cell ha hb box)
  have none (i) (hi : i ∈ S) : lateCost (nom u i) (width u i) θ (y i) = 0 := by
    simp [off i hi,lateCost,max_eq_left (neg_nonpos.mpr ht)]
  rw [restricted_sum off,restricted_sum none,mass] at fill
  exact ⟨_,option_mem.mpr ⟨S,(early_mem _ _).mpr hs,rfl⟩,_,fill,cost⟩

theorem early_decode (cell : Stratum (width u) a b) (ha : a ≤ θ) (hb : θ ≤ b)
    (h : o ∈ options u a) (fill : Filled θ o.parts o.quota z) :
    ∃ w ≤ o.fee+z, Packed θ u.items u.quota w := by
  obtain ⟨S,hs,rfl⟩ := option_mem.mp h
  obtain ⟨_,ss,p,perm⟩ := Classical.choose_spec (raw_sorted u a S)
  have ht := cell.1.trans ha
  obtain ⟨y,hy,mass,cost⟩ := p.decode cell ha hb (perm_filled perm.symm fill)
  let v := fun i => if i ∈ S then 0 else y i
  have off (i) (hi : i ∈ S) : v i = 0 := ite_eq_left hi
  have keep (i) (hi : i ∈ univ \ S) : v i = y i := ite_eq_right (mem_sdiff.mp hi).2
  have box : Box univ v := by
    intro i hi
    by_cases h : i ∈ S
    · rw [off i h]; exact ⟨le_rfl,zero_le_one⟩
    · have rem := mem_sdiff.mpr ⟨hi,h⟩
      rw [keep i rem]
      exact hy i rem
  have none (i) (hi : i ∈ S) : lateCost (nom u i) (width u i) θ (v i) = 0 := by
    simp [off i hi,lateCost,max_eq_left (neg_nonpos.mpr ht)]
  have ub : paid u θ v ≤ z := by
    change (∑ i, lateCost (nom u i) (width u i) θ (v i)) ≤ z
    rw [← restricted_sum none]
    exact le_trans (sum_le_sum fun i hi => (show lateCost (nom u i) (width u i) θ (v i) ≤
      lateCost (nom u i) (width u i) θ (y i) by rw [keep i hi])) cost
  refine ⟨_,add_le_add le_rfl ub,(packed_iff _ ht _).mpr
    ⟨S,(early_mem _ _).mp hs,v,box,off,?_,rfl⟩⟩
  rw [← restricted_sum off,sum_congr rfl keep]
  exact mass

end
end OPR14.Scan
