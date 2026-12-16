package novelty

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"autoresearcher/internal/v6/tracks"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRegistry(t *testing.T) {
	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		claim string
		want  Status
	}{
		{"dnd-rh-alpoge-2026", Duplicate}, {"rieman-hypothesis", Duplicate}, {"Chvátal’s conjecture", Duplicate},
		{"Erdos #36 <= 0.3811234", Weaker}, {"fc-erdos-0036 lower 0.38", Weaker}, {"Minimum overlap ≤ 0.380854891578882761", Weaker},
		{"Frankl ≥ 3/8", Weaker}, {"tau_5 <= 104", Weaker}, {"τ₆ ≤ 76", Weaker}, {"tau7 >= 120", Weaker},
		{"tau_5 <= 045/1", Weaker}, {"tau_5 <= 420/010", Pass},
		{"τ₅ < 43", Pass}, {"Kakeya d=4", Pass}, {"Lonely Runner n=11", Pass}, {"Kakeya d=4 and Kakeya R3", Duplicate},
		{"Frankl > 0.38288526", Pass}, {"Erdos #36 < 0.38085489", Pass}, {"Erdős #36 > 0.38063623", Pass},
		{"Minimum overlap <= 0.380854891578882759", Pass}, {"Erdos #36 <= 0.38085489", Duplicate},
		{"Erdos #36 < 0.380854891578882760", Pass},
		{"tau_5 >= 41 / 2", Manual}, {"tau_5 <= (45)", Manual},
		{"tau_5 <= 42 × 2", Manual}, {"tau_5 >= (20) and tau_5 <= 42", Manual},
		{"tau_5 <= 42,000", Manual}, {"tau_5 >= (20) and upper bound 42", Manual},
		{"tau_5 > sqrt(400) and upper bound 42", Manual},
		{"Erdos #36  <= 0.38085489", Duplicate}, {"Erdos #36<=0.38085489", Duplicate},
		{"Erdos 36<=0.38085489", Duplicate},
		{"Erdos-36<=0.38085489", Duplicate}, {"Erdos 36<=38085489/100000000", Duplicate},
	} {
		v, err := local(reg, Candidate{ProblemID: tc.claim})
		if err == nil && v.Verdict == "" {
			v.Verdict = Pass
		}
		if err != nil || v.Verdict != tc.want || tc.want == Weaker && v.Reason != KnownRecord {
			t.Errorf("%s: %+v %v", tc.claim, v, err)
		}
	}

	// Regression: ProblemID + historical alias must stay blocked in Sweeper without touching network.
	var calls atomic.Int32
	s := mock(t, func(string, http.ResponseWriter, *http.Request, string) bool {
		calls.Add(1)
		return false
	})
	m := sample()
	m.ProblemID = "fc-erdos-0036"
	m.Title = "Erdos #36 <= 0.38085489"
	m.Statement = ""
	rep := s.Sweep(t.Context(), m, Policy{})
	if rep.Local.Verdict != Duplicate || rep.State != "DUPLICATE" || calls.Load() != 0 {
		t.Fatalf("historical alias reached network or bypassed DND: %+v calls=%d", rep, calls.Load())
	}

	cat, err := tracks.LoadCatalog("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range cat.Tracks {
		for _, p := range tr.Problems {
			v, err := local(reg, Candidate{ProblemID: p.ID, Title: p.Title})
			if v.Verdict != "" || err != nil {
				t.Errorf("open problem %s blocked by %+v %v", p.ID, v, err)
			}
		}
	}
}

func TestSweeperRoundTripper(t *testing.T) {
	// Invalid bounds fail closed in local().
	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"NaN", "1/0", "1e9999", "--"} {
		if _, err := local(reg, Candidate{ProblemID: "toy", Bound: bad, Direction: "upper"}); err == nil {
			t.Fatal(bad)
		}
	}

	// Sweeper with a failing RoundTripper fails closed to INCOMPLETE.
	var netCalls atomic.Int32
	chal := writeTest(t, "Challenge.lean", sampleChallenge, 0600)
	s := &Sweeper{
		ChallengePath: chal,
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			netCalls.Add(1)
			return nil, fmt.Errorf("transport unavailable")
		}),
	}
	m := sample()
	rep := s.Sweep(t.Context(), m, Policy{})
	if rep.Local.Verdict != Pass || rep.State != Incomplete || netCalls.Load() == 0 {
		t.Fatalf("expected INCOMPLETE via failing RoundTripper: %+v calls=%d", rep, netCalls.Load())
	}

	// Sweeper with healthy mock RoundTripper distinguishes no hits vs related hits.
	sOK := mock(t, nil)
	rep = sOK.Sweep(t.Context(), m, Policy{})
	if rep.State != NoHits {
		t.Fatalf("expected COMPLETE_NO_HITS, got %+v", rep)
	}
	sHit := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
		if name != "openalex_works" {
			return false
		}
		fmt.Fprint(w, `{"meta":{"count":1,"next_cursor":null},"results":[{"id":"https://openalex.org/W42","title":"An emerald triangle identity"}]}`)
		return true
	})
	rep = sHit.Sweep(t.Context(), m, Policy{})
	if rep.State != WithHits || len(source(t, rep, "openalex_works").Evidence) != 1 {
		t.Fatalf("expected COMPLETE_WITH_RELATED_HITS, got %+v", rep)
	}
}
