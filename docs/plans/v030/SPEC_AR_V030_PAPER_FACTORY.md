# Autoresearcher v0.3.0 — Block 3: Adversarial A* Paper & Review Factory (`SPEC_AR_V030_PAPER_FACTORY`, Revision 4)

- **Version Target:** `0.3.0` (`0.3.0.dev0` introduced in `V3-T01` across `VERSION`, `pyproject.toml`, `internal/version/`, and dynamic parity in `cmd/ar-v6/main_test.go`; `0.3.0` stamped at end of `V3-T06` ONLY AFTER all `0.3.0.dev0` live acceptance passes, followed by full rebuild + re-verification of the exact final `0.3.0` binary; tag `v0.3.0` & `git push` remain owner Hard Red Stops)
- **Baseline:** `amidrent/autoresearcher` `main @ 57e6fa051ea3ae1bdfd9579352841c6833013bc0`
- **Owner-Approved Decisions:** Q1–Q9 (2026-12-17 CTO handoff) + `AW-01` (2026-12-17 23:45 UTC: non-soundness-only manual override; `READY_FOR_ARXIV` is strictly an internal status, never publication authority; separate manual owner signature per exception)
- **Stage 3 Audit Trail (Max 3 Rounds Honored):**
  - R1 (`/tmp/ar-v030-spec-review-r1.md`): 27 blockers (6 P0, 21 P1) + 3 P2 → 16 closed in R2 + `AW-01` resolved by owner.
  - R2 (`/tmp/ar-v030-spec-review-r2.md`): 16 blockers (11 remaining + 5 R2 regressions) → 11 closed in R3.
  - R3 (`/tmp/ar-v030-spec-review-r3.md`, final permitted round): **6 remaining pinpoint blockers (`AD-02`, `RC-01`, `RC-11`, `RG-04`, `RG-09`, `UA-04`)** — ALL 6 remediated in this Revision 4 (no unauthorized R4 initiated; awaits owner disposition to start Stage 4 or run one explicit controller sign-off pass).
- **Precedence & Contracts:** `AGENTS.md`, `CHARTER.md`, `docs/PIPELINE_V020.md`, D-88 (narrow), D-103, D-118, D-133

---

## 1. Objective & Non-Goals

### Objective
Transform Stages 6 and 7 of Autoresearcher into a **cryptographically authenticated, `bwrap`-isolated, restartable, adversarial A* manuscript and program-committee (PC) factory** (`autoresearcher paper-run`) backed by an independent offline cryptographic verifier (`autoresearcher pipeline-check`). Every manuscript reaching the internal status `READY_FOR_ARXIV` MUST satisfy:
1. **Two-Layer Format Router (Q1, Q4):** Deterministic source-preserving Lean AST/tactic analyzer (`06_paper/proof_profile.json`, zero hardcoded LOC thresholds) + `bwrap`-isolated non-prover LLM Router (`06_paper/mode_decision.json`, `full_proof` | `sketch_plus_appendix` | `short_blueprint`, signed by `redteam-<router>.ed25519`) conditioned on `--venue-profile`, with a single downward Anti-Slop Editor veto (`DOWNGRADE_MODE`, max 1 per run).
2. **Authenticated Sequential 4-Contour PC & End-to-End `bwrap` Isolation (Q2, Q5, Q6):** Strict sequential order **`Contour 0 → Contour 1 → Contour 2 → Contour 3`**. Every actor capable of producing or evaluating evidence (Drafter/Rebutter, Contour 0 `pdflatex`/`chktex`/table producer replay, Router, and Contours 1–3) runs inside an OS-level `bwrap` sandbox denying access to all signing keys (`<trust_dir>/keys/*.ed25519`), `credentials.env`, `observer.token`, sibling review outputs, and Stage 1–5 writes. Every role's complete output set (Markdown report + exact structured JSON payload + reviewed input bindings) is Ed25519-authenticated using the **exact existing 5 `trust-init` keys**: `owner.ed25519`, `sweep.ed25519`, `redteam-google.ed25519`, `redteam-openai.ed25519`, `redteam-anthropic.ed25519`.
3. **Zero Mechanical, Citation, Table, or Visual Defects (Contour 0):** Contour 0 compiles `paper.tex` + `references.bib` + inventoried vector inputs in `bwrap`, publishes exact `06_paper/paper.pdf` bytes, runs canonical typed `pdflatex`/`chktex` lint (0 errors, 0 unsuppressed warnings, exact measured `overfull_pt`), proves `0` raster images (`pdfimages -list == 0` + `\includegraphics` scan), verifies margin & `>0.5pt` text-box overlap, renders `06_paper/pages/page-NN.png` from those exact PDF bytes, computes/replays every table strictly via an **independently authorized deterministic oracle** (`builtin_go` registered in `internal/tablecheck/` OR Stage-3-signed `03_falsify/falsify.py` — NEVER an unauthenticated drafter script, per `CHARTER.md:7`!), verifies 100% of `06_paper/references.bib` entries against live Crossref/OpenAlex/arXiv/Math-Net.Ru with pinned Cyrillic transliteration/surname normalization and secret-redaction attestation, generates immutable Stage 6 `06_paper/explorer/draft.html` BEFORE build sealing, and signs `06_paper/contour0_receipt.json` with `sweep.ed25519`.
4. **Zero Formal Drift, Complete Formal-Environment Classification & Charter-Compliant Citation Semantics (Contour 1):** `statement_audit.json` (authenticated by `redteam-<formalist>.ed25519` via `structured_output_sha256`) audits 1-to-1 **every** formal statement environment in `paper.tex` — rejecting arbitrary custom `\newenvironment`/`\renewenvironment`/`\NewDocumentEnvironment` wrappers fail-closed and restricting informal exemptions strictly to declarations where BOTH environment name AND display title are in the informal whitelist — against verified `Challenge.lean` / `Solution/*.lean` declarations, AND verifies **every citation occurrence** with explicit `claimed_fact`, `evidence_quote`, `semantic_status == "verified"`, and (for `mathematical_claim`) exact `bib_key`-matched `(source_pdf_sha256, physical_page)` in frozen `01_intake/source_extracts.md`.
5. **Strict 3-Family Independence, Complete Reconstructible Snapshots, Full Rebuttal Transitions & Append-Only Checkpoints (`<= 3` Rounds):** `ProverFamily` is banned in Router and Contours 1–3; Formalist and A* Mathematician belong to two strictly distinct non-prover families; `DEFENSE_RU.md` and `source_extracts.md` are frozen into Stage 6 `build_meta.json` and `ReviewBindingsV2`; **complete** per-round snapshots (`07_referee/rounds/r{r}/snapshot/`) preserve every reviewed Stage 6 artifact; durable `c0_attempt_{1..3}.json`, append-only `checkpoint_{01..kk}.json`, single-write `round_receipt.json`, structured `rebuttal_delta.json` (`tex_diff_sha256`), 100% `prior_finding_resolutions[]` across ALL executed contours (1, 2, AND 3), and append-only `07_referee/decisions/d01..d{NN}.json` preserve complete immutable history without conflicts across ordinary rebuttals or owner waivers.
6. **Human-Grade Deliverables (Q8):** Structured 6-section `07_referee/DEFENSE_RU.md`, vector-only PDF, immutable Stage 6 `06_paper/explorer/draft.html`, and Stage 7 audited clickable Proof DAG `06_paper/explorer/index.html` built from the exact authenticated final-round `statement_audit.json`.

