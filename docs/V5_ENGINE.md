# Autoresearcher v5

> **Archived design note.** For reproducing historical runs only. See the [current operating contract](../AGENTS.md) for dispatch and review.

`ar-v5` runs one research problem at a time on a trusted offline Linux host. It freezes the question, tries to disprove it, constructs and checks evidence, and verifies externally signed reviews. It has no inference client, signing key, uploader, publishing command or Board adapter. The Board remains the only queue. The [charter](../CHARTER.md) governs scientific acceptance.

## First run

Use a clean checkout of the exact commit under review. Install Go 1.27, Git and Python 3.12 with the repository's SymPy, PyYAML and pypdf dependencies. The Go binary uses only the standard library. The existing Python checkers remain mandatory. For a Lean problem also install the x86-64 Linux toolchain in [lean-toolchain](../verification/lean/lean-toolchain). The examples use Bash and jq. Run from the repository root, with the activated Python environment on `PATH`.

```bash
set -euo pipefail
export GOPROXY=off GOTOOLCHAIN=local GOSUMDB=off GOTELEMETRY=off
work=$(mktemp -d)
ar="$work/ar-v5"
sha=$(git rev-parse --verify HEAD)
XDG_CONFIG_HOME="$work/go-config" go telemetry off
XDG_CONFIG_HOME="$work/go-config" go build -trimpath -buildvcs=true -o "$ar" ./cmd/ar-v5
"$ar" --help
"$ar" describe --spec examples/v5/opr14-refuted.json | jq '.oracle_pin, .priority'
```

Keep this exact executable and Python environment for replay. The executable must carry clean Git build metadata for the full revision under review. An unstamped build, a dirty build or a build whose revision differs from `freeze --sha` gets `BUILD_REJECTED` before state creation. Only `describe` and `history` can run without this stamp. Use a different, empty directory for each problem. The temporary directory below is for a local rehearsal. A maintainer should keep a durable private directory and store each returned pin and journal head in a separately protected log.

### Refute a proposed cost of 43, then check 44

```bash
state="$work/selection"
"$ar" freeze --state "$state" --spec examples/v5/opr14-refuted.json \
  --sha "$sha" > "$work/parent.json"
parent=$(jq -er .pin_sha256 "$work/parent.json")
head=$(jq -er .head_sha256 "$work/parent.json")
"$ar" run --state "$state" --pin "$parent" --head "$head" --id try43 \
  > "$work/refuted.json"
jq -e '.status == "REFUTED" and .evidence.certificate.lower == "44"' "$work/refuted.json"
rc=0
"$ar" history --state "$state" --head "$head" > "$work/stale.json" || rc=$?
test "$rc" = 1
jq -e '.status == "STATE_REJECTED"' "$work/stale.json"
"$ar" replay --state "$state" --pin "$parent" --id try43 > "$work/replayed43.json"

head=$(jq -er .head_sha256 "$work/replayed43.json")
"$ar" freeze --state "$state" --spec examples/v5/opr14.json --sha "$sha" \
  --head "$head" --parent "$parent" --reason 'Test the next integer threshold' \
  > "$work/child.json"
jq .changed_fields "$work/child.json"
pin=$(jq -er .pin_sha256 "$work/child.json")
"$ar" run --state "$state" --pin "$pin" --id try44 > "$work/bound.json"
jq -e '.status == "EVIDENCED" and .attack.cases == 15 and
  .evidence.kind == "EXACT_BOUND" and .evidence.certificate.lower == "44" and
  .evidence.certificate.plan.upper == "44"' "$work/bound.json"
"$ar" replay --state "$state" --pin "$pin" --id try44 > "$work/replayed44.json"
head=$(jq -er .head_sha256 "$work/replayed44.json")
"$ar" history --state "$state" --head "$head" | jq '.history[] | [.sequence,.kind,.run_id]'
rc=0
"$ar" gate --state "$state" --pin "$pin" --id try44 --head "$head" \
  > "$work/gate.json" || rc=$?
test "$rc" = 2
jq -e '.status == "HOLD_SCOPE" and .publication_eligible == false' "$work/gate.json"
```

