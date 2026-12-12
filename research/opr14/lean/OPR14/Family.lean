import OPR14.Gap
import OPR14.Flat

/-! Integer specialization of the additive estimates at a unit budget.
The two labels of an item are its denominator and its index, or any
other distinct identifiers. The only anchor has label zero. -/
set_option autoImplicit false
namespace OPR14.Gap
noncomputable section
open Finset

structure Family (ι : Type) where
  O : Finset ι
  den : ι → ℕ
  flag : ℕ
  limit : ℕ
  demand : ℕ
  nonempty : 0 < O.card
  range_den : ∀ i ∈ O, 2 ≤ den i ∧ den i ≤ limit
  flags : flag = 1 ∨ flag = 2
  enough : 3 ≤ limit
  fit : demand ≤ O.card

def anchor : Finset ℕ := {0}
theorem anchor_card : anchor.card = 1 := by simp [anchor]

namespace Family
variable {ι : Type} [DecidableEq ι] (x : Family ι)

def h (_i : ι) : ℝ := x.flag
def d (i : ι) : ℝ := x.den i
def r (i : ι) : ℝ := 1/x.d i
def scale := 4*x.O.card
def level := x.scale+2*x.limit+2
def target := x.scale+x.level*x.demand-x.O.card*x.flag
def nominal (i : ι) := x.level-x.flag*x.den i
def width (i : ι) := x.scale*x.den i
def policy (S : Finset ι) (z : ℝ) :=
  Holds x.O S anchor ∅ x.h x.d 1 x.scale x.level x.demand z
def reachable (z : ℝ) :=
  ∃ S ⊆ x.O, ∃ Q ⊆ anchor, S.card+Q.card ≤ x.demand+anchor.card ∧
    Holds x.O S anchor Q x.h x.d 1 x.scale x.level x.demand z

omit [DecidableEq ι] in
theorem anchor_data : AnchorData x.O anchor x.h x.d x.r 1 x.scale x.level := by
  have hm := x.nonempty
  have ht := x.enough
  have hs : (x.scale:ℝ) = 4*x.O.card := by simp [scale]
  have hl : (x.level:ℝ) = x.scale+2*x.limit+2 := by simp [level]
  refine ⟨?_,?_,by simp [anchor_card],by simp [anchor_card],?_,?_,?_⟩
  · intro i hi
    have le : (2:ℝ) ≤ x.d i := by unfold d;exact_mod_cast (x.range_den i hi).1
    have pos : 0 < x.d i := by linarith
    exact ⟨by unfold r;positivity,(div_le_one pos).mpr (by linarith),mul_div_cancel₀ _ pos.ne'⟩
  · intro i hi
    rcases x.flags with h|h <;> norm_num [Family.h,h]
  · have he : (1:ℝ) ≤ x.O.card := by exact_mod_cast hm
    linarith
  · linarith [Nat.cast_nonneg (α:=ℝ) x.O.card]
  · linarith [Nat.cast_nonneg (α:=ℝ) x.limit]

omit [DecidableEq ι] in
theorem integer_bounds (i) (hi : i ∈ x.O) :
    0 < x.level-1 ∧ x.target ≤ x.scale+x.level*x.O.card ∧
    x.nominal i ≤ x.level ∧ 0 < x.width i ∧ x.width i ≤ x.scale*x.limit := by
  have h := x.enough
  have hd := x.range_den i hi
  refine ⟨by unfold level;omega,(Nat.sub_le _ _).trans
    (Nat.add_le_add_left (Nat.mul_le_mul_left _ x.fit) _),Nat.sub_le _ _,?_,?_⟩
  · exact Nat.mul_pos (Nat.mul_pos (by decide) x.nonempty) (by omega)
  · exact Nat.mul_le_mul_left _ hd.2

/-- At every slack z, the split decision problem equals the original
one-group game with bounded integer prices at threshold target + z. -/
theorem game (z : ℝ) :
    x.reachable z ↔
      Single (x.O.disjSum anchor) 1 (↑(x.level-1:ℕ)) ((x.target:ℝ)+z) (x.demand+1)
        (Sum.elim (fun i => (x.nominal i:ℝ)) (fun _ => 0))
        (Sum.elim (fun i => (x.width i:ℝ)) (fun _ => x.scale)) := by
  have hf : x.flag ≤ 2 := by rcases x.flags with h|h <;> omega
  have ht : x.O.card*x.flag ≤ x.scale+x.level*x.demand :=
    le_trans (by rw [scale,mul_comm 4]; exact Nat.mul_le_mul_left x.O.card (hf.trans (by decide)) :
      x.O.card*x.flag ≤ x.scale) (Nat.le_add_right _ _)
  have cast : (x.target:ℝ) =
      x.scale * (1:ℝ) + x.level*x.demand - ∑ i ∈ x.O, x.h i := by
    rw [target,Nat.cast_sub ht,Nat.cast_add,Nat.cast_mul,Nat.cast_mul,mul_one]
    simp only [Family.h,sum_const,nsmul_eq_mul]
  have hl : 1 ≤ x.level := by unfold level;omega
  rw [cast,Nat.cast_sub hl,Nat.cast_one,← anchor_card]
  change Wins x.O anchor _ _ _ _ _ _ _ _ ↔ _
  rw [wins_single]
  apply single_congr
  rintro (i|j) hi
  · have ub := (x.range_den i (inl_mem_disjSum.mp hi)).2
    have le : x.flag*x.den i ≤ x.level :=
      (Nat.mul_le_mul hf ub).trans (by unfold level;omega)
    simp [nominal,width,Family.h,d,Nat.cast_sub le]
  · exact ⟨rfl,rfl⟩

