# Reproducing the manuscript

From the repository root, with Python 3.10 or later:

```sh
paper=papers/paper_s1_envelope_and_support
out=$(mktemp -d)
python3 -B "$paper/build_figures_and_tables.py" --output-dir "$out"
diff -r "$paper/figures" "$out/figures"
diff -r "$paper/tables" "$out/tables"
```

The builder uses the standard library and does not download data, call a model or remeasure an LP. If pdfLaTeX is installed it also runs BibTeX and builds `main.pdf` from clean auxiliary files. This needs PGFPlots, the algorithms and algorithmicx packages, and scalable Computer Modern fonts. The manuscript tests check the final log, fonts and page extent with Poppler installed. Rebuilding the figures alone does not require TeX.

## Data and certificates

| Input | Interpretation | SHA-256 of CSV |
|---|---|---|
| `FRONTIER_D200_BENCHMARK.csv` | 108 ring certificates; every schedule, row witness and both endpoints are replayed against the certificate records | `fc79a3d93e8f67652f4c0ea7347d61f706cbcab68abf7c5ee7b6d7209f1a8421` |
| `ASTRA_S1_SCALE.csv` | 72 space–time budget records; LP dimensions and times are for the indicated formulations, not the ring | `6adde094cf1e89c2a4546ccdc35b86f5b3f392865ba5898041af573aa9fc38eb` |
| `phase_map.csv` (closure scheduling) | 24 register searches plus three budget-free lattice controls; blank budget fields are not zero-budget trials | `4320c01fe43f082dfba68374b5327f09bdf59c58e1f6827668ff01b0c0328111` |
| `memory_tradeoff.csv` (closure scheduling) | 36 dyadic thresholds and four inverse queries at tolerance 1/20 | `68f11e7709aee17403cb77138eded88a93b01a820b61f47a92650952397be056` |

The scale grid can be solved again with `python3 -m pytest -q domains/ogu_aro/tests/test_astra_s1_frontier.py -k live_default_grid` in an environment with SciPy. Compare LP sizes and objective certificates, not wall times. For the ring the lower witnesses for affine and lifted readouts are different paths. The matching upper checks are on the entire path set. A replay at only the lower-witness path would not certify an upper bound.

## Formal evidence and source editions

Mathematical claims in the manuscript use the displayed proofs; the formal index identifies their overlap with existing Lean declarations. With the pinned offline toolchain and populated library cache, run `lake env lean AroProofs/Inventory.lean` in `verification/lean`. Check the declarations themselves and the complete axiom sets, not just the number of output lines. This inventory check does not verify the timing observations, the PDF or the translation from a physical model. No proof sources are changed by the manuscript.

Physical page citations refer to the following editions in the source manifest (the PDF files need not be distributed with the paper). Other bibliography entries are historical or methodological comparators, not premises imported into the proofs.

| Citation key | Physical pages used | Pinned PDF SHA-256 |
|---|---|---|
| `a4` | 2–6, chronology of the state readings | `4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420` |
| `bt04` | 5, Theorem 2.2 | `3ff5e8479fac4326cd4369ac01cefc30fd468681fa4a99af846eb05a4db44f3a` |
| `gtw20` | 3–4, Proposition 1 | `4c958b0111192ffd050c9d6a8bd4370a69a6ebbe8924bbe5fe8e60578b70086f` |
