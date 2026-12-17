package novelty

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Table-driven wire cases exercise the real adapter, paging, redaction and
// classification without re-running unrelated registries for every response.
// Full-sweep tests below separately cover routing, caps and signed eligibility.
func exerciseWire(t *testing.T, s *Sweeper, m CandidateManifest, name string) (SourceResult, string) {
	t.Helper()
	p := Policy{RequireAlphaXiv: name == "alphaxiv_mcp"}
	if err := m.Validate(); err != nil || !slices.Contains(RequiredSources(m, p), name) {
		t.Fatalf("invalid wire fixture for %s: %v", name, err)
	}
	keys, err := s.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	result := SourceResult{Name: name, EffectiveStatus: "failed", Evidence: []Evidence{}}
	a := adapter{ctx: t.Context(), s: s, m: m, p: p, keys: keys, SourceResult: &result}
	a.execute(searchTerms(m))
	state, _ := classify(Pass, []SourceResult{result})
	return result, state
}

func TestOpenAlexPacingAcrossAdapters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var starts []time.Time
		s := &Sweeper{Transport: providerRT(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			starts = append(starts, time.Now())
			mu.Unlock()
			return nil, errors.New("offline fixture")
		})}
		var wg sync.WaitGroup
		for _, name := range []string{"openalex_works", "openalex_arxiv", "openalex_citations"} {
			wg.Go(func() {
				m := sample()
				m.ParentWorkDOIs = []string{"10.1234/abc"}
				a := adapter{ctx: t.Context(), s: s, m: m, SourceResult: &SourceResult{Name: name}}
				a.execute(m.PublicSearchTerms)
			})
		}
		wg.Wait()
		if len(starts) != 3 || starts[1].Sub(starts[0]) != 150*time.Millisecond || starts[2].Sub(starts[1]) != 150*time.Millisecond {
			t.Fatalf("unexpected request starts: %v", starts)
		}
		other := &Sweeper{}
		start := time.Now()
		if other.paceOpenAlex(t.Context()) != nil || !time.Now().Equal(start) {
			t.Fatal("pacing leaked across sweepers")
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		if err := s.paceOpenAlex(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("pacing ignored deadline", err)
		}
		unused := &Sweeper{}
		if err := unused.paceOpenAlex(ctx); !errors.Is(err, context.DeadlineExceeded) || !unused.nextOpenAlex.IsZero() {
			t.Fatal("canceled request consumed a pacing slot")
		}
	})
}

func TestSemanticScholarPacingAcrossEndpoints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const pace = 1150 * time.Millisecond
		const papers = "https://api.semanticscholar.org/graph/v1/paper/"
		var mu sync.Mutex
		var starts []time.Time
		s := &Sweeper{Transport: providerRT(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			starts = append(starts, time.Now())
			mu.Unlock()
			w := httptest.NewRecorder()
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/graph/v1/paper/first":
				fmt.Fprint(w, `{"paperId":"first"}`)
			case r.URL.Query().Get("offset") == "1":
				fmt.Fprint(w, `{"total":2,"data":[{"paperId":"second"}]}`)
			default:
				fmt.Fprint(w, `{"total":2,"next":1,"data":[{"paperId":"first"}]}`)
			}
			return w.Result(), nil
		})}
		start := time.Now()
		a := adapter{ctx: t.Context(), s: s, s2Key: "s2-fixture-value", SourceResult: &SourceResult{}}
		if err := a.semanticScholar("topic"); err != nil {
			t.Fatal(err)
		}
		// semanticScholar samples one page. Request the next explicitly while
		// another adapter competes for the same host's slot without a key.
		var wg sync.WaitGroup
		wg.Go(func() {
			var page struct {
				Data []map[string]string `json:"data"`
			}
			err := a.getJSON(papers+"search?query=topic&offset=1", nil, &page)
			if err != nil || len(page.Data) != 1 || page.Data[0]["paperId"] != "second" {
				t.Error("unexpected second page", page, err)
			}
		})
		wg.Go(func() {
			b := adapter{ctx: t.Context(), s: s, SourceResult: &SourceResult{}}
			if _, err := b.request(papers+"first", nil, nil, nil); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		if len(starts) != 3 || !starts[0].Equal(start) || starts[1].Sub(starts[0]) != pace || starts[2].Sub(starts[1]) != pace {
			t.Fatalf("unexpected request starts: %v", starts)
		}

		now := time.Now()
		other := &Sweeper{}
		if other.paceSemanticScholar(t.Context()) != nil || !time.Now().Equal(now) {
			t.Fatal("pacing leaked across sweepers")
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		if err := s.paceSemanticScholar(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(now) != time.Millisecond {
			t.Fatal("pacing ignored deadline", err)
		}
		if !s.nextS2.Equal(now.Add(pace)) {
			t.Fatal("timed-out waiter consumed a slot")
		}
		unused := &Sweeper{}
		canceled, stop := context.WithCancel(t.Context())
		stop()
		if err := unused.paceSemanticScholar(canceled); !errors.Is(err, context.Canceled) || !unused.nextS2.IsZero() {
			t.Fatal("canceled request consumed a pacing slot")
		}
	})
}

func TestSourceAndLoogleDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for name, want := range map[string]time.Duration{"loogle_mathlib4": 30 * time.Second, "hal_api": 45 * time.Second} {
			var left time.Duration
			s := &Sweeper{Transport: providerRT(func(r *http.Request) (*http.Response, error) {
				deadline, _ := r.Context().Deadline()
				left = time.Until(deadline)
				return nil, errors.New("fixture")
			})}
			a := adapter{ctx: t.Context(), s: s, m: CandidateManifest{LeanTypeQuery: "(?a -> ?b) -> List ?a -> List ?b"}, SourceResult: &SourceResult{Name: name}}
			a.execute([]string{"topic"})
			sourceDeadline, _ := a.ctx.Deadline()
			if d := time.Until(sourceDeadline); d != 45*time.Second || left != want {
				t.Errorf("%s: source deadline %v, HTTP deadline %v, want 45s and %v", name, d, left, want)
			}
		}
	})
}

