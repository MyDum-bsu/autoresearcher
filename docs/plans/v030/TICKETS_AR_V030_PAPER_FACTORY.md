# Autoresearcher v0.3.0 — Atomic Implementation Tickets (`TICKETS_AR_V030_PAPER_FACTORY`, Revision 4)

- **Parent Spec:** `SPEC_AR_V030_PAPER_FACTORY.md` (Revision 4)
- **Repository:** `~/projects/autoresearcher`
- **Controller Compatibility:** Every `AllowedPaths` entry uses **exact repository-relative filenames or directory prefixes ending in `/`** (ZERO glob patterns). Before `dfc enqueue`, the approved Revision 4 spec and tickets will be materialized into repository-confined paths (`docs/plans/v030/`) with a pinned `ManifestSHA256`.

## Acyclic Package & Ticket Dependency DAG

```
V3-T01 (0.3.0.dev0 + cmd/ar-v6 parity + internal/paper schemas, source-preserving Lean AST, venues, router, defense, AW-01 matrix)
   ├──► V3-T02 (Contour 0: internal/paper bibverify + pdflint + contour0 + internal/tablecheck/bsu_t1.go independent Go oracle)
   ├──► V3-T03 (bwrap runner ar-pc-runner.py [drafter + PC] + trust-init [exact 5 .ed25519 keys] + Ed25519 v3 domains + Stage 6/7 pipeline-check)
   └──► V3-T04 (internal/explorer clickable Proof DAG: draft.html Stage 6 + audited index.html Stage 7 from explicit statementAuditPath)
           │
           ▼  (after V3-T01 + V3-T02 + V3-T03 + V3-T04)
        V3-T05 (Active sequential orchestrator internal/pipeline/paper_*.go + append-only checkpoints/decisions/waivers + full rebuttal transitions + CLI)
           │
           ▼
        V3-T06 (Host chktex, docs/PIPELINE_V030.md, F8-live real bwrap canaries, D-118 fresh live BSU T-1 + N1..N8b + final 0.3.0 stamp & re-verification)
```

---

## Ticket `V3-T01` — `0.3.0.dev0` Parity, `internal/paper` Schemas, Source-Preserving Lean AST, Venues, Router, `DEFENSE_RU` & `AW-01` Matrix

- **Depends on:** none
- **AllowedPaths:**
  - `VERSION`
  - `pyproject.toml`
  - `internal/version/`
  - `cmd/ar-v6/main_test.go`
  - `internal/paper/`
- **Scope:**
  1. Bump development version parity to `0.3.0.dev0` across `VERSION`, `pyproject.toml`, and `internal/version/`; update `cmd/ar-v6/main_test.go` to check dynamic parity against `version.BaseVersion()` while preserving deprecation assertions.
  2. Define all v0.3.0 canonical JSON wire DTOs in `internal/paper/schemas.go` (including typed `Contour0Finding` with `code` + `overfull_pt`, `ExtractSourceBinding`, `CitationOccurrenceAudit` with `claimed_fact` + `evidence_quote` + `semantic_status` + `source_pdf_sha256` + `physical_page`, `PriorFindingResolution` shared by Contours 1–3, `ReviewBindingsV2`, `PCReviewEnvelope` with `report_sha256` + `structured_output_sha256` + `structured_output_schema`, `RoundCheckpoint`, `RoundReceipt`, `PCDecision` with `prev_decision_sha256` + `authorizing_waiver_sha256` + `waivable`, `RebuttalDelta` with `tex_diff_sha256`, `OwnerOverride`). (`internal/paper` MUST NOT import `internal/pipeline` or `internal/explorer`.)
  3. Implement source-preserving Lean 4 syntax/tactic AST lexer & analyzer (`internal/paper/leanast.go`): strips comments only, preserves guillemet `«...»` identifiers, tracks `namespace`/`section`/`open`/`mutual` & local binder shadowing, fails closed on unparseable top-level syntax, computes DAG + tactic metrics with **zero hardcoded LOC thresholds**.
  4. Implement 3 embedded venue profiles (`venues.go`), Format Router + downgrade-order validator (`router.go`), 6-section Russian `DEFENSE_RU.md` validator (`defense.go`), and exhaustive **`AW-01` override eligibility matrix** (`override_policy.go`).
