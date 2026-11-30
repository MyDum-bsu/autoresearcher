import AroProofs.BridgeO4Scheduling
import Mathlib.Analysis.Convex.Function

/-!
# O4: Submodular Subclass — Disjoint-Support Modularity & Concave Weighted-Radius Diminishing Returns

Gives two sufficient structural conditions on the subclass boundary opposite to the strict
supermodular synergy witness
`AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy` (defect `+1` for two impulses
sharing one bottleneck): when revelation decisions are decoupled across blocks, or when the
value is a concave monotone transform of the revealed weight radius, the scheduling
gain becomes modular/submodular. These are sufficient conditions, not complete
characterizations.

Main theorems (no custom axioms):
  1. `separable_epigraph`: For a product of independent local control problems with attained
     local lower costs, the joint epigraph equals the epigraph of the sum of local optima —
     the upper bound is certified by the product of per-block minimizers.
  2. `separable_gain_modular`: The disjoint-support separable value is exactly modular
     (`V(R₁) + V(R₂) = V(R₁ ∪ R₂) + V(R₁ ∩ R₂)`), so the synergy defect vanishes — for this
     additive product, strict synergy is impossible.
  3. `diminishing_returns_of_nested_revelation`: Concave monotone weighted-radius values have
     diminishing marginals along nested revelation sets.
  4. `nested_gain_submodular`: Consequently the concave weighted-radius value is submodular
     (negative defect), the opposite regime of the supermodular witness.
  5. `single_closure_quasiconvex`: Unimodal (single-peaked) weight profiles composed with a
     monotone value map yield quasiconvex single-closure costs along the closure-time line.
-/

noncomputable section
open scoped BigOperators

namespace AroProofs.BridgeO4SubmodularSubclass

/-- Disjoint-date scalar weight radius of a revelation set. -/
def radius {ι : Type*} (w : ι → ℝ) (s : Finset ι) : ℝ := Finset.sum s w

/-- **Theorem O4.9:** Separable product epigraph. Independent local controls with attained
local lower costs `opt i b` (certified by `hopt` and attained by `hattain`) compose into a
product policy whose exact epigraph is the sum-of-optima epigraph. -/
theorem separable_epigraph {ι : Type*} [Fintype ι] [DecidableEq ι]
    (A : ι → Type*) (c : ∀ i, Bool → A i → ℝ) (opt : ∀ i, Bool → ℝ)
    (hopt : ∀ i b a, opt i b ≤ c i b a)
    (hattain : ∀ i b, ∃ a, c i b a = opt i b)
    (R : Finset ι) :
    {e : ℝ | ∃ a : ∀ i, A i, (∑ i, if i ∈ R then c i true (a i) else c i false (a i)) ≤ e} =
      {e : ℝ | (∑ i, if i ∈ R then opt i true else opt i false) ≤ e} := by
  ext e
  constructor
  · rintro ⟨a, ha⟩
    have hle : (∑ i, if i ∈ R then opt i true else opt i false) ≤
        ∑ i, if i ∈ R then c i true (a i) else c i false (a i) := by
      apply Finset.sum_le_sum
      intro i _
      by_cases hi : i ∈ R
      · simp only [if_pos hi]; exact hopt i true (a i)
      · simp only [if_neg hi]; exact hopt i false (a i)
    exact le_trans hle ha
  · intro he
    classical
    have hex : ∀ i, ∃ ai : A i,
        (if i ∈ R then c i true ai else c i false ai) =
          (if i ∈ R then opt i true else opt i false) := by
      intro i
      by_cases hi : i ∈ R
      · obtain ⟨a, ha⟩ := hattain i true
        exact ⟨a, by simp only [if_pos hi]; exact ha⟩
      · obtain ⟨a, ha⟩ := hattain i false
        exact ⟨a, by simp only [if_neg hi]; exact ha⟩
    choose a ha using hex
    refine ⟨a, ?_⟩
    have heq : (∑ i, if i ∈ R then c i true (a i) else c i false (a i)) =
        ∑ i, if i ∈ R then opt i true else opt i false :=
      Finset.sum_congr rfl (fun i _ => ha i)
    rw [heq]
    exact he

