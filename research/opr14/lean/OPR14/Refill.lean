import OPR14.Game

/-! Exchange of fractional early mass at fixed late vector and exact
quota coverage after rounding with an arbitrary common threshold. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset

variable {ι : Type*} [Fintype ι] {x y : ι → ℝ} {p : ℕ} {r : ℝ}

def Row (x y : ι → ℝ) (p : ℕ) : Prop :=
  (∀ i, 0 ≤ x i ∧ 0 ≤ y i ∧ x i+y i ≤ 1) ∧ (∑ i, (x i+y i)) = p

def loose (x y : ι → ℝ) := univ.filter fun i => 0 < x i ∧ x i + y i < 1

theorem mem_loose {i : ι} : i ∈ loose x y ↔ 0 < x i ∧ x i+y i < 1 := by
  simp [loose]

theorem exchange (C : ι → ℝ) (h : Row x y p) {i j : ι}
    (hi : i ∈ loose x y) (hj : j ∈ loose x y) (ne : i ≠ j) (le : C i ≤ C j) :
    ∃ w, Row w y p ∧ (∑ k, C k*w k) ≤ ∑ k, C k*x k ∧
      (loose w y).card < (loose x y).card := by
  classical
  obtain ⟨ip,is⟩ := mem_loose.mp hi
  obtain ⟨jp,js⟩ := mem_loose.mp hj
  let d := min (1-(x i+y i)) (x j)
  have pos : 0 < d := lt_min (by linarith) jp
  have fit : d ≤ 1-(x i+y i) := min_le_left _ _
  have room : d ≤ x j := min_le_right _ _
  let w := fun k => x k + (if i = k then d else 0) - (if j = k then d else 0)
  have wi : w i = x i+d := by simp [w,ne.symm]
  have wj : w j = x j-d := by simp [w,ne]
  have other (k) (a : i ≠ k) (b : j ≠ k) : w k = x k := by simp [w,a,b]
  refine ⟨w,⟨?_,?_⟩,?_,?_⟩
  · intro k
    obtain ⟨xn,yn,cap⟩ := h.1 k
    refine ⟨?_,yn,?_⟩
    · by_cases a : i = k
      · rw [← a,wi]; linarith
      by_cases b : j = k
      · rw [← b,wj]; linarith
      rwa [other k a b]
    · by_cases a : i = k
      · rw [← a,wi]; linarith
      by_cases b : j = k
      · rw [← b,wj]; linarith
      rwa [other k a b]
  · rw [← h.2]
    simp only [w,sum_add_distrib,sum_sub_distrib,sum_ite_eq,mem_univ,ite_true]
    ring
  · simp only [w,mul_sub,mul_add,mul_ite,mul_zero,sum_sub_distrib,sum_add_distrib,
      sum_ite_eq,mem_univ,ite_true]
    linarith [mul_le_mul_of_nonneg_right le pos.le]
  · apply card_lt_card
    refine ⟨?_,?_⟩
    · intro k hk
      by_cases a : i = k
      · exact a ▸ hi
      by_cases b : j = k
      · exact b ▸ hj
      rw [mem_loose,other k a b] at hk
      exact mem_loose.mpr hk
    · intro sub
      have a := (mem_loose.mp (sub hi)).2
      have b := (mem_loose.mp (sub hj)).1
      rw [wi] at a
      rw [wj] at b
      rcases min_choice (1-(x i+y i)) (x j) with e|e <;> change d = _ at e <;> linarith

theorem refill (C : ι → ℝ) (h : Row x y p) :
    ∃ w, Row w y p ∧ (∑ k, C k*w k) ≤ ∑ k, C k*x k ∧ (loose w y).card ≤ 1 := by
  classical
  suffices ∀ m : ℕ, ∀ v, Row v y p → (loose v y).card ≤ m →
      ∃ w, Row w y p ∧ (∑ k, C k*w k) ≤ ∑ k, C k*v k ∧ (loose w y).card ≤ 1 by
    exact this _ x h le_rfl
  intro m
  induction m with
  | zero =>
    intro v hv hm
    exact ⟨v,hv,le_rfl,by omega⟩
  | succ m ih =>
    intro v hv hm
    by_cases small : (loose v y).card ≤ 1
    · exact ⟨v,hv,le_rfl,small⟩
    obtain ⟨i,hi,j,hj,ne⟩ := one_lt_card.mp (lt_of_not_ge small)
    have step : ∃ w, Row w y p ∧ (∑ k, C k*w k) ≤ ∑ k, C k*v k ∧
        (loose w y).card < (loose v y).card := by
      rcases le_total (C i) (C j) with le|le
      · exact exchange C hv hi hj ne le
      · exact exchange C hv hj hi ne.symm le
    obtain ⟨w,hw,cost,less⟩ := step
    obtain ⟨z,hz,best,size⟩ := ih w hw (by omega)
    exact ⟨z,hz,best.trans cost,size⟩

