package novelty

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var githubURL = regexp.MustCompile(`^https://github\.com/[^/]+/[^/]+/(issues|pull|blob)/[^/?#]+`)

var sorryWord = regexp.MustCompile(`\bsorry\b`)

func (a *adapter) githubQueries(kind, q string) []string {
	repos := a.m.ExplicitGitHubRepos
	defaultLean := len(repos) == 0 && a.m.ExecutionKind == Lean && !a.m.PublicBenchmark
	if defaultLean {
		repos = []string{"", "leanprover-community/mathlib4", "google-deepmind/formal-conjectures"}
		if kind == "code" {
			q += " language:Lean"
		}
	} else if len(repos) == 0 {
		repos = []string{""}
	}
	var queries []string
	for _, repo := range repos {
		query := q
		if repo != "" {
			query += " repo:" + repo
		} else if defaultLean && kind == "issues" {
			query += " Lean"
		}
		if kind == "issues" {
			// Issue search requires a top-level type and rejects language qualifiers.
			queries = append(queries, query+" is:issue", query+" is:pull-request")
		} else {
			queries = append(queries, query)
		}
	}
	return queries
}

func (a *adapter) github(q string) error {
	if a.token == "" {
		return errors.New("missing GitHub read-only token")
	}
	kind := strings.TrimPrefix(a.Name, "github_")
	family, number := identity(a.m.ProblemID)
	queries := a.githubQueries(kind, q)
	for i, query := range queries {
		a.Query = strings.Join(queries[:i+1], "; ")
		var p struct {
			Incomplete *bool `json:"incomplete_results"`
			Count      *int  `json:"total_count"`
			Items      []struct {
				URL   string `json:"html_url"`
				Title string `json:"title"`
				Name  string `json:"name"`
				Path  string `json:"path"`
				Body  string `json:"body"`
				State string `json:"state"`
				PR    *struct {
					Merged *string `json:"merged_at"`
				} `json:"pull_request"`
				Matches []struct {
					Fragment string `json:"fragment"`
				} `json:"text_matches"`
			} `json:"items"`
		}
		hdr := http.Header{"Accept": {"application/vnd.github.text-match+json"}}
		raw, err := a.request("https://api.github.com/search/"+kind, url.Values{"q": {query}, "per_page": {"30"}}, nil, hdr)
		if err != nil {
			return err
		}
		if a.media != "application/json" || wireJSON(raw, &p) != nil || p.Incomplete == nil || *p.Incomplete || p.Count == nil || p.Items == nil || *p.Count < len(p.Items) || len(p.Items) > 30 {
			return errWire
		}
		found := false
		for _, item := range p.Items {
			if !githubURL.MatchString(item.URL) {
				return errWire
			}
			title := item.Title
			if title == "" {
				title = item.Path
			}
			if title == "" {
				title = item.Name
			}
			text := title + " " + item.Body
			for _, m := range item.Matches {
				text += " " + m.Fragment
			}
			class := Reference
			switch {
			case kind == "issues" && item.State == "closed" && item.PR != nil && item.PR.Merged != nil && *item.PR.Merged != "" &&
				strings.HasPrefix(item.URL, "https://github.com/google-deepmind/formal-conjectures/pull/") &&
				family != "" && mentionsProblem(text, family, number):
				class = Confirmed
				found = true
			case sorryWord.MatchString(text):
				class = OpenStatement
			case kind == "issues":
				class = Claimed
			}
			if a.add(class, title, item.URL) != nil {
				return errWire
			}
		}
		if *p.Count > len(p.Items) && !found {
			if !a.doctorProbe || len(p.Items) == 0 {
				return errCap
			}
		}
	}
	return nil
}

var (
	numberLine    = regexp.MustCompile(`^- number: (?:"([0-9]+)"|'([0-9]+)'|([0-9]+))$`)
	fieldLine     = regexp.MustCompile(`^(  |    )([a-z_]+):(?: (.+))?$`)
	inlineState   = regexp.MustCompile(`^\{ *state: *([^,{}]+) *\}$`)
	yamlState     = regexp.MustCompile(`^[a-zA-Z][a-zA-Z ()_-]*$`)
	forbiddenYAML = regexp.MustCompile(`(?:^|[\s\[,{:])(?:[&*!][^\s]+|<<:)`)
)

