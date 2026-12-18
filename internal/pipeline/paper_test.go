package pipeline

import (
	"os"
	"strings"
	"testing"

	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty/testdata/testkeys"
)

func TestTableCensusAndExecution(t *testing.T) {
	t.Parallel()
	f := legacyComplete(t)
	r := checkedArchiveProof(t, f)
	must(t, r.audit())
	base := artifact[BuildMeta](t, f, buildPath)
	for name, tex := range map[string]string{
		"also unlabeled":  paperTeX + `\begin{table}no checks\end{table}`,
		"starred":         paperTeX + `\begin{table*}hidden\end{table*}`,
		"spaced":          paperTeX + `\begin{ table }hidden\end{ table }`,
		"center":          paperTeX + `\begin{center}\begin{tabular}{r}9\end{tabular}\end{center}`,
		"figure":          paperTeX + `\begin{figure}\begin{tabular}{l}1\end{tabular}\end{figure}`,
		"input":           paperTeX + `\input{extra.tex}`,
		"include":         paperTeX + `\include{extra}`,
		"multi-label":     strings.Replace(paperTeX, `\label{tab:points}`, `\label{tab:points}\label{tab:other}`, 1),
		"non-table label": strings.Replace(paperTeX, `\label{tab:points}`, `\label{points}`, 1),
		"empty suffix":    strings.Replace(paperTeX, `\label{tab:points}`, `\label{tab:}`, 1),
		"commented label": strings.Replace(paperTeX, `\label{tab:points}`, `%\label{tab:points}`, 1),
		"escaped percent": paperTeX + `\% \begin{table}\end{table}`,
		"nested table":    strings.TrimSuffix(paperTeX, `\end{table}`) + `\begin{table}\end{table}\end{table}`,
		"truncated table": paperTeX + `\begin{table}`,
		"table mismatch":  strings.Replace(paperTeX, "1 & 10", "1 & 11", 1),
		"missing checks":  paperTeX + `\begin{table}\label{tab:other}\end{table}`,
		"commented claim": strings.Replace(paperTeX, `\label{thm:main}`, `%\label{thm:main}`, 1),
		"escaped label":   strings.Replace(paperTeX, `\label{thm:main}`, `\\label{thm:main}`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			// Rebind the TeX: a stale build hash is not evidence of a table check.
			b := base
			b.PaperTeXSHA256 = digest([]byte(tex))
			f.Put(t, texPath, []byte(tex))
			testkeys.Write(t, f.Path(buildPath), b)
			err := r.paper()
			if err == nil || name == "table mismatch" && !strings.Contains(err.Error(), "table check failed") {
				t.Fatal(err)
			}
		})
	}
	f.Put(t, texPath, []byte(paperTeX))
	for _, checks := range [][]TableCheck{
		{}, {{"grid", metric, "tab:unknown"}}, {{"wrong", metric, "tab:points"}}, {{"grid", "", "tab:points"}},
		{{"grid", "06_paper/../06_paper/metrics.json", "tab:points"}}, {{"grid", "07_referee/metrics.json", "tab:points"}},
	} {
		b := base
		b.TableChecks = checks
		testkeys.Write(t, f.Path(buildPath), b)
		if r.paper() == nil {
			t.Fatal("accepted invalid table checks", checks)
		}
	}
	testkeys.Write(t, f.Path(buildPath), base)
	must(t, r.paper())
	// End-to-end Stage 6 rejection, including real metrics replay.
	data := strings.Replace(string(load(t, f.Path(metric))), `"expected":"10"`, `"expected":"9"`, 1)
	f.Put(t, metric, []byte(data))
	runCheck(t, f, 7, 6, archive(t, f, f.P.TargetDecl))
}

