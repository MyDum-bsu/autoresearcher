package tactics

import (
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/verifier"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRepairTimeout      = 5 * time.Minute
	defaultApolloProbeTimeout = 120 * time.Second
)

// RepairOptions configures an APOLLO cheap-first tactic repair cascade run.
type RepairOptions struct {
	Clearance                  novelty.Config
	Snapshot                   *novelty.TargetSnapshot
	TargetDecl, MaterializeDir string
	File                       string
	Out                        string
	LeanRoot                   string
	TelemetryDB                string
	RunID                      string
	Track                      string
	ProblemID                  string
	Wave                       int
	Stage                      string
	Timeout                    time.Duration
	PythonBin                  string
}

// RepairResult captures the JSON output of engine.v6.apollo_cascade.
type RepairResult struct {
	InputFile             string            `json:"input_file"`
	OutputFile            string            `json:"output_file"`
	SorryBefore           int               `json:"sorry_before"`
	SorryAfter            int               `json:"sorry_after"`
	SorryVelocity         float64           `json:"sorry_velocity"`
	TacticCascadeHits     int               `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int               `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64           `json:"tactic_cascade_hit_rate"`
	LLMEscalations        int               `json:"llm_escalations"`
	RepairRounds          int               `json:"repair_rounds"`
	ReplLatencyMS         float64           `json:"repl_latency_ms"`
	CompiledOK            bool              `json:"compiled_ok"`
	SandboxEnforced       bool              `json:"sandbox_enforced"`
	Replacements          map[string]string `json:"replacements"`
	LOCBefore             int               `json:"loc_before"`
	LOCAfter              int               `json:"loc_after"`
}

// CompressOptions configures a grh-lean 3-stage proof compression run.
type CompressOptions struct {
	Clearance   novelty.Config
	Challenge   string
	Solution    string
	Target      string
	Out         string
	VerifierBin string
	TelemetryDB string
	RunID       string
	Track       string
	ProblemID   string
	PythonBin   string
}

// CompressResult captures the JSON output of engine.v6.compressor.
type CompressResult struct {
	Challenge        string   `json:"challenge"`
	SolutionIn       string   `json:"solution_in"`
	SolutionOut      string   `json:"solution_out"`
	TargetDecl       string   `json:"target_decl"`
	LOCBefore        int      `json:"loc_before"`
	LOCAfter         int      `json:"loc_after"`
	LOCSaved         int      `json:"loc_saved"`
	CompressionRatio float64  `json:"compression_ratio"`
	AppliedStages    []string `json:"applied_stages"`
	RevertedStages   []string `json:"reverted_stages"`
	Verified         bool     `json:"verified"`
	ElapsedMS        float64  `json:"elapsed_ms"`
}

// FindRepoRootAndPython locates the repository root and preferred .venv Python interpreter.
func FindRepoRootAndPython() (repoRoot, pyBin string, err error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	dir := wd
	for {
		if _, serr := os.Stat(filepath.Join(dir, "engine", "v6", "apollo_cascade.py")); serr == nil {
			repoRoot = dir
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", fmt.Errorf("could not locate engine/v6/apollo_cascade.py from %s", wd)
		}
		dir = parent
	}
	venvPy := filepath.Join(repoRoot, ".venv", "bin", "python")
	if _, serr := os.Stat(venvPy); serr == nil {
		return repoRoot, venvPy, nil
	}
	return repoRoot, "python3", nil
}

func boundedRepairContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc, time.Duration) {
	if timeout > 0 {
		c, cancel := context.WithTimeout(ctx, timeout)
		return c, cancel, timeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 0 {
			return ctx, func() {}, rem
		}
	}
	c, cancel := context.WithTimeout(ctx, defaultRepairTimeout)
	return c, cancel, defaultRepairTimeout
}

func buildRepairArgs(path string, opts RepairOptions, probeTimeout time.Duration) []string {
	stepSec := defaultApolloProbeTimeout.Seconds()
	if probeTimeout > 0 && probeTimeout.Seconds() < stepSec {
		stepSec = probeTimeout.Seconds()
	}
	if stepSec < 1 {
		stepSec = 1
	}
	args := []string{
		"-B", "-m", "engine.v6.apollo_cascade",
		"--file=" + path,
		"--out=" + opts.Out,
		"--timeout=" + strconv.FormatFloat(stepSec, 'f', 0, 64),
	}
	if opts.LeanRoot != "" {
		args = append(args, "--lean-root="+opts.LeanRoot)
	}
	if opts.TelemetryDB != "" {
		args = append(args, "--telemetry-db="+opts.TelemetryDB)
	}
	if opts.RunID != "" {
		args = append(args, "--run-id="+opts.RunID)
	}
	if opts.Track != "" {
		args = append(args, "--track="+opts.Track)
	}
	if opts.ProblemID != "" {
		args = append(args, "--problem-id="+opts.ProblemID)
	}
	if opts.Wave > 0 {
		args = append(args, "--wave="+strconv.Itoa(opts.Wave))
	}
	if opts.Stage != "" {
		args = append(args, "--stage="+opts.Stage)
	}
	return args
}

