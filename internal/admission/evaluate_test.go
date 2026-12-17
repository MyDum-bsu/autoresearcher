package admission_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	a "autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/v6/verifier"
)

func evaluate(t *testing.T, r *runfixture.Run, want string) a.Scorecard {
	t.Helper()
	got, err := a.Evaluate(r.Dir, r.K.Config.PolicyPath)
	if err != nil || got.Verdict != want || got.HardFail != (want == a.Reject) {
		t.Fatalf("want %s, got %+v, err %v", want, got, err)
	}
	if !got.Admitted() && got.WorkerTemplate != "" {
		t.Fatal("worker selected despite failed admission")
	}
	return got
}

func TestSingleManifestPreflight(t *testing.T) {
	t.Parallel()
	for _, decl := range []string{"", "Example.square"} {
		t.Run("challenge="+decl, func(t *testing.T) {
			r := runfixture.New(t)
			if decl == "" {
				r.P.ChallengeDecl = ""
				r.P.CanonicalParams = map[string]any{}
			}
			r.P.ParentDOIs = []string{"10.1134/S0081543825600966"}
			r.P.ExplicitGitHubRepos = []string{"leanprover-community/mathlib4"}
			r.P.PublicSearchTerms = []string{"natural number expansion", "бином"}
			r.WriteProblem(t)
			p, err := a.ValidateIntake(r.Dir, r.K.Config.PolicyPath)
			if err != nil {
				t.Fatal(err)
			}
			m, err := p.ToCandidateManifest()
			if err != nil || m.ParentWorkDOIs[0] != r.P.ParentDOIs[0] || m.ExplicitGitHubRepos[0] != r.P.ExplicitGitHubRepos[0] || m.PublicSearchTerms[1] != "бином" {
				t.Fatalf("manifest: %+v %v", m, err)
			}
			r.B.Manifest = m
			r.B.Sweep.ManifestSHA256, r.B.Vote.ManifestSHA256 = m.Digest(), m.Digest()
			zero := 0
			r.B.Sweep.Sources = append(r.B.Sweep.Sources, novelty.SourceResult{Name: "openalex_citations", Query: "public", EffectiveStatus: "success", HTTPStatus: 200, ReportedCount: &zero, CollectedCount: &zero})
			r.B.PrivateBinding = nil
			r.K.Sign(&r.B)
			testkeys.Write(t, r.K.Config.ClearancePath, r.B)
			card := evaluate(t, r, a.Admitted)
			if card.Sum != 30 || card.WorkerTemplate != "pi-neon-persist" {
				t.Fatal(card)
			}
			opts := verifier.Options{Clearance: r.K.Config, Track: p.Track, ProblemID: p.ProblemID, ChallengePath: r.Path(a.ChallengePath), TargetDecl: p.TargetDecl, ChallengeDecl: decl}
			auth, err := opts.Preflight(t.Context())
			if err != nil || auth.Snapshot().Digest() != p.ChallengeSHA256 {
				t.Fatalf("verifier rejected admission manifest: %v", err)
			}
		})
	}
}

func TestManifestSubstitutions(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	evaluate(t, r, a.Admitted)
	base := r.P
	for name, change := range map[string]func(*a.Problem){
		"problem_id":       func(p *a.Problem) { p.ProblemID = "other-square" },
		"title":            func(p *a.Problem) { p.Title += "!" },
		"statement":        func(p *a.Problem) { p.Statement += "!" },
		"track":            func(p *a.Problem) { p.Track = "track5" },
		"profile":          func(p *a.Problem) { p.DomainProfile = "optimization" },
		"kind":             func(p *a.Problem) { p.ExecutionKind = novelty.Evolution },
		"target":           func(p *a.Problem) { p.TargetDecl = "Another.square" },
		"challenge_sha256": func(p *a.Problem) { p.ChallengeSHA256 = strings.Repeat("0", 64) },
		"params":           func(p *a.Problem) { p.ChallengeDecl = ""; p.CanonicalParams = map[string]any{} },
		"search":           func(p *a.Problem) { p.PublicSearchTerms = []string{"private algebra"} },
		"parent_dois":      func(p *a.Problem) { p.ParentDOIs = []string{"10.1134/S0081543825600966"} },
		"repos":            func(p *a.Problem) { p.ExplicitGitHubRepos = []string{"a/b"} },
		"public":           func(p *a.Problem) { p.PublicBenchmark = true },
	} {
		t.Run(name, func(t *testing.T) {
			r.P = base
			change(&r.P)
			r.WriteProblem(t)
			if evaluate(t, r, a.Reject).NoveltyClearance {
				t.Fatal("changed signed field accepted")
			}
		})
	}
	// Even an authentic bundle cannot add fields outside problem.json.
	r.P = base
	r.WriteProblem(t)
	r.B.Manifest.Bounds = []novelty.Bound{{Direction: "upper", Value: "2"}}
	r.B.Sweep.ManifestSHA256 = r.B.Manifest.Digest()
	r.B.Vote.ManifestSHA256 = r.B.Manifest.Digest()
	r.K.Sign(&r.B)
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	if err := novelty.VerifyClearance(r.B, r.K.P, r.P.ProverFamily, time.Now()); err != nil {
		t.Fatal(err)
	}
	evaluate(t, r, a.Reject)
}

