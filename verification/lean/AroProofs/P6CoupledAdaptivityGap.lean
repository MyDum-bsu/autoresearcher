import AroProofs.BridgeO4Scheduling
import AroProofs.P6SupportFrontier

/-! # Coupled closure timing and the first-purchase boundary

The initial state is known. A closure purchases a reading; the purchase itself
cannot use that reading. With a pathwise budget of one, record a trajectory's
entire schedule by its optional purchase date. Before that date the observation
history is empty. Thus two paths with no earlier purchase must agree on whether
to buy now. This necessary condition alone rules out a positive timing gap,
regardless of the plant's coupling. Controls *after* purchase can still adapt.
-/
namespace AroProofs.P6CoupledAdaptivityGap

open BridgeFormalV2

abbrev Schedule (D : Data) (T : ℕ) := D.NoiseBlock T → Option (Fin T)

def Unread {T : ℕ} (date : Option (Fin T)) (t : Fin T) : Prop :=
  ∀ i < t, date ≠ some i

def Causal {D : Data} {T : ℕ} (s : Schedule D T) : Prop :=
  ∀ w v t, Unread (s w) t → Unread (s v) t → (s w = some t ↔ s v = some t)

/-- At the earlier of two different proposed dates both paths would have the
same empty reading history, contradicting a different purchase decision. -/
theorem one_closure_is_static {D : Data} {T : ℕ} {s : Schedule D T} (hs : Causal s) :
    ∃ date, s = fun _ => date := by
  have onset (w v : D.NoiseBlock T) (t : Fin T) (hw : s w = some t)
      (hv : Unread (s v) t) : s v = some t := by
    apply (hs w v t ?_ hv).mp hw
    intro i hi he
    exact hi.ne (Option.some.inj (he.symm.trans hw))
  have transfer (w v : D.NoiseBlock T) (t : Fin T) (hw : s w = some t) : s v = some t := by
    apply onset w v t hw
    intro i hi he
    have early := onset v w i he (by
      intro j hj hjw
      exact (hj.trans hi).ne (Option.some.inj (hjw.symm.trans hw)))
    exact hi.ne (Option.some.inj (early.symm.trans hw))
  let zeroPath : D.NoiseBlock T := ⟨0, fun _ _ => ⟨by simpa using neg_nonpos.mpr D.rho_pos.le,
                                                        by simpa using D.rho_pos.le⟩⟩
  refine ⟨s zeroPath, funext fun w => ?_⟩
  cases hw : s w with
  | some t => exact (transfer w zeroPath t hw).symm
  | none =>
    cases hz : s zeroPath with
    | none => rfl
    | some t => exact (hw.symm.trans (transfer zeroPath w t hz))

/-- Equality of whole attainable epigraphs, not just of attained optima.
`levels` can optimize any causal controller for a given timing rule. We do
not replace its post-measurement control block with an open-loop control. -/
theorem one_closure_levels_eq (D : Data) (T : ℕ) (levels : Schedule D T → Set ℝ) :
    {η | ∃ s, Causal s ∧ η ∈ levels s} = {η | ∃ date, η ∈ levels (fun _ => date)} := by
  ext η
  constructor
  · rintro ⟨s, hs, hη⟩
    obtain ⟨date, rfl⟩ := one_closure_is_static hs
    exact ⟨date, hη⟩
  · rintro ⟨date, hη⟩
    exact ⟨fun _ => date, fun _ _ _ _ _ => Iff.rfl, hη⟩

/-! ## Beacon and pulse family

There are `r+1` delivery windows and `k+1` state coordinates. A purchased
initial reading (a head-only state) identifies the active window `j`. Each
window loads the leaves with a common impulse, ±1 at `j` and zero otherwise.
The controller may buy the loaded state before choosing the scalar control.
Settlement adds an independent ±1 head innovation **after** that choice. The
objective is peak absolute settlement head (two linear epigraph rows per
window). Settlement is not a decision epoch. This finite, correlated joint
noise support is part of the instance, not the full product disturbance box.
-/
noncomputable section
open Finset

private def head (k : ℕ) (v : ℝ) : Vec (k+1) := fun i => if i = 0 then v else 0
private def leaves (k : ℕ) (v : ℝ) : Vec (k+1) := fun i => if i = 0 then 0 else v

