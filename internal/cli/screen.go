package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/verifier"
)

func cmdNoveltyCheck(ctx context.Context, args []string, stdout, stderr io.Writer, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("novelty-check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var c novelty.Candidate
	var config novelty.Config
	var sweeper novelty.Sweeper
	var signing novelty.SigningConfig
	var m novelty.CandidateManifest
	var manifest, recheck, save string

	db := fs.String("db", telemetry.DefaultDB, "SQLite ledger")
	track := fs.String("track", "track0", "research track")
	fs.StringVar(&c.ProblemID, "problem-id", "", "candidate identifier")
	fs.StringVar(&c.Title, "title", "", "claim title")
	fs.StringVar(&c.Bound, "bound", "", "exact decimal or fraction")
	fs.StringVar(&c.Direction, "direction", "", "lower or upper")
	keywords := fs.String("keywords", "", "comma-separated arXiv keywords")
	config.Flags(fs, false)

	fs.StringVar(&manifest, "manifest", "", "candidate manifest JSON")
	fs.StringVar(&recheck, "recheck", "", "recheck a signed bundle without extending its TTL")
	fs.StringVar(&save, "out", "", "new signed bundle file")
	fs.StringVar(&m.Statement, "statement", "", "private claim statement")
	fs.BoolVar(&m.PublicBenchmark, "public-benchmark", false, "search a public benchmark identifier")
	for name, list := range map[string]*[]string{
		"public-search-terms": &m.PublicSearchTerms,
		"github-repo":         &m.ExplicitGitHubRepos,
		"parent-doi":          &m.ParentWorkDOIs,
	} {
		listPtr := list
		fs.Func(name, "repeatable public query field", func(s string) error {
			*listPtr = append(*listPtr, s)
			return nil
		})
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

	if err := validateFlagArgs(fs, args); err != nil {
		return 1, err
	}
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if err := resolveCandidateInput(fs, &c, track, &m, manifest, recheck); err != nil {
		return 1, err
	}
	profile, err := resolveDomainProfile(*track, config.Domain, m.DomainProfile)
	if err != nil {
		return 1, err
	}
	if c.ProblemID == "" || *track == "" {
		return 1, errors.New("provide a problem ID and track")
	}
	if *keywords != "" {
		c.Keywords = strings.Split(*keywords, ",")
	}

	s, err := telemetry.Open(*db)
	if err != nil {
		return 1, err
	}
	defer s.Close()

	if manifest == "" && recheck == "" {
		populateManifestFromCandidate(&m, c, *track, profile)
	}

	sweeper.Offline = config.Offline
	sweeper.Transport = cfg.transport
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
		return 0, writeJSONLine(stdout, rep)
	}

	var rep novelty.Report
	var bundle novelty.ClearanceBundle
	if signing.SweepKey != "" || signing.Runner != "" || save != "" {
		bundle, rep, err = novelty.RunSweep(ctx, &sweeper, m, policy, signing)
		if err != nil {
			return 1, err
		}
		if save != "" {
			if err := writeBundleExclusive(save, bundle); err != nil {
				return 1, err
			}
		}
	} else {
		rep = sweeper.Sweep(ctx, m, policy)
	}

	// SEC-16: fail closed (exit 2) on NEEDS_MANUAL_LIT_CHECK even without --clearance-policy.
	v, code := classifyNoveltyExit(rep, bundle)
	if _, err := s.RecordGate(*track, c.ProblemID, v, config.Offline); err != nil {
		return 1, err
	}
	if len(bundle.SweepSignature) > 0 && save == "" {
		return code, writeJSONLine(stdout, bundle)
	}
	return code, writeJSONLine(stdout, rep)
}

func classifyNoveltyExit(rep novelty.Report, bundle novelty.ClearanceBundle) (novelty.NoveltyVerdict, int) {
	v := rep.Local
	switch rep.State {
	case "DUPLICATE":
		v.Verdict = novelty.Duplicate
		return v, 2
	case "WEAKER_BOUND":
		v.Verdict = novelty.Weaker
		return v, 2
	case novelty.Incomplete:
		v.Verdict = novelty.Manual
		return v, 2
	default:
		if len(bundle.VoteSignature) > 0 {
			v.Verdict = novelty.Pass
			return v, 0
		}
		v.Verdict = novelty.Manual
		return v, 2
	}
}

func writeBundleExclusive(save string, bundle novelty.ClearanceBundle) error {
	raw, err := novelty.Canonical(bundle)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(save, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Close())
}

func cmdVerify(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var c novelty.Candidate
	var opts verifier.Options
	var u telemetry.Usage
	var config novelty.Config

	db := fs.String("db", "", "optional candidate SQLite ledger")
	telDB := fs.String("telemetry-db", "", "optional lemma_events SQLite telemetry DB")
	runID := fs.String("run-id", "verify-run", "telemetry run ID")
	track := fs.String("track", "track0", "research track")
	fs.StringVar(&c.ProblemID, "problem-id", "", "candidate identifier")
	fs.StringVar(&c.Title, "title", "", "claim title")
	fs.StringVar(&c.Bound, "bound", "", "exact decimal or fraction")
	fs.StringVar(&c.Direction, "direction", "", "lower or upper")
	keywords := fs.String("keywords", "", "comma-separated arXiv keywords")
	config.Flags(fs, true)

	fs.StringVar(&opts.ChallengePath, "challenge", "", "path to immutable Challenge.lean")
	fs.StringVar(&opts.ChallengeDecl, "challenge-decl", "", "optional explicit Challenge specification declaration name")
	fs.StringVar(&opts.SolutionPath, "solution", "", "path to Solution directory or .lean file")
	fs.StringVar(&opts.TargetDecl, "target", "", "target theorem declaration name")
	fs.StringVar(&opts.ReceiptPath, "receipt", "", "output path for audit-receipt.json")
	fs.StringVar(&opts.LeanRoot, "lean-root", "", "optional path to verification/lean")
	fs.IntVar(&u.TokensIn, "tokens-in", 0, "input tokens")
	fs.IntVar(&u.TokensOut, "tokens-out", 0, "output tokens")
	fs.Float64Var(&u.CostUSD, "cost-usd", 0, "candidate cost")

	if err := validateFlagArgs(fs, args); err != nil {
		return 1, err
	}
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "-") {
			return 1, fmt.Errorf("flags such as %q must appear before positional claim text", arg)
		}
	}
	if c.ProblemID == "" && fs.NArg() > 0 {
		c.ProblemID = strings.Join(fs.Args(), " ")
	} else if fs.NArg() != 0 {
		return 1, errors.New("unexpected positional claim")
	}

	if opts.ChallengePath == "" || opts.SolutionPath == "" || opts.TargetDecl == "" ||
		u.TokensIn < 0 || u.TokensOut < 0 || u.CostUSD < 0 || math.IsNaN(u.CostUSD) || math.IsInf(u.CostUSD, 0) {
		return 1, errors.New("verify requires --challenge, --solution, --target and nonnegative usage")
	}
	if *keywords != "" {
		c.Keywords = strings.Split(*keywords, ",")
	}
	if err := validateVerifyPaths(*db, *telDB, opts); err != nil {
		return 1, err
	}

	opts.Clearance = config
	opts.Track = *track
	opts.ProblemID = c.ProblemID

	if *db != "" {
		return runVerifyWithCandidateDB(ctx, *db, *telDB, *runID, c, opts, u, stdout, stderr)
	}
	return runVerifyDirect(ctx, *telDB, *runID, c.ProblemID, opts, stdout, stderr)
}

