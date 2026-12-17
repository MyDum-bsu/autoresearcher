package novelty

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func policyFile(t *testing.T, p Policy) string {
	t.Helper()
	raw, err := Canonical(p)
	if err != nil {
		t.Fatal(err)
	}
	return writeTest(t, "policy.json", string(raw), 0600)
}

func TestCanaryMatrixExactSourceSet(t *testing.T) {
	p := productionPolicy(t)
	want := map[string]string{}
	for domain, sources := range map[string]string{
		"optimization":       "openalex_works openalex_arxiv openalex_citations crossref_works semantic_scholar arxiv_rss arxiv_api zbmath_open optimization_online openreview_v2 hal_api github_issues github_code alphaxiv_mcp",
		"bsu-control":        "mathnet_ru",
		"conjectures-graphs": "erdos_problems_yaml mathoverflow_api zenodo_api loogle_mathlib4",
	} {
		for _, name := range strings.Fields(sources) {
			want[name] = domain
		}
	}
	probes := canaries("all", p)
	if len(probes) != 19 || len(want) != 19 {
		t.Fatalf("got %d probes, want 19", len(probes))
	}
	for _, probe := range probes {
		m := probe.manifest
		if want[probe.name] != m.DomainProfile {
			t.Fatalf("unexpected or duplicate %s from %s", probe.name, m.DomainProfile)
		}
		delete(want, probe.name)
		switch m.DomainProfile {
		case "optimization":
			if m.ExecutionKind != Lean || !slices.Equal(m.ParentWorkDOIs, []string{"10.1007/s10107-003-0454-y"}) || !slices.Equal(m.PublicSearchTerms, []string{"adaptive robust optimization"}) {
				t.Error("wrong optimization canary")
			}
		case "bsu-control":
			if !slices.Equal(m.PublicSearchTerms, []string{"Dmitruk guaranteed control", "Дмитрук гарантированное управление"}) {
				t.Error("wrong bilingual canary")
			}
		case "conjectures-graphs":
			if !m.PublicBenchmark || m.ProblemID != "erdos-36" || m.LeanTypeQuery != "(?a -> ?b) -> List ?a -> List ?b" || !validType(m.LeanTypeQuery) || !slices.Equal(m.PublicSearchTerms, []string{"minimum overlap problem"}) {
				t.Error("wrong graph canary")
			}
		}
	}
	if len(want) != 0 {
		t.Fatal("missing canary sources", want)
	}
	for _, domain := range []string{"optimization", "bsu-control", "general-math", "conjectures-graphs"} {
		single := canaries(domain, p)
		if len(single) == 0 || len(single) >= len(probes) || len(single) != len(RequiredSources(single[0].manifest, p)) {
			t.Error("bad domain-specific canaries", domain)
		}
	}
}

func doctorMock(t *testing.T, hook intercept) *Sweeper {
	t.Helper()
	zbmath, err := os.ReadFile("testdata/fixtures/zbmath_recent.json")
	if err != nil {
		t.Fatal(err)
	}
	return withEnv(t, fixtureEnv, func(name string, w http.ResponseWriter, r *http.Request, raw string) bool {
		if hook != nil && hook(name, w, r, raw) {
			return true
		}
		switch name {
		case "zbmath_open":
			w.Write(zbmath)
		case "erdos_problems_yaml":
			fmt.Fprint(w, "- number: 36\n  status: { state: open }\n")
		default:
			return false
		}
		return true
	})
}

