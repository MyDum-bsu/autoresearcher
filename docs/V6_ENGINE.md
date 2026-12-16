# Autoresearcher v6 Engine Reference

See [v6.1](V61_ENGINE.md) for the live pre-proof gate on non-dry loop waves, the local proof explorer, and the SQLite development library now required to build the loop.

Autoresearcher v6 upgrades the offline `v5` verifier into a Mathlib-enabled frontier formal proof, evolutionary witness discovery, telemetry, and publication engine (`bin/ar-v6` + `engine/v6/`), while keeping `go.mod` zero-external-dependency (`GOPROXY=off`) and preserving all `v5` contracts and `verification/lean/.lake/packages` caches (`LAKE_NO_CACHE=true`, never `lake update`).

## 1. CLI Quick Reference (`bin/ar-v6`)

Build offline:

```bash
GOPROXY=off GOTOOLCHAIN=local go build -o bin/ar-v6 ./cmd/ar-v6
```

### Zero-Drift Mathlib Lean 4 Verifier (`ar-v6 verify`)

```bash
./bin/ar-v6 verify \
  --challenge verification/v6_controls/pos_mathlib_dag/Challenge.lean \
  --solution verification/v6_controls/pos_mathlib_dag/Solution \
  --target v6_pos_target \
  --receipt out/audit-receipt.json
```

**Fail-Closed Guarantees:**
1. **Hash Lock, Full Ancestor-Chain Symlink Rejection & Pre-Compilation Screening:** Computes SHA-256 of immutable `Challenge.lean` and every `.lean` module under `Solution/`; walks EVERY path component from `/` to leaf to reject symlinks anywhere in the ancestor chain, path escapes, shadowing of `Challenge.lean`, and forbidden constructs (`sorry`, `admit`, `native_decide`, `unsafe`, `partial`, `partial_fixpoint`, `implemented_by`, `@[extern]`, `run_cmd`/`#eval`/`elab`) BEFORE any Lean process starts.
2. **Mandatory Linux Kernel Sandbox (`bwrap --unshare-net --die-with-parent`) & 3-Stage Isolation:** Compiles `Challenge.lean`, untrusted `Solution/**/*.lean`, `V6Audit.lean`, and `leanchecker` inside `bubblewrap` with unshared network/IPC/UTS/PID namespaces, `--ro-bind / /`, private `--tmpfs /tmp`, `--clearenv`, `--json-status-fd` lifecycle verification, strictly read-only `ro_challenge/` & `stage_audit/olean/`, and writable bind mounts limited solely to the active stage's output/tmp directories (`sandbox_enforced: true`, `sandbox_backend: "bwrap-unshare-net"`). Fails closed with `SANDBOX_ERROR` across every stage if `bwrap` is unavailable or fails at runtime.
3. **Strict Explicit Goal & Proof Binding (`V6Audit.lean`):** Requires an exact `<target>` or `Challenge.<target>` specification in `Challenge.lean` by default (zero implicit `TargetProp` or `<target>_spec` fallback; explicit opt-in `--challenge-decl <decl>` for differently named legacy specs); verifies `Solution` ownership, matching `levelParams`, and exact `Expr.equal` type identity (`STATEMENT_DRIFT` on any mismatch or ambiguity).
4. **Transitive Axiom & Construct Guard:** Audits `Lean.collectAxioms` and transitive constant closure across `Challenge` and `Solution`. Only `{propext, Classical.choice, Quot.sound}` are permitted. Rejects `sorryAx` (`SORRY_DETECTED`), custom axioms (`UNAPPROVED_AXIOM`), `Lean.ofReduceBool`/`Lean.trustCompiler`/`native_decide`, `unsafe`, `partial`/`_unsafe_rec`/`partial_fixpoint`, `@[extern]`, and `@[implemented_by]` (`FORBIDDEN_CONSTRUCT`).
5. **Independent Kernel Replay:** Runs `leanchecker` on `Challenge` and every compiled `Solution` module inside `stage_audit/` (`LEANCHECKER_FAILED` on mismatch) and re-checks immutable `Challenge.olean` integrity.
6. **Audit Receipt (`ar-v6.audit.v1`):** Emits `audit-receipt.json` on both `verified` (exit `0`) and `rejected` (exit `1`).

