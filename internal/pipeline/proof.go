package pipeline

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/explorer"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/paper"
	"autoresearcher/internal/v6/verifier"
)

const (
	proofDir    = "04_proof"
	solutionDir = proofDir + "/Solution"
	guardPath   = proofDir + "/guard_state.json"
	wavePath    = proofDir + "/wave_state.json"
	metaPath    = proofDir + "/run_meta.json"
	barrierPath = proofDir + "/BARRIER_REPORT.md"
	verifyDir   = "05_verify"
	auditPath   = verifyDir + "/audit-receipt.json"

	proved    = "proved"
	barrier   = "barrier_documented"
	exhausted = "budget_exhausted"
)

type RunMeta struct {
	ProverFamily string `json:"prover_family"`
	WallMinutes  int    `json:"wall_minutes"`
	WavesUsed    int    `json:"waves_used"`
	Status       string `json:"status"`
}

type GuardState struct {
	WavesCompleted        int `json:"waves_completed"`
	ConsecutiveStallWaves int `json:"consecutive_stall_waves"`
	BestSorryCount        int `json:"best_sorry_count"`
}

func (g GuardState) valid(p admission.Problem, m RunMeta) bool {
	cap := p.BudgetCap
	return m.ProverFamily == p.ProverFamily && m.WallMinutes >= 0 && m.WallMinutes <= cap.MaxWallMinutes &&
		m.WavesUsed == g.WavesCompleted && g.WavesCompleted >= 0 && g.WavesCompleted <= cap.MaxWaves &&
		g.BestSorryCount >= 0 && g.ConsecutiveStallWaves >= 0 && g.ConsecutiveStallWaves <= min(g.WavesCompleted, cap.StallWaves)
}

func (r *run) proof() error {
	var guard GuardState
	if err := decode(r.root, metaPath, &r.meta); err != nil {
		return err
	}
	if err := decode(r.root, guardPath, &guard); err != nil || !guard.valid(r.problem, r.meta) {
		return errors.New("inconsistent proof budget or guard")
	}
	return r.proofArtifacts()
}

func (r *run) proofArtifacts() error {
	switch {
	case r.meta.Status == proved:
		files, err := solutionFiles(r.root)
		if err != nil || len(files) == 0 {
			return errors.New("proved run requires Lean solutions")
		}
		return nil
	case r.meta.Status == barrier && r.problem.Mode == admission.Moonshot:
		_, err := document(r.root, barrierPath, maxDocument)
		return err
	case r.meta.Status == exhausted && r.problem.Mode == admission.Standard:
		return nil
	}
	return errors.New("invalid proof status for mode")
}

