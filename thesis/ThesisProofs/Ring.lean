import Mathlib.Basic.Real.Basic
import Mathlib.Algebra.BigOperators.Intervals
import Mathlib.Algebra.BigOperators.Ring.Finset
import Mathlib.Algebra.Order.BigOperators.Group.Finset
import Mathlib.Data.Fintype.BigOperators
import Mathlib.Order.Interval.Finset.Nat
import Mathlib.LinearAlgebra.Matrix.ToLin
import Mathlib.Tactic.FieldSimp
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.NormNum
import Mathlib.Tactic.Ring

/-! Costs on a ring with observations before the action. The predecessor
may be any fixed-point-free permutation, including a single cyclic shift.
An input is indexed by 0,...,T-1, a reserve by 1,...,T. Only values through
the current date enter the observation history. -/
namespace ThesisProofs.Ring
noncomputable section
open Finset

abbrev Path (d : ℕ) := ℕ → Fin d → ℝ
abbrev Rule (d : ℕ) := ℕ → Path d → Fin d → Bool → ℝ

structure Network (d : ℕ) where
  pred : Equiv.Perm (Fin d)
  distinct : ∀ i, pred i ≠ i
  last : ℕ → ℕ
  past : ∀ t, last t ≤ t
  ordered : Monotone last

variable {d : ℕ}
def Valid (z : Path d) : Prop := ∀ t, ∑ i, |z t i| ≤ 1

def state (R : Network d) (z : Path d) (t : ℕ) (i : Fin d) : ℝ :=
  ∑ u ∈ range t, (z u i + z u (R.pred i))

/-- Repeating the last available reading adds no information. -/
def history (R : Network d) (z : Path d) (t : ℕ) : Path d :=
  fun u => if u ≤ t then state R z (R.last u) else 0

def age (R : Network d) (t : ℕ) := (t : ℝ) - R.last t
def pos (x : ℝ) := max 0 x

def feasible (R : Network d) (T : ℕ) (y : Rule d) : Prop :=
  ∀ z, Valid z → ∀ t ∈ Icc 1 T, ∀ i,
    pos (state R z t i) ≤ y t (history R z t) i true ∧
    pos (-state R z t i) ≤ y t (history R z t) i false

def spend (t : ℕ) (y : Rule d) (v : Path d) : ℝ :=
  ∑ i, (y t v i true + y t v i false)

def levels (R : Network d) (T : ℕ) (C : Rule d → Prop) : Set ℝ :=
  {η | ∃ y, C y ∧ feasible R T y ∧
    ∀ z, Valid z → ∑ t ∈ Icc 1 T, spend t y (history R z t) ≤ η}

def Static (y : Rule d) : Prop := ∀ t v, y t v = y t 0

def Affine (y : Rule d) : Prop :=
  ∀ t i b, ∃ (c : ℝ) (L : Path d →ₗ[ℝ] ℝ), ∀ v, y t v i b = c + L v

/-- The two signed hinge features at each observed node, in addition to
linear functions of all records available so far. -/
def Lifted (R : Network d) (y : Rule d) : Prop :=
  ∀ t i b, ∃ (c : ℝ) (L : Path d →ₗ[ℝ] ℝ) (p n : Fin d → ℝ), ∀ v,
    y t v i b = c + L v +
      ∑ j, (p j * pos (age R t + v t j) + n j * pos (age R t - v t j))

def staticCost (d T : ℕ) : ℝ := ∑ t ∈ Icc 1 T, 2 * (d : ℝ) * t

def affineCost (R : Network d) (T : ℕ) : ℝ :=
  ∑ t ∈ Icc 1 T, (d : ℝ) * (age R t + R.last t + pos (age R t - R.last t))

def liftedCost (R : Network d) (T : ℕ) : ℝ :=
  ∑ t ∈ Icc 1 T, (2 * (d : ℝ) * age R t + 2 * pos ((R.last t : ℝ) - age R t))

variable (R : Network d)

private theorem age_nonneg (t : ℕ) : 0 ≤ age R t :=
  sub_nonneg.mpr (by exact_mod_cast R.past t)

private theorem zero_valid : Valid (0 : Path d) := by intro t; simp