func validateVerifyPaths(dbPath, telDBPath string, opts verifier.Options) error {
	outputs := []string{opts.ReceiptPath}
	if dbPath != "" {
		outputs = append(outputs, dbPath, dbPath+"-shm", dbPath+"-wal")
	}
	if telDBPath != "" {
		outputs = append(outputs, telDBPath, telDBPath+"-shm", telDBPath+"-wal")
	}
	if err := distinctPaths(outputs...); err != nil {
		return err
	}
	for _, input := range []string{opts.ChallengePath, opts.SolutionPath} {
		if err := distinctPaths(append(append([]string{}, outputs...), input)...); err != nil {
			return err
		}
		for _, outPath := range outputs {
			if err := ensureDisjointPath(outPath, input); err != nil {
				return err
			}
		}
	}
	return nil
}

func runVerifyWithCandidateDB(
	ctx context.Context,
	dbPath, telDBPath, runID string,
	c novelty.Candidate,
	opts verifier.Options,
	u telemetry.Usage,
	stdout, stderr io.Writer,
) (int, error) {
	profile, err := novelty.Profile(opts.Track, opts.Clearance.Domain)
	if err != nil {
		return 1, err
	}
	if c.ProblemID == "" || opts.Track == "" {
		return 1, errors.New("provide a problem ID and track")
	}
	s, err := telemetry.Open(dbPath)
	if err != nil {
		return 1, err
	}
	defer s.Close()

	var m novelty.CandidateManifest
	populateManifestFromCandidate(&m, c, opts.Track, profile)

	auth, err := opts.Preflight(ctx)
	if err != nil {
		v := novelty.NoveltyVerdict{Verdict: novelty.Manual, Reason: err.Error()}
		if local, e := novelty.Layer1(m, ""); e == nil && (local.Verdict == novelty.Weaker || local.Verdict == novelty.Duplicate) {
			v = local
		}
		g, e := s.RecordGate(opts.Track, c.ProblemID, v, opts.Clearance.Offline)
		if e != nil {
			return 1, e
		}
		return 2, writeJSONLine(stdout, g)
	}
	if auth.Archive() {
		rec, verifyErr := verifier.Verify(ctx, opts)
		if e := s.RecordReplay(opts.Track, c.ProblemID, rec); e != nil {
			return 1, e
		}
		if telDBPath != "" {
			if terr := logVerifyLemmaEvent(ctx, telDBPath, runID, opts.Track, c.ProblemID, opts.TargetDecl, true, rec); terr != nil {
				return 1, terr
			}
		}
		if verifyErr != nil {
			return 1, verifyErr
		}
		return 0, writeJSONLine(stdout, map[string]any{"outcome": "archive_replay", "receipt": rec})
	}
	gate, err := s.RecordGate(opts.Track, c.ProblemID, novelty.NoveltyVerdict{Verdict: novelty.Pass, Reason: "authenticated clearance"}, false)
	if err != nil {
		return 1, err
	}
	rec, verifyErr := verifier.Verify(ctx, opts)
	u.SorryBefore = rec.SorryCount
	if err := s.RecordVerification(gate, rec, u); err != nil {
		return 1, err
	}
	if telDBPath != "" {
		isArchive := rec.Outcome == "archive_replay"
		if terr := logVerifyLemmaEvent(ctx, telDBPath, runID, opts.Track, c.ProblemID, opts.TargetDecl, isArchive, rec); terr != nil {
			fmt.Fprintf(stderr, "verify telemetry error: %v\n", terr)
			return 1, terr
		}
	}
	if err := writeJSONLine(stdout, map[string]any{"gate": gate, "receipt": rec}); err != nil {
		return 1, err
	}
	if rec.Status != "verified" || verifyErr != nil {
		return 1, verifyErr
	}
	return 0, nil
}

