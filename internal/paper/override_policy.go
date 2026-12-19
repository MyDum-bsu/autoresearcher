package paper

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"autoresearcher/internal/novelty"
)

const (
	AdvanceToPC       = "ADVANCE_TO_PC"
	AdvanceToContour3 = "ADVANCE_TO_CONTOUR3"
	ArchiveOnly       = "ARCHIVE_ONLY"
	ReadyForArXiv     = "READY_FOR_ARXIV"
)

// OverrideEvidence is local replay state, NOT a wire DTO. The signer, runner
// and checker must derive it from the verified chain, never from the proposed
// waiver. TargetArtifactSHA256 is the raw attempt-3, C2 review or decision hash.
type OverrideEvidence struct {
	Decision             PCDecision
	TargetArtifactSHA256 string
	AuditReceiptSHA256   string
	PaperTeXSHA256       string
	PaperPDFSHA256       string
	Stages1To5Verified   bool
	IndependenceVerified bool
	SignaturesVerified   bool
	IntegrityVerified    bool
	DefenseVerified      bool
	DraftSealed          bool
	SnapshotSealed       bool
	EffectivePass        [3]bool
	Attempt              Contour0AttemptReceipt
	Lint                 PDFVisualLint
	AStar                AStarAudit
	Editor               EditorAudit
}

// CheckOverrideEligibility implements AW-01. A decision's waivable bit is
// necessary but not sufficient. Rebuild the *entire* required set from the
// authenticated findings, rather than classifying owner-supplied codes.
// Cryptographic verification of the owner signature is separate (after signing).
func CheckOverrideEligibility(o OwnerOverride, e OverrideEvidence) error {
	if !e.Stages1To5Verified || !e.IndependenceVerified || !e.SignaturesVerified || !e.IntegrityVerified || !e.DefenseVerified {
		return errors.New("cannot waive scientific, independence, authentication, integrity or defense gates")
	}
	if err := checkOverrideBindings(o, e); err != nil {
		return err
	}
	contour := e.Decision.RejectedAtContour
	order := []int{0, 1, 2, 3}
	if contour < 0 || contour > 3 || contour == 1 || !slices.Equal(e.Decision.ExecutedContours, order[:contour+1]) || !slices.Equal(e.Decision.UnexecutedContours, order[contour+1:]) {
		return errors.New("non-waivable contour or incomplete execution history")
	}
	for _, passed := range e.EffectivePass[:contour] {
		if !passed {
			return errors.New("cannot skip a prior contour")
		}
	}
	findings := make(findingSet)
	if err := findings.collect(contour, o.TargetOutcome, e); err != nil {
		return err
	}
	if len(findings) == 0 || len(findings) != len(o.OverriddenFindings) {
		return errors.New("incomplete override coverage")
	}
	for _, f := range o.OverriddenFindings {
		if want, ok := findings[f.FindingID]; !ok || want != f {
			return errors.New("duplicate, stale or reassigned override finding")
		}
		delete(findings, f.FindingID)
	}
	return nil
}

func checkOverrideBindings(o OwnerOverride, e OverrideEvidence) error {
	d := e.Decision
	if o.SchemaVersion != OwnerOverrideSchema || d.SchemaVersion != PCDecisionSchema || !d.Waivable || d.Outcome != "FATAL_REJECT" ||
		o.Round < 1 || o.Round > 3 || o.Round != d.Round || !validLabel(o.RunID) || o.RunID != d.RunID || !e.DraftSealed || !e.SnapshotSealed {
		return errors.New("override requires a matching waivable rejection and sealed build")
	}
	for _, binding := range [][2]string{
		{o.TargetArtifactSHA256, e.TargetArtifactSHA256},
		{o.AuditReceiptSHA256, e.AuditReceiptSHA256},
		{o.BuildMetaSHA256, d.BuildMetaSHA256},
		{o.PaperTeXSHA256, e.PaperTeXSHA256},
		{o.PaperPDFSHA256, e.PaperPDFSHA256},
	} {
		if !sha256Pattern.MatchString(binding[0]) || binding[0] != binding[1] {
			return errors.New("stale override artifact binding")
		}
	}
	if _, err := time.Parse(time.RFC3339, o.SignedAtUTC); err != nil || !strings.HasSuffix(o.SignedAtUTC, "Z") || graphicLength(o.Rationale) < 20 {
		return errors.New("missing override rationale or UTC signing time")
	}
	return nil
}

type findingSet map[string]OverriddenFinding

func (set findingSet) add(contour int, id, code string, payload any) error {
	if _, ok := set[id]; ok {
		return errors.New("duplicate finding ID")
	}
	b, err := novelty.Canonical(payload)
	if err != nil {
		return err
	}
	set[id] = OverriddenFinding{Contour: contour, FindingID: id, FindingCode: code, FindingSHA256: fmt.Sprintf("%x", sha256.Sum256(b))}
	return nil
}

