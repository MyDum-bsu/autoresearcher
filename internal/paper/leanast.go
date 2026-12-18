package paper

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/verifier"
)

const (
	challengeFile = "01_intake/Challenge.lean"
	auditFile     = "05_verify/audit-receipt.json"
	// The challenge and all Solution modules share these limits.
	maxProofFiles  = 256
	maxProofBytes  = 64 << 20
	maxModuleBytes = 32 << 20
)

func verifiedInventory(r verifier.Receipt) bool {
	return r.SchemaVersion == "ar-v6.audit.v1" && r.Status == "verified" && r.ComparatorPass && r.LeancheckerPass && r.SorryCount == 0 &&
		r.TargetDecl != "" && len(r.SolutionFiles) > 0 && len(r.SolutionFiles) <= maxProofFiles-1 &&
		fs.ValidPath(r.ChallengePath) && !strings.ContainsAny(r.ChallengePath, "\\%\x00") && path.Base(r.ChallengePath) == "Challenge.lean"
}

// AnalyzeProof inventories source references, not elaborated kernel terms. It
// consumes a Stage 5 receipt; proof admission and verification stay in Stage 5.
// Hash the original receipt bytes (including indentation and trailing newline),
// never the canonical re-encoding used for the semantic comparison.
func AnalyzeProof(runRoot *os.Root, receipt verifier.Receipt) (ProofProfile, error) {
	var zero ProofProfile
	if runRoot == nil || !verifiedInventory(receipt) {
		return zero, errors.New("missing verified proof inventory")
	}
	raw, err := readProofFile(runRoot, auditFile, 4<<20)
	if err != nil {
		return zero, err
	}
	var disk verifier.Receipt
	if err := novelty.Decode(raw, &disk); err != nil {
		return zero, fmt.Errorf("%s: %w", auditFile, err)
	}
	got, err := novelty.Canonical(disk)
	if err != nil {
		return zero, err
	}
	want, err := novelty.Canonical(receipt)
	if err != nil || !bytes.Equal(got, want) {
		return zero, errors.New("audit receipt differs from supplied inventory")
	}
	sources := proofSources{root: runRoot, modules: map[string]*leanModule{}, remaining: maxProofBytes}
	if err := sources.addModule(challengeFile, "Challenge", receipt.ChallengeSHA256); err != nil {
		return zero, err
	}
	for _, file := range receipt.SolutionFiles {
		if !fs.ValidPath(file.Path) || !strings.HasPrefix(file.Path, "Solution/") || !strings.HasSuffix(file.Path, ".lean") || strings.ContainsAny(file.Path, "\\%\x00") {
			return zero, fmt.Errorf("unsafe Lean solution path %q", file.Path)
		}
		module := strings.ReplaceAll(strings.TrimSuffix(file.Path, ".lean"), "/", ".")
		if err := sources.addModule("04_proof/"+file.Path, module, file.SHA256); err != nil {
			return zero, err
		}
	}
	p := ProofProfile{SchemaVersion: ProofProfileSchema, AuditReceiptSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), ChallengeSHA256: receipt.ChallengeSHA256,
		TargetDecl: receipt.TargetDecl, ResolvedProofDecl: receipt.ResolvedProofDecl, ModuleCount: len(sources.modules)}
	if err := p.analyze(sources.modules); err != nil {
		return zero, err
	}
	return p, nil
}

func readProofFile(root *os.Root, name string, limit int64) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, fmt.Errorf("invalid proof artifact path %q", name)
	}
	for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
		st, err := root.Lstat(dir)
		if err != nil || !st.IsDir() {
			return nil, fmt.Errorf("unsafe or missing directory %s", dir)
		}
	}
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("missing or unsafe proof artifact %s", name)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(before, st) || !st.Mode().IsRegular() || st.Size() > limit || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, fmt.Errorf("unsafe proof artifact %s", name)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit || len(bytes.TrimSpace(b)) == 0 {
		return nil, fmt.Errorf("unreadable, empty or oversized %s", name)
	}
	return b, nil
}

type proofSources struct {
	root      *os.Root
	modules   map[string]*leanModule
	remaining int64
}

