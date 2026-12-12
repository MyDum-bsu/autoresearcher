import OPR14.Family
import OPR14.CRT

/-! Both gaps of Proposition 8 as exact binary game thresholds. -/
set_option autoImplicit false
namespace OPR14.Gap
noncomputable section
open Finset

abbrev Block := ℕ ⊕ ℕ
abbrev Label := Copy ⊕ Block
def bound (t : ℕ) := t * (32*(t+1)^2)

/-- A second list of the same length and exactly integral reciprocal sum.
Use pairs of halves for the first k-1 units, then one equal-share block. -/
theorem balance {k m : ℕ} (hk : 0 < k) (hm : 2*k ≤ m) :
    ∃ (Z : Finset Block) (d : Block → ℕ), Z.card = m ∧
      (∀ i ∈ Z, 2 ≤ d i ∧ d i ≤ m) ∧ (∑ i ∈ Z, (1:ℝ)/d i) = k := by
  let a := 2*(k-1)
  let b := m-a
  have pos : 2 ≤ b := by unfold b a;omega
  have hb : (b:ℝ) ≠ 0 := by exact_mod_cast (show b ≠ 0 by omega)
  refine ⟨(range a).disjSum (range b), Sum.elim (fun _ => 2) (fun _ => b),?_,?_,?_⟩
  · rw [card_disjSum,card_range,card_range]
    unfold b a
    omega
  · rintro (i|j) _
    · exact ⟨le_rfl,by change 2 ≤ m;omega⟩
    · exact ⟨pos,Nat.sub_le _ _⟩
  · rw [sum_disjSum]
    simp only [Sum.elim_inl,Sum.elim_inr,sum_const,nsmul_eq_mul,card_range,
      mul_div_cancel₀ _ hb,Nat.cast_ofNat]
    rw [show a = 2*(k-1) from rfl,Nat.cast_mul,Nat.cast_sub hk,Nat.cast_one,Nat.cast_ofNat]
    ring

theorem small_excess {Q t : ℕ} (ht : 2 ≤ t) (large : 3^t ≤ Q) :
    (0:ℝ) < 1/Q ∧ (1:ℝ)/Q ≤ 1/9 := by
  have n : (9:ℝ) ≤ Q := by
    exact_mod_cast ((Nat.pow_le_pow_right (by decide : 0 < 3) ht).trans large : 9 ≤ Q)
  exact ⟨one_div_pos.mpr (by linarith),one_div_le_one_div_of_le (by norm_num) n⟩

theorem no_instance (t : ℕ) (ht : 2 ≤ t) :
    ∃ (Q : ℕ) (x : Family Copy), 3^t ≤ Q ∧ x.O.card ≤ bound t ∧
      x.limit ≤ bound t ∧ ∀ z : ℝ, x.reachable z ↔ 6/(Q:ℝ) ≤ z := by
  obtain ⟨O,Q,k,hQ,hk,small,card,three,den,sum⟩ := fractions t ht
  let x : Family Copy :=
    ⟨O, Sigma.fst, 2, 32*(t+1)^2, k, by omega,
      fun i hi => ⟨(by have := (den i hi).1;omega),(den i hi).2⟩,Or.inr rfl,by nlinarith,by omega⟩
  obtain ⟨low,high⟩ := small_excess ht hQ
  have empty (z) : x.policy ∅ z ↔ 6/(Q:ℝ) ≤ z := by
    have val := x.near (empty_subset x.O) (by simp) (j:=(⟨3,0⟩:Copy))
      (by rw [sdiff_empty];exact three) rfl (by
        rw [sdiff_empty]
        exact fun i hi => (den i hi).1) (Δ:=1/Q) ⟨low.le,by linarith⟩
      (by rw [sdiff_empty,card_empty,Nat.cast_zero,sub_zero];exact sum) z
    have eq : (x.flag:ℝ)*3*(1/(Q:ℝ)) = 6/Q := by
      change (↑(2:ℕ):ℝ)*3*(1/(Q:ℝ)) = _
      push_cast
      ring
    rwa [eq] at val
  have short : 6/(Q:ℝ) ≤ 1 := by rw [show (6:ℝ)/Q = 6*(1/Q) by ring];linarith
  exact ⟨Q,x,hQ,card,Nat.le_mul_of_pos_left _ (by omega : 0 < t),x.forced rfl short empty⟩

