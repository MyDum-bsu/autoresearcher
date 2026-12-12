import AroProofs.BridgeO2LiftedADR

/-! Complete both sides of the Chen–Zhang example and the two-dimensional
separability gap. These statements use the original level sets and data. -/
namespace ThesisProofs.Separation
noncomputable section
open BridgeFormalV2 BridgeFormalV2.Data
open AroProofs.BridgeO1ADRExactness AroProofs.BridgeO2LiftedADR

private theorem cross_optima (d : ℕ) (hd : 0 < d) :
    IsLeast (aroLevels (chenZhangND d hd) (l1CrossPolytope d)) (1 : ℝ) ∧
    IsLeast (adrLevels (chenZhangND d hd) (l1CrossPolytope d)) (d : ℝ) := by
  obtain ⟨upper, lower⟩ := l1_cross_polytope_adr_ratio_linear d hd
  refine ⟨⟨upper, ?_⟩, ⟨?_, fun _ h => lower _ h⟩⟩
  · intro η h
    let i : Fin d := ⟨0, hd⟩
    let e : Fin d → ℝ := Pi.single i (1 : ℝ)
    have he : e ∈ l1CrossPolytope d := by
      change ∑ j, |e j| ≤ 1
      rw [Finset.sum_eq_single i]
      · simp [e]
      · intro j _ hji
        simp [e, Pi.single_eq_of_ne hji]
      · simp
    obtain ⟨y, hy, cost⟩ := h e he
    have bound (j : Fin d) : e j ≤ y j := by
      have h' := hy ⟨j.val, by omega⟩
      have val : (⟨j.val % d, Nat.mod_lt _ hd⟩ : Fin d) = j := Fin.ext (Nat.mod_eq_of_lt j.isLt)
      simpa [chenZhangND, val, j.isLt] using h'
    have nonneg (j : Fin d) (_ : j ∈ Finset.univ) : 0 ≤ y j := by
      apply le_trans _ (bound j)
      by_cases hji : j = i
      · simp [hji, e]
      · simp [e, Pi.single_eq_of_ne hji]
    have hi : 1 ≤ y i := by simpa [e] using bound i
    exact hi.trans ((Finset.single_le_sum nonneg (Finset.mem_univ i)).trans cost)
  · apply (static_subset_adr_subset_aro _ _).1
    refine ⟨fun _ => 1, ?_⟩
    intro ξ hξ
    constructor
    · intro idx
      let j : Fin d := ⟨idx.val % d, Nat.mod_lt _ hd⟩
      have hj : |ξ j| ≤ 1 :=
        (Finset.single_le_sum (f := fun i => |ξ i|) (fun i _ => abs_nonneg _)
          (Finset.mem_univ j)).trans hξ
      change -(1 : ℝ) ≤ 0 + (if idx.val < d then -ξ j else ξ j)
      split <;> linarith [(abs_le.mp hj).1, (abs_le.mp hj).2]
    · change ∑ _ : Fin d, (1 : ℝ) ≤ d
      simp

private abbrev D := bridgeAdrGapData
private abbrev Plan := D.ControlBlock 1
private abbrev Path := D.NoiseBlock 1

private theorem components (v : D.Z) (i : Fin 2) : -1 ≤ v.val i ∧ v.val i ≤ 1 := by
  obtain ⟨w, hw⟩ := v.property
  have eq : D.deviation w i = w.val 0 i := by
    simp [D, Data.deviation, Data.run, Data.step, Data.blockAt, bridgeAdrGapData]
  rw [← hw, eq]
  exact w.property 0 i

private theorem terminal (a : Plan) (u : D.DeviationPolicy) (v : D.Z) (w : Path) (i : Fin 2) :
    D.aroTerminal a u v w i = a.val 0 0 + (u.rule v).val 0 0 + v.val i + w.val 0 i := by
  have val : (if h : 0 < 1 then a.val ⟨0, h⟩ else 0) = a.val 0 := rfl
  simp only [D, Data.aroTerminal, Data.expansion, Data.nominal, Data.run, Data.step, Data.blockAt,
    bridgeAdrGapData, pow_one, pow_zero, Fin.sum_univ_one, Fin.val_zero, Nat.sub_self, val,
    Module.End.one_apply, LinearMap.id_apply, LinearMap.coe_mk, AddHom.coe_mk, Pi.add_apply,
    zero_add, add_zero]
  ring

private def first : Plan := ⟨fun _ _ => 1, fun _ _ => ⟨by norm_num, le_rfl⟩⟩

private def response (f : D.Z → ℝ) (hc : Continuous f)
    (hb : ∀ v, -1 ≤ f v ∧ f v ≤ 1) : D.DeviationPolicy where
  rule := fun v => ⟨fun _ _ => f v, fun _ _ => hb v⟩
  borel := (Continuous.subtype_mk (continuous_pi fun _ => continuous_pi fun _ => hc) _).measurable

