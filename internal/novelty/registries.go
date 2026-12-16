package novelty

import (
	"bytes"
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

var (
	prefix          = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{1,31}):`)
	separators      = regexp.MustCompile(`[[:punct:][:space:]]+`)
	camelLowerUpper = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	camelAcronym    = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	leanDeclRe      = regexp.MustCompile(`(?m)^\s*(?:(?:private|protected|noncomputable|unsafe|partial)\s+)*(?:theorem|lemma|def|abbrev|axiom|structure|class|inductive|namespace)\s+([A-Za-z_][A-Za-z0-9_.']*)\b`)
	leanIdentRe     = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.']*`)
)

func normalize(s string) string {
	return strings.Trim(separators.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
}
func sameClaim(a, b string) bool {
	return a == b || min(utf8.RuneCountInString(a), utf8.RuneCountInString(b)) >= 24 && (strings.Contains(a, b) || strings.Contains(b, a))
}

func expandLeanIdentifiers(s string) string {
	s = camelLowerUpper.ReplaceAllString(s, "$1 $2")
	s = camelAcronym.ReplaceAllString(s, "$1 $2")
	s = strings.NewReplacer("_", " ", ".", " ", "'", " ").Replace(s)
	return collapseSpaces(s)
}

func extractLeanDecls(challenge []byte, targetDecl string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	add(targetDecl)
	for _, m := range leanDeclRe.FindAllSubmatch(challenge, -1) {
		add(string(m[1]))
	}
	return out
}

func extractLeanIdents(challenge []byte) []string {
	seen := map[string]bool{}
	var out []string
	for _, ident := range leanIdentRe.FindAllString(string(challenge), -1) {
		if seen[ident] {
			continue
		}
		seen[ident] = true
		out = append(out, ident)
	}
	return out
}

func scanChallengeDND(reg *tracks.DNDRegistry, targetDecl string, challenge []byte, decls, idents []string) (NoveltyVerdict, error) {
	rawText := string(challenge)
	candidates := []string{
		rawText,
		expandLeanIdentifiers(rawText),
		expandLeanIdentifiers(strings.Join(decls, " ")),
		expandLeanIdentifiers(strings.Join(idents, " ")),
		expandLeanIdentifiers(targetDecl),
	}
	seenText := map[string]bool{}
	for _, text := range candidates {
		text = strings.TrimSpace(text)
		if text == "" || seenText[text] {
			continue
		}
		seenText[text] = true
		dm, err := reg.CheckDup(text)
		if err != nil {
			return NoveltyVerdict{}, err
		}
		if dm.Blocked {
			return NoveltyVerdict{Verdict: Duplicate, EntryID: dm.EntryID, Reason: "challenge DND match: " + dm.MatchedBy}, nil
		}
		norm := words(text)
		for _, e := range reg.Entries {
			if len(e.Records) != 0 {
				continue
			}
			aliases := make([]string, 0, len(e.Aliases)+2)
			aliases = append(aliases, e.ID, e.Title)
			aliases = append(aliases, e.Aliases...)
			if contains(norm, aliases) {
				return NoveltyVerdict{Verdict: Duplicate, EntryID: e.ID, Reason: "challenge DND match"}, nil
			}
		}
	}
	return NoveltyVerdict{}, nil
}

func Layer1(m CandidateManifest, index string) (NoveltyVerdict, error) {
	if m.ExecutionKind == Lean {
		return NoveltyVerdict{}, errors.New("Challenge.lean content required for Lean Layer 1 DND scan")
	}
	return layer1(m, index, nil)
}

func Layer1Challenge(m CandidateManifest, index string, challenge []byte) (NoveltyVerdict, error) {
	if m.ExecutionKind == Lean && len(bytes.TrimSpace(challenge)) == 0 {
		return NoveltyVerdict{}, errors.New("Challenge.lean content required for Lean Layer 1 DND scan")
	}
	return layer1(m, index, challenge)
}

func layer1(m CandidateManifest, index string, challenge []byte) (NoveltyVerdict, error) {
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
	var decls, idents []string
	var chalHash, chalNorm string
	if len(challenge) > 0 {
		decls = extractLeanDecls(challenge, m.TargetDecl)
		idents = extractLeanIdents(challenge)
		chalHash = sha(challenge)
		chalNorm = normalize(string(challenge))
	}
	id, text := normalize(m.ProblemID), normalize(m.Statement)
	match := ""
	for _, w := range grave.Witnesses {
		h := normalize(w.Hypothesis)
		wid := normalize(w.ID)
		if h == "" || wid == "" {
			return NoveltyVerdict{}, bad
		}
		p := prefix.FindStringSubmatch(strings.TrimSpace(w.Hypothesis))
		pNorm := ""
		if len(p) > 0 {
			pNorm = normalize(p[1])
		}
		if id == wid || pNorm != "" && id == pNorm || sameClaim(text, h) || chalNorm != "" && sameClaim(chalNorm, h) {
			match = w.ID
		}
		for _, decl := range decls {
			dn := normalize(decl)
			if dn == wid || pNorm != "" && dn == pNorm {
				match = w.ID
			}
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
				if id == k || normalize(m.Title) == k || slices.Contains(e.Hashes, m.ChallengeSHA256) || chalHash != "" && slices.Contains(e.Hashes, chalHash) {
					match = e.ID
				}
				for _, decl := range decls {
					if normalize(decl) == k {
						match = e.ID
					}
				}
			}
		}
	}
	if match != "" {
		return NoveltyVerdict{Verdict: Duplicate, EntryID: match, Reason: "local registry match"}, nil
	}
	if len(challenge) > 0 || m.ExecutionKind == Lean {
		cv, err := scanChallengeDND(reg, m.TargetDecl, challenge, decls, idents)
		if err != nil || cv.Verdict != "" {
			return cv, err
		}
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
