package tablecheck

import (
	"errors"
	"iter"
	"regexp"
	"strings"
)

// ErrUnsupportedTeX distinguishes a source-policy failure from a bad table
// inventory when the mechanical gate checks the manuscript before compilation.
var ErrUnsupportedTeX = errors.New("unsupported TeX environment or metaprogramming")

const tableEnv = `(?:table|tabular[xy]?|longtable|sidewaystable|wraptable|supertabular|tblr|threeparttable)`

var (
	tableControl = regexp.MustCompile(`\\(?:\\|(?:begin|end)\s*\{\s*` + tableEnv + `\*?\s*\}|` + tableEnv + `(?:\b|[0-9_])|label\b(?:\{([^{}]*)\})?)`)
	labelPattern = regexp.MustCompile(`^tab:[A-Za-z0-9][A-Za-z0-9_:.-]*$`)
	// Consume control symbols in pairs, including \\, \{ and \}. With
	// category changes forbidden, digits never extend a control word (\write18).
	texSyntax   = regexp.MustCompile(`\\(?:@@input|[A-Za-z]+|(?s:.))|[{}\[\]]`)
	theoremArgs = regexp.MustCompile(`^\s*\*?\s*(\[(?:[^\]{}]|\{[^{}]*\})*\]\s*)?\{([^{}\\]+)\}`)
	literalEnv  = regexp.MustCompile(`^\s*\{\s*([A-Za-z0-9@:_.-]+\*?)\s*\}`)
	customEnv   = regexp.MustCompile(`^\\(?:newenvironment|renewenvironment|provideenvironment|(?:New|Renew|Provide|Declare)DocumentEnvironment)$`)
	definition  = regexp.MustCompile(`^\\(?:[egx]?def|(?:new|renew|provide)command|(?:New|Renew|Provide|Declare)(?:Expandable)?DocumentCommand|DeclareRobustCommand)$`)
	macroTarget = regexp.MustCompile(`^\s*\*?\s*(\{\s*)?(\\(?:[A-Za-z]+|.))`)
)

func texLines(tex string) []string {
	// A percent comment ends at any physical line break, including bare CR.
	tex = strings.ReplaceAll(tex, "\r\n", "\n")
	return strings.Split(strings.ReplaceAll(tex, "\r", "\n"), "\n")
}

// UncommentTeX preserves physical line numbers and escaped percent signs for
// the citation, table and PDF checks.
func UncommentTeX(tex string) string {
	lines := texLines(tex)
	for i, s := range lines {
		lines[i], _ = splitLine(s)
	}
	return strings.Join(lines, "\n")
}

// Yield each control token or delimiter with the remaining source, without
// retaining an index of every token in a potentially large manuscript.
func texTokens(src string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for {
			loc := texSyntax.FindStringIndex(src)
			if loc == nil || !yield(src[loc[0]:loc[1]], src[loc[1]:]) {
				return
			}
			src = src[loc[1]:]
		}
	}
}

// Count only top-level argument groups of a definition. Nested braces in
// optional defaults must not end the body early. Ordinary groups (including
// grouped TikZ pictures) are not themselves macro definitions.
type texScope struct {
	depth, base, groups    int
	takesOptions, inOption bool
	theorems               map[string]bool
}