private theorem history_zero (t : ℕ) : history R 0 t = 0 := by
  funext u i
  by_cases h : u ≤ t <;> simp [history, state, h]

private theorem history_neg (z : Path d) (t : ℕ) :
    history R (-z) t = -history R z t := by
  funext u i
  by_cases h : u ≤ t
  · simp only [history, h, ite_true, state, Pi.neg_apply, ← neg_add, Finset.sum_neg_distrib]
  · simp [history, h]

private theorem growth {z : Path d} (hz : Valid z) (i : Fin d) (t : ℕ) :
    |z t i + z t (R.pred i)| ≤ 1 := by
  have h := Finset.sum_le_univ_sum_of_nonneg (s := {R.pred i, i})
    (fun j => abs_nonneg (z t j))
  rw [Finset.sum_pair (R.distinct i), add_comm] at h
  exact (abs_add_le _ _).trans (h.trans (hz t))

private theorem drift {z : Path d} (hz : Valid z) (i : Fin d) {s t : ℕ} (hst : s ≤ t) :
    |state R z t i - state R z s i| ≤ (t : ℝ) - s := by
  let f (u : ℕ) := z u i + z u (R.pred i)
  have eq : state R z t i - state R z s i = ∑ u ∈ Ico s t, f u :=
    sub_eq_iff_eq_add.mpr (by rw [add_comm]; exact (sum_range_add_sum_Ico f hst).symm)
  rw [eq]
  refine (abs_sum_le_sum_abs _ _).trans ((Finset.sum_le_sum
    (g := fun _ => (1 : ℝ)) (fun u _ => growth R hz i u)).trans ?_)
  simp [Nat.cast_sub hst]

private theorem coord {z : Path d} (hz : Valid z) (s : ℕ) (i : Fin d) :
    |state R z s i| ≤ s := by
  have hz0 : state R z 0 i = 0 := by simp [state]
  simpa only [hz0, sub_zero, Nat.cast_zero] using drift R hz i (Nat.zero_le s)

private theorem mass {z : Path d} (hz : Valid z) (s : ℕ) :
    ∑ i, |state R z s i| ≤ 2 * s := by
  calc
    _ ≤ ∑ i, ∑ t ∈ range s, |z t i + z t (R.pred i)| :=
      sum_le_sum fun i _ => abs_sum_le_sum_abs _ _
    _ = ∑ t ∈ range s, ∑ i, |z t i + z t (R.pred i)| := sum_comm
    _ ≤ ∑ _t ∈ range s, (2 : ℝ) := by
      refine sum_le_sum (fun t _ => ?_)
      refine (sum_le_sum (s := univ) (fun i _ => abs_add_le (z t i) (z t (R.pred i)))).trans ?_
      rw [sum_add_distrib, Equiv.sum_comp R.pred (fun i => |z t i|)]
      linarith [hz t]
    _ = _ := by simp [mul_comm]

/-- Splice a constant signed unit impulse onto an arbitrary past. -/
def pulse (i : Fin d) : Path d := fun _ => Pi.single i 1

private theorem pulse_valid (i : Fin d) : Valid (pulse i) := by
  intro t
  rw [sum_eq_single i]
  · simp [pulse]
  · intro j _ h
    simp [pulse, Pi.single_eq_of_ne h]
  · simp

private theorem negative {z : Path d} (hz : Valid z) : Valid (-z) := by
  intro t
  simpa only [Pi.neg_apply, abs_neg] using hz t

private theorem pulse_state (i : Fin d) (t : ℕ) :
    state R (pulse i) t i = t ∧ state R (-pulse i) t i = -(t : ℝ) := by
  simp [state, pulse, Pi.single_eq_of_ne (R.distinct i)]

