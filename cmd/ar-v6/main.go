// Command ar-v6 is the frontier formal-verification, evolutionary discovery,
// telemetry, publication, and track-loop orchestrator for Autoresearcher v6.
package main

import (
	"autoresearcher/internal/novelty"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/v6/loop"
	"autoresearcher/internal/v6/tactics"
	"autoresearcher/internal/v6/telemetry"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

const usageText = `ar-v6 — Autoresearcher v6 Frontier Formal Proof & Discovery Engine

Subcommands:
  verify     Zero-drift Mathlib 4 Lean verifier (Challenge.lean + Solution/ + leanchecker)
  repair     APOLLO cheap-first tactic repair cascade
  compress   grh-lean 3-stage proof compression with zero-drift re-verification
  track      Dec-2026 Do-Not-Duplicate gate (check-dup) & track catalogs (list)
  telemetry  SQLite + JSONL telemetry logging (log) & efficiency reports (report)
  publish    Generate Interactive Proof Explorer (explorer.html) + vector figures + paper.pdf
  loop       Bounded or infinite multi-track discovery loop with stop-file support
`

func main() {
	// The legacy SQLite helper also starts Python. Scrub once at the CLI
	// boundary so even helpers outside the execution packages inherit no tokens.
	env := map[string]string{}
	for _, k := range []string{"PATH", "HOME", "LANG", "LC_ALL", "ELAN_HOME", "LEAN_NUM_THREADS", "AR_V6_PYTHON"} {
		if v, ok := os.LookupEnv(k); ok {
			env[k] = v
		}
	}
	os.Clearenv()
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			os.Exit(2)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := run(ctx, os.Args[1:])
	os.Exit(code)
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func run(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(usageText)
		return 0
	}
	for _, arg := range args[1:] {
		if arg == "--offline" || arg == "-offline" || arg == "--offline=true" || arg == "-offline=true" {
			fmt.Fprintln(os.Stderr, "offline: runners disabled")
			return 2
		}
	}
	switch args[0] {
	case "verify":
		return cmdVerify(ctx, args[1:])
	case "repair":
		return cmdRepair(ctx, args[1:])
	case "compress":
		return cmdCompress(ctx, args[1:])
	case "track":
		return cmdTrack(ctx, args[1:])
	case "telemetry":
		return cmdTelemetry(ctx, args[1:])
	case "publish":
		return cmdPublish(ctx, args[1:])
	case "loop":
		return cmdLoop(ctx, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n%s", args[0], usageText)
		return 2
	}
}

func cmdVerify(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	var config novelty.Config
	config.Flags(fs, true)
	challenge := fs.String("challenge", "", "path to immutable Challenge.lean")
	solution := fs.String("solution", "", "path to Solution directory or .lean file")
	target := fs.String("target", "", "target theorem declaration name")
	challengeDecl := fs.String("challenge-decl", "", "optional explicit Challenge specification declaration name")
	receiptPath := fs.String("receipt", "", "output path for audit-receipt.json")
	leanRoot := fs.String("lean-root", "", "optional path to verification/lean")
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	runID := fs.String("run-id", "verify-run", "telemetry run ID")
	track := fs.String("track", "track0", "telemetry track")
	problemID := fs.String("problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	opts := verifier.Options{Clearance: config, Track: *track, ProblemID: *problemID,
		ChallengePath: *challenge,
		SolutionPath:  *solution,
		TargetDecl:    *target,
		ChallengeDecl: *challengeDecl,
		ReceiptPath:   *receiptPath,
		LeanRoot:      *leanRoot,
	}
	auth, err := opts.Preflight(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	stage := "verify"
	if auth.Archive() {
		stage = "archive_replay"
	}
	rec, err := verifier.Verify(ctx, opts)
	if strings.HasPrefix(rec.FailureCode, "BLOCKED_") {
		printJSON(rec)
		return 2
	}
	var telErr error
	if *telDB != "" {
		st, serr := telemetry.Open(*telDB)
		if serr != nil {
			telErr = fmt.Errorf("telemetry open failed: %w", serr)
		} else {
			loc := 0
			for _, f := range rec.SolutionFiles {
				loc += f.LOC
			}
			pid := *problemID
			if pid == "" {
				pid = *target
			}
			_, lerr := st.LogEvent(ctx, telemetry.Event{
				RunID:          *runID,
				Track:          *track,
				ProblemID:      pid,
				Wave:           1,
				Stage:          stage,
				LemmaName:      *target,
				SorryBefore:    rec.SorryCount,
				SorryAfter:     rec.SorryCount,
				PassAtK:        boolFloat(rec.Status == "verified"),
				ReplLatencyMS:  float64(rec.ElapsedMS),
				ComparatorPass: rec.Status == "verified" && rec.ComparatorPass && rec.LeancheckerPass,
				LOCBefore:      loc,
				LOCAfter:       loc,
				Notes:          rec.FailureCode,
			})
			if lerr != nil {
				telErr = fmt.Errorf("telemetry log failed: %w", lerr)
			}
		}
	}
	printJSON(rec)
	if telErr != nil {
		fmt.Fprintf(os.Stderr, "verify telemetry error: %v\n", telErr)
		return 1
	}
	if err != nil || rec.Status != "verified" {
		return 1
	}
	return 0
}

func boolFloat(b bool) float64 {
	if b {
		return 1.0
	}
	return 0.0
}

func cmdRepair(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("repair", flag.ContinueOnError)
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
		return 2
	}
	if *file == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "repair requires --file and --out")
		return 2
	}
	a, err := novelty.RequireClearance(ctx, novelty.Request{Config: config, Track: *track, ProblemID: *problemID, Path: *file, Kind: novelty.Lean, TargetDecl: *target})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	res, err := tactics.Repair(ctx, tactics.RepairOptions{Clearance: config, Snapshot: a.Snapshot(), TargetDecl: *target,
		File:        *file,
		Out:         *out,
		LeanRoot:    *leanRoot,
		TelemetryDB: *telDB,
		RunID:       *runID,
		Track:       *track,
		ProblemID:   *problemID,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "repair failed: %v\n", err)
		return 1
	}
	printJSON(res)
	if !res.CompiledOK {
		return 1
	}
	return 0
}

