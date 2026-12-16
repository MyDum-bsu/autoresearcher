package novelty

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/v6/tracks"
)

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
		called := false
		lit := SearchFunc(func(context.Context, []string) ([]Paper, error) { called = true; return nil, nil })
		v, err := Check(t.Context(), reg, Candidate{ProblemID: tc.claim}, lit)
		if err != nil || v.Verdict != tc.want || called != (tc.want == Pass) || tc.want == Weaker && v.Reason != KnownRecord {
			t.Errorf("%s: %+v %v, search=%v", tc.claim, v, err, called)
		}
	}
	// Regression: ProblemID + historical alias must stay blocked (no DND bypass).
	if v, err := Check(t.Context(), reg, Candidate{ProblemID: "fc-erdos-0036", Title: "Erdos #36 <= 0.38085489"}, SearchFunc(func(context.Context, []string) ([]Paper, error) {
		t.Error("historical alias reached arXiv")
		return nil, nil
	})); err != nil || v.Verdict != Duplicate {
		t.Fatalf("expected Duplicate for ProblemID+historical alias, got %+v %v", v, err)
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

func TestLiterature(t *testing.T) {
	reg, _ := tracks.LoadDNDRegistry("")
	c := Candidate{ProblemID: "toy", Title: "An emerald triangle identity"}
	for _, tc := range []struct {
		hits []Paper
		err  error
		want Status
	}{
		{nil, errors.New("timeout"), Manual}, {[]Paper{{"id", "Something else", "A related topic"}}, nil, Manual},
		{[]Paper{{"id", c.Title, "abstract"}}, nil, Duplicate}, {[]Paper{{"id", "Identities", "We prove an emerald triangle identity."}}, nil, Duplicate},
	} {
		v, err := Check(t.Context(), reg, c, SearchFunc(func(context.Context, []string) ([]Paper, error) { return tc.hits, tc.err }))
		if err != nil || v.Verdict != tc.want {
			t.Fatalf("%+v %v", v, err)
		}
	}
	for _, bad := range []string{"NaN", "1/0", "1e9999", "--"} {
		if _, err := Check(t.Context(), reg, Candidate{ProblemID: "toy", Bound: bad, Direction: "upper"}, nil); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestArXiv(t *testing.T) {
	const start = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/">`
	for _, body := range []string{
		"<html/>",
		start + "</feed>",
		start + "<totalResults>0</totalResults></feed>",
		start + "<opensearch:totalResults/></feed>",
		start + "<opensearch:totalResults> </opensearch:totalResults></feed>",
		start + "<opensearch:totalResults>1</opensearch:totalResults></feed>",
		start + "<opensearch:totalResults>1</opensearch:totalResults><opensearch:totalResults>0</opensearch:totalResults></feed>",
		start + "<opensearch:totalResults>0</opensearch:totalResults><entry/></feed>",
	} {
		if _, err := parseFeed(strings.NewReader(body)); err == nil {
			t.Fatal(body)
		}
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		q := r.URL.Query()
		if q.Get("search_query") != `all:"two words" AND all:"alpha"` || q.Get("sortBy") != "submittedDate" || q.Get("sortOrder") != "descending" {
			t.Error(q)
		}
		if calls == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, start+`<opensearch:totalResults>1</opensearch:totalResults><entry><id>https://arxiv.org/abs/1234.56789</id><title>Test</title><summary>Found</summary></entry></feed>`)
	}))
	defer srv.Close()
	a := NewArXiv()
	a.interval = time.Millisecond
	a.endpoint = srv.URL
	hits, err := a.Search(t.Context(), []string{"two words", "alpha"})
	if err != nil || len(hits) != 1 || hits[0].Abstract != "Found" {
		t.Fatal(hits, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Search(ctx, []string{"two words", "alpha"}); err == nil {
		t.Fatal("ignored cancellation")
	}
	// Context cancellation while waiting for another in-flight request's semaphore.
	a.sem <- struct{}{}
	shortCtx, shortCancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
	defer shortCancel()
	if _, err := a.Search(shortCtx, []string{"two words"}); err == nil {
		t.Fatal("ignored context while waiting for semaphore")
	}
	<-a.sem
}
