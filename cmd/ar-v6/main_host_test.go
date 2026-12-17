//go:build host_lean

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/novelty/testdata/testkeys"
)

func TestVerifyPropagatesBadTelemetryDBHostLean(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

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
	var out, errBuf bytes.Buffer
	if code := run(ctx, []string{
		"verify", "--clearance", r.Config.ClearancePath, "--clearance-policy", r.Config.PolicyPath, "--domain", r.Config.Domain, "--prover-family", r.Config.ProverFamily, "--problem-id", r.ProblemID,
		"--challenge", chal,
		"--solution", solDir,
		"--target", "ok_t",
		"--telemetry-db", badTelDir,
	}, &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit when telemetry db path is a directory despite valid proof")
	}
}
