package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tracks"
)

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

func mustRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatalf("FindRepoRoot: %v", err)
	}
	return root
}

func copyEvolveTree(t *testing.T, srcRepo string) string {
	t.Helper()
	dstRepo := t.TempDir()
	srcEvolve := filepath.Join(srcRepo, "engine", "v6", "evolve")
	dstEvolve := filepath.Join(dstRepo, "engine", "v6", "evolve")
	if err := os.MkdirAll(dstEvolve, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"engine/__init__.py",
		"engine/v6/__init__.py",
		"engine/v6/telemetry_db.py",
		"engine/v6/evolve/__init__.py",
		"engine/v6/evolve/evaluators.py",
		"engine/v6/evolve/island_archive.py",
		"engine/v6/evolve/lean_cert_emit.py",
		"engine/v6/evolve/runner.py",
		"internal/telemetry/schema.sql",
		"research/v6/do_not_duplicate_2026_12.json",
	} {
		data, err := os.ReadFile(filepath.Join(srcRepo, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		dest := filepath.Join(dstRepo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = srcEvolve
	return dstRepo
}

func TestCompositeEvaluatorSHA256PinsAllFourModules(t *testing.T) {
	realRoot := mustRepoRoot(t)
	baseSHA, err := ComputeEvaluatorSHA256(realRoot)
	if err != nil || len(baseSHA) != 64 {
		t.Fatalf("ComputeEvaluatorSHA256: sha=%q err=%v", baseSHA, err)
	}
	cat, err := tracks.LoadCatalog(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := cat.GetTrack("track1")
	if err != nil {
		t.Fatal(err)
	}

	// Tampering with ANY ONE of the 4 engine/v6/evolve modules MUST change EvaluatorSHA256
	// and cause RequireClearance to fail closed against a pre-tamper clearance bundle.
	for _, mod := range evaluatorModuleNames {
		t.Run("tamper_"+mod, func(t *testing.T) {
			fakeRoot := copyEvolveTree(t, realRoot)
			beforeSHA, err := ComputeEvaluatorSHA256(fakeRoot)
			if err != nil || beforeSHA != baseSHA {
				t.Fatalf("beforeSHA=%q want %q err=%v", beforeSHA, baseSHA, err)
			}
			k := testkeys.New(t)
			cfg := k.Config
			cfg.Domain = ""
			reqBefore, err := waveRequest(fakeRoot, Options{Track: "track1", Clearance: cfg}, tp.Problems[0], 1)
			if err != nil {
				t.Fatal(err)
			}
			if reqBefore.Params["evaluator_sha256"] != beforeSHA {
				t.Fatalf("waveRequest did not pin composite EvaluatorSHA256: %+v", reqBefore.Params)
			}
			k.Issue(t, reqBefore)
			if _, err := novelty.RequireClearance(t.Context(), reqBefore); err != nil {
				t.Fatalf("expected pre-tamper clearance to pass: %v", err)
			}

			modPath := filepath.Join(fakeRoot, "engine", "v6", "evolve", mod)
			raw, err := os.ReadFile(modPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(modPath, append(raw, []byte("\n# tampered\n")...), 0o600); err != nil {
				t.Fatal(err)
			}

			afterSHA, err := ComputeEvaluatorSHA256(fakeRoot)
			if err != nil {
				t.Fatal(err)
			}
			if afterSHA == beforeSHA {
				t.Fatalf("tampering %s did not change composite EvaluatorSHA256", mod)
			}
			reqAfter, err := waveRequest(fakeRoot, Options{Track: "track1", Clearance: cfg}, tp.Problems[0], 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := novelty.RequireClearance(t.Context(), reqAfter); err == nil {
				t.Fatalf("RequireClearance accepted tampered %s!", mod)
			}
		})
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