/-- **Theorem O4.10:** Disjoint-support separable values are exactly modular: the pointwise
four-case membership identity summed over all blocks. Hence decoupled revelation carries zero
synergy defect, and for this additive product strict synergy is impossible. -/
theorem separable_gain_modular {ι : Type*} [Fintype ι] [DecidableEq ι]
    (opt : ∀ i, Bool → ℝ) (R₁ R₂ : Finset ι) :
    (∑ i, if i ∈ R₁ then opt i true else opt i false) +
      (∑ i, if i ∈ R₂ then opt i true else opt i false) =
    (∑ i, if i ∈ R₁ ∪ R₂ then opt i true else opt i false) +
      (∑ i, if i ∈ R₁ ∩ R₂ then opt i true else opt i false) := by
  rw [← Finset.sum_add_distrib, ← Finset.sum_add_distrib]
  apply Finset.sum_congr rfl
  intro i _
  by_cases h1 : i ∈ R₁ <;> by_cases h2 : i ∈ R₂ <;>
    (simp [h1, h2, Finset.mem_union, Finset.mem_inter] <;> ring)

/-- Increasing-increment inequality for concave functions on the nonnegative half-line:
for `x ≤ y` and increment `d ≥ 0`, the marginal gain shrinks as the base grows. -/
private theorem concave_increments_antitone (f : ℝ → ℝ)
    (hconc : ConcaveOn ℝ (Set.Ici 0) f)
    {x y d : ℝ} (hx : 0 ≤ x) (hxy : x ≤ y) (hd : 0 ≤ d) :
    f (y + d) - f y ≤ f (x + d) - f x := by
  by_cases h0 : (y - x) + d = 0
  · have hyx : y - x = 0 := by linarith
    have hd0 : d = 0 := by linarith
    have hxy_eq : x = y := by linarith
    subst hxy_eq
    subst hd0
    simp
  · have hL : 0 < (y - x) + d := lt_of_le_of_ne (by linarith) (Ne.symm h0)
    have hLne : (y - x) + d ≠ 0 := ne_of_gt hL
    have ha0 : 0 ≤ (y - x) / ((y - x) + d) := div_nonneg (by linarith) (le_of_lt hL)
    have hb0 : 0 ≤ d / ((y - x) + d) := div_nonneg hd (le_of_lt hL)
    have hab : (y - x) / ((y - x) + d) + d / ((y - x) + d) = 1 := by
      rw [← add_div]
      exact div_self hLne
    have hba : d / ((y - x) + d) + (y - x) / ((y - x) + d) = 1 := by
      rw [add_comm]; exact hab
    have eqx : (y - x) / ((y - x) + d) * x + d / ((y - x) + d) * (y + d) = x + d := by
      field_simp
      ring
    have eqy : d / ((y - x) + d) * x + (y - x) / ((y - x) + d) * (y + d) = y := by
      field_simp
      ring
    have hxin : x ∈ Set.Ici (0 : ℝ) := hx
    have hydin : y + d ∈ Set.Ici (0 : ℝ) := by simp only [Set.mem_Ici]; linarith
    have h1 := hconc.2 hxin hydin ha0 hb0 hab
    have h2 := hconc.2 hxin hydin hb0 ha0 hba
    simp only [smul_eq_mul] at h1 h2
    rw [eqx] at h1
    rw [eqy] at h2
    have hcomb : ((y - x) / ((y - x) + d) + d / ((y - x) + d)) * f x +
        ((y - x) / ((y - x) + d) + d / ((y - x) + d)) * f (y + d) ≤ f (x + d) + f y := by
      have hrw : ((y - x) / ((y - x) + d) + d / ((y - x) + d)) * f x +
          ((y - x) / ((y - x) + d) + d / ((y - x) + d)) * f (y + d) =
          (y - x) / ((y - x) + d) * f x + d / ((y - x) + d) * f (y + d) +
            (d / ((y - x) + d) * f x + (y - x) / ((y - x) + d) * f (y + d)) := by ring
      rw [hrw]
      exact add_le_add h1 h2
    rw [hab] at hcomb
    simp only [one_mul] at hcomb
    linarith

