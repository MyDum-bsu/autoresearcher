# Seven-stage research pipeline · v0.3.0

This manual replaces [v0.2](PIPELINE_V020.md) for Stages 6–7 only. The intake, clearance, falsification, admission, proof and kernel checks are unchanged. **`READY_FOR_ARXIV` is an internal assessment, not permission to submit, publish, push or attest.** Only the owner can attest a result.

## Trust and handoffs

Run from the checkout. Set `R` to `runs/<id>` and `T` to an absolute, owner-only directory outside the checkout and run. Do not use symlinks. Live dispatch requires `hc-space`, `hc`, `bwrap` and authenticated provider clients. The following commands are for the operator, not a manuscript or reviewer session.

```sh
autoresearcher trust-init --dir "$T"
P="$T/clearance-policy.json"
C="$T/credentials.env"
# Provision C separately; never put secrets in the run or on the command line.
autoresearcher novelty-doctor --clearance-policy "$P" --credentials-env "$C" --domain all --json
```

`trust-init` creates or validates exactly five independent Ed25519 keys under `$T/keys/`: `owner.ed25519`, `sweep.ed25519`, `redteam-google.ed25519`, `redteam-openai.ed25519`, `redteam-anthropic.ed25519`. On upgrade, rerun **without `--force`**: it preserves matching keys and policy, installs `runners/ar-pc-runner.py` (`0600`) and refreshes the role shims (`0700`). Incomplete or inconsistent trust material fails closed. Stop and investigate; `--force` rotates all five keys and replaces the policy. Use `0700` for private directories and `0600` for keys, policy and credentials. The live doctor must report `READY` (19/19 probes); this is health, not clearance.

| Stage | Required handoff under `$R` |
|---|---|
| 1 · `01_intake` | Freeze `problem.json`, `Challenge.lean` and `source_extracts.md`. Pin source PDF SHA-256 and physical pages for mathematical claims. |
| 2 · `02_novelty` | `novelty-check` on the matching `ar.candidate.v2` manifest, not `problem.json`: local duplicate check, signed registry sweep and independent L3 vote in `novelty-clearance.json`. |
| 3 · `03_falsify` | `falsify-run`: executable Graveyard, T1–T7, nonce-dependent exact grid and negative control under `-B` and `-B -O`. Require signed `falsification_receipt.json` and a positive live `admit` decision in `admission_scorecard.json`. |
| 4 · `04_proof` | `proof-run` enforces the budget and monitors `Solution/`. Preserve `guard_state.json` and `run_meta.json`. Only `proved` advances. |
| 5 · `05_verify` | Require verified `audit-receipt.json`, matching source inventory, isolated kernel check, comparator and leanchecker passes, zero `sorry` and only permitted axioms. |
| 6 · `06_paper` | `paper-run` profiles, routes, drafts and mechanically checks the paper. Seal the build, draft viewer and review snapshot before PC review. |
| 7 · `07_referee` | Sequential independent audits, rebuttals and signed decisions. Verify the full history, final review files and audited viewer. |

