package explorer

import (
	"fmt"
	"regexp"
	"strings"
)

// Consume escaped backslashes and percents before recognizing commands or
// comments. This is a source viewer, not a TeX interpreter or a formal gate.
var statementToken = regexp.MustCompile(`\\(?:\\|%|(begin|end|label)\s*\{([^{}]*)\})|%[^\n]*`)

type texBlock struct {
	kind       string
	start, end int
}

func containingBlock(stack []*texBlock, pos int) *texBlock {
	// Prefer the statement over a nested display, list or equation. Preserve
	// custom theorem names too, without hard-coding their display titles.
	for i := len(stack) - 1; i >= 0; i-- {
		switch strings.TrimSuffix(stack[i].kind, "*") {
		case "document", "equation", "subequations", "align", "aligned", "flalign", "alignat", "split",
			"eqnarray", "displaymath", "gather", "multline", "itemize", "enumerate", "description",
			"center", "minipage", "quote":
			continue
		default:
			return stack[i]
		}
	}
	// Historical claim maps may label a paragraph rather than an environment.
	return &texBlock{start: pos, end: pos}
}

type texStatements struct {
	clean  strings.Builder
	stack  []*texBlock
	blocks map[string]*texBlock
}

func linkStatements(tex string, claims []runClaim) error {
	s := texStatements{blocks: make(map[string]*texBlock, len(claims))}
	for _, c := range claims {
		s.blocks[c.TeXLabel] = nil
	}
	for {
		m := statementToken.FindStringSubmatchIndex(tex)
		if m == nil {
			s.clean.WriteString(tex)
			break
		}
		s.clean.WriteString(tex[:m[0]])
		lexeme := tex[m[0]:m[1]]
		if m[2] >= 0 {
			if err := s.command(lexeme, tex[m[2]:m[3]], strings.TrimSpace(tex[m[4]:m[5]])); err != nil {
				return err
			}
		} else if lexeme[0] != '%' {
			s.clean.WriteString(lexeme)
		}
		tex = tex[m[1]:]
	}
	if len(s.stack) != 0 {
		return fmt.Errorf("unterminated TeX environment %s", s.stack[len(s.stack)-1].kind)
	}
	return fillStatements(s.clean.String(), s.blocks, claims)
}

func (s *texStatements) command(lexeme, command, key string) error {
	switch command {
	case "begin":
		s.clean.WriteString(lexeme)
		s.stack = append(s.stack, &texBlock{kind: key, start: s.clean.Len()})
	case "end":
		top := len(s.stack) - 1
		if top < 0 || s.stack[top].kind != key {
			return fmt.Errorf("unmatched TeX end{%s}", key)
		}
		s.stack[top].end = s.clean.Len()
		s.stack = s.stack[:top]
		s.clean.WriteString(lexeme)
	case "label":
		prev, wanted := s.blocks[key]
		if prev != nil {
			return fmt.Errorf("duplicate TeX label %q", key)
		}
		if wanted {
			s.blocks[key] = containingBlock(s.stack, s.clean.Len())
		}
	}
	return nil
}

func fillStatements(tex string, blocks map[string]*texBlock, claims []runClaim) error {
	remaining := maxRunSource
	for i, c := range claims {
		b := blocks[c.TeXLabel]
		if b == nil || c.TeXLabel == "" {
			return fmt.Errorf("missing TeX label %q", c.TeXLabel)
		}
		if b.kind == "" {
			b.start = strings.LastIndexByte(tex[:b.start], '\n') + 1
			line, _, _ := strings.Cut(tex[b.end:], "\n")
			b.end += len(line)
		}
		// Multiple labels or deep nesting must not amplify a small manuscript
		// into an unbounded HTML payload.
		remaining -= b.end - b.start
		if remaining < 0 {
			return fmt.Errorf("oversized statement inventory at %q", c.TeXLabel)
		}
		claims[i].Environment = b.kind
		claims[i].LaTeX = strings.TrimSpace(tex[b.start:b.end])
	}
	return nil
}