func TestCanonicalParamsClosed(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	for _, tc := range []struct {
		decl   string
		params map[string]any
	}{
		{"Goal", map[string]any{"challenge_decl": "Goal", "extra": 1}},
		{"Goal", map[string]any{"challenge_decl": "Other"}},
		{"Goal", map[string]any{}},
		{"Goal", map[string]any{"challenge_decl": 1}},
		{"", map[string]any{"challenge_decl": ""}},
		{"", map[string]any{"extra": 1}},
		{"", nil},
	} {
		r.P.ChallengeDecl, r.P.CanonicalParams = tc.decl, tc.params
		if _, err := r.P.ToCandidateManifest(); err == nil {
			t.Fatalf("accepted %q %+v", tc.decl, tc.params)
		}
	}
}

func TestSpecIntegrityAndLiveDND(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"sorry":           runfixture.Challenge + "\ntheorem bad : True := by sorry",
		"forbidden":       runfixture.Challenge + "\n#eval 1",
		"comment":         "/- /- ignored -/\n" + runfixture.Challenge + "-/\n",
		"literal":         "def s := \"\n" + runfixture.Challenge + "\"\n",
		"reference":       "#check Example.square\n",
		"prefix":          "theorem Example.square' : True := trivial\n",
		"wrong namespace": "namespace Other\ndef square := True\nend Other\n",
		"blocked DND":     runfixture.Challenge + "\nlemma D1 : True := trivial\n",
	} {
		t.Run(name, func(t *testing.T) {
			r := runfixture.New(t)
			r.Put(t, a.ChallengePath, []byte(src))
			r.P.ChallengeSHA256 = runfixture.Hash([]byte(src))
			r.Rebind(t) // sign even the bad source to isolate the local gates
			card := evaluate(t, r, a.Reject)
			if name == "blocked DND" {
				if !card.SpecIntegrity || card.NoveltyClearance {
					t.Fatal(card)
				}
			} else if card.SpecIntegrity || !card.NoveltyClearance {
				t.Fatal(card)
			}
		})
	}
	r := runfixture.New(t)
	r.Put(t, a.ChallengePath, []byte(runfixture.Challenge+" -- changed"))
	if evaluate(t, r, a.Reject).SpecIntegrity {
		t.Fatal("accepted drift")
	}
	r.Put(t, a.ChallengePath, []byte(runfixture.Challenge))
	r.Put(t, a.ExtractsPath, []byte(" \n"))
	if evaluate(t, r, a.Reject).SpecIntegrity {
		t.Fatal("empty extracts")
	}
}

