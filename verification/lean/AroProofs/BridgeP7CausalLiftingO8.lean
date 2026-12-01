import AroProofs.BridgeO8QuantifierGap
import AroProofs.BridgeO2LiftedADR
import Mathlib.Analysis.LocallyConvex.Separation
import Mathlib.Data.Fin.Tuple.Sort

/-!
# Program B (H-O8-1 & P7): Parametric Quantifier Gap, Multidimensional Suffix Coverage,
and Convergent Causal Lifting Hierarchy

Built strictly over frozen `BridgeFormalV2.{Model,Goals}`, F3 `BridgeFormalV3.Proofs.Support`,
Cycle 01 `BridgeO8QuantifierGap`, and Cycle 04 `BridgeO2LiftedADR` (zero modifications to frozen
files, zero `sorry`, standard Lean axioms `{propext, Classical.choice, Quot.sound}` only).

Main theorems:
  A. **H-O8-1 Part A (Parametric 1D Quantifier-Gap Identity):**
     1. `parametric_1d_quantifier_gap_formula`: For arbitrary disturbance radius `ρ ≥ 0` and
        post-closure control authority `umax ≥ 0` (with prefix authority `u0max ≥ ρ`),
        the exact causal minimax and prefix-maximin values satisfy
        `V({1}) - V_mm_prefix = max 0 (ρ - umax)` — vanishing identically iff `umax ≥ ρ` and
        growing linearly as `ρ - umax` for `umax < ρ`, while `V({1}) - V_mm_full = ρ` persists
        at `umax ≥ ρ`.
  B. **H-O8-1 Part B (Multidimensional Suffix-Coverage Criterion inside frozen `BridgeFormalV2.Data`):**
     2. `prefix_quantifier_gap_zero_of_suffix_coverage`: For EVERY arbitrary-dimension frozen
        `D : BridgeFormalV2.Data`, whenever the suffix control reachability admits a compact
        convex residual authority `S₀` with Minkowski upper decomposition
        `Φ_suff(ControlBlock q) ⊆ S₀ + A^q(D.Z)` and Borel-measurable realization of
        `S₀ - A^q(D.Z)`, the prefix quantifier commitment gap vanishes identically:
        `D.aroLevels = prefixMaximinLevels D ∧ D.sourceLevels = prefixMaximinLevels D`.
     3. `prefix_quantifier_gap_zero_nd_integrator`: Instantiates Theorem B in arbitrary dimension
        `n ≥ 1` with `A = I, B = I, E = I`, arbitrary `ρ > 0`, `umax ≥ ρ`, arbitrary terminal rows
        `H, gmin, gmax, c`, proving `D.aroLevels = prefixMaximinLevels D`.
  C. **P7 (Convergent `m`-Level Causal Lifting Hierarchy & Arbitrary-`d` Kuhn Exactness):**
     4. `nested_lifted_adr_hierarchy_monotone`: For any nested causal feature sequence
        `φ_0 ⪯ φ_1 ⪯ ... ⪯ φ_m`, upper bounds satisfy `V* ≤ U_{m+1} ≤ U_m`.
     5. `nested_grid_relaxation_lower_bounds_monotone`: For any nested uncertainty grids
        `G_0 ⊆ G_1 ⊆ ... ⊆ G_m ⊆ Ξ`, relaxation lower bounds satisfy `L_m ≤ L_{m+1} ≤ V*`.
     6. `breakpoint_hinge_lifting_error_bound_and_convergence`: Explicit `m`-piece causal
        breakpoint hinge lifting `φ_m(x) = (max 0 (x - t_j))_{j < m}` on `[-1, 1]` achieves
        uniform approximation error `≤ K / m` for every `K`-Lipschitz recourse policy (exact `0`
        on piecewise-linear targets aligned with the grid), giving certified two-sided convergence
        `L_m ≤ V* ≤ U_m`, `U_m - L_m ≤ 2 * K / m → 0` as `m → ∞`.
     7. `kuhn_pwa_exact_on_box_nd`: Generalizes Cycle 04 (`d = 2`) to ARBITRARY dimension `d : ℕ`:
        for every `FixedRecourseARO d m k` on `[-1, 1]^d`, the Kuhn/Freudenthal piecewise-affine
        simplicial causal policy (defined via coordinate sorting) is exact on the full box.
-/

noncomputable section
open scoped BigOperators
open BridgeFormalV2 BridgeFormalV2.Data BridgeFormalV3
  AroProofs.BridgeO8QuantifierGap AroProofs.BridgeO1ADRExactness AroProofs.BridgeO2LiftedADR
  MeasureTheory Set Filter

namespace AroProofs.BridgeP7CausalLiftingO8

/-! ## Section 1: H-O8-1 Part A — Parametric 1D Quantifier-Gap Identity -/

/-- Causal single-closure minimax epigraph levels for the 1D integrator
`x₂ = u₀ + u₁ + w₀ + w₁` with `|u₀| ≤ u0max`, `|u₁| ≤ u1max`, `|w₀|, |w₁| ≤ ρ`,
and terminal objective `|x₂|`. -/
def minimaxLevels1D (ρ u0max u1max : ℝ) : Set ℝ :=
  {eta | ∃ u0 : ℝ, |u0| ≤ u0max ∧
    ∀ w0 : ℝ, |w0| ≤ ρ →
      ∃ u1 : ℝ, |u1| ≤ u1max ∧
        ∀ w1 : ℝ, |w1| ≤ ρ → |u0 + u1 + w0 + w1| ≤ eta}

/-- Prefix-clairvoyant maximin epigraph levels for the 1D integrator (`w₀` revealed before
both `u₀` and `u₁`, while `w₁` still acts adversarially afterward). -/
def prefixMaximinLevels1D (ρ u0max u1max : ℝ) : Set ℝ :=
  {eta | ∀ w0 : ℝ, |w0| ≤ ρ →
    ∃ u0 u1 : ℝ, |u0| ≤ u0max ∧ |u1| ≤ u1max ∧
      ∀ w1 : ℝ, |w1| ≤ ρ → |u0 + u1 + w0 + w1| ≤ eta}

/-- Full-clairvoyant maximin epigraph levels for the 1D integrator (both `w₀, w₁` revealed
before choosing `(u₀, u₁)`). -/
def fullMaximinLevels1D (ρ u0max u1max : ℝ) : Set ℝ :=
  {eta | ∀ w0 w1 : ℝ, |w0| ≤ ρ → |w1| ≤ ρ →
    ∃ u0 u1 : ℝ, |u0| ≤ u0max ∧ |u1| ≤ u1max ∧ |u0 + u1 + w0 + w1| ≤ eta}

/-- Clamping `x` to `[-M, M]`. -/
private def clamp1D (M x : ℝ) : ℝ := max (-M) (min M x)

private theorem clamp1D_abs_le {M : ℝ} (hM : 0 ≤ M) (x : ℝ) : |clamp1D M x| ≤ M := by
  rw [abs_le]
  exact ⟨le_max_left _ _, max_le (by linarith) (min_le_left _ _)⟩

private theorem add_clamp1D_neg_abs_le {M : ℝ} (hM : 0 ≤ M) (x : ℝ) :
    |x + clamp1D M (-x)| ≤ max 0 (|x| - M) := by
  unfold clamp1D
  rcases le_or_gt x M with h1 | h1
  · rcases le_or_gt (-M) x with h2 | h2
    · have hmin : min M (-x) = -x := min_eq_right (by linarith)
      have hmax : max (-M) (-x) = -x := max_eq_right (by linarith)
      rw [hmin, hmax, add_neg_cancel, abs_zero]
      exact le_max_left _ _
    · have hmin : min M (-x) = M := min_eq_left (by linarith)
      have hmax : max (-M) M = M := max_eq_right (by linarith)
      rw [hmin, hmax]
      have habs1 : |x + M| = -(x + M) := abs_of_neg (by linarith)
      have habs2 : |x| = -x := abs_of_neg (by linarith)
      rw [habs1, habs2]
      exact le_trans (by linarith) (le_max_right 0 (-x - M))
  · have hmin : min M (-x) = -x := min_eq_right (by linarith)
    have hmax : max (-M) (-x) = -M := max_eq_left (by linarith)
    rw [hmin, hmax]
    have habs1 : |x + -M| = x - M := by
      have : x + -M = x - M := by ring
      rw [this, abs_of_pos (by linarith)]
    have habs2 : |x| = x := abs_of_pos (by linarith)
    rw [habs1, habs2]
    exact le_max_right 0 (x - M)

private theorem split_into_two_boxes {a b s : ℝ} (ha : 0 ≤ a) (hb : 0 ≤ b)
    (hs : |s| ≤ a + b) :
    ∃ u v : ℝ, |u| ≤ a ∧ |v| ≤ b ∧ u + v = s := by
  let u : ℝ := clamp1D a s
  let v : ℝ := s - u
  refine ⟨u, v, clamp1D_abs_le ha s, ?_, by ring⟩
  have hsb := abs_le.mp hs
  dsimp only [v, u, clamp1D]
  rw [abs_le]
  rcases le_or_gt s a with h1 | h1
  · rcases le_or_gt (-a) s with h2 | h2
    · have hmin : min a s = s := min_eq_right h1
      have hmax : max (-a) s = s := max_eq_right h2
      rw [hmin, hmax]; constructor <;> linarith
    · have hmin : min a s = s := min_eq_right h1
      have hmax : max (-a) s = -a := max_eq_left (le_of_lt h2)
      rw [hmin, hmax]; constructor <;> linarith
  · have hmin : min a s = a := min_eq_left (le_of_lt h1)
    have hmax : max (-a) a = a := max_eq_right (by linarith)
    rw [hmin, hmax]; constructor <;> linarith

