package review

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/v5/oracle"
)

func encode(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func digest(text string) string { return oracle.SHA([]byte(text)) }

// These six receipts model independently supplied signatures. Nothing in a
// production binary can mint them or select a simulated transport.
type rehearsal struct {
	now     time.Time
	policy  json.RawMessage
	private map[string]ed25519.PrivateKey
	s       Subject
	l1      L1
	votes   [3]Vote
	reports [3]Report
	d       Defense
	a       Attestation
}

func fixture(t *testing.T) rehearsal {
	f := rehearsal{now: time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC), private: make(map[string]ed25519.PrivateKey)}
	pub := func(role string) []byte {
		key, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		f.private[role] = private
		return key
	}
	f.policy = append(encode(t, Policy{1, pub("l1"), pub("google"), pub("openai"), pub("anthropic"), pub("defense")}), '\n')
	f.private["attestation"] = f.private["defense"]
	stamp := func(offset time.Duration) string { return f.now.Add(offset).Format(time.RFC3339) }
	f.s = Subject{digest("tree")[:40], "PROVED", digest("pin"), digest("statement"), digest("evidence"), digest("candidate"), stamp(-3 * time.Hour), []string{"human"}}
	bind := func(minutes int) Binding {
		return Binding{1, f.s, digest("paper"), "", stamp(time.Duration(minutes) * time.Minute), stamp(time.Hour)}
	}
	check := func(id string) Check { return Check{stamp(-2 * time.Hour), digest(id), true} }
	f.l1 = L1{
		Binding: bind(-90), Authors: []string{"deterministic", "human"}, ProvenanceSHA256: digest("ancestry"),
		ProvenanceVerified: true, BlindBundleSHA256: digest("blind"), ChecksSHA256: digest("checks"),
		Independent: true, CleanReplay: true, ControlsPassed: true, NoStubs: true, ObligationsMet: true, Novelty: check("priority"),
	}
	for i, family := range []string{"google", "openai", "anthropic"} {
		f.votes[i] = Vote{
			Binding: bind(-60 + i), Family: family, Seat: []string{"SIAM_EDITOR", "FORMALIST", "CRITIC"}[i],
			Transport: []string{"agy", "codex", "devin"}[i], AccountPlan: []string{"Antigravity Ultra", "Codex Pro", "Devin Pro"}[i],
			ServedModel: []string{"gemini-4-neon", "gpt-6.3-astra", "claude-opus-5.5"}[i], Catalog: check(family + " catalog"),
			BlindBundleSHA256: f.l1.BlindBundleSHA256, RequestSHA256: digest(family + " request"),
			Blind: true, Isolated: true, Independent: true, GroundedSearch: true, Retrieval: check(family + " retrieval"),
		}
		f.reports[i] = Report{
			Verdict: "ACCEPT", PriorArt: "Test publication v1", PDFSHA256: digest("prior"), PhysicalPage: 2,
			Critique: []string{
				"The nearest result controls the unweighted sum, so I tried applying its bound directly to the weighted total. It fails when the second item vanishes. A factor of two on the budget is needed, and the proposed argument accounts for this factor.",
				"The natural-number hypothesis matters here. I attempted to use a negative second item to fund a larger first item. The resulting witness violates the proposed extension to integers, but none of its assignments belong to the frozen domain.",
				"I removed the relation between quota and budget and replayed the weighted inequality at a zero budget. A single unit of the first item is already a violation of that modified claim. This attack establishes the need for the second premise.",
			}[i],
			Attack: Attack{
				Objection:      []string{"Does the prior suffice directly?", "Can the variables be integers?", "Is the quota premise essential?"}[i],
				InstanceOrGap:  []string{"(1,0,1,1)", "(2,-1,1,1)", "(1,0,1,0)"}[i],
				Observation:    []string{"The factor two is tight.", "The second item is outside the domain.", "The dropped premise fails."}[i],
				EvidenceSHA256: digest(family + " attack"), Disposition: "RESOLVED",
			},
			ReviewerObjection: "Check the tight case.", ChangeCondition: "Reject if the quota can exceed the budget.",
			Correctness: 4, Novelty: 1, Significance: 2, Reproducibility: 1,
		}
	}
	f.d = Defense{bind(-10), 40, true, true, true, true}
	f.a = Attestation{bind(-1), true}
	return f
}

