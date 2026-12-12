import OPR14.Relaxed
import OPR14.Intervals

/-! Fractional early purchases clip the two marginal prices separately.
The original width still determines both segment lengths. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset OPR14.Buckets OPR14.Scan

variable {C c D a b θ x y l v u : ℝ}

theorem clip_encode (zero : 0 ≤ u) (xn : 0 ≤ x) (yn : 0 ≤ y)
    (split : c*min y u + (c+D)*(y-min y u) = lateCost c D θ y) (C : ℝ) :
    min C c * min (x+y) u + min C (c+D)*(x+y-min (x+y) u) ≤ C*x+lateCost c D θ y := by
  let p := min C c
  let q := min C (c+D)
  let f := min y u
  let t := min (x+y) u
  have inc : f ≤ t := min_le_min (by linarith : y ≤ x+y) le_rfl
  have lim : t ≤ x+f := by
    unfold f
    rcases le_total y u with h|h
    · rw [min_eq_left h]; exact min_le_left _ _
    · rw [min_eq_right h]; exact (min_le_right _ _).trans (by linarith)
  have hf : 0 ≤ f := le_min yn zero
  have fy : f ≤ y := min_le_left _ _
  change p*t + q*(x+y-t) ≤ _
  change c*f + (c+D)*(y-f) = _ at split
  linarith [mul_le_mul_of_nonneg_right (show p ≤ C from min_le_left _ _) (sub_nonneg.mpr inc),
    mul_le_mul_of_nonneg_right (show q ≤ C from min_le_left _ _) (sub_nonneg.mpr lim),
    mul_le_mul_of_nonneg_right (show p ≤ c from min_le_right _ _) hf,
    mul_le_mul_of_nonneg_right (show q ≤ c+D from min_le_right _ _) (sub_nonneg.mpr fy)]

theorem clip_decode (C c : ℝ) (hd : 0 ≤ D) (ht : 0 ≤ θ)
    (hl : 0 ≤ l) (hv : 0 ≤ v) (cap : l+v ≤ 1) (cheapPart : D*l ≤ θ) :
    ∃ x y, (0 ≤ x ∧ 0 ≤ y ∧ x+y ≤ 1) ∧ x+y = l+v ∧
      C*x + lateCost c D θ y ≤ min C c*l + min C (c+D)*v := by
  rcases le_total C c with low|high
  · refine ⟨l+v,0,⟨add_nonneg hl hv,le_rfl,by linarith⟩,add_zero _,?_⟩
    rw [min_eq_left low,min_eq_left (by linarith : C ≤ c+D)]
    simp [lateCost,max_eq_left (neg_nonpos.mpr ht),mul_add]
  rw [min_eq_right high]
  rcases le_total C (c+D) with top|top
  · refine ⟨v,l,⟨hv,hl,by linarith⟩,add_comm _ _,?_⟩
    rw [min_eq_left top,lateCost,max_eq_left (sub_nonpos.mpr cheapPart)]
    linarith
  · refine ⟨0,l+v,⟨le_rfl,add_nonneg hl hv,by linarith⟩,zero_add _,?_⟩
    rw [min_eq_right top,mul_zero,zero_add]
    exact split_lower hd hv cheapPart

def left (g : Group) (a : ℝ) (i : Index g) : Segment :=
  ⟨min (first g i) (nom g i),cheap (width g i) a⟩
def right (g : Group) (a : ℝ) (i : Index g) : Segment :=
  ⟨min (first g i) (nom g i+width g i),(Line.constant 1).minus (cheap (width g i) a)⟩

inductive Clipped (g : Group) (a : ℝ) : Finset (Index g) → List Segment → Prop
  | nil : Clipped g a ∅ []
  | cons {i : Index g} {R : Finset (Index g)} {ss : List Segment} (fresh : i ∉ R)
      (tail : Clipped g a R ss) : Clipped g a (insert i R) (left g a i :: right g a i :: ss)

variable {g : Group} {ss : List Segment} {R : Finset (Index g)} {q z : ℝ}

theorem clipped_exists (g : Group) (a : ℝ) (R : Finset (Index g)) :
    ∃ ss, Clipped g a R ss := by
  induction R using Finset.induction_on with
  | empty => exact ⟨_,.nil⟩
  | insert i R hi ih =>
    obtain ⟨_,h⟩ := ih
    exact ⟨_,.cons hi h⟩

theorem Clipped.size (h : Clipped g a R ss) : ss.length = 2*R.card := by
  induction h with
  | nil => simp
  | cons hi _ ih => rw [List.length_cons,List.length_cons,card_insert_of_notMem hi,ih]; omega

theorem Clipped.room (h : Clipped g a R ss) (θ : ℝ) : Capacity θ ss = R.card := by
  induction h with
  | nil => simp [Capacity]
  | cons hi _ ih =>
    rw [Capacity,Capacity,ih,card_insert_of_notMem hi,Nat.cast_add,Nat.cast_one]
    simp only [left,right,Line.minus_apply,Line.constant_apply]
    ring

theorem Clipped.lengths (h : Clipped g a R ss) (str : Stratum (width g) a b) :
    ValidLengths ss a b := by
  induction h with
  | nil => simp [ValidLengths]
  | @cons i R ss _ _ ih =>
    intro s hs t ha hb
    obtain ⟨_,h1,h2,_⟩ := length_info str i ha hb
    rcases List.mem_cons.mp hs with rfl|hr
    · exact h1
    rcases List.mem_cons.mp hr with rfl|hr
    · simpa [right] using sub_nonneg.mpr h2
    · exact ih s hr t ha hb