### Non-Goals
- Do NOT modify Stages 1–5 verification semantics (`01_intake`, `02_novelty` clearance rules, `03_falsify`, `04_proof`, `05_verify`).
- Do NOT auto-submit to arXiv, Optimization Online, alphaXiv, or `git push` (`READY_FOR_ARXIV` is strictly an internal status, never publication authority).
- Do NOT add third-party Go dependencies (`go.mod` unchanged) or rotate/duplicate the 5 existing `trust-init` Ed25519 keys.
- Do NOT build Research Studio v2 UI (`VISION_AR_RESEARCH_STUDIO_V2.md`).

---

## 2. Acyclic Go Package Graph, Linear Stage Order & Complete Snapshots

### 2.1 Strictly Acyclic Go Package Architecture
```
internal/v6/verifier, internal/novelty, internal/admission, internal/tablecheck (+ bsu-t1-noisy-adr oracle)
        │
        ▼
internal/paper          (schemas/DTOs, source-preserving Lean AST, venue profiles,
                         Contour 0 .bib verifier, PDF/vector linter, DEFENSE_RU validator,
                         typed Contour 0 finding codes, AW-01 override eligibility matrix)
        │                [NEVER imports internal/pipeline or internal/explorer]
        ▼
internal/explorer       (Proof DAG generator: Generate() legacy + GenerateRun(runDir, out, statementAuditPath))
        │                [NEVER imports internal/pipeline]
        ▼
internal/pipeline       (pipeline-check Stages 1..7 + proof-run + paper-run orchestrator
                         + bwrap drafter/PC runner dispatch + append-only checkpoint/decision/waiver verifier)
        │
        ▼
internal/cli            (CLI handlers: paper-run, paper-override-sign, proof-profile,
                         bib-verify, pdf-lint, explore --run-dir in tools.go, trust-init)
```

### 2.2 Exact Linear Stage 6 → Stage 7 Execution, Sealing & Complete Snapshot Order (`RC-11`, `RC-12`, `RG-04`)

**Stage 6 (per Round `r ∈ {1..3}`):**
1. **Analyze Proof (once per run):** `paper.AnalyzeProof` writes `06_paper/proof_profile.json` bound to `audit_receipt_sha256` & `challenge_sha256`.
2. **Route Format (once initially, or updated on valid Contour 3 `DOWNGRADE_MODE`):** `ar-pc-runner.py --role router` writes & signs `06_paper/mode_decision.json` (`redteam-<router>.ed25519`).
3. **Isolated Draft / Rebuttal:** Drafter/Rebutter runs inside `bwrap` (read-only Stage 1–5 + writable ephemeral staging dir only); parent `paper-run` validates and atomically publishes `06_paper/paper.tex`, `06_paper/references.bib`, vector figure sources (`figure_inputs[]`), `06_paper/claim_map.json`, `07_referee/DEFENSE_RU.md`, and (for `r >= 2`) `07_referee/rounds/r{r-1}/rebuttal_delta.{json,md}` (with parent-computed `tex_diff_sha256 == sha256(unified_diff(r{r-1}/snapshot/paper.tex, r{r}/paper.tex))`).
4. **Contour 0 Mechanical Attempt `a ∈ {1, 2, 3}`:**
   - Executes in order: (a) `bibverify` -> `06_paper/bib_verification.json` (live `ContainsSecret` redaction); (b) `DEFENSE_RU.md` 6-section validation; (c) **independently authorized** table producer computation/replay (`builtin_go` OR Stage-3-signed `03_falsify/falsify.py` under `-B` and `-B -O` in `bwrap --unshare-net` -> `06_paper/table_metrics.json` + `tablecheck.Run`, §4.3); (d) `bwrap --unshare-net` `pdflatex -no-shell-escape`/`bibtex` compile from inventoried inputs -> atomically publishes exact compiled `06_paper/paper.pdf`; (e) `chktex`, `\includegraphics` raster check, `pdfimages -list == 0`, `pdfinfo` + `pdftotext -bbox-layout`, `pdftoppm -png -r 150` -> `06_paper/pages/page-NN.png` & `06_paper/pdf_visual_lint.json`.
   - **Durable Attempt Receipt (written BEFORE any retry or transition):** Writes `sweep.ed25519`-signed `07_referee/rounds/r{r}/c0_attempt_{a}.json` with exact typed `findings[]` (`C0_*`), `status` (`"PASS"` | `"WAIVABLE_FATAL"` | `"NONWAIVABLE_FATAL"`), and input digests.
   - If `status != "PASS"` and `a < 3` (max 2 mechanical retries per round): invoke isolated Drafter mechanical repair and run attempt `a + 1`.
5. **Draft Explorer Generation, Build Sealing & Complete Snapshot Preservation (`RC-11`, `RC-12`, `RG-04`):**
   - Executed whenever Contour 0 finishes with `status == "PASS"` **OR** when attempt `a == 3` finishes with **`status == "WAIVABLE_FATAL"`** (meaning ONLY eligible `C0_CHKTEX_WARN` / `C0_LATEX_OVERFULL_MICRO` findings remain, so `paper.pdf`, `bib_verification.json`, `pdf_visual_lint.json`, `table_metrics.json`, `DEFENSE_RU.md`, and `pages/*.png` ALL exist cleanly!):
     1. Run `explorer.GenerateRun(runDir, "06_paper/explorer/draft.html", "")` (`audit_status: "pending_pc"`).
     2. Seal `06_paper/build_meta.json` (`ar.paper_build.v2`) pinning: `venue_profile`, `paper_tex_sha256`, `references_bib_sha256`, `paper_pdf_sha256`, `claim_map_sha256`, `table_metrics_sha256`, `defense_ru_sha256`, `source_extracts_sha256`, `proof_profile_sha256`, `mode_decision_sha256`, `bib_verification_sha256`, `pdf_visual_lint_sha256`, `explorer_draft_sha256`, `figure_inputs[]`, and `table_checks[]`.
     3. Sign `06_paper/contour0_receipt.json` (`sweep.ed25519`) over `build_meta_sha256`, `c0_attempt_<last>_sha256`, `c0_status` (`"PASS"` | `"WAIVABLE_FATAL"`), `table_replays[]`, `secret_redaction_checked: true`, and `pages[]`.
     4. **Complete Reconstructible Historical Snapshot (`RG-04`):** Atomically copy ALL reviewed Stage 6 artifacts into `07_referee/rounds/r{r}/snapshot/`:
        `{paper.tex, references.bib, paper.pdf, claim_map.json, table_metrics.json, bib_verification.json, pdf_visual_lint.json, proof_profile.json, mode_decision.json, DEFENSE_RU.md, source_extracts.md, explorer/draft.html, build_meta.json, contour0_receipt.json, figure_inputs/*, pages/page-*.png}`!
   - **Branching after Attempt 3:**
     - If `status == "NONWAIVABLE_FATAL"` (no waiver possible; e.g. `pdflatex` compile failure, no PDF): write `sweep.ed25519`-signed `07_referee/rounds/r{r}/checkpoint_01.json` (`event: "c0_nonwaivable_reject"`, `executed_contours: [0]`, `unexecuted_contours: [1,2,3]`), write `07_referee/rounds/r{r}/round_receipt.json` (permanently closing round `r`), append `sweep.ed25519`-signed `07_referee/decisions/d{NN}.json` (`outcome: "FATAL_REJECT"`, `rejected_at_contour: 0`, `waivable: false`), sync `07_referee/pc_decision.json = d{NN}.json`, exit `3`.
     - If `status == "WAIVABLE_FATAL"`: build_meta + `draft.html` + complete `snapshot/` are NOW sealed! Write `sweep.ed25519`-signed `07_referee/rounds/r{r}/checkpoint_01.json` (`event: "c0_waivable_pause"`, `executed_contours: [0]`, `unexecuted_contours: [1,2,3]`, `build_meta_sha256`, `c0_attempt_sha256`), append `sweep.ed25519`-signed `07_referee/decisions/d{NN}.json` (`outcome: "FATAL_REJECT"`, `rejected_at_contour: 0`, `waivable: true`, `checkpoint_sha256`, `build_meta_sha256`), sync `07_referee/pc_decision.json = d{NN}.json`, exit `3`! **Notice: `round_receipt.json` is NOT written yet while paused for a possible continuation, so resuming after `c0_waiver.json` NEVER overwrites any receipt (`RC-11`)!**
     - If `status == "PASS"`: write `checkpoint_01.json` (`event: "c0_pass"`, `executed_contours: [0]`, `unexecuted_contours: [1,2,3]`), run independent `pipeline.Check(..., ThroughStage: 6)`. If `--stop-after-draft`, copy `draft.html` -> `06_paper/explorer/index.html` and exit `0`.

