import ThesisProofs.Supply

/-! A threshold certificate for the joint budget. The candidate is a function
of current route demand, so it also applies to the full-history lifted class.
The lower bound allows even arbitrary functions of the complete path. -/
namespace ThesisProofs.Budget
noncomputable section
open Finset ThesisProofs.Supply
variable {J I : Type} [Fintype J] [DecidableEq J] [Fintype I]

def weight (R : I → Row J) (w : I → ℝ) (j : J) : ℝ :=
  ∑ i, if j ∈ (R i).route then w i else 0

def order (R : I → Row J) : Rule I J := fun i s z =>
  let v := (R i).demand z
  if s then (|v| + v)/2 else (|v| - v)/2

private theorem interchange (R : I → Row J) (w : I → ℝ) (z : Path J) :
    ∑ i, w i * (R i).demand z = ∑ j, weight R w j * z j := by
  calc
    _ = ∑ i, ∑ j, if j ∈ (R i).route then w i * z j else 0 := by
      refine sum_congr rfl (fun i _ => ?_)
      rw [Row.demand, mul_sum, ← sum_filter]
      simp
    _ = _ := by
      rw [sum_comm]
      simp only [weight, sum_mul, ite_mul, zero_mul]

private theorem threshold (ω : J → ℝ) (G : ℕ) (A : Finset J) (τ : ℝ)
    (hA : A.card = G) (ht : 0 ≤ τ) (hi : ∀ j ∈ A, τ ≤ ω j)
    (ho : ∀ j ∉ A, ω j ≤ τ) {z : Path J} (hz : Valid G z) :
    ∑ j, ω j * |z j| ≤ ∑ j ∈ A, ω j := by
  calc
    _ ≤ ∑ j, ((if j ∈ A then ω j - τ else 0) + τ * |z j|) := by
      refine sum_le_sum (fun j _ => ?_)
      by_cases h : j ∈ A
      · rw [ite_eq_left h]
        nlinarith [mul_nonneg (sub_nonneg.mpr (hi j h)) (sub_nonneg.mpr (hz.1 j))]
      · rw [ite_eq_right h, zero_add]
        exact mul_le_mul_of_nonneg_right (ho j h) (abs_nonneg _)
    _ = (∑ j ∈ A, (ω j - τ)) + τ * ∑ j, |z j| := by
      rw [sum_add_distrib, ← mul_sum, ← sum_filter]
      simp
    _ ≤ (∑ j ∈ A, (ω j - τ)) + τ * G :=
      add_le_add le_rfl (mul_le_mul_of_nonneg_left hz.2 ht)
    _ = _ := by rw [sum_sub_distrib, sum_const, nsmul_eq_mul, hA]; ring

omit [Fintype J] [Fintype I] in
private theorem smallest (R : I → Row J) (i : I) (z : Path J) :
    order R i true z = max 0 ((R i).demand z) ∧
    order R i false z = max 0 (-(R i).demand z) ∧
    order R i true z + order R i false z = |(R i).demand z| := by
  let v := (R i).demand z
  change (|v| + v)/2 = max 0 v ∧ (|v|-v)/2 = max 0 (-v) ∧ (|v|+v)/2 + (|v|-v)/2 = |v|
  rcases le_total 0 v with h | h
  · rw [abs_of_nonneg h, max_eq_right h, max_eq_left (neg_nonpos.mpr h)]
    constructor
    · ring
    constructor <;> ring
  · rw [abs_of_nonpos h, max_eq_left h, max_eq_right (neg_nonneg.mpr h)]
    constructor
    · ring
    constructor <;> ring

omit [Fintype I] in
private theorem feasible_order (R : I → Row J) (G : ℕ) : feasible R G (order R) :=
  fun z _ i => ⟨(smallest R i z).1.ge, (smallest R i z).2.1.ge⟩

omit [Fintype J] in
private theorem order_spend (R : I → Row J) (w : I → ℝ) (z : Path J) :
    spend w (order R) z = ∑ i, w i * |(R i).demand z| := by
  refine sum_congr rfl (fun i _ => ?_)
  rw [(smallest R i z).2.2]

private theorem indicator (A : Finset J) (G : ℕ) (hA : A.card = G) :
    Valid G (fun j => if j ∈ A then 1 else 0) := by
  constructor
  · intro j
    by_cases h : j ∈ A <;> simp [h]
  · simp [abs_ite, hA]

/-- For every class containing the displayed policy, a single nonnegative
shock path attains the common lower bound, including the zero-budget case. -/
theorem exact_lifted_cost (R : I → Row J) (G : ℕ) (w : I → ℝ) (hw : ∀ i, 0 ≤ w i)
    (A : Finset J) (τ : ℝ) (hA : A.card = G) (ht : 0 ≤ τ)
    (hi : ∀ j ∈ A, τ ≤ weight R w j) (ho : ∀ j ∉ A, weight R w j ≤ τ)
    (C : Rule I J → Prop) (hc : C (order R)) :
    IsLeast (levels R G w C) (∑ j ∈ A, weight R w j) := by
  constructor
  · refine ⟨order R, hc, feasible_order R G, fun z hz => ?_⟩
    rw [order_spend]
    calc
      _ ≤ ∑ i, w i * (R i).demand (fun j => |z j|) :=
        sum_le_sum fun i _ => mul_le_mul_of_nonneg_left (abs_sum_le_sum_abs _ _) (hw i)
      _ = ∑ j, weight R w j * |z j| := interchange R w (fun j => |z j|)
      _ ≤ _ := threshold _ G A τ hA ht hi ho hz
  · rintro η ⟨y, _, hf, hcost⟩
    let z : Path J := fun j => if j ∈ A then 1 else 0
    have hz : Valid G z := indicator A G hA
    refine le_trans ?_ (hcost z hz)
    calc
      _ = ∑ j, weight R w j * z j := by simp [z, mul_ite]
      _ = ∑ i, w i * (R i).demand z := (interchange R w z).symm
      _ ≤ spend w y z := by
        refine sum_le_sum fun i _ => mul_le_mul_of_nonneg_left ?_ (hw i)
        have h := hf z hz i
        exact le_add_of_le_of_nonneg ((le_max_right _ _).trans h.1)
          ((le_max_left _ _).trans h.2)

end
end ThesisProofs.Budget
