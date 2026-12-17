//go:build host_lean

package v5

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"autoresearcher/internal/v5/oracle"
	"autoresearcher/internal/v5/review"
)

// Run the production CLI interpreter and real kernel on a disposable checkout.
// Only the external service and owner signatures are simulated. The checked-in
// example remains author-conflicted and carries no claim of scientific novelty.
func TestControllerRelease(t *testing.T) {
	repo, state, sha := offlineFixture(t)
	work := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(work, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	marshal := func(value any) []byte {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	policy := map[string]any{"schema_version": 1}
	private := make(map[string]ed25519.PrivateKey)
	for _, role := range []string{"l1", "google", "openai", "anthropic", "owner"} {
		public, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		private[role], policy[role] = key, public
	}
	private["defense"], private["attestation"] = private["owner"], private["owner"]
	policyBytes := append(marshal(policy), '\n')
	policyFile := write("policy.json", policyBytes)
	sign := func(role string, payload any) []byte {
		data := marshal(payload)
		msg := append([]byte("autoresearcher/v5/review/v1\x00"+role+"\x00"), data...)
		return marshal(review.Receipt{Role: role, Payload: data, Signature: ed25519.Sign(private[role], msg)})
	}
	data, err := os.ReadFile(filepath.Join(repo, "examples/v5/budget.json"))
	if err != nil {
		t.Fatal(err)
	}
	var demo problem
	if err := oracle.Decode(data, &demo); err != nil {
		t.Fatal(err)
	}
	demo.Authors = []string{"human"}
	var pin, head string
	var now time.Time
	clock := func() time.Time { return now }
	run := func(action, want string, flags ...string) Result {
		t.Helper()
		args := []string{action, "--state", state}
		if head != "" {
			args = append(args, "--head", head)
		}
		if action != "freeze" {
			args = append(args, "--pin", pin, "--id", "release")
		}
		args = append(args, flags...)
		var result Result
		var err error
		if action == "gate" || action == "review" {
			result, err = executeFixture(t.Context(), args, clock, sha)
		} else {
			result, err = executeFixture(t.Context(), args, time.Now, sha)
		}
		reject := want == "REVIEW_REJECTED"
		if (err != nil) != reject || result.Status != want || result.PublicationEligible != (want == "ATTESTED") ||
			reject && result.HeadSHA256 != head || action == "review" && result.Decision != nil && result.Decision.PublicationEligible {
			t.Fatalf("%s, expected %s, got %+v %v", action, want, result, err)
		}
		pin, head = result.PinSHA256, result.HeadSHA256
		return result
	}
	send := func(raw []byte, want string) *review.Decision {
		t.Helper()
		r := run("review", "RECORDED", "--receipt", write("review.json", raw))
		if r.Decision == nil || r.Decision.Status != want {
			t.Fatalf("wanted %s, got %+v", want, r.Decision)
		}
		return r.Decision
	}
	reject := func(raw []byte) {
		t.Helper()
		run("review", "REVIEW_REJECTED", "--receipt", write("review.json", raw))
	}
	hash := func(id string) string { return oracle.SHA([]byte(id)) }
	var oldL1 []byte
	fork, forkHead := filepath.Join(work, "before-run"), ""
	for _, veto := range []bool{false, true} {
		var extra []string
		if veto {
			demo.Scope += " Revision for the veto regression."
			extra = []string{"--parent", pin, "--reason", "Recheck after a scope revision"}
		}
		args := []string{"--spec", write("problem.json", marshal(demo)), "--sha", sha, "--policy", policyFile}
		frozenResult := run("freeze", "FROZEN", append(args, extra...)...)
		const budgetType = "∀ (x0 x1 x2 x3 : Nat), x0 ≤ x2 → x1 ≤ x3 → 2 * x0 + x1 ≤ 2 * x2 + x3"
		if frozenResult.OraclePin == nil || frozenResult.OraclePin.Type != budgetType ||
			frozenResult.Priority == nil || frozenResult.Priority.Verdict != "OFFLINE_ONLY" {
			t.Fatalf("unexpected budget regression: %+v", frozenResult)
		}
		if !veto {
			substitution, err := executeFixture(t.Context(), []string{"run", "--state", state, "--head", head, "--pin", pin,
				"--id", "substitution", "--candidate", filepath.Join(repo, "examples/v5/substitution.json")}, time.Now, sha)
			if err != nil || substitution.Status != "HOLD_INVALID_PROPOSAL" || substitution.Evidence != nil {
				t.Fatalf("substituted statement: %+v %v", substitution, err)
			}
			head = substitution.HeadSHA256
			// Preserve the exact same freeze and calibration before the first
			// successful attempt. A new run must not inherit its predecessor's
			// reviews even if it derives identical proof bytes.
			if err := os.Mkdir(fork, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(fork, os.DirFS(state)); err != nil {
				t.Fatal(err)
			}
			forkHead = head
		}
		if done := run("run", "EVIDENCED"); done.Attack == nil || done.Attack.Cases != 1296 {
			t.Fatalf("incomplete budget grid: %+v", done)
		}
		replayed := run("replay", "REPLAYED")
		s := replayed.Subject
		if s == nil || s.Kind != "PROVED" || s.Commit != sha || s.PinSHA256 != pin || s.CandidateSHA256 == "" || s.ReplayedAt == "" {
			t.Fatalf("invalid subject: %+v", s)
		}
		// Advance only the verified receipt clock, without waiting two hours
		// for the simulated reviews and owner defense.
		now = time.Now().UTC().Add(2 * time.Hour)
		if veto {
			if !slices.Equal(s.Authors, []string{"deterministic", "human"}) {
				t.Fatal("L1 ancestry lost on revision", s.Authors)
			}
			reject(oldL1)
		}
		stamp := func(minutes int) string {
			return now.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339Nano)
		}
		bind := func(parent string, minute int) review.Binding {
			return review.Binding{SchemaVersion: 1, Subject: *s, ParentSHA256: parent,
				ManuscriptSHA256: hash("manuscript" + pin), IssuedAt: stamp(minute), ExpiresAt: stamp(60)}
		}
		check := func(id string) review.Check {
			return review.Check{CheckedAt: stamp(-120), ReportSHA256: hash(id), Verified: true}
		}
		l1 := review.L1{
			Binding: bind(oracle.SHA(policyBytes), -90), Authors: []string{"deterministic", "human"},
			ProvenanceSHA256: hash("transitive"), ProvenanceVerified: true, BlindBundleSHA256: hash("blind" + pin),
			ChecksSHA256: hash("controls" + pin), Independent: true, CleanReplay: true, ControlsPassed: true,
			NoStubs: true, ObligationsMet: true, Novelty: check("novelty"),
		}
		oldL1 = sign("l1", l1)
		if !veto {
			primary, checkpoint := state, head
			state, head = fork, forkHead
			run("run", "EVIDENCED")
			duplicate := run("replay", "REPLAYED")
			if duplicate.Subject == nil || duplicate.Subject.PinSHA256 != s.PinSHA256 ||
				duplicate.Subject.CandidateSHA256 != s.CandidateSHA256 || duplicate.Subject.EvidenceSHA256 == s.EvidenceSHA256 {
				t.Fatalf("run identity missing: %+v and %+v", s, duplicate.Subject)
			}
			reject(oldL1)
			state, head = primary, checkpoint
		}
		first := send(oldL1, "HOLD_PANEL")
		reject(oldL1)
		var decision *review.Decision
		for i, role := range []string{"google", "anthropic", "openai"} {
			report := review.Report{
				Verdict: "ACCEPT", PriorArt: "Regression control v1", PDFSHA256: hash("control"), PhysicalPage: 1,
				Critique: []string{
					"With the second purchase limit at zero, spending the entire first allowance attains the bound exactly. Lowering its coefficient from two to one therefore fails. Both limits can bind simultaneously, so there is no uniform additive saving either.",
					"I tested a positive second purchase with both limits at zero. The first constraint holds, but the second bars that purchase. Dropping the second constraint would produce a valid counterexample, so this premise is necessary even at the boundary.",
					"The first allowance can exceed the second. This rules out a direct chain through both limits. Doubling the first inequality and adding the second preserves the direction, even at a feasible point where the first purchase exceeds the second allowance.",
				}[i],
				Attack: review.Attack{
					Objection:      []string{"Can the first limit's coefficient be reduced?", "Can the second constraint be omitted?", "Must the first limit be smaller?"}[i],
					InstanceOrGap:  []string{"(1,0,1,0)", "(0,1,0,0)", "(2,1,2,1)"}[i],
					Observation:    []string{"The weighted cost equals two.", "The second purchase exceeds its zero limit.", "Both sides equal five even though x2 exceeds x3."}[i],
					EvidenceSHA256: hash(role + pin), Disposition: "RESOLVED",
				},
				ReviewerObjection: "Does the result require both limits?", ChangeCondition: "Reconsider if either limit is removed.",
				Correctness: 4, Novelty: 2, Significance: 2, Reproducibility: 2,
			}
			packet := func() []byte {
				response := marshal(report)
				return sign(role, review.Vote{
					Binding: bind(first.ManifestSHA256, -60), Family: role, Seat: []string{"SIAM_EDITOR", "CRITIC", "FORMALIST"}[i],
					Transport: []string{"google", "agy", "codex"}[i], AccountPlan: []string{"Google AI Ultra", "Antigravity Ultra", "Codex Pro"}[i],
					ServedModel: []string{"gemini-4-neon", "claude-opus-5.5", "gpt-6.3-astra"}[i],
					Catalog:     check(role + " catalog"), BlindBundleSHA256: l1.BlindBundleSHA256, RequestSHA256: hash(role + pin + " request"),
					ResponseSHA256: oracle.SHA(response), Report: response, Blind: true, Isolated: true, Independent: true,
					GroundedSearch: true, Retrieval: check(role + " retrieval"),
				})
			}
			want := "HOLD_PANEL"
			if i == 1 && veto {
				report.Verdict, report.PhysicalPage, want = "REJECT", 0, "HOLD_VETO"
			}
			if i == 2 {
				want = "REVIEWED"
				if veto {
					report.Attack.Disposition, want = "COUNTEREXAMPLE", "HOLD_VETO"
				}
			}
			decision = send(packet(), want)
			if i == 1 && veto {
				if !slices.Contains(decision.Reasons, "HOLD_REPORT.anthropic") || !slices.Equal(decision.Vetoes, []string{"anthropic"}) {
					t.Fatal("lost malformed signed rejection", decision)
				}
				report.Verdict, report.PhysicalPage = "ACCEPT", 1
				reject(packet())
			}
			if i == 1 && !veto {
				run("gate", "HOLD_PANEL")
			}
			if i == 2 && veto {
				report.Attack.Disposition = "RESOLVED"
				reject(packet())
			}
		}
		defended, attested := "DEFENDED", "ATTESTED"
		if veto {
			defended, attested = "HOLD_VETO", "HOLD_VETO"
		}
		defense := review.Defense{
			Binding: bind(decision.ManifestSHA256, -10), DurationMinutes: 40, DerivedArgument: true,
			ExplainedControl: true, ReproducedEvidence: true, IdentifiedLimitation: true,
		}
		decision = send(sign("defense", defense), defended)
		send(sign("attestation", review.Attestation{Binding: bind(decision.ManifestSHA256, -1), Attest: true}), attested)
		if !veto {
			noCheckpoint, err := executeFixture(t.Context(), []string{"gate", "--state", state, "--pin", pin, "--id", "release"}, clock, sha)
			if err != nil || noCheckpoint.Status != "HOLD_CHECKPOINT" || noCheckpoint.PublicationEligible ||
				noCheckpoint.Decision == nil || noCheckpoint.Decision.PublicationEligible {
				t.Fatalf("gate without a trusted checkpoint: %+v %v", noCheckpoint, err)
			}
		}
		gate := run("gate", attested)
		if gate.Decision == nil || gate.Decision.PublicationEligible == veto ||
			veto && (!slices.Equal(gate.Decision.Vetoes, []string{"anthropic", "openai"}) ||
				!slices.Contains(gate.Decision.Reasons, "HOLD_REPORT.anthropic")) {
			t.Fatalf("unexpected release gate: %+v", gate.Decision)
		}
	}
}
