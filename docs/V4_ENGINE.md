# Running the Autoresearcher v4 Engine

The Board assigns the card; `engine/workflow_graph.py` records one bounded, resumable run in the card's worktree. It does not assign work, update the Board, start cloud sessions, publish a study pack, or attest results. Only the human owner may set `attested`.

Two execution modes share the same single-writer durable kernel:

1. **Offline deterministic replay (`--mode replay`, default):** replays the pinned OPR-02 controls, literature checks, `<refuted_priors>` lookup, and Lean 4 axiom verification with zero LLM tokens and zero network egress.
2. **Live autonomous discovery (`--mode live`):** runs pluggable autonomous discovery stages driven by `openai/gpt-6.2-astra` (`high`) and `google/gemini-4-neon` (`high`/`xhigh`), with `anthropic/claude-opus-5.5` (`high`) reserved strictly as the 3rd independent family referee in `live_3family` cross-family audits (D-76). Deprecated `gemini-4-carbon` and forbidden `zcode` are rejected fail-closed before any subprocess or API call.

## Mode 1: Offline OPR-02 Replay

On Linux, use the project Python environment, GNU `timeout`, the pinned Lean toolchain, and a populated local Mathlib cache. Start from a clean checkout. Choose a fresh `--run-id` for a new execution, not to reset a stopped card's budget.

```sh
export TMPDIR="$HOME/.local/state/autoresearcher/tmp"; mkdir -p "$TMPDIR"
sha=$(git rev-parse HEAD)
python3 -B -m engine.workflow_graph --mode replay --run-id opr02-review --sha "$sha" --preflight
python3 -B -m engine.workflow_graph --mode replay --run-id opr02-review --sha "$sha"
# After interruption, same SHA, ID, mode, recipe, claim and budget:
python3 -B -m engine.workflow_graph --mode replay --run-id opr02-review --sha "$sha" --resume
```

`intake → literature_pin → falsify_first → conjecture_refine → lean_proof → cross_family_audit → study_guide → ready_for_attestation`. The replay recipe checks the checkout identity, the literature catalog, 14 historical controls and T1–T7 in both `-B` and `-B -O`, then the 55 named theorem dependencies. At refinement it writes the exact `<refuted_priors>` block and looks up the claim. For a negative control, use a different run ID and `--claim-key c83f2a6/156`: the run terminates `refuted` before proof.

**Expected offline stop:** exit 2 at `cross_family_audit`. No independent receipt is bundled, and there is no `--accept` bypass. A trusted controller can pass `build_replay(..., audit_handler=...)` only after authenticating its offline L1 pass and cross-family L2 acceptance.

## Mode 2: Live Autonomous Discovery (Astra + Neon + 3-Family Referee)

Live discovery wires modular dependency-injected provider runners (`engine/live_adapters.py`) into the resumable v4 workflow graph (`build_autonomous_discovery`):

| Provider / Adapter | Model & Reasoning | Transport | Authorized Roles (D-76) |
| --- | --- | --- | --- |
| `PiAstraAdapter` (`openai`) | `gpt-6.2-astra` (`high`) | `pi` CLI (`--print --no-session --no-tools`) | `conjecture_propose`, `conjecture_refine`, `lean_proof_synthesis`, `benchmark_synthesis`, `live_3family_referee` |
| `NeonAdapter` (`google`) | `gemini-4-neon` (`high` / `xhigh`) | `agy` CLI (`--print --effort`) or Gemini API (`google_search`) | `literature_novelty_check`, `formalist_audit`, `lean_latex_parity`, `live_3family_referee` (+ VLM PDF audit) |
| `OpusArbiterAdapter` (`anthropic`) | `claude-opus-5.5` (`high`) | Anthropic API | **Strictly** 3rd independent referee/arbiter (`third_family_referee=True`) inside `live_3family` audits only |

Preflight and launch examples:

