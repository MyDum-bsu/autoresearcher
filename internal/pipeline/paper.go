package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/tablecheck"
)

const (
	texPath    = "06_paper/paper.tex"
	pdfPath    = "06_paper/paper.pdf"
	htmlPath   = "06_paper/explorer/index.html"
	claimsPath = "06_paper/claim_map.json"
	buildPath  = "06_paper/build_meta.json"
)

type ClaimMap struct {
	SchemaVersion string  `json:"schema_version"`
	Claims        []Claim `json:"claims"`
}

type Claim struct {
	PaperClaimID       string `json:"paper_claim_id"`
	TeXLabel           string `json:"tex_label"`
	LeanDecl           string `json:"lean_decl"`
	AuditReceiptSHA256 string `json:"audit_receipt_sha256"`
}

type BuildMeta struct {
	SchemaVersion      string       `json:"schema_version"`
	PaperTeXSHA256     string       `json:"paper_tex_sha256"`
	PaperPDFSHA256     string       `json:"paper_pdf_sha256"`
	ExplorerHTMLSHA256 string       `json:"explorer_html_sha256"`
	TableChecks        []TableCheck `json:"table_checks"`
}

type TableCheck struct {
	Producer    string `json:"producer"`
	MetricsPath string `json:"metrics_path"`
	Label       string `json:"label"`
}

func (r *run) paper() error {
	tex, err := document(r.root, texPath, maxSource)
	if err != nil {
		return err
	}
	index, err := indexTeX(string(tex))
	if err != nil {
		return err
	}
	if err := r.claims(index.labels); err != nil {
		return err
	}
	var build BuildMeta
	if err := decode(r.root, buildPath, &build); err != nil || build.SchemaVersion != "ar.paper_build.v1" {
		return errors.New("invalid paper build metadata")
	}
	if err := r.publication(build, tex); err != nil {
		return err
	}
	return r.tables(build.TableChecks, index.tables, tex)
}

func (r *run) publication(b BuildMeta, tex []byte) error {
	pdf, err := document(r.root, pdfPath, 128<<20)
	if err != nil || len(pdf) <= 1024 || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		return errors.New("invalid paper PDF")
	}
	html, err := document(r.root, htmlPath, 128<<20)
	if err != nil || !bytes.Contains(html, []byte(r.problem.ChallengeSHA256)) {
		return errors.New("missing challenge in explorer")
	}
	if digest(tex) != b.PaperTeXSHA256 || digest(pdf) != b.PaperPDFSHA256 || digest(html) != b.ExplorerHTMLSHA256 {
		return errors.New("paper build hash mismatch")
	}
	r.bindings.PaperTeXSHA256, r.bindings.PaperPDFSHA256 = b.PaperTeXSHA256, b.PaperPDFSHA256
	return nil
}

func (r *run) claims(labels map[string]bool) error {
	data, err := document(r.root, claimsPath, maxDocument)
	var m ClaimMap
	if err != nil || novelty.Decode(data, &m) != nil || m.SchemaVersion != "ar.claim_map.v1" {
		return errors.New("invalid paper claim map")
	}
	if err := r.checkClaims(m.Claims, labels); err != nil {
		return err
	}
	r.bindings.ClaimMapSHA256 = digest(data)
	return nil
}

func (r *run) checkClaims(claims []Claim, labels map[string]bool) error {
	seen, target := map[string]bool{}, false
	for _, c := range claims {
		id := strings.TrimSpace(c.PaperClaimID)
		if id == "" || seen[id] || strings.HasPrefix(c.TeXLabel, "tab:") || !labels[c.TeXLabel] || !r.decls[c.LeanDecl] || c.AuditReceiptSHA256 != r.bindings.AuditReceiptSHA256 {
			return errors.New("unbound or duplicate paper claim")
		}
		seen[id] = true
		target = target || c.LeanDecl == r.problem.TargetDecl
	}
	if !target {
		return errors.New("claim map does not cover target")
	}
	return nil
}

