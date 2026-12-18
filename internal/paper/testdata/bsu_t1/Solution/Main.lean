import Challenge
import Mathlib.Tactic.FieldSimp
import Mathlib.Tactic.Linarith
import Mathlib.Tactic.Ring

namespace Solution
open Challenge

variable {ρ δ U : ℝ}

private theorem noiseFloor (hδ : 0 < δ) (hd : δ < ρ) (hcap : ρ - δ ≤ U) :
    vNoisyOpt ρ δ U = δ := by
  rw [vNoisyOpt, min_eq_right hd.le, vVertex]
  exact max_eq_left (max_le hδ.le (by linarith only [hcap]))

private theorem transitionRatio (hρ : 0 < ρ) (hδ : 0 < δ) (hd : δ < ρ) :
    vADR ρ δ (ρ - δ) / vNoisyOpt ρ δ (ρ - δ) = (3 * ρ - δ) / (ρ + δ) := by
  have hs := add_pos hρ hδ
  have hk : (ρ - δ) / (ρ + δ) < 1 := (div_lt_one hs).mpr (by linarith only [hδ])
  rw [noiseFloor hδ hd le_rfl, vADR, ite_eq_left hd, min_eq_right hk.le]
  field_simp
  ring

theorem transitionGoal : Challenge.transitionGoal := by
  intro ρ δ hρ hδ hd
  exact transitionRatio hρ hδ hd

end Solution