// Compute the manifest independently of the verifier. Sign even negative
// fixture variants, so errors cannot be attributed to a stale signature.
func (f rehearsal) sign(t *testing.T) ([]json.RawMessage, string) {
	const prefix = "autoresearcher/v5/review/v1\x00"
	var receipts []json.RawMessage
	manifest := prefix + "manifest\x00"
	add := func(role string, binding *Binding, parent string, payload any) {
		if binding.ParentSHA256 == "" {
			binding.ParentSHA256 = parent
		}
		data := encode(t, payload)
		message := append([]byte(prefix+role+"\x00"), data...)
		sig := ed25519.Sign(f.private[role], message)
		manifest += oracle.SHA(append(message, sig...))
		receipts = append(receipts, encode(t, Receipt{role, data, sig}))
	}
	add("l1", &f.l1.Binding, oracle.SHA(f.policy), &f.l1)
	first := digest(manifest)
	for i, role := range []string{"google", "openai", "anthropic"} {
		v := &f.votes[i]
		if v.Report == nil {
			v.Report = encode(t, f.reports[i])
		}
		if v.ResponseSHA256 == "" {
			v.ResponseSHA256 = oracle.SHA(v.Report)
		}
		add(role, &v.Binding, first, v)
	}
	add("defense", &f.d.Binding, digest(manifest), &f.d)
	add("attestation", &f.a.Binding, digest(manifest), &f.a)
	return receipts, digest(manifest)
}

func TestSignedStages(t *testing.T) {
	f := fixture(t)
	receipts, final := f.sign(t)
	receipts[1], receipts[3] = receipts[3], receipts[1]
	for n, want := range []string{"HOLD_L1", "HOLD_PANEL", "HOLD_PANEL", "HOLD_PANEL", "REVIEWED", "DEFENDED", "ATTESTED"} {
		got, err := Evaluate(f.now, f.policy, f.s, receipts[:n])
		if err != nil || got.Status != want || got.PublicationEligible != (n == 6) ||
			n == 6 && (got.ManifestSHA256 != final || got.ManuscriptSHA256 != digest("paper")) {
			t.Fatalf("stage %d: %+v %v", n, got, err)
		}
	}
	got, err := Evaluate(f.now, nil, f.s, nil)
	if err != nil || got.Status != "HOLD_POLICY" || got.PublicationEligible {
		t.Fatal(got, err)
	}
	got, err = Evaluate(f.now.Add(time.Hour), f.policy, f.s, receipts)
	if err != nil || got.Status != "HOLD_STALE" || got.PublicationEligible || !slices.Equal(got.Authors, f.l1.Authors) {
		t.Fatal(got, err)
	}
	f.l1.Novelty.CheckedAt = f.now.Add(-24 * time.Hour).Format(time.RFC3339)
	receipts, _ = f.sign(t)
	got, err = Evaluate(f.now, f.policy, f.s, receipts)
	if err != nil || !got.PublicationEligible {
		t.Fatal("24-hour novelty boundary", got, err)
	}
}

