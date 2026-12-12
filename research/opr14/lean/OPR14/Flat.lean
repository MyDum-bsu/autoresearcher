import OPR14.Hardness
import Mathlib.Data.Finset.Sum

/-! Remove the distinction between labels used in the proof of H.
There is one ground set and an integer threshold. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ] {O S : Finset ι} {A Q : Finset κ}

def Single (I : Finset ι) (g C B : ℝ) (p : ℕ) (c D : ι → ℝ) : Prop :=
  ∃ S ⊆ I, S.card ≤ p ∧
    ∀ δ : ι → ℝ, (∀ i ∈ I, 0 ≤ δ i ∧ δ i ≤ 1) → ∑ i ∈ I, δ i ≤ g →
      ∃ T ⊆ I \ S, S.card + T.card = p ∧
        (S.card:ℝ)*C + ∑ i ∈ T, (c i + D i * δ i) ≤ B

omit [DecidableEq ι] [DecidableEq κ] in
theorem split_set {Y : Finset (ι ⊕ κ)} (h : Y ⊆ O.disjSum A) :
    ∃ S ⊆ O, ∃ Q ⊆ A, S.disjSum Q = Y :=
  ⟨Y.toLeft,fun _ hi => inl_mem_disjSum.mp (h (by simpa using hi)),
   Y.toRight,fun _ hi => inr_mem_disjSum.mp (h (by simpa using hi)),toLeft_disjSum_toRight⟩

theorem remove_joined (O S : Finset ι) (A Q : Finset κ) :
    (O.disjSum A) \ (S.disjSum Q) = (O \ S).disjSum (A \ Q) := by
  ext x
  cases x <;> simp

theorem wins_single (O : Finset ι) (A : Finset κ) (g C B : ℝ) (p : ℕ)
    (c D : ι → ℝ) (b e : κ → ℝ) :
    Wins O A g C B p c D b e ↔
      Single (O.disjSum A) g C B p (Sum.elim c b) (Sum.elim D e) := by
  constructor
  · rintro ⟨S,hs,Q,hq,size,win⟩
    refine ⟨_,disjSum_mono hs hq,by rwa [card_disjSum],?_⟩
    intro δ box bud
    rw [sum_disjSum] at bud
    obtain ⟨T,U,ht,hu,ct,cost⟩ := win (fun i => δ (.inl i)) (fun j => δ (.inr j))
      ⟨fun i hi => box _ (inl_mem_disjSum.mpr hi),
        fun j hj => box _ (inr_mem_disjSum.mpr hj),bud⟩
    rw [remove_joined]
    refine ⟨_,disjSum_mono ht hu,by rw [card_disjSum,card_disjSum];omega,?_⟩
    rw [card_disjSum,Nat.cast_add,sum_disjSum,← add_assoc]
    exact cost
  · rintro ⟨Y,hy,size,win⟩
    obtain ⟨S,hs,Q,hq,rfl⟩ := split_set hy
    rw [card_disjSum] at size
    refine ⟨S,hs,Q,hq,size,?_⟩
    rintro δ α ⟨box,box',bud⟩
    have joined : Box (O.disjSum A) (Sum.elim δ α) := by
      rintro (i|j) hi
      · exact box i (inl_mem_disjSum.mp hi)
      · exact box' j (inr_mem_disjSum.mp hi)
    obtain ⟨Z,hz,ct,cost⟩ := win (Sum.elim δ α) joined (by rw [sum_disjSum]; exact bud)
    rw [remove_joined] at hz
    obtain ⟨T,ht,U,hu,rfl⟩ := split_set hz
    rw [card_disjSum,card_disjSum] at ct
    rw [card_disjSum,Nat.cast_add,sum_disjSum,← add_assoc] at cost
    exact ⟨T,U,ht,hu,by omega,cost⟩

theorem single_congr {I : Finset ι} {c D c' D' : ι → ℝ} {g C B : ℝ} {p : ℕ}
    (he : ∀ i ∈ I, c i = c' i ∧ D i = D' i) :
    Single I g C B p c D ↔ Single I g C B p c' D' := by
  have eq (S : Finset ι) (T : Finset ι) (ht : T ⊆ I \ S) (δ : ι → ℝ) :
      (∑ i ∈ T, (c i + D i*δ i)) = ∑ i ∈ T, (c' i + D' i*δ i) := by
    refine sum_congr rfl fun i hi => ?_
    obtain ⟨a,b⟩ := he i (mem_sdiff.mp (ht hi)).1
    rw [a,b]
  constructor
  · rintro ⟨S,hs,le,win⟩
    refine ⟨S,hs,le,?_⟩
    intro δ box sum
    obtain ⟨T,ht,ct,cost⟩ := win δ box sum
    exact ⟨T,ht,ct,by rwa [← eq S T ht δ]⟩
  · rintro ⟨S,hs,le,win⟩
    refine ⟨S,hs,le,?_⟩
    intro δ box sum
    obtain ⟨T,ht,ct,cost⟩ := win δ box sum
    exact ⟨T,ht,ct,by rwa [eq S T ht δ]⟩

