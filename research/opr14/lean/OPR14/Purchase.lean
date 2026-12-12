import OPR14.Model

/-! The recourse decision sees prices. A fractional comparator with integral
mass yields an actual subset. The cut construction adapts the budget-one
thinktank pilot, here returning a finite set with its cost directly. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset
variable {ι κ : Type}

/-- There is a single decision rule on price observations, including when
different deviations yield the same prices. -/
theorem price_policy [DecidableEq ι] [DecidableEq κ]
    (O S : Finset ι) (A Q : Finset κ) (g C B : ℝ) (p : ℕ)
    (c D : ι → ℝ) (ca Da : κ → ℝ) :
    First O S A Q g C B p c D ca Da ↔
      ∃ rule : (ι → ℝ) → (κ → ℝ) → Finset ι × Finset κ,
        ∀ δ α, Scenario O A g δ α →
          let f := fun i => c i + D i * δ i
          let a := fun j => ca j + Da j * α j
          Respond O S A Q C B p f a (rule f a).1 (rule f a).2 := by
  classical
  constructor
  · intro win
    let ok := fun f a (v : Finset ι × Finset κ) => Respond O S A Q C B p f a v.1 v.2
    let rule := fun f a =>
      if h : ∃ v, ok f a v then Classical.choose h else (∅, ∅)
    refine ⟨rule, ?_⟩
    intro δ α h
    obtain ⟨T, U, resp⟩ := win δ α h
    let f := fun i => c i + D i * δ i
    let a := fun j => ca j + Da j * α j
    have hex : ∃ v, ok f a v := ⟨(T, U), resp⟩
    change ok f a (rule f a)
    simp only [rule, dite_eq_left hex]
    exact Classical.choose_spec hex
  · rintro ⟨rule, h⟩ δ α hδ
    exact ⟨_, _, h δ α hδ⟩

theorem price_cut (f : ι → ℝ) {R : Finset ι} (n : ℕ) (hn : n ≤ R.card) :
    ∃ (T : Finset ι) (c : ℝ), T ⊆ R ∧ T.card = n ∧ (∀ i ∈ T, f i ≤ c) ∧
      ∀ i ∈ R, i ∉ T → c ≤ f i := by
  classical
  induction n generalizing R with
  | zero =>
    by_cases ht : R.Nonempty
    · obtain ⟨x, _, hx⟩ := R.exists_min_image f ht
      exact ⟨∅, f x, empty_subset _, card_empty, by simp, fun i hi _ => hx i hi⟩
    · exact ⟨∅, 0, empty_subset _, card_empty, by simp, fun i hi => (ht ⟨i,hi⟩).elim⟩
  | succ n ih =>
    obtain ⟨x, hx, hxle⟩ := R.exists_min_image f (card_pos.mp (by omega))
    have hs : n ≤ (R.erase x).card := by rw [card_erase_of_mem hx]; omega
    obtain ⟨T,c,ht,hct,hlt,hge⟩ := ih hs
    have hx' : x ∉ T := fun h => notMem_erase x R (ht h)
    refine ⟨insert x T, max c (f x), insert_subset hx (ht.trans (erase_subset _ _)),
      by rw [card_insert_of_notMem hx',hct], ?_, ?_⟩
    · intro i hi
      rcases mem_insert.mp hi with he | h
      · rw [he]; exact le_max_right _ _
      · exact le_max_of_le_left (hlt i h)
    · intro i hi h
      have hix : i ≠ x := fun he => h (mem_insert.mpr (Or.inl he))
      have hit : i ∉ T := fun hh => h (mem_insert.mpr (Or.inr hh))
      exact max_le (hge i (mem_erase.mpr ⟨hix,hi⟩) hit) (hxle i hi)

/-- Per observed price vector, cheapest binary completion dominates any
unit-box vector with the required integer mass. Costs may be signed. -/
theorem round_purchase {R : Finset ι} {r : ι → ℝ} (f : ι → ℝ) (n : ℕ)
    (hn : (∑ i ∈ R, r i) = (n : ℝ)) (hr : Box R r) :
    ∃ T ⊆ R, T.card = n ∧ (∑ i ∈ T, f i) ≤ ∑ i ∈ R, f i * r i := by
  classical
  have hn' : (n : ℝ) ≤ R.card := by
    rw [← hn]
    calc
      _ ≤ ∑ _i ∈ R, (1 : ℝ) := sum_le_sum fun i hi => (hr i hi).2
      _ = _ := by simp
  obtain ⟨T,c,ht,hct,hlt,hge⟩ := price_cut f n (R:=R) (by exact_mod_cast hn')
  refine ⟨T,ht,hct,?_⟩
  have bound : (∑ i ∈ R, if i ∈ T then f i - c else 0) ≤
      ∑ i ∈ R, (f i * r i - c * r i) := by
    refine sum_le_sum fun i hi => ?_
    by_cases h : i ∈ T
    · rw [ite_eq_left h]
      nlinarith [mul_nonneg (sub_nonneg.mpr (hlt i h)) (sub_nonneg.mpr (hr i hi).2)]
    · rw [ite_eq_right h]
      nlinarith [mul_nonneg (sub_nonneg.mpr (hge i hi h)) (hr i hi).1]
  have hfil : R.filter (fun i => i ∈ T) = T := by
    ext i
    simp only [mem_filter]
    exact ⟨fun h => h.2, fun h => ⟨ht h,h⟩⟩
  rw [← sum_filter,hfil,sum_sub_distrib,sum_const,nsmul_eq_mul,hct,
      sum_sub_distrib,← mul_sum,hn] at bound
  linarith

theorem charge_bound {c D θ y δ : ℝ} (hδ : 0 ≤ δ ∧ δ ≤ 1) :
    (c + D * δ) * y ≤ lateCost c D θ y + θ*δ := by
  unfold lateCost
  have h := mul_le_mul_of_nonneg_right (le_max_right 0 (D*y-θ)) hδ.1
  have u := mul_le_mul_of_nonneg_left hδ.2 (le_max_left 0 (D*y-θ))
  nlinarith

/-- Sum this over groups. Each residual group uses only its own realized
spend, so the total price charge is bounded by a single global budget. -/
theorem certificate_completion {R : Finset ι} {r δ : ι → ℝ} (c D : ι → ℝ)
    (θ : ℝ) (n : ℕ) (hn : (∑ i ∈ R, r i) = (n : ℝ))
    (hr : Box R r) (hd : Box R δ) :
    ∃ T ⊆ R, T.card = n ∧
      (∑ i ∈ T, (c i + D i * δ i)) ≤
      (∑ i ∈ R, lateCost (c i) (D i) θ (r i)) + θ * ∑ i ∈ R, δ i := by
  obtain ⟨T,ht,hc,hcost⟩ := round_purchase (fun i => c i + D i * δ i) n hn hr
  refine ⟨T,ht,hc,hcost.trans ?_⟩
  rw [mul_sum, ← sum_add_distrib]
  exact sum_le_sum fun i hi => charge_bound (hd i hi)

end
end OPR14