func TestDoctorReadyAndValidatedFallbacks(t *testing.T) {
	t.Parallel()
	path := policyFile(t, productionPolicy(t))
	var mu sync.Mutex
	var mathnet []string
	var atom atomic.Int32
	s := doctorMock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
		q := r.URL.Query()
		switch name {
		case "mathnet_ru":
			term, err := mathnetHTML([]byte(q.Get("search")), "text/html; charset=Windows-1251")
			if err != nil {
				t.Error("bad Math-Net encoding")
			}
			mu.Lock()
			mathnet = append(mathnet, term)
			mu.Unlock()
		case "openalex_resolve":
			if r.URL.Path != "/works/https://doi.org/10.1007/s10107-003-0454-y" {
				t.Error("wrong citation canary")
			}
		case "openalex_works", "openalex_arxiv":
			if q.Get("search") != "adaptive robust optimization" || q.Get("api_key") != "oa-fixture-key" {
				t.Error("wrong OpenAlex canary")
			}
		case "loogle_mathlib4":
			if q.Get("q") != "(?a -> ?b) -> List ?a -> List ?b" {
				t.Error("wrong Loogle canary")
			}
		case "mathoverflow_api", "zenodo_api":
			if q.Get("q") != "minimum overlap problem" {
				t.Error("wrong graph canary")
			}
		case "arxiv_api":
			if atom.Add(1) == 2 {
				w.WriteHeader(429)
				return true
			}
		}
		return false
	})
	for run := range 2 {
		r := s.Doctor(t.Context(), path, "all")
		if r.SchemaVersion != "ar.doctor.v1" || r.Verdict != "READY" || r.ExitCode() != 0 || !r.PolicyOK || len(r.Sources) != 19 || len(r.Credentials) != 4 {
			t.Fatal("unexpected health result", r)
		}
		seen := make(map[string]bool)
		for _, row := range r.Sources {
			status, kind := 200, "direct_200"
			if run == 1 && row.Source == "erdos_problems_yaml" {
				status, kind = 304, "validated_cache_304"
			}
			if run == 1 && row.Source == "arxiv_api" {
				status, kind = 429, "covered_429_fallback"
			}
			if seen[row.Source] || !row.OK || row.AuthMode == "" || row.LatencyMS < 0 || row.HTTPStatus != status || row.CoverageKind != kind || row.Reason != "" {
				t.Error("bad health row", row)
			}
			seen[row.Source] = true
		}
	}
	mu.Lock()
	defer mu.Unlock()
	terms := []string{"Dmitruk guaranteed control", "Дмитрук гарантированное управление"}
	if !slices.Equal(mathnet, slices.Concat(terms, terms)) || atom.Load() != 2 {
		t.Fatal("canaries missing or repeated")
	}
}

func TestDoctorFirstPageCannotClearSweep(t *testing.T) {
	t.Parallel()
	p := productionPolicy(t)
	var works, cites, zbmath, reviews atomic.Int32
	s := doctorMock(t, func(name string, w http.ResponseWriter, r *http.Request, raw string) bool {
		switch name {
		case "optimization_online":
			w.Header().Set("X-WP-TotalPages", "4")
			fmt.Fprint(w, raw)
		case "openalex_works":
			works.Add(1)
			fmt.Fprint(w, makeOpenAlexPage(10000, 1, 100, "more"))
		case "openalex_citations", "openalex_last":
			cites.Add(1)
			// A full sweep must follow and reject the looping cursor.
			fmt.Fprint(w, makeOpenAlexPage(1894, 1, 100, "second=="))
		case "zbmath_open":
			zbmath.Add(1)
			var entries []string
			for i := range 20 {
				entries = append(entries, fmt.Sprintf(`{"id":%d,"title":"paper"}`, i+1))
			}
			fmt.Fprintf(w, `{"status":{"status_code":200},"result":[%s]}`, strings.Join(entries, ","))
		case "github_issues":
			fmt.Fprint(w, `{"total_count":50,"incomplete_results":false,"items":[{"html_url":"https://github.com/org/repo/issues/1","title":"hit"}]}`)
		case "mathoverflow_api":
			fmt.Fprint(w, `{"items":[{"title":"hit","link":"https://mathoverflow.net/questions/1"}],"has_more":true,"quota_remaining":15}`)
		case "openreview_v2":
			off := int(reviews.Add(1)-1) * 25
			openReviewPage(t, w, r, off, 101)
		default:
			return false
		}
		return true
	})
	r := s.Doctor(t.Context(), policyFile(t, p), "all")
	if r.Verdict != "READY" || len(r.Sources) != 19 || works.Load() != 1 || cites.Load() != 1 || zbmath.Load() != 1 || reviews.Load() != 1 {
		t.Fatalf("not a single-page health check: works=%d cites=%d zb=%d reviews=%d, report=%+v", works.Load(), cites.Load(), zbmath.Load(), reviews.Load(), r)
	}
	for _, row := range r.Sources {
		if !row.OK || row.CoverageKind != "direct_200" {
			t.Error("unexpected health row", row)
		}
	}
	reviews.Store(0)
	m := sample()
	m.DomainProfile = "optimization"
	m.ParentWorkDOIs = []string{"10.1007/s10107-003-0454-y"}
	rep := s.Sweep(t.Context(), m, p)
	if rep.State != Incomplete || works.Load() != 2 || cites.Load() != 3 || zbmath.Load() != 6 || reviews.Load() != 4 {
		t.Fatalf("sweep did not enforce pagination: %s, works=%d cites=%d zb=%d reviews=%d", rep.State, works.Load(), cites.Load(), zbmath.Load(), reviews.Load())
	}
	for _, name := range []string{"optimization_online", "zbmath_open", "openalex_works", "openalex_citations", "openreview_v2", "github_issues"} {
		got := source(t, rep, name)
		if covered(got) || !(got.Reason == errCap.Error() || strings.HasPrefix(got.Reason, "openalex_pagination_cap")) {
			t.Errorf("%s: expected pagination failure, got %s", name, got.Reason)
		}
	}
}