func TestSignedHolds(t *testing.T) {
	initial := fixture(t)
	stale := initial.now.Add(-24*time.Hour - time.Nanosecond).Format(time.RFC3339Nano)
	for _, tc := range []struct {
		name, status string
		change       func(*rehearsal)
	}{
		{"expired novelty", "HOLD_NOVELTY", func(f *rehearsal) { f.l1.Novelty.CheckedAt = stale }},
		{"unverified novelty", "HOLD_NOVELTY", func(f *rehearsal) { f.l1.Novelty.Verified = false }},
		{"unknown provenance", "HOLD_INDEPENDENCE", func(f *rehearsal) { f.l1.ProvenanceVerified = false }},
		{"L1 self-review", "HOLD_INDEPENDENCE", func(f *rehearsal) { f.l1.Independent = false }},
		{"omitted parent", "HOLD_INDEPENDENCE", func(f *rehearsal) { f.l1.Authors = []string{"deterministic"} }},
		{"adopted repair", "HOLD_INDEPENDENCE", func(f *rehearsal) { f.l1.Authors = []string{"google", "human"} }},
		{"stub", "HOLD_L1", func(f *rehearsal) { f.l1.NoStubs = false }},
		{"obligation", "HOLD_L1", func(f *rehearsal) { f.l1.ObligationsMet = false }},
		{"control", "HOLD_L1", func(f *rehearsal) { f.l1.ControlsPassed = false }},
		{"replay", "HOLD_L1", func(f *rehearsal) { f.l1.CleanReplay = false }},
		{"model substitution", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[1].ServedModel = f.votes[0].ServedModel }},
		{"account plan", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[1].AccountPlan = "Free" }},
		{"provider alias", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Transport = "proxy" }},
		{"swapped provider", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[2].Transport = "agy" }},
		{"family alias", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Family = "openai" }},
		{"wrong role", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[2].Seat = "AUTHOR" }},
		{"stale catalog", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[1].Catalog.CheckedAt = stale }},
		{"unverified catalog", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Catalog.Verified = false }},
		{"exposed author", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Blind = false }},
		{"shared context", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Isolated = false }},
		{"conflict", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].Independent = false }},
		{"other bundle", "HOLD_TRANSPORT", func(f *rehearsal) { f.votes[0].BlindBundleSHA256 = digest("other") }},
		{"no search", "HOLD_GROUNDING", func(f *rehearsal) { f.votes[0].GroundedSearch = false }},
		{"unsupported citation", "HOLD_GROUNDING", func(f *rehearsal) { f.votes[2].Retrieval.Verified = false }},
		{"short critique", "HOLD_CRITIQUE", func(f *rehearsal) { f.reports[2].Critique = strings.Repeat("Ω", 199) + "  " }},
		{"copied prose", "HOLD_CRITIQUE", func(f *rehearsal) {
			f.reports[2].Critique = strings.ToUpper(strings.ReplaceAll(f.reports[1].Critique, " ", "  "))
		}},
		{"seven", "HOLD_SCORE", func(f *rehearsal) { f.reports[0].Significance = 1 }},
		{"correctness three", "HOLD_SCORE", func(f *rehearsal) { f.reports[1].Correctness, f.reports[1].Novelty = 3, 2 }},
		{"zero novelty", "HOLD_SCORE", func(f *rehearsal) { f.reports[1].Novelty, f.reports[1].Reproducibility = 0, 2 }},
		{"rejection", "HOLD_VETO", func(f *rehearsal) { f.reports[0].Verdict = "REJECT" }},
		{"unresolved", "HOLD_VETO", func(f *rehearsal) { f.reports[2].Attack.Disposition = "BLOCKING" }},
		{"counterexample", "HOLD_VETO", func(f *rehearsal) { f.reports[1].Attack.Disposition = "COUNTEREXAMPLE" }},
		{"too short", "HOLD_DEFENSE", func(f *rehearsal) { f.d.DurationMinutes = 29 }},
		{"impossible time", "HOLD_DEFENSE", func(f *rehearsal) { f.d.DurationMinutes = 60 }},
		{"missing control explanation", "HOLD_DEFENSE", func(f *rehearsal) { f.d.ExplainedControl = false }},
		{"declined attestation", "HOLD_ATTESTATION", func(f *rehearsal) { f.a.Attest = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := initial
			tc.change(&f)
			receipts, _ := f.sign(t)
			got, err := Evaluate(f.now, f.policy, f.s, receipts)
			if err != nil || got.Status != tc.status || got.PublicationEligible ||
				tc.status == "HOLD_VETO" && len(got.Vetoes) != 1 ||
				slices.Contains(got.Authors, "google") && (slices.Contains(got.AcceptedFamilies, "google") || slices.Contains(got.EligibleFamilies, "google")) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestScopeAndPersistentDissent(t *testing.T) {
	for _, kind := range []string{"EXACT_BOUND", "COUNTEREXAMPLE"} {
		f := fixture(t)
		f.s.Kind = kind
		f.l1.Subject, f.d.Subject, f.a.Subject = f.s, f.s, f.s
		for i := range f.votes {
			f.votes[i].Subject = f.s
		}
		raw, _ := f.sign(t)
		got, err := Evaluate(f.now, f.policy, f.s, raw)
		if err != nil || got.PublicationEligible != (kind == "COUNTEREXAMPLE") ||
			kind == "EXACT_BOUND" && got.Status != "HOLD_SCOPE" {
			t.Fatalf("%s: %+v %v", kind, got, err)
		}
	}
	f := fixture(t)
	f.reports[1].Verdict = "REJECT"
	raw, _ := f.sign(t)
	got, err := Evaluate(f.now.Add(2*time.Hour), f.policy, f.s, raw)
	if err != nil || got.Status != "HOLD_STALE" || got.PublicationEligible || !slices.Equal(got.Vetoes, []string{"openai"}) {
		t.Fatal(got, err)
	}
	f.reports[1].Verdict = "ACCEPT"
	retry, _ := f.sign(t)
	if got, err = Evaluate(f.now, f.policy, f.s, append(raw[:3:3], retry[2])); err == nil || got.PublicationEligible {
		t.Fatal("replaced rejection", got, err)
	}
}

func TestSignedDefectsPermanentlyBlockTheRole(t *testing.T) {
	for _, tc := range []struct {
		name, role, reason string
		vetoes             []string
		change             func(*rehearsal)
	}{
		{"author alias", "l1", "HOLD_INDEPENDENCE", nil, func(f *rehearsal) { f.l1.Authors = []string{"provider/openai"} }},
		{"unbound L1 report", "l1", "HOLD_L1", nil, func(f *rehearsal) { f.l1.ChecksSHA256 = "" }},
		{"unbound novelty", "l1", "HOLD_NOVELTY", nil, func(f *rehearsal) { f.l1.Novelty.ReportSHA256 = "" }},
		{"empty attack", "google", "HOLD_REPORT", nil, func(f *rehearsal) { f.reports[0].Attack.InstanceOrGap = " " }},
		{"invalid page", "google", "HOLD_REPORT", nil, func(f *rehearsal) { f.reports[0].PhysicalPage = 0 }},
		{"invalid rubric", "google", "HOLD_REPORT", nil, func(f *rehearsal) { f.reports[0].Correctness = 5 }},
		{"unbound response", "google", "HOLD_TRANSPORT", nil, func(f *rehearsal) { f.votes[0].ResponseSHA256 = digest("fake") }},
		{"unbound retrieval", "google", "HOLD_GROUNDING", nil, func(f *rehearsal) { f.votes[0].Retrieval.ReportSHA256 = "" }},
		{"copied response", "openai", "HOLD_CRITIQUE", nil, func(f *rehearsal) { f.reports[1] = f.reports[0] }},
		{"reformatted response", "openai", "HOLD_CRITIQUE", nil, func(f *rehearsal) {
			var content map[string]json.RawMessage
			if err := json.Unmarshal(encode(t, f.reports[0]), &content); err != nil {
				t.Fatal(err)
			}
			f.votes[1].Report = encode(t, content)
		}},
		{"missing report fields", "google", "HOLD_REPORT", nil, func(f *rehearsal) { f.votes[0].Report = json.RawMessage(`{}`) }},
		{"null report", "google", "HOLD_REPORT", nil, func(f *rehearsal) { f.votes[0].Report = json.RawMessage(`null`) }},
		{"unsupported dissent", "google", "HOLD_REPORT", []string{"google"}, func(f *rehearsal) {
			f.reports[0].Verdict, f.reports[0].PhysicalPage = "REJECT", 0
		}},
		{"partial objection", "google", "HOLD_REPORT", []string{"google"}, func(f *rehearsal) {
			f.votes[0].Report = json.RawMessage(`{"attack":{"disposition":"COUNTEREXAMPLE"}}`)
		}},
		{"unknown report field", "google", "HOLD_REPORT", []string{"google"}, func(f *rehearsal) {
			f.votes[0].Report = json.RawMessage(`{"verdict":"ABSTAIN","score":"unknown"}`)
		}},
		{"ambiguous verdict", "google", "HOLD_REPORT", []string{"google"}, func(f *rehearsal) {
			f.votes[0].Report = json.RawMessage(`{"verdict":"REJECT","verdict":"ACCEPT"}`)
		}},
		{"copied dissent", "openai", "HOLD_CRITIQUE", []string{"google", "openai"}, func(f *rehearsal) {
			f.reports[0].Verdict = "REJECT"
			f.reports[1] = f.reports[0]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t)
			positive, _ := f.sign(t)
			tc.change(&f)
			signed, manifest := f.sign(t)
			got, err := Evaluate(f.now, f.policy, f.s, signed)
			if err != nil || !strings.HasPrefix(got.Status, "HOLD_") || got.PublicationEligible ||
				got.ManifestSHA256 != manifest || !slices.Contains(got.Reasons, tc.reason+"."+tc.role) ||
				slices.Contains(got.AcceptedFamilies, tc.role) || !slices.Equal(got.Vetoes, tc.vetoes) {
				t.Fatal("defective signed evidence was not preserved on hold", got, err)
			}
			idx := slices.Index([]string{"l1", "google", "openai"}, tc.role)
			retry := append(signed[:idx+1:idx+1], positive[idx])
			if got, err := Evaluate(f.now, f.policy, f.s, retry); err == nil || got.PublicationEligible {
				t.Fatal("replaced a scoped signed receipt", got, err)
			}
		})
	}
}

// Sign a changed payload with the same disposable service key. The signature
// remains valid so the receipt reaches the scope and content checks.
func (f rehearsal) amend(t *testing.T, receipt json.RawMessage, edit func(map[string]json.RawMessage)) json.RawMessage {
	t.Helper()
	var r Receipt
	if err := decode(receipt, &r); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(r.Payload, &fields); err != nil {
		t.Fatal(err)
	}
	edit(fields)
	r.Payload = encode(t, fields)
	r.Signature = ed25519.Sign(f.private[r.Role], append([]byte(domain+r.Role+"\x00"), r.Payload...))
	return encode(t, r)
}

func TestMissingSignedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		idx          int
		edit         func(map[string]json.RawMessage)
	}{
		{"partial ancestry", "HOLD_L1", 0, func(m map[string]json.RawMessage) { m["authors"] = json.RawMessage(`["google",null]`) }},
		{"omitted L1 check", "HOLD_L1", 0, func(m map[string]json.RawMessage) { delete(m, "no_stubs") }},
		{"omitted report", "HOLD_REPORT", 1, func(m map[string]json.RawMessage) { delete(m, "report") }},
		{"omitted retrieval", "HOLD_REPORT", 1, func(m map[string]json.RawMessage) { delete(m, "retrieval") }},
		{"incomplete defense", "HOLD_DEFENSE", 4, func(m map[string]json.RawMessage) { delete(m, "derived_argument") }},
		{"incomplete attestation", "HOLD_ATTESTATION", 5, func(m map[string]json.RawMessage) { delete(m, "attest") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t)
			raw, _ := f.sign(t)
			packet := f.amend(t, raw[tc.idx], tc.edit)
			prefix := append(slices.Clone(raw[:tc.idx]), packet)
			got, err := Evaluate(f.now, f.policy, f.s, prefix)
			if err != nil || got.PublicationEligible || got.Status != tc.status || got.ManifestSHA256 == "" ||
				tc.idx == 0 && len(got.EligibleFamilies) != 0 || tc.idx == 1 && len(got.AcceptedFamilies) != 0 {
				t.Fatal("malformed payload lost its hold", got, err)
			}
			if tc.name == "partial ancestry" && !slices.Equal(got.Authors, []string{"google", "human"}) {
				t.Fatal("malformed roster erased a known author", got)
			}
			if got, err = Evaluate(f.now, f.policy, f.s, append(prefix, raw[tc.idx])); err == nil || got.PublicationEligible {
				t.Fatal("replacement was accepted", got, err)
			}
		})
	}
}

