import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { createServer, request } from 'node:http'
import { homedir } from 'node:os'
import { basename, join, resolve } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'

const app = fileURLToPath(new URL('..', import.meta.url))
const bin = resolve(app, '../../bin/ar-observer')
const scratch = resolve(app, '.audit')
const ar = process.env.AR_CHECKOUT ?? join(homedir(), 'projects/autoresearcher')
const papers = process.env.PAPERS_CHECKOUT ?? join(homedir(), 'projects/formal-math-papers')
export const shots = '/tmp/ar-live-observer-shots'
mkdirSync(shots, { recursive: true, mode: 0o700 })
mkdirSync(scratch, { recursive: true, mode: 0o700 })

// Copy only a closed, checkpointed database. Never open SQLite or create WAL
// files in a writer's checkout. The audit exercises the exact owner-root gate.
function stage(src, dir) {
  const before = statSync(src)
  assert(!existsSync(src + '-wal') && !existsSync(src + '-shm'), 'Refusing a live, non-checkpointed source')
  const name = basename(src)
  const file = join(dir, name)
  copyFileSync(src, file)
  assert(!existsSync(src + '-wal') && !existsSync(src + '-shm') && statSync(src).mtimeMs === before.mtimeMs)
  assert(readFileSync(file).equals(readFileSync(src)))
  chmodSync(file, 0o600)
  const db = new DatabaseSync(file)
  db.exec('PRAGMA journal_mode=WAL')
  const total = db.prepare("SELECT COUNT(*) n FROM lemma_events WHERE stage != 'loop_dry_run'").get().n
  return { db, name, total }
}

// Cross-check the live API with a separate SQLite implementation. This view
// operates only on copies of the v6 ledger and exposes aggregate values.
function legacyMetrics(files) {
  const counts = { events:0, legacy_comparator_events:0, compile_errors:0, hits:0, attempts:0 }
  const delays = []
  for (const { db } of files) {
    const source = " FROM lemma_events WHERE stage != 'loop_dry_run'"
    const row = db.prepare(`SELECT COUNT(*) events,
      SUM(comparator_pass = 1 AND instr(upper(notes),'COMPILE_ERROR')=0) legacy_comparator_events,
      SUM(instr(upper(notes),'COMPILE_ERROR')>0) compile_errors,
      SUM(tactic_cascade_hits) hits,SUM(tactic_cascade_attempts) attempts` + source).get()
    for (const key of Object.keys(counts)) counts[key] += row[key] ?? 0
    const query = "SELECT repl_latency_ms ms" + source + " AND stage IN ('tactic','verify') AND repl_latency_ms>0"
    for (const { ms } of db.prepare(query).iterate()) delays.push(ms)
  }
  delays.sort((a,b)=>a-b)
  const n = delays.length
  return {
    events: counts.events, legacy_comparator_events:counts.legacy_comparator_events, compile_errors:counts.compile_errors,
    apollo_hit_rate:counts.attempts ? counts.hits/counts.attempts : null,
    median_repl_latency_ms:n ? (delays[Math.floor((n-1)/2)] + delays[Math.floor(n/2)])/2 : null,
  }
}

// Independent mixed-schema fixture for testing null metrics and real lock
// contention in Chromium. No write operations target archive checkouts.
function mixed(dir) {
  const name = 'dual-schema.db'
  const db = new DatabaseSync(join(dir, name))
  db.exec(`PRAGMA journal_mode=DELETE;
    CREATE TABLE lemma_events(id INTEGER PRIMARY KEY, created_at TEXT, track TEXT, stage TEXT,
      lemma_name TEXT, comparator_pass INTEGER, sorry_after INTEGER);
    INSERT INTO lemma_events VALUES (1,'2026-12-01T12:00:00Z','track1','verify','legacy_only',1,0);
    CREATE TABLE candidate_events(
      id INTEGER PRIMARY KEY, created_at TEXT, payload TEXT,
      track TEXT AS (payload->>'track'), candidate_id TEXT AS (payload->>'candidate_id'),
      gate_id INTEGER AS (payload->>'gate_id'), verdict TEXT AS (payload->>'$.verdict.verdict'),
      outcome TEXT AS (payload->>'outcome'), wall_ms REAL AS (payload->>'wall_ms'),
      tokens_in INTEGER AS (payload->>'tokens_in'), tokens_out INTEGER AS (payload->>'tokens_out'),
      cost_usd REAL AS (payload->>'cost_usd'), lean_attempts INTEGER AS (payload->>'lean_attempts'),
      sorry_before INTEGER AS (payload->>'sorry_before'), sorry_after INTEGER AS (payload->>'sorry_after'));`)
  const insert = db.prepare('INSERT INTO candidate_events(created_at, payload) VALUES (?,?)')
  const candidate = { track:'track1', candidate_id:'candidate_42' }
  const gate = { verdict:'PASS_NOVEL', reason:'Distinct statement', evidence:['review_record_42'] }
  insert.run('2026-12-01T12:01:00Z', JSON.stringify({ ...candidate, verdict:gate }))
  for (const time of ['12:02:00','12:03:00']) {
    insert.run('2026-12-01T' + time + 'Z', JSON.stringify({ ...candidate, gate_id:1, target:'bounded_sum',
      challenge_sha256:'a'.repeat(64), outcome:'verified', tokens_in:0, sorry_after:0, wall_ms:18.5 }))
  }
  return { db, name, total:4 }
}

