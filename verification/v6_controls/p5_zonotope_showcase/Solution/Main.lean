import Challenge
import AroProofs.P5ZonotopeExactness

namespace Solution.P5Showcase

open BridgeFormalV2 BridgeFormalV2.Data
open AroProofs.BridgeF4VertexLP AroProofs.BridgeZonotopeEnvelope AroProofs.BridgeO1ADRExactness
open AroProofs.P5ZonotopeExactness

/-- Helper lemma extracting the zero-defect witness at an aligned zonotope corner. -/
lemma aligned_corner_zero_defect (D : Data) (σ : Corner D) (f : Vec D.n →ₗ[ℝ] ℝ)
    (halign : ∀ t j, cornerCoord D.rho (σ (finProdFinEquiv (t, j))) * f (prefixNoiseColumn D t j) =
      D.rho * |f (prefixNoiseColumn D t j)|) :
    defect D (D.observedDeviation (cornerNoise D σ)) f = 0 :=
  corner_defect_zero D σ f halign

/-- Helper lemma transporting any adaptive level with zero repair shift under alignment. -/
lemma aligned_level_transport (D : Data) {m k : ℕ} (P : FixedRecourseARO D.n m k)
    (Y : Vec D.n →ₗ[ℝ] Vec m) (σ : Corner D)
    (align : ∀ f : Vec D.n →ₗ[ℝ] ℝ, (f = P.c.comp Y ∨ ∃ i, f = residual D P Y i) →
      ∀ t j, cornerCoord D.rho (σ (finProdFinEquiv (t, j))) * f (prefixNoiseColumn D t j) =
        D.rho * |f (prefixNoiseColumn D t j)|)
    {η : ℝ} (hη : η ∈ aroLevels P D.Z) :
    η ∈ adrLevels P D.Z := by
  have h0 := transport_level D P Y (D.observedDeviation (cornerNoise D σ)) 0
    (fun i => by simp [aligned_corner_zero_defect D σ _ (align _ (.inr ⟨i, rfl⟩))]) hη
  simpa [aligned_corner_zero_defect D σ _ (align _ (.inl rfl))] using h0

/-- Target theorem matching Challenge.p5_zonotope_exactness for AroProofs.P5ZonotopeExactness. -/
theorem p5_zonotope_exactness : Challenge.p5_zonotope_exactness := by
  intro D m k P Y σ align
  apply Set.Subset.antisymm (static_subset_adr_subset_aro P D.Z).2
  intro η hη
  exact aligned_level_transport D P Y σ align hη

end Solution.P5Showcase
