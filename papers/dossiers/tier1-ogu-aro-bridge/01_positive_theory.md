# Positive Theory: One-Closure and Multi-Closure OGU--ARO Bridge

## Scope

The positive theory is an `exact_reformulation` result for linear terminal guaranteed control with exact state measurement, fixed recourse, rectangular stagewise uncertainty, polyhedral terminal constraints, and a signed linear terminal cost. The time-varying notation and the stationary frozen Lean core are distinguished in [docs/FOUNDATIONS.md](docs/FOUNDATIONS.md): the formal kernel verifies the stationary finite-horizon model, while the primer also gives time-varying notation for orientation.

## Constructive bridge

**F1--F2: state and deviation representations.** For a fixed prefix control block, the measured state is the nominal state plus the disturbance deviation. The forward rule \(b(\xi)=\pi(s_0+\xi)\) and inverse rule \(\pi(s)=b(s-s_0)\) translate source suffix policies and ARO deviation policies while preserving the observation fibre. Noise prefixes in one fibre \(L^{-1}(\xi)\) remain indistinguishable. The frozen declarations include `lean:BridgeFormalV2.Proofs.observation_fibre`, `lean:BridgeFormalV2.Proofs.forward_policy`, `lean:BridgeFormalV2.Proofs.reverse_policy`, and the whole-epigraph equality `lean:BridgeFormalV2.Proofs.epigraph_equality`.

**F3: exact elimination of future disturbance.** For every terminal row and the signed cost row, future uncertainty is eliminated by its support function. For rectangular stagewise boxes the support is the exact sum of stage support terms; no marginal approximation is introduced. The formal chain is represented by `lean:BridgeFormalV3.Proofs.attained_support`, `lean:BridgeFormalV3.Proofs.robust_row`, and `lean:BridgeFormalV3.Proofs.exact_tightening`.

**F4: finite measurable vertex reduction.** The finite vertex construction assigns one suffix block to every relevant extreme point and extends it by fixed barycentric interpolation. Because fixed recourse makes all tightened rows linear in the suffix block, vertex feasibility implies feasibility throughout the polytope. Two constructions must be distinguished. In the corner-indexed LP on the original disturbance box, a measurable right inverse selects a representative of the observation fibre and interpolation is lifted from that box. In the observed-image construction, a fixed triangulation of the image is interpolated directly and no right inverse is needed. The frozen evidence includes `lean:AroProofs.BridgeF4VertexLP.borel_right_inverse_exists`, `lean:AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_aro`, and `lean:AroProofs.BridgeF4VertexLP.extreme_vertex_lp_epigraph_eq_source`.

## Measured state-to-suffix algorithm

The constructive F4 algorithm is:

1. read the exact measured state \(s\) at the closure;
2. subtract the nominal prefix state \(s_0\) determined by the already fixed prefix control;
3. form the deviation \(\xi=s-s_0\);
4. in the corner-indexed construction, choose a measurable representative of the fibre \(L^{-1}(\xi)\) and interpolate on the original box;
5. in the observed-image construction, locate \(\xi\) directly in the fixed triangulation, with no right inverse;
6. interpolate the vertex suffix blocks with the corresponding barycentric weights;
7. apply the resulting whole suffix block causally, before future disturbance is revealed.

This is a Borel-measurable state-to-suffix construction, not a claim that the controller can distinguish merged histories and not a claim that an affine restriction is optimal.

## Generalizations and boundaries

**G1.** For multiple closures the translation is recursive: past decisions are fixed data, the current measurement is converted to its deviation coordinate, and the next block is chosen before the next uncertainty block. Current-state Markov rules are a restriction of history rules and can be strictly weaker at two closures; see `lean:AroProofs.BridgeG1Multistage.multistage_history_epigraph_eq_aro` and `lean:AroProofs.BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2`.

**G2.** Support tightening extends rowwise to nonempty compact stagewise uncertainty sets through Minkowski support functions. Finite vertex reduction remains polyhedral evidence; non-polyhedral conic geometry is a boundary, represented by `lean:AroProofs.BridgeG2ConicSupport.general_exact_tightening` and `lean:AroProofs.BridgeG2ConicSupport.l2_ball_not_finset_conv_2d`.

## Certificate form

For minimization, the dossier uses only two-sided evidence of the form
\[
  L\le V^\star\le J\le U,
\]
where \(L\) is a relaxation, dual, or adversarial lower bound for the unrestricted causal problem and \(J\le U\) is the verified worst-case cost of a feasible causal policy. Equality \(L=U\) is the exact-value case. A reward presentation of the same certificate has interval \([-U,-L]\). Existing measured rows are linked, not reinterpreted here: [phase_map.csv](papers/dossiers/tier1-ogu-aro-bridge/phase_map.csv) and [certificates.json](papers/dossiers/tier1-ogu-aro-bridge/certificates.json).

## Formal anchors

The immutable declaration checklist is [verification/lean/AroProofs/Inventory.lean](verification/lean/AroProofs/Inventory.lean); the stationary model core is [verification/lean/BridgeFormalV2/Model.lean](verification/lean/BridgeFormalV2/Model.lean). Additional exact boundary anchors used in the positive narrative are:

- O1 simplex/shear boundary: `lean:AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex`, `lean:AroProofs.BridgeO1FullRankRecourse.exists_bridge_2d_fullrank_invertible_strict_adr_gap`;
- O2 lifting boundary: `lean:AroProofs.BridgeO2LiftedADR.exists_bridge_2d_separable_strict_gap`, `lean:AroProofs.BridgeO2LiftedADR.diagonal_lifted_adr_exact_on_box2d`;
- O4 scheduling boundary: `lean:AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy`;
- O8 quantifier boundary: `lean:AroProofs.BridgeO8QuantifierGap.exists_prefix_zero_full_strict_gap_witness`.

The illustrative scalar lemmas P1--P3 are represented by `lean:AroProofs.Aroform.info_value_monotone`, `lean:AroProofs.Aroform.one_d_exactness`, `lean:AroProofs.Aroform.l2a_diff_two_path`, and `lean:AroProofs.Aroform.l2a_sum_two_path`.
