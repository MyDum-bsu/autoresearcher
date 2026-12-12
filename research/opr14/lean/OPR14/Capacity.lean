import OPR14.Model

/-! Exact inverse of an item charge, and lossless trimming of a group.
Quantities and costs remain real. Only available monetary budgets will be
discretized. The early decision always has mass one. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section

variable {θ t b q z : ℝ} {i : Item} {x : Choice}

theorem late_nonneg (i : Item) (θ : ℝ) {y : ℝ} (hy : 0 ≤ y) :
    0 ≤ lateCost i.nominal i.width θ y :=
  add_nonneg (mul_nonneg i.nominal_nonneg hy) (le_max_left _ _)

theorem cost_nonneg (i : Item) (θ : ℝ) (hx : x.Valid) : 0 ≤ x.cost i θ := by
  cases x with
  | buy => exact i.early_nonneg
  | late y => exact late_nonneg i θ hx.1

theorem cost_price (i : Item) (x : Choice) (ht : θ ≤ t) : x.cost i t ≤ x.cost i θ := by
  cases x with
  | buy => exact le_rfl
  | late y =>
    simp only [Choice.cost,lateCost]
    exact add_le_add le_rfl (max_le_max le_rfl (sub_le_sub_left ht _))

theorem cost_mass (i : Item) {x y : ℝ} (θ : ℝ) (h : x ≤ y) :
    lateCost i.nominal i.width θ x ≤ lateCost i.nominal i.width θ y := by
  exact add_le_add (mul_le_mul_of_nonneg_left h i.nominal_nonneg)
    (max_le_max le_rfl (sub_le_sub_right (mul_le_mul_of_nonneg_left h i.width_nonneg) θ))

