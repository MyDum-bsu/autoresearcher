package lean

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Pin the installed Linux x86-64 release, not an elan shim or an answer
// printed by a process claiming to be a particular version of Lean.
const (
	release     = "leanprover--lean4---v4.35.0-rc2"
	imageSHA256 = "c09542189497c5b9c757d077a377b8984626aa0e4794b684faf4edd0692192da"
)

// Hash relative names and raw bytes of both executables, Lean shared
// libraries and the entire importable .olean/.ir tree. Lengths frame the
// stream. Metadata only serves as an in-process change detector on a trusted
// read-only Linux host. Only the digest of the bytes appears in the pin.
func imageHash(ctx context.Context, root string, metadata bool) (string, error) {
	hash := sha256.New()
	buf := make([]byte, 64<<10)
	add := func(path string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		full := filepath.Join(root, path)
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("missing or non-regular Lean dependency")
		}
		fmt.Fprintf(hash, "%d:%s:%d:", len(path), path, info.Size())
		if metadata {
			st := info.Sys().(*syscall.Stat_t)
			fmt.Fprintf(hash, "%d:%d:%v:%v\n", st.Dev, st.Ino, st.Mtim, st.Ctim)
			return nil
		}
		f, err := os.Open(full)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.CopyBuffer(hash, io.LimitReader(f, info.Size()), buf)
		if n != info.Size() {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	for _, path := range []string{"bin/lean", "bin/leanchecker"} {
		if err := add(path); err != nil {
			return "", err
		}
	}
	libs := filepath.Join(root, "lib", "lean")
	err := filepath.WalkDir(libs, func(path string, ent fs.DirEntry, err error) error {
		if err != nil || ent.IsDir() {
			return err
		}
		if ent.Type()&fs.ModeSymlink != 0 {
			return errors.New("symbolic link in Lean library")
		}
		switch filepath.Ext(path) {
		case ".olean", ".private", ".server", ".ir", ".sig", ".so":
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return add(rel)
		}
		return nil
	})
	return fmt.Sprintf("%x", hash.Sum(nil)), err
}

var verified sync.Map

func toolchain(ctx context.Context) (string, error) {
	elan := os.Getenv("ELAN_HOME")
	if elan == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		elan = filepath.Join(home, ".elan")
	}
	root := filepath.Join(elan, "toolchains", release)
	if !filepath.IsAbs(root) || strings.ContainsAny(root, ":$") {
		return "", errors.New("invalid ELAN_HOME")
	}
	for _, dir := range []string{"bin", "lib/lean"} {
		path := filepath.Join(root, dir)
		if real, err := filepath.EvalSymlinks(path); err != nil || real != path {
			return "", errors.New("missing or linked offline Lean 4.35.0-rc2 toolchain")
		}
	}
	before, err := imageHash(ctx, root, true)
	if err != nil {
		return "", fmt.Errorf("offline Lean 4.35.0-rc2 unavailable: %w", err)
	}
	if _, ok := verified.Load(before); !ok {
		digest, err := imageHash(ctx, root, false)
		if err != nil {
			return "", err
		}
		if digest != imageSHA256 {
			return "", fmt.Errorf("untrusted Lean toolchain digest %s", digest)
		}
		if after, err := imageHash(ctx, root, true); err != nil || after != before {
			return "", errors.New("Lean dependencies changed during verification")
		}
		verified.Store(before, true)
	}
	return filepath.Join(root, "bin"), nil
}

type output struct{ buffer bytes.Buffer }

func (w *output) Write(b []byte) (int, error) {
	if w.buffer.Len()+len(b) > 64<<10 {
		return 0, errors.New("Lean output limit")
	}
	return w.buffer.Write(b)
}

// The allowlisted tactics and baked-in evaluator use no child commands.
// Run only pinned binaries, from a fresh private directory with no secrets,
// package manager, network client, ambient LEAN_PATH or plugin settings.
func run(ctx context.Context, bin, dir, tool string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(bin, tool), args...)
	cmd.Dir = dir
	// Resolve dependencies from the system and pinned Lean image before
	// consulting the binary's adjacent (unmeasured) lib/ RUNPATH.
	cmd.Env = []string{"HOME=.", "TMPDIR=.", "LEAN_PATH=.", "LANG=C.UTF-8",
		"LD_LIBRARY_PATH=/lib/x86_64-linux-gnu:" + filepath.Join(filepath.Dir(bin), "lib", "lean"),
		"LEAN_SYSROOT=" + filepath.Dir(bin)}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var log output
	cmd.Stdout, cmd.Stderr = &log, &log
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return log.buffer.String(), fmt.Errorf("offline %s check failed: %w", tool, err)
	}
	return strings.TrimSpace(log.buffer.String()), nil
}
