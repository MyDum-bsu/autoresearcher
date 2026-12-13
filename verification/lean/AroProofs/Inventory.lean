import AroProofs.BridgeF1F2
import AroProofs.Aroform
import AroProofs.BridgeF3Draft
import AroProofs.BridgeF4CornerLP
import AroProofs.BridgeF4ExtremeLP
import AroProofs.BridgeZonotopeEnvelope
import AroProofs.BridgeG2ConicSupport
import AroProofs.BridgeO4ClosureValue
import AroProofs.BridgeG1Multistage
import AroProofs.BridgeO1ADRExactness
import AroProofs.BridgeO8QuantifierGap
import AroProofs.BridgeO4Scheduling
import AroProofs.BridgeO1FullRankRecourse
import AroProofs.BridgeO2LiftedADR
import AroProofs.BridgeG1MarkovSufficiency
import AroProofs.BridgeO4SubmodularSubclass
import AroProofs.BridgeP5CausalLocalAffine
import AroProofs.P5ZonotopeExactness
import AroProofs.BridgeP7CausalLiftingO8
import AroProofs.P7GeneratorHierarchy
import AroProofs.P6SupportFrontier
import AroProofs.P6CoupledAdaptivityGap

-- Scalar durable inventory: distinct from the frozen envelope and perishable benchmark.
#print axioms AroProofs.P6.blind_column_lower
#print axioms AroProofs.P6.blind_zero_cost_lower
#print axioms AroProofs.P6.staticStock_affine
#print axioms AroProofs.P6.staticStock_support
#print axioms AroProofs.P6.staticStock_feasible
#print axioms AroProofs.P6.staticStock_worst
#print axioms AroProofs.P6.lag_feasible
#print axioms AroProofs.P6.capped_feasible
#print axioms AroProofs.P6.lag_worst
#print axioms AroProofs.P6.capped_worst
#print axioms AroProofs.P6.lag_affine
#print axioms AroProofs.P6.lag_support_card
#print axioms AroProofs.P6.adaptive_lower
#print axioms AroProofs.P6.buffered_zero
#print axioms AroProofs.P6.buffered_causal
#print axioms AroProofs.P6.buffered_covers
#print axioms AroProofs.P6.buffered_inc_before
#print axioms AroProofs.P6.buffered_inc_terminal
#print axioms AroProofs.P6.buffered_raw_nonneg
#print axioms AroProofs.P6.buffered_cost_of_balance
#print axioms AroProofs.P6.buffered_cost
#print axioms AroProofs.P6.bufferRawAffine_eq
#print axioms AroProofs.P6.bufferRawSupport_le
#print axioms AroProofs.P6.demand_prefix
#print axioms AroProofs.P6.normalized_covers
#print axioms AroProofs.P6.raw_cost_of_agreement
#print axioms AroProofs.P6.raw_cost_normalized
#print axioms AroProofs.P6.affine_causal
#print axioms AroProofs.P6.sparse_value_lower
#print axioms AroProofs.P6.static_value
#print axioms AroProofs.P6.adaptive_value
#print axioms AroProofs.P6.sparse_bracket
#print axioms AroProofs.P6.terminal_buffer_exact
#print axioms AroProofs.P6.refuted_parent_c83f2a6

-- Scalar durable inventory: related P6 timing results (beacon/pulse plant, not stock dynamics).
#print axioms AroProofs.P6CoupledAdaptivityGap.one_closure_is_static
#print axioms AroProofs.P6CoupledAdaptivityGap.one_closure_levels_eq
#print axioms AroProofs.P6CoupledAdaptivityGap.coupling_witness
#print axioms AroProofs.P6CoupledAdaptivityGap.load_reset
#print axioms AroProofs.P6CoupledAdaptivityGap.window_head
#print axioms AroProofs.P6CoupledAdaptivityGap.rollout_inputs_ok
#print axioms AroProofs.P6CoupledAdaptivityGap.adaptive_minimum
#print axioms AroProofs.P6CoupledAdaptivityGap.static_minimum
#print axioms AroProofs.P6CoupledAdaptivityGap.one_purchase_minimum
#print axioms AroProofs.P6CoupledAdaptivityGap.strict_dimension_gap

-- BridgeFormalV2 F1/F2 (10 targets)
#print axioms BridgeFormalV2.Proofs.nonempty_blocks
#print axioms BridgeFormalV2.Proofs.expansion
#print axioms BridgeFormalV2.Proofs.prefix_split
#print axioms BridgeFormalV2.Proofs.source_chronology
#print axioms BridgeFormalV2.Proofs.suffix_expansion
#print axioms BridgeFormalV2.Proofs.exogenous_image
#print axioms BridgeFormalV2.Proofs.observation_fibre
#print axioms BridgeFormalV2.Proofs.forward_policy
#print axioms BridgeFormalV2.Proofs.reverse_policy
#print axioms BridgeFormalV2.Proofs.epigraph_equality

