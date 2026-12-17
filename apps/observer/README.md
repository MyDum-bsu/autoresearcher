# Autoresearcher Live Proof Observer

Spec 01 v1.4 · Linux · Go with SQLite · React and Tauri v2

The Observer reads local proof telemetry and two archive layouts. It has no write, kill, scheduling, publication or attestation API. The Go process and the desktop executable share a basename and have different roles.

| Output | Role |
| --- | --- |
| `bin/ar-observer` | Go daemon and explicit offline HTML indexer |
| `apps/observer/src-tauri/target/release/ar-observer` | Native desktop client |
| `apps/observer/src-tauri/target/release/bundle/{deb,appimage}/` | Desktop distributions |

## Build from the repository root

Use Linux with Go 1.27 (pure-Go `modernc.org/sqlite`, no cgo or SQLite development headers required), Node 22.13+ with npm, Rust with the 2024 edition, Tauri CLI 2.13.1, GTK 3, WebKitGTK 4.1 and the Linux Tauri build dependencies. The default Rust transport tests use Node and the OpenSSL CLI for a private loopback TLS server. The browser audit uses Playwright Chromium. Local IBM Plex Sans and IBM Plex Mono assets are part of the Vite build.

```sh
npm --prefix apps/observer ci
npm --prefix apps/observer run typecheck && npm --prefix apps/observer run build
go test -race -count=1 ./internal/observer/... ./internal/explorer/... ./cmd/ar-observer/...
go build -o bin/ar-observer ./cmd/ar-observer
(cd apps/observer && cargo tauri build)
bash apps/observer/audit/packages.sh
```

Vite must run first. The Go embed in `apps/observer/embed.go` and Tauri's `frontendDist` consume the same `dist` directory. Frontend and Cargo lockfiles are included. No Vite development server is part of the runtime.

On hosts with UIDs or GIDs above 999999, use `fakeroot -- cargo tauri build` for the last build step. The `ar` member headers written by the CLI can overflow their ownership fields on these hosts, despite a successful CLI exit. The package audit checks the Debian reader, installed-file checksums, desktop launchers and extracted AppImage contents under a private temporary directory. No installation or FUSE mount is needed.

## Operator inputs

The default roots are `~/projects/autoresearcher` and `~/projects/formal-math-papers`. Pass `--ar-root` or `--papers-root` to change either checkout. An empty argument disables that archive. A missing configured checkout is an error. No databases are selected implicitly.

**Index verified HTML explicitly.** Inspect the intended packages before creating the index. Run the following only as the trusted owner on the archive host.

```sh
bin/ar-observer --index-explorers
```

The indexer writes a new `0600` file at `~/.local/state/ar-observer/explorers-manifest.json`. It refuses to overwrite an existing file. To review changes use `--manifest` with a fresh path, compare the index with the prior one and provide the reviewed file to the daemon at startup. The daemon never generates or updates the trusted index. Without a manifest the graph remains available for valid sources and HTML is disabled. A changed HTML file fails with HTTP 409, even when the challenge hashes still match.

**Authenticate the owner.** The production listener is `~/.local/state/ar-observer/serve.sock`, a `0600` filesystem socket in an owner-only `0700` directory. The daemon will not replace an existing socket. A trusted Tailscale Serve proxy must strip client identity headers, supply the authenticated login and restrict access to the owner. Configure `--owner-login` to the exact login. The middleware checks the underlying Unix connection before accepting that header. Browser connections rely on this trusted authenticated proxy.

As an alternative or additional credential, provision a single nonempty printable ASCII bearer token without spaces in `~/.config/autoresearcher/observer.token`, owned by the current user with mode `0600`. On the daemon, `--token-file` changes its path and an empty path disables bearer auth. The daemon reads the file at startup. The desktop reads its local file in Rust on each request or stream connection. The token is never a URL, JavaScript setting or browser storage value.

**Choose trusted databases.** Supply one `--db-root` (default `<ar-root>/state`) and repeat `--db` for each operator-selected database. Both relative paths and absolute paths strictly inside this root work. For example, given a private writer directory, an indexed checkout and a configured credential, the local foreground daemon can be started with

