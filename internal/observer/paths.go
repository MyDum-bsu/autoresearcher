// Package observer implements the read-only Live Proof Observer.
package observer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var (
	opaqueID      = regexp.MustCompile(`^[a-z0-9_-]{8,64}$`)
	digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	errUntrusted  = errors.New("unsafe owner, permissions or path")
	errMissing    = errors.New("database or WAL sidecars unavailable")
)

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func validRelative(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\%\x00\r\n")
}

func readLimited(f *os.File, max int64) ([]byte, error) {
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil, errUntrusted
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(data)) > max {
		return nil, errUntrusted
	}
	return data, nil
}

// A root lives as long as its index. Opening the file through it (not joining
// host paths after a validation pass) enforces containment during rename races.
func rootedRead(root *os.Root, name string, max int64) ([]byte, error) {
	if !validRelative(name) {
		return nil, errUntrusted
	}
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errUntrusted
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	return readLimited(f, max)
}

func owned(st fs.FileInfo) bool {
	stat, ok := st.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func privateFile(name string, max int64) ([]byte, error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !owned(st) || st.Mode() != 0600 {
		f.Close()
		return nil, errUntrusted
	}
	return readLimited(f, max)
}

func safeDir(st fs.FileInfo) bool {
	return st.IsDir() && owned(st) && st.Mode().Perm()&0022 == 0
}

// SQLite reopens sidecars by pathname. The operator alone selects the root
// and DBs at startup. No other uid can replace a component below an owner-only
// root while SQLite resolves the validated path. Check again on every tick.
type dbRoot struct {
	dir  string
	root *os.Root
}

func openDBRoot(dir string) (*dbRoot, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil || dir != canonical {
		return nil, errUntrusted
	}
	st, err := os.Lstat(dir)
	if err != nil || !safeDir(st) {
		return nil, errUntrusted
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &dbRoot{dir, root}, nil
}

func (d *dbRoot) relative(name string) (string, error) {
	if filepath.IsAbs(name) {
		rel, err := filepath.Rel(d.dir, name)
		if err != nil || filepath.Clean(name) != name {
			return "", errUntrusted
		}
		name = rel
	}
	if !validRelative(name) || name == "" || strings.HasPrefix(name, ":") || strings.HasPrefix(strings.ToLower(name), "file:") {
		return "", errUntrusted
	}
	return name, nil
}

type fileStamp struct {
	dev       uint64
	ino       uint64
	size      int64
	mtimeSec  int64
	mtimeNsec int64
	ctimeSec  int64
	ctimeNsec int64
}

func stampOf(st fs.FileInfo) fileStamp {
	sys := st.Sys().(*syscall.Stat_t)
	return fileStamp{
		dev:       uint64(sys.Dev),
		ino:       uint64(sys.Ino),
		size:      sys.Size,
		mtimeSec:  sys.Mtim.Sec,
		mtimeNsec: sys.Mtim.Nsec,
		ctimeSec:  sys.Ctim.Sec,
		ctimeNsec: sys.Ctim.Nsec,
	}
}

type fileSet struct {
	gen      string
	wal, shm string
	journal  bool
	stamp    fileStamp
}

func (a fileSet) sameHandles(b fileSet) bool {
	return a.gen == b.gen && a.wal == b.wal && a.shm == b.shm
}

func identity(st fs.FileInfo) string {
	sys := st.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", sys.Dev, sys.Ino)
}

func (d *dbRoot) check(name string, opening bool) (fileSet, error) {
	var ids fileSet
	st, err := os.Lstat(d.dir)
	if err != nil || !safeDir(st) {
		return ids, errUntrusted
	}
	pinned, err := d.root.Stat(".")
	if err != nil || !os.SameFile(st, pinned) {
		return ids, errUntrusted
	}
	parent := "."
	for _, part := range strings.Split(filepath.Dir(name), "/") {
		parent = filepath.Join(parent, part)
		st, err := d.root.Lstat(parent)
		if err != nil || !safeDir(st) {
			return ids, errUntrusted
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		path := name + suffix
		info, err := d.root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return ids, errUntrusted
		}
		switch suffix {
		case "":
			ids.gen = identity(info)
			ids.stamp = stampOf(info)
		case "-wal":
			ids.wal = identity(info)
		case "-shm":
			ids.shm = identity(info)
		case "-journal":
			ids.journal = true
		}
		if opening {
			f, err := d.root.Open(path)
			if err != nil {
				return ids, errUntrusted
			}
			opened, err := f.Stat()
			if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
				f.Close()
				return ids, errUntrusted
			}
			f.Close()
		}
	}
	if ids.gen == "" || (ids.wal == "") != (ids.shm == "") {
		return ids, errMissing
	}
	return ids, nil
}
