import OPR14.Segments

/-! Within one width interval each residual prefix is an affine line.
Insert its unique zero if the slope is nonzero. A constant line contributes
no interior event, even when a prefix is identically at the quota. -/
set_option autoImplicit false
namespace OPR14.Scan
noncomputable section
open Finset

def mix (t x y : ℝ) := (1-t)*x + t*y

theorem mix_mono {a b c d t : ℝ} (ht : 0 ≤ t ∧ t ≤ 1) (hle : a ≤ c) (hr : b ≤ d) :
    mix t a b ≤ mix t c d :=
  add_le_add (mul_le_mul_of_nonneg_left hle (sub_nonneg.mpr ht.2))
    (mul_le_mul_of_nonneg_left hr ht.1)

theorem Line.mix_eval (f : Line) (t l u : ℝ) :
    f.atPrice (mix t l u) = mix t (f.atPrice l) (f.atPrice u) := by
  unfold atPrice mix
  ring

theorem Line.side (f : Line) {l u : ℝ} (hlu : l ≤ u)
    (no : f.m ≠ 0 → ¬(l < f.root ∧ f.root < u)) :
    (f.atPrice l ≤ 0 ∧ f.atPrice u ≤ 0) ∨ (0 ≤ f.atPrice l ∧ 0 ≤ f.atPrice u) := by
  unfold atPrice
  rcases lt_trichotomy f.m 0 with neg|zero|pos
  · have mono := mul_le_mul_of_nonpos_left hlu neg.le
    by_cases a : f.m*l+f.b ≤ 0
    · exact Or.inl ⟨a,by linarith⟩
    by_cases b : 0 ≤ f.m*u+f.b
    · exact Or.inr ⟨by linarith,b⟩
    exact (no neg.ne ⟨(lt_div_iff_of_neg neg).mpr (by linarith),
      (div_lt_iff_of_neg neg).mpr (by linarith)⟩).elim
  · rw [zero]
    simp only [zero_mul,zero_add,and_self]
    exact le_total _ _
  · have mono := mul_le_mul_of_nonneg_left hlu pos.le
    by_cases a : f.m*u+f.b ≤ 0
    · exact Or.inl ⟨by linarith,a⟩
    by_cases b : 0 ≤ f.m*l+f.b
    · exact Or.inr ⟨b,by linarith⟩
    exact (no pos.ne' ⟨(lt_div_iff₀ pos).mpr (by linarith),
      (div_lt_iff₀ pos).mpr (by linarith)⟩).elim

def cuts : List Segment → Line → Finset ℝ
  | [], _ => ∅
  | s :: ss, q =>
    let d := q.minus s.length
    let tail := cuts ss d
    if d.m = 0 then tail else insert d.root tail

theorem cuts_size (ss : List Segment) (q : Line) : (cuts ss q).card ≤ ss.length := by
  induction ss generalizing q with
  | nil => simp [cuts]
  | cons s ss ih =>
    simp only [cuts,List.length_cons]
    have h := ih (q.minus s.length)
    split
    · omega
    · exact (card_insert_le _ _).trans (Nat.add_le_add_right h 1)

def ValidLengths (ss : List Segment) (l u : ℝ) : Prop :=
  ∀ s ∈ ss, ∀ x : ℝ, l ≤ x → x ≤ u → 0 ≤ s.length.atPrice x

theorem greedy_zero {ss : List Segment} {θ : ℝ} (ok : ∀ s ∈ ss, 0 ≤ s.length.atPrice θ) :
    greedy θ ss 0 = 0 := by
  induction ss with
  | nil => rfl
  | cons s ss ih =>
    rw [greedy,min_eq_left (ok s List.mem_cons_self)]
    simp only [mul_zero, sub_zero,zero_add]
    exact ih (fun r hr => ok r (List.mem_cons_of_mem _ hr))

theorem mix_mem {t l u : ℝ} (ht : 0 ≤ t ∧ t ≤ 1) (hlu : l ≤ u) :
    l ≤ mix t l u ∧ mix t l u ≤ u := by
  unfold mix
  constructor
  · nlinarith [mul_nonneg ht.1 (sub_nonneg.mpr hlu)]
  · nlinarith [mul_nonneg (sub_nonneg.mpr ht.2) (sub_nonneg.mpr hlu)]

/-- A constructive list of prefix events, under no assumption of strict
sorting or a positive residual quota. -/
theorem greedy_affine {ss : List Segment} {l u t : ℝ} (q : Line)
    (ht : 0 ≤ t ∧ t ≤ 1) (hlu : l ≤ u) (ok : ValidLengths ss l u)
    (gap : ∀ z ∈ cuts ss q, ¬(l < z ∧ z < u)) :
    greedy (mix t l u) ss (q.atPrice (mix t l u)) =
      mix t (greedy l ss (q.atPrice l)) (greedy u ss (q.atPrice u)) := by
  induction ss generalizing q with
  | nil => simp [greedy,mix]
  | cons s ss ih =>
    let d := q.minus s.length
    have not_root : d.m ≠ 0 → ¬(l < d.root ∧ d.root < u) := by
      intro h
      exact gap _ (by simp [cuts,show (q.minus s.length).m ≠ 0 from h,d])
    have tail : ∀ z ∈ cuts ss d, ¬(l < z ∧ z < u) := by
      intro z hz
      apply gap
      change z ∈ if d.m = 0 then cuts ss d else insert d.root (cuts ss d)
      split
      · exact hz
      · exact mem_insert_of_mem hz
    have tok : ValidLengths ss l u := fun r hr => ok r (List.mem_cons_of_mem _ hr)
    have side := d.side hlu not_root
    simp only [d,Line.minus_apply,sub_nonneg,sub_nonpos] at side
    rcases side with low|high
    · have mid := mix_mono ht low.1 low.2
      rw [← q.mix_eval,← s.length.mix_eval] at mid
      have hm := mix_mem ht hlu
      have zero (x : ℝ) (a : l ≤ x) (b : x ≤ u) :=
        greedy_zero (ss:=ss) (θ:=x) (fun r hr => tok r hr x a b)
      simp only [greedy,min_eq_left low.1,min_eq_left low.2,min_eq_left mid,
        sub_self,zero _ le_rfl hlu,zero _ hlu le_rfl,zero _ hm.1 hm.2,add_zero]
      rw [q.mix_eval]
      unfold mix
      ring
    · have mid := mix_mono ht high.1 high.2
      rw [← s.length.mix_eval,← q.mix_eval] at mid
      have step := ih d tok tail
      simp only [d,Line.minus_apply] at step
      simp only [greedy,min_eq_right high.1,min_eq_right high.2,min_eq_right mid]
      rw [step,s.length.mix_eval]
      unfold mix
      ring

end
end OPR14.Scan