```sh
sha=$(git rev-parse HEAD)
python3 -B -m engine.workflow_graph --mode live --run-id disc-run-01 --sha "$sha" \
  --claim-key conj-d40-prefix-exact --neon-backend agy --neon-effort high --preflight
python3 -B -m engine.workflow_graph --mode live --run-id disc-run-01 --sha "$sha" \
  --claim-key conj-d40-prefix-exact --dossier path/to/dossier --neon-backend gemini_api
# Resume after interruption without losing budget accounting or runtime graveyard state:
python3 -B -m engine.workflow_graph --mode live --run-id disc-run-01 --sha "$sha" \
  --claim-key conj-d40-prefix-exact --dossier path/to/dossier --neon-backend gemini_api --resume
```

### Autonomous Stage Pipeline

1. **`intake`**: validates clean candidate checkout matching `--sha` and records mode metadata.
2. **`literature_pin`**: screens novelty against the 7 mandatory classic/modern anchors — Ben-Tal (2006), Goulart-Kerrigan-Maciejowski (2006), Bertsimas-Goyal (2012), Iancu-Sharma-Sviridenko (2013), Georghiou-Wiesemann-Kuhn (2015), Georghiou-Tsoukalas-Wiesemann (2020/2026), and Thoma-Walther-Schiffer (2024) — plus Atlas `lean_proved` entries and live `gemini-4-neon` grounded search (`tools=[{"google_search": {}}]`). Already-known results terminate early as `descoped` with zero falsification or proof budget spent.
3. **`falsify_first` (`conjecture_propose` + adversarial falsification)**:
   - Proposes a parametric, high-dimensional (`d >= 20`) conjecture via `PiAstraAdapter` with fresh `<refuted_priors>` injected.
   - Immediately screens the **proposed conjecture statement and assumptions** against `GraveyardMemory`, the 7 mandatory literature anchors + Atlas + live `gemini-4-neon` grounded search (`candidate-literature-pin.json`, descoping already-known results before any falsification or proof budget is spent), the executable `GraveyardBank` trap rules, and `engine/anti_toy_gate.py` (rejecting low-dimensional toy scalability claims as `descoped`).
   - Runs exact-rational (`fractions.Fraction`) / LP adversarial falsification and the T1–T7 battery **before** spending any Lean proof budget:
     - Explicit LP formulations (`vertices`, `c_y`, `A_y`/`b`/`B_v` or `constraints_per_vertex`) are independently solved via Two-Phase Bland Simplex (`verification.oracles.exact_lp.solve_exact_lp`) for both worst-case adaptive `V_ARO` and full-matrix affine `V_ADR`, never trusting LLM-supplied cost numbers.
     - Refutation requires a strict worst-case gap (`V_ADR > V_ARO`, or ADR LP infeasibility under finite `V_ARO`); positive per-vertex slack at a non-binding vertex does not refute worst-case equality, and mathematically inconsistent inputs (`V_ADR < V_ARO`) fail closed with `ValueError`.
     - Surviving LP specs still replay the mandatory Graveyard + T1–T7 battery before advancing.
   - Any verified counterexample is atomically persisted into `GraveyardMemory` (`graveyard_runtime.json`, immediately entering `<refuted_priors>` across retries and `--resume` runs), and the run terminates `refuted`.
