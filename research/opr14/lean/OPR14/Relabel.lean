import OPR14.Exact
import OPR14.Flat

/-! Compatibility of the one-group reduction with the list model of P and A.
Relabeling preserves all thresholds, including on instances with equal costs. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset Buckets OPR14.Dual

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]

theorem single_map (I : Finset ι) (e : ι ↪ κ) (g C B : ℝ) (p : ℕ) (c D : κ → ℝ) :
    Single (I.map e) g C B p c D ↔ Single I g C B p (c ∘ e) (D ∘ e) := by
  constructor
  · rintro ⟨Y,hy,size,win⟩
    obtain ⟨S,hs,rfl⟩ := subset_map_iff.mp hy
    rw [card_map] at size
    refine ⟨S,hs,size,?_⟩
    intro δ box budget
    let α := Function.extend e δ (fun _ => 0)
    have agree (i) : α (e i) = δ i := e.injective.extend_apply _ _ _
    have box' (j) (hj : j ∈ I.map e) : 0 ≤ α j ∧ α j ≤ 1 := by
      obtain ⟨i,hi,rfl⟩ := mem_map.mp hj
      rw [agree]
      exact box i hi
    obtain ⟨Z,hz,ct,cost⟩ := win α box' (by simpa only [sum_map,agree] using budget)
    rw [← map_sdiff] at hz
    obtain ⟨T,ht,rfl⟩ := subset_map_iff.mp hz
    refine ⟨T,ht,by simpa only [card_map] using ct,?_⟩
    simpa only [card_map,sum_map,agree,Function.comp_apply] using cost
  · rintro ⟨S,hs,size,win⟩
    refine ⟨S.map e,map_subset_map.mpr hs,by rwa [card_map],?_⟩
    intro α box budget
    rw [sum_map] at budget
    obtain ⟨T,ht,ct,cost⟩ := win (α ∘ e)
      (fun i hi => box (e i) (mem_map.mpr ⟨i,hi,rfl⟩)) budget
    refine ⟨T.map e,by rw [← map_sdiff]; exact map_subset_map.mpr ht,
      by simpa only [card_map] using ct,?_⟩
    simpa only [card_map,sum_map,Function.comp_apply] using cost

namespace Buckets

def oneSet {u : Group} (S : Finset (Index u)) : Sets [u] :=
  fun j => Fin.cases (motive:=fun i : Fin 1 => Finset (Loc [u] i)) S (fun i => Fin.elim0 i) j

def oneVector {u : Group} (δ : Index u → ℝ) : Vector [u] :=
  fun j => Fin.cases (motive:=fun i : Fin 1 => Loc [u] i → ℝ) δ (fun i => Fin.elim0 i) j

