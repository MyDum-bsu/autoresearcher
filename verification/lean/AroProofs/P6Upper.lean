import AroProofs.P6Model
import Mathlib.Algebra.Order.BigOperators.Group.Finset

/-! Attained upper certificates for scalar durable inventory on the continuous budget set. -/
namespace AroProofs.P6
noncomputable section
open Finset

/-- One initial unit; subsequent orders replace the last observed demand. -/
def lag : Policy
  | 0, _ => 0
  | i+1, z => 1 + D i z

/-- Cap cumulative replacement production at the shared budget. -/
def capped (G : ℕ) : Policy := fun n z => min (G : ℝ) (lag n z)

private theorem step (i : ℕ) (z : Path) : D (i+1) z = D i z + z i :=
  sum_range_succ _ _

private theorem pref {T G : ℕ} {z : Path} (hz : Adm T G z) {i j : ℕ}
    (hij : i ≤ j) (hj : j ≤ T) : D i z ≤ D j z := by
  induction j with
  | zero => simp [Nat.le_zero.mp hij]
  | succ j ih =>
    rcases Nat.eq_or_lt_of_le hij with he|hlt
    · rw [he]
    · rw [step]; have := ih (by omega) (by omega); linarith [(hz.1 j (by omega)).1]

private theorem pref_le_index {T G : ℕ} {z : Path} (hz : Adm T G z) {i : ℕ}
    (hi : i ≤ T) : D i z ≤ i := by
  calc D i z ≤ ∑ _k ∈ range i, (1 : ℝ) :=
         sum_le_sum fun k hk => (hz.1 k (lt_of_lt_of_le (mem_range.mp hk) hi)).2
       _ = _ := by simp

theorem lag_feasible {T G : ℕ} : Feasible T G lag := by
  refine ⟨?_, ?_, fun _ => rfl, ?_⟩
  · intro i _ z w e
    exact congrArg (fun r : ℝ => 1 + r) (sum_congr rfl fun k hk => e k (mem_range.mp hk))
  · intro z hz i hi
    simp only [lag, step]; linarith [(hz.1 i hi).2]
  · intro z hz i hi
    cases i with
    | zero => simp [lag, D]
    | succ i => simp only [lag, step]; linarith [(hz.1 i (by omega)).1]

theorem capped_feasible {T G : ℕ} : Feasible T G (capped G) := by
  obtain ⟨ca, co, init, inc⟩ := @lag_feasible T G
  refine ⟨fun i hi z w e => congrArg (min (G : ℝ)) (ca i hi z w e), ?_, ?_, ?_⟩
  · intro z hz i hi
    exact le_min ((pref hz (Nat.succ_le_of_lt hi) le_rfl).trans hz.2) (co z hz i hi)
  · intro z; simp [capped, lag]
  · intro z hz i hi; exact min_le_min_left _ (inc z hz i hi)

private theorem lag_inventory (T : ℕ) (z : Path) :
    (∑ i ∈ range T, (lag (i+1) z - D (i+1) z)) = T - D T z := by
  calc _ = ∑ i ∈ range T, (1 - z i) := by
         apply sum_congr rfl; intro i _; rw [lag, step]; ring
       _ = _ := by simp [sum_sub_distrib, D]

/-- If the rule lies below replacement production and its last production is
in `[1,1+R]`, its entire worst-cost estimate reduces to a scalar interval. -/
private theorem interval_upper {n R : ℕ} {X : Policy} {c h : ℝ} (hh : 0 ≤ h) (z : Path)
    (below : ∀ i < n+1, X (i+1) z ≤ lag (i+1) z) (last : 1 ≤ X (n+1) z)
    (top : X (n+1) z ≤ 1 + R) (hn : 0 ≤ z n) :
    J (n+1) c h X z ≤ c + h * (n+1 : ℕ) + max (c-h) 0 * R := by
  have s := sum_le_sum (s := range (n+1)) (fun i hi => sub_le_sub_right (below i (mem_range.mp hi)) (D (i+1) z))
  rw [lag_inventory] at s
  have e := below n (by omega)
  simp only [lag] at e
  have ed : X (n+1) z - 1 ≤ D (n+1) z := by rw [step]; linarith
  have p := mul_le_mul (le_max_left (c-h) 0) (show X (n+1) z - 1 ≤ R by linarith)
    (sub_nonneg.mpr last) (le_max_right _ _)
  unfold J
  linarith [mul_le_mul_of_nonneg_left s hh, mul_le_mul_of_nonneg_left ed hh]

/-- A block of `r` unit demands followed by zeros. In particular the last
slot is zero whenever `r ≤ T-1`. -/
private def block (r : ℕ) : Path := fun i => if i < r then 1 else 0

private theorem block_D (r i : ℕ) : D i (block r) = ↑(min i r) := by
  induction i with
  | zero => simp [D]
  | succ i ih =>
    rw [step, ih]; by_cases e : i < r
    · simp [block, e, min_eq_left (Nat.le_of_lt e), min_eq_left (Nat.succ_le_of_lt e)]
    · simp [block, e, min_eq_right (Nat.le_of_not_lt e), min_eq_right (show r ≤ i+1 by omega)]

private theorem block_adm {T G r : ℕ} (hr : r ≤ G) : Adm T G (block r) := by
  refine ⟨fun i _ => ?_, ?_⟩
  · dsimp [block]; split <;> norm_num
  · rw [block_D]; exact_mod_cast (min_le_right T r).trans hr

