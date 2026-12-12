import OPR14.Joint

/-! Regression control for the old existential statement of H.
The first proof chooses a singleton after learning the answer. The two
checks below it read the actual output formulas off the revised statements.
This file is a client of the library, outside the theorem inventory. -/
set_option autoImplicit false
namespace OPR14.Encoding
open Code Finset Buckets

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]

theorem singleton_answer (X : X3C ι κ) {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    ∃ (I : Finset (Tag ι κ ⊕ ℕ)) (p C B : ℕ) (c D : (Tag ι κ ⊕ ℕ) → ℕ),
      1 ≤ p ∧ p ≤ I.card ∧ I.card ≤ itemBound X.u + a ∧
      0 < C ∧ C ≤ maxLevel X.u b ∧ B ≤ maxThreshold X.u a b ∧
      (∀ i ∈ I, c i ≤ maxLevel X.u b ∧ 0 < D i ∧ D i ≤ maxScale X.u b*denBound X.u) ∧
      ((∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1) ↔
        Single I ((a:ℝ)/b) C B p (fun i => c i) (fun i => D i)) := by
  have hu : 0 < X.u := lt_of_lt_of_le (by have := X.size; omega) (le_max_left _ _)
  have count : 0 < itemBound X.u := by
    unfold itemBound primeBound multiplierBound tripleBound primeBound
    positivity
  have price : 0 < maxLevel X.u b := by unfold maxLevel; omega
  have level : 0 < maxThreshold X.u a b := by unfold maxThreshold; positivity
  have width : 0 < maxScale X.u b * denBound X.u := by
    unfold maxScale denBound
    positivity
  by_cases yes : ∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1
  · refine ⟨{Sum.inr 0},1,1,1,fun _ => 0,fun _ => 1,le_rfl,by simp,by simp; omega,
      Nat.one_pos,price,level,fun _ _ => ⟨Nat.zero_le _,Nat.one_pos,width⟩,?_,fun _ => yes⟩
    intro _
    exact ⟨{Sum.inr 0},subset_refl _,by simp,fun _ _ _ => ⟨∅,empty_subset _,by simp,by simp⟩⟩
  · refine ⟨{Sum.inr 0},1,1,0,fun _ => 1,fun _ => 1,le_rfl,by simp,by simp; omega,
      Nat.one_pos,price,Nat.zero_le _,fun _ _ => ⟨price,Nat.one_pos,width⟩,
      fun h => absurd h yes,?_⟩
    rintro ⟨S,_,_,win⟩
    obtain ⟨T,_,size,bill⟩ := win (fun _ => 0) (fun _ _ => ⟨le_rfl,zero_le_one⟩)
      (by simpa using (show (0:ℝ) ≤ (a:ℝ)/b by positivity))
    have : (S.card:ℝ) + T.card = 1 := by exact_mod_cast size
    simp at bill
    linarith

-- The supplied code suffices to compute the integer output.
def fromCode (X : X3C ι κ) (w : Code X) (a b : ℕ) := w.encode a b

-- Pin both public statements to the actual formulas, even if their
-- binders or their representation of the output are later refactored.
example (X : X3C ι κ) (w : Code X) {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    let I := w.items.disjSum (range (a ⌈/⌉ b))
    let p := w.demand + (range (a ⌈/⌉ b)).card
    let C := w.level b - 1
    let c := Sum.elim (fun i => w.level b - flagNat i * w.den i) (fun _ : ℕ => 0)
    let D := Sum.elim (fun i => w.scale b * w.den i) (fun _ : ℕ => w.scale b)
    let cover := ∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1
    1 < I.card ∧
      (cover ↔ Single I ((a:ℝ)/b) C (w.threshold a b) p (fun i => c i) (fun i => D i)) ∧
      (cover ↔ Game [listGroup I p C c D] ((a:ℝ)/b) (w.threshold a b)) := by
  intro I p C c D cover
  obtain ⟨_,_,_,_,_,_,_,flat⟩ := integer_reduction X w ha hb
  obtain ⟨_,_,_,_,_,_,_,_,_,_,_,opt,hit,_⟩ := joint X w ha hb
  exact ⟨w.one_lt_size ha hb,flat,hit.trans (opt _).symm⟩

end OPR14.Encoding