/-- On one and the same YES instance, two admissible binary decisions
differ by exactly 3/Q, the smaller one being globally optimal. -/
theorem yes_instance (t : ℕ) (ht : 2 ≤ t) :
    ∃ (Q : ℕ) (x : Family Label), 3^t ≤ Q ∧ x.O.card ≤ 2*bound t ∧
      x.limit ≤ bound t ∧ (∀ z : ℝ, x.reachable z ↔ 0 ≤ z) ∧
      ∃ S ⊆ x.O, ∃ T ⊆ x.O, S.card ≤ x.demand ∧ T.card ≤ x.demand ∧ S ≠ T ∧
        (∀ z : ℝ, x.policy S z ↔ 0 ≤ z) ∧
        (∀ z : ℝ, x.policy T z ↔ 3/(Q:ℝ) ≤ z) := by
  obtain ⟨O,Q,k,hQ,hk,small,card,three,den,sum⟩ := fractions t ht
  obtain ⟨Z,d,cz,dz,bal⟩ := balance (m:=O.card) hk (by omega)
  have high : 32*(t+1)^2 ≤ bound t := Nat.le_mul_of_pos_left _ (by omega : 0 < t)
  have enough : 3 ≤ bound t := (den _ three).1.trans ((den _ three).2.trans high)
  let Y := O.disjSum Z
  let D : Label → ℕ := Sum.elim Sigma.fst d
  have size : Y.card = 2*O.card := by rw [show Y = O.disjSum Z from rfl,card_disjSum,cz];omega
  have valid : ∀ i ∈ Y, 2 ≤ D i ∧ D i ≤ bound t := by
    rintro (i|j) hi
    · have le := den i (inl_mem_disjSum.mp hi)
      exact ⟨(by change 2 ≤ i.fst;omega),le.2.trans high⟩
    · have le := dz j (inr_mem_disjSum.mp hi)
      exact ⟨le.1,le.2.trans card⟩
  let x : Family Label := ⟨Y,D,1,bound t,O.card+k,by omega,valid,Or.inl rfl,enough,by omega⟩
  let S := O.disjSum (∅ : Finset Block)
  let T := (∅ : Finset Copy).disjSum Z
  have hs : S ⊆ x.O := disjSum_mono (Subset.refl _) (empty_subset _)
  have ht' : T ⊆ x.O := disjSum_mono (empty_subset _) (Subset.refl _)
  have cs : S.card = O.card := by simp only [S,card_disjSum,card_empty,add_zero]
  have ct : T.card = O.card := by simp only [T,card_disjSum,card_empty,zero_add,cz]
  have sfit : S.card ≤ x.demand := cs.le.trans (Nat.le_add_right _ _)
  have tfit : T.card ≤ x.demand := ct.le.trans (Nat.le_add_right _ _)
  have left : x.O \ S = T := by
    change O.disjSum Z \ O.disjSum (∅ : Finset Block) = _
    rw [remove_joined,sdiff_self,sdiff_empty]
    rfl
  have right : x.O \ T = S := by
    change O.disjSum Z \ (∅ : Finset Copy).disjSum Z = _
    rw [remove_joined,sdiff_empty,sdiff_self]
    rfl
  have good (z : ℝ) : x.policy S z ↔ 0 ≤ z := by
    refine x.equal hs (fun _ _ => by change (↑(1:ℕ):ℝ) = _;norm_num) ?_ z
    rw [left,cs]
    change (∑ i ∈ (∅ : Finset Copy).disjSum Z, x.r i) = (↑(O.card+k:ℕ):ℝ)-O.card
    rw [sum_disjSum,sum_empty,zero_add,Nat.cast_add,add_sub_cancel_left]
    exact bal
  obtain ⟨low,upper⟩ := small_excess ht hQ
  have bad (z : ℝ) : x.policy T z ↔ 3/(Q:ℝ) ≤ z := by
    have first : Sum.inl (⟨3,0⟩:Copy) ∈ x.O \ T := by
      rw [right]
      exact inl_mem_disjSum.mpr three
    have floor : ∀ i ∈ x.O \ T, 3 ≤ x.den i := by
      rw [right]
      rintro (i|j) hi
      · exact (den i (inl_mem_disjSum.mp hi)).1
      · exact (notMem_empty j (inr_mem_disjSum.mp hi)).elim
    have mass : (∑ i ∈ x.O \ T, x.r i) = (x.demand:ℝ)-T.card+1/Q := by
      rw [right,ct]
      change (∑ i ∈ O.disjSum (∅ : Finset Block), x.r i) = (↑(O.card+k:ℕ):ℝ)-O.card+1/Q
      rw [sum_disjSum,sum_empty,add_zero,Nat.cast_add,add_sub_cancel_left]
      exact sum
    have val := x.near ht' (fun _ _ => by change (↑(1:ℕ):ℝ) = _; norm_num)
      first rfl floor ⟨low.le,by linarith⟩ mass z
    have eq : (x.flag:ℝ)*3*(1/(Q:ℝ)) = 3/Q := by
      change (↑(1:ℕ):ℝ)*3*(1/(Q:ℝ)) = _
      push_cast
      ring
    rwa [eq] at val
  have ne : S ≠ T := by
    intro he
    have hit := (good 0).mpr le_rfl
    rw [he,bad] at hit
    linarith [show (3:ℝ)/Q = 3*(1/Q) by ring]
  exact ⟨Q,x,hQ,size.le.trans (Nat.mul_le_mul_left _ card),le_rfl,
    x.least hs sfit ((good 0).mpr le_rfl),S,hs,T,ht',sfit,tfit,ne,good,bad⟩

end
end OPR14.Gap
