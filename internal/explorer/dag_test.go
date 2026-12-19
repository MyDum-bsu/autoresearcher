package explorer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"autoresearcher/internal/paper"
	"autoresearcher/internal/v6/verifier"
)

const (
	draftPath = "06_paper/explorer/draft.html"
	indexPath = "06_paper/explorer/index.html"
	round1    = "07_referee/rounds/r1/statement_audit.json"
	round2    = "07_referee/rounds/r2/statement_audit.json"
	mainFile  = "04_proof/Solution/Main.lean"
	attack    = `</script><img onerror=alert(1)> & /*SCRIPT*/ <!--` + "\u2028\u2029-->"
	toolsLean = `import Challenge
namespace Solution.Tools
lemma base : Challenge.sample := by trivial
private lemma unused : True := by trivial
end Solution.Tools
`
	mainLean = `import Challenge
import Solution.Tools
namespace Solution.Main
@[simp]
private lemma step : Challenge.sample := by
  exact Solution.Tools.base -- ` + attack + `
theorem sample : Challenge.sample := by
  exact step
end Solution.Main
`
	runTeX = `\newtheorem{lemma}{Lemma}
\begin{document}
% \label{thm:main} \end{document}
\\label{lem:step}
\begin{definition}\label{def:sample}A sample satisfies \(1 = 1\).\end{definition}
\begin{lemma*}[Intermediate result]
This holds with $100\%$ certainty. % hidden note
\begin{equation*}\label{lem:step} 1 = 1 \end{equation*}
\end{lemma*}
\begin{theorem}\label{thm:main}
For $n > 0$, we have $n^2 \ge n$. ` + attack + `
\end{theorem}
\begin{proof}Not part of the statement.\end{proof}
\end{document}`
)

func putRunJSON(t *testing.T, dir, name string, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	save(t, dir, name, string(b))
	return digest(b)
}

type runProof struct {
	challenge, goal, main, tools string
}

func stageFive(t *testing.T, dir string) string {
	t.Helper()
	return runProof{challenge, "Challenge.sample", mainLean, toolsLean}.write(t, dir)
}

func (p runProof) write(t *testing.T, dir string) string {
	t.Helper()
	save(t, dir, "01_intake/Challenge.lean", p.challenge)
	save(t, dir, mainFile, p.main)
	save(t, dir, "04_proof/Solution/Tools.lean", p.tools)
	return putRunJSON(t, dir, "05_verify/audit-receipt.json", verifier.Receipt{
		SchemaVersion: "ar-v6.audit.v1", Status: "verified", ComparatorPass: true, LeancheckerPass: true,
		SandboxBackend: "bwrap-unshare-net", SandboxEnforced: true, LeanVersion: "Lean 4", Axioms: []string{},
		ChallengePath: "01_intake/Challenge.lean", ChallengeSHA256: digest([]byte(p.challenge)),
		TargetDecl: "sample", ResolvedProofDecl: "Solution.Main.sample", ResolvedGoalDecl: p.goal,
		SolutionFiles: []verifier.FileDigest{
			{Path: "Solution/Main.lean", SHA256: digest([]byte(p.main)), LOC: strings.Count(p.main, "\n")},
			{Path: "Solution/Tools.lean", SHA256: digest([]byte(p.tools)), LOC: strings.Count(p.tools, "\n")},
		},
	})
}

type claimBinding struct{ id, label, decl string }

func saveClaims(t *testing.T, dir, hash string, bindings ...claimBinding) {
	t.Helper()
	claims := make([]map[string]string, len(bindings))
	for i, c := range bindings {
		claims[i] = map[string]string{"paper_claim_id": c.id, "tex_label": c.label, "lean_decl": c.decl, "audit_receipt_sha256": hash}
	}
	putRunJSON(t, dir, "06_paper/claim_map.json", map[string]any{"schema_version": "ar.claim_map.v1", "claims": claims})
}

func manuscript(t *testing.T, dir, hash string) {
	t.Helper()
	save(t, dir, "06_paper/paper.tex", runTeX)
	saveClaims(t, dir, hash, claimBinding{"main", "thm:main", "sample"}, claimBinding{"step", "lem:step", "Solution.Main.step"},
		claimBinding{"sample", "def:sample", "Challenge.sample"})
}

