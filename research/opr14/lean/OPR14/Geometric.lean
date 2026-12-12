import OPR14.Relaxed

/-! Matching examples at every ground-set size. The list is in decreasing
width order. Scaling the largest width allows integer input data. -/
set_option autoImplicit false
namespace OPR14.Relax
noncomputable section
open Finset OPR14.Buckets

def ladder (r : ℝ) (hr : 0 ≤ r ∧ r < 1) : ℕ → (D : ℝ) → 0 ≤ D → List Item
  | 0, D, hd => [⟨D,0,D,hd,le_rfl,hd⟩]
  | k+1, D, hd =>
    ⟨D*(1-r),0,D,mul_nonneg hd (sub_nonneg.mpr hr.2.le),le_rfl,hd⟩ ::
      ladder r hr k (D*r) (mul_nonneg hd hr.1)

def full (xs : List Item) : Group := ⟨xs,xs.length⟩

variable {r D θ z q : ℝ} {hr : 0 ≤ r ∧ r < 1} {hd : 0 ≤ D} {xs : List Item}

theorem ladder_size (k : ℕ) : (ladder r hr k D hd).length = k+1 := by
  induction k generalizing D with
  | zero => rfl
  | succ k ih => rw [ladder,List.length_cons,ih]

theorem pack_capacity (h : Packed θ xs q z) : q ≤ xs.length := by
  induction h with
  | nil => simp
  | cons hx _ ih =>
    rw [List.length_cons,Nat.cast_succ]
    linarith [hx.2]

theorem full_cons {i : Item} (h : Packed θ (i::xs) ↑(i::xs).length z) :
    ∃ v, Packed θ xs xs.length v ∧
      (z = i.early + v ∨ z = lateCost i.nominal i.width θ 1 + v) := by
  generalize e : ((i::xs).length:ℝ) = a at h
  cases h with
  | @cons _ _ x q w hx tail =>
    have bound := pack_capacity tail
    rw [List.length_cons,Nat.cast_succ] at e
    have eq : q = xs.length := by linarith [hx.2]
    have one : x.mass = 1 := by linarith
    refine ⟨w,eq ▸ tail,?_⟩
    cases x with
    | buy => exact Or.inl rfl
    | late y =>
      change y = 1 at one
      rw [one]
      exact Or.inr rfl

theorem ladder_lower (k : ℕ) (ht : 0 ≤ θ)
    (h : Packed θ (ladder r hr k D hd) (ladder r hr k D hd).length z) : D ≤ θ+z := by
  induction k generalizing D z with
  | zero =>
    rw [ladder] at h
    obtain ⟨v,p,e⟩ := full_cons h
    simp only [lateCost,mul_one,zero_add] at e
    rcases e with e|e <;> linarith [p.nonneg.2,le_max_right (0:ℝ) (D-θ)]
  | succ k ih =>
    rw [ladder] at h
    obtain ⟨v,p,e⟩ := full_cons h
    simp only [lateCost,mul_one,zero_add] at e
    rcases e with e|e
    · linarith [ih p]
    · linarith [p.nonneg.2,le_max_right (0:ℝ) (D-θ)]

theorem ladder_early (k : ℕ) :
    Packed 0 (ladder r hr k D hd) (ladder r hr k D hd).length D := by
  have valid : Choice.buy.Valid := ⟨zero_le_one,le_rfl⟩
  induction k generalizing D with
  | zero =>
    rw [ladder]
    simpa [Choice.mass,Choice.cost] using
      Packed.cons (i:=⟨D,0,D,hd,le_rfl,hd⟩) valid (Packed.nil (θ:=0))
  | succ k ih =>
    rw [ladder,List.length_cons,Nat.cast_succ,add_comm _ (1:ℝ)]
    have pack := Packed.cons
      (i:=⟨D*(1-r),0,D,mul_nonneg hd (sub_nonneg.mpr hr.2.le),le_rfl,hd⟩)
      valid (ih (hd:=mul_nonneg hd hr.1))
    simp only [Choice.cost,Choice.mass] at pack
    rwa [show D*(1-r)+D*r = D by ring] at pack

