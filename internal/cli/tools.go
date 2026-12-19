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

func cmdVersion(args []string, cfg runConfig) (int, error) {
	if len(args) > 0 {
		fs := flag.NewFlagSet("version", flag.ContinueOnError)
		fs.SetOutput(cfg.stderr)
		_ = fs.Bool("offline", false, "disable network and compute")
		if err := fs.Parse(args); err != nil {
			return 2, nil
		}
		if fs.NArg() != 0 {
			return 2, errors.New("version accepts no positional arguments")
		}
	}
	fmt.Fprintf(cfg.stdout, "autoresearcher %s\n", version.DisplayVersion())
	return 0, nil
}

func cmdTrack(args []string, cfg runConfig) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("usage: autoresearcher track <check-dup <problem> | list [--json]>")
	}
	switch args[0] {
	case "check-dup":
		return cmdTrackCheckDup(args[1:], cfg)
	case "list":
		return cmdTrackList(args[1:], cfg)
	default:
		return 2, fmt.Errorf("unknown track action %q", args[0])
	}
}

func cmdTrackCheckDup(args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("track check-dup", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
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
	_ = printJSON(cfg.stdout, match)
	if match.Blocked {
		return 2, nil
	}
	return 0, nil
}

func cmdTrackList(args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("track list", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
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
		_ = printJSON(cfg.stdout, cat)
		return 0, nil
	}
	fmt.Fprintf(cfg.stdout, "Autoresearcher Tracks (DND as of %s)\n", cat.AsOfDate)
	for _, t := range cat.Tracks {
		fmt.Fprintf(cfg.stdout, "  %-8s (%2d problems) — %s\n", t.ID, len(t.Problems), t.Name)
	}
	return 0, nil
}

func cmdTelemetry(ctx context.Context, args []string, cfg runConfig) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("usage: autoresearcher telemetry <log|report> --db <path> ...")
	}
	switch args[0] {
	case "log":
		return cmdTelemetryLog(ctx, args[1:], cfg)
	case "report":
		return cmdTelemetryReport(ctx, args[1:], cfg)
	default:
		return 2, fmt.Errorf("unknown telemetry action %q", args[0])
	}
}

func cmdTelemetryLog(ctx context.Context, args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("telemetry log", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	db := fs.String("db", "", "SQLite database path")
	var ev telemetry.Event
	ev.Source = "manual"
	fs.StringVar(&ev.RunID, "run-id", "manual", "run ID")
	fs.StringVar(&ev.Track, "track", "track0", "track ID")
	fs.StringVar(&ev.ProblemID, "problem-id", "", "problem ID")
	fs.IntVar(&ev.Wave, "wave", 1, "wave number")
	fs.StringVar(&ev.Stage, "stage", "manual", "stage name")
	fs.StringVar(&ev.LemmaName, "lemma-name", "", "lemma name")
	fs.IntVar(&ev.TokensIn, "tokens-in", 0, "input tokens")
	fs.IntVar(&ev.TokensOut, "tokens-out", 0, "output tokens")
	fs.Float64Var(&ev.CostUSD, "cost-usd", 0, "cost in USD")
	fs.IntVar(&ev.SorryBefore, "sorry-before", 0, "sorry count before")
	fs.IntVar(&ev.SorryAfter, "sorry-after", 0, "sorry count after")
	fs.Float64Var(&ev.PassAtK, "pass-at-k", 0, "pass@k score")
	fs.IntVar(&ev.TacticCascadeHits, "cascade-hits", 0, "tactic cascade hits")
	fs.IntVar(&ev.TacticCascadeAttempts, "cascade-attempts", 0, "tactic cascade attempts")
	fs.Float64Var(&ev.ReplLatencyMS, "repl-latency-ms", 0, "REPL latency ms")
	fs.IntVar(&ev.RepairRounds, "repair-rounds", 0, "repair rounds")
	fs.IntVar(&ev.PrunedBranches, "pruned-branches", 0, "pruned branches")
	fs.IntVar(&ev.LOCBefore, "loc-before", 0, "LOC before")
	fs.IntVar(&ev.LOCAfter, "loc-after", 0, "LOC after")
	fs.StringVar(&ev.Notes, "notes", "", "notes")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected telemetry log argument")
	}
	normStage := strings.ToLower(strings.TrimSpace(ev.Stage))
	if normStage == "verify" || normStage == "archive_replay" {
		return 2, fmt.Errorf("manual telemetry log cannot use reserved stage %q", ev.Stage)
	}
	st, err := telemetry.Open(*db)
	if err != nil {
		return 1, fmt.Errorf("telemetry open failed: %w", err)
	}
	defer st.Close()

	// D-118 / SEC-04: manual logs always record source="manual" and comparator_pass=false.
	ev.ComparatorPass = false
	saved, err := st.LogEvent(ctx, ev)
	if err != nil {
		return 1, fmt.Errorf("telemetry log failed: %w", err)
	}
	_ = printJSON(cfg.stdout, saved)
	return 0, nil
}

