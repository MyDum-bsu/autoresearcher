package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/paper"
	"autoresearcher/internal/pipeline"
	"autoresearcher/internal/v6/verifier"
)

func TestPaperCommandSurface(t *testing.T) {
	for _, cmd := range []string{"paper-run", "paper-override-sign", "proof-profile", "bib-verify", "pdf-lint"} {
		for _, extra := range [][]string{nil, {"--runner-cmd", "/bin/true"}, {"--worker-cmd", "/bin/true"}, {"--run-dir", "missing", "--clearance-policy", "missing", "extra"}} {
			var stderr bytes.Buffer
			if code := Run(t.Context(), append([]string{cmd}, extra...), io.Discard, &stderr); code != 2 {
				t.Fatalf("%s %v -> %d: %s", cmd, extra, code, stderr.String())
			}
		}
	}
	args := []string{"paper-run", "--run-dir", "missing", "--clearance-policy", "missing"}
	for _, n := range []string{"0", "4", "-1"} {
		if code := Run(t.Context(), append(args, "--max-rounds", n), io.Discard, io.Discard); code != 2 {
			t.Fatalf("accepted budget %s", n)
		}
	}
	for _, venue := range []string{"", "math-optimization", "ml-theory", "formal-math", "theory-cs", "ml-conference", "unknown"} {
		var stderr bytes.Buffer
		code := Run(t.Context(), append(args, "--venue-profile", venue, "--credentials-env", "missing", "--json", "--stop-after-draft"), io.Discard, &stderr)
		invalid := venue == "theory-cs" || venue == "ml-conference" || venue == "unknown"
		if code != 2 || strings.Contains(stderr.String(), "unknown venue profile") != invalid {
			t.Fatalf("venue %s: %d %s", venue, code, stderr.String())
		}
	}
	for _, outcome := range []string{paper.ReadyForArXiv, paper.ArchiveOnly, paper.AdvanceToContour3, paper.AdvanceToPC, "OTHER"} {
		var stderr bytes.Buffer
		code := Run(t.Context(), []string{"paper-override-sign", "--run-dir", "missing", "--clearance-policy", "missing", "--target-outcome", outcome, "--rationale", "", "--json"}, io.Discard, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), "rationale") {
			t.Fatalf("override %s: %d %s", outcome, code, stderr.String())
		}
	}
}

func paperCLIFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) []byte {
		b, err := novelty.Canonical(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const solutionPath = "04_proof/Solution/Main.lean"
	chal := []byte("namespace Challenge\ndef test : Prop := True\nend Challenge\n")
	sol := []byte("namespace Solution.Main\ntheorem test : Challenge.test := by trivial\nend Solution.Main\n")
	v := verifier.Receipt{SchemaVersion: "ar-v6.audit.v1", Status: "verified", TargetDecl: "test", ChallengeDecl: "Challenge.test", ChallengePath: "Challenge.lean", ChallengeSHA256: runfixture.Hash(chal), LeanVersion: "Lean 4", ResolvedGoalDecl: "Challenge.test", ResolvedProofDecl: "Solution.Main.test", ComparatorPass: true, LeancheckerPass: true, SandboxBackend: "bwrap-unshare-net", SandboxEnforced: true, Axioms: []string{}, SolutionFiles: []verifier.FileDigest{{Path: "Solution/Main.lean", SHA256: runfixture.Hash(sol), LOC: 3}}}
	raw := encode(v)
	write("legacy/Challenge.lean", chal)
	write("legacy/Solution/Main.lean", sol)
	write("legacy/audit-receipt.json", raw)
	write("legacy/showcase.json", []byte(`{"title":"Example","formula":"x^2"}`))
	write("01_intake/Challenge.lean", chal)
	write("01_intake/source_extracts.md", []byte("A bibliographic mention."))
	write(solutionPath, sol)
	write("05_verify/audit-receipt.json", raw)
	cm := pipeline.ClaimMap{SchemaVersion: "ar.claim_map.v1", Claims: []pipeline.Claim{{PaperClaimID: "test", TeXLabel: "thm:main", LeanDecl: "test", AuditReceiptSHA256: runfixture.Hash(raw)}}}
	write("06_paper/claim_map.json", encode(cm))
	write("06_paper/paper.tex", []byte(`\begin{theorem}\label{thm:main}True.\end{theorem}\cite{one}`))
	write("06_paper/references.bib", []byte(`@article{one,title={Reflexivity},author={Smith},year={2020},doi={10.1234/example}}`))
	write("07_referee/rounds/r1/statement_audit.json", encode(paper.StatementAudit{SchemaVersion: paper.StatementAuditSchema, Verdict: "APPROVE", Entries: []paper.StatementAuditEntry{{FindingID: "C1-STMT-thm:main", TeXLabel: "thm:main", LeanDecl: "Solution.Main.test", LeanFile: solutionPath, LeanLineStart: 2, LeanLineEnd: 2, Verdict: "PASS"}}}))
	return dir
}

func TestExploreRunAndLegacyCLI(t *testing.T) {
	dir := paperCLIFixture(t)
	const audit = "07_referee/rounds/r1/statement_audit.json"
	for _, tc := range []struct {
		args   []string
		marker string
	}{
		{[]string{"--dir", filepath.Join(dir, "legacy"), "--out", filepath.Join(dir, "old.html")}, "Solution.Main.test"},
		{[]string{"--dir", filepath.Join(dir, "legacy"), "--out", filepath.Join(dir, "preview"), "--showcase", filepath.Join(dir, "legacy/showcase.json")}, "Example"},
		{[]string{"--run-dir", dir, "--out", "06_paper/explorer/draft.html"}, `"audit_status":"pending_pc"`},
		{[]string{"--run-dir", dir, "--out", filepath.Join(t.TempDir(), "final.html"), "--statement-audit", audit}, `"audit_status":"audited"`},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(t.Context(), append([]string{"explore"}, tc.args...), &stdout, &stderr); code != 0 {
			t.Fatalf("%v: %s", tc.args, stderr.String())
		}
		data, err := os.ReadFile(strings.TrimSpace(stdout.String()))
		if err != nil || !bytes.Contains(data, []byte(tc.marker)) {
			t.Fatalf("%v: %v, missing %s", tc.args, err, tc.marker)
		}
	}
	for _, args := range [][]string{{"--dir", dir, "--run-dir", dir}, {"--run-dir", dir, "--showcase", "a"}, {"--dir", dir, "--statement-audit", audit}, {"--run-dir", dir, "--statement-audit", "../outside"}} {
		if code := Run(t.Context(), append([]string{"explore", "--out", "file.html"}, args...), io.Discard, io.Discard); code == 0 {
			t.Fatalf("unsafe explore flags: %v", args)
		}
	}
	for _, marker := range []string{"build_meta.json", ".paper_run.lock"} {
		t.Run(marker, func(t *testing.T) {
			dir := paperCLIFixture(t)
			if err := os.WriteFile(filepath.Join(dir, "06_paper", marker), []byte("managed"), 0600); err != nil {
				t.Fatal(err)
			}
			blocked := func(out, reason string) {
				t.Helper()
				var stderr bytes.Buffer
				code := Run(t.Context(), []string{"explore", "--run-dir", dir, "--out", out}, io.Discard, &stderr)
				if code == 0 || !strings.Contains(stderr.String(), reason) {
					t.Fatalf("%s: %d %s", out, code, stderr.String())
				}
				if !filepath.IsAbs(out) {
					out = filepath.Join(dir, out)
				}
				if _, err := os.Lstat(out); !os.IsNotExist(err) {
					t.Fatalf("unexpected output %s: %v", out, err)
				}
			}
			for _, stage := range []string{"01_intake", "05_verify", "07_referee"} {
				blocked(stage+"/export.html", "frozen research stage")
				blocked(filepath.Join(dir, stage, "export.html"), "frozen research stage")
			}
			for _, out := range []string{"06_paper/explorer/draft.html", "./06_paper/explorer/draft.html", "06_paper/explorer/index.html"} {
				blocked(out, "paper-run manages this viewer")
			}
			if _, err := os.Lstat(filepath.Join(dir, "06_paper/explorer")); !os.IsNotExist(err) {
				t.Fatalf("unexpected viewer directory: %v", err)
			}
		})
	}
}

func TestPaperDiagnosticsDoNotMutateBuild(t *testing.T) {
	dir := paperCLIFixture(t)
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"proof-profile", "--run-dir", dir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	var profile paper.ProofProfile
	if novelty.Decode(stdout.Bytes(), &profile) != nil || profile.ResolvedProofDecl != "Solution.Main.test" {
		t.Fatal("invalid proof profile")
	}
	for _, status := range []int{200, 404} {
		transport := rtFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "api.crossref.org" {
				t.Fatal("unexpected lookup")
			}
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"message":{"DOI":"10.1234/example","title":["Reflexivity"],"author":[{"family":"Smith"}],"published":{"date-parts":[[2020]]}}}`))}, nil
		})
		stdout.Reset()
		code, err := RunResult(t.Context(), []string{"bib-verify", "--run-dir", dir, "--json"}, &stdout, &stderr, transport)
		var b paper.BibVerification
		if err != nil || novelty.Decode(stdout.Bytes(), &b) != nil || len(b.Occurrences) != 1 || status == 200 && (code != 0 || len(b.Findings) != 0) || status == 404 && (code != 3 || len(b.Findings) != 1 || b.Findings[0].Code != paper.C0BibPhantom) {
			t.Fatalf("lookup %d: %d %v %s", status, code, err, stdout.String())
		}
	}
	t.Setenv("PATH", t.TempDir())
	if code, err := RunResult(t.Context(), []string{"pdf-lint", "--run-dir", dir, "--json"}, io.Discard, &stderr, nil); code != 2 || !errors.Is(err, paper.ErrMissingTool) {
		t.Fatalf("missing tool: %d %v", code, err)
	}
	if err := os.Truncate(filepath.Join(dir, "06_paper/paper.tex"), 0); err != nil {
		t.Fatal(err)
	}
	if code, err := RunResult(t.Context(), []string{"pdf-lint", "--run-dir", dir}, io.Discard, &stderr, nil); code != 2 || err == nil || !strings.Contains(err.Error(), "diagnostic file 06_paper/paper.tex") {
		t.Fatalf("empty diagnostic file: %d %v", code, err)
	}
	for _, name := range []string{"proof_profile.json", "bib_verification.json", "paper.pdf", "pdf_visual_lint.json"} {
		if _, err := os.Lstat(filepath.Join(dir, "06_paper", name)); !os.IsNotExist(err) {
			t.Fatal("diagnostic wrote", name)
		}
	}
}