theorem minimaxLevels1D_eq {ρ u0max u1max : ℝ} (hρ : 0 ≤ ρ) (hu0 : 0 ≤ u0max) (hu1 : 0 ≤ u1max) :
    minimaxLevels1D ρ u0max u1max = Set.Ici (ρ + max 0 (ρ - u1max)) := by
  ext eta
  constructor
  · rintro ⟨u0, _, h0⟩
    simp only [Set.mem_Ici]
    rcases le_or_gt 0 u0 with hsign | hsign
    · obtain ⟨u1, hu1_bd, h1⟩ := h0 ρ (by rw [abs_of_nonneg hρ])
      have hp := abs_le.mp (h1 ρ (by rw [abs_of_nonneg hρ]))
      have hm := abs_le.mp (h1 (-ρ) (by rw [abs_neg, abs_of_nonneg hρ]))
      have hu1_b := abs_le.mp hu1_bd
      have hge1 : ρ ≤ eta := by linarith
      have hge2 : ρ + (ρ - u1max) ≤ eta := by linarith
      exact add_le_of_le_sub_left (max_le (by linarith) (by linarith))
    · obtain ⟨u1, hu1_bd, h1⟩ := h0 (-ρ) (by rw [abs_neg, abs_of_nonneg hρ])
      have hp := abs_le.mp (h1 ρ (by rw [abs_of_nonneg hρ]))
      have hm := abs_le.mp (h1 (-ρ) (by rw [abs_neg, abs_of_nonneg hρ]))
      have hu1_b := abs_le.mp hu1_bd
      have hge1 : ρ ≤ eta := by linarith
      have hge2 : ρ + (ρ - u1max) ≤ eta := by linarith
      exact add_le_of_le_sub_left (max_le (by linarith) (by linarith))
  · intro heta
    simp only [Set.mem_Ici] at heta
    refine ⟨0, by simpa using hu0, fun w0 hw0 => ?_⟩
    refine ⟨clamp1D u1max (-w0), clamp1D_abs_le hu1 (-w0), fun w1 hw1 => ?_⟩
    have h1 : |w0 + clamp1D u1max (-w0)| ≤ max 0 (|w0| - u1max) := add_clamp1D_neg_abs_le hu1 w0
    have h2 : max 0 (|w0| - u1max) ≤ max 0 (ρ - u1max) :=
      max_le_max_left 0 (sub_le_sub_right hw0 u1max)
    have hrew : 0 + clamp1D u1max (-w0) + w0 + w1 = (w0 + clamp1D u1max (-w0)) + w1 := by ring
    rw [hrew]
    calc |(w0 + clamp1D u1max (-w0)) + w1|
        ≤ |w0 + clamp1D u1max (-w0)| + |w1| := abs_add_le _ _
      _ ≤ max 0 (ρ - u1max) + ρ := add_le_add (le_trans h1 h2) hw1
      _ ≤ eta := by linarith

theorem prefixMaximinLevels1D_eq {ρ u0max u1max : ℝ}
    (hρ : 0 ≤ ρ) (hu0 : 0 ≤ u0max) (hu1 : 0 ≤ u1max) :
    prefixMaximinLevels1D ρ u0max u1max = Set.Ici (ρ + max 0 (ρ - (u0max + u1max))) := by
  ext eta
  constructor
  · intro h
    simp only [Set.mem_Ici]
    obtain ⟨u0, u1, hu0_bd, hu1_bd, h1⟩ := h ρ (by rw [abs_of_nonneg hρ])
    have hp := abs_le.mp (h1 ρ (by rw [abs_of_nonneg hρ]))
    have hm := abs_le.mp (h1 (-ρ) (by rw [abs_neg, abs_of_nonneg hρ]))
    have hb0 := abs_le.mp hu0_bd
    have hb1 := abs_le.mp hu1_bd
    have hge1 : ρ ≤ eta := by linarith
    have hge2 : ρ + (ρ - (u0max + u1max)) ≤ eta := by linarith
    exact add_le_of_le_sub_left (max_le (by linarith) (by linarith))
  · intro heta w0 hw0
    simp only [Set.mem_Ici] at heta
    let s : ℝ := clamp1D (u0max + u1max) (-w0)
    have hs_bd : |s| ≤ u0max + u1max := clamp1D_abs_le (by linarith) (-w0)
    obtain ⟨u0, u1, hu0_bd, hu1_bd, hsum⟩ := split_into_two_boxes hu0 hu1 hs_bd
    refine ⟨u0, u1, hu0_bd, hu1_bd, fun w1 hw1 => ?_⟩
    have h1 : |w0 + s| ≤ max 0 (|w0| - (u0max + u1max)) :=
      add_clamp1D_neg_abs_le (by linarith) w0
    have h2 : max 0 (|w0| - (u0max + u1max)) ≤ max 0 (ρ - (u0max + u1max)) :=
      max_le_max_left 0 (sub_le_sub_right hw0 _)
    have hrew : u0 + u1 + w0 + w1 = (w0 + s) + w1 := by linarith
    rw [hrew]
    calc |(w0 + s) + w1| ≤ |w0 + s| + |w1| := abs_add_le _ _
      _ ≤ max 0 (ρ - (u0max + u1max)) + ρ := add_le_add (le_trans h1 h2) hw1
      _ ≤ eta := by linarith

theorem fullMaximinLevels1D_eq {ρ u0max u1max : ℝ}
    (hρ : 0 ≤ ρ) (hu0 : 0 ≤ u0max) (hu1 : 0 ≤ u1max) :
    fullMaximinLevels1D ρ u0max u1max = Set.Ici (max 0 (2 * ρ - (u0max + u1max))) := by
  ext eta
  constructor
  · intro h
    simp only [Set.mem_Ici]
    obtain ⟨u0, u1, hu0_bd, hu1_bd, h1⟩ :=
      h ρ ρ (by rw [abs_of_nonneg hρ]) (by rw [abs_of_nonneg hρ])
    have hb0 := abs_le.mp hu0_bd
    have hb1 := abs_le.mp hu1_bd
    have h1b := abs_le.mp h1
    exact max_le (le_trans (abs_nonneg _) h1) (by linarith)
  · intro heta w0 w1 hw0 hw1
    simp only [Set.mem_Ici] at heta
    let s : ℝ := clamp1D (u0max + u1max) (-(w0 + w1))
    have hs_bd : |s| ≤ u0max + u1max := clamp1D_abs_le (by linarith) _
    obtain ⟨u0, u1, hu0_bd, hu1_bd, hsum⟩ := split_into_two_boxes hu0 hu1 hs_bd
    refine ⟨u0, u1, hu0_bd, hu1_bd, ?_⟩
    have h1 : |(w0 + w1) + s| ≤ max 0 (|w0 + w1| - (u0max + u1max)) :=
      add_clamp1D_neg_abs_le (by linarith) (w0 + w1)
    have hsum_w : |w0 + w1| ≤ 2 * ρ := by
      calc |w0 + w1| ≤ |w0| + |w1| := abs_add_le _ _
        _ ≤ ρ + ρ := add_le_add hw0 hw1
        _ = 2 * ρ := by ring
    have h2 : max 0 (|w0 + w1| - (u0max + u1max)) ≤ max 0 (2 * ρ - (u0max + u1max)) :=
      max_le_max_left 0 (sub_le_sub_right hsum_w _)
    have hrew : u0 + u1 + w0 + w1 = (w0 + w1) + s := by linarith
    rw [hrew]
    exact le_trans (le_trans h1 h2) heta

/-- **Theorem H-O8-1a (Exact Parametric 1D Quantifier-Gap Identity):**
For arbitrary disturbance radius `ρ ≥ 0`, post-closure authority `umax ≥ 0`, and pre-closure
authority `u0max ≥ ρ`:
  1. `V({1}) = ρ + max 0 (ρ - umax)` and `V_mm_prefix = ρ`;
  2. `V({1}) - V_mm_prefix = max 0 (ρ - umax)`;
  3. The prefix commitment gap vanishes iff `ρ ≤ umax`, and grows linearly as `ρ - umax`
     for `umax < ρ`;
  4. When `ρ ≤ umax`, the full-clairvoyance gap `V({1}) - V_mm_full = ρ` remains strictly
     separated from the vanishing prefix commitment gap. -/
theorem parametric_1d_quantifier_gap_formula (ρ u0max umax : ℝ)
    (hρ : 0 ≤ ρ) (hu0 : ρ ≤ u0max) (hu : 0 ≤ umax) :
    sInf (minimaxLevels1D ρ u0max umax) = ρ + max 0 (ρ - umax) ∧
    sInf (prefixMaximinLevels1D ρ u0max umax) = ρ ∧
    sInf (minimaxLevels1D ρ u0max umax) - sInf (prefixMaximinLevels1D ρ u0max umax) =
      max 0 (ρ - umax) ∧
    (sInf (minimaxLevels1D ρ u0max umax) - sInf (prefixMaximinLevels1D ρ u0max umax) = 0 ↔
      ρ ≤ umax) ∧
    (umax < ρ →
      sInf (minimaxLevels1D ρ u0max umax) - sInf (prefixMaximinLevels1D ρ u0max umax) =
        ρ - umax) ∧
    (ρ ≤ umax →
      sInf (minimaxLevels1D ρ u0max umax) - sInf (fullMaximinLevels1D ρ u0max umax) = ρ) := by
  have hu0_nn : 0 ≤ u0max := le_trans hρ hu0
  have hm : sInf (minimaxLevels1D ρ u0max umax) = ρ + max 0 (ρ - umax) := by
    rw [minimaxLevels1D_eq hρ hu0_nn hu, csInf_Ici]
  have hp : sInf (prefixMaximinLevels1D ρ u0max umax) = ρ := by
    rw [prefixMaximinLevels1D_eq hρ hu0_nn hu, csInf_Ici]
    have hle : ρ - (u0max + umax) ≤ 0 := by linarith
    rw [max_eq_left hle, add_zero]
  have hf : sInf (fullMaximinLevels1D ρ u0max umax) = max 0 (2 * ρ - (u0max + umax)) := by
    rw [fullMaximinLevels1D_eq hρ hu0_nn hu, csInf_Ici]
  refine ⟨hm, hp, by rw [hm, hp]; ring, ?_, ?_, ?_⟩
  · rw [hm, hp]
    have hsub : ρ + max 0 (ρ - umax) - ρ = max 0 (ρ - umax) := by ring
    rw [hsub]
    constructor
    · intro h
      have hle : ρ - umax ≤ 0 := by
        have := le_max_right (0 : ℝ) (ρ - umax)
        linarith
      linarith
    · intro h
      exact max_eq_left (by linarith)
  · intro hlt
    rw [hm, hp]
    have hsub : ρ + max 0 (ρ - umax) - ρ = max 0 (ρ - umax) := by ring
    rw [hsub, max_eq_right (by linarith)]
  · intro hge
    rw [hm, hf]
    rw [max_eq_left (by linarith : ρ - umax ≤ 0), max_eq_left (by linarith : 2 * ρ - (u0max + umax) ≤ 0)]
    ring

/-! ## Section 2: H-O8-1 Part B — Multidimensional Suffix-Coverage Criterion in `BridgeFormalV2.Data` -/

/-- Suffix control-to-terminal linear contribution `∑_{t < q} A^{q-1-t} B b_t`. -/
def suffixControlMap (D : Data) (b : Block D.q D.m) : Vec D.n :=
  ∑ t : Fin D.q, (D.A ^ (D.q - 1 - t.val)) (D.B (b t))

/-- Propagated exogenous prefix zonotope `A^q(D.Z)` at terminal time. -/
def propagatedZonotope (D : Data) : Set (Vec D.n) :=
  (fun xi : Vec D.n => (D.A ^ D.q) xi) '' D.Z