func TestAmbiguousOrMissingBindingFailsBeforeRecording(t *testing.T) {
	f := fixture(t)
	raw, _ := f.sign(t)
	for _, key := range []string{"schema_version", "subject", "manuscript_sha256", "parent_sha256", "issued_at", "expires_at"} {
		packet := f.amend(t, raw[1], func(m map[string]json.RawMessage) {
			delete(m, key)
			m["report"] = json.RawMessage(`{"verdict":"REJECT"}`)
		})
		if got, err := Evaluate(f.now, f.policy, f.s, []json.RawMessage{raw[0], packet}); err == nil || got.PublicationEligible {
			t.Fatalf("accepted missing %s: %+v %v", key, got, err)
		}
	}
	var r Receipt
	if err := decode(raw[1], &r); err != nil {
		t.Fatal(err)
	}
	r.Payload = bytes.Replace(r.Payload, []byte(`"schema_version":1`), []byte(`"schema_version":1,"schema_version":1`), 1)
	r.Signature = ed25519.Sign(f.private[r.Role], append([]byte(domain+r.Role+"\x00"), r.Payload...))
	if got, err := Evaluate(f.now, f.policy, f.s, []json.RawMessage{raw[0], encode(t, r)}); err == nil || got.PublicationEligible {
		t.Fatal("ambiguous binding was accepted", got, err)
	}
}

