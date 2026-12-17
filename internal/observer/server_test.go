package observer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"autoresearcher/internal/v6/verifier"
)

func save(t *testing.T, root, rel, content string) string {
	t.Helper()
	file := filepath.Join(root, rel)
	must(t, os.MkdirAll(filepath.Dir(file), 0700))
	must(t, os.WriteFile(file, []byte(content), 0600))
	return file
}

const fixtureHTML = `<!doctype html><button onclick="this.textContent='worked'">node</button>`

func fixtureAR(t *testing.T, dir string) string {
	t.Helper()
	challenge := "namespace Challenge\ndef v6_pos_target : Prop := True\nend Challenge\n"
	solution := "namespace Solution.Main\nlemma helper : True := by trivial\ntheorem v6_pos_target : Challenge.v6_pos_target := by exact helper\nend Solution.Main\n"
	save(t, dir, "controls/demo/Challenge.lean", challenge)
	save(t, dir, "controls/demo/Solution/Main.lean", solution)
	r := verifier.Receipt{SchemaVersion: "ar-v6.audit.v1", Status: "verified", TargetDecl: "v6_pos_target",
		ChallengePath: "controls/demo/Challenge.lean", ChallengeSHA256: digest([]byte(challenge)), LeanVersion: "Lean 4",
		ResolvedGoalDecl: "Challenge.v6_pos_target", ResolvedProofDecl: "Solution.Main.v6_pos_target",
		Axioms: []string{}, ComparatorPass: true, LeancheckerPass: true, SandboxEnforced: true, SandboxBackend: "bwrap-unshare-net",
		SolutionFiles: []verifier.FileDigest{{Path: "Solution/Main.lean", SHA256: digest([]byte(solution)), LOC: 4}}}
	b, err := json.Marshal(r)
	must(t, err)
	save(t, dir, "out/a/b/audit-receipt.json", string(b))
	save(t, dir, "out/a/b/explorer.html", fixtureHTML)
	return r.ChallengeSHA256
}

func fixtureCatalog(t *testing.T) (*Catalog, string, string) {
	t.Helper()
	ar, papers := privateDir(t), privateDir(t)
	fixtureAR(t, ar)
	data := "namespace Challenge\ndef my_prop : Prop := True\nend Challenge\n"
	save(t, papers, "2026-demo/lean/Bundle/Challenge.lean", data)
	save(t, papers, "2026-demo/lean/specs.sha256", digest([]byte(data))+"  Bundle/Challenge.lean\n")
	save(t, papers, "2026-demo/explorer/index.html", fixtureHTML)
	save(t, papers, "REFEREE_AUDIT_winter.md", "| `2026-demo` | NEEDS_MAJOR_REVISION | APPROVED_FOR_ARCHIVE |\n")
	c, err := OpenCatalog(ar, papers, "")
	must(t, err)
	defer c.Close()
	if len(c.List()) != 2 {
		t.Fatal(c.List())
	}
	if _, _, err := c.HTML(c.List()[0].ID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("served unindexed HTML")
	}
	name := filepath.Join(privateDir(t), "explorers-manifest.json")
	n, err := c.Index(name)
	must(t, err)
	if n != 2 {
		t.Fatalf("%d indexed, want 2", n)
	}
	if _, err := c.Index(name); err == nil {
		t.Fatal("rewrote existing trusted manifest")
	}
	indexed, err := OpenCatalog(ar, papers, name)
	must(t, err)
	t.Cleanup(indexed.Close)
	return indexed, ar, papers
}

func fixtureServer(t *testing.T, c *Catalog) *Server {
	auth, err := NewAuth("test-owner", save(t, privateDir(t), "secret", "test-token\n"))
	must(t, err)
	s := NewServer(auth, fstest.MapFS{"index.html": {Data: []byte("observer")}}, c, NewHerdr(privateDir(t)))
	must(t, s.stream.publish(Snapshot{DBs: []Reading{}, Events: []Event{}, Archives: []Archive{}}))
	return s
}

