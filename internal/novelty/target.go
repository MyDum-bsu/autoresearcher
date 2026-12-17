package novelty

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrMissingTarget = errors.New("BLOCKED_MISSING_TARGET")
var placeholder = regexp.MustCompile(`\btheorem\s+target_\w+\s*\(\s*Claim\s*:\s*Prop\s*\)\s*:\s*Claim\b`)
var theorem = regexp.MustCompile(`(?m)^\s*(?:theorem|lemma)\s+([A-Za-z_][A-Za-z0-9_.']*)\b`)

// TargetSnapshot intentionally exports neither the buffer nor a mutable view.
type TargetSnapshot struct {
	path, kind, hash string
	data             []byte
}

func ResolveTargetSnapshot(path, kind string) (*TargetSnapshot, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, ErrMissingTarget
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || abs != real || kind != Lean && kind != Evolution {
		return nil, ErrMissingTarget
	}
	raw, err := readFile(abs, 32<<20, false, false)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 || kind == Lean && placeholder.Match(raw) {
		return nil, ErrMissingTarget
	}
	return &TargetSnapshot{abs, kind, sha(raw), raw}, nil
}
func (s *TargetSnapshot) Digest() string { return s.hash }
func (s *TargetSnapshot) Declaration() string {
	match := theorem.FindSubmatch(s.data)
	if match == nil {
		return ""
	}
	return string(match[1])
}

type Config struct {
	PolicyPath, ClearancePath, ProverFamily, Domain, ArchiveManifest string
	ReplayArchive, Offline                                           bool
}

func (c *Config) Flags(fs *flag.FlagSet, verify bool) {
	fs.StringVar(&c.PolicyPath, "clearance-policy", "", "trusted policy outside workspace")
	fs.StringVar(&c.ClearancePath, "clearance", "", "signed bundle (loop: file or directory)")
	fs.StringVar(&c.ProverFamily, "prover-family", "", "trusted prover family")
	fs.StringVar(&c.Domain, "domain", "", "domain profile (required for track0)")
	fs.BoolVar(&c.Offline, "offline", false, "disable network and compute")
	if verify {
		fs.BoolVar(&c.ReplayArchive, "replay-archive", false, "authenticated verification replay only")
		fs.StringVar(&c.ArchiveManifest, "archive-manifest", "", "owner-signed or policy-pinned archive")
	}
}

// CredentialFlags are local to registry clients, never forwarded to verifiers.
func (s *Sweeper) CredentialFlags(fs *flag.FlagSet) {
	fs.StringVar(&s.CredentialsEnv, "credentials-env", "", "external 0600 registry credentials file")
	fs.StringVar(&s.OpenAlexKeyFile, "openalex-key-file", "", "external 0600 OpenAlex key file")
	fs.StringVar(&s.GitHubTokenFile, "github-token-file", "", "external 0600 read-only GitHub token file")
	fs.StringVar(&s.S2KeyFile, "s2-key-file", "", "external 0600 Semantic Scholar key file")
	fs.StringVar(&s.AlphaTokenFile, "alphaxiv-token-file", "", "external 0600 alphaXiv token file")
}

// Forward only paths and execution configuration, never material from keys.
func (c Config) VerifyArgs(track, id string) []string {
	args := []string{"--domain", c.Domain, "--track", track, "--problem-id", id, "--prover-family", c.ProverFamily}
	for _, opt := range []struct{ flag, path string }{
		{"--clearance-policy", c.PolicyPath},
		{"--clearance", c.ClearancePath},
		{"--archive-manifest", c.ArchiveManifest},
	} {
		if opt.path != "" {
			if abs, err := filepath.Abs(opt.path); err == nil {
				args = append(args, opt.flag, abs)
			}
		}
	}
	if c.ReplayArchive {
		args = append(args, "--replay-archive")
	}
	if c.Offline {
		args = append(args, "--offline")
	}
	return args
}

type Request struct {
	Config                              Config
	Track, ProblemID, Title, Statement  string
	Path, Kind, TargetDecl, EvaluatorID string
	Params                              map[string]any
	Snapshot                            *TargetSnapshot
	VerifyOnly                          bool
}
type Authorized struct {
	snapshot *TargetSnapshot
	archive  bool
}

