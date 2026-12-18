package paper

import (
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"testing"

	"autoresearcher/internal/novelty"
)

func overrideCase(t *testing.T, contour int, code string, pt float64) (OwnerOverride, OverrideEvidence) {
	t.Helper()
	h := strings.Repeat("e", 64)
	order := []int{0, 1, 2, 3}
	d := PCDecision{SchemaVersion: PCDecisionSchema, RunID: "paper", Round: 2, Outcome: "FATAL_REJECT", Waivable: true, RejectedAtContour: contour, BuildMetaSHA256: h, ExecutedContours: order[:contour+1], UnexecutedContours: order[contour+1:]}
	e := OverrideEvidence{Decision: d, TargetArtifactSHA256: h, AuditReceiptSHA256: h, PaperTeXSHA256: h, PaperPDFSHA256: h,
		Stages1To5Verified: true, IndependenceVerified: true, SignaturesVerified: true, IntegrityVerified: true, DefenseVerified: true, DraftSealed: true, SnapshotSealed: true, EffectivePass: [3]bool{true, true, true}}
	o := OwnerOverride{SchemaVersion: OwnerOverrideSchema, RunID: d.RunID, Round: d.Round, TargetArtifactSHA256: h, AuditReceiptSHA256: h, BuildMetaSHA256: h, PaperTeXSHA256: h, PaperPDFSHA256: h, Rationale: "The measured issue is a style dispute.", SignedAtUTC: "2026-12-17T23:45:00Z"}
	var item any
	id := fmt.Sprintf("C%d-1", contour)
	switch contour {
	case 0:
		id = strings.ReplaceAll(code, "_", "-") + "-1"
		f := Contour0Finding{FindingID: id, Code: Contour0Code(code), OverfullPt: pt, Severity: "FATAL", Location: "p1", Detail: `Overfull \hbox`}
		e.Attempt = Contour0AttemptReceipt{SchemaVersion: Contour0AttemptSchema, RunID: d.RunID, Round: d.Round, Attempt: 3, Status: "WAIVABLE_FATAL", Findings: []Contour0Finding{f}}
		e.Lint = PDFVisualLint{SchemaVersion: PDFVisualLintSchema, PaperTeXSHA256: h, PaperPDFSHA256: h, Findings: []Contour0Finding{f}}
		o.TargetOutcome, item = AdvanceToPC, f
	case 1:
		id = code
		o.TargetOutcome, item = ReadyForArXiv, StatementAuditEntry{FindingID: id, Severity: "FATAL"}
	case 2:
		f := AStarFinding{FindingID: id, Category: code, Severity: "FATAL"}
		e.AStar = AStarAudit{SchemaVersion: AStarAuditSchema, Verdict: "FATAL_REJECT", Findings: []AStarFinding{f}}
		o.TargetOutcome, item = AdvanceToContour3, f
	case 3:
		f := EditorFinding{FindingID: id, Severity: "MAJOR"}
		e.Editor = EditorAudit{SchemaVersion: EditorAuditSchema, Verdict: "REVISE", Findings: []EditorFinding{f}}
		o.TargetOutcome, item = ReadyForArXiv, f
	}
	o.OverriddenFindings = []OverriddenFinding{overrideFinding(t, contour, id, code, item)}
	return o, e
}

func overrideFinding(t *testing.T, contour int, id, code string, item any) OverriddenFinding {
	t.Helper()
	b, err := novelty.Canonical(item)
	if err != nil {
		t.Fatal(err)
	}
	return OverriddenFinding{contour, id, code, fmt.Sprintf("%x", sha256.Sum256(b))}
}