func formalReview() paper.StatementAudit {
	entry := func(label, name, file string, lo, hi int) paper.StatementAuditEntry {
		return paper.StatementAuditEntry{
			FindingID: "C1-STMT-" + label, TeXLabel: label, LeanDecl: name, LeanFile: file, LeanLineStart: lo, LeanLineEnd: hi,
			HypothesesMatch: true, QuantifiersMatch: true, ConstantsMatch: true, VacuousnessCheck: "non_vacuous",
			VacuousnessWitness: "Take n = 1.", Verdict: "PASS",
		}
	}
	return paper.StatementAudit{
		SchemaVersion: paper.StatementAuditSchema, Verdict: "APPROVE",
		Entries: []paper.StatementAuditEntry{
			entry("lem:step", "Solution.Main.step", mainFile, 4, 6),
			entry("def:sample", "Challenge.sample", "01_intake/Challenge.lean", 2, 2),
			entry("thm:main", "Solution.Main.sample", mainFile, 7, 8),
		},
		CitationSemantics: []paper.CitationOccurrenceAudit{{
			FindingID: "C1-CITE-CITE-key-L5-1", OccurrenceID: "CITE-key-L5-1", BibKey: "key", TeXLine: 5,
			CitationRole: "mathematical_claim", ClaimedFact: "A lower bound.", EvidenceQuote: "At least one.",
			SourcePDFSHA256: strings.Repeat("c", 64), PhysicalPage: 8, SemanticStatus: "verified",
		}},
		PriorFindingResolutions: []paper.PriorFindingResolution{},
	}
}

func readArchive(t *testing.T, name string) (runDocument, string) {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(name); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("insecure HTML permissions: %v %v", st, err)
	}
	html := string(b)
	for _, url := range regexp.MustCompile(`(?i)https?://[^"'\s<>]*`).FindAllString(html, -1) {
		if url != "http://www.w3.org/2000/svg" && url != "http://www.w3.org/1998/Math/MathML" {
			t.Fatalf("unexpected external URL: %q", url)
		}
	}
	if strings.Count(html, "</script>") != 2 || strings.Contains(html, "<img onerror") {
		t.Fatal("unescaped markup")
	}
	if !strings.Contains(html, `<svg id="proof-dag"`) || !strings.Contains(html, `id="claims"`) || strings.Contains(html, filepath.Dir(name)) {
		t.Fatal("missing interactive archive or leaked host path")
	}
	_, rest, ok := strings.Cut(html, "<script>const data = ")
	payload, _, terminated := strings.Cut(rest, ";\n")
	if !ok || !terminated || strings.ContainsAny(payload, "<>&\u2028\u2029") ||
		!strings.Contains(payload, `\u003c/script\u003e\u003cimg onerror=alert(1)\u003e \u0026 /*SCRIPT*/ \u003c!--\u2028\u2029--\u003e`) {
		t.Fatal("missing or unsafe script data")
	}
	var doc runDocument
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		t.Fatal(err)
	}
	return doc, payload
}

