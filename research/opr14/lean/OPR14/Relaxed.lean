import OPR14.Refill
import OPR14.Threshold

/-! LP lower bounds and threshold rounding in the same binary game.
All groups use one price and a single threshold. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset OPR14.Buckets

def first (u : Group) (i : Index u) : ℝ := (u.items.get i).early
def earlySum (u : Group) (x : Index u → ℝ) := ∑ i, first u i * x i
def threshold (u : Group) (x : Index u → ℝ) (r : ℝ) :=
  ∑ i, if r < x i then first u i else 0

def Early (us : List Group) (x : Buckets.Vector us) := ∑ j, earlySum (us.get j) (x j)
def Late (us : List Group) (g θ : ℝ) (y : Buckets.Vector us) :=
  g*θ + ∑ j, paid (us.get j) θ (y j)
def LP (us : List Group) (g B : ℝ) : Prop :=
  ∃ θ ≥ (0:ℝ), ∃ x y : Buckets.Vector us, (∀ j, Row (x j) (y j) (us.get j).quota) ∧
    Early us x + Late us g θ y ≤ B

variable {us : List Group} {u : Group} {θ B V g r : ℝ}

theorem of_game (hg : 0 ≤ g) (h : Game us g B) : LP us g B := by
  obtain ⟨t,ht,z,cert,le⟩ := achieve_of_game hg h
  obtain ⟨cost,hc,hz⟩ := cert.to_vector
  choose S hs y box off mass eq using fun j => (packed_iff _ ht _).mp (hc j)
  let x : Buckets.Vector us := fun j i => if i ∈ S j then 1 else 0
  refine ⟨t,ht,x,y,?_,?_⟩
  · intro j
    constructor
    · intro i
      have b := box j i (mem_univ _)
      by_cases hi : i ∈ S j
      · simp [x,hi,off j i hi]
      · simp [x,hi,b.1,b.2]
    · rw [sum_add_distrib,mass,Nat.cast_sub (hs j)]
      simp [x,sum_ite_mem]
  · have sums : ∑ j, (earlySum (us.get j) (x j)+paid (us.get j) t (y j)) = z := by
      rw [← hz]
      refine sum_congr rfl fun j _ => ?_
      rw [← eq]
      simp [earlySum,x,first,earlyCost,mul_ite,sum_ite_mem]
    rw [sum_add_distrib] at sums
    unfold Early Late
    linarith

theorem pick_cost (i : Item) {a b : ℝ} (hb : 0 ≤ b) (hr : r < 1) :
    (pick a b r).cost i (θ/(1-r)) ≤
      (if r < a then i.early else 0) + lateCost i.nominal i.width θ b / (1-r) := by
  have d := sub_pos.mpr hr
  unfold pick
  split
  · exact le_add_of_nonneg_right (div_nonneg (late_nonneg i _ hb) d.le)
  · rw [zero_add]
    refine (cost_mass i (θ/(1-r)) (min_le_right _ (b/(1-r)))).trans ?_
    unfold lateCost
    rw [← mul_div_assoc,← mul_div_assoc,← sub_div,add_div,
      ← max_div_div_right d.le,zero_div]

theorem local_bound {x y : Index u → ℝ} (h : Row x y u.quota)
    (thin : (loose x y).card ≤ 1) (ht : 0 ≤ θ) (lo : 0 ≤ r) (hr : r < 1) :
    ∃ w ≤ threshold u x r + paid u θ y / (1-r), Packed (θ/(1-r)) u.items u.quota w := by
  let f : Index u → Choice := fun i => pick (x i) (y i) r
  have fill := Packed.of_vector (θ/(1-r)) u.items f
    (fun i => pick_valid hr (h.1 i).2.1)
  obtain ⟨w,hw,pack⟩ := fill.trim (div_nonneg ht (by linarith)) _ (coverage h thin lo hr)
  refine ⟨w,hw.trans ?_,pack⟩
  have bnd := sum_le_sum (s:=univ) (fun i _ =>
    pick_cost (u.items.get i) (a:=x i) (θ:=θ) (h.1 i).2.1 hr)
  rw [sum_add_distrib] at bnd
  simp only [div_eq_mul_inv,← sum_mul] at bnd
  unfold threshold paid first
  rw [div_eq_mul_inv]
  exact bnd

theorem feasible_threshold {x y : Buckets.Vector us} (ht : 0 ≤ θ)
    (h : ∀ j, Row (x j) (y j) (us.get j).quota) (thin : ∀ j, (loose (x j) (y j)).card ≤ 1)
    (lo : 0 ≤ r) (hr : r < 1) :
    Game us g ((∑ j, threshold (us.get j) (x j) r) + Late us g θ y / (1-r)) := by
  choose w cost pack using fun j => local_bound (u:=us.get j) (h j) (thin j) ht lo hr
  refine game_of_achieve ⟨_,div_nonneg ht (sub_nonneg.mpr hr.le),_,
    Certificate.of_vector _ us w pack,?_⟩
  have le := sum_le_sum (s:=univ) (fun j _ => cost j)
  rw [sum_add_distrib] at le
  simp only [div_eq_mul_inv,← sum_mul] at le
  unfold Late
  simp only [div_eq_mul_inv,add_mul]
  linarith