func TestWireRejectsAllCredentialEchoes(t *testing.T) {
	s := &Sweeper{CredentialsEnv: writeTest(t, "credentials.env", fixtureEnv, 0600)}
	keys, err := s.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range keys.values {
		a := newProviderAdapter("crossref_works", 429, "application/json", value, nil)
		a.keys = keys
		if raw, err := a.request("https://api.crossref.org/works", nil, nil, nil); err != errWire || raw != nil {
			t.Errorf("%s body echo allowed", name)
		}
		if a.add(Related, value, "https://example.org") != errWire || a.add(Related, "title", "https://example.org/"+value) != errWire || len(a.Evidence) != 0 {
			t.Errorf("%s decoded evidence echo allowed", name)
		}
		a.s.Transport = providerRT(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New(value)
		})
		if _, err := a.request("https://api.crossref.org/works", nil, nil, nil); err != errWire {
			t.Errorf("%s transport error not redacted", name)
		}
	}
}

func TestEvidenceURLComponentsAndCanonicalization(t *testing.T) {
	s := &Sweeper{CredentialsEnv: writeTest(t, "credentials.env", fixtureEnv+"\n", 0600), OpenAlexKeyFile: writeTest(t, "override", "abc/def==", 0600)}
	keys, err := s.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	a := adapter{keys: keys, SourceResult: &SourceResult{}}
	for _, link := range []string{
		"https://example.org/s2-fixture-%76alue?x=%ZZ", "https://example.org/hit?x=%ZZ",
		"https://example.org/hit?key=s2-fixture-%76alue", "https://example.org/hit#s2-fixture-%76alue",
		"https://example.org/abc%2fdef==", "https://example.org/abc%2Fdef%3D%3d",
		"https://example.org/?q=abc%2fdef%3d%3d", "https://s2-fixture-value.example.org/",
	} {
		if a.add(Related, "work", link) != errWire || a.Evidence == nil || len(a.Evidence) != 0 {
			t.Fatal("unsafe link accepted or evidence not cleared")
		}
	}
	if err := a.add(Related, "work", "http://example.org/%61rticle?x=1#details"); err != nil || a.Evidence[0].URL != "https://example.org/article" {
		t.Fatal("evidence path not canonicalized", err)
	}
}

func TestWirePreservesCustomUserAgent(t *testing.T) {
	a := &adapter{SourceResult: &SourceResult{}, ctx: t.Context(), s: &Sweeper{Transport: providerRT(func(r *http.Request) (*http.Response, error) {
		if r.UserAgent() != "provider-agent" {
			t.Error("overwrote custom user agent")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})}}
	if _, err := a.request("https://example.org", nil, nil, http.Header{"User-Agent": {"provider-agent"}}); err != nil {
		t.Fatal(err)
	}
}

func TestWireRejectsRedirectAndUnsafeToken(t *testing.T) {
	t.Parallel()
	var unexpected atomic.Int32
	s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
		if r.URL.Path == "/forbidden" {
			unexpected.Add(1)
		}
		if name == "github_issues" {
			http.Redirect(w, r, "https://api.github.com/forbidden", http.StatusFound)
			return true
		}
		return false
	})
	m := sample()
	m.ExplicitGitHubRepos = []string{"test/repo"}
	r := s.Sweep(t.Context(), m, Policy{})
	if r.State != Incomplete || source(t, r, "github_issues").HTTPStatus != 302 || unexpected.Load() != 0 {
		t.Fatal(r)
	}
	if err := os.Chmod(s.GitHubTokenFile, 0644); err != nil {
		t.Fatal(err)
	}
	r = s.Sweep(t.Context(), m, Policy{})
	if r.State != Incomplete || source(t, r, "github_issues").HTTPStatus != 0 {
		t.Fatal(r)
	}
	if err := os.Symlink(s.GitHubTokenFile, s.GitHubTokenFile+".link"); err != nil {
		t.Fatal(err)
	}
	s.GitHubTokenFile += ".link"
	if err := os.Chmod(s.GitHubTokenFile, 0600); err != nil {
		t.Fatal(err)
	}
	r = s.Sweep(t.Context(), m, Policy{})
	if source(t, r, "github_issues").HTTPStatus != 0 {
		t.Fatal("symlink token used")
	}
}
func openReviewPage(t *testing.T, w http.ResponseWriter, r *http.Request, offset, total int) {
	t.Helper()
	q := r.URL.Query()
	if q.Get("source") != "forum" || q.Get("offset") != fmt.Sprint(offset) || q.Get("limit") != "25" {
		t.Error("OpenReview query", q)
	}
	var entries []string
	for j := range 25 {
		entries = append(entries, fmt.Sprintf(`{"id":"N%d","content":{"title":{"value":"Paper"}}}`, offset+j))
	}
	fmt.Fprintf(w, `{"count":%d,"notes":[%s]}`, total, strings.Join(entries, ","))
}

func TestOpenReviewCompleteness(t *testing.T) {
	t.Parallel()
	m := sample()
	m.DomainProfile = "optimization"
	r := mock(t, nil).Sweep(t.Context(), m, Policy{})
	hits := source(t, r, "openreview_v2").Evidence
	if r.State != WithHits || len(hits) != 2 || hits[1].Title != "OpenReview note review2" || hits[1].URL != "https://openreview.net/forum?id=paper1" {
		t.Fatal(r)
	}
	var pages atomic.Int32
	s := mock(t, func(name string, w http.ResponseWriter, req *http.Request, _ string) bool {
		if name != "openreview_v2" {
			return false
		}
		openReviewPage(t, w, req, int(pages.Add(1)-1)*25, 100)
		return true
	})
	r = s.Sweep(t.Context(), m, Policy{})
	if r.State != WithHits || pages.Load() != 4 || len(source(t, r, "openreview_v2").Evidence) != 100 {
		t.Fatal(r)
	}
}

