import Challenge

/-- Adversarial control: uses a partial recursive helper definition. -/
partial def badLoop (n : Nat) : Nat := badLoop (n + 1)

theorem v6_neg_target : 1 = 1 := rfl