The first run covers every feasible early subset. An adversary can force at least 44 against each one. The child supplies an upper certificate of 44 as well. Its equality applies to one four-item instance. The old refutation remains reachable through the journal. The current pin alone can advance.

### Reject a substitution and replay a real Lean theorem

```bash
state="$work/budget"
"$ar" freeze --state "$state" --spec examples/v5/budget.json --sha "$sha" \
  > "$work/budget.json"
pin=$(jq -er .pin_sha256 "$work/budget.json")
jq -r .oracle_pin.statement "$work/budget.json"
rc=0
"$ar" run --state "$state" --pin "$pin" --id substitution \
  --candidate examples/v5/substitution.json > "$work/rejected.json" || rc=$?
test "$rc" = 2
jq -e '.status == "HOLD_INVALID_PROPOSAL" and .publication_eligible == false' "$work/rejected.json"
"$ar" run --state "$state" --pin "$pin" --id genuine \
  --candidate examples/v5/candidate.json > "$work/genuine.json"
jq -e '.attack.cases == 1296 and .evidence.kind == "PROVED"' "$work/genuine.json"
"$ar" replay --state "$state" --pin "$pin" --id genuine > "$work/lean-replay.json"
jq .subject "$work/lean-replay.json"
head=$(jq -er .head_sha256 "$work/lean-replay.json")
rc=0
"$ar" gate --state "$state" --pin "$pin" --id genuine --head "$head" \
  > "$work/lean-gate.json" || rc=$?
test "$rc" = 2
jq -e '.status == "HOLD_POLICY" and .publication_eligible == false' "$work/lean-gate.json"
```

### Check a discrete optimum

```bash
state="$work/overlap"
"$ar" freeze --state "$state" --spec examples/v5/discrete-refuted.json \
  --sha "$sha" > "$work/overlap-parent.json"
parent=$(jq -er .pin_sha256 "$work/overlap-parent.json")
"$ar" run --state "$state" --pin "$parent" --id peak1 > "$work/peak1.json"
jq -e '.status == "REFUTED" and .attack.cases == 70' "$work/peak1.json"
"$ar" replay --state "$state" --pin "$parent" --id peak1 > "$work/replayed1.json"
head=$(jq -er .head_sha256 "$work/replayed1.json")
"$ar" freeze --state "$state" --spec examples/v5/discrete.json --sha "$sha" \
  --parent "$parent" --head "$head" --reason 'Check peak two on the same grid' \
  > "$work/overlap-child.json"
pin=$(jq -er .pin_sha256 "$work/overlap-child.json")
"$ar" run --state "$state" --pin "$pin" --id peak2 > "$work/peak2.json"
jq -e '.attack.cases == 70 and .evidence.kind == "EXACT_BOUND" and
  .evidence.certificate.lower == 2 and .evidence.certificate.plan.upper == 2' "$work/peak2.json"
"$ar" replay --state "$state" --pin "$pin" --id peak2 > "$work/replayed2.json"
jq .evidence.certificate.plan "$work/replayed2.json"
```

The checker enumerates all 70 balanced partitions of eight positions. The best peak is 2. All examples retain their actual model-family provenance and lack release credentials.

## CLI and journal

```text
ar-v5 describe --spec FILE
ar-v5 freeze --state DIR --spec FILE --sha COMMIT [--policy FILE] [--parent PIN --reason TEXT]
ar-v5 run --state DIR --pin PIN --id ID [--candidate FILE] [--resume]
ar-v5 replay --state DIR --pin PIN --id ID
ar-v5 review --state DIR --pin PIN --id ID --receipt FILE
ar-v5 gate --state DIR --pin PIN --id ID
ar-v5 history --state DIR
```

Every stateful command accepts `--head SHA256` as a compare-and-swap precondition. Use full lowercase hexadecimal digests. A Git SHA has 40 characters, a pin or head has 64. IDs match `[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}`. Apart from help, stdout contains one JSON object. Test both the exit status and the requested result. A valid refutation exits 0. A hold or `SCOOPED` exits 2. An invalid command, corrupt artifact, failed integrity check or rejected transition exits 1. Only a successful `gate` with top-level `publication_eligible: true` can convey eligibility.

