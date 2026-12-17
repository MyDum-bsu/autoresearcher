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

type noveltyCheckOpts struct {
	db       string
	track    string
	keywords string
	manifest string
	recheck  string
	save     string
	cand     novelty.Candidate
	config   novelty.Config
	sweeper  novelty.Sweeper
	signing  novelty.SigningConfig
	m        novelty.CandidateManifest
	profile  string
}

func registerNoveltyCheckFlags(fs *flag.FlagSet, o *noveltyCheckOpts) {
	fs.StringVar(&o.db, "db", telemetry.DefaultDB, "SQLite ledger")
	fs.StringVar(&o.track, "track", "track0", "research track")
	fs.StringVar(&o.cand.ProblemID, "problem-id", "", "candidate identifier")
	fs.StringVar(&o.cand.Title, "title", "", "claim title")
	fs.StringVar(&o.cand.Bound, "bound", "", "exact decimal or fraction")
	fs.StringVar(&o.cand.Direction, "direction", "", "lower or upper")
	fs.StringVar(&o.keywords, "keywords", "", "comma-separated arXiv keywords")
	o.config.Flags(fs, false)

	fs.StringVar(&o.manifest, "manifest", "", "candidate manifest JSON")
	fs.StringVar(&o.recheck, "recheck", "", "recheck a signed bundle without extending its TTL")
	fs.StringVar(&o.save, "out", "", "new signed bundle file")
	fs.StringVar(&o.m.Statement, "statement", "", "private claim statement")
	fs.BoolVar(&o.m.PublicBenchmark, "public-benchmark", false, "search a public benchmark identifier")
	registerRepeatableStringFlag(fs, "public-search-terms", &o.m.PublicSearchTerms)
	registerRepeatableStringFlag(fs, "github-repo", &o.m.ExplicitGitHubRepos)
	registerRepeatableStringFlag(fs, "parent-doi", &o.m.ParentWorkDOIs)
	fs.StringVar(&o.m.LeanTypeQuery, "lean-type-query", "", "public Mathlib type query")
	fs.StringVar(&o.sweeper.PublishedIndex, "published-index", "", "local published registry")
	fs.StringVar(&o.sweeper.ChallengePath, "challenge", "", "frozen Challenge.lean file (required for lean_proof)")
	fs.StringVar(&o.sweeper.GitHubTokenFile, "github-token-file", "", "0600 token file")
	fs.StringVar(&o.sweeper.AlphaTokenFile, "alphaxiv-token-file", "", "0600 token file")
	fs.StringVar(&o.sweeper.OpenAlexKeyFile, "openalex-key-file", "", "0600 OpenAlex API key file outside workspace")
	fs.StringVar(&o.signing.SweepKey, "sweep-key", "", "trusted sweep signing key file")
	fs.StringVar(&o.signing.RedTeamKey, "redteam-key", "", "trusted transport signing key file")
	fs.StringVar(&o.signing.Family, "redteam-family", "", "transport family")
	fs.StringVar(&o.signing.Runner, "redteam-runner", "", "trusted absolute transport executable")
	fs.StringVar(&o.signing.PrivateBindingPath, "private-binding", "", "owner-signed private challenge binding envelope JSON")
	fs.IntVar(&o.signing.TTLHours, "ttl-hours", 0, "clearance TTL (default policy maximum)")
}

func registerRepeatableStringFlag(fs *flag.FlagSet, name string, dst *[]string) {
	fs.Func(name, "repeatable public query field", func(s string) error {
		*dst = append(*dst, s)
		return nil
	})
}