func TestGenerateRunFreshDraft(t *testing.T) {
	dir := t.TempDir()
	hash := stageFive(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "06_paper"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateRun(dir, draftPath, ""); err == nil {
		t.Fatal("draft without manuscript or claim map")
	}
	// No explorer directory, profile, build metadata or referee files exist.
	manuscript(t, dir, hash)
	file, err := GenerateRun(dir, draftPath, "")
	if err != nil || file != filepath.Join(dir, draftPath) {
		t.Fatalf("draft: %q %v", file, err)
	}
	doc, raw := readArchive(t, file)
	if !strings.Contains(raw, `"audit_status":"pending_pc"`) || strings.Contains(raw, "statement_audit_sha256") || doc.CitationSummary != nil {
		t.Fatal("draft included a review or omitted its pending status")
	}
	if doc.ChallengeSHA256 != digest([]byte(challenge)) || doc.AuditReceiptSHA256 != hash {
		t.Fatal("incorrect draft proof bindings")
	}
	checkInventory(t, doc)
	checkDraftClaims(t, doc.Claims)
}

func checkInventory(t *testing.T, doc runDocument) {
	t.Helper()
	var names []string
	for _, n := range doc.Declarations {
		names = append(names, n.Name)
	}
	if !slices.Equal(names, []string{"Challenge.sample", "Solution.Main.sample", "Solution.Main.step", "Solution.Tools.base", "Solution.Tools.unused"}) {
		t.Fatalf("incomplete inventory: %v", names)
	}
	step := doc.Declarations[2]
	wantSource := strings.Join(strings.Split(mainLean, "\n")[3:6], "\n")
	if step.Visibility != "private" || step.File != mainFile || step.LineStart != 4 || step.LineEnd != 6 ||
		step.Source != wantSource || !slices.Contains(step.Dependencies, "Solution.Tools.base") {
		t.Fatalf("incorrect private source or edges: %+v", step)
	}
	target := doc.Declarations[1]
	if doc.ResolvedProofDecl != target.Name || target.DepDepth != 3 || !slices.Equal(target.Dependencies, []string{"Challenge.sample", step.Name}) {
		t.Fatalf("incorrect target layer: %+v", target)
	}
}

func checkDraftClaims(t *testing.T, claims []runClaim) {
	t.Helper()
	if len(claims) != 3 || claims[0].LeanDecl != "Solution.Main.sample" || claims[0].LaTeX != `For $n > 0$, we have $n^2 \ge n$. `+attack ||
		claims[1].Environment != "lemma*" || claims[2].LaTeX != `A sample satisfies \(1 = 1\).` {
		t.Fatalf("claim linkage or statement bounds: %+v", claims)
	}
	for i, label := range []string{"thm:main", "lem:step", "def:sample"} {
		c := claims[i]
		if c.TeXLabel != label || c.Audit != nil || strings.Contains(c.LaTeX, `\label`) || strings.Contains(c.LaTeX, "hidden note") {
			t.Fatalf("invalid draft claim: %+v", c)
		}
	}
	if !strings.Contains(claims[1].LaTeX, `100\%`) || !strings.Contains(claims[1].LaTeX, `\end{equation*}`) {
		t.Fatal("lost nested math or escaped percent")
	}
}

func TestGenerateRunShadowedTarget(t *testing.T) {
	dir := t.TempDir()
	proof := runProof{
		challenge: "-- Frozen goal\ndef sample : Prop := True\n", goal: "sample",
		main:  strings.ReplaceAll(mainLean, "Challenge.sample", "_root_.sample"),
		tools: strings.ReplaceAll(toolsLean, "Challenge.sample", "_root_.sample"),
	}
	hash := proof.write(t, dir)
	save(t, dir, "06_paper/paper.tex", runTeX)
	definition := claimBinding{"def", "def:sample", "sample"}
	proofClaim := claimBinding{"main", "thm:main", "Solution.Main.sample"}
	saveClaims(t, dir, hash, definition, proofClaim)
	a := formalReview()
	// Both audit entries use the short name. Only the file distinguishes them.
	a.Entries[1].LeanDecl, a.Entries[2].LeanDecl = "sample", "sample"
	putRunJSON(t, dir, round2, a)
	file, err := GenerateRun(dir, indexPath, round2)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := readArchive(t, file)
	if len(doc.Claims) != 3 {
		t.Fatalf("expected two mapped and one audit-only statement, got %d", len(doc.Claims))
	}
	for i, want := range []claimBinding{definition, proofClaim} {
		c := doc.Claims[i]
		if c.LeanDecl != want.decl || c.TeXLabel != want.label || c.Audit == nil || c.Audit.StatementAuditEntry != a.Entries[i+1] {
			t.Fatalf("wrong declaration or badge for %s: %+v", want.label, c)
		}
	}
	// Even an authenticated overlay cannot supply missing claim-map coverage.
	saveClaims(t, dir, hash, definition)
	for _, audit := range []string{"", round2} {
		if _, err := GenerateRun(dir, indexPath, audit); err == nil || !strings.Contains(err.Error(), "does not cover the target") {
			t.Fatalf("definition counted as proof coverage (audit %q): %v", audit, err)
		}
	}
}

func TestGenerateRunRecursiveDependencies(t *testing.T) {
	const mutual = `mutual
  def a : Nat → Nat
    | 0 => 0
    | n + 1 => b n
  def b : Nat → Nat
    | 0 => 0
    | n + 1 => a n
end
`
	dir := t.TempDir()
	tools := strings.Replace(toolsLean, "end Solution.Tools", mutual+"end Solution.Tools", 1)
	manuscript(t, dir, runProof{challenge, "Challenge.sample", mainLean, tools}.write(t, dir))
	file, err := GenerateRun(dir, draftPath, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := readArchive(t, file)
	want := map[string]string{"Solution.Tools.a": "Solution.Tools.b", "Solution.Tools.b": "Solution.Tools.a"}
	for _, d := range doc.Declarations {
		if other, ok := want[d.Name]; ok {
			if !slices.Equal(d.RecursiveDependencies, []string{other}) || slices.Contains(d.Dependencies, other) {
				t.Fatalf("lost or cyclic DAG edge: %+v", d)
			}
			delete(want, d.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing mutual definitions: %v", want)
	}
}

func TestGenerateRunExplicitRound(t *testing.T) {
	dir := t.TempDir()
	receiptHash := stageFive(t, dir)
	manuscript(t, dir, receiptHash)
	draft, err := GenerateRun(dir, draftPath, "")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(draft)
	if err != nil {
		t.Fatal(err)
	}
	first := formalReview()
	first.Verdict = "REVISE"
	first.Entries[2].Verdict, first.Entries[2].ConstantsMatch = "FATAL", false
	first.Entries[2].VacuousnessWitness = "stale first round"
	first.CitationSemantics[0].SemanticStatus = "unsupported"
	h1 := putRunJSON(t, dir, round1, first)
	putRunJSON(t, dir, "07_referee/statement_audit.json", first)
	last := formalReview()
	last.PriorFindingResolutions = []paper.PriorFindingResolution{{PriorRound: 1, FindingID: "C1-STMT-thm:main", Status: paper.Closed, Rationale: "Rechecked: " + attack}}
	h2 := putRunJSON(t, dir, round2, last)
	for _, tc := range []struct {
		path, hash string
		audit      paper.StatementAudit
	}{{round1, h1, first}, {round2, h2, last}} {
		file, err := GenerateRun(dir, filepath.Join(dir, indexPath), tc.path)
		if err != nil {
			t.Fatal(err)
		}
		doc, payload := readArchive(t, file)
		checkInventory(t, doc)
		if doc.ChallengeSHA256 != digest([]byte(challenge)) || doc.AuditReceiptSHA256 != receiptHash {
			t.Fatal("audited index lost its Stage 5 bindings")
		}
		if doc.AuditStatus != "audited" || doc.StatementAuditSHA256 != tc.hash || doc.Verdict != tc.audit.Verdict || len(doc.Claims) != 3 {
			t.Fatalf("wrong round %s: %s / %s", tc.path, doc.StatementAuditSHA256, doc.Verdict)
		}
		for i, idx := range []int{2, 0, 1} {
			a := doc.Claims[i].Audit
			if a == nil || a.StatementAuditEntry != tc.audit.Entries[idx] {
				t.Fatalf("wrong per-claim badge: %+v", a)
			}
		}
		if !slices.Equal(doc.CitationSemantics, tc.audit.CitationSemantics) || doc.CitationSummary == nil {
			t.Fatal("missing citation semantics")
		}
		if tc.path == round2 {
			if strings.Contains(payload, h1) || strings.Contains(payload, "stale first round") || doc.Claims[0].Audit.Notes != "Rechecked: "+attack ||
				doc.Claims[1].Audit.Notes != "" || *doc.CitationSummary != (citationSummary{Verified: 1}) {
				t.Fatal("wrong review notes, citation summary or stale first-round data")
			}
		} else if *doc.CitationSummary != (citationSummary{Unsupported: 1}) {
			t.Fatal("lost negative citation review")
		}
	}
	if _, err := GenerateRun(dir, draft, round2); err == nil {
		t.Fatal("accepted absolute audited draft path")
	}
	if b, err := os.ReadFile(draft); err != nil || digest(b) != digest(original) {
		t.Fatal("publishing an index changed the draft")
	}
	if _, err := GenerateRun(dir, draftPath, ""); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(draft); err != nil || digest(b) != digest(original) {
		t.Fatal("the draft depends on referee state")
	}
}

func TestGenerateRunAuditOnlyStatements(t *testing.T) {
	dir := t.TempDir()
	manuscript(t, dir, stageFive(t, dir))
	// An additional audited label can point at an already mapped node. Never
	// overwrite the verdict on the first label or consult a sibling review.
	extraTeX := `\begin{corollary}\label{cor:again}Another claim.\end{corollary}`
	save(t, dir, "06_paper/paper.tex", strings.Replace(runTeX, `\end{document}`, extraTeX+`\end{document}`, -1))
	a := formalReview()
	extra := a.Entries[2]
	extra.FindingID, extra.TeXLabel, extra.LeanDecl = "C1-STMT-cor:again", "cor:again", "sample"
	extra.Verdict, extra.QuantifiersMatch = "FATAL", false
	a.Entries = append(a.Entries, extra)
	a.Verdict = "REVISE"
	a.CitationSemantics[0].SemanticStatus = "misattributed"
	save(t, dir, round1, "not JSON")
	save(t, dir, "07_referee/statement_audit.json", "not JSON")
	putRunJSON(t, dir, round2, a)
	file, err := GenerateRun(dir, indexPath, round2)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := readArchive(t, file)
	if len(doc.Claims) != 4 || doc.Claims[3].LeanDecl != doc.ResolvedProofDecl || doc.Claims[3].LaTeX != "Another claim." ||
		doc.Claims[3].Audit.StatementAuditEntry != extra || doc.Claims[0].Audit.Verdict != "PASS" || doc.CitationSummary.Misattributed != 1 {
		t.Fatalf("lost distinct audit-only statement: %+v", doc.Claims)
	}
}

func TestGenerateRunExternalOutput(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	manuscript(t, dir, stageFive(t, dir))
	out := filepath.Join(outside, "preview.html")
	file, err := GenerateRun(dir, out, "")
	if err != nil || file != out {
		t.Fatalf("external draft: %q %v", file, err)
	}
	putRunJSON(t, outside, round1, formalReview())
	if _, err := GenerateRun(dir, out, round1); err == nil {
		t.Fatal("read an audit from the output directory")
	}
	if doc, _ := readArchive(t, file); doc.AuditStatus != "pending_pc" {
		t.Fatal("external draft unexpectedly audited")
	}
	before, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	hash := putRunJSON(t, dir, round1, formalReview())
	if _, err := GenerateRun(dir, out, round1); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(out); err != nil || os.SameFile(before, after) {
		t.Fatal("external output was not replaced atomically")
	}
	if doc, _ := readArchive(t, out); doc.StatementAuditSHA256 != hash {
		t.Fatal("external output lost the audit")
	}
	if err := os.Symlink(out, filepath.Join(outside, "link.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(outside, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link.html", "alias/preview.html", "alias/../preview.html"} {
		if _, err := GenerateRun(dir, outside+"/"+name, ""); err == nil {
			t.Errorf("accepted external symlink %q", name)
		}
	}
	if err := os.Link(out, filepath.Join(outside, "hard.html")); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateRun(dir, out, ""); err == nil {
		t.Fatal("accepted hardlinked external output")
	}
	if doc, _ := readArchive(t, out); doc.StatementAuditSHA256 != hash {
		t.Fatal("unsafe export changed the previous archive")
	}
}

func TestGenerateRunConfinement(t *testing.T) {
	dir := t.TempDir()
	manuscript(t, dir, stageFive(t, dir))
	putRunJSON(t, dir, round1, formalReview())
	outside := t.TempDir()
	putRunJSON(t, outside, "audit.json", formalReview())
	for _, name := range []string{`back\slash.json`, "percent%.json", round1 + "\x00"} {
		if !strings.ContainsRune(name, 0) {
			putRunJSON(t, dir, name, formalReview())
		}
		if _, err := GenerateRun(dir, indexPath, name); err == nil || !strings.Contains(err.Error(), "invalid run-relative path") {
			t.Errorf("bad audit path %q not rejected by path validation: %v", name, err)
		}
	}
	for name, target := range map[string]string{"alias.json": round1, "alias-dir": "07_referee/rounds/r1", "outside": outside} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(outside, "audit.json"), filepath.Join(dir, "hard.json")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.json"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		round2, filepath.Join(dir, round1), "./" + round1, "07_referee/rounds/r1/../r1/statement_audit.json",
		"../audit.json", "outside/audit.json", "alias.json", "alias-dir/statement_audit.json", "hard.json", "pipe.json", "06_paper",
	} {
		if _, err := GenerateRun(dir, indexPath, name); err == nil {
			t.Errorf("accepted unsafe or missing audit %q", name)
		}
	}
	if err := os.Symlink(dir, filepath.Join(outside, "run")); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateRun(filepath.Join(outside, "run"), indexPath, round1); err == nil {
		t.Fatal("accepted a symlinked run root")
	}
	if err := os.Symlink("out.html", filepath.Join(dir, "link.html")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "../index.html", "outside/index.html", "alias-dir/index.html", "link.html", draftPath} {
		if _, err := GenerateRun(dir, name, round1); err == nil {
			t.Errorf("accepted unsafe output %q", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, indexPath)); !os.IsNotExist(err) {
		t.Fatal("published an index after a failed audit")
	}
}

func TestGenerateRunRejectsInvalidClaims(t *testing.T) {
	dir := t.TempDir()
	hash := stageFive(t, dir)
	save(t, dir, "06_paper/paper.tex", runTeX+`\label{tab:main}`)
	for _, tc := range []struct {
		binding claimBinding
		want    string
	}{
		{claimBinding{"step", "lem:step", "Solution.Main.step"}, "does not cover the target"},
		{claimBinding{"table", "tab:main", "Solution.Main.sample"}, "invalid or duplicate paper claim"},
	} {
		saveClaims(t, dir, hash, tc.binding)
		if _, err := GenerateRun(dir, draftPath, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("invalid binding %+v: got %v, want %s", tc.binding, err, tc.want)
		}
	}
}

func TestLinkStatementBoundaries(t *testing.T) {
	for _, env := range []string{"subequations", "flalign", "flalign*", "alignat", "alignat*", "split", "eqnarray", "eqnarray*", "displaymath", "center", "minipage", "quote"} {
		inner := `Start. \begin{` + env + `}\label{main}x\end{` + env + `} End.`
		claims := []runClaim{{TeXLabel: "main"}}
		if err := linkStatements(`\begin{theorem}`+inner+`\end{theorem}`, claims); err != nil {
			t.Fatal(err)
		}
		if claims[0].Environment != "theorem" || claims[0].LaTeX != strings.Replace(inner, `\label{main}`, "", 1) {
			t.Errorf("nested %s truncated the statement: %+v", env, claims[0])
		}
	}
	claims := []runClaim{{TeXLabel: "old"}}
	if err := linkStatements("\\begin{document}\nBefore.\nA \\label{old}paragraph.\nAfter.\n\\end{document}", claims); err != nil {
		t.Fatal(err)
	}
	if claims[0].Environment != "" || claims[0].LaTeX != "A paragraph." {
		t.Fatalf("wrong paragraph boundaries: %+v", claims[0])
	}
}

func TestLinkStatementsRejectsAmplification(t *testing.T) {
	const size = 1 << 20
	claims := make([]runClaim, maxRunSource/size+1)
	var tex strings.Builder
	tex.WriteString(`\begin{theorem}`)
	for i := range claims {
		claims[i].TeXLabel = fmt.Sprintf("thm:%d", i)
		fmt.Fprintf(&tex, `\label{%s}`, claims[i].TeXLabel)
	}
	tex.WriteString(strings.Repeat("x", size))
	tex.WriteString(`\end{theorem}`)
	if err := linkStatements(tex.String(), claims); err == nil || !strings.Contains(err.Error(), "oversized statement inventory") {
		t.Fatalf("shared statement amplification: %v", err)
	}
}

func TestGenerateRunRejectsUnboundInputs(t *testing.T) {
	for name, change := range map[string]func(*testing.T, string){
		"stale helper":         func(t *testing.T, dir string) { save(t, dir, "04_proof/Solution/Tools.lean", toolsLean+"-- changed") },
		"receipt substitution": func(t *testing.T, dir string) { manuscript(t, dir, strings.Repeat("0", 64)) },
		"commented label": func(t *testing.T, dir string) {
			save(t, dir, "06_paper/paper.tex", strings.Replace(runTeX, `\begin{theorem}\label{thm:main}`, `\begin{theorem}`, 1))
		},
		"duplicate label": func(t *testing.T, dir string) { save(t, dir, "06_paper/paper.tex", runTeX+`\label{thm:main}`) },
		"mismatched environment": func(t *testing.T, dir string) {
			save(t, dir, "06_paper/paper.tex", strings.Replace(runTeX, `\end{theorem}`, `\end{lemma}`, 1))
		},
		"unterminated environment": func(t *testing.T, dir string) {
			save(t, dir, "06_paper/paper.tex", strings.TrimSuffix(runTeX, `\end{document}`))
		},
		"invalid UTF-8": func(t *testing.T, dir string) { save(t, dir, "06_paper/paper.tex", runTeX+"\xff") },
		"oversized JSON": func(t *testing.T, dir string) {
			b, err := json.Marshal(formalReview())
			if err != nil {
				t.Fatal(err)
			}
			save(t, dir, round2, string(b)+strings.Repeat(" ", (4<<20)+1-len(b)))
		},
		"unknown citation status": func(t *testing.T, dir string) {
			a := formalReview()
			a.CitationSemantics[0].SemanticStatus = "uncertain"
			putRunJSON(t, dir, round2, a)
		},
		"audit unknown member": func(t *testing.T, dir string) {
			b, err := json.Marshal(formalReview())
			if err != nil {
				t.Fatal(err)
			}
			save(t, dir, round2, `{"extra":true,`+string(b[1:]))
		},
		"wrong schema": func(t *testing.T, dir string) {
			a := formalReview()
			a.SchemaVersion = "other"
			putRunJSON(t, dir, round2, a)
		},
		"duplicate finding ID": func(t *testing.T, dir string) {
			a := formalReview()
			a.Entries[1].FindingID = a.Entries[0].FindingID
			putRunJSON(t, dir, round2, a)
		},
		"wrong file for short target": func(t *testing.T, dir string) {
			a := formalReview()
			a.Entries[2].LeanDecl, a.Entries[2].LeanFile = "sample", "01_intake/Challenge.lean"
			putRunJSON(t, dir, round2, a)
		},
		"wrong span": func(t *testing.T, dir string) {
			a := formalReview()
			a.Entries[0].LeanLineEnd++
			putRunJSON(t, dir, round2, a)
		},
		"wrong statement": func(t *testing.T, dir string) {
			a := formalReview()
			a.Entries[0].TeXLabel = "thm:main"
			putRunJSON(t, dir, round2, a)
		},
		"duplicate badge": func(t *testing.T, dir string) {
			a := formalReview()
			dup := a.Entries[0]
			dup.FindingID = "different ID"
			a.Entries = append(a.Entries, dup)
			putRunJSON(t, dir, round2, a)
		},
		"hardlinked output": func(t *testing.T, dir string) {
			if err := os.Link(filepath.Join(dir, indexPath), filepath.Join(dir, "other.html")); err != nil {
				t.Fatal(err)
			}
		},
		"hardlinked tex": func(t *testing.T, dir string) {
			if err := os.Link(filepath.Join(dir, "06_paper/paper.tex"), filepath.Join(dir, "alias")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			manuscript(t, dir, stageFive(t, dir))
			putRunJSON(t, dir, round2, formalReview())
			save(t, dir, indexPath, "previous archive")
			change(t, dir)
			if _, err := GenerateRun(dir, indexPath, round2); err == nil {
				t.Fatal("accepted invalid input")
			}
			if b, err := os.ReadFile(filepath.Join(dir, indexPath)); err != nil || string(b) != "previous archive" {
				t.Fatal("failed export damaged the previous archive")
			}
		})
	}
}
