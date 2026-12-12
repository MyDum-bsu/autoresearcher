package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"autoresearcher/internal/v5/oracle"
)

var (
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hashRE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	utcRE    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
)

const day = 24 * time.Hour

func hashes(values ...string) bool {
	for _, value := range values {
		if !hashRE.MatchString(value) || strings.Trim(value, "0") == "" {
			return false
		}
	}
	return true
}

func authors(list []string) bool {
	for i, name := range list {
		if !slices.Contains([]string{"anthropic", "deterministic", "google", "human", "openai"}, name) ||
			i > 0 && name <= list[i-1] {
			return false
		}
	}
	return len(list) > 0
}

func (s Subject) valid() bool {
	return commitRE.MatchString(s.Commit) && strings.Trim(s.Commit, "0") != "" &&
		slices.Contains([]string{"PROVED", "COUNTEREXAMPLE", "EXACT_BOUND"}, s.Kind) &&
		hashes(s.PinSHA256, s.StatementSHA256, s.EvidenceSHA256) &&
		hashes(s.CandidateSHA256) && authors(s.Authors)
}

func utc(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil && utcRE.MatchString(s)
}

func (c Check) fresh(now, issued time.Time) bool {
	at, ok := utc(c.CheckedAt)
	return ok && !at.After(issued) && hashes(c.ReportSHA256) && c.Verified && now.Sub(at) <= day
}

// The first failed gate remains visible. A later owner signature cannot clear
// a failed check. Keep every cause and every authenticated veto for the audit.
func (d *Decision) hold(code, role string) {
	if d.Status == "" {
		d.Status = code
	}
	if role != "" {
		code += "." + role
	}
	d.Reasons = append(d.Reasons, code)
}

type panel struct {
	Decision
	now       time.Time
	subject   Subject
	l1        L1
	l1Hash    string
	l1Time    time.Time
	lastVote  time.Time
	defended  time.Time
	responses map[string]bool
}

func (p *panel) binding(role string, fields signedFields, parent string, after time.Time) (time.Time, error) {
	h, err := fields.binding()
	if err != nil {
		return time.Time{}, err
	}
	issued, ok := utc(h.IssuedAt)
	expires, valid := utc(h.ExpiresAt)
	if h.SchemaVersion != 1 || !reflect.DeepEqual(h.Subject, p.subject) || h.ParentSHA256 != parent ||
		!hashes(h.ManuscriptSHA256) || role != "l1" && h.ManuscriptSHA256 != p.ManuscriptSHA256 {
		return time.Time{}, errors.New("wrong version, subject, manuscript or parent")
	}
	if !ok || !valid || issued.Before(after) || issued.After(p.now) || !expires.After(issued) || expires.Sub(issued) > day {
		return time.Time{}, errors.New("invalid issue or expiry time")
	}
	// A present check timestamp must be valid even when other content is
	// malformed. Missing evidence will fail the full payload check below.
	var checks []string
	if role == "l1" {
		checks = []string{"novelty"}
		p.ManuscriptSHA256 = h.ManuscriptSHA256
	} else if _, critic := seats[role]; critic {
		checks = []string{"catalog", "retrieval"}
	}
	for _, name := range checks {
		for _, check := range fields[name] {
			for _, raw := range fieldsOf(check)["checked_at"] {
				var stamp string
				if err := decode(raw, &stamp); err != nil {
					return time.Time{}, errors.New("invalid check timestamp")
				}
				if at, ok := utc(stamp); !ok || at.After(issued) {
					return time.Time{}, errors.New("invalid check chronology")
				}
			}
		}
	}
	if !p.now.Before(expires) {
		p.hold("HOLD_STALE", role)
	}
	return issued, nil
}

