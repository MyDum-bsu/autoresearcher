package novelty

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type reroute struct{ url *url.URL }

func (r reroute) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.Host = req.URL.Host
	c.URL.Scheme = r.url.Scheme
	c.URL.Host = r.url.Host
	return http.DefaultTransport.RoundTrip(c)
}
func fixtureName(r *http.Request, body []byte) string {
	switch r.Host {
	case "api.openalex.org":
		if r.URL.Path != "/works" {
			return "openalex_resolve"
		}
		v := r.URL.Query()
		if strings.HasPrefix(v.Get("filter"), "cites:") {
			if v.Get("cursor") == "*" || v.Get("page") == "1" {
				return "openalex_citations"
			}
			return "openalex_last"
		}
		if v.Get("filter") != "" {
			return "openalex_arxiv"
		}
		return "openalex_works"
	case "api.crossref.org":
		return "crossref_works"
	case "api.semanticscholar.org":
		return "semantic_scholar"
	case "api.github.com":
		return "github_" + filepath.Base(r.URL.Path)
	case "api.alphaxiv.org":
		var req struct {
			Method string `json:"method"`
		}
		json.Unmarshal(body, &req)
		return map[string]string{"initialize": "alphaxiv_init", "notifications/initialized": "notify", "tools/list": "alphaxiv_list", "tools/call": "alphaxiv_mcp"}[req.Method]
	}
	return map[string]string{"rss.arxiv.org": "arxiv_rss", "export.arxiv.org": "arxiv_api", "api.zbmath.org": "zbmath_open", "optimization-online.org": "optimization_online", "api2.openreview.net": "openreview_v2", "api.archives-ouvertes.fr": "hal_api", "raw.githubusercontent.com": "erdos_problems_yaml", "loogle.lean-lang.org": "loogle_mathlib4", "api.stackexchange.com": "mathoverflow_api", "zenodo.org": "zenodo_api", "www.mathnet.ru": "mathnet_ru"}[r.Host]
}
func writeTest(t *testing.T, name, content string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

type intercept func(name string, w http.ResponseWriter, r *http.Request, raw string) bool

func mock(t *testing.T, hook intercept) *Sweeper {
	t.Helper()
	files := map[string]string{}
	paths, err := filepath.Glob("testdata/fixtures/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))] = string(b)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		name := fixtureName(r, b)
		if name == "" {
			t.Error("unexpected origin", r.Host)
			w.WriteHeader(400)
			return
		}
		text, _ := url.QueryUnescape(r.URL.String())
		for _, secret := range []string{"private-id", "private-title", "private-statement", "fixture-secret"} {
			if strings.Contains(text+string(b), secret) {
				t.Error("leak", name)
			}
		}
		if !strings.HasPrefix(name, "github_") && !strings.HasPrefix(name, "alphaxiv_") && name != "notify" && r.Header.Get("Authorization") != "" {
			t.Error("credential leak", name)
		}
		if r.Host != "api.openalex.org" && (r.URL.Query().Get("api_key") != "" || strings.Contains(text+string(b), "oa-fixture-key")) {
			t.Error("openalex key leaked to", name)
		}
		if r.Host != "api.semanticscholar.org" && r.Header.Get("x-api-key") != "" {
			t.Error("Semantic Scholar key leaked to", name)
		}
		w.Header().Set("Content-Type", "application/json")
		raw := strings.ReplaceAll(files[name], "DATE", time.Now().UTC().Format(time.RFC1123Z))
		const emptyGitHubPage = `{"total_count":0,"incomplete_results":false,"items":[]}`
		switch name {
		case "github_issues":
			q := r.URL.Query().Get("q")
			base, kind, _ := strings.Cut(q, " is:")
			if strings.Contains(q, "language:") || kind != "issue" && kind != "pull-request" {
				t.Errorf("invalid GitHub issues query: %q", q)
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			if base != "wowii 402" {
				raw = emptyGitHubPage
				break
			}
			// The benchmark fixture contains one issue and one PR, now returned separately.
			var page struct {
				Items []json.RawMessage `json:"items"`
			}
			if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != 2 {
				t.Error("invalid GitHub benchmark fixture", err)
				return
			}
			item := page.Items[0]
			if kind == "pull-request" {
				item = page.Items[1]
			}
			raw = fmt.Sprintf(`{"total_count":1,"incomplete_results":false,"items":[%s]}`, item)
		case "github_code":
			if strings.Contains(r.URL.Query().Get("q"), "language:Lean") {
				raw = emptyGitHubPage
			}
		case "crossref_works":
			raw = `{"status":"ok","message":{"total-results":1,"items":[{"DOI":"10.1234/ABC","title":["Related paper"]}]}}`
		case "semantic_scholar":
			raw = `{"total":1,"data":[{"paperId":"abc","title":"Semantic hit","url":"https://www.semanticscholar.org/paper/abc"}]}`
		case "notify", "alphaxiv_mcp", "alphaxiv_init", "alphaxiv_list":
			if r.Method != "POST" || r.URL.Path != "/mcp/v1" || r.Header.Get("Authorization") != "Bearer fixture-secret" || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
				t.Error("bad MCP request")
			}
			if name == "alphaxiv_init" {
				w.Header().Set("Mcp-Session-Id", "fixture-session")
				if !strings.Contains(string(b), "2025-11-25") {
					t.Error("bad version")
				}
			} else if r.Header.Get("Mcp-Session-Id") != "fixture-session" {
				t.Error("session lost")
			}
			if name == "notify" {
				w.WriteHeader(202)
				return
			}
			if name == "alphaxiv_mcp" && !strings.Contains(string(b), `"name":"search_papers"`) {
				t.Error("tool not selected")
			}
		case "optimization_online":
			w.Header().Set("X-WP-TotalPages", "1")
		case "mathnet_ru":
			w.Header().Set("Content-Type", "text/html")
		case "erdos_problems_yaml":
			w.Header().Set("ETag", "v1")
			if r.Header.Get("If-None-Match") == "v1" {
				w.WriteHeader(304)
				return
			}
		case "arxiv_rss", "arxiv_api":
			w.Header().Set("Content-Type", "application/xml")
		case "openalex_resolve":
			if (r.URL.Path != "/works/https://doi.org/10.48550/arxiv.2602.16465" && r.URL.Path != "/works/https://doi.org/10.1007/s10107-003-0454-y") || r.URL.Query().Get("select") != openAlexSelectFields {
				t.Error(r.URL.Path, r.URL.Query())
			}
		case "openalex_works", "openalex_arxiv", "openalex_citations":
			if r.URL.Query().Get("select") != openAlexSelectFields {
				t.Error("missing select on", name, r.URL.Query())
			}
		case "openalex_last":
			q := r.URL.Query()
			if q.Get("select") != openAlexSelectFields || (q.Get("cursor") != "" && q.Get("cursor") != "second==") {
				t.Error("cursor/select", q)
			}
		case "loogle_mathlib4":
			if q := r.URL.Query().Get("q"); q != "Nat → Nat" && q != "(?a -> ?b) -> List ?a -> List ?b" {
				t.Error("Loogle query")
			}
		}
		if hook != nil && hook(name, w, r, raw) {
			return
		}
		if raw == "" {
			t.Error("missing fixture", name)
		}
		if name == "zbmath_open" {
			w.WriteHeader(http.StatusNotFound)
		}
		fmt.Fprint(w, raw)
	}))
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	key := writeTest(t, "credential", "fixture-secret", 0600)
	oaKey := writeTest(t, "openalex-key", "oa-fixture-key", 0600)
	chal := writeTest(t, "Challenge.lean", sampleChallenge, 0600)
	return &Sweeper{Transport: reroute{u}, ChallengePath: chal, GitHubTokenFile: key, AlphaTokenFile: key, OpenAlexKeyFile: oaKey, openAlexPace: time.Millisecond}
}

