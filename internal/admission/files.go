// Package admission verifies the first three stages of a research run.
package admission

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/novelty"
)

const (
	ProblemPath   = "01_intake/problem.json"
	ChallengePath = "01_intake/Challenge.lean"
	ExtractsPath  = "01_intake/source_extracts.md"
	ClearancePath = "02_novelty/novelty-clearance.json"
	ScriptPath    = "03_falsify/falsify.py"
	ReceiptPath   = "03_falsify/falsification_receipt.json"
	ScorecardPath = "03_falsify/admission_scorecard.json"

	maxInput = 4 << 20
)

var errFile = errors.New("missing, unsafe, empty or oversized run file")

func sha(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func validSHA(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil && strings.ToLower(s) == s
}

func cleanPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if path == "" || err != nil {
		return "", errFile
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || real != abs {
		return "", errFile
	}
	return abs, nil
}

func openDir(dir string) (*os.Root, error) {
	abs, err := cleanPath(dir)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(abs)
}

// Root confines races to the run. Reject even in-tree symlinks: a reference
// must name its own artifact, never an alias for an input or a later stage.
func regular(root *os.Root, path string) (os.FileInfo, error) {
	if !fs.ValidPath(path) || strings.ContainsAny(path, "\\\x00") {
		return nil, errFile
	}
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		if st, err := root.Lstat(dir); err != nil || !st.IsDir() {
			return nil, errFile
		}
	}
	st, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errFile
	}
	return st, nil
}

func read(root *os.Root, path string, limit int64) ([]byte, error) {
	before, err := regular(root, path)
	if err != nil || before.Size() > limit {
		return nil, errFile
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errFile
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !os.SameFile(st, before) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errFile
	}
	return contents(f, limit)
}

func contents(f *os.File, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit || len(bytes.TrimSpace(b)) == 0 {
		return nil, errFile
	}
	return b, nil
}

// novelty.Decode uses json/v2 RejectUnknownMembers, disallows duplicate names
// and also rejects omitted required members, nulls and lossy round trips.
func decode(root *os.Root, path string, limit int64, dst any) error {
	b, err := read(root, path, limit)
	if err != nil {
		return err
	}
	return novelty.Decode(b, dst)
}

func nonce() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Only the two fixed stage-3 outputs are written. Never truncate a pre-existing
// path; publish the complete canonical document by rename within the same root.
func publish(root *os.Root, path string, value any) error {
	data, err := novelty.Canonical(value)
	if err != nil {
		return err
	}
	if err := root.Mkdir("03_falsify", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return errFile
	}
	if _, err := regular(root, path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errFile
	}
	tmp := path + "." + nonce()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errFile
	}
	defer root.Remove(tmp)
	if _, err := f.Write(data); errors.Join(err, f.Close()) != nil {
		return errors.New("cannot write stage-3 artifact")
	}
	return root.Rename(tmp, path)
}