func (p *panel) qualify(raw []byte) error {
	l := &p.l1
	fields := fieldsOf(raw)
	replayed, _ := utc(p.subject.ReplayedAt)
	issued, err := p.binding("l1", fields, p.ManifestSHA256, replayed)
	if err != nil {
		return err
	}
	p.l1Time = issued
	// Preserve recognized contributors across revisions even when another
	// field disqualifies the L1 receipt. An invalid roster grants no seats.
	p.Authors = append(p.Authors, fields.contributors()...)
	slices.Sort(p.Authors)
	p.Authors = slices.Compact(p.Authors)
	if decode(raw, l) != nil || !hashes(l.ProvenanceSHA256, l.ChecksSHA256, l.BlindBundleSHA256) {
		p.hold("HOLD_L1", "l1")
		return nil
	}
	// A service can discover additional contributors. It can never erase one.
	if !authors(l.Authors) || !l.Independent || !l.ProvenanceVerified || !slices.Equal(l.Authors, p.Authors) {
		p.hold("HOLD_INDEPENDENCE", "l1")
	} else {
		for _, role := range []string{"google", "openai", "anthropic"} {
			if !slices.Contains(p.Authors, role) {
				p.EligibleFamilies = append(p.EligibleFamilies, role)
			}
		}
		if len(p.EligibleFamilies) != 3 {
			p.hold("HOLD_INDEPENDENCE", "l1")
		}
	}
	if !l.CleanReplay || !l.ControlsPassed || !l.NoStubs || !l.ObligationsMet {
		p.hold("HOLD_L1", "l1")
	}
	if !l.Novelty.fresh(p.now, issued) {
		p.hold("HOLD_NOVELTY", "l1")
	}
	return nil
}

type route struct{ transport, plan string }

var seats = map[string]struct {
	model, seat string
	routes      []route
}{
	"google":    {"gemini-4-neon", "SIAM_EDITOR", []route{{"agy", "Antigravity Ultra"}, {"google", "Google AI Ultra"}}},
	"openai":    {"gpt-6.3-astra", "FORMALIST", []route{{"codex", "Codex Pro"}}},
	"anthropic": {"claude-opus-5.5", "CRITIC", []route{{"agy", "Antigravity Ultra"}, {"devin", "Devin Pro"}}},
}