func TestScoresAndPresets(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	for _, tc := range []struct {
		scores     [4]int
		risk, want string
	}{
		{[4]int{8, 7, 7, 8}, "low", a.Admitted}, {[4]int{8, 7, 6, 8}, "low", a.Hold},
		{[4]int{5, 9, 9, 9}, "low", a.Hold}, {[4]int{6, 9, 9, 6}, "medium", a.Admitted},
		{[4]int{10, 10, 10, 4}, "high", a.Hold}, {[4]int{10, 10, 10, 5}, "medium", a.Hold},
		{[4]int{8, 8, 8, 7}, "medium", a.Admitted}, {[4]int{10, 10, 10, 10}, "low", a.Admitted},
		{[4]int{0, 0, 0, 0}, "high", a.Hold}, {[4]int{8, 8, 8, 7}, "low", a.Reject},
		{[4]int{8, 8, 8, 8}, "medium", a.Reject}, {[4]int{8, 8, 8, 5}, "high", a.Reject},
		{[4]int{8, 8, 8, 9}, "unknown", a.Reject}, {[4]int{11, 9, 9, 9}, "low", a.Reject},
		{[4]int{9, -1, 9, 9}, "low", a.Reject},
	} {
		c := &r.P.StructuredCriteria
		s := tc.scores
		c.ScientificImpact.Score, c.MathlibReadiness.Score, c.PublicationFit.Score, c.ScoopSafety.Score = s[0], s[1], s[2], s[3]
		c.ScoopSafety.RiskLevel = tc.risk
		r.WriteProblem(t)
		card := evaluate(t, r, tc.want)
		if tc.want != a.Reject && card.Sum != s[0]+s[1]+s[2]+s[3] {
			t.Fatal(card)
		}
	}
	r.P.Mode = a.Moonshot
	r.P.BudgetCap = a.BudgetCap{MaxWallMinutes: 90, MaxWaves: 3, StallWaves: 1, RequireBarrierArtifactOnStop: true}
	c := &r.P.StructuredCriteria
	c.ScientificImpact.Score, c.MathlibReadiness.Score, c.PublicationFit.Score, c.ScoopSafety.Score = 8, 0, 0, 0
	c.ScoopSafety.RiskLevel = "high"
	r.WriteProblem(t)
	evaluate(t, r, a.AdmittedMoonshot)
	c.ScientificImpact.Score = 7
	r.WriteProblem(t)
	evaluate(t, r, a.Hold)
	c.ScientificImpact.Score = 8
	for _, cap := range []a.BudgetCap{
		{MaxWallMinutes: 91, MaxWaves: 3, StallWaves: 1, RequireBarrierArtifactOnStop: true},
		{MaxWallMinutes: 90, MaxWaves: 4, StallWaves: 1, RequireBarrierArtifactOnStop: true},
		{MaxWallMinutes: 90, MaxWaves: 3, StallWaves: 2, RequireBarrierArtifactOnStop: true},
		{MaxWallMinutes: 90, MaxWaves: 3, StallWaves: 1},
	} {
		r.P.BudgetCap = cap
		r.WriteProblem(t)
		if evaluate(t, r, a.Hold).BudgetValid {
			t.Fatal("invalid moonshot cap")
		}
		if _, err := a.ValidateIntake(r.Dir, r.K.Config.PolicyPath); err == nil {
			t.Fatal("invalid stage 1 budget")
		}
	}
	for _, cap := range []a.BudgetCap{
		{MaxWallMinutes: 241, MaxWaves: 8, StallWaves: 2}, {MaxWallMinutes: 240, MaxWaves: 9, StallWaves: 2},
		{MaxWallMinutes: 240, MaxWaves: 8, StallWaves: 3}, {MaxWallMinutes: 0, MaxWaves: 1, StallWaves: 1},
		{MaxWallMinutes: 1, MaxWaves: -1, StallWaves: 1}, {MaxWallMinutes: 1, MaxWaves: 1, StallWaves: 0},
	} {
		if cap.Valid(a.Standard) {
			t.Fatalf("invalid standard cap accepted: %+v", cap)
		}
	}
}