func cmdCompress(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("compress", flag.ContinueOnError)
	var config novelty.Config
	config.Flags(fs, true)
	challenge := fs.String("challenge", "", "immutable Challenge.lean")
	solution := fs.String("solution", "", "input Solution directory or file")
	target := fs.String("target", "", "target theorem declaration name")
	out := fs.String("out", "", "output compressed Solution directory or file")
	verifierBin := fs.String("verifier-bin", "", "path to ar-v6 binary (defaults to self)")
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	runID := fs.String("run-id", "compress-run", "telemetry run ID")
	track := fs.String("track", "track0", "telemetry track")
	problemID := fs.String("problem-id", "", "telemetry problem ID")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *challenge == "" || *solution == "" || *target == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "compress requires --challenge, --solution, --target, and --out")
		return 2
	}
	vbin := *verifierBin
	if vbin == "" {
		if self, err := os.Executable(); err == nil {
			vbin = self
		}
	}
	res, err := tactics.Compress(ctx, tactics.CompressOptions{Clearance: config,
		Challenge:   *challenge,
		Solution:    *solution,
		Target:      *target,
		Out:         *out,
		VerifierBin: vbin,
		TelemetryDB: *telDB,
		RunID:       *runID,
		Track:       *track,
		ProblemID:   *problemID,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "compress failed: %v\n", err)
		return 1
	}
	printJSON(res)
	if !res.Verified {
		return 1
	}
	return 0
}

func cmdTrack(_ context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ar-v6 track <check-dup <problem> | list [--json]>")
		return 2
	}
	switch args[0] {
	case "check-dup":
		query := strings.TrimSpace(strings.Join(args[1:], " "))
		if query == "" {
			fmt.Fprintln(os.Stderr, "usage: ar-v6 track check-dup <problem>")
			return 2
		}
		reg, err := tracks.LoadDNDRegistry("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "load DND registry failed: %v\n", err)
			return 1
		}
		match, err := reg.CheckDup(query)
		if err != nil {
			fmt.Fprintf(os.Stderr, "check-dup error: %v\n", err)
			return 1
		}
		printJSON(match)
		if match.Blocked {
			return 2
		}
		return 0
	case "list":
		fs := flag.NewFlagSet("track list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		cat, err := tracks.LoadCatalog("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "load track catalog failed: %v\n", err)
			return 1
		}
		if *asJSON {
			printJSON(cat)
			return 0
		}
		fmt.Printf("Autoresearcher v6 Tracks (DND as of %s)\n", cat.AsOfDate)
		for _, t := range cat.Tracks {
			fmt.Printf("  %-8s (%2d problems) — %s\n", t.ID, len(t.Problems), t.Name)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown track action %q\n", args[0])
		return 2
	}
}

