package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/pipeline"
	"autoresearcher/internal/v6/verifier"
)

func scriptAt(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	mustOK(t, os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script+"\n"), 0700))
	return path
}

func recordedRunner(t *testing.T, x exampleRun) RunnerConfig {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("ARG_LOG", filepath.Join(bin, "arguments"))
	ar := scriptAt(t, bin, "pipeline tool", `printf '%s\n' "$@" > "$ARG_LOG"
if [ "$1" = proof-run ]; then exec sleep 30; fi`)
	return RunnerConfig{ARBin: ar, ClearancePolicy: x.policy, LeanRoot: filepath.Join(bin, "lean root"), TelemetryDB: filepath.Join(bin, "guard.db"), PaperCommand: ar}
}

func recordedArgs(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	path := os.Getenv("ARG_LOG")
	for {
		data, _ := os.ReadFile(path)
		if string(data) == strings.Join(want, "\n")+"\n" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("argv mismatch: %q, want %q", data, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLocalCommandsStopAndRejectExtraStages(t *testing.T) {
	x := newExample(t)
	cfg := recordedRunner(t, x)
	a := NewLocalCLIAdapter(cfg)
	t.Cleanup(a.Close)
	l := Launch{ID: x.id, RunDir: x.path(""), Stage: "admit", Cap: Budget{8, 240}, Budget: Budget{2, 10}}
	mustOK(t, a.Start(t.Context(), l))
	recordedArgs(t, "admit", "--run-dir", l.RunDir, "--clearance-policy", x.policy)
	l.Stage = "proof-run"
	mustOK(t, a.Start(t.Context(), l))
	equal(t, a.Running(x.id), true)
	recordedArgs(t, "proof-run", "--run-dir", l.RunDir, "--clearance-policy", x.policy, "--lean-root", cfg.LeanRoot, "--telemetry-db", cfg.TelemetryDB, "--max-waves-override", "2", "--max-wall-minutes-override", "10")
	wantErr(t, a.Start(t.Context(), l), errRunner)
	mustOK(t, a.Stop(t.Context(), x.id))
	equal(t, a.Running(x.id), false)
	wantErr(t, a.Stop(t.Context(), x.id), errRunner)
	for _, b := range []Budget{{-1, 1}, {9, 1}, {1, -1}, {1, 241}} {
		l.Budget = b
		wantErr(t, a.Start(t.Context(), l), ErrInvalidBudget)
	}
	for _, stage := range []string{"publish", "proof-run --worker-cmd", "pipeline-check", ""} {
		l.Stage = stage
		wantErr(t, a.Start(t.Context(), l), ErrInvalidRecord)
	}
}

func TestAdapterCapabilitiesAndConfiguration(t *testing.T) {
	x := newExample(t)
	cfg := recordedRunner(t, x)
	l := Launch{ID: x.id, RunDir: x.path(""), Stage: "proof-run"}
	ro := ReadOnlyAdapter{}
	wantErr(t, ro.Start(t.Context(), l), errRunner)
	wantErr(t, ro.Stop(t.Context(), x.id), errRunner)
	a := NewLocalCLIAdapter(RunnerConfig{})
	wantErr(t, a.Start(t.Context(), l), errRunner)
	equal(t, len(a.Capabilities().Stages), 0)
	a = NewLocalCLIAdapter(RunnerConfig{ClearancePolicy: x.policy})
	wantErr(t, a.Start(t.Context(), l), errRunner)
	l.Stage = "paper-run"
	wantErr(t, a.Start(t.Context(), l), errRunner)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	h := NewHerdrAdapter(cfg)
	defer h.Close()
	l.Stage = "proof-run"
	wantErr(t, h.Start(t.Context(), l), errRunner)
	equal(t, h.Capabilities().Mode, "active")
	equal(t, len(h.Capabilities().Stages), 2)
	scriptAt(t, bin, "hc", "exit 1")
	scriptAt(t, bin, "hc-space", "exit 1")
	equal(t, len(h.Capabilities().Stages), 3)
	l.Stage = "admit"
	mustOK(t, h.Start(t.Context(), l))
	for _, c := range []Capabilities{ro.Capabilities(), a.Capabilities(), h.Capabilities()} {
		b, err := json.Marshal(c)
		mustOK(t, err)
		noLeak(t, b)
	}
}

// Offline, signed Stage 1–3 fixture with the pipeline's real proof/receipt
// layout. Stage 6 must be checked by pipeline.Check, not the Studio scanner.
func completePaperFixture(t *testing.T, x exampleRun) {
	t.Helper()
	x.paper(t)
	x.json(t, metaFile, pipeline.RunMeta{Status: "proved", WallMinutes: 1, ProverFamily: x.signed.P.ProverFamily})
	x.json(t, auditFile, verifier.Receipt{SchemaVersion: "ar-v6.audit.v1", Status: "verified", SandboxBackend: "bwrap-unshare-net", SandboxEnforced: true,
		ComparatorPass: true, LeancheckerPass: true, LeanVersion: "Lean 4", ChallengePath: admission.ChallengePath, ChallengeSHA256: x.signed.P.ChallengeSHA256,
		TargetDecl: exampleTarget, ChallengeDecl: "Example.square", ResolvedGoalDecl: "Example.square", ResolvedProofDecl: exampleTarget,
		SolutionFiles: []verifier.FileDigest{{Path: "Solution/Core/Main.lean", SHA256: x.digest(t, mainSolution), LOC: 5}}, Axioms: []string{}, TimestampUTC: time.Now().UTC().Format(time.RFC3339)})
	x.write(t, pdfFile, "%PDF-1.7\n"+strings.Repeat("x", 1025)+"\n%%EOF\n")
	x.write(t, explorerFile, x.signed.P.ChallengeSHA256)
	x.json(t, claimsFile, pipeline.ClaimMap{SchemaVersion: "ar.claim_map.v1", Claims: []pipeline.Claim{{PaperClaimID: "main", TeXLabel: "thm:1", LeanDecl: exampleTarget, AuditReceiptSHA256: x.digest(t, auditFile)}}})
	x.json(t, buildFile, pipeline.BuildMeta{SchemaVersion: "ar.paper_build.v1", PaperTeXSHA256: x.digest(t, texFile), PaperPDFSHA256: x.digest(t, pdfFile), ExplorerHTMLSHA256: x.digest(t, explorerFile), TableChecks: []pipeline.TableCheck{}})
	x.bindReviews(t)
}

func TestPaperRequiresStageSixCheck(t *testing.T) {
	x := newExample(t)
	completePaperFixture(t, x)
	cfg := recordedRunner(t, x)
	a := NewLocalCLIAdapter(cfg)
	defer a.Close()
	l := Launch{ID: x.id, RunDir: x.path(""), Stage: "paper-run"}
	report, err := pipeline.Check(t.Context(), pipeline.CheckOptions{RunDir: l.RunDir, PolicyPath: x.policy, ThroughStage: 6})
	mustOK(t, err)
	equal(t, report.Status, "PASS")
	mustOK(t, a.Start(t.Context(), l))
	recordedArgs(t, "--run-dir", l.RunDir, "--no-external-publish")
	x.write(t, pdfFile, "%PDF-bad")
	wantErr(t, a.Start(t.Context(), l), errConflict)
}

func testControls(t *testing.T, x exampleRun) (*controls, User) {
	t.Helper()
	a := testAuth(t)
	owner := createTestUser(t, a, "owner", RoleOwner)
	adapter := NewLocalCLIAdapter(recordedRunner(t, x))
	t.Cleanup(adapter.Close)
	return &controls{scanner: scannerAt(t, x.dir, x.policy), db: a.db, runner: adapter}, owner
}

func TestRestartFreshOrChildPreservesParent(t *testing.T) {
	x := newExample(t)
	c, u := testControls(t, x)
	ctx := t.Context()
	act := runAction{id: x.id, actor: u.ID, action: "restart"}
	got, err := c.act(ctx, act)
	mustOK(t, err)
	equal(t, got, actionResult{RunID: x.id})
	equal(t, c.runner.Running(x.id), true)
	x.proof(t)
	x.write(t, "01_intake/nested/note.md", "original")
	before := x.digest(t, admission.ProblemPath)
	proof := x.digest(t, auditFile)
	for _, suffix := range []string{"-r1", "-r2"} {
		child, err := c.act(ctx, act)
		mustOK(t, err)
		equal(t, child, actionResult{RunID: x.id + suffix, RequiresAdmission: true})
		equal(t, c.runner.Running(x.id), false)
		assertChild(t, c, x, child.RunID)
	}
	equal(t, x.digest(t, admission.ProblemPath), before)
	equal(t, x.digest(t, auditFile), proof)
	wantEvents(t, c.db, AuditUserCreated, AuditStageRestarted, AuditChildRunScaffolded, AuditStageRestarted, AuditChildRunScaffolded, AuditStageRestarted)
}

func assertChild(t *testing.T, c *controls, x exampleRun, child string) {
	t.Helper()
	out, err := c.scan(t.Context(), child)
	mustOK(t, err)
	equal(t, out.ParentRunID, x.id)
	equal(t, out.Eligible, false)
	equal(t, out.Stages, [7]string{"complete", "missing", "missing", "missing", "missing", "missing", "missing"})
	dir := filepath.Join(x.dir, child)
	entries, err := os.ReadDir(dir)
	mustOK(t, err)
	equal(t, len(entries), 1)
	equal(t, entries[0].Name(), "01_intake")
	p, err := admission.LoadProblem(dir)
	mustOK(t, err)
	equal(t, p.RunID, child)
	p.RunID = x.id
	parent, err := admission.LoadProblem(x.path(""))
	mustOK(t, err)
	if !reflect.DeepEqual(p, parent) {
		t.Fatal("child changed closed intake fields")
	}
	b, err := os.ReadFile(filepath.Join(dir, "01_intake/nested/note.md"))
	mustOK(t, err)
	equal(t, string(b), "original")
}

func TestOnlyTopLevelRunIDChanges(t *testing.T) {
	raw := `{ "metadata": {"run_id":"parent"}, "run_id" : "parent", "title":"parent" }`
	got, err := withRunID([]byte(raw), "parent-r1")
	mustOK(t, err)
	equal(t, string(got), `{ "metadata": {"run_id":"parent"}, "run_id" : "parent-r1", "title":"parent" }`)
	_, err = withRunID([]byte(`{"metadata":{"run_id":"parent"}}`), "child")
	wantErr(t, err, errConflict)
}

func TestScaffoldFailureLeavesNoVisibleChild(t *testing.T) {
	x := newExample(t)
	c, u := testControls(t, x)
	x.write(t, metaFile, `{"status":"budget_exhausted"}`)
	act := runAction{id: x.id, actor: u.ID, action: "restart"}
	mustOK(t, os.Symlink("Challenge.lean", x.path("01_intake/alias")))
	_, err := c.act(t.Context(), act)
	wantErr(t, err, errArtifact)
	mustOK(t, os.Remove(x.path("01_intake/alias")))
	_, err = c.db.sql.Exec(`CREATE TRIGGER reject_lineage BEFORE INSERT ON run_lineage BEGIN SELECT RAISE(ABORT,'injection'); END;`)
	mustOK(t, err)
	_, err = c.act(t.Context(), act)
	if err == nil {
		t.Fatal("expected lineage failure")
	}
	entries, err := os.ReadDir(x.dir)
	mustOK(t, err)
	equal(t, len(entries), 1)
	wantEvents(t, c.db, AuditUserCreated)
}

func TestRunnerCancellationAndClose(t *testing.T) {
	x := newExample(t)
	cfg := recordedRunner(t, x)
	a := NewLocalCLIAdapter(cfg)
	l := Launch{ID: x.id, RunDir: x.path(""), Stage: "proof-run"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	wantErr(t, a.Start(ctx, l), context.Canceled)
	mustOK(t, a.Start(t.Context(), l))
	a.Close()
	equal(t, a.Running(x.id), false)
	wantErr(t, a.Start(t.Context(), l), errRunner)
}
