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

func cmdRepair(ctx context.Context, args []string, stdout, stderr io.Writer, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("repair", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var config novelty.Config
	config.Flags(fs, false)
	target := fs.String("target", "", "target declaration")
	file := fs.String("file", "", "input Lean file containing sorry holes")
	out := fs.String("out", "", "repaired output Lean file")
	leanRoot := fs.String("lean-root", "", "optional path to verification/lean")
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	runID := fs.String("run-id", "apollo-repair", "telemetry run ID")
	track := fs.String("track", "track0", "telemetry track")
	problemID := fs.String("problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected positional argument")
	}
	if config.Offline {
		return 2, errors.New("offline: runners disabled")
	}
	if *file == "" || *out == "" {
		return 2, errors.New("repair requires --file and --out")
	}
	a, err := novelty.RequireClearance(ctx, novelty.Request{
		Config:     config,
		Track:      *track,
		ProblemID:  *problemID,
		Path:       *file,
		Kind:       novelty.Lean,
		TargetDecl: *target,
	})
	if err != nil {
		return 2, err
	}
	res, err := tactics.Repair(ctx, tactics.RepairOptions{
		Clearance:   config,
		Snapshot:    a.Snapshot(),
		TargetDecl:  *target,
		File:        *file,
		Out:         *out,
		LeanRoot:    *leanRoot,
		TelemetryDB: *telDB,
		RunID:       *runID,
		Track:       *track,
		ProblemID:   *problemID,
		PythonBin:   cfg.pythonBin,
	})
	if err != nil {
		return 1, fmt.Errorf("repair failed: %w", err)
	}
	_ = printJSON(stdout, res)
	if !res.CompiledOK {
		return 1, nil
	}
	return 0, nil
}

func cmdCompress(ctx context.Context, args []string, stdout, stderr io.Writer, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("compress", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var config novelty.Config
	config.Flags(fs, true)
	challenge := fs.String("challenge", "", "immutable Challenge.lean")
	solution := fs.String("solution", "", "input Solution directory or file")
	target := fs.String("target", "", "target theorem declaration name")
	out := fs.String("out", "", "output compressed Solution directory or file")
	fs.Func("verifier-bin", "forbidden override (locked to current executable)", rejectVerifierBinOverride)
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	runID := fs.String("run-id", "compress-run", "telemetry run ID")
	track := fs.String("track", "track0", "telemetry track")
	problemID := fs.String("problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected positional argument")
	}
	if config.Offline {
		return 2, errors.New("offline: runners disabled")
	}
	if *challenge == "" || *solution == "" || *target == "" || *out == "" {
		return 2, errors.New("compress requires --challenge, --solution, --target, and --out")
	}

	// SEC-03 / UA-01: Enforce Ed25519 clearance BEFORE locating or spawning Python.
	vOpts := verifier.Options{
		Clearance:     config,
		Track:         *track,
		ProblemID:     *problemID,
		ChallengePath: *challenge,
		TargetDecl:    *target,
	}
	auth, err := vOpts.Preflight(ctx)
	if err != nil {
		return 2, err
	}
	if auth.Archive() {
		return 2, errors.New("compress rejected: archive_replay clearance cannot be used for compression")
	}

	vbin, err := lockedVerifierExecutable(cfg.verifierBin)
	if err != nil {
		return 1, err
	}
	res, err := tactics.Compress(ctx, tactics.CompressOptions{
		Clearance:   config,
		Challenge:   *challenge,
		Solution:    *solution,
		Target:      *target,
		Out:         *out,
		VerifierBin: vbin,
		TelemetryDB: *telDB,
		RunID:       *runID,
		Track:       *track,
		ProblemID:   *problemID,
		PythonBin:   cfg.pythonBin,
	})
	if err != nil {
		return 1, fmt.Errorf("compress failed: %w", err)
	}
	_ = printJSON(stdout, res)
	if !res.Verified {
		return 1, nil
	}
	return 0, nil
}