// Only the registry's flat records and one mapping level are supported. A
// wrapped quoted note/list cannot introduce another status or record.
func parseErdos(raw []byte) (map[string]string, error) {
	out := map[string]string{}
	id, section, continuation := "", "", ""
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimRight(line, " \r")
		if line == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if strings.Contains(line, "\t") || forbiddenYAML.MatchString(line) {
			return nil, errWire
		}
		if continuation == ">-" {
			if strings.HasPrefix(line, "      ") {
				continue
			}
			continuation = ""
		}
		if continuation != "" {
			if !strings.HasPrefix(line, "    ") || fieldLine.MatchString(line) {
				return nil, errWire
			}
			if strings.HasSuffix(line, continuation) {
				continuation = ""
			}
			continue
		}
		if m := numberLine.FindStringSubmatch(line); m != nil {
			if id != "" && out[id] == "" {
				return nil, errWire
			}
			n, err := strconv.Atoi(m[1] + m[2] + m[3])
			if err != nil || n <= 0 {
				return nil, errWire
			}
			id = strconv.Itoa(n)
			if _, ok := out[id]; ok {
				return nil, errWire
			}
			out[id] = ""
			section = ""
			seen = map[string]bool{}
			continue
		}
		m := fieldLine.FindStringSubmatch(line)
		if id == "" || m == nil {
			return nil, errWire
		}
		key, val := m[2], m[3]
		if len(m[1]) == 2 {
			section = ""
			if val == "" {
				section = key
			}
		} else if section == "" {
			return nil, errWire
		} else {
			key = section + "." + key
		}
		if seen[key] {
			return nil, errWire
		}
		seen[key] = true
		if key == "status" && val != "" {
			match := inlineState.FindStringSubmatch(val)
			if match == nil {
				return nil, errWire
			}
			val = strings.TrimSpace(match[1])
			key = "status.state"
		}
		if key == "status.state" {
			if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[0] == val[len(val)-1] {
				val = val[1 : len(val)-1]
			}
			if !yamlState.MatchString(val) {
				return nil, errWire
			}
			out[id] = val
		} else if val == ">-" && strings.HasSuffix(key, ".note") {
			continuation = ">-"
		} else if strings.HasPrefix(val, `"`) && !strings.HasSuffix(val, `"`) {
			continuation = `"`
		} else if strings.HasPrefix(val, "[") && !strings.HasSuffix(val, "]") {
			continuation = "]"
		}
	}
	if id == "" || out[id] == "" || continuation != "" {
		return nil, errWire
	}
	return out, nil
}
func (a *adapter) erdos() error {
	a.s.mu.Lock()
	cache := a.s.cache
	a.s.mu.Unlock()
	h := http.Header{}
	if cache.etag != "" {
		h.Set("If-None-Match", cache.etag)
	}
	b, err := a.request("https://raw.githubusercontent.com/teorth/erdosproblems/main/data/problems.yaml", nil, nil, h)
	if a.HTTPStatus == 304 && err == errHTTP && cache.etag != "" && time.Since(cache.at) <= time.Hour && (a.header.Get("ETag") == "" || a.header.Get("ETag") == cache.etag) {
		b = cache.body
	} else if err != nil {
		return err
	}
	records, err := parseErdos(b)
	if err != nil {
		return err
	}
	if a.HTTPStatus == 304 {
		a.EffectiveStatus = "validated_cache"
	} else {
		a.s.mu.Lock()
		a.s.cache.body = b
		a.s.cache.etag = a.header.Get("ETag")
		a.s.cache.at = time.Now()
		a.s.mu.Unlock()
	}
	f, n := identity(a.m.ProblemID)
	if f != "erdos" {
		return nil
	}
	state := records[n]
	if state == "" {
		return errWire
	}
	class := OpenStatement
	if slices.Contains([]string{"proved", "disproved", "solved", "proved (Lean)", "disproved (Lean)"}, state) {
		class = Confirmed
	}
	return a.add(class, "Erdos "+n+": "+state, "https://www.erdosproblems.com/"+n)
}