theorem late_iff (c D θ b y : ℝ) :
    lateCost c D θ y ≤ b ↔ c*y ≤ b ∧ (c+D)*y ≤ b+θ := by
  unfold lateCost
  rw [← le_sub_iff_add_le']
  rw [max_le_iff]
  constructor <;> rintro ⟨h,k⟩ <;> constructor <;> linarith

def limit (b c : ℝ) := if c = 0 then 1 else b/c

theorem limit_nonneg {c : ℝ} (hb : 0 ≤ b) (hc : 0 ≤ c) : 0 ≤ limit b c := by
  unfold limit
  split
  · exact zero_le_one
  · exact div_nonneg hb hc

theorem limit_iff {c y : ℝ} (hb : 0 ≤ b) (hc : 0 ≤ c) (hy : y ≤ 1) :
    y ≤ limit b c ↔ c*y ≤ b := by
  unfold limit
  split
  · rename_i hz
    rw [hz,zero_mul]
    exact iff_of_true hy hb
  · rename_i hne
    rw [le_div_iff₀ (lt_of_le_of_ne hc (Ne.symm hne)),mul_comm y]

def amount (i : Item) (θ b : ℝ) :=
  min 1 (min (limit b i.nominal) (limit (b+θ) (i.nominal+i.width)))

def offer (i : Item) (θ b : ℝ) : Choice :=
  if i.early ≤ b then .buy else .late (amount i θ b)

/-- The formula used in the DP returns an attainable maximum. Includes
zero widths and costs, zero budget and early/late ties. -/
theorem offer_spec (i : Item) (ht : 0 ≤ θ) (hb : 0 ≤ b) :
    (offer i θ b).Valid ∧ (offer i θ b).cost i θ ≤ b ∧
    ∀ x : Choice, x.Valid → x.cost i θ ≤ b → x.mass ≤ (offer i θ b).mass := by
  have hn := i.nominal_nonneg
  have hw := add_nonneg hn i.width_nonneg
  have hbt := add_nonneg hb ht
  unfold offer
  split
  · rename_i ha
    exact ⟨⟨zero_le_one,le_rfl⟩,ha,fun x hx _ => hx.2⟩
  · rename_i ha
    have h1 : amount i θ b ≤ 1 := min_le_left _ _
    have h0 : 0 ≤ amount i θ b :=
      le_min zero_le_one (le_min (limit_nonneg hb hn) (limit_nonneg hbt hw))
    have hlim : amount i θ b ≤ limit b i.nominal ∧
        amount i θ b ≤ limit (b+θ) (i.nominal+i.width) :=
      le_min_iff.mp (min_le_right _ _)
    refine ⟨⟨h0,h1⟩, (late_iff _ _ _ _ _).mpr
      ⟨(limit_iff hb hn h1).mp hlim.1,(limit_iff hbt hw h1).mp hlim.2⟩,?_⟩
    intro x hx hc
    cases x with
    | buy => exact (ha hc).elim
    | late y =>
      obtain ⟨h,k⟩ := (late_iff _ _ _ _ _).mp hc
      exact le_min hx.2 (le_min ((limit_iff hb hn hx.2).mpr h)
        ((limit_iff hbt hw hx.2).mpr k))

/-- One legal choice for each item, exact total mass and charge. -/
inductive Packed (θ : ℝ) : List Item → ℝ → ℝ → Prop
  | nil : Packed θ [] 0 0
  | cons {i : Item} {xs : List Item} {x : Choice} {q z : ℝ} (hx : x.Valid)
    (tail : Packed θ xs q z) : Packed θ (i::xs) (x.mass+q) (x.cost i θ+z)

variable {xs : List Item}

theorem Packed.nonneg (h : Packed θ xs q z) : 0 ≤ q ∧ 0 ≤ z := by
  induction h with
  | nil => exact ⟨le_rfl,le_rfl⟩
  | @cons i xs x q z hx _ ih =>
    exact ⟨add_nonneg hx.1 ih.1,add_nonneg (cost_nonneg i θ hx) ih.2⟩

theorem Packed.empty (ht : 0 ≤ θ) (xs : List Item) : Packed θ xs 0 0 := by
  induction xs with
  | nil => exact .nil
  | cons i xs ih =>
    have zero : (Choice.late 0).Valid := ⟨le_rfl,zero_le_one⟩
    simpa [Choice.cost,Choice.mass,lateCost,max_eq_left (neg_nonpos.mpr ht)]
      using Packed.cons (i:=i) zero ih

/-- Trimming does not fractionalize any early purchase. For an overfull
late head either discard it or truncate it and retain the whole tail. -/
theorem Packed.trim (ht : 0 ≤ θ) (h : Packed θ xs q z) (p : ℕ) (hp : (p : ℝ) ≤ q) :
    ∃ z' ≤ z, Packed θ xs (p : ℝ) z' := by
  induction h generalizing p with
  | nil =>
    have he : (p : ℝ) = 0 := le_antisymm hp (Nat.cast_nonneg p)
    exact ⟨0,le_rfl,he.symm ▸ Packed.nil⟩
  | @cons i xs x q z hx tail ih =>
    cases x with
    | buy =>
      cases p with
      | zero =>
        rw [Nat.cast_zero]
        exact ⟨0,add_nonneg i.early_nonneg tail.nonneg.2,Packed.empty ht _⟩
      | succ p =>
        simp only [Nat.cast_succ,Choice.mass] at hp ⊢
        obtain ⟨z',le,pack⟩ := ih p (by linarith)
        rw [add_comm (p:ℝ) 1]
        exact ⟨i.early+z',add_le_add le_rfl le,Packed.cons hx pack⟩
    | late y =>
      change (p : ℝ) ≤ y+q at hp
      change 0 ≤ y ∧ y ≤ 1 at hx
      by_cases fit : (p : ℝ) ≤ q
      · obtain ⟨z',le,pack⟩ := ih p fit
        have zero : (Choice.late 0).Valid := ⟨le_rfl,zero_le_one⟩
        refine ⟨(Choice.late 0).cost i θ+z',add_le_add (cost_mass i θ hx.1) le,?_⟩
        simpa only [Choice.mass,zero_add] using Packed.cons (i:=i) zero pack
      · have hvalid : (Choice.late ((p:ℝ)-q)).Valid :=
          ⟨by change 0 ≤ (p:ℝ)-q; linarith,by change (p:ℝ)-q ≤ 1; linarith⟩
        have hy : (p:ℝ)-q ≤ y := by linarith
        refine ⟨(Choice.late ((p:ℝ)-q)).cost i θ + z,add_le_add (cost_mass i θ hy) le_rfl,?_⟩
        simpa only [Choice.mass,sub_add_cancel] using Packed.cons (i:=i) hvalid tail

end
end OPR14.Buckets
