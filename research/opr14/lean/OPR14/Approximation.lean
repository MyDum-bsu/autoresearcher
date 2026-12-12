import OPR14.Static

/-! The full approximation inequality in the price formulation, including
the initial incumbent, the zero cases and the precise search depth. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

def depth (n : ℕ) := if n ≤ 1 then 0 else (n-1).log2 + 1

theorem depth_suffices (n : ℕ) : n ≤ 2^depth n := by
  unfold depth
  split
  · simpa
  · have h := Nat.lt_log2_self (n:=n-1)
    omega

/-- Returned bounds are either the initial cap or a successful trial.
The implementation only computes candidates that can strictly improve it. -/
def candidates (us : List Group) (g ε U : ℝ) : Finset ℝ :=
  if g = 0 ∨ U = 0 then {U}
  else insert U ((trials us g ε U (depth (count us))).image (bound us g ε U))

def Achieves (us : List Group) (g B : ℝ) : Prop :=
  ∃ θ ≥ (0 : ℝ), ∃ z, Certificate θ us z ∧ g*θ+z ≤ B

variable {us : List Group} {g U ε B : ℝ}

theorem Achieves.nonneg (hg : 0 ≤ g) (sol : Achieves us g B) : 0 ≤ B := by
  obtain ⟨θ,ht,z,cert,le⟩ := sol
  exact (add_nonneg (mul_nonneg hg ht) cert.nonneg).trans le

theorem incumbent_mem (us : List Group) (g ε U : ℝ) : U ∈ candidates us g ε U := by
  unfold candidates
  split <;> simp

theorem candidate_feasible (hg : 0 ≤ g) (he : 0 < ε) (init : Static g us U)
    (hb : B ∈ candidates us g ε U) : Achieves us g B := by
  have good : Achieves us g U := init.attain hg
  unfold candidates at hb
  split at hb
  · rwa [mem_singleton.mp hb]
  · rename_i h
    rcases mem_insert.mp hb with rfl | other
    · exact good
    obtain ⟨x,hx,eq⟩ := mem_image.mp other
    have pos : 0 < g := lt_of_le_of_ne hg (Ne.symm fun h0 => h (Or.inl h0))
    have posU : 0 < U :=
      lt_of_le_of_ne (good.nonneg hg) (Ne.symm fun h0 => h (Or.inr h0))
    have hu : 0 < unitAt us ε U x.1 := step_pos _ he (by positivity)
    rw [← eq]
    exact ⟨_,score_feasible (us:=us) (k:=x.2) (K:=cap (count us) ε) pos hu (mem_filter.mp hx).2⟩

theorem approximation (hg : 0 ≤ g) (he : 0 < ε) (init : Static g us U)
    (size : 1 ≤ count us) :
    ∃ A ∈ candidates us g ε U, (∀ b ∈ candidates us g ε U, A ≤ b) ∧
      Achieves us g A ∧ ∀ B, Achieves us g B → A ≤ (1+ε)*B := by
  obtain ⟨A,hA,least⟩ := (candidates us g ε U).exists_min_image id
    ⟨_,incumbent_mem us g ε U⟩
  refine ⟨A,hA,least,candidate_feasible hg he init hA,?_⟩
  intro B hB
  have pos := hB.nonneg hg
  have au : A ≤ U := least _ (incumbent_mem us g ε U)
  have bb := le_mul_of_one_le_left pos (show 1 ≤ 1+ε by linarith)
  obtain ⟨θ,ht,z,cert,le⟩ := hB
  by_cases hit : U ≤ B
  · exact au.trans (hit.trans bb)
  have hU : 0 < U := pos.trans_lt (lt_of_not_ge hit)
  rcases hg.eq_or_lt with rfl|hp
  · have lo := init.lower le_rfl (le_refl 1) ht cert
    linarith
  have hn : 1 ≤ (count us:ℝ) := by exact_mod_cast size
  have high : U ≤ count us*(g*θ+z) := by linarith [init.lower hg hn ht cert]
  obtain ⟨x,hx,_,_,val⟩ := scheme hp ht he hU cert (le.trans (le_of_not_ge hit))
    high (depth_suffices _)
  have mem : bound us g ε U x ∈ candidates us g ε U := by
    rw [candidates,ite_eq_right (not_or.mpr ⟨hp.ne',hU.ne'⟩)]
    exact mem_insert_of_mem (mem_image_of_mem _ hx)
  exact (least _ mem).trans (val.trans (mul_le_mul_of_nonneg_left le (by positivity)))

end
end OPR14.Buckets