func TestRejectMalformedOrReplayed(t *testing.T) {
	initial := fixture(t)
	for name, change := range map[string]func(*rehearsal){
		"new commit":            func(f *rehearsal) { f.s.Commit = digest("new tree")[:40] },
		"missing candidate":     func(f *rehearsal) { f.s.CandidateSHA256 = "" },
		"receipt before replay": func(f *rehearsal) { f.l1.IssuedAt = f.now.Add(-4 * time.Hour).Format(time.RFC3339) },
		"missing replay":        func(f *rehearsal) { f.s.ReplayedAt = "" },
		"changed evidence":      func(f *rehearsal) { f.votes[1].Subject.EvidenceSHA256 = digest("other") },
		"another candidate":     func(f *rehearsal) { f.d.Subject.CandidateSHA256 = digest("new proof") },
		"stale manifest":        func(f *rehearsal) { f.d.ParentSHA256 = digest("earlier panel") },
		"other manuscript":      func(f *rehearsal) { f.a.ManuscriptSHA256 = digest("other paper") },
		"bad time with malformed report": func(f *rehearsal) {
			f.votes[0].Report = json.RawMessage(`{"verdict":"REJECT"}`)
			f.votes[0].Retrieval.CheckedAt = f.now.Format(time.RFC3339)
		},
		"wrong parent with malformed report": func(f *rehearsal) {
			f.votes[0].Report = json.RawMessage(`{"verdict":"REJECT"}`)
			f.votes[0].ParentSHA256 = digest("wrong L1")
		},
		"time reversal": func(f *rehearsal) { f.votes[0].IssuedAt = f.now.Add(-3 * time.Hour).Format(time.RFC3339) },
		"non-UTC time":  func(f *rehearsal) { f.a.IssuedAt = "2026-12-12T11:59:00+00:00" },
		"future claim":  func(f *rehearsal) { f.l1.Novelty.CheckedAt = f.now.Format(time.RFC3339) },
	} {
		t.Run(name, func(t *testing.T) {
			f := initial
			change(&f)
			receipts, _ := f.sign(t)
			if got, err := Evaluate(f.now, f.policy, f.s, receipts); err == nil || got.PublicationEligible {
				t.Fatal(got, err)
			}
		})
	}
	f := initial
	raw, _ := f.sign(t)
	invalid := func(policy json.RawMessage, packet ...json.RawMessage) {
		t.Helper()
		if got, err := Evaluate(f.now, policy, f.s, packet); err == nil || got.PublicationEligible {
			t.Fatal(got, err)
		}
	}
	invalid(nil, raw[0])
	invalid(bytes.TrimSpace(f.policy), raw[0])
	invalid(f.policy, raw[0], raw[1], raw[1])
	invalid(f.policy, raw[0], raw[4])
	invalid(f.policy, raw[0], raw[1], raw[2], raw[3], raw[5])
	invalid(f.policy, append(raw, raw[5])...)
	invalid(f.policy, bytes.Replace(raw[0], []byte(`"role"`), []byte(`"role":"l1","role"`), 1))
	for _, role := range []string{"google", "defense"} {
		var forged Receipt
		if err := decode(raw[5], &forged); err != nil {
			t.Fatal(err)
		}
		domainRole := role
		if role == "google" {
			domainRole = "attestation"
		}
		forged.Signature = ed25519.Sign(f.private[role], append([]byte(domain+domainRole+"\x00"), forged.Payload...))
		invalid(f.policy, append(slices.Clone(raw[:5]), encode(t, forged))...)
	}
}
