package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"autoresearcher/internal/pipeline"
)

func cmdPipelineCheck(ctx context.Context, args []string, cfg runConfig) (int, error) {
	var a admissionFlags
	var opts pipeline.CheckOptions
	fs := flag.NewFlagSet("pipeline-check", flag.ContinueOnError)
	fs.IntVar(&opts.ThroughStage, "through-stage", 7, "last stage to check (1..7)")
	fs.StringVar(&opts.ArchiveManifest, "archive-manifest", "", "owner-signed v3 manifest (historical audit only)")
	if err := a.parse(fs, args, cfg.stderr); err != nil {
		return 2, err
	}
	opts.RunDir, opts.PolicyPath = a.runDir, a.policy
	report, err := pipeline.Check(ctx, opts)
	code := 0
	if err != nil {
		code = 2
	}
	if a.json {
		err = errors.Join(err, admissionJSON(cfg.stdout, report))
	} else {
		fmt.Fprintf(cfg.stdout, "%s %s through stage %d\n", report.Status, report.Mode, report.ThroughStage)
	}
	return code, err
}

func cmdProofRun(ctx context.Context, args []string, cfg runConfig) (int, error) {
	var a admissionFlags
	var opts pipeline.ProofOptions
	fs := flag.NewFlagSet("proof-run", flag.ContinueOnError)
	fs.StringVar(&opts.TelemetryDB, "telemetry-db", "", "optional proof guard telemetry ledger")
	fs.StringVar(&opts.LeanRoot, "lean-root", "", "verification/lean directory")
	fs.StringVar(&opts.WorkerCmd, "worker-cmd", "", "test worker shell command (isolated process group)")
	fs.DurationVar(&opts.PollInterval, "poll-interval", 15*time.Second, "proof observation interval")
	fs.IntVar(&opts.MaxWavesOverride, "max-waves-override", 0, "tighten wave cap (0 keeps intake cap)")
	fs.IntVar(&opts.MaxWallMinutesOverride, "max-wall-minutes-override", 0, "tighten wall cap (0 keeps intake cap)")
	if err := a.parse(fs, args, cfg.stderr); err != nil {
		return 2, err
	}
	opts.RunDir, opts.PolicyPath = a.runDir, a.policy
	meta, err := pipeline.ProofRun(ctx, opts)
	code := 0
	if errors.Is(err, pipeline.ErrGuardStop) {
		code = 3
	} else if err != nil {
		return 2, fmt.Errorf("proof-run: %w", err)
	}
	if a.json {
		err = errors.Join(err, admissionJSON(cfg.stdout, meta))
	} else {
		fmt.Fprintf(cfg.stdout, "%s (%d waves, %d min)\n", meta.Status, meta.WavesUsed, meta.WallMinutes)
	}
	return code, err
}