private theorem upper (f : D.Z → ℝ) (hc : Continuous f) (hb : ∀ v, -1 ≤ f v ∧ f v ≤ 1)
    (hf : ∀ v (i : Fin 2), -v.val i ≤ f v) (η : ℝ)
    (cost : ∀ v, 4 + 2 * f v + v.val 0 + v.val 1 ≤ η) :
    D.AROBound first (response f hc hb) η := by
  let u := response f hc hb
  intro v w
  have eval (i : Fin 2) : D.aroTerminal first u v w i = 1 + f v + v.val i + w.val 0 i :=
    terminal first u v w i
  have hw (i : Fin 2) : -1 ≤ w.val 0 i ∧ w.val 0 i ≤ 1 := w.property 0 i
  constructor
  · intro i
    change 0 ≤ D.aroTerminal first u v w i ∧ D.aroTerminal first u v w i ≤ 4
    rw [eval]
    constructor <;> linarith [(hw i).1, (hw i).2, (components v i).2, (hb v).2, hf v i]
  · change D.aroTerminal first u v w 0 + D.aroTerminal first u v w 1 ≤ η
    rw [eval, eval]
    linarith [cost v, (hw 0).2, (hw 1).2]

private theorem square_optima :
    IsLeast D.aroLevels (6 : ℝ) ∧ IsLeast (bridgeSeparableLevels D rfl) (8 : ℝ) := by
  refine ⟨⟨?_, ?_⟩, ⟨?_, fun η h => exists_bridge_2d_separable_strict_gap.2 η h⟩⟩
  · let f (v : D.Z) := max (-v.val 0) (-v.val 1)
    have hc : Continuous f :=
      (((continuous_apply (0 : Fin 2)).comp continuous_subtype_val).neg).max
        (((continuous_apply (1 : Fin 2)).comp continuous_subtype_val).neg)
    have hb (v : D.Z) : -1 ≤ f v ∧ f v ≤ 1 := by
      have h0 := components v 0
      have h1 := components v 1
      exact ⟨le_trans (by linarith) (le_max_left _ _), max_le (by linarith) (by linarith)⟩
    refine ⟨first, response f hc hb, upper f hc hb ?_ 6 ?_⟩
    · intro v i
      fin_cases i
      · exact le_max_left _ _
      · exact le_max_right _ _
    · intro v
      dsimp [f]
      rcases max_choice (-v.val 0) (-v.val 1) with eq | eq <;>
        linarith [(components v 0).1, (components v 1).1, (components v 0).2, (components v 1).2]
  · rintro η ⟨a, u, hu⟩
    let mixed : Path := ⟨fun _ j => if j = 0 then -1 else 1,
      by intro t j; change -1 ≤ _ ∧ _ ≤ (1 : ℝ); by_cases h : j = 0 <;> norm_num [h]⟩
    let up : Path := ⟨fun _ _ => 1, fun _ _ => ⟨by norm_num, le_rfl⟩⟩
    let v := D.observedDeviation mixed
    have hv (i : Fin 2) : v.val i = mixed.val 0 i := by
      change D.deviation mixed i = _
      simp [D, Data.deviation, Data.run, Data.step, Data.blockAt, bridgeAdrGapData]
    have h0 : v.val 0 = -1 := hv 0
    have h1 : v.val 1 = 1 := hv 1
    have wall : 0 ≤ D.aroTerminal a u v mixed 0 := ((hu v mixed).1 0).1
    have cost : D.aroTerminal a u v up 0 + D.aroTerminal a u v up 1 ≤ η := (hu v up).2
    rw [terminal, h0] at wall
    rw [terminal, terminal, h0, h1] at cost
    have e0 : mixed.val 0 0 = -1 := rfl
    have e1 : up.val 0 0 = 1 := rfl
    have e2 : up.val 0 1 = 1 := rfl
    linarith
  · let f : D.Z → ℝ := fun _ => 1
    have hb : ∀ v, -1 ≤ f v ∧ f v ≤ 1 := by intro v; norm_num [f]
    let p : SeparableDeviationPolicy D rfl :=
      ⟨response f continuous_const hb, fun _ _ => 1, 0, 0, by
        intro v t; funext i; simp [response, f]⟩
    refine ⟨first, p, upper f continuous_const hb ?_ 8 ?_⟩
    · intro v i
      dsimp [f]
      linarith [(components v i).1]
    · intro v
      dsimp [f]
      linarith [(components v 0).2, (components v 1).2]

theorem exact_separation (d : ℕ) (hd : 0 < d) :
    IsLeast (aroLevels (chenZhangND d hd) (l1CrossPolytope d)) 1 ∧
    IsLeast (adrLevels (chenZhangND d hd) (l1CrossPolytope d)) (d : ℝ) ∧
    IsLeast (liftedAdrLevels (chenZhangND d hd) (l1CrossPolytope d) (absLift d)) 1 ∧
    IsLeast bridgeAdrGapData.aroLevels 6 ∧
    IsLeast (bridgeSeparableLevels bridgeAdrGapData rfl) 8 := by
  rw [segregated_ladr_exact_on_l1_cross_polytope]
  obtain ⟨ha, hd'⟩ := cross_optima d hd
  exact ⟨ha, hd', ha, square_optima⟩

end
end ThesisProofs.Separation
