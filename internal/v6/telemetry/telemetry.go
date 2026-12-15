package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Event mirrors a single row in the lemma_events SQLite table and JSONL mirror.
type Event struct {
	ID                    int     `json:"id,omitempty"`
	RunID                 string  `json:"run_id"`
	Track                 string  `json:"track"`
	ProblemID             string  `json:"problem_id"`
	Wave                  int     `json:"wave"`
	Stage                 string  `json:"stage"`
	LemmaName             string  `json:"lemma_name"`
	TokensIn              int     `json:"tokens_in"`
	TokensOut             int     `json:"tokens_out"`
	CostUSD               float64 `json:"cost_usd"`
	SorryBefore           int     `json:"sorry_before"`
	SorryAfter            int     `json:"sorry_after"`
	SorryVelocity         float64 `json:"sorry_velocity"`
	PassAtK               float64 `json:"pass_at_k"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64 `json:"tactic_cascade_hit_rate"`
	ReplLatencyMS         float64 `json:"repl_latency_ms"`
	RepairRounds          int     `json:"repair_rounds"`
	PrunedBranches        int     `json:"pruned_branches"`
	ComparatorPass        bool    `json:"comparator_pass"`
	LOCBefore             int     `json:"loc_before"`
	LOCAfter              int     `json:"loc_after"`
	CompressionRatio      float64 `json:"compression_ratio"`
	Notes                 string  `json:"notes"`
	CreatedAt             string  `json:"created_at,omitempty"`
}

// TrackSummary aggregates telemetry metrics for a single research track.
type TrackSummary struct {
	TotalEvents           int     `json:"total_events"`
	ProvedLemmas          int     `json:"proved_lemmas"`
	ProvedUnits           int     `json:"proved_units"`
	ComparatorPassed      int     `json:"comparator_passed"`
	SorryBurned           int     `json:"sorry_burned"`
	SorryVelocity         float64 `json:"sorry_velocity"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64 `json:"tactic_cascade_hit_rate"`
	MedianReplLatencyMS   float64 `json:"median_repl_latency_ms"`
	AvgCompressionRatio   float64 `json:"avg_compression_ratio"`
	TotalCostUSD          float64 `json:"total_cost_usd"`
	CostPerProvedLemma    float64 `json:"cost_per_proved_lemma"`
	TotalPrunedBranches   int     `json:"total_pruned_branches"`
	PruningRate           float64 `json:"pruning_rate"`
	PassRate              float64 `json:"pass_rate"`
}

// Report represents the aggregate + per-track telemetry report.
type Report struct {
	SchemaVersion         string                  `json:"schema_version"`
	DBPath                string                  `json:"db_path"`
	JSONLPath             string                  `json:"jsonl_path"`
	TotalRuns             int                     `json:"total_runs"`
	TotalEvents           int                     `json:"total_events"`
	ProvedLemmas          int                     `json:"proved_lemmas"`
	ProvedUnits           int                     `json:"proved_units"`
	ComparatorPassed      int                     `json:"comparator_passed"`
	SorryBurned           int                     `json:"sorry_burned"`
	SorryVelocity         float64                 `json:"sorry_velocity"`
	TacticCascadeHits     int                     `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int                     `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64                 `json:"tactic_cascade_hit_rate"`
	MedianReplLatencyMS   float64                 `json:"median_repl_latency_ms"`
	AvgCompressionRatio   float64                 `json:"avg_compression_ratio"`
	TotalCostUSD          float64                 `json:"total_cost_usd"`
	CostPerProvedLemma    float64                 `json:"cost_per_proved_lemma"`
	TotalPrunedBranches   int                     `json:"total_pruned_branches"`
	PruningRate           float64                 `json:"pruning_rate"`
	PassRate              float64                 `json:"pass_rate"`
	PerTrack              map[string]TrackSummary `json:"per_track"`
	Events                []Event                 `json:"events"`
}

// Store provides thread-safe SQLite + JSONL telemetry persistence using stdlib-only Go
// backed by Python's built-in sqlite3 module (100% offline, zero external Go modules).
type Store struct {
	DBPath string
	Python string
	mu     sync.Mutex
}

// Open constructs a Store for dbPath.
func Open(dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, errors.New("telemetry db path is empty")
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	py := detectPython()
	return &Store{DBPath: abs, Python: py}, nil
}

