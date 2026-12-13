package v5

import (
	_ "embed"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"

	"autoresearcher/internal/v5/lean"
	"autoresearcher/internal/v5/oracle"
)

// The two public controls are deliberately solved, independent of any
// candidate. A matching formal goal or a weaker numerical target is scooped.
//
//go:embed priors/Transitive.lean
var transitive []byte

//go:embed priors/overlap.json
var partition []byte

type Source struct {
	ID     string `json:"source"`
	SHA256 string `json:"sha256"`
	Page   int    `json:"page,omitempty"`
}

type comparison struct {
	Source
	Assumptions string `json:"assumptions_imply_prior"`
	Conclusion  string `json:"prior_implies_conclusion"`
	Separation  string `json:"separation"`
}

type priority struct {
	Query       string       `json:"query"`
	Statement   string       `json:"statement_sha256"`
	Comparisons []comparison `json:"comparisons,omitempty"`
}

type priorityReport struct {
	Verdict     string   `json:"verdict"`
	Statement   string   `json:"statement_sha256"`
	Anchor      Source   `json:"anchor"`
	CatalogSHA  string   `json:"catalog_sha256"`
	CatalogSize int      `json:"catalog_size"`
	Leads       []string `json:"title_leads"`
}

type catalogPaper struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Digest    string `json:"pdf_sha256"`
	PageCount int    `json:"page_count"`
}

// No fuzzy match has authority. Text retrieval supplies leads. Exact scope,
// signed-off entailment directions and checked upper bounds decide the screen.
func screen(p problem, pin oracle.Pin) (priorityReport, error) {
	anchor, solved, err := prior(p, pin)
	if err != nil {
		return priorityReport{}, err
	}
	report := priorityReport{Verdict: "UNKNOWN", Statement: pin.StatementSHA256, Anchor: anchor, Leads: []string{}}
	data, err := readInput("research/literature/catalog.json")
	if err != nil {
		return report, err
	}
	var index struct {
		Papers []catalogPaper `json:"papers"`
	}
	if err := jsonv2.Unmarshal(data, &index); err != nil || len(index.Papers) == 0 {
		return report, errors.New("missing or invalid literature catalog")
	}
	report.CatalogSHA = oracle.SHA(data)
	report.CatalogSize = len(index.Papers)
	byID := make(map[string]catalogPaper)
	for _, paper := range index.Papers {
		if paper.ID == "" || paper.Title == "" || paper.PageCount < 1 ||
			!hashRE.MatchString(paper.Digest) || byID[paper.ID].ID != "" {
			return report, errors.New("invalid catalog record")
		}
		byID[paper.ID] = paper
		for _, term := range strings.Fields(strings.ToLower(p.Priority.Query)) {
			if len(term) >= 4 && strings.Contains(strings.ToLower(paper.Title), term) {
				report.Leads = append(report.Leads, paper.ID)
				break
			}
		}
	}
	if solved {
		report.Verdict = "SCOOPED"
		return report, nil
	}
	if strings.TrimSpace(p.Priority.Query) == "" || p.Priority.Statement != pin.StatementSHA256 {
		return report, nil
	}
	anchored := false
	for _, row := range p.Priority.Comparisons {
		if row.Source == anchor {
			anchored = true
		} else if paper, ok := byID[row.ID]; !ok || row.SHA256 != paper.Digest || row.Page < 1 || row.Page > paper.PageCount {
			return report, nil
		}
		if row.Assumptions == "yes" && row.Conclusion == "yes" {
			report.Verdict = "SCOOPED"
			return report, nil
		}
		if !slices.Contains([]string{"yes", "no"}, row.Assumptions) ||
			!slices.Contains([]string{"yes", "no"}, row.Conclusion) || strings.TrimSpace(row.Separation) == "" {
			return report, nil
		}
	}
	if anchored {
		report.Verdict = "OFFLINE_ONLY"
	}
	return report, nil
}

func prior(p problem, pin oracle.Pin) (Source, bool, error) {
	if p.Oracle == "lean" {
		// Bind the specialized equivalence check to this particular prior.
		// A changed proof or statement requires requalifying the mapping.
		source := Source{ID: "lean:transitive", SHA256: oracle.SHA(transitive)}
		if source.SHA256 != "823dfacdc7ab121493ffa9d9d209756d4dc2ff1b08f899edd59e014c84f0085a" {
			return source, false, errors.New("invalid prior theorem")
		}
		solved, err := lean.MatchesTransitivity(p.Conditions, pin)
		return source, solved, err
	}
	var input struct {
		Kind  string          `json:"kind"`
		Half  int             `json:"half_size"`
		Bound json.RawMessage `json:"bound"`
	}
	if err := jsonv2.Unmarshal(p.Conditions, &input); err != nil {
		return Source{}, false, err
	}
	switch input.Kind {
	case "opr14":
		// Identity only. The PDF is not redistributed and this screen never
		// certifies what a page says or novelty outside the frozen comparison.
		return Source{ID: "arXiv:2602.16465v1", SHA256: "3711684a3c303b1d00e860ecaf6715a80b60f7aa8888c1190f0f1eb93328283f", Page: 24}, false, nil
	case "discrete":
		source := Source{ID: "checker:overlap", SHA256: oracle.SHA(partition)}
		var witness struct {
			Half  int   `json:"half_size"`
			A     []int `json:"a"`
			Upper int   `json:"upper"`
		}
		var bound int
		if oracle.Decode(partition, &witness) != nil || oracle.Decode(input.Bound, &bound) != nil ||
			witness.Half != len(witness.A) || witness.Half < 1 {
			return source, false, errors.New("invalid partition prior")
		}
		count := make(map[int]int)
		for i, a := range witness.A {
			if a < 1 || a > 2*witness.Half || slices.Contains(witness.A[:i], a) {
				return source, false, errors.New("invalid partition witness")
			}
			for b := 1; b <= 2*witness.Half; b++ {
				if !slices.Contains(witness.A, b) {
					count[a-b]++
					if count[a-b] > witness.Upper {
						return source, false, errors.New("unsubstantiated prior bound")
					}
				}
			}
		}
		return source, input.Half == witness.Half && bound >= witness.Upper, nil
	default:
		return Source{}, false, errors.New("unknown priority domain")
	}
}