func TestBoundedPagination(t *testing.T) {
	t.Parallel()
	var zb, or, alex atomic.Int32
	s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, raw string) bool {
		q := r.URL.Query()
		switch name {
		case "zbmath_open":
			page := int(zb.Add(1)) - 1
			if q.Get("page") != fmt.Sprint(page) {
				t.Error("page", q)
			}
			var entries []string
			for j := range 20 {
				entries = append(entries, fmt.Sprintf(`{"identifier":"Z%d","title":"title"}`, page*20+j))
			}
			fmt.Fprintf(w, `{"status":{"status_code":200},"result":[%s]}`, strings.Join(entries, ","))
		case "openreview_v2":
			openReviewPage(t, w, r, int(or.Add(1)-1)*25, 101)
		case "openalex_citations", "openalex_last":
			n := alex.Add(1)
			if n == 1 {
				raw = strings.Replace(raw, `"count": 2`, `"count": 21`, 1)
				fmt.Fprint(w, raw)
			} else {
				fmt.Fprintf(w, `{"meta":{"count":21,"next_cursor":"second=="},"results":[{"id":"W%d","title":"work"}]}`, n)
			}
		default:
			return false
		}
		return true
	})
	m := sample()
	m.DomainProfile = "optimization"
	m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
	r := s.Sweep(t.Context(), m, Policy{})
	if r.State != Incomplete || zb.Load() != 5 || or.Load() != 4 || alex.Load() != 2 {
		t.Fatal(r)
	}
	for _, name := range []string{"openreview_v2", "zbmath_open", "openalex_citations"} {
		if source(t, r, name).EffectiveStatus != "failed" {
			t.Fatal(name)
		}
	}
}

func TestZBMathNoResults(t *testing.T) {
	t.Parallel()
	m := sample()
	m.PublicSearchTerms = []string{"Continuous two-stage selection"}
	for _, mode := range []string{"empty", "end", "html", "generic", "missing", "array", "wrong-status", "wrong-media", "trailing"} {
		t.Run(mode, func(t *testing.T) {
			s := mock(t, func(name string, w http.ResponseWriter, req *http.Request, raw string) bool {
				if name != "zbmath_open" {
					return false
				}
				q := req.URL.Query()
				if q.Get("search_string") != m.PublicSearchTerms[0] || q.Get("results_per_page") != "20" {
					t.Error("rewritten query", q)
				}
				switch mode {
				case "end":
					if q.Get("page") == "0" {
						var entries []string
						for i := range 20 {
							entries = append(entries, fmt.Sprintf(`{"id":%d,"identifier":null,"title":"paper"}`, i+1))
						}
						fmt.Fprintf(w, `{"status":{"status_code":200},"result":[%s]}`, strings.Join(entries, ","))
						return true
					}
				case "html":
					w.Header().Set("Content-Type", "text/html")
					raw = "<html>not found</html>"
				case "generic":
					raw = `{"status":{"status_code":404,"internal_code":"not found"},"result":null}`
				case "missing":
					raw = strings.Replace(raw, `"result": null,`, "", 1)
				case "array":
					raw = strings.Replace(raw, `"result": null`, `"result": []`, 1)
				case "wrong-status":
					raw = strings.Replace(raw, "404", "200", 1)
				case "wrong-media":
					w.Header().Set("Content-Type", "text/plain")
				case "trailing":
					raw += "{}"
				}
				w.WriteHeader(404)
				fmt.Fprint(w, raw)
				return true
			})
			zb, state := exerciseWire(t, s, m, "zbmath_open")
			if zb.HTTPStatus != 404 || zb.Query != m.PublicSearchTerms[0] {
				t.Fatal(zb)
			}
			switch mode {
			case "empty":
				if zb.EffectiveStatus != "success" || state != NoHits {
					t.Fatal(state, zb)
				}
			case "end":
				if zb.EffectiveStatus != "success" || state != WithHits || len(zb.Evidence) != 20 {
					t.Fatal(state, zb)
				}
			default:
				if zb.EffectiveStatus != "failed" || state != Incomplete {
					t.Fatal(state, zb)
				}
			}
		})
	}
	if covered(SourceResult{Name: "openalex_works", HTTPStatus: 404, EffectiveStatus: "success"}) {
		t.Fatal("404 exception escaped zbMATH")
	}
}

func TestZBMathRecentRecord(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/fixtures/zbmath_recent.json")
	if err != nil {
		t.Fatal(err)
	}
	s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
		if name != "zbmath_open" {
			return false
		}
		w.Write(raw)
		return true
	})
	r := s.Sweep(t.Context(), sample(), Policy{})
	hits := source(t, r, "zbmath_open").Evidence
	if r.State != WithHits || len(hits) != 1 || hits[0].URL != "https://zbmath.org/8207781" {
		t.Fatal(r)
	}
}

func TestLoogleResponse(t *testing.T) {
	t.Parallel()
	m := sample()
	m.DomainProfile, m.LeanTypeQuery = "conjectures-graphs", "Nat → Nat"
	for _, tc := range []struct{ body, want string }{
		{"", "success"}, {`{"error":"","hits":[]}`, "success"},
		{`{"error":"invalid query","hits":[]}`, "failed"}, {`{"hits":null}`, "failed"}, {`{}`, "failed"},
	} {
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != "loogle_mathlib4" || tc.body == "" {
				return false
			}
			fmt.Fprint(w, tc.body)
			return true
		})
		if got, _ := exerciseWire(t, s, m, "loogle_mathlib4"); got.EffectiveStatus != tc.want || got.HTTPStatus != 200 {
			t.Fatal(tc, got)
		}
	}
}

