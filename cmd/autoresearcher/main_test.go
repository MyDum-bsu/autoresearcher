package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMissingRedTeamNoAttempt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Challenge.lean")
	if err := os.WriteFile(path, []byte("def target : Prop := True"), 0600); err != nil {
		t.Fatal(err)
	}
	args := testkeys.MissingVote(t, path)
	receipt, db := path+".receipt", path+".db"
	args = append(args, "--solution", t.TempDir(), "--receipt", receipt, "--db", db)
	var out bytes.Buffer
	if code, err := run(t.Context(), append([]string{"verify"}, args...), &out); err != nil || code != 2 || !bytes.Contains(out.Bytes(), []byte("signature")) {
		t.Fatal(code, err, out.String())
	}
	if _, err := os.Stat(receipt); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	s, err := telemetry.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := s.Stats()
	if err != nil || r.Total.LeanAttempts != 0 {
		t.Fatal(r, err)
	}
}

func TestCLI(t *testing.T) {
	tmp := t.TempDir()
	db := filepath.Join(tmp, "run.db")
	var out bytes.Buffer
	var netCalls atomic.Int32
	prevTransport := sweepTransport
	sweepTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		netCalls.Add(1)
		return nil, errors.New("offline test transport")
	})
	t.Cleanup(func() { sweepTransport = prevTransport })

	call := func(want int, cmd string, args ...string) {
		t.Helper()
		out.Reset()
		code, err := run(t.Context(), append([]string{cmd, "--db", db}, args...), &out)
		if err != nil || code != want {
			t.Fatal(code, err, out.String())
		}
	}
	receipt := filepath.Join(tmp, "receipt.json")
	call(2, "verify", "--domain", "general-math", "--challenge", "missing", "--solution", "missing", "--target", "sample", "--receipt", receipt, "--problem-id", "tau_6", "--bound", "77", "--direction", "upper")
	if _, err := os.Stat(receipt); !os.IsNotExist(err) {
		t.Fatal("reached verifier after rejection")
	}
	call(2, "novelty-check", "--domain", "general-math", "--offline", "synthetic result")
	if netCalls.Load() != 0 {
		t.Fatalf("offline novelty-check triggered %d outbound requests", netCalls.Load())
	}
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
	if _, err := run(t.Context(), []string{"stats", "--db", db, "--html", db}, &out); err == nil {
		t.Fatal("allowed database overwrite")
	}
	// Regression: trailing flag after positional claim must fail closed without touching Sweeper transport.
	netCalls.Store(0)
	if code, err := run(t.Context(), []string{"novelty-check", "--db", db, "private claim", "--offline"}, &out); err == nil || code != 1 || netCalls.Load() != 0 {
		t.Fatalf("allowed trailing flag leak: code=%d err=%v netCalls=%d", code, err, netCalls.Load())
	}
	// Regression: swallowed flag value (--track --offline or repeated --track --offline --track demo) must fail closed.
	for _, badArgs := range [][]string{
		{"novelty-check", "--db", db, "--track", "--offline", "private claim"},
		{"novelty-check", "--db", db, "--track", "--offline", "--track", "demo", "private claim"},
	} {
		if code, err := run(t.Context(), badArgs, &out); err == nil || code != 1 || netCalls.Load() != 0 {
			t.Fatalf("allowed swallowed flag leak %v: code=%d err=%v netCalls=%d", badArgs, code, err, netCalls.Load())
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
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solDir, "--target", "sample", "--receipt", solFile, "--problem-id", "synthetic"}, &out); err == nil || code != 1 {
		t.Fatalf("allowed receipt inside solution dir: code=%d err=%v", code, err)
	}
	hardLinkReceipt := filepath.Join(tmp, "hardlink-receipt.json")
	if err := os.Link(solFile, hardLinkReceipt); err != nil {
		t.Fatal(err)
	}
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solDir, "--target", "sample", "--receipt", hardLinkReceipt, "--problem-id", "synthetic"}, &out); err == nil || code != 1 {
		t.Fatalf("allowed hard-linked receipt overwrite: code=%d err=%v", code, err)
	}
	solSymlink := filepath.Join(tmp, "SolutionLink")
	if err := os.Symlink(solDir, solSymlink); err != nil {
		t.Fatal(err)
	}
	if code, err := run(t.Context(), []string{"verify", "--db", db, "--challenge", filepath.Join(tmp, "Challenge.lean"), "--solution", solSymlink, "--target", "sample", "--receipt", hardLinkReceipt, "--problem-id", "synthetic"}, &out); err == nil || code != 1 {
		t.Fatalf("allowed hard-linked receipt overwrite via symlinked solution root: code=%d err=%v", code, err)
	}
	// Regression: transient :memory: DB must be rejected.
	if code, err := run(t.Context(), []string{"novelty-check", "--db", ":memory:", "--offline", "synthetic"}, &out); err == nil || code != 1 {
		t.Fatalf("allowed :memory: DB: code=%d err=%v", code, err)
	}
	// Online novelty-check uses Sweeper with sweepTransport and fails closed on transport error.
	netCalls.Store(0)
	call(2, "novelty-check", "--domain", "general-math", "--public-search-terms", "convex duality", "synthetic-transport-check")
	if netCalls.Load() == 0 {
		t.Fatal("expected Sweeper to invoke http.RoundTripper")
	}
}
