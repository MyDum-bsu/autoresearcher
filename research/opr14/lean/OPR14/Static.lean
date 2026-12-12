import OPR14.Vectors

/-! The static upper bound and its lower certificate. We compare directly
with every packed vector. The proof needs no a priori lower scale on OPT. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset

def weight (g : ℝ) (i : Item) := min i.early (i.nominal + min 1 g * i.width)

def Cheaper (g : ℝ) (u : Group) (U : ℝ) : Prop :=
  ∃ S : Finset (Fin u.items.length), S.card = u.quota ∧
    U = ∑ i ∈ S, weight g (u.items.get i) ∧
    ∀ T : Finset (Fin u.items.length), T.card = u.quota →
      U ≤ ∑ i ∈ T, weight g (u.items.get i)

inductive Static (g : ℝ) : List Group → ℝ → Prop
  | nil : Static g [] 0
  | cons {u : Group} {us : List Group} {U Z : ℝ} (localMin : Cheaper g u U)
    (tail : Static g us Z) : Static g (u::us) (U+Z)

variable {g θ t U z q N : ℝ} {u : Group} {us : List Group} {xs : List Item}

theorem static_exists (g : ℝ) (h : WellFormed us) : ∃ U, Static g us U := by
  induction us with
  | nil => exact ⟨0,.nil⟩
  | cons u us ih =>
    obtain ⟨U,rest⟩ := ih (fun v hv => h v (List.mem_cons_of_mem _ hv))
    have fit : u.quota ≤ u.items.length := h _ List.mem_cons_self
    have sub : (powersetCard u.quota (univ : Finset (Fin u.items.length))).Nonempty :=
      powersetCard_nonempty.mpr (by simpa using fit)
    obtain ⟨S,hs,least⟩ := exists_min_image _ (fun S => ∑ i ∈ S, weight g (u.items.get i)) sub
    exact ⟨_,.cons ⟨S,(mem_powersetCard.mp hs).2,rfl,
      fun T ht => least T (mem_powersetCard.mpr ⟨subset_univ _,ht⟩)⟩ rest⟩

theorem Packed.raisePrice (ht : θ ≤ t) (h : Packed θ xs q z) :
    ∃ c ≤ z, Packed t xs q c := by
  induction h with
  | nil => exact ⟨0,le_rfl,.nil⟩
  | @cons i xs x q z hx _ ih =>
    obtain ⟨c,hc,rest⟩ := ih
    exact ⟨_,add_le_add (cost_price i x ht) hc,.cons hx rest⟩

theorem Certificate.raisePrice (ht : θ ≤ t) (h : Certificate θ us z) :
    ∃ c ≤ z, Certificate t us c := by
  induction h with
  | nil => exact ⟨0,le_rfl,.nil⟩
  | cons pack _ ih =>
    obtain ⟨c,hc,rest⟩ := ih
    obtain ⟨a,ha,first⟩ := pack.raisePrice ht
    exact ⟨_,add_le_add ha hc,.cons first rest⟩

theorem full_item (g : ℝ) (i : Item) :
    ∃ x : Choice, ∃ t : ℝ, x.Valid ∧ x.mass = 1 ∧ 0 ≤ t ∧
      g*t + x.cost i t = weight g i := by
  unfold weight
  rcases le_total i.early (i.nominal + min 1 g * i.width) with he|hl
  · exact ⟨.buy,0,⟨zero_le_one,le_rfl⟩,rfl,le_rfl,by
      simp [Choice.cost,min_eq_left he]⟩
  · rw [min_eq_right hl]
    rcases le_total 1 g with hi|hi
    · exact ⟨.late 1,0,⟨zero_le_one,le_rfl⟩,rfl,le_rfl,by
        simp [Choice.cost,lateCost,min_eq_left hi,max_eq_right i.width_nonneg]⟩
    · exact ⟨.late 1,i.width,⟨zero_le_one,le_rfl⟩,rfl,i.width_nonneg,by
        simp [Choice.cost,lateCost,min_eq_right hi,add_comm]⟩

