CREATE TABLE IF NOT EXISTS candidate_events (
 id INTEGER PRIMARY KEY,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 payload TEXT NOT NULL CHECK(json_valid(payload)),
 track TEXT AS (payload->>'track') NOT NULL,
 candidate_id TEXT AS (payload->>'candidate_id') NOT NULL,
 gate_id INTEGER AS (payload->>'gate_id') REFERENCES candidate_events(id),
 verdict TEXT AS (payload->>'$.verdict.verdict'),
 outcome TEXT AS (payload->>'outcome'),
 wall_ms REAL AS (payload->>'wall_ms'),
 tokens_in INTEGER AS (payload->>'tokens_in'),
 tokens_out INTEGER AS (payload->>'tokens_out'),
 cost_usd REAL AS (payload->>'cost_usd'),
 lean_attempts INTEGER AS (payload->>'lean_attempts'),
 sorry_before INTEGER AS (payload->>'sorry_before'),
 sorry_after INTEGER AS (payload->>'sorry_after')
);

CREATE TABLE IF NOT EXISTS runs (
    run_id TEXT PRIMARY KEY,
    track TEXT NOT NULL DEFAULT '',
    problem_id TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running',
    waves_completed INTEGER NOT NULL DEFAULT 0,
    total_cost_usd REAL NOT NULL DEFAULT 0.0,
    best_score REAL NOT NULL DEFAULT 0.0
);

CREATE TABLE IF NOT EXISTS lemma_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id TEXT NOT NULL,
    track TEXT NOT NULL DEFAULT '',
    problem_id TEXT NOT NULL DEFAULT '',
    wave INTEGER NOT NULL DEFAULT 0,
    stage TEXT NOT NULL DEFAULT '',
    lemma_name TEXT NOT NULL DEFAULT '',
    tokens_in INTEGER NOT NULL DEFAULT 0,
    tokens_out INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0.0,
    sorry_before INTEGER NOT NULL DEFAULT 0,
    sorry_after INTEGER NOT NULL DEFAULT 0,
    sorry_velocity REAL NOT NULL DEFAULT 0.0,
    pass_at_k REAL NOT NULL DEFAULT 0.0,
    tactic_cascade_hits INTEGER NOT NULL DEFAULT 0,
    tactic_cascade_attempts INTEGER NOT NULL DEFAULT 0,
    tactic_cascade_hit_rate REAL NOT NULL DEFAULT 0.0,
    repl_latency_ms REAL NOT NULL DEFAULT 0.0,
    repair_rounds INTEGER NOT NULL DEFAULT 0,
    pruned_branches INTEGER NOT NULL DEFAULT 0,
    comparator_pass INTEGER NOT NULL DEFAULT 0,
    loc_before INTEGER NOT NULL DEFAULT 0,
    loc_after INTEGER NOT NULL DEFAULT 0,
    compression_ratio REAL NOT NULL DEFAULT 0.0,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'legacy_unattested'
);
