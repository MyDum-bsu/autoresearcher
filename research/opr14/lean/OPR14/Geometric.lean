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

/-- For any positive number of items choose the geometric ratio
(n-1)/n. Both the relaxed and original decision thresholds are exact. -/
theorem sharp {n : ℕ} (hn : 1 ≤ n) (d : 0 < D) :
    ∃ u : Group, u.items.length = n ∧ u.quota = n ∧
      (∀ B, Game [u] 1 B ↔ D ≤ B) ∧ (∀ B, LP [u] 1 B ↔ keep n * D ≤ B) := by
  let k := n-1
  have size : k+1 = n := by unfold k; omega
  have one : 1 ≤ (n:ℝ) := by exact_mod_cast hn
  have pos : 0 < (n:ℝ) := by linarith
  let r := ((n:ℝ)-1)/n
  have hr : 0 ≤ r ∧ r < 1 := ⟨div_nonneg (by linarith) pos.le,
    (div_lt_one pos).mpr (by linarith)⟩
  have rp : k = 0 ∨ 0 < r := by
    by_cases a : k = 0
    · exact Or.inl a
    have two : 1 < (n:ℝ) := by exact_mod_cast (show 1 < n by omega)
    exact Or.inr (div_pos (by linarith) pos)
  let u := full (ladder r hr k D d.le)
  have len : u.items.length = n := (ladder_size _).trans size
  have ok : WellFormed [u] := by simp [WellFormed,u,full]
  have ct : count [u] = n := by rw [count,count,len,add_zero]
  have val (b : ℝ) : Game [u] 1 b ↔ D ≤ b := ladder_value k b
  refine ⟨u,len,len,val,fun b => ⟨fun h => ?_,fun h => ?_⟩⟩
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

end
end OPR14.Relax
