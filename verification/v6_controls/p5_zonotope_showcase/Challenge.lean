import AroProofs.P5ZonotopeExactness

namespace Challenge

open BridgeFormalV2 BridgeFormalV2.Data
open AroProofs.BridgeF4VertexLP AroProofs.BridgeZonotopeEnvelope AroProofs.BridgeO1ADRExactness
open AroProofs.P5ZonotopeExactness

/-- Immutable target statement from AroProofs.P5ZonotopeExactness:
    simultaneous generator sign alignment makes global ADR exact for all adaptive levels. -/
def p5_zonotope_exactness : Prop :=
  ∀ (D : Data) {m k : ℕ} (P : FixedRecourseARO D.n m k)
    (Y : Vec D.n →ₗ[ℝ] Vec m) (σ : Corner D),
    (∀ f : Vec D.n →ₗ[ℝ] ℝ, (f = P.c.comp Y ∨ ∃ i, f = residual D P Y i) →
      ∀ t j, cornerCoord D.rho (σ (finProdFinEquiv (t, j))) * f (prefixNoiseColumn D t j) =
        D.rho * |f (prefixNoiseColumn D t j)|) →
    adrLevels P D.Z = aroLevels P D.Z

end Challenge
