package loop

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	evaluatorBundleDomain = "autoresearcher/v6/evolve-bundle/v1\x00"
	maxEvaluatorFileBytes = 32 << 20
)

// evaluatorModuleNames lists all four Python modules pinned into EvaluatorSHA256
// in deterministic sorted order.
var evaluatorModuleNames = []string{
	"evaluators.py",
	"island_archive.py",
	"lean_cert_emit.py",
	"runner.py",
}

// EvaluatorBundle holds immutable snapshots and hashes of all four engine/v6/evolve modules.
type EvaluatorBundle struct {
	Files           map[string][]byte
	FileHashes      map[string]string
	CompositeSHA256 string
}

// MaterializedBundle points to the read-only (0400) materialized snapshot files on disk.
type MaterializedBundle struct {
	Dir           string
	LeanCertEmit  string
	IslandArchive string
	Evaluators    string
	Runner        string
}

func readRegularNoFollowStrict(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil || realPath != abs {
		return nil, fmt.Errorf("evaluator module missing or symlinked: %s", path)
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("evaluator module is not a regular file: %s", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxEvaluatorFileBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxEvaluatorFileBytes {
		return nil, fmt.Errorf("evaluator module empty, oversized, or unreadable: %s", path)
	}
	return raw, nil
}

func computeCompositeDigest(fileHashes map[string]string) string {
	h := sha256.New()
	h.Write([]byte(evaluatorBundleDomain))
	for _, name := range evaluatorModuleNames {
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write([]byte(fileHashes[name]))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// LoadEvaluatorBundle snapshots all four engine/v6/evolve Python modules and computes
// their deterministic composite EvaluatorSHA256 digest.
func LoadEvaluatorBundle(repoRoot string) (*EvaluatorBundle, error) {
	files := make(map[string][]byte, len(evaluatorModuleNames))
	hashes := make(map[string]string, len(evaluatorModuleNames))
	for _, name := range evaluatorModuleNames {
		p := filepath.Join(repoRoot, "engine", "v6", "evolve", name)
		raw, err := readRegularNoFollowStrict(p)
		if err != nil {
			return nil, fmt.Errorf("pin %s: %w", name, err)
		}
		sum := sha256.Sum256(raw)
		files[name] = raw
		hashes[name] = hex.EncodeToString(sum[:])
	}
	return &EvaluatorBundle{
		Files:           files,
		FileHashes:      hashes,
		CompositeSHA256: computeCompositeDigest(hashes),
	}, nil
}

// ComputeEvaluatorSHA256 returns the deterministic composite SHA-256 across all four
// engine/v6/evolve/{evaluators,island_archive,lean_cert_emit,runner}.py modules.
func ComputeEvaluatorSHA256(repoRoot string) (string, error) {
	bundle, err := LoadEvaluatorBundle(repoRoot)
	if err != nil {
		return "", err
	}
	return bundle.CompositeSHA256, nil
}

// Materialize writes all four snapshotted modules into a fresh 0700 directory as 0400 files,
// verifying exact agreement with the authorized evaluators.py bytes and composite SHA-256.
func (b *EvaluatorBundle) Materialize(parentDir string, authorizedEvaluators []byte) (*MaterializedBundle, error) {
	if b == nil {
		return nil, errors.New("missing evaluator bundle snapshot")
	}
	if !bytes.Equal(authorizedEvaluators, b.Files["evaluators.py"]) {
		return nil, errors.New("authorized evaluators.py snapshot mismatch")
	}
	recheck := make(map[string]string, len(evaluatorModuleNames))
	for _, name := range evaluatorModuleNames {
		raw, ok := b.Files[name]
		if !ok || len(raw) == 0 {
			return nil, fmt.Errorf("missing snapshotted evaluator module %s", name)
		}
		sum := sha256.Sum256(raw)
		recheck[name] = hex.EncodeToString(sum[:])
	}
	if computeCompositeDigest(recheck) != b.CompositeSHA256 {
		return nil, errors.New("composite EvaluatorSHA256 verification failed")
	}

	dir, err := os.MkdirTemp(parentDir, "ar-v6-evolve-")
	if err != nil {
		return nil, err
	}
	outPaths := make(map[string]string, len(evaluatorModuleNames))
	for _, name := range evaluatorModuleNames {
		dest := filepath.Join(dir, name)
		if err := os.WriteFile(dest, b.Files[name], 0o400); err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		outPaths[name] = dest
	}
	return &MaterializedBundle{
		Dir:           dir,
		LeanCertEmit:  outPaths["lean_cert_emit.py"],
		IslandArchive: outPaths["island_archive.py"],
		Evaluators:    outPaths["evaluators.py"],
		Runner:        outPaths["runner.py"],
	}, nil
}