func request(t *testing.T, s *Server, p string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", p, nil)
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestRealTransportAuth(t *testing.T) {
	s := fixtureServer(t, nil)
	for _, network := range []string{"unix", "tcp"} {
		t.Run(network, func(t *testing.T) {
			addr := "127.0.0.1:0"
			if network == "unix" {
				addr = filepath.Join(privateDir(t), "test.sock")
			}
			l, err := net.Listen(network, addr)
			must(t, err)
			server := s.HTTP(t.Context())
			go server.Serve(l)
			defer server.Close()
			client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, l.Addr().String())
			}}, Timeout: 2 * time.Second}
			defer client.CloseIdleConnections()
			for _, tc := range []struct {
				login, auth string
				pass        bool
			}{
				{"", "", false}, {"spoof", "", false}, {"test-owner", "", network == "unix"}, {"TEST-OWNER", "", false},
				{"", "Bearer wrong", false}, {"", "Bearer test-token", true}, {"spoof", "Bearer test-token", true},
				{"test-owner\ntest-owner", "", false}, {"", "Bearer test-token\nBearer test-token", false},
			} {
				req, err := http.NewRequest("GET", "http://observer/api/snapshot", nil)
				must(t, err)
				req.Header.Set("X-Forwarded-For", "127.0.0.1")
				req.Header.Set("Origin", "https://other.invalid")
				if tc.login != "" {
					req.Header["Tailscale-User-Login"] = strings.Split(tc.login, "\n")
				}
				if tc.auth != "" {
					req.Header["Authorization"] = strings.Split(tc.auth, "\n")
				}
				resp, err := client.Do(req)
				must(t, err)
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				want := 403
				if tc.pass {
					want = 200
				}
				if resp.StatusCode != want || resp.Header.Get("Access-Control-Allow-Origin") != "" {
					t.Errorf("%s, %q: got %d want %d", network, tc.login, resp.StatusCode, want)
				}
			}
		})
	}
}

func TestFailClosedConfiguration(t *testing.T) {
	if _, err := NewAuth("", ""); err == nil {
		t.Fatal("missing auth accepted")
	}
	dir := privateDir(t)
	name := save(t, dir, "token", "value")
	link := filepath.Join(dir, "symlink")
	must(t, os.Symlink(name, link))
	if _, err := NewAuth("owner", link); err == nil {
		t.Fatal("token symlink accepted")
	}
	must(t, os.Chmod(name, 0640))
	if _, err := NewAuth("owner", name); err == nil {
		t.Fatal("insecure token permissions accepted")
	}
	for _, content := range []string{"", "\n", "one\ntwo", " has spaces "} {
		if _, err := NewAuth("", save(t, dir, "invalid", content)); err == nil {
			t.Error("invalid token accepted")
		}
	}
	s := fixtureServer(t, nil)
	for _, method := range []string{"POST", "DELETE", "PUT", "OPTIONS", "PATCH"} {
		req := httptest.NewRequest(method, "/api/herdr/t1/kill", nil)
		req.Header.Set("Authorization", "Bearer test-token")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 405 {
			t.Error("write method accepted", method)
		}
	}
}

