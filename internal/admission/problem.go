package admission

import (
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/verifier"
)

const (
	ProblemSchema = "ar.run.problem.v1"
	Standard      = "STANDARD"
	Moonshot      = "BOUNDED_MOONSHOT"
)

type Problem struct {
	SchemaVersion       string             `json:"schema_version"`
	RunID               string             `json:"run_id"`
	Title               string             `json:"title"`
	Statement           string             `json:"statement"`
	Mode                string             `json:"mode"`
	DomainProfile       string             `json:"domain_profile"`
	Track               string             `json:"track"`
	ProblemID           string             `json:"problem_id"`
	ExecutionKind       string             `json:"execution_kind"`
	ProverFamily        string             `json:"prover_family"`
	ProverModel         string             `json:"prover_model"`
	ReviewerFamily      string             `json:"reviewer_family"`
	RefereeFamily       string             `json:"referee_family"`
	TargetDecl          string             `json:"target_decl"`
	ChallengeDecl       string             `json:"challenge_decl"`
	ChallengeFile       string             `json:"challenge_file"`
	ChallengeSHA256     string             `json:"challenge_sha256"`
	CanonicalParams     map[string]any     `json:"canonical_params"`
	ParentDOIs          []string           `json:"parent_dois"`
	PublicSearchTerms   []string           `json:"public_search_terms"`
	ExplicitGitHubRepos []string           `json:"explicit_github_repos"`
	PublicBenchmark     bool               `json:"public_benchmark"`
	Comparators         []Comparator       `json:"comparators"`
	TargetVenue         string             `json:"target_venue"`
	BudgetCap           BudgetCap          `json:"budget_cap"`
	StructuredCriteria  StructuredCriteria `json:"structured_criteria"`
}

type Comparator struct {
	Citation       string `json:"citation"`
	DOI            string `json:"doi"`
	BaselineResult string `json:"baseline_result"`
}

type BudgetCap struct {
	MaxWallMinutes               int  `json:"max_wall_minutes"`
	MaxWaves                     int  `json:"max_waves"`
	StallWaves                   int  `json:"stall_waves"`
	RequireBarrierArtifactOnStop bool `json:"require_barrier_artifact_on_stop"`
}

func (b BudgetCap) Valid(mode string) bool {
	if b.MaxWallMinutes < 1 || b.MaxWaves < 1 || b.StallWaves < 1 {
		return false
	}
	switch mode {
	case Standard:
		return b.MaxWallMinutes <= 240 && b.MaxWaves <= 8 && b.StallWaves <= 2
	case Moonshot:
		return b.MaxWallMinutes <= 90 && b.MaxWaves <= 3 && b.StallWaves == 1 && b.RequireBarrierArtifactOnStop
	}
	return false
}

func (p Problem) WorkerTemplate() string {
	switch p.ProverFamily {
	case "openai":
		return "pi-astra-persist"
	case "google":
		return "pi-neon-persist"
	}
	return ""
}

func (p Problem) validFamilies(policy novelty.Policy) bool {
	return p.WorkerTemplate() != "" && policy.ModelToFamily(p.ProverModel) == p.ProverFamily &&
		policy.RedTeamPubs[p.ReviewerFamily] != nil && p.ReviewerFamily != p.ProverFamily &&
		policy.RedTeamPubs[p.RefereeFamily] != nil && p.RefereeFamily != p.ProverFamily
}

var leanName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)*$`)

// ToCandidateManifest constructs exactly the Lean parameters used by
// verifier.Options.Preflight. Do not copy arbitrary caller-provided parameters.
func (p Problem) ToCandidateManifest() (novelty.CandidateManifest, error) {
	params := map[string]any{}
	if p.ChallengeDecl != "" {
		if !leanName.MatchString(p.ChallengeDecl) {
			return novelty.CandidateManifest{}, errors.New("invalid challenge declaration")
		}
		params["challenge_decl"] = p.ChallengeDecl
	}
	if p.ExecutionKind != novelty.Lean || !reflect.DeepEqual(p.CanonicalParams, params) {
		return novelty.CandidateManifest{}, errors.New("invalid Lean execution parameters")
	}
	m := novelty.CandidateManifest{
		SchemaVersion: "ar.candidate.v2", ProblemID: p.ProblemID, Title: p.Title, Statement: p.Statement,
		Track: p.Track, DomainProfile: p.DomainProfile, ExecutionKind: p.ExecutionKind,
		TargetDecl: p.TargetDecl, ChallengeSHA256: p.ChallengeSHA256, CanonicalParams: params,
		PublicSearchTerms: append([]string{}, p.PublicSearchTerms...), PublicBenchmark: p.PublicBenchmark,
		ParentWorkDOIs: append([]string{}, p.ParentDOIs...), ExplicitGitHubRepos: append([]string{}, p.ExplicitGitHubRepos...),
		Bounds: []novelty.Bound{},
	}
	return m, m.Validate()
}

func loadProblem(root *os.Root) (Problem, error) {
	var p Problem
	if err := decode(root, ProblemPath, maxInput, &p); err != nil {
		return Problem{}, err
	}
	if p.SchemaVersion != ProblemSchema || p.ChallengeFile != ChallengePath || p.Mode != Standard && p.Mode != Moonshot {
		return Problem{}, errors.New("invalid problem schema, challenge path or mode")
	}
	for _, s := range []string{p.RunID, p.Title, p.Statement, p.TargetVenue} {
		if strings.TrimSpace(s) == "" {
			return Problem{}, errors.New("missing problem metadata")
		}
	}
	if _, err := p.ToCandidateManifest(); err != nil {
		return Problem{}, err
	}
	return p, nil
}

// LoadProblem decodes the closed intake schema; it does not authorize work.
func LoadProblem(runDir string) (Problem, error) {
	root, err := openDir(runDir)
	if err != nil {
		return Problem{}, err
	}
	defer root.Close()
	return loadProblem(root)
}

// Match a declared name, not a reference, prefix, comment or quoted example.
// Like the verifier, permit the implicit outer Challenge namespace.
var declaration = regexp.MustCompile(`^(?:@\[[^]]+\]\s+)*(?:(?:public|protected|noncomputable)\s+)*(?:theorem|lemma|def|abbrev|opaque)\s+([A-Za-z_][A-Za-z0-9_'.]*)(?:\s|:|\(|\{|\[|$)`)

func declares(src, target string) bool {
	var scopes []string
	var namespace string
	for line := range strings.SplitSeq(verifier.StripLeanCommentsAndStrings(src), "\n") {
		line = strings.TrimSpace(line)
		if m := declaration.FindStringSubmatch(line); m != nil {
			name := namespace + m[1]
			if name == target || name == "Challenge."+target {
				return true
			}
			continue
		}
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "namespace":
			if len(words) != 2 {
				return false
			}
			scopes = append(scopes, namespace)
			namespace += words[1] + "."
		case "section", "noncomputable":
			scopes = append(scopes, namespace)
		case "end":
			if n := len(scopes); n > 0 {
				namespace, scopes = scopes[n-1], scopes[:n-1]
			}
		}
	}
	return false
}

func specIntegrity(root *os.Root, p Problem, src []byte) bool {
	if !utf8.Valid(src) || sha(src) != p.ChallengeSHA256 {
		return false
	}
	if _, err := read(root, ExtractsPath, 32<<20); err != nil {
		return false
	}
	sorry, forbidden := verifier.ScanStaticForbidden(string(src))
	return sorry == 0 && len(forbidden) == 0 && declares(string(src), p.TargetDecl)
}
