package telemetry

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"autoresearcher/internal/novelty"
)

// Exercise the real Python writer, migration and report on the same files as Go.
// The Go store itself has no dependency on an interpreter.
func pythonReport(t *testing.T, path string, events ...map[string]any) LemmaReport {
	t.Helper()
	const script = `
import json, pathlib, sys
from engine.v6.telemetry_db import build_report, log_event

path = pathlib.Path(sys.argv[1])
for event in json.load(sys.stdin) or []:
    log_event(path, event)
print(json.dumps(build_report(path), allow_nan=False))
`
	input, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-B", "-c", script, path)
	cmd.Dir = filepath.Join("..", "..")
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python telemetry: %v\n%s", err, out)
	}
	var report LemmaReport
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&report); err != nil {
		t.Fatalf("decode Python report: %v\n%s", err, out)
	}
	return report
}

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func assertReport(t *testing.T, s *Store, want LemmaReport) LemmaReport {
	t.Helper()
	got, err := s.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("report mismatch\n Go: %+v\n Python: %+v", got, want)
	}
	return got
}

func assertProofs(t *testing.T, summary TrackSummary, n int, rate float64) {
	t.Helper()
	if summary.ProvedLemmas != n || summary.ProvedUnits != n ||
		summary.ComparatorPassed != n || summary.PassRate != rate {
		t.Fatalf("want %d proofs at rate %v, got %+v", n, rate, summary)
	}
}

// This is the pre-source lemma table, independent of today's schema and writer.
func seedLegacy(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE lemma_events (
        id INTEGER PRIMARY KEY AUTOINCREMENT, run_id TEXT NOT NULL,
        track TEXT NOT NULL DEFAULT '', problem_id TEXT NOT NULL DEFAULT '',
        wave INTEGER NOT NULL DEFAULT 0, stage TEXT NOT NULL DEFAULT '',
        lemma_name TEXT NOT NULL DEFAULT '', tokens_in INTEGER NOT NULL DEFAULT 0,
        tokens_out INTEGER NOT NULL DEFAULT 0, cost_usd REAL NOT NULL DEFAULT 0.0,
        sorry_before INTEGER NOT NULL DEFAULT 0, sorry_after INTEGER NOT NULL DEFAULT 0,
        sorry_velocity REAL NOT NULL DEFAULT 0.0, pass_at_k REAL NOT NULL DEFAULT 0.0,
        tactic_cascade_hits INTEGER NOT NULL DEFAULT 0, tactic_cascade_attempts INTEGER NOT NULL DEFAULT 0,
        tactic_cascade_hit_rate REAL NOT NULL DEFAULT 0.0, repl_latency_ms REAL NOT NULL DEFAULT 0.0,
        repair_rounds INTEGER NOT NULL DEFAULT 0, pruned_branches INTEGER NOT NULL DEFAULT 0,
        comparator_pass INTEGER NOT NULL DEFAULT 0, loc_before INTEGER NOT NULL DEFAULT 0,
        loc_after INTEGER NOT NULL DEFAULT 0, compression_ratio REAL NOT NULL DEFAULT 0.0,
        notes TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
    );
    INSERT INTO lemma_events(run_id, track, stage, comparator_pass, created_at)
        VALUES ('legacy', 'old', 'verify', 1, '2026-12-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestForgedLegacyPassMigration(t *testing.T) {
	for _, first := range []string{"Go", "Python"} {
		t.Run(first, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "legacy.db")
			seedLegacy(t, path)
			var py LemmaReport
			if first == "Python" {
				py = pythonReport(t, path)
			}
			s := openStore(t, path)
			var source string
			if err := s.db.QueryRow("SELECT source FROM lemma_events WHERE id=1").Scan(&source); err != nil {
				t.Fatal(err)
			}
			if source != "legacy_unattested" {
				t.Fatalf("migrated source = %q", source)
			}
			if first == "Go" {
				py = pythonReport(t, path)
			}
			report := assertReport(t, s, py)
			if report.TotalEvents != 1 || len(report.Events) != 1 || !report.Events[0].ComparatorPass ||
				report.Events[0].Source != source || report.PerTrack["old"].TotalEvents != 1 {
				t.Fatalf("legacy evidence lost: %+v", report)
			}
			assertProofs(t, report.TrackSummary, 0, 0)
			assertProofs(t, report.PerTrack["old"], 0, 0)
			// An old client may still insert by name without setting source.
			if _, err := s.db.Exec(`INSERT INTO lemma_events(run_id, comparator_pass, created_at)
                VALUES ('old-client', 1, '2026-12-02T00:00:00Z')`); err != nil {
				t.Fatal(err)
			}
			reopened := openStore(t, path)
			report = assertReport(t, reopened, pythonReport(t, path))
			if len(report.Events) != 2 || report.Events[1].Source != source {
				t.Fatalf("unsafe default on migrated table: %+v", report.Events)
			}
			assertProofs(t, report.TrackSummary, 0, 0)
		})
	}
}