/-- **Theorem O4.11:** Diminishing returns of nested revelation: for nonnegative weights and a
concave monotone weighted-radius value `f` of the revealed radius, the marginal value of revealing
date `i` shrinks along nested revelation sets `s ⊆ t`. -/
theorem diminishing_returns_of_nested_revelation {ι : Type*} [DecidableEq ι] (w : ι → ℝ)
    (hw : ∀ i, 0 ≤ w i) (f : ℝ → ℝ)
    (hconc : ConcaveOn ℝ (Set.Ici 0) f)
    {s t : Finset ι} (hst : s ⊆ t) {i : ι} (hit : i ∉ t) :
    f (radius w (insert i t)) - f (radius w t) ≤
      f (radius w (insert i s)) - f (radius w s) := by
  have his : i ∉ s := fun h => hit (hst h)
  have e1 : radius w (insert i s) = w i + radius w s := Finset.sum_insert his
  have e2 : radius w (insert i t) = w i + radius w t := Finset.sum_insert hit
  rw [e1, e2, add_comm (w i) (radius w s), add_comm (w i) (radius w t)]
  have hx : 0 ≤ radius w s := Finset.sum_nonneg (fun j _ => hw j)
  have hxy : radius w s ≤ radius w t :=
    Finset.sum_le_sum_of_subset_of_nonneg hst (fun j _ _ => hw j)
  exact concave_increments_antitone f hconc hx hxy (hw i)

/-- **Theorem O4.12:** Submodularity of the nested concave weighted-radius revelation gain —
the nonpositive-defect regime complementing the strict supermodular `+1` witness
`AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy`. -/
theorem nested_gain_submodular {ι : Type*} [DecidableEq ι] (w : ι → ℝ)
    (hw : ∀ i, 0 ≤ w i) (f : ℝ → ℝ)
    (hconc : ConcaveOn ℝ (Set.Ici 0) f)
    (s t : Finset ι) :
    f (radius w (s ∪ t)) + f (radius w (s ∩ t)) ≤ f (radius w s) + f (radius w t) := by
  have hxint : 0 ≤ radius w (s ∩ t) := Finset.sum_nonneg (fun j _ => hw j)
  have hxyt : radius w (s ∩ t) ≤ radius w t :=
    Finset.sum_le_sum_of_subset_of_nonneg Finset.inter_subset_right (fun j _ _ => hw j)
  have hxs : radius w (s ∩ t) ≤ radius w s :=
    Finset.sum_le_sum_of_subset_of_nonneg Finset.inter_subset_left (fun j _ _ => hw j)
  have hd : 0 ≤ radius w s - radius w (s ∩ t) := by linarith
  have key := concave_increments_antitone f hconc (x := radius w (s ∩ t)) (y := radius w t)
    (d := radius w s - radius w (s ∩ t)) hxint hxyt hd
  have e1 : radius w (s ∩ t) + (radius w s - radius w (s ∩ t)) = radius w s := by ring
  have hui : Finset.sum (s ∪ t) w + Finset.sum (s ∩ t) w = Finset.sum s w + Finset.sum t w :=
    Finset.sum_union_inter
  have e2 : radius w t + (radius w s - radius w (s ∩ t)) = radius w (s ∪ t) := by
    have hui' : radius w (s ∪ t) + radius w (s ∩ t) = radius w s + radius w t := hui
    linarith
  rw [e1, e2] at key
  linarith

/-- **Theorem O4.13:** Single-closure quasiconvexity along the closure-time line: for a
single-peaked (unimodal) nonnegative weight profile with peak `p` and monotone weighted-radius value
`f`, the cost `C - f (w j)` at any intermediate closure time is dominated by the maximum
endpoint cost. -/
theorem single_closure_quasiconvex {n : ℕ} (w : Fin n → ℝ) (hw : ∀ i, 0 ≤ w i)
    (p : Fin n) (hup : MonotoneOn w (Set.Iic p)) (hdown : AntitoneOn w (Set.Ici p))
    (f : ℝ → ℝ) (hf : MonotoneOn f (Set.Ici 0)) (C : ℝ) {i j k : Fin n}
    (hij : i ≤ j) (hjk : j ≤ k) :
    C - f (w j) ≤ max (C - f (w i)) (C - f (w k)) := by
  rcases le_total j p with hj | hj
  · have hwi : w i ≤ w j :=
      hup (show i ∈ Set.Iic p from le_trans hij hj) (show j ∈ Set.Iic p from hj) hij
    have hfij : f (w i) ≤ f (w j) := hf (hw i) (hw j) hwi
    have h1 : C - f (w j) ≤ C - f (w i) := by linarith
    exact le_trans h1 (le_max_left _ _)
  · have hpk : p ≤ k := le_trans hj hjk
    have hwk : w k ≤ w j :=
      hdown (show j ∈ Set.Ici p from hj) (show k ∈ Set.Ici p from hpk) hjk
    have hfkj : f (w k) ≤ f (w j) := hf (hw k) (hw j) hwk
    have h1 : C - f (w j) ≤ C - f (w k) := by linarith
    exact le_trans h1 (le_max_right _ _)

end AroProofs.BridgeO4SubmodularSubclass