### APOLLO Cheap-First Tactic Cascade & `grh-lean` Compression

```bash
./bin/ar-v6 repair \
  --file verification/v6_controls/apollo_demo/Broken.lean \
  --out out/Repaired.lean \
  --telemetry-db state/telemetry.db \
  --run-id demo --track track0 --problem-id apollo-demo

./bin/ar-v6 compress \
  --challenge verification/v6_controls/pos_mathlib_dag/Challenge.lean \
  --solution verification/v6_controls/pos_mathlib_dag/Solution \
  --target v6_pos_target \
  --out out/compressed_sol \
  --telemetry-db state/telemetry.db
```

- **APOLLO Cascade Order:** `rfl` -> `simp` -> `omega` -> `ring` -> `norm_num` -> `linarith` -> `nlinarith` -> `decide` -> `aesop`, escalating to an LLM callback only after deterministic tactics are exhausted.
- **`grh-lean` 3-Stage Compression:** (1) prune unused local `have`/`let` bindings and blank bloat, (2) simplify redundant tactic blocks, (3) coalesce adjacent `rw [...]` lines; re-verifies zero-drift via `ar-v6 verify` and auto-reverts any stage that fails verification.
- **Lean LSP & MCP Integration:** `engine/v6/lean_lsp.py` provides a native JSON-RPC 2.0 client for `lean --server` (`$/lean/plainGoal` + diagnostics). For interactive agent sessions, `lean-lsp-mcp` is installed in `.venv/bin/lean-lsp-mcp`:

```json
{
  "mcpServers": {
    "lean-lsp": {
      "command": ".venv/bin/lean-lsp-mcp",
      "env": {
        "LEAN_PROJECT_PATH": "verification/lean",
        "LAKE_NO_CACHE": "true"
      }
    }
  }
}
```

### AlphaEvolve Evolutionary Witness Engine (`engine.v6.evolve.runner`)

```bash
.venv/bin/python -m engine.v6.evolve.runner \
  --problem delsarte_kissing \
  --dim 5 --generations 4 --pop-size 8 \
  --out out/evolve_out.json \
  --emit-lean out/Cert.lean \
  --telemetry-db state/telemetry.db
```