4. **`conjecture_refine`**: writes `refuted-priors.xml`, re-verifies against `GraveyardMemory`, and runs hostile mathematical formalist pre-check via `NeonAdapter`.
5. **`lean_proof` (`lean_prover_loop`)**: bounded iterative Lean 4 proof synthesis (hard cap: max 4 rounds per stage, max 6 compactions per run) synthesizing proofs via `PiAstraAdapter`, kernel-compiling the synthesized source in an isolated run-local scratch module (`engine/lean_verifier.py`: `lake build` for project dependencies + `lean --root=<stage_dir> -o <module>.olean`), running module-local kernel `collectAxioms` verification strictly on declarations defined inside the synthesized module (including `lean_target_decl` when specified) followed by `scripts/verify_lean_axioms.sh`, and checking Lean-vs-LaTeX parity via `NeonAdapter`. `audit_lean_proof_artifacts` fails closed on any active `sorry`, `admit`, `sorryAx`, custom `axiom` declaration, nonstandard axiom outside `{propext, Classical.choice, Quot.sound}` (including `native_decide` / `Lean.ofReduceBool` / `Lean.trustCompiler`), non-measurable `Classical.choose` / `Classical.epsilon` gap, missing target declaration receipt, or compile/axiom nonzero exit (comments and string literals stripped first).
6. **`cross_family_audit`**: bridges directly to `engine/referee_panel.py` (`RefereePanel.review(..., mode="live_3family")`) using `NeonAdapter` (with `grounded_search=True` + VLM PDF audit), `PiAstraAdapter`, and `OpusArbiterAdapter` (`third_family_referee=True`). Only after authenticating both an exact-SHA offline L1 receipt and a `live_3family` `ACCEPT` with verified HMAC transport receipts does it emit an `AuditReceipt` binding `l1_candidate_sha == l2_candidate_sha == sha`, distinct 64-hex `l1_receipt_sha256 != l2_receipt_sha256`, and strictly disjoint `author_family` vs `reviewer_family`. Missing L1 receipts, missing 3rd-family Opus, `REJECT`, or `NEEDS_LIVE_REFEREE` hold fail-closed at `cross_family_audit`.
7. **`study_guide` → `ready_for_attestation`**: exports local study notes (`study.md`) without setting `attested`.

## Budget, Isolation & Durability Invariants

- **Preflight & Prepaid Ledger:** `StageSpec` declares per-attempt timeout, call ceiling, token/CU/compaction reservations, and `replay_safe` flag. `BudgetSpec.preflight` validates the full ordered plan before any directory creation or external call. Every attempt durably prepays tokens, compactions, cloud CU, and calls into `checkpoint.json` **before** launching a subprocess or provider adapter; a crash never refunds spent budget. Hard ceilings: at most 4 rounds per stage and at most 6 compactions across the entire run.
- **Process-Group Isolation & Byte Ceilings:** Both `run_bounded_command` and `engine.live_adapters.run_isolated_subprocess` execute shell-free argv vectors in a dedicated POSIX session (`start_new_session=True`), guarded by a GNU `timeout --signal=KILL` watchdog, a monotonic `selectors` pipe-drain deadline, an 8 MiB (or stricter request-configured) combined stdout/stderr byte ceiling, and `os.killpg(..., SIGKILL)` teardown on timeout, output-limit breach, or exit.
- **Zero Secret Leakage:** `redact_secrets`, `sanitize_argv_for_log`, and `sanitize_checkpoint_data` scrub API keys, bearer tokens, private keys, basic-auth URLs, secret CLI flags, and active credential environment variables before persisting `checkpoint.json`, command logs, error messages, or runtime `GraveyardMemory` witnesses.
- **Single-Writer Durability:** `~/.local/state/autoresearcher/runs/<run_id>/checkpoint.json` is protected by non-blocking `flock` (`writer.lock`), same-directory temporary files, `fsync`, atomic `os.replace`, directory `fsync`, and a SHA-256 payload checksum. On `--resume`, SHA, plan, recipe, and budget must match identically; interrupted non-replay-safe stages (such as `cross_family_audit`) transition to `descoped` for manual reconciliation rather than blindly double-charging external API calls.

## Adding a Domain or Exporting the Study Guide

`engine/domain_spec.py` defines the domain adapter boundary (`get_plugin`). `engine.graveyard_memory.GraveyardMemory` reads versioned JSON snapshots and optionally loads/persists runtime counterexamples via `runtime_path=...` (`record_counterexample(...)`, `lookup(...)`, `match_prior(...)`, `frontier_graph()`, `refuted_priors()`). Export existing OPR-02 study material independently of the audit hold without changing scientific status:

```sh
python3 -B -m engine.study_guide_exporter --guides-root learn/guides
python3 -B -m learn.build_pack opr-02 --guides-root learn/guides
```

This validates the four-file local import contract without writing a LearnHarness profile, uploading a private corpus, or contacting a server.