theorem ladder_value (k : ℕ) (b : ℝ) :
    Game [full (ladder r hr k D hd)] 1 b ↔ D ≤ b := by
  constructor
  · intro win
    obtain ⟨t,ht,w,cert,le⟩ := achieve_of_game zero_le_one win
    obtain ⟨f,hf,hw⟩ := cert.to_vector
    have pack := hf ⟨0,by simp⟩
    have eq : w = f ⟨0,by simp⟩ := by
      rw [← hw]
      erw [Fin.sum_univ_succ]
      simp
    rw [one_mul,eq] at le
    exact (ladder_lower k ht pack).trans le
  · intro le
    have pack : Packed 0 (full (ladder r hr k D hd)).items
        (full (ladder r hr k D hd)).quota D := ladder_early k
    have cert := Certificate.cons pack Certificate.nil
    exact game_of_achieve ⟨0,le_rfl,_,cert,by linarith⟩

/-- One mixed purchase per position, preserving order and item identity. -/
inductive Mixed (θ : ℝ) : List Item → ℝ → Prop
  | nil : Mixed θ [] 0
  | cons {i : Item} {xs : List Item} {x y z : ℝ}
      (hx : 0 ≤ x) (hy : 0 ≤ y) (sum : x+y = 1)
      (tail : Mixed θ xs z) :
      Mixed θ (i::xs) (i.early*x + lateCost i.nominal i.width θ y + z)

theorem Mixed.vector (m : Mixed θ xs z) :
    ∃ x y : Fin xs.length → ℝ, Row x y xs.length ∧
      (∑ i, ((xs.get i).early*x i + lateCost (xs.get i).nominal (xs.get i).width θ (y i))) = z := by
  induction m with
  | nil => exact ⟨0,0,by simp [Row],by simp⟩
  | @cons i xs x y w hx hy sum _ ih =>
    obtain ⟨u,v,h,cost⟩ := ih
    let a : Fin (xs.length+1) → ℝ := Fin.cons x u
    let b : Fin (xs.length+1) → ℝ := Fin.cons y v
    refine ⟨a,b,⟨?_,?_⟩,?_⟩
    · intro j
      refine Fin.cases ?_ ?_ j
      · exact ⟨hx,hy,sum.le⟩
      · intro k
        simpa [a,b] using h.1 k
    · erw [Fin.sum_univ_succ]
      simp only [a,b,Fin.cons_zero,Fin.cons_succ,sum,h.2,List.length_cons,Nat.cast_succ]
      ring
    · erw [Fin.sum_univ_succ]
      simp only [a,b,Fin.cons_zero,Fin.cons_succ,List.get_cons_zero]
      exact congrArg (_ + ·) cost

theorem Mixed.feasible (ht : 0 ≤ θ) (m : Mixed θ xs z) : LP [full xs] 1 (θ+z) := by
  obtain ⟨x,y,h,cost⟩ := m.vector
  let a : Buckets.Vector [full xs] := @Fin.cons 0
    (fun j => Loc [full xs] j → ℝ) x (fun i => Fin.elim0 i)
  let b : Buckets.Vector [full xs] := @Fin.cons 0
    (fun j => Loc [full xs] j → ℝ) y (fun i => Fin.elim0 i)
  refine ⟨θ,ht,a,b,?_,?_⟩
  · intro j
    refine Fin.cases ?_ (fun i => Fin.elim0 i) j
    exact h
  · unfold Early Late
    erw [Fin.sum_univ_succ,Fin.sum_univ_succ]
    rw [sum_add_distrib] at cost
    erw [Fin.sum_univ_zero]
    simp only [add_zero,one_mul]
    change earlySum (full xs) x + (θ + paid (full xs) θ y) ≤ _
    change earlySum (full xs) x + paid (full xs) θ y = z at cost
    linarith

