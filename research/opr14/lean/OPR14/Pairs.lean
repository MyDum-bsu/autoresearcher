import OPR14.Scan

/-! Each remaining item contributes the cheap segment and its complement.
Pairing is done before sorting. Permutation invariance of feasible fills
allows arbitrary price ties in the exact scan. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset

variable {ι : Type} [DecidableEq ι] {R : Finset ι} {c D : ι → ℝ}
  {a b θ q z : ℝ} {ss ts : List Segment}

def low (c D a : ℝ) : Segment := ⟨c,cheap D a⟩
def high (c D a : ℝ) : Segment := ⟨c+D,(Line.constant 1).minus (cheap D a)⟩

inductive Paired (c D : ι → ℝ) (a : ℝ) : Finset ι → List Segment → Prop
  | nil : Paired c D a ∅ []
  | cons {i : ι} {R : Finset ι} {ss : List Segment} (fresh : i ∉ R)
      (tail : Paired c D a R ss) : Paired c D a (insert i R)
        (low (c i) (D i) a :: high (c i) (D i) a :: ss)

theorem paired_exists (c D : ι → ℝ) (a : ℝ) (R : Finset ι) :
    ∃ ss, Paired c D a R ss := by
  induction R using Finset.induction_on with
  | empty => exact ⟨_,.nil⟩
  | insert i R hi ih =>
    obtain ⟨_,h⟩ := ih
    exact ⟨_,.cons hi h⟩

theorem perm_filled (p : ss.Perm ts) (h : Filled θ ss q z) : Filled θ ts q z := by
  induction p generalizing q z with
  | nil => exact h
  | cons s _ ih =>
    rw [Filled] at h ⊢
    obtain ⟨x,hx,cap,tail⟩ := h
    exact ⟨x,hx,cap,ih tail⟩
  | swap x y ss =>
    rw [Filled] at h ⊢
    obtain ⟨v,hv,cv,tail⟩ := h
    rw [Filled] at tail
    obtain ⟨u,hu,cu,rest⟩ := tail
    refine ⟨u,hu,cu,?_⟩
    rw [Filled]
    refine ⟨v,hv,cv,?_⟩
    rw [sub_right_comm,sub_right_comm z]
    exact rest
  | trans _ _ ih1 ih2 => exact ih2 (ih1 h)

theorem perm_capacity (p : ss.Perm ts) (θ : ℝ) : Capacity θ ss = Capacity θ ts := by
  induction p with
  | nil => rfl
  | cons s _ ih => rw [Capacity,Capacity,ih]
  | swap x y ss => simp only [Capacity]; ring
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

theorem sorted_exists (ss : List Segment) :
    ∃ ts, ss.Perm ts ∧ Sorted ts := by
  let rel := fun x y : Segment => decide (x.price ≤ y.price)
  have trans : ∀ x y z, rel x y = true → rel y z = true → rel x z = true := by
    simp only [rel,decide_eq_true_eq]
    exact fun _ _ _ => le_trans
  have total : ∀ x y, (rel x y || rel y x) = true := by
    simp only [rel,Bool.or_eq_true,decide_eq_true_eq]
    exact fun _ _ => le_total _ _
  have sorted (ls : List Segment) (h : ls.Pairwise fun x y => rel x y = true) : Sorted ls := by
    induction ls with
    | nil => trivial
    | cons s ss ih =>
      rw [List.pairwise_cons] at h
      exact ⟨fun t ht => of_decide_eq_true (h.1 t ht),ih h.2⟩
  exact ⟨_,(List.mergeSort_perm ss rel).symm,sorted _ (List.pairwise_mergeSort trans total ss)⟩

def Stratum (D : ι → ℝ) (a b : ℝ) : Prop :=
  0 ≤ a ∧ ∀ i, 0 ≤ D i ∧ (D i ≤ a ∨ b ≤ D i)

