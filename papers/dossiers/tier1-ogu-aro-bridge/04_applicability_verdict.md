# Applicability Verdict

## Canonical claim taxonomy

| Taxonomy term | Definition used in this project | Non-implication |
|---|---|---|
| `exact_reformulation` | At each objective level, translate feasible policies in both directions while preserving the observations available at each decision. | A finite LP reformulation does not imply that its solution is an affine policy. |
| `policy_class_exactness` | Under stated assumptions, restricting the policy class preserves the optimal value or the full epigraph. Specify which equality is proved. | Agreement on a sample or existence of a feasible affine policy does not prove optimality. |
| `ldr_sparsity` | Within the specified class of linear decision rules (LDR), an optimizer exists with a stated bound on the number of nonzero coefficients. | A sparse optimal LDR need not be optimal among all causal policies. |
| `feasibility_and_stability` | Establish causal feasibility and specify the perturbations, neighbourhood and margin over which it persists. | Local feasibility is neither global feasibility nor equality of optimal values. |

## Where the bridge applies

The positive bridge is an exact polyhedral reduction for the stated fixed-recourse, rectangular, exactly measured terminal problem. It applies at the level of whole epigraphs when the finite vertex construction is available. It does not require injectivity of the disturbance-to-deviation map, because the measurable fibre selector chooses a representative without claiming that merged histories are distinguishable.

Simplex exactness and box exactness are separate questions. Barycentric or syzygy arguments can prove `policy_class_exactness` for affine rules on a simplex or on a deliberately restricted one-dimensional observation segment. They do not transfer to the two-dimensional shear square. The full-rank shear witness `O1-fullrank-shear-gap` has adjustable value 5 and affine value 6, so invertibility of recourse alone is not an exactness hypothesis.

The causal/clairvoyant distinction is also strict. A suffix policy may use only information available at its closure. Prefix maximin, full-trajectory clairvoyance, and causal minimax are different quantifier orders; the witness `O8-sion-gap` separates causal from prefix maximin. It is not evidence separating prefix from full clairvoyance. No causal theorem in this dossier should be read as a clairvoyant dynamic-programming theorem.

## What the results do not imply

- **Exact polyhedral reduction is not affine optimality.** The finite vertex LP is an `exact_reformulation` of the adjustable epigraph. Its solution may be piecewise affine or measurable in the observation, but that does not make ordinary ADR optimal.
- **Simplex success is not square success.** Affine exactness on a simplex does not survive the full-rank shear interaction on the square.
- **Shear failure is repaired by interaction lifting, not by separable coordinates.** The witness `O2-separable-lifting-gap` rules out coordinate-separable lifting as a general exactness mechanism; the diagonal feature \(|v_1-v_2|\) is the positive interaction lift in the running example.
- **Causal is not clairvoyant.** The O8 quantifier-order witnesses must remain separate from value-of-measurement statements.
- **Sparse within LDR is not sparse universally.** An `ldr_sparsity` statement compares only linear decision rules inside the specified class and uncertainty geometry; it does not bound support or cost for unrestricted causal policies.
- **Robust feasibility is not a stability theorem.** A `feasibility_and_stability` claim must state the perturbation neighbourhood and margin actually certified. Feasible robust rows do not by themselves establish continuity or stability of the optimal value.
- **A restricted ADR certificate is not unrestricted optimality.** A feasible affine policy gives an upper bound for minimization. Since ADR is a restriction of the causal class, that certificate cannot lower-bound the unrestricted value and cannot prove equality unless a separate unrestricted lower bound closes the interval.

## Frontier ranking

The ranking follows [docs/ROADMAP.md](docs/ROADMAP.md) and uses the child specifications already present in this dossier.

1. **Program A — closure scheduling and memory:** [spawn_program_a_scheduling.yaml](papers/dossiers/tier1-ogu-aro-bridge/06_frontier_spawns/spawn_program_a_scheduling.yaml). This is the first spawn because the bridge already isolates exact observation fibres and measurable suffix transfer. Its decisive boundaries are `O4-supermodular-synergy`, `D1`, and `D2`: nested information monotonicity survives, but universal submodularity and merged-history distinguishability do not.
2. **Program B — causal ADR and lifting:** [spawn_program_b_causal_adr.yaml](papers/dossiers/tier1-ogu-aro-bridge/06_frontier_spawns/spawn_program_b_causal_adr.yaml). This is second because it inherits sharp positive and negative boundaries from `O1-fullrank-shear-gap`, `O2-separable-lifting-gap`, and `O8-sion-gap`, but open causal-gluing, sparsity, and hierarchy-convergence questions remain broader than the Tier-1 bridge.
3. **Tier-3 conic/nonrectangular frontier:** [spawn_tier3_conic_nonrect.yaml](papers/dossiers/tier1-ogu-aro-bridge/06_frontier_spawns/spawn_tier3_conic_nonrect.yaml). This is third because support tightening generalizes mathematically, but finite polyhedral reduction fails for non-polyhedral geometry and conditional future uncertainty must not be replaced by marginals. Relevant witnesses include `D1`, `E-rank1`, and `T2-xu-burer-soc`.

This verdict is an applicability boundary, not human attestation and not independent review.