theorem all_early (ok : WellFormed us) (g : ℝ) :
    Game us g (∑ j, ∑ i, first (us.get j) i) := by
  have step (j : Fin us.length) :
      ∃ z ≤ ∑ i, first (us.get j) i, Packed 0 (us.get j).items (us.get j).quota z := by
    have pack := Packed.of_vector 0 (us.get j).items (fun _ => Choice.buy)
      (fun _ => ⟨zero_le_one,le_rfl⟩)
    exact pack.trim le_rfl _ (by simpa [Choice.mass] using ok.get j)
  choose w cost pack using step
  refine game_of_achieve ⟨0,le_rfl,_,Certificate.of_vector _ us w pack,?_⟩
  rw [mul_zero,zero_add]
  exact sum_le_sum fun j _ => cost j

theorem repack (lp : LP us g B) :
    ∃ θ ≥ (0:ℝ), ∃ x y : Buckets.Vector us, (∀ j, Row (x j) (y j) (us.get j).quota) ∧
      (∀ j, (loose (x j) (y j)).card ≤ 1) ∧ Early us x + Late us g θ y ≤ B := by
  obtain ⟨t,ht,x,y,h,le⟩ := lp
  choose w hw cost slim using fun j => refill (first (us.get j)) (h j)
  exact ⟨t,ht,w,y,hw,slim,(add_le_add (sum_le_sum fun j _ => cost j) le_rfl).trans le⟩

theorem twice (lp : LP us g B) : Game us g (2*B) := by
  obtain ⟨t,ht,x,y,h,slim,le⟩ := repack lp
  have win := feasible_threshold (g:=g) ht h slim (by norm_num : (0:ℝ) ≤ 1/2) (by norm_num)
  have bound : (∑ j, threshold (us.get j) (x j) (1/2)) ≤ 2*Early us x := by
    unfold Early
    rw [mul_sum]
    refine sum_le_sum fun j _ => ?_
    unfold threshold earlySum
    rw [mul_sum]
    refine sum_le_sum fun i _ => ?_
    have cost : 0 ≤ first (us.get j) i := Item.early_nonneg _
    split
    · rename_i yes
      nlinarith
    · exact mul_nonneg (by norm_num) (mul_nonneg cost ((h j).1 i).1)
  obtain ⟨s,hs,win⟩ := win
  refine ⟨s,hs,?_⟩
  intro δ hd
  obtain ⟨T,hT,ub⟩ := win δ hd
  rw [show Late us g t y / (1-1/2) = 2 * Late us g t y by ring] at ub
  exact ⟨T,hT,by linarith⟩

variable {x y : Buckets.Vector us} {W T : ℝ}

def thresholds (us : List Group) (x : Buckets.Vector us) :=
  cuts univ (fun a : Sigma (Loc us) => x a.1 a.2)

def thresholdCost (us : List Group) (x : Buckets.Vector us) (T r : ℝ) :=
  (∑ j, threshold (us.get j) (x j) r) + T/(1-r)

theorem threshold_range (h : ∀ j, Row (x j) (y j) (us.get j).quota)
    (mem : r ∈ thresholds us x) : 0 ≤ r ∧ r < 1 :=
  cut_range (fun a _ => ((h a.1).1 a.2).1) mem

theorem late_total_nonneg (hg : 0 ≤ g) (ht : 0 ≤ θ)
    (h : ∀ j, Row (x j) (y j) (us.get j).quota) : 0 ≤ Late us g θ y :=
  add_nonneg (mul_nonneg hg ht)
    (sum_nonneg fun j _ => sum_nonneg fun i _ => late_nonneg _ _ ((h j).1 i).2.1)