```sh
bin/ar-observer --owner-login "$OBSERVER_OWNER_LOGIN" \
  --db-root "$TRUSTED_DB_DIRECTORY" --db telemetry.db
```

The root and all components down to the parent must be real owner-owned directories without group or world write permission. The root is pinned. Database, WAL, SHM and rollback journal names must resolve to regular files through it. A group-writable checkout is unsuitable even when the DB itself is private. The invariant excludes unprivileged pathname replacement while the pure-Go SQLite driver (`modernc.org/sqlite`) opens siblings by name. Never loosen the check to read a shared writer directory.

Each active device and inode has one persistent pure-Go SQLite read-only handle (`mode=ro`, `PRAGMA query_only(1)`, `PRAGMA busy_timeout(2000)`). Cleanly checkpointed, closed WAL databases (WAL header with absent `-wal`/`-shm`) are read via an ephemeral uncached `mode=ro&immutable=1` handle bracketed by pre/post `Lstat` + header + sidecar checks so reading never creates `-wal`/`-shm` files; dirty WAL databases (present `-wal` without `-shm`) never use `immutable=1` and remain stale without creating files. Adapter queries materialize bounded rows in a SQLite temp B-tree on the first `sqlite3_step` while `modernc.org/sqlite`'s 1000-instruction progress handler is armed, share a default 500 ms per-read context budget, and reject cells or JSON rows exceeding 1 MiB inside SQLite before Go allocation. An incomplete pair, locking, oversized cell or slow query results in a stale reading. Old readings cannot be attributed to a replacement inode. Losing the owner-only invariant revokes the cached rows.

Development TCP requires `--dev-loopback-only` with a literal loopback address, an owner token and a process outside a systemd service (interactive login and desktop scopes are allowed without service environment markers). Its default address is `127.0.0.1:0`. Tailscale identity headers are ignored on all TCP connections. No route accepts a client-supplied database path or bearer query.

## Desktop and browser

The desktop ships with the placeholder `https://observer.tailnet.ts.net:8447`. Set your actual origin in `observer.url` before connecting. The connection control accepts an HTTPS host under `.ts.net` with an explicit port or `http://127.0.0.1:<port>`. Session changes expire on exit. An optional `0600` owner file at `~/.config/autoresearcher/observer.url` selects a different initial origin under the same rules. System certificate and hostname verification remain enabled. Redirects and inherited proxy routing are disabled.

The main WebView loads bundled assets only. A Tauri app-command ACL and a local capability scoped exclusively to `main` authorize the Rust transport and native controls. Rust fetches the manifest digest separately, verifies the HTML again and serves one document of at most 8 MiB from an ephemeral `127.0.0.1` listener. Only the current 256-bit random path is valid. Changing documents or closing the viewer revokes the old path. The separate `explorer-viewer` uses a top-level external HTTP URL, no Tauri capabilities, native GTK controls and a sandbox CSP. It cannot initiate external navigation or downloads. The privileged page never embeds archive iframes. Browser mode uses a same-site iframe with an opaque sandbox origin, inline archive scripting and a no-referrer policy.

| Authenticated GET | Result |
| --- | --- |
| `/api/snapshot` | Latest metrics, source status, terminal identifiers, archives and up to 150 recent events |
| `/api/events` | SSE with `server_epoch:sequence` cursors, 500-event replay, resnapshot on epoch, generation or history gaps, and 64 slots per client |
| `/api/archives/{opaque_id}/graph` | Lean source declarations and identifier references, with ambiguous and cyclic links omitted |
| `/api/archives/{opaque_id}/manifest` | Opaque ID and pinned HTML SHA-256 only |
| `/explorers/{opaque_id}/index.html` | Digest-checked, sandboxed archived HTML |
| `/api/herdr/{addr}/tail` | Fresh authorization and one sanitized read, capped at 200 lines and 16 KiB |

Sampling checks databases once per second, Herdr every four seconds and archives every thirty seconds. A tail always obtains a new `hc ls --json` result under ten seconds old and checks the canonical working directory before `hc read`. Failure hides the terminal list and disables reads. Terminal text never enters SSE, the snapshot, server logs or a persistent client cache.

