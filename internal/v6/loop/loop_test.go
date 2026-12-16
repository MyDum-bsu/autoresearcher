package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/novelty"
	roi "autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/telemetry"
)

func TestIncompleteLiteratureStopsBeforeCompute(t *testing.T) {
	tmp := t.TempDir()
	dir, db := filepath.Join(tmp, "waves"), filepath.Join(tmp, "ledger.db")
	sum, err := Run(t.Context(), Options{
		Track: "track3", TelemetryDB: db, OutDir: dir,
		Literature: novelty.SearchFunc(func(context.Context, []string) ([]novelty.Paper, error) { return nil, context.DeadlineExceeded }),
	})
	if err == nil || sum.WavesCompleted != 0 {
		t.Fatal("failed to block computation")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("wave artifacts before pass")
	}
	s, err := roi.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := s.Stats()
	if err != nil || r.Total.Manual != 1 || r.Total.LeanAttempts != 0 {
		t.Fatal(r, err)
	}
}

func TestDryRunAllThreeTracksAndStopFile(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	db := filepath.Join(tmp, "loop_tel.db")

	for _, tid := range []string{"track1", "track2", "track3", "track4", "track5"} {
		sum, err := Run(ctx, Options{
			Track:       tid,
			MaxWaves:    2,
			TelemetryDB: db,
			DryRun:      true,
		})
		if err != nil {
			t.Fatalf("Run(%s) failed: %v", tid, err)
		}
		if sum.WavesCompleted != 2 || len(sum.Waves) != 2 {
			t.Fatalf("Run(%s): expected 2 waves, got %+v", tid, sum)
		}
		for _, w := range sum.Waves {
			if !w.DNDChecked || w.Status != "dry_run_ok" {
				t.Fatalf("unexpected wave result: %+v", w)
			}
		}
	}

	// P1-10: Dry-run waves MUST NOT log any proved units or comparator_pass=true.
	st, err := telemetry.Open(db)
	if err != nil {
		t.Fatalf("telemetry.Open: %v", err)
	}
	rep, err := st.Report(ctx)
	if err != nil {
		t.Fatalf("telemetry.Report: %v", err)
	}
	if rep.TotalEvents != 10 || rep.ProvedLemmas != 0 || rep.ProvedUnits != 0 || rep.ComparatorPassed != 0 {
		t.Fatalf("dry-run falsely logged proved/comparator_passed units: %+v", rep)
	}

	stopFile := filepath.Join(tmp, "STOP")
	if err := os.WriteFile(stopFile, []byte("stop"), 0o644); err != nil {
		t.Fatalf("write stop file: %v", err)
	}
	sum, err := Run(ctx, Options{
		Track:    "track1",
		Infinite: true,
		StopFile: stopFile,
		DryRun:   true,
	})
	if err != nil {
		t.Fatalf("stop-file run failed: %v", err)
	}
	if !sum.StoppedByFile || sum.WavesCompleted != 0 {
		t.Fatalf("expected immediate graceful stop, got %+v", sum)
	}
}

func TestP17Track3RoutesLeanProofSearchWithoutNumericalProbe(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	db := filepath.Join(tmp, "track3_live.db")
	outDir := filepath.Join(tmp, "waves")

	// Track 3 priority-1 problems include both evolutionary_witness (e.g. fc-erdos-0001)
	// and lean_proof_search (fc-erdos-0028, fc-hadwiger-nelson). Run enough waves to hit both.
	sum, err := Run(ctx, Options{
		Track:       "track3",
		Literature:  novelty.SearchFunc(func(context.Context, []string) ([]novelty.Paper, error) { return nil, nil }),
		MaxWaves:    6,
		TelemetryDB: db,
		DryRun:      false,
		OutDir:      outDir,
	})
	if err != nil {
		t.Fatalf("live track3 loop failed: %v", err)
	}
	if sum.WavesCompleted != 6 {
		t.Fatalf("expected 6 waves completed, got %d", sum.WavesCompleted)
	}
	sawProofSearch := false
	sawEvo := false
	for _, w := range sum.Waves {
		if w.Strategy == "lean_proof_search" {
			sawProofSearch = true
			if w.Status != "lean_proof_search_executed" || w.Certified {
				t.Fatalf("expected executed lean_proof_search wave with Certified=false, got %+v", w)
			}
			if w.TacticCascadeAttempts <= 0 || w.SorryBefore <= 0 || w.SorryAfter <= 0 {
				t.Fatalf("expected real APOLLO tactic cascade attempts and sorry counts on lean_proof_search wave, got %+v", w)
			}
			if w.ApolloTargetFile == "" || w.ApolloOutputFile == "" {
				t.Fatalf("expected APOLLO target and output Lean files recorded, got %+v", w)
			}
			if _, serr := os.Stat(w.ApolloTargetFile); serr != nil {
				t.Fatalf("missing APOLLO target Lean file %s: %v", w.ApolloTargetFile, serr)
			}
			if _, serr := os.Stat(w.ApolloOutputFile); serr != nil {
				t.Fatalf("missing APOLLO output Lean file %s: %v", w.ApolloOutputFile, serr)
			}
		} else if w.Strategy == "evolutionary_witness" {
			sawEvo = true
		} else {
			t.Fatalf("unexpected strategy on wave %+v", w)
		}
	}
	if !sawProofSearch || !sawEvo {
		t.Fatalf("expected both lean_proof_search and evolutionary_witness waves in Track 3, got %+v", sum.Waves)
	}

	st, err := telemetry.Open(db)
	if err != nil {
		t.Fatalf("telemetry.Open: %v", err)
	}
	rep, err := st.Report(ctx)
	if err != nil {
		t.Fatalf("telemetry.Report: %v", err)
	}
	if rep.ComparatorPassed != 0 || rep.ProvedUnits != 0 {
		t.Fatalf("Track 3 search waves must not claim comparator_pass=true, got %+v", rep)
	}
	if rep.TacticCascadeAttempts <= 0 {
		t.Fatalf("expected real APOLLO tactic_cascade_attempts > 0 in SQLite telemetry, got %+v", rep)
	}
	sawApolloTelemetry := false
	for _, ev := range rep.Events {
		if ev.Stage == "lean_proof_search" {
			sawApolloTelemetry = true
			if ev.TacticCascadeAttempts <= 0 || ev.ReplLatencyMS <= 0 || ev.SorryBefore <= 0 || ev.SorryAfter <= 0 || ev.ComparatorPass {
				t.Fatalf("unexpected lean_proof_search telemetry event: %+v", ev)
			}
		}
	}
	if !sawApolloTelemetry {
		t.Fatalf("missing lean_proof_search APOLLO event in SQLite telemetry: %+v", rep.Events)
	}
}
