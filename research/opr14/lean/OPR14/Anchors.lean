import OPR14.Purchase

/-! Uniform attack on every anchor, even a purchased one. This avoids a
case split on the sign of the remaining ordinary demand. -/
set_option autoImplicit false
namespace OPR14
noncomputable section
open Finset

variable {ι κ : Type} [DecidableEq ι] [DecidableEq κ]
variable {O S : Finset ι} {A Q : Finset κ} {h d r : ι → ℝ} {M g L : ℝ} {P : ℕ}

structure AnchorData (O : Finset ι) (A : Finset κ) (h d r : ι → ℝ) (g M L : ℝ) : Prop where
  reciprocals : ∀ i ∈ O, 0 ≤ r i ∧ r i ≤ 1 ∧ d i * r i = 1
  flags : ∀ i ∈ O, 1 ≤ h i ∧ h i ≤ 2
  anchors : 0 < (A.card : ℝ)
  cap : g ≤ A.card
  scale : 3 ≤ M
  enough : 3 * (O.card : ℝ) ≤ M*g
  level : M+1 < L

/-- Evaluate an equal-price attack in the original relative coordinates.
The total budget is shared with all anchors, including those omitted in recourse. -/
theorem attack_bound {Δ : ℝ} (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (hq : Q ⊆ A)
    (win : First O S A Q g (L-1) (M*g+L*P-(∑ i ∈ O, h i)+Δ) (P+A.card)
      (fun i => L-h i*d i) (fun i => M*d i) (fun _ => 0) (fun _ => M))
    (e : ℝ) (level : M ≤ L+e)
    (bounds : ∀ i ∈ O \ S, 0 ≤ h i + e*r i ∧ h i + e*r i ≤ 3) :
    e * ((P : ℝ) - S.card - ∑ i ∈ O \ S, r i) +
      (∑ i ∈ S, (h i-1)) + Q.card * (L-1-M) ≤ Δ := by
  let R := O \ S
  let w := fun i => h i + e*r i
  have hM : 0 < M := by linarith [data.scale]
  have sub : R ⊆ O := sdiff_subset
  have hw (i) (hi : i ∈ R) : 0 ≤ w i ∧ w i ≤ 3 := bounds i hi
  have hsum : (∑ i ∈ R, w i) ≤ M*g := by
    calc
      _ ≤ ∑ _i ∈ R, (3 : ℝ) := sum_le_sum fun i hi => (hw i hi).2
      _ = 3 * (R.card : ℝ) := by rw [sum_const, nsmul_eq_mul, mul_comm]
      _ ≤ 3 * (O.card : ℝ) := by
        have hcard : (R.card : ℝ) ≤ O.card := by exact_mod_cast card_le_card sub
        linarith
      _ ≤ M*g := data.enough
  let u := (M*g - ∑ i ∈ R, w i) / A.card
  have hu : 0 ≤ u := div_nonneg (sub_nonneg.mpr hsum) data.anchors.le
  have hum : u ≤ M := by
    apply (div_le_iff₀ data.anchors).mpr
    exact (sub_le_self _ (sum_nonneg fun i hi => (hw i hi).1)).trans
      (mul_le_mul_of_nonneg_left data.cap hM.le)
  have sumid : (∑ i ∈ R, w i) + A.card*u = M*g := by
    dsimp [u]
    rw [mul_div_cancel₀ _ data.anchors.ne']
    ring
  let δ := fun i => if i ∈ R then w i / M else 0
  let α : κ → ℝ := fun _ => u / M
  have hδ : Box O δ := by
    intro i _
    unfold δ
    split
    · rename_i hi
      exact ⟨div_nonneg (hw i hi).1 hM.le,
        (div_le_iff₀ hM).mpr (by linarith [(hw i hi).2, data.scale])⟩
    · norm_num
  have hα : Box A α := fun _ _ =>
    ⟨div_nonneg hu hM.le, (div_le_iff₀ hM).mpr (by linarith)⟩
  have budget : (∑ i ∈ O, δ i) + (∑ j ∈ A, α j) ≤ g := by
    have hfil : O.filter (fun i => i ∈ R) = R := by
      ext i
      simp only [mem_filter]
      exact ⟨fun h => h.2, fun h => ⟨sub h,h⟩⟩
    dsimp [δ,α]
    rw [← sum_filter,hfil,sum_const,nsmul_eq_mul]
    simp only [div_eq_mul_inv, ← sum_mul, ← mul_assoc, ← add_mul, sumid]
    rw [mul_comm M g, mul_assoc, mul_inv_cancel₀ hM.ne', mul_one]
  obtain ⟨T,U,ht,hv,hcard,hprice⟩ := win δ α ⟨hδ,hα,budget⟩
  have htprice : (∑ i ∈ T, (L-h i*d i + M*d i*δ i)) = T.card*(L+e) := by
    calc
      _ = ∑ _i ∈ T, (L+e) := by
        refine sum_congr rfl fun i hi => ?_
        have hir : i ∈ R := ht hi
        have inv := (data.reciprocals i (sub hir)).2.2
        dsimp [δ]
        rw [ite_eq_left hir,mul_comm M,mul_assoc, mul_div_cancel₀ _ hM.ne']
        dsimp [w]
        linear_combination e*inv
      _ = _ := by rw [sum_const,nsmul_eq_mul]
  have huprice : (∑ j ∈ U, ((0:ℝ)+M*α j)) = U.card*u := by
    dsimp [α]
    rw [zero_add,mul_div_cancel₀ _ hM.ne',sum_const,nsmul_eq_mul]
  have hc : (S.card : ℝ) + Q.card + T.card + U.card = (P : ℝ) + A.card := by
    exact_mod_cast hcard
  have hv' : (U.card : ℝ) + Q.card ≤ A.card := by
    have h1 := card_le_card hv
    rw [card_sdiff_of_subset hq] at h1
    have h2 := card_le_card hq
    exact_mod_cast (show U.card + Q.card ≤ A.card by omega)
  have missing := mul_nonneg (sub_nonneg.mpr hv') (sub_nonneg.mpr (hum.trans level))
  have cheap := mul_nonneg (Nat.cast_nonneg (α:=ℝ) Q.card) (sub_nonneg.mpr hum)
  have splitH : (∑ i ∈ R, h i) + (∑ i ∈ S, h i) = ∑ i ∈ O, h i := sum_sdiff hs
  have expw : (∑ i ∈ R, w i) = (∑ i ∈ R, h i) + e * ∑ i ∈ R, r i := by
    simp only [w, sum_add_distrib, mul_sum]
  rw [htprice,huprice] at hprice
  rw [expw] at sumid
  rw [sum_sub_distrib,sum_const,nsmul_eq_mul,mul_one]
  change e * ((P : ℝ) - S.card - ∑ i ∈ R, r i) +
    ((∑ i ∈ S, h i) - S.card) + Q.card*(L-1-M) ≤ Δ
  linear_combination hprice + missing + cheap - (L+e)*hc - sumid + splitH

/-- The two signs used for the threshold equivalence. -/
theorem signed_attack (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (hq : Q ⊆ A)
    (win : First O S A Q g (L-1) (M*g+L*P-∑ i ∈ O, h i) (P+A.card)
      (fun i => L-h i*d i) (fun i => M*d i) (fun _ => 0) (fun _ => M))
    (e : ℝ) (he : -1 ≤ e ∧ e ≤ 1) :
    e * ((P : ℝ) - S.card - ∑ i ∈ O \ S, r i) +
      (∑ i ∈ S, (h i-1)) + Q.card * (L-1-M) ≤ 0 := by
  refine attack_bound (Δ:=0) data hs hq (by rwa [add_zero]) e (by linarith [data.level]) ?_
  intro i hi
  have hr := data.reciprocals i (mem_sdiff.mp hi).1
  have hh := data.flags i (mem_sdiff.mp hi).1
  constructor
  · nlinarith [mul_nonneg (show 0 ≤ e+1 by linarith) hr.1]
  · nlinarith [mul_nonneg (show 0 ≤ 1-e by linarith) hr.1]

/-- Characterization of every successful first move, with uncapped initial
ordinary surplus or deficit. The backward direction constructs binary recourse. -/
theorem first_iff (data : AnchorData O A h d r g M L)
    (hs : S ⊆ O) (hq : Q ⊆ A) :
    First O S A Q g (L-1) (M*g+L*P-∑ i ∈ O, h i) (P+A.card)
      (fun i => L-h i*d i) (fun i => M*d i) (fun _ => 0) (fun _ => M) ↔
    Q = ∅ ∧ (∀ i ∈ S, h i = 1) ∧ (P : ℝ) - S.card = ∑ i ∈ O \ S, r i := by
  constructor
  · intro win
    have hp := signed_attack data hs hq win 1 (by norm_num)
    have hn := signed_attack data hs hq win (-1) (by norm_num)
    have nz : ∀ i ∈ S, 0 ≤ h i - 1 :=
      fun i hi => sub_nonneg.mpr (data.flags i (hs hi)).1
    have hz := sum_nonneg nz
    have margin : 0 < L - 1 - M := by linarith [data.level]
    have pen := mul_nonneg (Nat.cast_nonneg (α:=ℝ) Q.card) margin.le
    have hempty : Q = ∅ := by
      by_contra hne
      have hpos : (0:ℝ) < Q.card := by
        exact_mod_cast card_pos.mpr (nonempty_iff_ne_empty.mpr hne)
      linarith [mul_pos hpos margin]
    have hzero : (∑ i ∈ S, (h i-1)) = 0 := by linarith
    rw [sum_eq_zero_iff_of_nonneg nz] at hzero
    exact ⟨hempty, fun i hi => sub_eq_zero.mp (hzero i hi), by linarith⟩
  · rintro ⟨rfl, opt, mass⟩ δ α ⟨hδ,_,budget⟩
    let R := O \ S
    have sub : R ⊆ O := sdiff_subset
    have hr : Box R r := by
      intro i hi
      have hi' := data.reciprocals i (sub hi)
      exact ⟨hi'.1,hi'.2.1⟩
    have hmass : 0 ≤ (P : ℝ) - S.card := by
      rw [mass]
      exact sum_nonneg fun i hi => (hr i hi).1
    have hsP : S.card ≤ P := by exact_mod_cast sub_nonneg.mp hmass
    have residual : (∑ i ∈ R, r i) = ((P-S.card : ℕ) : ℝ) := by
      rw [Nat.cast_sub hsP]; exact mass.symm
    let f := fun i => L-h i*d i + M*d i*δ i
    obtain ⟨T,ht,ct,comp⟩ := round_purchase f _ residual hr
    have val : (∑ i ∈ R, f i*r i) =
        L * ((P : ℝ)-S.card) - (∑ i ∈ R, h i) + M * ∑ i ∈ R, δ i := by
      rw [mass,mul_sum,mul_sum,← sum_sub_distrib,← sum_add_distrib]
      refine sum_congr rfl fun i hi => ?_
      have inv := (data.reciprocals i (sub hi)).2.2
      dsimp [f]
      linear_combination (M*δ i-h i) * inv
    have splitH : (∑ i ∈ R, h i) + S.card = ∑ i ∈ O, h i := by
      have hopt : (∑ i ∈ S, h i) = (S.card : ℝ) := by
        calc
          _ = ∑ _i ∈ S, (1:ℝ) := sum_congr rfl opt
          _ = _ := by simp
      rw [← hopt]
      exact sum_sdiff hs
    have hsub : (∑ i ∈ R, δ i) ≤ ∑ i ∈ O, δ i :=
      sum_le_sum_of_subset_of_nonneg sub (fun i hi _ => (hδ i hi).1)
    have scaled := mul_le_mul_of_nonneg_left
      (show (∑ i ∈ R, δ i) + (∑ j ∈ A, α j) ≤ g by linarith) (show 0 ≤ M by
        linarith [data.scale])
    refine ⟨T,A,ht,by simp,by simp only [card_empty]; omega,?_⟩
    simp only [card_empty,Nat.cast_zero,add_zero,zero_add,← mul_sum]
    rw [val] at comp
    dsimp [f] at comp
    linarith

theorem reduction_iff (data : AnchorData O A h d r g M L)
    {W : ℕ} (hw : W ≤ O.card) :
    Reduction O A h d g M L (O.card - W) ↔ Target O h r W := by
  have eq (S : Finset ι) (hs : S ⊆ O) :
      (((O.card-W : ℕ) : ℝ) - S.card = ∑ i ∈ O \ S, r i) ↔
      (∑ i ∈ O \ S, (1-r i)) = (W:ℝ) := by
    rw [sum_sub_distrib,sum_const,nsmul_eq_mul,mul_one,card_sdiff_of_subset hs,
        Nat.cast_sub (card_le_card hs), Nat.cast_sub hw]
    constructor <;> intro hh <;> linarith
  constructor
  · rintro ⟨S,hs,Q,hq,_,win⟩
    obtain ⟨_,opt,he⟩ := (first_iff data hs hq).mp win
    exact ⟨O \ S,sdiff_subset,fun i hi forced =>
      mem_sdiff.mpr ⟨hi,fun hi' => forced (opt i hi')⟩,(eq S hs).mp he⟩
  · rintro ⟨R,hr,forced,weight⟩
    have sub : O \ R ⊆ O := sdiff_subset
    have back : O \ (O \ R) = R := by
      ext i
      simp only [mem_sdiff]
      exact ⟨fun hi => by by_contra hn; exact hi.2 ⟨hi.1,hn⟩,
             fun hi => ⟨hr hi,fun hh => hh.2 hi⟩⟩
    have he := (eq (O \ R) sub).mpr (by rw [back]; exact weight)
    have hnonneg : 0 ≤ (((O.card-W : ℕ) : ℝ) - (O \ R).card) := by
      rw [he,back]
      exact sum_nonneg fun i hi => (data.reciprocals i (hr hi)).1
    have hc : (O \ R).card ≤ O.card-W := by exact_mod_cast sub_nonneg.mp hnonneg
    refine ⟨O \ R,sub,∅,empty_subset _,by simp only [card_empty]; omega,
      (first_iff data sub (empty_subset _)).mpr ⟨rfl,?_,he⟩⟩
    intro i hi
    obtain ⟨hiO,hiR⟩ := mem_sdiff.mp hi
    by_contra hne
    exact hiR (forced i hiO hne)

/-- Instantiate the scale in H2 for a positive numerator, with arbitrary
positive denominator. The anchor count need only cover the relative budget. -/
theorem rational_budget {a b W : ℕ} (ha : 0 < a) (hb : 0 < b)
    (hO : O.Nonempty) (hw : W ≤ O.card) (hA : (a : ℝ) / b ≤ A.card)
    (hr : ∀ i ∈ O, 0 ≤ r i ∧ r i ≤ 1 ∧ d i*r i = 1)
    (hh : ∀ i ∈ O, 1 ≤ h i ∧ h i ≤ 2)
    (level : 4 * (O.card : ℝ)*b + 1 < L) :
    Reduction O A h d ((a : ℝ)/b) (4*O.card*b) L (O.card-W) ↔ Target O h r W := by
  have ha' : (1:ℝ) ≤ a := by exact_mod_cast ha
  have hb' : (1:ℝ) ≤ b := by exact_mod_cast hb
  have hm : (1:ℝ) ≤ O.card := by exact_mod_cast card_pos.mpr hO
  have bp : (0:ℝ) < b := by linarith
  have hp := div_pos (show (0:ℝ) < a by linarith) bp
  apply reduction_iff (r:=r) _ hw
  refine ⟨hr,hh,hp.trans_le hA,hA,?_,?_,level⟩
  · nlinarith
  · rw [mul_assoc,mul_div_cancel₀ _ bp.ne']
    nlinarith

end
end OPR14
