package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"autoresearcher/internal/explorer"
	"autoresearcher/internal/tablecheck"
	"autoresearcher/internal/telemetry"
	v6telemetry "autoresearcher/internal/v6/telemetry"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/version"
)

func cmdVersion(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) > 0 {
		fs := flag.NewFlagSet("version", flag.ContinueOnError)
		fs.SetOutput(stderr)
		_ = fs.Bool("offline", false, "disable network and compute")
		if err := fs.Parse(args); err != nil {
			return 2, nil
		}
		if fs.NArg() != 0 {
			return 2, errors.New("version accepts no positional arguments")
		}
	}
	fmt.Fprintf(stdout, "autoresearcher %s\n", version.DisplayVersion())
	return 0, nil
}

func cmdTrack(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("usage: autoresearcher track <check-dup <problem> | list [--json]>")
	}
	switch args[0] {
	case "check-dup":
		fs := flag.NewFlagSet("track check-dup", flag.ContinueOnError)
		fs.SetOutput(stderr)
		_ = fs.Bool("offline", false, "disable network and compute")
		if err := fs.Parse(args[1:]); err != nil {
			return 2, nil
		}
		query := strings.TrimSpace(strings.Join(fs.Args(), " "))
		if query == "" {
			return 2, errors.New("usage: autoresearcher track check-dup <problem>")
		}
		reg, err := tracks.LoadDNDRegistry("")
		if err != nil {
			return 1, fmt.Errorf("load DND registry failed: %w", err)
		}
		match, err := reg.CheckDup(query)
		if err != nil {
			return 1, fmt.Errorf("check-dup error: %w", err)
		}
		_ = printJSON(stdout, match)
		if match.Blocked {
			return 2, nil
		}
		return 0, nil
	case "list":
		fs := flag.NewFlagSet("track list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		asJSON := fs.Bool("json", false, "output JSON")
		_ = fs.Bool("offline", false, "disable network and compute")
		if err := fs.Parse(args[1:]); err != nil {
			return 2, nil
		}
		if fs.NArg() != 0 {
			return 2, errors.New("unexpected track list argument")
		}
		cat, err := tracks.LoadCatalog("")
		if err != nil {
			return 1, fmt.Errorf("load track catalog failed: %w", err)
		}
		if *asJSON {
			_ = printJSON(stdout, cat)
			return 0, nil
		}
		fmt.Fprintf(stdout, "Autoresearcher Tracks (DND as of %s)\n", cat.AsOfDate)
		for _, t := range cat.Tracks {
			fmt.Fprintf(stdout, "  %-8s (%2d problems) — %s\n", t.ID, len(t.Problems), t.Name)
		}
		return 0, nil
	default:
		return 2, fmt.Errorf("unknown track action %q", args[0])
	}
}

func cmdTelemetry(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("usage: autoresearcher telemetry <log|report> --db <path> ...")
	}
	switch args[0] {
	case "log":
		return cmdTelemetryLog(ctx, args[1:], stdout, stderr)
	case "report":
		return cmdTelemetryReport(ctx, args[1:], stdout, stderr)
	default:
		return 2, fmt.Errorf("unknown telemetry action %q", args[0])
	}
}

func cmdTelemetryLog(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("telemetry log", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
	locB := fs.Int("loc-before", 0, "LOC before")
	locA := fs.Int("loc-after", 0, "LOC after")
	notes := fs.String("notes", "", "notes")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected telemetry log argument")
	}
	normStage := strings.ToLower(strings.TrimSpace(*stage))
	if normStage == "verify" || normStage == "archive_replay" {
		return 2, fmt.Errorf("manual telemetry log cannot use reserved stage %q", *stage)
	}
	st, err := telemetry.Open(*db)
	if err != nil {
		return 1, fmt.Errorf("telemetry open failed: %w", err)
	}
	defer st.Close()

	// D-118 / SEC-04: manual logs always record source="manual" and comparator_pass=false.
	saved, err := st.LogEvent(ctx, telemetry.Event{
		Source:                "manual",
		RunID:                 *runID,
		Track:                 *track,
		ProblemID:             *problemID,
		Wave:                  *wave,
		Stage:                 *stage,
		LemmaName:             *lemma,
		TokensIn:              *tokIn,
		TokensOut:             *tokOut,
		CostUSD:               *cost,
		SorryBefore:           *sb,
		SorryAfter:            *sa,
		PassAtK:               *passK,
		TacticCascadeHits:     *hits,
		TacticCascadeAttempts: *atts,
		ReplLatencyMS:         *lat,
		RepairRounds:          *rounds,
		PrunedBranches:        *pruned,
		ComparatorPass:        false,
		LOCBefore:             *locB,
		LOCAfter:              *locA,
		Notes:                 *notes,
	})
	if err != nil {
		return 1, fmt.Errorf("telemetry log failed: %w", err)
	}
	_ = printJSON(stdout, saved)
	return 0, nil
}

