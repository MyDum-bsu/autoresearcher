package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tactics"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

// CertVerifyConfig binds an emitted evolutionary Cert.lean to a frozen Challenge.lean
// and Ed25519 Lean clearance for real kernel verification via verifier.Verify.
type CertVerifyConfig struct {
	ChallengePath string
	TargetDecl    string
	ChallengeDecl string
	LeanRoot      string
	Clearance     novelty.Config
}

// Options configures `autoresearcher loop`.
type Options struct {
	Clearance   novelty.Config
	catalog     *tracks.Catalog
	repoRoot    string
	CertVerify  *CertVerifyConfig
	Track       string
	MaxWaves    int
	Infinite    bool
	TelemetryDB string
	StopFile    string
	DryRun      bool
	OutDir      string
	RunID       string
}

// WaveResult records the outcome of one orchestrated discovery wave.
type WaveResult struct {
	Wave                  int     `json:"wave"`
	Track                 string  `json:"track"`
	ProblemID             string  `json:"problem_id"`
	ProblemTitle          string  `json:"problem_title"`
	Strategy              string  `json:"strategy,omitempty"`
	Evaluator             string  `json:"evaluator"`
	EvaluatorSHA256       string  `json:"evaluator_sha256,omitempty"`
	DryRun                bool    `json:"dry_run"`
	DNDChecked            bool    `json:"dnd_checked"`
	BestFitness           float64 `json:"best_fitness,omitempty"`
	EvaluatorCertified    bool    `json:"evaluator_certified"`
	KernelVerified        bool    `json:"kernel_verified"`
	CertPath              string  `json:"cert_path,omitempty"`
	PrunedBranches        int     `json:"pruned_branches,omitempty"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts,omitempty"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits,omitempty"`
	SorryBefore           int     `json:"sorry_before,omitempty"`
	SorryAfter            int     `json:"sorry_after,omitempty"`
	ApolloTargetFile      string  `json:"apollo_target_file,omitempty"`
	ApolloOutputFile      string  `json:"apollo_output_file,omitempty"`
	PublishedDir          string  `json:"published_dir,omitempty"`
	Status                string  `json:"status"`
	ElapsedMS             int64   `json:"elapsed_ms"`
}

// Summary aggregates all completed waves for a loop invocation.
type Summary struct {
	RunID          string       `json:"run_id"`
	Track          string       `json:"track"`
	DryRun         bool         `json:"dry_run"`
	StoppedByFile  bool         `json:"stopped_by_file"`
	WavesCompleted int          `json:"waves_completed"`
	Waves          []WaveResult `json:"waves"`
}

type loopRunner struct {
	opts         Options
	reg          *tracks.DNDRegistry
	openProblems []tracks.Problem
	store        *telemetry.Store
	repoRoot     string
	pyBin        string
	outDir       string
}

type waveExec struct {
	wave         int
	prob         tracks.Problem
	strategy     string
	t0           time.Time
	computeStart time.Time
	wr           WaveResult
	req          novelty.Request
	evalBundle   *EvaluatorBundle
	authorized   novelty.Authorized
	gate         telemetry.Gate
	waveDir      string
}

type evolvePaths struct {
	evOut    string
	leanCert string
}

var validCatalogIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func normalizeLoopOptions(opts *Options) error {
	if opts.Clearance.Offline {
		return errors.New("offline: runners disabled")
	}
	if opts.Track == "" {
		return errors.New("--track is required (track1..track5)")
	}
	if !opts.Infinite && opts.MaxWaves <= 0 {
		opts.MaxWaves = 1
	}
	if opts.RunID == "" {
		opts.RunID = fmt.Sprintf("loop-%s-%d", opts.Track, time.Now().UTC().Unix())
	}
	if !opts.DryRun && opts.TelemetryDB == "" {
		opts.TelemetryDB = telemetry.DefaultDB
	}
	return nil
}

