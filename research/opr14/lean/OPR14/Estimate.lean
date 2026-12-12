import OPR14.Clipped

/-! The LP estimate is the minimum of a finite price scan with exactly one
option per group. All price cells are those of the original exact scan. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset OPR14.Buckets OPR14.Scan

theorem sorted_pair (u : Group) (a : ℝ) :
    ∃ ts, Sorted ts ∧ ∃ ss, Clipped u a univ ss ∧ ss.Perm ts := by
  obtain ⟨ss,pack⟩ := clipped_exists u a univ
  obtain ⟨ts,hp,sort⟩ := sorted_exists ss
  exact ⟨ts,sort,ss,pack,hp⟩

def clipped (u : Group) (a : ℝ) : OptionData :=
  ⟨0,u.quota,Classical.choose (sorted_pair u a)⟩

variable {u : Group} {a b θ g B : ℝ} {p : ℝ × ℝ} {us : List Group}

theorem clip_valid (ok : u.quota ≤ u.items.length) (cell : Stratum (width u) a b) :
    (clipped u a).Valid a b := by
  obtain ⟨sort,ss,h,perm⟩ := Classical.choose_spec (sorted_pair u a)
  refine ⟨sort,fun s hs => h.lengths cell s (perm.mem_iff.mpr hs),Nat.cast_nonneg _,?_⟩
  intro t _ _
  simpa only [clipped,← perm_capacity perm,h.room,card_univ,Index,Fintype.card_fin,Nat.cast_le]
    using ok

theorem clip_fill (ok : u.quota ≤ u.items.length) (cell : Stratum (width u) a b)
    (ha : a ≤ θ) (hb : θ ≤ b) :
    ∃ x y, Row x y u.quota ∧ earlySum u x + paid u θ y ≤ (clipped u a).cost θ := by
  obtain ⟨_,ss,h,perm⟩ := Classical.choose_spec (sorted_pair u a)
  obtain ⟨_,lengths,pos,room⟩ := clip_valid ok cell
  have best := greedy_feasible (fun s hs => lengths s hs θ ha hb) pos (room θ ha hb)
  obtain ⟨x,y,ok,mass,cost⟩ := h.decode cell ha hb (perm_filled perm.symm best)
  refine ⟨x,y,⟨fun i => ok i (mem_univ _),mass⟩,?_⟩
  unfold bill at cost
  rw [sum_add_distrib] at cost
  rw [OptionData.cost,show (clipped u a).fee = 0 from rfl,zero_add]
  exact cost

theorem clip_le (cell : Stratum (width u) a b)
    (ha : a ≤ θ) (hb : θ ≤ b) {x y : Index u → ℝ} (row : Row x y u.quota) :
    (clipped u a).cost θ ≤ earlySum u x + paid u θ y := by
  obtain ⟨sort,ss,h,perm⟩ := Classical.choose_spec (sorted_pair u a)
  obtain ⟨z,cost,fill⟩ := h.encode cell ha hb row
  rw [row.2] at fill
  unfold bill at cost
  rw [sum_add_distrib] at cost
  rw [OptionData.cost,show (clipped u a).fee = 0 from rfl,zero_add]
  exact (greedy_optimal sort (perm_filled perm fill)).trans cost

def schedule (us : List Group) (a : ℝ) (j : Fin us.length) := clipped (us.get j) a
def events (us : List Group) (p : ℝ × ℝ) :=
  grid univ (fun j => {schedule us p.1 j}) p.1 p.2

theorem events_count (us : List Group) (p : ℝ × ℝ) :
    (events us p).card ≤ 2*count us + 2 := by
  classical
  unfold events grid
  refine (card_insert_le _ _).trans (Nat.add_le_add_right
    ((card_insert_le _ _).trans (Nat.add_le_add_right ?_ _)) _)
  refine (card_filter_le _ _).trans (card_biUnion_le.trans ?_)
  rw [count_sum,mul_sum]
  refine sum_le_sum fun j _ => ?_
  rw [singleton_biUnion]
  obtain ⟨_,ss,h,perm⟩ := Classical.choose_spec (sorted_pair (us.get j) p.1)
  refine (cuts_size _ _).trans ?_
  simp only [schedule,clipped,← perm.length_eq,h.size,card_univ,Index,Fintype.card_fin]
  exact le_rfl

def score (us : List Group) (g : ℝ) (p : ℝ × ℝ) (θ : ℝ) :=
  value univ g θ (schedule us p.1)

