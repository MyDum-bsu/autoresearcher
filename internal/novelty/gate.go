// Package novelty screens proposed claims before a proof search starts.
package novelty

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"autoresearcher/internal/v6/tracks"
)

type Status string

const (
	Pass        Status = "PASS_NOVEL"
	Duplicate   Status = "REJECT_DUPLICATE"
	Weaker      Status = "REJECT_WEAKER_BOUND"
	Manual      Status = "NEEDS_MANUAL_LIT_CHECK"
	KnownRecord        = "REJECT_KNOWN_RECORD"
)

type Candidate struct {
	ProblemID string   `json:"problem_id"`
	Title     string   `json:"title,omitempty"`
	Keywords  []string `json:"keywords,omitempty"`
	Bound     string   `json:"bound,omitempty"`
	Direction string   `json:"direction,omitempty"`
}

type NoveltyVerdict struct {
	Verdict  Status   `json:"verdict"`
	Reason   string   `json:"reason"`
	EntryID  string   `json:"entry_id,omitempty"`
	Record   string   `json:"record,omitempty"`
	Query    []string `json:"query,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
}

type Paper struct{ ID, Title, Abstract string }
type Literature interface {
	Search(context.Context, []string) ([]Paper, error)
}
type SearchFunc func(context.Context, []string) ([]Paper, error)

func (f SearchFunc) Search(ctx context.Context, q []string) ([]Paper, error) { return f(ctx, q) }

var fold = strings.NewReplacer("ő", "o", "ö", "o", "á", "a", "é", "e", "τ", "tau", "₅", "5", "₆", "6", "₇", "7", "≤", "<=", "≥", ">=")
var tau = regexp.MustCompile(`\btau[\s_-]*([567])\b`)

func words(s string) string {
	s = fold.Replace(strings.ToLower(s))
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	return tau.ReplaceAllString(s, "tau$1")
}

// Allow minor typos, never changes in digits (including dimension or problem number).
var digits = regexp.MustCompile(`[0-9]+`)

func similar(a, b string) bool {
	if a == b {
		return true
	}
	if len(b) < 6 || len(a) > len(b)+2 || len(a) < len(b)-2 || strings.Join(digits.FindAllString(a, -1), ",") != strings.Join(digits.FindAllString(b, -1), ",") {
		return false
	}
	row := make([]int, len(b)+1)
	for i := range row {
		row[i] = i
	}
	for i := 0; i < len(a); i++ {
		prev := row[0]
		row[0]++
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i] == b[j-1] {
				cost = 0
			}
			prev, row[j] = row[j], min(prev+cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)] <= min(2, len(b)/6)
}

func contains(text string, aliases []string) bool {
	fields := strings.Fields(text)
	for _, a := range aliases {
		alias := words(a)
		n := len(strings.Fields(alias))
		if n == 0 {
			continue
		}
		for i := 0; i+n <= len(fields); i++ {
			if similar(strings.Join(fields[i:i+n], " "), alias) {
				return true
			}
		}
	}
	return false
}

var comparison = regexp.MustCompile(`(?i)(<=?|>=?|\b(?:upper|lower)(?:\s+bound)?\s*[:=]?)\s*([+-]?[0-9.][0-9./e+-]*)`)
var ineqCue = regexp.MustCompile(`(?i)(?:<=?|>=?|\b(?:upper|lower)(?:\s+bound)?\s*[:=]|\b(?:upper|lower)\s+bound\b)`)
var opSpacer = regexp.MustCompile(`(<=|>=|<|>)`)
var number = regexp.MustCompile(`^[+-]?(?:[0-9]+/[0-9]+|[0-9]*\.[0-9]+|[0-9]+)$`)

func matchesAliasThreshold(dir string, bound *big.Rat, aliases []string) bool {
	if bound == nil {
		return false
	}
	for _, a := range aliases {
		af := fold.Replace(strings.ToLower(a))
		for _, m := range comparison.FindAllStringSubmatch(af, -1) {
			ad := "upper"
			if strings.HasPrefix(m[1], ">") || strings.HasPrefix(m[1], "lower") {
				ad = "lower"
			}
			if ad != dir {
				continue
			}
			if r, err := rational(m[2]); err == nil && bound.Cmp(r) == 0 {
				return true
			}
		}
	}
	return false
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizeOps(s string) string {
	return collapseSpaces(opSpacer.ReplaceAllString(fold.Replace(strings.ToLower(s)), " $1 "))
}

func safeAfterBound(rest string) bool {
	if rest == "" {
		return true
	}
	// A bound cannot be directly concatenated to another token without whitespace/punctuation.
	first := rest[0]
	if first != ' ' && first != '\t' && first != ',' && first != ';' && first != ':' && first != '.' {
		return false
	}
	trimmed := strings.TrimSpace(rest)
	if trimmed == "" {
		return true
	}
	// Comma/semicolon/colon is prose punctuation only when followed by whitespace or end-of-string
	// (rejecting digit separators like "42,000").
	if trimmed[0] == ',' || trimmed[0] == ';' || trimmed[0] == ':' {
		return len(trimmed) == 1 || trimmed[1] == ' ' || trimmed[1] == '\t'
	}
	tok := strings.Fields(trimmed)[0]
	tok = strings.TrimRight(tok, ",.;:")
	if len(tok) < 2 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < 'a' || tok[i] > 'z' {
			return false
		}
	}
	switch tok {
	case "times", "plus", "minus", "over", "mod", "divided", "multiplied":
		return false
	}
	return true
}

func isBoundaryChar(b byte) bool {
	return !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '.')
}

func containsExactPhrase(text, phrase string) bool {
	if phrase == "" {
		return false
	}
	for off := 0; off <= len(text)-len(phrase); {
		idx := strings.Index(text[off:], phrase)
		if idx < 0 {
			return false
		}
		start := off + idx
		end := start + len(phrase)
		leftOK := start == 0 || isBoundaryChar(text[start-1])
		rightOK := end == len(text) || isBoundaryChar(text[end])
		if leftOK && rightOK {
			return true
		}
		off = start + 1
	}
	return false
}

func rational(s string) (*big.Rat, error) {
	if len(s) <= 128 && number.MatchString(s) {
		if n, d, fraction := strings.Cut(s, "/"); fraction {
			// Rat.SetString interprets a leading zero in a fraction as octal.
			// Both endpoints of a registry comparison use decimal digits.
			num, okN := new(big.Int).SetString(n, 10)
			den, okD := new(big.Int).SetString(d, 10)
			if okN && okD && den.Sign() > 0 {
				return new(big.Rat).SetFrac(num, den), nil
			}
		} else if r, ok := new(big.Rat).SetString(s); ok {
			return r, nil
		}
	}
	return nil, fmt.Errorf("invalid decimal or fraction %q", s)
}

func local(reg *tracks.DNDRegistry, c Candidate) (NoveltyVerdict, error) {
	if reg == nil || len(reg.Entries) == 0 {
		return NoveltyVerdict{}, errors.New("empty registry")
	}
	raw := strings.TrimSpace(c.ProblemID + " " + c.Title)
	normalized := words(raw)
	if words(c.ProblemID) == "" || len(raw) > 2048 {
		return NoveltyVerdict{}, errors.New("provide a problem ID and at most 2048 bytes of claim text")
	}
	dir, value := c.Direction, c.Bound
	folded := collapseSpaces(fold.Replace(strings.ToLower(raw)))
	claims := comparison.FindAllStringSubmatch(folded, -1)
	claimIdx := comparison.FindAllStringSubmatchIndex(folded, -1)
	cues := ineqCue.FindAllStringIndex(folded, -1)
	matchesAnyRecord := false
	for _, e := range reg.Entries {
		if len(e.Records) == 0 {
			continue
		}
		if similar(words(c.ProblemID), words(e.ID)) {
			matchesAnyRecord = true
			break
		}
		for _, r := range e.Records {
			if contains(normalized, r.Aliases) {
				matchesAnyRecord = true
				break
			}
		}
		if matchesAnyRecord {
			break
		}
	}
	strict := false
	if len(claims) > 1 || (matchesAnyRecord && len(cues) > 1) {
		return NoveltyVerdict{Verdict: Manual, Reason: "multiple bounds in claim"}, nil
	}
	if matchesAnyRecord && len(claims) == 0 && len(cues) > 0 {
		return NoveltyVerdict{Verdict: Manual, Reason: "unparsed bound expression"}, nil
	}
	if len(claims) == 1 {
		if matchesAnyRecord {
			for _, cue := range cues {
				if cue[0] < claimIdx[0][0] || cue[1] > claimIdx[0][1] {
					return NoveltyVerdict{Verdict: Manual, Reason: "multiple or unparsed bounds in claim"}, nil
				}
			}
		}
		if (matchesAnyRecord || dir != "" || value != "") && !safeAfterBound(folded[claimIdx[0][1]:]) {
			return NoveltyVerdict{Verdict: Manual, Reason: "compound or partial bound expression"}, nil
		}
		op := claims[0][1]
		strict = op == "<" || op == ">"
		d := "upper"
		if strings.HasPrefix(op, ">") || strings.HasPrefix(op, "lower") {
			d = "lower"
		}
		if (dir != "" && dir != d) || (value != "" && value != claims[0][2]) {
			return NoveltyVerdict{}, errors.New("conflicting bounds")
		}
		dir, value = d, claims[0][2]
	}
	var bound *big.Rat
	if dir != "" || value != "" {
		if dir != "upper" && dir != "lower" {
			return NoveltyVerdict{}, errors.New("bound requires upper or lower direction")
		}
		var err error
		bound, err = rational(value)
		if err != nil {
			return NoveltyVerdict{}, err
		}
	}

	var pending NoveltyVerdict
	policyText := folded
	for _, e := range reg.Entries {
		idMatch := similar(words(c.ProblemID), words(e.ID))
		duplicate := NoveltyVerdict{Verdict: Duplicate, EntryID: e.ID, Reason: "registry match"}
		if len(e.Records) == 0 {
			if idMatch || contains(normalized, append([]string{e.Title}, e.Aliases...)) {
				return duplicate, nil
			}
		} else if idMatch && bound == nil {
			return duplicate, nil
		}
		if bound == nil {
			continue
		}
		matched := false
		for _, r := range e.Records {
			if !(idMatch && len(e.Records) == 1) && !contains(normalized, r.Aliases) {
				continue
			}
			if matched {
				return NoveltyVerdict{Verdict: Manual, EntryID: e.ID, Reason: "ambiguous record identifier"}, nil
			}
			matched = true
			record := r.Upper
			if dir == "lower" {
				record = r.Lower
			}
			if record == "" {
				pending = NoveltyVerdict{Verdict: Manual, EntryID: e.ID, Reason: "unlisted bound direction"}
				continue
			}
			threshold, err := rational(record)
			if err != nil {
				return NoveltyVerdict{}, err
			}
			cmp := bound.Cmp(threshold)
			if dir == "lower" {
				cmp = -cmp
			}
			if cmp > 0 || cmp == 0 && !strict {
				return NoveltyVerdict{Verdict: Weaker, EntryID: e.ID, Reason: KnownRecord, Record: dir + " " + record}, nil
			}
			if !strict && matchesAliasThreshold(dir, bound, e.Aliases) {
				return NoveltyVerdict{Verdict: Duplicate, EntryID: e.ID, Reason: "historical alias threshold"}, nil
			}
			// A historical regex may match just the leading digits of a
			// strictly tighter value. Keep exact historical aliases blocked.
			if len(claims) == 1 && !slices.ContainsFunc(e.Aliases, func(alias string) bool {
				return containsExactPhrase(normalizeOps(folded), normalizeOps(alias))
			}) {
				policyText = strings.Replace(folded, claims[0][0], " ", 1)
			}
		}
		if idMatch && !matched {
			return duplicate, nil
		}
	}
	// Preserve v6 policies, including open exceptions and historical rounded records.
	m, err := reg.CheckDup(policyText)
	if err != nil {
		return NoveltyVerdict{}, err
	}
	if m.Blocked {
		return NoveltyVerdict{Verdict: Duplicate, EntryID: m.EntryID, Reason: m.MatchedBy}, nil
	}
	return pending, nil
}

// Check never upgrades an unavailable or ambiguous search to a pass.
func Check(ctx context.Context, reg *tracks.DNDRegistry, c Candidate, lit Literature) (NoveltyVerdict, error) {
	v, err := local(reg, c)
	if err != nil || v.Verdict != "" {
		return v, err
	}
	q := c.Keywords
	title := words(c.Title)
	if title == "" {
		title = words(c.ProblemID)
	}
	if len(q) == 0 {
		q = []string{title}
	}
	v = NoveltyVerdict{Verdict: Manual, Reason: "literature unavailable", Query: q}
	if lit == nil {
		return v, nil
	}
	hits, err := lit.Search(ctx, q)
	if err != nil {
		v.Reason = err.Error()
		return v, nil
	}
	if ctx.Err() != nil {
		return v, nil
	}
	if len(hits) == 0 {
		v.Verdict = Pass
		v.Reason = "registry clear and no matching preprints"
		return v, nil
	}
	v.Reason = "review related preprints"
	for _, p := range hits {
		v.Evidence = append(v.Evidence, p.ID)
		if words(p.Title) == title || len(title) >= 18 && strings.Contains(" "+words(p.Abstract)+" ", " "+title+" ") {
			v.Verdict = Duplicate
			v.Reason = "matching title or claim in abstract"
		}
	}
	return v, nil
}