func loadOpenTrackProblems(opts Options) (*tracks.DNDRegistry, []tracks.Problem, error) {
	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		return nil, nil, err
	}
	cat := opts.catalog
	if cat == nil {
		cat, err = tracks.LoadCatalog("")
		if err != nil {
			return nil, nil, err
		}
	}
	tp, err := cat.GetTrack(opts.Track)
	if err != nil {
		return nil, nil, err
	}
	var openProblems []tracks.Problem
	for _, p := range tp.Problems {
		if strings.EqualFold(p.Status, "open") || p.Status == "" {
			openProblems = append(openProblems, p)
		}
	}
	if len(openProblems) == 0 {
		return nil, nil, fmt.Errorf("track %s has no open problems", opts.Track)
	}
	sort.SliceStable(openProblems, func(i, j int) bool {
		if openProblems[i].Priority != openProblems[j].Priority {
			return openProblems[i].Priority < openProblems[j].Priority
		}
		return openProblems[i].ID < openProblems[j].ID
	})
	return reg, openProblems, nil
}

func resolveLoopDirs(opts Options) (repoRoot, pyBin, outDir string, err error) {
	repoRoot, pyBin, err = tactics.FindRepoRootAndPython()
	if err != nil {
		return "", "", "", err
	}
	if opts.repoRoot != "" {
		repoRoot = opts.repoRoot
	}
	outDir = opts.OutDir
	if outDir != "" {
		outDir, err = filepath.Abs(outDir)
		if err != nil {
			return "", "", "", err
		}
	}
	if outDir == "" {
		outDir = filepath.Join(repoRoot, "out", "loops", opts.Track)
	}
	return repoRoot, pyBin, outDir, nil
}

func initLoopRunner(opts Options) (*loopRunner, error) {
	if err := normalizeLoopOptions(&opts); err != nil {
		return nil, err
	}
	reg, openProblems, err := loadOpenTrackProblems(opts)
	if err != nil {
		return nil, err
	}
	var store *telemetry.Store
	if opts.TelemetryDB != "" {
		store, err = telemetry.Open(opts.TelemetryDB)
		if err != nil {
			return nil, err
		}
		// Python runners execute from the repository root, not the caller's cwd.
		opts.TelemetryDB = store.DBPath
	}
	repoRoot, pyBin, outDir, err := resolveLoopDirs(opts)
	if err != nil {
		if store != nil {
			_ = store.Close()
		}
		return nil, err
	}
	return &loopRunner{
		opts:         opts,
		reg:          reg,
		openProblems: openProblems,
		store:        store,
		repoRoot:     repoRoot,
		pyBin:        pyBin,
		outDir:       outDir,
	}, nil
}

func (r *loopRunner) close() {
	if r.store != nil {
		_ = r.store.Close()
	}
}

func (r *loopRunner) checkStop(ctx context.Context) (stoppedByFile bool, err error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if r.opts.StopFile != "" {
		if _, serr := os.Stat(r.opts.StopFile); serr == nil {
			return true, nil
		}
	}
	return false, nil
}

func resolveWaveStrategy(prob tracks.Problem) string {
	if prob.Strategy != "" {
		return prob.Strategy
	}
	if prob.Evaluator == "lean_proof_search" {
		return "lean_proof_search"
	}
	return "evolutionary_witness"
}

func (r *loopRunner) runDryWave(ctx context.Context, w *waveExec) (WaveResult, error) {
	w.wr.Status = "dry_run_ok"
	w.wr.ElapsedMS = time.Since(w.t0).Milliseconds()
	if r.store != nil {
		// P1-10: dry-run MUST NOT log a proved unit or set comparator_pass=true!
		_, lerr := r.store.LogEvent(ctx, telemetry.Event{
			RunID:          r.opts.RunID,
			Track:          r.opts.Track,
			ProblemID:      w.prob.ID,
			Wave:           w.wave,
			Stage:          "loop_dry_run",
			Source:         "loop",
			LemmaName:      w.prob.ID,
			PassAtK:        0.0,
			ReplLatencyMS:  float64(w.wr.ElapsedMS),
			ComparatorPass: false,
			Notes:          "dnd=clear strategy=" + w.strategy + " evaluator=" + w.prob.Evaluator,
		})
		if lerr != nil {
			return w.wr, lerr
		}
	}
	return w.wr, nil
}