- **Tests & Completion Criteria:**
  - Golden AST unit tests against hand-verified expected inventories (spans, signatures, edges, depths, tactic counts), including guillemet `«...»` identifiers, local shadowing, unparseable-syntax fail-closed control, and `BSU T-1` `private` helper fixture.
  - Unit tests for venue profiles, downgrade cap, 6-section `DEFENSE_RU.md`, and every row of the `AW-01` eligibility matrix (`C0_LATEX_OVERFULL_MICRO <= 3.0pt` vs `C0_LATEX_OVERFULL_MAJOR > 3.0pt`, `C0_CHKTEX_WARN` vs `C0_CHKTEX_ERROR`, `C0_LATEX_UNDEF_REF`, `C0_LATEX_UNSUPPORTED_ENV`, `C1-*`, `C2` soundness vs non-soundness, `C3`).
  - `make verify-ci` PASS inside `df3-l1-sandbox:local`.

---

## Ticket `V3-T02` — Contour 0 Mechanical Gate (`.bib` Verifier, `bwrap` PDF/Vector Lint, Authorized Table Oracles + `bsu-t1-noisy-adr`)

- **Depends on:** `V3-T01`
- **AllowedPaths:**
  - `internal/novelty/credentials.go`
  - `internal/novelty/credentials_test.go`
  - `internal/tablecheck/`
  - `internal/paper/bibverify.go`
  - `internal/paper/bibverify_test.go`
  - `internal/paper/pdflint.go`
  - `internal/paper/pdflint_test.go`
  - `internal/paper/contour0.go`
  - `internal/paper/contour0_test.go`
  - `internal/paper/testdata/`
- **Scope:**
  1. Export read-only `novelty.LoadRegistryCredentials(envPath string)` (`OpenAlexKey()`, `ContainsSecret(text)`) in `internal/novelty/credentials.go`.
  2. Register exact-rational (`math/big.Rat`) deterministic Go producer **`bsu-t1-noisy-adr`** in `internal/tablecheck/bsu_t1.go` alongside `star-convex` (`UA-04`, `CHARTER.md:7`), independently computing the exact chamber-LP and noisy-ADR tables of `BSU T-1` from canonical parameters (zero drafter input!).
  3. Implement `internal/paper/bibverify.go`: mandatory `06_paper/references.bib`, occurrence-level citation extraction (`CITE-<key>-L<line>-<seq>`), frozen `source_extracts.md` exact `bib_key` canonical-ID binding, live HTTP resolver (Crossref/OpenAlex/arXiv/Math-Net.Ru) with pinned 33-letter Cyrillic→Latin table + `extractFirstSurname` + cross-script `foldCrossScript` + exact Jaccard `0.75`/`0.85` + dual DOI+arXiv conflict check + confirmed Crossref 404 immediate `C0_BIB_PHANTOM` + live `ContainsSecret` redaction gate.
  4. Implement `internal/paper/pdflint.go`: `bwrap --unshare-net` compile (`pdflatex -no-shell-escape` + `bibtex` + `pdflatex` ×2) atomically publishing exact `06_paper/paper.pdf` bytes, typed `C0_*` findings with measured `overfull_pt`, fail-closed `\newenvironment`/`\renewenvironment`/`\NewDocumentEnvironment` ban (`C0_LATEX_UNSUPPORTED_ENV`), `chktex` (`ErrMissingTool` if absent), `C0_RASTER_TEX`/`C0_RASTER_PDF` (`pdfimages -list == 0`), `pdfinfo` + `pdftotext -bbox-layout` (`>0.5pt` overlap), and `pdftoppm -png -r 150` from exact published PDF bytes.
  5. Implement `internal/paper/contour0.go`: enforces strict **two-class authorized table oracle policy** (`builtin_go` OR Stage-3-signed `03_falsify/falsify.py` replayed under `-B` and `-B -O` inside `bwrap --unshare-net` — rejecting any drafter-authored script with `C0_TABLE_UNAUTHORIZED_PRODUCER`!), and splits `RunMechanicalChecks` from `SealBuildMeta(..., explorerDraftSHA256)` (executed for BOTH `PASS` and `WAIVABLE_FATAL` at attempt 3 so `c0_waiver.json` always has sealed `build_meta.json` + `draft.html`!).
