import Mathlib.Algebra.Order.Archimedean.Real.Basic
import AroProofs.P6Blind
import AroProofs.P6Upper
import AroProofs.P6Lower
import AroProofs.P6Buffer
import AroProofs.P6BufferSupport
import AroProofs.P6Raw

/-! Scalar durable stock, continuous innovations and a single integer budget. Values
are infima of feasible worst-cost *epigraph levels*, so no policy or adversarial
optimizer is silently assumed to exist. Buffered results also exhibit an optimizer. -/
namespace AroProofs.P6
noncomputable section
open Finset

def Levels (T G : ℕ) (c h : ℝ) (classOf : Policy → Prop) : Set ℝ :=
  {v | ∃ X, classOf X ∧ Feasible T G X ∧ ∀ z, Adm T G z → J T c h X z ≤ v}

def Sparse (T s : ℕ) (X : Policy) : Prop :=
  ∃ a A, X = affine a A ∧ (support T A).card ≤ s

private theorem zeroAdm (T G : ℕ) : Adm T G 0 := by simp [Adm, D]

private theorem static_mem (T G s : ℕ) (c h : ℝ) (hh : 0 ≤ h) :
    c * (min T G : ℕ) + h * ∑ i ∈ range T, ((min (i+1) G : ℕ) : ℝ) ∈
      Levels T G c h (Sparse T s) := by
  exact ⟨_, ⟨_, _, staticStock_affine G, by simp [staticStock_support]⟩,
    staticStock_feasible T G, (staticStock_worst T G c h hh).1⟩

theorem sparse_value_lower {T G s : ℕ} {c h : ℝ} (hT : 0 < T) (hc : 0 ≤ c) (hh : 0 ≤ h) :
    c * blindBound G s T + h * ∑ i ∈ range T, (blindBound G s (i+1) : ℝ) ≤
      sInf (Levels T G c h (Sparse T s)) := by
  apply le_csInf ⟨_, static_mem T G s c h hh⟩
  rintro v ⟨_, ⟨a, A, rfl, hs⟩, hf, hv⟩
  exact (blind_zero_cost_lower hT hc hh hf hs).trans (hv 0 (zeroAdm T G))

theorem static_value {T G : ℕ} {c h : ℝ} (hT : 0 < T) (hc : 0 ≤ c) (hh : 0 ≤ h) :
    sInf (Levels T G c h (Sparse T 0)) =
      c * (min T G : ℕ) + h * ∑ i ∈ range T, ((min (i+1) G : ℕ) : ℝ) := by
  have hlo := sparse_value_lower (G := G) (s := 0) hT hc hh
  have hb (n : ℕ) (hn : 1 ≤ n) : blindBound G 0 n = min n G := by simp [blindBound, max_eq_right hn, min_comm]
  simp only [hb T hT, hb (_+1) (Nat.le_add_left 1 _)] at hlo
  apply le_antisymm _ hlo
  apply csInf_le _ (static_mem T G 0 c h hh)
  refine ⟨c * blindBound G 0 T + h * ∑ i ∈ range T, (blindBound G 0 (i+1) : ℝ), ?_⟩
  rintro v ⟨_, ⟨a, A, rfl, hs⟩, hf, hv⟩
  exact (blind_zero_cost_lower hT hc hh hf hs).trans (hv 0 (zeroAdm T G))

theorem adaptive_value {T G : ℕ} {c h : ℝ} (hG : 1 ≤ G) (hGT : G ≤ T) (hc : 0 ≤ c) (hh : 0 ≤ h) :
    sInf (Levels T G c h (fun _ => True)) = c + h*T + max 0 (c-h)*((G : ℝ)-1) := by
  let v := c + h*T + max 0 (c-h)*((G : ℝ)-1)
  have mem : v ∈ Levels T G c h (fun _ => True) := by
    refine ⟨capped G, trivial, capped_feasible, ?_⟩
    simpa only [v, max_comm] using (capped_worst hG hGT (c := c) hh).1
  have lb : ∀ w ∈ Levels T G c h (fun _ => True), v ≤ w := by
    rintro w ⟨X, _, hf, hw⟩
    obtain ⟨z, hz, h⟩ := adaptive_lower hG hGT hc hh hf.1 hf.2.1
    exact h.trans (hw z hz)
  exact le_antisymm (csInf_le ⟨v, fun _ hw => lb _ hw⟩ mem) (le_csInf ⟨v, mem⟩ lb)

/-- Both sides of the plotted bracket concern the *same*, optimized-over-masks value.
At the lag threshold the upper envelope switches to the better of two feasible rules. -/
theorem sparse_bracket {T G s : ℕ} {c h : ℝ} (hG : 1 ≤ G) (hGT : G ≤ T)
    (hc : 0 ≤ c) (hh : 0 ≤ h) :
    let v := sInf (Levels T G c h (Sparse T s))
    let vStatic := c * (min T G : ℕ) + h * ∑ i ∈ range T, ((min (i+1) G : ℕ) : ℝ)
    let vLag := c + h*T + max (c-h) 0 * (min G (T-1) : ℕ)
    max (c + h*T + max 0 (c-h)*((G : ℝ)-1))
      (c * blindBound G s T + h * ∑ i ∈ range T, (blindBound G s (i+1) : ℝ)) ≤ v ∧
      v ≤ if T-1 ≤ s then min vStatic vLag else vStatic := by
  dsimp only
  have hT : 1 ≤ T := hG.trans hGT
  have lb : ∀ w ∈ Levels T G c h (Sparse T s), c + h*T + max 0 (c-h)*((G : ℝ)-1) ≤ w := by
    rintro w ⟨X, _, hf, hw⟩
    obtain ⟨z, hz, h⟩ := adaptive_lower hG hGT hc hh hf.1 hf.2.1
    exact h.trans (hw z hz)
  have hs := static_mem T G s c h hh
  have hb : BddBelow (Levels T G c h (Sparse T s)) := ⟨_, fun _ hw => lb _ hw⟩
  refine ⟨max_le (le_csInf ⟨_, hs⟩ lb) (sparse_value_lower hT hc hh), ?_⟩
  split_ifs with hlag
  · apply le_min (csInf_le hb hs)
    apply csInf_le hb
    exact ⟨lag, ⟨_, _, lag_affine.symm, (lag_support_card T).le.trans hlag⟩,
      lag_feasible, (lag_worst hT hh).1⟩
  · exact csInf_le hb hs