const sampleChallenge = "namespace Challenge\ndef target : Prop := True\nend Challenge\n"

func sample() CandidateManifest {
	return CandidateManifest{SchemaVersion: "ar.candidate.v2", ProblemID: "private-id", Title: "private-title", Statement: "private-statement", Track: "track0", DomainProfile: "general-math", ExecutionKind: Lean, TargetDecl: "target", ChallengeSHA256: sha([]byte(sampleChallenge)), CanonicalParams: map[string]any{}, PublicSearchTerms: []string{"testing topic"}}
}
func source(t *testing.T, r Report, name string) SourceResult {
	t.Helper()
	for _, s := range r.Sources {
		if s.Name == name {
			return s
		}
	}
	t.Fatal("missing", name)
	return SourceResult{}
}
func TestAllProvidersPrivateEgress(t *testing.T) {
	t.Parallel()
	s := mock(t, nil)
	m := sample()
	m.ExplicitGitHubRepos = []string{"google-deepmind/formal-conjectures"}
	m.ParentWorkDOIs = []string{"arXiv:2602.16465v3"}
	m.LeanTypeQuery = "Nat → Nat"
	p := Policy{RequireAlphaXiv: true}
	for _, domain := range []string{"optimization", "conjectures-graphs", "general-math", "bsu-control"} {
		m.DomainProfile = domain
		if domain == "bsu-control" {
			m.PublicSearchTerms = []string{"control", "управление"}
		}
		r := s.Sweep(t.Context(), m, p)
		if r.State != WithHits {
			t.Fatal(domain, r)
		}
		base := strings.Join(m.PublicSearchTerms, " ") + " repo:google-deepmind/formal-conjectures"
		if got := source(t, r, "github_issues").Query; got != base+" is:issue; "+base+" is:pull-request" {
			t.Errorf("unexpected explicit repository queries: %q", got)
		}
		if source(t, r, "github_code").Evidence[0].Class != OpenStatement {
			t.Fatal("sorry not recognized")
		}
		if source(t, r, "openalex_citations").Evidence[1].URL != "https://openalex.org/W11" {
			t.Fatal("lost last citation")
		}
	}
}
func TestGitHubClassifierAndPartialTimeout(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"closed-unmerged", "merged", "removed-sorry", "multiple", "bare-number", "open"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, raw string) bool {
				if name == "github_issues" {
					if mode != "closed-unmerged" {
						raw = strings.Replace(raw, `"merged_at": null`, `"merged_at": "2026-01-01T00:00:00Z"`, 1)
					}
					switch mode {
					case "removed-sorry":
						raw = strings.Replace(raw, `"GraphConjecture402"`, `"GraphConjecture402", "body":"removed sorry"`, 1)
					case "multiple":
						raw = strings.Replace(raw, "GraphConjecture402", "Following Erdos 100 and WOWII 12, proves GraphConjecture402", 1)
					case "bare-number":
						raw = strings.Replace(raw, "GraphConjecture402", "fix #402", 1)
					case "open":
						raw = strings.Replace(raw, "closed", "open", 1)
					}
					fmt.Fprint(w, raw)
					return true
				}
				if name == "zbmath_open" && mode == "merged" {
					<-r.Context().Done()
					return true
				}
				return false
			})
			s.timeout = 2 * time.Second
			m := sample()
			m.PublicBenchmark = true
			m.ProblemID = "graphconjecture-402"
			r := s.Sweep(t.Context(), m, Policy{})
			hits := source(t, r, "github_issues").Evidence
			if len(hits) != 2 || hits[0].Class != Claimed {
				t.Fatal(r)
			}
			if mode == "merged" && !strings.Contains(r.Reason, "zbmath_open") {
				t.Fatal("missing partial failure", r)
			}
			if mode == "merged" || mode == "removed-sorry" || mode == "multiple" {
				if hits[1].Class != Confirmed || r.State != "DUPLICATE" {
					t.Fatal(r)
				}
			} else if r.State != WithHits || hits[1].Class != Claimed {
				t.Fatal(r)
			}
		})
	}
}