/-- The maximum of the individual prices suffices. We may instead sum
their nonnegative values, which has the same upper estimate. -/
theorem Cheaper.attain (h : Cheaper g u U) :
    ∃ θ ≥ (0:ℝ), ∃ c, Packed θ u.items u.quota c ∧ g*θ+c ≤ U := by
  obtain ⟨S,hs,rfl,_⟩ := h
  have single (i : Fin u.items.length) :
      ∃ x : Choice, ∃ t : ℝ, x.Valid ∧ x.mass = (if i ∈ S then 1 else 0) ∧
        0 ≤ t ∧ g*t+x.cost (u.items.get i) t =
          if i ∈ S then weight g (u.items.get i) else 0 := by
    by_cases hi : i ∈ S
    · simp only [ite_eq_left hi]
      exact full_item g _
    · simp only [ite_eq_right hi]
      exact ⟨.late 0,0,⟨le_rfl,zero_le_one⟩,rfl,le_rfl,by simp [Choice.cost,lateCost]⟩
  choose x t hv hm ht hc using single
  let θ := ∑ i, t i
  have hp : 0 ≤ θ := sum_nonneg fun i _ => ht i
  have mass : (∑ i, (x i).mass) = (u.quota : ℝ) := by
    simp_rw [hm]
    rw [sum_ite_mem,univ_inter,sum_const,nsmul_eq_mul,mul_one,hs]
  have hpack := Packed.of_vector θ u.items x hv
  rw [mass] at hpack
  refine ⟨θ,hp,_,hpack,?_⟩
  change g*(∑ i, t i) + _ ≤ _
  rw [mul_sum,← sum_add_distrib]
  calc
    _ ≤ ∑ i, (if i ∈ S then weight g (u.items.get i) else 0) := by
      refine sum_le_sum fun i hi => ?_
      rw [← hc]
      exact add_le_add le_rfl (cost_price _ _ (single_le_sum (fun j _ => ht j) hi))
    _ = _ := by rw [sum_ite_mem,univ_inter]

theorem Static.attain (hg : 0 ≤ g) (h : Static g us U) :
    ∃ θ ≥ (0:ℝ), ∃ z, Certificate θ us z ∧ g*θ+z ≤ U := by
  induction h with
  | nil => exact ⟨0,le_rfl,0,.nil,by simp⟩
  | cons first _ ih =>
    obtain ⟨t,ht,c,hc,hle⟩ := first.attain
    obtain ⟨s,hs,z,hz,hub⟩ := ih
    obtain ⟨a,ha,pa⟩ := hc.raisePrice (le_max_left t s)
    obtain ⟨b,hb,pb⟩ := hz.raisePrice (le_max_right t s)
    have hmax : max t s ≤ t+s := max_le (by linarith) (by linarith)
    refine ⟨_,ht.trans (le_max_left t s),_,.cons pa pb,?_⟩
    linarith [mul_le_mul_of_nonneg_left hmax hg]

/-- One inequality covers the uniform adversary lower estimate after
multiplication by N. It also works at g=0 with N=1. -/
theorem weight_le (hg : 0 ≤ g) (hn : 1 ≤ N) (ht : 0 ≤ θ) (i : Item)
    (x : Choice) (hv : x.Valid) :
    weight g i * x.mass ≤ N * x.cost i θ + g*θ := by
  cases x with
  | buy =>
    simp only [Choice.cost,Choice.mass,mul_one]
    exact (min_le_left _ _).trans ((le_mul_of_one_le_left i.early_nonneg hn).trans
      (le_add_of_nonneg_right (mul_nonneg hg ht)))
  | late y =>
    have hy : 0 ≤ y := hv.1
    have hc := mul_nonneg i.nominal_nonneg hy
    have ha : 0 ≤ min 1 g := le_min zero_le_one hg
    have hw := mul_le_mul_of_nonneg_right (min_le_right i.early
      (i.nominal + min 1 g*i.width)) hy
    have hslack := le_max_left (0:ℝ) (i.width*y-θ)
    have h1 := mul_le_mul_of_nonneg_left (le_max_right 0 (i.width*y-θ)) ha
    have h2 := mul_le_mul_of_nonneg_right ((min_le_left 1 g).trans hn) hslack
    have h3 := mul_le_mul_of_nonneg_right (min_le_right 1 g) ht
    simp only [Choice.cost,Choice.mass,lateCost,weight]
    linarith [le_mul_of_one_le_left hc hn]

theorem Cheaper.lower (hg : 0 ≤ g) (hn : 1 ≤ N) (ht : 0 ≤ θ) (h : Cheaper g u U)
    (pack : Packed θ u.items u.quota z) :
    U ≤ N*z + u.items.length*(g*θ) := by
  obtain ⟨_,_,_,least⟩ := h
  obtain ⟨f,hv,hm,hc⟩ := pack.to_vector
  obtain ⟨T,_,ht',le⟩ := round_purchase (fun i => weight g (u.items.get i))
    u.quota (r:=fun i => (f i).mass) hm (fun i _ => hv i)
  refine (least T ht').trans (le.trans ?_)
  calc
    _ ≤ ∑ i, (N*(f i).cost (u.items.get i) θ + g*θ) :=
      sum_le_sum fun i _ => weight_le hg hn ht _ _ (hv i)
    _ = _ := by rw [sum_add_distrib,← mul_sum,hc,sum_const,nsmul_eq_mul,card_univ,Fintype.card_fin]

theorem Static.lower (hg : 0 ≤ g) (hn : 1 ≤ N) (ht : 0 ≤ θ) (h : Static g us U)
    (cert : Certificate θ us z) :
    U ≤ N*z + count us*(g*θ) := by
  induction h generalizing z with
  | nil => cases cert; simp [count]
  | cons first _ ih =>
    cases cert with
    | cons packed rest =>
      rw [count,Nat.cast_add]
      linarith [first.lower hg hn ht packed,ih rest]

end
end OPR14.Buckets
