# OPR-02: What must a causal decision remember? — Practice and replay

1. At (T,G,c,h,s) = (4,2,10,1,0), compute the blind lower bound. **Check:** b = (1,2,2,2), hence L = 20 + 7 = 27. The same cumulative static schedule covers every path and pays most at zero, so U = 27. This is the normalized, zero-offset model; do not compare 27 with the raw value 156.

2. Why not project after maximizing each row separately over prefix disturbances? **Check:** the choice of suffix depends on the observed prefix. Rowwise worst cases can correspond to different observations; they need not impose simultaneous obligations on a single action. Future disturbances, by contrast, are unknown when that action is chosen.

3. Which computations would need new evidence? **Check:** Lean uses iterated elimination for the frozen envelope, not the Python sign-cell enumeration. Exact rational LP checks on finite instances do not establish asymptotics. The perishable scale grid and below-floor interpolation are not certified by `terminal_buffer_exact`.

### Reproduce locally, from the checkout root

Use the pinned local Lean/Mathlib installation and the project Python environment. The Wave 1 report records the envelope audit (21 declarations including six private helpers); Wave 2 records 34 public P6 declarations across the P6 modules. These are historical local receipts. A matching source digest is not a fresh kernel check. To replay, inspect the named axiom outputs, not just the build exit code. The reported allowed dependencies are `propext`, `Classical.choice`, and `Quot.sound`.

```sh
export TMPDIR="$HOME/.local/state/autoresearcher/tmp"
timeout 5s mkdir -p "$TMPDIR"
(cd verification/lean && timeout 120s lake build AroProofs.BridgeZonotopeEnvelope AroProofs.P6SupportFrontier AroProofs.Inventory && timeout 120s lake env lean AroProofs/Inventory.lean)
timeout 120s python -B -m pytest -q -p no:cacheprovider --basetemp="$TMPDIR/opr02-study-replay" domains/ogu_aro/tests/test_zonotope_envelope.py domains/ogu_aro/tests/test_p6_support_frontier.py domains/ogu_aro/tests/test_program_b.py::test_p6_sparsity_dichotomy_and_entry_necessity
```

## Evidence index (repository paths and SHA-256)

- `domains/ogu_aro/tests/test_p6_support_frontier.py`: `af32920371cf71072425957ebdf3672e72d3b62dbbeeaaa2911b87a8c94800d7`
- `domains/ogu_aro/tests/test_program_b.py`: `5753fcba3f33793463c515e7a2f812c9acf7616b3c2bf6ea4255a0a01826edfa`
- `domains/ogu_aro/tests/test_zonotope_envelope.py`: `1f3b609f2ef11fe9c430c3b030914b904c972e2cce06552f772ca63f94005cbf`
- `research/ASTRA_S1_BREAKTHROUGH_REPORT.md`: `351810f4f6b0cf59c90ecd5a8f4c16d1a8dc40695371176239d4d7bd3f4e26a3`
- `research/ASTRA_S1_P6_AXIOMS.txt`: `357cf71db3fb2b2f13bac3fc125624bc657267d658ff5c0970502d87cbfdad92`
- `research/ASTRA_S1_WAVE2_REPORT.md`: `24029eddf992f75e030e8649f22730630f426624c2e2036ba78f8435a1cd2510`
- `verification/lean/AroProofs/BridgeZonotopeEnvelope.lean`: `de07154ff38ad7d5156cd24c738473ec76f1598b9fd5e35c2d9337a4e15d8938`
- `verification/lean/AroProofs/Inventory.lean`: `5f65d237be383da7498f1146aadbf40fefcafa6428c91a1646d7993ded347c33`
- `verification/lean/AroProofs/P6SupportFrontier.lean`: `c2c3577217a915edb6dec78f5663cb257bdb394bf56485168983c4f34ecc2402`

Local study material. Export does not verify a proof, record a review, or attest a result.
