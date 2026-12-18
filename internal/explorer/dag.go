package explorer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"autoresearcher/internal/paper"
	"autoresearcher/internal/v6/verifier"
)

type runDocument struct {
	ChallengeSHA256      string                          `json:"challenge_sha256"`
	AuditReceiptSHA256   string                          `json:"audit_receipt_sha256"`
	ResolvedProofDecl    string                          `json:"resolved_proof_decl"`
	Declarations         []runNode                       `json:"declarations"`
	Claims               []runClaim                      `json:"claims"`
	AuditStatus          string                          `json:"audit_status"`
	StatementAuditSHA256 string                          `json:"statement_audit_sha256,omitempty"`
	Verdict              string                          `json:"verdict,omitempty"`
	CitationSummary      *citationSummary                `json:"citation_summary,omitempty"`
	CitationSemantics    []paper.CitationOccurrenceAudit `json:"citation_semantics,omitempty"`
}

type runNode struct {
	paper.LeanDecl
	Source string `json:"source"`
}

type runClaim struct {
	ID          string          `json:"paper_claim_id,omitempty"`
	TeXLabel    string          `json:"tex_label"`
	LeanDecl    string          `json:"lean_decl"`
	Environment string          `json:"environment"`
	LaTeX       string          `json:"latex"`
	Audit       *statementBadge `json:"audit,omitempty"`
}

type statementBadge struct {
	paper.StatementAuditEntry
	Notes string `json:"notes"`
}

type citationSummary struct {
	Verified      int `json:"verified"`
	Misattributed int `json:"misattributed"`
	Unsupported   int `json:"unsupported"`
}