func parseNoveltyCheckOpts(args []string, stderr io.Writer) (*noveltyCheckOpts, error) {
	o := &noveltyCheckOpts{}
	fs := flag.NewFlagSet("novelty-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerNoveltyCheckFlags(fs, o)
	if err := validateFlagArgs(fs, args); err != nil {
		return nil, err
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := resolveCandidateInput(fs, o); err != nil {
		return nil, err
	}
	profile, err := resolveDomainProfile(o.track, o.config.Domain, o.m.DomainProfile)
	if err != nil {
		return nil, err
	}
	if o.cand.ProblemID == "" || o.track == "" {
		return nil, errors.New("provide a problem ID and track")
	}
	if o.keywords != "" {
		o.cand.Keywords = strings.Split(o.keywords, ",")
	}
	o.profile = profile
	if o.manifest == "" && o.recheck == "" {
		populateManifestFromCandidate(&o.m, o.cand, o.track, profile)
	}
	return o, nil
}

func loadOptionalPolicy(path string) (novelty.Policy, error) {
	if path == "" {
		return novelty.Policy{}, nil
	}
	return novelty.LoadPolicy(path)
}

func runNoveltyRecheck(ctx context.Context, o *noveltyCheckOpts, policy novelty.Policy, stdout io.Writer) (int, error) {
	b, err := novelty.LoadBundle(o.recheck)
	if err != nil || b.Manifest.Digest() != o.m.Digest() {
		return 1, errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
	}
	rep, err := novelty.Recheck(ctx, &o.sweeper, b, policy, o.config.ProverFamily)
	if err != nil {
		return 1, err
	}
	return 0, writeJSONLine(stdout, rep)
}

func executeNoveltySweep(ctx context.Context, o *noveltyCheckOpts, policy novelty.Policy) (novelty.Report, novelty.ClearanceBundle, error) {
	if o.signing.SweepKey == "" && o.signing.Runner == "" && o.save == "" {
		return o.sweeper.Sweep(ctx, o.m, policy), novelty.ClearanceBundle{}, nil
	}
	bundle, rep, err := novelty.RunSweep(ctx, &o.sweeper, o.m, policy, o.signing)
	if err != nil {
		return rep, bundle, err
	}
	if o.save != "" {
		if err := writeBundleExclusive(o.save, bundle); err != nil {
			return rep, bundle, err
		}
	}
	return rep, bundle, nil
}

func cmdNoveltyCheck(ctx context.Context, args []string, cfg runConfig) (int, error) {
	o, err := parseNoveltyCheckOpts(args, cfg.stderr)
	if err != nil {
		return 1, err
	}
	s, err := telemetry.Open(o.db)
	if err != nil {
		return 1, err
	}
	defer s.Close()

	o.sweeper.Offline = o.config.Offline
	o.sweeper.Transport = cfg.transport
	o.signing.ProverFamily = o.config.ProverFamily

	policy, err := loadOptionalPolicy(o.config.PolicyPath)
	if err != nil {
		return 1, err
	}
	if o.recheck != "" {
		return runNoveltyRecheck(ctx, o, policy, cfg.stdout)
	}

	rep, bundle, err := executeNoveltySweep(ctx, o, policy)
	if err != nil {
		return 1, err
	}
	// SEC-16: fail closed (exit 2) on NEEDS_MANUAL_LIT_CHECK even without --clearance-policy.
	v, code := classifyNoveltyExit(rep, bundle)
	if _, err := s.RecordGate(o.track, o.cand.ProblemID, v, o.config.Offline); err != nil {
		return 1, err
	}
	if len(bundle.SweepSignature) > 0 && o.save == "" {
		return code, writeJSONLine(cfg.stdout, bundle)
	}
	return code, writeJSONLine(cfg.stdout, rep)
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

type verifyCLIOpts struct {
	db       string
	telDB    string
	runID    string
	track    string
	keywords string
	cand     novelty.Candidate
	opts     verifier.Options
	usage    telemetry.Usage
	config   novelty.Config
}

func registerVerifyFlags(fs *flag.FlagSet, o *verifyCLIOpts) {
	fs.StringVar(&o.db, "db", "", "optional candidate SQLite ledger")
	fs.StringVar(&o.telDB, "telemetry-db", "", "optional lemma_events SQLite telemetry DB")
	fs.StringVar(&o.runID, "run-id", "verify-run", "telemetry run ID")
	fs.StringVar(&o.track, "track", "track0", "research track")
	fs.StringVar(&o.cand.ProblemID, "problem-id", "", "candidate identifier")
	fs.StringVar(&o.cand.Title, "title", "", "claim title")
	fs.StringVar(&o.cand.Bound, "bound", "", "exact decimal or fraction")
	fs.StringVar(&o.cand.Direction, "direction", "", "lower or upper")
	fs.StringVar(&o.keywords, "keywords", "", "comma-separated arXiv keywords")
	o.config.Flags(fs, true)

	fs.StringVar(&o.opts.ChallengePath, "challenge", "", "path to immutable Challenge.lean")
	fs.StringVar(&o.opts.ChallengeDecl, "challenge-decl", "", "optional explicit Challenge specification declaration name")
	fs.StringVar(&o.opts.SolutionPath, "solution", "", "path to Solution directory or .lean file")
	fs.StringVar(&o.opts.TargetDecl, "target", "", "target theorem declaration name")
	fs.StringVar(&o.opts.ReceiptPath, "receipt", "", "output path for audit-receipt.json")
	fs.StringVar(&o.opts.LeanRoot, "lean-root", "", "optional path to verification/lean")
	fs.IntVar(&o.usage.TokensIn, "tokens-in", 0, "input tokens")
	fs.IntVar(&o.usage.TokensOut, "tokens-out", 0, "output tokens")
	fs.Float64Var(&o.usage.CostUSD, "cost-usd", 0, "candidate cost")
}

func rejectTrailingFlags(positional []string) error {
	for _, arg := range positional {
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("flags such as %q must appear before positional claim text", arg)
		}
	}
	return nil
}

func validateVerifyUsage(opts verifier.Options, u telemetry.Usage) error {
	if opts.ChallengePath == "" || opts.SolutionPath == "" || opts.TargetDecl == "" {
		return errors.New("verify requires --challenge, --solution, --target and nonnegative usage")
	}
	if u.TokensIn < 0 || u.TokensOut < 0 || u.CostUSD < 0 || math.IsNaN(u.CostUSD) || math.IsInf(u.CostUSD, 0) {
		return errors.New("verify requires --challenge, --solution, --target and nonnegative usage")
	}
	return nil
}

func parseVerifyOpts(args []string, stderr io.Writer) (verifyCLIOpts, int, error) {
	var o verifyCLIOpts
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerVerifyFlags(fs, &o)
	if err := validateFlagArgs(fs, args); err != nil {
		return o, 1, err
	}
	if err := fs.Parse(args); err != nil {
		return o, 2, err
	}
	if err := rejectTrailingFlags(fs.Args()); err != nil {
		return o, 1, err
	}
	if o.cand.ProblemID == "" && fs.NArg() > 0 {
		o.cand.ProblemID = strings.Join(fs.Args(), " ")
	} else if fs.NArg() != 0 {
		return o, 1, errors.New("unexpected positional claim")
	}
	if err := validateVerifyUsage(o.opts, o.usage); err != nil {
		return o, 1, err
	}
	if o.keywords != "" {
		o.cand.Keywords = strings.Split(o.keywords, ",")
	}
	if err := validateVerifyPaths(o.db, o.telDB, o.opts); err != nil {
		return o, 1, err
	}
	o.opts.Clearance = o.config
	o.opts.Track = o.track
	o.opts.ProblemID = o.cand.ProblemID
	return o, 0, nil
}

func cmdVerify(ctx context.Context, args []string, cfg runConfig) (int, error) {
	o, code, err := parseVerifyOpts(args, cfg.stderr)
	if code != 0 {
		return code, err
	}
	if o.db != "" {
		return runVerifyWithCandidateDB(ctx, verifyDBReq{
			dbPath:    o.db,
			telDBPath: o.telDB,
			runID:     o.runID,
			cand:      o.cand,
			opts:      o.opts,
			usage:     o.usage,
			stdout:    cfg.stdout,
		})
	}
	return runVerifyDirect(ctx, verifyDirectReq{
		telDBPath: o.telDB,
		runID:     o.runID,
		problemID: o.cand.ProblemID,
		opts:      o.opts,
		stdout:    cfg.stdout,
		stderr:    cfg.stderr,
	})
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

type verifyDBReq struct {
	dbPath    string
	telDBPath string
	runID     string
	cand      novelty.Candidate
	opts      verifier.Options
	usage     telemetry.Usage
	stdout    io.Writer
}

func recordBlockedVerifyGate(s *telemetry.Store, req verifyDBReq, m novelty.CandidateManifest, preErr error) (int, error) {
	v := novelty.NoveltyVerdict{Verdict: novelty.Manual, Reason: preErr.Error()}
	if local, e := novelty.Layer1(m, ""); e == nil && (local.Verdict == novelty.Weaker || local.Verdict == novelty.Duplicate) {
		v = local
	}
	g, e := s.RecordGate(req.opts.Track, req.cand.ProblemID, v, req.opts.Clearance.Offline)
	if e != nil {
		return 1, e
	}
	return 2, writeJSONLine(req.stdout, g)
}

func runVerifyArchiveWithDB(ctx context.Context, s *telemetry.Store, req verifyDBReq) (int, error) {
	rec, verifyErr := verifier.Verify(ctx, req.opts)
	if e := s.RecordReplay(req.opts.Track, req.cand.ProblemID, rec); e != nil {
		return 1, e
	}
	if req.telDBPath != "" {
		err := logVerifyLemmaEvent(ctx, verifyTelemetryInput{
			telDBPath: req.telDBPath,
			runID:     req.runID,
			track:     req.opts.Track,
			problemID: req.cand.ProblemID,
			target:    req.opts.TargetDecl,
			isArchive: true,
			rec:       rec,
		})
		if err != nil {
			return 1, err
		}
	}
	if verifyErr != nil {
		return 1, verifyErr
	}
	return 0, writeJSONLine(req.stdout, map[string]any{"outcome": "archive_replay", "receipt": rec})
}

func runVerifyStandardWithDB(ctx context.Context, s *telemetry.Store, req verifyDBReq) (int, error) {
	gate, err := s.RecordGate(req.opts.Track, req.cand.ProblemID, novelty.NoveltyVerdict{Verdict: novelty.Pass, Reason: "authenticated clearance"}, false)
	if err != nil {
		return 1, err
	}
	rec, verifyErr := verifier.Verify(ctx, req.opts)
	req.usage.SorryBefore = rec.SorryCount
	if err := s.RecordVerification(gate, rec, req.usage); err != nil {
		return 1, err
	}
	if req.telDBPath != "" {
		err := logVerifyLemmaEvent(ctx, verifyTelemetryInput{
			telDBPath: req.telDBPath,
			runID:     req.runID,
			track:     req.opts.Track,
			problemID: req.cand.ProblemID,
			target:    req.opts.TargetDecl,
			isArchive: rec.Outcome == "archive_replay",
			rec:       rec,
		})
		if err != nil {
			return 1, fmt.Errorf("verify telemetry error: %w", err)
		}
	}
	if err := writeJSONLine(req.stdout, map[string]any{"gate": gate, "receipt": rec}); err != nil {
		return 1, err
	}
	if rec.Status != "verified" || verifyErr != nil {
		return 1, verifyErr
	}
	return 0, nil
}

func runVerifyWithCandidateDB(ctx context.Context, req verifyDBReq) (int, error) {
	profile, err := novelty.Profile(req.opts.Track, req.opts.Clearance.Domain)
	if err != nil {
		return 1, err
	}
	if req.cand.ProblemID == "" || req.opts.Track == "" {
		return 1, errors.New("provide a problem ID and track")
	}
	s, err := telemetry.Open(req.dbPath)
	if err != nil {
		return 1, err
	}
	defer s.Close()

	var m novelty.CandidateManifest
	populateManifestFromCandidate(&m, req.cand, req.opts.Track, profile)

	auth, err := req.opts.Preflight(ctx)
	if err != nil {
		return recordBlockedVerifyGate(s, req, m, err)
	}
	if auth.Archive() {
		return runVerifyArchiveWithDB(ctx, s, req)
	}
	return runVerifyStandardWithDB(ctx, s, req)
}

type verifyDirectReq struct {
	telDBPath string
	runID     string
	problemID string
	opts      verifier.Options
	stdout    io.Writer
	stderr    io.Writer
}

func runVerifyDirect(ctx context.Context, req verifyDirectReq) (int, error) {
	auth, err := req.opts.Preflight(ctx)
	if err != nil {
		fmt.Fprintln(req.stderr, err)
		return 2, nil
	}
	rec, verifyErr := verifier.Verify(ctx, req.opts)
	if strings.HasPrefix(rec.FailureCode, "BLOCKED_") {
		_ = printJSON(req.stdout, rec)
		return 2, nil
	}
	var telErr error
	if req.telDBPath != "" {
		pid := req.problemID
		if pid == "" {
			pid = req.opts.TargetDecl
		}
		telErr = logVerifyLemmaEvent(ctx, verifyTelemetryInput{
			telDBPath: req.telDBPath,
			runID:     req.runID,
			track:     req.opts.Track,
			problemID: pid,
			target:    req.opts.TargetDecl,
			isArchive: auth.Archive() || rec.Outcome == "archive_replay",
			rec:       rec,
		})
	}
	_ = printJSON(req.stdout, rec)
	if telErr != nil {
		fmt.Fprintf(req.stderr, "verify telemetry error: %v\n", telErr)
		return 1, nil
	}
	if verifyErr != nil || rec.Status != "verified" {
		return 1, nil
	}
	return 0, nil
}

type verifyTelemetryInput struct {
	telDBPath string
	runID     string
	track     string
	problemID string
	target    string
	isArchive bool
	rec       verifier.Receipt
}

func logVerifyLemmaEvent(ctx context.Context, in verifyTelemetryInput) error {
	st, err := telemetry.Open(in.telDBPath)
	if err != nil {
		return fmt.Errorf("telemetry open failed: %w", err)
	}
	defer st.Close()

	stage, source := "verify", "verifier"
	if in.isArchive || in.rec.Outcome == "archive_replay" {
		stage, source = "archive_replay", "archive_replay"
	}
	loc := 0
	for _, f := range in.rec.SolutionFiles {
		loc += f.LOC
	}
	verified := isVerifiedReceipt(in.rec)
	_, err = st.LogEvent(ctx, telemetry.Event{
		Source:         source,
		RunID:          in.runID,
		Track:          in.track,
		ProblemID:      in.problemID,
		Wave:           1,
		Stage:          stage,
		LemmaName:      in.target,
		SorryBefore:    in.rec.SorryCount,
		SorryAfter:     in.rec.SorryCount,
		PassAtK:        boolFloat(verified),
		ReplLatencyMS:  float64(in.rec.ElapsedMS),
		ComparatorPass: verified,
		LOCBefore:      loc,
		LOCAfter:       loc,
		Notes:          in.rec.FailureCode,
	})
	if err != nil {
		return fmt.Errorf("telemetry log failed: %w", err)
	}
	return nil
}

func isVerifiedReceipt(rec verifier.Receipt) bool {
	return rec.Status == "verified" && rec.ComparatorPass && rec.LeancheckerPass && rec.SandboxEnforced && rec.SorryCount == 0
}

func loadManifestFile(path string, m *novelty.CandidateManifest) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := novelty.Decode(raw, m); err != nil {
		return err
	}
	return m.Validate()
}

func resolveCandidateInput(fs *flag.FlagSet, o *noveltyCheckOpts) error {
	if err := rejectTrailingFlags(fs.Args()); err != nil {
		return err
	}
	if o.cand.ProblemID == "" {
		o.cand.ProblemID = strings.Join(fs.Args(), " ")
	} else if fs.NArg() != 0 {
		return errors.New("unexpected positional claim")
	}
	if o.recheck == "" && o.manifest == "" {
		return nil
	}
	if o.cand.ProblemID != "" || (o.manifest != "" && o.recheck != "") {
		return errors.New("use one candidate input")
	}
	if o.recheck != "" {
		b, err := novelty.LoadBundle(o.recheck)
		if err != nil {
			return errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
		}
		o.m = b.Manifest
	} else if err := loadManifestFile(o.manifest, &o.m); err != nil {
		return err
	}
	o.cand.ProblemID = o.m.ProblemID
	o.track = o.m.Track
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

func checkHardlinkAgainstTree(outputPath, inAbs string) error {
	outInfo, err := os.Stat(outputPath)
	if err != nil {
		return nil
	}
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
	return linkErr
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
	return checkHardlinkAgainstTree(outputPath, inAbs)
}

func isNegativeNumberToken(val string) bool {
	if strings.HasPrefix(val, "--") || len(val) <= 1 {
		return false
	}
	return (val[1] >= '0' && val[1] <= '9') || val[1] == '.'
}

func looksLikeFlagToken(name, val string) bool {
	if !strings.HasPrefix(val, "-") || val == "-" {
		return false
	}
	if name == "bound" && isNegativeNumberToken(val) {
		return false
	}
	return true
}

func checkFlagArg(fs *flag.FlagSet, args []string, idx int) (int, error) {
	type boolFlag interface{ IsBoolFlag() bool }
	raw := strings.TrimPrefix(strings.TrimPrefix(args[idx], "-"), "-")
	name, val, hasEq := strings.Cut(raw, "=")
	f := fs.Lookup(name)
	if f == nil {
		return idx, nil
	}
	if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
		return idx, nil
	}
	if hasEq {
		if looksLikeFlagToken(name, val) {
			return idx, fmt.Errorf("option --%s value %q looks like a flag", name, val)
		}
		return idx, nil
	}
	if idx+1 < len(args) {
		if looksLikeFlagToken(name, args[idx+1]) {
			return idx, fmt.Errorf("option --%s value %q looks like a missing flag argument", name, args[idx+1])
		}
		return idx + 1, nil
	}
	return idx, nil
}

func validateFlagArgs(fs *flag.FlagSet, args []string) error {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || !strings.HasPrefix(a, "-") || a == "-" {
			return nil
		}
		next, err := checkFlagArg(fs, args, i)
		if err != nil {
			return err
		}
		i = next
	}
	return nil
}
