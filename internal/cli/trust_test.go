package cli

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/tracks"
)

func trustArgs(dir, templates string) []string {
	return []string{"trust-init", "--dir", dir, "--templates-dir", templates,
		"--hc-space-bin", "/bin/false", "--hc-bin", "/bin/false", "--bwrap-bin", "/bin/false"}
}

func runTrust(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if got := Run(t.Context(), args, &out, &out); got != want {
		t.Fatalf("trust-init exit %d, want %d: %s", got, want, out.String())
	}
	return out.String()
}

func trustMode(t *testing.T, name string, want os.FileMode) {
	t.Helper()
	st, err := os.Lstat(name)
	if err != nil || st.Mode() != want {
		t.Fatalf("%s: expected mode %v, stat %v (%v)", name, want, st, err)
	}
}

func trustRead(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkTrust(t *testing.T, dir, output string) map[string]string {
	t.Helper()
	for _, rel := range []string{".", "keys", "runners"} {
		trustMode(t, filepath.Join(dir, rel), os.ModeDir|0700)
	}
	path := filepath.Join(dir, "clearance-policy.json")
	trustMode(t, path, 0600)
	p, err := novelty.LoadPolicy(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.SchemaVersion != 2 || !p.RequireAlphaXiv || !p.RequireCrossref || !p.RequireSemanticScholar ||
		!p.RequireOpenAlexKey || !p.AllowPrivate || !slices.Equal(p.AllowedRedTeamFamilies, []string{"google", "openai"}) {
		t.Fatal("not the production policy")
	}
	for model, family := range map[string]string{"gemini-4-neon": "google", "gpt-6.3-astra": "openai",
		"gpt-6.3-astra-persistent": "openai", "claude-opus-5-5-high": "anthropic"} {
		if p.ModelToFamily(model) != family {
			t.Fatalf("missing %s binding", model)
		}
	}
	keys := map[string]string{}
	files, err := os.ReadDir(filepath.Join(dir, "keys"))
	if err != nil || len(files) != 5 {
		t.Fatal("expected exactly five signing keys")
	}
	for name, pub := range map[string][]byte{"owner": p.OwnerPub, "sweep": p.SweepPub,
		"redteam-google": p.RedTeamPubs["google"], "redteam-openai": p.RedTeamPubs["openai"],
		"redteam-anthropic": p.RedTeamPubs["anthropic"]} {
		file := filepath.Join(dir, "keys", name+".ed25519")
		trustMode(t, file, 0600)
		keys[name] = strings.TrimSpace(trustRead(t, file))
		key, err := base64.StdEncoding.Strict().DecodeString(keys[name])
		if err != nil || len(key) != ed25519.PrivateKeySize || !bytes.Equal(ed25519.NewKeyFromSeed(key[:32]), key) ||
			!bytes.Equal(key[32:], pub) || strings.Contains(output+trustRead(t, path), keys[name]) {
			t.Fatalf("bad or disclosed %s key", name)
		}
	}
	return keys
}

func TestTrustInitPolicyPreservationAndRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "trust")
	templates := filepath.Join(t.TempDir(), "templates")
	args := trustArgs(dir, templates)
	keys := checkTrust(t, dir, runTrust(t, 0, args...))
	pi := filepath.Join(templates, "pi-neon-ro.md")
	trustMode(t, pi, 0600)
	text := trustRead(t, pi)
	if !strings.Contains(text, "command: /usr/local/bin/pi --provider google-ai-ultra --model gemini-4-neon --thinking xhigh --tools read,grep,find,ls") ||
		strings.Contains(text, "bash") || strings.Contains(text, "write") || strings.Contains(text, "edit") {
		t.Fatal("unsafe or missing pi-neon-ro template")
	}
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "runners", "ar-redteam-runner.py")
	trustMode(t, copyPath, 0600)
	if trustRead(t, copyPath) != trustRead(t, filepath.Join(repo, "scripts/ar-redteam-runner.py")) {
		t.Fatal("runner snapshot differs from installation source")
	}
	for family, template := range map[string]string{"google": "pi-neon-ro", "openai": "codex-astra-ro", "anthropic": "devin-opus-ro"} {
		path := filepath.Join(dir, "runners", "redteam-"+family)
		trustMode(t, path, 0700)
		shim := trustRead(t, path)
		if !strings.HasPrefix(shim, "#!/bin/sh\nexec python3 -I -B '"+copyPath+"' ") ||
			!strings.Contains(shim, template) || strings.Contains(shim, repo+"/scripts/") {
			t.Fatalf("unisolated %s route", family)
		}
	}
	if err := os.Remove(pi); err != nil {
		t.Fatal(err)
	}
	preserved := checkTrust(t, dir, runTrust(t, 0, args...))
	trustMode(t, pi, 0600)
	for role, key := range keys {
		if key != preserved[role] {
			t.Fatal("reinstall unexpectedly rotated", role)
		}
	}
	if err := os.Remove(filepath.Join(dir, "keys", "owner.ed25519")); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, args...)
	if strings.TrimSpace(trustRead(t, filepath.Join(dir, "keys", "sweep.ed25519"))) != keys["sweep"] {
		t.Fatal("partial install changed remaining keys")
	}
	rotated := checkTrust(t, dir, runTrust(t, 0, append(args, "--force")...))
	for role, key := range keys {
		if key == rotated[role] {
			t.Fatal("--force did not rotate", role)
		}
	}
}

