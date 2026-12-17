package novelty

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	doctorBlocked     = "BLOCKED"
	doctorOffline     = "OFFLINE_CONFIG_ONLY"
	doctorDegraded    = "DEGRADED"
	doctorReady       = "READY"
	doctorSourceCount = 19
)

type DoctorReport struct {
	SchemaVersion string            `json:"schema_version"`
	Domain        string            `json:"domain"`
	PolicyOK      bool              `json:"policy_ok"`
	Credentials   map[string]string `json:"credentials"`
	Sources       []DoctorSource    `json:"sources"`
	Verdict       string            `json:"verdict"`
	Reason        string            `json:"reason"`
}

type DoctorSource struct {
	Source       string `json:"source"`
	AuthMode     string `json:"auth_mode"`
	HTTPStatus   int    `json:"http_status"`
	CoverageKind string `json:"coverage_kind"`
	LatencyMS    int64  `json:"latency_ms"`
	OK           bool   `json:"ok"`
	Reason       string `json:"reason"`
}

func (r DoctorReport) ExitCode() int {
	if r.Verdict == doctorReady || r.Verdict == doctorOffline && r.Reason == "" {
		return 0
	}
	return 2
}

type canary struct {
	name     string
	manifest CandidateManifest
}

// Keep the first applicable canary for each source. In particular, shared
// providers use the optimization query rather than a mixture of domains.
func canaries(domain string, p Policy) []canary {
	profiles := []CandidateManifest{
		{DomainProfile: "optimization", ExecutionKind: Lean, ParentWorkDOIs: []string{"10.1007/s10107-003-0454-y"}, PublicSearchTerms: []string{"adaptive robust optimization"}},
		{DomainProfile: "bsu-control", ExecutionKind: Lean, PublicSearchTerms: []string{"Dmitruk guaranteed control", "Дмитрук гарантированное управление"}},
		{DomainProfile: "conjectures-graphs", ExecutionKind: Lean, PublicBenchmark: true, ProblemID: "erdos-36", LeanTypeQuery: "(?a -> ?b) -> List ?a -> List ?b", PublicSearchTerms: []string{"minimum overlap problem"}},
		{DomainProfile: "general-math", ExecutionKind: Lean, PublicSearchTerms: []string{"minimum overlap problem"}},
	}
	var probes []canary
	seen := make(map[string]bool)
	for _, m := range profiles {
		if domain != "all" && domain != m.DomainProfile {
			continue
		}
		for _, name := range RequiredSources(m, p) {
			if !seen[name] {
				probes = append(probes, canary{name, m})
				seen[name] = true
			}
		}
	}
	return probes
}

func authMode(name string) string {
	switch name {
	case "openalex_works", "openalex_arxiv", "openalex_citations":
		return "api_key"
	case "semantic_scholar":
		return "x-api-key"
	case "github_issues", "github_code", "alphaxiv_mcp":
		return "bearer"
	default:
		return "none"
	}
}

func doctorSource(r SourceResult, latency int64) DoctorSource {
	row := DoctorSource{Source: r.Name, AuthMode: authMode(r.Name), HTTPStatus: r.HTTPStatus, LatencyMS: latency, Reason: r.Reason, CoverageKind: "failed"}
	switch {
	case covered(r) && r.Name == "zbmath_open" && r.HTTPStatus == http.StatusNotFound:
		// A valid empty search can clear a sweep, but not a known-hit probe.
		row.Reason = "known-hit zbMATH canary not found"
	case covered(r) && r.HTTPStatus == http.StatusOK:
		row.OK, row.CoverageKind = true, "direct_200"
	case covered(r) && r.HTTPStatus == http.StatusNotModified:
		row.OK, row.CoverageKind = true, "validated_cache_304"
	case covered(r) && r.HTTPStatus == http.StatusTooManyRequests:
		row.OK, row.CoverageKind = true, "covered_429_fallback"
	}
	return row
}

func (s *Sweeper) probe(ctx context.Context, probes []canary, p Policy, keys credentials) []DoctorSource {
	results := make([]SourceResult, len(probes))
	latencies := make([]int64, len(probes))
	var wg sync.WaitGroup
	for i, probe := range probes {
		wg.Go(func() {
			start := time.Now()
			results[i].Name = probe.name
			// Health probes validate the first page; their results are never signed.
			a := adapter{ctx: ctx, s: s, m: probe.manifest, p: p, keys: keys, SourceResult: &results[i], doctorProbe: true}
			a.execute(probe.manifest.PublicSearchTerms)
			latencies[i] = time.Since(start).Milliseconds()
		})
	}
	wg.Wait()
	applyArxivFallback(results)
	rows := make([]DoctorSource, len(results))
	for i, result := range results {
		rows[i] = doctorSource(result, latencies[i])
	}
	return rows
}

// Doctor checks configuration and provider health only. It neither submits a
// candidate to Layer 1 nor issues any kind of clearance or red-team request.
func (s *Sweeper) Doctor(ctx context.Context, policyPath, domain string) DoctorReport {
	r := DoctorReport{SchemaVersion: "ar.doctor.v1", Verdict: doctorBlocked, Credentials: make(map[string]string), Sources: []DoctorSource{}}
	p, err := LoadPolicy(policyPath)
	if err != nil {
		r.Reason = "missing or invalid --clearance-policy"
		return r
	}
	r.PolicyOK = true
	probes := canaries(domain, p)
	if len(probes) == 0 {
		r.Reason = "invalid --domain"
		return r
	}
	r.Domain, r.Verdict = domain, doctorDegraded
	if s.Offline {
		r.Verdict = doctorOffline
	}
	keys, err := s.loadCredentials()
	for _, name := range credentialNames {
		r.Credentials[name] = "present"
		if keys.values[name] == "" {
			r.Credentials[name] = "missing"
			r.Reason = "missing registry credentials"
		}
	}
	if err != nil {
		r.Reason = "missing or invalid --credentials-env or key file"
	}
	if s.Offline || r.Reason != "" {
		return r
	}
	r.Sources = s.probe(ctx, probes, p, keys)
	switch {
	case slices.ContainsFunc(r.Sources, func(row DoctorSource) bool { return !row.OK }):
		r.Reason = "registry probe failed"
	case domain != "all" || len(r.Sources) != doctorSourceCount:
		r.Reason = "full registry coverage requires --domain all and the complete source policy"
	default:
		r.Verdict = doctorReady
	}
	return r
}
