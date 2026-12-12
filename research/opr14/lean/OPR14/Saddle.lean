import OPR14.Support
import Mathlib.Topology.Sion
import Mathlib.Topology.Instances.Real.Lemmas
import Mathlib.Topology.Order.Compact
import Mathlib.Topology.Algebra.Order.Archimedean

/-! Fixed early choice. Sion applies to two compact convex sets. No
topology or convexity of the family of binary early decisions is used. -/
set_option autoImplicit false
namespace OPR14.Dual
noncomputable section
open Finset
variable {κ : Type} [Fintype κ] {α : κ → Type} [∀ j, Fintype (α j)]

abbrev Field (α : κ → Type) := ∀ j, α j → ℝ

def Fill (S : ∀ j, Finset (α j)) (q : κ → ℕ) : Set (Field α) :=
  {y | (∀ j, Box univ (y j)) ∧ (∀ j, ∀ i ∈ S j, y j i = 0) ∧
       ∀ j, ∑ i, y j i = (q j : ℝ)}

def Attack (α : κ → Type) [∀ j, Fintype (α j)] (g : ℝ) : Set (Field α) :=
  {δ | (∀ j, Box univ (δ j)) ∧ ∑ j, ∑ i, δ j i ≤ g}

def payoff (c D y δ : Field α) : ℝ :=
  ∑ j, ∑ i, (c j i + D j i * δ j i) * y j i

def penalty (c D y : Field α) (θ : ℝ) : ℝ :=
  ∑ j, ∑ i, lateCost (c j i) (D j i) θ (y j i)

variable {S : ∀ j, Finset (α j)} {q : κ → ℕ} {g : ℝ}

omit [Fintype κ] in
theorem box_iff (y : Field α) :
    (∀ j, Box univ (y j)) ↔ y ∈ Set.Icc (0 : Field α) 1 := by
  constructor
  · intro h
    exact ⟨fun j i => (h j i (mem_univ _)).1,fun j i => (h j i (mem_univ _)).2⟩
  · intro h j i _
    exact ⟨h.1 j i,h.2 j i⟩

omit [Fintype κ] in
theorem fill_compact (S : ∀ j, Finset (α j)) (q : κ → ℕ) : IsCompact (Fill S q) := by
  have eq : Fill S q = Set.Icc (0:Field α) 1 ∩
      ((⋂ j, ⋂ i ∈ S j, {y : Field α | y j i = 0}) ∩
        (⋂ j, {y : Field α | ∑ i, y j i = (q j:ℝ)})) := by
    ext y
    simp only [Fill,Set.mem_ofPred,Set.mem_inter_iff,Set.mem_iInter,box_iff]
  rw [eq]
  refine isCompact_Icc.inter_right (IsClosed.inter ?_ ?_)
  · exact isClosed_iInter fun j => isClosed_iInter fun i =>
      isClosed_iInter fun _ => isClosed_eq (by fun_prop) continuous_const
  · exact isClosed_iInter fun j => isClosed_eq (by fun_prop) continuous_const

theorem attack_compact (α : κ → Type) [∀ j, Fintype (α j)] (g : ℝ) :
    IsCompact (Attack α g) := by
  have eq : Attack α g =
      Set.Icc (0:Field α) 1 ∩ {δ : Field α | ∑ j, ∑ i, δ j i ≤ g} := by
    ext δ
    simp only [Attack,Set.mem_inter_iff,Set.mem_ofPred,box_iff]
  rw [eq]
  exact isCompact_Icc.inter_right (isClosed_le (by fun_prop) continuous_const)

omit [Fintype κ] in
theorem box_mix {x y : Field α} (hx : ∀ j, Box univ (x j)) (hy : ∀ j, Box univ (y j))
    {a b : ℝ} (ha : 0 ≤ a) (hb : 0 ≤ b) (hab : a + b = 1) :
    ∀ j, Box univ ((a • x + b • y) j) := by
  intro j i hi
  change 0 ≤ a*x j i + b*y j i ∧ a*x j i + b*y j i ≤ 1
  have h1 := hx j i hi
  have h2 := hy j i hi
  exact ⟨add_nonneg (mul_nonneg ha h1.1) (mul_nonneg hb h2.1),
    (add_le_add (mul_le_mul_of_nonneg_left h1.2 ha)
      (mul_le_mul_of_nonneg_left h2.2 hb)).trans (by rw [mul_one,mul_one,hab])⟩

omit [Fintype κ] in
theorem fill_convex (S : ∀ j, Finset (α j)) (q : κ → ℕ) :
    Convex ℝ (Fill S q) := by
  intro x hx y hy a b ha hb hab
  refine ⟨box_mix hx.1 hy.1 ha hb hab,?_,?_⟩
  · intro j i hi
    simp [hx.2.1 j i hi,hy.2.1 j i hi]
  · intro j
    simp only [Pi.add_apply,Pi.smul_apply,smul_eq_mul,sum_add_distrib,← mul_sum]
    rw [hx.2.2,hy.2.2,← add_mul,hab,one_mul]