var (
	c0WarnID  = regexp.MustCompile(`^C0-CHKTEX-WARN-[0-9]+$`)
	c0MicroID = regexp.MustCompile(`^C0-LATEX-OVERFULL-MICRO-[0-9]+$`)
	c2ID      = regexp.MustCompile(`^C2-[0-9]+$`)
	c3ID      = regexp.MustCompile(`^C3-[0-9]+$`)
)

func (set findingSet) collect(contour int, outcome string, e OverrideEvidence) error {
	switch contour {
	case 0:
		if outcome == AdvanceToPC {
			return set.mechanical(e)
		}
	case 2:
		if outcome == ArchiveOnly || outcome == AdvanceToContour3 {
			return set.mathematical(e.AStar)
		}
	case 3:
		if outcome == ReadyForArXiv || outcome == ArchiveOnly {
			return set.editorial(e.Editor)
		}
	}
	return errors.New("override outcome would skip a required contour")
}

func (set findingSet) mechanical(e OverrideEvidence) error {
	a := e.Attempt
	if a.SchemaVersion != Contour0AttemptSchema || a.RunID != e.Decision.RunID || a.Round != e.Decision.Round || a.Attempt != 3 || a.Status != "WAIVABLE_FATAL" ||
		e.Lint.SchemaVersion != PDFVisualLintSchema || e.Lint.ChkTeXErrorCount != 0 || e.Lint.MarginViolations != 0 || e.Lint.RasterImageCount != 0 || e.Lint.TextOverlapCount != 0 {
		return errors.New("expected third mechanical attempt with only disputed style findings")
	}
	// Both eligible codes originate in PDF lint. There can be no other
	// findings on either side, even if someone relabelled the attempt status.
	if e.Lint.PaperTeXSHA256 != e.PaperTeXSHA256 || e.Lint.PaperPDFSHA256 != e.PaperPDFSHA256 || len(e.Lint.Findings) != len(a.Findings) {
		return errors.New("mechanical findings do not match the sealed lint")
	}
	for i, f := range a.Findings {
		if f.Severity != "FATAL" {
			return errors.New("unexpected contour 0 severity")
		}
		switch f.Code {
		case C0ChkTeXWarn:
			if !c0WarnID.MatchString(f.FindingID) || f.OverfullPt != 0 {
				return errors.New("malformed chktex warning")
			}
		case C0LaTeXOverfullMicro:
			// The trusted linter assigns MICRO only to horizontal boxes.
			if !c0MicroID.MatchString(f.FindingID) || !(f.OverfullPt > 0 && f.OverfullPt <= 3) || strings.Contains(strings.ToLower(f.Location+" "+f.Detail), "vbox") {
				return errors.New("not a horizontal micro-overflow")
			}
		default:
			return fmt.Errorf("non-waivable contour 0 code %q", f.Code)
		}
		// Check the range first: even identical NaN payloads compare unequal.
		if f != e.Lint.Findings[i] {
			return errors.New("mechanical findings do not match the sealed lint")
		}
		if err := set.add(0, f.FindingID, string(f.Code), f); err != nil {
			return err
		}
	}
	return nil
}

func (set findingSet) mathematical(a AStarAudit) error {
	if a.SchemaVersion != AStarAuditSchema || a.Verdict != "FATAL_REJECT" {
		return errors.New("expected fatal A* review")
	}
	seen := map[string]bool{}
	hasFatal := false
	for _, f := range a.Findings {
		if !c2ID.MatchString(f.FindingID) || seen[f.FindingID] {
			return errors.New("invalid A* finding ID")
		}
		seen[f.FindingID] = true
		switch f.Category {
		case "novelty", "significance", "visual":
		case "math", "scope", "defense":
			if f.Severity == "FATAL" || f.Severity == "MAJOR" {
				return errors.New("non-waivable soundness finding")
			}
		default:
			return errors.New("unknown A* finding category")
		}
		switch f.Severity {
		case "FATAL", "MAJOR":
			hasFatal = hasFatal || f.Severity == "FATAL"
			if err := set.add(2, f.FindingID, f.Category, f); err != nil {
				return err
			}
		case "MINOR":
		default:
			return errors.New("unknown A* severity")
		}
	}
	if !hasFatal {
		return errors.New("fatal A* review has no fatal finding")
	}
	return nil
}

func (set findingSet) editorial(a EditorAudit) error {
	if a.SchemaVersion != EditorAuditSchema || (a.Verdict != "REVISE" && a.Verdict != "DOWNGRADE_MODE") {
		return errors.New("expected editorial exhaustion")
	}
	seen := map[string]bool{}
	for _, f := range a.Findings {
		if !c3ID.MatchString(f.FindingID) || seen[f.FindingID] {
			return errors.New("invalid editorial finding ID")
		}
		seen[f.FindingID] = true
		switch f.Severity {
		case "FATAL", "MAJOR":
			if err := set.add(3, f.FindingID, "editorial", f); err != nil {
				return err
			}
		case "MINOR":
		default:
			return errors.New("unknown editorial severity")
		}
	}
	return nil
}
