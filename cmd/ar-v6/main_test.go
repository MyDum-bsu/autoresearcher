package main

import (
	"autoresearcher/internal/novelty/testdata/testkeys"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMissingRedTeamNoAttempt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Challenge.lean")
	if err := os.WriteFile(path, []byte("def target : Prop := True"), 0600); err != nil {
		t.Fatal(err)
	}
	args := testkeys.MissingVote(t, path)
	receipt, db := path+".receipt", path+".db"
	args = append(args, "--solution", dir, "--receipt", receipt, "--telemetry-db", db)
	if cmdVerify(t.Context(), args) != 2 {
		t.Fatal("did not block")
	}
	for _, f := range []string{db, receipt} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatal(f, err)
		}
	}
}
func TestCLITrackAndLoopDryRun(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "tel.db")

	if code := run(ctx, []string{"--help"}); code != 0 {
		t.Fatalf("--help exited %d", code)
	}
	if code := run(ctx, []string{"track", "check-dup", "Riemann Hypothesis"}); code == 0 {
		t.Fatalf("expected Riemann Hypothesis to be blocked")
	}
	if code := run(ctx, []string{"track", "check-dup", "Lonely Runner n=11"}); code != 0 {
		t.Fatalf("expected Lonely Runner n=11 to be allowed, got %d", code)
	}
	if code := run(ctx, []string{"track", "list", "--json"}); code != 0 {
		t.Fatalf("track list --json exited %d", code)
	}
	if code := run(ctx, []string{"loop", "--track", "track1", "--max-waves", "1", "--dry-run", "--telemetry-db", dbPath}); code != 0 {
		t.Fatalf("loop dry-run exited %d", code)
	}

	// Verify graceful stop-file short-circuits cleanly.
	stopFile := filepath.Join(tmp, "STOP")
	if err := os.WriteFile(stopFile, []byte("pause\n"), 0o644); err != nil {
		t.Fatalf("write stop file: %v", err)
	}
	if code := run(ctx, []string{"loop", "--track", "track2", "--infinite", "--stop-file", stopFile, "--telemetry-db", dbPath}); code != 0 {
		t.Fatalf("loop stop-file exited %d", code)
	}

	if code := run(ctx, []string{"telemetry", "report", "--db", dbPath, "--json"}); code != 0 {
		t.Fatalf("telemetry report exited %d", code)
	}

	// P1-10: Explicitly supplied unwritable/invalid --telemetry-db must propagate error even if verification succeeds.
	badTelDir := filepath.Join(tmp, "not_a_db_file")
	if err := os.MkdirAll(badTelDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	chal := filepath.Join(tmp, "Challenge.lean")
	solDir := filepath.Join(tmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatalf("mkdir sol: %v", err)
	}
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatalf("write chal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatalf("write sol: %v", err)
	}
	r := testkeys.Lean(t, chal, "ok_t", "test")
	if code := run(ctx, []string{
		"verify", "--clearance", r.Config.ClearancePath, "--clearance-policy", r.Config.PolicyPath, "--domain", r.Config.Domain, "--prover-family", r.Config.ProverFamily, "--problem-id", r.ProblemID,
		"--challenge", chal,
		"--solution", solDir,
		"--target", "ok_t",
		"--telemetry-db", badTelDir,
	}); code == 0 {
		t.Fatalf("expected non-zero exit when telemetry db path is a directory despite valid proof")
	}
}