func (s *proofSources) addModule(file, name, hash string) error {
	if s.modules[name] != nil {
		return fmt.Errorf("duplicate Lean module %s", name)
	}
	raw, err := readProofFile(s.root, file, min(maxModuleBytes, s.remaining))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != hash {
		return fmt.Errorf("%s: SHA-256 mismatch", file)
	}
	m, err := parseLean(file, string(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	s.remaining -= int64(len(raw))
	s.modules[name] = m
	return nil
}

func indexModules(modules map[string]*leanModule) (leanIndex, error) {
	idx := leanIndex{decls: map[string]*leanSyntax{}, imports: map[*leanModule]map[*leanModule]bool{}}
	for _, name := range slices.Sorted(maps.Keys(modules)) {
		m := modules[name]
		for _, d := range m.decls {
			if idx.decls[d.Name] != nil {
				return idx, fmt.Errorf("duplicate Lean declaration %s", d.Name)
			}
			idx.decls[d.Name] = d
		}
		visible := map[*leanModule]bool{}
		pending := slices.Clone(m.imports)
		for len(pending) > 0 {
			x := modules[pending[0]]
			pending = pending[1:]
			if x == m {
				return idx, fmt.Errorf("cyclic module import at %s", name)
			}
			if x != nil && !visible[x] {
				visible[x] = true
				pending = append(pending, x.imports...)
			}
		}
		idx.imports[m] = visible
	}
	return idx, nil
}

func matchesTarget(name, target string) bool {
	return name == target || strings.HasSuffix(name, "."+target)
}

func (p *ProofProfile) analyze(modules map[string]*leanModule) error {
	idx, err := indexModules(modules)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(idx.decls))
	if p.ResolvedProofDecl == "" {
		for _, name := range names {
			if idx.decls[name].File != challengeFile && matchesTarget(name, p.TargetDecl) {
				if p.ResolvedProofDecl != "" {
					return fmt.Errorf("ambiguous proof target %s", p.TargetDecl)
				}
				p.ResolvedProofDecl = name
			}
		}
	}
	target := idx.decls[p.ResolvedProofDecl]
	if target == nil || target.File == challengeFile || !matchesTarget(target.Name, p.TargetDecl) {
		return fmt.Errorf("unresolved proof target %s", p.TargetDecl)
	}
	for _, name := range names {
		if err := idx.link(idx.decls[name], &p.TacticMetrics); err != nil {
			return err
		}
	}
	p.TacticMetrics.ratios()
	idx.separateRecursion()
	done := map[string]bool{}
	for _, name := range names {
		d := idx.decls[name]
		if err := idx.depth(d, done); err != nil {
			return err
		}
		p.Declarations = append(p.Declarations, d.LeanDecl)
		p.DeclarationCounts.add(d)
		p.DAGMetrics.add(d)
	}
	p.DAGMetrics.TargetFanIn = len(target.Dependencies)
	p.DAGMetrics.AvgBranchingFactor = float64(p.DAGMetrics.EdgeCount) / float64(p.DAGMetrics.NodeCount)
	return nil
}

// A mutual block may have forward references that are not recursive. Keep
// those edges. Only intra-cycle references are recorded outside the DAG; the
// result therefore does not depend on DFS order or receipt file ordering.
func (idx leanIndex) separateRecursion() {
	for _, d := range idx.decls {
		d.RecursiveDependencies = []string{}
		if d.scope.mutual == 0 {
			continue
		}
		for _, name := range d.Dependencies {
			if idx.reaches(idx.decls[name], d, map[string]bool{}) {
				d.RecursiveDependencies = append(d.RecursiveDependencies, name)
			}
		}
	}
	for _, d := range idx.decls {
		if len(d.RecursiveDependencies) > 0 {
			d.Dependencies = slices.DeleteFunc(d.Dependencies, func(name string) bool { return slices.Contains(d.RecursiveDependencies, name) })
		}
	}
}

func (idx leanIndex) reaches(from, target *leanSyntax, seen map[string]bool) bool {
	if from == target {
		return true
	}
	if from.module != target.module || from.scope.mutual != target.scope.mutual || seen[from.Name] {
		return false
	}
	seen[from.Name] = true
	for _, name := range from.Dependencies {
		if idx.reaches(idx.decls[name], target, seen) {
			return true
		}
	}
	return false
}

func (idx leanIndex) depth(d *leanSyntax, done map[string]bool) error {
	if complete, visited := done[d.Name]; visited {
		if !complete {
			return fmt.Errorf("cyclic dependency at %s", d.Name)
		}
		return nil
	}
	done[d.Name] = false
	for _, name := range d.Dependencies {
		child := idx.decls[name]
		if err := idx.depth(child, done); err != nil {
			return err
		}
		d.DepDepth = max(d.DepDepth, 1+child.DepDepth)
	}
	done[d.Name] = true
	return nil
}

// Depth counts edges (a leaf has depth zero). Branching is averaged over all
// nodes, including leaves; the target's fan-in counts direct prerequisites.
func (m *DAGMetrics) add(d *leanSyntax) {
	m.NodeCount++
	m.EdgeCount += len(d.Dependencies)
	m.MaxDepDepth = max(m.MaxDepDepth, d.DepDepth)
	m.MaxBranchingFactor = max(m.MaxBranchingFactor, len(d.Dependencies))
	if (d.Kind == "theorem" || d.Kind == "lemma") && len(d.Dependencies) == 0 {
		m.LeafLemmaCount++
	}
}

func (c *DeclarationCounts) add(d *leanSyntax) {
	c.Total++
	switch d.Kind {
	case "theorem":
		c.Theorems++
	case "lemma":
		c.Lemmas++
	case "def", "opaque":
		c.Definitions++
	case "abbrev":
		c.Abbrevs++
	case "structure", "class":
		c.Structures++
	case "inductive":
		c.Inductives++
	case "instance":
		c.Instances++
	}
	switch d.Visibility {
	case "private":
		c.Private++
	case "protected":
		c.Protected++
	}
}