The maintainer controls the clean checkout, executable, toolchains, trusted clock, public keys and private state directory (0700, outside the checkout, no symlink components). A worker supplies a bounded JSON value. The maintainer places it in an ordinary file and passes that path to the controller. Never expose the state, signing keys or controller shell to the worker. The CLI does not provide OS isolation. Run untrusted search programs separately without network, secrets or write access to the verifier. No worker code is executed by these adapters.

Each state has one mutable `HEAD` and immutable `<sha256>.json` objects. Hash the exact bytes on disk. A journal event commits to a sequence number, previous digest, UTC time, event kind, current problem pin, optional run ID and payload digest. `history` checks the chain and payloads before returning events. Inspect an object with `jq . "$state/$digest.json"`. A single nonblocking lock serializes writers. Objects are synced before linking them and replacing the head. A crash may leave unreferenced data. Never select a winner by scanning filenames.

The independent maintainer must retain the original `pin_sha256` and the latest `head_sha256` outside this directory. Hashes detect corruption. A writer able to replace the whole store could otherwise restore an older, internally consistent prefix. Read the trusted values from the external record during recovery. Never recover trust from a candidate or a copy of the suspect directory.

An uncertain write or sync stops all further appends in that process. Reopen the store and compare the chain with the independent record. At initialization a temporary hard link identifies the original empty head. The first durable freeze retires it. A crash between removing the link and installing the first head requires manual inspection. A zeroed head cannot reset an existing history.

* `describe` previews the generated type, statement digest and literature anchors. It creates no authority.
* `freeze` commits the validated specification, generated statement, checker identity, runtime, commit, priority screen, provenance and optional review policy. Changing a condition requires the current parent pin and a nonempty reason. The new object lists changed JSON paths and links both versions. It inherits earlier authors. Old candidates, results and signatures cannot advance the child.
* `run` records the search, controls, literature screen and attack before reading a proposed proof. A certified counterexample ends this claim. A failed proposal leaves the claim open. Use a new ID for a different proposal. After an interrupted dispatch, use the original ID and identical inputs with `--resume`. `SEARCHING` commits the choice between automatic and external input. `PROVING` binds the exact dispatched bytes. A mismatch on recovery leaves that dispatch pending, with the head unchanged. A completed branch cannot be searched repeatedly under new IDs.
* `replay` reconstructs the evidence from frozen bytes and records the subject for review. Compare the screen, result and subject digests for deterministic replay. New journal timestamps change the head. Independent L1 must additionally replay in a clean trust domain.
* `review` appends one authenticated receipt. `gate` repeats verification and evaluates the entire panel at the current time. Neither command submits anything externally.

Inputs are UTF-8 JSON files up to 1 MiB. Use closed, case-sensitive field names. Duplicate keys, nulls, extra values, non-integer JSON numbers and nesting deeper than 48 levels fail. Exact rationals are reduced nonnegative strings such as `"0"`, `"17"` or `"5/3"`. Stored artifacts are bounded at 8 MiB and optimization certificates at 4 MiB.

Use a local Linux filesystem with hard links, atomic rename, directory sync and advisory locking. The controller sets a 15-minute context deadline, with 30 seconds per checkout check and three minutes per Lean compilation and audit sequence. Cancellation and resource failures cannot establish evidence. A held attempt can be retried with a new ID after addressing the cause. Permanent proposal rejections are deduplicated by canonical JSON within each pin.

## What is frozen

Start from [the example specifications](../examples/v5/). The outer fields are `schema_version` (1), `problem_id`, `scope`, `authors`, `oracle`, `conditions` and `priority`. List every material author, including the specification, selected proposals, proofs, code, figures, manuscript and adopted repairs. Allowed names are `human`, `deterministic`, `google`, `openai` and `anthropic`. A deterministic-only specification admits built-in search. Supply external proposals only with explicit author provenance.

The generated mathematical type and coefficients determine the checked claim. The prose scope helps a reader check correspondence. Review that correspondence before freezing. An independent specification maintainer must approve the exact type, assumptions, witness, controls, source anchors, Git SHA, executable and keys. The CLI cannot determine whether the maintainer is really independent. A pin generated solely by a search worker provides no such assurance.

