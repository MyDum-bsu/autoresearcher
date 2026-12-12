import OPR14.Options
import OPR14.Game

/-! Assemble the local knot minimizers for all groups without
multiplying the sets of early options. Only the scalar price is shared. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset OPR14.Buckets

def menu (us : List Group) (a : ℝ) := fun j : Fin us.length => options (us.get j) a
def knots (us : List Group) (a b : ℝ) := grid univ (menu us a) a b

def widths (us : List Group) : Finset ℝ :=
  insert 0 (univ.biUnion fun j : Fin us.length => univ.image (width (us.get j)))

def cells (us : List Group) : Finset (ℝ × ℝ) := by
  classical
  let W := widths us
  exact (W ×ˢ W).filter fun p => p.1 ≤ p.2 ∧ ∀ x ∈ W, ¬(p.1 < x ∧ x < p.2)

variable {us : List Group} {a b θ z : ℝ} {p : ℝ × ℝ}

theorem width_in (us : List Group) (j : Fin us.length) (i : Loc us j) :
    width (us.get j) i ∈ widths us :=
  mem_insert_of_mem (mem_biUnion.mpr ⟨j,mem_univ _,mem_image_of_mem _ (mem_univ i)⟩)

theorem widths_nonneg (h : a ∈ widths us) : 0 ≤ a := by
  rcases mem_insert.mp h with rfl|other
  · exact le_rfl
  obtain ⟨j,_,hi⟩ := mem_biUnion.mp other
  obtain ⟨i,_,rfl⟩ := mem_image.mp hi
  exact Item.width_nonneg _

theorem widths_count (us : List Group) : (widths us).card ≤ count us + 1 := by
  rw [count_sum]
  apply (card_insert_le _ _).trans
  refine Nat.add_le_add_right (card_biUnion_le.trans ?_) _
  exact sum_le_sum fun j _ => card_image_le.trans (by simp [Index])

theorem cell_mem :
    p ∈ cells us ↔ p.1 ∈ widths us ∧ p.2 ∈ widths us ∧ p.1 ≤ p.2 ∧
      ∀ x ∈ widths us, ¬(p.1 < x ∧ x < p.2) := by
  classical
  simp only [cells,mem_filter,mem_product,and_assoc]

theorem origin (us : List Group) : (0,0) ∈ cells us := by
  have hw : (0:ℝ) ∈ widths us := mem_insert_self _ _
  exact cell_mem.mpr ⟨hw,hw,le_rfl,fun x _ h => h.1.not_ge h.2.le⟩

theorem cell_stratum (h : p ∈ cells us) (j : Fin us.length) :
    Stratum (width (us.get j)) p.1 p.2 := by
  obtain ⟨lo,_,_,no⟩ := cell_mem.mp h
  refine ⟨widths_nonneg lo,?_⟩
  intro i
  have hi := width_in us j i
  refine ⟨widths_nonneg hi,?_⟩
  exact or_iff_not_imp_left.mpr fun lt => le_of_not_gt fun gt => no _ hi ⟨lt_of_not_ge lt,gt⟩

theorem cells_count (us : List Group) : (cells us).card ≤ (count us + 1)^2 := by
  classical
  unfold cells
  refine card_filter_le _ _ |>.trans ?_
  rw [card_product,sq]
  exact Nat.mul_le_mul (widths_count _) (widths_count _)

theorem knots_count (us : List Group) (a b : ℝ) :
    (knots us a b).card ≤ (∑ j : Fin us.length,
      (∑ s ∈ range ((us.get j).quota+1), (us.get j).items.length.choose s) *
        (2*(us.get j).items.length)) + 2 := by
  classical
  unfold knots grid
  refine (card_insert_le _ _).trans (Nat.add_le_add_right
    ((card_insert_le _ _).trans (Nat.add_le_add_right ?_ _)) _)
  refine (card_filter_le _ _).trans (card_biUnion_le.trans ?_)
  refine sum_le_sum fun j _ => card_biUnion_le.trans ?_
  calc
    _ ≤ ∑ _ ∈ menu us a j, 2*(us.get j).items.length :=
      sum_le_sum fun _ ho => option_size ho
    _ ≤ _ := by
      rw [sum_const,smul_eq_mul]
      exact Nat.mul_le_mul_right _ (option_count _ _)

theorem cap_certificate (h : Certificate θ us z) (hθ : a ≤ θ)
    (top : ∀ t ∈ widths us, t ≤ a) : Certificate a us z := by
  obtain ⟨f,hf,hz⟩ := h.to_vector
  rw [← hz]
  refine Certificate.of_vector a us f fun j => ?_
  obtain ⟨x,hx,hm,hc⟩ := (hf j).to_vector
  have sat (i : Loc us j) (t : ℝ) (ht : a ≤ t) :
      (x i).cost ((us.get j).items.get i) t =
        (x i).cost ((us.get j).items.get i) a := by
    have hw := top _ (width_in us j i)
    have one := (hx i).2
    have nonneg := (us.get j).items.get i |>.width_nonneg
    cases e : x i with
    | buy => rfl
    | late y =>
      rw [e] at one
      change y ≤ 1 at one
      have lim := (mul_le_of_le_one_right nonneg one).trans hw
      simp only [Choice.cost,lateCost,max_eq_left (sub_nonpos.mpr lim),
        max_eq_left (sub_nonpos.mpr (lim.trans ht))]
  have cost := sum_congr (s₁:=univ) rfl (fun i _ => sat i θ hθ)
  rw [hc] at cost
  have pack := Packed.of_vector a (us.get j).items x hx
  rwa [hm,← cost] at pack

theorem locate (h : Certificate θ us z) (ht : 0 ≤ θ) :
    ∃ p ∈ cells us, ∃ x, p.1 ≤ x ∧ x ≤ p.2 ∧ x ≤ θ ∧ Certificate x us z := by
  have hw : (0:ℝ) ∈ widths us := mem_insert_self _ _
  obtain ⟨u,hu,top⟩ := (widths us).exists_max_image id ⟨_,hw⟩
  rcases le_total θ u with lt|gt
  · obtain ⟨l,hl,b,hb,_,le,_,no,t,hunit,eq⟩ := bracket hw hu ⟨ht,lt⟩
    have between : l ≤ θ ∧ θ ≤ b := eq.symm ▸ mix_mem hunit le
    exact ⟨(l,b),cell_mem.mpr ⟨hl,hb,le,no⟩,θ,between.1,between.2,le_rfl,h⟩
  · exact ⟨(u,u),cell_mem.mpr ⟨hu,hu,le_rfl,fun _ _ h' => h'.1.not_ge h'.2.le⟩,
      u,le_rfl,le_rfl,gt,cap_certificate h gt top⟩

end
end OPR14.Scan