def bill (g : Group) (i : Index g) (θ x y : ℝ) : ℝ :=
  first g i*x + lateCost (nom g i) (width g i) θ y

theorem Clipped.encode (h : Clipped g a R ss) (str : Stratum (width g) a b)
    (ha : a ≤ θ) (hb : θ ≤ b) {x y : Index g → ℝ} (row : Row x y g.quota) :
    ∃ z ≤ ∑ i ∈ R, bill g i θ (x i) (y i), Filled θ ss (∑ i ∈ R, (x i+y i)) z := by
  induction h with
  | nil => exact ⟨0,by simp,by simp [Filled]⟩
  | @cons i R ss hi _ ih =>
    obtain ⟨z,hz,fill⟩ := ih
    obtain ⟨xn,yn,cap⟩ := row.1 i
    obtain ⟨eq,h0,h1,_⟩ := length_info str i ha hb
    let u := (cheap (width g i) a).atPrice θ
    let f := min (x i+y i) u
    let v := x i+y i-f
    have cheapCost : nom g i*min (y i) u + (nom g i+width g i)*(y i-min (y i) u) =
        lateCost (nom g i) (width g i) θ (y i) := by
      unfold u
      rw [eq]
      exact split_cost (str.2 i).1 (str.1.trans ha) ⟨yn,by linarith⟩
    rw [sum_insert hi,sum_insert hi]
    refine ⟨(left g a i).price*f + (right g a i).price*v + z,
      add_le_add (clip_encode h0 xn yn cheapCost _) hz,?_⟩
    rw [Filled]
    refine ⟨f,le_min (add_nonneg xn yn) h0,min_le_right _ _,?_⟩
    rw [Filled]
    refine ⟨v,sub_nonneg.mpr (min_le_left _ _),?_,?_⟩
    · simp only [right,Line.minus_apply,Line.constant_apply]
      change x i+y i-min (x i+y i) u ≤ 1-u
      rcases le_total (x i+y i) u with lo|lo
      · rw [min_eq_left lo,sub_self]; exact sub_nonneg.mpr h1
      · rw [min_eq_right lo]; linarith
    · have idm (t : ℝ) : x i+y i+t-f-v = t := by unfold v; ring
      have idc (t b c : ℝ) : b+c+t-b-c = t := by ring
      rw [idm,idc]
      exact fill

theorem Clipped.decode (h : Clipped g a R ss) (str : Stratum (width g) a b)
    (ha : a ≤ θ) (hb : θ ≤ b) (fill : Filled θ ss q z) :
    ∃ x y : Index g → ℝ, (∀ i ∈ R, 0 ≤ x i ∧ 0 ≤ y i ∧ x i+y i ≤ 1) ∧
      (∑ i ∈ R, (x i+y i)) = q ∧ (∑ i ∈ R, bill g i θ (x i) (y i)) ≤ z := by
  induction h generalizing q z with
  | nil =>
    rw [Filled] at fill
    obtain ⟨rfl,rfl⟩ := fill
    exact ⟨0,0,by simp,by simp,by simp⟩
  | @cons i R ss hi _ ih =>
    rw [Filled] at fill
    obtain ⟨l,hl,cap,tail⟩ := fill
    rw [Filled] at tail
    obtain ⟨v,hv,cap',rest⟩ := tail
    obtain ⟨x,y,box,mass,cost⟩ := ih rest
    simp only [left,right,Line.minus_apply,Line.constant_apply] at cap cap' cost
    obtain ⟨_,_,_,lim⟩ := length_info str i ha hb
    have hd := (str.2 i).1
    obtain ⟨u,w,ok,eq,le⟩ := clip_decode (first g i) (nom g i) hd (str.1.trans ha)
      hl hv (by linarith) ((mul_le_mul_of_nonneg_left cap hd).trans lim)
    let f := fun j => if j = i then u else x j
    let k := fun j => if j = i then w else y j
    have fk (j) (hj : j ∈ R) : f j = x j ∧ k j = y j := by
      have ne : j ≠ i := fun e => hi (e ▸ hj)
      exact ⟨ite_eq_right ne,ite_eq_right ne⟩
    refine ⟨f,k,?_,?_,?_⟩
    · intro j hj
      rcases mem_insert.mp hj with rfl|h
      · simpa [f,k] using ok
      · rw [(fk _ h).1,(fk _ h).2]; exact box j h
    · have same : (∑ j ∈ R, (f j+k j)) = ∑ j ∈ R, (x j+y j) :=
        sum_congr rfl fun j hj => by rw [(fk j hj).1,(fk j hj).2]
      rw [sum_insert hi,same,mass,show f i+k i = l+v by simpa [f,k] using eq]
      ring
    · have same : (∑ j ∈ R, bill g j θ (f j) (k j)) = ∑ j ∈ R, bill g j θ (x j) (y j) :=
        sum_congr rfl fun j hj => by rw [(fk j hj).1,(fk j hj).2]
      rw [sum_insert hi,same,show bill g i θ (f i) (k i) = bill g i θ u w by simp [f,k]]
      change bill g i θ u w ≤ _ at le
      linarith

end
end OPR14.Relax
