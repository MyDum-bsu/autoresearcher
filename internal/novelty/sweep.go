package novelty

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	Confirmed     = "confirmed_solution"
	Claimed       = "claimed_solution"
	OpenStatement = "open_statement"
	Related       = "related_work"
	Reference     = "identifier_reference"
	Incomplete    = "INCOMPLETE"
	NoHits        = "COMPLETE_NO_HITS"
	WithHits      = "COMPLETE_WITH_RELATED_HITS"
)

type Evidence struct {
	Class string `json:"class"`
	Title string `json:"title"`
	URL   string `json:"url"`
}
type SourceResult struct {
	Name            string     `json:"source"`
	HTTPStatus      int        `json:"http_status"`
	EffectiveStatus string     `json:"effective_status"`
	Query           string     `json:"query"`
	Evidence        []Evidence `json:"evidence"`
	Reason          string     `json:"reason,omitempty"`
	ReportedCount   *int       `json:"reported_count,omitempty"`
	CollectedCount  *int       `json:"collected_count,omitempty"`
}
type Report struct {
	Local   NoveltyVerdict `json:"layer1"`
	State   string         `json:"layer2_state"`
	Sources []SourceResult `json:"sources"`
	Reason  string         `json:"reason"`
}

func complete(s string) bool { return s == NoHits || s == WithHits }
func RequiredSources(m CandidateManifest, p Policy) []string {
	names := []string{"openalex_works", "openalex_arxiv", "arxiv_rss", "arxiv_api", "zbmath_open"}
	if len(m.ParentWorkDOIs) > 0 {
		names = append(names, "openalex_citations")
	}
	if m.PublicBenchmark || len(m.ExplicitGitHubRepos) > 0 {
		names = append(names, "github_issues", "github_code")
	}
	switch m.DomainProfile {
	case "optimization":
		names = append(names, "optimization_online", "openreview_v2", "hal_api")
	case "conjectures-graphs":
		names = append(names, "erdos_problems_yaml", "mathoverflow_api", "zenodo_api")
		if m.LeanTypeQuery != "" {
			names = append(names, "loogle_mathlib4")
		}
	case "bsu-control":
		names = append(names, "mathnet_ru")
	}
	if p.RequireAlphaXiv {
		names = append(names, "alphaxiv_mcp")
	}
	slices.Sort(names)
	return names
}
func covered(r SourceResult) bool {
	switch r.EffectiveStatus {
	case "success":
		return r.HTTPStatus == 200 || r.Name == "zbmath_open" && r.HTTPStatus == http.StatusNotFound
	case "validated_cache":
		return r.Name == "erdos_problems_yaml" && r.HTTPStatus == 304
	case "covered_429":
		return r.Name == "arxiv_api" && r.HTTPStatus == 429
	}
	return false
}
func classify(local Status, results []SourceResult) (string, string) {
	duplicate := local == Duplicate
	hits := 0
	var failures []string
	for _, r := range results {
		if !covered(r) {
			failures = append(failures, fmt.Sprintf("%s HTTP %d: %s", r.Name, r.HTTPStatus, r.Reason))
			continue
		}
		for _, e := range r.Evidence {
			hits++
			switch e.Class {
			case Confirmed:
				duplicate = true
			case Claimed, OpenStatement, Related, Reference:
			default:
				failures = append(failures, "unmapped evidence class")
			}
		}
	}
	reason := strings.Join(failures, "; ")
	switch {
	case duplicate:
		return "DUPLICATE", reason
	case local == Weaker:
		return "WEAKER_BOUND", reason
	case local != Pass || len(failures) > 0:
		return Incomplete, reason
	case hits == 0:
		return NoHits, ""
	default:
		return WithHits, ""
	}
}

type Sweeper struct {
	Offline                                         bool
	PublishedIndex, GitHubTokenFile, AlphaTokenFile string
	OpenAlexKeyFile                                 string
	ChallengePath                                   string
	Transport                                       http.RoundTripper
	timeout                                         time.Duration
	mu                                              sync.Mutex
	cache                                           struct {
		body []byte
		etag string
		at   time.Time
	}
}

