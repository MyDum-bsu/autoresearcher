package explorer

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"autoresearcher/internal/v6/verifier"
)

// ParseLeanSourceGraph uses exactly the offline Explorer's declaration scanner
// and ambiguity / cycle rules. The caller supplies a confined FS (e.g. Root.FS).
// Edges are identifier references in source, not kernel dependencies.
func ParseLeanSourceGraph(root fs.FS, relPaths []string) ([]Node, error) {
	nodes := []Node{}
	seen := make(map[string]bool)
	for _, name := range relPaths {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\%\x00") || !strings.HasSuffix(name, ".lean") || seen[name] {
			return nil, errors.New("invalid Lean source path")
		}
		seen[name] = true
		src, err := readSource(root, name)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, declarations(name, string(src))...)
	}
	link(nodes)
	return nodes, nil
}

func readSource(root fs.FS, name string) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 4 << 20
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("invalid source file")
	}
	src, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(src) > limit {
		return nil, errors.New("cannot read source file")
	}
	return src, nil
}

// ReadVerifiedProof applies the existing offline verifier's receipt, file,
// axiom, declaration and static checks to a repository-relative challenge.
// The explicit path in a discovery receipt takes precedence over siblings.
func ReadVerifiedProof(root *os.Root, data []byte) (Proof, string, error) {
	var r verifier.Receipt
	var required struct {
		Sorry *int `json:"sorry_count"`
	}
	if json.Unmarshal(data, &r) != nil || json.Unmarshal(data, &required) != nil || required.Sorry == nil ||
		!fs.ValidPath(r.ChallengePath) || strings.ContainsAny(r.ChallengePath, "\\%\x00") || path.Base(r.ChallengePath) != "Challenge.lean" {
		return Proof{}, "", errors.New("invalid discovery receipt")
	}
	dir := path.Dir(r.ChallengePath)
	// The offline reader hashes full files. Reject FIFOs, device files,
	// links and oversized sources before handing it a discovered receipt.
	regular := func(name string) bool {
		st, err := root.Lstat(name)
		return err == nil && st.Mode().IsRegular() && st.Size() <= 4<<20
	}
	if !regular(r.ChallengePath) {
		return Proof{}, "", errors.New("unsafe challenge file")
	}
	for _, file := range r.SolutionFiles {
		if !fs.ValidPath(file.Path) || !strings.HasPrefix(file.Path, "Solution/") ||
			strings.ContainsAny(file.Path, "\\%\x00") || !strings.HasSuffix(file.Path, ".lean") ||
			!regular(path.Join(dir, file.Path)) {
			return Proof{}, "", errors.New("unsafe solution file")
		}
	}
	p, err := (bundle{r, digest(data), dir}).read(root)
	return p, dir, err
}
