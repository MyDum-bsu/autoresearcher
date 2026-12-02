import AroProofs.BridgeF4CornerLP

/-! Project suffix coordinates *before* taking support over prefix deviations.
Rows use the convention `value ≤ 0`; no division by the epigraph slope is needed. -/

noncomputable section
open scoped BigOperators
open BridgeFormalV2 BridgeFormalV2.Data BridgeFormalV3 AroProofs.BridgeF4VertexLP

namespace AroProofs.BridgeZonotopeEnvelope

/-- `k` variables to eliminate, `p` retained state coordinates, and a retained level. -/
structure Row (k p : ℕ) where
  coeff : Vec k
  slope : Vec p →ₗ[ℝ] ℝ
  level : ℝ
  offset : ℝ

namespace Row
variable {k p : ℕ}

def value (r : Row k p) (u : Vec k) (x : Vec p) (η : ℝ) : ℝ :=
  (∑ j, r.coeff j * u j) + r.slope x + r.level * η + r.offset

def tail (r : Row (k+1) p) : Row k p :=
  ⟨fun j => r.coeff j.succ, r.slope, r.level, r.offset⟩

theorem value_cons (r : Row (k+1) p) (t : ℝ) (u : Vec k) (x : Vec p) (η : ℝ) :
    r.value (Fin.cons t u) x η = r.coeff 0 * t + r.tail.value u x η := by
  simp [value, tail, Fin.sum_univ_succ, add_assoc]

/-- Normalized lower-minus-upper bound, still affine in all retained coordinates. -/
def pair (l h : Row (k+1) p) : Row k p :=
  let a := -(l.coeff 0)⁻¹
  let b := (h.coeff 0)⁻¹
  ⟨fun j => a * l.tail.coeff j + b * h.tail.coeff j,
   a • l.slope + b • h.slope, a * l.level + b * h.level, a * l.offset + b * h.offset⟩

theorem pair_value (l h : Row (k+1) p) (u : Vec k) (x : Vec p) (η : ℝ) :
    (pair l h).value u x η = -l.tail.value u x η / l.coeff 0 + h.tail.value u x η / h.coeff 0 := by
  simp only [pair, value, tail, add_mul, mul_assoc, Finset.sum_add_distrib, ← Finset.mul_sum,
    LinearMap.add_apply, LinearMap.smul_apply, smul_eq_mul, div_eq_mul_inv]
  ring
end Row

/-- Keep all zero rows and compare every negative row with every positive row. -/
def step {k p} (S : Finset (Row (k+1) p)) : Finset (Row k p) := by
  classical
  exact ((S.filter (fun r => r.coeff 0 = 0)).image Row.tail) ∪
    (((S.filter (fun r => r.coeff 0 < 0)) ×ˢ (S.filter (fun r => 0 < r.coeff 0))).image
      (fun q => Row.pair q.1 q.2))