func (r *loopRunner) authorizeAndPrepareWave(ctx context.Context, w *waveExec) error {
	req, evalBundle, err := waveRequestWithBundle(r.repoRoot, r.opts, w.prob, w.wave)
	if err != nil {
		return err
	}
	authorized, err := novelty.RequireClearance(ctx, req)
	if err != nil {
		_, logErr := r.store.RecordGate(r.opts.Track, w.prob.ID, novelty.NoveltyVerdict{Verdict: novelty.Manual, Reason: "blocked clearance"}, r.opts.Clearance.Offline)
		return errors.Join(err, logErr)
	}
	gate, err := r.store.RecordGate(r.opts.Track, w.prob.ID, novelty.NoveltyVerdict{Verdict: novelty.Pass, Reason: "authenticated clearance"}, false)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.computeStart = time.Now()
	if err := os.MkdirAll(r.outDir, 0o700); err != nil {
		return err
	}
	waveDir, err := os.MkdirTemp(r.outDir, fmt.Sprintf("wave_%03d_%s-", w.wave, w.prob.ID))
	if err != nil {
		return err
	}
	w.req = req
	w.evalBundle = evalBundle
	w.authorized = authorized
	w.gate = gate
	w.waveDir = waveDir
	return nil
}

func writeProofSearchArtifact(waveDir string, doc map[string]any) error {
	rawRes, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(waveDir, "lean_proof_search_result.json"), append(rawRes, '\n'), 0o644)
}

func (r *loopRunner) runLeanProofSearchWave(ctx context.Context, w *waveExec) (WaveResult, error) {
	repairedLean := filepath.Join(w.waveDir, "Repaired.lean")
	repairRes, repairErr := tactics.Repair(ctx, tactics.RepairOptions{
		File:           w.req.Path,
		Clearance:      w.req.Config,
		Snapshot:       w.authorized.Snapshot(),
		TargetDecl:     w.req.TargetDecl,
		MaterializeDir: w.waveDir,
		Out:            repairedLean,
		TelemetryDB:    r.opts.TelemetryDB,
		RunID:          r.opts.RunID,
		Track:          r.opts.Track,
		ProblemID:      w.prob.ID,
		Wave:           w.wave,
		Stage:          "lean_proof_search",
	})
	if repairErr != nil && repairRes.InputFile == "" {
		return w.wr, fmt.Errorf("wave %d lean_proof_search apollo failed: %w", w.wave, repairErr)
	}
	targetLean := repairRes.InputFile
	if repairRes.SorryBefore > 0 && repairRes.TacticCascadeAttempts == 0 {
		return w.wr, fmt.Errorf("wave %d lean_proof_search apollo recorded 0 tactic attempts on %d sorry holes",
			w.wave, repairRes.SorryBefore)
	}
	status := "lean_proof_search_executed"
	if repairRes.CompiledOK && repairRes.SorryAfter == 0 {
		status = "lean_proof_search_candidate_ready"
	}
	resultDoc := map[string]any{
		"schema_version":          "ar-v6.proof_search.v2",
		"problem_id":              w.prob.ID,
		"problem_title":           w.prob.Title,
		"formal_conjectures_ref":  w.prob.FormalConjecturesRef,
		"strategy":                "lean_proof_search",
		"numerical_probe_invoked": false,
		"apollo_executed":         true,
		"target_lean":             targetLean,
		"repaired_lean":           repairedLean,
		"apollo_result":           repairRes,
		"comparator_pass":         false,
		"certified":               false,
		"status":                  status,
	}
	if err := writeProofSearchArtifact(w.waveDir, resultDoc); err != nil {
		return w.wr, err
	}
	w.wr.Status = status
	w.wr.EvaluatorCertified = false
	w.wr.KernelVerified = false
	w.wr.TacticCascadeAttempts = repairRes.TacticCascadeAttempts
	w.wr.TacticCascadeHits = repairRes.TacticCascadeHits
	w.wr.SorryBefore = repairRes.SorryBefore
	w.wr.SorryAfter = repairRes.SorryAfter
	w.wr.ApolloTargetFile = targetLean
	w.wr.ApolloOutputFile = repairedLean
	// Account for orchestration in addition to the latency already
	// recorded in lemma_events, without counting that latency twice.
	if err := r.store.RecordSearch(w.gate, overhead(w.computeStart, repairRes.ReplLatencyMS), status == "lean_proof_search_executed"); err != nil {
		return w.wr, err
	}
	w.wr.ElapsedMS = time.Since(w.t0).Milliseconds()
	return w.wr, nil
}