func (s *Sweeper) Sweep(ctx context.Context, m CandidateManifest, p Policy) Report {
	var local NoveltyVerdict
	var err error
	if m.ExecutionKind == Lean || s.ChallengePath != "" {
		if s.ChallengePath == "" {
			local = NoveltyVerdict{Verdict: Manual, Reason: "missing Challenge.lean for Layer 1 DND"}
		} else if snap, serr := ResolveTargetSnapshot(s.ChallengePath, Lean); serr != nil {
			local = NoveltyVerdict{Verdict: Manual, Reason: "invalid Challenge.lean for Layer 1 DND"}
		} else if m.ExecutionKind == Lean && m.ChallengeSHA256 != "" && snap.Digest() != m.ChallengeSHA256 {
			local = NoveltyVerdict{Verdict: Manual, Reason: "Challenge.lean SHA-256 mismatch"}
		} else {
			local, err = Layer1Challenge(m, s.PublishedIndex, snap.data)
		}
	} else {
		local, err = Layer1(m, s.PublishedIndex)
	}
	if err != nil {
		local = NoveltyVerdict{Verdict: Manual, Reason: "invalid registry or claim"}
	}
	rep := Report{Local: local}
	names := RequiredSources(m, p)
	rs := make([]SourceResult, len(names))
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	invalid := m.validateSearch()
	var wg sync.WaitGroup
	for i, name := range names {
		rs[i] = SourceResult{Name: name, EffectiveStatus: "failed", Evidence: []Evidence{}}
		if s.Offline || invalid != nil || local.Verdict != Pass {
			switch {
			case s.Offline:
				rs[i].Reason = "offline"
			case invalid != nil:
				rs[i].Reason = invalid.Error()
			default:
				rs[i].Reason = "blocked by layer 1"
			}
			continue
		}
		wg.Go(func() {
			timeout := s.timeout
			if timeout == 0 {
				timeout = 45 * time.Second
			}
			sub, stop := context.WithTimeout(ctx, timeout)
			defer stop()
			a := adapter{ctx: sub, s: s, m: m, p: p, SourceResult: &rs[i]}
			if err := a.run(); err != nil {
				a.EffectiveStatus = "failed"
				a.Reason = err.Error()
			} else if sub.Err() != nil {
				a.EffectiveStatus = "failed"
				a.Reason = "source timeout"
			} else if a.EffectiveStatus == "failed" {
				a.EffectiveStatus = "success"
			}
		})
	}
	wg.Wait()
	ok := func(name string) bool {
		return slices.ContainsFunc(rs, func(r SourceResult) bool { return r.Name == name && covered(r) })
	}
	for i, r := range rs {
		if r.Name == "arxiv_api" && r.HTTPStatus == 429 && r.Reason == errHTTP.Error() && ok("openalex_arxiv") && ok("arxiv_rss") {
			rs[i].EffectiveStatus = "covered_429"
			rs[i].Reason = ""
		}
	}
	rep.State, rep.Reason = classify(local.Verdict, rs)
	rep.Sources = rs
	for _, name := range []string{"github_issues", "github_code", "alphaxiv_mcp"} {
		if !slices.Contains(names, name) {
			status := "not_applicable"
			if name == "alphaxiv_mcp" {
				status = "unconfigured_optional"
			}
			rep.Sources = append(rep.Sources, SourceResult{Name: name, EffectiveStatus: status, Evidence: []Evidence{}})
		}
	}
	return rep
}

type codedError struct {
	code string
	base error
}

func (e codedError) Error() string { return e.code }
func (e codedError) Unwrap() error { return e.base }

