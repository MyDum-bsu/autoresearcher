# v6.2: novelty clearance and numerical integrity

> **Archived design note.** These schemas and commands are historical, not a clearance policy for the [current release](../README.md).

The checks certify completion of a configured prior-art search, **not worldwide priority**. A Layer 1 pass, an HTTP 200, an empty search, an audit receipt and a SQLite event are not authority to start work. The only positive decision for a new candidate is a fresh, independently signed clearance. A blocked operation must not be retried by substituting a different domain, declaration or evaluator.

## Trust boundary

The operator, not the candidate, selects the policy, executable, key paths, prover family, registry checkout and underlying toolchain. Run from inside the checkout so its root can be verified. Keep the policy and signing material outside the workspace and outside any directory writable by a candidate. Do not offer these flags through an untrusted job API. The policy is a local trust root, not a self-signed object. It must be a regular, non-symlink file owned by the effective uid with no group/other write bits. Its exact `Policy` schema is in `internal/novelty/auth.go`: version 2, five distinct standard-base64 Ed25519 public keys (`sweep_pub`, `owner_pub`, `redteam_pubs.{google,openai,anthropic}`), `model_family_map` keyed by actual served model, `require_alphaxiv`, `alphaxiv_tool_names`, `allow_private_statement_to_redteam`, `max_ttl_hours` (1–24), `max_clock_skew_sec` (300), and optionally `archive_manifest_sha256`. Use `[]` for the default alphaXiv tool preference. There is **no** `policy_sha256` in the policy. A policy edit invalidates both signatures' bindings. No production keys are distributed.

`Canonical` uses Go 1.27 `jsontext` canonicalization. All schema fields except those explicitly optional must be present, including empty strings, arrays, objects and false booleans. Unknown or duplicate members and lossy round trips are rejected. Domain-separated messages use `autoresearcher/v6/<name>/v2` followed by one NUL and canonical JSON. Names are `candidate-manifest` and `novelty-policy` for SHA-256, `novelty-sweep`, `novelty-redteam` and `archive-manifest` for Ed25519. `ClearanceBundle` carries `manifest`, `sweep`, `sweep_signature`, `vote`, `vote_signature`; the two signatures are standard base64. The sweep digest hashes the canonical receipt without its signature. The evidence digest hashes the entire ordered required-source result array, including statuses and queries. Signatures cover the canonical payloads, not an indented rendering of the bundle.

Standalone `track0` requires `--domain`. Tracks 1–5 default respectively to `bsu-control`, `general-math`, `conjectures-graphs`, `optimization` and `general-math`. Tracks 2 and 5 can use an explicit stronger manifest profile. The actual strategy/evaluator dispatch, not this profile list, decides the execution kind.

## Screen, sign and consume

A diagnostic `novelty-check --problem-id ID --domain PROFILE --public-search-terms 'public phrase'` searches without issuing authority. Repeat `--public-search-terms`, `--parent-doi`, `--github-repo` as needed. For BSU supply separate Latin and Cyrillic public terms. `--public-benchmark` is limited to recognized public identifier families. A private search never defaults to the title, ID or statement. Loogle receives only a validated `--lean-type-query`. OpenAlex citation traversal uses only the published parents. GitHub repository scopes are sorted and deduplicated. OpenReview searches forums using quoted multiword phrases. zbMATH receives the public query unchanged, including hyphens. Only its explicit JSON no-results response (HTTP and body status 404, internal code `successful access. No results found.`, null result) counts as a successful empty page. The fixed origins reject redirects. `--github-token-file` and `--alphaxiv-token-file` take paths to owner-only 0600 regular files, not raw tokens. `--offline` disables external calls and compute and cannot issue a clearance.

Layer 1 reads the frozen DND plus its WOWII 402 supplement, the Graveyard and optional `--published-index`. Layer 2 collects **all** required results, even after a local veto. `DUPLICATE` and `WEAKER_BOUND` veto work. `INCOMPLETE` requires manual investigation. Only `COMPLETE_NO_HITS` and `COMPLETE_WITH_RELATED_HITS` qualify for review. The latter includes unmerged claims, open statements, identifiers and forward citations; none is an automatic confirmation. The machine criteria for external confirmation are a matching solved Erdős record or a matching closed merged formal-conjectures PR. HTTP 429 is coverable only for the Atom service with both independent arXiv alternatives successful. An Erdős 304 needs a matching in-process ETag cache at most one hour old. A complete diagnostic exits 0, a veto/incomplete diagnostic exits 2. Inspect the state, not just `layer1.verdict`.

Prepare `ar.candidate.v2` following `CandidateManifest` in `internal/novelty/auth.go`. For example, the following is a **template**, not a credential. Substitute the lowercase digest of the actual file and the real claim metadata:

```json
{
  "schema_version":"ar.candidate.v2", "problem_id":"project-local-id",
  "title":"Local title", "statement":"Local statement",
  "track":"track0", "domain_profile":"optimization", "execution_kind":"lean_proof",
  "target_decl":"my_theorem", "challenge_sha256":"<sha256-of-challenge>",
  "evaluator_id":"", "evaluator_sha256":"", "canonical_params":{},
  "public_benchmark":false, "public_search_terms":["published search phrase"],
  "explicit_github_repos":[], "parent_work_dois":[], "lean_type_query":"", "bounds":[]
}
```

