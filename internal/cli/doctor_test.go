package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
)

const registryEnv = `OPENALEX_API_KEY=fixture-oa-value
GITHUB_READONLY_TOKEN=fixture-gh-value
ALPHAXIV_TOKEN=fixture-ax-value
SEMANTIC_SCHOLAR_API_KEY=fixture-s2-value
`

func registryFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func registryPolicy(t *testing.T) string {
	t.Helper()
	k := testkeys.New(t)
	k.P.RequireAlphaXiv, k.P.RequireOpenAlexKey = true, true
	k.P.RequireSemanticScholar, k.P.RequireCrossref = true, true
	k.P.AllowedRedTeamFamilies = []string{"google", "openai"}
	testkeys.Write(t, k.Config.PolicyPath, k.P)
	return k.Config.PolicyPath
}

func registryTransport(t *testing.T, calls *atomic.Int32, fail *atomic.Bool) http.RoundTripper {
	t.Helper()
	fixtures := map[string]string{
		"api.openalex.org": "openalex_works.json", "api.github.com": "github_code.json",
		"rss.arxiv.org": "arxiv_rss.xml", "export.arxiv.org": "arxiv_api.xml",
		"api.zbmath.org": "zbmath_recent.json", "www.mathnet.ru": "mathnet_ru.html",
		"optimization-online.org": "optimization_online.json", "api2.openreview.net": "openreview_v2.json",
		"api.archives-ouvertes.fr": "hal_api.json", "api.stackexchange.com": "mathoverflow_api.json",
		"zenodo.org": "zenodo_api.json", "loogle.lean-lang.org": "loogle_mathlib4.json",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		file := fixtures[r.Host]
		switch r.Host {
		case "api.openalex.org":
			if r.URL.Path != "/works" {
				file = "openalex_resolve.json"
			}
		case "api.crossref.org":
			fmt.Fprint(w, `{"message":{"total-results":0,"items":[]}}`)
			return
		case "api.semanticscholar.org":
			if r.Header.Get("x-api-key") != "fixture-override-value" {
				t.Error("single key file did not override dotenv")
			}
			if fail.Load() {
				w.WriteHeader(429)
				fmt.Fprint(w, r.Header.Get("x-api-key"))
				return
			}
			fmt.Fprint(w, `{"total":0,"data":[]}`)
			return
		case "api.alphaxiv.org":
			var req struct {
				Method string `json:"method"`
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil {
				t.Error("bad MCP request")
			}
			if req.Method == "notifications/initialized" {
				w.WriteHeader(202)
				return
			}
			file = map[string]string{"initialize": "alphaxiv_init.json", "tools/list": "alphaxiv_list.json", "tools/call": "alphaxiv_mcp.json"}[req.Method]
		case "raw.githubusercontent.com":
			fmt.Fprint(w, "- number: 36\n  status: { state: open }\n")
			return
		case "www.mathnet.ru":
			w.Header().Set("Content-Type", "text/html")
		case "optimization-online.org":
			w.Header().Set("X-WP-TotalPages", "1")
		}
		raw, err := os.ReadFile(filepath.Join("../novelty/testdata/fixtures", file))
		if err != nil {
			t.Error("unexpected provider request", r.Host)
		}
		fmt.Fprint(w, strings.ReplaceAll(string(raw), "DATE", time.Now().UTC().Format(time.RFC1123Z)))
	}))
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	return rtFunc(func(req *http.Request) (*http.Response, error) {
		r := req.Clone(req.Context())
		r.Host, r.URL.Scheme, r.URL.Host = req.URL.Host, u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(r)
	})
}

