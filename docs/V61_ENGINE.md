# Autoresearcher v6.1

> **Archived design note.** These commands describe a historical engine, not the [current release](../README.md).

Build from the repository with Go 1.27, cgo, a C compiler and SQLite 3.38+ with JSON support and development headers. The build uses no third-party Go modules. The verifier also needs the [v6 Lean environment](V6_ENGINE.md).

```sh
GOPROXY=off go build -o bin/autoresearcher ./cmd/autoresearcher
GOPROXY=off go build -o bin/ar-v6 ./cmd/ar-v6
```

## Decide before spending compute

Run from inside this repository. Supply an ID, a descriptive title and public search phrases. The following local checks exit 2.

```sh
bin/autoresearcher novelty-check --track demo --problem-id tau_5 --direction upper --bound 45
bin/autoresearcher novelty-check --offline 'Chvátal conjecture'
bin/autoresearcher novelty-check --offline 'tau_5 <= 42'
```

`novelty-check` prints one JSON object. `--db` defaults to `state/telemetry.db`. A registry or persistence error exits 1. Any other result besides a persisted pass exits 2.

| Verdict | Effect |
| --- | --- |
| `REJECT_DUPLICATE` | Stop on a registry ID, alias, policy pattern or matching preprint title or abstract. |
| `REJECT_WEAKER_BOUND` | Stop on an equal or weaker threshold. The reason is `REJECT_KNOWN_RECORD` and `record` gives the comparison point. |
| `NEEDS_MANUAL_LIT_CHECK` | Stop on related papers, unavailable evidence, ambiguity or offline mode. |
| `PASS_NOVEL` | A successful search with zero hits cleared the local screen. This permits compute and makes no scientific priority or attestation claim. |

[The registry](../research/v6/do_not_duplicate_2026_12.json) stores exact threshold strings alongside historical aliases. The lower endpoints of the kissing-number intervals come from the [track catalog](../research/v6/tracks/track2_moonshots.json). Decimals and fractions use exact rational comparison. Use one bound per invocation. Explicit `<` and `>` in a positional claim denote strict inequalities. Fuzzy matching preserves numeric identifiers. The existing registry policies and open exceptions still apply.

```sh
bin/autoresearcher novelty-check --track demo --problem-id sample \
  --title "Graph coloring on a triangular grid" --keywords "graph coloring,triangular grid"
```

The [arXiv Atom search](https://info.arxiv.org/help/api/user-manual.html) combines comma-separated phrases with AND and examines the ten newest submissions. The client limits response size, waits at least three seconds between requests and retries one transient failure within a 30-second budget. Inspect `evidence` and retain manual literature review for research decisions. A narrow query can miss prior work. Only search phrases go to arXiv. If omitted, the normalized title or ID becomes the query. Use `--offline` for private claim text with no public query.

`bin/ar-v6 loop` screens every live wave using the first two public track tags when available. Rejections stop before wave artifacts or Lean runs. Dry runs remain local scheduling checks. The existing `ar-v6 verify` remains available for offline replay. For a new candidate use the gated command below. Supply public keywords independently of local source paths.

```sh
bin/autoresearcher verify --track demo --problem-id example --keywords "quadratic variance defect" \
  --challenge "$RUN/Challenge.lean" --solution "$RUN/Solution" --target sample \
  --receipt "$RUN/audit-receipt.json" --tokens-in 120 --tokens-out 30 --cost-usd 0.004
```

## Export a local archive

```sh
bin/autoresearcher explore --dir "$RUN" --out "$PRIVATE_DIR/explorer.html"
bin/autoresearcher explore --dir "$PAPER" --showcase "$PRIVATE_DIR/chart.json" --out "$PRIVATE_DIR/edition"
```

An output directory receives `explorer.html`. The standalone HTML contains Lean source. Keep previews, configs, screenshots and receipts outside Git for unpublished work. No PDFs are read or embedded.

- A run contains `audit-receipt.json` with `Challenge.lean` and `Solution/`. A publisher directory under `out/discoveries` can reference repository-relative sources.
- A paper under `papers/` contains `paper.tex` with table cells such as `& \texttt{0123456789ab} &`. The exporter resolves each challenge digest prefix in paper order under `research/v6`, `out/discoveries` or the paper's `discoveries` folder.
- The archive checks SHA-256 against a trusted v6 receipt, the target and goal names, the solution manifest, sandbox and checker status, the zero-hole requirement and the axiom allowlist. A receipt is unsigned. Replay untrusted inputs with the verifier before export. The explorer displays the target's audit scope and derives navigation edges from unambiguous source references. Elaborator-generated dependencies may be absent.
- Without chart metadata the plot reports actual solution line counts. Add a local `showcase.json` or supply `--showcase` to compare bounds. Points use an equally spaced categorical axis. Cite the comparison, scope and units. The formula is rendered offline by bundled KaTeX 0.16.25 (MIT) using MathML.

Synthetic chart format for testing only.

```json
{
  "title": "A finite example",
  "formula": "B_n = 1 / n",
  "labels": {"sample": "A finite upper bound"},
  "chart": {
    "title": "Upper bound by size",
    "source": "Synthetic demonstration data, no research claim.",
    "axis": "n",
    "prior": "Baseline",
    "current": "Candidate",
    "points": [
      {"label": "2", "prior": 0.75, "current": 0.5},
      {"label": "4", "prior": 0.5, "current": 0.25}
    ]
  }
}
```

For an optional browser audit with local Playwright Core and Chromium, run `node scripts/audit-explorer.cjs "$PRIVATE_DIR/screens" "$PRIVATE_DIR/explorer.html"`. The audit disables network access and exercises theorem navigation, dependency nodes, goal and source views, search, hashes and the chart at desktop and mobile sizes.

## Measure efficiency

```sh
bin/autoresearcher stats --db state/telemetry.db
bin/autoresearcher stats --json --markdown out/stats.md --html out/stats.html --svg out/trend.svg
```

The SQLite `candidate_events` ledger links each outcome to a passing gate ID on the same track and candidate. Its JSON payload retains the claim, query and verdict. Statistics include existing v6 `lemma_events` without migrating or overwriting the v6 rows. Dry-run events are excluded. Legacy REPL latency estimates work time. Live loop rows add the unlogged wall time. Tokens and costs reflect supplied usage only. Sorry burn-down is the sum of before minus after across attempts and may be negative.

`verified_novel` counts first gated kernel successes by track, challenge hash and target. A replay still incurs time and cost. Legacy comparator passes and search witnesses alone contribute no novel theorems. Dead ends count failed verification attempts and exhausted searches. The cost per verified theorem is null with no successes. The SVG shows cumulative first verifications by active UTC day.