-- AroProofs.Aroform P1-P3 (5 core targets)
#print axioms AroProofs.Aroform.info_value_monotone
#print axioms AroProofs.Aroform.l1_eq_max_sum_diff
#print axioms AroProofs.Aroform.one_d_exactness
#print axioms AroProofs.Aroform.l2a_diff_two_path
#print axioms AroProofs.Aroform.l2a_sum_two_path

-- BridgeFormalV3 F3 draft (4 targets)
#print axioms BridgeFormalV3.Proofs.future_expansion
#print axioms BridgeFormalV3.Proofs.attained_support
#print axioms BridgeFormalV3.Proofs.robust_row
#print axioms BridgeFormalV3.Proofs.exact_tightening

-- R12 Run-01 F4: Finite Vertex-LP & Borel Selector over Zonotope Xi (9 targets)
#print axioms AroProofs.BridgeF4VertexLP.borel_right_inverse_exists
#print axioms AroProofs.BridgeF4VertexLP.vertex_lp_to_aro
#print axioms AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_aro
#print axioms AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_source
#print axioms AroProofs.BridgeF4VertexLP.zonotopeVertices_finite
#print axioms AroProofs.BridgeF4VertexLP.extreme_vertex_lp_to_aro
#print axioms AroProofs.BridgeF4VertexLP.extreme_vertex_lp_epigraph_eq_aro
#print axioms AroProofs.BridgeF4VertexLP.extreme_vertex_lp_epigraph_eq_source
#print axioms AroProofs.BridgeF4VertexLP.extreme_vertex_lp_eq_corner_lp

-- One-closure F4: exact suffix elimination and prefix zonotope support.
-- Private helpers are inventoried in the defining module, where their names resolve.
#print axioms AroProofs.BridgeZonotopeEnvelope.Row.value_cons
#print axioms AroProofs.BridgeZonotopeEnvelope.Row.pair_value
#print axioms AroProofs.BridgeZonotopeEnvelope.step_exact
#print axioms AroProofs.BridgeZonotopeEnvelope.project_exact
#print axioms AroProofs.BridgeZonotopeEnvelope.project_level_nonpos
#print axioms AroProofs.BridgeZonotopeEnvelope.frozen_level_nonpos
#print axioms AroProofs.BridgeZonotopeEnvelope.frozen_project_exact
#print axioms AroProofs.BridgeZonotopeEnvelope.prefix_support_attained
#print axioms AroProofs.BridgeZonotopeEnvelope.envelopeAt_iff_vertex
#print axioms AroProofs.BridgeZonotopeEnvelope.envelopeAt_iff_policy
#print axioms AroProofs.BridgeZonotopeEnvelope.envelope_eq_vertex
#print axioms AroProofs.BridgeZonotopeEnvelope.envelope_eq_aro
#print axioms AroProofs.BridgeZonotopeEnvelope.envelope_eq_source
#print axioms AroProofs.BridgeZonotopeEnvelope.nominalFloor_le
#print axioms AroProofs.BridgeZonotopeEnvelope.two_sided_certificate

-- R12 Run-01 G2: General Compact Convex / Conic Support Tightening (7 targets)
#print axioms AroProofs.BridgeG2ConicSupport.general_attained_support
#print axioms AroProofs.BridgeG2ConicSupport.general_robust_row
#print axioms AroProofs.BridgeG2ConicSupport.general_exact_tightening
#print axioms AroProofs.BridgeG2ConicSupport.box_support_eq_f3
#print axioms AroProofs.BridgeG2ConicSupport.l1_cross_polytope_support
#print axioms AroProofs.BridgeG2ConicSupport.l2_soc_ball_support
#print axioms AroProofs.BridgeG2ConicSupport.l2_ball_not_finset_conv_2d

-- R12 Run-01 O4 (partial): Single-Closure Value of Measurement Foundation (7 targets)
#print axioms AroProofs.BridgeO4ClosureValue.openLoop_subset_aro
#print axioms AroProofs.BridgeO4ClosureValue.openLoop_subset_source
#print axioms AroProofs.BridgeO4ClosureValue.zero_gain_of_unconstrained_terminal
#print axioms AroProofs.BridgeO4ClosureValue.zero_gain_of_prefix_in_terminal_kernel
#print axioms AroProofs.BridgeO4ClosureValue.openLoop_eq_shared_corner_lp
#print axioms AroProofs.BridgeO4ClosureValue.strict_gain_iff_corner_separation
#print axioms AroProofs.BridgeO4ClosureValue.exists_strict_value_of_measurement_gap