- **Tests & Completion Criteria:**
  - Exact rational tests for `internal/tablecheck/bsu_t1.go` + negative test `N8a`/`N8b` (drafter-authored deterministic producer rejected with `C0_TABLE_UNAUTHORIZED_PRODUCER`; mismatched table value rejected by `bsu-t1-noisy-adr` / `star-convex`).
  - Golden surname/transliteration tests (`testdata/surname_golden.json`), offline mock-HTTP `.bib` & secret-redaction tests, and offline `pdflint`/`contour0` tests (including `C0_LATEX_OVERFULL_MICRO` vs `C0_LATEX_OVERFULL_MAJOR`, `C0_LATEX_UNDEF_REF`, `C0_LATEX_UNSUPPORTED_ENV`, `C0_RASTER_*`, `C0_TEXT_OVERLAP`, stale PDF / altered figure input).
  - `make verify-ci` PASS inside `df3-l1-sandbox:local`.

---

## Ticket `V3-T03` — Unified `bwrap` Runner (`ar-pc-runner.py`), Existing 5-Key `trust-init`, Ed25519 v3 Auth & Stage 6/7 `pipeline-check`

- **Depends on:** `V3-T01` (runs in parallel with `V3-T02` and `V3-T04`)
- **AllowedPaths:**
  - `scripts/ar-pc-runner.py`
  - `engine/tests/test_pc_runner.py`
  - `internal/cli/trust.go`
  - `internal/cli/trust_test.go`
  - `internal/novelty/v3_auth.go`
  - `internal/novelty/v3_auth_test.go`
  - `internal/pipeline/check.go`
  - `internal/pipeline/proof.go`
  - `internal/pipeline/paper.go`
  - `internal/pipeline/referee.go`
  - `internal/pipeline/override.go`
  - `internal/pipeline/check_test.go`
  - `internal/pipeline/paper_test.go`
  - `internal/pipeline/final_test.go`
  - `internal/pipeline/fixture_test.go`
  - `internal/pipeline/v3_test.go`
- **Scope:**
  1. Implement `scripts/ar-pc-runner.py` (installed `0600` by `trust-init`, preserving all 5 existing `.ed25519` keys without rotation/duplication): `bwrap` isolation for `--role router|formalist|a_star|editor` (read-only + untruncated structured JSON/Markdown capture + `redteam-<family>.ed25519` signature over BOTH `report_sha256` AND `structured_output_sha256`) AND `--role drafter` (read-only Stage 1–5 + writable ephemeral staging dir only); clean scientific prompts; `devin --permission-mode auto --process-model in-process`.
  2. Implement `internal/novelty/v3_auth.go` signing & verifying all v3 Ed25519 domains using exact existing `.ed25519` files.
  3. Expand `r.decls` in `internal/pipeline/proof.go` via `paper.AnalyzeProof` (Challenge + all `SolutionFiles` including `private` helpers + legacy short-target alias).
  4. Harden `internal/pipeline/{paper,referee,override,check}.go`:
     - Live `ar.paper_build.v2` mandatory (`v1` archival-only); Stage 6 verifies immutable `draft.html`, `contour0_receipt.json`, authorized table oracle class (`builtin_go` | `stage3_falsify_oracle`), `source_extracts_sha256`, `defense_ru_sha256`, and `secret_redaction_checked`.
     - Stage 7 enforces `excludeFamilies` + `redteam-<fam>.ed25519` over BOTH `report_sha256` AND `structured_output_sha256`, fail-closed `\newenvironment` ban + dual-condition informal whitelist (`AD-02`), occurrence-level `citation_semantics[]` (`claimed_fact`, `evidence_quote`, `semantic_status == "verified"`, exact `bib_key`-bound `(source_pdf_sha256, physical_page)` — `RC-01`), strict `AD-01` `ARCHIVE_ONLY` (0 `FATAL` across ALL categories of Contours 0–2), per-page `page_visual_checks[]`, **complete** `rounds/r{r}/snapshot/` artifact verification + 100% `prior_finding_resolutions[]` across ALL executed Contours 1, 2, AND 3 (`RG-04`), append-only `checkpoint_*.json` + single-write `round_receipt.json` + `decisions/d01..d{NN}.json` (`RC-11`, `RG-09`), and §5.6 `AW-01` matrix!