theorem least {S : Finset ι} (hs : S ⊆ x.O) (size : S.card ≤ x.demand)
    (best : x.policy S 0) (z : ℝ) : x.reachable z ↔ 0 ≤ z := by
  constructor
  · rintro ⟨Y,hy,Q,hq,_,ok⟩
    exact nonnegative x.anchor_data hy hq ok
  · intro hz
    refine ⟨S,hs,∅,empty_subset _,by simp;omega,?_⟩
    intro δ α sce
    obtain ⟨T,U,ht,hu,ct,cost⟩ := best δ α sce
    exact ⟨T,U,ht,hu,ct,cost.trans (by linarith)⟩

theorem forced {w : ℝ} (hf : x.flag = 2) (small : w ≤ 1)
    (empty : ∀ z, x.policy ∅ z ↔ w ≤ z) (z : ℝ) : x.reachable z ↔ w ≤ z := by
  constructor
  · rintro ⟨Y,hy,Q,hq,_,ok⟩
    by_cases both : Y = ∅ ∧ Q = ∅
    · obtain ⟨rfl,rfl⟩ := both
      exact (empty z).mp ok
    have lb := necessary x.anchor_data hy hq ok
    have premium : (∑ i ∈ Y, (x.h i-1)) = (Y.card:ℝ) := by
      simp [Family.h,hf]
      ring
    have margin : (1:ℝ) ≤ x.level - 1 - x.scale := by
      simp only [level,Nat.cast_add,Nat.cast_mul,Nat.cast_ofNat]
      linarith [Nat.cast_nonneg (α:=ℝ) x.limit]
    have count : 1 ≤ Y.card + Q.card := by
      simp only [← card_eq_zero] at both
      omega
    have ct : (1:ℝ) ≤ Y.card + (Q.card:ℝ) := by exact_mod_cast count
    rw [premium] at lb
    linarith [mul_le_mul_of_nonneg_left margin (Nat.cast_nonneg (α:=ℝ) Q.card)]
  · intro h
    exact ⟨∅,empty_subset _,∅,empty_subset _,by simp,(empty z).mpr h⟩

/-- The denominator-three item absorbs the entire small surplus. -/
theorem near {S : Finset ι} (hs : S ⊆ x.O) (opt : ∀ i ∈ S, x.h i = 1)
    {j : ι} (hj : j ∈ x.O \ S) (at_three : x.den j = 3)
    (floor : ∀ i ∈ x.O \ S, 3 ≤ x.den i)
    {Δ : ℝ} (cut : 0 ≤ Δ ∧ Δ ≤ 1/3)
    (mass : (∑ i ∈ x.O \ S, x.r i) = (x.demand:ℝ) - S.card + Δ)
    (z : ℝ) : x.policy S z ↔ x.flag*3*Δ ≤ z := by
  have f : (x.flag:ℝ) ≤ 2 := by rcases x.flags with h|h <;> norm_num [h]
  refine policy_value x.anchor_data hs opt (j:=j) hj ?_ ?_ ?_ ?_ mass
  · simp [Family.h,d,at_three]
  · have lim : (3:ℝ) ≤ x.limit := by exact_mod_cast x.enough
    simp only [level,Nat.cast_add,Nat.cast_mul,Nat.cast_ofNat]
    linarith
  · intro i hi
    have low : (3:ℝ) ≤ x.d i := by unfold d; exact_mod_cast floor i hi
    have cap : x.r i ≤ 1/3 := one_div_le_one_div_of_le (by norm_num) low
    unfold Family.h
    linarith [mul_le_mul_of_nonneg_left cap (Nat.cast_nonneg (α:=ℝ) x.flag)]
  · simpa [r,d,at_three] using cut

theorem equal {S : Finset ι} (hs : S ⊆ x.O) (opt : ∀ i ∈ S, x.h i = 1)
    (mass : (∑ i ∈ x.O \ S, x.r i) = (x.demand:ℝ) - S.card)
    (z : ℝ) : x.policy S z ↔ 0 ≤ z := by
  constructor
  · exact nonnegative x.anchor_data hs (empty_subset _)
  intro hz
  have hit := (first_iff (P:=x.demand) x.anchor_data hs (empty_subset anchor)).mpr
    ⟨rfl,opt,mass.symm⟩
  intro δ α sce
  obtain ⟨T,U,ht,hu,ct,cost⟩ := hit δ α sce
  exact ⟨T,U,ht,hu,ct,cost.trans (by linarith)⟩

end Family
end
end OPR14.Gap