private theorem block_cost {n r : ℕ} (hr : r ≤ n) (c h : ℝ) {X : Policy}
    (e : ∀ i, X (i+1) (block r) = lag (i+1) (block r)) :
    J (n+1) c h X (block r) = c + h * (n+1 : ℕ) + (c-h)*r := by
  unfold J; simp only [e]; rw [lag_inventory]
  simp only [lag, block_D, min_eq_right hr, min_eq_right (show r ≤ n+1 by omega)]; ring

private theorem attain {n G R : ℕ} (hR : R ≤ G) (hRn : R ≤ n) {X : Policy} (c h : ℝ)
    (agree : ∀ r ≤ R, ∀ i, X (i+1) (block r) = lag (i+1) (block r)) :
    ∃ z, Adm (n+1) G z ∧ J (n+1) c h X z = c + h * (n+1 : ℕ) + max (c-h) 0 * R := by
  by_cases e : 0 ≤ c-h
  · exact ⟨block R, block_adm hR, by rw [block_cost hRn c h (agree R le_rfl), max_eq_left e]⟩
  · refine ⟨block 0, block_adm (Nat.zero_le _), ?_⟩
    rw [block_cost (Nat.zero_le n) c h (agree 0 (Nat.zero_le _)), max_eq_right (le_of_not_ge e)]
    simp

/-- Exact lag-one cost. The last slot cannot increase cumulative production. -/
theorem lag_worst {T G : ℕ} (hT : 1 ≤ T) {c h : ℝ} (hh : 0 ≤ h) :
    Worst T G c h lag (c + h*T + max (c-h) 0 * (min G (T-1) : ℕ)) := by
  obtain ⟨n, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (by omega : T ≠ 0)
  simp only [Nat.succ_sub_one]
  refine ⟨?_, attain (min_le_left _ _) (min_le_right _ _) c h (fun _ _ _ => rfl)⟩
  intro z hz
  have lo := pref hz (Nat.zero_le n) (Nat.le_succ n)
  simp [D] at lo
  apply interval_upper hh z (fun _ _ => le_rfl) _ _ (hz.1 n (by omega)).1
  · simp only [lag]; change 0 ≤ D n z at lo; linarith
  · simp only [lag, Nat.cast_min, add_le_add_iff_left]; exact le_min
      ((pref hz (Nat.le_succ n) le_rfl).trans hz.2) (pref_le_index hz (Nat.le_succ n))

/-- Exact capped-rule cost. Unit demands on the witness do not cross the cap. -/
theorem capped_worst {T G : ℕ} (hG : 1 ≤ G) (hGT : G ≤ T) {c h : ℝ} (hh : 0 ≤ h) :
    Worst T G c h (capped G) (c + h*T + max (c-h) 0 * ((G : ℝ)-1)) := by
  obtain ⟨n, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (by omega : T ≠ 0)
  obtain ⟨r, rfl⟩ := Nat.exists_eq_succ_of_ne_zero (by omega : G ≠ 0)
  rw [Nat.cast_succ r, add_sub_cancel_right]
  refine ⟨?_, attain (Nat.le_succ r) (by omega) c h ?_⟩
  · intro z hz
    have lo := pref hz (Nat.zero_le n) (Nat.le_succ n)
    simp [D] at lo
    apply interval_upper hh z (fun _ _ => min_le_right _ _) _ _ (hz.1 n (by omega)).1
    · apply le_min
      · exact_mod_cast hG
      · simp only [lag]; change 0 ≤ D n z at lo; linarith
    · unfold capped; rw [add_comm (1:ℝ), ← Nat.cast_succ]; exact min_le_left _ _
  · intro k hk i
    apply min_eq_right
    simp only [lag, block_D, Nat.cast_succ]; have : (min i k : ℝ) ≤ r := by
      exact_mod_cast (min_le_right i k).trans hk
    push_cast; linarith

/-- Raw order coefficients: only the immediate subdiagonal is used. -/
def lagSlope (i k : ℕ) : ℝ := if i = k + 1 then 1 else 0

theorem lag_affine : affine (fun i => if i = 0 then 1 else 0) lagSlope = lag := by
  funext n z
  induction n with
  | zero => simp [affine, lag]
  | succ n ih =>
    rw [affine, sum_range_succ]
    change affine _ lagSlope n z + _ = _
    rw [ih]
    cases n with
    | zero => simp [lag, D]
    | succ k =>
      simp only [Nat.succ_ne_zero, ite_false, zero_add, lag, step]
      have row : (∑ j ∈ range (k+1), lagSlope (k+1) j * z j) = z k := by
        rw [sum_eq_single k]
        · simp [lagSlope]
        · intro j _ hj; simp [lagSlope, Ne.symm hj]
        · simp
      rw [row]; ring

/-- There is exactly one counted slope for every order after the initial one. -/
theorem lag_support_card (T : ℕ) : (support T lagSlope).card = T-1 := by
  let diag : ℕ ↪ ℕ × ℕ := ⟨fun k => (k+1, k), fun _ _ e => congrArg Prod.snd e⟩
  have e : support T lagSlope = (range (T-1)).map diag := by
    ext ⟨i,k⟩
    simp only [support, mem_filter, mem_product, mem_range, mem_map]
    constructor
    · rintro ⟨⟨hi,_⟩, _, h⟩
      have hik : i = k+1 := by by_contra hn; simp [lagSlope, hn] at h
      exact ⟨k, by omega, by rw [hik]; rfl⟩
    · rintro ⟨j, hj, he⟩
      change (j+1, j) = (i,k) at he
      obtain ⟨rfl, rfl⟩ := Prod.mk.inj he
      exact ⟨⟨by omega, by omega⟩, by omega, by simp [lagSlope]⟩
  rw [e, card_map, card_range]

end
end AroProofs.P6
