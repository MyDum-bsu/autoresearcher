package paper

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Offsets refer to the original bytes. Comments are trivia, not replacement
// tokens: a comment cannot join two identifiers or move a following line.
type leanToken struct {
	text                   string
	start, end             int
	line, lastLine, column int
	first, ident           bool
	depth, mate            int // matching delimiters share a depth; mate is an absolute token index
}

type leanLexer struct {
	src               string
	offset, line, col int
	tokens            []leanToken
	stack             []int
}

func lexLean(src string) ([]leanToken, error) {
	if !utf8.ValidString(src) || strings.ContainsRune(src, 0) {
		return nil, errors.New("invalid Lean source encoding")
	}
	l := leanLexer{src: src, line: 1, col: 1}
	for l.offset < len(src) {
		r := l.peek()
		switch {
		case unicode.IsSpace(r):
			l.advance()
		case l.has("--"):
			for l.offset < len(src) && l.peek() != '\n' {
				l.advance()
			}
		case l.has("/-"):
			if err := l.comment(); err != nil {
				return nil, err
			}
		default:
			if err := l.token(); err != nil {
				return nil, err
			}
		}
	}
	if len(l.stack) != 0 {
		t := l.tokens[l.stack[len(l.stack)-1]]
		return nil, fmt.Errorf("line %d: unclosed %s", t.line, t.text)
	}
	return l.tokens, nil
}

func (l *leanLexer) peek() rune {
	r, _ := utf8.DecodeRuneInString(l.src[l.offset:])
	return r
}
func (l *leanLexer) has(s string) bool { return strings.HasPrefix(l.src[l.offset:], s) }
func (l *leanLexer) advance() {
	r, w := utf8.DecodeRuneInString(l.src[l.offset:])
	l.offset += w
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
}
func (l *leanLexer) consume(s string) {
	for range s {
		l.advance()
	}
}

func (l *leanLexer) comment() error {
	first := l.line
	l.consume("/-")
	for depth := 1; depth > 0; {
		switch {
		case l.has("/-"):
			l.consume("/-")
			depth++
		case l.has("-/"):
			l.consume("-/")
			depth--
		case l.offset == len(l.src):
			return fmt.Errorf("line %d: unterminated block comment", first)
		default:
			l.advance()
		}
	}
	return nil
}

func identStart(r rune) bool { return r == '_' || r == '«' || unicode.IsLetter(r) }
func identPart(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || strings.ContainsRune("_'!?′", r)
}

func (l *leanLexer) identifier() error {
	for {
		if l.has("«") {
			l.advance()
			start := l.offset
			for l.offset < len(l.src) && !l.has("»") && !l.has("\n") {
				l.advance()
			}
			if !l.has("»") || l.offset == start {
				return fmt.Errorf("line %d: invalid quoted identifier", l.line)
			}
			l.advance()
		} else {
			l.advance()
		}
		for l.offset < len(l.src) && identPart(l.peek()) {
			l.advance()
		}
		if !l.has(".") {
			break
		}
		next, _ := utf8.DecodeRuneInString(l.src[l.offset+1:])
		if !identStart(next) {
			break
		} // .{u}, .1, .. are not name components
		l.advance()
	}
	return nil
}

// Strings and characters are opaque even when they contain comment markers,
// delimiters, tactic names, escaped quotes or apparent declarations.
func (l *leanLexer) literal(quote rune) error {
	line := l.line
	l.advance()
	for l.offset < len(l.src) {
		r := l.peek()
		l.advance()
		if r == quote {
			return nil
		}
		if r == '\\' && l.offset < len(l.src) {
			l.advance()
		}
		if r == '\n' && quote == '\'' {
			break
		}
	}
	return fmt.Errorf("line %d: unterminated literal", line)
}

// Lean raw strings have a matching number of '#' on either side of the body.
func (l *leanLexer) rawString() (bool, error) {
	end := l.offset + 1
	for end < len(l.src) && l.src[end] == '#' {
		end++
	}
	if end == len(l.src) || l.src[end] != '"' {
		return false, nil
	}
	close := `"` + l.src[l.offset+1:end]
	l.consume(l.src[l.offset : end+1])
	n := strings.Index(l.src[l.offset:], close)
	if n < 0 {
		return true, fmt.Errorf("line %d: unterminated raw string", l.line)
	}
	l.consume(l.src[l.offset : l.offset+n+len(close)])
	return true, nil
}

func (l *leanLexer) token() error {
	n := len(l.tokens)
	t := leanToken{start: l.offset, line: l.line, column: l.col, first: n == 0 || l.tokens[n-1].lastLine < l.line, depth: len(l.stack), mate: -1}
	var err error
	r := l.peek()
	switch {
	case r == '"' || r == '\'':
		err = l.literal(r)
	case identStart(r):
		raw := false
		if r == 'r' {
			raw, err = l.rawString()
		}
		if !raw {
			t.ident = true
			err = l.identifier()
		}
	case unicode.IsDigit(r):
		for l.offset < len(l.src) && (unicode.IsDigit(l.peek()) || l.peek() == '_') {
			l.advance()
		}
	case l.has("<;>"):
		l.consume("<;>")
	case l.has(":=") || l.has("=>") || l.has("->") || l.has("<-") || l.has("::") || l.has(".."):
		l.advance()
		l.advance()
	default:
		l.advance()
	}
	if err != nil {
		return err
	}
	t.text, t.end, t.lastLine = l.src[t.start:l.offset], l.offset, l.line
	switch t.text {
	case "(", "[", "{", "⟨", "⦃":
		l.stack = append(l.stack, n)
	case ")", "]", "}", "⟩", "⦄":
		if len(l.stack) == 0 {
			return fmt.Errorf("line %d: unexpected %s", t.line, t.text)
		}
		t.depth--
		t.mate = l.stack[t.depth]
		l.stack = l.stack[:t.depth]
		open := &l.tokens[t.mate]
		if !isPair(open.text, t.text) {
			return fmt.Errorf("line %d: mismatched %s and %s", t.line, open.text, t.text)
		}
		open.mate = n
	}
	l.tokens = append(l.tokens, t)
	return nil
}

func isPair(left, right string) bool {
	switch left + right {
	case "()", "[]", "{}", "⟨⟩", "⦃⦄":
		return true
	}
	return false
}