func cmdTelemetryReport(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("telemetry report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "SQLite database path")
	asJSON := fs.Bool("json", false, "output JSON")
	htmlOut := fs.String("html", "", "optional HTML output path")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected telemetry report argument")
	}
	if err := distinctPaths(*db, *db+"-shm", *db+"-wal", *htmlOut); err != nil {
		return 1, err
	}
	st, err := telemetry.Open(*db)
	if err != nil {
		return 1, fmt.Errorf("telemetry open failed: %w", err)
	}
	defer st.Close()

	rep, err := st.Report(ctx)
	if err != nil {
		return 1, fmt.Errorf("telemetry report failed: %w", err)
	}
	if *htmlOut != "" {
		if err := v6telemetry.WriteHTML(rep, *htmlOut); err != nil {
			return 1, fmt.Errorf("write html report failed: %w", err)
		}
	}
	if *asJSON {
		_ = printJSON(stdout, rep)
		return 0, nil
	}
	fmt.Fprintf(stdout, "Runs: %d | Events: %d | Proved: %d | Cascade Hit: %.1f%% | Median REPL: %.1fms | Avg Compression: %.3f\n",
		rep.TotalRuns, rep.TotalEvents, rep.ProvedLemmas,
		rep.TacticCascadeHitRate*100.0, rep.MedianReplLatencyMS, rep.AvgCompressionRatio)
	return 0, nil
}

func cmdStats(args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", telemetry.DefaultDB, "SQLite ledger")
	asJSON := fs.Bool("json", false, "print JSON instead of Markdown")
	md := fs.String("markdown", "", "Markdown output")
	html := fs.String("html", "", "self-contained HTML output")
	svg := fs.String("svg", "", "SVG chart output")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if fs.NArg() != 0 {
		return 1, errors.New("unexpected stats argument")
	}
	if err := distinctPaths(*db, *db+"-shm", *db+"-wal", *md, *html, *svg); err != nil {
		return 1, err
	}
	s, err := telemetry.Open(*db)
	if err != nil {
		return 1, err
	}
	defer s.Close()

	report, err := s.Stats()
	if err != nil {
		return 1, err
	}
	for _, item := range []struct {
		path   string
		render func() string
	}{{*md, report.Markdown}, {*html, report.HTML}, {*svg, report.SVG}} {
		if item.path == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(item.path), 0o755); err != nil {
			return 1, err
		}
		if err := os.WriteFile(item.path, []byte(item.render()), 0o600); err != nil {
			return 1, err
		}
	}
	if *asJSON {
		return 0, writeJSONLine(stdout, report)
	}
	_, err = io.WriteString(stdout, report.Markdown())
	return 0, err
}

func cmdTableCheck(args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("table-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("tex", "", "LaTeX source")
	producer := fs.String("producer", "", "registered producer")
	metrics := fs.String("metrics", "", "ar.metrics.v1 JSON")
	label := fs.String("label", "", "required table label")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if fs.NArg() != 0 {
		return 1, errors.New("unexpected positional argument")
	}
	if err := tablecheck.Run(*path, *producer, *metrics, *label); err != nil {
		return 1, err
	}
	fmt.Fprintln(stdout, "TABLE CHECK OK", *producer, *label)
	return 0, nil
}

func cmdExplore(args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("explore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "paper or discovery directory")
	dest := fs.String("out", "", "HTML file or directory")
	showcase := fs.String("showcase", "", "optional local chart and editorial metadata")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if *dir == "" || *dest == "" || fs.NArg() != 0 {
		return 1, errors.New("explore requires --dir and --out")
	}
	path, err := explorer.Generate(*dir, *dest, *showcase)
	if err != nil {
		return 1, err
	}
	fmt.Fprintln(stdout, path)
	return 0, nil
}