## Reading the data

- `lemma_events` comparator passes are legacy events. A matching, unambiguous verified v6 receipt can establish a target. Discovery resolves the repo-relative challenge inside the pinned root and reuses the offline Explorer's receipt and source checks.
- `candidate_events` supplies generated columns and payload evidence. Verified identities are deduplicated by track, challenge SHA-256 and target. Only explicit candidate `PASS_NOVEL` gates count as novelty passes. Dry runs are excluded. Compile errors take precedence over zero sorry counts.
- Apollo uses total hits divided by total attempts. The median considers only positive REPL latencies for `verify` and `tactic`. Missing measurements render as em dashes. Recent activity counts distinct run or candidate IDs with an event in the past two minutes. The v6 sources provide no signed owner attestation, so the field reads `unknown / manual`.
- Papers use `2026-*/lean/specs.sha256`, their challenge files, `REFEREE_AUDIT_*.md` and `explorer/index.html`. Specification hashes and recorded referee verdicts have separate labels. Solution files are included for navigation, with independent source digests for cache invalidation. Graph edges describe source references only.

Use Alt+1, Alt+2 and Alt+3 to switch views. Tab reaches the graph, list, filters, controls and scrollable source. Use the arrow keys between graph nodes and Enter or Space to select. Escape closes a dialog. Terminal output is fetched only when Read tail is requested.

## Local regression audits

```sh
go vet ./internal/observer/... ./internal/explorer/... ./cmd/ar-observer/...
(cd apps/observer/src-tauri && cargo fmt --check && cargo test --locked)
(cd apps/observer/src-tauri && cargo clippy --locked --all-targets --features custom-protocol,native-probe -- -D warnings)
npm --prefix apps/observer run audit:browser
OBSERVER_AUDIT_TLS=1 bash apps/observer/audit/desktop.sh x11 1 probe
OBSERVER_AUDIT_TLS=1 bash apps/observer/audit/desktop.sh wayland 2 probe
bash apps/observer/audit/desktop.sh x11 1
bash apps/observer/audit/desktop.sh x11 2
bash apps/observer/audit/desktop.sh wayland 1
bash apps/observer/audit/desktop.sh wayland 2
```

For the executable tests the optional third argument is an absolute path or one relative to `apps/observer`. The desktop harness requires Xvfb, D-Bus, Openbox, Weston, xdotool, ffmpeg and OpenSSL. It uses an isolated X display and, for Wayland, a nested Weston session. Real pointer input and window geometry are checked, including all eight resize directions at both scale factors. X11 also exercises the native controls on the isolated viewer. Suspension is simulated only on the test process, with an interrupted stream and a commit on an isolated database. The host never sleeps.

The audit checkout paths can be set through `AR_CHECKOUT` and `PAPERS_CHECKOUT`. The integration fixtures expect the v6 showcase and the 2026 papers, including the graph conjectures package. The harness stages byte-checked copies of closed, checkpointed SQLite files in private `.audit` directories, holds writer connections to those copies and opens the actual archives read-only. It refuses live source databases with WAL sidecars. An ephemeral loopback adapter forwards authentication to the real Go Unix socket and strips identity headers. Local test credentials and temporary TLS keys are removed at shutdown. The optional TLS probe uses a test-only loopback DNS override with a private test CA, without changing the system trust store.

The WebKitGTK probe checks a real archive click, the actual registered command and invoke key, two rejected JavaScript IPC paths, orthogonal label and origin checks in Tauri's dispatcher, the command counter, both CSP network violations and SSE resume. Probe instrumentation is excluded from the release app. The browser audit writes its JSON report and PNGs to `/tmp/ar-live-observer-shots/`, including idle, stale, disconnected, changed-source and Herdr-unavailable states. A separate mixed-schema fixture checks null measurements, repeated target identity, novelty evidence and recovery from a real exclusive lock. The browser tests distinguish an ordinary SSE retry with a cursor from reopening a closed stream. The audit also checks the rendered font families, palette, lighting indicators and terracotta coverage. Live service activation, Tailscale routing, physical suspend and independent cross-family review are separate operator work.