func TestDualArchiveCSPIntegrityAndTraversal(t *testing.T) {
	c, ar, papers := fixtureCatalog(t)
	s := fixtureServer(t, c)
	list := c.List()
	if list[0].Title != "v6_pos_target" || list[1].Status != "hash_checked" || list[1].Referee != "APPROVED_FOR_ARCHIVE" || list[1].Challenges != 1 {
		t.Fatal(list)
	}
	for _, a := range list {
		res := request(t, s, "/explorers/"+a.ID+"/index.html")
		const wantCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'; frame-ancestors 'self'"
		if res.Code != 200 || res.Body.String() != fixtureHTML || res.Header().Get("Content-Security-Policy") != wantCSP || res.Header().Get("X-Explorer-SHA256") != digest([]byte(fixtureHTML)) {
			t.Fatal("HTML CSP / hash", res.Result())
		}
		m := request(t, s, "/api/archives/"+a.ID+"/manifest")
		if m.Code != 200 || !strings.Contains(m.Body.String(), digest([]byte(fixtureHTML))) || strings.Contains(m.Body.String(), "rel_path") {
			t.Fatal(m.Body)
		}
		if g := request(t, s, "/api/archives/"+a.ID+"/graph"); g.Code != 200 || !strings.Contains(g.Body.String(), "Challenge.") {
			t.Fatal(g.Body)
		}
	}
	for _, p := range []string{"/assets/", "/out/a/b/explorer.html", "/explorers/", "/explorers/../index.html", "/explorers/%2e%2e/index.html", "/explorers/%252e%252e/index.html", "/api/archives/a%2fb/graph", "/api/snapshot?db=/tmp/not-allowed", "/api/archives/" + list[0].ID + "/graph?path=other.lean", "/api/snapshot?token=bad", "//assets/index.html", "/api/herdr/-exec/tail"} {
		if w := request(t, s, p); w.Code < 400 {
			t.Error("traversal or listing accepted", p)
		}
	}
	save(t, ar, "out/a/b/explorer.html", "tampered")
	if w := request(t, s, "/explorers/"+list[0].ID+"/index.html"); w.Code != 409 || strings.Contains(w.Body.String(), "tampered") {
		t.Fatal("digest drift served")
	}
	// Servetime containment must hold even if an attacker has a matching digest.
	file := filepath.Join(papers, list[1].HTML)
	must(t, os.Rename(file, file+".old"))
	must(t, os.Symlink(save(t, privateDir(t), "outside", fixtureHTML), file))
	if w := request(t, s, "/explorers/"+list[1].ID+"/index.html"); w.Code != 409 {
		t.Fatal("symlink escape")
	}
	save(t, papers, "2026-demo/lean/Bundle/Challenge.lean", "modified")
	if w := request(t, s, "/api/archives/"+list[1].ID+"/graph"); w.Code != 409 {
		t.Fatal("modified source served")
	}
	must(t, c.Refresh())
	if c.List()[1].Status != "hash_mismatch" || c.List()[1].HasExplorer {
		t.Fatal("invalid package promoted")
	}
}

func TestInvalidManifestAndReceipt(t *testing.T) {
	dir := privateDir(t)
	fixtureAR(t, dir)
	manifest := filepath.Join(privateDir(t), "manifest")
	for _, path := range []string{"../explorer.html", "out/../explorer.html", "out/x/file.html", "out/%2e%2e/explorer.html", "/out/explorer.html"} {
		b, err := json.Marshal([]ManifestEntry{{ID: "finished_1", Path: path, SHA: strings.Repeat("0", 64), Root: "ar"}})
		must(t, err)
		must(t, os.WriteFile(manifest, b, 0600))
		if c, err := OpenCatalog(dir, "", manifest); err == nil {
			c.Close()
			t.Error("invalid manifest accepted", path)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "out/a/b/audit-receipt.json"))
	must(t, err)
	for _, change := range [][2]string{{"controls/demo", "../demo"}, {`"sorry_count":0`, `"sorry_count":1`}, {`"leanchecker_pass":true`, `"leanchecker_pass":false`}, {`"axioms":[]`, `"axioms":["sorryAx"]`}} {
		save(t, dir, "out/a/b/audit-receipt.json", strings.ReplaceAll(string(data), change[0], change[1]))
		c, err := OpenCatalog(dir, "", "")
		must(t, err)
		if len(c.List()) != 0 {
			t.Error("invalid receipt promoted", change)
		}
		c.Close()
	}
}