theorem price_feasible (ok : WellFormed us) (g : ℝ) (hp : p ∈ cells us)
    (hθ : θ ∈ events us p) : LP us g (score us g p θ) := by
  obtain ⟨ha,hb⟩ := grid_range (cell_mem.mp hp).2.2.1 hθ
  choose x y h le using fun j => clip_fill (ok.get j) (cell_stratum hp j) ha hb
  refine ⟨θ,(widths_nonneg (cell_mem.mp hp).1).trans ha,x,y,h,?_⟩
  have key := sum_le_sum (s:=univ) (fun j _ => le j)
  rw [sum_add_distrib] at key
  unfold Early Late score schedule value
  linarith

theorem price_le (ok : WellFormed us) (g : ℝ) (hp : p ∈ cells us) (ha : p.1 ≤ θ)
    (hb : θ ≤ p.2) {x y : Buckets.Vector us} (row : ∀ j, Row (x j) (y j) (us.get j).quota) :
    ∃ w ∈ events us p, score us g p w ≤ Early us x + Late us g θ y := by
  have valid : ∀ j ∈ univ, ∀ o ∈ ({schedule us p.1 j} : Finset OptionData), o.Valid p.1 p.2 := by
    intro j _ o ho
    rw [mem_singleton.mp ho]
    exact clip_valid (ok.get j) (cell_stratum hp j)
  obtain ⟨w,mem,le⟩ := move_to_grid g ⟨ha,hb⟩ valid (schedule us p.1)
    (fun _ _ => mem_singleton_self _)
  refine ⟨w,mem,le.trans ?_⟩
  have cmp := sum_le_sum (s:=univ) (fun j _ => clip_le (cell_stratum hp j) ha hb (row j))
  rw [sum_add_distrib] at cmp
  unfold Early Late schedule value
  linarith

theorem comparison (ok : WellFormed us) (hg : 0 ≤ g) (lp : LP us g B) :
    ∃ p ∈ cells us, ∃ t ∈ events us p, score us g p t ≤ B := by
  obtain ⟨θ,ht,x,y,row,le⟩ := lp
  have hw : (0:ℝ) ∈ widths us := mem_insert_self _ _
  obtain ⟨u,hu,top⟩ := (widths us).exists_max_image id ⟨_,hw⟩
  rcases le_total θ u with lt|gt
  · obtain ⟨a,ha,b,hb,_,ab,_,no,t,unit,eq⟩ := bracket hw hu ⟨ht,lt⟩
    have h : (a,b) ∈ cells us := cell_mem.mpr ⟨ha,hb,ab,no⟩
    have between : a ≤ θ ∧ θ ≤ b := eq.symm ▸ mix_mem unit ab
    obtain ⟨w,mem,cost⟩ := price_le ok g h between.1 between.2 row
    exact ⟨_,h,_,mem,cost.trans le⟩
  · have h : (u,u) ∈ cells us := cell_mem.mpr
      ⟨hu,hu,le_rfl,fun _ _ h' => h'.1.not_ge h'.2.le⟩
    obtain ⟨w,mem,cost⟩ := price_le ok g h (θ:=u) le_rfl le_rfl row
    have late : Late us g u y ≤ Late us g θ y := by
      refine add_le_add (mul_le_mul_of_nonneg_left gt hg) (sum_le_sum fun j _ => ?_)
      refine sum_le_sum fun i _ => ?_
      obtain ⟨xn,_,cap⟩ := (row j).1 i
      have upper : width (us.get j) i ≤ u := top _ (width_in us j i)
      have zero := mul_le_of_le_one_right (Item.width_nonneg ((us.get j).items.get i))
        (show y j i ≤ 1 by linarith)
      have lim := zero.trans upper
      rw [lateCost,lateCost,max_eq_left (sub_nonpos.mpr lim),max_eq_left (sub_nonpos.mpr (lim.trans gt))]
    exact ⟨_,h,_,mem,cost.trans ((add_le_add le_rfl late).trans le)⟩

def Estimate (us : List Group) (g L : ℝ) : Prop :=
  (∃ p ∈ cells us, ∃ t ∈ events us p, score us g p t = L) ∧
  LP us g L ∧ ∀ b, LP us g b → L ≤ b

theorem estimate_exists (ok : WellFormed us) (hg : 0 ≤ g) : ∃ L, Estimate us g L := by
  classical
  have nonempty (p : ℝ × ℝ) : (events us p).Nonempty :=
    ⟨_,mem_insert_self _ _⟩
  choose w hw best using fun p => (events us p).exists_min_image (score us g p) (nonempty p)
  obtain ⟨p,hp,least⟩ := (cells us).exists_min_image (fun p => score us g p (w p)) ⟨_,origin us⟩
  refine ⟨_,⟨p,hp,w p,hw p,rfl⟩,price_feasible ok g hp (hw p),?_⟩
  intro B lp
  obtain ⟨s,hs,t,mem,le⟩ := comparison ok hg lp
  exact (least s hs).trans ((best s t mem).trans le)

end
end OPR14.Relax
