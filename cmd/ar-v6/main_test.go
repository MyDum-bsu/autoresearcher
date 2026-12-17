package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoresearcher/internal/novelty/testdata/testkeys"
)

func TestCompatShimLineCountAndDeprecation(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) >= 40 {
		t.Fatalf("cmd/ar-v6/main.go must be < 40 LOC, got %d", len(lines))
	}
	var out, errBuf bytes.Buffer
	if code := run(t.Context(), []string{"version"}, &out, &errBuf); code != 0 {
		t.Fatalf("version exited %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "autoresearcher 0.1.0.dev0") {
		t.Fatalf("unexpected version stdout: %q", out.String())
	}
	errLines := strings.Split(strings.TrimSpace(errBuf.String()), "\n")
	if len(errLines) != 1 || !strings.Contains(errLines[0], "deprecated") {
		t.Fatalf("expected 1-line deprecation notice on stderr, got %q", errBuf.String())
	}
}

func TestMissingRedTeamNoAttempt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Challenge.lean")
	if err := os.WriteFile(path, []byte("def target : Prop := True"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := testkeys.MissingVote(t, path)
	receipt, db := path+".receipt", path+".db"
	args = append(args, "--solution", t.TempDir(), "--receipt", receipt, "--telemetry-db", db)
	var out, errBuf bytes.Buffer
	if run(t.Context(), append([]string{"verify"}, args...), &out, &errBuf) != 2 {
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

	call := func(args ...string) int {
		var out, errBuf bytes.Buffer
		return run(ctx, args, &out, &errBuf)
	}

	if code := call("--help"); code != 0 {
		t.Fatalf("--help exited %d", code)
	}
	if code := call("track", "check-dup", "Riemann Hypothesis"); code == 0 {
		t.Fatalf("expected Riemann Hypothesis to be blocked")
	}
	if code := call("track", "check-dup", "Lonely Runner n=11"); code != 0 {
		t.Fatalf("expected Lonely Runner n=11 to be allowed, got %d", code)
	}
	if code := call("track", "list", "--json"); code != 0 {
		t.Fatalf("track list --json exited %d", code)
	}
	if code := call("loop", "--track", "track1", "--max-waves", "1", "--dry-run", "--telemetry-db", dbPath); code != 0 {
		t.Fatalf("loop dry-run exited %d", code)
	}

	stopFile := filepath.Join(tmp, "STOP")
	if err := os.WriteFile(stopFile, []byte("pause\n"), 0o644); err != nil {
		t.Fatalf("write stop file: %v", err)
	}
	if code := call("loop", "--track", "track2", "--infinite", "--stop-file", stopFile, "--telemetry-db", dbPath); code != 0 {
		t.Fatalf("loop stop-file exited %d", code)
	}

	if code := call("telemetry", "report", "--db", dbPath, "--json"); code != 0 {
		t.Fatalf("telemetry report exited %d", code)
	}

	// Reject user-supplied --verifier-bin override on publish and compress.
	if code := call("publish", "--verifier-bin", "/tmp/stub.sh", "--challenge", "c", "--solution", "s", "--target", "t", "--out", "o"); code != 2 {
		t.Fatalf("expected exit 2 on --verifier-bin override in publish, got %d", code)
	}
	if code := call("compress", "--verifier-bin", "/tmp/stub.sh", "--challenge", "c", "--solution", "s", "--target", "t", "--out", "o"); code != 2 {
		t.Fatalf("expected exit 2 on --verifier-bin override in compress, got %d", code)
	}

	// Explicitly supplied unwritable/invalid --telemetry-db must propagate error even if verification succeeds.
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
	if code := call(
		"verify", "--clearance", r.Config.ClearancePath, "--clearance-policy", r.Config.PolicyPath, "--domain", r.Config.Domain, "--prover-family", r.Config.ProverFamily, "--problem-id", r.ProblemID,
		"--challenge", chal,
		"--solution", solDir,
		"--target", "ok_t",
		"--telemetry-db", badTelDir,
	); code == 0 {
		t.Fatalf("expected non-zero exit when telemetry db path is a directory despite valid proof")
	}
}