**Stage 7 (Sequential `1 → 2 → 3` via Append-Only Checkpoints, Single-Write `round_receipt.json`, & Atomic Promotion):**
6. Each executed contour (`1`, `2`, `3`) appends an immutable `sweep.ed25519`-signed `07_referee/rounds/r{r}/checkpoint_{kk}.json` (`prev_checkpoint_sha256 == sha256(checkpoint_{kk-1}.json)`).
7. When a round **pauses** for a waivable Contour 2 non-soundness `FATAL` (`significance`/`novelty`/`visual`), it appends `checkpoint_{kk}.json` (`event: "c2_waivable_pause"`) and `decisions/d{NN}.json` (`outcome: "FATAL_REJECT"`, `rejected_at_contour: 2`, `waivable: true`, `checkpoint_sha256`), leaving `round_receipt.json` unwritten! If the owner signs `c2_waiver.json` (`ADVANCE_TO_CONTOUR3`) and re-runs `paper-run`, it appends `checkpoint_{kk+1}.json` (`event: "c2_waived_advance"`, `authorizing_waiver_sha256`) and executes Contour 3 cleanly!
8. `07_referee/rounds/r{r}/round_receipt.json` (`sweep.ed25519`) is written **EXACTLY ONCE** when round `r` permanently closes (entering rebuttal `r+1`, `downgrade_redraft`, or permanent terminal completion without pending continuation), chaining `prev_round_receipt_sha256` and pinning the round's final `checkpoint_{last}.json` SHA-256!
9. On terminal `READY_FOR_ARXIV` or `ARCHIVE_ONLY`: verify `sha256(rounds/r{final}/statement_audit.json) == c1_review.structured_output_sha256` → run `explorer.GenerateRun(runDir, "06_paper/explorer/index.html", "07_referee/rounds/r{final}/statement_audit.json")` → promote verified final-round files atomically into `07_referee/` → seal `round_receipt.json` → append `decisions/d{NN}.json` (`explorer_html_sha256`, `round_receipt_sha256`, exact promoted hashes) → sync `07_referee/pc_decision.json = d{NN}.json` → run `pipeline.Check(..., ThroughStage: 7)`!

### Live vs. Archival Backward Compatibility (`pipeline-check`)
- **Live mode (`--archive-manifest == ""`):** Unconditionally requires `ar.paper_build.v2` + `sweep.ed25519`-signed `contour0_receipt.json` (and at Stage 7, `redteam-<family>.ed25519`-signed PC envelopes + `sweep.ed25519`-signed checkpoint/round/decision chain). `ar.paper_build.v1` is REJECTED in live mode.
- **Archival mode (`--archive-manifest <signed-v3>`):** Supports historical `ar.paper_build.v1` read-only replay; enforces full v0.3.0 for `ar.paper_build.v2`.

---

## 3. Two-Layer Format Router & 3 Venue Profiles (Q1, Q3, Q4)

### 3.1 Layer A — Source-Preserving Deterministic Lean AST Analyzer (`internal/paper/leanast.go`)
- Source-preserving Lean 4 lexer (does NOT use `verifier.StripLeanCommentsAndStrings`): strips `--` and nested `/- ... -/` comments while preserving newlines, guillemet `«...»` identifiers, dotted qualified names, string/char tokens, attributes `@[...]`, universe binders `.{u}`, and balanced delimiters.
- Tracks `namespace`/`section`/`end`/`open`/`mutual` scopes, visibility (`public`|`private`|`protected`), exact 1-based `(line_start, line_end)`, verbatim `signature`, local binder shadowing, and **fails closed** on unterminated comments, unbalanced header delimiters, or unparseable top-level declarations.
- Parses `01_intake/Challenge.lean` AND every file in `05_verify/audit-receipt.json.solution_files` (verifying SHA-256 against `audit-receipt.json`). `internal/pipeline/proof.go` populates Stage 6's `r.decls` from this exact inventory (including `private` Solution helpers by qualified name + unqualified short target alias for `internal/pipeline/fixture_test.go:74,93-94,124`), while `claim_map.json` MUST still cover `r.problem.TargetDecl`.
- Emits `06_paper/proof_profile.json` (`ar.proof_profile.v1`) with `module_count`, `declaration_counts`, `dag_metrics`, `tactic_metrics` (`decision_tactic_ratio` over `{decide, omega, bv_decide, native_decide}`, `case_split_count`, `calc_block_count`), and sorted `declarations[]`. **ZERO hardcoded LOC thresholds.**

### 3.2 Embedded Venue Profiles (`internal/paper/venues.go`, Q3)
Strict enum `--venue-profile` ∈ `{"math-optimization", "ml-theory", "formal-math"}` sharing one immutable core.

### 3.3 Layer B — Authenticated Non-Prover Format Router (`06_paper/mode_decision.json`)
- Runs via `bwrap`-isolated `ar-pc-runner.py --role router` (`excludeFamilies = [ProverFamily]`), signed with `redteam-<router>.ed25519` (domain `"autoresearcher/v3/mode-decision/v1\x00"`).
- Partial order: `full_proof` (2) > `sketch_plus_appendix` (1) > `short_blueprint` (0).
- One-time Editor `DOWNGRADE_MODE` veto (`downgrade_count == 0`, strictly decreasing rank, illegal from `short_blueprint`): updates `mode_decision.json` via `sweep.ed25519`-signed downgrade transition referencing `c3_review.json` SHA-256.

---

## 4. Contour 0 — Authenticated Mechanical Gate

### 4.1 Canonical Typed Contour 0 Finding Vocabulary & PDF/Vector Visual Lint
Every Contour 0 finding uses `{ "finding_id", "code", "severity": "FATAL", "overfull_pt": <float>, "location", "detail" }`:
- **Eligible for `ADVANCE_TO_PC` owner waiver ONLY (§5.6):**
  - `C0_CHKTEX_WARN` (`C0-CHKTEX-WARN-<n>`): unsuppressed `chktex` warning when `chktex_error_count == 0`.
  - `C0_LATEX_OVERFULL_MICRO` (`C0-LATEX-OVERFULL-MICRO-<n>`): strictly horizontal `Overfull \hbox` from final `pdflatex` pass with measured **`0 < overfull_pt <= 3.0`** AND zero `C0_MARGIN_OUT_OF_BOUNDS` violations.
