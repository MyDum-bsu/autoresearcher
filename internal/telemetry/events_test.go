package telemetry

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	seedLegacy(t, path)
	const writers = 6
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			<-start
			s, err := Open(path)
			if err != nil {
				t.Error(err)
				return
			}
			defer s.Close()
			if _, err := s.LogEvent(t.Context(), Event{Stage: "verify", ComparatorPass: true}); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	s := openStore(t, path)
	r := assertReport(t, s, pythonReport(t, path))
	if r.TotalEvents != writers+1 {
		t.Fatalf("got %d events after migration", r.TotalEvents)
	}
	assertProofs(t, r.TrackSummary, 0, 0)
}

func TestWALReadersAndWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	reader := openStore(t, path)
	var mode string
	if err := reader.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal mode = %q, err = %v", mode, err)
	}
	// Pin a snapshot. Separate connections must still be able to commit,
	// and the reader must keep seeing the original event count.
	tx, err := reader.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	checkSnapshot := func() {
		t.Helper()
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM lemma_events").Scan(&count); err != nil || count != 0 {
			t.Fatalf("snapshot changed: count = %d, err = %v", count, err)
		}
	}
	checkSnapshot()
	const writes = 20
	sources := []string{"manual", "verifier", "archive_replay"}
	var wg sync.WaitGroup
	for _, source := range sources {
		writer := openStore(t, path)
		wg.Go(func() {
			for i := 1; i <= writes; i++ {
				_, err := writer.LogEvent(t.Context(), Event{
					RunID: "shared", Track: "track", Wave: i, Source: source,
					ComparatorPass: true, PassAtK: float64(i) / writes, CostUSD: 0.125,
					Notes: "before\nafter",
				})
				if err != nil {
					t.Errorf("writer %q: %v", source, err)
					return
				}
			}
		})
	}
	wg.Wait()
	checkSnapshot()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	total := writes * len(sources)
	report := assertReport(t, reader, pythonReport(t, path))
	if report.TotalEvents != total || report.TotalRuns != 1 || len(report.Events) != 50 ||
		report.Events[0].ID != total-49 || report.Events[49].ID != total {
		t.Fatalf("wrong totals or recent window: %d events, %d runs, %d recent",
			report.TotalEvents, report.TotalRuns, len(report.Events))
	}
	assertProofs(t, report.TrackSummary, writes, 0.333333)
	var waves int
	var cost, best float64
	err = reader.db.QueryRow("SELECT waves_completed, total_cost_usd, best_score FROM runs").Scan(&waves, &cost, &best)
	if err != nil || waves != writes || cost != float64(total)*0.125 || best != 1 {
		t.Fatalf("lost run update: waves=%d cost=%g best=%g err=%v", waves, cost, best, err)
	}
	checkMirror(t, report.JSONLPath, total)
}

func checkMirror(t *testing.T, path string, total int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	seen := map[int]bool{}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		var e Event
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.ID < 1 || e.ID > total || seen[e.ID] || e.Source == "" || e.Notes != "before\nafter" {
			t.Fatalf("invalid or duplicate JSONL record: %+v", e)
		}
		seen[e.ID] = true
	}
	if err := lines.Err(); err != nil || len(seen) != total {
		t.Fatalf("JSONL: got %d distinct events, want %d, err=%v", len(seen), total, err)
	}
}

func TestLogEventRollback(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "rollback.db"))
	if _, err := s.LogEvent(t.Context(), Event{RunID: "existing", CostUSD: 1, Notes: "before\nafter"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_event BEFORE INSERT ON lemma_events
        BEGIN SELECT RAISE(ABORT, 'event insert failed'); END`); err != nil {
		t.Fatal(err)
	}
	for _, run := range []string{"existing", "new"} {
		_, err := s.LogEvent(t.Context(), Event{RunID: run, CostUSD: 5})
		if err == nil || !strings.Contains(err.Error(), "event insert failed") {
			t.Fatalf("run=%q: expected trigger failure, got %v", run, err)
		}
	}
	var runs int
	var cost float64
	err := s.db.QueryRow("SELECT count(*), sum(total_cost_usd) FROM runs").Scan(&runs, &cost)
	if err != nil || runs != 1 || cost != 1 {
		t.Fatalf("run upsert not rolled back: runs=%d cost=%v err=%v", runs, cost, err)
	}
	report, err := s.Report(t.Context())
	if err != nil || report.TotalEvents != 1 {
		t.Fatalf("events=%d err=%v", report.TotalEvents, err)
	}
	checkMirror(t, report.JSONLPath, 1)
}

func TestMirrorFailureAfterCommit(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, filepath.Join(dir, "event.sqlite"))
	if err := os.Mkdir(filepath.Join(dir, "event.sqlite.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	e, err := s.LogEvent(t.Context(), Event{Stage: "manual"})
	if err == nil || !strings.Contains(err.Error(), "committed") || e.ID != 1 {
		t.Fatalf("expected a committed event with mirror error, got %+v, %v", e, err)
	}
	r, err := s.Report(t.Context())
	if err != nil || r.TotalEvents != 1 || len(r.Events) != 1 || r.Events[0] != e {
		t.Fatalf("lost committed event: %+v, %v", r, err)
	}
}

func TestCancelledAndClosedStore(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "cancel.db"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.LogEvent(ctx, Event{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled log: %v", err)
	}
	if _, err := s.Report(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled report: %v", err)
	}
	if r, err := s.Report(t.Context()); err != nil || r.TotalRuns != 0 || r.TotalEvents != 0 {
		t.Fatalf("cancelled write persisted: %+v, %v", r, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LogEvent(t.Context(), Event{}); err == nil {
		t.Fatal("event accepted after Close")
	}
	if _, err := s.Stats(); err == nil {
		t.Fatal("stats returned after Close")
	}
}
