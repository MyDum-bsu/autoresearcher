import OPR14.Labels

/-! Discharge the projection rows and corrected-block hypotheses for
the explicit code, including the independently optional copies. -/
set_option autoImplicit false
namespace OPR14.Encoding.Code
noncomputable section
open Finset

variable {ν ε : Type} [DecidableEq ν] [DecidableEq ε] {X : X3C ν ε} (w : Code X)

def denBound (u : ℕ) := 2 + primeBound u + multiplierBound u * (tripleBound u + 1)
def itemBound (u : ℕ) := 3*(u*primeBound u + u*multiplierBound u)

omit [DecidableEq ε] in
theorem multiplier (e : ε) (he : e ∈ X.E) : w.k e ≤ multiplierBound X.u :=
  (w.inv e he).bound.trans (Nat.mul_le_mul (Nat.add_le_add_right w.ps.size _)
    (product_bounds w.ps (X.sub e he) (X.three e he)).2)

theorem item_bounds : w.items.card ≤ itemBound X.u := by
  have force : (X.V.biUnion w.force).card ≤ X.u * primeBound X.u := by
    refine card_biUnion_le.trans ?_
    calc
      _ ≤ ∑ _ ∈ X.V, primeBound X.u := sum_le_sum fun j hj => by
        rw [w.force_card]
        exact (Nat.sub_le _ _).trans (w.ps.upper j hj)
      _ ≤ _ := by rw [sum_const,smul_eq_mul];exact Nat.mul_le_mul_right _ w.ps.size
  have blocks : ((X3CMarkers X).biUnion w.block).card ≤ X.u * multiplierBound X.u := by
    refine card_biUnion_le.trans ?_
    calc
      _ ≤ ∑ _ ∈ X3CMarkers X, multiplierBound X.u := by
        refine sum_le_sum fun t ht => ?_
        obtain ⟨e,he,rfl⟩ := mem_image.mp ht
        rw [w.block_card]
        exact (w.inv e he).copies.trans_le (w.multiplier e he)
      _ ≤ _ := by
        rw [sum_const,smul_eq_mul]
        exact Nat.mul_le_mul_right _ (card_image_le.trans (le_max_right _ _))
  rw [w.count]
  exact Nat.mul_le_mul_left _ ((card_union_le _ _).trans (Nat.add_le_add force blocks))

theorem den_bounds {t : Tag ν ε} (ht : t ∈ w.items) :
    2 ≤ w.den t ∧ w.den t ≤ denBound X.u := by
  rcases mem_union.mp ht with hb|hf
  · rcases w.mem_base.mp hb with ⟨j,hj,_,_,rfl⟩|⟨e,he,n,hn,rfl⟩
    · exact ⟨(w.ps.prime j hj).two_le,(w.ps.upper j hj).trans (by
        unfold denBound primeBound;omega)⟩
    · have hk := w.multiplier e he
      cases n with
      | zero =>
        obtain ⟨low,high⟩ := product_bounds w.ps (X.sub e he) (X.three e he)
        have ub := Nat.mul_le_mul hk high
        exact ⟨low.trans_le (Nat.le_mul_of_pos_left _ (w.inv e he).positive),
          ub.trans (by unfold denBound;rw [mul_add,mul_one];omega)⟩
      | succ n =>
        have h := (w.inv e he).copies
        simp only [den]
        exact ⟨by omega,hk.trans (by unfold denBound;rw [mul_add,mul_one];omega)⟩
  · obtain ⟨_,_,rfl⟩ := w.mem_fill.mp hf
    simp only [den,denBound]
    omega

theorem unit {t : Tag ν ε} (ht : t ∈ w.items) :
    0 ≤ w.r t ∧ w.r t ≤ 1 ∧ w.d t * w.r t = 1 := by
  have h : (2:ℝ) ≤ w.d t := by unfold d; exact_mod_cast (w.den_bounds ht).1
  have pos : 0 < w.d t := by linarith
  exact ⟨div_nonneg zero_le_one pos.le,(div_le_one pos).mpr (by linarith),
    mul_div_cancel₀ _ pos.ne'⟩

theorem project (j : ν) (hj : j ∈ X.V) (t : Tag ν ε) (ht : t ∈ w.items) :
    Projects (w.p j) (w.r t) (if t ∈ w.force j ∪ markedAt X j then 1 else 0) := by
  have hp := w.ps.prime j hj
  have eq := (w.unit ht).2.2
  rcases mem_union.mp ht with hb|hf
  · rcases w.mem_base.mp hb with ⟨v,hv,n,hn,rfl⟩ | ⟨e,he,n,hn,rfl⟩
    · by_cases same : j = v
      · subst v
        have mem := mem_union_left (markedAt X j) (w.mem_force.mpr ⟨n,hn,rfl⟩)
        rw [ite_eq_left mem]
        apply Projects.marked (k:=1) hp (Nat.ModEq.refl _)
        simpa only [d,den,Nat.cast_one,mul_one] using eq
      · have no : Tag.forced v n ∉ w.force j ∪ markedAt X j := by
          simp [mem_union,w.mem_force,markedAt,marker,same]
        rw [ite_eq_right no]
        exact Projects.unaffected ((Nat.coprime_primes hp (w.ps.prime _ hv)).mpr
          fun h => same (w.ps.distinct hj hv h)) eq
    · have inv := w.inv e he
      cases n with
      | zero =>
        have mark : Tag.edge e 0 ∈ w.force j ∪ markedAt X j ↔ j ∈ X.triple e := by
          simp [mem_union,w.mem_force,markedAt,marker,X3C.inc,he]
        by_cases hit : j ∈ X.triple e
        · rw [ite_eq_left (mark.mpr hit)]
          apply Projects.incident hp inv.identity (product_at hit) (total_at hit)
          simpa only [d,den,Nat.cast_mul] using eq
        · rw [ite_eq_right (mt mark.mp hit)]
          exact Projects.unaffected ((inv.avoid j hj).mul_right
            (external w.ps (X.sub e he) hj hit)) eq
      | succ n =>
        have no : Tag.edge e (n+1) ∉ w.force j ∪ markedAt X j := by
          simp [mem_union,w.mem_force,markedAt,marker]
        rw [ite_eq_right no]
        exact Projects.unaffected (inv.avoid j hj) eq
  · obtain ⟨n,_,rfl⟩ := w.mem_fill.mp hf
    have no : Tag.filler n ∉ w.force j ∪ markedAt X j := by
      simp [mem_union,w.mem_force,markedAt,marker]
    rw [ite_eq_right no]
    have large := w.ps.lower j hj
    have := w.ps.large
    exact Projects.unaffected (d:=2)
      (hp.coprime_iff_not_dvd.mpr (Nat.not_dvd_of_pos_of_lt (by omega) (by omega))) eq