For a new problem, start with an empty `priority` object and run `describe`. Inspect the exact statement and `priority.anchor`. Supply a nonempty query, the returned `priority.statement_sha256` and a `comparisons` array. Each comparison names a `source`, `sha256`, physical `page` for a PDF, the two fields below, and a `separation` explaining a failed assumption or a separating instance.

| Field | Meaning of `yes` |
|---|---|
| `assumptions_imply_prior` | Every instance under the present assumptions maps to an admissible instance of the prior. |
| `prior_implies_conclusion` | The prior's guarantee gives the requested conclusion under that map. |

The [local catalogue](../research/literature/catalog.json) is hashed at freeze and screened again on the execution path. Title hits are leads. When both implications in a comparison hold, the prior already gives the requested result and the claim is `SCOOPED`. Two solved controls catch transitivity on three variables and a bound already witnessed by a six-position partition. The transitivity check recognizes renaming, permutations and positive integral rescaling of the rows without rewriting the frozen signature.

Missing or stale comparisons and invalid anchors yield `UNKNOWN` and block positive synthesis. A checked counterexample can still be retained. A valid local comparison gives `OFFLINE_ONLY`. It permits a conditional study. An omitted PDF identity, absence of hits or operator-supplied entailment assessment cannot establish worldwide priority. Release also needs a recent independent, signed novelty check and grounded reviewer evidence.

The controller checks the exact Git SHA and tracked bytes. Use an ordinary complete checkout with regular files, no hidden index entries, symlinks, submodules or blobs over 64 MiB. It stages only tracked inputs for the archived controls. The first run checks all 14 Graveyard witnesses and T1–T7 in both Python modes (`-B`, `-B -O`). The `CALIBRATED` record retains the outputs, argument lists and pinned SHA-256 values.

The [adapter controls](../internal/v5/conformance.go) run a solved case and a false neighbor, compare statement, coverage and certificate hashes, and independently verify each result. They also require rejection of a stale pin and a malformed proposal, and cancellation without a spurious refutation. The resulting `CONFORMANT` record belongs to a domain, runtime and environment. It cannot serve as a candidate result. The `ATTACKED` record binds both calibrations, the priority check and the attack on the actual claim. A matching calibration may be reused in the same store. A changed executable, interpreter, toolchain or checker requires a new reviewed freeze. Missing calibration on replay fails closed.

## Mathematical coverage

### Two-stage selection (OPR-14)

[One-group example](../examples/v5/opr14.json) · [search](../internal/v5/search/selection.go) · [independent checker](../internal/v5/search/selection_check.go)

Use `oracle: "search"`, `kind: "opr14"`, integer `quota`, and rational strings for `gamma`, `bound` and each item's `early`, `nominal`, `deviation`. Inputs allow at most 128 characters per rational, 1–16 items, a positive quota no greater than the number of items and at most 4,096 feasible early subsets. An optional proposal such as `{"early":[1]}` lists increasing zero-based indices.