func nonempty(fields ...string) bool {
	for _, value := range fields {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func (r Report) valid() bool {
	a := r.Attack
	return slices.Contains([]string{"ACCEPT", "REJECT", "ABSTAIN"}, r.Verdict) &&
		slices.Contains([]string{"RESOLVED", "BLOCKING", "COUNTEREXAMPLE"}, a.Disposition) &&
		nonempty(r.Critique, r.PriorArt, r.ReviewerObjection, r.ChangeCondition, a.Objection, a.InstanceOrGap, a.Observation) &&
		hashes(a.EvidenceSHA256, r.PDFSHA256) && r.PhysicalPage > 0 &&
		r.Correctness >= 0 && r.Correctness <= 4 && r.Novelty >= 0 && r.Novelty <= 2 &&
		r.Significance >= 0 && r.Significance <= 2 && r.Reproducibility >= 0 && r.Reproducibility <= 2
}

func (p *panel) vote(role string, raw []byte) error {
	failures := len(p.Reasons)
	fields := fieldsOf(raw)
	issued, err := p.binding(role, fields, p.l1Hash, p.l1Time)
	if err != nil {
		return err
	}
	if issued.After(p.lastVote) {
		p.lastVote = issued
	}
	// From this point the role is consumed. Retain identifiable dissent
	// independently of citation quality, eligibility and the report schema.
	veto := fields.veto()
	if veto {
		p.Vetoes = append(p.Vetoes, role)
		p.hold("HOLD_VETO", role)
	}
	var v Vote
	if decode(raw, &v) != nil {
		p.hold("HOLD_REPORT", role)
		return nil
	}
	if !nonempty(v.Family, v.Seat, v.ServedModel, v.Transport, v.AccountPlan) ||
		!hashes(v.RequestSHA256, v.BlindBundleSHA256) || v.ResponseSHA256 != oracle.SHA(v.Report) {
		p.hold("HOLD_TRANSPORT", role)
	}
	var report Report
	if decode(v.Report, &report) != nil || !report.valid() {
		p.hold("HOLD_REPORT", role)
		return nil
	}
	// An altered score or evidence reference cannot establish an independent
	// critique. Keep the signed receipt, including any dissent, on hold.
	text := strings.ToLower(strings.Join(strings.Fields(report.Critique), " "))
	reused := p.responses[text]
	p.responses[text] = true
	// Inspect every signed packet, but never aggregate an author's vote.
	if !slices.Contains(p.EligibleFamilies, role) || slices.Contains(p.Authors, role) {
		return nil
	}
	seat := seats[role]
	if v.Family != role || v.Seat != seat.seat || v.ServedModel != seat.model || !slices.Contains(seat.routes, route{v.Transport, v.AccountPlan}) ||
		!v.Catalog.fresh(p.now, issued) || !v.Blind || !v.Independent || !v.Isolated || v.BlindBundleSHA256 != p.l1.BlindBundleSHA256 {
		p.hold("HOLD_TRANSPORT", role)
	}
	if !v.Retrieval.fresh(p.now, issued) || !v.GroundedSearch {
		p.hold("HOLD_GROUNDING", role)
	}
	if reused || utf8.RuneCountInString(strings.TrimSpace(report.Critique)) < 200 {
		p.hold("HOLD_CRITIQUE", role)
	}
	total := report.Correctness + report.Novelty + report.Significance + report.Reproducibility
	if report.Correctness != 4 || report.Novelty < 1 || report.Significance < 1 || report.Reproducibility < 1 || total < 8 {
		p.hold("HOLD_SCORE", role)
	}
	if len(p.Reasons) == failures && report.Verdict == "ACCEPT" && report.Attack.Disposition == "RESOLVED" {
		p.AcceptedFamilies = append(p.AcceptedFamilies, role)
	}
	return nil
}

func (p *panel) defend(raw []byte) error {
	issued, err := p.binding("defense", fieldsOf(raw), p.ManifestSHA256, p.lastVote)
	if err != nil {
		return err
	}
	p.defended = issued
	var d Defense
	if decode(raw, &d) != nil || d.DurationMinutes < 30 || d.DurationMinutes > 60 || issued.Sub(p.lastVote) < time.Duration(d.DurationMinutes)*time.Minute ||
		!d.DerivedArgument || !d.ExplainedControl || !d.ReproducedEvidence || !d.IdentifiedLimitation {
		p.hold("HOLD_DEFENSE", "defense")
	}
	return nil
}

func (p *panel) attest(raw []byte) error {
	if _, err := p.binding("attestation", fieldsOf(raw), p.ManifestSHA256, p.defended); err != nil {
		return err
	}
	var a Attestation
	if decode(raw, &a) != nil || !a.Attest {
		p.hold("HOLD_ATTESTATION", "attestation")
	}
	return nil
}

// Evaluate rejects an invalid signature, role, binding or chronology. Once
// these checks pass, even malformed evidence permanently occupies the role.
func Evaluate(now time.Time, policy json.RawMessage, subject Subject, receipts []json.RawMessage) (Decision, error) {
	replayed, valid := utc(subject.ReplayedAt)
	if now.IsZero() || !subject.valid() || !valid || replayed.IsZero() || replayed.After(now) || len(receipts) > 6 {
		return Decision{}, errors.New("invalid review time, subject or receipt count")
	}
	p := panel{now: now, subject: subject, responses: make(map[string]bool)}
	p.Authors = slices.Clone(subject.Authors)
	p.EligibleFamilies, p.AcceptedFamilies, p.Vetoes, p.Reasons = []string{}, []string{}, []string{}, []string{}
	if subject.Kind == "EXACT_BOUND" {
		p.hold("HOLD_SCOPE", "")
	}
	if len(policy) == 0 {
		if len(receipts) != 0 {
			return Decision{}, errors.New("receipts require a frozen policy")
		}
		p.hold("HOLD_POLICY", "")
		return p.Decision, nil
	}
	public, err := keys(policy)
	if err != nil {
		return Decision{}, err
	}
	p.ManifestSHA256 = oracle.SHA(policy)
	m := make(manifest)
	for i, raw := range receipts {
		r, err := m.verify(raw, public)
		if err != nil {
			return Decision{}, fmt.Errorf("receipt %d: %w", i+1, err)
		}
		switch {
		case i == 0 && r.Role == "l1":
			err = p.qualify(r.Payload)
			p.l1Hash = m.hash()
		case i >= 1 && i <= 3 && seats[r.Role].model != "":
			err = p.vote(r.Role, r.Payload)
		case i == 4 && r.Role == "defense":
			err = p.defend(r.Payload)
		case i == 5 && r.Role == "attestation":
			err = p.attest(r.Payload)
		default:
			err = errors.New("out-of-order review role")
		}
		if err != nil {
			return Decision{}, fmt.Errorf("%s: %w", r.Role, err)
		}
		p.ManifestSHA256 = m.hash()
	}
	switch {
	case len(receipts) == 0:
		p.hold("HOLD_L1", "")
	case len(p.AcceptedFamilies) != 3:
		p.hold("HOLD_PANEL", "")
	case p.Status == "" && len(receipts) == 4:
		p.Status = "REVIEWED"
	case p.Status == "" && len(receipts) == 5:
		p.Status = "DEFENDED"
	case p.Status == "" && len(receipts) == 6:
		p.Status, p.PublicationEligible = "ATTESTED", true
	}
	return p.Decision, nil
}
