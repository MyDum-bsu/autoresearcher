package novelty_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	n "autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
)

func control(t *testing.T) (*testkeys.Keys, n.Request, n.ClearanceBundle) {
	t.Helper()
	k := testkeys.New(t)
	k.Config.Domain = "optimization"
	path := filepath.Join(t.TempDir(), "Lean.lean")
	if err := os.WriteFile(path, []byte("theorem target : True := trivial\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := n.Request{Config: k.Config, Path: path, ProblemID: "private-id", Track: "track0", TargetDecl: "target", Kind: n.Lean}
	return k, r, k.Issue(t, r)
}
func TestAuthenticatedClearance(t *testing.T) {
	k, r, b := control(t)
	now := time.Now().UTC()
	if err := n.VerifyClearance(b, k.P, "google", now); err != nil {
		t.Fatal(err)
	}
	if _, err := n.RequireClearance(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fake HTTP 200", "modified evidence URL", "family spoof", "expired", "vote before sweep", "vote future", "profile downgrade", "serving model mismatch", "same family", "sweep policy", "vote policy", "missing source", "duplicate source", "bad status", "TTL exceeds policy", "zero TTL", "manifest mismatch", "redteam veto"} {
		t.Run(name, func(t *testing.T) {
			b, err := n.LoadBundle(r.Config.ClearancePath)
			if err != nil {
				t.Fatal(err)
			}
			resign := true
			prover := "google"
			switch name {
			case "fake HTTP 200":
				b.SweepSignature = make([]byte, 64)
				resign = false
			case "modified evidence URL":
				b.Sweep.Layer2State = n.WithHits
				b.Sweep.Sources[0].Evidence = []n.Evidence{{Class: n.Related, Title: "work", URL: "https://openalex.org/W1"}}
				k.Sign(&b)
				if err := n.VerifyClearance(b, k.P, prover, now); err != nil {
					t.Fatal(err)
				}
				b.Sweep.Sources[0].Evidence[0].URL += "2"
				resign = false
			case "family spoof":
				b.Vote.Family = "anthropic"
				resign = false
			case "expired":
				b.Sweep.CheckedAt = now.Add(-2 * time.Hour).Format(time.RFC3339)
			case "vote before sweep":
				b.Vote.CheckedAt = now.Add(-time.Minute).Format(time.RFC3339)
			case "vote future":
				b.Vote.CheckedAt = now.Add(301 * time.Second).Format(time.RFC3339)
			case "profile downgrade":
				b.Manifest.DomainProfile = "general-math"
				resign = false
			case "serving model mismatch":
				b.Vote.Family = "anthropic"
			case "same family":
				prover = "openai"
			case "sweep policy":
				b.Sweep.PolicySHA256 = fmt.Sprintf("%064d", 1)
			case "vote policy":
				b.Vote.PolicySHA256 = fmt.Sprintf("%064d", 1)
			case "missing source":
				b.Sweep.Sources = b.Sweep.Sources[1:]
			case "duplicate source":
				b.Sweep.Sources[1] = b.Sweep.Sources[0]
			case "bad status":
				b.Sweep.Sources[0].EffectiveStatus = "failed"
			case "TTL exceeds policy":
				b.Sweep.TTLHours = 25
			case "zero TTL":
				b.Sweep.TTLHours = 0
			case "manifest mismatch":
				b.Vote.ManifestSHA256 = "wrong"
			case "redteam veto":
				b.Vote.Verdict = "PRIOR_ART_FOUND"
			}
			if resign {
				k.Sign(&b)
			}
			if err := n.VerifyClearance(b, k.P, prover, now); err == nil {
				t.Fatal("accepted", name)
			}
		})
	}
	r.Config.Domain = "general-math"
	if _, err := n.RequireClearance(t.Context(), r); err == nil {
		t.Fatal("accepted weaker domain")
	}
}
func TestSnapshotMutation(t *testing.T) {
	_, r, b := control(t)
	s, err := n.ResolveTargetSnapshot(r.Path, r.Kind)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(r.Path, []byte("theorem target : False := by sorry"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = n.RequireClearance(t.Context(), r); err == nil {
		t.Fatal("mutated input accepted")
	}
	r.Snapshot = s
	a, err := n.RequireClearance(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	path, err := a.MaterializeImmutableTarget(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != b.Manifest.ChallengeSHA256 {
		t.Fatal(err, string(data))
	}
	if err = os.WriteFile(r.Path, []byte("theorem target_abc (Claim : Prop) : Claim := by sorry"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := n.ResolveTargetSnapshot(r.Path, n.Lean); err != n.ErrMissingTarget {
		t.Fatal(err)
	}
}
func TestPolicyAndClosedSchema(t *testing.T) {
	k, r, b := control(t)
	path := r.Config.PolicyPath
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("policy_sha256")) {
		t.Fatal("self-reference")
	}
	expected := fmt.Sprintf("%x", sha256.Sum256(append([]byte("autoresearcher/v6/novelty-policy/v2\x00"), raw...)))
	if expected != k.P.Digest() {
		t.Fatal("policy digest")
	}
	for _, mutation := range []string{`"policy_sha256":"x",`, `"owner_pub":"",`, `"other":false,`} {
		if err := os.WriteFile(path, append([]byte("{"+mutation), raw[1:]...), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := n.LoadPolicy(path); err == nil {
			t.Fatal(mutation)
		}
	}
	for _, key := range [][]byte{k.P.SweepPub, k.P.RedTeamPubs["openai"], make([]byte, 32)} {
		p := k.P
		p.OwnerPub = key
		testkeys.Write(t, path, p)
		if _, err := n.LoadPolicy(path); err == nil {
			t.Fatal("unsafe key")
		}
	}
	testkeys.Write(t, path, k.P)
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := n.LoadPolicy(path); err == nil {
		t.Fatal("writable policy")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if _, err := n.LoadPolicy(path + ".link"); err == nil {
		t.Fatal("symlink")
	}
	wire, _ := n.Canonical(b)
	var altered n.ClearanceBundle
	for _, key := range []string{"reviewer_family", "family"} {
		if err := n.Decode([]byte(strings.Replace(string(wire), `"family":`, `"`+key+`":"google","family":`, 1)), &altered); err == nil {
			t.Fatal(key)
		}
	}
}
func TestArchiveRequiresAuthenticationAndMembership(t *testing.T) {
	k, r, b := control(t)
	r.VerifyOnly = true
	r.Config.ClearancePath = ""
	r.Config.ReplayArchive = true
	r.Config.ArchiveManifest = filepath.Join(t.TempDir(), "archive.json")
	m := n.ArchiveManifest{SchemaVersion: 2, Hashes: []string{b.Manifest.ChallengeSHA256}}
	testkeys.Write(t, r.Config.ArchiveManifest, m)
	check := func(want bool) {
		t.Helper()
		auth, err := n.RequireClearance(t.Context(), r)
		if (err == nil) != want || auth.Archive() != want {
			t.Fatal(err, want)
		}
	}
	check(false)
	raw, _ := os.ReadFile(r.Config.ArchiveManifest)
	p := k.P
	p.ArchiveManifestSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	testkeys.Write(t, r.Config.PolicyPath, p)
	check(true)
	testkeys.Write(t, r.Config.PolicyPath, k.P)
	testkeys.Write(t, r.Config.ArchiveManifest, n.ArchiveEnvelope{Manifest: m, Signature: testkeys.Sign(k.Priv["owner"], "archive-manifest", m)})
	check(true)
	r.VerifyOnly = false
	check(false)
	r.VerifyOnly = true
	m.Hashes[0] = strings.Repeat("0", 64)
	testkeys.Write(t, r.Config.ArchiveManifest, n.ArchiveEnvelope{Manifest: m, Signature: testkeys.Sign(k.Priv["owner"], "archive-manifest", m)})
	check(false)
}
func TestRegistryExtensions(t *testing.T) {
	for _, id := range []string{"D1", "d1.P1", "hyp-o8-1d-sion-zero-gap", "wowii-conj-402"} {
		v, err := n.Layer1(n.CandidateManifest{ProblemID: id}, "")
		if err != nil || v.Verdict != n.Duplicate {
			t.Fatal(id, v, err)
		}
	}
	m := n.CandidateManifest{ProblemID: "fresh", Statement: "distinct-pair compatibility at a cost bound"}
	if v, e := n.Layer1(m, ""); e != nil || v.Verdict != n.Duplicate {
		t.Fatal(v, e)
	}
	m.Statement = ""
	m.ParentWorkDOIs = []string{"10.48550/arxiv.2602.16465"}
	file := filepath.Join(t.TempDir(), "published")
	if err := os.WriteFile(file, []byte(`{"schema_version":"ar.published.v1","entries":[{"id":"10.48550/arxiv.2602.16465","title":"Other","aliases":["paper"],"challenge_sha256s":[]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if v, e := n.Layer1(m, file); e != nil || v.Verdict != n.Pass {
		t.Fatal(v, e)
	}
	m.Title = "Other"
	if v, e := n.Layer1(m, file); e != nil || v.Verdict != n.Duplicate {
		t.Fatal(v, e)
	}
}