func TestRSSDates(t *testing.T) {
	want := time.Date(2026, 12, 2, 12, 30, 0, 0, time.UTC)
	for _, value := range []string{"Wed, 2 Dec 2026 12:30:00 GMT", "Wed, 2 Dec 2026 13:30:00 +0100", "Wed, 02 Dec 2026 12:30:00 +0000", "2026-12-02T12:30:00Z"} {
		if got, err := rssDate(value); err != nil || !got.Equal(want) {
			t.Fatal(value, got, err)
		}
	}
}

func TestRPCRejectsAmbiguousFrames(t *testing.T) {
	const ok = `{"jsonrpc":"2.0","id":3,"result":{}}`
	const notification = `{"jsonrpc":"2.0","method":"notifications/message"}`
	for _, extra := range []string{ok, `{"jsonrpc":"2.0","id":2,"result":{}}`, `{"jsonrpc":"2.0","method":"progress","id":null}`, `{"jsonrpc":"2.0","method":"progress","error":{}}`, `{"jsonrpc":"2.0","method":"progress","result":{}}`, `{"jsonrpc":"2.0","method":"progress","params":0}`, `{"jsonrpc":"1.0","method":"progress"}`} {
		if rpcResult([][]byte{[]byte(extra), []byte(ok)}, 3, &struct{}{}) == nil {
			t.Fatal("accepted", extra)
		}
	}
	if rpcResult([][]byte{[]byte(notification)}, 3, &struct{}{}) == nil {
		t.Fatal("notification without response")
	}
}

func TestExternalRequiresResolvedRoot(t *testing.T) {
	path := writeTest(t, "policy", "outside", 0600)
	if !external(path) || external("auth.go") {
		t.Fatal("wrong workspace boundary")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	t.Chdir(alias)
	if external(filepath.Join(root, "go.mod")) || !external(path) {
		t.Fatal("symlinked checkout changed policy boundary")
	}
	t.Chdir(t.TempDir())
	if external(path) {
		t.Fatal("missing root accepted")
	}
}

func TestVerifyArgsOrder(t *testing.T) {
	c := Config{Domain: "optimization", ProverFamily: "google", PolicyPath: "/policy", ClearancePath: "/bundle", ArchiveManifest: "/archive", ReplayArchive: true, Offline: true}
	want := strings.Fields("--domain optimization --track track0 --problem-id test --prover-family google --clearance-policy /policy --clearance /bundle --archive-manifest /archive --replay-archive --offline")
	for range 32 {
		if got := c.VerifyArgs("track0", "test"); !slices.Equal(got, want) {
			t.Fatal(got)
		}
	}
}

func TestMathlibQueries(t *testing.T) {
	for _, q := range []string{"n", "x", "α", "?a", "Finset.card", "SimpleGraph.CliqueFree", "∀ (n : ℕ), Nat.Prime n → n ≥ 2", "Finset α → ℕ", "Nat.Prime, SimpleGraph.Adj, Real.exp"} {
		if !validType(q) {
			t.Error("rejected", q)
		}
	}
	for _, q := range []string{"private statement", "Nat.private", "?secret", "αβγ", "Nat -- secret", "Nat\nNat", "https://example.org", "Nat /- x -/"} {
		if validType(q) {
			t.Error("accepted", q)
		}
	}
}

func TestRoutingAndRequiredCoverage(t *testing.T) {
	for track, profile := range map[string]string{"track1": "bsu-control", "track2": "general-math", "track3": "conjectures-graphs", "track4": "optimization", "track5": "general-math"} {
		if got, err := Profile(track, ""); err != nil || got != profile {
			t.Fatal(track, got, err)
		}
	}
	for _, track := range []string{"track1", "track3", "track4"} {
		if _, err := Profile(track, "general-math"); err == nil {
			t.Fatal("downgrade", track)
		}
	}
	if _, err := Profile("track0", ""); err == nil {
		t.Fatal("implicit standalone profile")
	}
	m := sample()
	m.PublicBenchmark = true
	if m.Validate() == nil {
		t.Fatal("unverified public identifier")
	}
	m = sample()
	m.LeanTypeQuery = "private statement"
	if m.Validate() == nil {
		t.Fatal("private Loogle query")
	}
	m.LeanTypeQuery, m.Statement = " Nat.Prime n ", "Nat.Prime n"
	if m.Validate() == nil {
		t.Fatal("private statement reused as a Loogle query")
	}
	// Whitespace and Unicode case folding in private-statement egress guard.
	for _, tc := range []struct {
		name, statement, title, id, term string
	}{
		{"case_ascii", "Private Statement", "t", "id", "PRIVATE STATEMENT"},
		{"whitespace", "private   statement\nhere", "t", "id", "\tprivate\tstatement  here "},
		{"unicode_cyrillic", "Приватное  утверждение", "t", "id", "ПРИВАТНОЕ УТВЕРЖДЕНИЕ"},
		{"unicode_greek", "Σύστημα Α", "t", "id", "σύστημα α"},
		{"title_case", "stmt", "Secret  Title", "id", "secret title"},
		{"id_case", "stmt", "title", "Private-ID", "  private-id "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mm := sample()
			mm.Statement = tc.statement
			mm.Title = tc.title
			mm.ProblemID = tc.id
			mm.PublicSearchTerms = []string{tc.term}
			if mm.Validate() == nil {
				t.Fatalf("%s bypassed private egress guard", tc.name)
			}
		})
	}
}

func makeOpenAlexPage(count int, startID, n int, nextCursor any) string {
	entries := make([]string, 0, n)
	for i := range n {
		id := startID + i
		entries = append(entries, fmt.Sprintf(`{"id":"https://openalex.org/W%d","title":"Work %d","display_name":"Display %d"}`, id, id, id))
	}
	nextJSON := "null"
	if s, ok := nextCursor.(string); ok {
		nextJSON = fmt.Sprintf("%q", s)
	}
	return fmt.Sprintf(`{"meta":{"count":%d,"next_cursor":%s},"results":[%s]}`, count, nextJSON, strings.Join(entries, ","))
}

