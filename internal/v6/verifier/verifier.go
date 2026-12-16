package verifier

import (
	"autoresearcher/internal/novelty"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed audit.lean.tmpl
var auditTemplate string

const sandboxBackendBwrap = "bwrap-unshare-net"

var validTargetDeclRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)*$`)

// Options configures a Zero-Drift Mathlib Lean 4 verification run.
type Options struct {
	Clearance        novelty.Config
	Track, ProblemID string
	Snapshot         *novelty.TargetSnapshot
	ChallengePath    string
	SolutionPath     string
	TargetDecl       string
	ChallengeDecl    string
	ReceiptPath      string
	LeanRoot         string
	BwrapPath        string
	Timeout          time.Duration
}

// FileDigest records path, SHA-256 hash, and line count of a Solution Lean file.
type FileDigest struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	LOC    int    `json:"loc"`
}

// Receipt is emitted as audit-receipt.json for both verified and rejected runs.
type Receipt struct {
	SchemaVersion     string       `json:"schema_version"`
	Outcome           string       `json:"outcome,omitempty"`
	Status            string       `json:"status"`
	FailureCode       string       `json:"failure_code"`
	FailureDetail     string       `json:"failure_detail,omitempty"`
	ChallengePath     string       `json:"challenge_path"`
	ChallengeSHA256   string       `json:"challenge_sha256"`
	SolutionFiles     []FileDigest `json:"solution_files"`
	LeanVersion       string       `json:"lean_version"`
	TargetDecl        string       `json:"target_decl"`
	ChallengeDecl     string       `json:"challenge_decl,omitempty"`
	ResolvedProofDecl string       `json:"resolved_proof_decl,omitempty"`
	ResolvedGoalDecl  string       `json:"resolved_goal_decl,omitempty"`
	Axioms            []string     `json:"axioms"`
	SorryCount        int          `json:"sorry_count"`
	ComparatorPass    bool         `json:"comparator_pass"`
	LeancheckerPass   bool         `json:"leanchecker_pass"`
	SandboxEnforced   bool         `json:"sandbox_enforced"`
	SandboxBackend    string       `json:"sandbox_backend,omitempty"`
	ElapsedMS         int64        `json:"elapsed_ms"`
	TimestampUTC      string       `json:"timestamp_utc"`
}

type solutionEntry struct {
	absPath    string
	relPath    string
	moduleName string
	stageRel   string
	content    string
	sha256     string
	loc        int
}

type sandboxSpec struct {
	WorkRoot string
	WorkDir  string
	TmpDir   string
	LeanPath string
	ROBind   []string
	RWBind   []string
	StatusFD int
}

type sandboxFailureError struct {
	detail string
	cause  error
}

func (e *sandboxFailureError) Error() string {
	if e.detail != "" {
		return fmt.Sprintf("bwrap sandbox error: %s", e.detail)
	}
	if e.cause != nil {
		return fmt.Sprintf("bwrap sandbox error: %v", e.cause)
	}
	return "bwrap sandbox error"
}

func (e *sandboxFailureError) Unwrap() error { return e.cause }

func isSandboxError(err error) bool {
	var se *sandboxFailureError
	return errors.As(err, &se)
}

func hasBwrapStderrPrefix(stderr string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "bwrap:") {
			return true
		}
	}
	return false
}

type bwrapStatusDoc struct {
	ChildPID *int `json:"child-pid"`
	ExitCode *int `json:"exit-code"`
}

func parseBwrapStatusFD(raw []byte) (hasChildPID bool, hasExitCode bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var doc bwrapStatusDoc
		if err := dec.Decode(&doc); err != nil {
			break
		}
		if doc.ChildPID != nil && *doc.ChildPID > 0 {
			hasChildPID = true
		}
		if doc.ExitCode != nil {
			hasExitCode = true
		}
	}
	return hasChildPID, hasExitCode
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func countLOC(s string) int {
	if s == "" {
		return 0
	}
	return len(strings.Split(strings.TrimRight(s, "\n"), "\n"))
}

func uniqueSorted(items []string) []string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, it := range items {
		if !seen[it] {
			seen[it] = true
			out = append(out, it)
		}
	}
	sort.Strings(out)
	return out
}

// FindLeanRoot locates verification/lean containing lakefile.toml.
func FindLeanRoot(hint string) (string, error) {
	candidates := []string{}
	if hint != "" {
		candidates = append(candidates, hint)
	}
	if wd, err := os.Getwd(); err == nil {
		dir := wd
		for {
			candidates = append(candidates, filepath.Join(dir, "verification", "lean"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(abs, "lakefile.toml")); err == nil {
			return abs, nil
		}
	}
	return "", errors.New("could not locate verification/lean/lakefile.toml")
}

func resolveToolchainBins(leanRoot string) (leanBin, checkerBin string, err error) {
	elanHome := os.Getenv("ELAN_HOME")
	if elanHome == "" {
		if home, herr := os.UserHomeDir(); herr == nil {
			elanHome = filepath.Join(home, ".elan")
		}
	}
	if tcRaw, terr := os.ReadFile(filepath.Join(leanRoot, "lean-toolchain")); terr == nil {
		tc := strings.TrimSpace(string(tcRaw))
		// leanprover/lean4:v4.35.0-rc2 -> leanprover--lean4---v4.35.0-rc2
		dirName := strings.ReplaceAll(strings.ReplaceAll(tc, "/", "--"), ":", "---")
		tcBinDir := filepath.Join(elanHome, "toolchains", dirName, "bin")
		lCand := filepath.Join(tcBinDir, "lean")
		cCand := filepath.Join(tcBinDir, "leanchecker")
		if _, err1 := os.Stat(lCand); err1 == nil {
			if _, err2 := os.Stat(cCand); err2 == nil {
				return lCand, cCand, nil
			}
		}
	}
	if elanHome != "" {
		lCand := filepath.Join(elanHome, "bin", "lean")
		cCand := filepath.Join(elanHome, "bin", "leanchecker")
		if _, err1 := os.Stat(lCand); err1 == nil {
			if _, err2 := os.Stat(cCand); err2 == nil {
				return lCand, cCand, nil
			}
		}
	}
	lPath, err := exec.LookPath("lean")
	if err != nil {
		return "", "", fmt.Errorf("lean binary not found: %w", err)
	}
	cPath, err := exec.LookPath("leanchecker")
	if err != nil {
		return "", "", fmt.Errorf("leanchecker binary not found: %w", err)
	}
	return lPath, cPath, nil
}

func resolveBwrapBin(override string) (string, error) {
	if override != "" {
		st, err := os.Stat(override)
		if err != nil {
			return "", fmt.Errorf("bwrap sandbox binary unavailable at %s: %w", override, err)
		}
		if st.IsDir() || st.Mode()&0o111 == 0 {
			return "", fmt.Errorf("bwrap sandbox binary not executable: %s", override)
		}
		return override, nil
	}
	if st, err := os.Stat("/usr/bin/bwrap"); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
		return "/usr/bin/bwrap", nil
	}
	p, err := exec.LookPath("bwrap")
	if err != nil {
		return "", fmt.Errorf("mandatory Linux kernel sandbox bwrap not found in PATH: %w", err)
	}
	return p, nil
}

// buildScrubbedEnv constructs a strict offline env-i style environment keeping only
// minimal locale/toolchain keys and an isolated HOME/TMPDIR without leaking host secrets.
func buildScrubbedEnv(leanPath, tmpDir string) []string {
	env := []string{
		"PATH=/usr/bin:/bin",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"LAKE_NO_CACHE=true",
	}
	if v := os.Getenv("LEAN_NUM_THREADS"); v != "" {
		env = append(env, "LEAN_NUM_THREADS="+v)
	}
	if tmpDir != "" {
		env = append(env, "HOME="+tmpDir)
		env = append(env, "TMPDIR="+tmpDir)
	}
	if leanPath != "" {
		env = append(env, "LEAN_PATH="+leanPath)
	}
	return env
}

// buildBwrapArgs constructs the bubblewrap command-line enforcing mount, network,
// IPC, UTS, PID, and scrubbed-env isolation.
func buildBwrapArgs(spec sandboxSpec, bin string, toolArgs ...string) []string {
	args := []string{
		"--unshare-net",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-pid",
		"--die-with-parent",
		"--ro-bind", "/", "/",
		"--dev", "/dev",
		"--proc", "/proc",
		"--tmpfs", "/tmp",
		"--tmpfs", "/var/tmp",
	}
	if spec.StatusFD > 0 {
		args = append(args, "--json-status-fd", strconv.Itoa(spec.StatusFD))
	}
	if spec.WorkRoot != "" &&
		!strings.HasPrefix(spec.WorkRoot, "/tmp/") &&
		!strings.HasPrefix(spec.WorkRoot, "/var/tmp/") {
		args = append(args, "--tmpfs", spec.WorkRoot)
	}
	for _, p := range spec.ROBind {
		if p != "" {
			args = append(args, "--ro-bind", p, p)
		}
	}
	for _, p := range spec.RWBind {
		if p != "" {
			args = append(args, "--bind", p, p)
		}
	}
	args = append(args, "--clearenv")
	pathVal := "/usr/bin:/bin"
	if binDir := filepath.Dir(bin); binDir != "" && binDir != "." && binDir != "/usr/bin" && binDir != "/bin" {
		pathVal = binDir + ":" + pathVal
	}
	args = append(args,
		"--setenv", "PATH", pathVal,
		"--setenv", "LANG", "C.UTF-8",
		"--setenv", "LC_ALL", "C.UTF-8",
		"--setenv", "LAKE_NO_CACHE", "true",
	)
	if spec.TmpDir != "" {
		args = append(args,
			"--setenv", "HOME", spec.TmpDir,
			"--setenv", "TMPDIR", spec.TmpDir,
		)
	}
	if spec.LeanPath != "" {
		args = append(args, "--setenv", "LEAN_PATH", spec.LeanPath)
	}
	if v := os.Getenv("LEAN_NUM_THREADS"); v != "" {
		args = append(args, "--setenv", "LEAN_NUM_THREADS", v)
	}
	if spec.WorkDir != "" {
		args = append(args, "--chdir", spec.WorkDir)
	}
	args = append(args, "--", bin)
	args = append(args, toolArgs...)
	return args
}

func runSandboxedTool(ctx context.Context, bwrapBin string, spec sandboxSpec, bin string, toolArgs ...string) (string, error) {
	statusR, statusW, perr := os.Pipe()
	if perr != nil {
		return "", &sandboxFailureError{detail: "create bwrap status pipe", cause: perr}
	}
	spec.StatusFD = 3
	bwrapArgs := buildBwrapArgs(spec, bin, toolArgs...)
	cmd := exec.CommandContext(ctx, bwrapBin, bwrapArgs...)
	// Scrub the parent process environment passed to bwrap itself as defense-in-depth.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.ExtraFiles = []*os.File{statusW}

	novelty.ProcessGroup(cmd)
	var stdoutBuf, stderrBuf novelty.LimitedBuffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if serr := cmd.Start(); serr != nil {
		_ = statusW.Close()
		_ = statusR.Close()
		if ctx.Err() != nil {
			return "", serr
		}
		return "", &sandboxFailureError{
			detail: fmt.Sprintf("start %s: %v", bwrapBin, serr),
			cause:  serr,
		}
	}
	_ = statusW.Close()

	var statusBytes []byte
	statusDone := make(chan struct{})
	go func() {
		defer close(statusDone)
		statusBytes, _ = io.ReadAll(io.LimitReader(statusR, 2<<20))
		_ = statusR.Close()
	}()

	waitErr := cmd.Wait()
	<-statusDone

	stdoutStr := stdoutBuf.String()
	stderrStr := stderrBuf.String()
	combined := stdoutStr
	if stderrStr != "" {
		if combined != "" && !strings.HasSuffix(combined, "\n") {
			combined += "\n"
		}
		combined += stderrStr
	}

	hasChildPID, hasExitCode := parseBwrapStatusFD(statusBytes)
	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) && ctx.Err() == nil {
			return combined, &sandboxFailureError{
				detail: fmt.Sprintf("bwrap runtime failure: %v", waitErr),
				cause:  waitErr,
			}
		}
		if hasBwrapStderrPrefix(stderrStr) && !hasExitCode {
			return combined, &sandboxFailureError{
				detail: strings.TrimSpace(stderrStr),
				cause:  waitErr,
			}
		}
		if !hasExitCode && ctx.Err() == nil {
			detail := strings.TrimSpace(stderrStr)
			if detail == "" {
				detail = strings.TrimSpace(combined)
			}
			if detail == "" {
				detail = waitErr.Error()
			}
			return combined, &sandboxFailureError{
				detail: fmt.Sprintf("bwrap failed before sandboxed process exit: %s", detail),
				cause:  waitErr,
			}
		}
		return combined, waitErr
	}
	if !hasChildPID || !hasExitCode {
		return combined, &sandboxFailureError{
			detail: "bwrap exited 0 without reporting container lifecycle status on --json-status-fd",
		}
	}
	return combined, nil
}

func buildLeanPath(ctx context.Context, bwrapBin, leanBin, leanRoot, workRoot string, prefixDirs []string, tmpDir string) (string, error) {
	parts := make([]string, 0, len(prefixDirs)+16)
	parts = append(parts, prefixDirs...)
	localBuild := filepath.Join(leanRoot, ".lake", "build", "lib", "lean")
	if st, err := os.Stat(localBuild); err == nil && st.IsDir() {
		parts = append(parts, localBuild)
	}
	pkgsLink := filepath.Join(leanRoot, ".lake", "packages")
	pkgsDir, err := filepath.EvalSymlinks(pkgsLink)
	if err == nil {
		entries, rerr := os.ReadDir(pkgsDir)
		if rerr == nil {
			var names []string
			for _, ent := range entries {
				if ent.IsDir() {
					names = append(names, ent.Name())
				}
			}
			sort.Strings(names)
			for _, name := range names {
				lib := filepath.Join(pkgsDir, name, ".lake", "build", "lib", "lean")
				if st, serr := os.Stat(lib); serr == nil && st.IsDir() {
					parts = append(parts, lib)
				}
			}
		}
	}
	out, err := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  tmpDir,
		TmpDir:   tmpDir,
		RWBind:   []string{tmpDir},
	}, leanBin, "--print-prefix")
	if err != nil {
		return "", fmt.Errorf("sandboxed lean --print-prefix failed: %w (%s)", err, strings.TrimSpace(out))
	}
	sysroot := strings.TrimSpace(out)
	parts = append(parts, filepath.Join(sysroot, "lib", "lean"))
	return strings.Join(parts, string(os.PathListSeparator)), nil
}

// rejectSymlinkChain walks EVERY path component from root down to the leaf (including
// existing ancestors when the leaf does not yet exist) and rejects any symlink component.
func rejectSymlinkChain(p, label string) error {
	if p == "" {
		return fmt.Errorf("%s path is empty", label)
	}
	sep := string(filepath.Separator)
	var cur string
	var parts []string
	if filepath.IsAbs(p) {
		cur = sep
		parts = strings.Split(strings.TrimPrefix(p, sep), sep)
	} else {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("getwd for %s: %w", label, err)
		}
		cur = sep
		for _, seg := range strings.Split(strings.TrimPrefix(wd, sep), sep) {
			if seg == "" || seg == "." {
				continue
			}
			cur = filepath.Join(cur, seg)
			lst, lerr := os.Lstat(cur)
			if lerr != nil {
				return fmt.Errorf("lstat %s ancestor %s: %w", label, cur, lerr)
			}
			if lst.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink forbidden in %s ancestor path: %s", label, cur)
			}
		}
		parts = strings.Split(p, sep)
	}
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		lst, err := os.Lstat(cur)
		if err == nil {
			if lst.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink forbidden in %s path chain: %s", label, cur)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("lstat %s (%s): %w", label, cur, err)
		}
	}
	return nil
}

func ensureNoSymlink(path, label string) (os.FileInfo, error) {
	if err := rejectSymlinkChain(path, label); err != nil {
		return nil, err
	}
	lst, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("lstat %s: %w", label, err)
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlink forbidden at %s (%s)", label, path)
	}
	return lst, nil
}

func ensureContained(rootResolved, targetPath string) error {
	resolved, err := filepath.EvalSymlinks(targetPath)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", targetPath, err)
	}
	rel, err := filepath.Rel(rootResolved, resolved)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escape outside root: %s -> %s", targetPath, resolved)
	}
	return nil
}

func collectSolutionFiles(challengeAbs, solutionAbs string) ([]solutionEntry, error) {
	lst, err := ensureNoSymlink(solutionAbs, "solution")
	if err != nil {
		return nil, err
	}
	if !lst.IsDir() {
		if !lst.Mode().IsRegular() {
			return nil, fmt.Errorf("solution must be a regular file or directory: %s", solutionAbs)
		}
		if filepath.Clean(solutionAbs) == filepath.Clean(challengeAbs) {
			return nil, errors.New("solution file shadows Challenge.lean")
		}
		if strings.EqualFold(filepath.Base(solutionAbs), "Challenge.lean") {
			return nil, errors.New("solution file shadows Challenge.lean")
		}
		raw, err := os.ReadFile(solutionAbs)
		if err != nil {
			return nil, err
		}
		return []solutionEntry{{
			absPath:    solutionAbs,
			relPath:    filepath.Base(solutionAbs),
			moduleName: "Solution",
			stageRel:   "Solution.lean",
			content:    string(raw),
			sha256:     sha256Hex(raw),
			loc:        countLOC(string(raw)),
		}}, nil
	}

	solRootResolved, err := filepath.EvalSymlinks(solutionAbs)
	if err != nil {
		return nil, fmt.Errorf("resolve solution dir: %w", err)
	}

	var relFiles []string
	err = filepath.WalkDir(solutionAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden inside solution directory: %s", path)
		}
		entryInfo, lerr := os.Lstat(path)
		if lerr != nil {
			return lerr
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden inside solution directory: %s", path)
		}
		if d.IsDir() {
			if path != solutionAbs && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".lean") {
			return nil
		}
		if !entryInfo.Mode().IsRegular() {
			return fmt.Errorf("non-regular lean file forbidden in solution: %s", path)
		}
		if cerr := ensureContained(solRootResolved, path); cerr != nil {
			return cerr
		}
		if filepath.Clean(path) == filepath.Clean(challengeAbs) {
			return errors.New("solution directory contains Challenge.lean")
		}
		rel, err := filepath.Rel(solutionAbs, path)
		if err != nil {
			return err
		}
		if strings.EqualFold(filepath.Base(rel), "Challenge.lean") {
			return errors.New("solution directory shadows Challenge.lean")
		}
		relFiles = append(relFiles, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(relFiles) == 0 {
		return nil, errors.New("no .lean files found in solution directory")
	}
	sort.Strings(relFiles)

	// Determine whether a top-level Solution.lean exists and is imported as Solution.Solution.
	contents := make(map[string][]byte, len(relFiles))
	importsSolSol := false
	for _, rel := range relFiles {
		full := filepath.Join(solutionAbs, filepath.FromSlash(rel))
		if _, lerr := ensureNoSymlink(full, rel); lerr != nil {
			return nil, lerr
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		contents[rel] = raw
		for _, imp := range ParseImports(string(raw)) {
			if imp == "Solution.Solution" {
				importsSolSol = true
			}
		}
	}

	entries := make([]solutionEntry, 0, len(relFiles))
	for _, rel := range relFiles {
		raw := contents[rel]
		noExt := strings.TrimSuffix(rel, ".lean")
		var modName, stageRel string
		if rel == "Solution.lean" && !importsSolSol {
			modName = "Solution"
			stageRel = "Solution.lean"
		} else {
			modName = "Solution." + strings.ReplaceAll(noExt, "/", ".")
			stageRel = filepath.Join("Solution", filepath.FromSlash(rel))
		}
		entries = append(entries, solutionEntry{
			absPath:    filepath.Join(solutionAbs, filepath.FromSlash(rel)),
			relPath:    "Solution/" + rel,
			moduleName: modName,
			stageRel:   stageRel,
			content:    string(raw),
			sha256:     sha256Hex(raw),
			loc:        countLOC(string(raw)),
		})
	}
	return entries, nil
}

func writeReceipt(path string, r Receipt) error {
	if path == "" {
		return nil
	}
	if err := rejectSymlinkChain(path, "receipt"); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func displayRelPath(p string) string {
	if wd, err := os.Getwd(); err == nil {
		if abs, aerr := filepath.Abs(p); aerr == nil {
			if rel, rerr := filepath.Rel(wd, abs); rerr == nil && !strings.HasPrefix(rel, "..") {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.Base(p)
}

func copyFileStrict(src, dst string, perm os.FileMode) error {
	if err := rejectSymlinkChain(src, "artifact_src"); err != nil {
		return err
	}
	if err := rejectSymlinkChain(dst, "artifact_dst"); err != nil {
		return err
	}
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return fmt.Errorf("refusing to copy non-regular or symlinked artifact: %s", src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := rejectSymlinkChain(dst, "artifact_dst"); err != nil {
		return err
	}
	return os.WriteFile(dst, data, perm)
}

// Preflight is shared by both CLI front doors and the verifier. The second
// check revalidates policy and freshness without reopening the challenge.
func (o *Options) Preflight(ctx context.Context) (novelty.Authorized, error) {
	params := map[string]any{}
	if o.ChallengeDecl != "" {
		params["challenge_decl"] = o.ChallengeDecl
	}
	a, err := novelty.RequireClearance(ctx, novelty.Request{Config: o.Clearance, Track: o.Track, ProblemID: o.ProblemID, Path: o.ChallengePath, Kind: novelty.Lean, TargetDecl: o.TargetDecl, Snapshot: o.Snapshot, Params: params, VerifyOnly: true})
	if err == nil {
		o.Snapshot = a.Snapshot()
	}
	return a, err
}

// Verify runs the full Zero-Drift Mathlib Lean 4 verification pipeline with
// pre-compilation static screening, full ancestor-chain symlink rejection,
// mandatory Linux kernel sandboxing (`bwrap --unshare-net --die-with-parent`),
// and 3-stage directory isolation (stage_challenge -> stage_solution -> stage_audit).
func Verify(ctx context.Context, opts Options) (Receipt, error) {
	start := time.Now()
	if opts.Timeout <= 0 {
		opts.Timeout = 4 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	receipt := Receipt{
		SchemaVersion: "ar-v6.audit.v1",
		Status:        "rejected",
		ChallengePath: displayRelPath(opts.ChallengePath),
		TargetDecl:    opts.TargetDecl,
		ChallengeDecl: opts.ChallengeDecl,
		Axioms:        []string{},
		SolutionFiles: []FileDigest{},
		TimestampUTC:  time.Now().UTC().Format(time.RFC3339),
	}

	finalize := func(code, detail string, err error) (Receipt, error) {
		receipt.ElapsedMS = time.Since(start).Milliseconds()
		if code != "" {
			receipt.Status = "rejected"
			receipt.FailureCode = code
			receipt.FailureDetail = detail
			if code == "SANDBOX_ERROR" {
				receipt.SandboxEnforced = false
			}
		}
		_ = writeReceipt(opts.ReceiptPath, receipt)
		if err == nil && receipt.Status != "verified" {
			err = fmt.Errorf("verification rejected (%s): %s", code, detail)
		}
		return receipt, err
	}

	if opts.ChallengePath == "" {
		receipt.FailureCode = novelty.ErrMissingTarget.Error()
		return receipt, novelty.ErrMissingTarget
	}
	if opts.SolutionPath == "" || opts.TargetDecl == "" {
		return finalize("COMPILE_ERROR", "challenge, solution, and target are required", nil)
	}
	if !validTargetDeclRe.MatchString(opts.TargetDecl) {
		return finalize("STATEMENT_DRIFT", fmt.Sprintf("invalid target declaration name: %q", opts.TargetDecl), nil)
	}
	if opts.ChallengeDecl != "" && !validTargetDeclRe.MatchString(opts.ChallengeDecl) {
		return finalize("STATEMENT_DRIFT", fmt.Sprintf("invalid challenge declaration name: %q", opts.ChallengeDecl), nil)
	}

	// P1-6: Reject any symlink anywhere in the ancestor chain BEFORE resolving paths.
	if err := rejectSymlinkChain(opts.ChallengePath, "Challenge.lean"); err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}
	if err := rejectSymlinkChain(opts.SolutionPath, "Solution"); err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}
	if opts.ReceiptPath != "" {
		if err := rejectSymlinkChain(opts.ReceiptPath, "receipt"); err != nil {
			return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
		}
	}

	challengeAbs, err := filepath.Abs(opts.ChallengePath)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	solutionAbs, err := filepath.Abs(opts.SolutionPath)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	chalInfo, err := ensureNoSymlink(challengeAbs, "Challenge.lean")
	if errors.Is(err, os.ErrNotExist) {
		receipt.FailureCode = novelty.ErrMissingTarget.Error()
		return receipt, novelty.ErrMissingTarget
	}
	if err != nil {
		if strings.Contains(err.Error(), "symlink forbidden") {
			return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
		}
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if !chalInfo.Mode().IsRegular() {
		return finalize("FORBIDDEN_CONSTRUCT", "Challenge.lean must be a regular file", nil)
	}

	authorized, err := opts.Preflight(ctx)
	if err != nil {
		receipt.FailureCode = "BLOCKED_CLEARANCE"
		if errors.Is(err, novelty.ErrMissingTarget) {
			receipt.FailureCode = err.Error()
		}
		return receipt, err
	}
	if authorized.Archive() {
		receipt.Outcome = "archive_replay"
	}
	challengeBytes := authorized.Bytes()
	receipt.ChallengeSHA256 = authorized.Snapshot().Digest()

	solEntries, err := collectSolutionFiles(challengeAbs, solutionAbs)
	if err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}

	staticSorryTotal := 0
	var staticForbidden []string
	byMod := make(map[string]solutionEntry, len(solEntries))
	depGraph := make(map[string][]string, len(solEntries))
	for _, ent := range solEntries {
		receipt.SolutionFiles = append(receipt.SolutionFiles, FileDigest{
			Path:   ent.relPath,
			SHA256: ent.sha256,
			LOC:    ent.loc,
		})
		sc, forb := ScanStaticForbidden(ent.content)
		staticSorryTotal += sc
		staticForbidden = append(staticForbidden, forb...)
		byMod[ent.moduleName] = ent
		depGraph[ent.moduleName] = ParseImports(ent.content)
	}
	receipt.SorryCount = staticSorryTotal

	// P0-1 & P1-5: Enforce static forbidden-construct & sorry screening BEFORE ANY lean invocation.
	if staticSorryTotal > 0 {
		return finalize("SORRY_DETECTED", "sorry/admit token detected in solution files before compilation", nil)
	}
	if len(staticForbidden) > 0 {
		return finalize("FORBIDDEN_CONSTRUCT", "forbidden constructs detected before compilation: "+strings.Join(uniqueSorted(staticForbidden), ", "), nil)
	}

	order, err := TopoSortModules(depGraph)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	// P0-1: Mandatory Linux kernel sandbox (`bwrap --unshare-net --die-with-parent`) — fail closed if missing.
	bwrapBin, err := resolveBwrapBin(opts.BwrapPath)
	if err != nil {
		return finalize("SANDBOX_ERROR", err.Error(), err)
	}

	leanRoot, err := FindLeanRoot(opts.LeanRoot)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	leanBin, checkerBin, err := resolveToolchainBins(leanRoot)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	workRootRaw, err := os.MkdirTemp("", "ar-v6-verify-")
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	workRoot := workRootRaw
	if evalRoot, eerr := filepath.EvalSymlinks(workRootRaw); eerr == nil {
		workRoot = evalRoot
	}
	stageChallengeDir := filepath.Join(workRoot, "stage_challenge")
	stageSolutionDir := filepath.Join(workRoot, "stage_solution")
	stageAuditDir := filepath.Join(workRoot, "stage_audit")

	challengeSrcDir := filepath.Join(stageChallengeDir, "src")
	challengeOleanDir := filepath.Join(stageChallengeDir, "olean")
	challengeTmpDir := filepath.Join(stageChallengeDir, "tmp")

	solSrcDir := filepath.Join(stageSolutionDir, "src")
	solChallengeRODir := filepath.Join(stageSolutionDir, "ro_challenge")
	solOleanDir := filepath.Join(stageSolutionDir, "olean")
	solTmpDir := filepath.Join(stageSolutionDir, "tmp")

	auditSrcDir := filepath.Join(stageAuditDir, "src")
	auditOleanDir := filepath.Join(stageAuditDir, "olean")
	auditTmpDir := filepath.Join(stageAuditDir, "tmp")

	defer func() {
		_ = os.Chmod(solChallengeRODir, 0o700)
		_ = os.RemoveAll(workRoot)
	}()

	for _, d := range []string{
		challengeSrcDir, challengeOleanDir, challengeTmpDir,
		solSrcDir, solChallengeRODir, solOleanDir, solTmpDir,
		auditSrcDir, auditOleanDir, auditTmpDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return finalize("COMPILE_ERROR", err.Error(), err)
		}
	}

	verOut, verr := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  challengeTmpDir,
		TmpDir:   challengeTmpDir,
		RWBind:   []string{challengeTmpDir},
	}, leanBin, "--version")
	if verr != nil {
		return finalize("SANDBOX_ERROR", fmt.Sprintf("bwrap sandbox probe failed: %s", strings.TrimSpace(verOut)), verr)
	}
	receipt.LeanVersion = strings.TrimSpace(verOut)
	receipt.SandboxEnforced = true
	receipt.SandboxBackend = sandboxBackendBwrap

	// STAGE 1: Compile immutable Challenge.lean inside bwrap (--unshare-net, RO src, RW challenge olean/tmp only).
	challengeLeanPath, err := buildLeanPath(ctx, bwrapBin, leanBin, leanRoot, workRoot, []string{challengeOleanDir}, challengeTmpDir)
	if err != nil {
		if isSandboxError(err) {
			return finalize("SANDBOX_ERROR", err.Error(), err)
		}
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	stageChallengeFile, err := authorized.MaterializeImmutableTarget(challengeSrcDir)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	challengeSrcDir = filepath.Dir(stageChallengeFile)
	trustedChallengeOlean := filepath.Join(challengeOleanDir, "Challenge.olean")
	if out, cerr := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  challengeSrcDir,
		TmpDir:   challengeTmpDir,
		LeanPath: challengeLeanPath,
		ROBind:   []string{challengeSrcDir},
		RWBind:   []string{challengeOleanDir, challengeTmpDir},
	}, leanBin, "--root="+challengeSrcDir, "-o", trustedChallengeOlean, stageChallengeFile); cerr != nil {
		if isSandboxError(cerr) {
			return finalize("SANDBOX_ERROR", fmt.Sprintf("Challenge.lean sandbox failure: %s", strings.TrimSpace(out)), cerr)
		}
		return finalize("COMPILE_ERROR", fmt.Sprintf("Challenge.lean failed to compile: %s", strings.TrimSpace(out)), cerr)
	}
	trustedChallengeOleanBytes, err := os.ReadFile(trustedChallengeOlean)
	if err != nil {
		return finalize("COMPILE_ERROR", fmt.Sprintf("read trusted Challenge.olean: %v", err), err)
	}
	trustedChallengeOleanHash := sha256Hex(trustedChallengeOleanBytes)

	// STAGE 2: Compile untrusted Solution/ inside bwrap (--unshare-net, --ro-bind / /,
	// --ro-bind ro_challenge, --ro-bind solSrcDir, --bind solOleanDir/solTmpDir ONLY; stage_challenge invisible!).
	if err := os.WriteFile(filepath.Join(solChallengeRODir, "Challenge.lean"), challengeBytes, 0o444); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if err := os.WriteFile(filepath.Join(solChallengeRODir, "Challenge.olean"), trustedChallengeOleanBytes, 0o444); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if err := os.Chmod(solChallengeRODir, 0o555); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	// ro_challenge appears BEFORE solOleanDir so untrusted Solution cannot shadow Challenge.olean.
	solLeanPath, err := buildLeanPath(ctx, bwrapBin, leanBin, leanRoot, workRoot, []string{solChallengeRODir, solOleanDir}, solTmpDir)
	if err != nil {
		if isSandboxError(err) {
			return finalize("SANDBOX_ERROR", err.Error(), err)
		}
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	// Stage all untrusted Solution sources into solSrcDir BEFORE entering sandbox.
	for _, mod := range order {
		ent := byMod[mod]
		dst := filepath.Join(solSrcDir, ent.stageRel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return finalize("COMPILE_ERROR", err.Error(), err)
		}
		if err := os.WriteFile(dst, []byte(ent.content), 0o444); err != nil {
			return finalize("COMPILE_ERROR", err.Error(), err)
		}
	}

	compilerSorryWarnings := 0
	for _, mod := range order {
		ent := byMod[mod]
		dst := filepath.Join(solSrcDir, ent.stageRel)
		olean := filepath.Join(solOleanDir, strings.ReplaceAll(mod, ".", string(filepath.Separator))+".olean")
		if err := os.MkdirAll(filepath.Dir(olean), 0o755); err != nil {
			return finalize("COMPILE_ERROR", err.Error(), err)
		}
		out, cerr := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
			WorkRoot: workRoot,
			WorkDir:  solSrcDir,
			TmpDir:   solTmpDir,
			LeanPath: solLeanPath,
			ROBind:   []string{solSrcDir, solChallengeRODir},
			RWBind:   []string{solOleanDir, solTmpDir},
		}, leanBin, "--root="+solSrcDir, "-o", olean, dst)
		if strings.Contains(out, "declaration uses 'sorry'") {
			compilerSorryWarnings += strings.Count(out, "declaration uses 'sorry'")
		}
		if cerr != nil {
			if isSandboxError(cerr) {
				return finalize("SANDBOX_ERROR", fmt.Sprintf("%s sandbox failure: %s", mod, strings.TrimSpace(out)), cerr)
			}
			return finalize("COMPILE_ERROR", fmt.Sprintf("%s failed to compile: %s", mod, strings.TrimSpace(out)), cerr)
		}
	}
	if compilerSorryWarnings > receipt.SorryCount {
		receipt.SorryCount = compilerSorryWarnings
	}

	// STAGE 3: Copy ONLY the original immutable Challenge.olean (from stage_challenge/)
	// plus the expected Solution/*.olean artifacts into fresh stage_audit/, then run
	// V6Audit.lean and leanchecker inside bwrap with stage_audit/olean mounted strictly READ-ONLY.
	auditChallengeOlean := filepath.Join(auditOleanDir, "Challenge.olean")
	if err := os.WriteFile(auditChallengeOlean, trustedChallengeOleanBytes, 0o444); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	for _, mod := range order {
		if strings.EqualFold(mod, "Challenge") {
			return finalize("FORBIDDEN_CONSTRUCT", "solution module shadows Challenge", nil)
		}
		relOlean := strings.ReplaceAll(mod, ".", string(filepath.Separator)) + ".olean"
		srcOlean := filepath.Join(solOleanDir, relOlean)
		dstOlean := filepath.Join(auditOleanDir, relOlean)
		if err := copyFileStrict(srcOlean, dstOlean, 0o444); err != nil {
			if strings.Contains(err.Error(), "symlink") {
				return finalize("FORBIDDEN_CONSTRUCT", fmt.Sprintf("symlinked %s olean artifact forbidden: %v", mod, err), err)
			}
			return finalize("COMPILE_ERROR", fmt.Sprintf("stage %s olean into audit dir: %v", mod, err), err)
		}
	}

	auditLeanPath, err := buildLeanPath(ctx, bwrapBin, leanBin, leanRoot, workRoot, []string{auditOleanDir}, auditTmpDir)
	if err != nil {
		if isSandboxError(err) {
			return finalize("SANDBOX_ERROR", err.Error(), err)
		}
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	var impLines, modNameLits []string
	for _, mod := range order {
		impLines = append(impLines, "import "+mod)
		modNameLits = append(modNameLits, "`"+mod)
	}
	auditSrc := strings.ReplaceAll(auditTemplate, "{{SOLUTION_IMPORTS}}", strings.Join(impLines, "\n"))
	auditSrc = strings.ReplaceAll(auditSrc, "{{SOLUTION_MODULE_NAMES}}", strings.Join(modNameLits, ", "))
	auditSrc = strings.ReplaceAll(auditSrc, "{{TARGET_DECL}}", opts.TargetDecl)
	auditSrc = strings.ReplaceAll(auditSrc, "{{CHALLENGE_DECL}}", opts.ChallengeDecl)

	stageAuditFile := filepath.Join(auditSrcDir, "V6Audit.lean")
	if err := os.WriteFile(stageAuditFile, []byte(auditSrc), 0o444); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	auditSpec := sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  auditSrcDir,
		TmpDir:   auditTmpDir,
		LeanPath: auditLeanPath,
		ROBind:   []string{auditSrcDir, auditOleanDir},
		RWBind:   []string{auditTmpDir},
	}
	auditOut, auditErr := runSandboxedTool(ctx, bwrapBin, auditSpec, leanBin, "--root="+auditSrcDir, stageAuditFile)
	if auditErr != nil && isSandboxError(auditErr) {
		return finalize("SANDBOX_ERROR", fmt.Sprintf("V6Audit sandbox failure: %s", strings.TrimSpace(auditOut)), auditErr)
	}
	if rejectCode, rejectDetail := parseReject(auditOut); rejectCode != "" {
		if rejectCode == "SORRY_DETECTED" && receipt.SorryCount == 0 {
			receipt.SorryCount = 1
		}
		return finalize(rejectCode, rejectDetail, nil)
	}
	if auditErr != nil {
		return finalize("COMPILE_ERROR", fmt.Sprintf("V6Audit failed: %s", strings.TrimSpace(auditOut)), auditErr)
	}
	proofDecl, goalDecl, axioms, ok := parseAuditOK(auditOut)
	if !ok {
		return finalize("COMPILE_ERROR", fmt.Sprintf("missing V6_AUDIT_OK marker in output: %s", strings.TrimSpace(auditOut)), nil)
	}
	if proofDecl == "" || goalDecl == "" {
		return finalize("COMPILE_ERROR", fmt.Sprintf("V6_AUDIT_OK missing resolved declaration names: %s", strings.TrimSpace(auditOut)), nil)
	}
	receipt.ResolvedProofDecl = proofDecl
	receipt.ResolvedGoalDecl = goalDecl
	if receipt.ChallengeDecl == "" {
		receipt.ChallengeDecl = goalDecl
	}
	receipt.Axioms = axioms
	receipt.ComparatorPass = true

	if receipt.SorryCount > 0 {
		return finalize("SORRY_DETECTED", "sorry/admit detected in solution compilation", nil)
	}

	// Independent kernel replay via leanchecker inside bwrap against read-only stage_audit/olean.
	checkMods := append([]string{"Challenge"}, order...)
	if out, lerr := runSandboxedTool(ctx, bwrapBin, auditSpec, checkerBin, checkMods...); lerr != nil {
		if isSandboxError(lerr) {
			return finalize("SANDBOX_ERROR", fmt.Sprintf("leanchecker sandbox failure on %v: %s", checkMods, strings.TrimSpace(out)), lerr)
		}
		return finalize("LEANCHECKER_FAILED", fmt.Sprintf("leanchecker failed on %v: %s", checkMods, strings.TrimSpace(out)), lerr)
	}
	if afterBytes, rerr := os.ReadFile(auditChallengeOlean); rerr != nil || sha256Hex(afterBytes) != trustedChallengeOleanHash {
		return finalize("FORBIDDEN_CONSTRUCT", "immutable Challenge.olean integrity check failed", rerr)
	}
	receipt.LeancheckerPass = true
	receipt.Status = "verified"
	receipt.FailureCode = ""
	receipt.ElapsedMS = time.Since(start).Milliseconds()
	if err := writeReceipt(opts.ReceiptPath, receipt); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func parseReject(out string) (code, detail string) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "V6_REJECT:") {
			rest := strings.TrimPrefix(line, "V6_REJECT:")
			parts := strings.SplitN(rest, ":", 2)
			if len(parts) == 2 {
				return parts[0], parts[1]
			}
			return parts[0], rest
		}
	}
	return "", ""
}

func parseAuditOK(out string) (proofDecl, goalDecl string, axioms []string, ok bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "V6_AUDIT_OK|") {
			continue
		}
		fields := strings.Split(strings.TrimPrefix(line, "V6_AUDIT_OK|"), "|")
		axioms = []string{}
		for _, f := range fields {
			if v, has := strings.CutPrefix(f, "proof="); has {
				proofDecl = v
			} else if v, has := strings.CutPrefix(f, "goal="); has {
				goalDecl = v
			} else if v, has := strings.CutPrefix(f, "axioms="); has && v != "" {
				axioms = strings.Split(v, ",")
			}
		}
		return proofDecl, goalDecl, axioms, true
	}
	return "", "", nil, false
}
