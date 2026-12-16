// Package explorer publishes hash-checked v6 proof bundles to one offline document.
package explorer

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"autoresearcher/internal/v6/verifier"
)

type Chart struct {
	Title   string `json:"title"`
	Source  string `json:"source"`
	Axis    string `json:"axis"`
	Prior   string `json:"prior"`
	Current string `json:"current"`
	Points  []struct {
		Label   string   `json:"label"`
		Prior   *float64 `json:"prior"`
		Current *float64 `json:"current"`
	} `json:"points"`
}
type Showcase struct {
	Title   string            `json:"title"`
	Formula string            `json:"formula"`
	Labels  map[string]string `json:"labels,omitempty"`
	Chart   *Chart            `json:"chart,omitempty"`
}
type Proof struct {
	Name         string
	Goal         string
	Target       int
	Nodes        []Node
	ChallengeSHA string
	ReceiptSHA   string
	Files        []verifier.FileDigest
	Axioms       []string
	ElapsedMS    int64
	Lean         string
}
type document struct {
	Showcase
	Proofs []Proof
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

type bundle struct {
	rec             verifier.Receipt
	receiptSHA, dir string
}

var (
	ledgerHash = regexp.MustCompile(`&\s*\\texttt\{([a-f0-9]{12,64})\}\s*&`)
	paperTitle = regexp.MustCompile(`(?s)\\title\{(.+?)\}\s*\\author`)
	font       = regexp.MustCompile(`\\fontsize\{[^}]+\}\{[^}]+\}|\\selectfont|\\bfseries`)
)

func load(dir, showcase string) (document, error) {
	var doc document
	dir, err := filepath.Abs(dir)
	if err != nil {
		return doc, err
	}
	// Only the conventional papers and discovery layouts permit sibling lookups.
	base := dir
	for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
		if _, err := os.Stat(filepath.Join(p, "research", "v6")); err == nil {
			rel, _ := filepath.Rel(p, dir)
			if strings.HasPrefix(rel, "papers/") || strings.HasPrefix(rel, "out/discoveries/") || strings.HasPrefix(rel, "research/v6/") {
				base = p
			}
			break
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return doc, err
	}
	defer root.Close()
	rel, err := filepath.Rel(base, dir)
	if err != nil {
		return doc, err
	}
	var ids []string
	direct := filepath.Join(rel, "audit-receipt.json")
	paths := []string{direct}
	if _, err := root.Stat(direct); errors.Is(err, fs.ErrNotExist) {
		tex, err := root.ReadFile(filepath.Join(rel, "paper.tex"))
		if err != nil {
			return doc, errors.New("expected audit-receipt.json or paper.tex with a SHA-256 ledger")
		}
		for _, match := range ledgerHash.FindAllSubmatch(tex, -1) {
			ids = append(ids, string(match[1]))
		}
		if len(ids) == 0 {
			return doc, errors.New("no challenge hashes in paper ledger")
		}
		if m := paperTitle.FindSubmatch(tex); m != nil {
			title := font.ReplaceAllString(string(m[1]), "")
			title = strings.NewReplacer(`\\`, " ", "~", " ", "$", "", `\&`, "&").Replace(title)
			doc.Title = strings.Join(strings.Fields(title), " ")
		}
		paths = nil
		for _, start := range []string{"research/v6", "out/discoveries", filepath.Join(rel, "discoveries")} {
			if _, err := root.Stat(start); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			err := fs.WalkDir(root.FS(), start, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.Name() == "audit-receipt.json" && d.Type().IsRegular() {
					paths = append(paths, path)
				}
				return nil
			})
			if err != nil {
				return doc, err
			}
		}
	}
	matches := map[string]bundle{}
	for _, path := range paths {
		data, err := root.ReadFile(path)
		if err != nil {
			return doc, err
		}
		var rec verifier.Receipt
		if err := json.Unmarshal(data, &rec); err != nil {
			return doc, err
		}
		if path == direct {
			ids = []string{rec.ChallengeSHA256}
		}
		for _, id := range ids {
			if !strings.HasPrefix(rec.ChallengeSHA256, id) {
				continue
			}
			var required struct {
				Sorry *int `json:"sorry_count"`
			}
			if err := json.Unmarshal(data, &required); err != nil || required.Sorry == nil {
				return doc, errors.New("receipt lacks an explicit sorry count")
			}
			folder := filepath.Dir(path)
			if _, err := root.Stat(filepath.Join(folder, "Challenge.lean")); errors.Is(err, fs.ErrNotExist) {
				if !fs.ValidPath(rec.ChallengePath) || filepath.Base(rec.ChallengePath) != "Challenge.lean" {
					return doc, errors.New("invalid challenge path")
				}
				folder = filepath.Dir(rec.ChallengePath)
			}
			if old, ok := matches[id]; ok {
				if old.rec.ChallengeSHA256 != rec.ChallengeSHA256 || old.rec.ResolvedProofDecl != rec.ResolvedProofDecl {
					return doc, errors.New("ambiguous paper hash")
				}
				continue
			}
			matches[id] = bundle{rec, digest(data), folder}
		}
	}
	for _, id := range ids {
		b, ok := matches[id]
		if !ok {
			return doc, fmt.Errorf("missing receipt for %s", id)
		}
		p, err := b.read(root)
		if err != nil {
			return doc, fmt.Errorf("receipt %s: %w", id, err)
		}
		doc.Proofs = append(doc.Proofs, p)
	}
	if doc.Title == "" {
		doc.Title = strings.ReplaceAll(doc.Proofs[0].Name, "_", " ")
	}
	var meta []byte
	if showcase != "" {
		meta, err = os.ReadFile(showcase)
	} else {
		meta, err = root.ReadFile(filepath.Join(rel, "showcase.json"))
		if errors.Is(err, fs.ErrNotExist) {
			return doc, nil
		}
	}
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(meta, &doc.Showcase); err != nil {
		return doc, err
	}
	for name, label := range doc.Labels {
		if strings.TrimSpace(label) == "" || !slices.ContainsFunc(doc.Proofs, func(p Proof) bool { return p.Name == name }) {
			return doc, fmt.Errorf("invalid theorem label for %q", name)
		}
	}
	if ch := doc.Chart; ch != nil {
		if ch.Source == "" || ch.Title == "" || ch.Prior == "" || ch.Current == "" || len(ch.Points) == 0 {
			return doc, errors.New("chart requires a source, title, series names and points")
		}
		for _, p := range ch.Points {
			if p.Label == "" || p.Prior == nil || p.Current == nil {
				return doc, errors.New("missing chart point label or value")
			}
		}
	}
	return doc, nil
}