/-- F3-tightened terminal polyhedron at epigraph level `eta`. -/
def tightenedTargetSet (D : Data) (eta : ℝ) : Set (Vec D.n) :=
  {z | (∀ i : Fin D.rows,
      (-(D.terminalRow i)) z + D.futureRowSupport (-(D.terminalRow i)) ≤ -D.gmin i ∧
      (D.terminalRow i) z + D.futureRowSupport (D.terminalRow i) ≤ D.gmax i) ∧
    D.c z + D.futureRowSupport D.c ≤ eta}

private theorem linearMap_vec_cont {d₁ d₂ : ℕ} (L : Vec d₁ →ₗ[ℝ] Vec d₂) : Continuous L := by
  refine continuous_pi (fun j => ?_)
  have hform : (fun v : Vec d₁ => L v j) =
      fun v => ∑ i : Fin d₁, v i * L (Pi.single i (1 : ℝ)) j := by
    funext v
    have hv : v = ∑ i : Fin d₁, v i • Pi.single i (1 : ℝ) := by
      funext r; simp [Finset.sum_apply, Pi.smul_apply, Pi.single_apply]
    conv_lhs => rw [hv, map_sum]
    simp [Finset.sum_apply, Pi.smul_apply, smul_eq_mul]
  rw [hform]
  exact continuous_finsetSum _ (fun i _ => (continuous_apply i).mul continuous_const)

private theorem linearMap_scalar_cont {d : ℕ} (L : Vec d →ₗ[ℝ] ℝ) : Continuous L := by
  have hform : (fun v : Vec d => L v) =
      fun v => ∑ i : Fin d, v i * L (Pi.single i (1 : ℝ)) := by
    funext v
    have hv : v = ∑ i : Fin d, v i • Pi.single i (1 : ℝ) := by
      funext r; simp [Finset.sum_apply, Pi.smul_apply, Pi.single_apply]
    conv_lhs => rw [hv, map_sum]
    simp [smul_eq_mul]
  change Continuous (fun v : Vec d => L v)
  rw [hform]
  exact continuous_finsetSum _ (fun i _ => (continuous_apply i).mul continuous_const)

private theorem nominal_eq_expansion (D : Data) (a : D.ControlBlock D.r) :
    D.nominal a = D.expansion D.r D.x0 a.val 0 := by
  have hz : blockAt (0 : Block D.r D.p) = (fun _ => 0) := by
    funext t; simp [blockAt]
  simpa only [Data.nominal, hz] using
    BridgeFormalV2.Proofs.expansion D D.r D.x0 a.val 0

private theorem deviation_eq_expansion (D : Data) (w : D.NoiseBlock D.r) :
    D.deviation w = D.expansion D.r 0 0 w.val := by
  have hz : blockAt (0 : Block D.r D.m) = (fun _ => 0) := by
    funext t; simp [blockAt]
  simpa only [Data.deviation, hz] using
    BridgeFormalV2.Proofs.expansion D D.r 0 0 w.val

private theorem expansion_split_suffix (D : Data) (x : Vec D.n) (b : Block D.q D.m) :
    D.expansion D.q x b 0 = (D.A ^ D.q) x + suffixControlMap D b := by
  simp [Data.expansion, suffixControlMap]

private theorem propagatedZonotope_nonempty (D : Data) : (propagatedZonotope D).Nonempty := by
  let w0 : D.NoiseBlock D.r := ⟨0, fun _ _ => by
    simp only [Pi.zero_apply]
    exact ⟨by linarith [D.rho_pos], le_of_lt D.rho_pos⟩⟩
  exact ⟨(D.A ^ D.q) (D.deviation w0), D.deviation w0, ⟨w0, rfl⟩, rfl⟩

private theorem propagatedZonotope_symm (D : Data) {w : Vec D.n} (hw : w ∈ propagatedZonotope D) :
    ∃ xi : D.Z, (D.A ^ D.q) xi.val = -w := by
  rcases hw with ⟨xi0, ⟨wm, rfl⟩, rfl⟩
  let wNeg : D.NoiseBlock D.r := ⟨-wm.val, fun t i => by
    have hb := wm.property t i
    exact ⟨by simp; linarith, by simp; linarith⟩⟩
  have hdev : D.deviation wNeg = -D.deviation wm := by
    rw [deviation_eq_expansion, deviation_eq_expansion]
    simp only [Data.expansion, map_zero, zero_add, Pi.zero_apply, wNeg, Pi.neg_apply,
      map_neg, Finset.sum_neg_distrib]
  refine ⟨⟨D.deviation wNeg, ⟨wNeg, rfl⟩⟩, ?_⟩
  change (D.A ^ D.q) (D.deviation wNeg) = -(D.A ^ D.q) (D.deviation wm)
  rw [hdev, map_neg]

private theorem propagatedZonotope_compact (D : Data) : IsCompact (propagatedZonotope D) := by
  let noiseBox : Set (Block D.r D.p) :=
    Set.pi Set.univ (fun _ => Set.pi Set.univ (fun _ => Set.Icc (-D.rho) D.rho))
  have hbox_comp : IsCompact noiseBox :=
    isCompact_univ_pi (fun _ => isCompact_univ_pi (fun _ => isCompact_Icc))
  let f : Block D.r D.p → Vec D.n := fun w =>
    (D.A ^ D.q) (D.expansion D.r 0 0 w)
  have hf_eq : f = fun w => (D.A ^ D.q) (∑ t : Fin D.r, (D.A ^ (D.r - 1 - t.val)) (D.E (w t))) := by
    funext w; simp [f, Data.expansion]
  have hf_cont : Continuous f := by
    rw [hf_eq]
    refine (linearMap_vec_cont (D.A ^ D.q)).comp ?_
    exact continuous_finsetSum _ (fun t _ =>
      (linearMap_vec_cont ((D.A ^ (D.r - 1 - t.val)).comp D.E)).comp (continuous_apply t))
  have himg : propagatedZonotope D = f '' noiseBox := by
    ext v
    constructor
    · rintro ⟨_, ⟨wm, rfl⟩, rfl⟩
      refine ⟨wm.val, fun t _ i _ => wm.property t i, ?_⟩
      simp only [f, deviation_eq_expansion]
    · rintro ⟨w, hw, rfl⟩
      let wm : D.NoiseBlock D.r := ⟨w, fun t i => hw t (Set.mem_univ _) i (Set.mem_univ _)⟩
      refine ⟨D.deviation wm, ⟨wm, rfl⟩, ?_⟩
      simp only [f, deviation_eq_expansion]; rfl
  rw [himg]
  exact hbox_comp.image hf_cont

private theorem tightenedTargetSet_convex_closed (D : Data) (eta : ℝ) :
    Convex ℝ (tightenedTargetSet D eta) ∧ IsClosed (tightenedTargetSet D eta) := by
  constructor
  · intro x hx y hy a b ha hb hab
    constructor
    · intro i
      constructor
      · have h1 := (hx.1 i).1; have h2 := (hy.1 i).1
        rw [map_add, map_smul, map_smul, smul_eq_mul, smul_eq_mul]
        have m1 := mul_le_mul_of_nonneg_left h1 ha
        have m2 := mul_le_mul_of_nonneg_left h2 hb
        have hs : (a + b) * D.futureRowSupport (-(D.terminalRow i)) =
            D.futureRowSupport (-(D.terminalRow i)) := by rw [hab, one_mul]
        have hg : (a + b) * (-D.gmin i) = -D.gmin i := by rw [hab, one_mul]
        linarith
      · have h1 := (hx.1 i).2; have h2 := (hy.1 i).2
        rw [map_add, map_smul, map_smul, smul_eq_mul, smul_eq_mul]
        have m1 := mul_le_mul_of_nonneg_left h1 ha
        have m2 := mul_le_mul_of_nonneg_left h2 hb
        have hs : (a + b) * D.futureRowSupport (D.terminalRow i) =
            D.futureRowSupport (D.terminalRow i) := by rw [hab, one_mul]
        have hg : (a + b) * D.gmax i = D.gmax i := by rw [hab, one_mul]
        linarith
    · have h1 := hx.2; have h2 := hy.2
      rw [map_add, map_smul, map_smul, smul_eq_mul, smul_eq_mul]
      have m1 := mul_le_mul_of_nonneg_left h1 ha
      have m2 := mul_le_mul_of_nonneg_left h2 hb
      have hs : (a + b) * D.futureRowSupport D.c = D.futureRowSupport D.c := by rw [hab, one_mul]
      have he : (a + b) * eta = eta := by rw [hab, one_mul]
      linarith
  · have hrows : IsClosed {z : Vec D.n | ∀ i : Fin D.rows,
        (-(D.terminalRow i)) z + D.futureRowSupport (-(D.terminalRow i)) ≤ -D.gmin i ∧
        (D.terminalRow i) z + D.futureRowSupport (D.terminalRow i) ≤ D.gmax i} := by
      have heq : {z : Vec D.n | ∀ i : Fin D.rows,
          (-(D.terminalRow i)) z + D.futureRowSupport (-(D.terminalRow i)) ≤ -D.gmin i ∧
          (D.terminalRow i) z + D.futureRowSupport (D.terminalRow i) ≤ D.gmax i} =
          ⋂ i : Fin D.rows,
            ({z | (-(D.terminalRow i)) z + D.futureRowSupport (-(D.terminalRow i)) ≤ -D.gmin i} ∩
             {z | (D.terminalRow i) z + D.futureRowSupport (D.terminalRow i) ≤ D.gmax i}) := by
        ext z; simp
      rw [heq]
      refine isClosed_iInter (fun i => IsClosed.inter ?_ ?_)
      · exact isClosed_le ((linearMap_scalar_cont _).add continuous_const) continuous_const
      · exact isClosed_le ((linearMap_scalar_cont _).add continuous_const) continuous_const
    have hcost : IsClosed {z : Vec D.n | D.c z + D.futureRowSupport D.c ≤ eta} :=
      isClosed_le ((linearMap_scalar_cont D.c).add continuous_const) continuous_const
    exact hrows.inter hcost

/-- **Theorem H-O8-1b (General Multidimensional Suffix-Coverage Criterion inside `BridgeFormalV2.Data`):**
For EVERY arbitrary-dimension `D : BridgeFormalV2.Data`, if there exists a nonempty compact convex
residual suffix-authority set `S₀ ⊆ ℝ^n` such that:
  1. every suffix control lies in `S₀ + A^q(D.Z)` (`hcover_sub`), and
  2. every `s₀ ∈ S₀` admits a Borel-measurable suffix policy canceling `A^q ξ` around `s₀`
     (`hcover_realize`),
then the prefix quantifier commitment gap vanishes identically:
  `D.aroLevels = prefixMaximinLevels D ∧ D.sourceLevels = prefixMaximinLevels D`. -/
