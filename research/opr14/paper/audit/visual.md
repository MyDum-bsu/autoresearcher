# Author's layout check · 12 December 2026

I inspected Poppler renders of all 25 physical pages of
[the local paper](../main.pdf) and of both separate figures. The paper
SHA-256 was
`73181796e30d8c2ef3379cccba9ae0ad13ee922c6eec13bdf0cf808a4a66be9c`.
I checked page boundaries, mathematical symbols, column alignment,
legends and the placement of citations. The final typesetting logs have
no overfull or underfull boxes, missing glyphs or unresolved references.
The standalone figure builds report that shell escape is disabled.

| Page | Observation on the rendered page |
|---:|---|
| 1 | The title and abstract fit above the model. Equation (1) shows Nature moving before the inner minimum. |
| 2 | H, P and A are distinct. The full chain in (2) and all five rows of Figure 1 are legible. Equation (3) fits below the diagram. |
| 3 | The cutoff argument, separation proof and support formula (4) fit in one column. The forced-set condition in (5) is visible. |
| 4 | The prime indices and the two denominators in (6) are distinct. The anchor array and the quota and threshold in (7) line up. |
| 5 | The sign in (8), both anchor penalties and the case of negative residual count are readable. The zero-width case has its own line. |
| 6 | The count in (9) is separate from the bit analysis. The paragraph describing the larger Lean grid is visible in full. |
| 7 | The prime in P′ survives rendering. The reciprocal-slope set, mass table description and three-item counterexample fit between the headings. |
| 8 | The early-purchase branch and omitted zero denominators in (10) are clear. The index limits in (11) fit below the maximum. |
| 9 | Both bounds in (12) fit on one display. The window in (13) and the exponent in (14) remain readable. |
| 10 | The direction of (15), strict early threshold and scaling factor in (16) are clear. The last paragraph continues on page 11. |
| 11 | The AM–GM display and integer construction (17) fit above Figure 2. The highlighted point agrees with its table and caption. |
| 12 | The stride and floor in (18) are visible. Proposition 8 gives the two different gaps on separate lines. |
| 13 | The end of Proposition 8 is separated from the experimental section. The positive-part subscript and minus signs in (19) are legible. |
| 14 | The LP inequality and certificate filenames fit. Table 1 has five aligned data rows and no detached heading. |
| 15 | The two tiny exact gaps appear above the corpus description. All seven tolerances and the long fractions in Table 2 fit their columns. |
| 16 | Table 3 has six rows. Omitted scans use dashes, clearly distinct from zero residuals. The exponent of the smallest budget is visible. |
| 17 | The experimental counts precede the formal scope. Long Lean names break at separators inside the text width. |
| 18 | The declaration map separates P, A, R and the gap construction. The three allowed axiom names and five control descriptions fit. |
| 19 | The formal limitations precede the priority assessment. The four operators in the commitment model appear in order. |
| 20 | The two absolute budget conventions have distinct subscripts. The two conference references and the limitations of the literature screen fit on the same page. |
| 21 | Table 4 has three readable columns. The negative-cost example and the three numbered research directions are separate. |
| 22 | The two suprema in (20) fit side by side. The limit in (21) and the six-item calculation are readable together. |
| 23 | The sum over the later groups, the shift in (22) and the three-item equality example are visible without a page break. |
| 24 | The fraction inside (23), both conditional attacks, and the counts for the new trial series appear before the footer. |
| 25 | All twelve entries have a linked title, page locator and one unbroken line of hexadecimal digits. |

## Separate vector figures

* [Figure 1](../fig_phase_map.pdf) has an unobstructed three-move header.
  The scope conditions remain distinct from the algorithms and guarantees
  in every row. SHA-256
  `35013ae23a492216fe3afab2fb608a9411dc50a37c44597777b0e7acabfb77bf`.
* [Figure 2](../fig_gap.pdf) shows a logarithmic horizontal axis, the
  dashed limiting ratio and a labelled point at three. The adjacent
  example gives $27/19>4/3$ without relying on color. SHA-256
  `9c60b3d5ab0a995256f8a68ed8cd6e609c3dd4c4c9ad188c58225d4795e57040`.

The [ledger](ledger.csv) records the separate programmatic checks. This
walkthrough concerns production quality only. Independent mathematical
and editorial review remain outstanding.