func cmdTelemetry(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ar-v6 telemetry <log|report> --db <path> ...")
		return 2
	}
	switch args[0] {
	case "log":
		fs := flag.NewFlagSet("telemetry log", flag.ContinueOnError)
		db := fs.String("db", "", "SQLite database path")
		runID := fs.String("run-id", "manual", "run ID")
		track := fs.String("track", "track0", "track ID")
		problemID := fs.String("problem-id", "", "problem ID")
		wave := fs.Int("wave", 1, "wave number")
		stage := fs.String("stage", "manual", "stage name")
		lemma := fs.String("lemma-name", "", "lemma name")
		tokIn := fs.Int("tokens-in", 0, "input tokens")
		tokOut := fs.Int("tokens-out", 0, "output tokens")
		cost := fs.Float64("cost-usd", 0, "cost in USD")
		sb := fs.Int("sorry-before", 0, "sorry count before")
		sa := fs.Int("sorry-after", 0, "sorry count after")
		passK := fs.Float64("pass-at-k", 0, "pass@k score")
		hits := fs.Int("cascade-hits", 0, "tactic cascade hits")
		atts := fs.Int("cascade-attempts", 0, "tactic cascade attempts")
		lat := fs.Float64("repl-latency-ms", 0, "REPL latency ms")
		rounds := fs.Int("repair-rounds", 0, "repair rounds")
		pruned := fs.Int("pruned-branches", 0, "pruned branches")
		compPass := fs.Bool("comparator-pass", false, "comparator passed")
		locB := fs.Int("loc-before", 0, "LOC before")
		locA := fs.Int("loc-after", 0, "LOC after")
		notes := fs.String("notes", "", "notes")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		st, err := telemetry.Open(*db)
		if err != nil {
			fmt.Fprintf(os.Stderr, "telemetry open failed: %v\n", err)
			return 1
		}
		saved, err := st.LogEvent(ctx, telemetry.Event{
			RunID: *runID, Track: *track, ProblemID: *problemID, Wave: *wave, Stage: *stage,
			LemmaName: *lemma, TokensIn: *tokIn, TokensOut: *tokOut, CostUSD: *cost,
			SorryBefore: *sb, SorryAfter: *sa, PassAtK: *passK,
			TacticCascadeHits: *hits, TacticCascadeAttempts: *atts,
			ReplLatencyMS: *lat, RepairRounds: *rounds, PrunedBranches: *pruned,
			ComparatorPass: *compPass, LOCBefore: *locB, LOCAfter: *locA, Notes: *notes,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "telemetry log failed: %v\n", err)
			return 1
		}
		printJSON(saved)
		return 0
	case "report":
		fs := flag.NewFlagSet("telemetry report", flag.ContinueOnError)
		db := fs.String("db", "", "SQLite database path")
		asJSON := fs.Bool("json", false, "output JSON")
		htmlOut := fs.String("html", "", "optional HTML output path")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		st, err := telemetry.Open(*db)
		if err != nil {
			fmt.Fprintf(os.Stderr, "telemetry open failed: %v\n", err)
			return 1
		}
		rep, err := st.Report(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "telemetry report failed: %v\n", err)
			return 1
		}
		if *htmlOut != "" {
			if err := telemetry.WriteHTML(rep, *htmlOut); err != nil {
				fmt.Fprintf(os.Stderr, "write html report failed: %v\n", err)
				return 1
			}
		}
		if *asJSON {
			printJSON(rep)
			return 0
		}
		fmt.Printf("Runs: %d | Events: %d | Proved: %d | Cascade Hit: %.1f%% | Median REPL: %.1fms | Avg Compression: %.3f\n",
			rep.TotalRuns, rep.TotalEvents, rep.ProvedLemmas,
			rep.TacticCascadeHitRate*100.0, rep.MedianReplLatencyMS, rep.AvgCompressionRatio)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown telemetry action %q\n", args[0])
		return 2
	}
}

