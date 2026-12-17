//go:build host_lean

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
)

func TestCLIVerifyHostLean(t *testing.T) {
	tmp := t.TempDir()
	db := filepath.Join(tmp, "run.db")
	var out bytes.Buffer

	call := func(want int, cmd string, args ...string) {
		t.Helper()
		out.Reset()
		code, err := run(t.Context(), append([]string{cmd, "--db", db}, args...), &out)
		if err != nil || code != want {
			t.Fatal(code, err, out.String())
		}
	}

	call(2, "verify", "--domain", "general-math", "--challenge", "missing", "--solution", "missing", "--target", "sample", "--receipt", filepath.Join(tmp, "receipt.json"), "--problem-id", "tau_6", "--bound", "77", "--direction", "upper")
	call(2, "novelty-check", "--domain", "general-math", "--offline", "synthetic result")

	chal := filepath.Join(tmp, "Verified.lean")
	sol := filepath.Join(tmp, "Solution.lean")
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef sample : Prop := True\nend Challenge\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sol, []byte("import Challenge\nnamespace Solution\ntheorem sample : True := trivial\nend Solution\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := testkeys.Lean(t, chal, "sample", "toy")
	call(0, "verify", append(r.Config.VerifyArgs(r.Track, r.ProblemID), "--challenge", chal, "--target", "sample", "--solution", sol)...)
	call(0, "stats", "--json", "--markdown", db+".md", "--html", db+".html", "--svg", db+".svg")
	var report telemetry.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Total.Manual != 1 || report.Total.Passed != 1 || report.Total.Weaker != 1 || report.Total.LeanAttempts != 1 || report.Total.Offline != 1 {
		t.Fatal(err, out.String())
	}
	for _, ext := range []string{".md", ".html", ".svg"} {
		if st, err := os.Stat(db + ext); err != nil || st.Size() == 0 {
			t.Fatal(ext, err)
		}
	}
}
