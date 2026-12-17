package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/tracks"
)

const policyFile = "clearance-policy.json"

const neonReadOnly = `---
name: pi-neon-ro
description: Interactive read-only Gemini 4 Neon reviewer
command: /usr/local/bin/pi --provider google-ai-ultra --model gemini-4-neon --thinking xhigh --tools read,grep,find,ls --no-mcp --no-extensions --no-session --no-context-files --no-skills --no-approve
---
You are an independent read-only reviewer. Inspect only the assigned evidence. Do not delegate.
`

var reviewRoutes = [...]struct{ family, template, model string }{
	{"google", "pi-neon-ro", "gemini-4-neon"},
	{"openai", "codex-astra-ro", "gpt-6.3-astra"},
	{"anthropic", "devin-opus-ro", "claude-opus-5-5-high"},
}

type trustConfig struct {
	dir, templates, space, hc, bwrap, script string
	force                                    bool
}

func cmdTrustInit(_ context.Context, args []string, cfg runConfig) (int, error) {
	var c trustConfig
	fs := flag.NewFlagSet("trust-init", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	fs.StringVar(&c.dir, "dir", "", "external trust root (required)")
	fs.StringVar(&c.templates, "templates-dir", "", "Herdr templates (default ~/.config/herdr-core/templates)")
	fs.StringVar(&c.space, "hc-space-bin", "", "absolute hc-space path")
	fs.StringVar(&c.hc, "hc-bin", "", "absolute hc path")
	fs.StringVar(&c.bwrap, "bwrap-bin", "", "absolute bwrap path")
	fs.BoolVar(&c.force, "force", false, "rotate all five signing keys and replace the policy")
	if err := validateFlagArgs(fs, args); err != nil {
		return 2, err
	}
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 || c.dir == "" {
		return 2, errors.New("trust-init requires --dir and no positional arguments")
	}
	if err := c.resolve(); err != nil {
		return 2, err
	}
	if err := c.install(); err != nil {
		return 2, err
	}
	fmt.Fprintln(cfg.stdout, "Initialized external trust policy and review runners")
	return 0, nil
}

func (c *trustConfig) resolve() error {
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		return err
	}
	repo, err = filepath.EvalSymlinks(repo)
	if err != nil {
		return err
	}
	c.script = filepath.Join(repo, "scripts", "ar-redteam-runner.py")
	if st, err := os.Lstat(c.script); err != nil || !st.Mode().IsRegular() {
		return errors.New("missing repository review runner")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if c.templates == "" {
		c.templates = filepath.Join(home, ".config", "herdr-core", "templates")
	}
	for _, path := range []*string{&c.dir, &c.templates} {
		*path, err = filepath.Abs(*path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(repo, *path)
		if err != nil || filepath.IsLocal(rel) {
			return errors.New("trust directories must be outside the workspace")
		}
	}
	for name, bin := range map[string]*string{"hc-space": &c.space, "hc": &c.hc, "bwrap": &c.bwrap} {
		if *bin == "" {
			*bin, err = exec.LookPath(name)
			if err != nil {
				*bin = filepath.Join(home, ".local", "bin", name)
			}
		}
		if _, err := exec.LookPath(*bin); err != nil || !filepath.IsAbs(*bin) {
			return fmt.Errorf("absolute executable --%s-bin required", name)
		}
	}
	return nil
}

// Check the existing prefix before creating anything: a symlink followed by a
// missing suffix must not make MkdirAll create a trust tree in the checkout.
func trustDirectory(path string, private bool) (*os.Root, error) {
	prefix := path
	for {
		if _, err := os.Lstat(prefix); !errors.Is(err, os.ErrNotExist) {
			break
		}
		prefix = filepath.Dir(prefix)
	}
	if real, err := filepath.EvalSymlinks(prefix); err != nil || real != prefix {
		return nil, errors.New("unsafe trust directory path")
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	d, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	st, err := d.Stat(".")
	real, resolveErr := filepath.EvalSymlinks(path)
	if err != nil || resolveErr != nil || real != path || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) ||
		private && st.Mode() != os.ModeDir|0700 {
		d.Close()
		return nil, errors.New("unsafe trust directory (expected owner and mode 0700)")
	}
	return d, nil
}

func (c trustConfig) install() error {
	d, err := trustDirectory(c.dir, true)
	if err != nil {
		return err
	}
	defer d.Close()
	lock, err := d.Open(".")
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("cannot lock trust root")
	}
	keys, err := trustDirectory(filepath.Join(c.dir, "keys"), true)
	if err != nil {
		return err
	}
	defer keys.Close()
	runners, err := trustDirectory(filepath.Join(c.dir, "runners"), true)
	if err != nil {
		return err
	}
	defer runners.Close()
	templates, err := trustDirectory(c.templates, false)
	if err != nil {
		return err
	}
	defer templates.Close()
	if err := installPolicy(d, keys, c.force); err != nil {
		return err
	}
	if err := installFile(templates, "pi-neon-ro.md", []byte(neonReadOnly), 0600); err != nil {
		return err
	}
	for _, route := range reviewRoutes {
		args := []string{c.script, "--trust-dir", c.dir, "--templates-dir", c.templates,
			"--hc-space-bin", c.space, "--hc-bin", c.hc, "--bwrap-bin", c.bwrap,
			"--family", route.family, "--template", route.template, "--model", route.model}
		for i, arg := range args {
			args[i] = "'" + strings.ReplaceAll(arg, "'", `'"'"'`) + "'"
		}
		shim := "#!/bin/sh\nexec python3 -B " + strings.Join(args, " ") + "\n"
		if err := installFile(runners, "redteam-"+route.family, []byte(shim), 0700); err != nil {
			return err
		}
	}
	return nil
}

// Publish by rename, never by opening an existing path for writing. Even an
// interrupted rotation leaves no truncated file that a signer could consume.
func installFile(dir *os.Root, name string, data []byte, mode os.FileMode) error {
	tmp := ".init-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(mode), f.Close()); err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}

func trustPolicy(pubs map[string][]byte) novelty.Policy {
	p := novelty.Policy{
		SchemaVersion: 2, OwnerPub: pubs["owner"], SweepPub: pubs["sweep"],
		RedTeamPubs: map[string][]byte{}, MaxTTLHours: 24, Skew: 300,
		RequireAlphaXiv: true, RequireSemanticScholar: true, RequireOpenAlexKey: true, RequireCrossref: true,
		AllowedRedTeamFamilies: []string{"google", "openai"}, AllowPrivate: true,
		ModelFamilyMap: map[string]string{
			"gpt-6.3-astra-persistent": "openai", "openai/gpt-6.3-astra-persistent": "openai",
			"google-ai-ultra/gemini-4-neon": "google", "claude-opus-5.5": "anthropic",
		},
	}
	for _, route := range reviewRoutes {
		p.RedTeamPubs[route.family] = pubs["redteam-"+route.family]
		p.ModelFamilyMap[route.model] = route.family
		p.ModelFamilyMap[route.family+"/"+route.model] = route.family
	}
	return p
}

func installPolicy(d, keys *os.Root, force bool) error {
	roles := []string{"owner", "sweep"}
	for _, route := range reviewRoutes {
		roles = append(roles, "redteam-"+route.family)
	}
	path := filepath.Join(d.Name(), policyFile)
	if !force {
		if _, err := d.Lstat(policyFile); !errors.Is(err, os.ErrNotExist) {
			return checkExistingKeys(path, keys, roles)
		}
		for _, role := range roles {
			if _, err := keys.Lstat(role + ".ed25519"); !errors.Is(err, os.ErrNotExist) {
				return errors.New("incomplete trust material; use --force to rotate")
			}
		}
	}
	pubs := make(map[string][]byte)
	for _, role := range roles {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		pubs[role] = pub
		if err := installFile(keys, role+".ed25519", []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0600); err != nil {
			return err
		}
	}
	data, err := novelty.Canonical(trustPolicy(pubs))
	if err != nil {
		return err
	}
	if err := installFile(d, policyFile, data, 0600); err != nil {
		return err
	}
	return checkExistingKeys(path, keys, roles)
}

func checkExistingKeys(path string, keys *os.Root, roles []string) error {
	invalid := errors.New("invalid or incomplete trust material; use --force to rotate")
	st, err := os.Lstat(path)
	if err != nil || st.Mode() != 0600 {
		return invalid
	}
	policy, err := novelty.LoadPolicy(path) // includes independent Ed25519 key checks
	if err != nil {
		return invalid
	}
	pubs := make(map[string][]byte)
	for _, role := range roles {
		pubs[role], err = trustedPublicKey(keys, role+".ed25519")
		if err != nil {
			return invalid
		}
	}
	if policy.Digest() != trustPolicy(pubs).Digest() {
		return invalid
	}
	return nil
}

func trustedPublicKey(keys *os.Root, name string) ([]byte, error) {
	f, err := keys.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Nlink != 1 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("unsafe signing key")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 513))
	if err != nil || len(raw) > 512 {
		return nil, errors.New("unreadable signing key")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != ed25519.PrivateKeySize || !bytes.Equal(key, ed25519.NewKeyFromSeed(key[:ed25519.SeedSize])) {
		return nil, errors.New("invalid signing key")
	}
	return key[ed25519.SeedSize:], nil
}
