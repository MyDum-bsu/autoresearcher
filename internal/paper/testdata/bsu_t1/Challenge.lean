import Mathlib

noncomputable section
namespace Challenge

def vVertex (ρ U : ℝ) : ℝ := max 0 (ρ - U)

def vNoisyOpt (ρ δ U : ℝ) : ℝ := max (min ρ δ) (vVertex ρ U)

def vADR (ρ δ U : ℝ) : ℝ :=
  if δ < ρ then ρ - min 1 (U / (ρ + δ)) * (ρ - δ) else ρ

def transitionGoal : Prop := ∀ ρ δ : ℝ, 0 < ρ → 0 < δ → δ < ρ →
  vADR ρ δ (ρ - δ) / vNoisyOpt ρ δ (ρ - δ) = (3 * ρ - δ) / (ρ + δ)

end Challenge
end
