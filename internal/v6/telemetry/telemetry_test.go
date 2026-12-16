package telemetry

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStoreLogAndReportConcurrent(t *testing.T) {
	t.Setenv("AR_V6_PYTHON", filepath.Join(t.TempDir(), "unavailable"))
	t.Setenv("PATH", "")
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "telemetry.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	defer st.Close()
	ctx := context.Background()
	events := []Event{
		{
			RunID: "r1", Track: "track1", ProblemID: "p5", Wave: 1, Stage: "repair",
			LemmaName: "lem_a", SorryBefore: 3, SorryAfter: 0,
			TacticCascadeHits: 3, TacticCascadeAttempts: 5, ReplLatencyMS: 120.5,
			RepairRounds: 1, ComparatorPass: true, LOCBefore: 40, LOCAfter: 30, CostUSD: 0.02,
		},
		{
			RunID: "r1", Track: "track2", ProblemID: "tau5", Wave: 2, Stage: "evolve",
			LemmaName: "lem_b", SorryBefore: 2, SorryAfter: 1,
			TacticCascadeHits: 1, TacticCascadeAttempts: 4, ReplLatencyMS: 180.0,
			PrunedBranches: 6, ComparatorPass: false, LOCBefore: 25, LOCAfter: 25, CostUSD: 0.01,
		},
		{
			RunID: "r2", Track: "track3", ProblemID: "erdos36", Wave: 1, Stage: "compress",
			LemmaName: "lem_c", SorryBefore: 1, SorryAfter: 0,
			TacticCascadeHits: 2, TacticCascadeAttempts: 2, ReplLatencyMS: 95.0,
			ComparatorPass: true, LOCBefore: 50, LOCAfter: 35, CostUSD: 0.03,
		},
	}

	var wg sync.WaitGroup
	for _, ev := range events {
		wg.Add(1)
		go func(e Event) {
			defer wg.Done()
			if _, err := st.LogEvent(ctx, e); err != nil {
				t.Errorf("LogEvent(%s): %v", e.LemmaName, err)
			}
		}(ev)
	}
	wg.Wait()

	rep, err := st.Report(ctx)
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if rep.TotalEvents != 3 {
		t.Fatalf("expected 3 events, got %d", rep.TotalEvents)
	}
	if rep.ProvedLemmas != 0 || rep.ProvedUnits != 0 || rep.ComparatorPassed != 0 || rep.PassRate != 0 {
		t.Fatalf("untagged repair or compression counted as proof: %+v", rep)
	}
	if rep.TotalRuns != 2 {
		t.Fatalf("expected 2 runs, got %d", rep.TotalRuns)
	}
	if rep.TacticCascadeHits != 6 || rep.TacticCascadeAttempts != 11 {
		t.Fatalf("unexpected cascade totals: %d/%d", rep.TacticCascadeHits, rep.TacticCascadeAttempts)
	}
	if rep.MedianReplLatencyMS < 119 || rep.MedianReplLatencyMS > 122 {
		t.Fatalf("expected median latency ~120.5, got %v", rep.MedianReplLatencyMS)
	}
	if rep.AvgCompressionRatio <= 0 || rep.AvgCompressionRatio >= 1 {
		t.Fatalf("unexpected avg compression ratio: %v", rep.AvgCompressionRatio)
	}

	jsonlRaw, err := os.ReadFile(filepath.Join(tmp, "telemetry.jsonl"))
	if err != nil {
		t.Fatalf("missing JSONL mirror: %v", err)
	}
	if lines := len(strings.Split(strings.TrimSpace(string(jsonlRaw)), "\n")); lines != 3 {
		t.Fatalf("expected 3 JSONL lines, got %d", lines)
	}

	htmlOut := filepath.Join(tmp, "report.html")
	if err := WriteHTML(rep, htmlOut); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}
	if _, err := os.Stat(htmlOut); err != nil {
		t.Fatalf("missing HTML report: %v", err)
	}
}

func TestConcurrentSeparateStoresSameRunID(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "race_runs.db")
	ctx := context.Background()

	// Spawn 6 independent Store instances (independent SQLite connections) writing the SAME new run_id.
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st, err := Open(dbPath)
			if err != nil {
				errs <- err
				return
			}
			defer st.Close()
			_, err = st.LogEvent(ctx, Event{
				RunID:          "shared-race-run",
				Track:          "track2",
				ProblemID:      "t2-hadamard-668",
				Wave:           idx + 1,
				Stage:          "alphaevolve_search",
				LemmaName:      "race_probe",
				ComparatorPass: false,
				ReplLatencyMS:  12.5,
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent separate Store LogEvent failed: %v", err)
	}

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	rep, err := st.Report(ctx)
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if rep.TotalRuns != 1 || rep.TotalEvents != workers || rep.ProvedUnits != 0 || rep.ComparatorPassed != 0 {
		t.Fatalf("unexpected concurrent report: %+v", rep)
	}
}
