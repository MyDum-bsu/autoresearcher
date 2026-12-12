import OPR14.Relaxed

/-! The bound transfers to GKZ (23)-(34). This compares the two programs
using the same set of nonnegative prices. Identification with scenario-wise
adaptive recourse for convex sets is a separate minimax step. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset

variable {ι : Type*} [Fintype ι] {x y C : ι → ℝ} {p : ℕ} {V T : ℝ}
  {U : Set (ι → ℝ)}

def Uniform (U : Set (ι → ℝ)) (y : ι → ℝ) (T : ℝ) :=
  0 ≤ T ∧ ∀ f ∈ U, (∑ i, f i*y i) ≤ T

def Binary (x : ι → ℝ) := ∀ i, x i = 0 ∨ x i = 1

theorem binary_trim (bx : Binary x) (yn : ∀ i, 0 ≤ y i)
    (cap : ∀ i, x i+y i ≤ 1) (enough : (p:ℝ) ≤ ∑ i, (x i+y i)) :
    ∃ a b, Row a b p ∧ Binary a ∧ (∀ i, a i ≤ x i) ∧ (∀ i, b i ≤ y i) := by
  classical
  let s := univ.filter fun i => x i = 1
  have eq (i) : x i = if i ∈ s then (1:ℝ) else 0 := by
    rcases bx i with h|h <;> simp [s,h]
  have mass : (∑ i, x i) = (s.card:ℝ) := by
    rw [sum_congr rfl (fun i _ => eq i),sum_ite_mem,univ_inter,sum_const,nsmul_eq_mul,mul_one]
  by_cases all : p ≤ s.card
  · obtain ⟨R,sub,size⟩ := exists_subset_card_eq all
    let a := fun i => if i ∈ R then (1:ℝ) else 0
    refine ⟨a,0,⟨?_,?_⟩,?_,?_,yn⟩
    · intro i
      unfold a
      split <;> simp
    · simp [a,sum_ite_mem,size]
    · intro i
      unfold a
      split <;> simp
    · intro i
      rw [eq i]
      by_cases h : i ∈ R
      · simp [a,h,sub h]
      · simp only [a,ite_eq_right h]; split <;> norm_num
  rw [sum_add_distrib,mass] at enough
  have pos : (s.card:ℝ) < p := by exact_mod_cast (lt_of_not_ge all)
  have yp : 0 < ∑ i, y i := by linarith
  let k := ((p:ℝ)-s.card)/(∑ i, y i)
  have kn : 0 ≤ k := div_nonneg (sub_nonneg.mpr pos.le) yp.le
  have ko : k ≤ 1 := (div_le_one yp).mpr (by linarith)
  have le (i) : k*y i ≤ y i := mul_le_of_le_one_left (yn i) ko
  refine ⟨x,fun i => k*y i,⟨?_,?_⟩,bx,fun _ => le_rfl,le⟩
  · intro i
    refine ⟨?_,mul_nonneg kn (yn i),(add_le_add le_rfl (le i)).trans (cap i)⟩
    rcases bx i with h|h <;> simp [h]
  · rw [sum_add_distrib,mass,← mul_sum]
    unfold k
    rw [div_mul_cancel₀ _ yp.ne',add_sub_cancel]

theorem compare_trim (hc : ∀ i, 0 ≤ C i) (hf : ∀ f ∈ U, ∀ i, 0 ≤ f i)
    (best : ∀ a b t, Row a b p → Binary a → Uniform U b t → V ≤ (∑ i, C i*a i) + t)
    (bx : Binary x) (yn : ∀ i, 0 ≤ y i) (cap : ∀ i, x i+y i ≤ 1)
    (enough : (p:ℝ) ≤ ∑ i, (x i+y i)) (ok : Uniform U y T) :
    V ≤ (∑ i, C i*x i) + T := by
  obtain ⟨a,b,row,bin,ha,hb⟩ := binary_trim bx yn cap enough
  have good : Uniform U b T := ⟨ok.1,fun f h => (sum_le_sum (fun i _ =>
    mul_le_mul_of_nonneg_left (hb i) (hf f h i))).trans (ok.2 f h)⟩
  exact (best a b T row bin good).trans (add_le_add (sum_le_sum
    (fun i _ => mul_le_mul_of_nonneg_left (ha i) (hc i))) le_rfl)

theorem uniform_curve (hc : ∀ i, 0 ≤ C i) (hf : ∀ f ∈ U, ∀ i, 0 ≤ f i)
    (best : ∀ a b t, Row a b p → Binary a → Uniform U b t → V ≤ (∑ i, C i*a i) + t)
    (h : Row x y p) (thin : (loose x y).card ≤ 1) (ok : Uniform U y T) :
    Curve univ x C T V := by
  constructor
  · intro r lo hi
    let a := fun i => if r < x i then (1:ℝ) else 0
    let b := fun i => if r < x i then (0:ℝ) else min 1 (y i/(1-r))
    have pos := sub_pos.mpr hi
    have bin : Binary a := by
      intro i
      unfold a
      split <;> simp
    have yn (i) : 0 ≤ b i := by
      unfold b
      split
      · exact le_rfl
      · exact le_min zero_le_one (div_nonneg (h.1 i).2.1 pos.le)
    have cap (i) : a i+b i ≤ 1 := by
      unfold a b
      split
      · simp
      · rw [zero_add]; exact min_le_left _ _
    have enough : (p:ℝ) ≤ ∑ i, (a i+b i) := by
      apply (coverage h thin lo hi).trans
      refine sum_le_sum fun i _ => ?_
      unfold a b pick
      split <;> simp [Choice.mass]
    have good : Uniform U b (T/(1-r)) := by
      refine ⟨div_nonneg ok.1 pos.le,?_⟩
      intro f mem
      apply le_trans _ (div_le_div_of_nonneg_right (ok.2 f mem) pos.le)
      rw [div_eq_mul_inv,sum_mul]
      refine sum_le_sum fun i _ => ?_
      rw [mul_assoc,← div_eq_mul_inv]
      refine mul_le_mul_of_nonneg_left ?_ (hf f mem i)
      unfold b
      split
      · exact div_nonneg (h.1 i).2.1 pos.le
      · exact min_le_right _ _
    have le := compare_trim hc hf best bin yn cap enough good
    simpa [a,mul_ite] using le
  · intro _
    have size : (p:ℝ) ≤ ∑ _ : ι, ((1:ℝ)+0) := h.2.symm.le.trans
      (sum_le_sum fun i _ => by simpa using (h.1 i).2.2)
    have good : Uniform U (fun _ => 0) 0 := ⟨le_rfl,fun _ _ => by simp⟩
    have le := compare_trim hc hf best (x:=fun _ => 1) (fun _ => Or.inr rfl)
      (fun _ => le_rfl) (by simp) size good
    simpa using le

/-- Fractional early costs versus the binary-early optimum under a
simultaneous late-cost constraint for all prices, including general
polyhedral uncertainty. No particular representation of U is required. -/
theorem uniform_gap [Nonempty ι] (hc : ∀ i, 0 ≤ C i) (hf : ∀ f ∈ U, ∀ i, 0 ≤ f i)
    (hv : 0 ≤ V)
    (best : ∀ a b t, Row a b p → Binary a → Uniform U b t → V ≤ (∑ i, C i*a i) + t)
    (h : Row x y p) (ok : Uniform U y T) :
    keep (Fintype.card ι)*V ≤ (∑ i, C i*x i) + T := by
  obtain ⟨w,row,le,thin⟩ := refill C h
  have cv := uniform_curve hc hf best row thin ok
  have box (i) (_ : i ∈ univ) : 0 ≤ w i ∧ w i ≤ 1 := by
    obtain ⟨a,b,c⟩ := row.1 i
    exact ⟨a,by linarith⟩
  have key := curve_bound univ_nonempty (fun i _ => hc i) box ok.1 hv cv
  rw [card_univ] at key
  exact key.trans (add_le_add le le_rfl)

end
end OPR14.Relax
