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
	wantEvalSHA, err := ComputeEvaluatorSHA256(mustRepoRoot(t))
	if err != nil {
		t.Fatalf("ComputeEvaluatorSHA256: %v", err)
	}
	expectedEvoWaves := map[int]string{}
	for _, w := range sum.Waves {
		if w.Strategy == "lean_proof_search" {
			sawProofSearch = true
			if w.Status != "lean_proof_search_executed" || w.EvaluatorCertified || w.KernelVerified {
				t.Fatalf("expected executed lean_proof_search wave with EvaluatorCertified=false KernelVerified=false, got %+v", w)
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
			expectedEvoWaves[w.Wave] = w.ProblemID
			if w.EvaluatorSHA256 != wantEvalSHA {
				t.Fatalf("wave %d EvaluatorSHA256=%q, want %q", w.Wave, w.EvaluatorSHA256, wantEvalSHA)
			}
			if w.KernelVerified {
				t.Fatalf("wave %d set KernelVerified=true without verifier.Verify: %+v", w.Wave, w)
			}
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
	seenEvoWaves := map[int]string{}
	for _, ev := range rep.Events {
		if ev.Stage == "lean_proof_search" {
			sawApolloTelemetry = true
			if ev.TacticCascadeAttempts <= 0 || ev.ReplLatencyMS <= 0 || ev.SorryBefore <= 0 || ev.SorryAfter <= 0 || ev.ComparatorPass {
				t.Fatalf("unexpected lean_proof_search telemetry event: %+v", ev)
			}
		}
		if ev.Stage == "alphaevolve_search" {
			seenEvoWaves[ev.Wave] = ev.ProblemID
		}
	}
	if !sawApolloTelemetry {
		t.Fatalf("missing lean_proof_search APOLLO event in SQLite telemetry: %+v", rep.Events)
	}
	// P2-02: Every alphaevolve_search event MUST record its actual loop wave number (NOT generations=3!).
	for waveNum, wantPID := range expectedEvoWaves {
		if gotPID, ok := seenEvoWaves[waveNum]; !ok || gotPID != wantPID {
			t.Fatalf("P2-02 violation: expected alphaevolve_search wave=%d problem=%q in lemma_events, got %v",
				waveNum, wantPID, seenEvoWaves)
		}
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

func TestWaveKernelVerifiedRequiresRealVerifier(t *testing.T) {
	realRoot := mustRepoRoot(t)
	fakeRoot := copyEvolveTree(t, realRoot)

	// Make robust_polytope emit a tiny self-contained theorem matching our frozen Challenge.lean
	// so real sandboxed verifier.Verify (bwrap + lean + leanchecker + auditor.lean) runs rapidly.
	emitPath := filepath.Join(fakeRoot, "engine", "v6", "evolve", "lean_cert_emit.py")
	rawEmit, err := os.ReadFile(emitPath)
	if err != nil {
		t.Fatal(err)
	}
	patched := strings.Replace(
		string(rawEmit),
		"def emit_robust_polytope_lean_cert(cert: dict[str, Any]) -> str:\n",
		"def emit_robust_polytope_lean_cert(cert: dict[str, Any]) -> str:\n    return 'import Challenge\\nnamespace Solution\\ntheorem cert_target : 1 = 1 := rfl\\nend Solution\\n'\n",
		1,
	)
	if patched == string(rawEmit) {
		t.Fatal("failed to patch lean_cert_emit.py in temp copy")
	}
	if err := os.WriteFile(emitPath, []byte(patched), 0o600); err != nil {
		t.Fatal(err)
	}

	cat, err := tracks.LoadCatalog(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := cat.GetTrack("track1")
	if err != nil {
		t.Fatal(err)
	}
	prob := tp.Problems[0]
	smallCat := &tracks.Catalog{Tracks: []tracks.TrackPack{{ID: "track1", Problems: []tracks.Problem{prob}}}}

	issueWave1 := func(t *testing.T) novelty.Config {
		t.Helper()
		k := testkeys.New(t)
		cfg := k.Config
		cfg.Domain = ""
		req, err := waveRequest(fakeRoot, Options{Track: "track1", Clearance: cfg}, prob, 1)
		if err != nil {
			t.Fatal(err)
		}
		k.Issue(t, req)
		return cfg
	}

	// 1. Without CertVerify: EvaluatorCertified=true, KernelVerified=false.
	cfg1 := issueWave1(t)
	sum1, err := Run(t.Context(), Options{
		Track:       "track1",
		catalog:     smallCat,
		repoRoot:    fakeRoot,
		Clearance:   cfg1,
		MaxWaves:    1,
		OutDir:      filepath.Join(t.TempDir(), "waves1"),
		TelemetryDB: filepath.Join(t.TempDir(), "db1.db"),
	})
	if err != nil {
		t.Fatalf("wave without CertVerify failed: %v", err)
	}
	if len(sum1.Waves) != 1 || !sum1.Waves[0].EvaluatorCertified || sum1.Waves[0].KernelVerified {
		t.Fatalf("expected EvaluatorCertified=true KernelVerified=false without CertVerify, got %+v", sum1.Waves)
	}

	// 2. With CertVerify + matching Challenge.lean: real verifier.Verify passes -> KernelVerified=true!
	goodChal := filepath.Join(t.TempDir(), "Challenge.lean")
	if err := os.WriteFile(goodChal, []byte("namespace Challenge\ndef cert_target : Prop := 1 = 1\nend Challenge\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kGood := testkeys.New(t)
	goodLeanCfg := kGood.Config
	goodLeanCfg.Domain = ""
	kGood.Issue(t, novelty.Request{
		Config:     goodLeanCfg,
		Track:      "track1",
		ProblemID:  prob.ID,
		Path:       goodChal,
		Kind:       novelty.Lean,
		TargetDecl: "cert_target",
	})
	cfg2 := issueWave1(t)
	sum2, err := Run(t.Context(), Options{
		Track:       "track1",
		catalog:     smallCat,
		repoRoot:    fakeRoot,
		Clearance:   cfg2,
		MaxWaves:    1,
		OutDir:      filepath.Join(t.TempDir(), "waves2"),
		TelemetryDB: filepath.Join(t.TempDir(), "db2.db"),
		CertVerify: &CertVerifyConfig{
			ChallengePath: goodChal,
			TargetDecl:    "cert_target",
			LeanRoot:      filepath.Join(realRoot, "verification", "lean"),
			Clearance:     goodLeanCfg,
		},
	})
	if err != nil {
		t.Fatalf("wave with matching CertVerify failed: %v", err)
	}
	if len(sum2.Waves) != 1 || !sum2.Waves[0].EvaluatorCertified || !sum2.Waves[0].KernelVerified {
		t.Fatalf("expected EvaluatorCertified=true KernelVerified=true after real verifier.Verify, got %+v", sum2.Waves)
	}

	// 3. With CertVerify + mismatched Challenge.lean (statement drift): verifier.Verify rejects -> KernelVerified=false!
	badChal := filepath.Join(t.TempDir(), "Challenge.lean")
	if err := os.WriteFile(badChal, []byte("namespace Challenge\ndef cert_target : Prop := 1 = 2\nend Challenge\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kBad := testkeys.New(t)
	badLeanCfg := kBad.Config
	badLeanCfg.Domain = ""
	kBad.Issue(t, novelty.Request{
		Config:     badLeanCfg,
		Track:      "track1",
		ProblemID:  prob.ID,
		Path:       badChal,
		Kind:       novelty.Lean,
		TargetDecl: "cert_target",
	})
	cfg3 := issueWave1(t)
	sum3, err := Run(t.Context(), Options{
		Track:       "track1",
		catalog:     smallCat,
		repoRoot:    fakeRoot,
		Clearance:   cfg3,
		MaxWaves:    1,
		OutDir:      filepath.Join(t.TempDir(), "waves3"),
		TelemetryDB: filepath.Join(t.TempDir(), "db3.db"),
		CertVerify: &CertVerifyConfig{
			ChallengePath: badChal,
			TargetDecl:    "cert_target",
			LeanRoot:      filepath.Join(realRoot, "verification", "lean"),
			Clearance:     badLeanCfg,
		},
	})
	if err != nil {
		t.Fatalf("wave with drifted CertVerify failed: %v", err)
	}
	if len(sum3.Waves) != 1 || !sum3.Waves[0].EvaluatorCertified || sum3.Waves[0].KernelVerified {
		t.Fatalf("expected EvaluatorCertified=true KernelVerified=false on statement drift, got %+v", sum3.Waves)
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
