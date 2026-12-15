package tactics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// RepairOptions configures an APOLLO cheap-first tactic repair cascade run.
type RepairOptions struct {
	File        string
	Out         string
	LeanRoot    string
	TelemetryDB string
	RunID       string
	Track       string
	ProblemID   string
	Wave        int
	Stage       string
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
	Replacements          map[string]string `json:"replacements"`
	LOCBefore             int               `json:"loc_before"`
	LOCAfter              int               `json:"loc_after"`
}

// CompressOptions configures a grh-lean 3-stage proof compression run.
type CompressOptions struct {
	Challenge   string
	Solution    string
	Target      string
	Out         string
	VerifierBin string
	TelemetryDB string
	RunID       string
	Track       string
	ProblemID   string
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
	if v := os.Getenv("AR_V6_PYTHON"); v != "" {
		return repoRoot, v, nil
	}
	venvPy := filepath.Join(repoRoot, ".venv", "bin", "python")
	if _, serr := os.Stat(venvPy); serr == nil {
		return repoRoot, venvPy, nil
	}
	return repoRoot, "python3", nil
}

// Repair invokes the APOLLO cheap-first tactic cascade and returns structured telemetry.
func Repair(ctx context.Context, opts RepairOptions) (RepairResult, error) {
	repoRoot, pyBin, err := FindRepoRootAndPython()
	if err != nil {
		return RepairResult{}, err
	}
	args := []string{"-B", "-m", "engine.v6.apollo_cascade", "--file", opts.File, "--out", opts.Out}
	if opts.LeanRoot != "" {
		args = append(args, "--lean-root", opts.LeanRoot)
	}
	if opts.TelemetryDB != "" {
		args = append(args, "--telemetry-db", opts.TelemetryDB)
	}
	if opts.RunID != "" {
		args = append(args, "--run-id", opts.RunID)
	}
	if opts.Track != "" {
		args = append(args, "--track", opts.Track)
	}
	if opts.ProblemID != "" {
		args = append(args, "--problem-id", opts.ProblemID)
	}
	if opts.Wave > 0 {
		args = append(args, "--wave", strconv.Itoa(opts.Wave))
	}
	if opts.Stage != "" {
		args = append(args, "--stage", opts.Stage)
	}

	cmd := exec.CommandContext(ctx, pyBin, args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "LAKE_NO_CACHE=true")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var res RepairResult
	if jerr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res); jerr != nil {
		return RepairResult{}, fmt.Errorf("apollo_cascade parse failed (err=%v): stdout=%q stderr=%q",
			runErr, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	if runErr != nil {
		return res, fmt.Errorf("apollo_cascade exited with error: %w (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	return res, nil
}

// Compress invokes grh-lean 3-stage proof compression with Pillar 1 zero-drift re-verification.
func Compress(ctx context.Context, opts CompressOptions) (CompressResult, error) {
	repoRoot, pyBin, err := FindRepoRootAndPython()
	if err != nil {
		return CompressResult{}, err
	}
	args := []string{
		"-B", "-m", "engine.v6.compressor",
		"--challenge", opts.Challenge,
		"--solution", opts.Solution,
		"--target", opts.Target,
		"--out", opts.Out,
	}
	if opts.VerifierBin != "" {
		args = append(args, "--verifier-bin", opts.VerifierBin)
	}
	if opts.TelemetryDB != "" {
		args = append(args, "--telemetry-db", opts.TelemetryDB)
	}
	if opts.RunID != "" {
		args = append(args, "--run-id", opts.RunID)
	}
	if opts.Track != "" {
		args = append(args, "--track", opts.Track)
	}
	if opts.ProblemID != "" {
		args = append(args, "--problem-id", opts.ProblemID)
	}

	cmd := exec.CommandContext(ctx, pyBin, args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "LAKE_NO_CACHE=true")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var res CompressResult
	if jerr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res); jerr != nil {
		return CompressResult{}, fmt.Errorf("compressor parse failed (err=%v): stdout=%q stderr=%q",
			runErr, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	if runErr != nil {
		return res, fmt.Errorf("compressor exited with error: %w (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	return res, nil
}