func parseRepairOutput(stdout []byte, runErr error) (RepairResult, error) {
	var res RepairResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &res); err != nil {
		return RepairResult{}, fmt.Errorf("apollo_cascade invalid output (exit=%v)", runErr)
	}
	if !res.SandboxEnforced {
		return RepairResult{}, fmt.Errorf("apollo_cascade did not confirm bwrap sandbox enforcement")
	}
	return res, runErr
}

// Repair invokes the sandboxed APOLLO cheap-first tactic cascade and returns structured telemetry.
func Repair(ctx context.Context, opts RepairOptions) (RepairResult, error) {
	if strings.TrimSpace(opts.File) == "" || strings.TrimSpace(opts.Out) == "" {
		return RepairResult{}, fmt.Errorf("apollo_cascade requires non-empty File and Out paths")
	}
	if opts.Timeout < 0 {
		return RepairResult{}, fmt.Errorf("apollo_cascade timeout must be non-negative")
	}
	repoRoot, pyBin, err := FindRepoRootAndPython()
	if err != nil {
		return RepairResult{}, err
	}
	if opts.PythonBin != "" {
		pyBin = opts.PythonBin
	}
	runCtx, cancel, effTimeout := boundedRepairContext(ctx, opts.Timeout)
	defer cancel()

	a, err := novelty.RequireClearance(runCtx, novelty.Request{
		Config:     opts.Clearance,
		Track:      opts.Track,
		ProblemID:  opts.ProblemID,
		Kind:       novelty.Lean,
		Path:       opts.File,
		Snapshot:   opts.Snapshot,
		TargetDecl: opts.TargetDecl,
	})
	if err != nil {
		return RepairResult{}, err
	}
	path, err := a.MaterializeImmutableTarget(opts.MaterializeDir)
	if err != nil {
		return RepairResult{}, err
	}
	if opts.MaterializeDir == "" {
		defer os.RemoveAll(filepath.Dir(path))
	}
	args := buildRepairArgs(path, opts, effTimeout)

	stdout, runErr := novelty.RunCommand(runCtx, repoRoot, pyBin, args, nil, nil)
	return parseRepairOutput(stdout, runErr)
}

// Compress invokes grh-lean 3-stage proof compression with Pillar 1 zero-drift re-verification.
func Compress(ctx context.Context, opts CompressOptions) (CompressResult, error) {
	if strings.TrimSpace(opts.Challenge) == "" || strings.TrimSpace(opts.Solution) == "" ||
		strings.TrimSpace(opts.Target) == "" || strings.TrimSpace(opts.Out) == "" {
		return CompressResult{}, fmt.Errorf("compressor requires non-empty Challenge, Solution, Target, and Out")
	}
	vOpts := verifier.Options{
		Clearance:     opts.Clearance,
		Track:         opts.Track,
		ProblemID:     opts.ProblemID,
		ChallengePath: opts.Challenge,
		TargetDecl:    opts.Target,
	}
	auth, err := vOpts.Preflight(ctx)
	if err != nil {
		return CompressResult{}, err
	}
	if auth.Archive() {
		return CompressResult{}, fmt.Errorf("compress requires fresh Ed25519 clearance, not archive_replay")
	}
	repoRoot, pyBin, err := FindRepoRootAndPython()
	if err != nil {
		return CompressResult{}, err
	}
	if opts.PythonBin != "" {
		pyBin = opts.PythonBin
	}
	args := []string{
		"-B", "-m", "engine.v6.compressor",
		"--challenge=" + opts.Challenge,
		"--solution=" + opts.Solution,
		"--target=" + opts.Target,
		"--out=" + opts.Out,
	}
	if opts.VerifierBin != "" {
		args = append(args, "--verifier-bin="+opts.VerifierBin)
	}
	if opts.TelemetryDB != "" {
		args = append(args, "--telemetry-db="+opts.TelemetryDB)
	}
	if opts.RunID != "" {
		args = append(args, "--run-id="+opts.RunID)
	}
	if opts.Track != "" {
		args = append(args, "--track="+opts.Track)
	}
	if opts.ProblemID != "" {
		args = append(args, "--problem-id="+opts.ProblemID)
	}

	stdout, runErr := novelty.RunCommand(ctx, repoRoot, pyBin, args, nil, opts.Clearance.VerifyArgs(opts.Track, opts.ProblemID))
	var res CompressResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &res); err != nil {
		return CompressResult{}, fmt.Errorf("compressor invalid output (exit=%v)", runErr)
	}
	return res, runErr
}
