import OPR14.Stride
import OPR14.Estimate

/-! The fast scheme with the clipped scan, a feasible incumbent, an
early return at a certified tolerance and the zero cases. -/
set_option autoImplicit false
namespace OPR14.Fast
noncomputable section
open Finset OPR14.Buckets OPR14.Relax

def outcomes (us : List Group) (g ε L I : ℝ) : Finset ℝ :=
  if g = 0 ∨ I ≤ (1+ε)*L then {I} else insert I (menu us g ε L)

variable {us : List Group} {g ε : ℝ}

/-- Every feasible initial incumbent no greater than the static bound
is admissible, including one obtained by a sweep of common thresholds. -/
theorem accelerated (ok : WellFormed us) (size : 1 ≤ count us) (hg : 0 ≤ g) (he : 0 < ε) :
    ∃ L U, Estimate us g L ∧ Static g us U ∧ ∀ I, Game us g I → I ≤ U →
      ∃ A ∈ outcomes us g ε L I,
      (∀ a ∈ outcomes us g ε L I, A ≤ a) ∧ Game us g A ∧
      ∀ B, Game us g B → A ≤ (1+ε)*B := by
  obtain ⟨L,est⟩ := estimate_exists ok hg
  obtain ⟨U,init⟩ := static_exists g ok
  refine ⟨L,U,est,init,?_⟩
  intro I good safe
  have low (B) (hb : Game us g B) : L ≤ B := est.2.2 _ (of_game hg hb)
  unfold outcomes
  split
  · rename_i stop
    refine ⟨I,mem_singleton_self _,fun a ha => (mem_singleton.mp ha).ge,good,?_⟩
    intro B hb
    rcases stop with zero|pass
    · subst g
      obtain ⟨t,ht,z,cert,le⟩ := achieve_of_game le_rfl hb
      have lb := init.lower le_rfl (le_refl 1) ht cert
      have nn := (achieve_of_game le_rfl hb).nonneg le_rfl
      linarith [mul_nonneg he.le nn]
    · exact pass.trans (mul_le_mul_of_nonneg_left (low B hb) (by positivity))
  · rename_i run
    have pos : 0 < g := lt_of_le_of_ne hg (Ne.symm fun h => run (Or.inl h))
    have hl : 0 < L := by
      obtain ⟨t,ht,z,cert,le⟩ := achieve_of_game hg (twice est.2.1)
      have nn := (achieve_of_game hg (twice est.2.1)).nonneg hg
      have hn : 1 ≤ (count us:ℝ) := by exact_mod_cast size
      have bound := init.lower hg hn ht cert
      by_contra! bad
      have zero : L = 0 := by linarith
      rw [zero,mul_zero] at le
      have key := mul_le_mul_of_nonneg_left le (Nat.cast_nonneg (count us))
      apply run
      right
      rw [zero,mul_zero]
      linarith
    obtain ⟨w,hw,_,_,ratio⟩ := positive size pos he hl est.2.1 est.2.2
    obtain ⟨A,ha,minimal⟩ := (insert I (menu us g ε L)).exists_min_image id
      ⟨I,mem_insert_self _ _⟩
    refine ⟨A,ha,minimal,?_,fun B hb =>
      (show A ≤ w from minimal w (mem_insert_of_mem hw)).trans (ratio B hb)⟩
    rcases mem_insert.mp ha with h|h
    · rwa [h]
    · exact feasible size pos he hl h

end
end OPR14.Fast