theorem prefix_quantifier_gap_zero_of_suffix_coverage (D : Data)
    (S₀ : Set (Vec D.n)) (hS₀_conv : Convex ℝ S₀) (hS₀_comp : IsCompact S₀)
    (hcover_sub : ∀ b : D.ControlBlock D.q,
      ∃ s₀ ∈ S₀, ∃ w ∈ propagatedZonotope D, suffixControlMap D b.val = s₀ + w)
    (hcover_realize : ∀ s₀ ∈ S₀,
      ∃ y : D.DeviationPolicy, ∀ xi : D.Z, suffixControlMap D (y.rule xi).val = s₀ - (D.A ^ D.q) xi.val) :
    D.aroLevels = prefixMaximinLevels D ∧ D.sourceLevels = prefixMaximinLevels D := by
  have heq_aro : D.aroLevels = prefixMaximinLevels D := by
    apply Set.Subset.antisymm (aro_subset_prefixMaximin D)
    intro eta hpref
    rw [prefixMaximin_iff_tightened] at hpref
    -- Define K = {(A^q)(nominal a) + s₀ | a ∈ ControlBlock r, s₀ ∈ S₀}
    let ctrlBox : Set (Block D.r D.m) :=
      Set.pi Set.univ (fun _ => Set.pi Set.univ (fun i => Set.Icc (D.umin i) (D.umax i)))
    have hctrl_comp : IsCompact ctrlBox :=
      isCompact_univ_pi (fun _ => isCompact_univ_pi (fun _ => isCompact_Icc))
    have hctrl_conv : Convex ℝ ctrlBox := by
      intro x hx y hy a b ha hb hab t _ i _
      rcases hx t (Set.mem_univ _) i (Set.mem_univ _) with ⟨h1l, h1u⟩
      rcases hy t (Set.mem_univ _) i (Set.mem_univ _) with ⟨h2l, h2u⟩
      have hl1 := mul_le_mul_of_nonneg_left h1l ha
      have hl2 := mul_le_mul_of_nonneg_left h2l hb
      have hu1 := mul_le_mul_of_nonneg_left h1u ha
      have hu2 := mul_le_mul_of_nonneg_left h2u hb
      have hmin : (a + b) * D.umin i = D.umin i := by rw [hab, one_mul]
      have hmax : (a + b) * D.umax i = D.umax i := by rw [hab, one_mul]
      exact ⟨by simp only [Pi.add_apply, Pi.smul_apply, smul_eq_mul]; linarith,
             by simp only [Pi.add_apply, Pi.smul_apply, smul_eq_mul]; linarith⟩
    let Φ : Block D.r D.m × Vec D.n → Vec D.n := fun p =>
      (D.A ^ D.q) (D.expansion D.r D.x0 p.1 0) + p.2
    have hΦ_cont : Continuous Φ := by
      have h1 : Continuous (fun a : Block D.r D.m => (D.A ^ D.q) (D.expansion D.r D.x0 a 0)) := by
        refine (linearMap_vec_cont (D.A ^ D.q)).comp ?_
        simp only [Data.expansion, Pi.zero_apply, map_zero, add_zero]
        exact continuous_const.add (continuous_finsetSum _ (fun t _ =>
          (linearMap_vec_cont ((D.A ^ (D.r - 1 - t.val)).comp D.B)).comp (continuous_apply t)))
      exact (h1.comp continuous_fst).add continuous_snd
    let K : Set (Vec D.n) := Φ '' (ctrlBox ×ˢ S₀)
    have hK_comp : IsCompact K := (hctrl_comp.prod hS₀_comp).image hΦ_cont
    have hK_conv : Convex ℝ K := by
      rintro _ ⟨⟨a1, s1⟩, ⟨ha1, hs1⟩, rfl⟩ _ ⟨⟨a2, s2⟩, ⟨ha2, hs2⟩, rfl⟩ α β hα hβ hαβ
      refine ⟨(α • a1 + β • a2, α • s1 + β • s2),
        ⟨hctrl_conv ha1 ha2 hα hβ hαβ, hS₀_conv hs1 hs2 hα hβ hαβ⟩, ?_⟩
      dsimp only [Φ]
      simp only [Data.expansion, Pi.zero_apply, map_zero, add_zero, Pi.add_apply, Pi.smul_apply,
        map_add, map_smul, Finset.sum_add_distrib, ← Finset.smul_sum, smul_add]
      have hx0_split : (D.A ^ D.q) ((D.A ^ D.r) D.x0) =
          α • (D.A ^ D.q) ((D.A ^ D.r) D.x0) + β • (D.A ^ D.q) ((D.A ^ D.r) D.x0) := by
        rw [← add_smul, hαβ, one_smul]
      conv_lhs => rw [hx0_split]
      abel
    let F : Set (Vec D.n) := tightenedTargetSet D eta
    obtain ⟨hF_conv, hF_closed⟩ := tightenedTargetSet_convex_closed D eta
    -- Prove K ∩ F is nonempty by Hahn-Banach separation + symmetry of propagatedZonotope D!
    have hKF_ne : (K ∩ F).Nonempty := by
      by_contra h_empty
      have hdisj : Disjoint K F := Set.disjoint_iff_inter_eq_empty.mpr (Set.not_nonempty_iff_eq_empty.mp h_empty)
      obtain ⟨f, u, v, hKu, huv, hvF⟩ :=
        geometric_hahn_banach_compact_closed hK_conv hK_comp hF_conv hF_closed hdisj
      -- Maximize continuous linear functional f on compact nonempty propagatedZonotope D
      obtain ⟨wStar, hwStar_mem, hwStar_max⟩ :=
        (propagatedZonotope_compact D).exists_isMaxOn (propagatedZonotope_nonempty D)
          f.continuous.continuousOn
      -- Pick ξ₋ ∈ D.Z with A^q ξ₋ = -wStar (by origin-symmetry of D.Z!)
      obtain ⟨xiNeg, hxiNeg⟩ := propagatedZonotope_symm D hwStar_mem
      obtain ⟨a, b, hab⟩ := hpref xiNeg
      -- Decompose suffixControlMap D b.val = s₀ + w' with s₀ ∈ S₀, w' ∈ propagatedZonotope D
      obtain ⟨s₀, hs₀, w', hw', hb_eq⟩ := hcover_sub b
      let xK : Vec D.n := (D.A ^ D.q) (D.nominal a) + s₀
      have hxK_mem : xK ∈ K := by
        refine ⟨(a.val, s₀), ⟨fun t _ i _ => a.property t i, hs₀⟩, ?_⟩
        simp only [Φ, xK, nominal_eq_expansion]
      let zF : Vec D.n := D.expansion D.q (D.nominal a + xiNeg.val) b.val 0
      have hzF_mem : zF ∈ F := hab
      have hzF_eq : zF = xK + w' - wStar := by
        dsimp only [zF, xK]
        rw [expansion_split_suffix, map_add, hxiNeg, hb_eq]
        abel
      have hfx : f xK < u := hKu xK hxK_mem
      have hfz : v < f zF := hvF zF hzF_mem
      have hfw : f w' ≤ f wStar := hwStar_max hw'
      have hfz_val : f zF = f xK + f w' - f wStar := by
        rw [hzF_eq, map_sub, map_add]
      linarith
    -- Extract witness (aStar, s₀Star) ∈ ctrlBox × S₀ with Φ(aStar, s₀Star) ∈ F
    rcases hKF_ne with ⟨zStar, ⟨⟨aVal, s₀Star⟩, ⟨haVal, hs₀Star⟩, hzStar_eq⟩, hzStar_F⟩
    let aStar : D.ControlBlock D.r := ⟨aVal, fun t i => haVal t (Set.mem_univ _) i (Set.mem_univ _)⟩
    obtain ⟨y, hy⟩ := hcover_realize s₀Star hs₀Star
    refine ⟨aStar, y, (BridgeFormalV3.Proofs.exact_tightening D aStar y eta).mpr ?_⟩
    intro xi
    have hnom : D.aroNominalTerminal aStar y xi = zStar := by
      change D.expansion D.q (D.nominal aStar + xi.val) (y.rule xi).val 0 = zStar
      rw [expansion_split_suffix, map_add, hy xi, ← hzStar_eq]
      simp only [Φ, nominal_eq_expansion]
      abel
    rw [hnom]
    exact hzStar_F
  refine ⟨heq_aro, ?_⟩
  rw [BridgeFormalV2.Proofs.epigraph_equality D, heq_aro]