/-- Any nonnegative W below the finite threshold bounds (16) satisfies
the sharp inequality. W need not lower-bound all feasible game values. -/
theorem policy_gap (size : 1 ≤ count us) (hg : 0 ≤ g) (ht : 0 ≤ θ)
    (h : ∀ j, Row (x j) (y j) (us.get j).quota) (hw : 0 ≤ W)
    (atCut : ∀ r ∈ thresholds us x, W ≤ thresholdCost us x (Late us g θ y) r)
    (last : (∀ j i, 0 < x j i) → W ≤ ∑ j, ∑ i, first (us.get j) i) :
    keep (count us) * W ≤ Early us x + Late us g θ y := by
  let F : Sigma (Loc us) → ℝ := fun a => first (us.get a.1) a.2
  let z : Sigma (Loc us) → ℝ := fun a => x a.1 a.2
  have card : (univ : Finset (Sigma (Loc us))).card = count us := by
    simp [Fintype.card_sigma,Loc,Index,count_sum]
  have ne : (univ : Finset (Sigma (Loc us))).Nonempty := card_pos.mp (by omega)
  have hx (a) (_ : a ∈ univ) : 0 ≤ z a ∧ z a ≤ 1 := by
    obtain ⟨xn,yn,cap⟩ := (h a.1).1 a.2
    exact ⟨xn,by unfold z; linarith⟩
  have lt := late_total_nonneg hg ht h
  have cv : Curve univ z F (Late us g θ y) W := by
    apply curve_of_cuts lt
    · intro r mem
      rw [Fintype.sum_sigma]
      exact atCut r mem
    · intro pos
      rw [Fintype.sum_sigma]
      exact last fun j i => pos ⟨j,i⟩ (mem_univ _)
  have key := curve_bound ne (fun _ _ => Item.early_nonneg _) hx lt hw cv
  rw [card,Fintype.sum_sigma] at key
  exact key

/-- A sweep may charge less than (16) after trimming. If every early
coordinate is positive, the certificate at zero uses price zero. -/
def Sweep (us : List Group) (g : ℝ) (x : Buckets.Vector us) (T : ℝ) (cost : ℝ → ℝ) : Prop :=
  (∀ r ∈ thresholds us x, Game us g (cost r) ∧ cost r ≤ thresholdCost us x T r) ∧
  ((∀ j i, 0 < x j i) → cost 0 ≤ ∑ j, ∑ i, first (us.get j) i)

theorem sweep_exists (ok : WellFormed us) (hg : 0 ≤ g) (ht : 0 ≤ θ)
    (h : ∀ j, Row (x j) (y j) (us.get j).quota)
    (thin : ∀ j, (loose (x j) (y j)).card ≤ 1) :
    ∃ cost, Sweep us g x (Late us g θ y) cost := by
  classical
  let T := Late us g θ y
  let cost := fun r => if r = 0 ∧ ∀ j i, 0 < x j i then ∑ j, ∑ i, first (us.get j) i
    else thresholdCost us x T r
  refine ⟨cost,?_,fun pos => by simp [cost,pos]⟩
  intro r mem
  unfold cost
  split
  · rename_i all
    obtain ⟨rfl,pos⟩ := all
    refine ⟨all_early ok g,?_⟩
    simp only [thresholdCost,threshold,pos,ite_true,sub_zero,div_one]
    exact le_add_of_nonneg_right (late_total_nonneg hg ht h)
  · obtain ⟨lo,hi⟩ := threshold_range h mem
    exact ⟨feasible_threshold ht h thin lo hi,le_rfl⟩

/-- The least certificate of any such sweep is itself feasible and
satisfies the bound used for the incumbent in Proposition 10. -/
theorem sweep_bound (size : 1 ≤ count us) (hg : 0 ≤ g) (ht : 0 ≤ θ)
    (h : ∀ j, Row (x j) (y j) (us.get j).quota) (le : Early us x + Late us g θ y ≤ B)
    {cost : ℝ → ℝ} (sweep : Sweep us g x (Late us g θ y) cost) :
    ∃ r ∈ thresholds us x, (∀ s ∈ thresholds us x, cost r ≤ cost s) ∧
      Game us g (cost r) ∧ cost r ≤ B / keep (count us) := by
  have zero : (0:ℝ) ∈ thresholds us x := mem_insert_self _ _
  obtain ⟨r,mem,best⟩ := (thresholds us x).exists_min_image cost ⟨0,zero⟩
  have win := (sweep.1 r mem).1
  have key := policy_gap size hg ht h ((achieve_of_game hg win).nonneg hg)
    (fun s hs => (best s hs).trans (sweep.1 s hs).2)
    (fun pos => (best 0 zero).trans (sweep.2 pos))
  exact ⟨r,mem,best,win,(le_div_iff₀' (keep_pos size)).mpr (key.trans le)⟩

/-- A sharp lower bound against the original binary game, for every
fractional certificate. No input is assumed to be in refilled form. -/
theorem gap (ok : WellFormed us) (size : 1 ≤ count us) (hg : 0 ≤ g)
    (hv : 0 ≤ V) (best : ∀ b, Game us g b → V ≤ b) (lp : LP us g B) :
    keep (count us) * V ≤ B := by
  obtain ⟨t,ht,x,y,h,slim,le⟩ := repack lp
  have key := policy_gap size hg ht h hv (fun r mem => by
    obtain ⟨lo,hi⟩ := threshold_range h mem
    exact best _ (feasible_threshold ht h slim lo hi)) (fun _ => best _ (all_early ok g))
  exact key.trans le

end
end OPR14.Relax
