---
name: lean4-frozen-core
description: Admit a surviving general claim to the immutable Lean 4 bridge and audit its kernel evidence.
---

# Prove the stated claim, not a convenient variant

**Inputs:** approved statement, physical-page anchor, falsifier and ablation
receipts, clean candidate SHA, pinned Lean toolchain and offline Mathlib cache.
Run at repository root. Do not fetch dependencies during a gate.

```sh
set -eu
: "${BASE_SHA:?set the independently pinned pre-proof commit}"
git diff --exit-code "$BASE_SHA" -- verification/lean/BridgeFormalV2/Model.lean verification/lean/BridgeFormalV2/Goals.lean verification/lean/manifests/frozen-core-sha256.json
make verify-lean
git rev-parse HEAD
python3 -B verification/gates/verify_claim.py --gate=g3 --base-ref "$BASE_SHA" --json
python3 -B -c 'from domains.ogu_aro import OguAroDomainAdapter as A; print(*A().list_verified_lean_decls(), sep="\n")'
```

**Checklist**

1. Run the pinned `required_kernel_receipt` recipe only from an independently
   approved pack, on the clean SHA inside the offline Lean environment. Retain
   the SHA, stdout and exit code; the Python L1 image cannot issue this receipt.
   Compare the frozen `BridgeFormalV2.{Model,Goals}` hashes to the pinned G3
   manifest. Put a new proof in a proof module, never in the frozen statement.
2. Add its import and `#print axioms` in `verification/lean/AroProofs/Inventory.lean`.
   Inspect the compiled output for **that name**, not just the declaration count.
   Require 0 `sorry`, no `sorryAx`, and axioms a subset of
   `{propext, Classical.choice, Quot.sound}`.
3. Check C1-C6: feasible witness, infeasible target, indistinguishable
   histories, signed cost, false bound rejection and incompatible future
   demand. C1-C4/C6 pass; C5/C6Negative reject at the expected expressions.
4. Send the declaration, hashes, controls and exact quantifier correspondence
   to an independent Formalist for Semantic Fidelity. Keep the result below
   `verified` until that review agrees at the same SHA.

**Failure modes:** a missing cache is a hold, not an intended negative
control. A static pass is not a kernel receipt. A fixed-size positive example,
weakened goal, extra observation or new axiom returns to refinement.