func TestGitHubSorryBoundary(t *testing.T) {
	t.Parallel()
	s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, raw string) bool {
		if name != "github_code" {
			return false
		}
		fmt.Fprint(w, strings.Replace(raw, "sorry", "sorryLemma", 1))
		return true
	})
	m := sample()
	m.ExplicitGitHubRepos = []string{"test/repo"}
	r := s.Sweep(t.Context(), m, Policy{})
	hits := source(t, r, "github_code").Evidence
	if r.State != WithHits || len(hits) != 1 || hits[0].Class != Reference {
		t.Fatal(r)
	}
}

func TestCursorAndCompleteness(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, body string }{{"openalex_last", `{"meta":{"count":2,"next_cursor":"second=="},"results":[{"id":"W11","title":"last"}]}`}, {"openalex_last", `{"meta":{"count":2,"next_cursor":null},"results":[]}`}, {"openalex_works", `{"meta":{"count":0},"results":[],"results":[]}`}, {"openalex_works", `{"meta":{"count":0},"results":[]} {}`}, {"arxiv_api", "truncated"}, {"arxiv_api", "trailing"}, {"zbmath_open", `{"status":{"status_code":200},"result":[{"identifier":"","title":"empty"}]}`}, {"openreview_v2", `{"count":1,"notes":[]}`}, {"openreview_v2", "overflow"}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, raw string) bool {
				if name != test.name {
					return false
				}
				switch test.body {
				case "truncated":
					raw = strings.Replace(raw, ">0<", ">1<", 1)
				case "trailing":
					raw += "<feed/>"
				case "overflow":
					raw += strings.Repeat(" ", wireLimit)
				default:
					raw = test.body
				}
				fmt.Fprint(w, raw)
				return true
			})
			m := sample()
			m.DomainProfile = "optimization"
			m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
			name := test.name
			if name == "openalex_last" {
				name = "openalex_citations"
			}
			got, state := exerciseWire(t, s, m, name)
			if state != Incomplete || got.EffectiveStatus != "failed" {
				t.Fatal(state, got)
			}
		})
	}
}
func TestRSS429(t *testing.T) {
	t.Parallel()
	for _, stale := range []bool{true, false} {
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, raw string) bool {
			if name == "arxiv_api" {
				w.WriteHeader(429)
				return true
			}
			if stale && name == "arxiv_rss" {
				fmt.Fprint(w, `<rss><channel><item><pubDate>Wed, 12 Jan 2000 00:00:00 +0000</pubDate></item></channel></rss>`)
				return true
			}
			return false
		})
		r := s.Sweep(t.Context(), sample(), Policy{})
		if stale && r.State != Incomplete || !stale && (r.State != NoHits || source(t, r, "arxiv_api").EffectiveStatus != "covered_429") {
			t.Fatal(r)
		}
	}
}
func TestErdosSubsetAndCache(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"- number: 1\n  status: &a {state: proved}", "- number: 1\n  status: *a", "- number: 1\n  status:\n   state: solved", "- number: 1\n  status:\n    state: solved\n    state: open"} {
		if _, err := parseErdos([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	s := mock(t, nil)
	m := sample()
	m.DomainProfile = "conjectures-graphs"
	m.ProblemID = "fc-erdos-0001"
	r := s.Sweep(t.Context(), m, Policy{})
	if r.State != WithHits {
		t.Fatal(r)
	}
	m.ProblemID = "fc-erdos-0002"
	r = s.Sweep(t.Context(), m, Policy{})
	if r.State != "DUPLICATE" || source(t, r, "erdos_problems_yaml").EffectiveStatus != "validated_cache" {
		t.Fatal(r)
	}
	s.cache.at = time.Now().Add(-2 * time.Hour)
	if r = s.Sweep(t.Context(), m, Policy{}); r.State != Incomplete {
		t.Fatal(r)
	}
}
func TestAlphaStateMachine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ body, want string }{{`{"jsonrpc":"2.0","id":3,"error":{"code":-2}}`, Incomplete}, {`{"jsonrpc":"2.0","id":3,"result":{"isError":true,"structuredContent":{"papers":[]}}}`, Incomplete}, {`{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"no hits"}]}}`, Incomplete}, {`{"jsonrpc":"2.0","id":3,"result":{"structuredContent":{"results":null}}}`, Incomplete}, {`{"jsonrpc":"2.0","id":9,"result":{"structuredContent":{"results":[]}}}`, Incomplete}, {`{"jsonrpc":"2.0","id":3,"result":{"structuredContent":{"papers":[{"title":"hit","id":"2601.12345"}]}}}`, WithHits}, {`{"jsonrpc":"2.0","id":3,"result":{"structuredContent":{"papers":[]}}}`, NoHits}} {
		s := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, raw string) bool {
			if name != "alphaxiv_mcp" {
				return false
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "retry: 1500\r\n\r\n", `data: {"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":1,"progressToken":3}}`, "\r\n\r\n")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", tc.body)
			return true
		})
		got, state := exerciseWire(t, s, sample(), "alphaxiv_mcp")
		if state != tc.want {
			t.Fatal(tc, state, got)
		}
	}
}
func signing(t *testing.T) (Policy, SigningConfig, ed25519.PrivateKey) {
	p := Policy{SchemaVersion: 2, Skew: 300, MaxTTLHours: 12, ModelFamilyMap: map[string]string{"model": "openai"}, RedTeamPubs: map[string][]byte{}}
	c := SigningConfig{Family: "openai", ProverFamily: "google"}
	var ownerPriv ed25519.PrivateKey
	for _, role := range []string{"sweep", "owner", "google", "openai", "anthropic"} {
		pub, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		switch role {
		case "sweep":
			p.SweepPub = pub
			c.SweepKey = writeTest(t, role, base64.StdEncoding.EncodeToString(key), 0600)
		case "owner":
			p.OwnerPub = pub
			ownerPriv = key
		default:
			p.RedTeamPubs[role] = pub
			if role == "openai" {
				c.RedTeamKey = writeTest(t, role, base64.StdEncoding.EncodeToString(key), 0600)
			}
		}
	}
	return p, c, ownerPriv
}

