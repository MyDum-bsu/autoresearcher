import Mathlib.Basic.Real.Basic
import Mathlib.Algebra.BigOperators.Ring.Finset
import Mathlib.Algebra.Order.BigOperators.Group.Finset
import Mathlib.Data.Fintype.BigOperators
import Mathlib.LinearAlgebra.Matrix.ToLin
import Mathlib.Tactic.FieldSimp
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.NormNum
import Mathlib.Tactic.Ring

/-! One shared budget for all dates and routes. Each row may use arbitrary
affine coefficients on all observed entries, including those off the route.
No independence between rows and no symmetry of an optimizer are assumed. -/
namespace ThesisProofs.Supply
noncomputable section
open Finset

variable {J I : Type} [Fintype J] [DecidableEq J]
abbrev Path (J : Type) := J → ℝ
abbrev Rule (I J : Type) := I → Bool → Path J → ℝ

structure Row (J : Type) where
  visible : Finset J
  hidden : Finset J
  seen : Finset J
  known : visible ⊆ seen
  unknown : Disjoint hidden seen

def Valid (G : ℕ) (z : Path J) : Prop :=
  (∀ j, |z j| ≤ 1) ∧ ∑ j, |z j| ≤ G

def mask (S : Finset J) (z : Path J) : Path J := fun j => if j ∈ S then z j else 0

def cap (G : ℕ) (S : Finset J) := min (G : ℝ) (S.card : ℝ)

def Row.route (r : Row J) := r.visible ∪ r.hidden
def Row.demand (r : Row J) (z : Path J) : ℝ := ∑ j ∈ r.route, z j

def AffineOn (S : Finset J) (f : Path J → ℝ) : Prop :=
  ∃ (b : ℝ) (L : Path J →ₗ[ℝ] ℝ), ∀ z, f z = b + L (mask S z)

def Affine (R : I → Row J) (y : Rule I J) : Prop :=
  ∀ i b, AffineOn (R i).seen (y i b)

def feasible (R : I → Row J) (G : ℕ) (y : Rule I J) : Prop :=
  ∀ z, Valid G z → ∀ i,
    max 0 ((R i).demand z) ≤ y i true z ∧ max 0 (-(R i).demand z) ≤ y i false z

def spend [Fintype I] (w : I → ℝ) (y : Rule I J) (z : Path J) : ℝ :=
  ∑ i, w i * (y i true z + y i false z)

def levels [Fintype I] (R : I → Row J) (G : ℕ) (w : I → ℝ) (C : Rule I J → Prop) :
    Set ℝ :=
  {η | ∃ y, C y ∧ feasible R G y ∧ ∀ z, Valid G z → spend w y z ≤ η}

def Row.intercept (r : Row J) (G : ℕ) : ℝ :=
  let M := cap G r.route
  let H := cap G r.hidden
  let g := cap G r.visible
  if g + M - H = 0 then H else max H (g*M/(g+M-H))

def affineCost [Fintype I] (R : I → Row J) (G : ℕ) (w : I → ℝ) : ℝ :=
  ∑ i, w i * (2 * (R i).intercept G)

