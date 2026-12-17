package cli

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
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
	for family, template := range map[string]string{"google": "pi-neon-ro", "openai": "codex-astra-ro", "anthropic": "devin-opus-ro"} {
		path := filepath.Join(dir, "runners", "redteam-"+family)
		trustMode(t, path, 0700)
		shim := trustRead(t, path)
		if !strings.Contains(shim, template) || !strings.Contains(shim, dir) || !strings.Contains(shim, "scripts/ar-redteam-runner.py") {
			t.Fatalf("missing %s route", family)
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

func TestTrustInitRunnerWithScrubbedEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "owner's trust $HOME")
	bin := filepath.Join(home, "mock core")
	const core = `#!/bin/sh
set -eu
test -n "$HOME"
case "$1" in
  Autoresearcher) test "$2" = --bg ;;
  wait) echo '{"ended":true,"status":"idle","reason":"status"}' ;;
  send) echo '{"started":true,"wait":{"ended":true,"status":"done","reason":"status"}}' ;;
  read) nonce=${4#ar-l3-}; echo "BEGIN-$nonce"; echo '{"verdict":"INCONCLUSIVE","summary":"checked","killed_by_urls":[]}'; echo "END-$nonce" ;;
  keep|kill) exit 0 ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(bin, []byte(core), 0700); err != nil {
		t.Fatal(err)
	}
	runTrust(t, 0, "trust-init", "--dir", dir, "--hc-space-bin", bin, "--hc-bin", bin, "--bwrap-bin", "/bin/false")
	trustMode(t, filepath.Join(home, ".config/herdr-core/templates/pi-neon-ro.md"), 0600)
	runners := filepath.Join(dir, "runners")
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
