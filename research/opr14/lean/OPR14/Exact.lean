import OPR14.Intervals

/-! The full finite search result for the list-of-groups binary game. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset OPR14.Buckets

def Winner (us : List Group) (g : ℝ) (p : ℝ × ℝ) (A : ℝ) : Prop :=
  ∃ x ∈ knots us p.1 p.2, ∃ σ : Fin us.length → OptionData,
    (∀ j, σ j ∈ menu us p.1 j ∧ ∀ o ∈ menu us p.1 j, (σ j).cost x ≤ o.cost x) ∧
    A = value univ g x σ ∧ Achieves us g A ∧
    ∀ θ z : ℝ, p.1 ≤ θ → θ ≤ p.2 → Certificate θ us z → A ≤ g*θ+z

variable {us : List Group} {p : ℝ × ℝ} {g : ℝ}

theorem on_cell (g : ℝ) (ok : WellFormed us) (h : p ∈ cells us) :
    ∃ A, Winner us g p A := by
  have valid (j) (_ : j ∈ (univ : Finset (Fin us.length))) (o) (ho : o ∈ menu us p.1 j) :
      o.Valid p.1 p.2 := option_valid ho (ok.get j) (cell_stratum h j)
  have le := (cell_mem.mp h).2.2.1
  obtain ⟨x,hx,σ,opt,least⟩ := exact_scan (G:=univ) (opts:=menu us p.1)
    g le (fun j => options_nonempty _ _) valid
  obtain ⟨lo,hi⟩ := grid_range le hx
  refine ⟨_,x,hx,σ,fun j => ⟨(opt j (mem_univ j)).1,(opt j (mem_univ j)).2.2⟩,rfl,?_,?_⟩
  · have tmp (j) := early_decode (cell_stratum h j) lo hi
      (opt j (mem_univ j)).1 (opt j (mem_univ j)).2.1
    choose w hw pack using tmp
    have pos : 0 ≤ x := (widths_nonneg (cell_mem.mp h).1).trans lo
    exact ⟨x,pos,_,Certificate.of_vector x us w pack,
      add_le_add le_rfl (sum_le_sum fun j _ => hw j)⟩
  · intro θ z hθ hθ' cert
    obtain ⟨cost,pack,hz⟩ := cert.to_vector
    choose τ mem w fill eq using fun j => early_encode (cell_stratum h j) hθ hθ' (pack j)
    have lb := least θ hθ hθ' τ (fun j _ => mem j) w (fun j _ => fill j)
    rwa [sum_congr (s₁:=univ) rfl (fun j _ => eq j),hz] at lb

/-- A witnessed optimal early policy and a threshold that no binary policy
can improve upon. Each cell and each group is optimized independently.
The binomial, cut and cell counts are in Options and Intervals. -/
theorem game_exact (ok : WellFormed us) (hg : 0 ≤ g) :
    ∃ p ∈ cells us, ∃ A, Winner us g p A ∧ Game us g A ∧
      ∀ B : ℝ, Game us g B → A ≤ B := by
  classical
  choose! best winner using fun p (h : p ∈ cells us) => on_cell g ok h
  obtain ⟨p,hp,least⟩ := (cells us).exists_min_image best ⟨_,origin us⟩
  have found := winner p hp
  obtain ⟨_,_,_,_,_,good,_⟩ := found
  refine ⟨p,hp,_,winner p hp,game_of_achieve good,?_⟩
  intro B sol
  obtain ⟨θ,ht,z,cert,le⟩ := achieve_of_game hg sol
  obtain ⟨r,hr,t,lo,hi,cap,pack⟩ := locate cert ht
  obtain ⟨_,_,_,_,_,_,h⟩ := winner r hr
  exact (least r hr).trans ((h t z lo hi pack).trans
    ((add_le_add (mul_le_mul_of_nonneg_left cap hg) le_rfl).trans le))

end
end OPR14.Scan