-- R12 Run-01 G1 (partial): Multi-Closure k >= 2 Bridge & Markov vs History (6 targets)
#print axioms AroProofs.BridgeG1Multistage.multistage_stage_split
#print axioms AroProofs.BridgeG1Multistage.multistage_forward_policy
#print axioms AroProofs.BridgeG1Multistage.multistage_reverse_policy
#print axioms AroProofs.BridgeG1Multistage.multistage_history_epigraph_eq_aro
#print axioms AroProofs.BridgeG1Multistage.multistage_markov_subset_history
#print axioms AroProofs.BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2

-- R12 Run-01 O1 (partial): ADR Exactness Simplex/Syzygy & 1D-vs-2D Bridge Dichotomy (7 targets)
#print axioms AroProofs.BridgeO1ADRExactness.static_subset_adr_subset_aro
#print axioms AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex
#print axioms AroProofs.BridgeO1ADRExactness.barycentric_syzygy_adr_coupling
#print axioms AroProofs.BridgeO1ADRExactness.chen_zhang_t3_adr_gap
#print axioms AroProofs.BridgeO1ADRExactness.bridge_adr_subset_aro_and_source
#print axioms AroProofs.BridgeO1ADRExactness.bridge_adr_exact_1d
#print axioms AroProofs.BridgeO1ADRExactness.exists_bridge_2d_strict_adr_gap

-- Autonomous Cycle 01 O8 (partial): Minimax vs Maximin Quantifier-Order Gap Hierarchy (7 targets)
#print axioms AroProofs.BridgeO8QuantifierGap.aro_subset_prefixMaximin
#print axioms AroProofs.BridgeO8QuantifierGap.source_subset_prefixMaximin
#print axioms AroProofs.BridgeO8QuantifierGap.prefixMaximin_subset_fullMaximin
#print axioms AroProofs.BridgeO8QuantifierGap.prefixMaximin_iff_tightened
#print axioms AroProofs.BridgeO8QuantifierGap.zero_gap_hierarchy_of_unconstrained_terminal
#print axioms AroProofs.BridgeO8QuantifierGap.exists_strict_quantifier_gap_witness
#print axioms AroProofs.BridgeO8QuantifierGap.exists_prefix_zero_full_strict_gap_witness

-- Autonomous Cycle 02 O4/O7: Multi-Closure Scheduling Lattice, Supermodular Synergy & Bidirectional Dominance (8 targets)
#print axioms AroProofs.BridgeO4Scheduling.schedEmpty_subset_schedR1
#print axioms AroProofs.BridgeO4Scheduling.schedEmpty_subset_schedR2
#print axioms AroProofs.BridgeO4Scheduling.schedR1_subset_schedR12
#print axioms AroProofs.BridgeO4Scheduling.schedR2_subset_schedR12
#print axioms AroProofs.BridgeO4Scheduling.sched_collapse_of_unconstrained_terminal
#print axioms AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy
#print axioms AroProofs.BridgeO4Scheduling.exists_strict_submodular_and_early_dominance
#print axioms AroProofs.BridgeO4Scheduling.exists_strict_late_dominance

-- Autonomous Cycle 03 O1/O2/O5 & F3: Diagonal Exactness, Full-Rank Shear Refutation (H-O1-1) & Linear Gap Scaling (8 targets)
#print axioms AroProofs.BridgeO1FullRankRecourse.futureRowSupport_nonneg
#print axioms AroProofs.BridgeO1FullRankRecourse.futureRowSupport_neg
#print axioms AroProofs.BridgeO1FullRankRecourse.futureRowSupport_add_le
#print axioms AroProofs.BridgeO1FullRankRecourse.bridge_adr_exact_of_unconstrained_terminal
#print axioms AroProofs.BridgeO1FullRankRecourse.bridge_adr_exact_diagonal
#print axioms AroProofs.BridgeO1FullRankRecourse.shearRecourse_bijective
#print axioms AroProofs.BridgeO1FullRankRecourse.exists_bridge_2d_fullrank_invertible_strict_adr_gap
#print axioms AroProofs.BridgeO1FullRankRecourse.exists_bridge_linear_adr_gap_scaling

