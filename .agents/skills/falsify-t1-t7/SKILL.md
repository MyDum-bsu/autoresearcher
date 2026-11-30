---
name: falsify-t1-t7
description: Screen a precise conjecture against the executable Graveyard and a nonempty exact T1-T7 battery before proof.
---

# Try to break the quantifiers first

Write down the assumptions, predicted verdict and admissible information for
each candidate **before** consulting the outputs. Use this 0-token Graveyard
pre-screen at repository root; no Board, model or solver service is involved.

```sh
python3 -B -m domains.ogu_aro.graveyard_witnesses.replay
python3 -B -m pipeline.check_falsification
make verify-falsifiers
```

The first command returns an ID and evidence hash per witness. Match each
applicable witness to the proposed assumptions and conclusion. The second
replays the registry and T1-T7 in `-B` and `-B -O` and compares bytes. For a
single mismatch inspect, for example,
`python3 -B -m verification.falsifiers.battery_t1_t7 --json`. Reproducing known
verdicts is calibration, **not** evidence that the new prediction survived.

**Checklist**

- For each new instance pin a nonempty parameter grid and expected point
  count. Compute exact feasible and adversarial bounds with `Fraction` LP
  (`run_oracle("exact_lp", ...)`); use SymPy rational or algebraic arithmetic
  for symbolic boundaries. Substitute the witness back into the original rows.
  For example:

  ```sh
  python3 -B -c 'from fractions import Fraction; from domains.ogu_aro import OguAroDomainAdapter as A; r=A().run_oracle("exact_lp", [1], A_ub=[[-2]], b_ub=[-1]); raise SystemExit(not (r.status=="optimal" and r.objective==Fraction(1,2)))'
  ```
- For a logical boundary encode the negation in Z3 using exact `Real` or
  `Int` sorts. A scratch installation can check the equal-observation control:
  `python3 -B -c 'from z3 import Function,RealSort,Reals,Solver,unsat; x,y=Reals("x y"); p=Function("p",RealSort(),RealSort()); s=Solver(); s.add(x==y,p(x)!=p(y)); raise SystemExit(s.check()!=unsat)'`.
  Preserve the SMT query and replay any `sat` assignment in the domain model.
- Save predictions, actual results, digest and both mode receipts. A
  counterexample gets a stable ID; a corrected claim gets a new parent link.

**Failure modes:** reject floats used as proofs, `assert`-only guards, missing
cases, empty grids, mismatched bytes or anticipative policies. Missing Z3 or
`unknown` is not `unsat`. Finite agreement permits refinement, not attestation.
