package paper

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	placeholder     = regexp.MustCompile(`(?i)\b(?:TBD|TODO|FIXME)\b|lorem\s+ipsum|\[insert`)
	h2              = regexp.MustCompile(`^ {0,3}##(?:[ \t]+|$)`)
	numberedH2      = regexp.MustCompile(`^ {0,3}##[ \t]+([1-6])[.)]?[ \t]+(.*[А-Яа-яЁё].*)$`)
	digestReference = regexp.MustCompile(`\b[0-9a-fA-F]{8,}\b`)
	listMarker      = regexp.MustCompile(`^(?:[-+*]|[0-9]+[.)])\s+`)
	questionLabel   = regexp.MustCompile(`(?i)^(?:вопрос|в|q)\s*([0-9]*)[.:)]\s*(.*)$`)
	answerLabel     = regexp.MustCompile(`(?i)(?:(?:^|\s+)ответ|(?:^|\?\s+)[оa])\s*([0-9]*)[.:)]\s*(.*)$`)
)

func invalidDefenseRune(r rune) bool {
	return r != '\n' && r != '\r' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf)
}

func visibleRune(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }

// ValidateDefenseRU checks the visible sections, not heading lengths, comments
// or example material inside Markdown fences. No fixed titles are prescribed.
func ValidateDefenseRU(data []byte, targetDecl, auditReceiptSHA256 string) error {
	if !utf8.Valid(data) || strings.TrimSpace(targetDecl) == "" || !sha256Pattern.MatchString(auditReceiptSHA256) {
		return errors.New("invalid defense text or proof binding")
	}
	text := string(data)
	if strings.IndexFunc(text, invalidDefenseRune) >= 0 {
		return errors.New("control or format character in defense")
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if placeholder.MatchString(text) {
		return errors.New("placeholder in defense source")
	}
	sections, err := defenseSections(text)
	if err != nil {
		return err
	}
	for i, body := range sections {
		visible, cyrillic := 0, 0
		for _, r := range body {
			if visibleRune(r) {
				visible++
			}
			if unicode.Is(unicode.Cyrillic, r) && unicode.IsLetter(r) {
				cyrillic++
			}
		}
		if visible < 120 || cyrillic < 40 {
			return fmt.Errorf("defense section %d lacks Russian content", i+1)
		}
	}
	if !mentionsDeclaration(sections[1], targetDecl) || !mentionsDigest(sections[1], auditReceiptSHA256) {
		return errors.New("defense section 2 must identify target and audit receipt")
	}
	if countQA(sections[5]) < 3 {
		return errors.New("defense section 6 needs three distinct answered questions")
	}
	return nil
}

// A CommonMark fence has at most three leading spaces. Backticks in the
// info string make a backtick run inline text, not a block opener.
func fenceParts(line string) (marker, info string) {
	s := strings.TrimLeft(line, " ")
	if len(line)-len(s) > 3 || !(strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~")) {
		return "", ""
	}
	info = strings.TrimLeft(s, s[:1])
	if s[0] == '`' && strings.Contains(info, "`") {
		return "", ""
	}
	return s[:len(s)-len(info)], info
}

// A comment may span several lines. Omit even the newlines inside it so a
// split placeholder cannot survive as two apparently unrelated fragments.
func writeProseLine(out *strings.Builder, line string, inComment bool) bool {
	for {
		if inComment {
			_, rest, closed := strings.Cut(line, "-->")
			if !closed {
				return true
			}
			line = rest
		}
		var prefix string
		prefix, line, inComment = strings.Cut(line, "<!--")
		out.WriteString(prefix)
		if !inComment {
			out.WriteByte('\n')
			return false
		}
	}
}

func defenseProse(text string) (string, error) {
	var out strings.Builder
	fence, inComment := "", false
	for line := range strings.SplitSeq(text, "\n") {
		if !inComment {
			marker, info := fenceParts(line)
			if fence != "" {
				if strings.HasPrefix(marker, fence) && strings.Trim(info, " \t") == "" {
					fence = ""
				}
				continue
			}
			if marker != "" {
				fence = marker
				continue
			}
		}
		inComment = writeProseLine(&out, line, inComment)
	}
	if fence != "" {
		return "", errors.New("unterminated defense code fence")
	}
	return out.String(), nil
}

func defenseSections(text string) ([6]string, error) {
	var result [6]string
	prose, err := defenseProse(text)
	if err != nil {
		return result, err
	}
	if placeholder.MatchString(prose) {
		return result, errors.New("placeholder in visible defense text")
	}
	var body strings.Builder
	count := 0
	for line := range strings.SplitSeq(prose, "\n") {
		if h2.MatchString(line) {
			m := numberedH2.FindStringSubmatch(line)
			if m == nil || int(m[1][0]-'0') != count+1 {
				return result, errors.New("expected exactly six numbered Russian H2 headings in order")
			}
			if count > 0 {
				result[count-1] = body.String()
				body.Reset()
			}
			count++
		} else if count > 0 {
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	if count != 6 {
		return result, errors.New("incomplete defense sections")
	}
	result[5] = body.String()
	return result, nil
}

func mentionsDeclaration(body, target string) bool {
	// A dotted suffix or a longer Lean identifier is not the target. A full
	// stop at the end of a sentence is punctuation, not a namespace separator.
	const ident = `\pL\pN_'!?`
	pattern := `(?:^|[^.` + ident + `])` + regexp.QuoteMeta(target) + `(?:$|[^.` + ident + `]|\.(?:$|[^` + ident + `]))`
	declaration, err := regexp.Compile(pattern)
	return err == nil && declaration.MatchString(body)
}

func mentionsDigest(body, hash string) bool {
	for _, ref := range digestReference.FindAllString(body, -1) {
		if strings.HasPrefix(hash, strings.ToLower(ref)) {
			return true
		}
	}
	return false
}

// Accept labelled Вопрос/Ответ (also В/О or Q/A), on one or two lines,
// and Markdown questions followed by an explicit answer or an em dash.
func countQA(body string) int {
	seen := map[string]bool{}
	var question, number string
	for line := range strings.SplitSeq(body, "\n") {
		line = listMarker.ReplaceAllString(strings.TrimSpace(line), "")
		line = strings.TrimSpace(strings.ReplaceAll(line, "*", ""))
		if m := questionLabel.FindStringSubmatch(line); m != nil {
			number, question = m[1], m[2]
			line = question
		} else if strings.Contains(line, "?") {
			if answer := answerLabel.FindStringIndex(line); answer == nil || answer[0] > 0 {
				number, question = "", line
			}
		}
		if question == "" {
			continue
		}
		answer := ""
		if m := answerLabel.FindStringSubmatchIndex(line); m != nil {
			if n := line[m[2]:m[3]]; n != "" && number != "" && number != n {
				continue
			}
			if line == question {
				question = line[:m[0]]
			}
			answer = line[m[4]:m[5]]
		} else if q, a, ok := strings.Cut(line, "? — "); ok {
			question, answer = q, a
		}
		if strings.IndexFunc(answer, visibleRune) < 0 {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(strings.Trim(question, " \t?!:.")), " "))
		if key != "" {
			seen[key] = true
		}
		question, number = "", ""
	}
	return len(seen)
}