var (
	errWire                  = errors.New("invalid or incomplete response")
	errCap                   = errors.New("pagination incomplete")
	errBodyLimit             = errors.New("response body limit exceeded")
	errOpenAlexBodyLimit     = codedError{code: "openalex_body_limit", base: errWire}
	errOpenAlexInvalidJSON   = codedError{code: "openalex_invalid_json", base: errWire}
	errOpenAlexBadID         = codedError{code: "openalex_bad_id", base: errWire}
	errOpenAlexEmptyPage     = codedError{code: "openalex_empty_page", base: errWire}
	errOpenAlexCountMismatch = codedError{code: "openalex_count_mismatch", base: errWire}
	errOpenAlexPaginationCap = codedError{code: "openalex_pagination_cap", base: errCap}
)
var familyNumber = regexp.MustCompile(`(?:^| )(wowii|writtenonthewallii|written on the wall ii|graphconjecture|graph conjecture|erdos)(?: (?:problem|conj|conjecture|number|no))? ?0*([1-9][0-9]*)\b`)

func normalizedIdentity(match []string) (string, string) {
	if match == nil {
		return "", ""
	}
	if match[1] == "erdos" {
		return "erdos", match[2]
	}
	return "wowii", match[2]
}

func identity(text string) (string, string) {
	return normalizedIdentity(familyNumber.FindStringSubmatch(words(text)))
}

func mentionsProblem(text, family, number string) bool {
	for _, match := range familyNumber.FindAllStringSubmatch(words(text), -1) {
		if f, n := normalizedIdentity(match); f == family && n == number {
			return true
		}
	}
	return false
}

func searchTerms(m CandidateManifest) []string {
	if m.PublicBenchmark {
		f, n := identity(m.ProblemID)
		if f != "" {
			return []string{f + " " + n}
		}
		return []string{words(m.ProblemID)}
	}
	return m.PublicSearchTerms
}

// Keep multi-letter names explicit: arbitrary dotted identifiers could carry
// private prose just as easily as unqualified ones.
var mathlibNames = strings.Fields(`
	Nat Int Real Rat Complex List Finset Fintype Fin Set SetLike Function SimpleGraph
	Polynomial Matrix Continuous Convex ContinuousOn Differentiable Filter Monotone
	Eq Prop Type Bool Sort Option Prod Sum Subtype Vector Group Ring Field Module
	LinearMap NormedSpace MetricSpace TopologicalSpace MeasurableSpace MeasureTheory.Measure
	Nat.Prime Nat.Coprime Nat.gcd Nat.lcm Nat.factorial Nat.succ Nat.dvd Nat.ModEq
	List.map List.length List.sum List.filter Set.Icc Set.Ioc Set.Ico Set.Ioo Set.Finite Set.Infinite
	Real.sqrt Real.exp Real.log Real.sin Real.cos Finset.sum Finset.prod Finset.card Finset.range
	Finset.univ Finset.image Finset.filter Fintype.card Function.Injective Function.Surjective
	Function.Bijective SimpleGraph.Adj SimpleGraph.CliqueFree SimpleGraph.IsClique SimpleGraph.degree
	SimpleGraph.edgeSet SimpleGraph.neighborSet SimpleGraph.Connected Filter.Tendsto Filter.atTop
	Matrix.det Matrix.trace Polynomial.eval DecidableEq Nonempty IsEmpty True False And Or Not Exists
`)
var leanChars = regexp.MustCompile(`^[A-Za-zα-ωΑ-Ω0-9₀-₉_.' (){},:\[\]→↔∀∃ℕℤℚℝℂ×=+*?≤≥<>≠∧∨¬∈∉⊆∣^/-]+$`)
var leanName = regexp.MustCompile(`[A-Za-zα-ωΑ-Ω_.'₀-₉][A-Za-zα-ωΑ-Ω0-9₀-₉_.']*`)
var leanVariable = regexp.MustCompile(`^(?:_|[A-Za-zα-ωΑ-Ω][0-9₀-₉]*'*)$`)

func validType(q string) bool {
	if len(q) > 512 || !leanChars.MatchString(q) || strings.TrimSpace(q) == "" || strings.Contains(q, "--") || strings.Contains(q, "/-") {
		return false
	}
	for _, n := range leanName.FindAllString(q, -1) {
		if !leanVariable.MatchString(n) && !slices.Contains(mathlibNames, n) {
			return false
		}
	}
	return true
}