- **Tests & Completion Criteria:**
  - `engine/tests/test_pc_runner.py` (`F8-contract` offline argv/mount tests for drafter + PC, truncated-output rejection, OAuth redaction, scientific prompt framing).
  - `internal/cli/trust_test.go`: fresh install + existing 5-key upgrade preservation + signed PC envelope verification against preserved policy.
  - `internal/pipeline/v3_test.go`: isolated single-invariant negative controls with coherent positive siblings for `N1`, `N2a/b`, `N3a..k` (omitted lemma, omitted custom `def`, `\newtheorem{observation}{Lemma}`, `\newenvironment{modeldefinition}`, unlabeled/starred theorem, `vacuous_fatal`, empty witness, right-paper unsupported `claimed_fact`, cross-source page substitution, post-review `source_extracts.md` swap, swapped `statement_audit.json`), `N4` (`AW-01` full matrix positive & negative, stale cross-round replay, repeated-label valid rebuttal), `N5a/b/c`, `N6a..d`, `N7a/b`, `N8a/b`, `AD-01` (every Contour 2 fatal category tested independently), `RG-04` (deleted individual file from `r1/snapshot/`, omitted prior C2 or C3 finding despite valid `tex_diff_sha256`), `RC-04`, live `v1` rejected / archival `v1` accepted.
  - `make verify-ci` PASS inside `df3-l1-sandbox:local`.

---

## Ticket `V3-T04` — Clickable Proof DAG Explorer Upgrade (`draft.html` Stage 6 + `index.html` Stage 7 Overlay)

- **Depends on:** `V3-T01` (runs in parallel with `V3-T02` and `V3-T03`)
- **AllowedPaths:**
  - `internal/explorer/`
- **Scope:**
  1. Implement `GenerateRun(runDir, out, statementAuditPath string) (string, error)` alongside backward-compatible `Generate(dir, out, showcase)`: empty `statementAuditPath` builds Stage 6 `draft.html` (`audit_status: "pending_pc"`); explicit `07_referee/rounds/r{final}/statement_audit.json` builds Stage 7 `index.html` (`audit_status: "audited"`, embeds `statement_audit_sha256` + per-declaration & citation-semantics badges).
  2. Upgrade `page.html`, `style.css`, and `explore.js` to render the interactive layered SVG Proof DAG (`LaTeX <-> Lean` bidirectional claim switcher, click-to-inspect source + `file:line_start-line_end`, `statement_audit.json` badges, zero external CDN, strict XSS escaping).
- **Tests & Completion Criteria:**
  - `internal/explorer/dag_test.go`: verifies Stage 6 (`draft.html`) and Stage 7 (`index.html`) on an initially empty paper dir AND a two-round run with differing `r1`/`r2` `statement_audit.json` files (proving `index.html` reflects `r2`), zero external URLs, XSS escaping.
  - `make verify-ci` PASS inside `df3-l1-sandbox:local`.

---

## Ticket `V3-T05` — Active Sequential Orchestrator (`paper-run`), `paper-override-sign`, `explore --run-dir` & Diagnostics

