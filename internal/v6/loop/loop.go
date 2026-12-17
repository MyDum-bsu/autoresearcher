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

// Run executes the infinite/bounded track discovery loop with fail-closed DND gating
// and graceful stop-file pausing.
func Run(ctx context.Context, opts Options) (Summary, error) {
	if opts.Clearance.Offline {
		return Summary{}, errors.New("offline: runners disabled")
	}
	if opts.Track == "" {
		return Summary{}, errors.New("--track is required (track1..track5)")
	}
	if !opts.Infinite && opts.MaxWaves <= 0 {
		opts.MaxWaves = 1
	}
	if opts.RunID == "" {
		opts.RunID = fmt.Sprintf("loop-%s-%d", opts.Track, time.Now().UTC().Unix())
	}

	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		return Summary{}, err
	}
	cat := opts.catalog
	if cat == nil {
		cat, err = tracks.LoadCatalog("")
	}
	if err != nil {
		return Summary{}, err
	}
	tp, err := cat.GetTrack(opts.Track)
	if err != nil {
		return Summary{}, err
	}
	var openProblems []tracks.Problem
	for _, p := range tp.Problems {
		if strings.EqualFold(p.Status, "open") || p.Status == "" {
			openProblems = append(openProblems, p)
		}
	}
	if len(openProblems) == 0 {
		return Summary{}, fmt.Errorf("track %s has no open problems", opts.Track)
	}
	sort.SliceStable(openProblems, func(i, j int) bool {
		if openProblems[i].Priority != openProblems[j].Priority {
			return openProblems[i].Priority < openProblems[j].Priority
		}
		return openProblems[i].ID < openProblems[j].ID
	})

	if !opts.DryRun && opts.TelemetryDB == "" {
		opts.TelemetryDB = telemetry.DefaultDB
	}
	var store *telemetry.Store
	if opts.TelemetryDB != "" {
		store, err = telemetry.Open(opts.TelemetryDB)
		if err != nil {
			return Summary{}, err
		}
		defer store.Close()
		// Python runners execute from the repository root, not the caller's cwd.
		opts.TelemetryDB = store.DBPath
	}

	repoRoot, pyBin, err := tactics.FindRepoRootAndPython()
	if err != nil {
		return Summary{}, err
	}
	if opts.repoRoot != "" {
		repoRoot = opts.repoRoot
	}
	outDir := opts.OutDir
	if outDir != "" {
		outDir, err = filepath.Abs(outDir)
		if err != nil {
			return Summary{}, err
		}
	}
	if outDir == "" {
		outDir = filepath.Join(repoRoot, "out", "loops", opts.Track)
	}

	sum := Summary{
		RunID:  opts.RunID,
		Track:  opts.Track,
		DryRun: opts.DryRun,
		Waves:  []WaveResult{},
	}

	for wave := 1; opts.Infinite || wave <= opts.MaxWaves; wave++ {
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		if opts.StopFile != "" {
			if _, serr := os.Stat(opts.StopFile); serr == nil {
				sum.StoppedByFile = true
				return sum, nil
			}
		}

		prob := openProblems[(wave-1)%len(openProblems)]
		t0 := time.Now()

		strategy := prob.Strategy
		if strategy == "" {
			if prob.Evaluator == "lean_proof_search" {
				strategy = "lean_proof_search"
			} else {
				strategy = "evolutionary_witness"
			}
		}

		wr := WaveResult{
			Wave:         wave,
			Track:        opts.Track,
			ProblemID:    prob.ID,
			ProblemTitle: prob.Title,
			Strategy:     strategy,
			Evaluator:    prob.Evaluator,
			DryRun:       opts.DryRun,
			DNDChecked:   true,
			Status:       "completed",
		}

		dnd, err := reg.CheckDup(prob.ID + " " + prob.Title)
		if err != nil {
			return sum, err
		}
		if dnd.Blocked {
			return sum, fmt.Errorf("HARD STOP: %s matched %s", prob.ID, dnd.EntryID)
		}
		if opts.DryRun {
			wr.Status = "dry_run_ok"
			wr.ElapsedMS = time.Since(t0).Milliseconds()
			if store != nil {
				// P1-10: dry-run MUST NOT log a proved unit or set comparator_pass=true!
				_, lerr := store.LogEvent(ctx, telemetry.Event{
					RunID:          opts.RunID,
					Track:          opts.Track,
					ProblemID:      prob.ID,
					Wave:           wave,
					Stage:          "loop_dry_run",
					Source:         "loop",
					LemmaName:      prob.ID,
					PassAtK:        0.0,
					ReplLatencyMS:  float64(wr.ElapsedMS),
					ComparatorPass: false,
					Notes:          "dnd=clear strategy=" + strategy + " evaluator=" + prob.Evaluator,
				})
				if lerr != nil {
					return sum, lerr
				}
			}
			sum.Waves = append(sum.Waves, wr)
			sum.WavesCompleted = wave
			continue
		}

		req, evalBundle, err := waveRequestWithBundle(repoRoot, opts, prob, wave)
		if err != nil {
			return sum, err
		}
		authorized, err := novelty.RequireClearance(ctx, req)
		if err != nil {
			_, logErr := store.RecordGate(opts.Track, prob.ID, novelty.NoveltyVerdict{Verdict: novelty.Manual, Reason: "blocked clearance"}, opts.Clearance.Offline)
			return sum, errors.Join(err, logErr)
		}
		gate, err := store.RecordGate(opts.Track, prob.ID, novelty.NoveltyVerdict{Verdict: novelty.Pass, Reason: "authenticated clearance"}, false)
		if err != nil {
			return sum, err
		}
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		computeStart := time.Now()
		if err := os.MkdirAll(outDir, 0700); err != nil {
			return sum, err
		}
		waveDir, err := os.MkdirTemp(outDir, fmt.Sprintf("wave_%03d_%s-", wave, prob.ID))
		if err != nil {
			return sum, err
		}
		if req.Kind == novelty.Lean {
			targetLean := req.Path
			repairedLean := filepath.Join(waveDir, "Repaired.lean")
			repairRes, repairErr := tactics.Repair(ctx, tactics.RepairOptions{
				File:           targetLean,
				Clearance:      req.Config,
				Snapshot:       authorized.Snapshot(),
				TargetDecl:     req.TargetDecl,
				MaterializeDir: waveDir,
				Out:            repairedLean,
				TelemetryDB:    opts.TelemetryDB,
				RunID:          opts.RunID,
				Track:          opts.Track,
				ProblemID:      prob.ID,
				Wave:           wave,
				Stage:          "lean_proof_search",
			})
			if repairErr != nil && repairRes.InputFile == "" {
				return sum, fmt.Errorf("wave %d lean_proof_search apollo failed: %w", wave, repairErr)
			}
			targetLean = repairRes.InputFile
			if repairRes.SorryBefore > 0 && repairRes.TacticCascadeAttempts == 0 {
				return sum, fmt.Errorf("wave %d lean_proof_search apollo recorded 0 tactic attempts on %d sorry holes",
					wave, repairRes.SorryBefore)
			}

			status := "lean_proof_search_executed"
			if repairRes.CompiledOK && repairRes.SorryAfter == 0 {
				status = "lean_proof_search_candidate_ready"
			}
			resultPath := filepath.Join(waveDir, "lean_proof_search_result.json")
			resultDoc := map[string]any{
				"schema_version":          "ar-v6.proof_search.v2",
				"problem_id":              prob.ID,
				"problem_title":           prob.Title,
				"formal_conjectures_ref":  prob.FormalConjecturesRef,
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
			rawRes, merr := json.MarshalIndent(resultDoc, "", "  ")
			if merr != nil {
				return sum, merr
			}
			if werr := os.WriteFile(resultPath, append(rawRes, '\n'), 0o644); werr != nil {
				return sum, werr
			}

			wr.Status = status
			wr.EvaluatorCertified = false
			wr.KernelVerified = false
			wr.TacticCascadeAttempts = repairRes.TacticCascadeAttempts
			wr.TacticCascadeHits = repairRes.TacticCascadeHits
			wr.SorryBefore = repairRes.SorryBefore
			wr.SorryAfter = repairRes.SorryAfter
			wr.ApolloTargetFile = targetLean
			wr.ApolloOutputFile = repairedLean
			// Account for orchestration in addition to the latency already
			// recorded in lemma_events, without counting that latency twice.
			if err := store.RecordSearch(gate, overhead(computeStart, repairRes.ReplLatencyMS), status == "lean_proof_search_executed"); err != nil {
				return sum, err
			}
			wr.ElapsedMS = time.Since(t0).Milliseconds()
			sum.Waves = append(sum.Waves, wr)
			sum.WavesCompleted = wave
			continue
		}

		// Live evolutionary_witness wave: execute problem-specific AlphaEvolve evaluator
		// using all four composite-hash-pinned immutable modules.
		evOut := filepath.Join(waveDir, "evolve_out.json")
		leanCert := filepath.Join(waveDir, "Cert.lean")
		evalName := prob.Evaluator
		if evalName == "" {
			return sum, fmt.Errorf("problem %s has strategy=%q but missing evaluator", prob.ID, strategy)
		}
		params := req.Params
		matBundle, err := evalBundle.Materialize(waveDir, authorized.Bytes())
		if err != nil {
			return sum, err
		}
		args := []string{
			"-B", "-c", loadEvaluator,
			matBundle.LeanCertEmit,
			matBundle.IslandArchive,
			matBundle.Evaluators,
			matBundle.Runner,
			"--problem", evalName,
			"--dim", fmt.Sprint(params["problemDim"]),
			"--generations", fmt.Sprint(params["generations"]),
			"--pop-size", fmt.Sprint(params["pop_size"]),
			"--islands", fmt.Sprint(params["islands"]),
			"--seed", fmt.Sprint(params["seed"]),
			"--wave", fmt.Sprint(wave),
			"--out", evOut,
			"--emit-lean", leanCert,
			"--run-id", opts.RunID,
			"--track", opts.Track,
			"--problem-id", prob.ID,
		}
		rawParams, err := novelty.Canonical(params["params"])
		if err != nil {
			return sum, err
		}
		args = append(args, "--params-json", string(rawParams))
		if opts.TelemetryDB != "" {
			args = append(args, "--telemetry-db", opts.TelemetryDB)
		}
		if _, err := novelty.RunCommand(ctx, repoRoot, pyBin, args, nil, nil); err != nil {
			return sum, fmt.Errorf("wave %d evolve failed: %w", wave, err)
		}
		rawEv, rerr := os.ReadFile(evOut)
		if rerr != nil {
			return sum, rerr
		}
		var parsed struct {
			ElapsedMS      float64 `json:"elapsed_ms"`
			BestFitness    float64 `json:"best_fitness"`
			BestCertified  bool    `json:"best_certified"`
			PrunedBranches int     `json:"pruned_branches"`
		}
		if jerr := json.Unmarshal(rawEv, &parsed); jerr != nil {
			return sum, jerr
		}
		wr.EvaluatorSHA256 = evalBundle.CompositeSHA256
		wr.BestFitness = parsed.BestFitness
		wr.EvaluatorCertified = parsed.BestCertified
		wr.KernelVerified = false
		wr.PrunedBranches = parsed.PrunedBranches
		if st, serr := os.Stat(leanCert); serr == nil && st.Mode().IsRegular() {
			wr.CertPath = leanCert
			if parsed.BestCertified && opts.CertVerify != nil {
				certReceipt := filepath.Join(waveDir, "cert_audit_receipt.json")
				rec, vErr := verifier.Verify(ctx, verifier.Options{
					Clearance:     opts.CertVerify.Clearance,
					Track:         opts.Track,
					ProblemID:     prob.ID,
					ChallengePath: opts.CertVerify.ChallengePath,
					SolutionPath:  leanCert,
					TargetDecl:    opts.CertVerify.TargetDecl,
					ChallengeDecl: opts.CertVerify.ChallengeDecl,
					ReceiptPath:   certReceipt,
					LeanRoot:      opts.CertVerify.LeanRoot,
				})
				if vErr == nil && rec.Status == "verified" && rec.ComparatorPass && rec.LeancheckerPass && rec.SandboxEnforced && rec.SorryCount == 0 && rec.Outcome != "archive_replay" {
					wr.KernelVerified = true
				}
			}
		}
		if err := store.RecordSearch(gate, overhead(computeStart, parsed.ElapsedMS), !wr.EvaluatorCertified); err != nil {
			return sum, err
		}
		wr.ElapsedMS = time.Since(t0).Milliseconds()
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

func waveRequestWithBundle(root string, opts Options, p tracks.Problem, wave int) (novelty.Request, *EvaluatorBundle, error) {
	r := novelty.Request{Config: opts.Clearance, Track: opts.Track, ProblemID: p.ID, Title: p.Title, Statement: p.Summary}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(p.ID) {
		return r, nil, errors.New("invalid catalog id")
	}
	if st, err := os.Stat(r.Config.ClearancePath); err == nil && st.IsDir() {
		r.Config.ClearancePath = filepath.Join(r.Config.ClearancePath, fmt.Sprintf("wave_%03d_%s.json", wave, p.ID))
	}
	if p.Strategy == "lean_proof_search" || p.Evaluator == "lean_proof_search" {
		r.Kind = novelty.Lean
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
		for _, path := range paths {
			if _, err := os.Lstat(path); os.IsNotExist(err) {
				continue
			}
			snap, err := novelty.ResolveTargetSnapshot(path, r.Kind)
			if err != nil {
				return r, nil, err
			}
			r.Path = path
			r.Snapshot = snap
			r.TargetDecl = snap.Declaration()
			if r.TargetDecl == "" {
				return r, nil, novelty.ErrMissingTarget
			}
			return r, nil, nil
		}
		return r, nil, novelty.ErrMissingTarget
	}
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
	r.Params = map[string]any{"params": p.Params}
	method := p.Strategy
	if method == "" {
		method = "evolutionary_witness"
	}
	r.Params["strategy"] = method
	r.Params["method"] = method
	if v, ok := p.Params["method"]; ok {
		r.Params["method"] = v
	}
	r.Params["problemDim"] = problemDim(p)
	r.Params["generations"] = 3
	r.Params["pop_size"] = 8
	r.Params["islands"] = 3
	r.Params["seed"] = 20261214 + wave
	r.Params["evaluator_sha256"] = bundle.CompositeSHA256
	r.Snapshot, err = novelty.ResolveTargetSnapshot(r.Path, r.Kind)
	if err != nil {
		return r, nil, err
	}
	if r.Snapshot.Digest() != bundle.FileHashes["evaluators.py"] {
		return r, nil, errors.New("evaluators.py changed during bundle pinning")
	}
	return r, bundle, nil
}
