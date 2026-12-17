// Package pipeline checks the seven research handoffs and controls live proof runs.
package pipeline

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/novelty"
)

const (
	maxDocument = 4 << 20
	maxSource   = 32 << 20
)

var errUnsafe = errors.New("unsafe research artifact")

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func openDir(dir string) (*os.Root, error) {
	abs, err := filepath.Abs(dir)
	if err != nil || dir == "" {
		return nil, errUnsafe
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || real != abs {
		return nil, errUnsafe
	}
	before, err := os.Lstat(abs)
	if err != nil || !before.IsDir() {
		return nil, errUnsafe
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	if after, err := root.Stat("."); err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, errUnsafe
	}
	return root, nil
}

// Root confines path races. Also reject aliases within the run: an artifact
// cannot borrow the identity of another stage, even via a hard link.
func checkDir(root *os.Root, dir string) error {
	if !fs.ValidPath(dir) || strings.ContainsAny(dir, "\\\x00") {
		return errUnsafe
	}
	for ; dir != "."; dir = filepath.Dir(dir) {
		if st, err := root.Lstat(dir); err != nil || !st.IsDir() {
			return errUnsafe
		}
	}
	return nil
}

func regular(st os.FileInfo) bool {
	return st.Mode().IsRegular() && st.Sys().(*syscall.Stat_t).Nlink == 1
}

func inspect(root *os.Root, name string) (os.FileInfo, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") || checkDir(root, filepath.Dir(name)) != nil {
		return nil, errUnsafe
	}
	st, err := root.Lstat(name)
	if err == nil && !regular(st) {
		return nil, errUnsafe
	}
	return st, err
}

var errRotated = errors.New("artifact rotated during open")

func read(root *os.Root, name string, limit int64) ([]byte, error) {
	// Atomic worker renames can land between Lstat and OpenFile. Retry from
	// the beginning, never accept a descriptor that failed the identity check.
	for range 3 {
		data, err := readOnce(root, name, limit)
		if err != errRotated {
			return data, err
		}
	}
	return nil, errRotated
}

func readOnce(root *os.Root, name string, limit int64) ([]byte, error) {
	before, err := inspect(root, name)
	if err != nil {
		return nil, err
	}
	if before.Size() > limit {
		return nil, errUnsafe
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !regular(st) || !os.SameFile(before, st) {
		return nil, errRotated
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errUnsafe
	}
	return b, nil
}

func document(root *os.Root, name string, limit int64) ([]byte, error) {
	b, err := read(root, name, limit)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, fmt.Errorf("missing, unsafe or empty %s", name)
	}
	return b, nil
}

// novelty.Decode applies json/v2 RejectUnknownMembers, AllowDuplicateNames(false)
// and a lossless round trip (including explicit zero and false fields).
func decode(root *os.Root, name string, out any) error {
	b, err := document(root, name, maxDocument)
	if err != nil || novelty.Decode(b, out) != nil {
		return fmt.Errorf("invalid %s", name)
	}
	return nil
}

func publish(root *os.Root, name string, value any) error {
	b, err := novelty.Canonical(value)
	if err != nil {
		return err
	}
	return write(root, name, b)
}

func write(root *os.Root, name string, b []byte) error {
	if _, err := inspect(root, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := name + "." + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if _, err := f.Write(b); errors.Join(err, f.Close()) != nil {
		return errors.New("cannot write proof artifact")
	}
	return root.Rename(tmp, name)
}

// Adapters for APIs that reopen paths (archive membership, Explorer and
// table-check) consume private copies of the exact bytes checked above. They
// never reopen a run-controlled pathname or modify a historical bundle.
func scratch(fn func(string) error) error {
	dir, err := os.MkdirTemp("", "ar-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return fn(dir)
}