func signPrivateBinding(owner ed25519.PrivateKey, m CandidateManifest) (*PrivateChallengeBinding, []byte) {
	binding := &PrivateChallengeBinding{
		SchemaVersion:     1,
		ChallengeSHA256:   m.ChallengeSHA256,
		TargetDecl:        m.TargetDecl,
		PublicSearchTerms: append([]string(nil), m.PublicSearchTerms...),
	}
	raw, err := Canonical(*binding)
	if err != nil {
		panic(err)
	}
	return binding, ed25519.Sign(owner, append([]byte(privateBindingDomain), raw...))
}

func TestSignedSweepForwardingAndRecheck(t *testing.T) {
	t.Setenv("SECRET_CANARY", "do-not-send")
	p, c, owner := signing(t)
	s := mock(t, nil)
	m := sample()
	m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
	c.PrivateBinding, c.PrivateBindingSignature = signPrivateBinding(owner, m)
	c.Runner = writeTest(t, "runner", `#!/usr/bin/python3
import os,sys,json
req=json.load(sys.stdin)
assert 'SECRET_CANARY' not in os.environ
assert set(req)=={'public_search_terms','evidence'}
assert req['evidence'][-1]['url']=='https://openalex.org/W11'
print(json.dumps(dict(served_model='model',verdict='NO_PRIOR_ART_FOUND',summary='checked',killed_by_urls=[])))
`, 0700)
	b, r, err := RunSweep(t.Context(), s, m, p, c)
	if err != nil || r.State != WithHits {
		t.Fatal(r, err)
	}
	if err := VerifyClearance(b, p, "google", time.Now()); err != nil {
		t.Fatal("signed zbMATH 404 coverage", err)
	}
	wire, err := Canonical(b)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ClearanceBundle
	if err := Decode(wire, &decoded); err != nil {
		t.Fatal("round-trip decode failed:", err)
	}
	if !strings.Contains(string(wire), `"reported_count":0`) || !strings.Contains(string(wire), `"collected_count":0`) {
		t.Fatalf("missing explicit zero OpenAlex counts in signed sweep: %s", wire)
	}
	if _, err = Recheck(t.Context(), s, b, p, "google"); err != nil {
		t.Fatal(err)
	}
	changed := mock(t, func(name string, w http.ResponseWriter, _ *http.Request, raw string) bool {
		if name != "openalex_last" {
			return false
		}
		fmt.Fprint(w, strings.ReplaceAll(raw, "W11", "W12"))
		return true
	})
	if _, err = Recheck(t.Context(), changed, b, p, "google"); err == nil || err.Error() != "RECHECK_REQUIRES_NEW_REDTEAM" {
		t.Fatal(err)
	}
}
func TestOfflineNoOutboundOrRunner(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := mock(t, func(string, http.ResponseWriter, *http.Request, string) bool { calls.Add(1); return false })
	s.Offline = true
	m := sample()
	m.ExplicitGitHubRepos = []string{"org/repo"}
	p, c, owner := signing(t)
	p.RequireAlphaXiv = true
	c.PrivateBinding, c.PrivateBindingSignature = signPrivateBinding(owner, m)
	marker := filepath.Join(t.TempDir(), "ran")
	c.Runner = writeTest(t, "runner", "#!/bin/sh\ntouch "+marker+"\n", 0700)
	_, rep, err := RunSweep(context.Background(), s, m, p, c)
	if err == nil || rep.State != Incomplete || calls.Load() != 0 {
		t.Fatal(rep, err)
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("runner invoked")
	}
}