// The host harness itself runs in a systemd service cgroup. Exercise the real
// production UDS and leave systemd and Tailscale untouched. The ephemeral
// bridge passes the browser's HTTP authorization through without elevating it.
export async function session(mode = 'real') {
  const dir = mkdtempSync(join(scratch, 's-'))
  chmodSync(dir, 0o700)
  const socket = join(dir, 's')
  const manifest = join(dir, 'explorers-manifest.json')
  const credential = join(dir, 'observer.token')
  const secret = randomBytes(32).toString('hex')
  writeFileSync(credential, secret + '\n', { mode: 0o600 })
  const roots = ['--ar-root', mode === 'real' ? ar : '', '--papers-root', mode === 'real' ? papers : '']
  if (mode === 'changed') {
    const packagePath = join(dir, '2026-altered/lean/Demo')
    mkdirSync(packagePath, { recursive: true, mode: 0o700 })
    writeFileSync(join(packagePath,'Challenge.lean'), 'def changed := True\n')
    writeFileSync(join(packagePath,'../specs.sha256'), '0'.repeat(64) + '  Demo/Challenge.lean\n')
    roots[3] = dir
  }
  const files = []
  const streams = new Set()
  const resumes = []
  let daemon, bridge, graphs = 0, snapshots = 0
  const stop = async () => {
    for (const res of streams) res.end()
    bridge?.closeAllConnections()
    bridge?.close()
    if (daemon && daemon.exitCode === null && daemon.signalCode === null) {
      const closed = once(daemon, 'exit')
      daemon.kill('SIGTERM')
      await closed
    }
    for (const { db } of files) db.close()
    rmSync(dir, { recursive: true, force: true })
  }
  try {
    if (mode === 'real') {
      files.push(stage(join(ar, 'out/v6_showcase/showcase_telemetry.db'), dir))
      for (let track = 1; track <= 5; track++) {
        const file = join(ar, 'state/live_tracks/track' + track + '_telemetry.db')
        if (existsSync(file)) files.push(stage(file, dir))
      }
    }
    if (mode === 'mixed') files.push(mixed(dir))
    execFileSync(bin, [...roots, '--manifest', manifest, '--index-explorers'])
    const entries = JSON.parse(readFileSync(manifest))
    const dbArgs = files.flatMap(f => ['--db', f.name])
    if (mode === 'stale') dbArgs.push('--db', 'missing.db')
    const env = { ...process.env }
    if (mode !== 'real') env.PATH = dir
    daemon = spawn(bin, ['--socket', socket, '--token-file', credential, '--db-root', dir,
      '--manifest', manifest, ...roots, ...dbArgs], { env, stdio: ['ignore', 'ignore', 'inherit'] })
    for (let i = 0; i < 100 && !existsSync(socket) && daemon.exitCode == null; i++) await delay(50)
    assert.equal(statSync(socket).mode & 0o777, 0o600)
    const proxy = (req, res) => {
      const headers = { ...req.headers }
      if (req.url.endsWith('/graph')) graphs++
      if (req.url === '/api/snapshot') snapshots++
      if (req.url === '/api/events' && headers['last-event-id']) resumes.push(headers['last-event-id'])
      for (const h of Object.keys(headers)) if (h.startsWith('tailscale-')) delete headers[h]
      const upstream = request({ socketPath: socket, method: req.method, path: req.url, headers }, response => {
        res.writeHead(response.statusCode, response.headers)
        if (req.url === '/api/events') streams.add(res)
        response.pipe(res)
      })
      upstream.on('error', () => { if (!res.headersSent) res.writeHead(502); res.end() })
      res.on('close', () => { streams.delete(res); upstream.destroy() })
      req.pipe(upstream)
    }
    bridge = createServer(proxy)
    bridge.listen(0, '127.0.0.1')
    await once(bridge, 'listening')
    const url = 'http://127.0.0.1:' + bridge.address().port
    const headers = { Authorization: 'Bearer ' + secret }
    const read = (path = '/api/snapshot') => fetch(url + path, { headers })
    let snapshot
    for (let i = 0; i < 110; i++) {
      const r = await read()
      if (r.ok) {
        snapshot = await r.json()
        if (mode !== 'real' || snapshot.herdr_ok) break
      }
      await delay(50)
    }
    assert(snapshot)
    assert.equal((await fetch(url + '/api/snapshot')).status, 403)
    assert.equal(snapshot.metrics.events, files.reduce((sum, f) => sum + f.total, 0))
    assert.equal(snapshot.stale, mode === 'stale')
    return {
      url, headers, credential, entries, snapshot, stop, dir, read, resumes, proxy,
      verifyLegacyMetrics() {
        assert.equal(mode,'real')
        const expected = legacyMetrics(files)
        for (const [key,value] of Object.entries(expected)) assert.equal(snapshot.metrics[key],value,key)
      },
      graphRequests() { return graphs },
      snapshotRequests() { return snapshots },
      connected() { return streams.size > 0 },
      disconnect() { for (const res of streams) res.end() },
      acquireLock() { assert.equal(mode, 'mixed'); files[0].db.exec('BEGIN EXCLUSIVE') },
      releaseLock() { assert.equal(mode, 'mixed'); files[0].db.exec('COMMIT') },
      addEvent() {
        files[0].db.exec("INSERT INTO lemma_events(run_id,track,stage,lemma_name,created_at,notes) VALUES ('audit','track1','verify','audit_stream_check',strftime('%Y-%m-%dT%H:%M:%fZ','now'),'COMPILE_ERROR')")
      },
    }
  } catch (error) {
    await stop()
    throw error
  }
}
