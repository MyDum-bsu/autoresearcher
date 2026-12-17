package novelty

import (
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	openAlexEnv = "OPENALEX_API_KEY"
	githubEnv   = "GITHUB_READONLY_TOKEN"
	s2Env       = "SEMANTIC_SCHOLAR_API_KEY"
	alphaEnv    = "ALPHAXIV_TOKEN"
)

var credentialNames = [...]string{openAlexEnv, githubEnv, s2Env, alphaEnv}
var errCredentials = errors.New("invalid registry credentials; use external owner-only 0600 files")

// One immutable snapshot per sweep. Keep even overridden values in the
// redaction set, but never put any of them in a result or environment.
type credentials struct {
	values map[string]string
	redact []string
}

func (c *credentials) set(name, value string) error {
	if value == "" || !utf8.ValidString(value) || strings.ContainsAny(value, `"'`) ||
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return errCredentials
	}
	c.values[name] = value
	c.redact = append(c.redact, value)
	if encoded := url.QueryEscape(value); encoded != value {
		c.redact = append(c.redact, encoded)
	}
	return nil
}

func (c credentials) contains(text string) bool {
	for _, secret := range c.redact {
		if strings.Contains(text, secret) {
			return true
		}
	}
	return false
}

func (c *credentials) parse(raw []byte) error {
	if !utf8.Valid(raw) {
		return errCredentials
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.IndexFunc(line, unicode.IsControl) >= 0 {
			return errCredentials
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok || !slices.Contains(credentialNames[:], name) || c.values[name] != "" {
			return errCredentials
		}
		if len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
		if err := c.set(name, value); err != nil {
			return err
		}
	}
	return nil
}

func readCredential(path string, limit int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil || !external(abs) {
		return nil, errCredentials
	}
	return readFile(abs, limit, true, true)
}

func (s *Sweeper) loadCredentials() (credentials, error) {
	c := credentials{values: make(map[string]string)}
	if s.CredentialsEnv != "" {
		raw, err := readCredential(s.CredentialsEnv, 64<<10)
		if err != nil || c.parse(raw) != nil {
			return credentials{}, errCredentials
		}
	}
	for _, file := range []struct {
		name, path string
		limit      int64
	}{
		{openAlexEnv, s.OpenAlexKeyFile, 512},
		{githubEnv, s.GitHubTokenFile, 8192},
		{s2Env, s.S2KeyFile, 8192},
		{alphaEnv, s.AlphaTokenFile, 8192},
	} {
		if file.path == "" {
			continue
		}
		raw, err := readCredential(file.path, file.limit)
		if err != nil || c.set(file.name, strings.TrimSuffix(string(raw), "\n")) != nil {
			return credentials{}, errCredentials
		}
	}
	return c, nil
}

// ValidateCredentials checks supplied files without retaining key material.
func (s *Sweeper) ValidateCredentials() error {
	_, err := s.loadCredentials()
	return err
}
