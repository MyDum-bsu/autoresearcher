package novelty

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type LimitedBuffer struct {
	b        bytes.Buffer
	Overflow bool
}

func (w *LimitedBuffer) Write(p []byte) (int, error) {
	if len(p) > wireLimit-w.b.Len() {
		w.Overflow = true
		return 0, errors.New("output exceeds 2 MiB")
	}
	return w.b.Write(p)
}
func (w *LimitedBuffer) String() string { return w.b.String() }
func ProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
}
func RunCommand(ctx context.Context, dir, bin string, args []string, input []byte, verifyArgs []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	// Python locates its virtual environment via argv[0], not just execve's path.
	cmd.Args[0] = cmd.Path
	ProcessGroup(cmd)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "LC_ALL=C.UTF-8", "LAKE_NO_CACHE=true", "PYTHONNOUSERSITE=1", "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1"}
	elan := os.Getenv("ELAN_HOME")
	if elan == "" {
		if home, err := os.UserHomeDir(); err == nil {
			elan = filepath.Join(home, ".elan")
		}
	}
	cmd.Env = append(cmd.Env, "ELAN_HOME="+elan)
	if len(verifyArgs) > 0 {
		b, err := Canonical(verifyArgs)
		if err != nil {
			return nil, err
		}
		cmd.Env = append(cmd.Env, "AR_V6_VERIFY_ARGS="+string(b))
	}
	var stdout, stderr LimitedBuffer
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if stderr.Overflow || stdout.Overflow {
		return nil, errors.New("runner output exceeds limit")
	}
	return stdout.b.Bytes(), err
}

type SigningConfig struct {
	SweepKey, RedTeamKey, Family, Runner, ProverFamily string
	TTLHours                                           int
	PrivateBindingPath                                 string
	PrivateBinding                                     *PrivateChallengeBinding
	PrivateBindingSignature                            []byte
}

func resolvePrivateBinding(c SigningConfig) (*PrivateChallengeBinding, []byte, error) {
	if c.PrivateBindingPath != "" {
		if c.PrivateBinding != nil || len(c.PrivateBindingSignature) != 0 {
			return nil, nil, errors.New("ambiguous private challenge binding input")
		}
		raw, err := readFile(c.PrivateBindingPath, 1<<20, false, false)
		if err != nil {
			return nil, nil, err
		}
		var env PrivateChallengeBindingEnvelope
		if err := Decode(raw, &env); err != nil {
			return nil, nil, errors.New("invalid private challenge binding envelope")
		}
		b := env.Binding
		b.PublicSearchTerms = slices.Clone(b.PublicSearchTerms)
		return &b, bytes.Clone(env.Signature), nil
	}
	if c.PrivateBinding == nil {
		return nil, bytes.Clone(c.PrivateBindingSignature), nil
	}
	b := *c.PrivateBinding
	b.PublicSearchTerms = slices.Clone(b.PublicSearchTerms)
	return &b, bytes.Clone(c.PrivateBindingSignature), nil
}

func signingKey(path string, pub []byte) (ed25519.PrivateKey, error) {
	fail := errors.New("untrusted signing key")
	if !external(path) {
		return nil, fail
	}
	b, err := readFile(path, 512, true, true)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(key) != ed25519.PrivateKeySize || !bytes.Equal(ed25519.NewKeyFromSeed(key[:32]), key) || !bytes.Equal(pub, key[32:]) {
		return nil, fail
	}
	return key, nil
}

