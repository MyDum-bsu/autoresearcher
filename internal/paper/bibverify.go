package paper

import (
	"context"
	json "encoding/json/v2"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/tablecheck"
)

// BibOptions permits offline transport tests, never user-supplied endpoints.
type BibOptions struct {
	Credentials novelty.RegistryCredentials
	Transport   http.RoundTripper
}

var (
	bibKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_:.+/-]{1,256}$`)
	bibNumber     = regexp.MustCompile(`^[0-9]+$`)
	bibYear       = regexp.MustCompile(`^[1-9][0-9]{3}$`)
	errBibSyntax  = errors.New("invalid or unsupported BibTeX")
	errRegistry   = errors.New("registry unavailable or malformed registry response")
	errBibSecret  = errors.New("C0_SECRET_LEAK")
)

// A deliberately bounded BibTeX grammar. Only literal strings, numeric atoms
// and previously defined string constants can contribute to the identity.
type bibParser struct {
	s             string
	pos, expanded int
	macros        map[string]string
}

type bibRecord struct {
	key, title, author string
	year               int
	ids                []string
}

func (p *bibParser) skip() {
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case ' ', '\r', '\n', '\t':
			p.pos++
		case '%':
			for p.pos < len(p.s) && p.s[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

func (p *bibParser) take(b byte) bool {
	p.skip()
	if p.pos == len(p.s) || p.s[p.pos] != b {
		return false
	}
	p.pos++
	return true
}

func (p *bibParser) name() string {
	p.skip()
	start := p.pos
	for p.pos < len(p.s) && !strings.ContainsRune(" \t\r\n\"#%(),={}@", rune(p.s[p.pos])) {
		p.pos++
	}
	return p.s[start:p.pos]
}

// A quoted literal may contain nested braces and protected quotes. A braced
// literal may contain bare quotes; neither kind ends at an escaped delimiter.
func balanced(s string, start int) (string, int, bool) {
	if start >= len(s) {
		return "", start, false
	}
	open := s[start]
	close, ok := map[byte]byte{'{': '}', '[': ']', '(': ')', '"': '"'}[open]
	if !ok {
		return "", start, false
	}
	depth, braces := 0, 0
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i++
			continue
		}
		if open != '{' {
			if c == '{' {
				braces++
			}
			if c == '}' {
				braces--
				if braces < 0 {
					return "", start, false
				}
			}
			if braces > 0 {
				continue
			}
		}
		if c == close {
			if depth == 0 {
				return s[start+1 : i], i + 1, true
			}
			depth--
		} else if c == open {
			depth++
		}
	}
	return "", start, false
}

func (p *bibParser) value() (string, error) {
	var b strings.Builder
	for {
		p.skip()
		if p.pos == len(p.s) {
			return "", errBibSyntax
		}
		if p.s[p.pos] == '{' || p.s[p.pos] == '"' {
			v, next, ok := balanced(p.s, p.pos)
			if !ok {
				return "", errBibSyntax
			}
			b.WriteString(v)
			p.pos = next
		} else {
			v := p.name()
			if !bibNumber.MatchString(v) {
				var ok bool
				v, ok = p.macros[strings.ToLower(v)]
				if !ok {
					return "", errBibSyntax
				}
			}
			b.WriteString(v)
		}
		if b.Len() > 64<<10 || p.expanded+b.Len() > maxPaperSource {
			return "", errBibSyntax
		}
		if !p.take('#') {
			p.expanded += b.Len()
			return strings.TrimSpace(b.String()), nil
		}
	}
}

func (p *bibParser) fields(end byte) (map[string]string, error) {
	out := map[string]string{}
	for !p.take(end) {
		name := strings.ToLower(p.name())
		if _, dup := out[name]; dup || name == "" || !p.take('=') {
			return nil, errBibSyntax
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out[name] = v
		if p.take(end) {
			break
		}
		if !p.take(',') {
			return nil, errBibSyntax
		}
	}
	return out, nil
}

func parseBib(raw []byte) ([]bibRecord, error) {
	if !utf8.Valid(raw) {
		return nil, errBibSyntax
	}
	p := bibParser{s: string(raw), macros: map[string]string{}}
	for _, m := range strings.Fields("jan feb mar apr may jun jul aug sep oct nov dec") {
		p.macros[m] = m
	}
	seen := map[string]bool{}
	var records []bibRecord
	for p.take('@') {
		kind := strings.ToLower(p.name())
		p.skip()
		if p.pos >= len(p.s) || kind == "" || kind == "preamble" {
			return nil, errBibSyntax
		}
		end := map[byte]byte{'{': '}', '(': ')'}[p.s[p.pos]]
		if end == 0 {
			return nil, errBibSyntax
		}
		if kind == "comment" {
			_, next, ok := balanced(p.s, p.pos)
			if !ok {
				return nil, errBibSyntax
			}
			p.pos = next
			continue
		}
		p.pos++
		if kind == "string" {
			fs, err := p.fields(end)
			if err != nil || len(fs) != 1 {
				return nil, errBibSyntax
			}
			for k, v := range fs {
				if _, ok := p.macros[k]; ok {
					return nil, errBibSyntax
				}
				p.macros[k] = v
			}
			continue
		}
		key := p.name()
		if !bibKeyPattern.MatchString(key) || seen[strings.ToLower(key)] || !p.take(',') {
			return nil, errBibSyntax
		}
		seen[strings.ToLower(key)] = true
		fs, err := p.fields(end)
		if err != nil || !bibYear.MatchString(fs["year"]) || fs["title"] == "" || fs["author"] == "" {
			return nil, errBibSyntax
		}
		year, _ := strconv.Atoi(fs["year"])
		ids, err := recordIDs(fs)
		if err != nil {
			return nil, err
		}
		records = append(records, bibRecord{key, fs["title"], fs["author"], year, ids})
	}
	if p.pos != len(p.s) || len(records) == 0 {
		return nil, errBibSyntax
	}
	return records, nil
}

var (
	doiPattern     = regexp.MustCompile(`^10\.[0-9]{4,9}/[^\s?#\\{}]+$`)
	arxivPattern   = regexp.MustCompile(`^(?:[0-9]{4}\.[0-9]{4,5}|[a-z][a-z0-9.\-]*/[0-9]{7})(?:v[1-9][0-9]*)?$`)
	arxivVersion   = regexp.MustCompile(`v[1-9][0-9]*$`)
	mathnetPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(?:/)?[0-9]+$`)
)

// Never use the supplied URL as a request target. The return value is a
// namespace-qualified identifier, retaining explicit arXiv versions.
func canonicalID(raw, hint string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, `\_`, "_")
	for _, prefix := range []string{"doi:", "arxiv:", "mathnet:", "math-net:"} {
		if strings.HasPrefix(s, prefix) {
			kind := strings.ReplaceAll(strings.TrimSuffix(prefix, ":"), "-", "")
			if hint != "" && hint != kind {
				return ""
			}
			hint = kind
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
			break
		}
	}
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		u, err := url.Parse(s)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		s = strings.TrimPrefix(u.Path, "/")
		switch u.Host {
		case "doi.org", "dx.doi.org":
			if hint != "" && hint != "doi" {
				return ""
			}
			hint = "doi"
		case "arxiv.org", "www.arxiv.org", "export.arxiv.org":
			if hint != "" && hint != "arxiv" || !(strings.HasPrefix(s, "abs/") || strings.HasPrefix(s, "pdf/")) {
				return ""
			}
			s = strings.TrimSuffix(s[4:], ".pdf")
			hint = "arxiv"
		case "mathnet.ru", "www.mathnet.ru":
			if hint != "" && hint != "mathnet" {
				return ""
			}
			s = strings.TrimPrefix(strings.TrimPrefix(s, "eng/"), "rus/")
			hint = "mathnet"
		default:
			return ""
		}
	}
	switch {
	case (hint == "" || hint == "doi") && doiPattern.MatchString(s):
		for component := range strings.SplitSeq(s, "/") {
			if component == "." || component == ".." {
				return ""
			}
		}
		return "doi:" + s
	case (hint == "" || hint == "arxiv") && arxivPattern.MatchString(s):
		return "arxiv:" + s
	case (hint == "" || hint == "mathnet") && mathnetPattern.MatchString(s):
		return "mathnet:" + s
	}
	return ""
}

func recordIDs(fs map[string]string) ([]string, error) {
	byKind := map[string]string{}
	for _, f := range []string{"doi", "arxiv", "arxivid", "eprint", "mathnet", "mathnetid", "url"} {
		v, ok := fs[f]
		if !ok {
			continue
		}
		kind := strings.TrimSuffix(f, "id")
		if f == "eprint" {
			kind = "arxiv"
		}
		if f == "url" {
			kind = ""
		}
		id := canonicalID(v, kind)
		if id == "" && f == "url" {
			// A malformed registry URL is not permission to downgrade an
			// identifier lookup to title search. Other URLs are never fetched.
			u, err := url.Parse(v)
			if err != nil {
				return nil, errBibSyntax
			}
			switch strings.ToLower(u.Hostname()) {
			case "doi.org", "dx.doi.org", "arxiv.org", "www.arxiv.org", "export.arxiv.org", "mathnet.ru", "www.mathnet.ru":
				return nil, errBibSyntax
			}
			continue
		}
		k, _, _ := strings.Cut(id, ":")
		if id == "" || (byKind[k] != "" && byKind[k] != id) {
			return nil, errBibSyntax
		}
		byKind[k] = id
	}
	var ids []string
	for _, k := range []string{"doi", "arxiv", "mathnet"} {
		if byKind[k] != "" {
			ids = append(ids, byKind[k])
		}
	}
	return ids, nil
}

var texControl = regexp.MustCompile(`\\(?:[A-Za-z@]+|.)`)
var citeCommand = regexp.MustCompile(`(?i)^\\(?:(?:auto|paren|text|foot|footfull|super|smart|full)?cites?|cite(?:t|p|alt|alp|author|fullauthor|title|year|yearpar|date|url|num|a|n|field|name|list))$`)

func spaceEnd(text string, i int) int {
	for i < len(text) && strings.ContainsRune(" \t\r\n", rune(text[i])) {
		i++
	}
	return i
}

// ExtractCitations numbers individual keys in source order, resetting the
// sequence at each physical command line. \nocite is not a claimed fact.
func ExtractCitations(tex string) ([]CitationOccurrence, Contour0Code) {
	clean := tablecheck.UncommentTeX(tex)
	lines := strings.Split(clean, "\n")
	out := []CitationOccurrence{}
	line, prev, seq := 1, 0, 0
	for _, loc := range texControl.FindAllStringIndex(clean, -1) {
		cmd := clean[loc[0]:loc[1]]
		i := spaceEnd(clean, loc[1])
		if cmd == `\begin` {
			if name, _, ok := balanced(clean, i); ok && strings.TrimSpace(name) == "thebibliography" {
				return out, C0BibInline
			}
		}
		if cmd == `\thebibliography` || cmd == `\bibitem` {
			return out, C0BibInline
		}
		if !citeCommand.MatchString(cmd) {
			continue
		}
		if delta := strings.Count(clean[prev:loc[0]], "\n"); delta > 0 {
			line += delta
			seq = 0
		}
		prev = loc[0]
		if i < len(clean) && clean[i] == '*' {
			i = spaceEnd(clean, i+1)
		}
		snippet := lines[line-1]
		if len(snippet) > 512 {
			column := loc[0] - strings.LastIndexByte(clean[:loc[0]], '\n') - 1
			snippet = strings.ToValidUTF8(snippet[max(0, column-160):min(len(snippet), column+352)], "")
		}
		multi := strings.HasSuffix(strings.ToLower(cmd), "cites")
		for {
			for i < len(clean) && (clean[i] == '[' || multi && clean[i] == '(') {
				_, end, ok := balanced(clean, i)
				if !ok {
					return out, C0BibInvalid
				}
				i = spaceEnd(clean, end)
			}
			if i >= len(clean) || clean[i] != '{' {
				return out, C0BibInvalid
			}
			keys, end, ok := balanced(clean, i)
			if !ok {
				return out, C0BibInvalid
			}
			for key := range strings.SplitSeq(keys, ",") {
				key = strings.TrimSpace(key)
				if !bibKeyPattern.MatchString(key) || len(out) >= 16384 {
					return out, C0BibInvalid
				}
				seq++
				out = append(out, CitationOccurrence{fmt.Sprintf("CITE-%s-L%d-%d", key, line, seq), key, line, strings.TrimSpace(snippet)})
			}
			i = spaceEnd(clean, end)
			if !multi || i == len(clean) || (clean[i] != '{' && clean[i] != '[') {
				break
			}
		}
	}
	return out, ""
}

var (
	sourceID    = regexp.MustCompile(`(?i)\b(canonical_id|doi|arxiv|math-?net(?:\.ru)?)\b[ \t]*[:=]?[ \t]*([^\s,;]+)`)
	sourceSHA   = regexp.MustCompile(`(?i)\b(?:source_pdf_sha256|sha-?256)\s*[:=]?\s*([a-f0-9]{64})\b`)
	sourcePages = regexp.MustCompile(`(?i)\b(?:verified_pages|physical\s+(?:pp?\.|pages?))\s*[:=]?\s*(\[[^\]\n]*\]|[0-9]+(?:\s*[-–—]\s*[0-9]+)?(?:\s*,\s*[0-9]+(?:\s*[-–—]\s*[0-9]+)?)*)`)
	fieldLine   = regexp.MustCompile(`(?i)^(?:source_pdf_sha256|verified_pages|sha-?256|physical\s+p)\b`)
)

func pageList(raw string) ([]int, error) {
	var pages []int
	if strings.HasPrefix(raw, "[") {
		raw = raw[1 : len(raw)-1]
	}
	for part := range strings.SplitSeq(strings.NewReplacer("–", "-", "—", "-").Replace(raw), ",") {
		a, b, span := strings.Cut(part, "-")
		lo, err := strconv.Atoi(strings.TrimSpace(a))
		if err != nil || lo < 1 {
			return nil, errBibSyntax
		}
		hi := lo
		if span {
			hi, err = strconv.Atoi(strings.TrimSpace(b))
		}
		if err != nil || hi < lo || hi > 1000000 || hi-lo+len(pages) > 10000 {
			return nil, errBibSyntax
		}
		for p := lo; p <= hi; p++ {
			pages = append(pages, p)
		}
	}
	slices.Sort(pages)
	return slices.Compact(pages), nil
}

// ParseSourceExtracts accepts explicit field blocks and the intake's prose
// form (one source per Markdown bullet, physical pp. ... SHA-256 ...). Never
// collect a page or hash from another bullet, heading or source identifier.
func ParseSourceExtracts(src []byte) (map[string]ExtractSourceBinding, error) {
	out := map[string]ExtractSourceBinding{}
	var block strings.Builder
	flush := func() error {
		s := block.String()
		block.Reset()
		hashes, pages := sourceSHA.FindAllStringSubmatch(s, -1), sourcePages.FindAllStringSubmatch(s, -1)
		// Bibliographic mentions without physical page evidence confer no binding.
		if len(hashes) == 0 || len(pages) == 0 {
			return nil
		}
		var ids []string
		for _, m := range sourceID.FindAllStringSubmatch(s, -1) {
			hint := strings.ToLower(m[1])
			switch hint {
			case "canonical_id":
				hint = ""
			case "math-net", "math-net.ru", "mathnet.ru":
				hint = "mathnet"
			}
			raw := strings.TrimRight(m[2], ".]")
			if strings.Count(raw, ")") > strings.Count(raw, "(") {
				raw = strings.TrimSuffix(raw, ")")
			}
			id := canonicalID(raw, hint)
			if id == "" && hint == "" {
				return errors.New("invalid extract canonical_id")
			}
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		if len(ids) != 1 || len(hashes) != 1 || len(pages) != 1 {
			return errors.New("ambiguous extract source block")
		}
		list, err := pageList(pages[0][1])
		if err != nil {
			return err
		}
		id := ids[0]
		if _, dup := out[id]; dup {
			return errors.New("duplicate extract source identifier")
		}
		out[id] = ExtractSourceBinding{id, strings.ToLower(hashes[0][1]), list}
		return nil
	}
	stripMarkdown := strings.NewReplacer("`", "", "**", "")
	for line := range strings.SplitSeq(string(src), "\n") {
		line = strings.TrimSpace(stripMarkdown.Replace(line))
		body := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* "))
		if line == "" || strings.HasPrefix(line, "#") || (body != line && !fieldLine.MatchString(body)) || strings.HasPrefix(strings.ToLower(body), "canonical_id") {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		block.WriteString(body)
		block.WriteByte('\n')
	}
	return out, flush()
}

