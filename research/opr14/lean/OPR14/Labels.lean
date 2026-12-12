import OPR14.Triples

/-! Independent item labels for the reduction, with one marker for each
input index. Duplicate triples can be indexed separately. -/
set_option autoImplicit false
namespace OPR14.Encoding
noncomputable section
open Finset

structure X3C (ν ε : Type) where
  V : Finset ν
  E : Finset ε
  triple : ε → Finset ν
  sub : ∀ e ∈ E, triple e ⊆ V
  three : ∀ e ∈ E, (triple e).card = 3
  size : 3 ≤ V.card

inductive Tag (ν ε : Type)
  | forced (j : ν) (n : ℕ)
  | edge (e : ε) (n : ℕ)
  | filler (n : ℕ)
  deriving DecidableEq

variable {ν ε : Type}
def X3C.u (X : X3C ν ε) := max X.V.card X.E.card
def marker (e : ε) : Tag ν ε := .edge e 0
def flag : Tag ν ε → ℝ
  | .forced _ _ => 2
  | _ => 1

theorem marker_injective : Function.Injective (marker (ν:=ν) (ε:=ε)) := by
  intro e f h
  exact (Tag.edge.inj h).1

theorem flag_bounds (t : Tag ν ε) : 1 ≤ flag t ∧ flag t ≤ 2 := by
  cases t <;> norm_num [flag]

variable [DecidableEq ν] [DecidableEq ε]

def X3C.inc (X : X3C ν ε) (j : ν) := X.E.filter fun e => j ∈ X.triple e

structure Code (X : X3C ν ε) where
  p : ν → ℕ
  k : ε → ℕ
  a : ε → ℕ
  ps : Primes X.V X.u p
  inv : ∀ e ∈ X.E, Inverse X.V (X.triple e) p (k e) (a e)

omit [DecidableEq ε] in
theorem code_exists (X : X3C ν ε) : Nonempty (Code X) := by
  have le : X.V.card ≤ X.u := le_max_left _ _
  obtain ⟨p,ps⟩ := primes_exist (X.size.trans le) le
  choose! k a h using fun e (he : e ∈ X.E) => triple_inverse ps (X.sub e he) (X.three e he)
  exact ⟨p,k,a,ps,h⟩

namespace Code
variable {X : X3C ν ε} (w : Code X)

def force (j : ν) : Finset (Tag ν ε) :=
  (range (w.p j-1)).image (Tag.forced j)

def block : Tag ν ε → Finset (Tag ν ε)
  | .edge e _ => (range (w.a e+1)).image (Tag.edge e)
  | _ => ∅

def X3CMarkers (X : X3C ν ε) : Finset (Tag ν ε) := X.E.image marker

def markedAt (X : X3C ν ε) (j : ν) : Finset (Tag ν ε) := (X.inc j).image marker

def base : Finset (Tag ν ε) := X.V.biUnion w.force ∪ (X3CMarkers X).biUnion w.block
def fill : Finset (Tag ν ε) := (range (2*w.base.card)).image Tag.filler
def items := w.base ∪ w.fill

def den : Tag ν ε → ℕ
  | .forced j _ => w.p j
  | .edge e 0 => w.k e * product w.p (X.triple e)
  | .edge e (_+1) => w.k e
  | .filler _ => 2

def d (t : Tag ν ε) : ℝ := w.den t
def r (t : Tag ν ε) : ℝ := 1 / w.d t

theorem mem_force {t : Tag ν ε} {j : ν} :
    t ∈ w.force j ↔ ∃ n < w.p j - 1, Tag.forced j n = t := by
  simp only [force,mem_image,mem_range]

theorem mem_block {t : Tag ν ε} {e : ε} :
    t ∈ w.block (marker e) ↔ ∃ n ≤ w.a e, Tag.edge e n = t := by
  simp only [marker,block,mem_image,mem_range,Nat.lt_succ_iff]

theorem force_card (j : ν) : (w.force j).card = w.p j-1 := by
  rw [force,card_image_of_injective _ (fun _ _ h => (Tag.forced.inj h).2),card_range]