theorem attack_convex (α : κ → Type) [∀ j, Fintype (α j)] (g : ℝ) :
    Convex ℝ (Attack α g) := by
  intro x hx y hy a b ha hb hab
  refine ⟨box_mix hx.1 hy.1 ha hb hab,?_⟩
  simp only [Pi.add_apply,Pi.smul_apply,smul_eq_mul,sum_add_distrib,← mul_sum]
  exact (add_le_add (mul_le_mul_of_nonneg_left hx.2 ha)
    (mul_le_mul_of_nonneg_left hy.2 hb)).trans (by rw [← add_mul,hab,one_mul])

theorem zero_attack (α : κ → Type) [∀ j, Fintype (α j)] (hg : 0 ≤ g) :
    (0 : Field α) ∈ Attack α g := by
  exact ⟨fun _ _ _ => ⟨le_rfl,zero_le_one⟩,by simpa using hg⟩

theorem saddle (c D : Field α) (hg : 0 ≤ g) (ne : (Fill S q).Nonempty) :
    ∃ y ∈ Fill S q, ∃ δ ∈ Attack α g,
      ∀ x ∈ Fill S q, ∀ a ∈ Attack α g, payoff c D y a ≤ payoff c D x δ := by
  have cvx (δ : Field α) : ConvexOn ℝ (Fill S q) (fun x => payoff c D x δ) := by
    refine ⟨fill_convex S q,?_⟩
    intro x _ y _ a b _ _ _
    apply le_of_eq
    simp only [payoff,Pi.add_apply,Pi.smul_apply,smul_eq_mul,mul_sum,← sum_add_distrib]
    exact sum_congr rfl fun j _ => sum_congr rfl fun i _ => by ring
  have cve (x : Field α) : ConcaveOn ℝ (Attack α g) (payoff c D x) := by
    refine ⟨attack_convex α g,?_⟩
    intro y _ z _ a b _ _ hab
    apply le_of_eq
    simp only [payoff,Pi.add_apply,Pi.smul_apply,smul_eq_mul,mul_sum,← sum_add_distrib]
    refine sum_congr rfl fun j _ => sum_congr rfl fun i _ => ?_
    linear_combination c j i * x j i * hab
  have left (δ : Field α) : Continuous (fun x => payoff c D x δ) := by unfold payoff; fun_prop
  have right (x : Field α) : Continuous (payoff c D x) := by unfold payoff; fun_prop
  exact Sion.exists_isSaddlePointOn (f:=payoff c D) ne (fill_convex S q) (fill_compact S q)
    (fun δ _ => (left δ).continuousOn.lowerSemicontinuousOn)
    (fun δ _ => (cvx δ).quasiconvexOn)
    (attack_convex α g) ⟨0,zero_attack _ hg⟩ (attack_compact α g)
    (fun x _ => (right x).continuousOn.upperSemicontinuousOn)
    (fun x _ => (cve x).quasiconcaveOn)

/-- The union of the groups is a single sigma type for the support
calculation. Splitting this maximum into group maxima would be invalid. -/
theorem attain_price (c D : Field α) (hd : ∀ j i, 0 ≤ D j i)
    {y : Field α} (hy : y ∈ Fill S q) (hg : 0 ≤ g) :
    ∃ θ ≥ (0:ℝ), ∃ δ ∈ Attack α g, g*θ + penalty c D y θ = payoff c D y δ := by
  let z : Sigma α → ℝ := fun x => D x.1 x.2 * y x.1 x.2
  have hz (x) : 0 ≤ z x := mul_nonneg (hd _ _) (hy.1 x.1 x.2 (mem_univ _)).1
  obtain ⟨θ,ht,d,box,fit,eq⟩ := support_equal z hg hz
  rw [Fintype.sum_sigma] at fit
  rw [Fintype.sum_sigma,Fintype.sum_sigma] at eq
  let δ : Field α := fun j i => d ⟨j,i⟩
  refine ⟨θ,ht,δ,⟨fun _ _ _ => box _ (mem_univ _),fit⟩,?_⟩
  have pay : payoff c D y δ = (∑ j, ∑ i, c j i * y j i) +
      ∑ j, ∑ i, z ⟨j,i⟩ * δ j i := by
    simp only [payoff,← sum_add_distrib,z]
    exact sum_congr rfl fun j _ => sum_congr rfl fun i _ => by ring
  rw [pay]
  simp only [penalty,lateCost,sum_add_distrib]
  dsimp [δ,z] at eq ⊢
  linarith

theorem minimax_price (c D : Field α) (hd : ∀ j i, 0 ≤ D j i)
    (hg : 0 ≤ g) {B : ℝ}
    (win : ∀ δ ∈ Attack α g, ∃ y ∈ Fill S q, payoff c D y δ ≤ B) :
    ∃ θ ≥ (0:ℝ), ∃ y ∈ Fill S q, g*θ + penalty c D y θ ≤ B := by
  obtain ⟨x,hx,_⟩ := win 0 (zero_attack _ hg)
  obtain ⟨y,hy,d,hδ,key⟩ := saddle c D hg ⟨x,hx⟩
  obtain ⟨θ,ht,δ,ha,e⟩ := attain_price c D hd hy hg
  obtain ⟨u,hu,le⟩ := win d hδ
  exact ⟨θ,ht,y,hy,e.le.trans ((key u hu δ ha).trans le)⟩

end
end OPR14.Dual
