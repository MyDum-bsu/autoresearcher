import OPR14.Saddle
import OPR14.Decisions

/-! Exact binary decision problem for a list of groups. The decision rule
takes only observed prices. Both directions of the continuous price
formulation are proved here at the same threshold. -/
set_option autoImplicit false
namespace OPR14.Buckets
noncomputable section
open Finset OPR14.Dual

abbrev Loc (us : List Group) (j : Fin us.length) := Index (us.get j)
abbrev Sets (us : List Group) := ∀ j, Finset (Loc us j)
abbrev Vector (us : List Group) := Field (Loc us)

def c (us : List Group) : Vector us := fun j i => ((us.get j).items.get i).nominal
def D (us : List Group) : Vector us := fun j i => ((us.get j).items.get i).width
def prices (us : List Group) (δ : Vector us) : Vector us :=
  fun j i => c us j i + D us j i * δ j i

def allowed (us : List Group) (S : Sets us) : Prop := ∀ j, (S j).card ≤ (us.get j).quota
def residual (us : List Group) (S : Sets us) (j : Fin us.length) :=
  (us.get j).quota - (S j).card
def fee (us : List Group) (S : Sets us) := ∑ j, earlyCost (us.get j) (S j)

def validReply (us : List Group) (S T : Sets us) : Prop :=
  ∀ j, T j ⊆ univ \ S j ∧ (T j).card = residual us S j

def replyCost (us : List Group) (T : Sets us) (f : Vector us) := ∑ j, ∑ i ∈ T j, f j i

def Game (us : List Group) (g B : ℝ) : Prop :=
  ∃ S : Sets us, allowed us S ∧ ∀ δ ∈ Attack (Loc us) g,
    ∃ T : Sets us, validReply us S T ∧ fee us S + replyCost us T (prices us δ) ≤ B

variable {us : List Group} {g B θ z : ℝ} {S T : Sets us}

theorem observation_policy (us : List Group) (g B : ℝ) :
    Game us g B ↔
      ∃ S : Sets us, allowed us S ∧ ∃ rule : Vector us → Sets us,
        ∀ δ ∈ Attack (Loc us) g, let f := prices us δ
        validReply us S (rule f) ∧ fee us S + replyCost us (rule f) f ≤ B := by
  classical
  constructor
  · rintro ⟨S,hS,win⟩
    let ok := fun f T => validReply us S T ∧ fee us S + replyCost us T f ≤ B
    let rule := fun f => if h : ∃ T, ok f T then Classical.choose h else fun _ => ∅
    refine ⟨S,hS,rule,?_⟩
    intro δ hδ
    have existsT : ∃ T, ok (prices us δ) T := win δ hδ
    change ok (prices us δ) (rule (prices us δ))
    simp only [rule,dite_eq_left existsT]
    exact Classical.choose_spec existsT
  · rintro ⟨S,hS,rule,h⟩
    exact ⟨S,hS,fun δ hδ => ⟨_,h δ hδ⟩⟩

theorem indicator_reply (h : validReply us S T) (δ : Vector us) :
    ∃ y ∈ Fill S (residual us S), payoff (c us) (D us) y δ = replyCost us T (prices us δ) := by
  let y : Vector us := fun j i => if i ∈ T j then 1 else 0
  refine ⟨y,⟨?_,?_,?_⟩,?_⟩
  · intro j i _
    by_cases hi : i ∈ T j <;> simp [y,hi]
  · intro j i hi
    have no : i ∉ T j := fun mem => (mem_sdiff.mp ((h j).1 mem)).2 hi
    exact ite_eq_right no
  · intro j
    simp only [y,sum_ite_mem,univ_inter,sum_const,nsmul_eq_mul,mul_one,(h j).2]
  · unfold payoff replyCost
    refine sum_congr rfl fun j _ => ?_
    simp only [y,mul_ite,mul_one,mul_zero,sum_ite_mem,univ_inter,prices]

