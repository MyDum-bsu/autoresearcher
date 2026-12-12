import OPR14.Model

/-! A single cell between consecutive widths. Lengths are affine on this
cell, and are used only at points where they are nonnegative. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section

structure Line where
  m : ℝ
  b : ℝ

def Line.atPrice (f : Line) (θ : ℝ) := f.m * θ + f.b
def Line.minus (f h : Line) : Line := ⟨f.m-h.m, f.b-h.b⟩
def Line.constant (b : ℝ) : Line := ⟨0,b⟩
def Line.root (f : Line) := -f.b / f.m

@[simp] theorem Line.minus_apply (f h : Line) (θ : ℝ) :
    (f.minus h).atPrice θ = f.atPrice θ - h.atPrice θ := by
  simp only [minus,atPrice]
  ring

@[simp] theorem Line.constant_apply (b θ : ℝ) :
    (Line.constant b).atPrice θ = b := by simp [constant,atPrice]

def cheap (D l : ℝ) : Line :=
  if D ≤ l then Line.constant 1 else ⟨1 / D, 0⟩

theorem cheap_length {D l u θ : ℝ} (width : 0 ≤ D) (hl : 0 ≤ l) (hθ : l ≤ θ) (hu : θ ≤ u)
    (cell : D ≤ l ∨ u ≤ D) :
    (cheap D l).atPrice θ = if D = 0 then 1 else min 1 (θ/D) := by
  unfold cheap
  by_cases hd : D ≤ l
  · rw [ite_eq_left hd,Line.constant_apply]
    by_cases dz : D = 0
    · rw [ite_eq_left dz]
    · have dp : 0 < D := lt_of_le_of_ne width (Ne.symm dz)
      rw [ite_eq_right dz,min_eq_left ((le_div_iff₀ dp).mpr (by linarith))]
  · have dp : 0 < D := by linarith
    have le : θ ≤ D := hu.trans (cell.resolve_left hd)
    rw [ite_eq_right hd,ite_eq_right dp.ne',min_eq_right ((div_le_one dp).mpr le)]
    dsimp [Line.atPrice]
    ring

theorem split_cost {c D θ y : ℝ} (hd : 0 ≤ D) (ht : 0 ≤ θ)
    (hy : 0 ≤ y ∧ y ≤ 1) :
    let u := if D = 0 then 1 else min 1 (θ/D)
    c * min y u + (c+D) * (y-min y u) = lateCost c D θ y := by
  unfold lateCost
  by_cases dz : D = 0
  · subst D
    simp [min_eq_left hy.2,max_eq_left (show -θ ≤ 0 by linarith)]
  have dp : 0 < D := lt_of_le_of_ne hd (Ne.symm dz)
  simp only [ite_eq_right dz]
  by_cases lo : D*y ≤ θ
  · have h := le_min hy.2 ((le_div_iff₀ dp).mpr (by linarith : y*D ≤ θ))
    rw [min_eq_left h,max_eq_left (by linarith : D*y-θ ≤ 0)]
    ring
  · have h : θ/D ≤ y := (div_le_iff₀ dp).mpr (by linarith)
    rw [min_eq_right (h.trans hy.2),min_eq_right h,max_eq_right (by linarith : 0 ≤ D*y-θ)]
    field_simp
    ring

theorem split_lower {c D θ a b : ℝ} (hd : 0 ≤ D) (hb : 0 ≤ b) (ha : D*a ≤ θ) :
    lateCost c D θ (a+b) ≤ c*a + (c+D)*b := by
  have h : max 0 (D*(a+b)-θ) ≤ D*b := max_le (mul_nonneg hd hb) (by linarith)
  unfold lateCost
  linarith

structure Segment where
  price : ℝ
  length : Line

def Sorted : List Segment → Prop
  | [] => True
  | s :: ss => (∀ r ∈ ss, s.price ≤ r.price) ∧ Sorted ss

def Capacity (θ : ℝ) : List Segment → ℝ
  | [] => 0
  | s :: ss => s.length.atPrice θ + Capacity θ ss

def Filled (θ : ℝ) : List Segment → ℝ → ℝ → Prop
  | [], q, z => q = 0 ∧ z = 0
  | s :: ss, q, z => ∃ x, 0 ≤ x ∧ x ≤ s.length.atPrice θ ∧
      Filled θ ss (q-x) (z-s.price*x)

def greedy (θ : ℝ) : List Segment → ℝ → ℝ
  | [], _ => 0
  | s :: ss, q =>
      let x := min q (s.length.atPrice θ)
      s.price*x + greedy θ ss (q-x)

variable {θ q z : ℝ} {ss : List Segment}

theorem Filled.nonneg (h : Filled θ ss q z) : 0 ≤ q := by
  induction ss generalizing q z with
  | nil => rw [Filled] at h; exact h.1.ge
  | cons s ss ih =>
    rw [Filled] at h
    obtain ⟨x,hx,_,tail⟩ := h
    linarith [ih tail]

theorem greedy_feasible (caps : ∀ s ∈ ss, 0 ≤ s.length.atPrice θ)
    (hq : 0 ≤ q) (room : q ≤ Capacity θ ss) :
    Filled θ ss q (greedy θ ss q) := by
  induction ss generalizing q with
  | nil =>
    rw [Capacity] at room
    exact ⟨le_antisymm room hq,rfl⟩
  | cons s ss ih =>
    rw [Capacity] at room
    have head := caps s List.mem_cons_self
    rw [greedy,Filled]
    let x := min q (s.length.atPrice θ)
    refine ⟨x,le_min hq head,min_le_right _ _,?_⟩
    have hx : q-x ≤ Capacity θ ss := by
      have pos : 0 ≤ Capacity θ ss := by
        have tail : ∀ r ∈ ss, 0 ≤ r.length.atPrice θ :=
          fun r hr => caps r (List.mem_cons_of_mem _ hr)
        clear ih room caps
        induction ss with
        | nil => exact le_rfl
        | cons t ts ht =>
          rw [Capacity]
          exact add_nonneg (tail _ List.mem_cons_self)
            (ht fun r hr => tail _ (List.mem_cons_of_mem _ hr))
      dsimp [x]
      rcases le_total q (s.length.atPrice θ) with h|h
      · rw [min_eq_left h]; linarith
      · rw [min_eq_right h]; linarith
    change Filled θ ss (q-x) (s.price*x + greedy θ ss (q-x) - s.price*x)
    rw [add_sub_cancel_left]
    exact ih (fun r hr => caps r (List.mem_cons_of_mem _ hr))
      (sub_nonneg.mpr (min_le_left _ _)) hx

/-- A stronger comparison that allows different tail demands. -/
theorem greedy_bound (order : Sorted ss) (feas : Filled θ ss q z)
    (t b : ℝ) (ht : 0 ≤ t) (hle : t ≤ q) (floor : ∀ s ∈ ss, b ≤ s.price) :
    greedy θ ss t + b*(q-t) ≤ z := by
  induction ss generalizing q z t b with
  | nil =>
    rw [Filled] at feas
    rw [greedy]
    obtain ⟨rfl,rfl⟩ := feas
    rw [le_antisymm hle ht]
    norm_num
  | cons s ss ih =>
    rw [Sorted] at order
    rw [Filled] at feas
    obtain ⟨x,hx,cap,tail⟩ := feas
    let y := min t (s.length.atPrice θ)
    have hres : t-y ≤ q-x := by
      dsimp [y]
      rcases le_total t (s.length.atPrice θ) with h|h
      · rw [min_eq_left h]; linarith [tail.nonneg]
      · rw [min_eq_right h]; linarith
    have aux := ih order.2 tail (t-y) s.price (sub_nonneg.mpr (min_le_left _ _))
      hres order.1
    have hmin := mul_le_mul_of_nonneg_right (floor s List.mem_cons_self) (sub_nonneg.mpr hle)
    change s.price*y + greedy θ ss (t-y) + b*(q-t) ≤ z
    linarith

theorem greedy_optimal (order : Sorted ss) (feas : Filled θ ss q z) :
    greedy θ ss q ≤ z := by
  cases ss with
  | nil => exact (show q = 0 ∧ z = 0 from feas).2.ge
  | cons s ss =>
    have floor : ∀ r ∈ s::ss, s.price ≤ r.price := by
      intro r hr
      rcases List.mem_cons.mp hr with rfl|h
      · exact le_rfl
      · exact (show (∀ t ∈ ss, s.price ≤ t.price) ∧ Sorted ss from order).1 r h
    simpa using greedy_bound order feas q s.price feas.nonneg le_rfl floor

end
end OPR14.Scan
