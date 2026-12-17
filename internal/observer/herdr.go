package observer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	terminalID     = regexp.MustCompile(`^t[a-zA-Z0-9]{1,63}$`)
	escape         = regexp.MustCompile(`(?:\x1b\][^\x07\x1b]*(?:\x07|\x1b\\|$)|(?:\x1b\[|\x{009b})[0-?]*[ -/]*[@-~]|\x1b[@-Z\\-_])`)
	keyBlock       = regexp.MustCompile(`(?is)-----BEGIN [^-\n]*PRIVATE KEY-----.*?(?:-----END [^-\n]*PRIVATE KEY-----|$)`)
	keyEnd         = regexp.MustCompile(`(?is)^.*?-----END [^-\n]*PRIVATE KEY-----`)
	secrets        = regexp.MustCompile(`(?i)(?:\bbearer[ \t]+["']?[^\s"']+|(?:gh[pousr]_|github_pat_|AIza|\bsk-|tskey-)[a-z0-9_.+/=-]+|https?://[^\s/]+:[^\s/]*@[^\s]+)`)
	credentialLine = regexp.MustCompile(`(?im)^.*(?:\.git-credentials|(?:password|access_token|api[_-]?key|client_secret|authorization)\s*[:=]).*$`)
)

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

func clean(s string, max int) string {
	s = escape.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	for _, p := range []*regexp.Regexp{keyBlock, keyEnd, credentialLine, secrets} {
		s = p.ReplaceAllString(s, "[redacted]")
	}
	return truncate(s, max)
}

func tailText(text string) string {
	// Redact before clipping so that a truncated key cannot reveal its body.
	s := clean(text, len(text)*4+64)
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	s = strings.Join(lines[max(0, len(lines)-200):], "\n")
	if len(s) > 16<<10 {
		start := len(s) - (16 << 10)
		for !utf8.RuneStart(s[start]) {
			start++
		}
		s = s[start:]
	}
	return s
}

type Terminal struct {
	Address string `json:"address"`
	Root    string `json:"root"`
}

type Herdr struct {
	home string
	run  func(context.Context, ...string) ([]byte, error)
	now  func() time.Time
}

func NewHerdr(home string) *Herdr {
	return &Herdr{home: home, now: time.Now, run: runHC}
}

const maxHC = 2 << 20

// Do not embed bytes.Buffer. Promoting its ReaderFrom would allow io.Copy
// in os/exec to bypass the limit even if Write is bounded.
type boundedOutput struct{ buf bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > maxHC {
		return 0, io.ErrShortWrite
	}
	return b.buf.Write(p)
}

func runHC(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "hc", args...)
	cmd.WaitDelay = 100 * time.Millisecond
	var out boundedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.buf.Bytes(), nil
}

func (h *Herdr) trusted(cwd string) string {
	if !filepath.IsAbs(cwd) {
		return ""
	}
	// Reject worktree links to unrelated projects by checking the canonical cwd.
	path, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return ""
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return ""
	}
	home, err := filepath.EvalSymlinks(h.home)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return ""
	}
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return ""
	}
	if (parts[0] == "projects" && (parts[1] == "autoresearcher" || parts[1] == "formal-math-papers")) ||
		(parts[0] == "worktrees" && strings.HasPrefix(parts[1], "ar-") && len(parts[1]) > 3) {
		return clean(parts[1], 128)
	}
	return ""
}

func (h *Herdr) List(ctx context.Context) ([]Terminal, bool) {
	start := h.now()
	data, err := h.run(ctx, "ls", "--json")
	var snap struct {
		Terminals []struct {
			Address string `json:"address"`
			CWD     string `json:"cwd"`
			State   string `json:"state"`
		} `json:"terminals"`
	}
	if err != nil || json.Unmarshal(data, &snap) != nil || snap.Terminals == nil {
		return []Terminal{}, false
	}
	list := []Terminal{}
	seen := map[string]bool{}
	for _, term := range snap.Terminals {
		if !terminalID.MatchString(term.Address) {
			continue
		}
		if seen[term.Address] {
			return []Terminal{}, false
		}
		seen[term.Address] = true
		if term.State != "" && term.State != "live" {
			continue
		}
		if root := h.trusted(term.CWD); root != "" {
			list = append(list, Terminal{Address: term.Address, Root: root})
		}
	}
	slices.SortFunc(list, func(a, b Terminal) int { return strings.Compare(a.Address, b.Address) })
	if age := h.now().Sub(start); age < 0 || age >= 10*time.Second {
		return []Terminal{}, false
	}
	return list, true
}

var errUnavailable = errors.New("Herdr unavailable")

func (h *Herdr) Tail(ctx context.Context, addr string) (string, error) {
	if !terminalID.MatchString(addr) {
		return "", errUntrusted
	}
	// Never authorize from the cached list shown on the dashboard.
	list, ok := h.List(ctx)
	if !ok {
		return "", errUnavailable
	}
	if !slices.ContainsFunc(list, func(t Terminal) bool { return t.Address == addr }) {
		return "", errUntrusted
	}
	data, err := h.run(ctx, "read", addr, "--lines", "200", "--json")
	var result struct {
		Text *string `json:"text"`
	}
	if err != nil || json.Unmarshal(data, &result) != nil || result.Text == nil {
		return "", errUnavailable
	}
	return tailText(*result.Text), nil
}
