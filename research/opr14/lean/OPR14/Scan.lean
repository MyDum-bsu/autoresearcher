import OPR14.Cells

/-! A finite union of local prefix events suffices, with no product of
first-stage choices in the grid. The price charge is added exactly once. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset

structure OptionData where
  fee : ℝ
  quota : ℝ
  parts : List Segment

def OptionData.cost (o : OptionData) (θ : ℝ) := o.fee + greedy θ o.parts o.quota

def OptionData.events (o : OptionData) := cuts o.parts (Line.constant o.quota)

def OptionData.Valid (o : OptionData) (a b : ℝ) : Prop :=
  Sorted o.parts ∧ ValidLengths o.parts a b ∧ 0 ≤ o.quota ∧
    ∀ θ : ℝ, a ≤ θ → θ ≤ b → o.quota ≤ Capacity θ o.parts

variable {ι : Type} (G : Finset ι) (opts : ι → Finset OptionData)

/-- Only one group and one option at a time enter the union. -/
def grid (a b : ℝ) : Finset ℝ :=
  insert a (insert b ((G.biUnion fun j => (opts j).biUnion OptionData.events).filter
    fun θ => a ≤ θ ∧ θ ≤ b))

def value (g θ : ℝ) (σ : ι → OptionData) :=
  g*θ + ∑ i ∈ G, (σ i).cost θ

theorem bracket {K : Finset ℝ} {a b θ : ℝ} (ha : a ∈ K) (hb : b ∈ K)
    (hθ : a ≤ θ ∧ θ ≤ b) :
    ∃ l ∈ K, ∃ u ∈ K, a ≤ l ∧ l ≤ u ∧ u ≤ b ∧ (∀ z ∈ K, ¬(l < z ∧ z < u)) ∧
    ∃ t : ℝ, (0 ≤ t ∧ t ≤ 1) ∧ θ = mix t l u := by
  obtain ⟨l,hl,hmax⟩ := (K.filter fun x => x ≤ θ).exists_max_image id
    ⟨a, mem_filter.mpr ⟨ha,hθ.1⟩⟩
  obtain ⟨u,hu,hmin⟩ := (K.filter fun x => θ ≤ x).exists_min_image id
    ⟨b, mem_filter.mpr ⟨hb,hθ.2⟩⟩
  obtain ⟨lk,lt⟩ := mem_filter.mp hl
  obtain ⟨uk,tu⟩ := mem_filter.mp hu
  have alu : a ≤ l := hmax _ (mem_filter.mpr ⟨ha,hθ.1⟩)
  have uub : u ≤ b := hmin _ (mem_filter.mpr ⟨hb,hθ.2⟩)
  refine ⟨l,lk,u,uk,alu,lt.trans tu,uub,?_,?_⟩
  · intro z hz hz'
    rcases le_total z θ with left|right
    · exact hz'.1.not_ge (hmax _ (mem_filter.mpr ⟨hz,left⟩))
    · exact hz'.2.not_ge (hmin _ (mem_filter.mpr ⟨hz,right⟩))
  · rcases (lt.trans tu).eq_or_lt with eq|strict
    · refine ⟨0,by norm_num,?_⟩
      unfold mix
      linarith
    · have pos := sub_pos.mpr strict
      refine ⟨(θ-l)/(u-l),⟨div_nonneg (sub_nonneg.mpr lt) pos.le,
        (div_le_one pos).mpr (by linarith)⟩,?_⟩
      unfold mix
      field_simp
      ring

variable {G opts} {a b g θ : ℝ}

theorem grid_range (hab : a ≤ b) {t : ℝ} (ht : t ∈ grid G opts a b) :
    a ≤ t ∧ t ≤ b := by
  simp only [grid,mem_insert,mem_filter] at ht
  rcases ht with rfl | rfl | h
  · exact ⟨le_rfl,hab⟩
  · exact ⟨hab,le_rfl⟩
  · exact h.2