func detectPython() string {
	if v := os.Getenv("AR_V6_PYTHON"); v != "" {
		return v
	}
	if wd, err := os.Getwd(); err == nil {
		dir := wd
		for {
			cand := filepath.Join(dir, ".venv", "bin", "python")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "python3"
}

const pySQLiteHelper = `
import datetime, json, pathlib, sqlite3, statistics, sys

SCHEMA = """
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

def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

def jsonl_path(db):
    p = pathlib.Path(db)
    return p.with_suffix(".jsonl") if p.suffix == ".db" else pathlib.Path(str(p) + ".jsonl")

def connect(db):
    p = pathlib.Path(db)
    p.parent.mkdir(parents=True, exist_ok=True)
    c = sqlite3.connect(str(p), timeout=15.0)
    c.row_factory = sqlite3.Row
    c.execute("PRAGMA busy_timeout=5000")
    c.execute("PRAGMA journal_mode=WAL")
    c.executescript(SCHEMA)
    c.execute("PRAGMA busy_timeout=5000")
    return c

def summarize(rows):
    total = len(rows)
    hits = sum(int(r["tactic_cascade_hits"]) for r in rows)
    attempts = sum(int(r["tactic_cascade_attempts"]) for r in rows)
    hit_rate = round(hits / attempts, 6) if attempts > 0 else 0.0
    lats = [float(r["repl_latency_ms"]) for r in rows if float(r["repl_latency_ms"]) > 0]
    med_lat = round(statistics.median(lats), 3) if lats else 0.0
    comps = [float(r["compression_ratio"]) for r in rows if float(r["compression_ratio"]) > 0]
    avg_comp = round(sum(comps) / len(comps), 6) if comps else 1.0
    sb = sum(max(0, int(r["sorry_before"]) - int(r["sorry_after"])) for r in rows)
    sv = round(sb / total, 4) if total > 0 else 0.0
    cost = round(sum(float(r["cost_usd"]) for r in rows), 6)
    proved = sum(1 for r in rows if int(r["comparator_pass"]) == 1)
    cpp = round(cost / proved, 6) if proved > 0 else cost
    pruned = sum(int(r["pruned_branches"]) for r in rows)
    prate = round(pruned / max(1, total + pruned), 6)
    pass_rate = round(proved / total, 6) if total > 0 else 0.0
    return {
        "total_events": total,
        "proved_lemmas": proved,
        "proved_units": proved,
        "comparator_passed": proved,
        "sorry_burned": sb,
        "sorry_velocity": sv,
        "tactic_cascade_hits": hits,
        "tactic_cascade_attempts": attempts,
        "tactic_cascade_hit_rate": hit_rate,
        "median_repl_latency_ms": med_lat,
        "avg_compression_ratio": avg_comp,
        "total_cost_usd": cost,
        "cost_per_proved_lemma": cpp,
        "total_pruned_branches": pruned,
        "pruning_rate": prate,
        "pass_rate": pass_rate,
    }

req = json.loads(sys.stdin.read())
op = req["op"]
db = req["db_path"]

if op == "log":
    ev = req["event"]
    now = ev.get("created_at") or utc_now()
    run_id = ev.get("run_id") or "default-run"
    track = ev.get("track") or ""
    prob = ev.get("problem_id") or ""
    wave = int(ev.get("wave") or 0)
    cost = float(ev.get("cost_usd") or 0.0)
    sb = int(ev.get("sorry_before") or 0)
    sa = int(ev.get("sorry_after") or 0)
    sv = float(ev["sorry_velocity"]) if ev.get("sorry_velocity") else float(sb - sa)
    hits = int(ev.get("tactic_cascade_hits") or 0)
    atts = int(ev.get("tactic_cascade_attempts") or 0)
    hr = float(ev["tactic_cascade_hit_rate"]) if ev.get("tactic_cascade_hit_rate") else (round(hits / atts, 6) if atts > 0 else 0.0)
    lb = int(ev.get("loc_before") or 0)
    la = int(ev.get("loc_after") or 0)
    cr = float(ev["compression_ratio"]) if ev.get("compression_ratio") else (round(la / lb, 6) if lb > 0 and la > 0 else 0.0)
    comp_pass = 1 if ev.get("comparator_pass") else 0
    with connect(db) as c:
        c.execute("BEGIN IMMEDIATE")
        c.execute(
            "INSERT OR IGNORE INTO runs(run_id, track, problem_id, started_at, finished_at, status, waves_completed, total_cost_usd, best_score) VALUES (?, ?, ?, ?, '', 'active', 0, 0.0, 0.0)",
            (run_id, track, prob, now),
        )
        c.execute(
            "UPDATE runs SET track = CASE WHEN ? != '' THEN ? ELSE track END, problem_id = CASE WHEN ? != '' THEN ? ELSE problem_id END, waves_completed = MAX(waves_completed, ?), total_cost_usd = total_cost_usd + ?, best_score = MAX(best_score, ?) WHERE run_id = ?",
            (track, track, prob, prob, wave, cost, float(ev.get("pass_at_k") or 0.0), run_id),
        )
        cur = c.execute(
            """INSERT INTO lemma_events(
                run_id, track, problem_id, wave, stage, lemma_name,
                tokens_in, tokens_out, cost_usd, sorry_before, sorry_after,
                sorry_velocity, pass_at_k, tactic_cascade_hits,
                tactic_cascade_attempts, tactic_cascade_hit_rate,
                repl_latency_ms, repair_rounds, pruned_branches,
                comparator_pass, loc_before, loc_after, compression_ratio,
                notes, created_at
            ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)""",
            (
                run_id, track, prob, wave, ev.get("stage") or "", ev.get("lemma_name") or "",
                int(ev.get("tokens_in") or 0), int(ev.get("tokens_out") or 0), cost,
                sb, sa, sv, float(ev.get("pass_at_k") or 0.0), hits, atts, hr,
                float(ev.get("repl_latency_ms") or 0.0), int(ev.get("repair_rounds") or 0),
                int(ev.get("pruned_branches") or 0), comp_pass, lb, la, cr,
                ev.get("notes") or "", now,
            ),
        )
        eid = int(cur.lastrowid or 0)
        c.commit()
    rec = dict(ev)
    rec.update({
        "id": eid, "run_id": run_id, "sorry_velocity": sv,
        "tactic_cascade_hit_rate": hr, "compression_ratio": cr,
        "comparator_pass": bool(comp_pass), "created_at": now,
    })
    jp = jsonl_path(db)
    jp.parent.mkdir(parents=True, exist_ok=True)
    with jp.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(rec, sort_keys=True) + "\n")
    print(json.dumps(rec))
elif op == "report":
    with connect(db) as c:
        rc = int(c.execute("SELECT COUNT(*) FROM runs").fetchone()[0])
        rows = c.execute("SELECT * FROM lemma_events ORDER BY id ASC").fetchall()
    summary = summarize(rows)
    by_t = {}
    for r in rows:
        t = r["track"] or "unassigned"
        by_t.setdefault(t, []).append(r)
    per_track = {k: summarize(v) for k, v in sorted(by_t.items())}
    events = [
        {
            "id": int(r["id"]), "run_id": r["run_id"], "track": r["track"],
            "problem_id": r["problem_id"], "wave": int(r["wave"]), "stage": r["stage"],
            "lemma_name": r["lemma_name"], "tokens_in": int(r["tokens_in"]),
            "tokens_out": int(r["tokens_out"]), "cost_usd": float(r["cost_usd"]),
            "sorry_before": int(r["sorry_before"]), "sorry_after": int(r["sorry_after"]),
            "sorry_velocity": float(r["sorry_velocity"]), "pass_at_k": float(r["pass_at_k"]),
            "tactic_cascade_hits": int(r["tactic_cascade_hits"]),
            "tactic_cascade_attempts": int(r["tactic_cascade_attempts"]),
            "tactic_cascade_hit_rate": float(r["tactic_cascade_hit_rate"]),
            "repl_latency_ms": float(r["repl_latency_ms"]),
            "repair_rounds": int(r["repair_rounds"]),
            "pruned_branches": int(r["pruned_branches"]),
            "comparator_pass": bool(int(r["comparator_pass"])),
            "loc_before": int(r["loc_before"]), "loc_after": int(r["loc_after"]),
            "compression_ratio": float(r["compression_ratio"]),
            "notes": r["notes"], "created_at": r["created_at"],
        }
        for r in rows[-50:]
    ]
    out = {
        "schema_version": "ar-v6.telemetry.v1",
        "db_path": db,
        "jsonl_path": str(jsonl_path(db)),
        "total_runs": rc,
        **summary,
        "per_track": per_track,
        "events": events,
    }
    print(json.dumps(out))
`

func (s *Store) execHelper(ctx context.Context, payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, s.Python, "-B", "-c", pySQLiteHelper)
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("telemetry sqlite helper failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// LogEvent appends a lemma event to both SQLite and the sibling JSONL mirror.
func (s *Store) LogEvent(ctx context.Context, ev Event) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.execHelper(ctx, map[string]any{
		"op":      "log",
		"db_path": s.DBPath,
		"event":   ev,
	})
	if err != nil {
		return Event{}, err
	}
	var saved Event
	if err := json.Unmarshal(out, &saved); err != nil {
		return Event{}, fmt.Errorf("decode saved telemetry event: %w", err)
	}
	return saved, nil
}

// Report computes aggregate and per-track efficiency metrics from SQLite.
func (s *Store) Report(ctx context.Context) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.execHelper(ctx, map[string]any{
		"op":      "report",
		"db_path": s.DBPath,
	})
	if err != nil {
		return Report{}, err
	}
	var rep Report
	if err := json.Unmarshal(out, &rep); err != nil {
		return Report{}, fmt.Errorf("decode telemetry report: %w", err)
	}
	return rep, nil
}

// WriteHTML renders a standalone archival HTML report of telemetry metrics.
func WriteHTML(rep Report, outPath string) error {
	const tpl = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Autoresearcher v6 Telemetry Report</title>
<style>
body{font-family:Georgia,serif;background:#EFEAE0;color:#1C1917;margin:0;padding:32px;line-height:1.5}
.wrap{max-width:1040px;margin:0 auto}
h1{font-size:28px;margin:0 0 8px;color:#1F4E3D}
.sub{color:#57534E;font-family:monospace;font-size:13px;margin-bottom:24px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:14px;margin-bottom:24px}
.card{background:#FCFBF7;border:1px solid #D6CFC2;border-radius:10px;padding:16px;box-shadow:0 2px 6px rgba(28,25,23,.06)}
.k{font-size:12px;color:#57534E;text-transform:uppercase;letter-spacing:.05em}
.v{font-size:26px;font-family:monospace;font-variant-numeric:tabular-nums;color:#1F4E3D;margin-top:4px}
table{width:100%;border-collapse:collapse;background:#FCFBF7;border:1px solid #D6CFC2;border-radius:10px;overflow:hidden}
th,td{padding:10px 12px;border-bottom:1px solid #E5DEC9;text-align:left;font-size:13px;font-family:monospace;font-variant-numeric:tabular-nums}
th{background:#E5DEC9;color:#1C1917}
</style></head><body><div class="wrap">
<h1>Autoresearcher v6 — Telemetry Efficiency Report</h1>
<div class="sub">Runs: {{.TotalRuns}} | Events: {{.TotalEvents}} | Proved Lemmas: {{.ProvedLemmas}}</div>
<div class="grid">
  <div class="card"><div class="k">Cascade Hit Rate</div><div class="v">{{printf "%.1f%%" (mul100 .TacticCascadeHitRate)}}</div></div>
  <div class="card"><div class="k">Median REPL Latency</div><div class="v">{{printf "%.1f ms" .MedianReplLatencyMS}}</div></div>
  <div class="card"><div class="k">Avg Compression Ratio</div><div class="v">{{printf "%.3f" .AvgCompressionRatio}}</div></div>
  <div class="card"><div class="k">Sorry Velocity</div><div class="v">{{printf "%.2f" .SorryVelocity}}</div></div>
  <div class="card"><div class="k">Pass Rate</div><div class="v">{{printf "%.1f%%" (mul100 .PassRate)}}</div></div>
  <div class="card"><div class="k">Pruned Branches</div><div class="v">{{.TotalPrunedBranches}}</div></div>
</div>
<table><thead><tr><th>Track</th><th>Events</th><th>Proved</th><th>Cascade Hit</th><th>Median REPL (ms)</th><th>Compression</th></tr></thead><tbody>
{{range $k, $v := .PerTrack}}
<tr><td>{{$k}}</td><td>{{$v.TotalEvents}}</td><td>{{$v.ProvedLemmas}}</td><td>{{printf "%.1f%%" (mul100 $v.TacticCascadeHitRate)}}</td><td>{{printf "%.1f" $v.MedianReplLatencyMS}}</td><td>{{printf "%.3f" $v.AvgCompressionRatio}}</td></tr>
{{end}}
</tbody></table>
</div></body></html>`

	t, err := template.New("telemetry").Funcs(template.FuncMap{
		"mul100": func(v float64) float64 { return v * 100.0 },
	}).Parse(tpl)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return t.Execute(f, rep)
}
