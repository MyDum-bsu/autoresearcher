# Manuscript Link

Status: unattested_draft (human attestation pending)

- Manuscript source: [papers/tier1-ogu-aro-bridge/main.tex](papers/tier1-ogu-aro-bridge/main.tex)
- Manuscript PDF: [papers/tier1-ogu-aro-bridge/main.pdf](papers/tier1-ogu-aro-bridge/main.pdf)
- Bibliography: [papers/tier1-ogu-aro-bridge/references.bib](papers/tier1-ogu-aro-bridge/references.bib)
- Frozen Lean inventory: [verification/lean/AroProofs/Inventory.lean](verification/lean/AroProofs/Inventory.lean)

The offline deterministic referee panel is a mechanical consistency check. It is not independent cross-family review, not human attestation, and does not set or imply `attested` status.

## Rendered evidence ledger

Manuscript SHA-256 `c2a8fc2de951a95c23dbbe4729d3b29958b01d9b590d8178bc358d654995851d`; standalone figure SHA-256 `47cddd8a2544813edcec30fbf6298d160ed4a22b18a7d32bc41845c969366118`; CSV SHA-256 `6e4d3ac8aeb619fd830d936a162bd4954f6c5fd067037045ae0d736f557ef903`. The dossier and manuscript copies of the figure are identical. All eight pages and the standalone vector figure were inspected locally. This is an author-side layout and traceability check, not a referee vote.

| Physical page | Claim group | Resolution |
|---|---|---|
| 1 | Abstract values and peak; source chronology | Square calculation on p. 4; [phase data](papers/dossiers/tier1-ogu-aro-bridge/phase_map.csv); A4 physical pp. 2-6 in the [source ledger](research/claims/bridge-transfer-v1/sources.json). |
| 2 | Propositions 1-4; both historical interpolation citations | The named declarations in the Lean inventory; BT04 Theorem 2.2 and GTW20 Proposition 1, with their pages and PDF digests in the source ledger. |
| 3 | G1, G2, O1, O2, O4 and O8 | Named inventory targets and their exact quantifiers in the proof modules. A support formula for a future ball is not a finite representation of an observed ball. |
| 4 | P1-P3, shear, A4 coefficients and projection domain | The Aroform declarations, [shear checker](research/counterexamples/O1-fullrank-shear-gap/checks/check_o1_shear_gap.py), [pinned A4 model](verification/oracles/m0/pilot/inputs/a4_printed.json). |
| 5 | Table 1: individual sharpness controls | The [ablation inventory](papers/dossiers/tier1-ogu-aro-bridge/02_assumption_necessity.json) resolves the complete table, including its algebraic controls and the positive A-S1 contrast. |
| 6 | Equation (1), Table 2, dates, residuals, dimensions | `Plane.solve`, `Plane.certificates`, chronological controls and rational regression in [the sweep test](domains/ogu_aro/tests/test_a4_sweep.py); [historical enclosure provenance](verification/oracles/wave4-a4-closures/outcome.md). |
| 7 | Figure 1 | CSV dates 1-119 on both panels; positive reward rather than signed cost; the upper ADR boundary coincides with full recourse. Ticks 67 and 104, the static baseline, the band and both legends are visible. |
| 8 | Taxonomy, inclusion/bound directions, inventory size, bibliography | [Charter](CHARTER.md), [inventory](verification/lean/AroProofs/Inventory.lean), [corpus manifest](corpus/MANIFEST.md) and [catalogue](research/literature/catalog.json). |

The 44 declaration names printed in the manuscript each resolve uniquely in the 86-entry inventory. Rebuild the PDFs in a temporary copy of the manuscript directory with `SOURCE_DATE_EPOCH=1700000000`, `FORCE_SOURCE_DATE=1` and `TZ=UTC`: run `pdflatex` on the figure, then `pdflatex`, `bibtex main`, `pdflatex`, `pdflatex` on the manuscript (use `-no-shell-escape -halt-on-error` for each LaTeX invocation). Check the final log, not the first pass, for unresolved citations and references.