func cmdTelemetryReport(ctx context.Context, args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("telemetry report", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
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
		_ = printJSON(cfg.stdout, rep)
		return 0, nil
	}
	fmt.Fprintf(cfg.stdout, "Runs: %d | Events: %d | Proved: %d | Cascade Hit: %.1f%% | Median REPL: %.1fms | Avg Compression: %.3f\n",
		rep.TotalRuns, rep.TotalEvents, rep.ProvedLemmas,
		rep.TacticCascadeHitRate*100.0, rep.MedianReplLatencyMS, rep.AvgCompressionRatio)
	return 0, nil
}

func writeStatsArtifacts(report telemetry.Report, md, html, svg string) error {
	for _, item := range []struct {
		path   string
		render func() string
	}{{md, report.Markdown}, {html, report.HTML}, {svg, report.SVG}} {
		if item.path == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(item.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(item.path, []byte(item.render()), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func cmdStats(args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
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
	if err := writeStatsArtifacts(report, *md, *html, *svg); err != nil {
		return 1, err
	}
	if *asJSON {
		return 0, writeJSONLine(cfg.stdout, report)
	}
	_, err = io.WriteString(cfg.stdout, report.Markdown())
	return 0, err
}

func cmdTableCheck(args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("table-check", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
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
	fmt.Fprintln(cfg.stdout, "TABLE CHECK OK", *producer, *label)
	return 0, nil
}

func cmdExplore(args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("explore", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	dir := fs.String("dir", "", "paper or discovery directory")
	run := fs.String("run-dir", "", "verified research run (relative outputs stay inside the run)")
	audit := fs.String("statement-audit", "", "explicit run-relative statement audit JSON")
	dest := fs.String("out", "", "HTML file or directory")
	showcase := fs.String("showcase", "", "optional local chart and editorial metadata")
	_ = fs.Bool("offline", false, "disable network and compute")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if (*dir == "") == (*run == "") || *dest == "" || fs.NArg() != 0 || *run != "" && *showcase != "" || *dir != "" && *audit != "" {
		return 1, errors.New("explore requires --out and either --dir [--showcase] or --run-dir [--statement-audit]")
	}
	var path string
	var err error
	if *run != "" {
		if err := exploreDestination(*run, *dest); err != nil {
			return 1, err
		}
		path, err = explorer.GenerateRun(*run, *dest, *audit)
	} else {
		path, err = explorer.Generate(*dir, *dest, *showcase)
	}
	if err != nil {
		return 1, err
	}
	fmt.Fprintln(cfg.stdout, path)
	return 0, nil
}

// A diagnostic export is not a paper-run transition. Never replace a
// sealed viewer or add a file to a historical snapshot through this CLI.
func exploreDestination(run, out string) error {
	abs, err := filepath.Abs(run)
	if err != nil {
		return err
	}
	if filepath.IsAbs(out) {
		out, err = filepath.Rel(abs, out)
		if err != nil || !filepath.IsLocal(out) {
			return err // explicit external exports are supported by GenerateRun
		}
	}
	out = filepath.Clean(out)
	stage, _, _ := strings.Cut(out, "/")
	switch stage {
	case "01_intake", "02_novelty", "03_falsify", "04_proof", "05_verify", "07_referee":
		return errors.New("explore cannot write to a frozen research stage")
	}
	if out == "06_paper/explorer/draft.html" || out == "06_paper/explorer/index.html" {
		for _, name := range []string{"06_paper/build_meta.json", "06_paper/.paper_run.lock"} {
			if _, err := os.Lstat(filepath.Join(abs, name)); !errors.Is(err, os.ErrNotExist) {
				return errors.New("paper-run manages this viewer; choose a separate --out")
			}
		}
	}
	return nil
}