func (s *texScope) unsafeTheorem(cmd, tail string) bool {
	// Allow direct declarations for the formal audit, but not aliases to
	// their generated environment commands (including nonstandard names).
	if s.groups != 0 || s.depth != 0 {
		return true
	}
	m := theoremArgs.FindStringSubmatch(tail)
	if m == nil || cmd == `\newtheorem` && m[1] != "" {
		return true
	}
	for name := range strings.SplitSeq(m[2], ",") {
		s.theorems[`\`+strings.TrimSpace(name)] = true
	}
	return false
}

// Only braces nest inside an option or argument specification.
func afterDelimited(src, close string) string {
	depth := 0
	for token, tail := range texTokens(src) {
		if token == close && depth == 0 {
			return strings.TrimLeft(tail, " \t\n")
		}
		switch token {
		case "{":
			depth++
		case "}":
			if depth == 0 {
				return ""
			}
			depth--
		}
	}
	return ""
}

// An unbraced replacement consumes a single token, not the next unrelated
// group. Require braces after [arity][default] or a braced argument spec.
func bracedReplacement(tail string, bracedTarget, document bool) bool {
	tail = strings.TrimLeft(tail, " \t\n")
	if bracedTarget {
		if !strings.HasPrefix(tail, "}") {
			return false
		}
		tail = strings.TrimLeft(tail[1:], " \t\n")
	}
	if document {
		return strings.HasPrefix(tail, "{") && strings.HasPrefix(afterDelimited(tail[1:], "}"), "{")
	}
	for range 2 {
		if !strings.HasPrefix(tail, "[") {
			break
		}
		tail = afterDelimited(tail[1:], "]")
	}
	return strings.HasPrefix(tail, "{")
}

func (s *texScope) startDefinition(cmd, tail string) bool {
	if s.groups > 0 && s.depth == s.base {
		return false
	}
	m := macroTarget.FindStringSubmatch(tail)
	if m == nil || strings.HasPrefix(m[2], `\end`) {
		return false
	}
	takesOptions := strings.HasSuffix(cmd, "command") || cmd == `\DeclareRobustCommand`
	document := strings.HasSuffix(cmd, "DocumentCommand")
	if (takesOptions || document) && !bracedReplacement(tail[len(m[0]):], m[1] != "", document) {
		return false
	}
	if s.groups == 0 {
		s.takesOptions = takesOptions
		s.base, s.groups = s.depth, 1 // replacement text
		if m[1] != "" {
			s.groups++ // braced target
		}
		if document {
			s.groups++ // argument specification
		}
	}
	return true
}

func (s *texScope) delimiter(cmd string) {
	switch cmd {
	case "{":
		s.depth++
	case "}":
		s.depth--
		if s.groups > 0 && s.depth == s.base && !s.inOption {
			s.groups--
		}
	case "[", "]":
		if s.groups > 0 && s.depth == s.base && s.takesOptions {
			s.inOption = cmd == "["
		}
	}
}

func (s *texScope) unsupported(cmd, tail string) bool {
	switch cmd {
	case "{", "}", "[", "]":
		s.delimiter(cmd)
	case `\input`, `\include`, `\InputIfFileExists`, `\@@input`, `\makeatletter`, `\scantokens`,
		`\openin`, `\openout`, `\newwrite`, `\write`, `\filecontents`, `\ExplSyntaxOn`, `\csname`, `\catcode`,
		`\IfFileExists`, `\import`, `\subimport`, `\subfile`, `\includefrom`, `\verbatiminput`, `\lstinputlisting`, `\immediate`,
		`\let`, `\futurelet`, `\UseName`, `\ExpandArgs`, `\expandafter`, `\csuse`, `\csdef`, `\csgdef`, `\csedef`, `\csxdef`, `\cslet`, `\letcs`,
		`\NewEnvironmentCopy`, `\RenewEnvironmentCopy`, `\DeclareEnvironmentCopy`, `\NewCommandCopy`, `\RenewCommandCopy`, `\DeclareCommandCopy`,
		`\newrobustcmd`, `\renewrobustcmd`, `\providerobustcmd`, `\AtBeginEnvironment`, `\BeforeBeginEnvironment`, `\LetLtxMacro`,
		`\halign`, `\spnewtheorem`, `\newmdtheoremenv`, `\newtcbtheorem`, `\NewTcbTheorem`, `\declaretheoremstyle`,
		`\directlua`, `\latelua`, `\everyeof`, `\lccode`, `\uccode`, `\lowercase`, `\uppercase`, `\active`, `\mathcode`, `\chardef`,
		`\theorem`, `\lemma`, `\proposition`, `\corollary`, `\definition`, `\conjecture`, `\claim`, `\fact`, `\assumption`, `\proof`,
		`\thm`, `\lem`, `\prop`, `\cor`, `\defn`, `\conj`, `\table`, `\tabular`:
		return true
	case `\begin`, `\end`:
		m := literalEnv.FindStringSubmatch(tail)
		return s.groups > 0 || m == nil || strings.TrimSuffix(m[1], "*") == "filecontents"
	case `\newtheorem`, `\declaretheorem`:
		return s.unsafeTheorem(cmd, tail)
	default:
		if definition.MatchString(cmd) {
			return !s.startDefinition(cmd, tail)
		}
		// The literal \end{...} case above is the only permitted terminator.
		return strings.HasPrefix(cmd, `\end`) || customEnv.MatchString(cmd)
	}
	return false
}

func unsupportedEnvironment(clean string) bool {
	if strings.Contains(clean, "^^") { // TeX character escapes can construct commands
		return true
	}
	scope := texScope{theorems: make(map[string]bool)}
	for cmd, tail := range texTokens(clean) {
		if scope.unsupported(cmd, tail) {
			return true
		}
	}
	// A macro may reference an environment before its declaration. Check
	// bare control words only once all declared names are known.
	if len(scope.theorems) > 0 {
		for cmd := range texTokens(clean) {
			if scope.theorems[cmd] {
				return true
			}
		}
	}
	return scope.groups != 0 || scope.inOption
}

// UnsupportedEnvironment applies the same source policy to the table inventory
// and to the PDF compiler, including manuscripts without any literal tables.
func UnsupportedEnvironment(tex string) bool {
	return unsupportedEnvironment(UncommentTeX(tex))
}

// TableLabels inventories the bounded grammar checked by Run. A producer
// cannot omit an inconvenient table just by omitting its label from metrics.
func TableLabels(tex string) ([]string, error) {
	clean := UncommentTeX(tex)
	if unsupportedEnvironment(clean) {
		return nil, ErrUnsupportedTeX
	}
	inside, inTabular, complete := false, false, false
	label := ""
	seen := map[string]bool{}
	var labels []string
	bad := errors.New("missing, ambiguous or unsupported table")
	for _, m := range tableControl.FindAllStringSubmatch(clean, -1) {
		switch m[0] {
		case `\\`:
			continue
		case `\begin{table}`:
			if inside {
				return nil, bad
			}
			inside, complete, label = true, false, ""
		case `\begin{tabular}`:
			if !inside || inTabular || complete {
				return nil, bad
			}
			inTabular = true
		case `\end{tabular}`:
			if !inTabular {
				return nil, bad
			}
			inTabular, complete = false, true
		case `\end{table}`:
			if !inside || !complete || !labelPattern.MatchString(label) {
				return nil, bad
			}
			labels = append(labels, label)
			inside = false
		default:
			if !strings.HasPrefix(m[0], `\label{`) || strings.TrimSpace(m[1]) == "" || seen[m[1]] {
				return nil, bad
			}
			seen[m[1]] = true
			if inside {
				if label != "" {
					return nil, bad
				}
				label = m[1]
			}
		}
	}
	if inside {
		return nil, bad
	}
	return labels, nil
}