var transliteration = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "i", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}
var crossFold = strings.NewReplacer("kh", "h", "ye", "e", "iu", "yu", "ia", "ya", "ii", "i", "iy", "i", "yy", "y", "yj", "y", "ij", "i", "tc", "ts", "tz", "ts", "ks", "x")

func foldCrossScript(s string) string { return crossFold.Replace(s) }

func transliterate(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if v, ok := transliteration[r]; ok {
			b.WriteString(v)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var authorAnd = regexp.MustCompile(`(?i)\s+and\s+`)
var initials = regexp.MustCompile(`^(?:\pL\.)+$|^\pL$`)
var texFormatting = regexp.MustCompile(`\\(?:text(?:it|bf|rm|sc)|emph|mathrm|rm|it|bf|protect)\b|\\['"` + "`" + `^~=.]+|[{}]`)

func extractFirstSurname(authors string) string {
	first := strings.TrimSpace(authorAnd.Split(authors, 2)[0])
	first = strings.ReplaceAll(first, "~", " ")
	if before, _, ok := strings.Cut(first, ","); ok {
		return strings.TrimSpace(texFormatting.ReplaceAllString(before, ""))
	}
	if strings.HasSuffix(first, "}") {
		if i := strings.LastIndex(first, "{"); i >= 0 && (i == 0 || first[i-1] == ' ') {
			return strings.TrimSpace(first[i+1 : len(first)-1])
		}
	}
	parts := strings.Fields(texFormatting.ReplaceAllString(first, ""))
	for len(parts) > 1 && (initials.MatchString(parts[len(parts)-1]) || slices.Contains([]string{"jr", "sr", "ii", "iii", "iv"}, strings.TrimSuffix(strings.ToLower(parts[len(parts)-1]), "."))) {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return ""
	}
	i := len(parts) - 1
	for i > 0 && slices.Contains([]string{"von", "van", "de", "den", "der", "di", "da", "del", "la", "le", "du", "dos", "al"}, strings.ToLower(parts[i-1])) {
		i--
	}
	return strings.Join(parts[i:], " ")
}

func normalizedPair(a, b string) (string, string) {
	clean := func(s string) string {
		return strings.ToLower(texFormatting.ReplaceAllString(html.UnescapeString(s), ""))
	}
	a, b = clean(a), clean(b)
	cyr := func(s string) bool {
		return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0
	}
	if cyr(a) != cyr(b) {
		a, b = foldCrossScript(transliterate(a)), foldCrossScript(transliterate(b))
	}
	return a, b
}

func sameSurname(a, b string) bool {
	a, b = normalizedPair(extractFirstSurname(a), extractFirstSurname(b))
	letters := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return r
			}
			return -1
		}, s)
	}
	a, b = letters(a), letters(b)
	return a != "" && a == b
}