// RunSweep never accepts a precomputed report. Both signing keys are checked
// against owner configuration; neither is passed to the model process.
func RunSweep(ctx context.Context, s *Sweeper, m CandidateManifest, p Policy, c SigningConfig) (ClearanceBundle, Report, error) {
	var b ClearanceBundle
	if err := p.validate(); err != nil {
		return b, Report{State: Incomplete, Reason: err.Error()}, err
	}
	if c.Runner != "" && !p.allowsRedTeam(c.Family) {
		err := errors.New("red-team family not allowed by policy")
		return b, Report{State: Incomplete, Reason: err.Error()}, err
	}
	if err := m.Validate(); err != nil {
		return b, Report{State: Incomplete, Reason: err.Error()}, err
	}
	binding, bindingSig, err := resolvePrivateBinding(c)
	if err != nil {
		return b, Report{State: Incomplete, Reason: err.Error()}, err
	}
	if err := verifyPrivateBinding(binding, bindingSig, m, p); err != nil {
		return b, Report{State: Incomplete, Reason: err.Error()}, err
	}
	var challengeBytes []byte
	if m.ExecutionKind == Lean {
		if s.ChallengePath == "" {
			err := errors.New("missing Challenge.lean")
			return b, Report{State: Incomplete, Reason: err.Error()}, err
		}
		snap, serr := ResolveTargetSnapshot(s.ChallengePath, Lean)
		if serr != nil || snap.Digest() != m.ChallengeSHA256 {
			err := errors.New("invalid or mismatched Challenge.lean")
			return b, Report{State: Incomplete, Reason: err.Error()}, err
		}
		challengeBytes = bytes.Clone(snap.data)
	}
	rep, keys := s.sweep(ctx, m, p)
	if !complete(rep.State) || s.Offline {
		return b, rep, errors.New("sweep not eligible for review")
	}
	manifest, err := Canonical(m)
	if err != nil || keys.contains(string(manifest)) || p.AllowPrivate && keys.contains(string(challengeBytes)) {
		return b, rep, errWire
	}
	key, err := signingKey(c.SweepKey, p.SweepPub)
	if err != nil {
		return b, rep, err
	}
	ttl := c.TTLHours
	if ttl == 0 {
		ttl = p.MaxTTLHours
	}
	if ttl < 1 || ttl > p.MaxTTLHours {
		return b, rep, errors.New("invalid TTL")
	}
	sources := rep.Sources[:len(RequiredSources(m, p))]
	b.Manifest = m
	b.PrivateBinding = binding
	b.PrivateBindingSignature = bindingSig
	b.Sweep = SweepReceipt{2, m.Digest(), p.Digest(), time.Now().UTC().Format(time.RFC3339), ttl, rep.Local.Verdict, rep.State, sources, digest("", sources)}
	raw, err := Canonical(b.Sweep)
	if err != nil {
		return b, rep, err
	}
	b.SweepSignature = ed25519.Sign(key, append([]byte(sweepDomain), raw...))
	if c.Runner == "" {
		return b, rep, nil
	}
	if c.Family == c.ProverFamily || p.RedTeamPubs[c.ProverFamily] == nil {
		return b, rep, errors.New("non-independent transport")
	}
	key, err = signingKey(c.RedTeamKey, p.RedTeamPubs[c.Family])
	if err != nil {
		return b, rep, err
	}
	st, err := os.Lstat(c.Runner)
	if err != nil || !filepath.IsAbs(c.Runner) || !external(c.Runner) || !st.Mode().IsRegular() || st.Mode().Perm()&022 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return b, rep, errors.New("untrusted red-team transport")
	}
	var evidence []Evidence
	for _, r := range sources {
		evidence = append(evidence, r.Evidence...)
	}
	request := map[string]any{"public_search_terms": searchTerms(m), "evidence": evidence}
	if p.AllowPrivate {
		request["statement"] = m.Statement
		if m.ExecutionKind == Lean {
			request["challenge_lean"] = string(challengeBytes)
		}
	}
	input, err := Canonical(request)
	if err != nil {
		return b, rep, err
	}
	// The owner-installed transport, not the model, supplies served_model.
	output, err := RunCommand(ctx, filepath.Dir(c.Runner), c.Runner, nil, input, nil)
	if err != nil {
		return b, rep, errors.New("red-team transport failed")
	}
	var result struct {
		Model   string   `json:"served_model"`
		Verdict string   `json:"verdict"`
		Summary string   `json:"summary"`
		URLs    []string `json:"killed_by_urls"`
	}
	if Decode(output, &result) != nil || p.ModelToFamily(result.Model) != c.Family || result.Summary == "" || result.Verdict != "NO_PRIOR_ART_FOUND" && result.Verdict != "PRIOR_ART_FOUND" && result.Verdict != "INCONCLUSIVE" {
		return b, rep, errors.New("invalid transport response")
	}
	if keys.contains(result.Model) || keys.contains(result.Summary) || slices.ContainsFunc(result.URLs, keys.contains) {
		return b, rep, errWire
	}
	b.Vote = RedTeamVote{2, m.Digest(), p.Digest(), sha(raw), b.Sweep.EvidenceSHA256, sha(input), sha(output), c.Family, result.Model, time.Now().UTC().Format(time.RFC3339), result.Verdict, result.Summary, result.URLs}
	payload, err := Canonical(b.Vote)
	if err != nil {
		return b, rep, err
	}
	b.VoteSignature = ed25519.Sign(key, append([]byte(voteDomain), payload...))
	return b, rep, VerifyClearance(b, p, c.ProverFamily, time.Now())
}
func Recheck(ctx context.Context, s *Sweeper, b ClearanceBundle, p Policy, prover string) (Report, error) {
	fail := errors.New("RECHECK_REQUIRES_NEW_REDTEAM")
	if VerifyClearance(b, p, prover, time.Now()) != nil {
		return Report{}, fail
	}
	r := s.Sweep(ctx, b.Manifest, p)
	if !complete(r.State) || r.State != b.Sweep.Layer2State || digest("", r.Sources[:len(b.Sweep.Sources)]) != b.Sweep.EvidenceSHA256 || VerifyClearance(b, p, prover, time.Now()) != nil {
		return r, fail
	}
	return r, nil
}