// Do not skip hidden directories: the receipt must cover even an extra source
// which the compiler would otherwise ignore.
func solutionFiles(root *os.Root) ([]string, error) {
	if err := checkDir(root, solutionDir); err != nil {
		return nil, err
	}
	var files []string
	err := fs.WalkDir(root.FS(), solutionDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return errUnsafe
		}
		if !d.IsDir() && strings.HasSuffix(path, ".lean") {
			if _, err := inspect(root, path); err != nil {
				return err
			}
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

type screen struct {
	sorry       int
	forbidden   []string
	fingerprint string
}

func (s screen) ready() bool {
	return s.fingerprint != "" && s.sorry == 0 && len(s.forbidden) == 0
}

type sourceReader func(*os.Root, string, int64) ([]byte, error)

func scan(root *os.Root) (screen, error) {
	return scanWith(root, readOnce)
}

// A rename or deletion invalidates the whole inventory, not just one file.
// An unsafe alias is a policy violation, never a reason to keep retrying.
func scanWith(root *os.Root, readSource sourceReader) (screen, error) {
	var err error
	for range 3 {
		var s screen
		s, err = scanOnce(root, readSource)
		if err == nil {
			return s, nil
		}
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errRotated) {
			break
		}
	}
	return screen{}, err
}

func scanOnce(root *os.Root, readSource sourceReader) (screen, error) {
	var result screen
	files, err := solutionFiles(root)
	if err != nil || len(files) == 0 {
		return result, err
	}
	h := sha256.New()
	hasSource := false
	for _, name := range files {
		data, err := readSource(root, name, maxSource)
		if err != nil {
			return result, err
		}
		hasSource = hasSource || len(bytes.TrimSpace(data)) != 0
		count, forbidden := verifier.ScanStaticForbidden(string(data))
		result.sorry += count
		result.forbidden = append(result.forbidden, forbidden...)
		fmt.Fprintf(h, "%s\x00%s", name, digest(data))
	}
	if hasSource { // a just-created, empty file isn't a proof attempt
		result.fingerprint = fmt.Sprintf("%x", h.Sum(nil))
	}
	return result, nil
}

func (r *run) audit() error {
	if r.meta.Status != proved {
		return errors.New("a stopped run cannot advance to verification")
	}
	data, err := document(r.root, auditPath, maxDocument)
	var rec verifier.Receipt
	if err != nil || novelty.Decode(data, &rec) != nil {
		return errors.New("invalid verifier receipt")
	}
	if err := r.verifyReceipt(rec); err != nil {
		return err
	}
	r.bindings.AuditReceiptSHA256 = digest(data)
	r.receipt = rec
	return nil
}

// Stage 6 only. The verifier can finish a proof before a receipt exists on
// disk; never make Stage 5 success depend on the manuscript source parser.
func (r *run) inventoryProof() error {
	profile, err := paper.AnalyzeProof(r.root, r.receipt)
	if err != nil {
		return fmt.Errorf("proof profile: %w", err)
	}
	if profile.AuditReceiptSHA256 != r.bindings.AuditReceiptSHA256 {
		return errors.New("audit receipt changed after verification")
	}
	r.profile = profile
	r.spans = make(map[string]paper.LeanDecl, len(profile.Declarations))
	r.decls = map[string]bool{r.problem.TargetDecl: true} // verified short target alias
	for _, decl := range profile.Declarations {
		r.decls[decl.Name] = true
		r.spans[decl.Name] = decl
	}
	// Like the explorer, resolve a short target to its verified Solution,
	// even if the Challenge contains a bare definition of the same name.
	r.spans[r.problem.TargetDecl] = r.spans[profile.ResolvedProofDecl]
	return nil
}

// An implicit challenge declaration is filled with the resolved name by
// verifier.applyAuditOK. It must still be the intake's effective goal.
func (r *run) bound(rec verifier.Receipt) bool {
	p := r.problem
	if rec.Outcome != "" || rec.ChallengeSHA256 != p.ChallengeSHA256 || rec.TargetDecl != p.TargetDecl {
		return false
	}
	if !fs.ValidPath(rec.ChallengePath) || filepath.Base(rec.ChallengePath) != "Challenge.lean" || strings.ContainsAny(rec.ChallengePath, "\\%\x00") {
		return false
	}
	return goalMatches(p, rec)
}

func goalMatches(p admission.Problem, rec verifier.Receipt) bool {
	goal := p.ChallengeDecl
	if goal == "" {
		goal = p.TargetDecl
	}
	return (rec.ResolvedGoalDecl == goal || rec.ResolvedGoalDecl == "Challenge."+goal) &&
		(rec.ChallengeDecl == p.ChallengeDecl || p.ChallengeDecl == "" && rec.ChallengeDecl == rec.ResolvedGoalDecl)
}

// The v6 reader expects Challenge.lean and Solution/ to be siblings. Adapt
// only the layout, preserving the original receipt hash for downstream gates.
// Copy the disk inventory, NOT the receipt inventory: Explorer checks both
// directions, static screens, LOC, declarations, axioms and sandbox evidence.
func (r *run) verifyReceipt(rec verifier.Receipt) error {
	if !r.bound(rec) || len(rec.SolutionFiles) == 0 {
		return errors.New("unbound verifier receipt")
	}
	return scratch(func(dir string) error {
		if err := r.copyProof(dir); err != nil {
			return err
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		rec.ChallengePath = "Challenge.lean"
		data, err := novelty.Canonical(rec)
		if err != nil {
			return err
		}
		if _, _, err := explorer.ReadVerifiedProof(root, data); err != nil {
			return fmt.Errorf("invalid proof: %w", err)
		}
		nodes, err := explorer.ParseLeanSourceGraph(root.FS(), []string{rec.ChallengePath})
		if err != nil {
			return err
		}
		r.decls = map[string]bool{rec.TargetDecl: true, rec.ResolvedProofDecl: true, rec.ResolvedGoalDecl: true}
		if rec.ChallengeDecl != "" {
			r.decls[rec.ChallengeDecl] = true
		}
		for _, n := range nodes {
			r.decls[n.Name] = true
		}
		return nil
	})
}

func (r *run) copyProof(dir string) error {
	if err := os.WriteFile(filepath.Join(dir, "Challenge.lean"), r.challenge, 0600); err != nil {
		return err
	}
	files, err := solutionFiles(r.root)
	if err != nil {
		return err
	}
	for _, path := range files {
		b, err := document(r.root, path, maxSource)
		if err != nil {
			return err
		}
		name := filepath.Join(dir, strings.TrimPrefix(path, proofDir+"/"))
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(name, b, 0600); err != nil {
			return err
		}
	}
	return nil
}