func TestOverrideEligibilityMatrix(t *testing.T) {
	check := func(contour int, code string, pt float64, permitted ...string) {
		t.Helper()
		o, e := overrideCase(t, contour, code, pt)
		for _, outcome := range []string{AdvanceToPC, AdvanceToContour3, ReadyForArXiv, ArchiveOnly, "", "APPROVE"} {
			o.TargetOutcome = outcome
			want := false
			for _, target := range permitted {
				want = want || target == outcome
			}
			if err := CheckOverrideEligibility(o, e); (err == nil) != want {
				t.Errorf("C%d %s (%.4gpt) -> %s: %v", contour, code, pt, outcome, err)
			}
		}
	}
	for _, code := range []string{
		"C0_LATEX_COMPILE_ERROR", "C0_LATEX_UNDEF_REF", "C0_LATEX_UNDEF_CITE", "C0_LATEX_UNDEF_UNKNOWN", "C0_LATEX_MULTIPLY_DEF", "C0_LATEX_MISSING_CHAR", "C0_LATEX_UNSUPPORTED_ENV",
		"C0_CHKTEX_ERROR", "C0_RASTER_TEX", "C0_RASTER_PDF", "C0_MARGIN_OUT_OF_BOUNDS", "C0_TEXT_OVERLAP", "C0_OVERLAP_TEXT", "C0_BIB_INLINE", "C0_BIB_PHANTOM", "C0_BIB_CONFLICT", "C0_BIB_MISMATCH", "C0_TABLE_UNAUTHORIZED_PRODUCER", "C0_TABLE_CHECK_FAIL", "C0_DEFENSE_INVALID", "C0_SECRET_LEAK", "C0_OTHER", "C0_CHKTEX_WARN ", "",
	} {
		check(0, code, 0)
	}
	check(0, "C0_CHKTEX_WARN", 0, AdvanceToPC)
	check(0, "C0_CHKTEX_WARN", 2)
	for _, pt := range []float64{1, 3, 0.001} {
		check(0, "C0_LATEX_OVERFULL_MICRO", pt, AdvanceToPC)
	}
	for _, pt := range []float64{-1, 0, 3.0001} {
		check(0, "C0_LATEX_OVERFULL_MICRO", pt)
	}
	for _, pt := range []float64{0.1, 3, 3.001} {
		check(0, "C0_LATEX_OVERFULL_MAJOR", pt)
	}
	for _, code := range []string{"C1-STMT-lm", "C1-CITE-ref", "C1-other"} {
		check(1, code, 0)
	}
	for _, code := range []string{"math", "scope", "defense", "editorial", "unknown", ""} {
		check(2, code, 0)
	}
	for _, code := range []string{"significance", "novelty", "visual"} {
		check(2, code, 0, ArchiveOnly, AdvanceToContour3)
	}
	check(3, "editorial", 0, ArchiveOnly, ReadyForArXiv)
	check(3, "math", 0)
}

func TestOverrideNonWaivableGates(t *testing.T) {
	for name, mutate := range map[string]func(*OverrideEvidence){
		"stages 1-5":       func(e *OverrideEvidence) { e.Stages1To5Verified = false },
		"three families":   func(e *OverrideEvidence) { e.IndependenceVerified = false },
		"signature":        func(e *OverrideEvidence) { e.SignaturesVerified = false },
		"chain":            func(e *OverrideEvidence) { e.IntegrityVerified = false },
		"DEFENSE_RU":       func(e *OverrideEvidence) { e.DefenseVerified = false },
		"draft":            func(e *OverrideEvidence) { e.DraftSealed = false },
		"snapshot":         func(e *OverrideEvidence) { e.SnapshotSealed = false },
		"veto budget":      func(e *OverrideEvidence) { e.Decision.Waivable = false },
		"invalid contour":  func(e *OverrideEvidence) { e.Decision.RejectedAtContour = 4 },
		"execution gap":    func(e *OverrideEvidence) { e.Decision.ExecutedContours = []int{0, 2, 3} },
		"wrong prior pass": func(e *OverrideEvidence) { e.EffectivePass[2] = false },
		"duplicate":        func(e *OverrideEvidence) { e.Editor.Findings = append(e.Editor.Findings, e.Editor.Findings[0]) },
	} {
		o, e := overrideCase(t, 3, "editorial", 0)
		mutate(&e)
		if CheckOverrideEligibility(o, e) == nil {
			t.Errorf("ignored %s", name)
		}
	}
	for _, mutate := range []func(*OverrideEvidence){
		func(e *OverrideEvidence) { e.Attempt.Attempt = 2 }, func(e *OverrideEvidence) { e.Attempt.Status = "NONWAIVABLE_FATAL" },
		func(e *OverrideEvidence) { e.Lint.MarginViolations = 1 }, func(e *OverrideEvidence) { e.Lint.ChkTeXErrorCount = 1 },
		func(e *OverrideEvidence) { e.Lint.Findings[0].OverfullPt = 1 },
	} {
		o, e := overrideCase(t, 0, "C0_LATEX_OVERFULL_MICRO", 2)
		mutate(&e)
		if CheckOverrideEligibility(o, e) == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	for _, pt := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		o, e := overrideCase(t, 0, "C0_LATEX_OVERFULL_MICRO", 2)
		f := e.Attempt.Findings[0]
		f.OverfullPt = pt
		e.Attempt.Findings[0], e.Lint.Findings[0] = f, f
		// Non-finite floats have no canonical JSON digest. Keep the finding
		// identity, and insist on the range error before hashing or equality.
		o.OverriddenFindings[0] = OverriddenFinding{Contour: 0, FindingID: f.FindingID, FindingCode: string(f.Code)}
		if err := CheckOverrideEligibility(o, e); err == nil || err.Error() != "not a horizontal micro-overflow" {
			t.Errorf("%v: expected micro-overflow range rejection, got %v", pt, err)
		}
	}
	t.Run("mixed secret leak", func(t *testing.T) {
		o, e := overrideCase(t, 0, "C0_LATEX_OVERFULL_MICRO", 2)
		f := Contour0Finding{FindingID: "C0-SECRET-LEAK-2", Code: C0SecretLeak, Severity: "FATAL"}
		e.Attempt.Findings = append(e.Attempt.Findings, f)
		e.Lint.Findings = append(e.Lint.Findings, f)
		o.OverriddenFindings = append(o.OverriddenFindings, overrideFinding(t, 0, f.FindingID, string(f.Code), f))
		if err := CheckOverrideEligibility(o, e); err == nil || err.Error() != `non-waivable contour 0 code "C0_SECRET_LEAK"` {
			t.Fatalf("expected mixed-code rejection, got %v", err)
		}
	})
	o, e := overrideCase(t, 0, "C0_LATEX_OVERFULL_MICRO", 1)
	f := &e.Attempt.Findings[0]
	f.Detail = `Overfull \vbox`
	e.Lint.Findings[0] = *f
	o.OverriddenFindings[0] = overrideFinding(t, 0, f.FindingID, string(f.Code), *f)
	if CheckOverrideEligibility(o, e) == nil {
		t.Error("accepted a vertical overflow")
	}
}

