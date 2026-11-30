# Autoresearcher v3 charter

Start with a problem specification, not a proposed lemma. The current domain is optimal guaranteed control with state closures and its transfer to adaptive robust optimization with fixed recourse. Follow [docs/ROADMAP.md](docs/ROADMAP.md): foundations, bridge and A4, scheduling and memory, causal lifting, then the long-horizon frontier. New research, guides, README, papers and delivery artifacts are in academic English. Russian is for owner conversation and optional final thesis or publication translation.

## Evidence and verification

For each external mathematical claim cite a physical PDF page and SHA-256; pin bibliographic identities to a verified version. An omitted-PDF record identifies a source but does not establish what a page says. Internal results cite a deterministic oracle or a checked Lean declaration. No LLM judges truth.

Falsify-First: state the information pattern and objective direction. Keep exact reformulation, policy-class exactness, LDR sparsity and feasibility/stability separate. Run the executable Graveyard first, then a nonempty exact Fraction LP/Bellman, SymPy or Z3 grid and the T1-T7 battery in both `-B` and `-B -O`. Preserve each refuted parent with its smallest reproducible witness; refine only in a new child. A surviving grid is not a theorem.

Anti-Toy Gate: admit minimal fixed-size counterexamples, but require a parametric, structural or asymptotic statement for positive theory. Drop each hypothesis in turn and exhibit a counterexample or remove the redundant assumption with proof. For minimization require two-sided `[L, U]` certificates: L <= V* <= J(policy) <= U with a feasible non-anticipating policy and a valid lower witness for the same instance. Reverse policy/adversary roles for maximization. Report U-L and the declared tolerance; equality needs zero residual.

Dual-Lock: formalize the 2-4 load-bearing theorems against frozen `BridgeFormalV2.Model` and `BridgeFormalV2.Goals`. Require a kernel build, zero `sorry`, inventoried declarations, axioms contained in `{propext, Classical.choice, Quot.sound}`, and the expected positive and negative C1-C6 outcomes. Independently review Semantic Fidelity (hypotheses, chronology, conclusion) at the same commit. A static audit or a reviewer vote does not replace kernel verification.

## Publication and attestation

A Territory Dossier contains six independently inspectable artifacts: (1) general positive theory and constructive causal algorithms with certificates; (2) an assumption-necessity matrix; (3) a regime and computational-efficiency phase diagram with vector figure and source CSV; (4) an applicability and boundaries verdict; (5) an academic English LaTeX manuscript and compiled PDF with 100% anchor coverage and visual review; (6) two to four ranked Frontier Spawn specifications. The Formalist and SIAM Editor independently review the same evidence. Release requires both to ACCEPT.

No Black-Box Theorems: explain every closed result in an English study guide with a diagram and reproducible example, packaged for LearnHarness and NotebookLM. Scientific states are `intake -> conjectured -> survived-falsifier -> formalized -> verified -> ready-for-attestation`. Refuted and descoped (with reason) are terminal. Only the human owner may advance a result to `attested`; no automated promotion or thesis admission.

## Execution boundaries

The configured Vercel Board (autoresearcher channel) is the only queue; use one isolated worktree per card. Git is scientific memory. Submit an exact candidate SHA for trusted offline L1 and independent cross-family L2 review; authors never accept their own work. Use the independent board-review.mjs controller on that same SHA. Escalate genuine scientific forks and final attestation. Cloud is opt-in, at most EUR 3/day in aggregate across jobs; require explicit CU/time limits, teardown and remaining-budget evidence. Local checks spend zero. Do not publish credentials, identifying host paths or restricted PDFs. Commit/push/PR only by explicit authorization; a release is a separate owner decision.