theorem ladder_fraction (k : ℕ) (pos : k = 0 ∨ 0 < r) (d : 0 < D) :
    let t := D*r^k
    Mixed t (ladder r hr k D hd) (D-t-k*(1-r)*t) := by
  induction k generalizing D with
  | zero =>
    dsimp
    have pack := Mixed.cons (θ:=D) (i:=⟨D,0,D,hd,le_rfl,hd⟩) (x:=0) (y:=1)
      le_rfl zero_le_one (by norm_num) Mixed.nil
    simpa [lateCost,ladder] using pack
  | succ k ih =>
    have rp := pos.resolve_left (Nat.succ_ne_zero _)
    let t := D*r^(k+1)
    have eq : D*r*r^k = t := by unfold t; rw [pow_succ]; ring
    have tail := ih (hd:=mul_nonneg hd hr.1) (Or.inr rp) (mul_pos d rp)
    dsimp only at tail ⊢
    rw [eq] at tail
    have hi := pow_le_one₀ hr.1 hr.2.le (n:=k+1)
    have pack := Mixed.cons
      (i:=⟨D*(1-r),0,D,mul_nonneg hd (sub_nonneg.mpr hr.2.le),le_rfl,hd⟩)
      (sub_nonneg.mpr hi) (pow_nonneg hr.1 (k+1)) (sub_add_cancel _ _) tail
    have free : lateCost 0 D t (r^(k+1)) = 0 := by simp [lateCost,t]
    rw [ladder,Nat.cast_succ]
    simp only [free] at pack
    convert pack using 1
    unfold t
    ring

def geometric {n : ℕ} (hn : 1 ≤ n) (D : ℝ) (d : 0 < D) :=
  full (ladder (((n:ℝ)-1)/n) (ratio_range hn) (n-1) D d.le)

/-- Exact decision thresholds on the specified geometric list. -/
theorem sharp_ladder {n : ℕ} (hn : 1 ≤ n) (d : 0 < D) :
    let u := geometric hn D d
    u.items.length = n ∧ u.quota = n ∧
      (∀ B, Game [u] 1 B ↔ D ≤ B) ∧ (∀ B, LP [u] 1 B ↔ keep n * D ≤ B) := by
  intro u
  let k := n-1
  have size : k+1 = n := by unfold k; omega
  have one : 1 ≤ (n:ℝ) := by exact_mod_cast hn
  have pos : 0 < (n:ℝ) := by linarith
  let r := ((n:ℝ)-1)/n
  have hr : 0 ≤ r ∧ r < 1 := ratio_range hn
  have rp : k = 0 ∨ 0 < r := by
    by_cases a : k = 0
    · exact Or.inl a
    have two : 1 < (n:ℝ) := by exact_mod_cast (show 1 < n by omega)
    exact Or.inr (div_pos (by linarith) pos)
  have len : u.items.length = n := (ladder_size (hr:=hr) (hd:=d.le) k).trans size
  have ok : WellFormed [u] := by simp [WellFormed,u,geometric,full]
  have ct : count [u] = n := by rw [count,count,len,add_zero]
  have val (b : ℝ) : Game [u] 1 b ↔ D ≤ b := ladder_value k b
  refine ⟨len,len,val,fun b => ⟨fun h => ?_,fun h => ?_⟩⟩
  · rw [← ct]
    exact gap ok (ct.symm ▸ hn) zero_le_one d.le (fun c h => (val c).mp h) h
  · have pack := ladder_fraction (hr:=hr) (hd:=d.le) k rp d
    have lp := Mixed.feasible (mul_nonneg d.le (pow_nonneg hr.1 k)) pack
    have factor : (k:ℝ)*(1-r) = r := by
      have cast : (k:ℝ) = (n:ℝ)-1 := by
        rw [show k = n-1 from rfl,Nat.cast_sub hn,Nat.cast_one]
      unfold r
      rw [cast]
      field_simp
      ring
    have eq : D*r^k+(D-D*r^k-k*(1-r)*(D*r^k)) = keep n * D := by
      rw [factor]
      change _ = (1-r^n)*D
      rw [← size,pow_succ]
      ring
    rw [eq] at lp
    obtain ⟨t,ht,x,y,row,cost⟩ := lp
    exact ⟨t,ht,x,y,row,cost.trans h⟩

theorem sharp {n : ℕ} (hn : 1 ≤ n) (d : 0 < D) :
    ∃ u : Group, u.items.length = n ∧ u.quota = n ∧
      (∀ B, Game [u] 1 B ↔ D ≤ B) ∧ (∀ B, LP [u] 1 B ↔ keep n * D ≤ B) :=
  ⟨geometric hn D d,sharp_ladder hn d⟩