Use the [Stage 1–5 commands, credentials and budget limits](PIPELINE_V020.md#commands-and-stop-conditions) through `proof-run`. Stop on a failed handoff. Do not import old clearance, audit or paper artifacts into a fresh run.

## Run Block 3: Adversarial A* Paper & Review Factory

```sh
autoresearcher pipeline-check --run-dir "$R" --clearance-policy "$P" --through-stage 5 --json
run_paper() {
  autoresearcher paper-run --run-dir "$R" --clearance-policy "$P" --credentials-env "$C" \
    --venue-profile math-optimization --max-rounds 3 --json "$@"
}
run_paper --stop-after-draft  # optional: DRAFT_READY, not PC approval
autoresearcher pipeline-check --run-dir "$R" --clearance-policy "$P" --through-stage 6 --json
run_paper                     # start directly, or resume without the stop flag
# After READY_FOR_ARXIV or ARCHIVE_ONLY:
autoresearcher pipeline-check --run-dir "$R" --clearance-policy "$P" --through-stage 7 --json
```

Inspect `paper-run`'s exit code and JSON `outcome` before the next command:

| Exit | Meaning and action |
|---|---|
| `0` | `DRAFT_READY`: inspect the draft, then resume. `READY_FOR_ARXIV`: verify Stage 7. |
| `2` | Invalid input, infrastructure, integrity or preflight failure. Fix the cause; never edit signed history. |
| `3` | `FATAL_REJECT`. Inspect `round`, `rejected_at_contour` and `waivable`. Stop unless the owner independently approves an eligible exception below. |
| `4` | `ARCHIVE_ONLY`. Verify Stage 7 and retain the evidence; do not submit. |

Rerun with the same run, policy, venue and budget after an interruption. An exclusive `.paper_run.lock` serializes writers. The atomic `paper_state.json` is informational; authenticated records determine the restart point. Even restart and override signing require a fresh live Stage 5 check. `--max-rounds` is 1–3 (default 3); each round allows three C0 attempts, including at most two mechanical repairs.

### Two-layer Proof Format Router

1. The deterministic, source-preserving Lean analyzer checks `Challenge.lean` and every solution file against the receipt. `proof_profile.json` records exact declaration spans, signatures, dependency graph and tactic metrics. No line-count threshold selects the format.
2. The non-prover router selects a mode. Its trusted runner signs `mode_decision.json` with the family's red-team key, binding the profile, venue, rationale and allocation to main text, appendix or blueprint. Order: `full_proof` > `sketch_plus_appendix` > `short_blueprint`. The editor may request **one** strict `DOWNGRADE_MODE` per run. A valid downgrade binds the prior mode and C3 review to a sweep-signed transition and consumes a new round; no second veto or upward move.

`--venue-profile` accepts only `math-optimization` (default: feasibility, sharpness, inequalities and numerical comparisons), `ml-theory` (distributional assumptions, probability guarantees, rates and cost), or `formal-math` (formalization choices, correspondence, reusable lemmas and dependencies). All three use the same evidence gates.

### Contour 0 → Contour 1 → Contour 2 → Contour 3

- **C0 · Mechanical.** Verify the external `references.bib` against live Crossref, OpenAlex, arXiv or Math-Net.Ru, record each citation occurrence, and check for credential leaks. Validate the defense and recompute tables. Compile inventoried inputs with `pdflatex -no-shell-escape`, BibTeX and two more LaTeX passes. Inspect the final log and typed ChkTeX output. Reject raster TeX references and embedded images (`pdfimages -list`); check page bounds and text-box overlaps over 0.5 pt with `pdfinfo` and `pdftotext -bbox-layout`. Render each page with `pdftoppm -png -r 150` from the exact published PDF bytes. Persist every signed attempt before retrying. A pass or a waivable third failure seals `explorer/draft.html`, `ar.paper_build.v2`, the sweep-signed receipt and a complete snapshot. Only an effective Stage 6 pass permits C1.
- **C1 · Formalist.** Require a unique literal `\label{...}` for every formal environment, including starred forms and theorem aliases. Match each to a verified Lean declaration and span; check hypotheses, quantifiers, constants and a non-vacuity witness. Custom environment wrappers are forbidden. For an informal exemption both name and title must normalize to `remark`, `example`, `notation`, `observation`, `proof`, `note` or `warning`. Each citation needs a claimed fact, evidence quote and `semantic_status: verified`; a mathematical claim also requires the exact key-bound PDF hash and physical page in the frozen extracts.
- **C2 · A* mathematician.** Review mathematics, novelty, significance, scope, defense and every rendered page. A regular `ARCHIVE_ONLY` requires significance below the venue bar and no unresolved fatal finding through C2; it ends review without C3. An effective pass advances to C3.
- **C3 · Anti-Slop Editor.** Review exposition, proof allocation and every page. Approve, revise or request a valid downgrade. A revision returns through the rebutter to C0 of the next round. Exhaustion rejects rather than silently approving.

The router and C1–C3 exclude the prover family. C1 and C2 also exclude each other, requiring three families including the prover (`openai`, `google`, `anthropic`). Sessions must be distinct. Each review signature binds the role, model, family, session, round, reviewed inputs, verdict and the exact Markdown and structured JSON hashes. A rebuttal binds the previous receipt, old and new TeX, response report and recomputed unified-diff SHA-256. Each returning contour must reconcile **all** earlier open `FATAL`/`MAJOR` findings, even across skipped rounds. No approval with omitted, `OPEN` or `REGRESSED` items.

### Draft requirements

`claim_map.json` binds unique labels to verified Lean declarations and the audit digest, including the exact `target_decl`. Use literal theorem labels, citations and vector inputs (`.pdf`, `.eps`, `.svg`; prefer PDF). `07_referee/DEFENSE_RU.md` is frozen **at Stage 6**. Write exactly six Russian H2 headings numbered 1–6, covering problem, proof, contribution, limitations, comparisons and objections. Each body needs at least 120 visible non-space characters and 40 Cyrillic letters. No placeholders. Section 2 must identify `target_decl` and at least the first eight hex digits of the audit receipt SHA-256. Section 6 needs at least three distinct answered questions.

Every numerical table needs a literal `table` environment, one `tab:` label, plain `tabular` and a matching `table_checks[]` entry. A build uses one producer and one `table_metrics.json` document from exactly one of two authorities:

- **`builtin_go`**: compiled `star-convex` (`tab:pep`) or exact-rational `bsu-t1-noisy-adr` (`tab:phase`, `tab:transition`, `tab:separation`). Include the complete registered inventory.
- **`stage3_falsify_oracle`**: for other labels, include one line `% ar-stage3-producer: NAME`. Only `03_falsify/falsify.py` matching the Stage 3 signed `script_sha256` may emit metrics. C0 runs `--emit-table-metrics table_metrics.json` under both `python3 -B` and `python3 -B -O` in separate offline sandboxes. Require byte-identical results and matching script and metrics digests.

`tablecheck.Run` checks every table and scalar. A drafter script or mixed authority fails with `C0_TABLE_UNAUTHORIZED_PRODUCER`; a replay or value mismatch fails with `C0_TABLE_CHECK_FAIL`. A review cannot authorize a calculation.

## Owner exceptions · AW-01

Only the owner may sign, once per exception, with the external `0600` owner key. The helper reconstructs the complete eligible finding set from authenticated history. A rationale needs at least 20 non-space characters. Pin the reviewed round and raw target digest; optionally repeat `--finding-sha256` for **every** canonical finding digest, not a subset.

```sh
autoresearcher paper-override-sign --run-dir "$R" --clearance-policy "$P" \
  --round "$ROUND" --target-artifact-sha256 "$TARGET_SHA" \
  --target-outcome "$OUTCOME" --rationale "$RATIONALE" --json
# Only after successful signing, rerun paper-run to verify and apply.
```

| Eligible rejection | Allowed outcome and location under `07_referee/` | Target |
|---|---|---|
| C0 attempt 3, sealed snapshot, only `C0_CHKTEX_WARN` (zero errors) or `C0_LATEX_OVERFULL_MICRO` (horizontal, `0 < overfull_pt <= 3`, zero margin violations) | `ADVANCE_TO_PC` → `rounds/rN/c0_waiver.json` | `c0_attempt_3.json` |
| C2 fatal rejection after C0–C1 pass, only `significance`, `novelty` or `visual` disputes | `ADVANCE_TO_CONTOUR3` → `rounds/rN/c2_waiver.json` | `c2_review.json` |
| Same C2 eligibility, terminal instead of continuation | `ARCHIVE_ONLY` → `owner_override.json` | Latest immutable `decisions/dNN.json` |
| C3 editorial exhaustion after effective C0–C2 passes, no unresolved inherited findings | `READY_FOR_ARXIV` or `ARCHIVE_ONLY` → `owner_override.json` | Latest immutable `decisions/dNN.json` |

Everything else is forbidden, including Stages 1–5, independence, signatures, hashes, defense, C0 errors, major overflow or any vertical overflow, raster, citations, tables, all C1 findings and C2 `math`, `scope` or `defense`. No waiver skips C3 to reach readiness.

A C0 or C2 pause leaves the round receipt open. Both continuations can occur in **one round**: `d01` → C0 waiver → resume through C1 → `d02` → separate C2 waiver → resume through C3 → one round receipt and `d03` on approval. Each transition appends checkpoints without replacing prior decisions. A terminal override stands alongside the original rejection; it never rewrites that decision or its mirror.

## Evidence tree and inspection

```text
runs/<id>/
  06_paper/
    proof_profile.json  mode_decision.json  claim_map.json
    paper.tex  references.bib  figure_inputs/  paper.pdf  pages/page-NN.png
    bib_verification.json  table_metrics.json  pdf_visual_lint.json
    explorer/draft.html  build_meta.json  contour0_receipt.json
    explorer/index.html  paper_state.json  .paper_run.lock (while active)
  07_referee/
    DEFENSE_RU.md  decisions/dNN.json  pc_decision.json  [owner_override.json]
    rounds/rN/
      c0_attempt_A.json  checkpoint_KK.json  [c0_waiver.json]  [c2_waiver.json]
      snapshot/  (sealed build, figures, pages, draft, defense and source_extracts.md)
      c1_review.json  statement_audit.json  FORMALIST_AUDIT.md
      c2_review.json  a_star_audit.json     REFEREE_AUDIT.md
      c3_review.json  editor_audit.json     EDITOR_AUDIT.md
      round_receipt.json  [rebuttal_delta.json  rebuttal_delta.md]
```

The current build may change on redraft; sealed snapshots and signed history are immutable. Only executed contours have review files. The rebuttal delta belongs to the preceding round. Closure writes `round_receipt.json` once. `pc_decision.json` mirrors the latest immutable decision. Successful completion promotes the executed final review triples to `07_referee/`. Stage 6 verifies the `pending_pc` draft; the draft stop copies it to `index.html`. Stage 7 builds the audited, self-contained clickable LaTeX ↔ Lean proof DAG in `index.html` from the authenticated final `statement_audit.json`.

```sh
autoresearcher proof-profile --run-dir "$R" --clearance-policy "$P" --json
autoresearcher bib-verify --run-dir "$R" --credentials-env "$C" --json
autoresearcher pdf-lint --run-dir "$R" --json
autoresearcher explore --run-dir "$R" --out inspection.html
# N is the verified final round number; choose a separate export path.
autoresearcher explore --run-dir "$R" --statement-audit "07_referee/rounds/r$N/statement_audit.json" --out inspected-audit.html
```

The three diagnostics do not replace sealed artifacts. Optional `--clearance-policy` also checks live Stage 5. Bibliography resolution is live; PDF lint recompiles privately. Diagnostic findings exit `3`, errors `2`. Relative explorer output is run-relative. An export is not verification. `pipeline-check --through-stage N` independently verifies stages 1–N (default 7; `PASS` = `0`, `FAIL` = `2`). It authenticates both Python replay digests without executing the script, and recomputes built-ins. Live mode enforces clearance expiry and requires `ar.paper_build.v2`. Only read-only `--archive-manifest FILE` with a signed v3 archive permits historical v1 replay; it grants no compute authority.

## Isolation and verification

Run `make verify-ci` in the rootless, offline `df3-l1-sandbox:local` environment for **F8-contract**, including `engine/tests/test_pc_runner.py`. **F8-live** requires Linux with working `bwrap`, Python and the Stage 3 scientific dependencies, TeX Live, BibTeX, ChkTeX and Poppler. On `cloud-worker`, run `go test -race -tags=host_lean ./internal/paper/...` (add `-v -count=1` for fresh evidence). `make verify-v5` includes the package in its host-tagged `./...` sweep.

The host probes use synthetic private canaries, not operational credentials. `scripts/ar-pc-runner.py` gives the drafter/rebutter read-only evidence and only `/out` as writable host staging; the parent validates and publishes. The router, formalist, A* reviewer and editor have no `/out`. The C0 toolchain and signed Stage 3 producer use `--unshare-net`, read-only inputs and disposable workspaces. All four actor classes are isolated from signing keys, registry credentials, observer token, sibling output and Stage 1–5 writes. Provider sessions and live registry resolution are distinct from the offline C0 subprocesses. Host canaries alone do not establish live three-family acceptance.
