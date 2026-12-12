import OPR14.Relaxed

/-! A single LP estimate suffices. Use an item step τ and price charges
in multiples of nτ. This module reuses the original group recurrence. -/
set_option autoImplicit false
namespace OPR14.Fast
noncomputable section
open Finset OPR14.Buckets OPR14.Relax

def unit (n : ℕ) (ε L : ℝ) := ε*L/(2*n)
def limit (n : ℕ) (ε : ℝ) : ℕ := ⌈4*(n:ℝ)/ε⌉₊ + 2*n

def menu (us : List Group) (g ε L : ℝ) : Finset ℝ :=
  let n := count us
  let τ := unit n ε L
  let K := limit n ε
  let f := fun j => score us g τ K (j*n)
  ((range (K/n+1)).filter (fun j => f j ≤ K)).image (fun j => charge τ (f j))

variable {n : ℕ} {us : List Group} {g ε L τ θ V z A : ℝ}

theorem menu_size (us : List Group) (g ε L : ℝ) :
    (menu us g ε L).card ≤ limit (count us) ε / count us + 1 := by
  unfold menu
  exact card_image_le.trans ((card_filter_le _ _).trans (card_range _).le)

theorem room (hn : 1 ≤ n) (he : 0 < ε) (hl : 0 < L) :
    let τ := unit n ε L
    0 < τ ∧ 2*(n:ℝ)*τ = ε*L ∧ 2*L + ε*L ≤ charge τ (limit n ε) := by
  have pos : (0:ℝ) < n := by exact_mod_cast (show 0 < n from hn)
  have good : 0 < unit n ε L := by unfold unit; positivity
  have exactStep : 2*(n:ℝ)*unit n ε L = ε*L := mul_div_cancel₀ _ (by positivity)
  have bound := mul_le_mul_of_nonneg_right (Nat.le_ceil (4*(n:ℝ)/ε)) good.le
  have e : 4*(n:ℝ)/ε * unit n ε L = 2*L := by unfold unit; field_simp; ring
  rw [e] at bound
  refine ⟨good,exactStep,?_⟩
  rw [limit,charge_add]
  unfold charge
  rw [Nat.cast_mul,Nat.cast_ofNat,exactStep]
  exact add_le_add bound le_rfl

theorem charge_times (τ : ℝ) (n j : ℕ) :
    charge τ (j*n) = charge (n*τ) j := by
  simp only [charge,Nat.cast_mul,mul_assoc]

theorem witness (size : 1 ≤ count us) (hg : 0 < g) (he : 0 < ε) (hl : 0 < L)
    (cert : Certificate θ us z) (ht : 0 ≤ θ) (hi : g*θ+z ≤ 2*L) :
    ∃ a ∈ menu us g ε L, a ≤ g*θ+z+ε*L := by
  let n := count us
  let τ := unit n ε L
  let K := limit n ε
  have hn : 0 < n := size
  have npos : (0:ℝ) < n := by exact_mod_cast hn
  obtain ⟨hu,err,fit⟩ := room size he hl
  have hτ : 0 < τ := hu
  let j := up ((n:ℝ)*τ) (g*θ)
  have cost : g*θ ≤ charge τ (j*n) ∧ charge τ (j*n) ≤ g*θ+n*τ := by
    rw [charge_times]
    exact up_bounds (mul_pos npos hu) (mul_nonneg hg.le ht)
  have inc : θ ≤ price g τ (j*n) := (le_div_iff₀ hg).mpr (by rw [mul_comm];exact cost.1)
  have all : g*θ+z+2*n*τ ≤ charge τ K := by
    rw [show 2*(n:ℝ)*τ = ε*L from err]
    exact (add_le_add hi le_rfl).trans fit
  have budget : z + count us*τ ≤ charge τ K := by
    change z + n*τ ≤ _
    linarith [mul_nonneg hg.le ht,mul_nonneg npos.le hτ.le]
  have compare := spend_bound ht hτ inc cert budget
  have upper : charge τ (score us g τ K (j*n)) ≤ g*θ+z+ε*L := by
    rw [score,charge_add,← err]
    change charge τ (spend _ _ _ _) ≤ z+n*τ at compare
    change _ ≤ g*θ+z+2*n*τ
    linarith [cost.2]
  have fits : score us g τ K (j*n) ≤ K :=
    (charge_le hτ).mp (upper.trans ((add_le_add hi le_rfl).trans fit))
  have idx : j ≤ K/n := (Nat.le_div_iff_mul_le hn).mpr (by unfold score at fits; omega)
  exact ⟨_,mem_image.mpr ⟨j,mem_filter.mpr ⟨mem_range.mpr (Nat.lt_succ_of_le idx),fits⟩,rfl⟩,upper⟩

theorem feasible (size : 1 ≤ count us) (hg : 0 < g) (he : 0 < ε) (hl : 0 < L)
    (h : A ∈ menu us g ε L) : Game us g A := by
  obtain ⟨j,hj,rfl⟩ := mem_image.mp h
  have hu := (room size he hl).1
  exact game_of_achieve ⟨_,score_feasible (us:=us) (k:=j*count us)
    (K:=limit (count us) ε) hg hu (mem_filter.mp hj).2⟩

/-- A single grid in the positive case. L is any attained LP optimum. -/
theorem positive (size : 1 ≤ count us) (hg : 0 < g) (he : 0 < ε) (hl : 0 < L)
    (lp : LP us g L) (low : ∀ b, LP us g b → L ≤ b) :
    ∃ A ∈ menu us g ε L, (∀ b ∈ menu us g ε L, A ≤ b) ∧
      Game us g A ∧ ∀ B, Game us g B → A ≤ (1+ε)*B := by
  have high := twice lp
  obtain ⟨θ,ht,z,cert,hi⟩ := achieve_of_game hg.le high
  obtain ⟨a,ha,cost⟩ := witness size hg he hl cert ht hi
  obtain ⟨w,hw,best⟩ := (menu us g ε L).exists_min_image id ⟨a,ha⟩
  refine ⟨w,hw,best,feasible size hg he hl hw,?_⟩
  intro B hB
  have extra := mul_le_mul_of_nonneg_left (low _ (of_game hg.le hB)) he.le
  rcases le_total (2*L) B with le|le
  · exact (show w ≤ a from best a ha).trans (by linarith)
  obtain ⟨t,hp,b,pack,comp⟩ := achieve_of_game hg.le hB
  obtain ⟨v,hv,val⟩ := witness size hg he hl pack hp (comp.trans le)
  exact (show w ≤ v from best v hv).trans (by linarith)

end
end OPR14.Fast