func TestOpenAlexTitlesAndWireCodes(t *testing.T) {
	t.Parallel()
	// Non-empty fixture covering trimmed title, null title -> display_name, whitespace title -> display_name, and both empty -> "OpenAlex work W...".
	rawTitles, err := os.ReadFile("testdata/fixtures/openalex_works_titles.json")
	if err != nil {
		t.Fatal(err)
	}
	s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
		if name != "openalex_works" {
			return false
		}
		q := r.URL.Query()
		if q.Get("select") != "id,title,display_name" || q.Get("per-page") != "100" || q.Get("cursor") != "*" {
			t.Errorf("unexpected OpenAlex works query: %v", q)
		}
		w.Write(rawTitles)
		return true
	})
	rep := s.Sweep(t.Context(), sample(), Policy{})
	oa := source(t, rep, "openalex_works")
	if rep.State != WithHits || oa.EffectiveStatus != "success" || len(oa.Evidence) != 4 {
		t.Fatalf("unexpected OpenAlex titles result: %+v", oa)
	}
	wantTitles := []string{"Trimmed Primary Title", "Fallback Display Title", "Whitespace Title Fallback", "OpenAlex work W1004"}
	for i, want := range wantTitles {
		if oa.Evidence[i].Title != want {
			t.Errorf("evidence[%d].Title = %q, want %q", i, oa.Evidence[i].Title, want)
		}
	}
	if oa.ReportedCount == nil || *oa.ReportedCount != 4 || oa.CollectedCount == nil || *oa.CollectedCount != 4 {
		t.Fatalf("unexpected OpenAlex counts: reported=%v collected=%v", oa.ReportedCount, oa.CollectedCount)
	}

	// Branch-specific redacted wire error codes (must never leak query text into Reason).
	secretQuery := "unique-sentinel-query-term"
	wireCases := []struct {
		name     string
		wantCode string
		handler  func(w http.ResponseWriter)
	}{
		{
			name:     "body_limit",
			wantCode: "openalex_body_limit",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":0,"next_cursor":null},"results":[]}`, strings.Repeat(" ", wireLimit+64))
			},
		},
		{
			name:     "invalid_json",
			wantCode: "openalex_invalid_json",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":0},"results":[`)
			},
		},
		{
			name:     "wrong_media",
			wantCode: "openalex_invalid_json",
			handler: func(w http.ResponseWriter) {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<html>bad</html>`)
			},
		},
		{
			name:     "bad_id",
			wantCode: "openalex_bad_id",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":1,"next_cursor":null},"results":[{"id":"https://evil.example/W1","title":"Bad"}]}`)
			},
		},
		{
			name:     "empty_page",
			wantCode: "openalex_empty_page",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":12,"next_cursor":null},"results":[]}`)
			},
		},
		{
			name:     "p1_1_absent_next_cursor",
			wantCode: "openalex_invalid_json",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":1},"results":[{"id":"https://openalex.org/W1","title":"One"}]}`)
			},
		},
		{
			name:     "p1_1_empty_page1_nonnull_cursor",
			wantCode: "openalex_invalid_json",
			handler: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"meta":{"count":0,"next_cursor":"nonnull-after-empty"},"results":[]}`)
			},
		},
	}
	for _, tc := range wireCases {
		t.Run(tc.name, func(t *testing.T) {
			sw := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_works" {
					return false
				}
				tc.handler(w)
				return true
			})
			m := sample()
			m.PublicSearchTerms = []string{secretQuery}
			got, state := exerciseWire(t, sw, m, "openalex_works")
			if state != Incomplete || got.EffectiveStatus != "failed" || got.Reason != tc.wantCode {
				t.Fatalf("%s: got state=%s status=%s reason=%q, want %q", tc.name, state, got.EffectiveStatus, got.Reason, tc.wantCode)
			}
			if strings.Contains(got.Reason, secretQuery) {
				t.Fatalf("query text leaked in reason: %q", got.Reason)
			}
		})
	}
}

func TestOpenAlexPaginationCapAndDrift(t *testing.T) {
	t.Parallel()
	// 1. Exact 5-page (500-work) clean termination succeeds.
	t.Run("exact_500_clean_pass", func(t *testing.T) {
		var pages atomic.Int32
		s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			p := int(pages.Add(1))
			var next any
			if p < 5 {
				next = fmt.Sprintf("cursor-%d", p+1)
			}
			fmt.Fprint(w, makeOpenAlexPage(500, (p-1)*100+1, 100, next))
			return true
		})
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != WithHits || oa.EffectiveStatus != "success" || pages.Load() != 5 || len(oa.Evidence) != 500 {
			t.Fatalf("expected 500-work clean pass: state=%s pages=%d oa=%+v", r.State, pages.Load(), oa)
		}
		if oa.ReportedCount == nil || *oa.ReportedCount != 500 || oa.CollectedCount == nil || *oa.CollectedCount != 500 {
			t.Fatalf("unexpected counts: %v %v", oa.ReportedCount, oa.CollectedCount)
		}
	})

	// 2. Cap overflow: 5 pages fetched with next_cursor != null -> errCap / openalex_pagination_cap.
	t.Run("cap_5pages_next_cursor", func(t *testing.T) {
		var pages atomic.Int32
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			p := int(pages.Add(1))
			fmt.Fprint(w, makeOpenAlexPage(500, (p-1)*100+1, 100, fmt.Sprintf("cursor-%d", p+1)))
			return true
		})
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != Incomplete || oa.EffectiveStatus != "failed" || oa.Reason != "openalex_pagination_cap: refine --public-search-terms" || pages.Load() != 5 {
			t.Fatalf("expected openalex_pagination_cap after 5 pages: state=%s pages=%d oa=%+v", r.State, pages.Load(), oa)
		}
	})

	// 3. Cap overflow: *meta.count > 500 -> openalex_pagination_cap even if next_cursor == null.
	t.Run("cap_count_over_500", func(t *testing.T) {
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			fmt.Fprint(w, makeOpenAlexPage(501, 1, 100, nil))
			return true
		})
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != Incomplete || oa.EffectiveStatus != "failed" || oa.Reason != "openalex_pagination_cap: refine --public-search-terms; reported 501 > cap 500" {
			t.Fatalf("expected openalex_pagination_cap for count=501: state=%s oa=%+v", r.State, oa)
		}
		if oa.ReportedCount == nil || *oa.ReportedCount != 501 {
			t.Fatalf("expected reported_count=501, got %v", oa.ReportedCount)
		}
	})

	// 4. Drift boundaries: <= max(5, 5%) and <= +5 pass; > max(5, 5%) and > +5 fail with openalex_count_mismatch.
	driftCases := []struct {
		name      string
		reported  int
		pageSizes []int
		wantPass  bool
	}{
		{"5pct_pass_200_190", 200, []int{100, 90}, true},
		{"5pct_fail_200_189", 200, []int{100, 89}, false},
		{"min5_pass_10_5", 10, []int{5}, true},
		{"min5_fail_10_4", 10, []int{4}, false},
		{"up5_pass_200_205", 200, []int{100, 100, 5}, true},
		{"up6_fail_200_206", 200, []int{100, 100, 6}, false},
		{"empty_page_after_p1_pass", 100, []int{98, 0}, true},
		{"empty_page_after_p1_fail", 100, []int{90, 0}, false},
	}
	for _, tc := range driftCases {
		t.Run(tc.name, func(t *testing.T) {
			var idx atomic.Int32
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_works" {
					return false
				}
				i := int(idx.Add(1)) - 1
				if i >= len(tc.pageSizes) {
					t.Errorf("unexpected extra page %d", i)
					fmt.Fprint(w, makeOpenAlexPage(tc.reported, 1, 0, nil))
					return true
				}
				var next any
				if i < len(tc.pageSizes)-1 {
					next = fmt.Sprintf("p%d", i+2)
				}
				fmt.Fprint(w, makeOpenAlexPage(tc.reported, i*100+1, tc.pageSizes[i], next))
				return true
			})
			oa, state := exerciseWire(t, s, sample(), "openalex_works")
			wantCollected := 0
			for _, sz := range tc.pageSizes {
				wantCollected += sz
			}
			if oa.ReportedCount == nil || *oa.ReportedCount != tc.reported || oa.CollectedCount == nil || *oa.CollectedCount != wantCollected {
				t.Fatalf("%s: counts reported=%v collected=%v, want %d/%d", tc.name, oa.ReportedCount, oa.CollectedCount, tc.reported, wantCollected)
			}
			if tc.wantPass {
				if oa.EffectiveStatus != "success" || state != WithHits {
					t.Fatalf("%s: expected pass, got state=%s oa=%+v", tc.name, state, oa)
				}
			} else {
				if oa.EffectiveStatus != "failed" || oa.Reason != "openalex_count_mismatch" || state != Incomplete {
					t.Fatalf("%s: expected openalex_count_mismatch, got state=%s oa=%+v", tc.name, state, oa)
				}
			}
		})
	}
}

func makeOpenAlexOffsetPage(count, page, startID, n int) string {
	entries := make([]string, 0, n)
	for i := range n {
		id := startID + i
		entries = append(entries, fmt.Sprintf(`{"id":"https://openalex.org/W%d","title":"Work %d","display_name":"Display %d"}`, id, id, id))
	}
	return fmt.Sprintf(`{"meta":{"count":%d,"page":%d,"per_page":100},"results":[%s]}`, count, page, strings.Join(entries, ","))
}

func TestOpenAlexCitationsCursorP1Probes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, want string
	}{
		{"absent_next_cursor", `{"meta":{"count":1},"results":[{"id":"https://openalex.org/W1","title":"One"}]}`, "openalex_invalid_json"},
		{"empty_page1_nonnull_cursor", `{"meta":{"count":0,"next_cursor":"nonnull-after-empty"},"results":[]}`, "openalex_invalid_json"},
		{"empty_page1_count_gt_0", `{"meta":{"count":2,"next_cursor":"second=="},"results":[]}`, "openalex_empty_page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_citations" {
					return false
				}
				fmt.Fprint(w, tc.body)
				return true
			})
			m := sample()
			m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
			cit, state := exerciseWire(t, s, m, "openalex_citations")
			if state != Incomplete || cit.EffectiveStatus != "failed" || cit.Reason != tc.want {
				t.Fatalf("%s: got state=%s cit=%+v, want %q", tc.name, state, cit, tc.want)
			}
		})
	}
}

func TestOpenAlexKeylessOffsetPagination(t *testing.T) {
	t.Parallel()
	// 1. Keyless works() multipage (count=130: page 1=100 + page 2=30) with zero cursor/api_key params.
	t.Run("works_multipage_130", func(t *testing.T) {
		var pages atomic.Int32
		s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			q := r.URL.Query()
			if q.Get("api_key") != "" || q.Get("cursor") != "" || q.Get("select") != openAlexSelectFields || q.Get("per-page") != "100" || q.Get("sort") != "publication_date:desc" {
				t.Errorf("unexpected keyless works query: %v", q)
			}
			p := int(pages.Add(1))
			if q.Get("page") != fmt.Sprint(p) {
				t.Errorf("page=%q, want %d", q.Get("page"), p)
			}
			if p == 1 {
				fmt.Fprint(w, makeOpenAlexOffsetPage(130, 1, 1, 100))
			} else {
				fmt.Fprint(w, makeOpenAlexOffsetPage(130, 2, 101, 30))
			}
			return true
		})
		s.OpenAlexKeyFile = ""
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != WithHits || oa.EffectiveStatus != "success" || pages.Load() != 2 || len(oa.Evidence) != 130 {
			t.Fatalf("expected keyless 130/130 pass: state=%s pages=%d oa=%+v", r.State, pages.Load(), oa)
		}
		if oa.ReportedCount == nil || *oa.ReportedCount != 130 || oa.CollectedCount == nil || *oa.CollectedCount != 130 {
			t.Fatalf("unexpected counts: %v %v", oa.ReportedCount, oa.CollectedCount)
		}
	})

	// 2. Keyless works() exact 100 (1 page) & exact 500 (5 pages) stop cleanly without extra requests.
	for _, total := range []int{100, 500} {
		t.Run(fmt.Sprintf("works_exact_%d", total), func(t *testing.T) {
			var pages atomic.Int32
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_works" {
					return false
				}
				p := int(pages.Add(1))
				fmt.Fprint(w, makeOpenAlexOffsetPage(total, p, (p-1)*100+1, 100))
				return true
			})
			s.OpenAlexKeyFile = ""
			oa, state := exerciseWire(t, s, sample(), "openalex_works")
			wantPages := int32(total / 100)
			if state != WithHits || oa.EffectiveStatus != "success" || pages.Load() != wantPages || len(oa.Evidence) != total {
				t.Fatalf("total=%d: state=%s pages=%d oa=%+v", total, state, pages.Load(), oa)
			}
		})
	}

	// 3. Keyless works() cap overflow: count=501 and 5 full pages with duplicates leaving < reported - max(5,5%).
	t.Run("works_cap_501", func(t *testing.T) {
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			fmt.Fprint(w, makeOpenAlexOffsetPage(501, 1, 1, 100))
			return true
		})
		s.OpenAlexKeyFile = ""
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != Incomplete || oa.EffectiveStatus != "failed" || oa.Reason != "openalex_pagination_cap: refine --public-search-terms; reported 501 > cap 500" {
			t.Fatalf("expected cap on 501: state=%s oa=%+v", r.State, oa)
		}
	})
	t.Run("works_cap_page5_undercollected", func(t *testing.T) {
		var pages atomic.Int32
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != "openalex_works" {
				return false
			}
			p := int(pages.Add(1))
			// Page 5 repeats IDs from page 1 so unique collected = 400 < 500 - 25.
			start := (p-1)*100 + 1
			if p == 5 {
				start = 1
			}
			fmt.Fprint(w, makeOpenAlexOffsetPage(500, p, start, 100))
			return true
		})
		s.OpenAlexKeyFile = ""
		r := s.Sweep(t.Context(), sample(), Policy{})
		oa := source(t, r, "openalex_works")
		if r.State != Incomplete || oa.EffectiveStatus != "failed" || oa.Reason != "openalex_pagination_cap: refine --public-search-terms" || pages.Load() != 5 {
			t.Fatalf("expected cap on page 5 undercollection: state=%s pages=%d oa=%+v", r.State, pages.Load(), oa)
		}
	})

	// 4. Keyless works() drift, empty page, and mismatched meta.page checks.
	for _, tc := range []struct {
		name       string
		reported   int
		pageSizes  []int
		wrongPage2 bool
		wantCode   string
	}{
		{"drift_pass_200_190", 200, []int{100, 90}, false, ""},
		{"drift_fail_200_189", 200, []int{100, 89}, false, "openalex_count_mismatch"},
		{"drift_pass_10_5", 10, []int{5}, false, ""},
		{"drift_fail_10_4", 10, []int{4}, false, "openalex_count_mismatch"},
		{"drift_up_pass_198_200", 198, []int{100, 100}, false, ""},
		{"drift_up_fail_194_200", 194, []int{100, 100}, false, "openalex_count_mismatch"},
		{"empty_page1_count_gt_0", 5, []int{0}, false, "openalex_empty_page"},
		{"empty_page2_pass_105_100", 105, []int{100, 0}, false, ""},
		{"empty_page2_fail_130_100", 130, []int{100, 0}, false, "openalex_count_mismatch"},
		{"meta_page_mismatch", 130, []int{100, 30}, true, "openalex_invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var idx atomic.Int32
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_works" {
					return false
				}
				i := int(idx.Add(1)) - 1
				metaPage := i + 1
				if tc.wrongPage2 && metaPage == 2 {
					metaPage = 1
				}
				fmt.Fprint(w, makeOpenAlexOffsetPage(tc.reported, metaPage, i*100+1, tc.pageSizes[i]))
				return true
			})
			s.OpenAlexKeyFile = ""
			oa, state := exerciseWire(t, s, sample(), "openalex_works")
			if tc.wantCode == "" {
				if state != WithHits || oa.EffectiveStatus != "success" {
					t.Fatalf("%s: expected pass, got state=%s oa=%+v", tc.name, state, oa)
				}
			} else if state != Incomplete || oa.EffectiveStatus != "failed" || oa.Reason != tc.wantCode {
				t.Fatalf("%s: got state=%s oa=%+v, want %q", tc.name, state, oa, tc.wantCode)
			}
		})
	}

	// 5. Keyless citations() offset pagination (page=1..20, max 2000, meta.page check, count check).
	t.Run("citations_offset_130_pass", func(t *testing.T) {
		var pages atomic.Int32
		s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
			if name != "openalex_citations" && name != "openalex_last" {
				return false
			}
			q := r.URL.Query()
			if q.Get("api_key") != "" || q.Get("cursor") != "" || q.Get("select") != openAlexSelectFields || q.Get("sort") != "publication_date:desc" {
				t.Errorf("unexpected keyless citations query: %v", q)
			}
			p := int(pages.Add(1))
			if q.Get("page") != fmt.Sprint(p) {
				t.Errorf("citations page=%q, want %d", q.Get("page"), p)
			}
			if p == 1 {
				fmt.Fprint(w, makeOpenAlexOffsetPage(130, 1, 1, 100))
			} else {
				fmt.Fprint(w, makeOpenAlexOffsetPage(130, 2, 101, 30))
			}
			return true
		})
		s.OpenAlexKeyFile = ""
		m := sample()
		m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
		r := s.Sweep(t.Context(), m, Policy{})
		cit := source(t, r, "openalex_citations")
		if r.State != WithHits || cit.EffectiveStatus != "success" || pages.Load() != 2 || len(cit.Evidence) != 130 {
			t.Fatalf("expected keyless citations 130/130: state=%s pages=%d cit=%+v", r.State, pages.Load(), cit)
		}
	})
	for _, tc := range []struct {
		name, body, want string
	}{
		{"citations_cap_over_2000", makeOpenAlexOffsetPage(2001, 1, 1, 100), "openalex_pagination_cap: refine --public-search-terms; reported 2001 > cap 2000"},
		{"citations_meta_page_mismatch", makeOpenAlexOffsetPage(1, 2, 1, 1), "openalex_invalid_json"},
		{"citations_empty_page", makeOpenAlexOffsetPage(3, 1, 1, 0), "openalex_empty_page"},
		{"citations_count_mismatch", makeOpenAlexOffsetPage(5, 1, 1, 3), "openalex_count_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
				if name != "openalex_citations" {
					return false
				}
				fmt.Fprint(w, tc.body)
				return true
			})
			s.OpenAlexKeyFile = ""
			m := sample()
			m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
			cit, state := exerciseWire(t, s, m, "openalex_citations")
			if state != Incomplete || cit.EffectiveStatus != "failed" || cit.Reason != tc.want {
				t.Fatalf("%s: got state=%s cit=%+v, want %q", tc.name, state, cit, tc.want)
			}
		})
	}
}

func TestOpenAlexKeyFileSecurityAndRedaction(t *testing.T) {
	t.Parallel()
	const secretKey = "oa-super-secret-api-key-987654"
	keyFile := writeTest(t, "oa_key", secretKey+"\n", 0600)

	// 1. Key is sent via api_key query param to OpenAlex, NEVER appears in SourceResult.Query/Reason/Evidence or Report.Reason even on errors.
	for _, mode := range []string{"ok", "http_401", "echo_body", "cap"} {
		t.Run("redaction_"+mode, func(t *testing.T) {
			t.Parallel()
			var sawKey atomic.Bool
			s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
				if name != "openalex_works" {
					return false
				}
				if r.URL.Query().Get("api_key") == secretKey {
					sawKey.Store(true)
				}
				switch mode {
				case "ok":
					fmt.Fprint(w, `{"meta":{"count":1,"next_cursor":null},"results":[{"id":"https://openalex.org/W1","title":"Safe Title"}]}`)
				case "http_401":
					w.WriteHeader(http.StatusUnauthorized)
					fmt.Fprint(w, `{"error":"bad key `+secretKey+`"}`)
				case "echo_body":
					fmt.Fprint(w, `{"meta":{"count":1,"next_cursor":null},"results":[{"id":"https://openalex.org/W1","title":"Leaked `+secretKey+`"}]}`)
				case "cap":
					fmt.Fprint(w, makeOpenAlexPage(501, 1, 100, "c2"))
				}
				return true
			})
			s.OpenAlexKeyFile = keyFile
			r := s.Sweep(t.Context(), sample(), Policy{})
			oa := source(t, r, "openalex_works")
			if !sawKey.Load() {
				t.Fatalf("%s: OpenAlex did not receive api_key", mode)
			}
			if strings.Contains(oa.Query, secretKey) || strings.Contains(oa.Reason, secretKey) || strings.Contains(r.Reason, secretKey) {
				t.Fatalf("%s: OpenAlex API key leaked into result/report: query=%q reason=%q report=%q", mode, oa.Query, oa.Reason, r.Reason)
			}
			for _, ev := range oa.Evidence {
				if strings.Contains(ev.Title+ev.URL, secretKey) {
					t.Fatalf("%s: OpenAlex API key leaked into evidence: %+v", mode, ev)
				}
			}
			if mode == "ok" && oa.EffectiveStatus != "success" {
				t.Fatalf("expected ok success, got %+v", oa)
			}
			if mode != "ok" && oa.EffectiveStatus != "failed" {
				t.Fatalf("%s: expected failed, got %+v", mode, oa)
			}
		})
	}

	// 2. Reject world-readable, symlink, in-repo, empty, and whitespace key files BEFORE any outbound OpenAlex request.
	worldReadable := writeTest(t, "oa_world", secretKey, 0644)
	symlinkTarget := writeTest(t, "oa_target", secretKey, 0600)
	symlinkPath := symlinkTarget + ".link"
	if err := os.Symlink(symlinkTarget, symlinkPath); err != nil {
		t.Fatal(err)
	}
	emptyFile := writeTest(t, "oa_empty", "   \n", 0600)
	spaceFile := writeTest(t, "oa_space", "key with space", 0600)
	inRepoPath, err := filepath.Abs("auth.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path string }{
		{"world_readable", worldReadable},
		{"symlink", symlinkPath},
		{"in_repo", inRepoPath},
		{"empty", emptyFile},
		{"whitespace", spaceFile},
	} {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			t.Parallel()
			var oaCalls atomic.Int32
			s := mock(t, func(name string, _ http.ResponseWriter, _ *http.Request, _ string) bool {
				if strings.HasPrefix(name, "openalex_") {
					oaCalls.Add(1)
				}
				return false
			})
			s.OpenAlexKeyFile = tc.path
			r := s.Sweep(t.Context(), sample(), Policy{})
			oa := source(t, r, "openalex_works")
			if r.State != Incomplete || oa.EffectiveStatus != "failed" || oa.HTTPStatus != 0 || oaCalls.Load() != 0 {
				t.Fatalf("%s: bad key file was not rejected before network: state=%s oa=%+v calls=%d", tc.name, r.State, oa, oaCalls.Load())
			}
		})
	}
}
