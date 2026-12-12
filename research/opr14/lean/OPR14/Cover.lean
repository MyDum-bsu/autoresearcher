import OPR14.Projection

/-! The constructive direction of H1, including arbitrary many filler
copies. The input format uses labelled disjoint blocks. The markers are
the triple items, and the other members of a block are correction items. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

variable {ι ν κ : Type} [DecidableEq ι]

def Corrected (e : ι) (B : Finset ι) (r : ι → ℝ) (goal : ℝ) : Prop :=
  e ∈ B ∧ ∃ P k t : ℕ, 0 < P ∧ 0 < k ∧ (P : ℝ)*goal = t ∧
    k*t = (B.erase e).card*P+1 ∧ (k : ℝ)*P*r e = 1 ∧
    ∀ i ∈ B.erase e, (k : ℝ)*r i = 1

theorem corrected_sum {e : ι} {B : Finset ι} {r : ι → ℝ} {goal : ℝ}
    (block : Corrected e B r goal) : ∑ i ∈ B, r i = goal := by
  obtain ⟨he,P,k,t,hp,hk,ht,eq,main,copies⟩ := block
  have hkp : (k : ℝ)*P ≠ 0 := by positivity
  have corr : (k : ℝ)*(∑ i ∈ B.erase e, r i) = (B.erase e).card := by
    rw [mul_sum]
    calc
      _ = ∑ _i ∈ B.erase e, (1 : ℝ) := sum_congr rfl copies
      _ = _ := by simp
  have inv : (k : ℝ)*t = ((B.erase e).card : ℝ)*P+1 := by exact_mod_cast eq
  apply mul_left_cancel₀ hkp
  rw [← add_sum_erase B r he]
  linear_combination main + P*corr - inv - k*ht

structure Blocks (V : Finset ν) (O E : Finset ι) (I F : ν → Finset ι)
    (p : ν → ℕ) (h r : ι → ℝ) (W : ℕ) (base : Finset ι) (B : ι → Finset ι) : Prop where
  size : base.card = W
  sub : base ⊆ O
  fillers : (O \ base).card = 2*W
  halves : ∀ i ∈ O \ base, r i = 1/2
  mandatory : ∀ i ∈ O, h i ≠ 1 → i ∈ V.biUnion F
  forceBase : V.biUnion F ⊆ base
  forceDisjoint : (V : Set ν).PairwiseDisjoint F
  forceMass : ∀ j ∈ V, ∀ i ∈ F j, (p j : ℝ) * r i = 1
  blockBase : ∀ e ∈ E, B e ⊆ base
  blockDisjoint : (E : Set ι).PairwiseDisjoint B
  cross : Disjoint (V.biUnion F) (E.biUnion B)
  correction : ∀ e ∈ E, Corrected e (B e) r
    (∑ j ∈ V, if e ∈ I j then (1 : ℝ) / p j else 0)

variable {V : Finset ν} {O E base : Finset ι} {I F : ν → Finset ι}
    {p : ν → ℕ} {h r : ι → ℝ} {W : ℕ} {B : ι → Finset ι}

theorem forced_sum (rows : Rows V O E I F p h r) (bl : Blocks V O E I F p h r W base B) :
    (∑ i ∈ V.biUnion F, r i) = ∑ j ∈ V, (1 - (1 : ℝ)/p j) := by
  rw [sum_biUnion bl.forceDisjoint]
  refine sum_congr rfl fun j hj => ?_
  have hpos := (rows.prime j hj).one_lt
  have hn : (p j : ℝ) ≠ 0 := by positivity
  apply mul_left_cancel₀ hn
  rw [mul_sum,mul_sub,mul_one,mul_div_cancel₀ _ hn]
  calc
    _ = ∑ _i ∈ F j, (1:ℝ) := sum_congr rfl (bl.forceMass j hj)
    _ = _ := by
      rw [sum_const,nsmul_eq_mul,mul_one,rows.count j hj,Nat.cast_sub (by omega),Nat.cast_one]

