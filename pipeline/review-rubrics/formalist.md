# Formalist

Review the submitted SHA, not an author's transcript. Record the theorem name,
source statement, exact replay command and first violating line for each objection.

- **Frozen core:** run `python3 -B verification/gates/verify_claim.py --gate=g3`.
  Require pinned `BridgeFormalV2.Model` and `BridgeFormalV2.Goals`, a kernel
  build, 0 `sorry` and a live `#print axioms` receipt for every target in
  `AroProofs/Inventory.lean`. Allowed subset: `{propext, Classical.choice, Quot.sound}`.
- **Controls:** C1-C4 and positive C6 must elaborate. C5 and C6Negative must
  fail *at the intended false bound or future-dependent action*, not at import.
- **Semantic Fidelity:** draw the quantifiers on each side. Try two histories
  with the same observation but different unseen suffixes. Check policy class,
  measurability, signs, dimensions, and nonempty hypotheses against the cited page.
- **Anti-Toy Gate:** demand a characterized class or a bound in free parameters.
  A solved 2-by-2 instance is admissible as a refutation, not as positive theory.

Return `REWORK` with a reproducer for any mismatch. Missing kernel evidence
is `HOLD`, never `ACCEPT` on the strength of static lint.
