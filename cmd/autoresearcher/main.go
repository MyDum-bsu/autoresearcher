// Command autoresearcher screens and verifies candidates and exports local reports.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/explorer"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

const usage = `autoresearcher v6.1
  novelty-check --problem-id ID [--title TITLE] [--keywords A,B] [--direction upper|lower --bound VALUE] [--offline]
  verify --problem-id ID --challenge FILE --solution DIR --target NAME [--receipt FILE]
  stats [--json] [--markdown FILE] [--html FILE] [--svg FILE]
  explore --dir DIR --out FILE_OR_DIR [--showcase FILE]
Use --db to select the telemetry database. Only PASS_NOVEL permits proof work.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := run(ctx, os.Args[1:], os.Stdout, novelty.NewArXiv())
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func run(ctx context.Context, args []string, out io.Writer, lit novelty.Literature) (int, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return 0, nil
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "novelty-check", "verify":
		return screen(ctx, fs, args[1:], out, lit)
	case "stats":
		return stats(fs, args[1:], out)
	case "explore":
		dir := fs.String("dir", "", "paper or discovery directory")
		dest := fs.String("out", "", "HTML file or directory")
		showcase := fs.String("showcase", "", "optional local chart and editorial metadata")
		if err := fs.Parse(args[1:]); err != nil {
			return 1, err
		}
		if *dir == "" || *dest == "" || fs.NArg() != 0 {
			return 1, errors.New("explore requires --dir and --out")
		}
		path, err := explorer.Generate(*dir, *dest, *showcase)
		if err == nil {
			fmt.Fprintln(out, path)
		}
		return 0, err
	default:
		return 1, errors.New(usage)
	}
}

func screen(ctx context.Context, fs *flag.FlagSet, args []string, out io.Writer, lit novelty.Literature) (int, error) {
	var c novelty.Candidate
	var opts verifier.Options
	var u telemetry.Usage
	verify := fs.Name() == "verify"
	db := fs.String("db", telemetry.DefaultDB, "SQLite ledger")
	track := fs.String("track", "track0", "research track")
	fs.StringVar(&c.ProblemID, "problem-id", "", "candidate identifier")
	fs.StringVar(&c.Title, "title", "", "claim title")
	fs.StringVar(&c.Bound, "bound", "", "exact decimal or fraction")
	fs.StringVar(&c.Direction, "direction", "", "lower or upper")
	keywords := fs.String("keywords", "", "comma-separated arXiv keywords")
	offline := fs.Bool("offline", false, "skip arXiv and require manual review for locally clear claims")
	if verify {
		fs.StringVar(&opts.ChallengePath, "challenge", "", "frozen challenge")
		fs.StringVar(&opts.SolutionPath, "solution", "", "Lean solution")
		fs.StringVar(&opts.TargetDecl, "target", "", "proof declaration")
		fs.StringVar(&opts.ReceiptPath, "receipt", "", "audit receipt path")
		fs.IntVar(&u.TokensIn, "tokens-in", 0, "input tokens")
		fs.IntVar(&u.TokensOut, "tokens-out", 0, "output tokens")
		fs.Float64Var(&u.CostUSD, "cost-usd", 0, "candidate cost")
	}
	if err := validateFlagArgs(fs, args); err != nil {
		return 1, err
	}
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "-") {
			return 1, fmt.Errorf("flags such as %q must appear before positional claim text", arg)
		}
	}
	if c.ProblemID == "" {
		c.ProblemID = strings.Join(fs.Args(), " ")
	} else if fs.NArg() != 0 {
		return 1, errors.New("unexpected positional claim")
	}
	if c.ProblemID == "" || *track == "" {
		return 1, errors.New("provide a problem ID and track")
	}
	if verify && (opts.ChallengePath == "" || opts.SolutionPath == "" || opts.TargetDecl == "" || u.TokensIn < 0 || u.TokensOut < 0 || u.CostUSD < 0 || math.IsNaN(u.CostUSD) || math.IsInf(u.CostUSD, 0)) {
		return 1, errors.New("verify requires --challenge, --solution, --target and nonnegative usage")
	}
	if *keywords != "" {
		c.Keywords = strings.Split(*keywords, ",")
	}
	if verify {
		outputs := []string{*db, *db + "-shm", *db + "-wal", opts.ReceiptPath}
		for _, input := range []string{opts.ChallengePath, opts.SolutionPath} {
			if err := distinctPaths(append(append([]string{}, outputs...), input)...); err != nil {
				return 1, err
			}
			for _, outPath := range outputs {
				if err := ensureDisjointPath(outPath, input); err != nil {
					return 1, err
				}
			}
		}
	}
	if *offline {
		lit = nil
	}
	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		return 1, err
	}
	s, err := telemetry.Open(*db)
	if err != nil {
		return 1, err
	}
	defer s.Close()
	gate, err := s.Screen(ctx, reg, *track, c, lit)
	if err != nil {
		return 1, err
	}
	enc := json.NewEncoder(out)
	if gate.Verdict != novelty.Pass {
		return 2, enc.Encode(gate)
	}
	if !verify {
		return 0, enc.Encode(gate)
	}
	if err := ctx.Err(); err != nil {
		return 1, err
	}
	rec, verifyErr := verifier.Verify(ctx, opts)
	u.SorryBefore = rec.SorryCount
	if err := s.RecordVerification(gate, rec, u); err != nil {
		return 1, err
	}
	if err := enc.Encode(map[string]any{"gate": gate, "receipt": rec}); err != nil {
		return 1, err
	}
	if rec.Status != "verified" || verifyErr != nil {
		return 1, verifyErr
	}
	return 0, nil
}

func stats(fs *flag.FlagSet, args []string, out io.Writer) (int, error) {
	db := fs.String("db", telemetry.DefaultDB, "SQLite ledger")
	asJSON := fs.Bool("json", false, "print JSON instead of Markdown")
	md := fs.String("markdown", "", "Markdown output")
	html := fs.String("html", "", "self-contained HTML output")
	svg := fs.String("svg", "", "SVG chart output")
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
		if err := os.MkdirAll(filepath.Dir(item.path), 0755); err != nil {
			return 1, err
		}
		if err := os.WriteFile(item.path, []byte(item.render()), 0600); err != nil {
			return 1, err
		}
	}
	if *asJSON {
		return 0, json.NewEncoder(out).Encode(report)
	}
	_, err = io.WriteString(out, report.Markdown())
	return 0, err
}

func distinctPaths(paths ...string) error {
	seen := make(map[string]bool)
	var files []os.FileInfo
	for _, path := range paths {
		if path == "" {
			continue
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if seen[absolute] {
			return errors.New("report outputs and database paths must be distinct")
		}
		seen[absolute] = true
		if st, err := os.Stat(path); err == nil {
			for _, f := range files {
				if os.SameFile(f, st) {
					return errors.New("cannot overwrite the database or another report")
				}
			}
			files = append(files, st)
		}
	}
	return nil
}

func resolveCanonical(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	dir := filepath.Dir(abs)
	if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
		return filepath.Join(resolvedDir, filepath.Base(abs)), nil
	}
	return abs, nil
}

func pathContains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func ensureDisjointPath(outputPath, inputPath string) error {
	if outputPath == "" || inputPath == "" {
		return nil
	}
	outAbs, err := resolveCanonical(outputPath)
	if err != nil {
		return err
	}
	inAbs, err := resolveCanonical(inputPath)
	if err != nil {
		return err
	}
	if pathContains(inAbs, outAbs) || pathContains(outAbs, inAbs) {
		return fmt.Errorf("output path %q overlaps verifier input %q", outputPath, inputPath)
	}
	// Also reject hard links to any file inside inputPath (following any root symlink via inAbs).
	if outInfo, err := os.Stat(outputPath); err == nil {
		var linkErr error
		_ = filepath.WalkDir(inAbs, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if info, err := d.Info(); err == nil && os.SameFile(outInfo, info) {
				linkErr = fmt.Errorf("output path %q is linked to verifier input %q", outputPath, p)
				return filepath.SkipAll
			}
			return nil
		})
		if linkErr != nil {
			return linkErr
		}
	}
	return nil
}

func looksLikeFlagToken(name, val string) bool {
	if !strings.HasPrefix(val, "-") || val == "-" {
		return false
	}
	if name == "bound" && !strings.HasPrefix(val, "--") && len(val) > 1 && ((val[1] >= '0' && val[1] <= '9') || val[1] == '.') {
		return false
	}
	return true
}

func validateFlagArgs(fs *flag.FlagSet, args []string) error {
	type boolFlag interface{ IsBoolFlag() bool }
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return nil
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return nil
		}
		raw := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		name, val, hasEq := strings.Cut(raw, "=")
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
			continue
		}
		if hasEq {
			if looksLikeFlagToken(name, val) {
				return fmt.Errorf("option --%s value %q looks like a flag", name, val)
			}
			continue
		}
		if i+1 < len(args) {
			if looksLikeFlagToken(name, args[i+1]) {
				return fmt.Errorf("option --%s value %q looks like a missing flag argument", name, args[i+1])
			}
			i++
		}
	}
	return nil
}
