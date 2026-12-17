package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/loop"
	"autoresearcher/internal/v6/tactics"
	"autoresearcher/internal/v6/verifier"
)

type repairFlags struct {
	config    novelty.Config
	target    string
	file      string
	out       string
	leanRoot  string
	telDB     string
	runID     string
	track     string
	problemID string
}

func parseRepairFlags(args []string, stderr io.Writer) (repairFlags, int, error) {
	var f repairFlags
	fs := flag.NewFlagSet("repair", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.config.Flags(fs, false)
	fs.StringVar(&f.target, "target", "", "target declaration")
	fs.StringVar(&f.file, "file", "", "input Lean file containing sorry holes")
	fs.StringVar(&f.out, "out", "", "repaired output Lean file")
	fs.StringVar(&f.leanRoot, "lean-root", "", "optional path to verification/lean")
	fs.StringVar(&f.telDB, "telemetry-db", "", "optional SQLite telemetry DB")
	fs.StringVar(&f.runID, "run-id", "apollo-repair", "telemetry run ID")
	fs.StringVar(&f.track, "track", "track0", "telemetry track")
	fs.StringVar(&f.problemID, "problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return f, 2, nil
	}
	if fs.NArg() != 0 {
		return f, 2, errors.New("unexpected positional argument")
	}
	if f.config.Offline {
		return f, 2, errors.New("offline: runners disabled")
	}
	if f.file == "" || f.out == "" {
		return f, 2, errors.New("repair requires --file and --out")
	}
	return f, 0, nil
}

func cmdRepair(ctx context.Context, args []string, cfg runConfig) (int, error) {
	f, code, err := parseRepairFlags(args, cfg.stderr)
	if code != 0 {
		return code, err
	}
	a, err := novelty.RequireClearance(ctx, novelty.Request{
		Config:     f.config,
		Track:      f.track,
		ProblemID:  f.problemID,
		Path:       f.file,
		Kind:       novelty.Lean,
		TargetDecl: f.target,
	})
	if err != nil {
		return 2, err
	}
	res, err := tactics.Repair(ctx, tactics.RepairOptions{
		Clearance:   f.config,
		Snapshot:    a.Snapshot(),
		TargetDecl:  f.target,
		File:        f.file,
		Out:         f.out,
		LeanRoot:    f.leanRoot,
		TelemetryDB: f.telDB,
		RunID:       f.runID,
		Track:       f.track,
		ProblemID:   f.problemID,
		PythonBin:   cfg.pythonBin,
	})
	if err != nil {
		return 1, fmt.Errorf("repair failed: %w", err)
	}
	_ = printJSON(cfg.stdout, res)
	if !res.CompiledOK {
		return 1, nil
	}
	return 0, nil
}

type compressFlags struct {
	config    novelty.Config
	challenge string
	solution  string
	target    string
	out       string
	telDB     string
	runID     string
	track     string
	problemID string
}

func parseCompressFlags(args []string, stderr io.Writer) (compressFlags, int, error) {
	var f compressFlags
	fs := flag.NewFlagSet("compress", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.config.Flags(fs, true)
	fs.StringVar(&f.challenge, "challenge", "", "immutable Challenge.lean")
	fs.StringVar(&f.solution, "solution", "", "input Solution directory or file")
	fs.StringVar(&f.target, "target", "", "target theorem declaration name")
	fs.StringVar(&f.out, "out", "", "output compressed Solution directory or file")
	fs.Func("verifier-bin", "forbidden override (locked to current executable)", rejectVerifierBinOverride)
	fs.StringVar(&f.telDB, "telemetry-db", "", "optional SQLite telemetry DB")
	fs.StringVar(&f.runID, "run-id", "compress-run", "telemetry run ID")
	fs.StringVar(&f.track, "track", "track0", "telemetry track")
	fs.StringVar(&f.problemID, "problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return f, 2, nil
	}
	if fs.NArg() != 0 {
		return f, 2, errors.New("unexpected positional argument")
	}
	if f.config.Offline {
		return f, 2, errors.New("offline: runners disabled")
	}
	if f.challenge == "" || f.solution == "" || f.target == "" || f.out == "" {
		return f, 2, errors.New("compress requires --challenge, --solution, --target, and --out")
	}
	return f, 0, nil
}

func authorizeCompress(ctx context.Context, f compressFlags) error {
	// SEC-03 / UA-01: Enforce Ed25519 clearance BEFORE locating or spawning Python.
	vOpts := verifier.Options{
		Clearance:     f.config,
		Track:         f.track,
		ProblemID:     f.problemID,
		ChallengePath: f.challenge,
		TargetDecl:    f.target,
	}
	auth, err := vOpts.Preflight(ctx)
	if err != nil {
		return err
	}
	if auth.Archive() {
		return errors.New("compress rejected: archive_replay clearance cannot be used for compression")
	}
	return nil
}

func cmdCompress(ctx context.Context, args []string, cfg runConfig) (int, error) {
	f, code, err := parseCompressFlags(args, cfg.stderr)
	if code != 0 {
		return code, err
	}
	if err := authorizeCompress(ctx, f); err != nil {
		return 2, err
	}
	vbin, err := lockedVerifierExecutable(cfg.verifierBin)
	if err != nil {
		return 1, err
	}
	res, err := tactics.Compress(ctx, tactics.CompressOptions{
		Clearance:   f.config,
		Challenge:   f.challenge,
		Solution:    f.solution,
		Target:      f.target,
		Out:         f.out,
		VerifierBin: vbin,
		TelemetryDB: f.telDB,
		RunID:       f.runID,
		Track:       f.track,
		ProblemID:   f.problemID,
		PythonBin:   cfg.pythonBin,
	})
	if err != nil {
		return 1, fmt.Errorf("compress failed: %w", err)
	}
	_ = printJSON(cfg.stdout, res)
	if !res.Verified {
		return 1, nil
	}
	return 0, nil
}

type publishFlags struct {
	config        novelty.Config
	track         string
	problemID     string
	challenge     string
	solution      string
	receipt       string
	target        string
	challengeDecl string
	telDB         string
	evoLog        string
	title         string
	out           string
	screenshot    bool
}

func registerPublishFlags(fs *flag.FlagSet, f *publishFlags) {
	f.config.Flags(fs, true)
	fs.StringVar(&f.track, "track", "track0", "research track")
	fs.StringVar(&f.problemID, "problem-id", "", "candidate id")
	fs.StringVar(&f.challenge, "challenge", "", "Challenge.lean path")
	fs.StringVar(&f.solution, "solution", "", "Solution dir or file path")
	fs.StringVar(&f.receipt, "receipt", "", "audit-receipt.json path")
	fs.StringVar(&f.target, "target", "", "optional explicit target theorem name (defaults to receipt target_decl)")
	fs.StringVar(&f.challengeDecl, "challenge-decl", "", "optional explicit Challenge specification declaration name")
	fs.Func("verifier-bin", "forbidden override (locked to current executable)", rejectVerifierBinOverride)
	fs.StringVar(&f.telDB, "telemetry-db", "", "optional SQLite telemetry DB")
	fs.StringVar(&f.evoLog, "evolution-log", "", "optional AlphaEvolve output JSON")
	fs.StringVar(&f.title, "title", "Autoresearcher Verified Proof", "publication title")
	fs.StringVar(&f.out, "out", "", "output directory")
	fs.BoolVar(&f.screenshot, "screenshot", false, "capture explorer_desktop.png via Playwright")
}

func parsePublishFlags(args []string, stderr io.Writer) (publishFlags, int, error) {
	var f publishFlags
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerPublishFlags(fs, &f)
	if err := fs.Parse(args); err != nil {
		return f, 2, nil
	}
	if fs.NArg() != 0 {
		return f, 2, errors.New("unexpected positional argument")
	}
	if f.config.Offline {
		return f, 2, errors.New("offline: runners disabled")
	}
	if f.challenge == "" || f.solution == "" || f.out == "" || (f.receipt == "" && f.target == "") {
		return f, 2, errors.New("publish requires --challenge, --solution, --out, and at least one of --receipt or --target")
	}
	return f, 0, nil
}

func authorizePublish(ctx context.Context, f publishFlags) error {
	effTarget, err := resolvePublishTarget(f.target, f.receipt)
	if err != nil {
		return err
	}
	// SEC-03 / SEC-09 / UA-01: Enforce Ed25519 clearance BEFORE locating or spawning Python,
	// and reject archive_replay clearance fail-closed.
	vOpts := verifier.Options{
		Clearance:     f.config,
		Track:         f.track,
		ProblemID:     f.problemID,
		ChallengePath: f.challenge,
		TargetDecl:    effTarget,
		ChallengeDecl: f.challengeDecl,
	}
	auth, err := vOpts.Preflight(ctx)
	if err != nil {
		return err
	}
	if auth.Archive() {
		return errors.New("publish rejected: archive_replay clearance cannot be published")
	}
	return nil
}

func resolvePublishRuntime(cfg runConfig) (repoRoot, pyBin string, err error) {
	if cfg.repoRoot != "" && cfg.pythonBin != "" {
		return cfg.repoRoot, cfg.pythonBin, nil
	}
	repoRoot, pyBin, err = tactics.FindRepoRootAndPython()
	if err != nil {
		return "", "", fmt.Errorf("locate python env failed: %w", err)
	}
	if cfg.repoRoot != "" {
		repoRoot = cfg.repoRoot
	}
	if cfg.pythonBin != "" {
		pyBin = cfg.pythonBin
	}
	return repoRoot, pyBin, nil
}

func cmdPublish(ctx context.Context, args []string, cfg runConfig) (int, error) {
	f, code, err := parsePublishFlags(args, cfg.stderr)
	if code != 0 {
		return code, err
	}
	if err := authorizePublish(ctx, f); err != nil {
		return 2, err
	}
	vbin, err := lockedVerifierExecutable(cfg.verifierBin)
	if err != nil {
		return 1, err
	}
	repoRoot, pyBin, err := resolvePublishRuntime(cfg)
	if err != nil {
		return 1, err
	}
	pyArgs := buildPublishPythonArgs(f, vbin)
	pyOut, err := novelty.RunCommand(ctx, repoRoot, pyBin, pyArgs, nil, f.config.VerifyArgs(f.track, f.problemID))
	if err != nil {
		return 1, fmt.Errorf("publish failed: %w", err)
	}
	_, _ = cfg.stdout.Write(pyOut)
	return 0, nil
}

func absOrKeep(p string) string {
	if p == "" {
		return ""
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func appendOptFlag(args []string, flagName, val string) []string {
	if val == "" {
		return args
	}
	return append(args, flagName, val)
}

func buildPublishPythonArgs(in publishFlags, vbin string) []string {
	pyArgs := []string{
		"-B", "-m", "engine.v6.publish.publisher",
		"--challenge", absOrKeep(in.challenge),
		"--solution", absOrKeep(in.solution),
		"--verifier-bin", absOrKeep(vbin),
		"--title", in.title,
		"--out", absOrKeep(in.out),
	}
	pyArgs = appendOptFlag(pyArgs, "--receipt", absOrKeep(in.receipt))
	pyArgs = appendOptFlag(pyArgs, "--target", in.target)
	pyArgs = appendOptFlag(pyArgs, "--challenge-decl", in.challengeDecl)
	pyArgs = appendOptFlag(pyArgs, "--telemetry-db", absOrKeep(in.telDB))
	pyArgs = appendOptFlag(pyArgs, "--evolution-log", absOrKeep(in.evoLog))
	if in.screenshot {
		pyArgs = append(pyArgs, "--screenshot")
	}
	return pyArgs
}

func resolvePublishTarget(explicitTarget, receiptPath string) (string, error) {
	explicit := strings.TrimSpace(explicitTarget)
	if strings.TrimSpace(receiptPath) == "" {
		if explicit == "" {
			return "", errors.New("publish requires --target or --receipt")
		}
		return explicit, nil
	}
	receiptTarget, err := readReceiptTargetDecl(receiptPath)
	if err != nil {
		return "", err
	}
	if explicit != "" && explicit != receiptTarget {
		return "", fmt.Errorf("--target %q disagrees with supplied receipt target_decl %q", explicit, receiptTarget)
	}
	return receiptTarget, nil
}

func readRegularNoFollowBounded(path string, maxBytes int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("invalid receipt path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil || realPath != abs {
		return nil, errors.New("receipt path missing or contains symlink")
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open receipt: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("receipt must be a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > maxBytes {
		return nil, errors.New("receipt unreadable or oversized")
	}
	return raw, nil
}

func readReceiptTargetDecl(receiptPath string) (string, error) {
	const maxReceiptBytes = 4 << 20
	raw, err := readRegularNoFollowBounded(receiptPath, maxReceiptBytes)
	if err != nil {
		return "", err
	}
	var doc struct {
		TargetDecl string `json:"target_decl"`
		Outcome    string `json:"outcome"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("invalid receipt JSON: %w", err)
	}
	if doc.Outcome == "archive_replay" {
		return "", errors.New("publish rejected: archive_replay receipt cannot be published")
	}
	t := strings.TrimSpace(doc.TargetDecl)
	if t == "" {
		return "", errors.New("receipt missing non-empty target_decl")
	}
	return t, nil
}

func lockedVerifierExecutable(testOverride string) (string, error) {
	vbin := testOverride
	if vbin == "" {
		self, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate executable failed: %w", err)
		}
		if resolved, rerr := filepath.EvalSymlinks(self); rerr == nil {
			self = resolved
		}
		vbin = self
	}
	st, err := os.Stat(vbin)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return "", fmt.Errorf("verifier binary missing or not executable: %s", vbin)
	}
	return vbin, nil
}

func cmdLoop(ctx context.Context, args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("loop", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)

	var config novelty.Config
	config.Flags(fs, false)
	var registry novelty.Sweeper
	registry.CredentialFlags(fs)
	track := fs.String("track", "", "track ID (track1..track5)")
	maxWaves := fs.Int("max-waves", 1, "maximum waves to run")
	infinite := fs.Bool("infinite", false, "run indefinitely until stop-file or signal")
	telDB := fs.String("telemetry-db", "", "SQLite telemetry database path")
	stopFile := fs.String("stop-file", "", "path to graceful stop sentinel file")
	dryRun := fs.Bool("dry-run", false, "validate DND gate and scheduling without running compute")
	outDir := fs.String("out-dir", "", "optional wave artifact output directory")
	runID := fs.String("run-id", "", "optional telemetry run ID")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected positional argument")
	}
	if config.Offline {
		return 2, errors.New("offline: runners disabled")
	}
	// The loop consumes signed clearances, not raw credentials. Validate any
	// supplied files here, without forwarding them into the compute process.
	if err := registry.ValidateCredentials(); err != nil {
		return 2, err
	}
	sum, err := loop.Run(ctx, loop.Options{
		Clearance:   config,
		Track:       *track,
		MaxWaves:    *maxWaves,
		Infinite:    *infinite,
		TelemetryDB: *telDB,
		StopFile:    *stopFile,
		DryRun:      *dryRun,
		OutDir:      *outDir,
		RunID:       *runID,
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return 1, fmt.Errorf("loop failed: %w", err)
	}
	_ = printJSON(cfg.stdout, sum)
	return 0, nil
}