/-- **Theorem H-O8-1c (Arbitrary-Dimension Integrator Corollary in Frozen `BridgeFormalV2.Data`):**
For EVERY state dimension `n ≥ 1`, disturbance radius `ρ > 0`, control authority `umax ≥ ρ`,
and completely arbitrary terminal constraints `H, gmin, gmax` and signed cost `c`:
the `n`-dimensional integrator `x_{t+1} = x_t + u_t + w_t` (`r = q = 1`, `u_t ∈ [-umax, umax]^n`,
`w_t ∈ [-ρ, ρ]^n`) satisfies `D.aroLevels = prefixMaximinLevels D ∧ D.sourceLevels = prefixMaximinLevels D`. -/
theorem prefix_quantifier_gap_zero_nd_integrator (n rows : ℕ) (hn : 0 < n)
    (ρ umax : ℝ) (hρ : 0 < ρ) (hu : ρ ≤ umax)
    (x0 : Vec n) (H : Vec n →ₗ[ℝ] Vec rows) (gmin gmax : Vec rows) (c : Vec n →ₗ[ℝ] ℝ) :
    let D : Data :=
      { n := n, m := n, p := n, rows := rows, r := 1, q := 1
        n_pos := hn, m_pos := hn, p_pos := hn, r_pos := Nat.zero_lt_one, q_pos := Nat.zero_lt_one
        A := LinearMap.id, B := LinearMap.id, E := LinearMap.id, x0 := x0
        umin := fun _ => -umax, umax := fun _ => umax
        control_nonempty := fun _ => by linarith
        rho := ρ, rho_pos := hρ, H := H, gmin := gmin, gmax := gmax, c := c }
    D.aroLevels = prefixMaximinLevels D ∧ D.sourceLevels = prefixMaximinLevels D := by
  intro D
  let margin : ℝ := umax - ρ
  have hmargin : 0 ≤ margin := sub_nonneg.mpr hu
  let S₀ : Set (Vec n) := Set.pi Set.univ (fun _ => Set.Icc (-margin) margin)
  have hS₀_comp : IsCompact S₀ := isCompact_univ_pi (fun _ => isCompact_Icc)
  have hS₀_conv : Convex ℝ S₀ := by
    intro x hx y hy a b ha hb hab i _
    rcases hx i (Set.mem_univ _) with ⟨h1l, h1u⟩
    rcases hy i (Set.mem_univ _) with ⟨h2l, h2u⟩
    exact ⟨by simp only [Pi.add_apply, Pi.smul_apply, smul_eq_mul]; nlinarith,
           by simp only [Pi.add_apply, Pi.smul_apply, smul_eq_mul]; nlinarith⟩
  have hdev_eq : ∀ wm : D.NoiseBlock 1, D.deviation wm = wm.val 0 := by
    intro wm
    simp [Data.deviation, Data.run, Data.step, Data.blockAt, D]
  have hsuff_eq : ∀ b : Block 1 n, suffixControlMap D b = b 0 := by
    intro b
    simp [suffixControlMap, D]
  have hAq_id : ∀ v : Vec n, (D.A ^ D.q) v = v := by
    intro v; simp [D]
  apply prefix_quantifier_gap_zero_of_suffix_coverage D S₀ hS₀_conv hS₀_comp
  · -- Upper decomposition: b 0 = s₀ + w with s₀ ∈ [-margin, margin]^n, w ∈ [-ρ, ρ]^n
    intro b
    let s₀ : Vec n := fun i => clamp1D margin (b.val 0 i)
    let w : Vec n := fun i => b.val 0 i - s₀ i
    have hs₀_mem : s₀ ∈ S₀ := fun i _ => abs_le.mp (clamp1D_abs_le hmargin (b.val 0 i))
    have hw_bd : ∀ i : Fin n, -ρ ≤ w i ∧ w i ≤ ρ := by
      intro i
      have hb_i := b.property 0 i
      change -umax ≤ b.val 0 i ∧ b.val 0 i ≤ umax at hb_i
      dsimp only [w, s₀, clamp1D]
      rcases le_or_gt (b.val 0 i) margin with h1 | h1
      · rcases le_or_gt (-margin) (b.val 0 i) with h2 | h2
        · have hmax : max (-margin) (min margin (b.val 0 i)) = b.val 0 i := by
            rw [min_eq_right h1, max_eq_right h2]
          rw [hmax]; constructor <;> linarith
        · have hmax : max (-margin) (min margin (b.val 0 i)) = -margin := by
            rw [min_eq_right h1, max_eq_left (le_of_lt h2)]
          rw [hmax]; dsimp [margin] at *; constructor <;> linarith
      · have hmax : max (-margin) (min margin (b.val 0 i)) = margin := by
          rw [min_eq_left (le_of_lt h1), max_eq_right (by linarith)]
        rw [hmax]; dsimp [margin] at *; constructor <;> linarith
    let wm : D.NoiseBlock 1 := ⟨fun _ => w, fun _ i => hw_bd i⟩
    have hw_mem : w ∈ propagatedZonotope D := by
      refine ⟨D.deviation wm, ⟨wm, rfl⟩, ?_⟩
      change (D.A ^ D.q) (D.deviation wm) = w
      rw [hAq_id, hdev_eq]
    refine ⟨s₀, hs₀_mem, w, hw_mem, ?_⟩
    rw [hsuff_eq]
    funext i; simp only [Pi.add_apply, w]; ring
  · -- Borel-measurable realization: y(ξ) = s₀ - ξ
    intro s₀ hs₀
    have hy_box : ∀ (xi : D.Z) (t : Fin 1) (i : Fin n),
        D.umin i ≤ (s₀ - xi.val) i ∧ (s₀ - xi.val) i ≤ D.umax i := by
      intro xi _ i
      rcases xi.property with ⟨wm, hwm⟩
      have hxi_i : xi.val i = wm.val 0 i := by rw [← hwm, hdev_eq]
      have hw_i : -ρ ≤ wm.val 0 i ∧ wm.val 0 i ≤ ρ := wm.property 0 i
      have hs_i : -margin ≤ s₀ i ∧ s₀ i ≤ margin := hs₀ i (Set.mem_univ _)
      change -umax ≤ s₀ i - xi.val i ∧ s₀ i - xi.val i ≤ umax
      rw [hxi_i]; dsimp [margin] at hs_i; constructor <;> linarith
    let yRule : D.Z → D.ControlBlock 1 := fun xi => ⟨fun _ => s₀ - xi.val, hy_box xi⟩
    have hy_meas : Measurable yRule := by
      refine Continuous.measurable ?_
      refine Continuous.subtype_mk (continuous_pi fun _ => continuous_const.sub continuous_subtype_val) _
    refine ⟨⟨yRule, hy_meas⟩, fun xi => ?_⟩
    rw [hsuff_eq, hAq_id]

/-! ## Section 3: P7 — Nested Causal Lifting Hierarchy, `O(1/m)` Convergence Rate & `d`-D Kuhn Exactness -/

/-- **Theorem P7.1 (Nested Causal Lifting Hierarchy Monotonicity):**
For any `FixedRecourseARO d m k`, uncertainty set `Ξ`, and nested sequence of lifting feature
maps `φ n : ℝ^d → ℝ^{L n}` (each level linearly recoverable from the next):
  1. `liftedAdrLevels P Ξ (φ n) ⊆ liftedAdrLevels P Ξ (φ (n + 1)) ⊆ aroLevels P Ξ`;
  2. Consequently the upper bounds `U_n = sInf (liftedAdrLevels P Ξ (φ n))` are monotone
     non-increasing and dominate the true optimum: `V* ≤ U_{n+1} ≤ U_n`. -/
theorem nested_lifted_adr_hierarchy_monotone {d m k : ℕ}
    (P : FixedRecourseARO d m k) (Ξ : Set (Fin d → ℝ))
    (L : ℕ → ℕ) (φ : (n : ℕ) → (Fin d → ℝ) → (Fin (L n) → ℝ))
    (hnest : ∀ n : ℕ, ∃ M : (Fin (L (n + 1)) → ℝ) →ₗ[ℝ] (Fin (L n) → ℝ),
      ∀ ξ, φ n ξ = M (φ (n + 1) ξ)) :
    (∀ n : ℕ, liftedAdrLevels P Ξ (φ n) ⊆ liftedAdrLevels P Ξ (φ (n + 1)) ∧
              liftedAdrLevels P Ξ (φ n) ⊆ aroLevels P Ξ) ∧
    (BddBelow (aroLevels P Ξ) → (liftedAdrLevels P Ξ (φ 0)).Nonempty →
      ∀ n : ℕ,
        sInf (aroLevels P Ξ) ≤ sInf (liftedAdrLevels P Ξ (φ (n + 1))) ∧
        sInf (liftedAdrLevels P Ξ (φ (n + 1))) ≤ sInf (liftedAdrLevels P Ξ (φ n))) := by
  have hsub : ∀ n : ℕ, liftedAdrLevels P Ξ (φ n) ⊆ liftedAdrLevels P Ξ (φ (n + 1)) ∧
      liftedAdrLevels P Ξ (φ n) ⊆ aroLevels P Ξ := by
    intro n
    refine ⟨?_, (lifted_adr_hierarchy_and_affine_collapse P Ξ (φ n)).1.2⟩
    obtain ⟨M, hM⟩ := hnest n
    rintro eta ⟨y0, Y, Z, hYZ⟩
    refine ⟨y0, Y, Z.comp M, ?_⟩
    intro ξ hξ
    simpa only [LinearMap.comp_apply, ← hM ξ] using hYZ ξ hξ
  refine ⟨hsub, fun hbdd hne0 n => ?_⟩
  have hne : ∀ t : ℕ, (liftedAdrLevels P Ξ (φ t)).Nonempty := by
    intro t
    induction t with
    | zero => exact hne0
    | succ t ih => exact ih.mono (hsub t).1
  refine ⟨csInf_le_csInf hbdd (hne (n + 1)) (hsub (n + 1)).2,
          csInf_le_csInf (hbdd.mono (hsub (n + 1)).2) (hne n) (hsub n).1⟩

/-- **Theorem P7.2 (Nested Relaxation Lower-Bound Monotonicity):**
For any nested sequence of scenario subsets `G_0 ⊆ G_1 ⊆ ... ⊆ G_n ⊆ Ξ`, the unrestricted
relaxation epigraphs shrink monotonically (`aroLevels P Ξ ⊆ aroLevels P (G (n+1)) ⊆ aroLevels P (G n)`),
so the relaxation lower bounds satisfy `L_n ≤ L_{n+1} ≤ V*`. -/
theorem nested_grid_relaxation_lower_bounds_monotone {d m k : ℕ}
    (P : FixedRecourseARO d m k) (Ξ : Set (Fin d → ℝ))
    (G : ℕ → Set (Fin d → ℝ))
    (hmono : ∀ n : ℕ, G n ⊆ G (n + 1)) (hsub : ∀ n : ℕ, G n ⊆ Ξ) :
    (∀ n : ℕ, aroLevels P Ξ ⊆ aroLevels P (G (n + 1)) ∧
              aroLevels P (G (n + 1)) ⊆ aroLevels P (G n)) ∧
    (BddBelow (aroLevels P (G 0)) → (aroLevels P Ξ).Nonempty →
      ∀ n : ℕ,
        sInf (aroLevels P (G n)) ≤ sInf (aroLevels P (G (n + 1))) ∧
        sInf (aroLevels P (G (n + 1))) ≤ sInf (aroLevels P Ξ)) := by
  have hset : ∀ n : ℕ, aroLevels P Ξ ⊆ aroLevels P (G (n + 1)) ∧
      aroLevels P (G (n + 1)) ⊆ aroLevels P (G n) := by
    intro n
    exact ⟨fun eta h ξ hξ => h ξ (hsub (n + 1) hξ),
           fun eta h ξ hξ => h ξ (hmono n hξ)⟩
  refine ⟨hset, fun hbdd0 hneΞ n => ?_⟩
  have hbdd : ∀ t : ℕ, BddBelow (aroLevels P (G t)) := by
    intro t
    induction t with
    | zero => exact hbdd0
    | succ t ih => exact ih.mono (hset t).2
  refine ⟨csInf_le_csInf (hbdd n) (hneΞ.mono (hset n).1) (hset n).2,
          csInf_le_csInf (hbdd (n + 1)) hneΞ (hset n).1⟩

/-- Uniform `m`-piece breakpoint grid on `[-1, 1]`: `t_j = -1 + 2*j/m`. -/
def gridPoint (m : ℕ) (j : ℕ) : ℝ := -1 + 2 * (j : ℝ) / (m : ℝ)

/-- Causal breakpoint hinge feature `φ_{m, j}(x) = max 0 (x - t_j)` for `j : Fin m`. -/
def breakpointHingeFeature (m : ℕ) (j : Fin m) (x : ℝ) : ℝ :=
  max 0 (x - gridPoint m j.val)

/-- Secant slope of `f` on subinterval `[t_j, t_{j+1}]`. -/
def pwaSlope (m : ℕ) (f : ℝ → ℝ) (j : ℕ) : ℝ :=
  (f (gridPoint m (j + 1)) - f (gridPoint m j)) / (2 / (m : ℝ))