- **STRICTLY NON-OVERRIDABLE Soundness / Substantial Layout Codes:**
  - `C0_LATEX_COMPILE_ERROR`, `C0_LATEX_UNDEF_REF`, `C0_LATEX_UNDEF_CITE`, `C0_LATEX_MULTIPLY_DEF`, `C0_LATEX_MISSING_CHAR`, `C0_LATEX_UNSUPPORTED_ENV` (any `\newenvironment`/`\renewenvironment`/`\NewDocumentEnvironment` or macro wrapping `\newtheorem`), `C0_LATEX_OVERFULL_MAJOR` (`>3.0pt` or any `\vbox`), `C0_CHKTEX_ERROR`, `C0_RASTER_TEX`, `C0_RASTER_PDF`, `C0_MARGIN_OUT_OF_BOUNDS`, `C0_TEXT_OVERLAP`, `C0_BIB_*`, `C0_TABLE_*`, `C0_DEFENSE_INVALID`, `C0_SECRET_LEAK`.
- Preflight missing host binary (`chktex`, `pdflatex`, `bibtex`, `pdfimages`, `pdftotext`, `pdfinfo`, `pdftoppm`, `bwrap`) returns `ErrMissingTool` -> `exit 2` (infrastructure error).
- `pdflatex -no-shell-escape` -> `bibtex` -> `pdflatex -no-shell-escape` ×2 executes inside `bwrap --unshare-net` (`--tmpfs $HOME --tmpfs <trust_dir>/keys --ro-bind /dev/null <trust_dir>/credentials.env --ro-bind /dev/null <observer.token>`) over ONLY `paper.tex`, `references.bib`, and `figure_inputs[]`, atomically publishing exact `06_paper/paper.pdf` bytes; `pdfimages -list == 0`, `pdfinfo` + `pdftotext -bbox-layout` (`>0.5pt` overlap detector), and `pdftoppm -png -r 150` run on those exact bytes.

### 4.2 Deterministic Live `.bib` Verification & Pinned Transliteration/Surname Rules
- Mandatory external `06_paper/references.bib` (`references_bib_sha256` always 64-hex); inline `thebibliography` = `C0_BIB_INLINE`.
- Extracts every occurrence (`occurrence_id: "CITE-<key>-L<line>-<seq>"`, `bib_key`, `tex_line`, `context_snippet`).
- Parses frozen `01_intake/source_extracts.md` for source blocks `(canonical_id [DOI/arXiv/MathNet], source_pdf_sha256, verified_pages[])` and binds `extract_source_binding` ONLY to the `.bib` entry whose verified `canonical_id` matches that exact source block.
- **Pinned `extractFirstSurname`, 33-letter Russian Cyrillic→Latin AMS/Math-Net transliteration table** (`а:a, б:b, в:v, г:g, д:d, е:e, ё:e, ж:zh, з:z, и:i, й:i, к:k, л:l, м:m, н:n, о:o, п:p, р:r, с:s, т:t, у:u, ф:f, х:kh, ц:ts, ч:ch, ш:sh, щ:shch, ъ:"", ы:y, ь:"", э:e, ю:yu, я:ya`), **cross-script-only `foldCrossScript`** (`kh→h, ye→e, iu→yu, ia→ya, ii→i, iy→i, yy→y, yj→y, ij→i, tc→ts, tz→ts, ks→x`), exact **Jaccard** (`0.75` exact ID / `0.85` search), dual DOI+arXiv conflict check, confirmed Crossref 404 immediate `C0_BIB_PHANTOM`, and live `ContainsSecret` redaction attested in `contour0_receipt.json` + offline signature & pattern scan.

### 4.3 Independently Authorized Deterministic Table Oracles (`UA-04`, `CHARTER.md:7`)
No drafter-authored script and no LLM review may serve as computational authority for manuscript tables. Every `table_checks[]` entry in `build_meta.json` MUST use strictly one of **two independently authorized deterministic oracle classes**:
1. **`authority: "builtin_go"` (compiled registered Go oracle in `internal/tablecheck/producer.go`):**
   - Independently computes exact canonical metrics in compiled Go (zero drafter code!), verified directly by `tablecheck.Run`.
   - Registered producers include existing `star-convex` AND the newly registered exact-rational (`math/big.Rat`) **`bsu-t1-noisy-adr`** oracle (`internal/tablecheck/bsu_t1.go`, computing the exact chamber-LP and noisy-ADR tables of `BSU T-1` from canonical parameters — used by `V3-T06` live acceptance!).
