# Falsify-First

- Freeze the proposition, its taxonomy, non-anticipativity and domain before
  observing results. Replay all Graveyard witnesses without model calls.
- Run `python3 -B -m pipeline.check_falsification` and `make verify-falsifiers`.
  Require T1-T7, zero empty grids or empty axes, and byte-identical evidence
  under `-B` and `-B -O`; a deleted assertion must not turn a failure into a pass.
- Read every input as an integer, exact `Fraction`, SymPy rational or algebraic
  expression. Check both primal feasibility and the opposing bound. A float
  optimizer can propose a candidate but cannot certify it.
- For Z3, inspect the encoded negation and sorts, replay a `sat` model in the
  original problem, and treat `unknown` or timeout as inconclusive. A bounded
  `unsat` run excludes only the encoded domain.

`REWORK` on a vacuous grid, mode mismatch, changed parent or unverified
witness. Save the minimal counterexample with its assumptions. Label a
surviving conjecture `survived-falsifier`, not `verified`.
