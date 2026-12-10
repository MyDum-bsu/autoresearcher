import AroProofs.BridgeP5CausalLocalAffine
import AroProofs.BridgeZonotopeEnvelope
import AroProofs.BridgeG1MarkovSufficiency

/-! Transport one feasible recourse vector from an attainable reference state.
The domain is the frozen prefix image `D.Z`, not the latent disturbance cube:
the ADR observes only the state deviation, even for dependent generators.
The row model is O1's fixed-recourse LP (box and epigraph constraints may be rows).
The one-observation result does not assert causal gluing across P5 history fibers. -/

noncomputable section
open scoped BigOperators
open BridgeFormalV2 BridgeFormalV2.Data
open AroProofs.BridgeF4VertexLP AroProofs.BridgeZonotopeEnvelope
open AroProofs.BridgeO1ADRExactness AroProofs.BridgeG1MarkovSufficiency

namespace AroProofs.P5ZonotopeExactness

variable (D : Data) {m k : ℕ} (P : FixedRecourseARO D.n m k)
  (Y : Vec D.n →ₗ[ℝ] Vec m)

/-- Uncancelled row slope after applying the state-feedback gain. -/
def residual (i : Fin k) : Vec D.n →ₗ[ℝ] ℝ :=
  (LinearMap.proj i).comp (P.B.comp Y - P.H)

/-- Exact maximal increase relative to `ref`: the support is `rho * sum |f g_j|`. -/
def defect (ref : D.Z) (f : Vec D.n →ₗ[ℝ] ℝ) := prefixSupport D f - f ref.val

/-- Uniform feasibility repair radius, also defined for an empty row family. -/
def repairRadius (ref : D.Z) : ℝ :=
  (insert 0 (Finset.univ.image (fun i => defect D ref (residual D P Y i)))).max'
    (Finset.insert_nonempty ..)

/-- Shifting the reference action by `b` pays for every residual row increase.
This is an epigraph inclusion: no assumption of an attained optimal value. -/
theorem transport_level (ref : D.Z) (b : Vec m)
    (repair : ∀ i, P.B b i ≤ -defect D ref (residual D P Y i))
    {η : ℝ} (hη : η ∈ aroLevels P D.Z) :
    η + P.c b + defect D ref (P.c.comp Y) ∈ adrLevels P D.Z := by
  obtain ⟨y, hy, hc⟩ := hη ref.val ref.property
  refine ⟨y - Y ref.val + b, Y, ?_⟩
  rintro _ ⟨w, rfl⟩
  constructor
  · intro i
    have hs := (prefix_support_attained D (residual D P Y i)).1 w
    have hr := repair i
    simp only [defect, residual, LinearMap.comp_apply, LinearMap.proj_apply,
      LinearMap.sub_apply, Pi.sub_apply] at hr hs
    simp only [map_add, map_sub, Pi.add_apply, Pi.sub_apply]
    linarith [hy i]
  · have hs := (prefix_support_attained D (P.c.comp Y)).1 w
    simp only [map_add, map_sub, defect, LinearMap.comp_apply] at *
    linarith

/-- At a common maximizing corner all defects vanish. The hypothesis is checked
column by column, including zero columns and either orientation of each generator. -/
theorem corner_defect_zero (σ : Corner D) (f : Vec D.n →ₗ[ℝ] ℝ)
    (align : ∀ t j, cornerCoord D.rho (σ (finProdFinEquiv (t,j))) * f (prefixNoiseColumn D t j) =
      D.rho * |f (prefixNoiseColumn D t j)|) :
    defect D (D.observedDeviation (cornerNoise D σ)) f = 0 := by
  change prefixSupport D f - f (D.deviation (cornerNoise D σ)) = 0
  rw [deviation_eq_flatDeviation]
  simp [prefixSupport, cornerNoise, blockToFlat_flatToBlock, flatDeviation,
    map_sum, map_smul, align]

/-- One sign per generator simultaneously maximizes every residual row and the
transported cost. Thus every adaptive level is feasible by a single global ADR.
No rank, uniqueness or interior condition on the generator matrix is used. -/
theorem adr_exact_of_generator_alignment (σ : Corner D)
    (align : ∀ f : Vec D.n →ₗ[ℝ] ℝ, (f = P.c.comp Y ∨ ∃ i, f = residual D P Y i) →
      ∀ t j, cornerCoord D.rho (σ (finProdFinEquiv (t,j))) * f (prefixNoiseColumn D t j) =
        D.rho * |f (prefixNoiseColumn D t j)|) :
    adrLevels P D.Z = aroLevels P D.Z := by
  apply Set.Subset.antisymm (static_subset_adr_subset_aro P D.Z).2
  intro η hη
  have h := transport_level D P Y (D.observedDeviation (cornerNoise D σ)) 0
    (fun i => by simp [corner_defect_zero D σ _ (align _ (.inr ⟨i, rfl⟩))]) hη
  simpa [corner_defect_zero D σ _ (align _ (.inl rfl))] using h

