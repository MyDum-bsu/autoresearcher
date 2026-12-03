# Autoresearcher v4, stages 0–1: local verification

**Scope:** advisor demonstration and offline workflow engine, based on `70f32db78bf5cb46044fb57f0008880f12da886a`. No new mathematical theorem, change of model, independent review or attestation. The candidate for review is the commit containing this report (`git rev-parse HEAD` on the delivered checkout).

| Reproduction from the repository root | Local result |
|---|---|
| `.venv/bin/python -B -m pytest -q engine/tests/` | **292 passed**, including 71 v4 engine, plugin, memory and study-export tests |
| `.venv/bin/python -B -m pytest -q domains/ogu_aro/tests/` | **102 passed**; **394 pytest cases** across the two suites |
| OGU plugin / `make verify-falsifiers` | 14 Graveyard controls reproduced; T1–T7 **7/7**, falsifier unit tests **17/17**, each in normal and optimized Python. The plugin compares replay outputs across modes. |
| From `verification/lean`: `lake build AroProofs.BridgeZonotopeEnvelope AroProofs.P6SupportFrontier AroProofs.Inventory`; `scripts/verify_lean_axioms.sh` from root | All three targets built (2,389 Lake jobs). Fresh `collectAxioms` queries over **55/55** named theorems passed the allowlist; **0 `sorry`** in the scoped sources. No Lean file changed. Lake's manifest warning persists; the manifest and installed Mathlib checkout both specify `c58b47adb340faa641e363aef2a460dc534bf172`. |
| `scripts/advisor_demo.sh` | **Exit 0 in 22.99 s** with the populated cache, including six rational regression cases and the 12-page PDF check. PDF SHA-256: `aa1256585603671f9ca91def0ae8acdf3f1d5e177b2c6b3203f079b276d0b125`. |
| `.venv/bin/python -B -m learn.build_pack opr-02 --guides-root learn/guides` | **4 files, 10,589 bytes** accepted by the local LearnHarness pack validator; fresh exports matched the checked-in notes. No server import. |

**How to read the count.** The 55 targets are 15 public and 6 private envelope theorems plus 34 public P6 theorems across the P6 family. `Inventory.lean` queries existing declarations; it does not define 55 theorems. `refuted_parent_c83f2a6` proves both raw optimality at 156 and `156 < 2046/13`. The separate perishable multi-site grid is not part of this kernel result. See the [Russian presentation](../docs/ADVISOR_DEMO_RU.md) and [English declaration map](../docs/ADVISOR_DEMO_EN.md).

**Engine.** The [runbook](../docs/V4_ENGINE.md) gives the preflight and resume commands. One OGU/ARO adapter runs real verifiers; two starter adapters describe contracts and fail closed without checkers. The JSON index has 28 nodes, 22 typed links and 16 refuted priors. Tests exercise over-budget rejection before launch, hard runtime stops, termination of a hung process group in under one second, atomic replacement failure, charged crash recovery, stale SHA and cross-family audit holds. The offline recipe cannot issue a review or attestation.

**Compatibility repair.** The inherited v3 proof index failed on the existing scalar inventory heading. It now parses the two additional tracks and multiline headings; the regression table retains every old count and adds exactly 34 P6 and 15 envelope public declarations. The historical replay API retains its restricted environment; the CLI routes nested temporary files into its own fixture. No falsifier test, frozen specification or proof was relaxed.

All local runs used repository storage or `~/.local/state/autoresearcher/` for scratch and checkpoints (set `TMPDIR` there before pytest). This is a local candidate for offline L1 and independent same-SHA review, not a release.
