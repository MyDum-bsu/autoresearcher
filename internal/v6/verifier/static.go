package verifier

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	charLitRe        = regexp.MustCompile(`^'(?:\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|.)|[^'\\\n])'`)
	importLineRe     = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z0-9_.]+)`)
	wordSorryRe      = regexp.MustCompile(`\b(?:sorry|admit)\b`)
	wordNativeDecRe  = regexp.MustCompile(`\bnative_decide\b`)
	wordUnsafeRe     = regexp.MustCompile(`\bunsafe\b`)
	wordPartialRe    = regexp.MustCompile(`\b(?:partial|partial_fixpoint)\b`)
	wordImplByRe     = regexp.MustCompile(`\bimplemented_by\b`)
	attrExternRe     = regexp.MustCompile(`@\[[^\]]*\bextern\b[^\]]*\]`)
	declNameShadowRe = regexp.MustCompile(`(?m)^\s*module\s+Challenge\b`)
	metaExecRe       = regexp.MustCompile(`(?m)(?:^\s*(?:run_cmd|run_elab|#eval|initialize|builtin_initialize|elab|elab_rules)\b|\b(?:run_cmd|run_elab|builtin_initialize)\b|#eval\b)`)
)

func isIdentPrev(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '\''
}

// StripLeanCommentsAndStrings removes Lean line comments, nested block comments,
// string/raw-string literals, char literals, and guillemet identifiers while preserving newlines.
func StripLeanCommentsAndStrings(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	n := len(text)
	i := 0
	depth := 0
	inString := false
	inGuillemet := false
	rawHashes := -1

	for i < n {
		ch := text[i]
		var nxt byte
		if i+1 < n {
			nxt = text[i+1]
		}
		if depth > 0 {
			if ch == '/' && nxt == '-' {
				depth++
				i += 2
			} else if ch == '-' && nxt == '/' {
				depth--
				i += 2
			} else if ch == '\n' {
				out.WriteByte('\n')
				i++
			} else {
				i++
			}
			continue
		}
		if inGuillemet {
			if strings.HasPrefix(text[i:], "»") {
				inGuillemet = false
				out.WriteString("»")
				i += len("»")
			} else if ch == '\n' {
				out.WriteByte('\n')
				i++
			} else {
				i++
			}
			continue
		}
		if rawHashes >= 0 {
			closing := `"` + strings.Repeat("#", rawHashes)
			if strings.HasPrefix(text[i:], closing) {
				out.WriteString(`""`)
				i += len(closing)
				rawHashes = -1
			} else if ch == '\n' {
				out.WriteByte('\n')
				i++
			} else {
				i++
			}
			continue
		}
		if inString {
			if ch == '\\' && i+1 < n {
				if nxt == '\n' {
					out.WriteByte('\n')
				}
				i += 2
			} else if ch == '"' {
				inString = false
				out.WriteByte('"')
				i++
			} else if ch == '\n' {
				out.WriteByte('\n')
				i++
			} else {
				i++
			}
			continue
		}
		if ch == '\'' && (i == 0 || !isIdentPrev(text[i-1])) {
			if loc := charLitRe.FindStringIndex(text[i:]); loc != nil {
				out.WriteString("''")
				i += loc[1]
				continue
			}
		}
		if strings.HasPrefix(text[i:], "«") {
			inGuillemet = true
			out.WriteString("«")
			i += len("«")
			continue
		}
		if ch == 'r' && (i == 0 || !isIdentPrev(text[i-1])) {
			j := i + 1
			for j < n && text[j] == '#' {
				j++
			}
			if j < n && text[j] == '"' {
				rawHashes = j - (i + 1)
				i = j + 1
				continue
			}
		}
		if ch == '"' {
			inString = true
			out.WriteByte('"')
			i++
		} else if ch == '/' && nxt == '-' {
			depth = 1
			i += 2
		} else if ch == '-' && nxt == '-' {
			for i < n && text[i] != '\n' {
				i++
			}
		} else {
			out.WriteByte(ch)
			i++
		}
	}
	return out.String()
}

// ParseImports extracts imported Lean module names from source text.
func ParseImports(src string) []string {
	clean := StripLeanCommentsAndStrings(src)
	matches := importLineRe.FindAllStringSubmatch(clean, -1)
	seen := make(map[string]bool, len(matches))
	var out []string
	for _, m := range matches {
		mod := m[1]
		if !seen[mod] {
			seen[mod] = true
			out = append(out, mod)
		}
	}
	return out
}

// ScanStaticForbidden inspects comment/string-stripped Lean source for sorry/admit
// and forbidden meta-level or partial constructs before compilation.
func ScanStaticForbidden(src string) (sorryCount int, forbidden []string) {
	clean := StripLeanCommentsAndStrings(src)
	sorryCount = len(wordSorryRe.FindAllString(clean, -1))
	if wordNativeDecRe.MatchString(clean) {
		forbidden = append(forbidden, "native_decide")
	}
	if wordUnsafeRe.MatchString(clean) {
		forbidden = append(forbidden, "unsafe")
	}
	if wordPartialRe.MatchString(clean) {
		forbidden = append(forbidden, "partial")
	}
	if wordImplByRe.MatchString(clean) {
		forbidden = append(forbidden, "implemented_by")
	}
	if attrExternRe.MatchString(clean) {
		forbidden = append(forbidden, "@[extern]")
	}
	if declNameShadowRe.MatchString(clean) {
		forbidden = append(forbidden, "shadow_challenge")
	}
	if metaExecRe.MatchString(clean) {
		forbidden = append(forbidden, "meta_exec")
	}
	return sorryCount, forbidden
}

// TopoSortModules orders local Solution modules so dependencies compile first.
func TopoSortModules(deps map[string][]string) ([]string, error) {
	inDeg := make(map[string]int, len(deps))
	adj := make(map[string][]string, len(deps))
	for mod := range deps {
		inDeg[mod] = 0
	}
	for mod, imps := range deps {
		for _, imp := range imps {
			if _, local := deps[imp]; local && imp != mod {
				adj[imp] = append(adj[imp], mod)
				inDeg[mod]++
			}
		}
	}
	var queue []string
	for mod, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, mod)
		}
	}
	sort.Strings(queue)
	var order []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		order = append(order, cur)
		nexts := adj[cur]
		sort.Strings(nexts)
		for _, nxt := range nexts {
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				queue = append(queue, nxt)
				sort.Strings(queue)
			}
		}
	}
	if len(order) != len(deps) {
		return nil, fmt.Errorf("cyclic imports among solution modules (%d/%d resolved)", len(order), len(deps))
	}
	return order, nil
}
