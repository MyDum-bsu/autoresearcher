"""First-class SQLite + append-only JSONL telemetry storage for Autoresearcher v6.

Uses Python's built-in sqlite3 module in WAL mode so both Python pipelines and the
zero-dependency Go `ar-v6` binary share one exact schema without cgo or network deps.

Atomicity guarantee (P1-10):
  `log_event` performs `INSERT OR IGNORE INTO runs`, `INSERT INTO lemma_events`, and
  `UPDATE runs` inside ONE SINGLE SQLite connection and ONE `BEGIN IMMEDIATE ... COMMIT`
  transaction, rolling back completely on any SQLite failure before appending to JSONL.
"""

from __future__ import annotations

import datetime as dt
import json
import pathlib
import sqlite3
import statistics
from typing import Any

SCHEMA_SQL = """
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=5000;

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
    created_at TEXT NOT NULL
);
"""


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def jsonl_path_for(db_path: pathlib.Path) -> pathlib.Path:
    if db_path.suffix == ".db":
        return db_path.with_suffix(".jsonl")
    return pathlib.Path(str(db_path) + ".jsonl")


def connect(db_path: pathlib.Path) -> sqlite3.Connection:
    db_path.parent.mkdir(parents=True, exist_ok=True)
    # isolation_level=None puts sqlite3 in explicit-transaction mode so BEGIN IMMEDIATE / COMMIT / ROLLBACK
    # are controlled strictly and deterministically without implicit driver auto-transactions.
    conn = sqlite3.connect(str(db_path), timeout=15.0, isolation_level=None)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA busy_timeout=5000")
    conn.execute("PRAGMA journal_mode=WAL")
    conn.executescript(SCHEMA_SQL)
    conn.execute("PRAGMA busy_timeout=5000")
    return conn


def _upsert_run_in_tx(
    conn: sqlite3.Connection,
    *,
    run_id: str,
    track: str,
    problem_id: str,
    status: str,
    waves_completed: int,
    total_cost_usd: float,
    best_score: float,
    finished_at: str,
    now: str,
) -> None:
    conn.execute(
        """
        INSERT OR IGNORE INTO runs(
            run_id, track, problem_id, started_at, finished_at,
            status, waves_completed, total_cost_usd, best_score
        ) VALUES (?, ?, ?, ?, ?, ?, 0, 0.0, 0.0)
        """,
        (run_id, track, problem_id, now, finished_at, status),
    )
    conn.execute(
        """
        UPDATE runs
        SET track = CASE WHEN ? != '' THEN ? ELSE track END,
            problem_id = CASE WHEN ? != '' THEN ? ELSE problem_id END,
            status = ?,
            waves_completed = MAX(waves_completed, ?),
            total_cost_usd = total_cost_usd + ?,
            best_score = MAX(best_score, ?),
            finished_at = CASE WHEN ? != '' THEN ? ELSE finished_at END
        WHERE run_id = ?
        """,
        (
            track,
            track,
            problem_id,
            problem_id,
            status,
            int(waves_completed),
            float(total_cost_usd),
            float(best_score),
            finished_at,
            finished_at,
            run_id,
        ),
    )


def upsert_run(
    db_path: pathlib.Path,
    *,
    run_id: str,
    track: str = "",
    problem_id: str = "",
    status: str = "running",
    waves_completed: int = 0,
    total_cost_usd: float = 0.0,
    best_score: float = 0.0,
    finished_at: str = "",
) -> None:
    now = utc_now()
    conn = connect(db_path)
    try:
        conn.execute("BEGIN IMMEDIATE")
        try:
            _upsert_run_in_tx(
                conn,
                run_id=run_id,
                track=track,
                problem_id=problem_id,
                status=status,
                waves_completed=waves_completed,
                total_cost_usd=total_cost_usd,
                best_score=best_score,
                finished_at=finished_at,
                now=now,
            )
            conn.execute("COMMIT")
        except BaseException:
            if conn.in_transaction:
                conn.execute("ROLLBACK")
            raise
    finally:
        conn.close()


