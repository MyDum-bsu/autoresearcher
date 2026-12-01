# Manuscript Link

Title: *Information Value, Optimal Closure Scheduling, and Minimal Memory in Optimal Guaranteed Control*

Status: `unattested_draft` (human attestation pending)

- Manuscript source: [papers/tier2a-closure-scheduling/main.tex](papers/tier2a-closure-scheduling/main.tex)
- Manuscript PDF: [papers/tier2a-closure-scheduling/main.pdf](papers/tier2a-closure-scheduling/main.pdf)
- Bibliography: [papers/tier2a-closure-scheduling/references.bib](papers/tier2a-closure-scheduling/references.bib)
- Standalone figure source: [papers/tier2a-closure-scheduling/fig_phase_map.tex](papers/tier2a-closure-scheduling/fig_phase_map.tex)
- Standalone figure PDF: [papers/tier2a-closure-scheduling/fig_phase_map.pdf](papers/tier2a-closure-scheduling/fig_phase_map.pdf)

## Local deterministic build

Copy the complete manuscript directory to a disposable location, then run from that copy:

```sh
export SOURCE_DATE_EPOCH=1700000000 FORCE_SOURCE_DATE=1 TZ=UTC
pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error fig_phase_map.tex
pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error main.tex
bibtex main
pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error main.tex
pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error main.tex
```

Inspect the final `main.log` for undefined citations, undefined references, missing glyphs, and overfull boxes. The manuscript PDF is a local review artifact; copying it back into the repository is not publication.

## Review status caveat

Static dossier lint, deterministic compilation, exact checkers, and the offline referee panel are mechanical consistency checks. They are not independent cross-family scientific review, they do not attest the manuscript, and they do not authorize setting `attested`. Only the owner can set that status.

## Rendered evidence ledger

I inspected all eight physical pages of the manuscript (SHA-256 `821e9207d06543ebffd6e697949539c82404bcc739e221071c3d2f3b6f5c256c`) and the separate vector figure (`bcf96b39b5b51a1e54dd53f1e04ebd484fa916733060d42ab9ee2d034eb171b4`). The signed defects, base-two loss axis, cost fractions, both bibliography pins and the continued matrix fit the rendered pages. These are layout and correspondence checks, not referee votes.

| Physical pages | Claim / figure | Resolution |
|---|---|---|
| 1 | Chronology; epigraph direction; claims in abstract | [Foundation](docs/FOUNDATIONS.md); [A4 extraction](research/claims/bridge-transfer-v1/sources.json), physical pp. 2-6, hash on manuscript p. 7. Abstract conclusions are Propositions 1, 3 and 4 under their respective model assumptions. |
| 2 | Constant suffix, zero gain, shared-corner criterion, levels 2 vs 4 | [Seven single-closure declarations](verification/lean/AroProofs/BridgeO4ClosureValue.lean). The strict witness gives inequalities, not an asserted value for every schedule. |
| 2 | Four lattice inclusions, collapse, three rows of four values, all defect signs | [Eight lattice declarations](verification/lean/AroProofs/BridgeO4Scheduling.lean); [exact LP and continuous policies](research/counterexamples/O4-supermodular-synergy/checks/check_o4_synergy.py); last three rows of the phase CSV. |
| 2 | Proposition 1: product epigraph, modularity, shrinking increments, interval sublevels | [Five subclass declarations](verification/lean/AroProofs/BridgeO4SubmodularSubclass.lean). The weight signs enter the radius ordering; monotonicity enters the singleton cost test. |
| 2-3 | History translation, Proposition 2, correlated reset separation | [Six G1 declarations](verification/lean/AroProofs/BridgeG1Multistage.lean) and [decoder, statistic and merge lemmas](verification/lean/AroProofs/BridgeG1MarkovSufficiency.lean). The separate 0 vs 1 observation-map control is [Run-02](research/discovery/run02/run02_falsify.py). |
| 3-4 | Proposition 3, including zero radius, zero tolerance and adjacent bit thresholds | Packing points, interval encoder, recursive update and admissible midpoint control in [MemoryProblem](domains/ogu_aro/program_a/memory_tradeoff.py). The Lean merge lemma supplies only the two-target inequality. |
| 4 | Proposition 4; pathwise lower bound, prefix mixture, fixed/adaptive upper policies | [Projection, search and adaptive replay](domains/ogu_aro/program_a/certified_scheduler.py); [original physical-dynamics and forged-cover controls](domains/ogu_aro/tests/test_program_a.py). |
| 5-6 | Grid, heuristic dates, Figure 1A/B/C, all reported counts and policy costs | [Generator](domains/ogu_aro/program_a/sweep.py), [phase records](papers/dossiers/tier2a-closure-scheduling/phase_map.csv), [bit threshold records](papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv). Figure coordinates implement the row selections in [the figure source](papers/tier2a-closure-scheduling/fig_phase_map.tex). |
| 6-7 | Each sharpness-matrix entry | The 24 ordered entries in the [machine-readable matrix](papers/dossiers/tier2a-closure-scheduling/02_assumption_necessity.json) correspond one-to-one to the printed rows. [Replay key](papers/dossiers/tier2a-closure-scheduling/02_assumption_necessity.md) distinguishes registered witnesses, elementary ablations and a redundant condition. |
| 7-8 | Four notions of accuracy, scope limits, offline reproduction | [Charter](CHARTER.md), [applicability verdict](papers/dossiers/tier2a-closure-scheduling/04_applicability_verdict.md), [publication sweep](domains/ogu_aro/program_a/paper2_sweep.py). |

### Citation resolution (printed bibliography, p. 8)

| Citation ID | Record checked | Use in paper |
|---|---|---|
| 1: chen2026 | [Chen, Goerigk and Poss, Discrete Applied Mathematics](https://doi.org/10.1016/j.dam.2025.12.012) | Robust selection comparator; bibliographic scope only. |
| 2: dave2023 | [Dave, Venkatesh and Malikopoulos, ACC](https://doi.org/10.23919/ACC55779.2023.10156392) | Additive-cost comparator; not a source for P1. |
| 3: dave2025 | [IEEE TAC issue record](https://doi.org/10.1109/TAC.2024.3422889); [version read](https://arxiv.org/abs/2301.05089v2) | Sec. VI on physical p. 12 of the pinned preprint explicitly identifies the missing tractability/quality trade-off. |
| 4: dmitruk2018 | [English edition, Computational Mathematics and Mathematical Physics](https://doi.org/10.1134/S096554251805007X) | One-closing-instant lineage; English DOI distinct from the original A2 edition. |
| 5: dmitruk2022 | [Original A4 record](https://doi.org/10.21538/0134-4889-2022-28-3-66-82) | Physical pp. 2-6 of A4 for the terminal model and timing, not an optimal-date theorem. |
| 6: dmitruk2023 | [Volume 224, pp. 43-53](https://doi.org/10.36535/0233-6723-2023-224-43-53) | State-feedback bibliographic comparator. |
| 7: dmitruk2025 | [Proceedings of the Steklov Institute, bibliographic abstract](https://doi.org/10.1134/S0081543825600966) | Measurement-feedback comparator; full-text source verification remains open. |
| 8: savkin2001 | [Savkin, Evans and Skafidas, Systems & Control Letters](https://doi.org/10.1016/S0167-6911(01)00086-X) | Sensor-scheduling comparator, not the register projection. |
| 9: vayanos2026 | [Vayanos, Georghiou and Yu, Management Science](https://doi.org/10.1287/mnsc.2021.00160) | Decision-dependent information discovery comparator; no hardness result is imported. |