// Inspect each creator's DDL before the other implementation can create or migrate tables.
func inspectSchema(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tables := map[string]string{}
	for _, name := range []string{"candidate_events", "runs", "lemma_events"} {
		var ddl string
		if err := db.QueryRow("SELECT sql FROM sqlite_schema WHERE type='table' AND name=?", name).Scan(&ddl); err != nil {
			t.Fatalf("table %s: %v", name, err)
		}
		tables[name] = ddl
	}
	var typ, def string
	var required bool
	err = db.QueryRow(`SELECT type, "notnull", dflt_value FROM pragma_table_info('lemma_events')
        WHERE name='source'`).Scan(&typ, &required, &def)
	if err != nil || typ != "TEXT" || !required || def != "'legacy_unattested'" {
		t.Fatalf("source column: type=%q required=%v default=%q err=%v", typ, required, def, err)
	}
	return tables
}

func TestGoPythonParity(t *testing.T) {
	dir := t.TempDir()
	goPath, pyPath := filepath.Join(dir, "Go #100%.db"), filepath.Join(dir, "python.sqlite")
	goStore := openStore(t, goPath)
	pyEmpty := pythonReport(t, pyPath)
	if !reflect.DeepEqual(inspectSchema(t, goPath), inspectSchema(t, pyPath)) {
		t.Fatal("tables differ between Go and Python")
	}
	pyStore := openStore(t, pyPath)
	assertReport(t, pyStore, pyEmpty)
	for _, s := range []*Store{goStore, pyStore} {
		if _, err := s.RecordGate("A", "candidate", novelty.NoveltyVerdict{Verdict: novelty.Pass}, false); err != nil {
			t.Fatal(err)
		}
		for _, event := range []Event{
			{RunID: "one", Track: "A", Stage: "verify", Source: "verifier", ComparatorPass: true,
				ProblemID: "α", Wave: 3, PassAtK: 0.75, LemmaName: "lemma", CostUSD: 0.25,
				SorryBefore: 4, SorryAfter: 2, TacticCascadeHits: 2, TacticCascadeAttempts: 3,
				LOCBefore: 9, LOCAfter: 5, ReplLatencyMS: 10.125, Notes: "one\nline"},
			{RunID: "one", Track: "A", Stage: "verify", Source: "manual", ComparatorPass: true, ReplLatencyMS: 30},
			{RunID: "two", Track: "B", Stage: "verify", Source: "verifier", ComparatorPass: false},
			{RunID: "two", Track: "B", Stage: "verify", ComparatorPass: true},
		} {
			if _, err := s.LogEvent(t.Context(), event); err != nil {
				t.Fatal(err)
			}
		}
		py := pythonReport(t, s.DBPath,
			map[string]any{"run_id": "one", "track": "A", "source": "verifier", "comparator_pass": true,
				"stage": "verify", "wave": 1, "pass_at_k": 0.5, "cost_usd": 0.125, "pruned_branches": 7,
				"repl_latency_ms": 20, "loc_before": 12, "loc_after": 3, "tokens_in": 42, "tokens_out": 17,
				"repair_rounds": 2, "tactic_cascade_hits": 1, "tactic_cascade_attempts": 4},
			map[string]any{"run_id": "two", "track": "B", "source": "archive_replay", "comparator_pass": true},
			map[string]any{"stage": "grh_compress", "comparator_pass": true, "repl_latency_ms": 42.005},
			map[string]any{"stage": "verify", "comparator_pass": true},
		)
		r := assertReport(t, s, py)
		if r.TotalRuns != 3 || r.TotalEvents != 8 || r.TacticCascadeHitRate != 0.428571 ||
			r.MedianReplLatencyMS != 25 || r.TotalCostUSD != 0.375 || r.CostPerProvedLemma != 0.1875 ||
			r.SorryBurned != 2 || r.AvgCompressionRatio != 0.402778 || r.Events[6].Source != "compress" {
			t.Fatalf("unexpected shared report: %+v", r)
		}
		assertProofs(t, r.TrackSummary, 2, 0.25)
		assertProofs(t, r.PerTrack["A"], 2, 0.666667)
		assertProofs(t, r.PerTrack["B"], 0, 0)
		assertProofs(t, r.PerTrack["unassigned"], 0, 0)
		stats, err := s.Stats()
		if err != nil || stats.Total.Passed != 1 || stats.Total.Verified != 0 || stats.Total.TokensIn != 42 {
			t.Fatalf("candidate ledger: %+v, %v", stats.Total, err)
		}
	}
}