func cmdPublish(ctx context.Context, args []string, stdout, stderr io.Writer, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var config novelty.Config
	config.Flags(fs, true)
	track := fs.String("track", "track0", "research track")
	id := fs.String("problem-id", "", "candidate id")
	challenge := fs.String("challenge", "", "Challenge.lean path")
	solution := fs.String("solution", "", "Solution dir or file path")
	receipt := fs.String("receipt", "", "audit-receipt.json path")
	target := fs.String("target", "", "optional explicit target theorem name (defaults to receipt target_decl)")
	challengeDecl := fs.String("challenge-decl", "", "optional explicit Challenge specification declaration name")
	fs.Func("verifier-bin", "forbidden override (locked to current executable)", rejectVerifierBinOverride)
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	evoLog := fs.String("evolution-log", "", "optional AlphaEvolve output JSON")
	title := fs.String("title", "Autoresearcher Verified Proof", "publication title")
	out := fs.String("out", "", "output directory")
	screenshot := fs.Bool("screenshot", false, "capture explorer_desktop.png via Playwright")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected positional argument")
	}
	if config.Offline {
		return 2, errors.New("offline: runners disabled")
	}
	if *challenge == "" || *solution == "" || *out == "" || (*receipt == "" && *target == "") {
		return 2, errors.New("publish requires --challenge, --solution, --out, and at least one of --receipt or --target")
	}

	effTarget, err := resolvePublishTarget(*target, *receipt)
	if err != nil {
		return 2, err
	}

	// SEC-03 / SEC-09 / UA-01: Enforce Ed25519 clearance BEFORE locating or spawning Python,
	// and reject archive_replay clearance fail-closed.
	vOpts := verifier.Options{
		Clearance:     config,
		Track:         *track,
		ProblemID:     *id,
		ChallengePath: *challenge,
		TargetDecl:    effTarget,
		ChallengeDecl: *challengeDecl,
	}
	auth, err := vOpts.Preflight(ctx)
	if err != nil {
		return 2, err
	}
	if auth.Archive() {
		return 2, errors.New("publish rejected: archive_replay clearance cannot be published")
	}

	vbin, err := lockedVerifierExecutable(cfg.verifierBin)
	if err != nil {
		return 1, err
	}
	repoRoot, pyBin, err := tactics.FindRepoRootAndPython()
	if err != nil {
		return 1, fmt.Errorf("locate python env failed: %w", err)
	}
	if cfg.pythonBin != "" {
		pyBin = cfg.pythonBin
	}

	pyArgs := buildPublishPythonArgs(publishArgsInput{
		challenge:     *challenge,
		solution:      *solution,
		vbin:          vbin,
		title:         *title,
		out:           *out,
		receipt:       *receipt,
		target:        *target,
		challengeDecl: *challengeDecl,
		telDB:         *telDB,
		evoLog:        *evoLog,
		screenshot:    *screenshot,
	})
	pyOut, err := novelty.RunCommand(ctx, repoRoot, pyBin, pyArgs, nil, config.VerifyArgs(*track, *id))
	if err != nil {
		return 1, fmt.Errorf("publish failed: %w", err)
	}
	_, _ = stdout.Write(pyOut)
	return 0, nil
}

type publishArgsInput struct {
	challenge     string
	solution      string
	vbin          string
	title         string
	out           string
	receipt       string
	target        string
	challengeDecl string
	telDB         string
	evoLog        string
	screenshot    bool
}

func buildPublishPythonArgs(in publishArgsInput) []string {
	absOrKeep := func(p string) string {
		if p == "" {
			return ""
		}
		if a, err := filepath.Abs(p); err == nil {
			return a
		}
		return p
	}
	pyArgs := []string{
		"-B", "-m", "engine.v6.publish.publisher",
		"--challenge", absOrKeep(in.challenge),
		"--solution", absOrKeep(in.solution),
		"--verifier-bin", absOrKeep(in.vbin),
		"--title", in.title,
		"--out", absOrKeep(in.out),
	}
	if in.receipt != "" {
		pyArgs = append(pyArgs, "--receipt", absOrKeep(in.receipt))
	}
	if in.target != "" {
		pyArgs = append(pyArgs, "--target", in.target)
	}
	if in.challengeDecl != "" {
		pyArgs = append(pyArgs, "--challenge-decl", in.challengeDecl)
	}
	if in.telDB != "" {
		pyArgs = append(pyArgs, "--telemetry-db", absOrKeep(in.telDB))
	}
	if in.evoLog != "" {
		pyArgs = append(pyArgs, "--evolution-log", absOrKeep(in.evoLog))
	}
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

func readReceiptTargetDecl(receiptPath string) (string, error) {
	abs, err := filepath.Abs(receiptPath)
	if err != nil {
		return "", fmt.Errorf("invalid receipt path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil || realPath != abs {
		return "", errors.New("receipt path missing or contains symlink")
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", fmt.Errorf("open receipt: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("receipt must be a regular file")
	}
	const maxReceiptBytes = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(f, maxReceiptBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxReceiptBytes {
		return "", errors.New("receipt unreadable or oversized")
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

func cmdLoop(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("loop", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var config novelty.Config
	config.Flags(fs, false)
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
	_ = printJSON(stdout, sum)
	return 0, nil
}
