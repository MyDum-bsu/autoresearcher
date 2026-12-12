import OPR14.Gadget
import Mathlib.Algebra.Order.Archimedean.Real.Basic
import Mathlib.Algebra.Order.Floor.Div

/-! The explicit many-one equivalence and polynomial output bounds.
The Turing-machine time analysis and NP-completeness of X3C are external. -/
set_option autoImplicit false
namespace OPR14.Encoding
noncomputable section
open Finset

def anchors (a b : ℕ) := range (a ⌈/⌉ b)

theorem anchor_count (a b : ℕ) : (anchors a b).card = ⌈(a:ℝ) / b⌉₊ := by
  rw [anchors,card_range]
  rcases b.eq_zero_or_pos with rfl|hb
  · simp
  apply eq_of_forall_ge_iff
  intro k
  rw [ceilDiv_le_iff_le_mul hb,Nat.ceil_le,div_le_iff₀ (by positivity),mul_comm (k:ℝ)]
  norm_cast

theorem covers_budget (a b : ℕ) : (a:ℝ) / b ≤ (anchors a b).card := by
  rw [anchor_count]
  exact Nat.le_ceil _

theorem anchor_size {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    1 ≤ (anchors a b).card ∧ (anchors a b).card ≤ a := by
  have pos := (show (0:ℝ) < (a:ℝ)/b by positivity).trans_le (covers_budget a b)
  have one : (1:ℝ) ≤ b := by exact_mod_cast hb
  refine ⟨by exact_mod_cast pos,?_⟩
  rw [anchor_count]
  exact Nat.ceil_le.mpr ((div_le_iff₀ (by positivity)).mpr
    (le_mul_of_one_le_right (Nat.cast_nonneg _) one))

def flagNat : {ν ε : Type} → Tag ν ε → ℕ
  | _,_,.forced _ _ => 2
  | _,_,_ => 1

variable {ν ε : Type}

theorem cast_flag (t : Tag ν ε) : (flagNat t:ℝ) = flag t := by
  cases t <;> norm_num [flagNat,flag]

namespace Code
variable [DecidableEq ν] [DecidableEq ε] {X : X3C ν ε} (w : Code X)

def scale (b : ℕ) := 4*w.items.card*b
def level (b : ℕ) := w.scale b + 2*w.items.sup w.den + 2
def demand := w.items.card - w.base.card
def threshold (a b : ℕ) := 4*w.items.card*a + w.level b*w.demand - ∑ i ∈ w.items, flagNat i

def decision (a b : ℕ) : Prop :=
  Reduction w.items (anchors a b) flag w.d ((a:ℝ)/b) (w.scale b) (w.level b) w.demand

def maxScale (u b : ℕ) := 4*itemBound u*b
def maxLevel (u b : ℕ) := maxScale u b + 2*denBound u + 2
def maxThreshold (u a b : ℕ) := 4*itemBound u*a + maxLevel u b*itemBound u

theorem scale_range {b : ℕ} (hb : 0 < b) : 0 < w.scale b ∧ w.scale b ≤ maxScale X.u b := by
  have hn := card_pos.mpr w.nonempty
  exact ⟨by unfold scale; positivity,
    Nat.mul_le_mul_right b (Nat.mul_le_mul_left _ w.item_bounds)⟩

theorem level_range {b : ℕ} (hb : 0 < b) :
    w.scale b + 1 < w.level b ∧ w.level b ≤ maxLevel X.u b := by
  have bound : w.items.sup w.den ≤ denBound X.u := Finset.sup_le_iff.mpr fun _ h => (w.den_bounds h).2
  have m := (w.scale_range hb).2
  unfold level maxLevel
  omega

theorem well_sized {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    1 ≤ w.demand + (anchors a b).card ∧
    w.demand + (anchors a b).card ≤ w.items.card + (anchors a b).card ∧
    w.items.card + (anchors a b).card ≤ itemBound X.u + a := by
  have h := anchor_size ha hb
  have hn := w.item_bounds
  unfold demand
  omega

theorem common_cost {b : ℕ} (hb : 0 < b) :
    0 < w.level b - 1 ∧ w.level b - 1 ≤ maxLevel X.u b ∧
      ((w.level b-1 : ℕ) : ℝ) = (w.level b : ℝ)-1 := by
  have h := w.level_range hb
  exact ⟨by omega,by omega,by rw [Nat.cast_sub (by omega),Nat.cast_one]⟩

theorem local_cost {b : ℕ} (hb : 0 < b) {t : Tag ν ε} (ht : t ∈ w.items) :
    let c := w.level b-flagNat t*w.den t
    let D := w.scale b*w.den t
    0 < c ∧ c ≤ maxLevel X.u b ∧ 0 < D ∧ D ≤ maxScale X.u b*denBound X.u ∧
      (c:ℝ) = (w.level b:ℝ)-flag t*w.d t ∧ (D:ℝ) = (w.scale b:ℝ)*w.d t := by
  have hl := w.level_range hb
  have hs := w.scale_range hb
  have hd := w.den_bounds ht
  have flag2 : flagNat t ≤ 2 := by cases t <;> simp [flagNat]
  have product : flagNat t*w.den t < w.level b := by
    have small := Nat.mul_le_mul flag2 (le_sup (f:=w.den) ht)
    unfold level
    omega
  dsimp only
  refine ⟨by omega,by omega,
    Nat.mul_pos hs.1 (by omega),Nat.mul_le_mul hs.2 hd.2,?_,?_⟩
  · rw [Nat.cast_sub product.le,Nat.cast_mul,cast_flag]; rfl
  · rw [Nat.cast_mul];rfl

theorem threshold_bound (a : ℕ) {b : ℕ} (hb : 0 < b) :
    w.threshold a b ≤ maxThreshold X.u a b := by
  have le := w.item_bounds
  exact (Nat.sub_le _ _).trans (Nat.add_le_add
    (Nat.mul_le_mul_right a (Nat.mul_le_mul_left 4 le))
    (Nat.mul_le_mul (w.level_range hb).2 ((Nat.sub_le _ _).trans le)))

theorem threshold_cast {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    (w.threshold a b:ℝ) =
      (w.scale b:ℝ)*((a:ℝ)/b) + (w.level b:ℝ)*w.demand - ∑ i ∈ w.items, flag i := by
  have le : (∑ i ∈ w.items, flagNat i) ≤ 4*w.items.card*a + w.level b*w.demand := by
    calc
      _ ≤ ∑ _ ∈ w.items, 2 := sum_le_sum fun i _ => by cases i <;> simp [flagNat]
      _ ≤ 4*w.items.card := by rw [sum_const,smul_eq_mul];omega
      _ ≤ _ := (Nat.le_mul_of_pos_right _ ha).trans (Nat.le_add_right _ _)
  rw [threshold,Nat.cast_sub le,Nat.cast_sum]
  simp only [scale,Nat.cast_add,Nat.cast_mul,cast_flag]
  rw [mul_assoc _ (b:ℝ),mul_div_cancel₀ _ (by positivity : (b:ℝ) ≠ 0)]

theorem correct {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    w.decision a b ↔ Cover X.V X.E X.inc := by
  have level_ok : (4:ℝ)*w.items.card*b + 1 < w.level b := by
    have h := (w.level_range hb).1
    unfold scale at h
    exact_mod_cast h
  have eq := rational_budget ha hb w.nonempty (card_le_card w.basic_sub)
    (covers_budget a b) (fun _ hi => w.unit hi) (fun i _ => flag_bounds i) level_ok
  have step : w.decision a b ↔ Target w.items flag w.r w.base.card := by
    simpa only [decision,scale,demand,Nat.cast_mul,Nat.cast_ofNat] using eq
  refine step.trans (Iff.trans ?_ (translate_cover X.E X.inc (marker (ν:=ν)) marker_injective))
  exact ⟨cover_of_target w.rows (fun _ hi => (w.unit hi).1),
    target_of_cover w.rows w.blocks (fun _ hi => (w.unit hi).2.1)⟩

end Code

/-- No projection, modular inverse or block hypothesis is required of the
input. Numerical size bounds are given in Code independently of the cover. -/
theorem fixed_budget [DecidableEq ν] [DecidableEq ε] (X : X3C ν ε)
    {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    ∃ w : Code X, w.items.card + (anchors a b).card ≤ Code.itemBound X.u + a ∧
      w.threshold a b ≤ Code.maxThreshold X.u a b ∧
      (w.decision a b ↔ Cover X.V X.E X.inc) := by
  obtain ⟨w⟩ := code_exists X
  exact ⟨w,(w.well_sized ha hb).2.2,w.threshold_bound _ hb,w.correct ha hb⟩

end
end OPR14.Encoding
