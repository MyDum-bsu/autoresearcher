# Operating the single-card discovery worker

`dfc` assigns one scoped question per isolated worktree and records the assignment in `book.db`. The dispatcher can run continuously; **each lease is finite**. The worker neither polls a second queue nor creates tickets when a lease expires. No service is installed by this repository. Nothing here publishes a paper, pushes a guide, spends cloud CU or sets `attested`.

## Inspect before dispatch

From the checkout, using the project Python environment:

```sh
python3 -B scripts/run_autonomous_discovery.py --dry-run
python3 -B scripts/run_autonomous_discovery.py --offline-smoke --run-id local-frontier
python3 -B scripts/run_autonomous_discovery.py --offline-smoke --run-id local-frontier --resume
```

Dry-run prints the live plan and ceilings without opening a checkpoint or contacting a provider. Smoke replays all 108 ring certificates and screens a registered refuted conjecture through the offline graph. Its expected stop is `refuted`, with zero provider tokens and compactions. A missing or changed witness is a failure. Non-Git source archives can replay the control: the 64-digit offline identity is an input digest, **not** a candidate commit. For the public paper run `python3 -B papers/paper_s1_envelope_and_support/build_figures_and_tables.py`; TeX inputs always rebuild and the PDF rebuilds if `pdflatex` is installed.

## Live lease (opt-in)

Use an isolated worker account/container with the assigned clean Git checkout, a local pinned Lean/Mathlib cache, persistent private state, GNU timeout, and subscription-authenticated `pi` and `agy`. Put the pinned `lake` on `PATH`. Isolate synthesized code from private corpora, billing credentials, the host socket and other worktrees. Do not expose paid API credentials. Set `RUN_ID`, `SHA`, `CLAIM` from the trusted assignment and `CANON` to the read-only operator model canon. No checkout-supplied model routing or fallback is used. Inspect `agy models` and `pi --list-models gpt-6.3-astra` on the target before launch. This two-provider recipe is for ordinary research only; do not use it for tasks subject to the [D-88 exclusion](../AGENTS.md#routing-and-authority).

```sh
python3 -B scripts/run_autonomous_discovery.py --live --run-id "$RUN_ID" \
  --sha "$SHA" --claim-key "$CLAIM" --model-canon "$CANON" \
  --max-tokens 32000 --max-calls 32 --max-compactions 6
```

Only `gpt-6.3-astra:high` (proposal/proof) and `gemini-4-neon:high` (literature/formalist/parity) are instantiated. The latter uses the high-effort subscription seat, sandboxed plan mode. The [discovery graph](../engine/workflow_graph.py) performs literature screening, exact falsification before proof, bounded proof iterations and kernel checks. Its independent audit cannot be replaced by the author's two seats. The expected positive stop is a hold at `cross_family_audit`: send the candidate to the trusted offline L1 and independent review controller. An unavailable seat, inconclusive proof or missing receipt is never an acceptance.

## Unattended operation and recovery

For a **resident worker**, connect the trusted dispatcher's private pipe to `python3 -B scripts/run_autonomous_discovery.py --live --serve --model-canon "$CANON"`. It sleeps on input between assignments and processes one newline-delimited JSON object (up to 4096 bytes) at a time. Each object has exactly `run_id` (stable card ID), `sha` (full assigned commit), `claim_key` (the scoped question) and `resume` (boolean). There is no socket listener, prompt, local queue, or worktree path field. Do not expose this spending authority as a public endpoint. The controller must bind the pipe to the assigned slot and finish or park its card before reassigning the slot. Never mint a new ID to renew an exhausted card.

A fresh child checks the assignment against the slot's checkout and uses the existing ledger on resume. Standard output is one JSON receipt per dispatch with `run_id`, `sha` and `exit_code`; operator logs use standard error. The service remains idle after a held lease, terminates on EOF and refuses malformed frames. Reconnect the trusted dispatcher after a service restart. For an offline transport rehearsal use `--offline-smoke --serve`, omitting `claim_key` from each frame. No live integration is enabled by these examples.

Alternatively, run the worker once per `dfc` assignment. For example, the launch body of a supervised single-assignment service can use:

```bash
set -eu
# RUN_ID is the trusted, stable receipt ID of this assignment.
checkpoint="$HOME/.local/state/autoresearcher/runs/$RUN_ID/checkpoint.json"
resume=()
if test -f "$checkpoint"; then resume=(--resume); fi
exec python3 -B scripts/run_autonomous_discovery.py --live --run-id "$RUN_ID" \
  --sha "$SHA" --claim-key "$CLAIM" --model-canon "$CANON" "${resume[@]}"
```

Use `Restart=on-abnormal` for process crashes, not `Restart=always`. Normal exit `0` finishes this assignment (including a scientific refutation or literature descope); exit `2` parks it for inspection. At each provider launch, the worker takes the shorter of the request timeout and the remaining stage/lease time and reserves five seconds (half the time if less than ten seconds remain) for process cleanup and checkpointing. On a provider transport timeout the checkpoint keeps the current stage and its charged call. If five seconds remain before the lease deadline, the worker waits five seconds and resumes that checkpoint; the graph checks all ceilings before the next attempt. A local command timeout or an exhausted stage or lease budget remains a hard stop. Never automatically restart scientific holds, unlock with a new receipt ID, or turn a timeout into a refutation. On another authorized invocation, retain the same SHA, claim, recipe, budgets, HOME and run ID. Inspect the last history reason and the command reservations in `checkpoint.json`; its sibling files hold the evidence. A competing writer, checksum failure, changed configuration or exhausted budget must stop the worker.

The graph prepays reservations before calls and never refunds an interrupted attempt. Hard defaults: 32 calls, 32,000 **reserved** tokens, 6 compactions, 4 rounds per stage, 120 seconds per stage and 1,200 seconds total wall time (including downtime); flags may only tighten the ceilings. Reservations are not a measured token invoice. No billed-API transport is supported by this CLI. Seat discovery and local index maintenance have separate bounded command deadlines and no model completions.

## Local theorem mirrors

After a settled live cycle or independent-audit handoff, the worker builds the committed Inventory, then queries the kernel for every inventoried theorem in the three frontier modules. It requires theorem declarations and dependencies contained in `propext`, `Classical.choice`, `Quot.sound`. Only these names enter the atlas and the delimited roadmap section. The study bundle pins the source bytes; `engine.study_guide_exporter.render_bundle` renders the four English notes. A new scratch proof is not synchronized merely because an adapter returned text: it must first enter the trusted Inventory on its own reviewed card. The mirrors describe kernel coverage, not independent review or owner attestation.

To refresh or recover the projections without model calls, on the trusted checkout with the pinned toolchain run the smoke command with `--sync` (and `--resume` for an existing smoke receipt). Writes to the named mirrors are idempotent. Review any generated Git diff before the next live lease; do not run a second writer in the same worktree. Missing Lean dependencies are a hold, not permission to download a new toolchain. Verify with `make verify-atlas` and `python3 -B -m learn.build_pack coupled-frontier --guides-root learn/guides`.