// Compare integer products, not rounded scores or token containment.
func titleMatch(a, b string, search bool) (float64, bool) {
	a, b = normalizedPair(a, b)
	union := map[string]uint8{}
	for i, title := range []string{a, b} {
		for _, w := range strings.FieldsFunc(title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			union[w] |= 1 << i
		}
	}
	if len(union) == 0 {
		return 0, false
	}
	n := 0
	for _, v := range union {
		if v == 3 {
			n++
		}
	}
	threshold := 75
	if search {
		threshold = 85
	}
	return float64(n) / float64(len(union)), 100*n >= threshold*len(union)
}

const (
	crossrefHost     = "api.crossref.org"
	openAlexHost     = "api.openalex.org"
	arxivHost        = "export.arxiv.org"
	mathnetHost      = "www.mathnet.ru"
	maxRegistryBytes = 4 << 20
)

// IsGlobalUnicast also includes shared, reserved and translation addresses.
var excludedRegistryPrefixes = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func allowedRegistryIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range excludedRegistryPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Pin both the TLS authority and the actual endpoint. Never follow a link
// supplied by a bibliography, a registry payload, or a redirect. Dial the
// validated IP directly to avoid a second DNS resolution or ambient proxy.
func registryDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port != "443" || !slices.Contains([]string{crossrefHost, openAlexHost, arxivHost, mathnetHost}, host) {
		return nil, errRegistry
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	for _, ip := range ips {
		if !allowedRegistryIP(ip) {
			continue
		}
		var c net.Conn
		c, err = dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, errRegistry
}

type bibResolver struct {
	client http.Client
	creds  novelty.RegistryCredentials
}

func newBibResolver(o BibOptions) *bibResolver {
	transport := o.Transport
	if transport == nil {
		transport = &http.Transport{DialContext: registryDial, IdleConnTimeout: 30 * time.Second}
	}
	return &bibResolver{client: http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, creds: o.Credentials}
}

var errNotFound = errors.New("registry record not found")
var errCrossrefRetry = errors.New("temporary Crossref failure")

func (r *bibResolver) get(ctx context.Context, host, path string, q url.Values) ([]byte, error) {
	u := url.URL{Scheme: "https", Host: host, Path: path, RawQuery: q.Encode()}
	if r.creds.ContainsSecret(u.String()) {
		return nil, errBibSecret
	}
	if host == openAlexHost && r.creds.OpenAlexKey() != "" {
		v := u.Query()
		v.Set("api_key", r.creds.OpenAlexKey())
		u.RawQuery = v.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errRegistry
	}
	req.Header.Set("User-Agent", "Autoresearcher/0.3 (+https://github.com/amidrent/autoresearcher)")
	res, err := r.client.Do(req)
	if err != nil {
		// net/http adds our own credential-bearing URL to transport errors.
		// Exempt only that exact URL, never the underlying diagnostic.
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) && ue != nil && ue.URL == u.String() && ue.Err != nil {
			cause = ue.Err
		}
		if r.creds.ContainsSecret(cause.Error()) {
			return nil, errBibSecret
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if host == crossrefHost && os.IsTimeout(err) {
			return nil, errCrossrefRetry
		}
		return nil, errRegistry // net/http errors may include credential-bearing URLs
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxRegistryBytes+1))
	if r.creds.ContainsSecret(string(b)) || r.creds.ContainsSecret(res.Header.Get("Location")) || (err != nil && r.creds.ContainsSecret(err.Error())) {
		return nil, errBibSecret
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if host == crossrefHost && (res.StatusCode == 429 || (res.StatusCode >= 500 && res.StatusCode <= 599) || (os.IsTimeout(err) && ctx.Err() == nil)) {
		return nil, errCrossrefRetry
	}
	if err != nil || len(b) > maxRegistryBytes || res.StatusCode != http.StatusOK {
		return nil, errRegistry
	}
	if host == mathnetHost && !utf8.Valid(b) {
		return decodeMathNet(b, res.Header.Get("Content-Type"))
	}
	return b, nil
}

type registryWork struct {
	id, registry, title, abstract, publishedDOI string
	authors                                     []string
	year                                        int
}

type crossrefDate struct {
	Parts [][]int `json:"date-parts"`
}
type crossrefWork struct {
	DOI    string   `json:"DOI"`
	Title  []string `json:"title"`
	Author []struct {
		Family string `json:"family"`
		Given  string `json:"given"`
		Name   string `json:"name"`
	} `json:"author"`
	Published crossrefDate `json:"published"`
	Issued    crossrefDate `json:"issued"`
	Print     crossrefDate `json:"published-print"`
	Online    crossrefDate `json:"published-online"`
	Abstract  string       `json:"abstract"`
}

func (c crossrefWork) work() registryWork {
	w := registryWork{id: canonicalID(c.DOI, "doi"), registry: "crossref", abstract: c.Abstract}
	if len(c.Title) > 0 {
		w.title = c.Title[0]
	}
	for _, a := range c.Author {
		name := a.Name
		if a.Family != "" {
			name = a.Family
			if a.Given != "" {
				name += ", " + a.Given
			}
		}
		w.authors = append(w.authors, name)
	}
	for _, d := range []crossrefDate{c.Published, c.Issued, c.Print, c.Online} {
		if len(d.Parts) > 0 && len(d.Parts[0]) > 0 {
			w.year = d.Parts[0][0]
			break
		}
	}
	return w
}

func (r *bibResolver) crossref(ctx context.Context, id, title string) ([]registryWork, error) {
	path, q := "/works", url.Values{}
	if id == "" {
		q.Set("query.title", title)
		q.Set("rows", "10")
	} else {
		path += "/" + strings.TrimPrefix(id, "doi:")
	}
	raw, err := r.get(ctx, crossrefHost, path, q)
	if errors.Is(err, errCrossrefRetry) {
		return r.openAlex(ctx, id, title)
	}
	if err != nil {
		return nil, err
	}
	var resp struct {
		Status  string `json:"status"`
		Message struct {
			crossrefWork
			Items []crossrefWork `json:"items"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &resp) != nil || (resp.Status != "" && resp.Status != "ok") {
		return nil, errRegistry
	}
	if id != "" {
		return []registryWork{resp.Message.work()}, nil
	}
	if resp.Message.Items == nil {
		return nil, errRegistry
	}
	var out []registryWork
	for _, item := range resp.Message.Items {
		out = append(out, item.work())
	}
	return out, nil
}

type openAlexWork struct {
	DOI         string `json:"doi"`
	Title       string `json:"title"`
	Display     string `json:"display_name"`
	Year        int    `json:"publication_year"`
	Authorships []struct {
		Author struct {
			Name string `json:"display_name"`
		} `json:"author"`
	} `json:"authorships"`
	Abstract string           `json:"abstract"`
	Inverted map[string][]int `json:"abstract_inverted_index"`
}

func (w openAlexWork) work() (registryWork, error) {
	out := registryWork{id: canonicalID(w.DOI, "doi"), registry: "openalex", title: w.Title, year: w.Year, abstract: w.Abstract}
	if out.title == "" {
		out.title = w.Display
	}
	for _, a := range w.Authorships {
		out.authors = append(out.authors, a.Author.Name)
	}
	if len(w.Inverted) == 0 {
		return out, nil
	}
	abstract, err := invertedAbstract(w.Inverted)
	if err != nil {
		return registryWork{}, err
	}
	out.abstract = abstract
	return out, nil
}

func invertedAbstract(index map[string][]int) (string, error) {
	// Positions may have gaps. Bound the sparse allocation independently
	// of the expanded byte count, before incrementing any untrusted index.
	const maxPositions = 1 << 16
	n, remaining := 0, maxRegistryBytes+1 // no separator after the last word
	for word, positions := range index {
		if word == "" || len(positions) == 0 {
			return "", errRegistry
		}
		for _, pos := range positions {
			remaining -= len(word) + 1
			if pos < 0 || pos >= maxPositions || remaining < 0 {
				return "", errRegistry
			}
			n = max(n, pos+1)
		}
	}
	words := make([]string, n)
	for word, positions := range index {
		for _, pos := range positions {
			if words[pos] != "" {
				return "", errRegistry
			}
			words[pos] = word
		}
	}
	words = slices.DeleteFunc(words, func(s string) bool { return s == "" })
	return strings.Join(words, " "), nil
}

func (r *bibResolver) openAlex(ctx context.Context, id, title string) ([]registryWork, error) {
	path, q := "/works", url.Values{}
	if id == "" {
		q.Set("search", title)
		q.Set("per-page", "10")
	} else {
		path += "/https://doi.org/" + strings.TrimPrefix(id, "doi:")
	}
	raw, err := r.get(ctx, openAlexHost, path, q)
	if err != nil {
		return nil, err
	}
	var result struct {
		openAlexWork
		Results []openAlexWork `json:"results"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil, errRegistry
	}
	if id != "" {
		result.Results = []openAlexWork{result.openAlexWork}
	}
	if result.Results == nil {
		return nil, errRegistry
	}
	var out []registryWork
	for _, item := range result.Results {
		w, err := item.work()
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (r *bibResolver) arxiv(ctx context.Context, id string) (registryWork, error) {
	raw, err := r.get(ctx, arxivHost, "/api/query", url.Values{"id_list": {strings.TrimPrefix(id, "arxiv:")}})
	if err != nil {
		return registryWork{}, err
	}
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			ID        string   `xml:"id"`
			Title     string   `xml:"title"`
			Authors   []string `xml:"author>name"`
			Published string   `xml:"published"`
			Summary   string   `xml:"summary"`
			DOI       string   `xml:"doi"`
		} `xml:"entry"`
	}
	if xml.Unmarshal(raw, &feed) != nil || len(feed.Entries) > 1 {
		return registryWork{}, errRegistry
	}
	if len(feed.Entries) == 0 {
		return registryWork{}, errNotFound
	}
	e := feed.Entries[0]
	w := registryWork{id: canonicalID(e.ID, "arxiv"), registry: "arxiv", title: strings.Join(strings.Fields(e.Title), " "), authors: e.Authors, abstract: e.Summary}
	if !arxivVersion.MatchString(id) {
		w.id = arxivVersion.ReplaceAllString(w.id, "")
	}
	if len(e.Published) >= 4 {
		w.year, _ = strconv.Atoi(e.Published[:4])
	}
	if e.DOI != "" {
		w.publishedDOI = canonicalID(e.DOI, "doi")
		if w.publishedDOI == "" {
			return registryWork{}, errRegistry
		}
	}
	return w, nil
}

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	metaAttr = regexp.MustCompile(`(?is)\b(name|property|content)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	metaYear = regexp.MustCompile(`\b[12][0-9]{3}\b`)
)

// Math-Net still serves Windows-1251 on some archive pages.
func decodeMathNet(raw []byte, contentType string) ([]byte, error) {
	if !strings.Contains(contentType, "1251") && !strings.Contains(string(raw), "1251") {
		return nil, errRegistry
	}
	var b strings.Builder
	high := []rune("ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—�™љ›њќћџ\u00a0ЎўЈ¤Ґ¦§Ё©Є«¬\u00ad®Ї°±Ііґµ¶·ё№є»јЅѕї")
	for _, c := range raw {
		switch {
		case c < 128:
			b.WriteByte(c)
		case c == 0x98:
			return nil, errRegistry
		case c < 192:
			b.WriteRune(high[c-128])
		default:
			b.WriteRune('А' + rune(c-192))
		}
	}
	return []byte(b.String()), nil
}

func (r *bibResolver) mathnet(ctx context.Context, id string) (registryWork, error) {
	raw, err := r.get(ctx, mathnetHost, "/eng/"+strings.TrimPrefix(id, "mathnet:"), nil)
	if err != nil {
		return registryWork{}, err
	}
	page := string(raw)
	w := registryWork{id: id, registry: "mathnet"}
	for _, tag := range metaTag.FindAllString(page, -1) {
		var name, value string
		for _, m := range metaAttr.FindAllStringSubmatch(tag, -1) {
			if strings.EqualFold(m[1], "content") {
				value = html.UnescapeString(m[2] + m[3])
			} else {
				name = strings.ToLower(m[2] + m[3])
			}
		}
		switch name {
		case "citation_title", "dc.title":
			w.title = value
		case "citation_author", "dc.creator":
			w.authors = append(w.authors, value)
		case "citation_publication_date", "citation_date", "citation_year", "dc.date":
			w.year, _ = strconv.Atoi(metaYear.FindString(value))
		case "citation_abstract", "description":
			w.abstract = value
		case "citation_doi":
			w.publishedDOI = canonicalID(value, "doi")
		case "citation_abstract_html_url", "og:url":
			if got := canonicalID(value, "mathnet"); got != "" {
				w.id = got
			}
		}
	}
	return w, nil
}

func (w registryWork) matches(title, author string, year int, search bool) (float64, bool) {
	score, ok := titleMatch(title, w.title, search)
	return score, ok && w.id != "" && len(w.authors) > 0 && sameSurname(w.authors[0], author) && w.year >= year-1 && w.year <= year+1
}

func (r *bibResolver) resolve(ctx context.Context, b bibRecord) (registryWork, float64, Contour0Code, error) {
	if len(b.ids) == 0 {
		works, err := r.crossref(ctx, "", b.title)
		if err != nil {
			return registryWork{}, 0, "", err
		}
		var best registryWork
		var score float64
		ambiguous := false
		for _, w := range works {
			s, ok := w.matches(b.title, b.author, b.year, true)
			if !ok {
				continue
			}
			if s > score {
				best, score, ambiguous = w, s, false
			} else if s == score && w.id != best.id {
				ambiguous = true
			}
		}
		if len(works) == 0 {
			return best, 0, C0BibPhantom, nil
		}
		if best.id == "" || ambiguous {
			return best, score, C0BibMismatch, nil
		}
		return best, score, "", nil
	}
	var primary registryWork
	var score float64
	matched := true
	for i, id := range b.ids {
		var w registryWork
		var err error
		switch {
		case strings.HasPrefix(id, "doi:"):
			var works []registryWork
			works, err = r.crossref(ctx, id, b.title)
			if err == nil {
				w = works[0]
			}
		case strings.HasPrefix(id, "arxiv:"):
			w, err = r.arxiv(ctx, id)
		case strings.HasPrefix(id, "mathnet:"):
			w, err = r.mathnet(ctx, id)
		}
		if err != nil {
			return registryWork{}, 0, "", err
		}
		s, ok := w.matches(b.title, b.author, b.year, false)
		matched = matched && ok && w.id == id
		if i == 0 {
			primary, score = w, s
			continue
		}
		if len(primary.authors) == 0 {
			return primary, score, C0BibConflict, nil
		}
		_, agree := w.matches(primary.title, primary.authors[0], primary.year, false)
		if !agree || w.id != id || (w.publishedDOI != "" && strings.HasPrefix(primary.id, "doi:") && w.publishedDOI != primary.id) {
			return primary, score, C0BibConflict, nil
		}
	}
	if !matched {
		return primary, score, C0BibMismatch, nil
	}
	return primary, score, "", nil
}

func (r *bibResolver) verify(ctx context.Context, v *BibVerification, tex, bib, src []byte) error {
	if r.creds.ContainsSecret(string(tex)) || r.creds.ContainsSecret(string(bib)) {
		return errBibSecret
	}
	var code Contour0Code
	v.Occurrences, code = ExtractCitations(string(tex))
	if code != "" {
		addFinding(&v.Findings, code, texFile, "invalid citation or inline bibliography", 0)
	}
	records, err := parseBib(bib)
	if err != nil {
		addFinding(&v.Findings, C0BibInvalid, bibFile, "missing or invalid external bibliography", 0)
		return nil
	}
	if code != "" {
		return nil
	} // never dispatch an unsupported inline draft
	bindings, err := ParseSourceExtracts(src)
	if err != nil {
		addFinding(&v.Findings, C0BibInvalid, extractsFile, "invalid source extract binding", 0)
		return nil
	}
	for _, record := range records {
		w, score, code, err := r.resolve(ctx, record)
		if errors.Is(err, errNotFound) {
			code = C0BibPhantom
		} else if err != nil {
			return err
		}
		e := BibEntryResult{BibKey: record.key, CanonicalID: w.id, Registry: w.registry, Title: w.title, Authors: w.authors, Year: w.year, Abstract: w.abstract, TitleJaccard: score, Verified: code == ""}
		if code != "" {
			addFinding(&v.Findings, code, bibFile+":"+record.key, "registry identity not verified", 0)
		} else {
			e.ExtractSourceBinding = bindings[w.id]
		}
		v.Entries[record.key] = e
	}
	for _, occ := range v.Occurrences {
		if _, ok := v.Entries[occ.BibKey]; !ok {
			addFinding(&v.Findings, C0BibInvalid, occ.OccurrenceID, "unknown citation key", 0)
		}
	}
	return nil
}

// VerifyBib checks every entry (not only cited entries) and publishes only the
// very bytes checked by ContainsSecret. Registry failures are infrastructure
// errors, not evidence that a paper does not exist. Never return tainted data.
func VerifyBib(ctx context.Context, root *os.Root, o BibOptions) (BibVerification, error) {
	if root == nil {
		return BibVerification{}, errors.New("missing run root")
	}
	tex, err := readProofFile(root, texFile, maxPaperSource)
	if err != nil {
		return BibVerification{}, err
	}
	src, err := readProofFile(root, extractsFile, maxPaperSource)
	if err != nil {
		return BibVerification{}, err
	}
	bib, _ := readProofFile(root, bibFile, maxPaperSource)
	v := BibVerification{SchemaVersion: BibVerificationSchema, PaperTeXSHA256: sumBytes(tex), ReferencesBibSHA256: sumBytes(bib), SourceExtractsSHA256: sumBytes(src), Entries: map[string]BibEntryResult{}, Findings: []Contour0Finding{}}
	r := newBibResolver(o)
	defer r.client.CloseIdleConnections()
	err = r.verify(ctx, &v, tex, bib, src)
	if err != nil && !errors.Is(err, errBibSecret) {
		return BibVerification{}, err
	}
	raw, marshalErr := novelty.Canonical(v)
	if marshalErr != nil {
		return BibVerification{}, marshalErr
	}
	if errors.Is(err, errBibSecret) || o.Credentials.ContainsSecret(string(raw)) {
		safe := BibVerification{SchemaVersion: BibVerificationSchema}
		addFinding(&safe.Findings, C0SecretLeak, bibReportFile, "registry credential detected; report withheld", 0)
		return safe, nil
	}
	return v, publishPaper(root, bibReportFile, raw)
}
