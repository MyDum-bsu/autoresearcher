import Mathlib.Analysis.MeanInequalities
import Mathlib.Tactic.Linarith

/-! A sharp deterministic bound for a family of common-threshold decisions.
A threshold strictly omits equal coordinates. The last item uses the all-early
bound, leaving only n-1 factors in the telescoping product. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset

def keep (n : ℕ) : ℝ := 1 - (((n : ℝ)-1)/n)^n

theorem ratio_range {n : ℕ} (hn : 1 ≤ n) :
    0 ≤ ((n:ℝ)-1)/n ∧ ((n:ℝ)-1)/n < 1 := by
  have one : 1 ≤ (n:ℝ) := by exact_mod_cast hn
  have pos : 0 < (n:ℝ) := by linarith
  exact ⟨div_nonneg (by linarith) pos.le,(div_lt_one pos).mpr (by linarith)⟩

theorem keep_pos {n : ℕ} (hn : 1 ≤ n) : 0 < keep n := by
  obtain ⟨lo,hi⟩ := ratio_range hn
  exact sub_pos.mpr (pow_lt_one₀ lo hi (by omega))

theorem product_bound (q : List ℝ) (h : ∀ a ∈ q, 0 ≤ a)
    (hn : 0 < q.length) :
    q.prod ≤ (q.sum / (q.length : ℝ)) ^ q.length := by
  have hp : 0 < (q.length : ℝ) := by exact_mod_cast hn
  have le := Real.geom_mean_le_arith_mean univ (fun _ : Fin q.length => (1 : ℝ)) q.get
    (fun _ _ => zero_le_one) (by simpa) (fun i _ => h _ (List.get_mem _ _))
  have total : ∑ i, q.get i = q.sum := by rw [← List.sum_ofFn,List.ofFn_get]
  have mult : ∏ i, q.get i = q.prod := by rw [← List.prod_ofFn,List.ofFn_get]
  simp only [Real.rpow_one,one_mul,sum_const,card_univ,Fintype.card_fin,nsmul_eq_mul,
    mul_one,total,mult] at le
  have nz := List.prod_nonneg h
  have pp := pow_le_pow_left₀ (Real.rpow_nonneg nz _) le q.length
  rwa [Real.rpow_inv_natCast_pow nz hn.ne'] at pp

variable {ι : Type*} {s : Finset ι} {x C : ι → ℝ} {V T : ℝ}

def Curve (s : Finset ι) (x C : ι → ℝ) (T V : ℝ) : Prop :=
  (∀ r : ℝ, 0 ≤ r → r < 1 →
    V ≤ (∑ i ∈ s, if r < x i then C i else 0) + T/(1-r)) ∧
  ((∀ i ∈ s, 0 < x i) → V ≤ ∑ i ∈ s, C i)

/-- Left endpoints of the intervals on which the strict early set is fixed. -/
def cuts (s : Finset ι) (x : ι → ℝ) : Finset ℝ :=
  insert 0 ((s.image x).filter (· < 1))

theorem cut_range (hx : ∀ i ∈ s, 0 ≤ x i) {r : ℝ} (h : r ∈ cuts s x) :
    0 ≤ r ∧ r < 1 := by
  rcases mem_insert.mp h with rfl|mem
  · exact ⟨le_rfl,zero_lt_one⟩
  obtain ⟨hit,lt⟩ := mem_filter.mp mem
  obtain ⟨i,hi,rfl⟩ := mem_image.mp hit
  exact ⟨hx i hi,lt⟩

/-- A comparison at the finite sweep suffices for every real threshold.
The all-early comparison is needed only when every early mass is positive. -/
theorem curve_of_cuts (ht : 0 ≤ T)
    (atCut : ∀ r ∈ cuts s x, V ≤ (∑ i ∈ s, if r < x i then C i else 0) + T/(1-r))
    (last : (∀ i ∈ s, 0 < x i) → V ≤ ∑ i ∈ s, C i) :
    Curve s x C T V := by
  refine ⟨?_,last⟩
  intro r lo hi
  let left := (cuts s x).filter (· ≤ r)
  have nz : left.Nonempty := ⟨0,mem_filter.mpr ⟨mem_insert_self _ _,lo⟩⟩
  obtain ⟨t,mem,top⟩ := left.exists_max_image id nz
  obtain ⟨hit,le⟩ := mem_filter.mp mem
  refine (atCut t hit).trans (add_le_add ?_
    (div_le_div_of_nonneg_left ht (sub_pos.mpr hi) (sub_le_sub_left le 1)))
  refine le_of_eq (sum_congr rfl fun i hi' => ?_)
  have eq : t < x i ↔ r < x i := by
    refine ⟨fun h => lt_of_not_ge fun bad => h.not_ge (top _ ?_),lt_of_le_of_lt le⟩
    exact mem_filter.mpr ⟨mem_insert_of_mem (mem_filter.mpr
      ⟨mem_image_of_mem _ hi',bad.trans_lt hi⟩),bad⟩
  simp only [eq]

theorem top_bound (ht : 0 ≤ T) (hv : T < V) (h : Curve s x C T V)
    {i : ι} (hi : i ∈ s) (mx : ∀ j ∈ s, x j ≤ x i)
    (hx : ∀ j ∈ s, 0 ≤ x j ∧ x j ≤ 1) :
    0 < x i ∧ V*(1-x i) ≤ T := by
  have key : V*(1-x i) ≤ T := by
    rcases (hx i hi).2.eq_or_lt with e|e
    · simpa [e]
    have b := h.1 (x i) (hx i hi).1 e
    rw [sum_eq_zero (fun j hj => ite_eq_right (not_lt.mpr (mx j hj))),zero_add] at b
    exact (le_div_iff₀ (sub_pos.mpr e)).mp b
  exact ⟨by nlinarith [show 0 < V from ht.trans_lt hv],key⟩

theorem drop_top [DecidableEq ι] (h : Curve s x C T V) {i : ι}
    (hi : i ∈ s) (hp : 0 < x i) (hc : 0 ≤ C i) :
    Curve (s.erase i) x C T (V-C i) := by
  constructor
  · intro r hr hr'
    have le := h.1 r hr hr'
    rw [← add_sum_erase _ _ hi] at le
    split at le <;> linarith
  · intro hx
    have le := h.2 (fun j hj => by
      by_cases e : j = i
      · exact e.symm ▸ hp
      · exact hx j (mem_erase.mpr ⟨e,hj⟩))
    rw [← add_sum_erase _ _ hi] at le
    linarith

/-- Descending early masses give successive residual ratios. If the comparison
reaches the late cost, pad with ones. At the last item no ratio is needed. -/
theorem ratios {m : ℕ} (hs : s.card = m+1)
    (hc : ∀ i ∈ s, 0 ≤ C i) (hx : ∀ i ∈ s, 0 ≤ x i ∧ x i ≤ 1)
    (ht : 0 ≤ T) (hv : T ≤ V) (h : T < V → Curve s x C T V) :
    ∃ q : List ℝ, q.length = m ∧ (∀ a ∈ q, 0 ≤ a) ∧ q.sum ≤ (m:ℝ) ∧
      T ≤ V*q.prod ∧
      V ≤ (∑ i ∈ s, C i*x i) + T + T*((m:ℝ)-q.sum) := by
  classical
  induction m generalizing s V with
  | zero =>
    obtain ⟨i,rfl⟩ := card_eq_one.mp hs
    have ci := hc i (mem_singleton_self i)
    have xi := (hx i (mem_singleton_self i)).1
    refine ⟨[],rfl,by simp,by simp,by simpa,?_⟩
    simp only [sum_singleton,List.sum_nil,Nat.cast_zero]
    rcases hv.eq_or_lt with e|lt
    · linarith [mul_nonneg ci xi]
    obtain ⟨xp,le⟩ := top_bound ht lt (h lt) (mem_singleton_self i) (by simp) hx
    have full := (h lt).2 (by simpa)
    rw [sum_singleton] at full
    linarith [mul_le_mul_of_nonneg_right full xi]
  | succ m ih =>
    rcases hv.eq_or_lt with e|lt
    · refine ⟨List.replicate (m+1) 1,List.length_replicate,?_,?_,?_,?_⟩
      · intro a ha
        rw [(List.mem_replicate.mp ha).2]
        exact zero_le_one
      · simp [List.sum_replicate]
      · simp [List.prod_replicate,hv]
      · have pos : 0 ≤ ∑ i ∈ s, C i*x i :=
          sum_nonneg fun i hi => mul_nonneg (hc i hi) (hx i hi).1
        rw [List.sum_replicate,nsmul_eq_mul,mul_one]
        linarith
    obtain ⟨i,hi,mx⟩ := exists_max_image s x (card_pos.mp (by omega))
    obtain ⟨xp,le⟩ := top_bound ht lt (h lt) hi mx hx
    have vp := ht.trans_lt lt
    let v := max T (V-C i)
    have low : T ≤ v := le_max_left _ _
    have high : v ≤ V := max_le hv (sub_le_self _ (hc i hi))
    have smaller : T < v → Curve (s.erase i) x C T v := by
      intro hlt
      have e : v = V-C i := max_eq_right (by
        by_contra! bad
        rw [show v = T from max_eq_left bad.le] at hlt
        exact (lt_irrefl _ hlt))
      rw [e]
      exact drop_top (h lt) hi xp (hc i hi)
    obtain ⟨q,len,nz,sz,prod,sum⟩ := ih (s:=s.erase i)
      (by rw [card_erase_of_mem hi,hs]; omega)
      (fun _ hj => hc _ (mem_of_mem_erase hj)) (fun _ hj => hx _ (mem_of_mem_erase hj))
      low smaller
    have unit : V*(v/V) = v := mul_div_cancel₀ _ vp.ne'
    have nn : 0 ≤ v/V := div_nonneg (ht.trans low) vp.le
    refine ⟨v/V :: q,by simp [len],?_,?_,?_,?_⟩
    · intro a ha
      rcases List.mem_cons.mp ha with rfl|ha
      · exact nn
      · exact nz _ ha
    · rw [List.sum_cons,Nat.cast_succ]
      linarith [(div_le_one vp).mpr high]
    · rwa [List.prod_cons,← mul_assoc,unit]
    · have gap := mul_le_mul_of_nonneg_right
        (show V-v ≤ C i by linarith [show V-C i ≤ v from le_max_right _ _]) xp.le
      have loss := mul_le_mul_of_nonneg_right le
        (sub_nonneg.mpr ((div_le_one vp).mpr high))
      have eq : V*(1-x i)*(1-v/V) = (V-v)*(1-x i) := by
        linear_combination (x i-1)*unit
      rw [eq] at loss
      rw [← add_sum_erase s _ hi,List.sum_cons,Nat.cast_succ]
      linarith

/-- No averaging over an infinite policy space. There are m ratios and
one slack. The product of those m+1 numbers is bounded by AM-GM. -/
theorem curve_bound (ne : s.Nonempty)
    (hc : ∀ i ∈ s, 0 ≤ C i) (hx : ∀ i ∈ s, 0 ≤ x i ∧ x i ≤ 1)
    (ht : 0 ≤ T) (hv : 0 ≤ V) (h : Curve s x C T V) :
    keep s.card * V ≤ (∑ i ∈ s, C i*x i) + T := by
  have size := card_pos.mpr ne
  let m := s.card-1
  have hs : s.card = m+1 := by unfold m; omega
  have one : 1 ≤ (s.card : ℝ) := by exact_mod_cast Nat.succ_le_of_lt size
  unfold keep
  by_cases high : V ≤ T
  · have pos : 0 ≤ ∑ i ∈ s, C i*x i :=
      sum_nonneg fun i hi => mul_nonneg (hc i hi) (hx i hi).1
    have nn := pow_nonneg (div_nonneg (sub_nonneg.mpr one) (Nat.cast_nonneg s.card)) s.card
    linarith [mul_nonneg nn hv]
  obtain ⟨q,len,nn,sz,prod,sum⟩ := ratios hs hc hx ht (le_of_not_ge high) (fun _ => h)
  let w := (m:ℝ)-q.sum
  have hw : 0 ≤ w := sub_nonneg.mpr sz
  have key := product_bound (w::q) (fun a ha => by
    rcases List.mem_cons.mp ha with rfl|ha
    · exact hw
    · exact nn _ ha) (by simp)
  rw [List.length_cons,len,← hs,List.sum_cons,List.prod_cons] at key
  have eq : w+q.sum = (s.card:ℝ)-1 := by rw [hs,Nat.cast_succ]; unfold w; ring
  rw [eq] at key
  have loss : T*w ≤ (((s.card:ℝ)-1)/s.card)^s.card * V := by
    calc
      _ ≤ V*q.prod*w := mul_le_mul_of_nonneg_right prod hw
      _ = w*q.prod*V := by ring
      _ ≤ _ := mul_le_mul_of_nonneg_right key hv
  unfold w at loss
  linarith

end
end OPR14.Relax
