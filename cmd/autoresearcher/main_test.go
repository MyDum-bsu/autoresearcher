package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/telemetry"
)

func TestCLI(t *testing.T) {
	tmp := t.TempDir()
	db := filepath.Join(tmp, "run.db")
	var out bytes.Buffer
	lit := novelty.SearchFunc(func(context.Context, []string) ([]novelty.Paper, error) { return nil, nil })
	call := func(want int, cmd string, args ...string) {
		out.Reset()
		code, err := run(t.Context(), append([]string{cmd, "--db", db}, args...), &out, lit)
		if err != nil || code != want {
			t.Fatal(code, err, out.String())
		}
	}
	receipt := filepath.Join(tmp, "receipt.json")
	call(2, "verify", "--challenge", "missing", "--solution", "missing", "--target", "sample", "--receipt", receipt, "--problem-id", "tau_6", "--bound", "77", "--direction", "upper")
	if _, err := os.Stat(receipt); !os.IsNotExist(err) {
		t.Fatal("reached verifier after rejection")
	}
	call(2, "novelty-check", "--offline", "synthetic result")
	call(0, "novelty-check", "--keywords", "toy,example", "synthetic result")
	call(0, "stats", "--json", "--markdown", db+".md", "--html", db+".html", "--svg", db+".svg")
	var report telemetry.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Total.Manual != 1 || report.Total.Passed != 1 || report.Total.Weaker != 1 || report.Total.LeanAttempts != 0 {
		t.Fatal(err, out.String())
	}
	for _, ext := range []string{".md", ".html", ".svg"} {
		if st, err := os.Stat(db + ext); err != nil || st.Size() == 0 {
			t.Fatal(ext, err)
		}
	}
	if _, err := run(t.Context(), []string{"stats", "--db", db, "--html", db}, &out, lit); err == nil {
		t.Fatal("allowed database overwrite")
	}
	// Regression: trailing flag after positional claim must fail closed without touching arXiv.
	netCalled := false
	guardLit := novelty.SearchFunc(func(context.Context, []string) ([]novelty.Paper, error) {
		netCalled = true
		return nil, nil
	})
	if code, err := run(t.Context(), []string{"novelty-check", "--db", db, "private claim", "--offline"}, &out, guardLit); err == nil || code != 1 || netCalled {
		t.Fatalf("allowed trailing flag leak: code=%d err=%v netCalled=%v", code, err, netCalled)
	}
	// Regression: swallowed flag value (--track --offline or repeated --track --offline --track demo) must fail closed.
	for _, badArgs := range [][]string{
		{"novelty-check", "--db", db, "--track", "--offline", "private claim"},
		{"novelty-check", "--db", db, "--track", "--offline", "--track", "demo", "private claim"},
	} {
		if code, err := run(t.Context(), badArgs, &out, guardLit); err == nil || code != 1 || netCalled {
			t.Fatalf("allowed swallowed flag leak %v: code=%d err=%v netCalled=%v", badArgs, code, err, netCalled)
		}
	}
	// Regression: --receipt inside Solution directory or hard-linked (including via symlinked Solution root) must be rejected.
	solDir := filepath.Join(tmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	solFile := filepath.Join(solDir, "Main.lean")
	if err := os.WriteFile(solFile, []byte("-- keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solDir, "--target", "sample", "--receipt", solFile, "--problem-id", "synthetic"}, &out, lit); err == nil || code != 1 {
		t.Fatalf("allowed receipt inside solution dir: code=%d err=%v", code, err)
	}
	hardLinkReceipt := filepath.Join(tmp, "hardlink-receipt.json")
	if err := os.Link(solFile, hardLinkReceipt); err != nil {
		t.Fatal(err)
	}
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solDir, "--target", "sample", "--receipt", hardLinkReceipt, "--problem-id", "synthetic"}, &out, lit); err == nil || code != 1 {
		t.Fatalf("allowed hard-linked receipt overwrite: code=%d err=%v", code, err)
	}
	solSymlink := filepath.Join(tmp, "SolutionLink")
	if err := os.Symlink(solDir, solSymlink); err != nil {
		t.Fatal(err)
	}
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solSymlink, "--target", "sample", "--receipt", hardLinkReceipt, "--problem-id", "synthetic"}, &out, lit); err == nil || code != 1 {
		t.Fatalf("allowed hard-linked receipt overwrite via symlinked solution root: code=%d err=%v", code, err)
	}
	// Regression: transient :memory: DB must be rejected.
	if code, err := run(t.Context(), []string{"novelty-check", "--db", ":memory:", "--offline", "synthetic"}, &out, lit); err == nil || code != 1 {
		t.Fatalf("allowed :memory: DB: code=%d err=%v", code, err)
	}
}
