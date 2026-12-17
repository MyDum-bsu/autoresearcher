package tracks

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DNDRegistry mirrors research/v6/do_not_duplicate_2026_12.json.
type DNDRegistry struct {
	SchemaVersion string     `json:"schema_version"`
	AsOfDate      string     `json:"as_of_date"`
	Description   string     `json:"description"`
	Entries       []DNDEntry `json:"entries"`
}

// DNDEntry represents one blocked or audit-only frontier mathematical target.
type DNDEntry struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Status         string   `json:"status"`
	Attribution    string   `json:"attribution"`
	Date           string   `json:"date"`
	Policy         string   `json:"policy"`
	Aliases        []string `json:"aliases"`
	Patterns       []string `json:"patterns"`
	OpenExceptions []string `json:"open_exceptions"`
	Records        []Record `json:"records,omitempty"`
}

// Record keeps decimal and rational thresholds exact across JSON round trips.
type Record struct {
	Aliases []string `json:"aliases"`
	Lower   string   `json:"lower,omitempty"`
	Upper   string   `json:"upper,omitempty"`
}

// DNDMatch describes why a query was blocked by the Do-Not-Duplicate registry.
type DNDMatch struct {
	Query       string `json:"query"`
	Blocked     bool   `json:"blocked"`
	EntryID     string `json:"entry_id,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status,omitempty"`
	Policy      string `json:"policy,omitempty"`
	Attribution string `json:"attribution,omitempty"`
	MatchedBy   string `json:"matched_by,omitempty"`
}

// Problem represents an open research target within a track pack.
type Problem struct {
	ID                   string         `json:"id"`
	Title                string         `json:"title"`
	TitleRU              string         `json:"title_ru,omitempty"`
	Source               string         `json:"source,omitempty"`
	FormalConjecturesRef string         `json:"formal_conjectures_ref,omitempty"`
	Status               string         `json:"status"`
	Strategy             string         `json:"strategy,omitempty"`
	Evaluator            string         `json:"evaluator"`
	Params               map[string]any `json:"params,omitempty"`
	ClaimClass           string         `json:"claim_class,omitempty"`
	LeanModule           string         `json:"lean_module,omitempty"`
	LeanFile             string         `json:"lean_file,omitempty"`
	Summary              string         `json:"summary"`
	SummaryRU            string         `json:"summary_ru,omitempty"`
	Priority             int            `json:"priority"`
	Tags                 []string       `json:"tags,omitempty"`
	CurrentBounds        map[string]any `json:"current_bounds,omitempty"`
}

// TrackPack represents one of the three v6 research tracks.
type TrackPack struct {
	SchemaVersion string    `json:"schema_version"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Problems      []Problem `json:"problems"`
}

// Catalog aggregates all loaded track packs.
type Catalog struct {
	AsOfDate string      `json:"as_of_date"`
	Tracks   []TrackPack `json:"tracks"`
}

// FindRepoRoot walks upward from startDir looking for research/v6/do_not_duplicate_2026_12.json.
func FindRepoRoot(startDir string) (string, error) {
	if startDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		startDir = wd
	}
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		cand := filepath.Join(dir, "research", "v6", "do_not_duplicate_2026_12.json")
		if _, err := os.Stat(cand); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not locate research/v6/do_not_duplicate_2026_12.json")
		}
		dir = parent
	}
}

// LoadDNDRegistry reads and parses the Dec-2026 Do-Not-Duplicate registry.
func LoadDNDRegistry(repoRoot string) (*DNDRegistry, error) {
	root, err := FindRepoRoot(repoRoot)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, "research", "v6", "do_not_duplicate_2026_12.json"))
	if err != nil {
		return nil, err
	}
	var reg DNDRegistry
	if err := jsonv2.Unmarshal(raw, &reg, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("parse dnd registry: %w", err)
	}
	if reg.SchemaVersion != "ar-v6.dnd.v1" || len(reg.Entries) == 0 {
		return nil, errors.New("invalid DND registry")
	}
	ids := map[string]bool{}
	for _, e := range reg.Entries {
		if e.ID == "" || ids[e.ID] || e.Title == "" || e.Policy == "" || len(e.Aliases)+len(e.Patterns) == 0 {
			return nil, errors.New("invalid DND entry")
		}
		ids[e.ID] = true
		for _, p := range e.Patterns {
			if _, err := regexp.Compile("(?i)" + p); err != nil {
				return nil, err
			}
		}
		for _, r := range e.Records {
			if len(r.Aliases) == 0 || r.Lower == "" && r.Upper == "" {
				return nil, errors.New("invalid DND record")
			}
			for _, s := range []string{r.Lower, r.Upper} {
				if _, ok := new(big.Rat).SetString(s); s != "" && !ok {
					return nil, errors.New("invalid DND bound")
				}
			}
		}
	}
	// Supplement to the frozen v1 file. The two public claims are
	// references for manual review, never inferred merged-PR evidence.
	if !ids["wowii-conj-402"] {
		reg.Entries = append(reg.Entries, DNDEntry{
			ID:          "wowii-conj-402",
			Title:       "WOWII conjecture 402",
			Status:      "CLAIMED_2026",
			Policy:      "do not duplicate",
			Attribution: "google-deepmind/formal-conjectures #10209, #10549",
			Aliases: []string{
				"wowii-conj-402",
				"wowii-402",
				"WOWII conjecture 402",
				"WOWII #402",
				"Written on the Wall II conjecture 402",
			},
			Patterns: []string{
				`\b(?:wowii|written\s+on\s+the\s+wall\s+ii)[-\s]*(?:conj(?:ecture)?\.?[-\s]*)?#?0*402\b`,
			},
		})
	}
	return &reg, nil
}