func TestFamiliesAndEvidence(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	base := r.P
	for _, field := range []string{"prover", "model", "reviewer", "referee", "unknown", "rationale"} {
		r.P = base
		switch field {
		case "prover":
			r.P.ProverFamily = "openai"
		case "model":
			r.P.ProverModel = "gpt-6.3-astra-persistent"
		case "reviewer":
			r.P.ReviewerFamily = r.P.ProverFamily
		case "referee":
			r.P.RefereeFamily = r.P.ProverFamily
		case "unknown":
			r.P.ReviewerFamily = "other"
		case "rationale":
			r.P.StructuredCriteria.PublicationFit.Rationale = " \t "
		}
		r.WriteProblem(t)
		evaluate(t, r, a.Reject)
	}
	r.P = base
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "evidence"), []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"escape": outside, "file": filepath.Join(outside, "evidence"), "inside": a.ExtractsPath} {
		if err := os.Symlink(path, r.Path(name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"escape/evidence", "file", "inside", "../escape", "missing", "01_intake", a.ScorecardPath, "", r.Path(a.ExtractsPath)} {
		r.P.StructuredCriteria.ScientificImpact.EvidenceRef = ref
		r.WriteProblem(t)
		if evaluate(t, r, a.Reject).CriteriaValid {
			t.Fatalf("accepted evidence: %q", ref)
		}
	}
}

func TestReceiptBinding(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	base := r.R
	for name, mutate := range map[string]func(*a.Receipt){
		"version": func(v *a.Receipt) { v.SchemaVersion = "other" }, "run": func(v *a.Receipt) { v.RunID = "other" },
		"id": func(v *a.Receipt) { v.ProblemID = "other" }, "challenge": func(v *a.Receipt) { v.ChallengeSHA256 = v.ScriptSHA256 },
		"script": func(v *a.Receipt) { v.ScriptSHA256 = v.ChallengeSHA256 }, "grid": func(v *a.Receipt) { v.SamplePointsSHA256 = "" },
		"trace": func(v *a.Receipt) { v.PythonBOSHA256 = v.ScriptSHA256 }, "time": func(v *a.Receipt) { v.ExecutedAt = "invalid" },
		"self test": func(v *a.Receipt) { v.SelfTestRefuted = false }, "survived": func(v *a.Receipt) { v.Survived = false },
		"counterexamples": func(v *a.Receipt) { v.CounterexamplesFound = 1 }, "exact": func(v *a.Receipt) { v.ExactArithmetic = false },
		"points": func(v *a.Receipt) { v.CheckedPoints = 9 },
	} {
		t.Run(name, func(t *testing.T) {
			r.R = base
			mutate(&r.R)
			r.SignReceipt(t)
			if evaluate(t, r, a.Reject).FalsifySignal {
				t.Fatal("accepted bad signed signal")
			}
		})
	}
	r.R = base
	r.R.CheckedPoints++
	testkeys.Write(t, r.Path(a.ReceiptPath), r.R)
	evaluate(t, r, a.Reject)
	r.R = base
	r.SignReceipt(t)
	r.Put(t, a.ScriptPath, []byte("print('substitution')"))
	evaluate(t, r, a.Reject)
}

func TestScorecardReplayAndArchival(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	policy := r.K.Config.PolicyPath
	got, err := a.Admit(r.Dir, policy)
	if err != nil || !got.Admitted() || a.CheckScorecard(r.Dir, got) != nil {
		t.Fatalf("%+v: %v", got, err)
	}
	if _, err := a.LoadProblem(r.Dir); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(2 * time.Hour)
	if card, err := a.EvaluateAt(r.Dir, policy, stale); err != nil || card.Verdict != a.Reject {
		t.Fatal(card, err)
	}
	past := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	r.B.Sweep.CheckedAt, r.B.Vote.CheckedAt = past, past
	r.K.Sign(&r.B)
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	if evaluate(t, r, a.Reject).NoveltyClearance {
		t.Fatal("expired clearance accepted live")
	}
	arch, err := a.EvaluateArchival(r.Dir, policy)
	if err != nil || arch != got || a.CheckScorecard(r.Dir, arch) != nil {
		t.Fatal(arch, err)
	}
	r.B.VoteSignature[0] ^= 1
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	if card, err := a.EvaluateArchival(r.Dir, policy); err != nil || card.Verdict != a.Reject {
		t.Fatal(card, err)
	}
	if err := a.CheckScorecard(r.Dir, got); err != nil {
		t.Fatal("read-only checks wrote scorecard")
	}
	bad := got
	bad.Sum++
	testkeys.Write(t, r.Path(a.ScorecardPath), bad)
	if a.CheckScorecard(r.Dir, got) == nil {
		t.Fatal("forged scorecard accepted")
	}
}

func TestClosedJSONAndRootedOutput(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	for _, path := range []string{a.ProblemPath, a.ClearancePath, a.ReceiptPath} {
		data, err := os.ReadFile(r.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, extra := range []string{`"unknown":true,`, `"schema_version":"fake",`, `"a":1,"a":2,`} {
			r.Put(t, path, bytes.Replace(data, []byte("{"), []byte("{"+extra), 1))
			evaluate(t, r, a.Reject)
		}
		r.Put(t, path, data)
	}
	evaluate(t, r, a.Admitted)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, r.Path(a.ScorecardPath)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Admit(r.Dir, r.K.Config.PolicyPath); err == nil {
		t.Fatal("wrote symlink")
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "untouched" {
		t.Fatal("escaped run root")
	}
}