func runVerifyDirect(
	ctx context.Context,
	telDBPath, runID, problemID string,
	opts verifier.Options,
	stdout, stderr io.Writer,
) (int, error) {
	auth, err := opts.Preflight(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2, nil
	}
	rec, verifyErr := verifier.Verify(ctx, opts)
	if strings.HasPrefix(rec.FailureCode, "BLOCKED_") {
		_ = printJSON(stdout, rec)
		return 2, nil
	}
	var telErr error
	if telDBPath != "" {
		pid := problemID
		if pid == "" {
			pid = opts.TargetDecl
		}
		isArchive := auth.Archive() || rec.Outcome == "archive_replay"
		telErr = logVerifyLemmaEvent(ctx, telDBPath, runID, opts.Track, pid, opts.TargetDecl, isArchive, rec)
	}
	_ = printJSON(stdout, rec)
	if telErr != nil {
		fmt.Fprintf(stderr, "verify telemetry error: %v\n", telErr)
		return 1, nil
	}
	if verifyErr != nil || rec.Status != "verified" {
		return 1, nil
	}
	return 0, nil
}

func logVerifyLemmaEvent(
	ctx context.Context,
	telDBPath, runID, track, problemID, target string,
	isArchive bool,
	rec verifier.Receipt,
) error {
	st, err := telemetry.Open(telDBPath)
	if err != nil {
		return fmt.Errorf("telemetry open failed: %w", err)
	}
	defer st.Close()

	stage := "verify"
	source := "verifier"
	if isArchive || rec.Outcome == "archive_replay" {
		stage = "archive_replay"
		source = "archive_replay"
	}
	loc := 0
	for _, f := range rec.SolutionFiles {
		loc += f.LOC
	}
	verified := rec.Status == "verified" && rec.ComparatorPass && rec.LeancheckerPass && rec.SandboxEnforced && rec.SorryCount == 0
	_, err = st.LogEvent(ctx, telemetry.Event{
		Source:         source,
		RunID:          runID,
		Track:          track,
		ProblemID:      problemID,
		Wave:           1,
		Stage:          stage,
		LemmaName:      target,
		SorryBefore:    rec.SorryCount,
		SorryAfter:     rec.SorryCount,
		PassAtK:        boolFloat(verified),
		ReplLatencyMS:  float64(rec.ElapsedMS),
		ComparatorPass: verified,
		LOCBefore:      loc,
		LOCAfter:       loc,
		Notes:          rec.FailureCode,
	})
	if err != nil {
		return fmt.Errorf("telemetry log failed: %w", err)
	}
	return nil
}

