package pipeline

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
)

const (
	formalistPath   = "07_referee/formalist_audit.json"
	formalistReport = "07_referee/FORMALIST_AUDIT.md"
	refereePath     = "07_referee/siam_referee_audit.json"
	refereeReport   = "07_referee/REFEREE_AUDIT.md"
	defensePath     = "07_referee/DEFENSE_RU.md"
)

type Bindings struct {
	PaperTeXSHA256     string `json:"paper_tex_sha256"`
	PaperPDFSHA256     string `json:"paper_pdf_sha256"`
	ClaimMapSHA256     string `json:"claim_map_sha256"`
	AuditReceiptSHA256 string `json:"audit_receipt_sha256"`
}

type Review struct {
	Bindings
	Model        string `json:"model"`
	SessionID    string `json:"session_id"`
	Verdict      string `json:"verdict"`
	ReportSHA256 string `json:"report_sha256"`
}

type FormalistAudit struct {
	Review
	FormalistFamily string `json:"formalist_family"`
}

type RefereeAudit struct {
	Review
	RefereeFamily string `json:"referee_family"`
}

func (r *run) independent(v Review, family string, report []byte) bool {
	return family != "" && family != r.problem.ProverFamily && r.policy.ModelToFamily(v.Model) == family &&
		strings.TrimSpace(v.SessionID) != "" && v.SessionID == strings.TrimSpace(v.SessionID) &&
		v.Bindings == r.bindings && v.ReportSHA256 == digest(report)
}

func (r *run) referee() error {
	var formal FormalistAudit
	if err := decode(r.root, formalistPath, &formal); err != nil {
		return err
	}
	text, err := document(r.root, formalistReport, maxDocument)
	if err != nil || formal.Verdict != "APPROVE" || !singleVerdict(text, formal.Verdict) || !r.independent(formal.Review, formal.FormalistFamily, text) {
		return errors.New("invalid formalist approval")
	}
	if err := r.siam(formal.SessionID); err != nil {
		return err
	}
	defense, err := document(r.root, defensePath, maxDocument)
	if err != nil || len(bytes.TrimSpace(defense)) < 200 {
		return errors.New("missing or short defense")
	}
	return nil
}

func (r *run) siam(formalSession string) error {
	var siam RefereeAudit
	if err := decode(r.root, refereePath, &siam); err != nil {
		return err
	}
	text, err := document(r.root, refereeReport, maxDocument)
	if err != nil || siam.SessionID == formalSession || !r.independent(siam.Review, siam.RefereeFamily, text) {
		return errors.New("invalid independent SIAM review")
	}
	if !siam.approves(text) {
		return errors.New("missing SIAM approval verdict")
	}
	return nil
}

// Count verdict lines before interpreting their values: an unknown or empty
// decision must not disappear next to an otherwise valid approval.
var verdictLine = regexp.MustCompile(`(?im)^[ \t]*(?:(?:final|editorial)[ \t]+)?verdict[ \t]*:(.*)$`)

func singleVerdict(text []byte, want string) bool {
	matches := verdictLine.FindAllSubmatch(text, 2)
	if len(matches) != 1 {
		return false
	}
	value := strings.TrimSpace(string(matches[0][1]))
	value = strings.TrimSpace(strings.TrimSuffix(value, "."))
	return value == want || value == "**"+want+"**"
}

func (a RefereeAudit) approves(text []byte) bool {
	return (a.Verdict == "READY_FOR_ARXIV" || a.Verdict == "APPROVED_FOR_ARCHIVE") && singleVerdict(text, a.Verdict)
}