func TestGoPythonRounding(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "decimal.db"))
	// Naive running sums round these values to the wrong side of a half unit.
	for i, ratio := range []float64{0.01, 0.01, 0.01, 0.000002, 0, 0, 0} {
		cost := 0.01
		if i == 6 {
			cost = 0.0000005
		}
		if _, err := s.LogEvent(t.Context(), Event{CostUSD: cost, CompressionRatio: ratio}); err != nil {
			t.Fatal(err)
		}
	}
	r := assertReport(t, s, pythonReport(t, s.DBPath))
	if r.TotalCostUSD != 0.06 || r.AvgCompressionRatio != 0.007501 {
		t.Fatalf("cost/compression = %g/%g", r.TotalCostUSD, r.AvgCompressionRatio)
	}
}

func TestExactVerifierPredicate(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "predicate.db"))
	// SQLite affinity does not prevent a BLOB in a TEXT column or a non-boolean
	// comparator value. Use the SQL predicate as an independent reference.
	_, err := s.db.Exec(`INSERT INTO lemma_events(run_id, created_at, source, comparator_pass)
        VALUES ('a', '2026-12-01', 'verifier', 2),
               ('a', '2026-12-01', 'verifier', 1.5),
               ('a', '2026-12-01', 'Verifier', 1),
               ('a', '2026-12-01', 'verifier ', 1),
               ('a', '2026-12-01', CAST('verifier' AS BLOB), 1),
               ('a', '2026-12-01', 'verifier', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	var trusted int
	err = s.db.QueryRow(`SELECT count(*) FROM lemma_events
        WHERE comparator_pass = 1 AND source = 'verifier'`).Scan(&trusted)
	if err != nil || trusted != 1 {
		t.Fatalf("reference count = %d, err = %v", trusted, err)
	}
	report, err := s.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertProofs(t, report.TrackSummary, trusted, 0.166667)
	assertReport(t, s, pythonReport(t, s.DBPath))
}

func TestPythonComparatorRequiresOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "python-input.db")
	var events []map[string]any
	for _, value := range []any{true, false, 2, 1.5, "false", "0"} {
		events = append(events, map[string]any{
			"stage": "verify", "source": "verifier", "comparator_pass": value,
		})
	}
	py := pythonReport(t, path, events...)
	r := assertReport(t, openStore(t, path), py)
	assertProofs(t, r.TrackSummary, 1, 0.166667)
	if len(r.Events) != len(events) {
		t.Fatalf("got %d events, want %d", len(r.Events), len(events))
	}
	for i, e := range r.Events {
		if e.ComparatorPass != (i == 0) {
			t.Errorf("input %v stored comparator_pass=%v", events[i]["comparator_pass"], e.ComparatorPass)
		}
	}
}