func TestClaimAndBuildBindings(t *testing.T) {
	t.Parallel()
	f := legacyComplete(t)
	r := checkedArchiveProof(t, f)
	must(t, r.audit())
	m := artifact[ClaimMap](t, f, claimsPath)
	c := m.Claims[0]
	for _, claims := range [][]Claim{
		{}, {c, c}, {{"", c.TeXLabel, c.LeanDecl, c.AuditReceiptSHA256}},
		{{c.PaperClaimID, "unknown", c.LeanDecl, c.AuditReceiptSHA256}},
		{{c.PaperClaimID, "tab:points", c.LeanDecl, c.AuditReceiptSHA256}},
		{{c.PaperClaimID, c.TeXLabel, "Solution.Main.reflexive", c.AuditReceiptSHA256}},
		{{c.PaperClaimID, c.TeXLabel, c.LeanDecl, "fake"}},
		{c, {"other", c.TeXLabel, "unknown", c.AuditReceiptSHA256}},
	} {
		testkeys.Write(t, f.Path(claimsPath), ClaimMap{m.SchemaVersion, claims})
		if r.paper() == nil {
			t.Fatal("accepted invalid claims", claims)
		}
	}
	testkeys.Write(t, f.Path(claimsPath), m)
	for name, data := range map[string]string{
		pdfPath: "%PDF-1.0\n%%EOF", htmlPath: "html without hash", texPath: paperTeX + "\n% changed",
	} {
		old := load(t, f.Path(name))
		f.Put(t, name, []byte(data))
		if r.paper() == nil {
			t.Fatal(name)
		}
		f.Put(t, name, old)
	}
	must(t, r.paper())
}

func TestTwoIndependentReviews(t *testing.T) {
	t.Parallel()
	f := legacyComplete(t)
	r := checkedArchiveProof(t, f)
	must(t, r.audit())
	must(t, r.paper())
	formal := artifact[FormalistAudit](t, f, formalistPath)
	siam := artifact[RefereeAudit](t, f, refereePath)
	for name, change := range map[string]func(*FormalistAudit, *RefereeAudit){
		"formalist is prover": func(a *FormalistAudit, _ *RefereeAudit) {
			a.FormalistFamily, a.Model = f.P.ProverFamily, f.P.ProverModel
		},
		"referee is prover":     func(_ *FormalistAudit, b *RefereeAudit) { b.RefereeFamily, b.Model = f.P.ProverFamily, f.P.ProverModel },
		"wrong formalist model": func(a *FormalistAudit, _ *RefereeAudit) { a.Model = siam.Model },
		"wrong referee model":   func(_ *FormalistAudit, b *RefereeAudit) { b.Model = "untrusted" },
		"same session":          func(a *FormalistAudit, b *RefereeAudit) { b.SessionID = a.SessionID },
		"empty session":         func(a *FormalistAudit, _ *RefereeAudit) { a.SessionID = " " },
		"different tex":         func(a *FormalistAudit, _ *RefereeAudit) { a.PaperTeXSHA256 = a.PaperPDFSHA256 },
		"different pdf":         func(_ *FormalistAudit, b *RefereeAudit) { b.PaperPDFSHA256 = b.PaperTeXSHA256 },
		"different claims":      func(a *FormalistAudit, _ *RefereeAudit) { a.ClaimMapSHA256 = a.PaperTeXSHA256 },
		"different proof":       func(_ *FormalistAudit, b *RefereeAudit) { b.AuditReceiptSHA256 = b.ClaimMapSHA256 },
		"wrong report":          func(a *FormalistAudit, b *RefereeAudit) { a.ReportSHA256 = b.ReportSHA256 },
		"not approved":          func(a *FormalistAudit, _ *RefereeAudit) { a.Verdict = "REVISE" },
		"not ready":             func(_ *FormalistAudit, b *RefereeAudit) { b.Verdict = "REVISE" },
		"token mismatch":        func(_ *FormalistAudit, b *RefereeAudit) { b.Verdict = "APPROVED_FOR_ARCHIVE" },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := formal, siam
			change(&a, &b)
			testkeys.Write(t, f.Path(formalistPath), a)
			testkeys.Write(t, f.Path(refereePath), b)
			if r.referee() == nil {
				t.Fatal("accepted inconsistent reviews")
			}
		})
	}
	testkeys.Write(t, f.Path(formalistPath), formal)
	checkVerdictLines(t, f, r, siam)
	siam.Verdict = "APPROVED_FOR_ARCHIVE"
	bindReport(t, f, siam, "Final verdict: **APPROVED_FOR_ARCHIVE**.")
	must(t, r.referee())
	must(t, os.Remove(f.Path(refereePath)))
	runCheck(t, f, 7, 7, archive(t, f, f.P.TargetDecl))
	bindReport(t, f, siam, "Verdict: APPROVED_FOR_ARCHIVE")
	for _, body := range []string{strings.Repeat("z", 199), "x" + strings.Repeat(" ", 249)} {
		f.Put(t, defensePath, []byte(body))
		if err := r.referee(); err == nil || !strings.Contains(err.Error(), "short defense") {
			t.Fatal("short or padded defense accepted", err)
		}
	}
}