private theorem extend {z : Path d} (hz : Valid z) (i : Fin d) (t : ℕ) (c : ℝ)
    (hc : |c| = 1) :
    ∃ z' : Path d, Valid z' ∧ history R z' t = history R z t ∧
      state R z' t i = state R z (R.last t) i + age R t * c := by
  let u : Fin d → ℝ := Pi.single i c
  let z' : Path d := fun k => if k < R.last t then z k else u
  have same (s : ℕ) (hs : s ≤ R.last t) : state R z' s = state R z s := by
    funext j
    apply sum_congr rfl
    intro k hk
    have h := lt_of_lt_of_le (mem_range.mp hk) hs
    simp [z', h]
  refine ⟨z', ?_, ?_, ?_⟩
  · intro k
    by_cases h : k < R.last t
    · simpa [z', h] using hz k
    · simp only [z', ite_eq_right h, u]
      rw [sum_eq_single i]
      · simp [hc]
      · intro j _ hji
        simp [Pi.single_eq_of_ne hji]
      · simp
  · funext k
    by_cases h : k ≤ t
    · simp [history, h, same _ (R.ordered h)]
    · simp [history, h]
  · have eq : state R z' t i = state R z' (R.last t) i +
        ∑ k ∈ Ico (R.last t) t, (z' k i + z' k (R.pred i)) :=
      (sum_range_add_sum_Ico _ (R.past t)).symm
    rw [eq, same _ le_rfl]
    congr 1
    calc
      _ = ∑ _ ∈ Ico (R.last t) t, c := by
        refine sum_congr rfl (fun k hk => ?_)
        have h := (mem_Ico.mp hk).1
        simp [z', not_lt.mpr h, u, Pi.single_eq_of_ne (R.distinct i)]
      _ = _ := by simp [age, Nat.cast_sub (R.past t)]

/-- Two compatible continuations force both row bounds. They need not
maximize the positive and negative rows on the same hidden suffix. -/
private theorem required {y : Rule d} {T : ℕ} (hy : feasible R T y)
    {z : Path d} (hz : Valid z) {t : ℕ} (ht : t ∈ Icc 1 T) (i : Fin d) :
    pos (age R t + state R z (R.last t) i) ≤ y t (history R z t) i true ∧
    pos (age R t - state R z (R.last t) i) ≤ y t (history R z t) i false := by
  obtain ⟨p, hp, ep, xp⟩ := extend R hz i t 1 (by norm_num)
  obtain ⟨n, hn, en, xn⟩ := extend R hz i t (-1) (by norm_num)
  have h1 := (hy p hp t ht i).1
  have h2 := (hy n hn t ht i).2
  rw [ep, xp, mul_one, add_comm] at h1
  rw [en, xn, mul_neg_one, ← sub_eq_add_neg, neg_sub] at h2
  exact ⟨h1, h2⟩


private theorem sufficient {y : Rule d} {T : ℕ}
    (hy : ∀ t (v : Path d) i, pos (age R t + v t i) ≤ y t v i true ∧
      pos (age R t - v t i) ≤ y t v i false) : feasible R T y := by
  intro z hz t _ i
  have h := hy t (history R z t) i
  have hread : history R z t t i = state R z (R.last t) i := by simp [history]
  rw [hread] at h
  have hbound := abs_le.mp (drift R hz i (R.past t))
  unfold age at h
  exact ⟨(max_le_max le_rfl (by linarith : state R z t i ≤
    (t : ℝ) - R.last t + state R z (R.last t) i)).trans h.1,
    (max_le_max le_rfl (by linarith : -state R z t i ≤
      (t : ℝ) - R.last t - state R z (R.last t) i)).trans h.2⟩

private theorem static_optimum (T : ℕ) :
    IsLeast (levels R T Static) (staticCost d T) := by
  constructor
  · let y : Rule d := fun t _ _ _ => t
    refine ⟨y, fun _ _ => rfl, ?_, ?_⟩
    · intro z hz t _ i
      have h := abs_le.mp (coord R hz t i)
      exact ⟨max_le (Nat.cast_nonneg t) h.2, max_le (Nat.cast_nonneg t) (by dsimp [y]; linarith)⟩
    · intro z _
      exact le_of_eq (sum_congr rfl (fun t _ => by simp [spend, y]; ring))
  · rintro η ⟨y, hy, hf, hcost⟩
    refine le_trans ?_ (hcost 0 zero_valid)
    apply sum_le_sum
    intro t ht
    calc
      _ = ∑ _ : Fin d, ((t : ℝ) + t) := by simp; ring
      _ ≤ spend t y (history R 0 t) := by
        apply sum_le_sum
        intro i _
        have h1 := (hf (pulse i) (pulse_valid i) t ht i).1
        have h2 := (hf (-pulse i) (negative (pulse_valid i)) t ht i).2
        rw [(pulse_state R i t).1, hy] at h1
        rw [(pulse_state R i t).2, neg_neg, hy] at h2
        rw [history_zero]
        exact add_le_add ((le_max_right _ _).trans h1) ((le_max_right _ _).trans h2)

private def intercept (h s : ℝ) := (h + s + pos (h - s)) / 2
private def slope (h s : ℝ) := if s ≤ h then 1 else (h + s) / (2 * s)

private theorem chord (h s v : ℝ) (hh : 0 ≤ h) (hv : |v| ≤ s) :
    pos (h + v) ≤ intercept h s + slope h s * v := by
  obtain ⟨hl, hu⟩ := abs_le.mp hv
  by_cases hs : s ≤ h
  · simp only [slope, hs, ite_true, intercept, pos, max_eq_right (sub_nonneg.mpr hs)]
    apply max_le <;> linarith
  · have hs' : h < s := lt_of_not_ge hs
    have sp : 0 < s := by linarith
    simp only [slope, hs, ite_false, intercept, pos, max_eq_left (sub_nonpos.mpr hs'.le)]
    apply max_le <;> field_simp
    · nlinarith [mul_nonneg (show 0 ≤ h + s by linarith) (show 0 ≤ v + s by linarith)]
    · nlinarith [mul_nonneg (sub_nonneg.mpr hs'.le) (sub_nonneg.mpr hu)]

private def line : Rule d := fun t v i b =>
  intercept (age R t) (R.last t) +
    (if b then slope (age R t) (R.last t) else -slope (age R t) (R.last t)) * v t i

private theorem line_affine : Affine (line R) := by
  intro t i b
  let m := if b then slope (age R t) (R.last t) else -slope (age R t) (R.last t)
  refine ⟨intercept (age R t) (R.last t),
    { toFun := fun v => m * v t i
      map_add' := by intro x y; simp [mul_add]
      map_smul' := by intro c x; simp; ring }, fun _ => rfl⟩

private theorem line_feasible (T : ℕ) : feasible R T (line R) := by
  intro z hz t _ i
  have h := coord R hz (R.last t) i
  have a := age_nonneg R t
  have h1 := chord _ _ _ a h
  have h2 := chord (age R t) (R.last t) (-state R z (R.last t) i) a (by simpa using h)
  have hbound := abs_le.mp (drift R hz i (R.past t))
  simp only [line, history, le_refl, ite_true, Bool.false_eq_true, ite_false, neg_mul, ← mul_neg]
  refine ⟨le_trans ?_ h1, le_trans ?_ h2⟩ <;>
    apply max_le_max le_rfl <;> unfold age <;> linarith


private theorem midpoint {y : Rule d} (hy : Affine y) (t : ℕ) (v : Path d)
    (i : Fin d) (b : Bool) :
    y t v i b + y t (-v) i b = 2 * y t 0 i b := by
  obtain ⟨c, L, he⟩ := hy t i b
  simp only [he, map_neg, map_zero]
  ring

private theorem affine_optimum (T : ℕ) :
    IsLeast (levels R T Affine) (affineCost R T) := by
  constructor
  · refine ⟨line R, line_affine R, line_feasible R T, ?_⟩
    intro z _
    refine le_of_eq (sum_congr rfl (fun t _ => ?_))
    calc
      _ = ∑ _ : Fin d, (age R t + R.last t + pos (age R t - R.last t)) := by
        apply sum_congr rfl
        intro i _
        simp [line, intercept]
        ring
      _ = _ := by simp [mul_add]
  · rintro η ⟨y, hy, hf, hcost⟩
    refine le_trans ?_ (hcost 0 zero_valid)
    apply sum_le_sum
    intro t ht
    calc
      _ = ∑ _ : Fin d, (age R t + R.last t + pos (age R t - R.last t)) := by simp [mul_add]
      _ ≤ spend t y (history R 0 t) := by
        apply sum_le_sum
        intro i _
        have hp := required R hf (pulse_valid i) ht i
        have hn := required R hf (negative (pulse_valid i)) ht i
        rw [(pulse_state R i (R.last t)).1] at hp
        rw [history_neg, (pulse_state R i (R.last t)).2, sub_neg_eq_add, ← sub_eq_add_neg] at hn
        have mp := midpoint hy t (history R (pulse i) t) i true
        have mn := midpoint hy t (history R (pulse i) t) i false
        have hpos : age R t + R.last t ≤ pos (age R t + R.last t) := le_max_right _ _
        rw [history_zero]
        linarith [hp.1, hp.2, hn.1, hn.2]

private def hinge : Rule d := fun t v i b =>
  if b then pos (age R t + v t i) else pos (age R t - v t i)

private theorem hinge_lifted : Lifted R (hinge R) := by
  intro t i b
  let unit : Fin d → ℝ := fun j => if j = i then 1 else 0
  cases b
  · refine ⟨0, 0, 0, unit, fun v => ?_⟩
    simp [unit, hinge, ite_mul]
  · refine ⟨0, 0, unit, 0, fun v => ?_⟩
    simp [unit, hinge, ite_mul]

private theorem hinge_identity (h v : ℝ) (hh : 0 ≤ h) :
    pos (h + v) + pos (h - v) = 2 * h + pos (|v| - h) := by
  unfold pos
  rcases le_total 0 v with hv | hv
  · rw [abs_of_nonneg hv, max_eq_right (by linarith : 0 ≤ h + v)]
    rcases le_total h v with h' | h'
    · rw [max_eq_left (by linarith : h - v ≤ 0), max_eq_right (by linarith : 0 ≤ v - h)]
      ring
    · rw [max_eq_right (by linarith : 0 ≤ h - v), max_eq_left (by linarith : v - h ≤ 0)]
      ring
  · rw [abs_of_nonpos hv, max_eq_right (by linarith : 0 ≤ h - v)]
    rcases le_total h (-v) with h' | h'
    · rw [max_eq_left (by linarith : h + v ≤ 0), max_eq_right (by linarith : 0 ≤ -v - h)]
      ring
    · rw [max_eq_right (by linarith : 0 ≤ h + v), max_eq_left (by linarith : -v - h ≤ 0)]
      ring


/-- The chord from zero to s bounds the total excess. Keeping the
factor s on both sides isolates the zero-length interval. -/
private theorem excess {z : Path d} (hz : Valid z) (s : ℕ) (h : ℝ) (hh : 0 ≤ h) :
    ∑ i, pos (|state R z s i| - h) ≤ 2 * pos ((s : ℝ) - h) := by
  by_cases hs : (s : ℝ) ≤ h
  · have hs0 (i : Fin d) : |state R z s i| - h ≤ 0 :=
      sub_nonpos.mpr ((coord R hz s i).trans hs)
    have hzero (i : Fin d) : pos (|state R z s i| - h) = 0 := max_eq_left (hs0 i)
    rw [show pos ((s : ℝ) - h) = 0 from max_eq_left (sub_nonpos.mpr hs)]
    simp [hzero]
  · have hp := lt_of_not_ge hs
    apply le_of_mul_le_mul_left _ (hh.trans_lt hp)
    rw [mul_sum]
    calc
      _ ≤ ∑ i, |state R z s i| * pos ((s : ℝ) - h) := by
        refine sum_le_sum (fun i _ => ?_)
        have hi := coord R hz s i
        by_cases hsmall : |state R z s i| ≤ h
        · rw [show pos (|state R z s i| - h) = 0 from max_eq_left (sub_nonpos.mpr hsmall),
              mul_zero]
          exact mul_nonneg (abs_nonneg _) (le_max_left _ _)
        · unfold pos
          rw [max_eq_right (sub_nonneg.mpr (le_of_not_ge hsmall)),
              max_eq_right (sub_nonneg.mpr hp.le)]
          nlinarith [mul_nonneg hh (sub_nonneg.mpr hi)]
      _ = (∑ i, |state R z s i|) * pos ((s : ℝ) - h) := (sum_mul _ _ _).symm
      _ ≤ (2 * s) * pos ((s : ℝ) - h) :=
        mul_le_mul_of_nonneg_right (mass R hz s) (le_max_left _ _)
      _ = _ := by ring

private theorem lifted_upper (T : ℕ) :
    liftedCost R T ∈ levels R T (Lifted R) := by
  refine ⟨hinge R, hinge_lifted R, sufficient R (fun _ _ _ => ⟨le_rfl, le_rfl⟩), ?_⟩
  intro z hz
  apply sum_le_sum
  intro t _
  calc
    _ = ∑ i, (2 * age R t + pos (|state R z (R.last t) i| - age R t)) := by
      refine sum_congr rfl (fun i _ => ?_)
      simpa [hinge, history] using
        hinge_identity (age R t) (state R z (R.last t) i) (age_nonneg R t)
    _ ≤ _ := by
      rw [sum_add_distrib, sum_const, card_univ, Fintype.card_fin, nsmul_eq_mul]
      linarith [excess R hz (R.last t) (age R t) (age_nonneg R t)]

private def hit (j i : Fin d) : ℝ := pulse j 0 i + pulse j 0 (R.pred i)

private theorem hit_cases (j i : Fin d) : hit R j i = 0 ∨ hit R j i = 1 := by
  by_cases h : i = j
  · subst i
    simp [hit, pulse, Pi.single_eq_of_ne (R.distinct j)]
  · by_cases h' : R.pred i = j
    · simp [hit, pulse, Pi.single_eq_of_ne h, h']
    · simp [hit, pulse, Pi.single_eq_of_ne h, Pi.single_eq_of_ne h']

private theorem sum_hit (j : Fin d) : ∑ i, hit R j i = 2 := by
  unfold hit
  rw [sum_add_distrib, Equiv.sum_comp R.pred (pulse j 0)]
  have one : ∑ i, pulse j 0 i = 1 := by
    rw [sum_eq_single j]
    · simp [pulse]
    · intro i _ h
      simp [pulse, Pi.single_eq_of_ne h]
    · simp
  rw [one]
  norm_num

private theorem pulse_excess (j i : Fin d) (s : ℕ) (h : ℝ) (hh : 0 ≤ h) :
    pos (|state R (pulse j) s i| - h) = hit R j i * pos ((s : ℝ) - h) := by
  have eq : state R (pulse j) s i = s * hit R j i := by
    simp [state, hit, pulse, mul_add]
  rw [eq]
  rcases hit_cases R j i with e | e
  · simp [e, pos, hh]
  · simp [e]

private theorem all_lower (hd : 2 ≤ d) (T : ℕ) (C : Rule d → Prop) :
    liftedCost R T ∈ lowerBounds (levels R T C) := by
  rintro η ⟨y, _, hf, hcost⟩
  let j : Fin d := ⟨0, by omega⟩
  refine le_trans ?_ (hcost (pulse j) (pulse_valid j))
  apply sum_le_sum
  intro t ht
  calc
    _ = ∑ i, (2 * age R t + hit R j i * pos ((R.last t : ℝ) - age R t)) := by
      rw [sum_add_distrib, sum_const, card_univ, Fintype.card_fin, nsmul_eq_mul,
          ← sum_mul, sum_hit]
      ring
    _ ≤ spend t y (history R (pulse j) t) := by
      apply sum_le_sum
      intro i _
      have h := required R hf (pulse_valid j) ht i
      rw [← pulse_excess R j i (R.last t) (age R t) (age_nonneg R t),
          ← hinge_identity _ _ (age_nonneg R t)]
      exact add_le_add h.1 h.2

/-- Exact guaranteed levels for the three policy classes and the
unrestricted class with the same dates and information. -/
theorem exact_ring (R : Network d) (hd : 2 ≤ d) (T : ℕ) :
    IsLeast (levels R T Static) (staticCost d T) ∧
    IsLeast (levels R T Affine) (affineCost R T) ∧
    IsLeast (levels R T (Lifted R)) (liftedCost R T) ∧
    IsLeast (levels R T (fun _ => True)) (liftedCost R T) := by
  refine ⟨static_optimum R T, affine_optimum R T,
    ⟨lifted_upper R T, all_lower R hd T _⟩, ?_, all_lower R hd T _⟩
  obtain ⟨y, _, hf, hc⟩ := lifted_upper R T
  exact ⟨y, trivial, hf, hc⟩

end
end ThesisProofs.Ring
