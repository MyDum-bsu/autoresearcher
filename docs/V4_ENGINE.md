# Running a v4 research card locally

The Board assigns the card; the graph records one run in the card's worktree. It does not assign work, update the Board, start cloud sessions, publish a study pack, or attest results. The installed example is an **OPR-02 replay** of specified claims, not a theorem prover for arbitrary submissions.

## Reproduce the example

On Linux, use the project Python environment, GNU `timeout`, the pinned Lean toolchain and a populated local Mathlib cache. Start from a clean checkout. Choose a fresh `run_id` for a new execution, not to reset a stopped card's budget.

```sh
export TMPDIR="$HOME/.local/state/autoresearcher/tmp"; mkdir -p "$TMPDIR"
sha=$(git rev-parse HEAD)
.venv/bin/python -B -m engine.workflow_graph --run-id opr02-review --sha "$sha" --preflight
.venv/bin/python -B -m engine.workflow_graph --run-id opr02-review --sha "$sha"
# After interruption, same SHA, ID, recipe, claim and budget:
.venv/bin/python -B -m engine.workflow_graph --run-id opr02-review --sha "$sha" --resume
```

`intake → literature_pin → falsify_first → conjecture_refine → lean_proof → cross_family_audit → study_guide → ready_for_attestation`. The default recipe checks the checkout identity, the literature catalogue, 14 historical controls and T1–T7 in both interpreter modes, then the 55 named theorem dependencies. At refinement it writes the exact `<refuted_priors>` block and looks up the claim. For a negative control, use a different run ID and `--claim-key c83f2a6/156`: the run terminates `refuted` before proof. Exact IDs, aliases and normalized verbatim refuted statements are recognized; identifying arbitrarily rephrased or more narrowly qualified lemmas still requires mathematical review.

**Expected offline stop:** exit 2 at `cross_family_audit`. No independent receipt is bundled. Do not repeatedly resume a hold: each attempt has a cost, including one round. A trusted Board controller can provide `build_replay(..., audit_handler=...)`. Only *after authenticating* its offline L1 pass and cross-family L2 acceptance should it return `Outcome(Decision.ADVANCE, reason, AuditReceipt(...))`. The engine checks both candidate SHAs, distinct receipt digests and distinct families; strings and hashes alone do **not** authenticate a reviewer. A pure local run has no `--accept` bypass. `ready_for_attestation` is a handoff, not an attestation. Other terminal states: `refuted` (evidence), `descoped` (reason), `budget_stopped` (resource). A missing executable, failed test or timeout is never a mathematical refutation.

## Guarantees and limits

- `StageSpec` declares the stage, per-attempt deadline, expected number of rounds, call ceiling and token/CU/compaction allowances. Before any stage starts, `BudgetSpec.preflight` checks the ordered plan, sums allowances and deadlines over estimated rounds, and rejects excess. Runtime limits still apply when estimates prove optimistic. A model round, tool launch and compaction are distinct units. The shipped recipe uses zero tokens, zero compactions and zero CU.
- An attempt durably prepays tokens, CU and compactions; even a crash cannot refund them. Each `Attempt.run` debits its declared maximum against that allowance and persists the call reservation **before** process launch. All attempts, including holds/retries, count toward the per-stage hard cap of four; the entire run has at most six reserved compactions. A trusted provider adapter must pass and enforce real provider-side caps. The engine does not inspect arbitrary programs' billing or interpret any command as permission to buy compute.
- The POSIX main-thread stage timer and monotonic subprocess deadline share the remaining wall allowance. Elapsed time between launches counts on resume. The command guard uses argv, separate process groups, a GNU timeout backstop, a pipe-drain deadline and an 8 MiB output ceiling. It kills local descendants in that group; it is **not** a sandbox for daemonizing code, a remote job cancellation protocol, or a hard real-time guarantee against OS failure. Do not put remote/daemonized work behind this local adapter.
- `~/.local/state/autoresearcher/runs/<run_id>/checkpoint.json` contains the plan, candidate SHA, per-stage rounds, cumulative ledger, command statuses and stdout/stderr SHA-256 digests, plus the transition history. Single-writer `flock`, same-directory temporary files, `fsync`, atomic rename and checksum protect the last complete checkpoint. A crash may leave a reservation with unknown outcome. Resume reruns *only* a declared replay-safe stage with a fresh charged round; ambiguous non-idempotent work stops for reconciliation. A checksum detects corruption, not deliberate same-user modification.

## Adding a domain or exporting the guide

`engine/domain_spec.py` defines the adapter boundary. A new plugin declares problem families, runs pinned checkers only through the supplied runner, exposes sourced witnesses, and renders study material. Register the adapter with `get_plugin` and write a recipe with named stage handlers and an explicit plan. The RLVR and discrete-search adapters are **contracts only**; their missing verification methods raise rather than succeed. No solver result or external dataset is simulated.

`engine.graveyard_memory.GraveyardMemory` reads versioned JSON, not model recollection: `lookup('O8')` retrieves a witness; `frontier_graph()` resolves typed links; `to_json()` serializes the index. Positive probes and open children are not refuted priors. Export existing OPR-02 study material independently of the audit hold, without changing scientific status:

```sh
.venv/bin/python -B -m engine.study_guide_exporter --guides-root learn/guides
.venv/bin/python -B -m learn.build_pack opr-02 --guides-root learn/guides
```

This validates the four-file local import contract. It does not write a LearnHarness profile, upload the private corpus, or contact a server.