def log_event(db_path: pathlib.Path, event: dict[str, Any]) -> dict[str, Any]:
    now = event.get("created_at") or utc_now()
    run_id = str(event.get("run_id") or "default-run")
    track = str(event.get("track") or "")
    problem_id = str(event.get("problem_id") or "")
    wave = int(event.get("wave") or 0)
    stage = str(event.get("stage") or "")
    lemma_name = str(event.get("lemma_name") or "")
    tokens_in = int(event.get("tokens_in") or 0)
    tokens_out = int(event.get("tokens_out") or 0)
    cost_usd = float(event.get("cost_usd") or 0.0)
    sorry_before = int(event.get("sorry_before") or 0)
    sorry_after = int(event.get("sorry_after") or 0)
    if "sorry_velocity" in event and event["sorry_velocity"] is not None:
        sorry_velocity = float(event["sorry_velocity"])
    else:
        sorry_velocity = float(sorry_before - sorry_after)
    pass_at_k = float(event.get("pass_at_k") or 0.0)
    cascade_hits = int(event.get("tactic_cascade_hits") or 0)
    cascade_attempts = int(event.get("tactic_cascade_attempts") or 0)
    if "tactic_cascade_hit_rate" in event and event["tactic_cascade_hit_rate"] is not None:
        cascade_hit_rate = float(event["tactic_cascade_hit_rate"])
    elif cascade_attempts > 0:
        cascade_hit_rate = round(cascade_hits / cascade_attempts, 6)
    else:
        cascade_hit_rate = 0.0
    repl_latency_ms = float(event.get("repl_latency_ms") or 0.0)
    repair_rounds = int(event.get("repair_rounds") or 0)
    pruned_branches = int(event.get("pruned_branches") or 0)
    comparator_pass = 1 if bool(event.get("comparator_pass")) else 0
    loc_before = int(event.get("loc_before") or 0)
    loc_after = int(event.get("loc_after") or 0)
    if "compression_ratio" in event and event["compression_ratio"] is not None:
        compression_ratio = float(event["compression_ratio"])
    elif loc_before > 0 and loc_after > 0:
        compression_ratio = round(loc_after / loc_before, 6)
    else:
        compression_ratio = 0.0
    notes = str(event.get("notes") or "")
    run_status = str(event.get("run_status") or "active")
    best_score = float(event.get("best_score") or pass_at_k)

    # P1-10: Execute runs upsert AND lemma_events insert inside ONE SINGLE SQLite connection
    # and ONE atomic `BEGIN IMMEDIATE ... COMMIT` transaction (full rollback on any error).
    conn = connect(db_path)
    try:
        conn.execute("BEGIN IMMEDIATE")
        try:
            _upsert_run_in_tx(
                conn,
                run_id=run_id,
                track=track,
                problem_id=problem_id,
                status=run_status,
                waves_completed=wave,
                total_cost_usd=cost_usd,
                best_score=best_score,
                finished_at="",
                now=now,
            )
            cur = conn.execute(
                """
                INSERT INTO lemma_events(
                    run_id, track, problem_id, wave, stage, lemma_name,
                    tokens_in, tokens_out, cost_usd, sorry_before, sorry_after,
                    sorry_velocity, pass_at_k, tactic_cascade_hits,
                    tactic_cascade_attempts, tactic_cascade_hit_rate,
                    repl_latency_ms, repair_rounds, pruned_branches,
                    comparator_pass, loc_before, loc_after, compression_ratio,
                    notes, created_at
                ) VALUES (
                    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
                )
                """,
                (
                    run_id,
                    track,
                    problem_id,
                    wave,
                    stage,
                    lemma_name,
                    tokens_in,
                    tokens_out,
                    cost_usd,
                    sorry_before,
                    sorry_after,
                    sorry_velocity,
                    pass_at_k,
                    cascade_hits,
                    cascade_attempts,
                    cascade_hit_rate,
                    repl_latency_ms,
                    repair_rounds,
                    pruned_branches,
                    comparator_pass,
                    loc_before,
                    loc_after,
                    compression_ratio,
                    notes,
                    now,
                ),
            )
            event_id = int(cur.lastrowid or 0)
            conn.execute("COMMIT")
        except BaseException:
            if conn.in_transaction:
                conn.execute("ROLLBACK")
            raise
    finally:
        conn.close()

    record = {
        "id": event_id,
        "run_id": run_id,
        "track": track,
        "problem_id": problem_id,
        "wave": wave,
        "stage": stage,
        "lemma_name": lemma_name,
        "tokens_in": tokens_in,
        "tokens_out": tokens_out,
        "cost_usd": cost_usd,
        "sorry_before": sorry_before,
        "sorry_after": sorry_after,
        "sorry_velocity": sorry_velocity,
        "pass_at_k": pass_at_k,
        "tactic_cascade_hits": cascade_hits,
        "tactic_cascade_attempts": cascade_attempts,
        "tactic_cascade_hit_rate": cascade_hit_rate,
        "repl_latency_ms": repl_latency_ms,
        "repair_rounds": repair_rounds,
        "pruned_branches": pruned_branches,
        "comparator_pass": bool(comparator_pass),
        "loc_before": loc_before,
        "loc_after": loc_after,
        "compression_ratio": compression_ratio,
        "notes": notes,
        "created_at": now,
    }
    jpath = jsonl_path_for(db_path)
    jpath.parent.mkdir(parents=True, exist_ok=True)
    with jpath.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(record, sort_keys=True) + "\n")
    return record