func (r *loopRunner) buildEvolutionArgs(w *waveExec, mat *MaterializedBundle, paths evolvePaths) ([]string, error) {
	params := w.req.Params
	args := []string{
		"-B", "-c", loadEvaluator,
		mat.LeanCertEmit,
		mat.IslandArchive,
		mat.Evaluators,
		mat.Runner,
		"--problem", w.prob.Evaluator,
		"--dim", fmt.Sprint(params["problemDim"]),
		"--generations", fmt.Sprint(params["generations"]),
		"--pop-size", fmt.Sprint(params["pop_size"]),
		"--islands", fmt.Sprint(params["islands"]),
		"--seed", fmt.Sprint(params["seed"]),
		"--wave", fmt.Sprint(w.wave),
		"--out", paths.evOut,
		"--emit-lean", paths.leanCert,
		"--run-id", r.opts.RunID,
		"--track", r.opts.Track,
		"--problem-id", w.prob.ID,
	}
	rawParams, err := novelty.Canonical(params["params"])
	if err != nil {
		return nil, err
	}
	args = append(args, "--params-json", string(rawParams))
	if r.opts.TelemetryDB != "" {
		args = append(args, "--telemetry-db", r.opts.TelemetryDB)
	}
	return args, nil
}

func isKernelVerifiedCert(rec verifier.Receipt) bool {
	return rec.Status == "verified" && rec.ComparatorPass && rec.LeancheckerPass && rec.SandboxEnforced && rec.SorryCount == 0 && rec.Outcome != "archive_replay"
}

func (r *loopRunner) maybeVerifyEvolutionCert(ctx context.Context, w *waveExec, leanCert string, bestCertified bool) (string, bool) {
	st, err := os.Stat(leanCert)
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	if !bestCertified || r.opts.CertVerify == nil {
		return leanCert, false
	}
	rec, vErr := verifier.Verify(ctx, verifier.Options{
		Clearance:     r.opts.CertVerify.Clearance,
		Track:         r.opts.Track,
		ProblemID:     w.prob.ID,
		ChallengePath: r.opts.CertVerify.ChallengePath,
		SolutionPath:  leanCert,
		TargetDecl:    r.opts.CertVerify.TargetDecl,
		ChallengeDecl: r.opts.CertVerify.ChallengeDecl,
		ReceiptPath:   filepath.Join(w.waveDir, "cert_audit_receipt.json"),
		LeanRoot:      r.opts.CertVerify.LeanRoot,
	})
	return leanCert, vErr == nil && isKernelVerifiedCert(rec)
}

func (r *loopRunner) runEvolutionWave(ctx context.Context, w *waveExec) (WaveResult, error) {
	// Live evolutionary_witness wave: execute problem-specific AlphaEvolve evaluator
	// using all four composite-hash-pinned immutable modules.
	if w.prob.Evaluator == "" {
		return w.wr, fmt.Errorf("problem %s has strategy=%q but missing evaluator", w.prob.ID, w.strategy)
	}
	paths := evolvePaths{
		evOut:    filepath.Join(w.waveDir, "evolve_out.json"),
		leanCert: filepath.Join(w.waveDir, "Cert.lean"),
	}
	matBundle, err := w.evalBundle.Materialize(w.waveDir, w.authorized.Bytes())
	if err != nil {
		return w.wr, err
	}
	args, err := r.buildEvolutionArgs(w, matBundle, paths)
	if err != nil {
		return w.wr, err
	}
	if _, err := novelty.RunCommand(ctx, r.repoRoot, r.pyBin, args, nil, nil); err != nil {
		return w.wr, fmt.Errorf("wave %d evolve failed: %w", w.wave, err)
	}
	rawEv, err := os.ReadFile(paths.evOut)
	if err != nil {
		return w.wr, err
	}
	var parsed struct {
		ElapsedMS      float64 `json:"elapsed_ms"`
		BestFitness    float64 `json:"best_fitness"`
		BestCertified  bool    `json:"best_certified"`
		PrunedBranches int     `json:"pruned_branches"`
	}
	if err := json.Unmarshal(rawEv, &parsed); err != nil {
		return w.wr, err
	}
	w.wr.EvaluatorSHA256 = w.evalBundle.CompositeSHA256
	w.wr.BestFitness = parsed.BestFitness
	w.wr.EvaluatorCertified = parsed.BestCertified
	w.wr.PrunedBranches = parsed.PrunedBranches
	w.wr.CertPath, w.wr.KernelVerified = r.maybeVerifyEvolutionCert(ctx, w, paths.leanCert, parsed.BestCertified)
	if err := r.store.RecordSearch(w.gate, overhead(w.computeStart, parsed.ElapsedMS), !w.wr.EvaluatorCertified); err != nil {
		return w.wr, err
	}
	w.wr.ElapsedMS = time.Since(w.t0).Milliseconds()
	return w.wr, nil
}