/-- The scalar epigraph obtained after symmetrizing a visible service row.
M, H and g are capacities, with 0 ≤ H ≤ M. The zero case avoids division. -/
theorem lag_intercept (M H g : ℝ) (hH : 0 ≤ H) (hM : H ≤ M) (hg : 0 ≤ g) :
    let D := g + M - H
    IsLeast {b : ℝ | ∃ a : ℝ, 0 ≤ a ∧ a ≤ 1 ∧ g*a ≤ b ∧ M-(M-H)*a ≤ b}
      (if D = 0 then H else max H (g*M/D)) := by
  intro D
  have hD : D = g + M - H := rfl
  have h0 : 0 ≤ D := by linarith
  split
  · next hz =>
      have eq : M = H := by linarith
      constructor
      · exact ⟨0, le_rfl, zero_le_one, by linarith, by linarith⟩
      · rintro b ⟨a, _, _, _, h⟩
        simpa [eq] using h
  · next hn =>
      have hd : 0 < D := lt_of_le_of_ne h0 (Ne.symm hn)
      constructor
      · by_cases ht : M ≤ D
        · refine ⟨M/D, div_nonneg (hH.trans hM) h0, (div_le_one hd).mpr ht, ?_, ?_⟩
          · rw [← mul_div_assoc]
            exact le_max_right _ _
          · apply le_trans _ (le_max_right _ _)
            apply le_of_eq
            field_simp
            rw [hD]
            ring
        · refine ⟨1, zero_le_one, le_rfl, ?_, ?_⟩ <;>
            apply le_trans _ (le_max_left _ _) <;> linarith
      · rintro b ⟨a, _, ha, hb, hc⟩
        apply max_le
        · nlinarith [mul_nonneg (sub_nonneg.mpr hM) (sub_nonneg.mpr ha)]
        · apply (div_le_iff₀ hd).mpr
          rw [hD]
          nlinarith [mul_le_mul_of_nonneg_left hb (sub_nonneg.mpr hM),
            mul_le_mul_of_nonneg_left hc hg]


omit [Fintype J] [DecidableEq J] in
private theorem separate (r : Row J) : Disjoint r.visible r.hidden :=
  (Disjoint.mono_right r.known r.unknown).symm

omit [Fintype J] [DecidableEq J] in
private theorem cap_nonneg (G : ℕ) (S : Finset J) : 0 ≤ cap G S :=
  le_min (Nat.cast_nonneg _) (Nat.cast_nonneg _)

omit [Fintype J] in
private theorem cap_total (r : Row J) (G : ℕ) :
    cap G r.hidden ≤ cap G r.route ∧
    cap G r.route - cap G r.hidden ≤ r.visible.card := by
  have eq : (r.route.card : ℝ) = r.visible.card + (r.hidden.card : ℝ) := by
    rw [Row.route, card_union_of_disjoint (separate r), Nat.cast_add]
  unfold cap
  rw [eq]
  have hv : 0 ≤ (r.visible.card : ℝ) := Nat.cast_nonneg _
  constructor
  · exact min_le_min le_rfl (by linarith)
  · rcases le_total (G : ℝ) r.hidden.card with h | h
    · rw [min_eq_left h]
      linarith [min_le_left (G : ℝ) ((r.visible.card : ℝ) + r.hidden.card)]
    · rw [min_eq_right h]
      linarith [min_le_right (G : ℝ) ((r.visible.card : ℝ) + r.hidden.card)]

omit [DecidableEq J] in
private theorem neg_valid {G : ℕ} {z : Path J} (hz : Valid G z) : Valid G (-z) := by
  simpa only [Valid, Pi.neg_apply, abs_neg] using hz

omit [DecidableEq J] in
private theorem sub_budget {G : ℕ} {z : Path J} (hz : Valid G z) (S : Finset J) :
    |∑ j ∈ S, z j| ≤ cap G S := by
  refine (abs_sum_le_sum_abs _ _).trans (le_min ?_ ?_)
  · exact (sum_le_univ_sum_of_nonneg (fun j => abs_nonneg (z j))).trans hz.2
  · simpa using (sum_le_sum (s := S) (g := fun _ => (1 : ℝ)) (fun j _ => hz.1 j))

private def unit (S : Finset J) : Path J := fun j => if j ∈ S then 1/(S.card : ℝ) else 0

omit [Fintype J] in
private theorem fill_sum (S : Finset J) (x : ℝ) (hx : 0 ≤ x) (hs : x ≤ S.card) :
    ∑ j ∈ S, x * unit S j = x := by
  have h : ∑ j ∈ S, x * unit S j = ∑ _j ∈ S, x * (1/(S.card : ℝ)) :=
    sum_congr rfl (by intro j hj; simp [unit, hj])
  rw [h, sum_const, nsmul_eq_mul]
  rcases eq_or_lt_of_le (Nat.cast_nonneg S.card : 0 ≤ (S.card : ℝ)) with e | e
  · rw [← e]
    simp [show x = 0 by linarith]
  · field_simp

