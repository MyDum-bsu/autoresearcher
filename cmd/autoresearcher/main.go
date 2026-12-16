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
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/explorer"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/tablecheck"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/verifier"
	"slices"
)

const usage = `autoresearcher v6.2
  table-check --tex FILE [--label LABEL] (--producer star-convex | --metrics FILE)
  novelty-check --problem-id ID [--title TITLE] [--keywords A,B] [--direction upper|lower --bound VALUE] [--offline]
  verify --problem-id ID --challenge FILE --solution DIR --target NAME [--receipt FILE]
  stats [--json] [--markdown FILE] [--html FILE] [--svg FILE]
  explore --dir DIR --out FILE_OR_DIR [--showcase FILE]
Use --db to select the telemetry database. Proof work requires --clearance-policy, --clearance, --prover-family and a track profile (--domain for track0).`

var sweepTransport http.RoundTripper

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func run(ctx context.Context, args []string, out io.Writer) (int, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return 0, nil
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "novelty-check", "verify":
		return screen(ctx, fs, args[1:], out)
	case "table-check":
		path := fs.String("tex", "", "LaTeX source")
		producer := fs.String("producer", "", "registered producer")
		metrics := fs.String("metrics", "", "ar.metrics.v1 JSON")
		label := fs.String("label", "", "required table label")
		if err := fs.Parse(args[1:]); err != nil {
			return 1, err
		}
		if fs.NArg() != 0 {
			return 1, errors.New("unexpected positional argument")
		}
		if err := tablecheck.Run(*path, *producer, *metrics, *label); err != nil {
			return 1, err
		}
		fmt.Fprintln(out, "TABLE CHECK OK", *producer, *label)
		return 0, nil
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

func screen(ctx context.Context, fs *flag.FlagSet, args []string, out io.Writer) (int, error) {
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
	var config novelty.Config
	config.Flags(fs, verify)
	var sweeper novelty.Sweeper
	var signing novelty.SigningConfig
	var m novelty.CandidateManifest
	var manifest, recheck, save string
	if !verify {
		fs.StringVar(&manifest, "manifest", "", "candidate manifest JSON")
		fs.StringVar(&recheck, "recheck", "", "recheck a signed bundle without extending its TTL")
		fs.StringVar(&save, "out", "", "new signed bundle file")
		fs.StringVar(&m.Statement, "statement", "", "private claim statement")
		fs.BoolVar(&m.PublicBenchmark, "public-benchmark", false, "search a public benchmark identifier")
		for name, list := range map[string]*[]string{"public-search-terms": &m.PublicSearchTerms, "github-repo": &m.ExplicitGitHubRepos, "parent-doi": &m.ParentWorkDOIs} {
			fs.Func(name, "repeatable public query field", func(s string) error { *list = append(*list, s); return nil })
		}
		fs.StringVar(&m.LeanTypeQuery, "lean-type-query", "", "public Mathlib type query")
		fs.StringVar(&sweeper.PublishedIndex, "published-index", "", "local published registry")
		fs.StringVar(&sweeper.ChallengePath, "challenge", "", "frozen Challenge.lean file (required for lean_proof)")
		fs.StringVar(&sweeper.GitHubTokenFile, "github-token-file", "", "0600 token file")
		fs.StringVar(&sweeper.AlphaTokenFile, "alphaxiv-token-file", "", "0600 token file")
		fs.StringVar(&sweeper.OpenAlexKeyFile, "openalex-key-file", "", "0600 OpenAlex API key file outside workspace")
		fs.StringVar(&signing.SweepKey, "sweep-key", "", "trusted sweep signing key file")
		fs.StringVar(&signing.RedTeamKey, "redteam-key", "", "trusted transport signing key file")
		fs.StringVar(&signing.Family, "redteam-family", "", "transport family")
		fs.StringVar(&signing.Runner, "redteam-runner", "", "trusted absolute transport executable")
		fs.StringVar(&signing.PrivateBindingPath, "private-binding", "", "owner-signed private challenge binding envelope JSON")
		fs.IntVar(&signing.TTLHours, "ttl-hours", 0, "clearance TTL (default policy maximum)")
	}
	if verify {
		fs.StringVar(&opts.ChallengePath, "challenge", "", "frozen challenge")
		fs.StringVar(&opts.ChallengeDecl, "challenge-decl", "", "explicit challenge declaration")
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
	if recheck != "" || manifest != "" {
		if c.ProblemID != "" || verify || manifest != "" && recheck != "" {
			return 1, errors.New("use one candidate input")
		}
		if recheck != "" {
			b, err := novelty.LoadBundle(recheck)
			if err != nil {
				return 1, errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
			}
			m = b.Manifest
		} else {
			raw, err := os.ReadFile(manifest)
			if err != nil {
				return 1, err
			}
			if err = novelty.Decode(raw, &m); err != nil {
				return 1, err
			}
			if err = m.Validate(); err != nil {
				return 1, err
			}
		}
		c.ProblemID = m.ProblemID
		*track = m.Track
	}
	profile, err := novelty.Profile(*track, config.Domain)
	if err != nil {
		return 1, err
	}
	if config.Domain == "" && (*track == "track2" || *track == "track5") && m.DomainProfile != "" {
		profile = m.DomainProfile
	}
	if m.DomainProfile != "" && profile != m.DomainProfile {
		return 1, errors.New("manifest domain mismatch")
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
	s, err := telemetry.Open(*db)
	if err != nil {
		return 1, err
	}
	defer s.Close()
	enc := json.NewEncoder(out)
	if manifest == "" && recheck == "" {
		m.ProblemID = c.ProblemID
		m.Title = c.Title
		m.Track = *track
		m.DomainProfile = profile
		if len(m.PublicSearchTerms) == 0 {
			m.PublicSearchTerms = c.Keywords
		}
		slices.Sort(m.ExplicitGitHubRepos)
		m.ExplicitGitHubRepos = slices.Compact(m.ExplicitGitHubRepos)
		if c.Bound != "" || c.Direction != "" {
			m.Bounds = []novelty.Bound{{Direction: c.Direction, Value: c.Bound}}
		}
	}
	if !verify {
		sweeper.Offline = config.Offline
		sweeper.Transport = sweepTransport
		signing.ProverFamily = config.ProverFamily
		var policy novelty.Policy
		if config.PolicyPath != "" {
			policy, err = novelty.LoadPolicy(config.PolicyPath)
			if err != nil {
				return 1, err
			}
		}
		if recheck != "" {
			b, err := novelty.LoadBundle(recheck)
			if err != nil || b.Manifest.Digest() != m.Digest() {
				return 1, errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
			}
			rep, err := novelty.Recheck(ctx, &sweeper, b, policy, config.ProverFamily)
			if err != nil {
				return 1, err
			}
			return 0, enc.Encode(rep)
		}
		var rep novelty.Report
		var bundle novelty.ClearanceBundle
		if signing.SweepKey != "" || signing.Runner != "" || save != "" {
			bundle, rep, err = novelty.RunSweep(ctx, &sweeper, m, policy, signing)
			if err != nil {
				return 1, err
			}
			if save != "" {
				raw, err := novelty.Canonical(bundle)
				if err != nil {
					return 1, err
				}
				f, err := os.OpenFile(save, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					return 1, err
				}
				_, err = f.Write(raw)
				if err = errors.Join(err, f.Close()); err != nil {
					return 1, err
				}
			}
		} else {
			rep = sweeper.Sweep(ctx, m, policy)
		}
		v := rep.Local
		code := 2
		switch rep.State {
		case "DUPLICATE":
			v.Verdict = novelty.Duplicate
		case "WEAKER_BOUND":
			v.Verdict = novelty.Weaker
		case novelty.Incomplete:
			v.Verdict = novelty.Manual
		default:
			code = 0
			v.Verdict = novelty.Manual
			if len(bundle.VoteSignature) > 0 {
				v.Verdict = novelty.Pass
			}
		}
		if _, err := s.RecordGate(*track, c.ProblemID, v, config.Offline); err != nil {
			return 1, err
		}
		if len(bundle.SweepSignature) > 0 && save == "" {
			return code, enc.Encode(bundle)
		}
		return code, enc.Encode(rep)
	}
	opts.Clearance = config
	opts.Track = *track
	opts.ProblemID = c.ProblemID
	auth, err := opts.Preflight(ctx)
	if err != nil {
		v := novelty.NoveltyVerdict{Verdict: novelty.Manual, Reason: err.Error()}
		if local, e := novelty.Layer1(m, ""); e == nil && (local.Verdict == novelty.Weaker || local.Verdict == novelty.Duplicate) {
			v = local
		}
		g, e := s.RecordGate(*track, c.ProblemID, v, config.Offline)
		if e != nil {
			return 1, e
		}
		return 2, enc.Encode(g)
	}
	if auth.Archive() {
		rec, err := verifier.Verify(ctx, opts)
		if e := s.RecordReplay(*track, c.ProblemID, rec); e != nil {
			return 1, e
		}
		if err != nil {
			return 1, err
		}
		return 0, enc.Encode(map[string]any{"outcome": "archive_replay", "receipt": rec})
	}
	gate, err := s.RecordGate(*track, c.ProblemID, novelty.NoveltyVerdict{Verdict: novelty.Pass, Reason: "authenticated clearance"}, false)
	if err != nil {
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
