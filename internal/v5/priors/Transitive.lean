theorem transitive : ∀ (x0 x1 x2 : Nat), x0 ≤ x1 → x1 ≤ x2 → x0 ≤ x2 :=
  fun _ _ _ h₁ h₂ => Nat.le_trans h₁ h₂
