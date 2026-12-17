package verifier

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	charLitRe          = regexp.MustCompile(`^'(?:\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|.)|[^'\\\n])'`)
	importLineRe       = regexp.MustCompile(`(?m)^\s*(?:(?:public|private)\s+)?(?:meta\s+)?import\s+(?:all\s+)?([A-Za-z0-9_.]+)`)
	wordSorryRe        = regexp.MustCompile(`\b(?:sorry|admit)\b`)
	wordSorryAxRe      = regexp.MustCompile(`\bsorryAx\b`)
	wordOfReduceBoolRe = regexp.MustCompile(`\b(?:Lean\.)?ofReduceBool\b`)
	wordTrustCompRe    = regexp.MustCompile(`\b(?:Lean\.)?trustCompiler\b`)
	wordAxiomRe        = regexp.MustCompile(`\baxiom\b`)
	wordNativeDecRe    = regexp.MustCompile(`\bnative_decide\b`)
	wordUnsafeRe       = regexp.MustCompile(`\bunsafe\b`)
	wordPartialRe      = regexp.MustCompile(`\b(?:partial|partial_fixpoint)\b`)
	wordImplByRe       = regexp.MustCompile(`\bimplemented_by\b`)
	wordExternRe       = regexp.MustCompile(`\bextern\b`)
	wordIncludeStrRe   = regexp.MustCompile(`\binclude_str\b`)
	declNameShadowRe   = regexp.MustCompile(`(?m)^\s*module\s+Challenge\b`)
	metaExecRe         = regexp.MustCompile(`\b(?:initialize|builtin_initialize|elab|elab_rules|run_cmd|run_elab|syntax|macro|macro_rules)\b|#eval\b`)
	metaAttrRe         = regexp.MustCompile(`(?:@|attribute\s*)\[[^\]]*\b(?:command_elab|term_elab|tactic|builtin_command_elab|builtin_term_elab|builtin_tactic|init|builtin_init|macro|builtin_macro)\b[^\]]*\]`)
	multiArgInterpRe   = regexp.MustCompile(`\b(?:throwErrorAt|logInfoAt|logWarningAt|logErrorAt|dbg_trace|trace)\b[^;:]*$`)
)

type staticForbiddenRule struct {
	label string
	re    *regexp.Regexp
}

var staticForbiddenRules = []staticForbiddenRule{
	{label: "sorry_ax", re: wordSorryAxRe},
	{label: "of_reduce_bool", re: wordOfReduceBoolRe},
	{label: "trust_compiler", re: wordTrustCompRe},
	{label: "axiom", re: wordAxiomRe},
	{label: "native_decide", re: wordNativeDecRe},
	{label: "unsafe", re: wordUnsafeRe},
	{label: "partial", re: wordPartialRe},
	{label: "implemented_by", re: wordImplByRe},
	{label: "extern", re: wordExternRe},
	{label: "include_str", re: wordIncludeStrRe},
	{label: "shadow_challenge", re: declNameShadowRe},
	{label: "meta_exec", re: metaExecRe},
	{label: "meta_attr", re: metaAttrRe},
}

var interpStringPrefixes = []string{
	"s!",
	"m!",
	"f!",
	"v!",
	"println!",
	"panic!",
	"throwError",
	"dbg_trace",
	"logInfo",
	"logWarning",
	"logError",
}

func isIdentPrevRune(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	switch r {
	case '_', '\'', '!', '?', '»':
		return true
	}
	return unicode.In(r, unicode.Lm, unicode.Lo, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Nl, unicode.No, unicode.So)
}

func hasIdentPrev(prefix string) bool {
	if prefix == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(prefix)
	return r != utf8.RuneError && isIdentPrevRune(r)
}

type leanLexer struct {
	src               string
	pos               int
	preserveAllBraces bool
	unwrapGuillemets  bool
	out               strings.Builder
}

func stripLeanSource(text string, preserveAllBraces, unwrapGuillemets bool) string {
	l := leanLexer{
		src:               text,
		preserveAllBraces: preserveAllBraces,
		unwrapGuillemets:  unwrapGuillemets,
	}
	l.out.Grow(len(text))
	l.stripCode(false)
	return l.out.String()
}

// StripLeanCommentsAndStrings removes Lean line comments, nested block comments,
// non-interpolated string/raw-string literals, char literals, and guillemet identifiers
// while preserving newlines and executable `{...}` expressions inside interpolated
// strings (`s!"..."`, `m!"..."`, `f!"..."`, etc.).
func StripLeanCommentsAndStrings(text string) string {
	return stripLeanSource(text, false, false)
}

func updateBraceDepth(ch byte, depth *int) bool {
	switch ch {
	case '{':
		*depth++
	case '}':
		*depth--
		return *depth == 0
	}
	return false
}

func (l *leanLexer) stripCode(stopAtBrace bool) {
	braceDepth := 0
	if stopAtBrace {
		braceDepth = 1
	}
	for l.pos < len(l.src) {
		if l.tryConsumeToken() {
			continue
		}
		ch := l.src[l.pos]
		l.out.WriteByte(ch)
		l.pos++
		if stopAtBrace && updateBraceDepth(ch, &braceDepth) {
			return
		}
	}
}

func (l *leanLexer) tryConsumeToken() bool {
	rest := l.src[l.pos:]
	switch {
	case strings.HasPrefix(rest, "/-"):
		l.skipBlockComment()
		return true
	case strings.HasPrefix(rest, "--"):
		l.skipLineComment()
		return true
	case strings.HasPrefix(rest, "«"):
		l.skipGuillemet()
		return true
	case l.trySkipCharLit():
		return true
	case l.trySkipRawString():
		return true
	case l.src[l.pos] == '"':
		l.consumeQuote()
		return true
	default:
		return false
	}
}

