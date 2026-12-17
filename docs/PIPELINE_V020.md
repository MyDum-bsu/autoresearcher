# Seven-stage Lean pipeline · v0.2

Run from the checkout. Set `R` to `runs/<id>`, `T` to an absolute trust directory and `DB` to a SQLite ledger outside the run. Stop on nonzero exit.

## Trust and registry health

```sh
autoresearcher trust-init --dir "$T"
P="$T/clearance-policy.json"
# Provision credentials.env separately before probing.
autoresearcher novelty-doctor --clearance-policy "$P" --credentials-env "$T/credentials.env" --domain all --json
```

`trust-init` installs runners, policy and five independent Ed25519 keys (`--force` rotates them). Keep `T` outside the checkout (`0700`); keys, policy and `credentials.env` must be owner-only (`0600`), not symlinks. Put `OPENALEX_API_KEY`, `GITHUB_READONLY_TOKEN`, `SEMANTIC_SCHOLAR_API_KEY` and `ALPHAXIV_TOKEN` in the dotenv file, not the environment.

`ar.doctor.v1` reports health, not clearance. `READY` (`0`) requires valid policy, four credentials and 19/19 live probes covered. `BLOCKED` or `DEGRADED` exits `2`. `--offline` never returns `READY` (`OFFLINE_CONFIG_ONLY`: `0` if valid, otherwise `2`).

| Production canary | New sources in `--domain all` (deduplicated) |
|---|---|
| `optimization` (14) | `openalex_works`, `openalex_arxiv`, `openalex_citations`, `crossref_works`, `semantic_scholar`, `arxiv_rss`, `arxiv_api`, `zbmath_open`, `optimization_online`, `openreview_v2`, `hal_api`, `github_issues`, `github_code`, `alphaxiv_mcp` |
| `bsu-control` (+1) | `mathnet_ru` |
| `conjectures-graphs` (+4) | `erdos_problems_yaml`, `mathoverflow_api`, `zenodo_api`, `loogle_mathlib4` |
| `general-math` (+0) | All its sources are already covered. |

## Handoffs under `runs/<id>/`

| Stage | Required evidence |
|---|---|
| 1 · `01_intake` | `problem.json` (`ar.run.problem.v1`): goal, challenge SHA-256, families, `budget_cap`. Include `source_extracts.md` and frozen `Challenge.lean`. |
| 2 · `02_novelty` | `novelty-clearance.json`: matching manifest, local duplicate check, signed sweep and independent L3 vote (`NO_PRIOR_ART_FOUND`). |
| 3 · `03_falsify` | Replay Graveyard, T1–T7 and `falsify.py` under `-B` and `-B -O` (≥10 distinct nonce-dependent rational samples, negative control). `falsify-run` signs `falsification_receipt.json` (`ar.falsify.receipt.v1`); `admit` writes `admission_scorecard.json` (`ar.admission.v1`). |
| 4 · `04_proof` | `proof-run` rechecks live admission, monitors `Solution/`, writes `guard_state.json` and `run_meta.json`. Only `proved` advances. |
| 5 · `05_verify` | `proof-run` saves `audit-receipt.json` (`ar-v6.audit.v1`): `verified`, `bwrap-unshare-net`, comparator and leanchecker pass, zero `sorry`, standard axioms, hashes for every solution `.lean` file. |
| 6 · `06_paper` | `claim_map.json` (`ar.claim_map.v1`): TeX labels, Lean declarations including target, audit hash. `build_meta.json` (`ar.paper_build.v1`): hashes of `paper.tex`, `paper.pdf`, `explorer/index.html`; one `tab:` label and replayable `table_checks` entry per table. |
| 7 · `07_referee` | `formalist_audit.json` + `FORMALIST_AUDIT.md` (`APPROVE`); `siam_referee_audit.json` + `REFEREE_AUDIT.md` (`READY_FOR_ARXIV` or `APPROVED_FOR_ARCHIVE`). Separate sessions outside the prover family, same artifact hashes, one matching `Verdict:` line per report. `DEFENSE_RU.md` ≥200 trimmed bytes. |

## Commands and stop conditions

Example for an `openai` prover: prepare directories 1–3, intake and `falsify.py`. Set `DOMAIN` to `domain_profile` and `M` to the `ar.candidate.v2` file matching [Problem.ToCandidateManifest](../internal/admission/problem.go), **not** `problem.json`. `--out` requires a new file.

```sh
autoresearcher novelty-check --manifest "$M" --domain "$DOMAIN" --challenge "$R/01_intake/Challenge.lean" \
  --clearance-policy "$P" --credentials-env "$T/credentials.env" --sweep-key "$T/keys/sweep.ed25519" \
  --prover-family openai --redteam-family google --redteam-key "$T/keys/redteam-google.ed25519" \
  --redteam-runner "$T/runners/redteam-google" --out "$R/02_novelty/novelty-clearance.json"
autoresearcher falsify-run --run-dir "$R" --clearance-policy "$P" --sweep-key "$T/keys/sweep.ed25519" --timeout-sec 180 --json
autoresearcher admit --run-dir "$R" --clearance-policy "$P" --json
autoresearcher proof-run --run-dir "$R" --clearance-policy "$P" --telemetry-db "$DB" --lean-root verification/lean --poll-interval 15s --json
# After preparing the paper and collecting both reviews:
autoresearcher pipeline-check --run-dir "$R" --clearance-policy "$P" --through-stage 7 --json
```

`admit` requires integrity, novelty clearance and signed falsification. It scores impact, Mathlib readiness, publication fit and scoop safety (0–10 each). `HOLD`/`REJECT` exit `2`; positive verdicts return a launch command (`0`).

| Mode | Admission | Wall / waves / consecutive stalls | Guard stop |
|---|---|---|---|
| `STANDARD` | `ADMIT`: each ≥6, sum ≥30/40 | ≤240 min / ≤8 / ≤2 | `budget_exhausted` |
| `BOUNDED_MOONSHOT` | `ADMIT_BOUNDED_MOONSHOT`: impact ≥8; `require_barrier_artifact_on_stop=true` | ≤90 min / ≤3 / exactly 1 | `barrier_documented` + `04_proof/BARRIER_REPORT.md` |

`proof-run` counts confirmed waves, not polls. After baseline, a wave stalls unless the best `sorry` count drops. Verified proof: `0`; failure before a limit: `2`; `PROOF_GUARD_STOP`: `3` (check through stage 4 only). Reserve `--worker-cmd` for tests.

`pipeline-check --through-stage N` validates stages 1–N (N = 1–7, default 7; `PASS` = `0`, `FAIL` = `2`). Live mode enforces expiry and recomputes admission; stage 4 requires a positive verdict. Read-only `--archive-manifest FILE` requires an owner-signed `ArchiveManifest` v3 binding `(challenge_sha256, target_decl)` at stage 2. It waives only present-day expiry and never authorizes compute or publication.

**Observer.** Configure `ar-observer` with `--db-root` and `--db` for the same ledger. Each confirmed wave logs `lemma_events.source="proof_guard"`, not verifier evidence (`source="verifier"`). Paper-04 `lean/specs.sha256` pins for `lakefile.toml`, `lakefile.lean`, `lake-manifest.json` and `lean-toolchain` are hash-checked but excluded from the Lean source graph.
