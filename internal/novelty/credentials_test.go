package novelty

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

const fixtureEnv = `# Test-only registry values
OPENALEX_API_KEY='oa-fixture-key'
GITHUB_READONLY_TOKEN="github-fixture-value"

SEMANTIC_SCHOLAR_API_KEY=s2-fixture-value
ALPHAXIV_TOKEN=fixture-secret
`

func withEnv(t *testing.T, env string, hook intercept) *Sweeper {
	t.Helper()
	s := mock(t, hook)
	s.OpenAlexKeyFile, s.GitHubTokenFile, s.AlphaTokenFile = "", "", ""
	s.CredentialsEnv = writeTest(t, "credentials.env", env, 0600)
	return s
}

func productionPolicy(t *testing.T) Policy {
	t.Helper()
	p, _, _ := signing(t)
	p.RequireAlphaXiv, p.RequireOpenAlexKey = true, true
	p.RequireSemanticScholar, p.RequireCrossref = true, true
	p.AllowedRedTeamFamilies = []string{"google", "openai"}
	p.AllowPrivate = true
	return p
}

func TestCredentialSourcesAndPrecedence(t *testing.T) {
	for _, key := range credentialNames {
		t.Setenv(key, "ambient-value")
	}
	s := &Sweeper{}
	if c, err := s.loadCredentials(); err != nil || len(c.values) != 0 {
		t.Fatal("read credentials from ambient environment")
	}
	s.CredentialsEnv = writeTest(t, "credentials.env", fixtureEnv, 0600)
	c, err := s.loadCredentials()
	if err != nil || c.values[openAlexEnv] != "oa-fixture-key" || c.values[githubEnv] != "github-fixture-value" || c.values[s2Env] != "s2-fixture-value" || c.values[alphaEnv] != "fixture-secret" {
		t.Fatal("dotenv not loaded correctly", err)
	}
	for name, flag := range map[string]*string{openAlexEnv: &s.OpenAlexKeyFile, githubEnv: &s.GitHubTokenFile, s2Env: &s.S2KeyFile, alphaEnv: &s.AlphaTokenFile} {
		*flag = writeTest(t, "override", "single-value==\n", 0600)
		got, err := s.loadCredentials()
		if err != nil || got.values[name] != "single-value==" || !got.contains(c.values[name]) || !got.contains("single-value==") || !got.contains("single-value%3D%3D") {
			t.Fatal("override or redaction failed:", name, err)
		}
		if err := os.Chmod(*flag, 0644); err != nil {
			t.Fatal(err)
		}
		if s.ValidateCredentials() == nil {
			t.Fatal("unsafe override downgraded to dotenv", name)
		}
		*flag = ""
	}
}

func TestShortCredentialsRejected(t *testing.T) {
	for _, value := range []string{"-", "0", "none", "test", "1234567"} {
		c := credentials{values: make(map[string]string)}
		err := c.parse([]byte(githubEnv + `="` + value + `"`))
		if err != errCredentials || len(c.values) != 0 || len(c.redact) != 0 {
			t.Errorf("%d-byte placeholder was not rejected before redaction", len(value))
		}
	}
}

func TestCredentialEncodedVariants(t *testing.T) {
	s := &Sweeper{CredentialsEnv: writeTest(t, "credentials.env", "OPENALEX_API_KEY=abc/def==\nGITHUB_READONLY_TOKEN=raw\\backslash\n", 0600)}
	c, err := s.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"abc/def==", "abc%2Fdef==", "abc%2fdef==", "abc%2Fdef%3D%3D", "abc%2fdef%3d%3d", "abc%2fdef%3D%3d", "50% complete: abc%2Fd%65f%3d=", `raw\\backslash`} {
		if !c.contains(variant) {
			t.Fatal("encoded credential not recognized")
		}
	}
}