theorem block_card (e : ε) : (w.block (marker e)).card = w.a e + 1 := by
  simp only [marker,block]
  rw [card_image_of_injective _ (fun _ _ h => (Tag.edge.inj h).2),card_range]

theorem mem_base {t : Tag ν ε} :
    t ∈ w.base ↔ (∃ j ∈ X.V, ∃ n < w.p j - 1, Tag.forced j n = t) ∨
      ∃ e ∈ X.E, ∃ n ≤ w.a e, Tag.edge e n = t := by
  simp only [base,mem_union,mem_biUnion,mem_force,X3CMarkers,mem_image]
  apply or_congr_right
  constructor
  · rintro ⟨m,⟨e,he,rfl⟩,hm⟩
    exact ⟨e,he,(w.mem_block).mp hm⟩
  · rintro ⟨e,he,h⟩
    exact ⟨_,⟨e,he,rfl⟩,w.mem_block.mpr h⟩

theorem mem_fill {t : Tag ν ε} :
    t ∈ w.fill ↔ ∃ n < 2*w.base.card, Tag.filler n = t := by
  simp only [fill,mem_image,mem_range]

theorem fill_eq : w.items \ w.base = w.fill := by
  ext t
  rw [items,mem_sdiff,mem_union]
  have dis : t ∈ w.fill → t ∉ w.base := by
    rintro h h'
    obtain ⟨_,_,rfl⟩ := w.mem_fill.mp h
    rcases w.mem_base.mp h' with ⟨_,_,_,_,he⟩ | ⟨_,_,_,_,he⟩ <;> cases he
  exact ⟨fun h => h.1.resolve_left h.2,fun h => ⟨Or.inr h,dis h⟩⟩

theorem fill_count : (w.items \ w.base).card = 2*w.base.card := by
  rw [fill_eq,fill,card_image_of_injective _ (fun _ _ h => Tag.filler.inj h),card_range]

theorem basic_sub : w.base ⊆ w.items := subset_union_left

theorem nonempty : w.items.Nonempty := by
  obtain ⟨j,hj⟩ := card_pos.mp (show 0 < X.V.card by have := X.size;omega)
  have g := (w.ps.prime _ hj).one_lt
  exact ⟨.forced j 0,w.basic_sub (w.mem_base.mpr (Or.inl ⟨j,hj,0,by omega,rfl⟩))⟩

theorem count : w.items.card = 3*w.base.card := by
  have h := w.fill_count
  rw [card_sdiff_of_subset w.basic_sub] at h
  have := card_le_card w.basic_sub
  omega

theorem forces_disjoint : (X.V : Set ν).PairwiseDisjoint w.force := by
  intro i _ j _ hne
  apply disjoint_left.mpr
  intro t hi hj
  obtain ⟨n,_,rfl⟩ := w.mem_force.mp hi
  obtain ⟨m,_,h⟩ := w.mem_force.mp hj
  exact hne (Tag.forced.inj h).1.symm

theorem blocks_disjoint : (X3CMarkers X : Set (Tag ν ε)).PairwiseDisjoint w.block := by
  intro m hm n hn ne
  obtain ⟨e,_,rfl⟩ := mem_image.mp hm
  obtain ⟨f,_,rfl⟩ := mem_image.mp hn
  apply disjoint_left.mpr
  intro t hi hj
  obtain ⟨_,_,rfl⟩ := w.mem_block.mp hi
  obtain ⟨_,_,eq⟩ := w.mem_block.mp hj
  exact ne (congrArg marker (Tag.edge.inj eq).1.symm)

theorem cross : Disjoint (X.V.biUnion w.force) ((X3CMarkers X).biUnion w.block) := by
  rw [disjoint_left]
  intro t hi hj
  obtain ⟨_,_,hf⟩ := mem_biUnion.mp hi
  obtain ⟨_,_,rfl⟩ := w.mem_force.mp hf
  obtain ⟨_,hm,he⟩ := mem_biUnion.mp hj
  obtain ⟨_,_,rfl⟩ := mem_image.mp hm
  obtain ⟨_,_,eq⟩ := w.mem_block.mp he
  cases eq

end Code
end
end OPR14.Encoding