func TestHerdrOwnershipAndFreshness(t *testing.T) {
	home := privateDir(t)
	cwd := filepath.Join(home, "worktrees/ar-example/src")
	other := filepath.Join(home, "projects/autoresearcher-elsewhere")
	must(t, os.MkdirAll(cwd, 0700))
	must(t, os.MkdirAll(other, 0700))
	escape := filepath.Join(cwd, "escape")
	must(t, os.Symlink(other, escape))
	h := NewHerdr(home)
	valid := cwd
	var commands [][]string
	h.run = func(_ context.Context, args ...string) ([]byte, error) {
		commands = append(commands, args)
		if args[0] == "read" {
			return []byte(`{"text":"safe text\nBearer private_example"}`), nil
		}
		return []byte(fmt.Sprintf(`{"terminals":[{"address":"t1","cwd":%q,"state":"live"},{"address":"t2","cwd":%q},{"address":"t3","cwd":%q},{"address":"-sh","cwd":%q}]}`, valid, other, escape, cwd)), nil
	}
	s := fixtureServer(t, nil)
	s.herdr = h
	if list, ok := h.List(t.Context()); !ok || len(list) != 1 || list[0].Address != "t1" {
		t.Fatal(list, ok)
	}
	if w := request(t, s, "/api/herdr/t1/tail"); w.Code != 200 || !strings.Contains(w.Body.String(), "safe text") || strings.Contains(w.Body.String(), "private_example") {
		t.Fatal(w.Body)
	}
	if !reflect.DeepEqual(commands, [][]string{{"ls", "--json"}, {"ls", "--json"}, {"read", "t1", "--lines", "200", "--json"}}) {
		t.Fatal(commands)
	}
	valid = other
	for _, addr := range []string{"t1", "t2", "t3", "t4", "-sh"} {
		if res := request(t, s, "/api/herdr/"+addr+"/tail"); res.Code != 403 {
			t.Error("untrusted terminal read", addr)
		}
	}
	for _, cmd := range commands[3:] {
		if cmd[0] == "read" {
			t.Fatal("stale address reused")
		}
	}
	valid = cwd
	now := time.Now()
	h.now = func() time.Time { now = now.Add(10 * time.Second); return now }
	if _, ok := h.List(t.Context()); ok {
		t.Fatal("stale list accepted")
	}
	if res := request(t, s, "/api/herdr/t1/tail"); res.Code != 503 {
		t.Fatal("stale hc not closed")
	}
	h.run = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("offline") }
	if res := request(t, s, "/api/herdr/t1/tail"); res.Code != 503 {
		t.Fatal("missing hc not closed")
	}
	if strings.Contains(string(s.stream.snapshot()), "safe text") {
		t.Fatal("tail in SSE")
	}
}

func TestHerdrScopeAndDuplicateAddresses(t *testing.T) {
	h := NewHerdr(privateDir(t))
	papers := filepath.Join(h.home, "projects/formal-math-papers/lean")
	bare := filepath.Join(h.home, "worktrees/ar-")
	must(t, os.MkdirAll(papers, 0700))
	must(t, os.MkdirAll(bare, 0700))
	addr := "t3"
	h.run = func(context.Context, ...string) ([]byte, error) {
		return []byte(fmt.Sprintf(`{"terminals":[{"address":"t1","cwd":%q,"state":"live"},{"address":"t2","cwd":%q,"state":"exited"},{"address":%q,"cwd":%q,"state":"live"}]}`, papers, papers, addr, bare)), nil
	}
	if list, ok := h.List(t.Context()); !ok || len(list) != 1 || list[0] != (Terminal{"t1", "formal-math-papers"}) {
		t.Fatal(list, ok)
	}
	addr = "t1"
	if list, ok := h.List(t.Context()); ok || len(list) != 0 {
		t.Fatal("duplicate address not rejected")
	}
}

func TestRedactionAndCaps(t *testing.T) {
	// Construct synthetic key envelopes and userinfo only in the test.
	keyHeader := func(kind string) string { return "-----BEGIN " + kind + " PRIVATE KEY-----\n" }
	credentials := url.URL{Scheme: "https", User: url.UserPassword("user", "pass"), Host: "example.invalid"}
	raw := "\x1b[31mhello\x1b[0m\x00\b\u202e\nBearer token1 ghp_red gho_red AIza_red sk-live_red tskey-live_red\n" +
		keyHeader("OPENSSH") + "secret material\n-----END OPENSSH PRIVATE KEY-----\n" +
		"cat ~/.git-credentials secret\n" + credentials.String() + "\npassword=hidden\n" +
		"Bearer sec\x1b[0mret\n\x1b]0;terminal title\x07\n" + keyHeader("RSA") + "fragment"
	out := tailText(raw)
	if !strings.Contains(out, "hello") || !strings.Contains(out, "[redacted]") {
		t.Fatal(out)
	}
	for _, forbidden := range []string{"token1", "_red", "secret", "credentials", "user:pass", "hidden", "fragment", "terminal title", "\x00", "\x1b", "\u202e"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("redaction failed for %q", forbidden)
		}
	}
	out = tailText(strings.Repeat("row\n", 300))
	if len(strings.Split(out, "\n")) != 200 {
		t.Fatal("line limit")
	}
	out = tailText(strings.Repeat("αβγ", 5000) + "end")
	if len(out) > 16384 || !utf8.ValidString(out) || !strings.HasSuffix(out, "end") {
		t.Fatal("byte limit")
	}
}