theorem rows : Rows X.V w.items (X3CMarkers X) (markedAt X) w.force w.p flag w.r := by
  refine ⟨w.ps.prime,?_,fun j _ => w.force_card j,?_,?_,?_,w.project⟩
  · intro j hj t ht
    refine ⟨w.basic_sub (mem_union_left _ (mem_biUnion.mpr ⟨j,hj,ht⟩)),?_⟩
    obtain ⟨_,_,rfl⟩ := w.mem_force.mp ht
    norm_num [flag]
  · intro j _
    exact image_mono _ (filter_subset _ _)
  · intro j hj
    have size : (markedAt X j).card ≤ X.E.card := card_image_le.trans (card_filter_le _ _)
    exact (size.trans (le_max_right _ _)).trans_lt (w.ps.lower j hj)
  · intro j _
    rw [disjoint_left]
    intro t hf he
    obtain ⟨_,_,rfl⟩ := w.mem_force.mp hf
    obtain ⟨_,_,eq⟩ := mem_image.mp he
    cases eq

theorem correction {e : ε} (he : e ∈ X.E) :
    Corrected (marker e) (w.block (marker e)) w.r
      (∑ j ∈ X.V, if marker e ∈ markedAt X j then (1:ℝ)/w.p j else 0) := by
  have sub := X.sub e he
  have inv := w.inv e he
  have has : marker e ∈ w.block (marker e) := w.mem_block.mpr ⟨0,Nat.zero_le _,rfl⟩
  have sizes := product_bounds w.ps sub (X.three e he)
  refine ⟨has,product w.p (X.triple e),w.k e,total w.p (X.triple e),
    by omega,inv.positive,?_,?_,?_,?_⟩
  · have hit : X.V.filter (fun j => marker e ∈ markedAt X j) = X.triple e := by
      ext j
      simp [marker,markedAt,X3C.inc,he]
      exact fun h => sub h
    rw [← sum_filter,hit]
    exact product_mass w.ps sub
  · rw [card_erase_of_mem has,w.block_card,Nat.add_sub_cancel]
    exact inv.identity
  · have t := w.unit (t:=marker e)
      (w.basic_sub (w.mem_base.mpr (Or.inr ⟨e,he,0,Nat.zero_le _,rfl⟩)))
    simpa only [marker,d,den,Nat.cast_mul] using t.2.2
  · intro t ht
    obtain ⟨ne,mem⟩ := mem_erase.mp ht
    obtain ⟨n,hn,rfl⟩ := w.mem_block.mp mem
    cases n with
    | zero => exact (ne rfl).elim
    | succ n =>
      exact (w.unit (t:=.edge e (n+1))
        (w.basic_sub (w.mem_base.mpr (Or.inr ⟨e,he,n+1,hn,rfl⟩)))).2.2

theorem blocks : Blocks X.V w.items (X3CMarkers X) (markedAt X) w.force w.p
    flag w.r w.base.card w.base w.block := by
  refine ⟨rfl,w.basic_sub,w.fill_count,?_,?_,subset_union_left,w.forces_disjoint,
    ?_,?_,w.blocks_disjoint,w.cross,?_⟩
  · intro i hi
    rw [w.fill_eq] at hi
    obtain ⟨_,_,rfl⟩ := w.mem_fill.mp hi
    norm_num [r,d,den]
  · intro i hi hne
    rcases mem_union.mp hi with hb|hf
    · rcases mem_union.mp hb with h|h
      · exact h
      obtain ⟨_,hm,hb⟩ := mem_biUnion.mp h
      obtain ⟨_,_,rfl⟩ := mem_image.mp hm
      obtain ⟨_,_,rfl⟩ := w.mem_block.mp hb
      exact (hne rfl).elim
    · obtain ⟨_,_,rfl⟩ := w.mem_fill.mp hf
      exact (hne rfl).elim
  · intro j hj i hi
    obtain ⟨n,hn,rfl⟩ := w.mem_force.mp hi
    exact (w.unit (t:=.forced j n)
      (w.basic_sub (w.mem_base.mpr (Or.inl ⟨j,hj,n,hn,rfl⟩)))).2.2
  · intro m hm i hi
    exact mem_union_right _ (mem_biUnion.mpr ⟨m,hm,hi⟩)
  · intro m hm
    obtain ⟨_,he,rfl⟩ := mem_image.mp hm
    exact w.correction he

end
end OPR14.Encoding.Code
