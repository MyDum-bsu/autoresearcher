package telemetry

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"autoresearcher/internal/novelty"
	legacy "autoresearcher/internal/v6/telemetry"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

func TestLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "telemetry.db")
	original, err := legacy.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	track := "demo"
	id := "Toy <script> | sample"
	_, err = original.LogEvent(t.Context(), legacy.Event{RunID: "demo", Track: track, ProblemID: id, Stage: "verify", TokensIn: 23, TokensOut: 12, CostUSD: 0.5, ReplLatencyMS: 10, ComparatorPass: true})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		t.Fatal(err)
	}
	clear := novelty.SearchFunc(func(context.Context, []string) ([]novelty.Paper, error) { return nil, nil })
	screen := func(track, id string, lit novelty.Literature) Gate {
		g, err := s.Screen(t.Context(), reg, track, novelty.Candidate{ProblemID: id}, lit)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	blocked := screen("other", "tau_7 <= 500", nil)
	screen(track, "Riemann Hypothesis", nil)
	screen(track, id, nil)
	g := screen(track, id, clear)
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
	if err != nil || old.TotalEvents != 1 {
		t.Fatal("legacy events changed", err)
	}
}

func TestConcurrentEvents(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	reg, _ := tracks.LoadDNDRegistry("")
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := s.Screen(t.Context(), reg, "track", novelty.Candidate{ProblemID: "RH"}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, err := s.Stats()
	if err != nil || r.Total.Duplicate != 6 {
		t.Fatal(r, err)
	}
	for _, bad := range []string{"", "   ", ":memory:", "file:memdb1?mode=memory"} {
		if s2, err := Open(bad); err == nil {
			s2.Close()
			t.Fatalf("expected non-persistent path %q to be rejected", bad)
		}
	}
}