private theorem interval_witness (L U : Finset ℝ) (h : ∀ l ∈ L, ∀ u ∈ U, l ≤ u) :
    ∃ t : ℝ, (∀ l ∈ L, l ≤ t) ∧ (∀ u ∈ U, t ≤ u) := by
  by_cases hL : L.Nonempty
  · exact ⟨L.max' hL, fun l hl => L.le_max' l hl, h _ (L.max'_mem hL)⟩
  by_cases hU : U.Nonempty
  · exact ⟨U.min' hU, fun l hl => (hL ⟨l, hl⟩).elim, fun u hu => U.min'_le u hu⟩
  exact ⟨0, fun l hl => (hL ⟨l, hl⟩).elim, fun u hu => (hU ⟨u, hu⟩).elim⟩

/-- Exact scalar elimination, including missing upper/lower bounds and constant rows. -/
theorem step_exact {k p} (S : Finset (Row (k+1) p)) (u : Vec k) (x : Vec p) (η : ℝ) :
    (∀ r ∈ step S, r.value u x η ≤ 0) ↔ ∃ t : ℝ, ∀ r ∈ S, r.value (Fin.cons t u) x η ≤ 0 := by
  classical
  let bound := fun r : Row (k+1) p => -r.tail.value u x η / r.coeff 0
  let L := (S.filter (fun r => r.coeff 0 < 0)).image bound
  let U := (S.filter (fun r => 0 < r.coeff 0)).image bound
  have lower (r : Row (k+1) p) (hr : r.coeff 0 < 0) (t : ℝ) :
      r.value (Fin.cons t u) x η ≤ 0 ↔ bound r ≤ t := by
    change _ ↔ -r.tail.value u x η / r.coeff 0 ≤ t
    rw [Row.value_cons, div_le_iff_of_neg' hr]; constructor <;> intro h <;> linarith only [h]
  have upper (r : Row (k+1) p) (hr : 0 < r.coeff 0) (t : ℝ) :
      r.value (Fin.cons t u) x η ≤ 0 ↔ t ≤ bound r := by
    change _ ↔ t ≤ -r.tail.value u x η / r.coeff 0
    rw [Row.value_cons, le_div_iff₀' hr]; constructor <;> intro h <;> linarith only [h]
  have compare (l h : Row (k+1) p) : (Row.pair l h).value u x η ≤ 0 ↔ bound l ≤ bound h := by
    rw [Row.pair_value]; dsimp only [bound]; simp only [neg_div]; constructor <;> intro h <;> linarith
  constructor
  · intro H
    obtain ⟨t, hl, hu⟩ := interval_witness L U (by
      intro l hl h hh
      obtain ⟨a, ha, rfl⟩ := Finset.mem_image.mp hl
      obtain ⟨b, hb, rfl⟩ := Finset.mem_image.mp hh
      apply (compare a b).mp (H _ (Finset.mem_union_right _ ?_))
      exact Finset.mem_image.mpr ⟨(a,b), Finset.mem_product.mpr ⟨ha,hb⟩, rfl⟩)
    refine ⟨t, fun r hr => ?_⟩
    rcases lt_trichotomy (r.coeff 0) 0 with hn | hz | hp
    · exact (lower r hn t).mpr (hl _ (Finset.mem_image_of_mem _ (Finset.mem_filter.mpr ⟨hr,hn⟩)))
    · simpa [Row.value_cons, hz] using H r.tail (Finset.mem_union_left _
        (Finset.mem_image_of_mem _ (Finset.mem_filter.mpr ⟨hr,hz⟩)))
    · exact (upper r hp t).mpr (hu _ (Finset.mem_image_of_mem _ (Finset.mem_filter.mpr ⟨hr,hp⟩)))
  · rintro ⟨t,H⟩ r hr
    rcases Finset.mem_union.mp hr with hz | hp
    · obtain ⟨a,ha,rfl⟩ := Finset.mem_image.mp hz
      obtain ⟨ha,hz⟩ := Finset.mem_filter.mp ha
      simpa [Row.value_cons, hz] using (H a ha)
    · obtain ⟨⟨a,b⟩,hab,rfl⟩ := Finset.mem_image.mp hp
      obtain ⟨ha,hb⟩ := Finset.mem_product.mp hab
      obtain ⟨ha,hn⟩ := Finset.mem_filter.mp ha
      obtain ⟨hb,hp⟩ := Finset.mem_filter.mp hb
      exact (compare a b).mpr (((lower a hn t).mp (H a ha)).trans ((upper b hp t).mp (H b hb)))

/-- Fourier–Motzkin projection in coordinate order. -/
def project {p} : {k : ℕ} → Finset (Row k p) → Finset (Row 0 p)
  | 0, S => S
  | _+1, S => project (step S)

theorem project_exact {k p} (S : Finset (Row k p)) (x : Vec p) (η : ℝ) :
    (∀ r ∈ project S, r.value 0 x η ≤ 0) ↔ ∃ u : Vec k, ∀ r ∈ S, r.value u x η ≤ 0 := by
  induction k with
  | zero =>
    constructor
    · exact fun h => ⟨0,h⟩
    · rintro ⟨u,h⟩; simpa [Subsingleton.elim u 0, project] using h
  | succ k ih =>
    rw [project, ih]; simp_rw [step_exact]
    constructor
    · rintro ⟨u,t,h⟩; exact ⟨Fin.cons t u,h⟩
    · rintro ⟨u,h⟩; exact ⟨Fin.tail u,u 0,by simpa using h⟩

/-- Elimination never reverses the sign of an epigraph coefficient: every new row is a
nonnegative combination. In particular this does not require strict negativity. -/
theorem project_level_nonpos {k p} (S : Finset (Row k p)) (hS : ∀ r ∈ S, r.level ≤ 0) :
    ∀ r ∈ project S, r.level ≤ 0 := by
  classical
  induction k with
  | zero => exact hS
  | succ k ih =>
    apply ih (step S)
    intro r hr
    rcases Finset.mem_union.mp hr with hz | hp
    · obtain ⟨a,ha,rfl⟩ := Finset.mem_image.mp hz
      exact hS a (Finset.mem_filter.mp ha).1
    · obtain ⟨⟨a,b⟩,hab,rfl⟩ := Finset.mem_image.mp hp
      obtain ⟨ha,hb⟩ := Finset.mem_product.mp hab
      obtain ⟨ha,hn⟩ := Finset.mem_filter.mp ha
      obtain ⟨hb,hp⟩ := Finset.mem_filter.mp hb
      exact add_nonpos (mul_nonpos_of_nonneg_of_nonpos (neg_nonneg.mpr (inv_nonpos.mpr hn.le)) (hS a ha))
        (mul_nonpos_of_nonneg_of_nonpos (inv_nonneg.mpr hp.le) (hS b hb))

/-! ## Compiling the frozen tightened suffix problem -/

private def controlColumn (D : Data) (t : Fin D.q) (j : Fin D.m) :=
  (D.A ^ (D.q - 1 - t.val)) (D.B (basisVector j))

/-- A tightened terminal inequality `f(z) + support(f) + e*η ≤ b`. -/
def terminal (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) (e b : ℝ) : Row (D.q * D.m) D.n :=
  ⟨blockToFlat (fun t j => f (controlColumn D t j)), f.comp (D.A ^ D.q),
   e, D.futureRowSupport f - b⟩

private theorem terminal_value (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) (e b : ℝ)
    (u : Vec (D.q * D.m)) (x : Vec D.n) (η : ℝ) :
    (terminal D f e b).value u x η =
      f (D.expansion D.q x (flatToBlock u) 0) + D.futureRowSupport f + e * η - b := by
  have h (t : Fin D.q) : f ((D.A ^ (D.q - 1 - t.val)) (D.B (flatToBlock u t))) =
      ∑ j, f (controlColumn D t j) * flatToBlock u t j := by
    conv_lhs => rw [Proofs.basis_decomposition (flatToBlock u t)]
    simp [map_sum, map_smul, controlColumn, mul_comm]
  simp only [Row.value, terminal, Data.expansion, Pi.zero_apply, map_zero, add_zero,
    map_add, map_sum, h, LinearMap.comp_apply]
  rw [← Equiv.sum_comp (finProdFinEquiv : Fin D.q × Fin D.m ≃ _), Fintype.sum_prod_type]
  simp [blockToFlat, flatToBlock]; ring

private def boxRow (D : Data) (t : Fin D.q) (j : Fin D.m) (s b : ℝ) : Row (D.q * D.m) D.n :=
  ⟨fun k => if k = finProdFinEquiv (t,j) then s else 0, 0, 0, -b⟩

private theorem box_value (D : Data) (t : Fin D.q) (j : Fin D.m) (s b : ℝ)
    (u : Vec (D.q * D.m)) (x : Vec D.n) (η : ℝ) :
    (boxRow D t j s b).value u x η = s * flatToBlock u t j - b := by
  classical
  simp [Row.value, boxRow, flatToBlock, ite_mul, sub_eq_add_neg]

/-- Exactly the suffix box, both signed terminal constraints, and signed cost. -/
def frozenRows (D : Data) : Finset (Row (D.q * D.m) D.n) := by
  classical
  exact (Finset.univ.image (fun tj : Fin D.q × Fin D.m => boxRow D tj.1 tj.2 (-1) (-D.umin tj.2))) ∪
    (Finset.univ.image (fun tj : Fin D.q × Fin D.m => boxRow D tj.1 tj.2 1 (D.umax tj.2))) ∪
    (Finset.univ.image (fun i => terminal D (-D.terminalRow i) 0 (-D.gmin i))) ∪
    (Finset.univ.image (fun i => terminal D (D.terminalRow i) 0 (D.gmax i))) ∪
    {terminal D D.c (-1) 0}

theorem frozen_level_nonpos (D : Data) : ∀ r ∈ project (frozenRows D), r.level ≤ 0 := by
  apply project_level_nonpos
  classical
  simp only [frozenRows, Finset.forall_mem_union, Finset.forall_mem_image, Finset.mem_singleton,
    forall_eq, terminal, boxRow]
  norm_num

private theorem frozen_spec (D : Data) (a : D.ControlBlock D.r) (ξ : Vec D.n) (η : ℝ)
    (u : Vec (D.q * D.m)) :
    (∀ r ∈ frozenRows D, r.value u (D.nominal a + ξ) η ≤ 0) ↔
      ∃ b : D.ControlBlock D.q, b.val = flatToBlock u ∧ TightenedAt D a ξ b η := by
  classical
  simp only [frozenRows, Finset.forall_mem_union, Finset.forall_mem_image,
    Finset.mem_univ, forall_const, Prod.forall, Finset.mem_singleton, forall_eq,
    box_value, terminal_value, one_mul, neg_one_mul, zero_mul, add_zero, sub_zero,
    ← sub_eq_add_neg, sub_nonpos, neg_le_neg_iff]
  constructor
  · rintro ⟨⟨⟨⟨hl,hu⟩,hlo⟩,hhi⟩,hc⟩
    exact ⟨⟨flatToBlock u, fun t j => ⟨hl t j, hu t j⟩⟩, rfl, fun i => ⟨@hlo i,@hhi i⟩, hc⟩
  · rintro ⟨⟨v,hv⟩,rfl,ht,hc⟩
    exact ⟨⟨⟨⟨fun t j => (hv t j).1,fun t j => (hv t j).2⟩,fun i => (ht i).1⟩,fun i => (ht i).2⟩,hc⟩

/-- Pointwise closed-form family of inequalities, with no remaining suffix variables. -/
theorem frozen_project_exact (D : Data) (a : D.ControlBlock D.r) (ξ : Vec D.n) (η : ℝ) :
    (∀ r ∈ project (frozenRows D), r.value 0 (D.nominal a + ξ) η ≤ 0) ↔
      ∃ b : D.ControlBlock D.q, TightenedAt D a ξ b η := by
  rw [project_exact]
  constructor
  · rintro ⟨u,h⟩; obtain ⟨b,_,hb⟩ := (frozen_spec D a ξ η u).mp h; exact ⟨b,hb⟩
  · rintro ⟨b,hb⟩
    refine ⟨blockToFlat b.val,(frozen_spec ..).mpr ⟨b,?_,hb⟩⟩
    funext t j; simp [flatToBlock, blockToFlat]

/-- Generator formula for support of the prefix deviation zonotope. -/
def prefixSupport (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) : ℝ :=
  ∑ t, ∑ j, D.rho * |f (prefixNoiseColumn D t j)|

private theorem corner_apply (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) (σ : Corner D) :
    f (D.deviation (cornerNoise D σ)) = ∑ t, ∑ j,
      f (prefixNoiseColumn D t j) * cornerCoord D.rho (σ (finProdFinEquiv (t,j))) := by
  rw [deviation_eq_flatDeviation]; simp [cornerNoise, blockToFlat_flatToBlock, flatDeviation,
    map_sum, map_smul, mul_comm]

theorem prefix_support_attained (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) :
    (∀ w : D.NoiseBlock D.r, f (D.deviation w) ≤ prefixSupport D f) ∧
    ∃ σ, f (D.deviation (cornerNoise D σ)) = prefixSupport D f := by
  classical
  constructor
  · intro w
    rw [deviation_eq_flatDeviation]
    simp only [flatDeviation, blockToFlat, Equiv.symm_apply_apply, map_sum, map_smul, smul_eq_mul]
    apply Finset.sum_le_sum; intro t _
    apply Finset.sum_le_sum; intro j _
    rw [mul_comm]
    exact Proofs.coefficient_bound D _ _ (w.property t j)
  · refine ⟨fun k => decide (0 ≤ f (prefixNoiseColumn D (finProdFinEquiv.symm k).1 (finProdFinEquiv.symm k).2)), ?_⟩
    rw [corner_apply]; apply Finset.sum_congr rfl; intro t _
    apply Finset.sum_congr rfl; intro j _
    simp only [Equiv.symm_apply_apply, cornerCoord, decide_eq_true_eq]
    split_ifs with h
    · rw [abs_of_nonneg h, mul_comm]
    · rw [abs_of_neg (lt_of_not_ge h)]; ring

/-- No corners or recourse variables in the envelope; a zero level slope is a feasibility row. -/
def EnvelopeAt (D : Data) (a : D.ControlBlock D.r) (η : ℝ) : Prop :=
  ∀ r ∈ project (frozenRows D), r.value 0 (D.nominal a) η + prefixSupport D r.slope ≤ 0

def envelopeLevels (D : Data) : Set ℝ := {η | ∃ a : D.ControlBlock D.r, EnvelopeAt D a η}

private theorem value_translate {p} (r : Row 0 p) (x ξ : Vec p) (η : ℝ) :
    r.value 0 (x + ξ) η = r.value 0 x η + r.slope ξ := by simp [Row.value]; ring

theorem envelopeAt_iff_vertex (D : Data) (a : D.ControlBlock D.r) (η : ℝ) :
    EnvelopeAt D a η ↔ ∃ b, VertexLPBound D a b η := by
  classical
  constructor
  · intro ha
    have h (σ : Corner D) := (frozen_project_exact D a (D.deviation (cornerNoise D σ)) η).mp
      (fun r hr => by
        rw [value_translate]
        exact (add_le_add_right ((prefix_support_attained D r.slope).1 (cornerNoise D σ)) _).trans (ha r hr))
    choose b hb using h
    exact ⟨b,hb⟩
  · rintro ⟨b,hb⟩ r hr
    obtain ⟨σ,hσ⟩ := (prefix_support_attained D r.slope).2
    have h := (frozen_project_exact D a _ η).mpr ⟨b σ,hb σ⟩ r hr
    rwa [value_translate,hσ] at h

/-- At the same prefix and level, feasibility is equivalent to a Borel suffix policy,
not merely to equality of the two globally optimized values. -/
theorem envelopeAt_iff_policy (D : Data) (a : D.ControlBlock D.r) (η : ℝ) :
    EnvelopeAt D a η ↔ ∃ y : D.DeviationPolicy, D.AROBound a y η := by
  rw [envelopeAt_iff_vertex]
  constructor
  · rintro ⟨b,hb⟩
    obtain ⟨y,_,hy⟩ := vertex_lp_to_aro D a b η hb
    exact ⟨y,hy⟩
  · rintro ⟨y,hy⟩
    have ht := (Proofs.exact_tightening D a y η).mp hy
    exact ⟨fun σ => y.rule (D.observedDeviation (cornerNoise D σ)),
      fun σ => ht (D.observedDeviation (cornerNoise D σ))⟩

theorem envelope_eq_vertex (D : Data) : envelopeLevels D = vertexLPLevels D := by
  ext η; exact exists_congr (fun a => envelopeAt_iff_vertex D a η)

theorem envelope_eq_aro (D : Data) : envelopeLevels D = D.aroLevels :=
  (envelope_eq_vertex D).trans (vertex_lp_epigraph_eq_aro D)

theorem envelope_eq_source (D : Data) : envelopeLevels D = D.sourceLevels :=
  (envelope_eq_vertex D).trans (vertex_lp_epigraph_eq_source D)

/-- Minimum contribution of the committed prefix to a scalar linear functional. -/
def nominalFloor (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) : ℝ :=
  f ((D.A ^ D.r) D.x0) + ∑ t : Fin D.r, ∑ j : Fin D.m,
    let v := f ((D.A ^ (D.r - 1 - t.val)) (D.B (basisVector j)))
    min (v * D.umin j) (v * D.umax j)

theorem nominalFloor_le (D : Data) (f : Vec D.n →ₗ[ℝ] ℝ) (a : D.ControlBlock D.r) :
    nominalFloor D f ≤ f (D.nominal a) := by
  have hz : blockAt (0 : Block D.r D.p) = (fun _ => 0) := by funext t; simp [blockAt]
  have he : D.nominal a = D.expansion D.r D.x0 a.val 0 := by
    simpa only [Data.nominal, hz] using BridgeFormalV2.Proofs.expansion D D.r D.x0 a.val 0
  rw [he]
  simp only [nominalFloor, Data.expansion, Pi.zero_apply, map_zero, add_zero, map_add, map_sum,
    add_le_add_iff_left]
  apply Finset.sum_le_sum; intro t _
  conv_rhs => rw [Proofs.basis_decomposition (a.val t)]
  simp only [map_sum, map_smul, smul_eq_mul]
  apply Finset.sum_le_sum; intro j _
  let v := f ((D.A ^ (D.r - 1 - t.val)) (D.B (basisVector j)))
  change min (v * _) (v * _) ≤ a.val t j * v
  rw [mul_comm (a.val t j)]
  by_cases h : 0 ≤ v
  · exact (min_le_left ..).trans (mul_le_mul_of_nonneg_left (a.property t j).1 h)
  · exact (min_le_right ..).trans (mul_le_mul_of_nonpos_left (a.property t j).2 (le_of_not_ge h))

/-- A normalized conic combination supplies a lower cost bound for every feasible level.
The primal prefix supplies a feasible source policy at U on the same data. -/
theorem two_sided_certificate (D : Data) (aHi : D.ControlBlock D.r) (U : ℝ)
    (hU : EnvelopeAt D aHi U) {ι : Type*} [Fintype ι]
    (r : ι → Row 0 D.n) (hr : ∀ i, r i ∈ project (frozenRows D))
    (μ : ι → ℝ) (hμ : ∀ i, 0 ≤ μ i) (hn : ∑ i, μ i * (r i).level = -1) :
    U ∈ D.sourceLevels ∧ ∀ η ∈ D.sourceLevels,
      nominalFloor D (∑ i, μ i • (r i).slope) +
        ∑ i, μ i * ((r i).offset + prefixSupport D (r i).slope) ≤ η := by
  constructor
  · rw [← envelope_eq_source]; exact ⟨aHi,hU⟩
  intro η hη
  rw [← envelope_eq_source] at hη
  obtain ⟨a,ha⟩ := hη
  have hi (i : ι) : μ i * (r i).slope (D.nominal a) +
      μ i * ((r i).offset + prefixSupport D (r i).slope) + (μ i * (r i).level) * η ≤ 0 := by
    have h := mul_nonpos_of_nonneg_of_nonpos (hμ i) (ha (r i) (hr i))
    simp only [Row.value, Finset.univ_eq_empty, Finset.sum_empty, zero_add] at h
    linarith only [h]
  have hsum := Finset.sum_nonpos (s := Finset.univ) (fun i _ => hi i)
  rw [Finset.sum_add_distrib,Finset.sum_add_distrib,← Finset.sum_mul,hn] at hsum
  have hfloor := nominalFloor_le D (∑ i, μ i • (r i).slope) a
  simp only [LinearMap.sum_apply,LinearMap.smul_apply,smul_eq_mul] at hfloor
  linarith

-- Audit the private helper theorems here without exporting proof internals.
#print axioms interval_witness
#print axioms terminal_value
#print axioms box_value
#print axioms frozen_spec
#print axioms corner_apply
#print axioms value_translate

end AroProofs.BridgeZonotopeEnvelope