- **Depends on:** `V3-T01`, `V3-T02`, `V3-T03`, `V3-T04`
- **AllowedPaths:**
  - `internal/pipeline/paper_state.go`
  - `internal/pipeline/paper_prompts.go`
  - `internal/pipeline/paper_runner.go`
  - `internal/pipeline/paper_orchestrator.go`
  - `internal/pipeline/paper_orchestrator_test.go`
  - `internal/cli/paper.go`
  - `internal/cli/paper_test.go`
  - `internal/cli/tools.go`
  - `internal/cli/cli.go`
  - `internal/cli/cli_test.go`
- **Scope:**
  1. Implement `paper_state.go` (atomic `06_paper/paper_state.json`, `O_CREATE|O_EXCL|O_NOFOLLOW` lockfile, crash-safe resume from durable signed `rounds/`, `checkpoints`, and `decisions/`).
  2. Implement `paper_prompts.go` & `paper_runner.go`: role-specific scientific prompts and `ar-pc-runner.py` (`--role drafter|router|formalist|a_star|editor`) / `hc-space "Autoresearcher"` dispatch with clean tab retirement; mock runner ONLY via unexported Go test hook (`paperRunForTest`, NO live CLI `--runner-cmd`).
  3. Implement `paper_orchestrator.go`: complete sequential `0 → 1 → 2 → 3` state machine implementing EVERY row of the §5.5 transition & exhaustion table (`RG-09`), complete `rounds/r{r}/snapshot/` preservation (`RG-04`), sealed `build_meta` + `draft.html` before waivable C0 pause (`RC-11`), append-only `checkpoint_{01..kk}.json` + single-write `round_receipt.json` + `decisions/d01..d{NN}.json`, verified `rebuttal_delta.json` (`tex_diff_sha256`), Stage 6 independent `pipeline.Check(..., ThroughStage: 6)`, verified promotion + `explorer.GenerateRun(..., r{final}/statement_audit.json)`, and final `pipeline.Check(..., ThroughStage: 7)`.
  4. Wire CLI subcommands in `internal/cli/{paper,cli,tools}.go`: `paper-run`, `paper-override-sign` (enforcing §5.6 matrix at sign time), `proof-profile`, `bib-verify`, `pdf-lint`, and `explore --run-dir <dir> --out <path>` alongside legacy `--dir/--out/--showcase`.
- **Tests & Completion Criteria:**
  - Integrated offline battery in `paper_orchestrator_test.go` + `cli/{paper,cli}_test.go` covering `F1..F7`, `F8-contract`, `F9..F18`:
    - Exact sequential dispatch trace (`0 -> 1 -> 2 -> 3`, Contour 1 fail skips 2 & 3, Contour 2 `ARCHIVE_ONLY` skips 3)
    - Happy path `R1 -> READY_FOR_ARXIV` (exit 0)
    - Ordinary rebuttal `R1 (C1/C2/C3 REVISE) -> R2 (READY_FOR_ARXIV)` with repeated theorem label, differing `r1`/`r2` `statement_audit.json`, complete `r1/snapshot/`, verified `tex_diff_sha256`, and 100% `prior_finding_resolutions[]` (`RG-09`, `RG-04`, `RC-12`, `RC-13`)
    - Repeated `REVISE` through exhaustion (`R1 -> R2 -> R3 -> FATAL_REJECT`, exit 3) + restart between rebuttal rounds (`RG-09`)
    - One-time `DOWNGRADE_MODE` -> `R2 READY_FOR_ARXIV`; second `DOWNGRADE_MODE` -> `FATAL_REJECT` (exit 3)
    - Early nonwaivable Contour 0 exhaustion -> `FATAL_REJECT` (`rejected_at_contour: 0`, 0 PC calls, exit 3)
    - **Dual continuation in one round starting from an initially empty `06_paper/` (`RC-11`):** attempt 3 `C0_CHKTEX_WARN` seals `draft.html`+`build_meta`+`snapshot/` -> `checkpoint_01` + `d01.json` -> `c0_waiver.json (ADVANCE_TO_PC)` -> `checkpoint_02` -> C1 pass -> C2 `significance` `FATAL` -> `checkpoint_04` + `d02.json` -> `c2_waiver.json (ADVANCE_TO_CONTOUR3)` -> `checkpoint_05` -> C3 `APPROVE` -> single-write `round_receipt.json` + `d03.json (READY_FOR_ARXIV)`, proving EVERY prior `checkpoint`/`d01`/`d02` is preserved untouched, verified by `pipeline-check` AND clean restart!
    - Crash recovery before & after each irreversible transition, `--stop-after-draft` pause & resume, `explore --run-dir` & legacy `--dir/--out`, `paper-override-sign` positive & negative matrix tests.
  - `make verify-ci` PASS inside `df3-l1-sandbox:local`.