/-- A normalized recourse direction `B v ≤ -1` repairs a unit row violation
at cost `c v`. Applied at the maximum residual defect this gives an explicit
additive upper bound, including any increase of the transported cost row. -/
theorem adr_additive_gap (ref : D.Z) (v : Vec m) (hv : ∀ i, P.B v i ≤ -1)
    {η : ℝ} (hη : η ∈ aroLevels P D.Z) :
    η + repairRadius D P Y ref * P.c v + defect D ref (P.c.comp Y) ∈ adrLevels P D.Z := by
  classical
  let R := repairRadius D P Y ref
  have hR : 0 ≤ R := Finset.le_max' _ _ (Finset.mem_insert_self ..)
  have hi (i : Fin k) : defect D ref (residual D P Y i) ≤ R :=
    Finset.le_max' _ _ (Finset.mem_insert_of_mem (Finset.mem_image_of_mem
      (fun j => defect D ref (residual D P Y j)) (Finset.mem_univ i)))
  have repair (i : Fin k) : P.B (R • v) i ≤ -defect D ref (residual D P Y i) := by
    simp only [map_smul, Pi.smul_apply, smul_eq_mul]
    linarith [mul_le_mul_of_nonneg_left (hv i) hR, hi i]
  simpa [R, map_smul] using transport_level D P Y ref (R • v) repair hη

/-- Relative form only for a strictly positive adaptive comparison level. -/
theorem adr_relative_gap (ref : D.Z) (v : Vec m) (hv : ∀ i, P.B v i ≤ -1)
    {η : ℝ} (hpos : 0 < η) (hη : η ∈ aroLevels P D.Z) :
    (1 + (repairRadius D P Y ref * P.c v + defect D ref (P.c.comp Y)) / η) * η ∈
      adrLevels P D.Z := by
  rw [add_mul, div_mul_cancel₀ _ hpos.ne', one_mul, ← add_assoc]
  exact adr_additive_gap D P Y ref v hv hη

/-- Borel-safe subclass of G1 information-state compression. At each stage a
measurable statistic decodes a prefix deviation, the F4 table satisfies the
finite tightened LP, and the conditional observation set and next statistic
are independent of the selected action. Under precisely these sufficient
hypotheses the same measurable Markov rule works at all winning states. -/
theorem corner_markov_selection {S O : Type*} [MeasurableSpace S]
    (decode : ℕ → S → D.Z) (hm : ∀ n, Measurable (decode n))
    (a : ℕ → D.ControlBlock D.r) (level : ℕ → ℝ)
    (table : ℕ → Corner D → D.ControlBlock D.q)
    (ht : ∀ n, VertexLPBound D (a n) (table n) (level n))
    (possible : ℕ → S → O → Prop) (step : ℕ → S → O → S)
    (terminal : ℝ → S → Prop) :
    let allowed := fun n z u => TightenedAt D (a n) (decode n z).val u (level n)
    ∃ π : ℕ → S → D.ControlBlock D.q, (∀ n, Measurable (π n)) ∧ ∀ η n z,
      HistoryWin allowed (fun n z _ => possible n z) (fun n z _ => step n z) terminal η n z ↔
      CompressedWin allowed (fun n z _ => possible n z) (fun n z _ => step n z) terminal π η n z := by
  -- Select whole policies carrying F4's measurability proof, never actions pointwise in z.
  choose policy tight _ using fun n => vertex_lp_to_aro D (a n) (table n) (level n) (ht n)
  refine ⟨fun n z => (policy n).rule (decode n z), fun n => (policy n).borel.comp (hm n), ?_⟩
  intro η n
  induction n with
  | zero => intro z; rfl
  | succ n ih =>
    intro z
    constructor
    · rintro ⟨_, _, future⟩
      exact ⟨tight n (decode n z), fun o ho => (ih _).mp (future o ho)⟩
    · rintro ⟨ok, future⟩
      exact ⟨_, ok, fun o ho => (ih _).mpr (future o ho)⟩

end AroProofs.P5ZonotopeExactness