func (a Authorized) Archive() bool             { return a.archive }
func (a Authorized) Snapshot() *TargetSnapshot { return a.snapshot }
func (a Authorized) Bytes() []byte             { return bytes.Clone(a.snapshot.data) }
func (a Authorized) MaterializeImmutableTarget(parent string) (string, error) {
	if a.snapshot == nil {
		return "", errors.New("no authorized snapshot")
	}
	dir, err := os.MkdirTemp(parent, "ar-v6-target-")
	if err != nil {
		return "", err
	}
	name := "Challenge.lean"
	if a.snapshot.kind == Evolution {
		name = "evaluators.py"
	}
	path := filepath.Join(dir, name)
	if err = os.WriteFile(path, a.snapshot.data, 0400); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return path, nil
}
func LoadBundle(path string) (ClearanceBundle, error) {
	var b ClearanceBundle
	raw, err := readFile(path, 32<<20, false, false)
	if err == nil {
		err = Decode(raw, &b)
	}
	return b, err
}
func RequireClearance(ctx context.Context, r Request) (Authorized, error) {
	var zero Authorized
	c := r.Config
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if c.Offline {
		return zero, errors.New("offline: compute disabled")
	}
	snap := r.Snapshot
	var err error
	if snap == nil {
		snap, err = ResolveTargetSnapshot(r.Path, r.Kind)
		if err != nil {
			return zero, err
		}
	}
	abs, err := filepath.Abs(r.Path)
	if err != nil || snap.path != abs || snap.kind != r.Kind || snap.hash == "" || r.Kind == Lean && !declPattern.MatchString(r.TargetDecl) {
		return zero, ErrMissingTarget
	}
	profile, err := Profile(r.Track, c.Domain)
	if err != nil {
		return zero, err
	}
	p, err := LoadPolicy(c.PolicyPath)
	if err != nil {
		return zero, err
	}
	if c.ReplayArchive {
		if !r.VerifyOnly || r.Kind != Lean || c.ClearancePath != "" || !archiveMember(c.ArchiveManifest, p, snap.hash, r.TargetDecl) {
			return zero, errors.New("unauthenticated or inapplicable archive replay")
		}
		return Authorized{snap, true}, nil
	}
	if c.ArchiveManifest != "" {
		return zero, errors.New("unexpected archive manifest")
	}
	b, err := LoadBundle(c.ClearancePath)
	if err != nil {
		return zero, fmt.Errorf("clearance required: %w", err)
	}
	if err = VerifyClearance(b, p, c.ProverFamily, time.Now()); err != nil {
		return zero, err
	}
	m := b.Manifest
	if c.Domain == "" && (r.Track == "track2" || r.Track == "track5") {
		profile = m.DomainProfile
	}
	if m.Track != r.Track || m.ProblemID != r.ProblemID || m.DomainProfile != profile || m.ExecutionKind != r.Kind || r.Title != "" && r.Title != m.Title || r.Statement != "" && m.Statement != r.Statement {
		return zero, errors.New("candidate or profile mismatch")
	}
	if r.Params == nil {
		r.Params = map[string]any{}
	}
	if digest("", r.Params) != digest("", m.CanonicalParams) || r.Kind == Lean && (m.ChallengeSHA256 != snap.hash || m.TargetDecl != r.TargetDecl) || r.Kind == Evolution && (m.EvaluatorSHA256 != snap.hash || m.EvaluatorID != r.EvaluatorID) {
		return zero, errors.New("target SHA, declaration, evaluator or parameters mismatch")
	}
	if r.Kind == Lean {
		if v, err := Layer1Challenge(m, "", snap.data); err != nil || v.Verdict != Pass {
			return zero, errors.New("challenge blocked by Layer 1 DND")
		}
	}
	if err = ctx.Err(); err != nil {
		return zero, err
	}
	return Authorized{snap, false}, nil
}

type ArchiveEntry struct {
	ChallengeSHA256 string `json:"challenge_sha256"`
	TargetDecl      string `json:"target_decl"`
}
type ArchiveManifest struct {
	SchemaVersion int            `json:"schema_version"`
	Entries       []ArchiveEntry `json:"entries"`
}
type ArchiveEnvelope struct {
	Manifest  ArchiveManifest `json:"manifest"`
	Signature []byte          `json:"signature"`
}

func archiveMember(path string, p Policy, hash, targetDecl string) bool {
	wantHash := strings.ToLower(hash)
	if !hashPattern.MatchString(wantHash) || !declPattern.MatchString(targetDecl) {
		return false
	}
	raw, err := readFile(path, 8<<20, false, false)
	if err != nil {
		return false
	}
	var a ArchiveEnvelope
	if p.ArchiveManifestSHA256 != "" && sha(raw) == p.ArchiveManifestSHA256 && external(path) {
		if Decode(raw, &a.Manifest) != nil {
			return false
		}
	} else if Decode(raw, &a) != nil || !authentic(p.OwnerPub, archiveDomain, a.Manifest, a.Signature) {
		return false
	}
	if a.Manifest.SchemaVersion != 3 || len(a.Manifest.Entries) == 0 {
		return false
	}
	matched := false
	for _, e := range a.Manifest.Entries {
		if !hashPattern.MatchString(e.ChallengeSHA256) || !declPattern.MatchString(e.TargetDecl) {
			return false
		}
		if e.ChallengeSHA256 == wantHash && e.TargetDecl == targetDecl {
			matched = true
		}
	}
	return matched
}