func resolveCandidateInput(fs *flag.FlagSet, c *novelty.Candidate, track *string, m *novelty.CandidateManifest, manifest, recheck string) error {
	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("flags such as %q must appear before positional claim text", arg)
		}
	}
	if c.ProblemID == "" {
		c.ProblemID = strings.Join(fs.Args(), " ")
	} else if fs.NArg() != 0 {
		return errors.New("unexpected positional claim")
	}
	if recheck == "" && manifest == "" {
		return nil
	}
	if c.ProblemID != "" || (manifest != "" && recheck != "") {
		return errors.New("use one candidate input")
	}
	if recheck != "" {
		b, err := novelty.LoadBundle(recheck)
		if err != nil {
			return errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
		}
		*m = b.Manifest
	} else {
		raw, err := os.ReadFile(manifest)
		if err != nil {
			return err
		}
		if err = novelty.Decode(raw, m); err != nil {
			return err
		}
		if err = m.Validate(); err != nil {
			return err
		}
	}
	c.ProblemID = m.ProblemID
	*track = m.Track
	return nil
}

func resolveDomainProfile(track, explicitDomain, manifestProfile string) (string, error) {
	profile, err := novelty.Profile(track, explicitDomain)
	if err != nil {
		return "", err
	}
	if explicitDomain == "" && (track == "track2" || track == "track5") && manifestProfile != "" {
		profile = manifestProfile
	}
	if manifestProfile != "" && profile != manifestProfile {
		return "", errors.New("manifest domain mismatch")
	}
	return profile, nil
}

func populateManifestFromCandidate(m *novelty.CandidateManifest, c novelty.Candidate, track, profile string) {
	m.ProblemID = c.ProblemID
	m.Title = c.Title
	m.Track = track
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

func boolFloat(b bool) float64 {
	if b {
		return 1.0
	}
	return 0.0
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