/-- Hinge weight for breakpoint `j` in the exact lifted affine representation. -/
def pwaHingeWeight (m : ℕ) (f : ℝ → ℝ) (j : Fin m) : ℝ :=
  if j.val = 0 then pwaSlope m f 0 else pwaSlope m f j.val - pwaSlope m f (j.val - 1)

/-- Explicit `m`-piece breakpoint hinge-lifted affine policy on `[-1, 1]`:
`f(-1) + ∑_{j : Fin m} w_j * max 0 (x - t_j)`. -/
def breakpointPwaInterp (m : ℕ) (f : ℝ → ℝ) (x : ℝ) : ℝ :=
  f (-1) + ∑ j : Fin m, pwaHingeWeight m f j * breakpointHingeFeature m j x

private theorem gridPoint_zero (m : ℕ) : gridPoint m 0 = -1 := by
  simp [gridPoint]

private theorem gridPoint_self {m : ℕ} (hm : 0 < m) : gridPoint m m = 1 := by
  have hm0 : (m : ℝ) ≠ 0 := Nat.cast_ne_zero.mpr (Nat.ne_of_gt hm)
  unfold gridPoint
  field_simp [hm0]
  ring

private theorem gridPoint_mono {m : ℕ} (hm : 0 < m) {i j : ℕ} (hij : i ≤ j) :
    gridPoint m i ≤ gridPoint m j := by
  have hm0 : (0 : ℝ) < (m : ℝ) := Nat.cast_pos.mpr hm
  unfold gridPoint
  have h1 : (i : ℝ) ≤ (j : ℝ) := Nat.cast_le.mpr hij
  have h2 : 2 * (i : ℝ) / (m : ℝ) ≤ 2 * (j : ℝ) / (m : ℝ) :=
    div_le_div_of_nonneg_right (by linarith) (le_of_lt hm0)
  linarith

private theorem gridPoint_step {m : ℕ} (hm : 0 < m) (j : ℕ) :
    gridPoint m (j + 1) - gridPoint m j = 2 / (m : ℝ) := by
  have hm0 : (m : ℝ) ≠ 0 := Nat.cast_ne_zero.mpr (Nat.ne_of_gt hm)
  unfold gridPoint
  push_cast
  field_simp [hm0]
  ring

