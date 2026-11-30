---
name: siam-referee
description: Independently challenge the formal statement, contribution and rendered pages of a candidate paper.
---

# Two referees, one immutable submission

Use an independent cross-family reviewer for each role. Freeze the spec,
candidate SHA, compiled PDF, CSV, theorem inventory and certificate receipts.
From the repository root, set `paper` to the candidate manuscript directory:

```sh
set -eu
: "${paper:?set the manuscript directory}"
git rev-parse HEAD
make verify-corpus verify-literature verify-transfer
sha256sum "$paper/main.pdf" "$paper/fig_phase_map.pdf" "$paper/phase.csv"
audit=$(mktemp -d)
pdftotext -layout "$paper/main.pdf" "$audit/manuscript.txt"
pdftoppm -png -r 120 "$paper/main.pdf" "$audit/page"
pdftoppm -png -r 160 "$paper/fig_phase_map.pdf" "$audit/figure"
```

**Checklist**

1. **Formalist:** use `pipeline/review-rubrics/formalist.md`. Follow each claim
   to its Lean declaration or exact checker; replay G3 for a kernel claim.
   Attempt a quantifier swap or fibre split. Name a failing control, not a vote.
2. **SIAM Editor:** use `pipeline/review-rubrics/siam-editor.md`. Independently
   recompute the two inequalities bracketing the value; demand the closest
   source theorem and the smallest witness for each removed assumption.
3. **Anchor-lint = 100%:** enumerate every theorem, numerical claim, figure
   and citation from the *rendered* paper; record one unique ID per item in
   `expected.txt` (one per line). Independently resolve each to an inventory
   name, replayed exact certificate, or PDF digest and physical page. Only
   successful entries go in `resolved.txt`; keep the ID-to-evidence ledger.
   Ledger IDs must be unique and nonblank. Check the two nonempty inventories,
   not a sample or an author's percentage:

   ```sh
   set -eu
   test -s "$audit/expected.txt"
   test -s "$audit/resolved.txt"
   if grep -Eq '^[[:space:]]*$' "$audit/expected.txt" "$audit/resolved.txt"; then exit 1; fi
   LC_ALL=C sort "$audit/expected.txt" > "$audit/all"
   LC_ALL=C sort -u "$audit/resolved.txt" > "$audit/checked"
   cmp "$audit/all" "$audit/checked"
   ```

4. **VLM PDF/figure audit:** in an approved private or offline viewer, inspect
   *every* rendered page and standalone figure. Record page number and PDF
   digest, check clipping, minus signs, axis units, residual scale, legends
   and correspondence with CSV rows. Do not send restricted material to an
   external model without authorization. VLM observations are not math verdicts.

**Failure modes:** missing page/access, stale PDF or missing review is `HOLD`.
Return `REWORK` with location, evidence and repair for an error. Only two
independent `ACCEPT` reports on the same hash release the dossier to synthesis;
neither the author nor the panel may set `attested`.