func TestAllowPrivateChallengeForwarding(t *testing.T) {
	t.Parallel()
	p, c, owner := signing(t)
	p.AllowPrivate = true
	s := mock(t, nil)
	m := sample()
	c.Runner = writeTest(t, "runner", `#!/usr/bin/python3
import sys, json
req = json.load(sys.stdin)
assert set(req) == {'public_search_terms', 'evidence', 'statement', 'challenge_lean'}, req.keys()
assert req['statement'] == 'private-statement'
assert 'def target : Prop := True' in req['challenge_lean']
print(json.dumps(dict(served_model='model', verdict='NO_PRIOR_ART_FOUND', summary='checked', killed_by_urls=[])))
`, 0700)
	b, rep, err := RunSweep(t.Context(), s, m, p, c)
	if err != nil || rep.State != NoHits {
		t.Fatal(rep, err)
	}
	if b.PrivateBinding != nil || len(b.PrivateBindingSignature) != 0 {
		t.Fatal("unexpected private binding when AllowPrivate=true")
	}
	wire, err := Canonical(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wire), "private_binding") {
		t.Fatalf("unexpected private_binding member in JSON: %s", wire)
	}
	var decoded ClearanceBundle
	if err := Decode(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := VerifyClearance(decoded, p, "google", time.Now()); err != nil {
		t.Fatal(err)
	}
	// Supplying PrivateChallengeBinding when AllowPrivate=true MUST fail closed.
	cBad := c
	cBad.PrivateBinding, cBad.PrivateBindingSignature = signPrivateBinding(owner, m)
	if _, _, err := RunSweep(t.Context(), s, m, p, cBad); err == nil {
		t.Fatal("RunSweep accepted private binding with AllowPrivate=true")
	}
	decoded.PrivateBinding, decoded.PrivateBindingSignature = signPrivateBinding(owner, m)
	if err := VerifyClearance(decoded, p, "google", time.Now()); err == nil {
		t.Fatal("VerifyClearance accepted private binding with AllowPrivate=true")
	}
}

