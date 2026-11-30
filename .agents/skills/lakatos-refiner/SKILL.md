---
name: lakatos-refiner
description: Refine a refuted conjecture in a branching hypothesis tree without rewriting its evidence.
---

# Refute->Refine

Start a **Branching Hypothesis Tree** with 3-5 competing, falsifiable
statements about the same model. Each node records its ID, parent, quantifiers,
taxonomy, assumptions and a prediction disagreeing with at least one sibling.

```sh
python3 -B -m domains.ogu_aro.graveyard_witnesses.replay O1-fullrank-shear-gap
python3 -B -m domains.ogu_aro tier2b_causal_adr_lifting
python3 -B -m pipeline.check_falsification
```

**Checklist**

1. Replay the complete trap bank before proof. For example the shear has
   invertible recourse and a terminal box but separates ADR from ARO. Mark
   the full-rank parent `refuted`; preserve its original statement, SHA,
   matrix, information pattern and exact opposing bounds.
2. Create a child with a new ID and one explicit change, e.g. test
   coordinatewise decoupling instead of invertibility. Predict the child's
   behavior on the shear **and** the diagonal contrast before computing it.
3. Fill an Assumption-Necessity table: `child ID | dropped assumption |
   other assumptions checked | smallest witness + checker | conclusion |
   retained / redundant / unresolved`. A `redundant` row needs a proof
   without the assumption; lack of a counterexample is `unresolved`.
4. Rerun exact cases and ablations. Forward only a parametric surviving child
   to the Anti-Toy Gate. Stop at the spec's Lakatos iteration cap with the
   remaining branches visible.

**Failure modes:** never overwrite a refuted parent, hide a failed sibling,
reuse a witness violating a retained assumption, or promote finite evidence
to necessity. Preserve unresolved forks for the next scoped decision.