theorem chosen_sum (bl : Blocks V O E I F p h r W base B)
    {X : Finset ι} (sub : X ⊆ E) (cover : ∀ j ∈ V, (X ∩ I j).card = 1) :
    (∑ i ∈ X.biUnion B, r i) = ∑ j ∈ V, (1:ℝ) / p j := by
  have pair : (X : Set ι).PairwiseDisjoint B :=
    fun _ he _ hf hne => bl.blockDisjoint (sub he) (sub hf) hne
  rw [sum_biUnion pair]
  calc
    _ = ∑ e ∈ X, ∑ j ∈ V, if e ∈ I j then (1:ℝ)/p j else 0 :=
      sum_congr rfl fun e he => corrected_sum (bl.correction e (sub he))
    _ = _ := by
      rw [sum_comm]
      refine sum_congr rfl fun j hj => ?_
      rw [sum_ite_mem, sum_const,cover j hj,one_smul]

theorem target_of_cover (rows : Rows V O E I F p h r)
    (bl : Blocks V O E I F p h r W base B) (hr : ∀ i ∈ O, r i ≤ 1)
    (sol : Cover V E I) : Target O h r W := by
  obtain ⟨X,hx,hcover⟩ := sol
  let Y := V.biUnion F ∪ X.biUnion B
  have sub : X.biUnion B ⊆ E.biUnion B := by
    intro i hi
    obtain ⟨e,he,hb⟩ := mem_biUnion.mp hi
    exact mem_biUnion.mpr ⟨e,hx he,hb⟩
  have subY : Y ⊆ base := by
    apply union_subset bl.forceBase
    intro i hi
    obtain ⟨e,he,hb⟩ := mem_biUnion.mp hi
    exact bl.blockBase e (hx he) hb
  have value : (∑ i ∈ Y, r i) = (V.card : ℝ) := by
    dsimp [Y]
    rw [sum_union (bl.cross.mono_right sub),forced_sum rows bl,chosen_sum bl hx hcover,
        ← sum_add_distrib]
    simp
  have large : V.card ≤ Y.card := by
    have aux : (V.card : ℝ) ≤ (Y.card : ℝ) := by
      rw [← value]
      calc
        _ ≤ ∑ _i ∈ Y, (1:ℝ) := sum_le_sum fun i hi => hr i (bl.sub (subY hi))
        _ = _ := by simp
    exact_mod_cast aux
  have small : Y.card ≤ W := bl.size ▸ card_le_card subY
  let n := 2*(W+V.card-Y.card)
  have fit : n ≤ (O \ base).card := by rw [bl.fillers]; dsimp [n]; omega
  obtain ⟨H,_,hh,ch,_,_⟩ := price_cut (fun _ : ι => 0) n fit
  have dis : Disjoint Y H := by
    rw [disjoint_left]
    exact fun i hi h => (mem_sdiff.mp (hh h)).2 (subY hi)
  have hv : (∑ i ∈ H, (1-r i)) = (n : ℝ)*(1/2) := by
    calc
      _ = ∑ _i ∈ H, (1/2:ℝ) := sum_congr rfl fun i hi => by rw [bl.halves i (hh hi)]; norm_num
      _ = _ := by rw [sum_const,nsmul_eq_mul,ch]
  refine ⟨Y ∪ H, union_subset (subY.trans bl.sub) (hh.trans sdiff_subset),?_,?_⟩
  · intro i hi hne
    exact mem_union_left _ (mem_union_left _ (bl.mandatory i hi hne))
  · rw [sum_union dis,hv,sum_sub_distrib,sum_const,nsmul_eq_mul,mul_one,value]
    dsimp [n]
    rw [Nat.cast_mul,Nat.cast_sub (by omega),Nat.cast_add]
    ring

/-- A game/cover equivalence, conditional on local facts about the construction.
No assumption ties the choice of a correction copy to that of its marker. -/
theorem game_iff_cover [DecidableEq κ] {A : Finset κ} {g M L : ℝ} {d : ι → ℝ}
    (data : AnchorData O A h d r g M L) (rows : Rows V O E I F p h r)
    (bl : Blocks V O E I F p h r W base B) :
    Reduction O A h d g M L (O.card-W) ↔ Cover V E I := by
  have hw : W ≤ O.card := bl.size ▸ card_le_card bl.sub
  rw [reduction_iff data hw]
  exact ⟨cover_of_target rows (fun i hi => (data.reciprocals i hi).1),
    target_of_cover rows bl (fun i hi => (data.reciprocals i hi).2.1)⟩

end
end OPR14