Pluggable problem-specific evaluators (all enforce exact rational/integer certification via `fractions.Fraction` / `SymPy` and NEVER emit Lean certificates for uncertified witnesses):
- `robust_polytope` (Track 1: budgeted-uncertainty / zonotope / LDR primal-dual `[L, U]` witnesses)
- `delsarte_kissing` (Track 2A: Gegenbauer polynomial evolution in problem's real dimension `dim` + exact SymPy Sturm/root nonnegativity certification on `[-1, 1/2]` + Lean 4 polynomial & rational sign certificate)
- `frankl_entropy` (Track 2B: exact rational-interval arithmetic verification of Gilmer / Frankl entropy thresholds in `Fraction`)
- `ramsey_coloring` (Track 2C: exact symmetric 2-coloring monochromatic $K_r$/$K_s$ bitmask clique counter + kernel-checked `by decide` Lean adjacency-matrix witness)
- `hadamard_paf` (Track 2C: exact integer periodic-autocorrelation verifier + kernel-checked `by decide` Lean `pafEnergy` witness)
- `lonely_runner` (Track 2D: exact rational interval-sweep verifier for `n` runners checking $\min_i \|t^* v_i\| \ge 1/n$)
- `formal_conjecture_witness` (Track 3: strictly per-problem combinatorial witness/counterexample evaluators with zero generic dummy probes; symbolic/analytic conjectures declare `strategy: "lean_proof_search"` and execute the real APOLLO tactic cascade runner `engine/v6/apollo_cascade.py` against per-problem Lean 4 target skeletons, logging real `tactic_cascade_attempts`, `tactic_cascade_hits`, `repl_latency_ms`, `sorry_before`, `sorry_after`, and `comparator_pass: false` into SQLite telemetry)

### Dec-2026 Do-Not-Duplicate Registry & Track Packs (`ar-v6 track`)

```bash
./bin/ar-v6 track check-dup "Riemann Hypothesis"   # exits 2 (BLOCKED)
./bin/ar-v6 track check-dup "Lonely Runner n=11"   # exits 0 (OPEN)
./bin/ar-v6 track list --json
```

- Registry: `research/v6/do_not_duplicate_2026_12.json` (as of December 14, 2026).
- Track packs:
  - `research/v6/tracks/track1_bsu_robust.json` (6 open BSU MOU / ARO targets with EN + optional RU metadata)
  - `research/v6/tracks/track2_moonshots.json` (6 open post-Dec-2026 moonshots: Kissing $\tau_5/\tau_6/\tau_7$, Sphere Packing $d=4..7$, Frankl $>0.382$, $R(5,5)/R(4,6)$, Hadamard $668$, Lonely Runner $n=11$)
  - `research/v6/tracks/track3_frontier_formal_conjectures.json` (18 open Lean 4 targets managed by `engine/v6/conjectures_importer.py`)

### SQLite + JSONL Telemetry Engine (`ar-v6 telemetry`)

```bash
./bin/ar-v6 telemetry report --db state/telemetry.db --json
./bin/ar-v6 telemetry report --db state/telemetry.db --html out/telemetry.html
```

**Schema (`telemetry.db` SQLite WAL + sibling `telemetry.jsonl` append-only mirror):**
- `runs(run_id, track, problem_id, started_at, finished_at, status, waves_completed, total_cost_usd, best_score)`
- `lemma_events(id, run_id, track, problem_id, wave, stage, lemma_name, tokens_in, tokens_out, cost_usd, sorry_before, sorry_after, sorry_velocity, pass_at_k, tactic_cascade_hits, tactic_cascade_attempts, tactic_cascade_hit_rate, repl_latency_ms, repair_rounds, pruned_branches, comparator_pass, loc_before, loc_after, compression_ratio, notes, created_at)`

### Publication & Interactive Proof Explorer (`ar-v6 publish`)

```bash
./bin/ar-v6 publish \
  --challenge verification/v6_controls/pos_mathlib_dag/Challenge.lean \
  --solution verification/v6_controls/pos_mathlib_dag/Solution \
  --receipt out/v6_showcase/audit-receipt.json \
  --telemetry-db state/telemetry.db \
  --evolution-log out/evolve_out.json \
  --title "Autoresearcher v6 Verification Showcase" \
  --out out/v6_showcase \
  --screenshot
```

Emits `audit-receipt.json`, `explorer.html` (archival tactile HTML/CSS/JS with interactive clickable SVG Lemma Dependency DAG + synchronized line-numbered Lean source inspector + inline SVG telemetry/evolution charts), vector PDF figures (`fig_dag.pdf`, `fig_evolution.pdf`, `fig_geometry.pdf`), `paper.tex`, and compiled multi-page `paper.pdf`. Fail-closed: `ar-v6 publish` automatically passes itself as `--verifier-bin`, runs a live sandboxed `ar-v6 verify` replay against on-disk sources, cross-checks all receipt fields and resolved declarations against the live replay, rejects missing targets in DAG parsing, and rejects malformed evolution trajectories missing numeric `best_fitness`. Headless browser verification runs via `.venv/bin/python engine/v6/publish/audit_explorer.py <explorer.html>`.

### Multi-Track Infinite Discovery Loop (`ar-v6 loop`)

```bash
./bin/ar-v6 loop --track track1 --max-waves 1 --dry-run --telemetry-db state/t1.db
./scripts/run-track-loop.sh track2 --infinite
./scripts/run-track-loop.sh all --infinite
```

Touch `state/loops/<track>.stop` to pause a worker cleanly at the next wave boundary.
