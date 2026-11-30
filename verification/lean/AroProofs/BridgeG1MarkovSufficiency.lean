import AroProofs.BridgeG1Multistage

/-!
# G1: Markov Sufficiency via Measurable Reconstruction & Information-State Compression

Gives a sufficient condition on the G1 Markov-vs-history frontier opened in
`AroProofs.BridgeG1Multistage` (whose `exists_markov_strictly_weaker_than_history_k2` gave the
strict `k = 2` separation on correlated noise): measurable reachable decoders suffice for exact
Markov = history, and merging distinct terminal targets forces positive loss. These are one-way implications,
not complete characterizations.

Main theorems (no custom axioms):
  1. `multistage_markov_eq_history_of_injective`: If every history policy admits a measurable
     decoder reconstructing the full observed prefix from the current state on `Ω` (reachable-
     decoder / injective-information hypothesis), then memoryless Markov state-feedback levels
     coincide EXACTLY with full-history levels for arbitrary `k` and arbitrary `Ω`.
  2. `info_state_sufficiency_eq_history`: In a clean finite-horizon deterministic statistic
     model with separated feasibility (`allowed`) and rectangular conditional futures
     (`possible`), compressing perfect-recall causal control to a single shared information-
     state policy preserves the achievable epigraph exactly.
  3. `merged_targets_force_loss`: Necessity direction — any memoryless decoder merging two
     histories `a, b` with `z a = z b` forces worst-case target loss at least half their
     separation, complementing the strict `k = 2` witness
     `BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2`.
-/

noncomputable section
open scoped BigOperators
open BridgeFormalV2 BridgeFormalV2.Data MeasureTheory AroProofs.BridgeG1Multistage

namespace AroProofs.BridgeG1MarkovSufficiency

/-- Observed state prefix before stage `j` under policy `P` and joint noise `w`. -/
def histPrefix (D : Data) {k : ℕ} {len : Fin (k + 1) → ℕ} (P : HistoryStatePolicy D len)
    (w : MultiNoise D len) (j : Fin (k + 1)) : Fin j.val → Vec D.n :=
  historyStateRollout D P w j.val (Nat.le_of_lt j.isLt)

/-- Rollout congruence: two history policies agreeing on every `P`-generated prefix produce
identical trajectories under the same noise. -/
private theorem rollout_congr_on (D : Data) {k : ℕ} {len : Fin (k + 1) → ℕ}
    (P Q : HistoryStatePolicy D len) (w : MultiNoise D len)
    (h : ∀ j, Q.rule j (histPrefix D P w j) = P.rule j (histPrefix D P w j)) :
    ∀ m : ℕ, (hm : m ≤ k + 1) →
      historyStateRollout D Q w m hm = historyStateRollout D P w m hm
  | 0, _ => by funext i; exact Fin.elim0 i
  | m + 1, hm => by
    have ih := rollout_congr_on D P Q w h m (Nat.le_of_succ_le hm)
    rw [historyStateRollout, historyStateRollout, ih]
    have hpfx : historyStateRollout D P w m (Nat.le_of_succ_le hm) = histPrefix D P w ⟨m, hm⟩ := rfl
    rw [hpfx, h ⟨m, hm⟩]

/-- **Theorem G1.7:** Exact Markov = history epigraph equality under the measurable
reachable-decoder (injective information) hypothesis, for arbitrary `k`, stage lengths `len`,
and joint disturbance set `Ω`. -/
theorem multistage_markov_eq_history_of_injective (D : Data) {k : ℕ} (len : Fin (k + 1) → ℕ)
    (Ω : Set (MultiNoise D len))
    (reconstruct : ∀ P : HistoryStatePolicy D len,
      ∃ d : (j : Fin k) → Vec D.n → (Fin j.succ.val → Vec D.n),
        (∀ j, Measurable (d j)) ∧
        ∀ j w, w ∈ Ω → d j ((histPrefix D P w j.succ) (Fin.last j.val)) = histPrefix D P w j.succ) :
    multistageMarkovLevels D len Ω = multistageHistoryLevels D len Ω := by
  refine Set.Subset.antisymm (multistage_markov_subset_history D len Ω).1 ?_
  rintro eta ⟨P, hP⟩
  obtain ⟨d, dmeas, dcorr⟩ := reconstruct P
  classical
  let M : MarkovStatePolicy D len :=
    { initControl := P.rule ⟨0, Nat.zero_lt_succ k⟩ Fin.elim0
      stepRule := fun j x => P.rule j.succ (d j x)
      borel := fun j => (P.borel j.succ).comp (dmeas j) }
  refine ⟨M, ?_⟩
  intro w hw
  have hagree : ∀ j, M.toHistory.rule j (histPrefix D P w j) = P.rule j (histPrefix D P w j) := by
    rintro ⟨jv, hj⟩
    cases jv with
    | zero => rfl
    | succ j' =>
      show P.rule ⟨j' + 1, hj⟩
          (d ⟨j', Nat.lt_of_succ_lt_succ hj⟩ ((histPrefix D P w ⟨j' + 1, hj⟩) (Fin.last j'))) =
        P.rule ⟨j' + 1, hj⟩ (histPrefix D P w ⟨j' + 1, hj⟩)
      exact congrArg (P.rule ⟨j' + 1, hj⟩) (dcorr ⟨j', Nat.lt_of_succ_lt_succ hj⟩ w hw)
  have hcong := rollout_congr_on D P M.toHistory w hagree (k + 1) le_rfl
  have hterm : historyTerminalState D M.toHistory w = historyTerminalState D P w :=
    congrFun hcong (Fin.last k)
  rw [hterm]
  exact hP w hw