// Match the bounded table-check grammar. Escaped backslashes are consumed in
// pairs, so neither \\label nor text after an unescaped percent creates a label.
var (
	texCommand = regexp.MustCompile(`\\(?:\\|(?:begin|end)\s*\{\s*(?:table|tabular[xy]?|longtable|sidewaystable|wraptable|supertabular|tblr|threeparttable)\*?\s*\}|(?:input|include|table|tabular)\b|label\b(?:\{([^{}]*)\})?)`)
	tableLabel = regexp.MustCompile(`^tab:[A-Za-z0-9][A-Za-z0-9_:.-]*$`)
)

func uncomment(tex string) string {
	lines := strings.Split(tex, "\n")
	for i, line := range lines {
		escaped := false
		for j, c := range line {
			if c == '%' && !escaped {
				lines[i] = line[:j]
				break
			}
			escaped = c == '\\' && !escaped
		}
	}
	return strings.Join(lines, "\n")
}

type texIndex struct {
	labels, tables map[string]bool
}

type census struct {
	texIndex
	inside bool
	label  string
}

func (idx *census) addLabel(name string) error {
	if strings.TrimSpace(name) == "" || idx.labels[name] || idx.inside && idx.label != "" {
		return errors.New("invalid or ambiguous paper label or table")
	}
	idx.labels[name], idx.label = true, name
	return nil
}

// Only the exact environments understood by tablecheck.Run can be checked.
// Other matched commands (including external inputs) are never ignored.
func (idx *census) consume(cmd, label string) error {
	switch cmd {
	case `\\`:
		return nil
	case `\begin{table}`:
		if idx.inside {
			return errors.New("nested paper table")
		}
		idx.inside, idx.label = true, ""
	case `\end{table}`:
		if !idx.inside || !tableLabel.MatchString(idx.label) {
			return errors.New("each table requires one tab: label")
		}
		idx.inside, idx.tables[idx.label] = false, true
	case `\begin{tabular}`, `\end{tabular}`:
		if !idx.inside {
			return errors.New("tabular outside a checked table")
		}
	default:
		if !strings.HasPrefix(cmd, `\label{`) {
			return errors.New("unsupported paper table or external inclusion")
		}
		return idx.addLabel(label)
	}
	return nil
}

func indexTeX(tex string) (texIndex, error) {
	idx := census{texIndex: texIndex{map[string]bool{}, map[string]bool{}}}
	for _, token := range texCommand.FindAllStringSubmatch(uncomment(tex), -1) {
		if err := idx.consume(token[0], token[1]); err != nil {
			return texIndex{}, err
		}
	}
	if idx.inside {
		return texIndex{}, errors.New("unterminated paper table")
	}
	return idx.texIndex, nil
}

func (r *run) tables(checks []TableCheck, tables map[string]bool, tex []byte) error {
	if len(checks) != len(tables) {
		return errors.New("incomplete table checks")
	}
	return scratch(func(dir string) error {
		path := filepath.Join(dir, "paper.tex")
		if err := os.WriteFile(path, tex, 0600); err != nil {
			return err
		}
		for _, c := range checks {
			if !tables[c.Label] || strings.TrimSpace(c.Producer) == "" {
				return errors.New("unknown or duplicate table check")
			}
			delete(tables, c.Label)
			metrics, err := r.copyMetrics(c.MetricsPath, dir)
			if err != nil {
				return err
			}
			if err := tablecheck.Run(path, c.Producer, metrics, c.Label); err != nil {
				return fmt.Errorf("table check failed for %s", c.Label)
			}
		}
		return nil
	})
}

func (r *run) copyMetrics(name, dir string) (string, error) {
	if name == "" { // Registered producers can recompute without a metrics file.
		return "", nil
	}
	stage, _, _ := strings.Cut(name, "/")
	switch stage {
	case "01_intake", "02_novelty", "03_falsify", proofDir, verifyDir, "06_paper":
	default:
		return "", errors.New("metrics must come from stages 1..6")
	}
	b, err := document(r.root, name, maxDocument)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "metrics.json")
	return path, os.WriteFile(path, b, 0600)
}