theorem ladder_row (k j : ℕ) (h : j < (ladder r hr k D hd).length) :
    let i := (ladder r hr k D hd)[j]
    i.nominal = 0 ∧ i.width = D*r^j ∧
      i.early = D*r^j - (if j = k then 0 else D*r^(j+1)) := by
  induction k generalizing D j with
  | zero =>
    have zero : j = 0 := by rw [ladder_size] at h; omega
    subst j
    simp [ladder]
  | succ k ih =>
    cases j with
    | zero =>
      simp [ladder]
      ring
    | succ j =>
      have next : j < (ladder r hr k (D*r) (mul_nonneg hd hr.1)).length := by
        simpa only [ladder,List.length_cons,Nat.succ_lt_succ_iff] using h
      have step (m : ℕ) : D*r^(m+1) = D*r*r^m := by rw [pow_succ',mul_assoc]
      simp only [ladder,List.getElem_cons_succ,Nat.succ.injEq,step]
      exact ih j next

/-- D_(n-j) in (17), including the terminal D_0 = 0. -/
def integerWidth (n j : ℕ) : ℕ := if j < n then n^(n-1-j)*(n-1)^j else 0

theorem integer_width {n j : ℕ} (hn : 1 ≤ n) (hj : j < n) :
    0 < integerWidth n j ∧
    (integerWidth n j : ℝ) = (n:ℝ)^(n-1) * (((n:ℝ)-1)/n)^j := by
  rw [integerWidth,ite_eq_left hj]
  have pos : 0 < n := hn
  constructor
  · apply Nat.mul_pos (pow_pos pos _)
    rcases j.eq_zero_or_pos with rfl|jp
    · simp
    · exact pow_pos (by omega) _
  · rw [Nat.cast_mul,Nat.cast_pow,Nat.cast_pow,Nat.cast_sub hn,Nat.cast_one,div_pow,
      ← mul_div_assoc,eq_div_iff (by positivity),mul_right_comm,← pow_add,
      Nat.sub_add_cancel (by omega : j ≤ n-1)]

/-- Integer attainment for every n, including n=1. The list runs from
D_n down to D_1. The real game uses the casts of the natural differences
and widths, with zero nominal prices and a full quota at budget one. -/
theorem sharp_integer {n : ℕ} (hn : 1 ≤ n) :
    let M := n^(n-1)
    0 < M ∧ ∃ u : Group, u.items.length = n ∧ u.quota = n ∧
      (∀ j : Index u, 0 < integerWidth n j.val ∧
        (u.items.get j).nominal = 0 ∧ (u.items.get j).width = (integerWidth n j.val : ℝ) ∧
        (u.items.get j).early = ((integerWidth n j.val - integerWidth n (j.val+1) : ℕ) : ℝ)) ∧
      (∀ B, Game [u] 1 B ↔ (M:ℝ) ≤ B) ∧
      (∀ B, LP [u] 1 B ↔ keep n * M ≤ B) := by
  intro M
  have pos : 0 < M := pow_pos hn _
  have d : 0 < (M:ℝ) := by exact_mod_cast pos
  let u := geometric hn M d
  obtain ⟨len,quota,game,lp⟩ := sharp_ladder hn d
  refine ⟨pos,u,len,quota,?_,game,lp⟩
  intro j
  have hj : j.val < n := j.isLt.trans_eq len
  let r := ((n:ℝ)-1)/n
  obtain ⟨nom,wid,early⟩ := ladder_row (hr:=ratio_range hn) (hd:=d.le) (n-1) j.val j.isLt
  obtain ⟨positive,width⟩ := integer_width hn hj
  have cast : (M:ℝ) = (n:ℝ)^(n-1) := Nat.cast_pow _ _
  have next : (integerWidth n (j.val+1):ℝ) =
      if j.val = n-1 then 0 else (M:ℝ)*r^(j.val+1) := by
    split
    · rename_i last
      simp [integerWidth,show ¬j.val+1 < n by omega]
    · rw [cast]
      exact (integer_width hn (by omega : j.val+1 < n)).2
  rw [← cast] at width
  have price : (u.items.get j).early =
      (integerWidth n j.val:ℝ) - integerWidth n (j.val+1) := by
    rw [width,next]
    exact early
  have mono : integerWidth n (j.val+1) ≤ integerWidth n j.val := by
    have nn := (u.items.get j).early_nonneg
    rw [price,sub_nonneg] at nn
    exact_mod_cast nn
  exact ⟨positive,nom,wid.trans width.symm,by rw [Nat.cast_sub mono,price]⟩

end
end OPR14.Relax