func TestPrivateChallengeBindingRunSweep(t *testing.T) {
	t.Parallel()
	p, c, owner := signing(t)
	p.AllowPrivate = false
	var calls atomic.Int32
	s := mock(t, func(string, http.ResponseWriter, *http.Request, string) bool {
		calls.Add(1)
		return false
	})
	m := sample()
	c.Runner = writeTest(t, "runner", `#!/usr/bin/python3
import sys, json
req = json.load(sys.stdin)
assert set(req) == {'public_search_terms', 'evidence'}
print(json.dumps(dict(served_model='model', verdict='NO_PRIOR_ART_FOUND', summary='checked', killed_by_urls=[])))
`, 0700)

	// Missing binding fails closed before any network call.
	if _, _, err := RunSweep(t.Context(), s, m, p, c); err == nil || calls.Load() != 0 {
		t.Fatalf("expected fail-closed on missing binding without network calls: err=%v calls=%d", err, calls.Load())
	}

	// Tampered target_decl / challenge_sha256 / public_search_terms / wrong key all fail closed.
	_, wrongKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	validB, validSig := signPrivateBinding(owner, m)
	badCases := []struct {
		name string
		mod  func() (*PrivateChallengeBinding, []byte)
	}{
		{"wrong_key", func() (*PrivateChallengeBinding, []byte) { return signPrivateBinding(wrongKey, m) }},
		{"tampered_sig", func() (*PrivateChallengeBinding, []byte) {
			sig := append([]byte(nil), validSig...)
			sig[0] ^= 0xff
			return validB, sig
		}},
		{"decl_mismatch", func() (*PrivateChallengeBinding, []byte) {
			mm := m
			mm.TargetDecl = "other_decl"
			return signPrivateBinding(owner, mm)
		}},
		{"hash_mismatch", func() (*PrivateChallengeBinding, []byte) {
			mm := m
			mm.ChallengeSHA256 = strings.Repeat("a", 64)
			return signPrivateBinding(owner, mm)
		}},
		{"terms_mismatch", func() (*PrivateChallengeBinding, []byte) {
			mm := m
			mm.PublicSearchTerms = []string{"different topic"}
			return signPrivateBinding(owner, mm)
		}},
		{"bad_schema_version", func() (*PrivateChallengeBinding, []byte) {
			b := *validB
			b.SchemaVersion = 2
			raw, _ := Canonical(b)
			return &b, ed25519.Sign(owner, append([]byte(privateBindingDomain), raw...))
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			calls.Store(0)
			cc := c
			cc.PrivateBinding, cc.PrivateBindingSignature = tc.mod()
			if _, _, err := RunSweep(t.Context(), s, m, p, cc); err == nil || calls.Load() != 0 {
				t.Fatalf("%s accepted or leaked network: err=%v calls=%d", tc.name, err, calls.Load())
			}
		})
	}

	// Valid owner-signed binding envelope file succeeds end-to-end.
	envRaw, err := Canonical(PrivateChallengeBindingEnvelope{Binding: *validB, Signature: validSig})
	if err != nil {
		t.Fatal(err)
	}
	cc := c
	cc.PrivateBindingPath = writeTest(t, "private_binding.json", string(envRaw), 0600)
	b, rep, err := RunSweep(t.Context(), s, m, p, cc)
	if err != nil || rep.State != NoHits {
		t.Fatal(rep, err)
	}
	if err := VerifyClearance(b, p, "google", time.Now()); err != nil {
		t.Fatal(err)
	}

	// Tampering bundle private binding fails VerifyClearance.
	tampered := b
	tb := *b.PrivateBinding
	tb.PublicSearchTerms = []string{"tampered"}
	tampered.PrivateBinding = &tb
	if err := VerifyClearance(tampered, p, "google", time.Now()); err == nil {
		t.Fatal("VerifyClearance accepted tampered private binding")
	}
	stripped := b
	stripped.PrivateBinding = nil
	stripped.PrivateBindingSignature = nil
	if err := VerifyClearance(stripped, p, "google", time.Now()); err == nil {
		t.Fatal("VerifyClearance accepted stripped private binding")
	}
}

