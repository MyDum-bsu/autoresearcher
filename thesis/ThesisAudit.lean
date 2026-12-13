import AroProofs.Inventory
import ThesisProofs.Separation
import ThesisProofs.Memory
import ThesisProofs.Ring
import ThesisProofs.Generation
import ThesisProofs.Supply
import ThesisProofs.Budget

/-!
Local consequences for the manuscript, using the unchanged project model.
This file is compiled separately by audit_lean.py. The original inventory
continues to refer to the same 174 declarations.
-/

open BridgeFormalV2 BridgeFormalV2.Data BridgeFormalV2.Proofs
open AroProofs.BridgeF4VertexLP

namespace ThesisAudit

/-- F2 before projection. Both witnesses keep the supplied first block. -/
theorem fixed_state_iff_aro (D : Data) (a : D.ControlBlock D.r) (η : ℝ) :
    (∃ π : D.StatePolicy a, D.SourceBound a π η) ↔
    (∃ y : D.DeviationPolicy, D.AROBound a y η) := by
  constructor
  · rintro ⟨π, hb⟩
    obtain ⟨y, hp⟩ := forward_policy D a π
    exact ⟨y, (hp.2.2.2 η).mp hb⟩
  · rintro ⟨y, hb⟩
    obtain ⟨π, hp⟩ := reverse_policy D a y
    exact ⟨π, (hp.2.2.2 η).mpr hb⟩

/-- F4 before projection. A table may contain different actions at duplicate images. -/
theorem fixed_state_iff_lp (D : Data) (a : D.ControlBlock D.r) (η : ℝ) :
    (∃ π : D.StatePolicy a, D.SourceBound a π η) ↔
    (∃ u : Corner D → D.ControlBlock D.q, VertexLPBound D a u η) := by
  rw [fixed_state_iff_aro]
  constructor
  · rintro ⟨y, h⟩
    have ht := (BridgeFormalV3.Proofs.exact_tightening D a y η).mp h
    exact ⟨fun σ => y.rule (D.observedDeviation (cornerNoise D σ)),
      fun σ => ht (D.observedDeviation (cornerNoise D σ))⟩
  · rintro ⟨u, hu⟩
    obtain ⟨y, _, hy⟩ := vertex_lp_to_aro D a u η hu
    exact ⟨y, hy⟩

/-- Opposite row slopes cannot both have a nonzero aligned generator. -/
theorem paired_slope (s t : ℝ) (hp : s * t = |t|) (hn : s * (-t) = |-t|) : t = 0 := by
  rw [abs_neg] at hn
  exact abs_eq_zero.mp (by linarith)

/-- Action and terminal pairs, for any linear suffix response C.
The generator g and the common sign s are arbitrary. -/
theorem paired_rows {n m k : ℕ} (Y : Vec n →ₗ[ℝ] Vec m)
    (A : Vec n →ₗ[ℝ] Vec n) (q : ℕ) (C : Vec m →ₗ[ℝ] Vec n)
    (H : Vec n →ₗ[ℝ] Vec k) (g : Vec n) (s : ℝ)
    (box : ∀ i, s * Y g i = |Y g i| ∧ s * (-(Y g i)) = |-(Y g i)|)
    (terminal : ∀ i, let z := H ((A ^ q) g + C (Y g)) i
      s * z = |z| ∧ s * (-z) = |-z|) :
    Y g = 0 ∧ H ((A ^ q) g) = 0 := by
  have hy : Y g = 0 := funext fun i => paired_slope s _ (box i).1 (box i).2
  refine ⟨hy, ?_⟩
  funext i
  have h := paired_slope s _ (terminal i).1 (terminal i).2
  simpa [hy] using h

end ThesisAudit

#print axioms ThesisAudit.fixed_state_iff_aro
#print axioms ThesisAudit.fixed_state_iff_lp
#print axioms ThesisAudit.paired_slope
#print axioms ThesisAudit.paired_rows
#print axioms ThesisProofs.Separation.exact_separation
#print axioms ThesisProofs.Memory.exact_memory
#print axioms ThesisProofs.Ring.exact_ring
#print axioms ThesisProofs.Generation.finite_convergence
#print axioms ThesisProofs.Supply.lag_intercept
#print axioms ThesisProofs.Supply.exact_affine_cost
#print axioms ThesisProofs.Budget.exact_lifted_cost