/-- Freeze the options of any feasible solution. One adjacent knot is no
more expensive. The solver may then reoptimize each group independently. -/
theorem move_to_grid (g : ℝ) (hθ : a ≤ θ ∧ θ ≤ b)
    (ok : ∀ i ∈ G, ∀ o ∈ opts i, o.Valid a b)
    (σ : ι → OptionData) (allow : ∀ i ∈ G, σ i ∈ opts i) :
    ∃ x ∈ grid G opts a b, value G g x σ ≤ value G g θ σ := by
  let K := grid G opts a b
  have ha : a ∈ K := by simp [K,grid]
  have hb : b ∈ K := by simp [K,grid]
  obtain ⟨l,hl,u,hu,al,lu,ub,empty,t,ht,he⟩ := bracket ha hb hθ
  have aff (i) (hi : i ∈ G) :
      (σ i).cost θ = mix t ((σ i).cost l) ((σ i).cost u) := by
    have lengths : ValidLengths (σ i).parts l u := by
      intro s hs z hz hz'
      exact (ok i hi _ (allow i hi)).2.1 s hs z (al.trans hz) (hz'.trans ub)
    have no : ∀ z ∈ (σ i).events, ¬(l < z ∧ z < u) := by
      intro z hz between
      apply empty z _ between
      exact mem_insert_of_mem (mem_insert_of_mem (mem_filter.mpr
        ⟨mem_biUnion.mpr ⟨i,hi,mem_biUnion.mpr ⟨σ i,allow i hi,hz⟩⟩,
          al.trans between.1.le,between.2.le.trans ub⟩))
    have h := greedy_affine (Line.constant (σ i).quota) ht lu lengths no
    simp only [Line.constant_apply] at h
    unfold OptionData.cost
    rw [he,h]
    unfold mix
    ring
  have equal : value G g θ σ = mix t (value G g l σ) (value G g u σ) := by
    unfold value
    rw [sum_congr rfl aff]
    rw [he]
    simp only [mix,sum_add_distrib,← mul_sum]
    ring
  rw [equal]
  rcases le_total (value G g l σ) (value G g u σ) with h|h
  · exact ⟨l,hl,(mix_mem ht h).1⟩
  · refine ⟨u,hu,?_⟩
    unfold mix
    nlinarith [mul_nonneg (sub_nonneg.mpr ht.2) (sub_nonneg.mpr h)]

/-- Finite knot enumeration solves the union of sorted segment problems on
one width interval, including a degenerate interval. It even beats arbitrary
feasible fills of all competing options. -/
theorem exact_scan (g : ℝ) (hab : a ≤ b) (nonempty : ∀ i, (opts i).Nonempty)
    (ok : ∀ i ∈ G, ∀ o ∈ opts i, o.Valid a b) :
    ∃ x ∈ grid G opts a b, ∃ σ : ι → OptionData,
      (∀ i ∈ G, σ i ∈ opts i ∧
        Filled x (σ i).parts (σ i).quota (greedy x (σ i).parts (σ i).quota) ∧
        ∀ o ∈ opts i, (σ i).cost x ≤ o.cost x) ∧
      ∀ θ : ℝ, a ≤ θ → θ ≤ b → ∀ τ : ι → OptionData, (∀ i ∈ G, τ i ∈ opts i) →
        ∀ z : ι → ℝ, (∀ i ∈ G, Filled θ (τ i).parts (τ i).quota (z i)) →
        value G g x σ ≤ g*θ + ∑ i ∈ G, ((τ i).fee + z i) := by
  classical
  have best (x : ℝ) (i : ι) : ∃ o ∈ opts i, ∀ r ∈ opts i, o.cost x ≤ r.cost x :=
    (opts i).exists_min_image (fun o => o.cost x) (nonempty i)
  choose pick mem cheap using best
  have hK : (grid G opts a b).Nonempty := ⟨a,by simp [grid]⟩
  obtain ⟨x,hx,least⟩ := (grid G opts a b).exists_min_image (fun x => value G g x (pick x)) hK
  obtain ⟨h1,h2⟩ := grid_range hab hx
  refine ⟨x,hx,pick x,?_,?_⟩
  · intro i hi
    obtain ⟨_,caps,hq,room⟩ := ok i hi _ (mem x i)
    exact ⟨mem x i,greedy_feasible (fun s hs => caps s hs x h1 h2) hq (room x h1 h2),cheap x i⟩
  · intro θ hθ hθ' τ allow z fill
    obtain ⟨y,hy,le⟩ := move_to_grid g ⟨hθ,hθ'⟩ ok τ allow
    calc
      _ ≤ value G g y (pick y) := least y hy
      _ ≤ value G g y τ := add_le_add_right
        (sum_le_sum fun i hi => cheap y i (τ i) (allow i hi)) _
      _ ≤ value G g θ τ := le
      _ ≤ _ := by
        unfold value OptionData.cost
        gcongr with i hi
        exact greedy_optimal (ok i hi _ (allow i hi)).1 (fill i hi)

end
end OPR14.Scan
