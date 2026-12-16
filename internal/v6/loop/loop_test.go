package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tracks"
)

func catalogFixture(t *testing.T, count int) (*tracks.Catalog, novelty.Config) {
	t.Helper()
	root, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := tracks.LoadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	tp, _ := cat.GetTrack("track3")
	ps := tp.Problems
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Priority == ps[j].Priority {
			return ps[i].ID < ps[j].ID
		}
		return ps[i].Priority < ps[j].Priority
	})
	if ps[2].ID != "fc-erdos-0028" {
		t.Fatal(ps[2])
	}
	ps[2].LeanFile = filepath.Join(t.TempDir(), "Erdos.lean")
	if err := os.WriteFile(ps[2].LeanFile, []byte("theorem erdos28 (r : Nat → Nat) (h : ∀ n, 0 < r n) : ∀ m, ∃ n, m < r n := by\n  sorry\n"), 0600); err != nil {
		t.Fatal(err)
	}
	k := testkeys.New(t)
	cfg := k.Config
	cfg.Domain = ""
	cfg.ClearancePath = t.TempDir()
	for i, p := range ps[:count] {
		r, err := waveRequest(root, Options{Track: "track3", Clearance: cfg}, p, i+1)
		if err != nil {
			t.Fatal(err)
		}
		k.Issue(t, r)
	}
	return cat, cfg
}
func TestWave2BlockedBeforeArtifacts(t *testing.T) {
	cat, cfg := catalogFixture(t, 1)
	dir := t.TempDir()
	s, err := Run(t.Context(), Options{Track: "track3", catalog: cat, Clearance: cfg, OutDir: dir, TelemetryDB: filepath.Join(t.TempDir(), "db"), Infinite: true})
	files, _ := os.ReadDir(dir)
	if err == nil || s.WavesCompleted != 1 || len(files) != 1 || !strings.HasPrefix(files[0].Name(), "wave_001_") {
		t.Fatal(s, err, files)
	}
}
func TestProductionTargetAndDispatch(t *testing.T) {
	root, _ := tracks.FindRepoRoot("")
	cat, err := tracks.LoadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	tp, _ := cat.GetTrack("track3")
	found := false
	for _, p := range tp.Problems {
		if p.ID == "fc-erdos-0028" {
			found = true
			if _, err := waveRequest(root, Options{Track: "track3"}, p, 3); !errors.Is(err, novelty.ErrMissingTarget) {
				t.Fatal(err)
			}
		}
	}
	if !found {
		t.Fatal("missing catalog control")
	}
	tp, _ = cat.GetTrack("track1")
	for _, p := range tp.Problems {
		r, err := waveRequest(root, Options{Track: "track1"}, p, 1)
		if err != nil || r.Kind != novelty.Evolution || r.EvaluatorID != "robust_polytope" || r.Params["problemDim"] != problemDim(p) {
			t.Fatal(r, err)
		}
	}
}
func TestInjectedWOWIICatalog(t *testing.T) {
	p := tracks.Problem{ID: "wowii-conj-402", Title: "WOWII conjecture 402", Strategy: "evolutionary_witness", Evaluator: "formal_conjecture_witness"}
	cat := &tracks.Catalog{Tracks: []tracks.TrackPack{{ID: "track3", Problems: []tracks.Problem{p}}}}
	v, err := novelty.Layer1(novelty.CandidateManifest{ProblemID: p.ID, Title: p.Title}, "")
	if err != nil || v.Verdict != novelty.Duplicate {
		t.Fatal(v, err)
	}
	dir := t.TempDir()
	s, err := Run(t.Context(), Options{Track: "track3", catalog: cat, OutDir: filepath.Join(dir, "waves"), TelemetryDB: filepath.Join(dir, "db")})
	if err == nil || s.WavesCompleted != 0 {
		t.Fatal(s, err)
	}
}
func TestEvolutionParameterBinding(t *testing.T) {
	root, _ := tracks.FindRepoRoot("")
	cat, _ := tracks.LoadCatalog(root)
	tp, _ := cat.GetTrack("track1")
	k := testkeys.New(t)
	cfg := k.Config
	cfg.Domain = ""
	r, err := waveRequest(root, Options{Track: "track1", Clearance: cfg}, tp.Problems[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	k.Issue(t, r)
	if _, err := novelty.RequireClearance(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"problemDim", "method", "seed"} {
		old := r.Params[key]
		r.Params[key] = 123
		if _, err := novelty.RequireClearance(t.Context(), r); err == nil {
			t.Fatal(key)
		}
		r.Params[key] = old
	}
	r.EvaluatorID = "different"
	if _, err := novelty.RequireClearance(t.Context(), r); err == nil {
		t.Fatal("wrong evaluator accepted")
	}
}
func TestIncompleteLiteratureStopsBeforeCompute(t *testing.T) {
	tmp := t.TempDir()
	dir, db := filepath.Join(tmp, "waves"), filepath.Join(tmp, "ledger.db")
	sum, err := Run(t.Context(), Options{
		Track: "track3", TelemetryDB: db, OutDir: dir,
	})
	if err == nil || sum.WavesCompleted != 0 {
		t.Fatal("failed to block computation")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("wave artifacts before pass")
	}
	s, err := telemetry.Open(db)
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
	defer st.Close()
	rep, err := st.Report(ctx)
	if err != nil {
		t.Fatalf("telemetry.Report: %v", err)
	}
	if rep.TotalEvents != 10 || rep.ProvedLemmas != 0 || rep.ProvedUnits != 0 || rep.ComparatorPassed != 0 || rep.PassRate != 0 {
		t.Fatalf("dry-run falsely logged proved/comparator_passed units: %+v", rep)
	}

	for _, event := range rep.Events {
		if event.Source != "loop" || event.ComparatorPass {
			t.Fatalf("unexpected dry-run source or pass: %+v", event)
		}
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

	cat, config := catalogFixture(t, 6)
	sum, err := Run(ctx, Options{
		Track: "track3", catalog: cat, Clearance: config,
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
	defer st.Close()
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

func TestLoopRejectsNonPersistentTelemetry(t *testing.T) {
	for _, dry := range []bool{true, false} {
		for _, db := range []string{":memory:", "file:events.db?mode=memory"} {
			_, err := Run(t.Context(), Options{Track: "track1", TelemetryDB: db, DryRun: dry})
			if err == nil || !strings.Contains(err.Error(), "telemetry path") {
				t.Fatalf("dry=%v db=%q: expected invalid telemetry path, got %v", dry, db, err)
			}
		}
	}
}