// GenerateRun publishes an offline HTML archive and returns its absolute path.
// Relative outputs stay inside runDir; an absolute output may select another
// directory. The caller authenticates the run-relative audit path. An empty
// path never consults any referee artifact.
func GenerateRun(runDir, out, statementAuditPath string) (string, error) {
	if runDir == "" || !strings.EqualFold(filepath.Ext(out), ".html") {
		return "", errors.New("expected a run directory and an HTML output path")
	}
	root, err := openSafeRoot(runDir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dst, name, err := outputRoot(root, out)
	if err != nil {
		return "", err
	}
	if dst != root {
		defer dst.Close()
	}
	if name == "06_paper/explorer/draft.html" && statementAuditPath != "" {
		return "", errors.New("cannot publish an audit over the draft")
	}
	doc, err := loadRun(root, statementAuditPath)
	if err != nil {
		return "", err
	}
	content, err := renderHTML(doc)
	if err != nil {
		return "", err
	}
	if err := publishRun(dst, name, content); err != nil {
		return "", err
	}
	return filepath.Join(dst.Name(), name), nil
}

func loadRun(root *os.Root, auditPath string) (*runDocument, error) {
	var receipt verifier.Receipt
	hash, err := runJSON(root, "05_verify/audit-receipt.json", &receipt)
	if err != nil {
		return nil, err
	}
	profile, err := paper.AnalyzeProof(root, receipt)
	if err != nil {
		return nil, err
	}
	if hash != profile.AuditReceiptSHA256 {
		return nil, errors.New("receipt changed during analysis")
	}
	nodes, err := proofNodes(root, receipt, profile.Declarations)
	if err != nil {
		return nil, err
	}
	doc := &runDocument{
		ChallengeSHA256: profile.ChallengeSHA256, AuditReceiptSHA256: hash,
		ResolvedProofDecl: profile.ResolvedProofDecl, Declarations: nodes, AuditStatus: "pending_pc",
	}
	decls := make(map[string]paper.LeanDecl, len(nodes))
	for _, d := range profile.Declarations {
		decls[d.Name] = d
	}
	if err := doc.loadClaims(root, decls, profile.TargetDecl); err != nil {
		return nil, err
	}
	if auditPath != "" {
		if err := doc.overlay(root, auditPath, decls, profile.TargetDecl); err != nil {
			return nil, err
		}
	}
	tex, err := readRunFile(root, "06_paper/paper.tex", maxRunSource)
	if err != nil {
		return nil, err
	}
	if err := linkStatements(string(tex), doc.Claims); err != nil {
		return nil, err
	}
	return doc, nil
}

// The profile preserves signatures and inclusive line spans. Recheck the exact
// bytes used for the inspector against the same inventory before slicing them.
func proofNodes(root *os.Root, receipt verifier.Receipt, decls []paper.LeanDecl) ([]runNode, error) {
	hashes := map[string]string{"01_intake/Challenge.lean": receipt.ChallengeSHA256}
	for _, file := range receipt.SolutionFiles {
		hashes["04_proof/"+file.Path] = file.SHA256
	}
	lines := make(map[string][]string)
	nodes := make([]runNode, len(decls))
	for i, d := range decls {
		if lines[d.File] == nil {
			b, err := readRunFile(root, d.File, maxRunSource)
			if err != nil {
				return nil, err
			}
			if digest(b) != hashes[d.File] {
				return nil, fmt.Errorf("%s changed during analysis", d.File)
			}
			lines[d.File] = strings.Split(string(b), "\n")
		}
		if d.LineStart < 1 || d.LineEnd < d.LineStart || d.LineEnd > len(lines[d.File]) {
			return nil, fmt.Errorf("invalid source span for %s", d.Name)
		}
		nodes[i] = runNode{d, strings.Join(lines[d.File][d.LineStart-1:d.LineEnd], "\n")}
	}
	return nodes, nil
}

// The v1 claim map belongs to the downstream pipeline. Keep its closed wire
// shape here rather than importing the orchestrator into its own renderer.
func (doc *runDocument) loadClaims(root *os.Root, decls map[string]paper.LeanDecl, target string) error {
	var m struct {
		SchemaVersion string `json:"schema_version"`
		Claims        []struct {
			ID                 string `json:"paper_claim_id"`
			TeXLabel           string `json:"tex_label"`
			LeanDecl           string `json:"lean_decl"`
			AuditReceiptSHA256 string `json:"audit_receipt_sha256"`
		} `json:"claims"`
	}
	if _, err := runJSON(root, "06_paper/claim_map.json", &m); err != nil {
		return err
	}
	if m.SchemaVersion != "ar.claim_map.v1" {
		return errors.New("invalid claim map schema")
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	covered := false
	for _, c := range m.Claims {
		id := strings.TrimSpace(c.ID)
		// Claims have no file to disambiguate a short target from a frozen
		// Challenge definition. An exact declaration always wins.
		d, ok := decls[c.LeanDecl]
		if !ok && c.LeanDecl == target {
			d, ok = decls[doc.ResolvedProofDecl]
		}
		if !ok || c.AuditReceiptSHA256 != doc.AuditReceiptSHA256 {
			return fmt.Errorf("unbound paper claim %q", id)
		}
		if id == "" || ids[id] || labels[c.TeXLabel] || strings.HasPrefix(c.TeXLabel, "tab:") {
			return fmt.Errorf("invalid or duplicate paper claim %q", id)
		}
		ids[id], labels[c.TeXLabel] = true, true
		covered = covered || d.Name == doc.ResolvedProofDecl
		doc.Claims = append(doc.Claims, runClaim{ID: id, TeXLabel: c.TeXLabel, LeanDecl: d.Name})
	}
	if !covered {
		return errors.New("claim map does not cover the target")
	}
	return nil
}

func (doc *runDocument) overlay(root *os.Root, name string, decls map[string]paper.LeanDecl, target string) error {
	var audit paper.StatementAudit
	hash, err := runJSON(root, name, &audit)
	if err != nil {
		return err
	}
	if audit.SchemaVersion != paper.StatementAuditSchema {
		return errors.New("invalid statement audit schema")
	}
	if err := doc.attachBadges(audit, decls, target); err != nil {
		return err
	}
	var counts citationSummary
	for _, c := range audit.CitationSemantics {
		switch c.SemanticStatus {
		case "verified":
			counts.Verified++
		case "misattributed":
			counts.Misattributed++
		case "unsupported":
			counts.Unsupported++
		default:
			return fmt.Errorf("unknown semantic status for %s", c.OccurrenceID)
		}
	}
	doc.AuditStatus, doc.StatementAuditSHA256, doc.Verdict = "audited", hash, audit.Verdict
	doc.CitationSummary, doc.CitationSemantics = &counts, audit.CitationSemantics
	return nil
}

// An audit can disambiguate the short name by file, never by trying a
// different declaration when the exact declaration's line span is wrong.
func auditSource(decls map[string]paper.LeanDecl, target string, resolved paper.LeanDecl, e paper.StatementAuditEntry) (paper.LeanDecl, bool) {
	d, ok := decls[e.LeanDecl]
	if !ok || d.File != e.LeanFile {
		if e.LeanDecl != target || e.LeanFile != resolved.File {
			return paper.LeanDecl{}, false
		}
		d = resolved
	}
	return d, e.LeanLineStart == d.LineStart && e.LeanLineEnd == d.LineEnd
}

func (doc *runDocument) attachBadges(audit paper.StatementAudit, decls map[string]paper.LeanDecl, target string) error {
	byLabel := map[string]int{}
	for i, c := range doc.Claims {
		byLabel[c.TeXLabel] = i
	}
	// v1 has no free-form entry.notes member. Review notes are the rationales
	// of the prior findings with this exact ID, never a sibling report.
	notes := map[string][]string{}
	for _, r := range audit.PriorFindingResolutions {
		notes[r.FindingID] = append(notes[r.FindingID], r.Rationale)
	}
	resolved := decls[doc.ResolvedProofDecl]
	seen := map[string]bool{}
	for _, e := range audit.Entries {
		if e.FindingID == "" || seen[e.FindingID] {
			return fmt.Errorf("missing or duplicate statement finding ID for %s", e.TeXLabel)
		}
		seen[e.FindingID] = true
		d, ok := auditSource(decls, target, resolved, e)
		if !ok {
			return fmt.Errorf("statement audit source mismatch for %s", e.TeXLabel)
		}
		i, mapped := byLabel[e.TeXLabel]
		if !mapped {
			// Contour 1 covers all formal statements, not just the claim map.
			i = len(doc.Claims)
			byLabel[e.TeXLabel] = i
			doc.Claims = append(doc.Claims, runClaim{TeXLabel: e.TeXLabel, LeanDecl: d.Name})
		}
		c := &doc.Claims[i]
		if c.LeanDecl != d.Name || c.Audit != nil {
			return fmt.Errorf("conflicting statement audit for %s", e.TeXLabel)
		}
		c.Audit = &statementBadge{e, strings.Join(notes[e.FindingID], "\n")}
	}
	return nil
}