omit [Fintype J] in
private theorem fill_bound (S : Finset J) (x : ℝ) {j : J} (hj : j ∈ S)
    (hx : 0 ≤ x) (hs : x ≤ S.card) : 0 ≤ x * unit S j ∧ x * unit S j ≤ 1 := by
  have hc : 0 < (S.card : ℝ) := by exact_mod_cast card_pos.mpr ⟨j, hj⟩
  rw [unit, ite_eq_left hj, ← mul_div_assoc, mul_one]
  exact ⟨div_nonneg hx hc.le, (div_le_one hc).mpr hs⟩

/-- Uniform charge on each part of one route. All other inputs vanish. -/
private theorem charge (r : Row J) (G : ℕ) (x y : ℝ)
    (hx : 0 ≤ x) (hxc : x ≤ r.visible.card) (hy : 0 ≤ y) (hyc : y ≤ r.hidden.card)
    (hg : x + y ≤ G) :
    ∃ z, Valid G z ∧ r.demand z = x + y ∧ mask r.seen z = x • unit r.visible := by
  let z : Path J := x • unit r.visible + y • unit r.hidden
  have vis (j : J) (hj : j ∈ r.visible) : z j = x * unit r.visible j := by
    have h := disjoint_left.mp (separate r) hj
    simp [z, unit, h]
  have hid (j : J) (hj : j ∈ r.hidden) : z j = y * unit r.hidden j := by
    have h := disjoint_right.mp (separate r) hj
    simp [z, unit, h]
  have box (j : J) : 0 ≤ z j ∧ z j ≤ 1 := by
    by_cases hv : j ∈ r.visible
    · rw [vis j hv]
      exact fill_bound _ _ hv hx hxc
    by_cases hh : j ∈ r.hidden
    · rw [hid j hh]
      exact fill_bound _ _ hh hy hyc
    simp [z, unit, hv, hh]
  have amount : r.demand z = x + y := by
    rw [Row.demand, Row.route, sum_union (separate r)]
    have ev : ∑ j ∈ r.visible, z j = ∑ j ∈ r.visible, x * unit r.visible j := sum_congr rfl vis
    have eh : ∑ j ∈ r.hidden, z j = ∑ j ∈ r.hidden, y * unit r.hidden j := sum_congr rfl hid
    rw [ev, eh, fill_sum _ _ hx hxc, fill_sum _ _ hy hyc]
  refine ⟨z, ⟨fun j => by rw [abs_of_nonneg (box j).1]; exact (box j).2, ?_⟩, amount, ?_⟩
  · calc
      _ = ∑ j, z j := sum_congr rfl (fun j _ => abs_of_nonneg (box j).1)
      _ = r.demand z := by
        symm
        refine sum_subset (subset_univ r.route) (fun j _ hj => ?_)
        simp only [Row.route, mem_union, not_or] at hj
        simp [z, unit, hj.1, hj.2]
      _ ≤ _ := amount.le.trans hg
  · funext j
    by_cases h : j ∈ r.seen
    · have hh := disjoint_right.mp r.unknown h
      simp [mask, h, z, unit, hh]
    · have hv : j ∉ r.visible := fun he => h (r.known he)
      simp [mask, h, unit, hv]


omit [Fintype J] in
private theorem mask_neg (S : Finset J) (z : Path J) : mask S (-z) = -mask S z := by
  funext j
  by_cases h : j ∈ S <;> simp [mask, h]

omit [Fintype J] in
private theorem demand_neg (r : Row J) (z : Path J) : r.demand (-z) = -r.demand z := by
  simp [Row.demand, sum_neg_distrib]