private theorem pwa_prefix_sum {m : ℕ} (hm : 0 < m) (f : ℝ → ℝ) (x : ℝ) :
    ∀ r : ℕ, r < m →
      f (-1) + ∑ j ∈ Finset.range (r + 1),
        (if j = 0 then pwaSlope m f 0 else pwaSlope m f j - pwaSlope m f (j - 1)) *
          (x - gridPoint m j) =
        f (gridPoint m r) + pwaSlope m f r * (x - gridPoint m r) := by
  intro r
  induction r with
  | zero =>
    intro _
    simp [gridPoint_zero]
  | succ r ih =>
    intro hr
    have hr' : r < m := Nat.lt_of_succ_lt hr
    rw [Finset.sum_range_succ, ← add_assoc, ih hr']
    have hne : r + 1 ≠ 0 := Nat.succ_ne_zero r
    simp only [hne, ↓reduceIte, Nat.add_sub_cancel]
    have hstep : gridPoint m (r + 1) - gridPoint m r = 2 / (m : ℝ) := gridPoint_step hm r
    have hstep_ne : (2 / (m : ℝ)) ≠ 0 := by
      have hm0 : (0 : ℝ) < (m : ℝ) := Nat.cast_pos.mpr hm
      exact ne_of_gt (div_pos two_pos hm0)
    have hsec : pwaSlope m f r * (gridPoint m (r + 1) - gridPoint m r) =
        f (gridPoint m (r + 1)) - f (gridPoint m r) := by
      rw [hstep, pwaSlope, div_mul_cancel₀ _ hstep_ne]
    have hdecomp : x - gridPoint m r = (gridPoint m (r + 1) - gridPoint m r) + (x - gridPoint m (r + 1)) := by ring
    calc f (gridPoint m r) + pwaSlope m f r * (x - gridPoint m r) +
          (pwaSlope m f (r + 1) - pwaSlope m f r) * (x - gridPoint m (r + 1))
        = f (gridPoint m r) + pwaSlope m f r * (gridPoint m (r + 1) - gridPoint m r) +
            pwaSlope m f (r + 1) * (x - gridPoint m (r + 1)) := by rw [hdecomp]; ring
      _ = f (gridPoint m (r + 1)) + pwaSlope m f (r + 1) * (x - gridPoint m (r + 1)) := by
          rw [hsec]; ring

private theorem breakpointPwaInterp_on_cell {m : ℕ} (hm : 0 < m) (f : ℝ → ℝ)
    {r : ℕ} (hr : r < m) {x : ℝ}
    (hlo : gridPoint m r ≤ x) (hhi : x ≤ gridPoint m (r + 1)) :
    breakpointPwaInterp m f x =
      f (gridPoint m r) + pwaSlope m f r * (x - gridPoint m r) := by
  unfold breakpointPwaInterp
  have hsum_eq :
      ∑ j : Fin m, pwaHingeWeight m f j * breakpointHingeFeature m j x =
      ∑ j ∈ Finset.range (r + 1),
        (if j = 0 then pwaSlope m f 0 else pwaSlope m f j - pwaSlope m f (j - 1)) *
          (x - gridPoint m j) := by
    simp only [pwaHingeWeight, breakpointHingeFeature]
    rw [Fin.sum_univ_eq_sum_range (fun j =>
      (if j = 0 then pwaSlope m f 0 else pwaSlope m f j - pwaSlope m f (j - 1)) *
        max 0 (x - gridPoint m j)) m]
    have hsub : Finset.range (r + 1) ⊆ Finset.range m :=
      Finset.range_mono (Nat.succ_le_of_lt hr)
    rw [← Finset.sum_subset hsub]
    · apply Finset.sum_congr rfl
      intro j hj
      have hjle : j ≤ r := Nat.lt_succ_iff.mp (Finset.mem_range.mp hj)
      have hge : gridPoint m j ≤ x := le_trans (gridPoint_mono hm hjle) hlo
      rw [max_eq_right (sub_nonneg.mpr hge)]
    · intro j _ hjnot
      have hjgt : r + 1 ≤ j := Nat.le_of_not_lt (by simpa [Finset.mem_range] using hjnot)
      have hle : x ≤ gridPoint m j := le_trans hhi (gridPoint_mono hm hjgt)
      rw [max_eq_left (sub_nonpos.mpr hle), mul_zero]
  rw [hsum_eq]
  exact pwa_prefix_sum hm f x r hr

private theorem exists_cell_for_unit_interval {m : ℕ} (hm : 0 < m) {x : ℝ}
    (hx1 : -1 ≤ x) (hx2 : x ≤ 1) :
    ∃ r : ℕ, r < m ∧ gridPoint m r ≤ x ∧ x ≤ gridPoint m (r + 1) := by
  have hm0 : (0 : ℝ) < (m : ℝ) := Nat.cast_pos.mpr hm
  by_cases htop : x = 1
  · refine ⟨m - 1, Nat.sub_lt hm Nat.zero_lt_one, ?_, ?_⟩
    · rw [htop, ← gridPoint_self hm]
      exact gridPoint_mono hm (Nat.sub_le m 1)
    · rw [Nat.sub_add_cancel hm, gridPoint_self hm, htop]
  · have hlt1 : x < 1 := lt_of_le_of_ne hx2 htop
    let y : ℝ := (x + 1) * (m : ℝ) / 2
    have hy0 : 0 ≤ y := by
      have hx0 : 0 ≤ x + 1 := by linarith
      dsimp [y]; positivity
    have hym : y < (m : ℝ) := by
      dsimp [y]
      have : (x + 1) / 2 < 1 := by linarith
      calc (x + 1) * (m : ℝ) / 2 = ((x + 1) / 2) * (m : ℝ) := by ring
        _ < 1 * (m : ℝ) := mul_lt_mul_of_pos_right this hm0
        _ = (m : ℝ) := one_mul _
    let r : ℕ := Nat.floor y
    have hr_lt : r < m := by
      have hcast : (r : ℝ) < (m : ℝ) := lt_of_le_of_lt (Nat.floor_le hy0) hym
      exact_mod_cast hcast
    have hr_le : (r : ℝ) ≤ y := Nat.floor_le hy0
    have hr_gt : y < (r : ℝ) + 1 := Nat.lt_floor_add_one y
    refine ⟨r, hr_lt, ?_, ?_⟩
    · unfold gridPoint
      rw [le_iff_lt_or_eq] at hx1
      have : 2 * (r : ℝ) / (m : ℝ) ≤ x + 1 := by
        rw [div_le_iff₀ hm0]
        dsimp [y] at hr_le
        linarith
      linarith
    · unfold gridPoint
      push_cast
      have : x + 1 ≤ 2 * ((r : ℝ) + 1) / (m : ℝ) := by
        rw [le_div_iff₀ hm0]
        dsimp [y] at hr_gt
        linarith
      linarith

/-- **Theorem P7.3 (Explicit `O(1/m)` Breakpoint-Hinge Approximation & Certified Convergence Rate):**
For every `m ≥ 1` and every `K`-Lipschitz recourse function `f : ℝ → ℝ` (`K ≥ 0`):
  1. The causal `m`-piece hinge-lifted affine rule `breakpointPwaInterp m f` satisfies the sharp
     uniform bound `|breakpointPwaInterp m f x - f x| ≤ K / m` for all `x ∈ [-1, 1]`;
  2. If `f` is affine on every grid subinterval `[t_r, t_{r+1}]`, the error vanishes identically
     (`breakpointPwaInterp m f x = f x` for all `x ∈ [-1, 1]`);
  3. Any certified two-sided hierarchy `(L_m, U_m)` bracketing `V*` with `V* - L_m ≤ K / m` and
     `U_m - V* ≤ K / m` satisfies `L_m ≤ V* ≤ U_m`, `U_m - L_m ≤ 2 * K / m`, and
     `Tendsto (fun m => 2 * K / (m : ℝ)) atTop (nhds 0)`. -/
theorem breakpoint_hinge_lifting_error_bound_and_convergence (K : ℝ) (hK : 0 ≤ K) :
    (∀ (m : ℕ) (_hm : 0 < m) (f : ℝ → ℝ),
      (∀ x y, |f x - f y| ≤ K * |x - y|) →
      ∀ x ∈ Set.Icc (-1 : ℝ) 1,
        |breakpointPwaInterp m f x - f x| ≤ K / (m : ℝ)) ∧
    (∀ (m : ℕ) (_hm : 0 < m) (f : ℝ → ℝ),
      (∀ r < m, ∀ x ∈ Set.Icc (gridPoint m r) (gridPoint m (r + 1)),
        f x = f (gridPoint m r) + pwaSlope m f r * (x - gridPoint m r)) →
      ∀ x ∈ Set.Icc (-1 : ℝ) 1, breakpointPwaInterp m f x = f x) ∧
    (∀ (Vstar : ℝ) (L U : ℕ → ℝ),
      (∀ m : ℕ, 0 < m → L m ≤ Vstar ∧ Vstar ≤ U m ∧ Vstar - L m ≤ K / (m : ℝ) ∧ U m - Vstar ≤ K / (m : ℝ)) →
      (∀ m : ℕ, 0 < m → U m - L m ≤ 2 * K / (m : ℝ)) ∧
      Tendsto (fun m : ℕ => 2 * K / (m : ℝ)) atTop (nhds 0)) := by
  refine ⟨?_, ?_, ?_⟩
  · intro m hm f hlip x ⟨hx1, hx2⟩
    obtain ⟨r, hr, hlo, hhi⟩ := exists_cell_for_unit_interval hm hx1 hx2
    rw [breakpointPwaInterp_on_cell hm f hr hlo hhi]
    have hm0 : (0 : ℝ) < (m : ℝ) := Nat.cast_pos.mpr hm
    let h : ℝ := 2 / (m : ℝ)
    have hh_pos : 0 < h := div_pos two_pos hm0
    have hh_ne : h ≠ 0 := ne_of_gt hh_pos
    let θ : ℝ := (x - gridPoint m r) / h
    have hstep : gridPoint m (r + 1) - gridPoint m r = h := gridPoint_step hm r
    have hθ0 : 0 ≤ θ := div_nonneg (sub_nonneg.mpr hlo) (le_of_lt hh_pos)
    have hθ1 : θ ≤ 1 := (div_le_one hh_pos).mpr (by linarith)
    have h1mθ : 0 ≤ 1 - θ := sub_nonneg.mpr hθ1
    have hconv : f (gridPoint m r) + pwaSlope m f r * (x - gridPoint m r) - f x =
        (1 - θ) * (f (gridPoint m r) - f x) + θ * (f (gridPoint m (r + 1)) - f x) := by
      dsimp only [pwaSlope, θ, h]
      field_simp [hh_ne, ne_of_gt hm0]
      ring
    rw [hconv]
    have hd1 : |gridPoint m r - x| = θ * h := by
      have : gridPoint m r - x = -(x - gridPoint m r) := by ring
      rw [this, abs_neg, abs_of_nonneg (sub_nonneg.mpr hlo)]
      dsimp only [θ]; field_simp [hh_ne]
    have hd2 : |gridPoint m (r + 1) - x| = (1 - θ) * h := by
      rw [abs_of_nonneg (sub_nonneg.mpr hhi)]
      dsimp only [θ]; field_simp [hh_ne]; linarith
    have he1 : |f (gridPoint m r) - f x| ≤ K * (θ * h) := by
      rw [← hd1]; exact hlip _ _
    have he2 : |f (gridPoint m (r + 1)) - f x| ≤ K * ((1 - θ) * h) := by
      rw [← hd2]; exact hlip _ _
    calc |(1 - θ) * (f (gridPoint m r) - f x) + θ * (f (gridPoint m (r + 1)) - f x)|
        ≤ |(1 - θ) * (f (gridPoint m r) - f x)| + |θ * (f (gridPoint m (r + 1)) - f x)| :=
          abs_add_le _ _
      _ = (1 - θ) * |f (gridPoint m r) - f x| + θ * |f (gridPoint m (r + 1)) - f x| := by
          rw [abs_mul, abs_mul, abs_of_nonneg h1mθ, abs_of_nonneg hθ0]
      _ ≤ (1 - θ) * (K * (θ * h)) + θ * (K * ((1 - θ) * h)) :=
          add_le_add (mul_le_mul_of_nonneg_left he1 h1mθ) (mul_le_mul_of_nonneg_left he2 hθ0)
      _ = (4 * θ * (1 - θ)) * (K / (m : ℝ)) := by
          dsimp only [h]; field_simp [ne_of_gt hm0]; ring
      _ ≤ 1 * (K / (m : ℝ)) := by
          apply mul_le_mul_of_nonneg_right _ (div_nonneg hK (le_of_lt hm0))
          nlinarith [sq_nonneg (2 * θ - 1)]
      _ = K / (m : ℝ) := one_mul _
  · intro m hm f haff x ⟨hx1, hx2⟩
    obtain ⟨r, hr, hlo, hhi⟩ := exists_cell_for_unit_interval hm hx1 hx2
    rw [breakpointPwaInterp_on_cell hm f hr hlo hhi]
    exact (haff r hr x ⟨hlo, hhi⟩).symm
  · intro Vstar L U hLU
    refine ⟨fun m hm => ?_, ?_⟩
    · obtain ⟨_, _, hL, hU⟩ := hLU m hm
      have hsum : K / (m : ℝ) + K / (m : ℝ) = 2 * K / (m : ℝ) := by ring
      linarith
    · have hbase : Tendsto (fun m : ℕ => (m : ℝ)⁻¹) atTop (nhds 0) :=
        tendsto_inv_atTop_zero.comp tendsto_natCast_atTop_atTop
      have hmul : Tendsto (fun m : ℕ => (2 * K) * (m : ℝ)⁻¹) atTop (nhds ((2 * K) * 0)) :=
        hbase.const_mul (2 * K)
      simpa only [div_eq_mul_inv, mul_zero] using hmul

/-- Unit `d`-dimensional hypercube `[-1, 1]^d`. -/
def boxND (d : ℕ) : Set (Fin d → ℝ) :=
  {ξ | ∀ i : Fin d, -1 ≤ ξ i ∧ ξ i ≤ 1}

/-- Kuhn simplex corner vertex `v^{(k)}_σ` in `{-1, +1}^d`:
`+1` on the top `k` indices under permutation `σ`, `-1` elsewhere. -/
def kuhnVertex {d : ℕ} (σ : Equiv.Perm (Fin d)) (k : Fin (d + 1)) : Fin d → ℝ :=
  fun i => if (σ.symm i).val < k.val then 1 else -1

/-- Kuhn barycentric weights on sorted non-increasing coordinates `1 ≥ ξ_{σ(0)} ≥ ... ≥ ξ_{σ(d-1)} ≥ -1`.
Here we use Mathlib's ascending `Tuple.sort ξ`, reversed via `Fin.rev`, so `σ k = Tuple.sort ξ (Fin.rev k)`
sorts `ξ` in non-increasing order! -/
def kuhnSort {d : ℕ} (ξ : Fin d → ℝ) : Equiv.Perm (Fin d) :=
  Fin.revPerm.trans (Tuple.sort ξ)

/-- Kuhn barycentric weight `λ_k(ξ)` for `k : Fin (d + 1)`. -/
def kuhnWeight {d : ℕ} (ξ : Fin d → ℝ) (k : Fin (d + 1)) : ℝ :=
  let σ := kuhnSort ξ
  let hi : ℝ := if h : 0 < k.val then ξ (σ ⟨k.val - 1, by omega⟩) else 1
  let lo : ℝ := if h : k.val < d then ξ (σ ⟨k.val, h⟩) else -1
  (hi - lo) / 2

/-- Explicit Kuhn/Freudenthal piecewise-affine causal lifting policy on `[-1, 1]^d`:
convex combination of the `d + 1` simplex corner values determined by the coordinate ordering. -/
def kuhnPwaPolicy {d m : ℕ} (yVert : (Fin d → ℝ) → (Fin m → ℝ)) (ξ : Fin d → ℝ) : Fin m → ℝ :=
  ∑ k : Fin (d + 1), kuhnWeight ξ k • yVert (kuhnVertex (kuhnSort ξ) k)

private theorem kuhnSort_antitone {d : ℕ} (ξ : Fin d → ℝ) {a b : Fin d} (hab : a ≤ b) :
    ξ (kuhnSort ξ b) ≤ ξ (kuhnSort ξ a) := by
  have hrev : Fin.rev b ≤ Fin.rev a := Fin.rev_le_rev.mpr hab
  exact Tuple.monotone_sort ξ hrev

private theorem kuhnWeight_nonneg {d : ℕ} {ξ : Fin d → ℝ} (hξ : ξ ∈ boxND d) (k : Fin (d + 1)) :
    0 ≤ kuhnWeight ξ k := by
  unfold kuhnWeight
  dsimp only
  by_cases h1 : 0 < k.val <;> by_cases h2 : k.val < d
  · simp only [h1, h2, ↓reduceDIte]
    have hle : (⟨k.val - 1, by omega⟩ : Fin d) ≤ ⟨k.val, h2⟩ := by
      show k.val - 1 ≤ k.val; omega
    have hanti := kuhnSort_antitone ξ hle
    linarith
  · simp only [h1, h2, ↓reduceDIte]
    have hb := hξ (kuhnSort ξ ⟨k.val - 1, by omega⟩)
    linarith
  · simp only [h1, h2, ↓reduceDIte]
    have hb := hξ (kuhnSort ξ ⟨k.val, h2⟩)
    linarith
  · simp only [h1, h2, ↓reduceDIte]
    norm_num

private theorem kuhn_telescope (a : ℕ → ℝ) :
    ∀ n : ℕ, ∑ k ∈ Finset.range n, (a k - a (k + 1)) = a 0 - a n := by
  intro n
  induction n with
  | zero => simp
  | succ n ih => rw [Finset.sum_range_succ, ih]; ring

private theorem kuhnWeight_sum {d : ℕ} (ξ : Fin d → ℝ) :
    ∑ k : Fin (d + 1), kuhnWeight ξ k = 1 := by
  let a : ℕ → ℝ := fun t =>
    if t = 0 then 1
    else if h : t - 1 < d then ξ (kuhnSort ξ ⟨t - 1, h⟩)
    else -1
  have hterm : ∀ k : Fin (d + 1), kuhnWeight ξ k = (a k.val - a (k.val + 1)) / 2 := by
    intro k
    unfold kuhnWeight
    dsimp only [a]
    congr 1
    by_cases h0 : k.val = 0
    · simp [h0]
    · have hpos : 0 < k.val := Nat.pos_of_ne_zero h0
      have hlt : k.val - 1 < d := by omega
      simp [h0, hpos, hlt]
  simp_rw [hterm, div_eq_mul_inv, ← Finset.sum_mul]
  rw [Fin.sum_univ_eq_sum_range (fun t => a t - a (t + 1)) (d + 1), kuhn_telescope a (d + 1)]
  have ha0 : a 0 = 1 := by simp [a]
  have had : a (d + 1) = -1 := by simp [a]
  rw [ha0, had]
  norm_num

private theorem kuhn_barycenter {d : ℕ} (ξ : Fin d → ℝ) :
    ∑ k : Fin (d + 1), kuhnWeight ξ k • kuhnVertex (kuhnSort ξ) k = ξ := by
  let a : ℕ → ℝ := fun t =>
    if t = 0 then 1
    else if h : t - 1 < d then ξ (kuhnSort ξ ⟨t - 1, h⟩)
    else -1
  have hterm : ∀ k : Fin (d + 1), kuhnWeight ξ k = (a k.val - a (k.val + 1)) / 2 := by
    intro k
    unfold kuhnWeight; dsimp only [a]
    congr 1
    by_cases h0 : k.val = 0
    · simp [h0]
    · have hpos : 0 < k.val := Nat.pos_of_ne_zero h0
      have hlt : k.val - 1 < d := by omega
      simp [h0, hpos, hlt]
  funext i
  simp only [Finset.sum_apply, Pi.smul_apply, smul_eq_mul, kuhnVertex]
  let r : ℕ := ((kuhnSort ξ).symm i).val
  have hr_lt : r < d := ((kuhnSort ξ).symm i).isLt
  have hrewrite :
      ∑ k : Fin (d + 1), kuhnWeight ξ k * (if r < k.val then (1 : ℝ) else -1) =
      ∑ t ∈ Finset.range (d + 1),
        ((a t - a (t + 1)) / 2) * (if r < t then (1 : ℝ) else -1) := by
    simp_rw [hterm]
    exact Fin.sum_univ_eq_sum_range
      (fun t => ((a t - a (t + 1)) / 2) * (if r < t then (1 : ℝ) else -1)) (d + 1)
  rw [hrewrite]
  have hsplit :
      ∑ t ∈ Finset.range (d + 1),
        ((a t - a (t + 1)) / 2) * (if r < t then (1 : ℝ) else -1) =
      (∑ t ∈ Finset.range (r + 1), -((a t - a (t + 1)) / 2)) +
      (∑ t ∈ Finset.Ico (r + 1) (d + 1), (a t - a (t + 1)) / 2) := by
    have hrun : Finset.range (d + 1) = Finset.range (r + 1) ∪ Finset.Ico (r + 1) (d + 1) := by
      ext t; simp only [Finset.mem_range, Finset.mem_union, Finset.mem_Ico]; omega
    have hdisj : Disjoint (Finset.range (r + 1)) (Finset.Ico (r + 1) (d + 1)) := by
      rw [Finset.disjoint_left]
      intro t ht1 ht2
      simp only [Finset.mem_range] at ht1
      simp only [Finset.mem_Ico] at ht2
      omega
    rw [hrun, Finset.sum_union hdisj]
    congr 1
    · apply Finset.sum_congr rfl
      intro t ht
      have hnot : ¬ (r < t) := by simp only [Finset.mem_range] at ht; omega
      simp [hnot]
    · apply Finset.sum_congr rfl
      intro t ht
      have hgt : r < t := by simp only [Finset.mem_Ico] at ht; omega
      simp [hgt]
  rw [hsplit]
  have hfirst : ∑ t ∈ Finset.range (r + 1), -((a t - a (t + 1)) / 2) = -(a 0 - a (r + 1)) / 2 := by
    rw [Finset.sum_neg_distrib]
    simp_rw [div_eq_mul_inv, ← Finset.sum_mul]
    rw [kuhn_telescope a (r + 1)]
    ring
  have hsecond : ∑ t ∈ Finset.Ico (r + 1) (d + 1), (a t - a (t + 1)) / 2 =
      (a (r + 1) - a (d + 1)) / 2 := by
    simp_rw [div_eq_mul_inv, ← Finset.sum_mul]
    have hadd : (∑ t ∈ Finset.range (r + 1), (a t - a (t + 1))) +
        (∑ t ∈ Finset.Ico (r + 1) (d + 1), (a t - a (t + 1))) =
        ∑ t ∈ Finset.range (d + 1), (a t - a (t + 1)) := by
      have hrun : Finset.range (d + 1) = Finset.range (r + 1) ∪ Finset.Ico (r + 1) (d + 1) := by
        ext t; simp only [Finset.mem_range, Finset.mem_union, Finset.mem_Ico]; omega
      have hdisj : Disjoint (Finset.range (r + 1)) (Finset.Ico (r + 1) (d + 1)) := by
        rw [Finset.disjoint_left]; intro t ht1 ht2
        simp only [Finset.mem_range] at ht1; simp only [Finset.mem_Ico] at ht2; omega
      rw [hrun, Finset.sum_union hdisj]
    rw [kuhn_telescope a (r + 1), kuhn_telescope a (d + 1)] at hadd
    linarith
  rw [hfirst, hsecond]
  have ha0 : a 0 = 1 := by simp [a]
  have had : a (d + 1) = -1 := by simp [a]
  have har : a (r + 1) = ξ i := by
    have hne : r + 1 ≠ 0 := Nat.succ_ne_zero r
    have hfin : (⟨r, hr_lt⟩ : Fin d) = (kuhnSort ξ).symm i := Fin.ext rfl
    simp only [a, hne, ↓reduceIte, Nat.add_sub_cancel, hr_lt, ↓reduceDIte, hfin,
      Equiv.apply_symm_apply]
  rw [ha0, had, har]
  ring

/-- **Theorem P7.4 (Arbitrary-Dimension `d`-D Kuhn/Freudenthal Piecewise-Affine Exactness on `[-1, 1]^d`):**
Generalizes Cycle 04's 2D diagonal-hinge exactness (`d = 2`) to ARBITRARY dimension `d : ℕ`:
for EVERY `FixedRecourseARO d m k` and EVERY `eta ∈ aroLevels P (boxND d)`, there exists a
vertex lookup `yVert` such that the explicit Kuhn/Freudenthal piecewise-affine causal policy
`kuhnPwaPolicy yVert` is feasible and attains cost `≤ eta` everywhere on `[-1, 1]^d`. -/
theorem kuhn_pwa_exact_on_box_nd {d m k : ℕ} (P : FixedRecourseARO d m k) (eta : ℝ)
    (haro : eta ∈ aroLevels P (boxND d)) :
    ∃ yVert : (Fin d → ℝ) → (Fin m → ℝ),
      ∀ ξ ∈ boxND d,
        (∀ i : Fin k, P.B (kuhnPwaPolicy yVert ξ) i ≤ P.h0 i + P.H ξ i) ∧
        P.c (kuhnPwaPolicy yVert ξ) ≤ eta := by
  classical
  have hv_mem : ∀ v : Fin d → ℝ, (∀ j, v j = 1 ∨ v j = -1) → v ∈ boxND d := by
    intro v hv j
    rcases hv j with h | h <;> rw [h] <;> norm_num
  let yVert : (Fin d → ℝ) → (Fin m → ℝ) := fun v =>
    if h : v ∈ boxND d then Classical.choose (haro v h) else 0
  refine ⟨yVert, fun ξ hξ => ?_⟩
  have hvert_feas : ∀ t : Fin (d + 1),
      (∀ i : Fin k, P.B (yVert (kuhnVertex (kuhnSort ξ) t)) i ≤
        P.h0 i + P.H (kuhnVertex (kuhnSort ξ) t) i) ∧
      P.c (yVert (kuhnVertex (kuhnSort ξ) t)) ≤ eta := by
    intro t
    have hmem : kuhnVertex (kuhnSort ξ) t ∈ boxND d := by
      apply hv_mem
      intro j; unfold kuhnVertex; split_ifs <;> simp
    have hspec := Classical.choose_spec (haro (kuhnVertex (kuhnSort ξ) t) hmem)
    simpa [yVert, hmem] using hspec
  have hsum1 : ∑ t : Fin (d + 1), kuhnWeight ξ t = 1 := kuhnWeight_sum ξ
  have hbary : ∑ t : Fin (d + 1), kuhnWeight ξ t • kuhnVertex (kuhnSort ξ) t = ξ :=
    kuhn_barycenter ξ
  constructor
  · intro i
    have hB : P.B (kuhnPwaPolicy yVert ξ) i =
        ∑ t : Fin (d + 1), kuhnWeight ξ t * P.B (yVert (kuhnVertex (kuhnSort ξ) t)) i := by
      unfold kuhnPwaPolicy
      simp [map_sum, map_smul, Finset.sum_apply, Pi.smul_apply, smul_eq_mul]
    have hH : P.H ξ i =
        ∑ t : Fin (d + 1), kuhnWeight ξ t * P.H (kuhnVertex (kuhnSort ξ) t) i := by
      conv_lhs => rw [← hbary]
      simp [map_sum, map_smul, Finset.sum_apply, Pi.smul_apply, smul_eq_mul]
    rw [hB, hH]
    calc ∑ t : Fin (d + 1), kuhnWeight ξ t * P.B (yVert (kuhnVertex (kuhnSort ξ) t)) i
        ≤ ∑ t : Fin (d + 1), kuhnWeight ξ t * (P.h0 i + P.H (kuhnVertex (kuhnSort ξ) t) i) :=
          Finset.sum_le_sum (fun t _ =>
            mul_le_mul_of_nonneg_left ((hvert_feas t).1 i) (kuhnWeight_nonneg hξ t))
      _ = (∑ t : Fin (d + 1), kuhnWeight ξ t) * P.h0 i +
          ∑ t : Fin (d + 1), kuhnWeight ξ t * P.H (kuhnVertex (kuhnSort ξ) t) i := by
          simp_rw [mul_add, Finset.sum_add_distrib, ← Finset.sum_mul]
      _ = P.h0 i + ∑ t : Fin (d + 1), kuhnWeight ξ t * P.H (kuhnVertex (kuhnSort ξ) t) i := by
          rw [hsum1, one_mul]
  · have hc : P.c (kuhnPwaPolicy yVert ξ) =
        ∑ t : Fin (d + 1), kuhnWeight ξ t * P.c (yVert (kuhnVertex (kuhnSort ξ) t)) := by
      unfold kuhnPwaPolicy
      simp [map_sum, map_smul, smul_eq_mul]
    rw [hc]
    calc ∑ t : Fin (d + 1), kuhnWeight ξ t * P.c (yVert (kuhnVertex (kuhnSort ξ) t))
        ≤ ∑ t : Fin (d + 1), kuhnWeight ξ t * eta :=
          Finset.sum_le_sum (fun t _ =>
            mul_le_mul_of_nonneg_left (hvert_feas t).2 (kuhnWeight_nonneg hξ t))
      _ = (∑ t : Fin (d + 1), kuhnWeight ξ t) * eta := (Finset.sum_mul ..).symm
      _ = eta := by rw [hsum1, one_mul]

end AroProofs.BridgeP7CausalLiftingO8