func (r *loopRunner) runWave(ctx context.Context, wave int) (WaveResult, error) {
	prob := r.openProblems[(wave-1)%len(r.openProblems)]
	strategy := resolveWaveStrategy(prob)
	w := &waveExec{
		wave:     wave,
		prob:     prob,
		strategy: strategy,
		t0:       time.Now(),
		wr: WaveResult{
			Wave:         wave,
			Track:        r.opts.Track,
			ProblemID:    prob.ID,
			ProblemTitle: prob.Title,
			Strategy:     strategy,
			Evaluator:    prob.Evaluator,
			DryRun:       r.opts.DryRun,
			DNDChecked:   true,
			Status:       "completed",
		},
	}
	dnd, err := r.reg.CheckDup(prob.ID + " " + prob.Title)
	if err != nil {
		return w.wr, err
	}
	if dnd.Blocked {
		return w.wr, fmt.Errorf("HARD STOP: %s matched %s", prob.ID, dnd.EntryID)
	}
	if r.opts.DryRun {
		return r.runDryWave(ctx, w)
	}
	if err := r.authorizeAndPrepareWave(ctx, w); err != nil {
		return w.wr, err
	}
	if w.req.Kind == novelty.Lean {
		return r.runLeanProofSearchWave(ctx, w)
	}
	return r.runEvolutionWave(ctx, w)
}

// Run executes the infinite/bounded track discovery loop with fail-closed DND gating
// and graceful stop-file pausing.
func Run(ctx context.Context, opts Options) (Summary, error) {
	runner, err := initLoopRunner(opts)
	if err != nil {
		return Summary{}, err
	}
	defer runner.close()

	sum := Summary{
		RunID:  runner.opts.RunID,
		Track:  runner.opts.Track,
		DryRun: runner.opts.DryRun,
		Waves:  []WaveResult{},
	}
	for wave := 1; runner.opts.Infinite || wave <= runner.opts.MaxWaves; wave++ {
		stopped, err := runner.checkStop(ctx)
		if err != nil {
			return sum, err
		}
		if stopped {
			sum.StoppedByFile = true
			return sum, nil
		}
		wr, err := runner.runWave(ctx, wave)
		if err != nil {
			return sum, err
		}
		sum.Waves = append(sum.Waves, wr)
		sum.WavesCompleted = wave
	}
	return sum, nil
}

func overhead(start time.Time, loggedMS float64) telemetry.Usage {
	return telemetry.Usage{WallMS: max(0, float64(time.Since(start))/float64(time.Millisecond)-loggedMS)}
}

func problemDim(prob tracks.Problem) int {
	for _, key := range []string{"dim", "block_len", "n_runners", "num_vertices", "bins"} {
		if v, ok := prob.Params[key]; ok {
			switch n := v.(type) {
			case float64:
				if int(n) > 0 {
					return int(n)
				}
			case int:
				if n > 0 {
					return n
				}
			}
		}
	}
	return 5
}

// Load all four composite-hash-pinned modules from their immutable materialized
// snapshots before executing runner.py as __main__. No workspace evolve module
// or bytecode cache is read.
const loadEvaluator = `import importlib, sys, types
lean_cert_path, island_path, eval_path, runner_path = sys.argv[1:5]
del sys.argv[1:5]
pkg = importlib.import_module('engine.v6.evolve')
def _load(sub, path):
    fq = 'engine.v6.evolve.' + sub
    mod = types.ModuleType(fq)
    mod.__file__ = path
    mod.__package__ = 'engine.v6.evolve'
    sys.modules[fq] = mod
    setattr(pkg, sub, mod)
    with open(path, 'rb') as source:
        exec(compile(source.read(), path, 'exec'), mod.__dict__)
    return mod
_load('lean_cert_emit', lean_cert_path)
_load('island_archive', island_path)
_load('evaluators', eval_path)
main_mod = types.ModuleType('__main__')
main_mod.__file__ = runner_path
main_mod.__package__ = 'engine.v6.evolve'
sys.modules['__main__'] = main_mod
with open(runner_path, 'rb') as source:
    exec(compile(source.read(), runner_path, 'exec'), main_mod.__dict__)`

