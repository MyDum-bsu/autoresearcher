# Autoresearcher operating contract

[CHARTER.md](CHARTER.md) governs scientific acceptance. For dispatch and review, follow `docs/TEAM_LEAD_ROLE_CONTRACT.md` in the Darkfactory checkout. Its controller rules supersede historical queue instructions, including those in the charter.

## Engineering workflow (D-133)

Load `sdlc-router` in Mode A. `dfc` is the sole controller; `df3-daemon` records assignments and proofs in SQLite WAL `book.db`. Git preserves scientific evidence. Never revive retired dispatchers (D-123), edit the ledger directly, or launch workers outside the controller.

1. **Research.** Inspect the checkout and existing owner decisions before asking about unresolved product choices.
2. **Specify.** Write the spec, plan and atomic single-repository tickets (D-21, D-103). Define `allowed_paths`, failure cases, tests and completion criteria.
3. **Review the spec.** Run `dfc spec-review` with an independent non-author family and the full session log. Route owner decisions through `dfc decide`. Require `pass`, `OpenFindings == 0` and a pinned `ManifestSHA256` before implementation.
4. **Implement.** Submit the validated `plan.json` via `dfc enqueue`. Use one isolated worktree per ticket. Enforce the scope fence, offline L1, `code-quality` checks and hygiene (no secrets, PII or retired models).
5. **Review the code.** Run parallel blind 5A (`spec_critic`) and 5B (`critic`) reviews on the exact clean candidate SHA, independent of the worker family. Record immutable `book.Proof` receipts. If critics must share a family, use fresh independent contexts and record `SharedCriticFamily = true`.
6. **Verify live (D-118).** Serialize authorized fast-forward-only promotions. Match the running binary or service SHA-256 to the release and run real health, smoke and client checks. Report pending hosts and label undeployed changes `[CODE ONLY — NOT ENABLED LIVE]`. Deliver the evidence for explicit owner `ACCEPTED` sign-off. Fixtures alone do not establish live operation.

Only the controller's verified non-`hardened` fast track may shorten this flow: at most one file and 20 changed lines, no binary, rename or mode-only changes. An owner `urgent_fast_track` decision lifts only the line cap. Scope, L1, hygiene and blind 5B still apply.

## Routing and authority

- **D-88:** Exclude OpenAI from every stage and role for security, sandbox, network isolation, `bwrap` or `hardened` work, including review, arbitration, retries and fallback. If no eligible seat is available, stop with `QUOTA_EMPTY`.
- Start interactive leads only via `hc-space "Autoresearcher"` in a fresh context per milestone. Let `dfc` bind worker terminals to that Space with `keep: true`. Do not change proxy, routing or cloud settings.
- Require explicit owner authorization for each commit, push, PR, history rewrite, destructive deletion, protected-path promotion, spend-cap overrun or external message. Local checks spend nothing and never publish papers or upload private corpora.

## Scientific evidence

Use the [roadmap](docs/ROADMAP.md), [domain pack](domains/ogu_aro/), [profiles](pipeline/profiles.json) and [skills](.agents/skills/). Write code, research, guides and factory artifacts in English; reserve Russian for owner chat and optional final translation.

Replay the executable Graveyard, an exact nonempty grid and T1–T7 before proof, under both `-B` and `-B -O`. Keep refuted parents and their witnesses; refine in a new child. Never weaken frozen Lean models or goals. Cite physical pages and SHA-256 for external claims, deterministic checkers or kernel-checked declarations for internal results. Neither a model nor the author can attest a result. Only the owner sets `attested`.