func TestOverrideAStarMajorCoverage(t *testing.T) {
	for _, outcome := range []string{AdvanceToContour3, ArchiveOnly} {
		for _, category := range []string{"math", "scope", "defense", "novelty", "significance", "visual"} {
			t.Run(outcome+"/"+category, func(t *testing.T) {
				o, e := overrideCase(t, 2, "visual", 0)
				o.TargetOutcome = outcome
				f := AStarFinding{FindingID: "C2-2", Category: category, Severity: "MAJOR"}
				e.AStar.Findings = append(e.AStar.Findings, f)
				if CheckOverrideEligibility(o, e) == nil {
					t.Fatal("accepted omitted MAJOR")
				}
				o.OverriddenFindings = append(o.OverriddenFindings, overrideFinding(t, 2, f.FindingID, f.Category, f))
				waivable := category == "novelty" || category == "significance" || category == "visual"
				if err := CheckOverrideEligibility(o, e); (err == nil) != waivable {
					t.Fatalf("fully enumerated MAJOR (waivable=%v): %v", waivable, err)
				}
				e.AStar.Findings[1].Severity = "MINOR"
				o.OverriddenFindings = o.OverriddenFindings[:1]
				if err := CheckOverrideEligibility(o, e); err != nil {
					t.Fatalf("nonblocking MINOR: %v", err)
				}
			})
		}
	}
	o, e := overrideCase(t, 2, "visual", 0)
	f := &e.AStar.Findings[0]
	f.Severity = "MAJOR"
	o.OverriddenFindings[0] = overrideFinding(t, 2, f.FindingID, f.Category, *f)
	if CheckOverrideEligibility(o, e) == nil {
		t.Fatal("accepted a FATAL_REJECT without any FATAL")
	}
}