/-- Three paths certify a lower bound against every coefficient vector.
The mean slope need not belong to [0,1]. -/
private theorem forced (r : Row J) (G : ℕ) (f : Path J → ℝ) (h : AffineOn r.seen f)
    (hf : ∀ z, Valid G z → max 0 (r.demand z) ≤ f z) :
    r.intercept G ≤ f 0 := by
  let H := cap G r.hidden
  let M := cap G r.route
  let g := cap G r.visible
  have hH : 0 ≤ H := cap_nonneg _ _
  have hg : 0 ≤ g := cap_nonneg _ _
  have hM : H ≤ M := (cap_total r G).1
  have hHC : H ≤ (r.hidden.card : ℝ) := min_le_right _ _
  obtain ⟨b, L, eq⟩ := h
  let a := L (unit r.visible)
  have mz : mask r.seen 0 = 0 := by funext j; simp [mask]
  rw [eq, mz, map_zero, add_zero]
  have onlyHidden : H ≤ b := by
    obtain ⟨z, hz, he, hm⟩ := charge r G 0 H le_rfl (Nat.cast_nonneg _) hH hHC
      (by rw [zero_add]; exact min_le_left _ _)
    have q := (le_max_right _ _).trans (hf z hz)
    rw [he, eq, hm, zero_smul, map_zero] at q
    linarith
  have opposite : g*a ≤ b := by
    obtain ⟨z, hz, _, hm⟩ := charge r G g 0 hg (min_le_right _ _) le_rfl
      (Nat.cast_nonneg _) (by rw [add_zero]; exact min_le_left _ _)
    have q := (le_max_left _ _).trans (hf (-z) (neg_valid hz))
    rw [eq, mask_neg, hm, map_neg, map_smul, smul_eq_mul] at q
    dsimp [a]
    linarith
  have saturated : M-(M-H)*a ≤ b := by
    obtain ⟨z, hz, he, hm⟩ := charge r G (M-H) H (sub_nonneg.mpr hM)
      (cap_total r G).2 hH hHC (by rw [sub_add_cancel]; exact min_le_left _ _)
    have q := (le_max_right _ _).trans (hf z hz)
    rw [he, eq, hm, map_smul, smul_eq_mul] at q
    dsimp [a]
    linarith
  change (if g+M-H=0 then H else max H (g*M/(g+M-H))) ≤ b
  split
  · exact onlyHidden
  · next hd =>
      have hp : 0 < g+M-H := lt_of_le_of_ne (by linarith) (Ne.symm hd)
      refine max_le onlyHidden ((div_le_iff₀ hp).mpr ?_)
      nlinarith [mul_le_mul_of_nonneg_left opposite (sub_nonneg.mpr hM),
        mul_le_mul_of_nonneg_left saturated hg]

omit [Fintype J] in
private theorem affine_neg {S : Finset J} {f : Path J → ℝ} (h : AffineOn S f) :
    AffineOn S (fun z => f (-z)) := by
  obtain ⟨b, L, he⟩ := h
  exact ⟨b, -L, fun z => by simp [he, mask_neg]⟩

private theorem lower {R : I → Row J} {G : ℕ} {y : Rule I J}
    (ha : Affine R y) (hf : feasible R G y) (i : I) (s : Bool) :
    (R i).intercept G ≤ y i s 0 := by
  cases s
  · have h := forced (R i) G _ (affine_neg (ha i false)) (fun z hz => by
      simpa [demand_neg] using (hf (-z) (neg_valid hz) i).2)
    simpa using h
  · exact forced (R i) G _ (ha i true) (fun z hz => (hf z hz i).1)