theorem achieve_of_game (hg : 0 ≤ g) (win : Game us g B) : Achieves us g B := by
  obtain ⟨S,hS,rule⟩ := win
  have weak (δ) (hδ : δ ∈ Attack (Loc us) g) :
      ∃ y ∈ Fill S (residual us S), payoff (c us) (D us) y δ ≤ B-fee us S := by
    obtain ⟨T,hT,le⟩ := rule δ hδ
    obtain ⟨y,hy,eq⟩ := indicator_reply hT δ
    exact ⟨y,hy,by linarith⟩
  have hd (j i) : 0 ≤ D us j i := Item.width_nonneg _
  obtain ⟨θ,ht,y,hy,le⟩ := minimax_price (c us) (D us) hd hg weak
  let z := fun j => earlyCost (us.get j) (S j) + paid (us.get j) θ (y j)
  have packs (j) : Packed θ (us.get j).items (us.get j).quota (z j) :=
    (packed_iff _ ht _).mpr ⟨S j,hS j,y j,hy.1 j,hy.2.1 j,hy.2.2 j,rfl⟩
  refine ⟨θ,ht,_,Certificate.of_vector θ us z packs,?_⟩
  dsimp only [z]
  rw [sum_add_distrib]
  change g*θ + (fee us S + penalty (c us) (D us) y θ) ≤ B
  linarith

theorem binary_reply (ht : 0 ≤ θ) {y δ : Vector us}
    (hy : y ∈ Fill S (residual us S)) (hδ : δ ∈ Attack (Loc us) g) :
    ∃ T : Sets us, validReply us S T ∧
      replyCost us T (prices us δ) ≤ penalty (c us) (D us) y θ + θ*g := by
  have localStep (j) :
      ∃ R ⊆ univ \ S j, R.card = residual us S j ∧
      (∑ i ∈ R, prices us δ j i) ≤
        (∑ i, lateCost (c us j i) (D us j i) θ (y j i)) + θ * ∑ i, δ j i := by
    have mass : ∑ i ∈ univ \ S j, y j i = (residual us S j:ℝ) := by
      rw [sum_sdiff_eq_sub (subset_univ _),hy.2.2,sum_eq_zero (hy.2.1 j),sub_zero]
    obtain ⟨R,hR,hr,cost⟩ := certificate_completion (c us j) (D us j) θ _ mass
      (fun i _ => hy.1 j i (mem_univ i)) (δ:=δ j) (fun i _ => hδ.1 j i (mem_univ i))
    refine ⟨R,hR,hr,cost.trans (add_le_add ?_ (mul_le_mul_of_nonneg_left ?_ ht))⟩
    · exact sum_le_sum_of_subset_of_nonneg sdiff_subset
        fun i hi _ => late_nonneg ((us.get j).items.get i) θ (hy.1 j i hi).1
    · exact sum_le_sum_of_subset_of_nonneg sdiff_subset fun i hi _ => (hδ.1 j i hi).1
  choose T sub size le using localStep
  refine ⟨T,fun j => ⟨sub j,size j⟩,?_⟩
  have total := sum_le_sum (s:=univ) (fun j _ => le j)
  rw [sum_add_distrib,← mul_sum] at total
  exact total.trans (add_le_add le_rfl (mul_le_mul_of_nonneg_left hδ.2 ht))

theorem game_of_achieve (h : Achieves us g B) : Game us g B := by
  obtain ⟨θ,ht,z,cert,le⟩ := h
  obtain ⟨f,hf,hz⟩ := cert.to_vector
  choose S hS y box off mass cost using fun j => (packed_iff _ ht _).mp (hf j)
  have hy : y ∈ Fill S (residual us S) := ⟨box,off,mass⟩
  have eq : fee us S + penalty (c us) (D us) y θ = z := by
    rw [← hz]
    unfold fee penalty
    rw [← sum_add_distrib]
    exact sum_congr rfl fun j _ => cost j
  refine ⟨S,hS,?_⟩
  intro δ hδ
  obtain ⟨T,hT,ub⟩ := binary_reply ht hy hδ
  exact ⟨T,hT,by linarith⟩

theorem game_iff_price (us : List Group) (B : ℝ) (hg : 0 ≤ g) :
    Game us g B ↔ Achieves us g B := ⟨achieve_of_game hg,game_of_achieve⟩

/-- The approximation result expressed entirely against feasible binary
policies of the game. The decision bound is attained by an actual policy. -/
theorem game_approximation (ok : WellFormed us) (size : 1 ≤ count us)
    (hg : 0 ≤ g) {ε : ℝ} (he : 0 < ε) :
    ∃ U, Static g us U ∧ ∃ A ∈ candidates us g ε U,
      (∀ b ∈ candidates us g ε U, A ≤ b) ∧ Game us g A ∧
      ∀ B, Game us g B → A ≤ (1+ε)*B := by
  obtain ⟨U,hu⟩ := static_exists g ok
  obtain ⟨A,ha,least,sol,ratio⟩ := approximation hg he hu size
  exact ⟨U,hu,A,ha,least,game_of_achieve sol,fun B h => ratio B (achieve_of_game hg h)⟩

end
end OPR14.Buckets