---

## Ticket `V3-T06` — Host Tooling (`chktex`), `F8-live` Real `bwrap` Canaries, Docs (`PIPELINE_V030.md`), `D-118` Fresh Live `BSU T-1`, & Final `0.3.0` Stamp

- **Depends on:** `V3-T05`
- **AllowedPaths:**
  - `VERSION`
  - `pyproject.toml`
  - `internal/version/`
  - `Makefile`
  - `docs/PIPELINE_V030.md`
  - `AGENTS.md`
  - `internal/paper/live_host_test.go`
- **Scope:**
  1. Install/verify `chktex` on `cloud-worker`, run upgrade-safe `trust-init` installing `ar-pc-runner.py` (`0600`) while preserving all 5 existing `.ed25519` keys, and register `engine/tests/test_pc_runner.py` in `Makefile` `CI_PYTEST_STDLIB_TESTS`.
  2. Add `//go:build host_lean` host test suite `internal/paper/live_host_test.go` implementing **`F8-live` real OS `bwrap` canary denial tests** across ALL 4 actors (Drafter/Rebutter, Contour 0 `pdflatex`, Contour 0 table producer replay, PC Reviewers) + real `pdflatex`/`chktex`/`pdfimages`/`pdftotext`/`pdftoppm` fixtures.
  3. Write `docs/PIPELINE_V030.md` and update `AGENTS.md` pointer.
  4. **Execute Full `D-118` Live Acceptance on `0.3.0.dev0` BEFORE Final Stamp:**
     - `novelty-doctor --domain all` → **`19/19 READY`**.
     - Fresh live `BSU T-1` copy (leaving `~/worktrees/ar-phase-b-pilot/runs/2026-12-bsu-t1-noisy-adr` untouched): materialize canonical `ar.candidate.v2` manifest → unmodified live `novelty-check` (exact 12 `bsu-control` sources) → `falsify-run` → `admit` → `proof-run` → `pipeline-check --through-stage 5 PASS` → live 3-family `paper-run --venue-profile math-optimization` (tables checked against compiled `builtin_go` oracle `bsu-t1-noisy-adr`!) → `pipeline-check --through-stage 7 PASS` + Chromium Proof DAG check (0 console errors, 0 network requests) + visual inspection of all rendered pages.
     - Execute ALL isolated single-invariant negative controls `N1`, `N2a/b`, `N3a..k`, `N4a..c` (coherent positive override & dual same-round waiver in isolated `trust-init` env starting from empty `06_paper/`), `N5a/b/c`, `N6a..d`, `N7a/b`, `N8a/b` asserting exact `failed_stage` & reason!
  5. **Final `0.3.0` Stamp & Final-Binary Re-Verification:**
     - Update `VERSION`, `pyproject.toml`, `internal/version/` from `0.3.0.dev0` → `0.3.0`.
     - Rebuild static `CGO_ENABLED=0` `bin/autoresearcher` and re-run `make verify-ci`, `make verify-v5`, `make verify-public-hygiene`, and final `0.3.0` binary `pipeline-check --through-stage 7` on the accepted live `BSU T-1` bundle (recording exact final binary SHA-256). Stop at Hard Red Stop before tag `v0.3.0` / `git push`.