func TestDoctorFirstPageStillValidatesWire(t *testing.T) {
	s := doctorMock(t, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
		switch name {
		case "zbmath_open":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":"unrecognized"}`)
		case "openalex_works":
			fmt.Fprint(w, `{"meta":{"count":10000,"next_cursor":"more"},"results":[{"id":"bad"}]}`)
		case "openalex_arxiv":
			fmt.Fprint(w, `{"meta":{"count":10000},"results":[{"id":"W1"}]}`)
		case "openalex_citations":
			fmt.Fprint(w, `{"meta":{"count":1894,"next_cursor":"more"},"results":[]}`)
		case "optimization_online":
			w.Header().Set("X-WP-TotalPages", "4")
			fmt.Fprint(w, `[{"id":1,"date":"today","link":"https://example.org/x","title":{"rendered":"s2-fixture-\u0076alue"}}]`)
		default:
			return false
		}
		return true
	})
	want := map[string]error{"zbmath_open": errWire, "openalex_works": errOpenAlexBadID, "openalex_arxiv": errOpenAlexInvalidJSON, "openalex_citations": errOpenAlexEmptyPage, "optimization_online": errWire}
	r := s.Doctor(t.Context(), policyFile(t, productionPolicy(t)), "all")
	for _, row := range r.Sources {
		if err := want[row.Source]; err != nil {
			if row.OK || row.CoverageKind != "failed" || row.Reason != err.Error() {
				t.Error("first-page validation bypassed", row)
			}
			delete(want, row.Source)
		}
	}
	if len(want) != 0 || r.Verdict != "DEGRADED" {
		t.Error("missing failures", want, r.Verdict)
	}
}

func TestDoctorFourSingleFiles(t *testing.T) {
	s := doctorMock(t, nil)
	s.CredentialsEnv = ""
	s.AlphaTokenFile = writeTest(t, "alpha", "fixture-secret", 0600)
	s.GitHubTokenFile = writeTest(t, "github", "github-fixture-value", 0600)
	s.OpenAlexKeyFile = writeTest(t, "openalex", "oa-fixture-key", 0600)
	s.S2KeyFile = writeTest(t, "s2", "s2-fixture-value", 0600)
	r := s.Doctor(t.Context(), policyFile(t, productionPolicy(t)), "all")
	if r.Verdict != "READY" || r.ExitCode() != 0 {
		t.Fatal(r)
	}
}