var unicodeDashReplacer = strings.NewReplacer(
	"\u2010", "-", // HYPHEN
	"\u2011", "-", // NON-BREAKING HYPHEN
	"\u2012", "-", // FIGURE DASH
	"\u2013", "-", // EN DASH
	"\u2014", "-", // EM DASH
	"\u2015", "-", // HORIZONTAL BAR
	"\u2212", "-", // MINUS SIGN
	"\ufe58", "-", // SMALL EM DASH
	"\ufe63", "-", // SMALL HYPHEN-MINUS
	"\uff0d", "-", // FULLWIDTH HYPHEN-MINUS
	"\u2018", "'", // LEFT SINGLE QUOTATION MARK
	"\u2019", "'", // RIGHT SINGLE QUOTATION MARK
	"\u02bc", "'", // MODIFIER LETTER APOSTROPHE
)

func normalizeSpaces(s string) string {
	normalized := unicodeDashReplacer.Replace(s)
	return strings.Join(strings.Fields(strings.TrimSpace(normalized)), " ")
}

func stripAllowedSpans(text string, exceptions []string) string {
	residual := normalizeSpaces(text)
	if len(exceptions) == 0 || residual == "" {
		return residual
	}
	sortedExc := make([]string, 0, len(exceptions))
	for _, exc := range exceptions {
		n := normalizeSpaces(exc)
		if n != "" {
			sortedExc = append(sortedExc, n)
		}
	}
	sort.Slice(sortedExc, func(i, j int) bool {
		if len(sortedExc[i]) != len(sortedExc[j]) {
			return len(sortedExc[i]) > len(sortedExc[j])
		}
		return sortedExc[i] < sortedExc[j]
	})
	for _, exc := range sortedExc {
		pat := `(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(exc) + `($|[^a-z0-9])`
		re, err := regexp.Compile(pat)
		if err != nil {
			continue
		}
		for {
			next := normalizeSpaces(re.ReplaceAllString(residual, "${1} ${2}"))
			if next == residual {
				break
			}
			residual = next
			if residual == "" {
				return ""
			}
		}
	}
	return residual
}

// CheckDup fails closed if query (after stripping ONLY exact matched allowed spans per entry)
// matches any entry in the Do-Not-Duplicate registry.
func (r *DNDRegistry) CheckDup(query string) (DNDMatch, error) {
	norm := normalizeSpaces(query)
	if norm == "" {
		return DNDMatch{}, errors.New("empty problem query")
	}
	for _, entry := range r.Entries {
		residual := stripAllowedSpans(norm, entry.OpenExceptions)
		if residual == "" {
			continue
		}
		resLower := strings.ToLower(residual)
		for _, alias := range entry.Aliases {
			al := strings.ToLower(normalizeSpaces(alias))
			if al == "" {
				continue
			}
			if resLower == al {
				return DNDMatch{
					Query:       norm,
					Blocked:     true,
					EntryID:     entry.ID,
					Title:       entry.Title,
					Status:      entry.Status,
					Policy:      entry.Policy,
					Attribution: entry.Attribution,
					MatchedBy:   "alias:" + alias,
				}, nil
			}
			pat := `(?:^|[^a-z0-9])` + regexp.QuoteMeta(al) + `(?:$|[^a-z0-9])`
			re, err := regexp.Compile(pat)
			if err == nil && re.MatchString(resLower) {
				return DNDMatch{
					Query:       norm,
					Blocked:     true,
					EntryID:     entry.ID,
					Title:       entry.Title,
					Status:      entry.Status,
					Policy:      entry.Policy,
					Attribution: entry.Attribution,
					MatchedBy:   "alias:" + alias,
				}, nil
			}
		}
		for _, pat := range entry.Patterns {
			re, err := regexp.Compile("(?i)" + pat)
			if err != nil {
				return DNDMatch{}, fmt.Errorf("invalid regex in %s: %w", entry.ID, err)
			}
			if re.MatchString(residual) {
				return DNDMatch{
					Query:       norm,
					Blocked:     true,
					EntryID:     entry.ID,
					Title:       entry.Title,
					Status:      entry.Status,
					Policy:      entry.Policy,
					Attribution: entry.Attribution,
					MatchedBy:   "pattern:" + pat,
				}, nil
			}
		}
	}
	return DNDMatch{Query: norm, Blocked: false}, nil
}

// LoadCatalog reads all track packs under research/v6/tracks/.
func LoadCatalog(repoRoot string) (*Catalog, error) {
	root, err := FindRepoRoot(repoRoot)
	if err != nil {
		return nil, err
	}
	reg, err := LoadDNDRegistry(root)
	if err != nil {
		return nil, err
	}
	tracksDir := filepath.Join(root, "research", "v6", "tracks")
	entries, err := os.ReadDir(tracksDir)
	if err != nil {
		return nil, err
	}
	var packs []TrackPack
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(tracksDir, ent.Name()))
		if err != nil {
			return nil, err
		}
		var pack TrackPack
		if err := json.Unmarshal(raw, &pack); err != nil {
			return nil, fmt.Errorf("parse %s: %w", ent.Name(), err)
		}
		packs = append(packs, pack)
	}
	sort.Slice(packs, func(i, j int) bool { return packs[i].ID < packs[j].ID })
	return &Catalog{AsOfDate: reg.AsOfDate, Tracks: packs}, nil
}

// GetTrack returns the TrackPack matching id (e.g. "track1", "track2", "track3").
func (c *Catalog) GetTrack(id string) (*TrackPack, error) {
	for i := range c.Tracks {
		if c.Tracks[i].ID == id {
			return &c.Tracks[i], nil
		}
	}
	return nil, fmt.Errorf("unknown track %q", id)
}
