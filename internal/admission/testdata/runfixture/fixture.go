// Package runfixture builds an ephemeral, signed offline research run for tests.
package runfixture

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/v6/tracks"
)

//go:embed falsify.py
var Script []byte

const Challenge = "namespace Example\nsection\ndef square : Prop := ∀ x : Nat, (x+1)^2 = x^2+2*x+1\nend\nend Example\n"

type Run struct {
	Dir      string
	SweepKey string
	K        *testkeys.Keys
	P        admission.Problem
	B        novelty.ClearanceBundle
	R        admission.Receipt
}

func Hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (r *Run) Path(rel string) string { return filepath.Join(r.Dir, rel) }

func (r *Run) Put(t testing.TB, rel string, data []byte) {
	t.Helper()
	if err := os.WriteFile(r.Path(rel), data, 0600); err != nil {
		t.Fatal(err)
	}
}

// UntrustedPolicies includes valid policy bytes behind a symlink and inside
// the run. The repository case uses an existing file even on read-only CI.
func (r *Run) UntrustedPolicies(t testing.TB) map[string]string {
	t.Helper()
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(r.K.Config.PolicyPath, link); err != nil {
		t.Fatal(err)
	}
	malformed := filepath.Join(dir, "malformed.json")
	if err := os.WriteFile(malformed, []byte(`{"invalid":`), 0600); err != nil {
		t.Fatal(err)
	}
	inside := r.Path("01_intake/policy.json")
	testkeys.Write(t, inside, r.K.P)
	return map[string]string{
		"missing": filepath.Join(dir, "missing.json"), "symlink": link, "malformed": malformed,
		"in-run": inside, "in-repo": filepath.Join(repo, "pipeline/profiles.json"),
	}
}

func (r *Run) WriteProblem(t testing.TB) {
	t.Helper()
	testkeys.Write(t, r.Path(admission.ProblemPath), r.P)
}

func (r *Run) SignReceipt(t testing.TB) {
	t.Helper()
	r.R.Signature = nil
	r.R.Signature = testkeys.SignDomain(r.K.Priv["sweep"], "autoresearcher/v6/falsify/v1\x00", r.R)
	testkeys.Write(t, r.Path(admission.ReceiptPath), r.R)
}

func (r *Run) Rebind(t testing.TB) {
	t.Helper()
	r.WriteProblem(t)
	r.K.Config.Domain = r.P.DomainProfile
	r.K.Config.ProverFamily = r.P.ProverFamily
	r.B = r.K.Issue(t, novelty.Request{
		Config: r.K.Config, Path: r.Path(admission.ChallengePath), Track: r.P.Track,
		Kind: novelty.Lean, ProblemID: r.P.ProblemID, TargetDecl: r.P.TargetDecl,
		Title: r.P.Title, Statement: r.P.Statement, Params: r.P.CanonicalParams,
	})
	if r.P.ProverFamily == "openai" {
		r.B.Vote.Family, r.B.Vote.ServedModel = "google", "gemini-4-neon"
	}
	r.K.Sign(&r.B)
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	r.R = admission.Receipt{
		SchemaVersion: admission.ReceiptSchema, RunID: r.P.RunID, ProblemID: r.P.ProblemID,
		ChallengeSHA256: r.P.ChallengeSHA256, ScriptSHA256: Hash(Script), SamplePointsSHA256: Hash([]byte("grid")),
		PythonBSHA256: Hash([]byte("trace")), PythonBOSHA256: Hash([]byte("trace")),
		SelfTestRefuted: true, Survived: true, ExactArithmetic: true, CheckedPoints: 10,
		ExecutedAt: time.Now().UTC().Format(time.RFC3339),
	}
	r.SignReceipt(t)
}

func New(t testing.TB) *Run {
	t.Helper()
	r := &Run{Dir: t.TempDir(), K: testkeys.New(t), SweepKey: filepath.Join(t.TempDir(), "sweep.key")}
	for _, stage := range []string{"01_intake", "02_novelty", "03_falsify"} {
		if err := os.Mkdir(r.Path(stage), 0700); err != nil {
			t.Fatal(err)
		}
	}
	r.K.P.ModelFamilyMap["gemini-4-neon"] = "google"
	r.K.P.ModelFamilyMap["gpt-6.3-astra-persistent"] = "openai"
	r.K.Config.ClearancePath = r.Path(admission.ClearancePath)
	testkeys.Write(t, r.K.Config.PolicyPath, r.K.P)
	key := base64.StdEncoding.EncodeToString(r.K.Priv["sweep"])
	if err := os.WriteFile(r.SweepKey, []byte(key+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	criterion := func(score int) admission.Criterion {
		return admission.Criterion{Score: score, Rationale: "Documented in intake", EvidenceRef: admission.ExtractsPath}
	}
	r.P = admission.Problem{
		SchemaVersion: admission.ProblemSchema, RunID: "run-square", ProblemID: "example-square",
		Title: "Square identity", Statement: "Expand the successor square over naturals.",
		Mode: admission.Standard, DomainProfile: "general-math", Track: "track2", ExecutionKind: novelty.Lean,
		ProverFamily: "google", ProverModel: "gemini-4-neon", ReviewerFamily: "openai", RefereeFamily: "anthropic",
		TargetDecl: "Example.square", ChallengeDecl: "Example.square", ChallengeFile: admission.ChallengePath,
		ChallengeSHA256: Hash([]byte(Challenge)), CanonicalParams: map[string]any{"challenge_decl": "Example.square"},
		PublicSearchTerms: []string{"public mathematics"}, TargetVenue: "Example journal",
		BudgetCap:          admission.BudgetCap{MaxWallMinutes: 240, MaxWaves: 8, StallWaves: 2},
		StructuredCriteria: admission.StructuredCriteria{ScientificImpact: criterion(8), MathlibReadiness: criterion(7), PublicationFit: criterion(7), ScoopSafety: criterion(8)},
	}
	r.P.StructuredCriteria.ScoopSafety.RiskLevel = "low"
	r.Put(t, admission.ChallengePath, []byte(Challenge))
	r.Put(t, admission.ExtractsPath, []byte("Source: elementary binomial expansion."))
	r.Put(t, admission.ScriptPath, Script)
	r.Rebind(t)
	return r
}