def pick (x y r : ℝ) : Choice :=
  if r < x then .buy else .late (min 1 (y/(1-r)))

theorem pick_valid {a b : ℝ} (hr : r < 1) (hy : 0 ≤ b) :
    (pick a b r).Valid := by
  unfold pick
  split
  · exact ⟨zero_le_one,le_rfl⟩
  · exact ⟨le_min zero_le_one (div_nonneg hy (by linarith)),min_le_left _ _⟩

theorem coverage (h : Row x y p) (thin : (loose x y).card ≤ 1)
    (lo : 0 ≤ r) (hr : r < 1) :
    (p:ℝ) ≤ ∑ i, (pick (x i) (y i) r).mass := by
  classical
  let small := univ.filter fun i => x i ≤ r ∧ y i < 1-r
  let full := univ \ small
  have ss : small ⊆ univ := subset_univ _
  let f := fun i => (pick (x i) (y i) r).mass
  have fullmass : ∑ i ∈ full, f i = (full.card:ℝ) := by
    have eq : ∀ i ∈ full, f i = 1 := by
      intro i hi
      have bad := (mem_sdiff.mp hi).2
      simp only [small,mem_filter,mem_univ,true_and] at bad
      unfold f pick
      split
      · rfl
      · rename_i he
        have high : 1-r ≤ y i := le_of_not_gt fun a => bad ⟨le_of_not_gt he,a⟩
        exact min_eq_left ((one_le_div (by linarith : 0 < 1-r)).mpr high)
    rw [sum_congr rfl eq,sum_const,nsmul_eq_mul,mul_one]
  have split : ∑ i, f i = (full.card:ℝ) + ∑ i ∈ small, f i := by
    rw [← fullmass,show full = univ \ small from rfl,sum_sdiff_eq_sub ss,sub_add_cancel]
  change (p:ℝ) ≤ ∑ i, f i
  rw [split]
  by_cases enough : p ≤ full.card
  · exact (show (p:ℝ) ≤ full.card by exact_mod_cast enough).trans
      (le_add_of_nonneg_right (sum_nonneg fun i _ => (pick_valid hr (h.1 i).2.1).1))
  have gap : (full.card:ℝ)+1 ≤ p := by exact_mod_cast Nat.succ_le_of_lt (lt_of_not_ge enough)
  have few : ∑ i ∈ small, x i ≤ r := by
    by_cases some : ∃ i ∈ small, 0 < x i
    · obtain ⟨i,hi,ip⟩ := some
      have inc (j) (hj : j ∈ small) (jp : 0 < x j) : j ∈ loose x y := by
        obtain ⟨a,b⟩ := (mem_filter.mp hj).2
        exact mem_loose.mpr ⟨jp,by linarith⟩
      rw [sum_eq_single_of_mem i hi]
      · exact (mem_filter.mp hi).2.1
      · intro j hj ne
        exact le_antisymm (le_of_not_gt fun jp =>
          ne (card_le_one.mp thin j (inc j hj jp) i (inc i hi ip))) (h.1 j).1
    · exact (sum_nonpos (fun i hi => le_of_not_gt fun hp => some ⟨i,hi,hp⟩)).trans lo
  have bound : (p:ℝ) ≤ full.card + (∑ i ∈ small, x i) + ∑ i ∈ small, y i := by
    have cap : ∑ i ∈ full, (x i+y i) ≤ (full.card:ℝ) := by
      simpa using sum_le_sum (s:=full) (fun i _ => (h.1 i).2.2)
    have all := sum_sdiff_eq_sub ss (f:=fun i => x i+y i)
    rw [h.2,sum_add_distrib (s:=small)] at all
    change (∑ i ∈ full, (x i+y i)) = _ at all
    linarith
  have sm : ∑ i ∈ small, f i = (∑ i ∈ small, y i)/(1-r) := by
    rw [div_eq_mul_inv,sum_mul]
    refine sum_congr rfl fun i hi => ?_
    obtain ⟨a,b⟩ := (mem_filter.mp hi).2
    simp only [f,pick,ite_eq_right (not_lt.mpr a),Choice.mass]
    rw [← div_eq_mul_inv]
    exact min_eq_right ((div_le_one (by linarith : 0 < 1-r)).mpr b.le)
  rw [sm,← sub_le_iff_le_add',le_div_iff₀ (by linarith : 0 < 1-r)]
  linarith [mul_le_mul_of_nonneg_right gap lo]

end
end OPR14.Relax