theorem game_single (u : Group) (g C B : ℝ) (h : ∀ i : Index u, (u.items.get i).early = C) :
    Game [u] g B ↔ Single (univ : Finset (Index u)) g C B u.quota
      (fun i => (u.items.get i).nominal) (fun i => (u.items.get i).width) := by
  have sum_rule (f : Fin [u].length → ℝ) : ∑ j, f j = f 0 := Fin.sum_univ_one f
  have fees (S : Sets [u]) : fee [u] S = ((S 0).card:ℝ)*C := by
    unfold fee
    rw [sum_rule]
    have unit (Y : Finset (Index u)) : earlyCost u Y = (Y.card:ℝ)*C := by
      simp only [earlyCost,h,sum_const,nsmul_eq_mul]
    exact unit (S 0)
  have result (T : Sets [u]) (δ : Vector [u]) :
      replyCost [u] T (prices [u] δ) =
        ∑ i ∈ T 0, ((u.items.get i).nominal + (u.items.get i).width * δ 0 i) := by
    unfold replyCost
    rw [sum_rule]
    rfl
  constructor
  · rintro ⟨S,hs,win⟩
    have size : (S 0).card ≤ u.quota := hs 0
    refine ⟨S 0,subset_univ _,size,?_⟩
    intro δ box budget
    have admissible : oneVector (u:=u) δ ∈ Attack (Loc [u]) g := by
      refine ⟨?_,?_⟩
      · intro j
        have : j = 0 := @Subsingleton.elim (Fin 1) _ j 0
        subst j
        exact box
      · rw [sum_rule]
        exact budget
    obtain ⟨T,ht,cost⟩ := win _ admissible
    have ct : (T 0).card = u.quota - (S 0).card := (ht 0).2
    rw [fees,result] at cost
    exact ⟨T 0,(ht 0).1,(congrArg ((S 0).card + ·) ct).trans (Nat.add_sub_of_le size),cost⟩
  · rintro ⟨S,_,size,win⟩
    refine ⟨oneSet (u:=u) S,?_,?_⟩
    · intro j
      have : j = 0 := @Subsingleton.elim (Fin 1) _ j 0
      subst j
      exact size
    intro δ hδ
    obtain ⟨box,budget⟩ := hδ
    rw [sum_rule] at budget
    obtain ⟨T,ht,ct,cost⟩ := win (δ 0) (box 0) budget
    refine ⟨oneSet (u:=u) T,?_,?_⟩
    · intro j
      have : j = 0 := @Subsingleton.elim (Fin 1) _ j 0
      subst j
      change T ⊆ univ \ S ∧ T.card = u.quota - S.card
      exact ⟨ht,by omega⟩
    rw [fees,result]
    exact cost

def listGroup (I : Finset ι) (p C : ℕ) (c D : ι → ℕ) : Group :=
  let costs := fun i : ι =>
    Item.mk C (c i) (D i) (Nat.cast_nonneg _) (Nat.cast_nonneg _) (Nat.cast_nonneg _)
  ⟨List.ofFn (fun i : Fin I.card => costs (I.equivFin.symm i)),p⟩

theorem group_of_single (I : Finset ι) (p C : ℕ) (c D : ι → ℕ) :
    let u := listGroup I p C c D
    ∃ e : Index u ↪ ι, u.quota = p ∧ u.items.length = I.card ∧
      univ.map e = I ∧
      (∀ i : Index u, (u.items.get i).early = C ∧
        (u.items.get i).nominal = c (e i) ∧ (u.items.get i).width = D (e i)) ∧
      ∀ g B : ℝ, Single I g C B p (fun i => c i) (fun i => D i) ↔ Game [u] g B := by
  intro u
  let costs := fun i : ι =>
    Item.mk C (c i) (D i) (Nat.cast_nonneg _) (Nat.cast_nonneg _) (Nat.cast_nonneg _)
  let enumerate := fun i : Fin I.card => costs (I.equivFin.symm i)
  have len : u.items.length = I.card := List.length_ofFn
  let f : Index u ≃ I := (finCongr len).trans I.equivFin.symm
  let e : Index u ↪ ι := f.toEmbedding.trans (Function.Embedding.subtype (· ∈ I))
  have onto : univ.map e = I := by
    unfold e
    rw [← map_map,map_univ_equiv,← attach_eq_univ,attach_map_val]
  have row (i : Index u) : u.items.get i = costs (e i) := by
    change (List.ofFn enumerate).get i = _
    erw [List.get_ofFn]
    rfl
  refine ⟨e,rfl,len,onto,fun i => by rw [row]; exact ⟨rfl,rfl,rfl⟩,?_⟩
  intro g B
  have rel := single_map univ e g C B p (fun i => (c i:ℝ)) (fun i => (D i:ℝ))
  rw [onto] at rel
  refine rel.trans (Iff.trans ?_ (game_single u g C B (fun i => by rw [row])).symm)
  apply single_congr
  intro i _
  rw [row]
  exact ⟨rfl,rfl⟩

end Buckets
end
end OPR14