An explicit `--challenge-decl` must also be signed as `canonical_params.challenge_decl`. A structured bound is `{"direction":"upper","value":"42"}` or its lower counterpart. Repositories must be unique and sorted. Evolution uses empty challenge and declaration, the dispatched evaluator ID and the digest of `engine/v6/evolve/evaluators.py`. `waveRequest` in `internal/v6/loop/loop.go` defines `canonical_params`: `params` (the complete catalog object), `strategy`, `method` (catalog method, else strategy), `problemDim` (first positive `dim`, `block_len`, `n_runners`, `num_vertices`, `bins`, else 5), `generations:3`, `pop_size:8`, `islands:3`, and `seed:20261214 + wave`. Sign the catalog title and summary as title and statement. Use `--clearance DIR` for multiple waves; file names are `wave_%03d_<problem_id>.json`. Each wave reloads policy, bundle and freshness, including in infinite mode. There is no generated Lean fallback. Missing, symlinked or placeholder targets block with `BLOCKED_MISSING_TARGET`.

Example owner-side signing and invocation, with paths provided by the trusted controller:

```sh
bin/autoresearcher novelty-check --manifest candidate.json --domain optimization \
  --clearance-policy "$POLICY" --sweep-key "$SWEEP_KEY" --ttl-hours 4 \
  --prover-family google --redteam-family openai --redteam-key "$REVIEW_KEY" \
  --redteam-runner "$TRUSTED_TRANSPORT" --out clearance.json
bin/autoresearcher novelty-check --domain optimization --recheck clearance.json \
  --clearance-policy "$POLICY" --prover-family google
bin/ar-v6 verify --problem-id project-local-id --domain optimization \
  --challenge Challenge.lean --solution Solution --target my_theorem \
  --clearance-policy "$POLICY" --clearance clearance.json --prover-family google
```

The signer reads base64 64-byte Ed25519 private keys from 0600 files and checks their public halves against the active policy. A sweep-only bundle is deliberately unusable for compute. The trusted runner is an absolute operator-owned executable outside the checkout. It receives JSON on stdin containing only `public_search_terms` and `evidence`, plus `statement` only when explicitly authorized for the pinned transport. It must obtain `served_model` from authenticated provider metadata, not the critic text. Its single JSON response has `served_model`, `verdict`, `summary`, `killed_by_urls`. The Go transport wrapper binds the actual request/response SHA-256 values and signs the vote with its own family key. It does not sign caller-supplied receipts. Only `NO_PRIOR_ART_FOUND` from a different mapped family permits work. Recheck never renews a vote: changed coverage, evidence, policy or expiry requires fresh review (`RECHECK_REQUIRES_NEW_REDTEAM`).

Both verification CLIs, repair and the loop use the same preflight as their internal consumers. Only after authorization are snapshot bytes staged under a new 0700 directory. Lean uses the staged challenge; APOLLO uses the staged input; evolution installs the staged module under its real Python import name before loading the runner. `--target` is required for standalone repair. Search results never imply verifier success.

## Archive replay

Only verification accepts `--replay-archive --archive-manifest FILE --clearance-policy POLICY` instead of an active clearance. Standalone replay still needs `--domain`. A pinned file is `{"schema_version":2,"challenge_sha256s":[...]}` outside candidate control; the policy pin hashes its exact file bytes. Alternatively provide `{"manifest":{...},"signature":"..."}` signed by `owner_pub`'s private counterpart. Membership is checked after authentication. Replay records `archive_replay`, never `PASS_NOVEL` or a newly verified novel result. The compressor and publisher receive the same authority flags as a JSON argv array in `AR_V6_VERIFY_ARGS` and forward only allowed flags; they cannot replace the challenge or solution using this channel. The offline Make target provisions a temporary policy pinning only the three frozen Python test controls. The generated keys are discarded, and production never consults a test authority implicitly.

## Numerical guard

`make verify-tables` initializes isolated offline Go telemetry, builds a fresh CLI and checks the real `tab:pep` excerpt in `internal/tablecheck/testdata/star_convex_p3.tex`. Both `verify-offline` and `verify-all` depend on it. To check a complete source:

```sh
bin/autoresearcher table-check --producer star-convex --tex paper.tex --label tab:pep
```

The producer factors the power difference into `(1-s)*(4/x)^(4/(4-kappa))`, `x=4-(4-kappa)*s`, uses Newton roots and 256-bit arithmetic, and converts unrounded values to exact dyadic rationals. A3 uses `2*A[N-1]`. Only the 40 analytic cells are compared; SDP cells are not regenerated. The producer digest is SHA-256 of the deterministic JSON encoding of the generated table definition. An `ar.metrics.v1` file supplied with `--metrics` cannot alter or remove any registered table tuple, even with the right digest. An unregistered producer is data only, never an executable. Columns are one-based. Modes are `exact_int`, `exact_str`, `abs` (default 0.005), `rel`, `both` (AND).

Scalar checks use a unique context substring on one line or a unique `% @metric:name` tag. Inline tags inspect only the text before the comment; standalone tags inspect only the next nonblank noncomment line. The scalar's `anchor` can be the name or the complete tag. Comments cannot supply evidence. Unknown macros, ambiguous rows, trailing JSON and duplicate keys fail closed. No TeX is executed.