func TestReadOnlyRegistryCredentials(t *testing.T) {
	t.Setenv(openAlexEnv, "ambient-key")
	path := writeTest(t, "credentials.env", "OPENALEX_API_KEY=abc/def==\nGITHUB_READONLY_TOKEN=other-token\n", 0600)
	c, err := LoadRegistryCredentials(path)
	if err != nil || c.OpenAlexKey() != "abc/def==" || c.ContainsSecret("ambient-key") {
		t.Fatal("wrong credential source", err)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, rendered := range []string{fmt.Sprint(c), fmt.Sprintf("%#v", c), string(raw)} {
		if c.ContainsSecret(rendered) {
			t.Fatal("credential material exposed by formatting or JSON")
		}
	}
	for _, text := range []string{`abc/def==`, `abc%2fdef%3D%3d`, `abc\/def==`, `abc\u002fdef==`,
		`abc\u002Fdef%3d=`, `50%: abc%252Fdef==`, `{"url":"%6fther-token"}`, `oth\u0065r-token`} {
		if !c.ContainsSecret(text) {
			t.Errorf("missed encoded test value %q", text)
		}
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRegistryCredentials(path); err == nil {
		t.Fatal("accepted non-0600 file")
	}
	if _, err := LoadRegistryCredentials("../../go.mod"); err == nil {
		t.Fatal("accepted workspace file")
	}
	if c.OpenAlexKey() != "abc/def==" {
		t.Fatal("snapshot changed")
	}
}

func TestPublicCredentialBlocksAllRequests(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"terms", "benchmark terms", "type", "parent", "repo"} {
		t.Run(field, func(t *testing.T) {
			var calls atomic.Int32
			s := withEnv(t, fixtureEnv, func(string, http.ResponseWriter, *http.Request, string) bool { calls.Add(1); return false })
			m := sample()
			switch field {
			case "terms", "benchmark terms":
				m.PublicSearchTerms = []string{"topic", "s2-fixture-value"}
				if field == "benchmark terms" {
					m.PublicBenchmark, m.ProblemID = true, "erdos-1"
				}
			case "type":
				// Use a syntactically valid Lean name to exercise redaction rather than input validation.
				m.DomainProfile, m.LeanTypeQuery = "conjectures-graphs", "Nonempty Nat -> Nat"
				s.S2KeyFile = writeTest(t, "key", "Nonempty", 0600)
			case "parent":
				m.ParentWorkDOIs = []string{"10.1234/s2-fixture-value"}
			case "repo":
				m.ExplicitGitHubRepos = []string{"org/s2-fixture-value"}
			}
			if err := m.Validate(); err != nil {
				t.Fatal(err)
			}
			r := s.Sweep(t.Context(), m, Policy{})
			if r.State != Incomplete || calls.Load() != 0 || source(t, r, "openalex_works").Reason != errWire.Error() {
				t.Fatal("contaminated search reached registry or bypassed rejection", calls.Load())
			}
			for _, result := range r.Sources {
				if result.Query != "" || result.HTTPStatus != 0 || len(result.Evidence) != 0 {
					t.Fatal("unredacted search result", result.Name)
				}
			}
		})
	}
}

func TestCredentialAttacks(t *testing.T) {
	for _, line := range []string{
		"not-a-pair", "UNKNOWN=anything", "export OPENALEX_API_KEY=test-key", "OPENALEX_API_KEY =test-key",
		"OPENALEX_API_KEY=", "OPENALEX_API_KEY=''", "OPENALEX_API_KEY='unclosed", `OPENALEX_API_KEY="mismatch'`,
		"OPENALEX_API_KEY=trailing'", "OPENALEX_API_KEY=test key", "OPENALEX_API_KEY=test\tkey",
		"OPENALEX_API_KEY=test-key\x00", "OPENALEX_API_KEY=test-key\r", "OPENALEX_API_KEY=test-key\x7f",
		"OPENALEX_API_KEY=test-key\xff", "#comment\x01", "OPENALEX_API_KEY=test-one\nOPENALEX_API_KEY=test-two",
	} {
		s := &Sweeper{CredentialsEnv: writeTest(t, "credentials.env", line+"\n# sentinel-value", 0600)}
		if err := s.ValidateCredentials(); err != errCredentials || strings.Contains(err.Error(), "sentinel-value") {
			t.Fatalf("unsafe parser outcome: %v", err)
		}
	}
	regular := writeTest(t, "credentials.env", fixtureEnv, 0600)
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias-dir")
	if err := os.Symlink(filepath.Dir(regular), alias); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	hard := writeTest(t, "linked", fixtureEnv, 0600)
	if err := os.Link(hard, hard+".other"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		link, filepath.Join(alias, "credentials.env"), hard, fifo, t.TempDir(), "auth.go", "../../go.mod",
		writeTest(t, "public", fixtureEnv, 0644), writeTest(t, "readonly", fixtureEnv, 0400),
		writeTest(t, "executable", fixtureEnv, 0700), writeTest(t, "empty", "", 0600),
		writeTest(t, "large", fixtureEnv+"#"+strings.Repeat("x", 64<<10), 0600),
	} {
		s := &Sweeper{CredentialsEnv: path}
		if s.ValidateCredentials() == nil {
			t.Fatal("unsafe credentials file accepted")
		}
	}
}

func TestProductionMissingCredentials(t *testing.T) {
	for _, key := range credentialNames {
		t.Setenv(key, "ambient-value")
	}
	p := productionPolicy(t)
	m := sample()
	m.ParentWorkDOIs = []string{"arXiv:2602.16465"}
	for key, affected := range map[string][]string{
		openAlexEnv: {"openalex_works", "openalex_arxiv", "openalex_citations"},
		githubEnv:   {"github_issues", "github_code"},
		s2Env:       {"semantic_scholar"},
		alphaEnv:    {"alphaxiv_mcp"},
	} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			var lines []string
			for line := range strings.SplitSeq(fixtureEnv, "\n") {
				if !strings.HasPrefix(line, key+"=") {
					lines = append(lines, line)
				}
			}
			var calls atomic.Int32
			s := withEnv(t, strings.Join(lines, "\n"), func(name string, _ http.ResponseWriter, _ *http.Request, _ string) bool {
				if key == openAlexEnv && strings.HasPrefix(name, "openalex_") || key == alphaEnv && strings.HasPrefix(name, "alphaxiv_") || key == githubEnv && strings.HasPrefix(name, "github_") || key == s2Env && name == "semantic_scholar" {
					calls.Add(1)
				}
				return false
			})
			r := s.Sweep(t.Context(), m, p)
			if r.State != Incomplete || calls.Load() != 0 {
				t.Fatalf("silent downgrade: %s, calls=%d", r.State, calls.Load())
			}
			for _, name := range affected {
				got := source(t, r, name)
				if got.EffectiveStatus != "failed" || got.HTTPStatus != 0 || !strings.Contains(got.Reason, "missing") || key == openAlexEnv && got.Reason != "missing openalex api key" {
					t.Errorf("%s: %s, %s", name, got.EffectiveStatus, got.Reason)
				}
			}
		})
	}
}