2. **`authority: "stage3_falsify_oracle"` (strictly the Stage-3-authenticated `03_falsify/falsify.py`):**
   - Permitted ONLY when `producer_script == "03_falsify/falsify.py"` AND `sha256(03_falsify/falsify.py)` equals `falsification_receipt.json.script_sha256` (already signed by Stage 3 before Stage 6 drafting, read-only inside Drafter's `bwrap`!).
   - Contour 0 replays `03_falsify/falsify.py --emit-table-metrics <out>` inside `bwrap --unshare-net` (full key/credential/Stage 1–5 isolation) under BOTH `python3 -B` and `python3 -B -O`, verifying byte-identical outputs and exact `metrics_sha256`, then calls `tablecheck.Run`.
- **Fail-Closed Rejection (`N8`):** Any `table_checks[]` entry referencing a drafter-created script (e.g. `06_paper/build_tables.py`) or unregistered producer — even if deterministic under `-B`/`-B -O` and even if praised by a signed Formalist review — is **REJECTED** (`C0_TABLE_UNAUTHORIZED_PRODUCER`), and any table value disagreeing with the authorized oracle is **REJECTED** (`C0_TABLE_CHECK_FAIL`).

---

## 5. Sequential Contours 1–3, `bwrap` Isolation, Full Rebuttal State Machine & Owner Overrides

### 5.1 Unified `bwrap` Runner & Exact Existing 5-Key Trust Contract (`scripts/ar-pc-runner.py`)
- Installed `0600` outside workspace by `trust-init`, preserving the **exact 5 existing Ed25519 keys** (`<trust_dir>/keys/{owner,sweep,redteam-google,redteam-openai,redteam-anthropic}.ed25519`, base64 64-byte key + `\n`, `0600`; zero rotation or duplicate copies on upgrade).
- OS-level `bwrap` isolation covers ALL actors: `--role router|formalist|a_star|editor` (read-only role evidence dir + untruncated structured JSON/Markdown output channel + clean scientific prompts; `devin --permission-mode auto --process-model in-process`; `pi --tools read,grep,find,ls --no-mcp --no-extensions --no-session --no-context-files --no-skills --no-approve`) AND `--role drafter` (read-only Stage 1–5 + writable ephemeral staging dir only, trusted parent publication).
- Every PC review envelope `c{1,2,3}_review.json` is signed by `redteam-<family>.ed25519` over `{ role, round, family, model, session_id, bindings: ReviewBindingsV2, verdict, report_sha256, structured_output_sha256, structured_output_schema }` — authenticating BOTH the Markdown report AND exact structured JSON output. No live `--runner-cmd` CLI flag.

### 5.2 Strict 3-Family Independence (`internal/pipeline/referee.go`)
`independent(env PCReviewEnvelope, family string, excludeFamilies []string, seenSessions map[string]bool, report, structured []byte) bool` checks: valid `RedTeamPubs[family]` signature, `!slices.Contains(excludeFamilies, family)`, `ModelToFamily(env.Model) == family`, unique trimmed `SessionID`, `env.Bindings == r.bindingsV2`, `env.ReportSHA256 == digest(report)`, AND `env.StructuredOutputSHA256 == digest(structured)`.
Exclusion matrix: Router `[Prover]`, Contour 1 `[Prover]`, Contour 2 `[Prover, Formalist]`, Contour 3 `[Prover]` (distinct `session_id`).

### 5.3 Contour 1 — Formalist (`statement_audit.json`, Closes `AD-02`, `RC-01`, `RG-04`)
- **Fail-Closed Formal-Environment Classification (`AD-02`):**
  - **Custom environment wrappers strictly forbidden:** Any `\newenvironment`, `\renewenvironment`, `\NewDocumentEnvironment`, or macro definition (`\def`/`\newcommand`/`\renewcommand`) expanding to `\newtheorem`/`\declaretheorem` inside `paper.tex` is **REJECTED fail-closed** (`C0_LATEX_UNSUPPORTED_ENV` at Contour 0 AND Stage 7 `pipeline-check`)!
  - Parses uncommented `paper.tex` preamble for ALL `\newtheorem`, `\newtheorem*`, `\declaretheorem`, `\declaretheorem*` declarations.
  - **Strict Dual-Condition Informal Whitelist:** A declared environment is informal **ONLY IF BOTH** its environment name **AND** its display title (normalized lowercase, stripped of numbering/punctuation) belong to `{"remark", "example", "notation", "observation", "proof", "note", "warning"}`! Thus `\newtheorem{observation}{Lemma}` (title `lemma` ∉ whitelist) is classified as a **Mandatory Formal Environment**!
  - Every built-in formal environment (`theorem`, `lemma`, `proposition`, `corollary`, `definition`, `conjecture`, `claim`, `fact`, `assumption`, `thm`, `lem`, `prop`, `cor`, `defn`, `def`, `conj` + `*` variants) AND every non-whitelisted `\newtheorem`/`\declaretheorem` occurrence MUST carry a unique `\label{...}` AND a 1-to-1 entry in `statement_audit.json.entries[]` (`finding_id: "C1-STMT-<label>"`, unique within this audit) with verified `lean_decl`, `lean_file`, `lean_line_start`, `lean_line_end` in `proof_profile.json`, `hypotheses_match == true`, `quantifiers_match == true`, `constants_match == true`, `vacuousness_check == "non_vacuous"`, non-empty `vacuousness_witness`, and `verdict == "PASS"`.
- **Occurrence-Level Claimed-Fact Semantic Verification & Exact Source Binding (`RC-01`):**
  - 1-to-1 entry in `statement_audit.json.citation_semantics[]` (`finding_id: "C1-CITE-<occurrence_id>"`) for EVERY `occurrence_id` in `bib_verification.json.occurrences[]`:
    - `occurrence_id`, `bib_key`, `tex_line`
    - `citation_role`: strictly `"bibliographic_mention"` or `"mathematical_claim"` (unclassified/empty = `FATAL`)
    - `claimed_fact`: non-empty exact assertion attributed to `bib_key` at `tex_line`
    - `evidence_quote`: non-empty supporting excerpt from `bib_verification` metadata/abstract (`bibliographic_mention`) OR from the `bib_key`-bound entry in frozen `01_intake/source_extracts.md` (`mathematical_claim`)
    - `source_pdf_sha256` & `physical_page`: mandatory for `mathematical_claim`, MUST match `bib_verification.entries[bib_key].extract_source_binding.source_pdf_sha256` AND fall within its `verified_pages` (zero cross-source page borrowing!)
    - `semantic_status`: strictly `"verified"` | `"misattributed"` | `"unsupported"` — **ANY `semantic_status != "verified"` = `FATAL`**, even when `source_pdf_sha256` and `physical_page` match the right source!
- **Complete Prior-Finding Reconciliation (`RG-04`):** For `r >= 2`, `prior_finding_resolutions[]` MUST cover 100% of open `FATAL`/`MAJOR` Contour 1 findings from the latest prior execution of Contour 1 (see §5.5).

### 5.4 Contour 2 (A* Mathematician) & Contour 3 (Anti-Slop Editor)
- **Contour 2 (`a_star_audit.json` + `c2_review.json` + `REFEREE_AUDIT.md`):** Runs ONLY after Contours 0 & 1 effective `PASS`. Mandatory `page_visual_checks[]` covering every page `1..page_count`, typed `findings[]` (`C2-<n>`, categories `math|novelty|significance|visual|scope|defense`), `significance_below_venue_bar: bool`, `verdict` ∈ `{"READY_FOR_ARXIV", "REVISE", "ARCHIVE_ONLY", "FATAL_REJECT"}`, and (for `r >= 2`) 100% `prior_finding_resolutions[]` covering ALL open `FATAL`/`MAJOR` findings from the latest prior Contour 2 execution (`RG-04`). `ARCHIVE_ONLY` valid ONLY with `significance_below_venue_bar == true` AND **0 unresolved `FATAL` across ALL categories** of Contours 0–2.
- **Contour 3 (`editor_audit.json` + `c3_review.json` + `EDITOR_AUDIT.md`):** Runs ONLY after Contour 2 effective `PASS`. Mandatory `page_visual_checks[]`, `findings[]` (`C3-<n>`), `verdict` ∈ `{"APPROVE", "REVISE", "DOWNGRADE_MODE"}`, `downgrade_to`, and (for `r >= 2`) 100% `prior_finding_resolutions[]` covering ALL open `FATAL`/`MAJOR` findings from the latest prior Contour 3 execution (`RG-04`).

### 5.5 Complete Deterministic Rebuttal, Exhaustion & Append-Only Transition Table (Closes `RG-09`, `RG-04`, `RC-11`)

Every round `r ∈ {1..max_rounds}` (`max_rounds` ∈ `[1..3]`, default `3`) executes sequentially `0 → 1 → 2 → 3`:

| Current Contour | Outcome / Condition | `r < max_rounds` Transition | `r == max_rounds` (Exhaustion) Transition |
|---|---|---|---|
| **Contour 0** | `PASS` | Append `checkpoint_01 (c0_pass)` → run Stage 6 `pipeline-check` → (if `--stop-after-draft` exit `0`, else) **Contour 1** | Same → **Contour 1** |
| **Contour 0** | `FATAL` & attempt `a < 3` | Write `c0_attempt_{a}.json` → isolated Drafter mechanical fix → **Contour 0 attempt `a+1`** | Same (`a < 3` stays in round `r`) |
| **Contour 0** | `NONWAIVABLE_FATAL` at `a == 3` | Write `c0_attempt_3.json` → `checkpoint_01 (c0_nonwaivable_reject)` → seal `round_receipt.json` → append `decisions/d{NN}.json (FATAL_REJECT, waivable:false)` → **exit `3`** | Same → **exit `3`** |
| **Contour 0** | `WAIVABLE_FATAL` at `a == 3` | Generate `draft.html` + seal `build_meta` + `contour0_receipt` + complete `snapshot/` → `checkpoint_01 (c0_waivable_pause)` (leave `round_receipt.json` open!) → append `d{NN}.json (FATAL_REJECT, waivable:true)` → **exit `3`**. On resume with valid `c0_waiver.json (ADVANCE_TO_PC)`: append `checkpoint_02 (c0_waived_advance)` → **Contour 1** | Same pause/waiver protocol |
| **Contour 1** | `APPROVE` (0 `FATAL`, 0 `OPEN`/`REGRESSED` prior resolutions) | Append `checkpoint (c1_pass)` → **Contour 2** | Same → **Contour 2** |
| **Contour 1** | `REQUEST_CHANGES`/`REVISE` or `FATAL` | Append `checkpoint (c1_revise)` → seal `round_receipt.json (next_action:"rebuttal")` → isolated Drafter rebuttal (`rebuttal_delta.{json,md}` + verified `tex_diff_sha256`) → **Round `r+1` Contour 0** | Append `checkpoint (c1_exhausted)` → seal `round_receipt.json` → append `d{NN}.json (FATAL_REJECT, rejected_at_contour:1, waivable:false)` → **exit `3`** |
| **Contour 2** | `READY_FOR_ARXIV` (0 `FATAL`/`MAJOR`, 0 `OPEN`/`REGRESSED`) | Append `checkpoint (c2_pass)` → **Contour 3** | Same → **Contour 3** |
| **Contour 2** | `ARCHIVE_ONLY` (0 `FATAL` across ALL categories of Contours 0–2, `significance_below_venue_bar==true`) | Audited `index.html` + promote `r{r}` → `checkpoint (c2_archive)` → seal `round_receipt.json` → append `d{NN}.json (ARCHIVE_ONLY)` → **exit `4`** | Same → **exit `4`** |
| **Contour 2** | `REVISE` (fixable `MAJOR`/non-terminal) | Append `checkpoint (c2_revise)` → seal `round_receipt.json (next_action:"rebuttal")` → isolated Drafter rebuttal → **Round `r+1` Contour 0** | Append `checkpoint (c2_exhausted)` → seal `round_receipt.json` → append `d{NN}.json (FATAL_REJECT, rejected_at_contour:2)` → **exit `3`** |
| **Contour 2** | `FATAL_REJECT` (any `FATAL`) | If ALL `FATAL`s ∈ `{significance,novelty,visual}`: append `checkpoint (c2_waivable_pause)` (leave `round_receipt.json` open!) → append `d{NN}.json (FATAL_REJECT, waivable:true)` → **exit `3`** (resumable via `c2_waiver.json (ADVANCE_TO_CONTOUR3)` → `checkpoint (c2_waived_advance)` → **Contour 3**, OR terminal `owner_override.json (ARCHIVE_ONLY)`!). If ANY `math`/`scope`/`defense` `FATAL`: seal `round_receipt.json` + append `d{NN}.json (FATAL_REJECT, waivable:false)` → **exit `3`** | Same |
| **Contour 3** | `APPROVE` (0 `FATAL`/`MAJOR`, 0 `OPEN`/`REGRESSED`) | Audited `index.html` + promote `r{r}` → `checkpoint (c3_approve)` → seal `round_receipt.json` → append `d{NN}.json (READY_FOR_ARXIV)` → `pipeline-check --through-stage 7` → **exit `0`** | Same → **exit `0`** |
| **Contour 3** | `DOWNGRADE_MODE` | Legal iff `downgrade_count==0` ∧ valid lower `downgrade_to`: append `checkpoint (c3_downgrade)` → seal `round_receipt.json (downgrade_applied_in_round:true, next_action:"downgrade_redraft")` → `sweep.ed25519`-signed downgraded `mode_decision.json` → **Round `r+1` Drafter + Contour 0**. Illegal (`downgrade_count>=1` or invalid direction): seal `round_receipt.json` + `d{NN}.json (FATAL_REJECT, rejected_at_contour:3, waivable:false)` → **exit `3`** | Exhausted (`r == max_rounds` cannot re-draft): seal `round_receipt.json` + `d{NN}.json (FATAL_REJECT, rejected_at_contour:3, waivable:true_editorial)` → **exit `3`** |
| **Contour 3** | `REVISE` | Append `checkpoint (c3_revise)` → seal `round_receipt.json (next_action:"rebuttal")` → isolated Drafter rebuttal → **Round `r+1` Contour 0** | Seal `round_receipt.json` + `d{NN}.json (FATAL_REJECT, rejected_at_contour:3, waivable:true_editorial)` → **exit `3`** |

**Prior-Finding Reconciliation Rules (`RG-04`):** For every executed contour `c ∈ {1,2,3}` in round `r >= 2`, `prior_finding_resolutions[]` MUST cover **100%** of open `FATAL`/`MAJOR` findings from the latest prior execution of contour `c` with `status` ∈ `{"CLOSED", "WAIVED", "SUPERSEDED_BY_DOWNGRADE", "OPEN", "REGRESSED"}`: `"WAIVED"` requires a verified prior `OwnerPub` waiver; `"SUPERSEDED_BY_DOWNGRADE"` requires a verified `downgrade_applied_in_round` between prior and current round; `APPROVE`/`READY_FOR_ARXIV` requires **0 `"OPEN"`, 0 `"REGRESSED"`, and 0 omitted prior findings**!

**Independent History Verification (`RG-04`, `RC-11`):** `pipeline-check` walks ALL `rounds/r{1..final}/` (`snapshot/`, `c0_attempt_*.json`, `checkpoint_*.json`, `rebuttal_delta.json` + recomputed `tex_diff_sha256`, `round_receipt.json`) AND ALL `decisions/d01..d{NN}.json` (confirming `pc_decision.json == d{NN}.json`, every `d{i} -> d{i+1}` transition backed by a valid `c0_waiver.json` or `c2_waiver.json`, and terminal `owner_override.json` verified alongside immutable `d{NN}.json` without mutating `d{NN}.json`), deriving total rounds (`<= 3`), downgrades (`<= 1`), and per-round mechanical attempts (`<= 3`) directly from durable signed files!

### 5.6 Owner-Signed Manual Override & Exhaustive Eligibility Matrix (`AW-01`, `RG-03`, `RC-11`, `RC-13`)
- **Owner Policy (Approved 2026-12-17 23:45 UTC):** Non-soundness disputes ONLY; **`READY_FOR_ARXIV` is strictly an internal status, never publication authority**; separate manual Ed25519 signature per exception (`<trust_dir>/keys/owner.ed25519`, verified against `policy.OwnerPub`, domain `"autoresearcher/v3/owner-paper-override/v1\x00"`).
- **Cryptographic Binding:** Payload (`ar.owner_override.v1`) binds `run_id`, `round`, `target_artifact_sha256` (`c0_attempt_3.json` / `c2_review.json` / `d{NN}.json`), `audit_receipt_sha256`, `build_meta_sha256`, `paper_tex_sha256`, `paper_pdf_sha256`, `overridden_findings: [{ contour, finding_id, finding_code, finding_sha256 }]` (deduplicated, 100% coverage of unresolved `FATAL`s in target artifact; stale/cross-round/reassigned signatures fail closed!), `target_outcome`, `rationale` (`>= 20` chars), `signed_at_utc`, `owner_signature`.

| Finding Class / Code | Overridable? | Permitted `target_outcome` & Immutable File | Mandatory Preconditions |
|---|---|---|---|
| Stages 1–5, 3-family PC independence, Ed25519 signatures, hash/chain integrity, 6-section `DEFENSE_RU.md` | **FORBIDDEN** | None | Always fail closed |
| Contour 0 Soundness/Substantial: `C0_LATEX_COMPILE_ERROR`, `C0_LATEX_UNDEF_*`, `C0_LATEX_MULTIPLY_DEF`, `C0_LATEX_MISSING_CHAR`, `C0_LATEX_UNSUPPORTED_ENV`, `C0_LATEX_OVERFULL_MAJOR` (`>3.0pt` or `\vbox`), `C0_CHKTEX_ERROR`, `C0_BIB_*`, `C0_RASTER_*`, `C0_TABLE_*`, `C0_MARGIN_*`, `C0_OVERLAP_*`, `C0_DEFENSE_*`, `C0_SECRET_*` | **FORBIDDEN** | None | Always fail closed |
| Contour 0 Disputed Micro-Layout/Style ONLY: **`C0_CHKTEX_WARN`**, **`C0_LATEX_OVERFULL_MICRO`** (`0 < overfull_pt <= 3.0pt`, 0 margin violations) | **YES (continuation waiver)** | **`ADVANCE_TO_PC` ONLY** (`07_referee/rounds/r{r}/c0_waiver.json`) | Sealed `build_meta` + `draft.html` + `snapshot/` exist; 0 other Contour 0 `FATAL`s; unlocks Contours `1 → 2 → 3` |
| Contour 1 ALL findings (`C1-STMT-*`, `C1-CITE-*`) | **FORBIDDEN** | None | Formal & factual soundness strictly non-overridable |
| Contour 2 Soundness categories: `math`, `scope`, `defense` | **FORBIDDEN** | None | Strictly non-overridable |
| Contour 2 Non-Soundness categories ONLY: **`significance`**, **`novelty`**, **`visual`** | **YES** | **`ARCHIVE_ONLY`** (`07_referee/owner_override.json`, terminal alongside immutable `d{NN}.json`) OR **`ADVANCE_TO_CONTOUR3`** (`07_referee/rounds/r{r}/c2_waiver.json`) | Contours 0 & 1 effective `PASS`; 0 `math`/`scope`/`defense` `FATAL`s; Contour 3 MUST run before `READY_FOR_ARXIV` |
| Contour 3 Editorial (`C3-*`) | **YES** | **`READY_FOR_ARXIV`** or **`ARCHIVE_ONLY`** (`07_referee/owner_override.json`, terminal alongside immutable `d{NN}.json`) | Contours 0, 1, and 2 effective `PASS` |

---

## 6. Human-Grade Deliverables (Q8)

### 6.1 Structured 6-Section `07_referee/DEFENSE_RU.md` (`internal/paper/defense.go`)
Frozen in Stage 6 (`build_meta.defense_ru_sha256` + `ReviewBindingsV2`) BEFORE Contour 1 dispatch. Enforces exact 6 numbered Russian H2 headings (`1..6` in order), `>= 120` non-whitespace runes & `>= 40` Cyrillic runes per section, 0 placeholder tokens, Section 2 `target_decl` + `>= 8`-char `audit_receipt_sha256` reference, Section 6 `>= 3` distinct Q&A items.

### 6.2 Clickable Proof DAG Explorer (`internal/explorer/`, `internal/cli/tools.go`)
- Immutable Stage 6 `06_paper/explorer/draft.html` (`GenerateRun(runDir, out, "")`, `audit_status: "pending_pc"`) + Stage 7 audited `06_paper/explorer/index.html` (`GenerateRun(runDir, out, "07_referee/rounds/r{final}/statement_audit.json")`, `audit_status: "audited"`).
- Native `autoresearcher explore --run-dir <dir> --out <path>` in `internal/cli/tools.go` preserving legacy `--dir/--out/--showcase`. Zero external CDN, XSS-safe rendering, bidirectional `LaTeX <-> Lean` Proof DAG + per-node `statement_audit.json` badges.

---

## 7. Active Restartable Orchestrator CLI (`internal/pipeline/paper_orchestrator.go`, `internal/cli/paper.go`)

- **`autoresearcher paper-run`** (`--run-dir`, `--clearance-policy`, `--venue-profile`, `--credentials-env`, `--stop-after-draft`, `--max-rounds`, `--json`):
  - Exit codes: `0` (`READY_FOR_ARXIV` internal status or clean `--stop-after-draft`), `3` (`FATAL_REJECT`), `4` (`ARCHIVE_ONLY`), `2` (preflight/infrastructure error).
  - Atomic `06_paper/paper_state.json` + `06_paper/.paper_run.lock` (`O_CREATE|O_EXCL|O_NOFOLLOW`), resuming cleanly from durable signed `rounds/`, `checkpoints`, and `decisions/` (including after owner signs `c0_waiver.json` or `c2_waiver.json`).
- **`autoresearcher paper-override-sign`** (owner-only external `0600` `owner.ed25519` helper enforcing the exact §5.6 matrix at sign time).
- **Diagnostics:** `proof-profile`, `bib-verify`, `pdf-lint`, and `explore --run-dir`.

---

## 8. Failure Table (F1–F18)

| # | Attack / Failure Mode | Mechanical Detection | Environment |
|---|---|---|---|
| F1 | Phantom / mismatched `.bib` or DOI+arXiv conflict | Contour 0 `bibverify.go` (pinned Jaccard + Cyrillic translit/surname rules) | Offline L1 + Host |
| F2 | Unsupported asserted fact on right paper/page, cross-source page borrowing, or post-review `source_extracts.md` swap | Contour 1 `citation_semantics[]` (`claimed_fact`, `evidence_quote`, `semantic_status == "verified"`, exact `bib_key` binding) + frozen `source_extracts_sha256` | Offline L1 + Host |
| F3 | Prover family in Router or Contours 1–3 | `referee.go` (`excludeFamilies`) + `redteam-<fam>.ed25519` | Offline L1 + Host |
| F4 | Formalist == A* Mathematician family (or duplicate `session_id`) | `referee.go` (`excludeFamilies = [prover, formalist]`) | Offline L1 + Host |
| F5 | Omitted lemma/custom `def`, unlabeled/starred theorem, `\newtheorem{observation}{Lemma}`, or custom `\newenvironment` wrapper | Fail-closed custom `\newenvironment` ban + dual-condition informal whitelist + 1-to-1 `statement_audit.json` | Offline L1 + Host |
| F6 | Vacuous theorem or empty witness | Contour 1 `vacuousness_check` + `pipeline-check` | Offline L1 + Host |
| F7 | Replaced reports/structured JSON + recomputed unkeyed hashes | `redteam-<fam>.ed25519` (`report_sha256` + `structured_output_sha256`) + `sweep.ed25519` | Offline L1 + Host |
| F8 | Any actor (Drafter, Producer, `pdflatex`, PC) reads keys/creds/sibling outputs or writes Stage 1–5 | `F8-contract` (L1 argv/mount tests) + **`F8-live` real OS `bwrap` canaries (`V3-T06`)** | L1 contract + **Host `bwrap`** |
| F9 | Duplicate `finding_id` in one audit, stale cross-round override replay, forged or ineligible `owner_override.json` | Per-audit uniqueness + `OwnerPub` binding `(round, target_artifact_sha256, finding_sha256)` + §5.6 matrix | Offline L1 + Host |
| F10 | Override attempts to bypass Stage 1–5 or skip unexecuted contours directly to `READY_FOR_ARXIV` | Stages 1–5 unconditional; §5.6 restricts `C0` to `ADVANCE_TO_PC` & `C2` to `ARCHIVE_ONLY|ADVANCE_TO_CONTOUR3` | Offline L1 + Host |
| F11 | `ARCHIVE_ONLY` with ANY non-math `FATAL` (e.g., `scope`, `visual`) in Contours 0–2 | 0 unresolved `FATAL` across ALL categories + `significance_below_venue_bar == true` | Offline L1 + Host |
| F12 | Raster PNG/JPG in `paper.tex` or embedded in `paper.pdf` | `C0_RASTER_TEX` + `pdfimages -list == 0` (`C0_RASTER_PDF`) | Offline L1 + Host |
| F13 | Stale `paper.pdf`, altered vector input, or substituted page PNGs | Contour 0 compiles in `bwrap`, publishes exact bytes, hashes `figure_inputs[]` & `pages[]`, signs `contour0_receipt.json` | Offline L1 + Host |
| F14 | Drafter-authored fabricated table producer OR values disagreeing with independent oracle | Only `builtin_go` (`star-convex`, `bsu-t1-noisy-adr`) or Stage-3-signed `03_falsify/falsify.py` permitted (`UA-04`, `CHARTER.md:7`) | Offline L1 + Host |
| F15 | Incomplete `DEFENSE_RU.md`, post-review swap, or stale review bindings | `defense.go` + frozen `build_meta.defense_ru_sha256` + `ReviewBindingsV2` | Offline L1 + Host |
| F16 | Second `DOWNGRADE_MODE`, missing historical snapshot artifact, unrelated `rebuttal_delta`, omitted prior C1/C2/C3 finding, tampered checkpoint/decision/retry counters | Complete `rounds/r{r}/snapshot/`, `c0_attempt_*.json`, `checkpoint_*.json`, `tex_diff_sha256`, 100% `prior_finding_resolutions[]` across Contours 1–3, `decisions/d01..d{NN}.json` | Offline L1 + Host |
| F17 | Live downgrade to `ar.paper_build.v1` or unverified Stage 7 trust in Stage 6 | Live requires `ar.paper_build.v2`; Stage 6 checks immutable `draft.html` only | Offline L1 + Host |
| F18 | Raw or encoded credential leak in `bib_verification.json` | Live `ContainsSecret` before signing `contour0_receipt.json` + offline signature & pattern scan | Offline L1 + Host |

---

## 9. Verification & `D-118` Live Acceptance Plan (Q9)

### 9.1 Per-Ticket Offline L1 Gate (`df3-l1-sandbox:local`)
- Every ticket `V3-T01..V3-T06` passes `make verify-ci` + all accumulated offline tests for completed tickets in the DAG.
- From `V3-T05` onward, offline L1 enforces `F1..F7`, `F8-contract`, and `F9..F18`. Real OS `bwrap` isolation (`F8-live`) is verified in `V3-T06` under `//go:build host_lean`.

### 9.2 Host Stage 6 Live Acceptance (`cloud-worker`, `D-118`)
1. **Run ALL Live Acceptance on `0.3.0.dev0` BEFORE Final Stamp:**
   - Verify host binaries (`chktex`, `pdflatex`, `bibtex`, `pdfimages`, `pdftotext`, `pdfinfo`, `pdftoppm`, `bwrap`, `lean`, `hc-space`, `hc`, Playwright Chromium) and upgrade-safe `trust-init` preserving all 5 existing `.ed25519` keys while installing `ar-pc-runner.py` (`0600`).
   - **Global Registry Health Check:** `autoresearcher novelty-doctor --domain all` → **`19/19 READY`**.
   - **Reproducible Fresh Live `BSU T-1` Preparation:** Leaving `~/worktrees/ar-phase-b-pilot/runs/2026-12-bsu-t1-noisy-adr` 100% untouched, copy ONLY `01_intake/{Challenge.lean,problem.json,source_extracts.md}`, `03_falsify/falsify.py`, and `04_proof/Solution/` into `<fresh_bsu_t1_run>`. Materialize `<tmp>/candidate_manifest.json` via `Problem.ToCandidateManifest()` (`ar.candidate.v2`), run unmodified live `novelty-check` (exact 12 `bsu-control` sources under `clearance-policy.json`) → `falsify-run` → `admit` → `proof-run` → confirm `pipeline-check --through-stage 5 PASS`.
   - Execute live `autoresearcher paper-run --run-dir <fresh_bsu_t1_run> --clearance-policy ~/.local/state/autoresearcher/trust/clearance-policy.json --credentials-env ~/.local/state/autoresearcher/trust/credentials.env --venue-profile math-optimization --json` (using registered `builtin_go` oracle `bsu-t1-noisy-adr` for `BSU T-1` tables!) across 3 distinct families (`openai`, `google`, `anthropic`), verifying `pipeline-check --through-stage 7 PASS` + Chromium Proof DAG check (0 console errors, 0 network requests) + visual inspection of rendered pages.
   - **Real OS `bwrap` Canary Suite (`F8-live`):** Proves Drafter/Rebutter, Contour 0 `pdflatex`, Contour 0 table producer replay, and PC Reviewers CANNOT read canary files in `trust/keys/`, `credentials.env`, or sibling review dirs, and CANNOT write to Stage 1–5.
2. **Isolated Single-Invariant Negative Controls (each paired with a coherent positive sibling, asserting exact `failed_stage` + exact error reason):**
   - `N1`: Phantom `.bib` entry → Stage 6 `C0_BIB_PHANTOM`
   - `N2a`/`N2b`: Prover family in PC / Formalist == A* family → Stage 7 family-independence error
   - `N3a..N3g`: Separated tests for (a) omitted lemma, (b) omitted custom `def`, (c) omitted aliased `\newtheorem{observation}{Lemma}`, (d) custom `\newenvironment{modeldefinition}` wrapper, (e) unlabeled/starred theorem, (f) `vacuous_fatal`, (g) empty `vacuousness_witness` → Stage 6/7 exact formal-env / `statement_audit` error
   - `N3h`/`N3i`/`N3j`: Separated citation-semantics tests for (h) right paper & page, unsupported asserted fact (`semantic_status: "unsupported"`), (i) cross-source page borrowing, (j) post-review `source_extracts.md` swap retaining original review → Stage 7 exact `RC-01` error
   - `N3k`: Swapped `statement_audit.json` retaining authentic `FORMALIST_AUDIT.md` & `c1_review.json` → Stage 7 `structured_output_sha256` mismatch
   - `N4a`/`N4b`/`N4c`: (a) Unresolved `FATAL` without override → Stage 7 FAIL; (b) Forged-signature `owner_override.json` on live `BSU T-1` copy → Stage 7 FAIL; (c) Coherent positive override + dual same-round continuation (`c0_waiver.json` + `c2_waiver.json`, starting from empty `06_paper/`!) in an isolated `trust-init` env, proving eligible non-soundness overrides PASS while forbidden soundness classes (`C0_LATEX_OVERFULL_MAJOR`, `C0_LATEX_UNDEF_REF`, `C1-*`, `C2-math`) and tampered Stage 5 STILL FAIL!
   - `N5a`/`N5b`/`N5c`: (a) Structurally incomplete `DEFENSE_RU.md` → Stage 6 `C0_DEFENSE_INVALID`; (b) Unauthorized post-draft replacement → Stage 6 frozen-digest mismatch; (c) Coherently rebuilt `DEFENSE_RU.md` retaining old review bindings → Stage 7 review-binding mismatch
   - `N6a`/`N6b`/`N6c`/`N6d`: (a) Raster TeX reference → Stage 6 `C0_RASTER_TEX`; (b) Embedded raster without TeX raster ext → Stage 6 `C0_RASTER_PDF`; (c) Mechanical text overlap (`>0.5pt`) → Stage 6 `C0_TEXT_OVERLAP`; (d) Text/vector collision beyond mechanical detector → Stage 7 `page_visual_checks` visual `FATAL`
   - `N7a`/`N7b`: (a) Second editor `DOWNGRADE_MODE` veto → Stage 7 veto-budget rejection; (b) Replaced reports/structured audits + recomputed unkeyed hashes → Stage 7 Ed25519 signature rejection
   - `N8a`/`N8b`: (a) Drafter-authored fabricated deterministic producer matching `table_metrics.json` & `paper.tex` (even with signed Formalist review!) → Stage 6 `C0_TABLE_UNAUTHORIZED_PRODUCER`; (b) Manuscript table value disagreeing with registered `bsu-t1-noisy-adr` / `star-convex` oracle → Stage 6 `C0_TABLE_CHECK_FAIL`!
3. **Final `0.3.0` Stamp & Re-Verification:**
   - ONLY AFTER all `0.3.0.dev0` acceptance passes, update `VERSION`, `pyproject.toml`, and `internal/version/` to `0.3.0`, rebuild static `CGO_ENABLED=0` `bin/autoresearcher`, re-run `make verify-ci`, `make verify-v5`, `make verify-public-hygiene`, and final `0.3.0` binary `pipeline-check --through-stage 7` on the accepted live `BSU T-1` bundle (recording exact final binary SHA-256). Stop at Hard Red Stop before tag `v0.3.0` / `git push`.