func checkVerdictLines(t *testing.T, f *runfixture.Run, r *run, siam RefereeAudit) {
	t.Helper()
	for _, text := range []string{"NOT_READY_FOR_ARXIV", "NOT READY_FOR_ARXIV", "Verdict: REJECT ... READY_FOR_ARXIV",
		"Verdict: MAJOR REVISION\nFinal verdict: READY_FOR_ARXIV",
		"Verdict: REJECT\nFinal verdict: READY_FOR_ARXIV", "Verdict: READY_FOR_ARXIV\nVerdict: READY_FOR_ARXIV"} {
		bindReport(t, f, siam, text)
		if err := r.referee(); err == nil || !strings.Contains(err.Error(), "missing SIAM approval verdict") {
			t.Fatal("accepted a non-unique or negated verdict", text, err)
		}
	}
	bindReport(t, f, siam, "Editorial verdict: READY_FOR_ARXIV.")
	a := artifact[FormalistAudit](t, f, formalistPath)
	for _, text := range []string{"Verdict: REJECT", "Verdict: HOLD\nVerdict: APPROVE", "Not APPROVE"} {
		f.Put(t, formalistReport, []byte(text))
		a.ReportSHA256 = digest([]byte(text))
		testkeys.Write(t, f.Path(formalistPath), a)
		if err := r.referee(); err == nil || !strings.Contains(err.Error(), "formalist") {
			t.Fatal("accepted rejecting formalist report", err)
		}
	}
	f.Put(t, formalistReport, []byte("Verdict: APPROVE"))
	a.ReportSHA256 = digest([]byte("Verdict: APPROVE"))
	testkeys.Write(t, f.Path(formalistPath), a)
}

func TestUnsupportedTeX(t *testing.T) {
	for _, env := range []string{"tabular", "tabularx", "tabulary", "longtable", "sidewaystable", "wraptable", "supertabular", "tblr", "threeparttable"} {
		for _, suffix := range []string{"", "*"} {
			if _, err := indexTeX(`\begin{` + env + suffix + `}`); err == nil {
				t.Fatal("untracked table", env, suffix)
			}
		}
	}
	for _, cmd := range []string{`\table`, `\tabular`, `\input`, `\include`} {
		if _, err := indexTeX(cmd); err == nil {
			t.Fatal(cmd)
		}
		_, err := indexTeX("% " + cmd + "\n" + paperTeX)
		must(t, err)
	}
}

func bindReport(t testing.TB, f *runfixture.Run, siam RefereeAudit, text string) {
	t.Helper()
	siam.ReportSHA256 = digest([]byte(text))
	f.Put(t, refereeReport, []byte(text))
	testkeys.Write(t, f.Path(refereePath), siam)
}
