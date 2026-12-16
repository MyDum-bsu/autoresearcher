// Package testkeys is imported only by tests. It builds ephemeral authorities,
// never a production switch or static key.
package testkeys

import (
	"autoresearcher/internal/novelty"
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type Keys struct {
	P      novelty.Policy
	Priv   map[string]ed25519.PrivateKey
	Config novelty.Config
}

func Write(t testing.TB, path string, value any) {
	t.Helper()
	b, err := novelty.Canonical(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func New(t testing.TB) *Keys {
	t.Helper()
	dir := t.TempDir()
	k := &Keys{Priv: map[string]ed25519.PrivateKey{}, Config: novelty.Config{PolicyPath: filepath.Join(dir, "policy.json"), ClearancePath: filepath.Join(dir, "clearance.json"), ProverFamily: "google", Domain: "general-math"}}
	pub := func(name string) []byte {
		p, s, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		k.Priv[name] = s
		return p
	}
	k.P = novelty.Policy{SchemaVersion: 2, SweepPub: pub("sweep"), OwnerPub: pub("owner"), RedTeamPubs: map[string][]byte{"google": pub("google"), "openai": pub("openai"), "anthropic": pub("anthropic")}, ModelFamilyMap: map[string]string{"served": "openai"}, MaxTTLHours: 24, Skew: 300}
	Write(t, k.Config.PolicyPath, k.P)
	return k
}
func hash(v any) string { b, _ := novelty.Canonical(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func SignDomain(priv ed25519.PrivateKey, fullDomain string, v any) []byte {
	b, _ := novelty.Canonical(v)
	return ed25519.Sign(priv, append([]byte(fullDomain), b...))
}
func Sign(priv ed25519.PrivateKey, domain string, v any) []byte {
	return SignDomain(priv, "autoresearcher/v6/"+domain+"/v2\x00", v)
}
func SignArchive(priv ed25519.PrivateKey, m novelty.ArchiveManifest) []byte {
	return SignDomain(priv, "autoresearcher/v6/archive-manifest/v3\x00", m)
}
func SignPrivateBinding(priv ed25519.PrivateKey, binding novelty.PrivateChallengeBinding) []byte {
	return SignDomain(priv, "autoresearcher/v6/private-challenge-binding/v1\x00", binding)
}
func (k *Keys) Sign(b *novelty.ClearanceBundle) {
	b.Sweep.EvidenceSHA256 = hash(b.Sweep.Sources)
	b.Vote.EvidenceSHA256 = b.Sweep.EvidenceSHA256
	b.Vote.SweepSHA256 = hash(b.Sweep)
	b.SweepSignature = Sign(k.Priv["sweep"], "novelty-sweep", b.Sweep)
	b.VoteSignature = Sign(k.Priv[b.Vote.Family], "novelty-redteam", b.Vote)
	if !k.P.AllowPrivate && b.Manifest.ExecutionKind == novelty.Lean {
		if b.PrivateBinding == nil {
			b.PrivateBinding = &novelty.PrivateChallengeBinding{
				SchemaVersion:     1,
				ChallengeSHA256:   b.Manifest.ChallengeSHA256,
				TargetDecl:        b.Manifest.TargetDecl,
				PublicSearchTerms: slices.Clone(b.Manifest.PublicSearchTerms),
			}
		}
		b.PrivateBindingSignature = SignPrivateBinding(k.Priv["owner"], *b.PrivateBinding)
	} else {
		b.PrivateBinding = nil
		b.PrivateBindingSignature = nil
	}
}
func (k *Keys) Issue(t testing.TB, r novelty.Request) novelty.ClearanceBundle {
	t.Helper()
	profile, err := novelty.Profile(r.Track, r.Config.Domain)
	if err != nil {
		t.Fatal(err)
	}
	snap := r.Snapshot
	if snap == nil {
		snap, err = novelty.ResolveTargetSnapshot(r.Path, r.Kind)
		if err != nil {
			t.Fatal(err)
		}
	}
	m := novelty.CandidateManifest{SchemaVersion: "ar.candidate.v2", ProblemID: r.ProblemID, Title: r.Title, Statement: r.Statement, DomainProfile: profile, Track: r.Track, ExecutionKind: r.Kind, TargetDecl: r.TargetDecl, EvaluatorID: r.EvaluatorID, CanonicalParams: r.Params, PublicSearchTerms: []string{"public mathematics"}}
	if m.CanonicalParams == nil {
		m.CanonicalParams = map[string]any{}
	}
	if r.Kind == novelty.Lean {
		m.ChallengeSHA256 = snap.Digest()
	} else {
		m.EvaluatorSHA256 = snap.Digest()
	}
	now := time.Now().UTC().Format(time.RFC3339)
	b := novelty.ClearanceBundle{Manifest: m, Sweep: novelty.SweepReceipt{SchemaVersion: 2, ManifestSHA256: m.Digest(), PolicySHA256: k.P.Digest(), CheckedAt: now, TTLHours: 1, Layer1Verdict: novelty.Pass, Layer2State: novelty.NoHits}, Vote: novelty.RedTeamVote{SchemaVersion: 2, ManifestSHA256: m.Digest(), PolicySHA256: k.P.Digest(), CheckedAt: now, Family: "openai", ServedModel: "served", Verdict: "NO_PRIOR_ART_FOUND", Summary: "checked", RequestSHA256: hash("request"), ResponseSHA256: hash("response")}}
	for _, name := range novelty.RequiredSources(m, k.P) {
		sr := novelty.SourceResult{Name: name, Query: "public mathematics", EffectiveStatus: "success", HTTPStatus: 200}
		if strings.HasPrefix(name, "openalex_") {
			zero := 0
			sr.ReportedCount = &zero
			sr.CollectedCount = &zero
		}
		b.Sweep.Sources = append(b.Sweep.Sources, sr)
	}
	k.Sign(&b)
	Write(t, r.Config.ClearancePath, b)
	return b
}
func Lean(t testing.TB, path, target, id string) novelty.Request {
	k := New(t)
	r := novelty.Request{Config: k.Config, Path: path, Kind: novelty.Lean, TargetDecl: target, Track: "track0", ProblemID: id}
	k.Issue(t, r)
	return r
}
func MissingVote(t testing.TB, path string) []string {
	k := New(t)
	r := novelty.Request{Config: k.Config, Path: path, Kind: novelty.Lean, TargetDecl: "target", Track: "track0", ProblemID: "test"}
	b := k.Issue(t, r)
	b.Vote = novelty.RedTeamVote{}
	b.VoteSignature = nil
	Write(t, r.Config.ClearancePath, b)
	return append(k.Config.VerifyArgs(r.Track, r.ProblemID), "--challenge", path, "--target", "target")
}