func TestDoctorDegraded(t *testing.T) {
	t.Parallel()
	path := policyFile(t, productionPolicy(t))
	for _, failure := range []string{"zbmath_open", "erdos_problems_yaml", "arxiv_rss", "openalex_arxiv", "semantic_scholar"} {
		t.Run(failure, func(t *testing.T) {
			s := doctorMock(t, func(name string, w http.ResponseWriter, r *http.Request, raw string) bool {
				if name == "arxiv_api" {
					w.WriteHeader(429)
					return true
				}
				if name != failure {
					return false
				}
				switch name {
				case "zbmath_open":
					w.WriteHeader(404)
					fmt.Fprint(w, raw)
				case "erdos_problems_yaml":
					w.WriteHeader(304) // no validated cache
				case "semantic_scholar":
					w.WriteHeader(429)
					fmt.Fprint(w, r.Header.Get("x-api-key"))
				default:
					w.WriteHeader(503)
				}
				return true
			})
			r := s.Doctor(t.Context(), path, "all")
			if r.Verdict != "DEGRADED" || r.ExitCode() != 2 || len(r.Sources) != 19 {
				t.Fatal(r.Verdict, r.Reason)
			}
			for _, row := range r.Sources {
				failed := row.Source == failure || row.Source == "arxiv_api" && (failure == "arxiv_rss" || failure == "openalex_arxiv")
				if failed != !row.OK || failed != (row.CoverageKind == "failed") || failed != (row.Reason != "") {
					t.Error("unexpected fallback or failure", row)
				}
			}
			if raw, err := Canonical(r); err != nil || strings.Contains(string(raw), "s2-fixture-value") {
				t.Error("doctor report not safe to export")
			}
		})
	}
}

func TestDoctorConfiguration(t *testing.T) {
	path := policyFile(t, productionPolicy(t))
	var calls atomic.Int32
	s := withEnv(t, fixtureEnv, func(string, http.ResponseWriter, *http.Request, string) bool { calls.Add(1); return false })
	for _, bad := range []string{"", writeTest(t, "policy", `{}`, 0600)} {
		r := s.Doctor(t.Context(), bad, "all")
		if r.PolicyOK || r.Verdict != "BLOCKED" || r.ExitCode() != 2 {
			t.Fatal("missing or untrusted policy accepted")
		}
	}
	s.Offline = true
	if r := s.Doctor(t.Context(), path, "all"); !r.PolicyOK || r.Verdict != "OFFLINE_CONFIG_ONLY" || r.ExitCode() != 0 || len(r.Sources) != 0 {
		t.Fatal(r)
	}
	for _, key := range credentialNames {
		var lines []string
		for line := range strings.SplitSeq(fixtureEnv, "\n") {
			if !strings.HasPrefix(line, key+"=") {
				lines = append(lines, line)
			}
		}
		s.CredentialsEnv = writeTest(t, "partial.env", strings.Join(lines, "\n"), 0600)
		for offline, want := range map[bool]string{true: "OFFLINE_CONFIG_ONLY", false: "DEGRADED"} {
			s.Offline = offline
			r := s.Doctor(t.Context(), path, "all")
			if r.Credentials[key] != "missing" || r.ExitCode() != 2 || r.Verdict != want {
				t.Error("missing credential accepted", key, offline)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatal("network used without valid live configuration")
	}
}

func TestDoctorPartialCoverageCannotBeReady(t *testing.T) {
	t.Parallel()
	p := productionPolicy(t)
	s := doctorMock(t, nil)
	r := s.Doctor(t.Context(), policyFile(t, p), "optimization")
	if r.Verdict != "DEGRADED" || r.ExitCode() != 2 || len(r.Sources) != 14 {
		t.Fatal("single domain counted as complete registry", r)
	}
	p.RequireCrossref = false
	r = s.Doctor(t.Context(), policyFile(t, p), "all")
	if r.Verdict != "DEGRADED" || r.ExitCode() != 2 || len(r.Sources) != 18 {
		t.Fatal("partial policy counted as complete registry", r)
	}
}