omit [DecidableEq ι] in
theorem length_info (h : Stratum D a b) (i : ι) (ha : a ≤ θ) (hb : θ ≤ b) :
    let u := (cheap (D i) a).atPrice θ
    u = (if D i = 0 then 1 else min 1 (θ / D i)) ∧
      0 ≤ u ∧ u ≤ 1 ∧ D i * u ≤ θ := by
  have hd := (h.2 i).1
  have ht := h.1.trans ha
  dsimp only
  rw [cheap_length hd h.1 ha hb (h.2 i).2]
  by_cases hz : D i = 0
  · simp [hz,ht]
  have hp : 0 < D i := lt_of_le_of_ne hd (Ne.symm hz)
  rw [ite_eq_right hz]
  refine ⟨rfl,le_min zero_le_one (div_nonneg ht hd),min_le_left _ _,?_⟩
  exact (mul_le_mul_of_nonneg_left (min_le_right 1 _) hd).trans
    (mul_div_cancel₀ θ hp.ne').le

theorem Paired.size (h : Paired c D a R ss) : ss.length = 2*R.card := by
  induction h with
  | nil => simp
  | cons hi _ ih => rw [List.length_cons,List.length_cons,card_insert_of_notMem hi,ih];omega

theorem Paired.room (h : Paired c D a R ss) (θ : ℝ) : Capacity θ ss = R.card := by
  induction h with
  | nil => simp [Capacity]
  | cons hi _ ih =>
    rw [Capacity,Capacity,ih,card_insert_of_notMem hi,Nat.cast_add,Nat.cast_one]
    simp only [low,high,Line.minus_apply,Line.constant_apply]
    ring

theorem Paired.lengths (h : Paired c D a R ss) (str : Stratum D a b) :
    ValidLengths ss a b := by
  induction h with
  | nil => simp [ValidLengths]
  | @cons i R ss _ _ ih =>
    intro s hs θ ha hb
    obtain ⟨_,h1,h2,_⟩ := length_info str i ha hb
    rcases List.mem_cons.mp hs with rfl|hr
    · exact h1
    rcases List.mem_cons.mp hr with rfl|hr
    · simpa [high] using sub_nonneg.mpr h2
    · exact ih s hr θ ha hb

theorem Paired.encode (h : Paired c D a R ss) (str : Stratum D a b)
    (ha : a ≤ θ) (hb : θ ≤ b) {y : ι → ℝ} (hy : Box R y) :
    Filled θ ss (∑ i ∈ R, y i) (∑ i ∈ R, lateCost (c i) (D i) θ (y i)) := by
  induction h with
  | nil => simp [Filled]
  | @cons i R ss hi _ ih =>
    have hv := hy i (mem_insert_self i R)
    obtain ⟨eq,h0,h1,_⟩ := length_info str i ha hb
    let u := (cheap (D i) a).atPrice θ
    let v := min (y i) u
    have price : c i*v + (c i+D i)*(y i-v) = lateCost (c i) (D i) θ (y i) := by
      dsimp [v,u]
      rw [eq]
      exact split_cost (str.2 i).1 (str.1.trans ha) hv
    rw [sum_insert hi,sum_insert hi,Filled]
    refine ⟨v,le_min hv.1 h0,min_le_right _ _,?_⟩
    rw [Filled]
    refine ⟨y i-v,sub_nonneg.mpr (min_le_left _ _),?_,?_⟩
    · simp only [high,Line.minus_apply,Line.constant_apply]
      change y i-min (y i) u ≤ 1-u
      rcases le_total (y i) u with le|le
      · rw [min_eq_left le,sub_self]; exact sub_nonneg.mpr h1
      · rw [min_eq_right le]; linarith [hv.2]
    · simp only [low,high]
      rw [show ∀ t : ℝ, y i+t-v-(y i-v) = t by intro t; ring,
          show ∀ t : ℝ, lateCost (c i) (D i) θ (y i)+t-c i*v-(c i+D i)*(y i-v) = t by
            intro t; linarith]
      exact ih fun j hj => hy j (mem_insert_of_mem hj)

theorem Paired.decode (h : Paired c D a R ss) (str : Stratum D a b)
    (ha : a ≤ θ) (hb : θ ≤ b) (fill : Filled θ ss q z) :
    ∃ y : ι → ℝ, Box R y ∧ ∑ i ∈ R, y i = q ∧
      (∑ i ∈ R, lateCost (c i) (D i) θ (y i)) ≤ z := by
  induction h generalizing q z with
  | nil =>
    rw [Filled] at fill
    obtain ⟨rfl,rfl⟩ := fill
    exact ⟨0,by simp [Box],by simp,by simp⟩
  | @cons i R ss hi _ ih =>
    rw [Filled] at fill
    obtain ⟨x,hx,cap,tail⟩ := fill
    rw [Filled] at tail
    obtain ⟨v,hv,cap',rest⟩ := tail
    obtain ⟨y,box,mass,cost⟩ := ih rest
    simp only [low,high,Line.minus_apply,Line.constant_apply] at cap cap' cost
    obtain ⟨_,_,_,limit⟩ := length_info str i ha hb
    have hd := (str.2 i).1
    have ub := split_lower (c:=c i) hd hv ((mul_le_mul_of_nonneg_left cap hd).trans limit)
    let f := fun j => if j = i then x+v else y j
    have eq : f i = x+v := by simp [f]
    have keep (j : ι) (hj : j ∈ R) : f j = y j :=
      ite_eq_right (show j ≠ i from fun he => hi (he ▸ hj))
    refine ⟨f,?_,?_,?_⟩
    · intro j hj
      rcases mem_insert.mp hj with rfl|h
      · rw [eq]; exact ⟨add_nonneg hx hv,by linarith⟩
      · rw [keep j h]; exact box j h
    · rw [sum_insert hi,eq,sum_congr rfl keep,mass]
      ring
    · have same : (∑ j ∈ R, lateCost (c j) (D j) θ (f j)) =
          ∑ j ∈ R, lateCost (c j) (D j) θ (y j) :=
        sum_congr rfl fun j hj => by rw [keep j hj]
      rw [sum_insert hi,eq,same]
      linarith

end
end OPR14.Scan
