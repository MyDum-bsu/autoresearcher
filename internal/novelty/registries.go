package novelty

import (
	json "encoding/json/v2"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"autoresearcher/internal/v6/tracks"
)

type published struct {
	Version string `json:"schema_version"`
	Entries []struct {
		ID      string   `json:"id"`
		Title   string   `json:"title"`
		Aliases []string `json:"aliases"`
		Hashes  []string `json:"challenge_sha256s"`
	} `json:"entries"`
}

var prefix = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{1,31}):`)
var separators = regexp.MustCompile(`[[:punct:][:space:]]+`)

func normalize(s string) string {
	return strings.Trim(separators.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
}
func sameClaim(a, b string) bool {
	return a == b || min(utf8.RuneCountInString(a), utf8.RuneCountInString(b)) >= 24 && (strings.Contains(a, b) || strings.Contains(b, a))
}

func Layer1(m CandidateManifest, index string) (NoveltyVerdict, error) {
	root, err := tracks.FindRepoRoot("")
	if err != nil {
		return NoveltyVerdict{}, err
	}
	reg, err := tracks.LoadDNDRegistry(root)
	if err != nil {
		return NoveltyVerdict{}, err
	}
	var grave struct {
		Version   int `json:"schema_version"`
		Witnesses []struct {
			ID         string `json:"id"`
			Hypothesis string `json:"refuted_hypothesis"`
		} `json:"witnesses"`
	}
	raw, err := readFile(filepath.Join(root, "domains/ogu_aro/graveyard_witnesses/registry.json"), 4<<20, false, false)
	bad := errors.New("incomplete local registry")
	if err != nil || json.Unmarshal(raw, &grave) != nil || grave.Version != 1 || len(grave.Witnesses) == 0 {
		return NoveltyVerdict{}, bad
	}
	id, text := normalize(m.ProblemID), normalize(m.Statement)
	match := ""
	for _, w := range grave.Witnesses {
		h := normalize(w.Hypothesis)
		if h == "" || normalize(w.ID) == "" {
			return NoveltyVerdict{}, bad
		}
		p := prefix.FindStringSubmatch(strings.TrimSpace(w.Hypothesis))
		if id == normalize(w.ID) || len(p) > 0 && id == normalize(p[1]) || sameClaim(text, h) {
			match = w.ID
		}
	}
	if index != "" {
		var pub published
		raw, err := readFile(index, 16<<20, false, false)
		if err != nil || Decode(raw, &pub) != nil || pub.Version != "ar.published.v1" {
			return NoveltyVerdict{}, bad
		}
		for _, e := range pub.Entries {
			for _, h := range e.Hashes {
				if !hashPattern.MatchString(h) {
					return NoveltyVerdict{}, bad
				}
			}
			for _, s := range append(slices.Clone(e.Aliases), e.ID, e.Title) {
				k := normalize(s)
				if k == "" {
					return NoveltyVerdict{}, bad
				}
				if id == k || normalize(m.Title) == k || slices.Contains(e.Hashes, m.ChallengeSHA256) {
					match = e.ID
				}
			}
		}
	}
	if match != "" {
		return NoveltyVerdict{Verdict: Duplicate, EntryID: match, Reason: "local registry match"}, nil
	}
	c := Candidate{ProblemID: m.ProblemID, Title: m.Title}
	if m.Statement != "" && m.Statement != m.Title {
		c.Title += " " + m.Statement
	}
	if len(m.Bounds) > 1 {
		return NoveltyVerdict{Verdict: Manual, Reason: "multiple bounds"}, nil
	}
	if len(m.Bounds) == 1 {
		c.Direction = m.Bounds[0].Direction
		c.Bound = m.Bounds[0].Value
	}
	v, err := local(reg, c)
	if err == nil && v.Verdict == "" {
		v.Verdict = Pass
	}
	return v, err
}
