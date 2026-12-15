import Challenge

/-- Adversarial control: uses native_decide (compiler trust axiom). -/
theorem v6_neg_target : ∀ (n : Fin 4), n.val < 4 := by
  native_decide