-- Autonomous Cycle 04 O2/O5: Lifted & Piecewise-Affine Decision Rules, Omega(d) Cross-Polytope Ratio, Separable Refutation (H-O2-1) & Diagonal-Hinge Restoration (8 targets)
#print axioms AroProofs.BridgeO2LiftedADR.lifted_adr_hierarchy_and_affine_collapse
#print axioms AroProofs.BridgeO2LiftedADR.lifted_barycentric_syzygy_coupling
#print axioms AroProofs.BridgeO2LiftedADR.l1_cross_polytope_adr_ratio_linear
#print axioms AroProofs.BridgeO2LiftedADR.segregated_ladr_exact_on_l1_cross_polytope
#print axioms AroProofs.BridgeO2LiftedADR.separable_rule_square_syzygy
#print axioms AroProofs.BridgeO2LiftedADR.exists_bridge_2d_separable_strict_gap
#print axioms AroProofs.BridgeO2LiftedADR.diagonal_lifted_adr_exact_on_box2d
#print axioms AroProofs.BridgeO2LiftedADR.bridge_diagonal_lifted_adr_exact_2d_box

-- Program A G1 (partial): Markov Sufficiency via Measurable Reconstruction, Information-State Compression & Merge-Loss Necessity (3 targets)
#print axioms AroProofs.BridgeG1MarkovSufficiency.multistage_markov_eq_history_of_injective
#print axioms AroProofs.BridgeG1MarkovSufficiency.info_state_sufficiency_eq_history
#print axioms AroProofs.BridgeG1MarkovSufficiency.merged_targets_force_loss

-- Program A O4: Submodular Subclass — Disjoint-Support Modularity, Concave Weighted-Radius Diminishing Returns & Single-Closure Quasiconvexity (5 targets)
#print axioms AroProofs.BridgeO4SubmodularSubclass.separable_epigraph
#print axioms AroProofs.BridgeO4SubmodularSubclass.separable_gain_modular
#print axioms AroProofs.BridgeO4SubmodularSubclass.diminishing_returns_of_nested_revelation
#print axioms AroProofs.BridgeO4SubmodularSubclass.nested_gain_submodular
#print axioms AroProofs.BridgeO4SubmodularSubclass.single_closure_quasiconvex

-- Program B O1 (P5): Three-Stage Causal Local Affine Feasibility vs. Non-Anticipativity (4 targets)
#print axioms AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_of_product_or_simplex_projection
#print axioms AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_on_simplex_product
#print axioms AroProofs.BridgeP5CausalLocalAffine.causal_local_affine_feasible_of_fiber_retraction
#print axioms AroProofs.BridgeP5CausalLocalAffine.exists_simple_support_causal_local_affine_gap

-- Program B O1 (P5): Generator-aligned zonotope ADRs, repair bounds and measurable selection (6 targets)
#print axioms AroProofs.P5ZonotopeExactness.transport_level
#print axioms AroProofs.P5ZonotopeExactness.corner_defect_zero
#print axioms AroProofs.P5ZonotopeExactness.adr_exact_of_generator_alignment
#print axioms AroProofs.P5ZonotopeExactness.adr_additive_gap
#print axioms AroProofs.P5ZonotopeExactness.adr_relative_gap
#print axioms AroProofs.P5ZonotopeExactness.corner_markov_selection

-- Program B O8 (H-O8-1): Parametric Quantifier-Gap Formula & Multidimensional Suffix Coverage (3 targets)
#print axioms AroProofs.BridgeP7CausalLiftingO8.parametric_1d_quantifier_gap_formula
#print axioms AroProofs.BridgeP7CausalLiftingO8.prefix_quantifier_gap_zero_of_suffix_coverage
#print axioms AroProofs.BridgeP7CausalLiftingO8.prefix_quantifier_gap_zero_nd_integrator

-- Program B O2/O5 (P7): Nested Causal Lifting Hierarchy, O(1/m) Convergence & d-D Kuhn Exactness (4 targets)
#print axioms AroProofs.BridgeP7CausalLiftingO8.nested_lifted_adr_hierarchy_monotone
#print axioms AroProofs.BridgeP7CausalLiftingO8.nested_grid_relaxation_lower_bounds_monotone
#print axioms AroProofs.BridgeP7CausalLiftingO8.breakpoint_hinge_lifting_error_bound_and_convergence
#print axioms AroProofs.BridgeP7CausalLiftingO8.kuhn_pwa_exact_on_box_nd

-- Program B O2/O5 (P7): polynomial prefix dictionary and multistage robust values
#print axioms AroProofs.P7GeneratorHierarchy.feature_dimension_bound
#print axioms AroProofs.P7GeneratorHierarchy.lifted_policy_causal
#print axioms AroProofs.P7GeneratorHierarchy.policy_embedding
#print axioms AroProofs.P7GeneratorHierarchy.worst_case_monotone