func TestNoveltyDoctorCLI(t *testing.T) {
	if !strings.Contains(UsageText(), "novelty-doctor") {
		t.Fatal("missing doctor command in help")
	}
	var calls atomic.Int32
	var fail atomic.Bool
	transport := registryTransport(t, &calls, &fail)
	creds, policy := registryFile(t, registryEnv), registryPolicy(t)
	base := []string{"novelty-doctor", "--credentials-env", creds, "--s2-key-file", registryFile(t, "fixture-override-value\n"), "--json"}
	check := func(want string, code int, flags ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		got, err := RunResult(t.Context(), append(base, flags...), &stdout, &stderr, transport)
		if err != nil || got != code || strings.Contains(stdout.String()+stderr.String(), "fixture-") {
			t.Fatalf("%s: exit %d, error or unsafe output", want, got)
		}
		var r novelty.DoctorReport
		if json.Unmarshal(stdout.Bytes(), &r) != nil || r.SchemaVersion != "ar.doctor.v1" || r.Verdict != want {
			t.Fatalf("got %q, want %q", r.Verdict, want)
		}
		if want == "READY" && (len(r.Sources) != 19 || !r.PolicyOK) {
			t.Fatal("incomplete health report")
		}
	}
	check("BLOCKED", 2)
	check("BLOCKED", 2, "--clearance-policy", creds, "--offline")
	check("BLOCKED", 2, "--clearance-policy", policy, "--domain", "unknown")
	check("OFFLINE_CONFIG_ONLY", 0, "--clearance-policy", policy, "--offline")
	if calls.Load() != 0 {
		t.Fatal("network used in offline or blocked mode")
	}
	check("READY", 0, "--clearance-policy", policy, "--domain", "all")
	fail.Store(true)
	check("DEGRADED", 2, "--clearance-policy", policy)
	if err := os.Chmod(creds, 0644); err != nil {
		t.Fatal(err)
	}
	check("OFFLINE_CONFIG_ONLY", 2, "--clearance-policy", policy, "--offline")
}

func TestDoctorCompactOutputAndInvalidArguments(t *testing.T) {
	var calls atomic.Int32
	var fail atomic.Bool
	transport := registryTransport(t, &calls, &fail)
	args := []string{"novelty-doctor", "--offline", "--clearance-policy", registryPolicy(t),
		"--openalex-key-file", registryFile(t, "fixture-oa-value"), "--github-token-file", registryFile(t, "fixture-gh-value"),
		"--s2-key-file", registryFile(t, "fixture-s2-value"), "--alphaxiv-token-file", registryFile(t, "fixture-ax-value")}
	var out, stderr bytes.Buffer
	code, err := RunResult(t.Context(), args, &out, &stderr, transport)
	var report novelty.DoctorReport
	if code != 0 || err != nil || json.Unmarshal(out.Bytes(), &report) != nil || report.Verdict != "OFFLINE_CONFIG_ONLY" || bytes.Count(out.Bytes(), []byte("\n")) != 1 || bytes.Contains(out.Bytes(), []byte("fixture-")) {
		t.Fatal("compact offline response or single-file credentials rejected", code, err)
	}
	for _, extra := range [][]string{{"unexpected"}, {"--domain", "--json"}, {"--credentials-env=--offline"}} {
		out.Reset()
		code, err := RunResult(t.Context(), append(args, extra...), &out, &stderr, transport)
		if code != 2 || err == nil || out.Len() != 0 {
			t.Error("invalid arguments accepted", extra)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected network access")
	}
}

func TestCredentialFlagsScreenAndLoop(t *testing.T) {
	creds := registryFile(t, registryEnv)
	var calls atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	transport := registryTransport(t, &calls, &fail)
	var out, stderr bytes.Buffer
	db := filepath.Join(t.TempDir(), "ledger.db")
	args := []string{"novelty-check", "--db", db, "--domain", "general-math", "--public-search-terms", "math topic", "--clearance-policy", registryPolicy(t), "--credentials-env", creds, "--s2-key-file", registryFile(t, "fixture-override-value"), "sample-id"}
	code, err := RunResult(t.Context(), args, &out, &stderr, transport)
	if err != nil || code != 2 || !strings.Contains(out.String(), "semantic_scholar HTTP 429") || strings.Contains(out.String()+stderr.String(), "fixture-") {
		t.Fatalf("unsafe or unexpected novelty-check response, code %d", code)
	}
	raw, err := os.ReadFile(db)
	if err != nil || bytes.Contains(raw, []byte("fixture-")) {
		t.Fatal("missing ledger or exposed registry credential")
	}
	args = []string{"loop", "--track", "track1", "--dry-run", "--telemetry-db", filepath.Join(t.TempDir(), "loop.db"), "--credentials-env", creds}
	if code := Run(t.Context(), args, &out, &stderr); code != 0 {
		t.Fatal("valid loop configuration rejected", code)
	}
	if err := os.Chmod(creds, 0644); err != nil {
		t.Fatal(err)
	}
	if code := Run(t.Context(), args, &out, &stderr); code != 2 || strings.Contains(out.String()+stderr.String(), "fixture-") {
		t.Fatal("unsafe credentials accepted or leaked by loop")
	}
}