func TestTrustInitRejectsLocalSymlinkAndUnsafeMaterial(t *testing.T) {
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	templates := filepath.Join(t.TempDir(), "templates")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", ".", repo, filepath.Join(repo, "new-trust"), link, filepath.Join(link, "new-trust")} {
		runTrust(t, 2, trustArgs(path, templates)...)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	args := trustArgs(dir, templates)
	runTrust(t, 2, append(args, "--hc-bin", "hc")...)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "keys")); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, append(args, "--force")...)
	dir = filepath.Join(t.TempDir(), "trust")
	args = trustArgs(dir, templates)
	runTrust(t, 0, args...)
	owner := filepath.Join(dir, "keys", "owner.ed25519")
	if err := os.Chmod(owner, 0644); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, args...)
	if err := os.Chmod(owner, 0600); err != nil {
		t.Fatal(err)
	}
	sweep := trustRead(t, filepath.Join(dir, "keys", "sweep.ed25519"))
	if err := os.WriteFile(owner, []byte(sweep), 0600); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, args...)
	if err := os.Remove(filepath.Join(dir, "clearance-policy.json")); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, args...)
}

func TestTrustInitDirectoryBoundaries(t *testing.T) {
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	link := filepath.Join(parent, "alias")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	dir, templates := filepath.Join(parent, "trust"), t.TempDir()
	for _, mode := range []os.FileMode{0755, 0777} {
		unsafe := t.TempDir()
		if err := os.Chmod(unsafe, mode); err != nil {
			t.Fatal(err)
		}
		runTrust(t, 2, trustArgs(unsafe, templates)...)
	}
	if err := os.Chmod(templates, 0777); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{templates, repo, filepath.Join(repo, "templates"), link, filepath.Join(link, "templates")} {
		runTrust(t, 2, trustArgs(dir, path)...)
	}
	if err := os.Chmod(templates, 0775); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 0, trustArgs(dir, templates)...)
	// A relative symlink to another directory inside the root must also fail.
	if err := os.Rename(filepath.Join(dir, "runners"), filepath.Join(dir, "real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "runners")); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 2, trustArgs(dir, templates)...)
}

func TestTrustInitRejectsAliasedPrivateFiles(t *testing.T) {
	for _, tc := range []struct{ path, damage string }{
		{"keys/owner.ed25519", "hardlink"}, {"clearance-policy.json", "hardlink"},
		{"clearance-policy.json", "mode"}, {"clearance-policy.json", "symlink"},
	} {
		t.Run(tc.path+"/"+tc.damage, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "trust")
			args := trustArgs(dir, filepath.Join(t.TempDir(), "templates"))
			runTrust(t, 0, args...)
			path := filepath.Join(dir, tc.path)
			var err error
			switch tc.damage {
			case "hardlink":
				err = os.Link(path, path+".alias")
			case "mode":
				err = os.Chmod(path, 0644)
			case "symlink":
				if err = os.Rename(path, path+".real"); err == nil {
					err = os.Symlink(filepath.Base(path)+".real", path)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			runTrust(t, 2, args...)
		})
	}
}

func TestReadRunnerRejectsUnsafeSource(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, "scripts"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(repo, "scripts", runnerFile)
	if err := os.Symlink("/bin/true", name); err != nil {
		t.Fatal(err)
	}
	if _, err := readRunner(repo); err == nil {
		t.Fatal("accepted symlinked script")
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRunner(repo); err == nil {
		t.Fatal("accepted oversized script")
	}
}

func fixtureRunner(t *testing.T, home string) string {
	t.Helper()
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	// Use a disposable checkout and a synthetic passwd home. The integration
	// test must neither mutate the checkout nor consult the owner's OAuth file.
	data := fmt.Sprintf("import pwd, types\npwd.getpwuid = lambda uid: types.SimpleNamespace(pw_dir=%q)\n", home)
	data += trustRead(t, filepath.Join(repo, "scripts", runnerFile))
	fixture := t.TempDir()
	for rel, content := range map[string]string{"scripts/" + runnerFile: data, "research/v6/do_not_duplicate_2026_12.json": "{}"} {
		path := filepath.Join(fixture, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(fixture)
	return filepath.Join(fixture, "scripts", runnerFile)
}

func TestTrustInitRunnerWithScrubbedEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	source := fixtureRunner(t, home)
	dir := filepath.Join(home, "owner's trust $HOME")
	bin := filepath.Join(home, "mock core")
	const core = `#!/usr/bin/python3 -B
import json, os, pathlib, re, sys
nonce = pathlib.Path(os.environ['HOME']) / 'nonce'
cmd = sys.argv[1]
if cmd == 'keep':
    print('{"keep":false}')
elif cmd == 'wait':
    print('{"ended":true,"status":"idle","reason":"status"}')
elif cmd == 'send':
    nonce.write_text(re.search(r'nonce=([a-f0-9]{32})', sys.argv[-1]).group(1))
    print('{"started":true,"wait":{"ended":true,"status":"done","reason":"status"}}')
elif cmd == 'read':
    payload = '{"verdict":"INCONCLUSIVE","summary":"checked","killed_by_urls":[]}'
    print(json.dumps(dict(complete=True, text=f'BEGIN-{nonce.read_text()}\n{payload}\nEND-{nonce.read_text()}')))
elif cmd not in ('Autoresearcher', 'kill', 'rm'):
    sys.exit(1)
`
	if err := os.WriteFile(bin, []byte(core), 0700); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 0, "trust-init", "--dir", dir, "--hc-space-bin", bin, "--hc-bin", bin, "--bwrap-bin", "/bin/false")
	trustMode(t, filepath.Join(home, ".config/herdr-core/templates/pi-neon-ro.md"), 0600)
	runners := filepath.Join(dir, "runners")
	// Neither a changed/missing source nor a sibling stdlib shadow may affect
	// the installed shim. Run it under the real Go transport environment.
	for _, file := range []string{source, filepath.Join(runners, "json.py")} {
		if err := os.WriteFile(file, []byte("raise SystemExit(99)\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runInstalledShim(t, runners)
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	runInstalledShim(t, runners)
}

func runInstalledShim(t *testing.T, runners string) {
	t.Helper()
	input := []byte(`{"public_search_terms":["selection"],"evidence":[]}`)
	out, err := novelty.RunCommand(t.Context(), runners, filepath.Join(runners, "redteam-google"), nil, input, nil)
	var result struct {
		Model   string   `json:"served_model"`
		Verdict string   `json:"verdict"`
		Summary string   `json:"summary"`
		URLs    []string `json:"killed_by_urls"`
	}
	if err != nil || novelty.Decode(out, &result) != nil || result.Model != "gemini-4-neon" || result.Verdict != "INCONCLUSIVE" {
		t.Fatalf("shim failed under novelty.RunCommand: %v", err)
	}
}