namespace Encoding
open Code

/-- One binary early set, one relative budget and one adaptive subset.
All numerical inputs other than the fixed budget are explicitly natural.
Each bound is a polynomial in the larger of the two X3C cardinalities for
fixed a and b. -/
theorem integer_reduction (X : X3C ι κ)
    {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    ∃ (I : Finset (Tag ι κ ⊕ ℕ)) (p C B : ℕ) (c D : (Tag ι κ ⊕ ℕ) → ℕ),
      1 ≤ p ∧ p ≤ I.card ∧ I.card ≤ itemBound X.u + a ∧
      0 < C ∧ C ≤ maxLevel X.u b ∧ B ≤ maxThreshold X.u a b ∧
      (∀ i ∈ I, c i ≤ maxLevel X.u b ∧ 0 < D i ∧ D i ≤ maxScale X.u b*denBound X.u) ∧
      ((∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1) ↔
        ∃ S ⊆ I, S.card ≤ p ∧
          ∀ δ : (Tag ι κ ⊕ ℕ) → ℝ, (∀ i ∈ I, 0 ≤ δ i ∧ δ i ≤ 1) →
            ∑ i ∈ I, δ i ≤ (a:ℝ)/b →
            ∃ T ⊆ I \ S, S.card + T.card = p ∧
              (S.card:ℝ)*C + ∑ i ∈ T, ((c i:ℝ) + D i * δ i) ≤ B) := by
  obtain ⟨w⟩ := code_exists X
  obtain ⟨h1,h2,h3⟩ := w.well_sized ha hb
  obtain ⟨hc,hc',castC⟩ := w.common_cost hb
  obtain ⟨hm,hm'⟩ := w.scale_range hb
  choose! c D _ cheap pos cap nom wid using fun i (hi : i ∈ w.items) => w.local_cost hb hi
  let I := w.items.disjSum (anchors a b)
  let p := w.demand + (anchors a b).card
  let costs := Sum.elim c (fun _ : ℕ => 0)
  let widths := Sum.elim D (fun _ : ℕ => w.scale b)
  refine ⟨I,p,w.level b-1,w.threshold a b,costs,widths,h1,
    by unfold I; rwa [card_disjSum],by unfold I; rwa [card_disjSum],
    hc,hc',w.threshold_bound _ hb,?_,?_⟩
  · rintro (i|j) hi
    · have hi' := inl_mem_disjSum.mp hi
      exact ⟨cheap i hi',pos i hi',cap i hi'⟩
    · have hp : 0 < denBound X.u := by unfold denBound;omega
      exact ⟨Nat.zero_le _,hm,hm'.trans (Nat.le_mul_of_pos_right _ hp)⟩
  · have source : (∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1) ↔
        Cover X.V X.E X.inc := by
      have aux (Y : Finset κ) (hy : Y ⊆ X.E) (j : ι) :
          Y.filter (fun e => j ∈ X.triple e) = Y ∩ X.inc j := by
        ext e
        simp only [mem_filter,mem_inter,X3C.inc]
        exact ⟨fun h => ⟨h.1,hy h.1,h.2⟩,fun h => ⟨h.1,h.2.2⟩⟩
      constructor
      · rintro ⟨Y,hy,hit⟩
        exact ⟨Y,hy,fun j hj => by rw [← aux Y hy j]; exact hit j hj⟩
      · rintro ⟨Y,hy,hit⟩
        exact ⟨Y,hy,fun j hj => by rw [aux Y hy j]; exact hit j hj⟩
    change _ ↔ Single I ((a:ℝ)/b) ((w.level b-1:ℕ):ℝ) (w.threshold a b) p
      (fun i => costs i) (fun i => widths i)
    rw [source,← w.correct ha hb,castC,w.threshold_cast ha hb,decision,Reduction,wins_single]
    apply single_congr
    rintro (i|j) hi
    · have hi' := inl_mem_disjSum.mp hi
      exact ⟨(nom i hi').symm,(wid i hi').symm⟩
    · simp [costs,widths]

end Encoding
end
end OPR14