omit [Fintype J] in
private theorem linear_row (r : Row J) (a b : ℝ) :
    AffineOn r.seen (fun z => b + a * ∑ j ∈ r.visible, z j) := by
  let L : Path J →ₗ[ℝ] ℝ :=
    { toFun := fun z => a * ∑ j ∈ r.visible, z j
      map_add' := by intro z z'; simp [sum_add_distrib, mul_add]
      map_smul' := by intro c z; simp [← mul_sum]; ring }
  refine ⟨b, L, fun z => ?_⟩
  have e : ∑ j ∈ r.visible, (mask r.seen z) j = ∑ j ∈ r.visible, z j :=
    sum_congr rfl (fun j hj => by simp [mask, r.known hj])
  change _ = b + a * ∑ j ∈ r.visible, (mask r.seen z) j
  rw [e]

private theorem covers (r : Row J) (G : ℕ) :
    ∃ a : ℝ, ∀ z, Valid G z →
      max 0 (r.demand z) ≤ r.intercept G + a * ∑ j ∈ r.visible, z j := by
  let H := cap G r.hidden
  let M := cap G r.route
  let g := cap G r.visible
  have op : ∃ a : ℝ, 0 ≤ a ∧ a ≤ 1 ∧ g*a ≤ r.intercept G ∧
      M-(M-H)*a ≤ r.intercept G :=
    (lag_intercept M H g (cap_nonneg _ _) (cap_total r G).1 (cap_nonneg _ _)).1
  obtain ⟨a, ha, hb, h0, h1⟩ := op
  refine ⟨a, fun z hz => max_le ?_ ?_⟩
  · have v : -g ≤ ∑ j ∈ r.visible, z j := (abs_le.mp (sub_budget hz _)).1
    nlinarith [mul_le_mul_of_nonneg_left v ha]
  · have data : r.demand z ≤ M := (abs_le.mp (sub_budget hz _)).2
    have w : ∑ j ∈ r.hidden, z j ≤ H := (abs_le.mp (sub_budget hz _)).2
    have eq : r.demand z = (∑ j ∈ r.visible, z j) + ∑ j ∈ r.hidden, z j :=
      sum_union (separate r)
    have uw := mul_le_mul_of_nonneg_left w ha
    have ud := mul_le_mul_of_nonneg_left data (sub_nonneg.mpr hb)
    rw [eq] at ud ⊢
    linarith

/-- The row minima can be attained together. The same zero path tests every
intercept, while the sum of the two constructed orders is constant. -/
theorem exact_affine_cost [Fintype I] (R : I → Row J) (G : ℕ) (w : I → ℝ)
    (hw : ∀ i, 0 ≤ w i) :
    (∀ y, Affine R y → feasible R G y → ∀ i s, (R i).intercept G ≤ y i s 0) ∧
    (∃ y, Affine R y ∧ feasible R G y ∧ ∀ i s, y i s 0 = (R i).intercept G) ∧
    IsLeast (levels R G w (Affine R)) (affineCost R G w) := by
  let a (i : I) := Classical.choose (covers (R i) G)
  have h (i : I) := Classical.choose_spec (covers (R i) G)
  let y : Rule I J := fun i s z =>
    (R i).intercept G + (if s then a i else -a i) * ∑ j ∈ (R i).visible, z j
  have ha : Affine R y := fun i _ => linear_row (R i) _ _
  have hf : feasible R G y := by
    intro z hz i
    refine ⟨h i z hz, ?_⟩
    simpa [y, a, demand_neg, sum_neg_distrib] using h i (-z) (neg_valid hz)
  refine ⟨fun _ => lower, ⟨y, ha, hf, fun i s => by simp [y]⟩, ⟨y, ha, hf, ?_⟩, ?_⟩
  · intro z _
    refine le_of_eq (sum_congr rfl (fun i _ => ?_))
    simp only [y, ite_true, Bool.false_eq_true, ite_false]
    ring
  · rintro η ⟨p, hp, hc, ho⟩
    have hz : Valid G (0 : Path J) := by simp [Valid]
    refine le_trans ?_ (ho 0 hz)
    apply sum_le_sum
    intro i _
    apply mul_le_mul_of_nonneg_left _ (hw i)
    linarith [lower hp hc i false, lower hp hc i true]

end
end ThesisProofs.Supply