def plant (k r : ℕ) : Data where
  n := k+1
  m := 1
  p := k+1
  rows := 0
  r := 1
  q := 1
  n_pos := by omega
  m_pos := by decide
  p_pos := by omega
  r_pos := by decide
  q_pos := by decide
  A := {
    toFun := fun x => head k (∑ i : Fin k, x i.succ)
    map_add' := by intro x y; ext i; simp [head, Finset.sum_add_distrib, ite_add_zero]
    map_smul' := by intro c x; ext i; simp [head, Finset.mul_sum, mul_ite] }
  B := {
    toFun := fun u => head k (-u 0)
    map_add' := by intro x y; ext i; simp [head, ite_add_zero, add_comm]
    map_smul' := by intro c x; ext i; simp [head, mul_ite] }
  E := LinearMap.id
  x0 := 0
  umin := fun _ => -(k : ℝ)
  umax := fun _ => k
  control_nonempty := by intro _; exact neg_le_self (Nat.cast_nonneg k)
  rho := r+1
  rho_pos := by positivity
  H := 0
  gmin := 0
  gmax := 0
  c := LinearMap.proj 0

/-- Every leaf alone changes the other (head) coordinate. Zeroing all
these off-diagonal coefficients removes the pulse from every cost row. -/
theorem coupling_witness (k r : ℕ) (i : Fin k) :
    i.succ ≠ 0 ∧ (plant k r).A (Pi.single i.succ 1) (0 : Fin (k+1)) = 1 := by
  classical
  refine ⟨Fin.succ_ne_zero _, ?_⟩
  change head k (∑ t : Fin k, (Pi.single i.succ (1 : ℝ) : Vec (k+1)) t.succ) 0 = 1
  simp [head, Pi.single_apply]

private def sign (b : Bool) : ℝ := if b then 1 else -1
private def pulse {r : ℕ} (j i : Fin (r+1)) (b : Bool) : ℝ := if i = j then sign b else 0

/-- The previous settlement head (including the beacon in window zero) is
annihilated on load. This identity allows independent replay of each window. -/
theorem load_reset (k r : ℕ) (previous z : ℝ) :
    (plant k r).step (head k previous) 0 (leaves k z) = leaves k z := by
  ext i
  change head k (∑ t : Fin k, head k previous t.succ) i + head k (-0) i + leaves k z i = _
  simp [head]

private lemma settle_eq (k r : ℕ) (z u e : ℝ) :
    (plant k r).step (leaves k z) (fun _ => u) (head k e) = head k (k*z-u+e) := by
  funext (i : Fin (k+1))
  change head k (∑ t : Fin k, leaves k z t.succ) i + head k (-u) i + head k e i = _
  by_cases hi : i = (0 : Fin (k+1)) <;> simp [leaves, head, hi, sub_eq_add_neg]

/-- Extensional policy on finite paths; the information constraints below
compare the histories of actual readings, not the unobserved noise labels. -/
structure Plan (r : ℕ) where
  beacon : Bool
  dates : Fin (r+1) → Bool → Finset (Fin (r+1))
  action : Fin (r+1) → Bool → Fin (r+1) → ℝ

private def reading {r : ℕ} (P : Plan r) (j : Fin (r+1)) (b : Bool) (i : Fin (r+1)) :=
  if i ∈ P.dates j b then some (pulse j i b) else none

private def past {r : ℕ} (P : Plan r) (j j' : Fin (r+1)) (b b' : Bool) (i : Fin (r+1)) :=
  (P.beacon = true → j = j') ∧ ∀ t < i, reading P j b t = reading P j' b' t

structure Legal (k r : ℕ) (P : Plan r) : Prop where
  budget : ∀ j b, (P.dates j b).card + (if P.beacon then 1 else 0) ≤ r
  purchase : ∀ j j' b b' i, past P j j' b b' i → (i ∈ P.dates j b ↔ i ∈ P.dates j' b')
  control : ∀ j j' b b' i, past P j j' b b' i → reading P j b i = reading P j' b' i →
    P.action j b i = P.action j' b' i
  box : ∀ j b i, |P.action j b i| ≤ k

def Static {r : ℕ} (P : Plan r) := ∃ R, ∀ j b, P.dates j b = R

/-- The first exogenous input writes the beacon into the head. Subsequent
pairs of steps load and settle. Only the beacon and loaded states can be
purchased; in positive leaf dimension their scalar codes are lossless. -/
def rollout (k r : ℕ) (P : Plan r) (j : Fin (r+1)) (b : Bool) (e : Fin (r+1) → Bool) :
    ℕ → Vec (k+1)
  | 0 => (plant k r).step (plant k r).x0 0 (head k j.val)
  | t+1 => let x := rollout k r P j b e t
           if h : t < r+1 then
             let i := (⟨t,h⟩ : Fin (r+1))
             let y := (plant k r).step x 0 (leaves k (pulse j i b))
             (plant k r).step y (fun _ => P.action j b i) (head k (sign (e i)))
           else x

private lemma head_only (k r : ℕ) (P : Plan r) (j : Fin (r+1)) (b : Bool) (e : Fin (r+1) → Bool)
    (t : ℕ) : ∃ v, rollout k r P j b e t = head k v := by
  induction t with
  | zero =>
    refine ⟨j.val, ?_⟩
    change (plant k r).A 0 + (plant k r).B 0 + (plant k r).E (head k j.val) = _
    simp only [map_zero, zero_add]; rfl
  | succ t ih =>
    obtain ⟨v,hv⟩ := ih
    by_cases h : t < r+1
    · simp only [rollout, h, ↓reduceDIte, hv, load_reset, settle_eq]; exact ⟨_, rfl⟩
    · simp only [rollout, h, ↓reduceDIte, hv]; exact ⟨_, rfl⟩

theorem window_head (k r : ℕ) (P : Plan r) (j i : Fin (r+1)) (b : Bool) (e : Fin (r+1) → Bool) :
    rollout k r P j b e (i.val+1) 0 = k * pulse j i b - P.action j b i + sign (e i) := by
  obtain ⟨v,hv⟩ := head_only k r P j b e i.val
  simp only [rollout, i.isLt, ↓reduceDIte, hv, load_reset, settle_eq, head, ite_true]

/-- The beacon, loaded pulse and settlement innovation all satisfy the frozen
noise box; each admissible scalar action belongs to the frozen control box. -/
theorem rollout_inputs_ok (k r : ℕ) (P : Plan r) (hP : Legal k r P)
    (j i : Fin (r+1)) (b e : Bool) :
    (plant k r).NoiseOK (head k j.val) ∧ (plant k r).NoiseOK (leaves k (pulse j i b)) ∧
    (plant k r).NoiseOK (head k (sign e)) ∧ (plant k r).ControlOK (fun _ => P.action j b i) := by
  have hr : (0 : ℝ) ≤ r := Nat.cast_nonneg _
  have hj : (j.val : ℝ) < (r : ℝ)+1 := by exact_mod_cast j.isLt
  refine ⟨?_, ?_, ?_, fun _ => abs_le.mp (hP.box j b i)⟩
  · intro t
    change -((r : ℝ)+1) ≤ head k j.val t ∧ head k j.val t ≤ (r : ℝ)+1
    unfold head
    split_ifs <;> constructor <;> linarith [Nat.cast_nonneg (α := ℝ) j.val]
  · intro t
    change -((r : ℝ)+1) ≤ leaves k (pulse j i b) t ∧ leaves k (pulse j i b) t ≤ (r : ℝ)+1
    unfold leaves pulse sign
    split_ifs <;> constructor <;> linarith
  · intro t
    change -((r : ℝ)+1) ≤ head k (sign e) t ∧ head k (sign e) t ≤ (r : ℝ)+1
    unfold head sign
    split_ifs <;> constructor <;> linarith

def Levels (k r : ℕ) (cls : Plan r → Prop) : Set ℝ :=
  {v | ∃ P, Legal k r P ∧ cls P ∧ ∀ j b (i : Fin (r+1)) e,
    |rollout k r P j b e (i.val+1) 0| ≤ v}

private def informed (k r : ℕ) : Plan r where
  beacon := true
  dates j _ := {j}
  action j b i := k * pulse j i b

private lemma informed_legal (k r : ℕ) (hr : 2 ≤ r) : Legal k r (informed k r) := by
  constructor
  · simpa [informed] using hr
  · intro j j' b b' i h
    rw [h.1 rfl]; rfl
  · intro j j' b b' i h he
    obtain rfl := h.1 rfl
    by_cases hij : i = j
    · simpa [reading, informed, hij] using congrArg (fun o => (k : ℝ) * o.getD 0) he
    · simp [informed, pulse, hij]
  · intro j b i
    by_cases hij : i = j <;> cases b <;> simp [informed, pulse, hij, sign]

/-- Opposite settlement innovations after the same action give a dual lower
bound of one. Buying the beacon and then its indicated date attains it. -/
theorem adaptive_minimum (k r : ℕ) (hr : 2 ≤ r) : IsLeast (Levels k r (fun _ => True)) 1 := by
  constructor
  · refine ⟨informed k r, informed_legal k r hr, trivial, ?_⟩
    intro j b i e; rw [window_head]; cases e i <;> simp [informed, sign]
  · rintro v ⟨P, _, _, hv⟩
    have hi := (abs_le.mp (hv 0 true 0 (fun _ => true))).2
    have lo := (abs_le.mp (hv 0 true 0 (fun _ => false))).1
    simp only [window_head, sign, ite_true, Bool.false_eq_true, ite_false] at hi lo
    linarith

private def blind (r : ℕ) : Plan r := ⟨false, fun _ _ => ∅, fun _ _ _ => 0⟩

/-- Even allowing arbitrary causal controls on a fixed schedule, some tag is
missed. Its opposite signs force opposite targets at the same control. -/
theorem static_minimum (k r : ℕ) : IsLeast (Levels k r Static) ((k : ℝ)+1) := by
  constructor
  · refine ⟨blind r, ⟨by simp [blind], by simp [blind], by simp [blind], by simp [blind]⟩,
      ⟨∅, by simp [blind]⟩, ?_⟩
    intro j b i e
    rw [window_head, abs_le]
    by_cases h : i = j <;> cases b <;> cases e i <;> simp [pulse, h, sign, blind] <;> linarith
  · rintro v ⟨P, hP, ⟨R, hR⟩, hv⟩
    have hcard := hP.budget 0 true
    rw [hR] at hcard
    obtain ⟨j, hj⟩ : ∃ j, j ∉ R := by
      by_contra! hall
      have : R = univ := Finset.eq_univ_of_forall hall
      simp [this] at hcard
      omega
    have hp : past P j j true false j := by
      refine ⟨fun _ => rfl, ?_⟩
      intro i hi; simp [reading, hR, pulse, hi.ne]
    have ha := hP.control j j true false j hp (by simp [reading, hR, hj])
    have hi := (abs_le.mp (hv j true j (fun _ => true))).2
    have lo := (abs_le.mp (hv j false j (fun _ => false))).1
    simp [window_head, pulse, sign, ha] at hi lo
    linarith

private lemma fixed_when_one (k : ℕ) {P : Plan 1} (h : Legal k 1 P) : Static P := by
  by_cases hb : P.beacon = true
  · refine ⟨∅, fun j b => card_eq_zero.mp ?_⟩
    simpa [hb] using h.budget j b
  have first (j b) : (0 ∈ P.dates j b ↔ 0 ∈ P.dates 0 true) :=
    h.purchase j 0 b true 0 ⟨fun he => (hb he).elim, fun t ht => (Fin.not_lt_zero t ht).elim⟩
  refine ⟨P.dates 0 true, fun j b => ?_⟩
  ext t
  fin_cases t
  · exact first j b
  · by_cases h0 : 0 ∈ P.dates 0 true
    · have noSecond (m s) : 1 ∉ P.dates m s := by
        intro h1
        have hc : (P.dates m s).card ≤ 1 := (Nat.le_add_right ..).trans (h.budget m s)
        exact (by decide : (0 : Fin 2) ≠ 1) (card_le_one_iff.mp hc ((first m s).mpr h0) h1)
      exact iff_of_false (noSecond j b) (noSecond 0 true)
    · apply h.purchase j 0 b true 1
      refine ⟨fun he => (hb he).elim, fun t ht => ?_⟩
      have ht0 : t = 0 := by apply Fin.ext; change t.val = 0; change t.val < 1 at ht; omega
      have hj : 0 ∉ P.dates j b := fun hh => h0 ((first j b).mp hh)
      simp [ht0, reading, h0, hj]

/-- At budget one the two-window family also has an attained value, but no
strict timing advantage. The static controller may adapt after its purchase. -/
theorem one_purchase_minimum (k : ℕ) : IsLeast (Levels k 1 (fun _ => True)) ((k : ℝ)+1) := by
  obtain ⟨⟨P, hp, _, hv⟩, lower⟩ := static_minimum k 1
  refine ⟨⟨P, hp, trivial, hv⟩, ?_⟩
  rintro v ⟨Q, hQ, _, hv⟩
  exact lower ⟨Q, hQ, fixed_when_one k hQ, hv⟩

/-- Dimension `d` is exact. For every budget at least two the family has an
attained additive gap of `d-1`, hence the optimized adaptive epigraph has
strictly smaller infimum than the optimized static epigraph. -/
theorem strict_dimension_gap (d r : ℕ) (hd : 2 ≤ d) (hr : 2 ≤ r) :
    (plant (d-1) r).n = d ∧
    let a := sInf (Levels (d-1) r (fun _ => True))
    let s := sInf (Levels (d-1) r Static)
    s-a = (d : ℝ)-1 ∧ a < s := by
  refine ⟨by change d-1+1 = d; omega, ?_⟩
  dsimp only
  rw [(adaptive_minimum _ _ hr).csInf_eq, (static_minimum _ _).csInf_eq,
      Nat.cast_sub (by omega : 1 ≤ d)]
  push_cast
  constructor <;> linarith [show (2 : ℝ) ≤ d by exact_mod_cast hd]

end
end AroProofs.P6CoupledAdaptivityGap
