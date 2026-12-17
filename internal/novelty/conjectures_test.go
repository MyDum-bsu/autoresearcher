package novelty

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestPrivateLeanGitHubSearch(t *testing.T) {
	m := sample()
	m.PublicSearchTerms = []string{"adaptive", "robust optimization"}
	var mu sync.Mutex
	queries := map[string][]string{}
	s := withEnv(t, fixtureEnv, func(name string, _ http.ResponseWriter, r *http.Request, _ string) bool {
		if !strings.HasPrefix(name, "github_") {
			return false
		}
		if r.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer github-fixture-value" || r.URL.Query().Get("per_page") != "30" {
			t.Error("incorrect authenticated GitHub request")
		}
		mu.Lock()
		queries[name] = append(queries[name], r.URL.Query().Get("q"))
		mu.Unlock()
		return false
	})
	r := s.Sweep(t.Context(), m, Policy{})
	if r.State != NoHits {
		t.Fatalf("unexpected state %s: %s", r.State, r.Reason)
	}
	const q = "adaptive robust optimization"
	const code = q + " language:Lean"
	mu.Lock()
	defer mu.Unlock()
	for name, want := range map[string][]string{
		"github_code": {code, code + " repo:leanprover-community/mathlib4", code + " repo:google-deepmind/formal-conjectures"},
		"github_issues": {
			q + " Lean is:issue", q + " Lean is:pull-request",
			q + " repo:leanprover-community/mathlib4 is:issue", q + " repo:leanprover-community/mathlib4 is:pull-request",
			q + " repo:google-deepmind/formal-conjectures is:issue", q + " repo:google-deepmind/formal-conjectures is:pull-request",
		},
	} {
		if got := source(t, r, name).Query; !slices.Equal(queries[name], want) || got != strings.Join(want, "; ") {
			t.Errorf("%s: sent %q, reported %q, want %q", name, queries[name], got, want)
		}
	}
}

func TestProductionSourceMatrix(t *testing.T) {
	m := sample()
	for _, domain := range []string{"optimization", "bsu-control", "conjectures-graphs", "general-math"} {
		m.DomainProfile = domain
		for _, kind := range []string{Lean, Evolution} {
			m.ExecutionKind = kind
			for _, required := range []bool{false, true} {
				p := Policy{RequireCrossref: required, RequireSemanticScholar: required}
				names := RequiredSources(m, p)
				for name, want := range map[string]bool{
					"semantic_scholar": required, "crossref_works": required && domain != "conjectures-graphs",
					"github_issues": kind == Lean, "github_code": kind == Lean,
				} {
					if slices.Contains(names, name) != want {
						t.Errorf("%s %s required=%v: %s inclusion, want %v", domain, kind, required, name, want)
					}
				}
			}
		}
	}
}