func TestChallengeLeanLayer1DND(t *testing.T) {
	t.Parallel()
	blockedCases := []struct {
		name string
		lean string
	}{
		{"snake_decl", "namespace Challenge\ndef riemann_hypothesis : Prop := True\nend Challenge\n"},
		{"camel_decl", "namespace Challenge\ndef ChvatalConjecture : Prop := True\nend Challenge\n"},
		{"wowii_402", "namespace Challenge\ndef wowii_conj_402 : Prop := True\nend Challenge\n"},
		{"import_ident", "import FormalConjectures.Sendov\nnamespace Challenge\ndef innocent_target : Prop := True\nend Challenge\n"},
		{"comment_dnd", "/-- Proves Polynomial Hirsch conjecture -/\ndef innocent_target : Prop := True\n"},
		{"graveyard_decl", "namespace Challenge\ndef hyp_o8_1d_sion_zero_gap : Prop := True\nend Challenge\n"},
	}
	for _, tc := range blockedCases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s := mock(t, func(string, http.ResponseWriter, *http.Request, string) bool {
				calls.Add(1)
				return false
			})
			chalPath := writeTest(t, "Challenge.lean", tc.lean, 0600)
			s.ChallengePath = chalPath
			m := sample()
			m.ChallengeSHA256 = sha([]byte(tc.lean))
			m.TargetDecl = "innocent_target"
			rep := s.Sweep(t.Context(), m, Policy{})
			if rep.Local.Verdict != Duplicate || rep.State != "DUPLICATE" || calls.Load() != 0 {
				t.Fatalf("%s: expected DUPLICATE with 0 network calls, got local=%+v state=%s calls=%d", tc.name, rep.Local, rep.State, calls.Load())
			}
		})
	}

	// Missing ChallengePath for ExecutionKind==Lean must fail closed with 0 outbound calls.
	var calls atomic.Int32
	s := mock(t, func(string, http.ResponseWriter, *http.Request, string) bool {
		calls.Add(1)
		return false
	})
	s.ChallengePath = ""
	rep := s.Sweep(t.Context(), sample(), Policy{})
	if rep.Local.Verdict != Manual || rep.State != Incomplete || calls.Load() != 0 {
		t.Fatalf("missing Challenge.lean did not fail closed: %+v calls=%d", rep, calls.Load())
	}

	// Real pos_mathlib_dag Challenge.lean (with multiple <= operators) must PASS Layer 1 DND.
	posBytes, err := os.ReadFile("../../verification/v6_controls/pos_mathlib_dag/Challenge.lean")
	if err != nil {
		t.Fatal(err)
	}
	m := sample()
	m.ChallengeSHA256 = sha(posBytes)
	m.TargetDecl = "v6_pos_target"
	v, err := Layer1Challenge(m, "", posBytes)
	if err != nil || v.Verdict != Pass {
		t.Fatalf("pos_mathlib_dag Challenge.lean falsely rejected: %+v err=%v", v, err)
	}
}