/-- Stronger than value equality: an explicit raw-basis sparse policy is feasible,
its bound is attained, and every causal feasible competitor incurs at least that cost. -/
def RawOptimal (T G s : ℕ) (c h : ℝ) (lo : Path) (Δ v : ℝ) : Prop :=
  (∃ Q, Sparse T s Q ∧ RawFeasible T G lo Δ Q ∧
    (∀ z, Adm T G z → J T c h Q (demand lo Δ z) ≤ v) ∧
    ∃ z, Adm T G z ∧ J T c h Q (demand lo Δ z) = v) ∧
  ∀ Q, RawFeasible T G lo Δ Q → ∃ z, Adm T G z ∧ v ≤ J T c h Q (demand lo Δ z)

theorem terminal_buffer_exact {T G : ℕ} {c h Δ : ℝ} {lo : Path}
    (hG : 1 ≤ G) (hGT : G < T) (hh : 0 < h) (hc : h ≤ c) (hΔ : 0 < Δ)
    (hlo : ∀ i < T, 0 ≤ lo i) (hbuf : Δ*(1-2*h/(c+h)) ≤ lo (T-1)) :
    RawOptimal T G (2*T-3) c h lo Δ (c*D T lo + Δ*(c*G + h*((T : ℝ)-G+1))) := by
  let α := 2*h/(c+h)
  have hT : 2 ≤ T := by omega
  have hpos : 0 < c+h := by linarith
  have ha : 0 ≤ α := div_nonneg (by positivity) hpos.le
  have hb : α ≤ 1 := (div_le_iff₀ hpos).2 (by linarith)
  let Q := affine (bufferRawIntercept lo Δ α G T) (bufferRawSlope T α)
  have he (z : Path) (n : ℕ) (hn : n ≤ T) :
      Q n (demand lo Δ z) = D n lo + Δ * buffered T G α n z :=
    bufferRawAffine_eq lo z Δ α G T hT n hn
  have hj (z : Path) := raw_cost_of_agreement (c := c) (h := h) (he z)
  constructor
  · refine ⟨Q, ⟨_, _, rfl, bufferRawSupport_le T hT α⟩, ?_, ?_, ?_⟩
    · refine ⟨affine_causal T _ _, fun _ => by simp [Q, affine], ?_⟩
      intro z hz i hi
      rw [he z _ hi, he z _ hi.le, demand_prefix]
      constructor
      · exact add_le_add le_rfl (mul_le_mul_of_nonneg_left (buffered_covers ha hb z hz i hi) hΔ.le)
      · have hn := buffered_raw_nonneg hT hz ha hb hΔ.le hlo hbuf i hi
        rw [show D (i+1) lo = D i lo + lo i from sum_range_succ ..]
        linarith only [hn]
    · intro z hz
      rw [hj z, buffered_cost (by omega) hh hc]
      have hn := (hz.1 (T-1) (by omega)).1
      exact add_le_add le_rfl (mul_le_mul_of_nonneg_left (sub_le_self _ (mul_nonneg hh.le hn)) hΔ.le)
    · refine ⟨0, zeroAdm T G, ?_⟩
      rw [hj 0, buffered_cost (by omega) hh hc]; simp
  · intro Q hf
    obtain ⟨ca, cv⟩ := normalized_covers hΔ hf
    obtain ⟨z, hz, he⟩ := adaptive_lower hG hGT.le (hh.le.trans hc) hh.le ca cv
    refine ⟨z, hz, ?_⟩
    rw [max_eq_right (sub_nonneg.mpr hc)] at he
    rw [raw_cost_normalized hΔ Q]
    apply add_le_add le_rfl
    apply mul_le_mul_of_nonneg_left _ hΔ.le
    linarith only [he]

/-- The offset path is unrestricted beyond the four modeled slots. -/
def refutedOffsets : Path := fun i => if i = 0 then 2 else if i = 1 then 3 else if i = 2 then 1 else 5

theorem refuted_parent_c83f2a6 :
    RawOptimal 4 2 5 10 1 refutedOffsets 2 156 ∧ (156 : ℝ) < 2046/13 := by
  constructor
  · have h := terminal_buffer_exact (T := 4) (G := 2) (c := 10) (h := 1) (Δ := 2)
      (lo := refutedOffsets) (by decide) (by decide) (by norm_num) (by norm_num) (by norm_num)
      (by intro i _; unfold refutedOffsets; split_ifs <;> norm_num) (by norm_num [refutedOffsets])
    norm_num [D, sum_range_succ, refutedOffsets] at h
    exact h
  · norm_num

end
end AroProofs.P6
