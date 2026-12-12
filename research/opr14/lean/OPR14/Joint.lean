import OPR14.Relabel

/-! A common value for the exact and approximate algorithms, including on
the polynomially bounded integer instances produced from exact cover. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset Buckets Scan

theorem game_mono {us : List Group} {g A B : ℝ} (win : Game us g A) (h : A ≤ B) :
    Game us g B := by
  obtain ⟨S,hS,ok⟩ := win
  refine ⟨S,hS,?_⟩
  intro δ hδ
  obtain ⟨T,hT,hcost⟩ := ok δ hδ
  exact ⟨T,hT,hcost.trans h⟩

/-- The minimum of the exact scan bounds the DP answer from both sides,
with the same game and price-only observations on both sides. -/
theorem exact_and_approximate {us : List Group} {g : ℝ} (ok : WellFormed us)
    (size : 1 ≤ count us) (hg : 0 ≤ g) :
    ∃ cell ∈ cells us, ∃ V, Winner us g cell V ∧
      (∀ B, Game us g B ↔ V ≤ B) ∧
      ∀ ε : ℝ, 0 < ε → ∃ U, Static g us U ∧ ∃ A ∈ candidates us g ε U,
        (∀ b ∈ candidates us g ε U, A ≤ b) ∧ Game us g A ∧ V ≤ A ∧ A ≤ (1+ε)*V := by
  obtain ⟨cell,hc,V,hw,hv,least⟩ := game_exact ok hg
  refine ⟨cell,hc,V,hw,fun _ => ⟨least _,game_mono hv⟩,?_⟩
  intro ε he
  obtain ⟨U,hU,A,hA,best,sol,ratio⟩ := game_approximation ok size hg he
  exact ⟨U,hU,A,hA,best,sol,least A sol,ratio V hv⟩

namespace Encoding
open Code
variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]

/-- The very same integer game generated from X3C admits both guarantees.
The scan is finite for all quotas. Its size need not be small on these games. -/
theorem joint (X : X3C ι κ) (w : Code X) {a b : ℕ} (ha : 0 < a) (hb : 0 < b) :
    let g := (a:ℝ)/b
    let z := w.encode a b
    let u := listGroup z.items z.quota z.first z.nominal z.width
    1 ≤ u.quota ∧ u.quota ≤ u.items.length ∧
      u.items.length ≤ itemBound X.u + a ∧ 0 < z.first ∧ z.first ≤ maxLevel X.u b ∧
      z.bound ≤ maxThreshold X.u a b ∧
      (∀ i : Index u, ∃ c D : ℕ, c ≤ maxLevel X.u b ∧ 0 < D ∧
        D ≤ maxScale X.u b * denBound X.u ∧ (u.items.get i).early = z.first ∧
        (u.items.get i).nominal = c ∧ (u.items.get i).width = D) ∧
      ∃ cell ∈ cells [u], ∃ V, Winner [u] g cell V ∧
        (∀ z, Game [u] g z ↔ V ≤ z) ∧
        ((∃ Y ⊆ X.E, ∀ j ∈ X.V, (Y.filter fun e => j ∈ X.triple e).card = 1) ↔ V ≤ z.bound) ∧
        ∀ ε : ℝ, 0 < ε → ∃ U, Static g [u] U ∧ ∃ A ∈ candidates [u] g ε U,
          (∀ z ∈ candidates [u] g ε U, A ≤ z) ∧ Game [u] g A ∧ V ≤ A ∧ A ≤ (1+ε)*V := by
  intro g z u
  obtain ⟨pos,fit,card,hC,cBound,bBound,costs,cover⟩ := integer_reduction X w ha hb
  obtain ⟨e,quota,len,onto,data,transport⟩ :=
    group_of_single z.items z.quota z.first z.nominal z.width
  have caps : u.quota ≤ u.items.length := by rw [quota,len]; exact fit
  have ok : WellFormed [u] := by simpa [WellFormed] using caps
  have size : 1 ≤ count [u] := by
    rw [Buckets.count,Buckets.count,Nat.add_zero,len]
    exact pos.trans fit
  have nonneg : 0 ≤ g := div_nonneg (Nat.cast_nonneg _) (Nat.cast_nonneg _)
  obtain ⟨cell,hc,V,hwin,opt,alg⟩ := exact_and_approximate ok size nonneg
  refine ⟨pos,caps,by rw [len]; exact card,hC,cBound,bBound,?_,cell,hc,V,hwin,opt,
    cover.trans ((transport g z.bound).trans (opt _)),alg⟩
  intro i
  have mem : e i ∈ univ.map e := mem_map.mpr ⟨i,mem_univ _,rfl⟩
  rw [onto] at mem
  obtain ⟨cheap,positive,limit⟩ := costs (e i) mem
  exact ⟨z.nominal (e i),z.width (e i),cheap,positive,limit,data i⟩

end Encoding
end
end OPR14