func cmdPublish(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	var config novelty.Config
	config.Flags(fs, true)
	track := fs.String("track", "track0", "research track")
	id := fs.String("problem-id", "", "candidate id")
	challenge := fs.String("challenge", "", "Challenge.lean path")
	solution := fs.String("solution", "", "Solution dir or file path")
	receipt := fs.String("receipt", "", "audit-receipt.json path")
	target := fs.String("target", "", "optional explicit target theorem name (defaults to receipt target_decl)")
	challengeDecl := fs.String("challenge-decl", "", "optional explicit Challenge specification declaration name")
	verifierBin := fs.String("verifier-bin", "", "path to ar-v6 verifier binary (defaults to self)")
	telDB := fs.String("telemetry-db", "", "optional SQLite telemetry DB")
	evoLog := fs.String("evolution-log", "", "optional AlphaEvolve output JSON")
	title := fs.String("title", "Autoresearcher v6 Verified Proof", "publication title")
	out := fs.String("out", "", "output directory")
	screenshot := fs.Bool("screenshot", false, "capture explorer_desktop.png via Playwright")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *challenge == "" || *solution == "" || *out == "" || (*receipt == "" && *target == "") {
		fmt.Fprintln(os.Stderr, "publish requires --challenge, --solution, --out, and at least one of --receipt or --target")
		return 2
	}
	vbin := *verifierBin
	if vbin == "" {
		self, serr := os.Executable()
		if serr != nil {
			fmt.Fprintf(os.Stderr, "locate ar-v6 executable failed: %v\n", serr)
			return 1
		}
		vbin = self
	}
	if st, serr := os.Stat(vbin); serr != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		fmt.Fprintf(os.Stderr, "verifier binary missing or not executable: %s\n", vbin)
		return 1
	}
	repoRoot, pyBin, err := tactics.FindRepoRootAndPython()
	if err != nil {
		fmt.Fprintf(os.Stderr, "locate python env failed: %v\n", err)
		return 1
	}
	absOrKeep := func(p string) string {
		if p == "" {
			return ""
		}
		if a, aerr := filepath.Abs(p); aerr == nil {
			return a
		}
		return p
	}
	pyArgs := []string{
		"-B", "-m", "engine.v6.publish.publisher",
		"--challenge", absOrKeep(*challenge),
		"--solution", absOrKeep(*solution),
		"--verifier-bin", absOrKeep(vbin),
		"--title", *title,
		"--out", absOrKeep(*out),
	}
	if *receipt != "" {
		pyArgs = append(pyArgs, "--receipt", absOrKeep(*receipt))
	}
	if *target != "" {
		pyArgs = append(pyArgs, "--target", *target)
	}
	if *challengeDecl != "" {
		pyArgs = append(pyArgs, "--challenge-decl", *challengeDecl)
	}
	if *telDB != "" {
		pyArgs = append(pyArgs, "--telemetry-db", absOrKeep(*telDB))
	}
	if *evoLog != "" {
		pyArgs = append(pyArgs, "--evolution-log", absOrKeep(*evoLog))
	}
	if *screenshot {
		pyArgs = append(pyArgs, "--screenshot")
	}

	if config.Offline {
		return 2
	}
	stdout, err := novelty.RunCommand(ctx, repoRoot, pyBin, pyArgs, nil, config.VerifyArgs(*track, *id))
	if err != nil {
		fmt.Fprintln(os.Stderr, "publish failed:", err)
		return 1
	}
	fmt.Print(string(stdout))
	return 0
}

func cmdLoop(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("loop", flag.ContinueOnError)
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
		return 2
	}
	if config.Offline {
		return 2
	}
	sum, err := loop.Run(ctx, loop.Options{Clearance: config,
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
		fmt.Fprintf(os.Stderr, "loop failed: %v\n", err)
		return 1
	}
	printJSON(sum)
	return 0
}