func TestOverrideEditorAudit(t *testing.T) {
	for _, verdict := range []string{"REVISE", "DOWNGRADE_MODE", "APPROVE", "FATAL_REJECT"} {
		o, e := overrideCase(t, 3, "editorial", 0)
		e.Editor.Verdict = verdict
		if verdict == "DOWNGRADE_MODE" {
			e.Editor.DowngradeTo = ShortBlueprint
		}
		fatal := EditorFinding{FindingID: "C3-2", Severity: "FATAL"}
		minor := EditorFinding{FindingID: "C3-3", Severity: "MINOR"}
		e.Editor.Findings = append(e.Editor.Findings, fatal, minor)
		if CheckOverrideEligibility(o, e) == nil {
			t.Errorf("%s: accepted omitted FATAL", verdict)
		}
		o.OverriddenFindings = append(o.OverriddenFindings, overrideFinding(t, 3, fatal.FindingID, "editorial", fatal))
		want := verdict == "REVISE" || verdict == "DOWNGRADE_MODE"
		if err := CheckOverrideEligibility(o, e); (err == nil) != want {
			t.Errorf("%s: FATAL and MAJOR covered, MINOR omitted: %v", verdict, err)
		}
		o.OverriddenFindings = append(o.OverriddenFindings, overrideFinding(t, 3, minor.FindingID, "editorial", minor))
		if CheckOverrideEligibility(o, e) == nil {
			t.Errorf("%s: accepted extraneous MINOR", verdict)
		}
	}
}

func TestOverrideTextBindings(t *testing.T) {
	o, e := overrideCase(t, 2, "novelty", 0)
	o.Rationale = strings.Repeat("я ", 20)
	if err := CheckOverrideEligibility(o, e); err != nil {
		t.Fatalf("20 visible runes: %v", err)
	}
	for _, id := range []string{" ", " run", "run ", "r\tun", "r\u200bun", "r\xffun", "r\ue000un"} {
		bad, evidence := o, e
		bad.RunID, evidence.Decision.RunID = id, id
		if CheckOverrideEligibility(bad, evidence) == nil {
			t.Errorf("accepted run ID %q", id)
		}
	}
	for _, rationale := range []string{strings.Repeat("я ", 19), "x" + strings.Repeat(" ", 40) + "x", strings.Repeat("\ue000", 20),
		o.Rationale + "\xff", o.Rationale + "\u200b", o.Rationale + "\u202e", o.Rationale + "\x00", o.Rationale + "\n"} {
		bad := o
		bad.Rationale = rationale
		if CheckOverrideEligibility(bad, e) == nil {
			t.Errorf("accepted rationale %q", rationale)
		}
	}
}

func TestOverrideCoverageAndReplay(t *testing.T) {
	o, e := overrideCase(t, 2, "visual", 0)
	f := AStarFinding{FindingID: "C2-2", Category: "novelty", Severity: "FATAL"}
	e.AStar.Findings = append(e.AStar.Findings, f)
	if CheckOverrideEligibility(o, e) == nil {
		t.Fatal("omitted fatal")
	}
	o.OverriddenFindings = append(o.OverriddenFindings, overrideFinding(t, 2, f.FindingID, f.Category, f))
	if err := CheckOverrideEligibility(o, e); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*OwnerOverride){
		func(o *OwnerOverride) { o.OverriddenFindings[1] = o.OverriddenFindings[0] }, func(o *OwnerOverride) { o.OverriddenFindings[1].Contour = 3 },
		func(o *OwnerOverride) { o.OverriddenFindings[1].FindingSHA256 = o.PaperPDFSHA256 }, func(o *OwnerOverride) { o.Round++ },
		func(o *OwnerOverride) { o.RunID = "other" }, func(o *OwnerOverride) { o.Rationale = "short" }, func(o *OwnerOverride) { o.SignedAtUTC = "" },
		func(o *OwnerOverride) { o.TargetArtifactSHA256 = strings.Repeat("a", 64) }, func(o *OwnerOverride) { o.AuditReceiptSHA256 = "" },
		func(o *OwnerOverride) { o.BuildMetaSHA256 = "" }, func(o *OwnerOverride) { o.PaperTeXSHA256 = "" }, func(o *OwnerOverride) { o.PaperPDFSHA256 = "" },
	} {
		bad := o
		bad.OverriddenFindings = append([]OverriddenFinding(nil), o.OverriddenFindings...)
		mutate(&bad)
		if CheckOverrideEligibility(bad, e) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for i := 0; i < 2; i++ {
		e.EffectivePass[i] = false
		if CheckOverrideEligibility(o, e) == nil {
			t.Errorf("skipped contour %d", i)
		}
		e.EffectivePass[i] = true
	}
	f.Category = "math"
	e.AStar.Findings[1] = f
	o.OverriddenFindings[1] = overrideFinding(t, 2, f.FindingID, f.Category, f)
	if CheckOverrideEligibility(o, e) == nil {
		t.Fatal("waived mixed soundness and style findings")
	}
}
