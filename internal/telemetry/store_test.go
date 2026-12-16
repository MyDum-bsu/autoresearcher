package telemetry

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/verifier"
)

func TestLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "telemetry.db")
	original, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	track := "demo"
	id := "Toy <script> | sample"
	_, err = original.LogEvent(t.Context(), Event{RunID: "demo", Track: track, ProblemID: id, Stage: "verify", TokensIn: 23, TokensOut: 12, CostUSD: 0.5, ReplLatencyMS: 10, ComparatorPass: true})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	record := func(track, id string, verdict novelty.Status) Gate {
		t.Helper()
		g, err := s.RecordGate(track, id, novelty.NoveltyVerdict{Verdict: verdict}, false)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	blocked := record("other", "tau_7 <= 500", novelty.Weaker)
	record(track, "Riemann Hypothesis", novelty.Duplicate)
	record(track, id, novelty.Manual)
	g := record(track, id, novelty.Pass)
	if g.Verdict != novelty.Pass {
		t.Fatal(g)
	}
	if err := s.RecordSearch(g, Usage{SorryBefore: 5, SorryAfter: 2, LeanAttempts: 3, WallMS: 450}, true); err != nil {
		t.Fatal(err)
	}
	receipt := verifier.Receipt{TargetDecl: "toy", ChallengeSHA256: "abc", ElapsedMS: 500, Status: "verified", SandboxEnforced: true, ComparatorPass: true, LeancheckerPass: true}
	blocked.Verdict = novelty.Pass
	if err := s.RecordVerification(blocked, receipt, Usage{}); err == nil {
		t.Fatal("accepted forged pass")
	}
	for range 2 {
		if err := s.RecordVerification(g, receipt, Usage{TokensIn: 8, CostUSD: 0.25}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	m := r.Total
	if len(r.Tracks) != 2 || len(r.Candidates) != 3 || len(r.Trend) == 0 || m.TokensIn != 39 || m.TokensOut != 12 || m.WallMS < 1460 || m.CostUSD != 1 || m.LeanAttempts != 6 || m.SorryBurned != 3 || m.Verified != 1 || m.DeadEnds != 1 || m.Passed != 1 || m.Duplicate != 1 || m.Weaker != 1 || m.Manual != 1 || m.CostPerVerified == nil || *m.CostPerVerified != 1 {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(r.HTML(), "<script>") || strings.Contains(r.Markdown(), "| sample") || !strings.Contains(r.HTML(), r.SVG()) {
		t.Fatal("unsafe report")
	}
	var doc struct {
		XMLName xml.Name `xml:"svg"`
	}
	if err := xml.Unmarshal([]byte(r.SVG()), &doc); err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	old, err := original.Report(t.Context())
	if err != nil || old.TotalEvents != 1 || old.ProvedLemmas != 0 {
		t.Fatal("legacy events changed", err)
	}
}

func TestConcurrentEvents(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := s.RecordGate("track", "RH", novelty.NoveltyVerdict{Verdict: novelty.Duplicate}, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, err := s.Stats()
	if err != nil || r.Total.Duplicate != 6 {
		t.Fatal(r, err)
	}
}

func TestInvalidPaths(t *testing.T) {
	for _, bad := range []string{"", "   ", ":memory:", " :memory: ", "file:memdb1?mode=memory",
		"FiLe:/tmp/uri.db", "sqlite://db", "input\x00name", "db?mode=memory", t.TempDir()} {
		if s2, err := Open(bad); err == nil {
			s2.Close()
			t.Fatalf("expected non-persistent path %q to be rejected", bad)
		}
	}
}

func TestOpenPreservesInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-sqlite.db")
	const data = "not a SQLite database\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, filepath.Join(path, "nested.db")} {
		if s, err := Open(name); err == nil {
			s.Close()
			t.Fatalf("unexpectedly opened %q", name)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != data {
		t.Fatalf("invalid file changed on open: %q, err = %v", got, err)
	}
}