func waveRequest(root string, opts Options, p tracks.Problem, wave int) (novelty.Request, error) {
	req, _, err := waveRequestWithBundle(root, opts, p, wave)
	return req, err
}

func candidateLeanPaths(root string, p tracks.Problem) []string {
	var paths []string
	if p.LeanFile != "" {
		if filepath.IsAbs(p.LeanFile) {
			paths = append(paths, p.LeanFile)
		} else {
			paths = append(paths, filepath.Join(root, p.LeanFile), filepath.Join(root, "verification/lean", p.LeanFile))
		}
	}
	if p.LeanModule != "" {
		paths = append(paths, filepath.Join(root, "verification/lean", strings.ReplaceAll(p.LeanModule, ".", "/")+".lean"))
	}
	return paths
}

func buildLeanWaveRequest(root string, p tracks.Problem, r novelty.Request) (novelty.Request, error) {
	r.Kind = novelty.Lean
	for _, path := range candidateLeanPaths(root, p) {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		snap, err := novelty.ResolveTargetSnapshot(path, r.Kind)
		if err != nil {
			return r, err
		}
		r.Path = path
		r.Snapshot = snap
		r.TargetDecl = snap.Declaration()
		if r.TargetDecl == "" {
			return r, novelty.ErrMissingTarget
		}
		return r, nil
	}
	return r, novelty.ErrMissingTarget
}

func buildEvolutionWaveRequest(root string, p tracks.Problem, wave int, r novelty.Request) (novelty.Request, *EvaluatorBundle, error) {
	if p.Evaluator == "" {
		return r, nil, novelty.ErrMissingTarget
	}
	bundle, err := LoadEvaluatorBundle(root)
	if err != nil {
		return r, nil, err
	}
	r.Kind = novelty.Evolution
	r.Path = filepath.Join(root, "engine/v6/evolve/evaluators.py")
	r.EvaluatorID = p.Evaluator
	if p.Params == nil {
		p.Params = map[string]any{}
	}
	strategy := resolveWaveStrategy(p)
	var method any = strategy
	if v, ok := p.Params["method"]; ok {
		method = v
	}
	r.Params = map[string]any{
		"params":           p.Params,
		"strategy":         strategy,
		"method":           method,
		"problemDim":       problemDim(p),
		"generations":      3,
		"pop_size":         8,
		"islands":          3,
		"seed":             20261214 + wave,
		"evaluator_sha256": bundle.CompositeSHA256,
	}
	r.Snapshot, err = novelty.ResolveTargetSnapshot(r.Path, r.Kind)
	if err != nil {
		return r, nil, err
	}
	if r.Snapshot.Digest() != bundle.FileHashes["evaluators.py"] {
		return r, nil, errors.New("evaluators.py changed during bundle pinning")
	}
	return r, bundle, nil
}

func waveRequestWithBundle(root string, opts Options, p tracks.Problem, wave int) (novelty.Request, *EvaluatorBundle, error) {
	r := novelty.Request{Config: opts.Clearance, Track: opts.Track, ProblemID: p.ID, Title: p.Title, Statement: p.Summary}
	if !validCatalogIDRe.MatchString(p.ID) {
		return r, nil, errors.New("invalid catalog id")
	}
	if st, err := os.Stat(r.Config.ClearancePath); err == nil && st.IsDir() {
		r.Config.ClearancePath = filepath.Join(r.Config.ClearancePath, fmt.Sprintf("wave_%03d_%s.json", wave, p.ID))
	}
	if p.Strategy == "lean_proof_search" || p.Evaluator == "lean_proof_search" {
		req, err := buildLeanWaveRequest(root, p, r)
		return req, nil, err
	}
	return buildEvolutionWaveRequest(root, p, wave, r)
}