def _summarize_rows(rows: list[sqlite3.Row]) -> dict[str, Any]:
    total = len(rows)
    hits = sum(int(r["tactic_cascade_hits"]) for r in rows)
    attempts = sum(int(r["tactic_cascade_attempts"]) for r in rows)
    hit_rate = round(hits / attempts, 6) if attempts > 0 else 0.0
    latencies = [float(r["repl_latency_ms"]) for r in rows if float(r["repl_latency_ms"]) > 0]
    median_lat = round(statistics.median(latencies), 3) if latencies else 0.0
    comp_ratios = [float(r["compression_ratio"]) for r in rows if float(r["compression_ratio"]) > 0]
    avg_comp = round(sum(comp_ratios) / len(comp_ratios), 6) if comp_ratios else 1.0
    sorry_burned = sum(max(0, int(r["sorry_before"]) - int(r["sorry_after"])) for r in rows)
    sorry_vel = round(sorry_burned / total, 4) if total > 0 else 0.0
    total_cost = round(sum(float(r["cost_usd"]) for r in rows), 6)
    proved = sum(1 for r in rows if int(r["comparator_pass"]) == 1)
    cost_per_proved = round(total_cost / proved, 6) if proved > 0 else total_cost
    pruned = sum(int(r["pruned_branches"]) for r in rows)
    pruning_rate = round(pruned / max(1, total + pruned), 6)
    pass_rate = round(proved / total, 6) if total > 0 else 0.0
    return {
        "total_events": total,
        "proved_lemmas": proved,
        "proved_units": proved,
        "comparator_passed": proved,
        "sorry_burned": sorry_burned,
        "sorry_velocity": sorry_vel,
        "tactic_cascade_hits": hits,
        "tactic_cascade_attempts": attempts,
        "tactic_cascade_hit_rate": hit_rate,
        "median_repl_latency_ms": median_lat,
        "avg_compression_ratio": avg_comp,
        "total_cost_usd": total_cost,
        "cost_per_proved_lemma": cost_per_proved,
        "total_pruned_branches": pruned,
        "pruning_rate": pruning_rate,
        "pass_rate": pass_rate,
    }


def build_report(db_path: pathlib.Path) -> dict[str, Any]:
    conn = connect(db_path)
    try:
        run_count = int(conn.execute("SELECT COUNT(*) FROM runs").fetchone()[0])
        rows = conn.execute("SELECT * FROM lemma_events ORDER BY id ASC").fetchall()
    finally:
        conn.close()

    summary = _summarize_rows(rows)
    by_track: dict[str, list[sqlite3.Row]] = {}
    for row in rows:
        t = str(row["track"] or "unassigned")
        by_track.setdefault(t, []).append(row)

    per_track = {track: _summarize_rows(trows) for track, trows in sorted(by_track.items())}
    recent_events = [
        {
            "id": int(r["id"]),
            "run_id": r["run_id"],
            "track": r["track"],
            "problem_id": r["problem_id"],
            "wave": int(r["wave"]),
            "stage": r["stage"],
            "lemma_name": r["lemma_name"],
            "sorry_before": int(r["sorry_before"]),
            "sorry_after": int(r["sorry_after"]),
            "tactic_cascade_hits": int(r["tactic_cascade_hits"]),
            "tactic_cascade_attempts": int(r["tactic_cascade_attempts"]),
            "tactic_cascade_hit_rate": float(r["tactic_cascade_hit_rate"]),
            "repl_latency_ms": float(r["repl_latency_ms"]),
            "pruned_branches": int(r["pruned_branches"]),
            "comparator_pass": bool(int(r["comparator_pass"])),
            "loc_before": int(r["loc_before"]),
            "loc_after": int(r["loc_after"]),
            "compression_ratio": float(r["compression_ratio"]),
            "created_at": r["created_at"],
        }
        for r in rows[-50:]
    ]

    return {
        "schema_version": "ar-v6.telemetry.v1",
        "db_path": str(db_path),
        "jsonl_path": str(jsonl_path_for(db_path)),
        "total_runs": run_count,
        **summary,
        "per_track": per_track,
        "events": recent_events,
    }