/-! ## Companion: finite-horizon deterministic information-state compression -/

section InfoState

variable {Z U Y : Type*} [Nonempty U]

/-- Perfect-recall causal winnability with `n` remaining steps: alternating choice of an
allowed action followed by universally quantified rectangular future observations. -/
def HistoryWin (allowed : ℕ → Z → U → Prop) (possible : ℕ → Z → U → Y → Prop)
    (step : ℕ → Z → U → Y → Z) (terminal : ℝ → Z → Prop) (eta : ℝ) : ℕ → Z → Prop
  | 0, z => terminal eta z
  | n + 1, z => ∃ u, allowed n z u ∧ ∀ y, possible n z u y →
      HistoryWin allowed possible step terminal eta n (step n z u y)

/-- Compressed winnability under a single shared information-state policy `pi` applied at
every successor cell and stage. -/
def CompressedWin (allowed : ℕ → Z → U → Prop) (possible : ℕ → Z → U → Y → Prop)
    (step : ℕ → Z → U → Y → Z) (terminal : ℝ → Z → Prop)
    (pi : ℕ → Z → U) (eta : ℝ) : ℕ → Z → Prop
  | 0, z => terminal eta z
  | n + 1, z => allowed n z (pi n z) ∧ ∀ y, possible n z (pi n z) y →
      CompressedWin allowed possible step terminal pi eta n (step n z (pi n z) y)

/-- **Theorem G1.8:** Information-state sufficiency. Because states with equal `z` share the
same `allowed` alternatives, rectangular conditional futures `possible`, transition rows
`step`, and terminal rows `terminal` (the structural separation assumption of the model),
the unfolded alternating-quantifier perfect-recall epigraph coincides exactly with the
compressed single-policy epigraph. The forward direction unfolds the alternating quantifiers;
the converse compresses by classical choice of one canonical action per information state. -/
theorem info_state_sufficiency_eq_history
    (allowed : ℕ → Z → U → Prop) (possible : ℕ → Z → U → Y → Prop)
    (step : ℕ → Z → U → Y → Z) (terminal : ℝ → Z → Prop)
    (n : ℕ) (initial : Z) :
    {eta | ∃ pi, CompressedWin allowed possible step terminal pi eta n initial} =
      {eta | HistoryWin allowed possible step terminal eta n initial} := by
  classical
  ext eta
  constructor
  · rintro ⟨pi, h⟩
    have aux : ∀ m z, CompressedWin allowed possible step terminal pi eta m z →
        HistoryWin allowed possible step terminal eta m z := by
      intro m
      induction m with
      | zero =>
        intro z hz
        exact hz
      | succ m ih =>
        intro z hz
        have hz' : allowed m z (pi m z) ∧ ∀ y, possible m z (pi m z) y →
            CompressedWin allowed possible step terminal pi eta m (step m z (pi m z) y) := hz
        exact ⟨pi m z, hz'.1, fun y hy => ih _ (hz'.2 y hy)⟩
    exact aux n initial h
  · intro h
    have hchoice : ∀ m z, ∃ u, ∀ (hw : HistoryWin allowed possible step terminal eta (m + 1) z),
        allowed m z u ∧ ∀ y, possible m z u y →
          HistoryWin allowed possible step terminal eta m (step m z u y) := by
      intro m z
      by_cases hh : HistoryWin allowed possible step terminal eta (m + 1) z
      · exact ⟨Classical.choose hh, fun _ => Classical.choose_spec hh⟩
      · exact ⟨Classical.choice inferInstance, fun hfalse => absurd hfalse hh⟩
    choose u hu using hchoice
    have aux : ∀ m z, HistoryWin allowed possible step terminal eta m z →
        CompressedWin allowed possible step terminal u eta m z := by
      intro m
      induction m with
      | zero =>
        intro z hz
        exact hz
      | succ m ih =>
        intro z hm
        have hspec := hu m z hm
        exact ⟨hspec.1, fun y hy => ih _ (hspec.2 y hy)⟩
    exact ⟨u, aux n initial h⟩

end InfoState

/-- **Theorem G1.9 (necessity):** Any memoryless decoder merging distinct histories
(`z a = z b`) forces worst-case exact-target loss at least half the target separation, since
the merged control `pi (z a) = pi (z b)` cannot track both targets. Complements the strict
`k = 2` separation witness `BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2`:
without a reachable decoder, merged persistent signs carry strictly positive loss. -/
theorem merged_targets_force_loss {H Z : Type*} (z : H → Z) (target : H → ℝ) (a b : H)
    (same : z a = z b) (pi : Z → ℝ) :
    |target a - target b| ≤ 2 * max |target a - pi (z a)| |target b - pi (z b)| := by
  have hp : pi (z a) = pi (z b) := congrArg pi same
  have h1 : target a - target b = (target a - pi (z a)) - (target b - pi (z b)) := by
    rw [hp]; ring
  rw [h1, sub_eq_add_neg]
  refine le_trans (abs_add_le _ _) ?_
  rw [abs_neg]
  have hl : |target a - pi (z a)| ≤ max |target a - pi (z a)| |target b - pi (z b)| :=
    le_max_left _ _
  have hr : |target b - pi (z b)| ≤ max |target a - pi (z a)| |target b - pi (z b)| :=
    le_max_right _ _
  linarith

end AroProofs.BridgeG1MarkovSufficiency
