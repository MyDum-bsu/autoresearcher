package novelty

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWireRejectsRedirectAndUnsafeToken(t *testing.T) {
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
			r := s.Sweep(t.Context(), m, Policy{})
			zb := source(t, r, "zbmath_open")
			if zb.HTTPStatus != 404 || zb.Query != m.PublicSearchTerms[0] {
				t.Fatal(zb)
			}
			switch mode {
			case "empty":
				if zb.EffectiveStatus != "success" || r.State != NoHits {
					t.Fatal(r)
				}
			case "end":
				if zb.EffectiveStatus != "success" || r.State != WithHits || len(zb.Evidence) != 20 {
					t.Fatal(r)
				}
			default:
				if zb.EffectiveStatus != "failed" || r.State != Incomplete {
					t.Fatal(r)
				}
			}
		})
	}
	if covered(SourceResult{Name: "openalex_works", HTTPStatus: 404, EffectiveStatus: "success"}) {
		t.Fatal("404 exception escaped zbMATH")
	}
}

func TestZBMathRecentRecord(t *testing.T) {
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
		r := s.Sweep(t.Context(), m, Policy{})
		if got := source(t, r, "loogle_mathlib4"); got.EffectiveStatus != tc.want || got.HTTPStatus != 200 {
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
}
