import Mathlib.Basic.Real.Basic
import Mathlib.Data.Fintype.Card
import Mathlib.Order.Monotone.Basic
import Mathlib.Order.WithBot

/-! Exact finite column-and-constraint generation after projecting out local
variables. X is the type of shared feasible decisions. A cost of ⊤ denotes an
infeasible local problem. No convexity or solver correctness is inferred. -/
namespace ThesisProofs.Generation
noncomputable section
variable {E X : Type} [Fintype E] [DecidableEq E]

/-- An exact trace can be extended beyond the first stop by continuing to
solve the same projected problems. Ties in either oracle are arbitrary. -/
structure Trace (Q : X → E → WithTop ℝ) (ell : ℝ) where
  active : ℕ → Finset E
  x : ℕ → X
  lower : ℕ → ℝ
  worst : ℕ → E
  start : active 0 = ∅
  advance : ∀ k, active (k+1) = insert (worst k) (active k)
  bound : ∀ k, ell ≤ lower k
  feasible : ∀ k, ∀ e ∈ active k, Q (x k) e ≤ (lower k : WithTop ℝ)
  least : ∀ k p (b : ℝ), ell ≤ b →
    (∀ e ∈ active k, Q p e ≤ (b : WithTop ℝ)) → lower k ≤ b
  separation : ∀ k e, Q (x k) e ≤ Q (x k) (worst k)

variable {Q : X → E → WithTop ℝ} {ell : ℝ}

def Trace.upper (t : Trace Q ell) : ℕ → WithTop ℝ
  | 0 => Q (t.x 0) (t.worst 0)
  | k+1 => min (t.upper k) (Q (t.x (k+1)) (t.worst (k+1)))

def full (Q : X → E → WithTop ℝ) : Set (WithTop ℝ) :=
  {b | ∃ p, ∀ e, Q p e ≤ b}

omit [Fintype E] in
private theorem Trace.witness (t : Trace Q ell) (k : ℕ) : t.upper k ∈ full Q := by
  induction k with
  | zero => exact ⟨t.x 0, t.separation 0⟩
  | succ k ih =>
    rw [Trace.upper, min_def]
    split
    · exact ih
    · exact ⟨t.x (k+1), t.separation (k+1)⟩

/-- All bounds are valid. At a finite upper bound the trace has a feasible
shared decision. The iteration index counts additions, starting from zero. -/
theorem finite_convergence (t : Trace Q ell) (v : ℝ)
    (hl : ell ≤ v) (hv : IsLeast (full Q) (v : WithTop ℝ)) :
    Monotone t.lower ∧ Antitone t.upper ∧
    (∀ k, t.lower k ≤ v ∧ (v : WithTop ℝ) ≤ t.upper k ∧ t.upper k ∈ full Q) ∧
    ∃ k ≤ Fintype.card E, t.upper k = (t.lower k : WithTop ℝ) := by
  have lo (k : ℕ) : t.lower k ≤ v := by
    obtain ⟨p, hp⟩ := hv.1
    exact t.least k p v hl (fun e _ => hp e)
  have up (k : ℕ) : (v : WithTop ℝ) ≤ t.upper k := hv.2 (t.witness k)
  refine ⟨?_, ?_, fun k => ⟨lo k, up k, t.witness k⟩, ?_⟩
  · apply monotone_nat_of_le_succ
    intro k
    apply t.least k (t.x (k+1)) _ (t.bound (k+1))
    intro e he
    exact t.feasible (k+1) e (by rw [t.advance]; exact Finset.mem_insert_of_mem he)
  · apply antitone_nat_of_succ_le
    intro k
    rw [Trace.upper]
    exact min_le_left _ _
  · have done (k : ℕ) (h : t.worst k ∈ t.active k) :
        t.upper k = (t.lower k : WithTop ℝ) := by
      have hnow : t.upper k ≤ Q (t.x k) (t.worst k) := by
        cases k with
        | zero => exact le_rfl
        | succ k => rw [Trace.upper]; exact min_le_right _ _
      exact le_antisymm (hnow.trans (t.feasible k _ h))
        ((WithTop.coe_le_coe.mpr (lo k)).trans (up k))
    by_contra h
    have grows : ∀ k ≤ Fintype.card E + 1, (t.active k).card = k := by
      intro k
      induction k with
      | zero => intro _; simp [t.start]
      | succ k ih =>
        intro hk
        have fresh : t.worst k ∉ t.active k :=
          fun hm => h ⟨k, by omega, done k hm⟩
        rw [t.advance, Finset.card_insert_of_notMem fresh, ih (by omega)]
    have limit := Finset.card_le_univ (t.active (Fintype.card E + 1))
    rw [grows _ le_rfl] at limit
    omega

end
end ThesisProofs.Generation
