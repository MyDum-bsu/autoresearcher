package explorer

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"autoresearcher/internal/novelty"
)

const maxRunSource = 32 << 20

func openSafeRoot(dir string) (*os.Root, error) {
	base, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(base)
	if err != nil || base != real {
		return nil, errors.New("missing or unsafe root directory")
	}
	before, err := os.Lstat(base)
	if err != nil || !before.IsDir() {
		return nil, errors.New("not a directory")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	if st, err := root.Stat("."); err != nil || !os.SameFile(before, st) {
		root.Close()
		return nil, errors.New("root directory changed during open")
	}
	return root, nil
}

// Only an explicit absolute output may select a separate write root. Keep
// in-run absolute paths subject to the same draft and parent checks as relative
// paths, including creation of a missing explorer directory.
func outputRoot(run *os.Root, out string) (*os.Root, string, error) {
	if !filepath.IsAbs(out) {
		return run, out, nil
	}
	if filepath.Clean(out) != out {
		return nil, "", errors.New("non-canonical absolute output path")
	}
	rel, err := filepath.Rel(run.Name(), out)
	if err != nil {
		return nil, "", err
	}
	if filepath.IsLocal(rel) {
		return run, rel, nil
	}
	dir, err := openSafeRoot(filepath.Dir(out))
	return dir, filepath.Base(out), err
}

// Root prevents escapes, but an alias *inside* it could still substitute a
// different review round. Reject links in every component, including parents.
func runPath(root *os.Root, name string, createParents bool) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\%\x00\r\n") {
		return fmt.Errorf("invalid run-relative path %q", name)
	}
	var dir string
	for part := range strings.SplitSeq(name, "/") {
		dir = filepath.Join(dir, part)
		if dir == name {
			break
		}
		if createParents {
			if err := root.Mkdir(dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
		st, err := root.Lstat(dir)
		if err != nil || !st.IsDir() {
			return fmt.Errorf("missing or unsafe directory %s", dir)
		}
	}
	return nil
}

func singleFile(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return st.Mode().IsRegular() && ok && s != nil && s.Nlink == 1
}

func readRunFile(root *os.Root, name string, limit int64) ([]byte, error) {
	if err := runPath(root, name, false); err != nil {
		return nil, err
	}
	before, err := root.Lstat(name)
	if err != nil || !singleFile(before) {
		return nil, fmt.Errorf("missing or unsafe %s", name)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(st, before) || !singleFile(st) || st.Size() > limit {
		return nil, fmt.Errorf("unsafe or oversized %s", name)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit || !utf8.Valid(b) {
		return nil, fmt.Errorf("invalid or oversized %s", name)
	}
	return b, nil
}

// Return the digest of the exact decoded bytes, not a JSON re-encoding.
func runJSON(root *os.Root, name string, value any) (string, error) {
	b, err := readRunFile(root, name, 4<<20)
	if err != nil {
		return "", err
	}
	if err := novelty.Decode(b, value); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return digest(b), nil
}

func publishRun(root *os.Root, name, content string) error {
	if err := runPath(root, name, true); err != nil {
		return err
	}
	if st, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) && (err != nil || !singleFile(st)) {
		return fmt.Errorf("unsafe output %s", name)
	}
	tmp := name + "." + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.WriteString(content)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