Choose an early set S of size at most p before the adversary chooses a real vector δ with 0 ≤ δᵢ ≤ 1 and Σδᵢ ≤ Γ. After seeing the entire price vector, buy the p − |S| cheapest remaining items at cᵢ + Dᵢδᵢ. The source identity is [Goerigk, Henke and Wulf, version 1](https://arxiv.org/pdf/2602.16465v1#page=24), physical pp. 2–5 and 24, SHA-256 `3711684a3c303b1d00e860ecaf6715a80b60f7aa8888c1190f0f1eb93328283f`. This is a finite decision procedure for the stated model. It does not settle the complexity question on page 24.

The attack maximizes the sum of the q cheapest prices using the threshold identity
`max_x (q x − Σᵢ max(0, x − priceᵢ))`. It checks piecewise affine endpoints and fractional budget crossings with exact rational arithmetic.

* For a lower bound, the checker requires one feasible attack for **every** possible S, including the empty set. It sorts the resulting prices, recomputes the cheapest binary completion and takes the minimum across S. A lower bound strictly above the threshold refutes the question.
* For an upper bound, the plan includes S and a vector of residual mass q, each entry between 0 and 1 and zero on S. For any realized prices the q cheapest items cost at most that vector. The checker adds early and nominal costs plus the largest Γ exposures Dᵢ times mass, with a fractional last term. This bounds an actual binary response after prices are known.
* `EXACT_BOUND` requires the two independently checked endpoints to agree and meet the threshold. A submitted scalar or a merely feasible suboptimal policy cannot pass.

### Discrete minimum overlap

[Eight positions](../examples/v5/discrete.json) · [enumeration and checker](../internal/v5/search/overlap.go)

Use `oracle: "search"`, `kind: "discrete"`, integer `half_size` n from 2 to 10 and integer `bound` in [0,n). A proposal such as `{"a":[2,3,4,6]}` gives n distinct, increasing **one-based** positions in [1,2n]. B is the complement. Minimize the maximum number of pairs in A × B with difference k over all signed integer lags.

Search uses bit shifts and population counts. Replay separately enumerates balanced masks and counts each ordered pair by subtraction. Coverage, binomial count, optimum, winning set and lag histogram must agree. A strict lower violation gives a finite disproof. The result confers no bound on a continuous overlap problem.

### Lean 4

[Budget implication](../examples/v5/budget.json) · [encoder and falsifier](../internal/v5/lean/linear.go) · [independent audit](../internal/v5/lean/audit.lean.tmpl)

Use `oracle: "lean"`. Each hypothesis and the conclusion is a row `[a0,…,aN-1,k]` for Σ aᵢxᵢ + k ≤ 0 over natural numbers. Negative terms move to the other side, preserving ordinary integer semantics without truncated subtraction. The ASCII `declaration` matches `[a-z][a-zA-Z0-9_]{0,63}`. Give 1–16 hypotheses, 1–8 coordinates in `witness`, integer coefficients of magnitude at most 10⁹ and `grid_max` from 1 to 1,000. The inclusive Cartesian grid has at most one million points.

1. The verifier constructs the quantified proposition independently of a proof submission and pins the exact declaration text, its SHA-256, public type and environment. A witness must satisfy every premise within the grid. Constant rows, unused variables, elementary tautologies and direct weakenings of a premise fail admission. For comparison only, divide each row by the positive greatest common divisor of its variable coefficients and round its divided constant up. Reject a normalized conclusion b if any normalized premise a admits a rational λ ≥ 0 with bᵢ ≤ λaᵢ in every coordinate, including the constant. This catches both rescaling and monotone changes such as deducing x ≤ y + z from x ≤ y over naturals. The original rows still define the proposition.
2. Search checks the entire grid. A violation is minimized by the sum of coordinates, then lexicographically. Lean proves the negation using that assignment. Grid exhaustion alone cannot establish a universal result.
3. For positive evidence, Lean checks the premise witness, an unbounded feasible ray growing in a conclusion coordinate, and a counterexample after removing each premise. These conservative requirements may hold a valid theorem if the controls cannot be found.
4. Omit the candidate for deterministic synthesis with `omega`, or provide exactly `{"body":"by omega"}` or `{"body":"by grind"}`. Arbitrary source, imports, declarations, tactics and options are outside the input language. The verifier builds fresh `Frozen`, `Candidate` and `Audit` modules. It checks declaration origin, exact resolved expression equality, a typed use site, imports, extra declarations and transitive axiom dependencies. Only the built-ins `propext`, `Classical.choice` and `Quot.sound` are permitted. There are no local axioms, proof holes or native decision procedures.
5. A separate `leanchecker` process replays both modules. Replay regenerates sources and checks certificate bytes. The [regression suite](../internal/v5/lean/proof_test.go) compiles both the original `Candidate.result : ∀ n : Nat, n + 0 = n` and a same-name `True` substitution. Only the former passes the independent audit. Further tests exercise changed binder names, added assumptions, hidden proof holes, `native_decide` and local or imported axioms.

The adapter pins the x86-64 Linux release under `${ELAN_HOME:-$HOME/.elan}/toolchains/leanprover--lean4---v4.35.0-rc2`. The [image hash](../internal/v5/lean/toolchain.go) covers the executables and Lean libraries, including importable compiled modules. Keep the installation read-only and free of symlinks. This fragment uses Lean core. The repository's Mathlib-backed OGU proofs still require their own frozen-model and G3 verification.

## Independent review

Only the trusted controller accepts review packets. Store all private keys elsewhere. The [wire types](../internal/v5/review/protocol.go) define the exact JSON field names, and the [offline integration test](../internal/v5/release_test.go) exercises the protocol with disposable keys. Those keys and signatures never authorize a real release.

Review requires a recorded replay and `OFFLINE_ONLY` priority clearance. A `PROVED` subject concerns the frozen theorem. A `COUNTEREXAMPLE` subject concerns the disproof itself, with the exact failed claim and its scope. It cannot authorize the original conjecture. An `EXACT_BOUND` subject remains on `HOLD_SCOPE` even if the endpoints match.

### Enroll keys and bind the subject

1. An independent maintainer supplies `freeze --policy FILE` along with the normal freeze arguments. The JSON object contains integer `schema_version: 1` and five distinct Ed25519 public keys in `l1`, `google`, `openai`, `anthropic` and `owner`. Use standard padded base64 of the raw 32-byte keys. Verify each key and its custodian out of band. An omitted policy permanently prevents release for that pin. A key change requires a child freeze. Stop using a compromised policy and its head immediately.
2. Run and replay. Give each signer the exact `subject` from replay. It binds the commit, result kind, pin, statement, evidence, original replay time, authors and candidate digest. An external candidate is hashed as submitted. An automatically generated candidate or refutation uses the certificate digest. The evidence commits to the first search event including a unique nonce. A second ledger cannot reuse these receipts for another run. Rerunning `replay` within one attempt preserves the subject.
3. L1 establishes complete authorship before invitations go out. Take the union with the frozen ancestry. A family that contributed to the result is ineligible, even through another account or model. A result authored by any of the three listed families cannot fill three independent seats. Keep it on `HOLD_INDEPENDENCE`. Rewording, reopening a child or calling another model of the same family cannot remove the conflict.

### Build the receipts outside the controller

Every receipt file has exactly `role`, `payload` and `signature`. The last two are standard padded base64 strings. The payload decodes to the exact UTF-8 JSON bytes supplied to the signer. Include all fields even for false flags and scores of zero. Use SHA-256 in lowercase hexadecimal. Here `||` concatenates bytes, `NUL` is one zero byte, and the signature is Ed25519 over the raw message.

```text
domain  = UTF8("autoresearcher/v5/review/v1") || NUL
message = domain || UTF8(role) || NUL || payload_bytes
entry   = hex(SHA256(message || signature_bytes))
manifest = hex(SHA256(domain || UTF8("manifest") || NUL || UTF8(concatenated_entries)))
```

Concatenate the entries already present in the fixed order `l1, google, openai, anthropic, defense, attestation`. Use the returned `decision.manifest_sha256` at each boundary. Every payload includes the flattened binding fields `schema_version`, `subject`, `manuscript_sha256`, `parent_sha256`, `issued_at` and `expires_at`. Use UTC RFC 3339 instants ending in `Z`, with at most nine fractional digits. The manuscript and subject must remain identical. Receipts expire within 24 hours of issue. Independent checks contain `checked_at`, `report_sha256` and `verified`. They must precede or coincide with issuance and be at most 24 hours old at evaluation.

| Role | Parent digest | Required evidence |
|---|---|---|
| `l1` | SHA-256 of the raw policy file, including whitespace | Issued after replay. Sorted full author list, independent provenance report, checks and blind bundle digests, clean replay, controls, no stubs, discharged obligations, fresh independently checked novelty. |
| `google`, `openai`, `anthropic` | Same L1-only manifest for all three | Isolated blind reviews of the same bundle. Signed transport, subscription, served model, fresh catalogue and retrieval checks, request and response digests, structured report. The three may arrive in any order. |
| `defense` | Full three-review panel manifest | Owner signature following 30–60 minutes of defense. Derive the argument, explain the control, reproduce evidence and identify a limitation. |
| `attestation` | Defended manifest | Owner signature on `attest: true`. No model or controller can perform this step. |

| Family | Seat | Served model | Allowed transport and account plan |
|---|---|---|---|
| `google` | `SIAM_EDITOR` | `gemini-4-neon` | `agy` / `Antigravity Ultra` or `google` / `Google AI Ultra` |
| `openai` | `FORMALIST` | `gpt-6.3-astra` | `codex` / `Codex Pro` |
| `anthropic` | `CRITIC` | `claude-opus-5.5` | `agy` / `Antigravity Ultra` or `devin` / `Devin Pro`, review only |

Each transport hashes the exact embedded `report` JSON bytes for `response_sha256`. Require a distinct critique of at least 200 characters, a concrete attack and evidence digest, a prior-art PDF digest and positive physical page, a reviewer objection and a change condition. Allowed verdicts are `ACCEPT`, `REJECT` and `ABSTAIN`. The attack disposition is `RESOLVED`, `BLOCKING` or `COUNTEREXAMPLE`.

All three must independently give `ACCEPT` with disposition `RESOLVED`, correctness 4/4 and at least 1/2 in each of novelty, significance and reproducibility. The per-review floor is 8/10. A rejection, abstention, unresolved objection or counterexample blocks the panel. Duplicate roles cannot replace earlier votes.

### Record and evaluate

After a policy-bound replay, set `state`, `pin`, `id` and `head` from the trusted run record. Set `receipt` to one externally delivered receipt file. Repeat the first command and retain the new head separately for each receipt. Check `decision.status`, `reasons` and `vetoes` after every append.

```bash
"$ar" review --state "$state" --pin "$pin" --id "$id" --head "$head" \
  --receipt "$receipt" > "$work/recorded.json"
jq .decision "$work/recorded.json"
head=$(jq -er .head_sha256 "$work/recorded.json")
"$ar" gate --state "$state" --pin "$pin" --id "$id" --head "$head"
```

`RECORDED` means receipt storage succeeded. A signature failure, ambiguous binding, wrong subject or invalid chronology rejects the packet before appending it. Once authenticated and correctly bound, an incomplete or malformed report consumes the role and blocks release. A recognizable objection survives even a defective citation. A replacement vote cannot clear it. Repairs require a child freeze and new receipts.

Stale evidence, a missing seat, unresolved priority, an unqualified result or missing owner approval cannot authorize publication. A positive gate requires the external checkpoint. `REVIEWED` and `DEFENDED` still hold release. `ATTESTED` reflects an existing owner signature on the exact bundle. The gate never sends that bundle anywhere.

This is an offline signature verifier. The external L1 and review services must establish actual custody, isolation, provider provenance, retrieval quality, full dossier coverage and scientific merit. Preserve their underlying reports separately. The verifier cannot infer those facts from a model's own words or independently refresh the literature without an external service. Any downstream release process must compare the actual manuscript to `decision.manuscript_sha256` and obtain separate publication authorization.

## Reproduce the offline verification

Use a clean local Git clone. The suite creates disposable local clones and temporary pilot fixtures, including the two historical vendor modules staged by G3. A source archive without Git metadata cannot exercise Git-bound decisions.

**ML_DSP_EXCEPTION** applies to the existing Python verification pipeline and its test harness. The archived Graveyard and T1–T7 controls use SymPy for exact arithmetic. The v5 controller, CLI, adapters, certificate replay and review protocol are Go. Lean checks the formal obligations.

Prepare dependencies **before** isolating the runner. No provider credentials are required.

* The tested toolchain uses Linux amd64, Git, Make, Bash, Go 1.27.5, Python 3.12, Node.js 22, TeX Live with pdflatex and PGFPlots, and Lean 4.35.0-rc2. For the complete legacy suite, populate `verification/lean/.lake/packages` at the [locked revisions](../verification/lean/lake-manifest.json). Build the Mathlib dependencies and project inventory once before the bounded replay tests.
* Use the real [LearnHarness v0.7.0 checkout](https://github.com/amosblomqvist/learnharness/tree/v0.7.0) with its original `package.json`, `skills/learnharness/scripts/graph.py` and built `.next/standalone/server.js`. In that checkout run `npm ci`, `npm run plugins:setup` and `npm run build` during provisioning. Keep the checkout read-only for tests. The integration test starts the server on loopback, uses isolated temporary data and a local deterministic inference endpoint.
* For G5, provide `lint_technical_style.py` and the adjacent `english_rules.py` from the [technical style editor](https://github.com/ftk1000/logic). The tested SHA-256 values are `3c4b8ba4c93bba912771bcb22f9487eef24bdcfa2157c6eb48ab9baa8e129bc8` and `2f277ae774007682466f960b46a35b97d8c2102f43aef8c804a453426ed9f14a`, respectively.

For an already populated uv cache, the following creates the Python test environment without downloading packages.

```bash
uv venv --offline --python /usr/bin/python3 .venv
uv pip install --offline --python .venv/bin/python pytest==8.4.2 sympy==1.14.0 \
  PyYAML==6.0.1 pypdf==7.1.1 numpy==2.5.5 scipy==1.18.1
export PATH="$PWD/.venv/bin:$HOME/.elan/bin:$PATH"
python3 -m compileall -q -o 0 -o 1 .venv/lib/python3.12/site-packages
export LAKE_NO_CACHE=true GIT_ALLOW_PROTOCOL=file LEAN_NUM_THREADS=1
(cd verification/lean && lake build AroProofs.Inventory BridgeFormalV2.Model BridgeFormalV2.Goals)
```

Run the complete test inside an isolated worker with only loopback networking, for example Docker with `--network=none`. Mount all the prepared dependencies and any required TeX formats. Use a writable scratch area and Lake build cache. Set both paths below to their locations inside the worker.

```bash
export ARO_LH_REPO=/opt/learnharness
export ARO_STYLE_LINTER=/opt/linter/lint_technical_style.py
make verify-offline
```

`make verify-offline` preflights the external fixtures, runs the entire pytest suite in both Python modes with `--require-complete`, runs `make verify-v5` (Go vet and uncached tests), then `make verify-all` and `make verify-lean-compile`. The pytest guard fails on skips, deselection or collection-only runs. The Makefile limits inherited environment variables and disables dependency fetches. Network isolation is a property of the runner.

For a diagnosis or a stronger independent replay, these are separate invocations.

```bash
python3 -B -m pytest --require-complete -q -rs
python3 -B -O -m pytest --require-complete -q -rs
make verify-v5
GOPROXY=off GOTOOLCHAIN=local go test -race -count=1 -timeout=40m ./...
python3 -B verification/gates/verify_claim.py --gate=g3 --fresh-lean \
  --base-ref 13e97ca2948705da3b070baee5026862074b09e0 --json
```

## Migration from v4 and cutover

The [v4 workflow](V4_ENGINE.md) remains available for historical replay. The live v4 discovery recipe now rejects older checkpoints that could already have passed a conflicted panel. Its named-target audit rejects a proposition definitionally equal to `True`. Only v5 provides the externally pinned, exact type comparison described here.

| Before | After |
|---|---|
| v4 checkpoint, free-form conjecture and requested declaration name | A separately reviewed v5 specification and a new private store per Board card |
| Candidate-supplied Lean source or a reported optimum | Restricted proof body or proposed construction, regenerated certificates and independent replay |
| A text novelty verdict or a matching keyword | A frozen comparison with explicit entailment directions, a deterministic attack and separately signed priority evidence |
| Legacy referee or `READY` record | Fresh L1, three eligible signatures, defense and owner attestation tied to one evidence manifest |
| In-place edits or reusing prior votes | A new freeze with parent and reason, full provenance inheritance and fresh reviews |

1. Preserve the old checkpoint and its SHA read-only. Extract the exact assumptions, observation order, conclusion, source identities and full authorship. Map the problem to a supported oracle. Keep unsupported problems on hold. Never import a v4 success bit or declare an old proof independently authored.
2. On a separately authorized cutover, point the selected card's runner at the reviewed v5 binary built from the exact clean commit. Establish independent key custody and an external journal checkpoint before admitting any review. Keep Board routing, proxy and cloud settings unchanged.
3. Smoke-test all three worked examples in disposable stores. Require the 43 refutation, the exact 44 child, the blocked finite publication, the rejected substitution, successful genuine Lean replay and the exact discrete peak of 2. Check that a stale head fails. Require real external verification on the same SHA before any live claim.
4. If a check fails, stop v5 dispatch, retain all objects and the last trusted head, and restore the previous read-only v4 replay command. Keep publication on hold. Investigate in a child freeze or a separately reviewed engine revision. Never rewrite a failed journal or transplant approvals.

Installing this code does not enable a service or move a live card.