func (l *leanLexer) consumeQuote() {
	if l.preserveAllBraces || l.isInterpPrefix() {
		l.stripInterpString()
		return
	}
	l.skipString()
}

func (l *leanLexer) skipBlockComment() {
	depth := 1
	l.pos += 2
	for l.pos < len(l.src) && depth > 0 {
		rest := l.src[l.pos:]
		switch {
		case strings.HasPrefix(rest, "/-"):
			depth++
			l.pos += 2
		case strings.HasPrefix(rest, "-/"):
			depth--
			l.pos += 2
		default:
			if l.src[l.pos] == '\n' {
				l.out.WriteByte('\n')
			}
			l.pos++
		}
	}
}

func (l *leanLexer) skipLineComment() {
	for l.pos < len(l.src) && l.src[l.pos] != '\n' {
		l.pos++
	}
}

func (l *leanLexer) unwrapGuillemet() {
	l.out.WriteByte(' ')
	l.pos += len("«")
	for l.pos < len(l.src) {
		if strings.HasPrefix(l.src[l.pos:], "»") {
			l.out.WriteByte(' ')
			l.pos += len("»")
			return
		}
		l.out.WriteByte(l.src[l.pos])
		l.pos++
	}
}

func (l *leanLexer) skipGuillemet() {
	if l.unwrapGuillemets {
		l.unwrapGuillemet()
		return
	}
	l.out.WriteString("«")
	l.pos += len("«")
	for l.pos < len(l.src) {
		if strings.HasPrefix(l.src[l.pos:], "»") {
			l.out.WriteString("»")
			l.pos += len("»")
			return
		}
		if l.src[l.pos] == '\n' {
			l.out.WriteByte('\n')
		}
		l.pos++
	}
}

func (l *leanLexer) trySkipCharLit() bool {
	if l.src[l.pos] != '\'' {
		return false
	}
	if hasIdentPrev(l.src[:l.pos]) {
		return false
	}
	loc := charLitRe.FindStringIndex(l.src[l.pos:])
	if loc == nil {
		return false
	}
	l.out.WriteString("''")
	l.pos += loc[1]
	return true
}

func (l *leanLexer) matchRawStringHeader() (hashes int, ok bool) {
	if l.src[l.pos] != 'r' {
		return 0, false
	}
	if hasIdentPrev(l.src[:l.pos]) {
		return 0, false
	}
	j := l.pos + 1
	for j < len(l.src) && l.src[j] == '#' {
		j++
	}
	if j >= len(l.src) || l.src[j] != '"' {
		return 0, false
	}
	hashes = j - (l.pos + 1)
	l.pos = j + 1
	return hashes, true
}

func (l *leanLexer) trySkipRawString() bool {
	hashes, ok := l.matchRawStringHeader()
	if !ok {
		return false
	}
	closing := `"` + strings.Repeat("#", hashes)
	for l.pos < len(l.src) {
		if strings.HasPrefix(l.src[l.pos:], closing) {
			l.out.WriteString(`""`)
			l.pos += len(closing)
			return true
		}
		if l.src[l.pos] == '\n' {
			l.out.WriteByte('\n')
		}
		l.pos++
	}
	l.out.WriteString(`""`)
	return true
}

func (l *leanLexer) consumeEscape() {
	if l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
		l.out.WriteByte('\n')
	}
	l.pos += 2
	if l.pos > len(l.src) {
		l.pos = len(l.src)
	}
}

func (l *leanLexer) skipString() {
	l.out.WriteByte('"')
	l.pos++
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		switch ch {
		case '\\':
			l.consumeEscape()
		case '"':
			l.out.WriteByte('"')
			l.pos++
			return
		default:
			if ch == '\n' {
				l.out.WriteByte('\n')
			}
			l.pos++
		}
	}
}

func utf8TailWindow(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

func matchesInterpPrefix(trimmed string) bool {
	for _, pfx := range interpStringPrefixes {
		if !strings.HasSuffix(trimmed, pfx) {
			continue
		}
		start := len(trimmed) - len(pfx)
		if !hasIdentPrev(trimmed[:start]) {
			return true
		}
	}
	return multiArgInterpRe.MatchString(utf8TailWindow(trimmed, 96))
}

func (l *leanLexer) isInterpPrefix() bool {
	trimmed := strings.TrimRight(l.out.String(), " \t\n\r")
	if trimmed == "" {
		return false
	}
	return matchesInterpPrefix(trimmed)
}

func (l *leanLexer) stripInterpString() {
	l.out.WriteByte('"')
	l.pos++
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		switch ch {
		case '\\':
			l.consumeEscape()
		case '"':
			l.out.WriteByte('"')
			l.pos++
			return
		case '{':
			l.out.WriteByte('{')
			l.pos++
			l.stripCode(true)
		default:
			if ch == '\n' {
				l.out.WriteByte('\n')
			}
			l.pos++
		}
	}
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
// and forbidden meta-level, axiom, or partial constructs before compilation.
// Forbidden rules are evaluated over the union of prefix-aware and all-brace
// guillemet-unwrapped passes so neither unbalanced plain quotes nor multiline/multi-arg
// interpolation macros or guillemet-escaped identifiers can bypass static screening.
func ScanStaticForbidden(src string) (sorryCount int, forbidden []string) {
	cleanPrefix := stripLeanSource(src, false, false)
	sorryCount = len(wordSorryRe.FindAllString(cleanPrefix, -1))
	pass1 := stripLeanSource(src, false, true)
	pass2 := stripLeanSource(src, true, true)
	for _, rule := range staticForbiddenRules {
		if rule.re.MatchString(pass1) || rule.re.MatchString(pass2) {
			forbidden = append(forbidden, rule.label)
		}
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