func (b bundle) read(root *os.Root) (Proof, error) {
	r := b.rec
	var p Proof
	if r.SchemaVersion != "ar-v6.audit.v1" || r.Status != "verified" || r.FailureCode != "" || !r.SandboxEnforced || r.SandboxBackend != "bwrap-unshare-net" || !r.LeancheckerPass || !r.ComparatorPass || r.SorryCount != 0 || len(r.SolutionFiles) == 0 || r.Axioms == nil || r.TargetDecl == "" || r.LeanVersion == "" {
		return p, errors.New("missing or failed v6 verification evidence")
	}
	for _, a := range r.Axioms {
		if !slices.Contains([]string{"propext", "Classical.choice", "Quot.sound"}, a) {
			return p, errors.New("unapproved axiom")
		}
	}
	goal := r.ChallengeDecl
	if goal == "" {
		goal = r.TargetDecl
	}
	if !strings.HasPrefix(r.ResolvedProofDecl, "Solution.") || !(r.ResolvedProofDecl == r.TargetDecl || strings.HasSuffix(r.ResolvedProofDecl, "."+r.TargetDecl)) || !(r.ResolvedGoalDecl == goal || r.ResolvedGoalDecl == "Challenge."+goal) {
		return p, errors.New("inconsistent target binding")
	}
	challenge, err := root.ReadFile(filepath.Join(b.dir, "Challenge.lean"))
	if err != nil || digest(challenge) != r.ChallengeSHA256 {
		return p, errors.New("challenge hash mismatch")
	}
	p = Proof{Name: r.TargetDecl, ChallengeSHA: r.ChallengeSHA256, ReceiptSHA: b.receiptSHA, Files: r.SolutionFiles, Axioms: r.Axioms, ElapsedMS: r.ElapsedMS, Lean: r.LeanVersion, Target: -1}
	for _, n := range declarations("Challenge.lean", string(challenge)) {
		if n.Name == r.ResolvedGoalDecl {
			p.Goal = n.Source
		}
	}
	if p.Goal == "" {
		return p, errors.New("resolved goal absent from challenge")
	}
	seen := map[string]bool{}
	for _, f := range r.SolutionFiles {
		if !fs.ValidPath(f.Path) || !strings.HasPrefix(f.Path, "Solution/") || !strings.HasSuffix(f.Path, ".lean") || seen[f.Path] {
			return p, errors.New("invalid solution manifest")
		}
		seen[f.Path] = true
		data, err := root.ReadFile(filepath.Join(b.dir, f.Path))
		if err != nil || digest(data) != f.SHA256 {
			return p, fmt.Errorf("solution hash mismatch for %s", f.Path)
		}
		if f.LOC != len(strings.Split(strings.TrimRight(string(data), "\n"), "\n")) {
			return p, fmt.Errorf("line count mismatch for %s", f.Path)
		}
		if n, bad := verifier.ScanStaticForbidden(string(data)); n > 0 || len(bad) > 0 {
			return p, errors.New("static screen rejected solution")
		}
		p.Nodes = append(p.Nodes, declarations(f.Path, string(data))...)
	}
	err = fs.WalkDir(root.FS(), filepath.Join(b.dir, "Solution"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(b.dir, path)
		if d.Type()&fs.ModeSymlink != 0 || strings.HasSuffix(path, ".lean") && !seen[rel] {
			return errors.New("unexpected solution file")
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	for i, n := range p.Nodes {
		if n.Name == r.ResolvedProofDecl && (n.Kind == "theorem" || n.Kind == "lemma") {
			if p.Target != -1 {
				return p, errors.New("ambiguous proof declaration")
			}
			p.Target = i
		}
	}
	if p.Target < 0 {
		return p, errors.New("resolved proof absent from solution")
	}
	link(p.Nodes)
	return p, nil
}
