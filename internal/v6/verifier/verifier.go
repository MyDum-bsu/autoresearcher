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
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed auditor.lean
var auditorSource string

const (
	sandboxBackendBwrap = "bwrap-unshare-net"
	maxLeanSourceBytes  = 32 << 20
	maxOleanBytes       = 128 << 20
	maxToolOutputBytes  = 2 << 20
)

var (
	validTargetDeclRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)*$`)
	validLeanThreadsRe = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)
	atomicTmpCounter   atomic.Uint64
)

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
	info       os.FileInfo
}

type sandboxSpec struct {
	WorkRoot string
	WorkDir  string
	TmpDir   string
	LeanPath string
	Sysroot  string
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

type outputLimitError struct {
	cause error
}

func (e *outputLimitError) Error() string { return "output_limit_exceeded" }
func (e *outputLimitError) Unwrap() error { return e.cause }

func isOutputLimitError(err error) bool {
	var oe *outputLimitError
	return errors.As(err, &oe)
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

func dedupNonEmpty(items []string) []string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, it := range items {
		if it == "" {
			continue
		}
		cleaned := filepath.Clean(it)
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}
	return out
}

func sanitizeLeanNumThreads(v string) (string, bool) {
	if validLeanThreadsRe.MatchString(v) {
		return v, true
	}
	return "", false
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

func isForbiddenHostBind(p string) bool {
	if p == "" {
		return true
	}
	cleaned := filepath.Clean(p)
	if cleaned == "/" || cleaned == "/home" || cleaned == "/etc" || cleaned == "/root" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cleanHome := filepath.Clean(home)
		if cleaned == cleanHome {
			return true
		}
		if elan := filepath.Join(cleanHome, ".elan"); cleaned == elan {
			return true
		}
	}
	if elanEnv := os.Getenv("ELAN_HOME"); elanEnv != "" && cleaned == filepath.Clean(elanEnv) {
		return true
	}
	return false
}

func resolveToolchainDirForBin(leanBin string) (string, error) {
	realLean, err := filepath.EvalSymlinks(leanBin)
	if err != nil {
		realLean = leanBin
	}
	realLean, err = filepath.Abs(realLean)
	if err != nil {
		return "", err
	}
	// Typical layout: <toolchainDir>/bin/lean with <toolchainDir>/lib/lean.
	binDir := filepath.Dir(realLean)
	tcDir := filepath.Clean(filepath.Dir(binDir))
	if tcDir == "/usr" || tcDir == "/" {
		return "", nil
	}
	if isForbiddenHostBind(tcDir) {
		return "", fmt.Errorf("refusing to bind broad host directory %q for lean toolchain", tcDir)
	}
	if st, serr := os.Stat(filepath.Join(tcDir, "lib", "lean")); serr == nil && st.IsDir() {
		return tcDir, nil
	}
	return "", fmt.Errorf("resolved lean binary %q is not inside a standalone toolchain subtree (missing %s/lib/lean)", realLean, tcDir)
}

func resolveToolchainBins(leanRoot string) (leanBin, checkerBin, toolchainDir string, err error) {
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
				return finalizeToolchainBins(lCand, cCand)
			}
		}
	}
	if elanHome != "" {
		lCand := filepath.Join(elanHome, "bin", "lean")
		cCand := filepath.Join(elanHome, "bin", "leanchecker")
		if _, err1 := os.Stat(lCand); err1 == nil {
			if _, err2 := os.Stat(cCand); err2 == nil {
				return finalizeToolchainBins(lCand, cCand)
			}
		}
	}
	lPath, err := exec.LookPath("lean")
	if err != nil {
		return "", "", "", fmt.Errorf("lean binary not found: %w", err)
	}
	cPath, err := exec.LookPath("leanchecker")
	if err != nil {
		return "", "", "", fmt.Errorf("leanchecker binary not found: %w", err)
	}
	return finalizeToolchainBins(lPath, cPath)
}

func finalizeToolchainBins(lCand, cCand string) (leanBin, checkerBin, toolchainDir string, err error) {
	realLean, err := filepath.EvalSymlinks(lCand)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve lean binary %s: %w", lCand, err)
	}
	realChecker, err := filepath.EvalSymlinks(cCand)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve leanchecker binary %s: %w", cCand, err)
	}
	tcDir, err := resolveToolchainDirForBin(realLean)
	if err != nil {
		return "", "", "", err
	}
	return realLean, realChecker, tcDir, nil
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

func appendHostRootLayoutArgs(args []string) []string {
	args = append(args, "--ro-bind", "/usr", "/usr")
	for _, p := range []string{"/bin", "/lib", "/lib64"} {
		st, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if st.Mode()&os.ModeSymlink != 0 {
			if target, rerr := os.Readlink(p); rerr == nil && target != "" {
				args = append(args, "--symlink", target, p)
			}
			continue
		}
		if st.IsDir() {
			args = append(args, "--ro-bind", p, p)
		}
	}
	args = append(args,
		"--ro-bind-try", "/etc/ld.so.cache", "/etc/ld.so.cache",
		"--ro-bind-try", "/etc/ld.so.conf", "/etc/ld.so.conf",
	)
	return args
}

// buildBwrapArgs constructs the minimal-root bubblewrap command-line enforcing mount,
// network, IPC, UTS, PID, session, and scrubbed-env isolation without exposing host
// directories such as /home, $HOME, /etc, or the repository checkout.
func buildBwrapArgs(spec sandboxSpec, bin string, toolArgs ...string) []string {
	args := []string{
		"--unshare-net",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-pid",
		"--die-with-parent",
		"--new-session",
		"--tmpfs", "/",
	}
	args = appendHostRootLayoutArgs(args)
	args = append(args,
		"--dev", "/dev",
		"--proc", "/proc",
		"--tmpfs", "/tmp",
		"--tmpfs", "/var/tmp",
	)
	if spec.StatusFD > 0 {
		args = append(args, "--json-status-fd", strconv.Itoa(spec.StatusFD))
	}
	for _, p := range dedupNonEmpty(spec.ROBind) {
		if !isForbiddenHostBind(p) {
			args = append(args, "--ro-bind", p, p)
		}
	}
	for _, p := range dedupNonEmpty(spec.RWBind) {
		if !isForbiddenHostBind(p) {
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
	if spec.Sysroot != "" {
		args = append(args, "--setenv", "LEAN_SYSROOT", spec.Sysroot)
	}
	if v, ok := sanitizeLeanNumThreads(os.Getenv("LEAN_NUM_THREADS")); ok {
		args = append(args, "--setenv", "LEAN_NUM_THREADS", v)
	}
	if spec.WorkDir != "" {
		args = append(args, "--chdir", spec.WorkDir)
	}
	args = append(args, "--", bin)
	args = append(args, toolArgs...)
	return args
}

type cappedOutputBuffer struct {
	limit      int
	b          bytes.Buffer
	overflow   atomic.Bool
	onOverflow func()
}

func (w *cappedOutputBuffer) Write(p []byte) (int, error) {
	if w.overflow.Load() {
		return len(p), nil
	}
	rem := w.limit - w.b.Len()
	if len(p) > rem {
		if rem > 0 {
			_, _ = w.b.Write(p[:rem])
		}
		if w.overflow.CompareAndSwap(false, true) && w.onOverflow != nil {
			w.onOverflow()
		}
		return len(p), nil
	}
	return w.b.Write(p)
}

func (w *cappedOutputBuffer) String() string { return w.b.String() }
func (w *cappedOutputBuffer) Overflow() bool { return w.overflow.Load() }

func runSandboxedTool(ctx context.Context, bwrapBin string, spec sandboxSpec, bin string, toolArgs ...string) (string, error) {
	statusR, statusW, perr := os.Pipe()
	if perr != nil {
		return "", &sandboxFailureError{detail: "create bwrap status pipe", cause: perr}
	}
	cmdCtx, cmdCancel := context.WithCancel(ctx)
	defer cmdCancel()

	spec.StatusFD = 3
	bwrapArgs := buildBwrapArgs(spec, bin, toolArgs...)
	cmd := exec.CommandContext(cmdCtx, bwrapBin, bwrapArgs...)
	// Scrub the parent process environment passed to bwrap itself as defense-in-depth.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.ExtraFiles = []*os.File{statusW}

	novelty.ProcessGroup(cmd)
	stdoutBuf := cappedOutputBuffer{limit: maxToolOutputBytes, onOverflow: cmdCancel}
	stderrBuf := cappedOutputBuffer{limit: maxToolOutputBytes, onOverflow: cmdCancel}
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

	if stdoutBuf.Overflow() || stderrBuf.Overflow() {
		if !hasBwrapStderrPrefix(stderrStr) {
			return combined, &outputLimitError{cause: waitErr}
		}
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

func collectMathlibOleanDirs(leanRoot string) []string {
	var dirs []string
	localBuild := filepath.Join(leanRoot, ".lake", "build", "lib", "lean")
	if resolved, err := filepath.EvalSymlinks(localBuild); err == nil {
		if st, serr := os.Stat(resolved); serr == nil && st.IsDir() && !isForbiddenHostBind(resolved) {
			dirs = append(dirs, resolved)
		}
	}
	pkgsLink := filepath.Join(leanRoot, ".lake", "packages")
	pkgsDir, err := filepath.EvalSymlinks(pkgsLink)
	if err != nil {
		return dirs
	}
	entries, rerr := os.ReadDir(pkgsDir)
	if rerr != nil {
		return dirs
	}
	var names []string
	for _, ent := range entries {
		if ent.IsDir() {
			names = append(names, ent.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		lib := filepath.Join(pkgsDir, name, ".lake", "build", "lib", "lean")
		if resolved, eerr := filepath.EvalSymlinks(lib); eerr == nil {
			if st, serr := os.Stat(resolved); serr == nil && st.IsDir() && !isForbiddenHostBind(resolved) {
				dirs = append(dirs, resolved)
			}
		}
	}
	return dedupNonEmpty(dirs)
}

func buildLeanPath(ctx context.Context, bwrapBin, leanBin, toolchainDir, leanRoot, workRoot string, prefixDirs []string, tmpDir string) (leanPath, sysroot string, oleanDirs []string, err error) {
	mathlibDirs := collectMathlibOleanDirs(leanRoot)
	parts := make([]string, 0, len(prefixDirs)+len(mathlibDirs)+1)
	parts = append(parts, prefixDirs...)
	parts = append(parts, mathlibDirs...)

	var roBinds []string
	if toolchainDir != "" {
		roBinds = append(roBinds, toolchainDir)
	}
	out, rerr := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  tmpDir,
		TmpDir:   tmpDir,
		ROBind:   roBinds,
		RWBind:   []string{tmpDir},
	}, leanBin, "--print-prefix")
	if rerr != nil {
		return "", "", nil, fmt.Errorf("sandboxed lean --print-prefix failed: %w (%s)", rerr, strings.TrimSpace(out))
	}
	sysroot = strings.TrimSpace(out)
	parts = append(parts, filepath.Join(sysroot, "lib", "lean"))
	return strings.Join(parts, string(os.PathListSeparator)), sysroot, mathlibDirs, nil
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

func openRegularNoFollowStat(path, label string) (os.FileInfo, error) {
	if err := rejectSymlinkChain(path, label); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile(filepath.Base(abs), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("symlink forbidden at %s (%s)", label, path)
		}
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return st, nil
}

func readRegularFileNoFollow(path string, maxBytes int64, label string) ([]byte, os.FileInfo, error) {
	if err := rejectSymlinkChain(path, label); err != nil {
		return nil, nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return readFileFromRootNoFollow(root, filepath.Base(abs), maxBytes, label)
}

func readFileFromRootNoFollow(root *os.Root, rel string, maxBytes int64, label string) ([]byte, os.FileInfo, error) {
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, nil, fmt.Errorf("symlink forbidden at %s (%s)", label, rel)
		}
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("non-regular file forbidden at %s (%s)", label, rel)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, fmt.Errorf("%s exceeds max allowed size (%d bytes)", label, maxBytes)
	}
	return data, st, nil
}

func openParentRootForWrite(absPath, label string) (*os.Root, string, error) {
	if err := rejectSymlinkChain(absPath, label); err != nil {
		return nil, "", err
	}
	dir := filepath.Dir(absPath)
	base := filepath.Base(absPath)

	var missing []string
	cur := dir
	for {
		st, err := os.Lstat(cur)
		if err == nil {
			if st.Mode()&os.ModeSymlink != 0 {
				return nil, "", fmt.Errorf("symlink forbidden in %s ancestor: %s", label, cur)
			}
			if !st.IsDir() {
				return nil, "", fmt.Errorf("%s ancestor is not a directory: %s", label, cur)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil, "", fmt.Errorf("no existing ancestor directory for %s", absPath)
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}

	root, err := os.OpenRoot(cur)
	if err != nil {
		return nil, "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		seg := missing[i]
		if merr := root.Mkdir(seg, 0o755); merr != nil && !errors.Is(merr, os.ErrExist) {
			_ = root.Close()
			return nil, "", merr
		}
		st, lerr := root.Lstat(seg)
		if lerr != nil {
			_ = root.Close()
			return nil, "", lerr
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			_ = root.Close()
			return nil, "", fmt.Errorf("symlink or non-directory encountered creating %s parent: %s", label, seg)
		}
		next, oerr := root.OpenRoot(seg)
		_ = root.Close()
		if oerr != nil {
			return nil, "", oerr
		}
		root = next
	}
	return root, base, nil
}

func writeFileAtomicRoot(path string, data []byte, perm os.FileMode, label string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	root, base, err := openParentRootForWrite(abs, label)
	if err != nil {
		return err
	}
	defer root.Close()

	if st, lerr := root.Lstat(base); lerr == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden at %s (%s)", label, path)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("refusing to overwrite non-regular %s (%s)", label, path)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return lerr
	}

	seq := atomicTmpCounter.Add(1)
	tmpName := fmt.Sprintf(".%s.tmp.%d.%d.%d", base, os.Getpid(), time.Now().UnixNano(), seq)
	f, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, perm)
	if err != nil {
		return err
	}
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		return werr
	}
	if cerr := f.Close(); cerr != nil {
		_ = root.Remove(tmpName)
		return cerr
	}
	if rerr := root.Rename(tmpName, base); rerr != nil {
		_ = root.Remove(tmpName)
		return rerr
	}
	return nil
}

func resolveCanonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	var tail []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...)), nil
		}
	}
}

func pathContains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func ensurePathsDisjoint(receiptPath, inputPath, inputLabel string, checkWalkSameFile bool) error {
	if receiptPath == "" || inputPath == "" {
		return nil
	}
	outAbs, err := filepath.Abs(receiptPath)
	if err != nil {
		return err
	}
	inAbs, err := filepath.Abs(inputPath)
	if err != nil {
		return err
	}
	if pathContains(inAbs, outAbs) || pathContains(outAbs, inAbs) {
		return fmt.Errorf("receipt path %q overlaps %s %q", receiptPath, inputLabel, inputPath)
	}
	outCanon, cerr := resolveCanonicalPath(outAbs)
	inCanon, ierr := resolveCanonicalPath(inAbs)
	if cerr == nil && ierr == nil {
		if pathContains(inCanon, outCanon) || pathContains(outCanon, inCanon) {
			return fmt.Errorf("receipt path %q overlaps %s %q", receiptPath, inputLabel, inputPath)
		}
	}
	outInfo, oerr := os.Lstat(outAbs)
	if oerr != nil {
		return nil
	}
	if inInfo, serr := os.Lstat(inAbs); serr == nil && os.SameFile(outInfo, inInfo) {
		return fmt.Errorf("receipt path %q is hardlinked to %s %q", receiptPath, inputLabel, inputPath)
	}
	if !checkWalkSameFile {
		return nil
	}
	inInfo, serr := os.Lstat(inAbs)
	if serr != nil || !inInfo.IsDir() {
		return nil
	}
	var linkErr error
	_ = filepath.WalkDir(inAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, ierr := os.Lstat(p); ierr == nil && os.SameFile(outInfo, info) {
			linkErr = fmt.Errorf("receipt path %q is hardlinked to %s file %q", receiptPath, inputLabel, p)
			return filepath.SkipAll
		}
		return nil
	})
	return linkErr
}

func checkReceiptAgainstSolutionEntries(receiptPath string, entries []solutionEntry) error {
	if receiptPath == "" {
		return nil
	}
	outAbs, err := filepath.Abs(receiptPath)
	if err != nil {
		return err
	}
	outInfo, oerr := os.Lstat(outAbs)
	for _, ent := range entries {
		if filepath.Clean(outAbs) == filepath.Clean(ent.absPath) {
			return fmt.Errorf("receipt path %q overlaps solution file %q", receiptPath, ent.absPath)
		}
		if oerr == nil && ent.info != nil && os.SameFile(outInfo, ent.info) {
			return fmt.Errorf("receipt path %q is hardlinked to solution file %q", receiptPath, ent.absPath)
		}
	}
	return nil
}

func validateReceiptDisjoint(opts Options) error {
	if opts.ReceiptPath == "" {
		return nil
	}
	if err := rejectSymlinkChain(opts.ReceiptPath, "receipt"); err != nil {
		return err
	}
	if err := ensurePathsDisjoint(opts.ReceiptPath, opts.ChallengePath, "Challenge.lean", false); err != nil {
		return err
	}
	if err := ensurePathsDisjoint(opts.ReceiptPath, opts.SolutionPath, "Solution", true); err != nil {
		return err
	}
	if opts.LeanRoot != "" {
		if err := ensurePathsDisjoint(opts.ReceiptPath, opts.LeanRoot, "LeanRoot", false); err != nil {
			return err
		}
	}
	if leanRoot, err := FindLeanRoot(opts.LeanRoot); err == nil {
		if err := ensurePathsDisjoint(opts.ReceiptPath, leanRoot, "LeanRoot", false); err != nil {
			return err
		}
	}
	return nil
}

func collectSolutionFiles(challengeAbs string, chalInfo os.FileInfo, solutionAbs string) ([]solutionEntry, error) {
	if err := rejectSymlinkChain(solutionAbs, "Solution"); err != nil {
		return nil, err
	}
	lst, err := os.Lstat(solutionAbs)
	if err != nil {
		return nil, fmt.Errorf("lstat solution: %w", err)
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlink forbidden at solution (%s)", solutionAbs)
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
		raw, st, rerr := readRegularFileNoFollow(solutionAbs, maxLeanSourceBytes, "solution")
		if rerr != nil {
			return nil, rerr
		}
		if chalInfo != nil && os.SameFile(st, chalInfo) {
			return nil, errors.New("solution file shadows Challenge.lean")
		}
		return []solutionEntry{{
			absPath:    solutionAbs,
			relPath:    filepath.Base(solutionAbs),
			moduleName: "Solution",
			stageRel:   "Solution.lean",
			content:    string(raw),
			sha256:     sha256Hex(raw),
			loc:        countLOC(string(raw)),
			info:       st,
		}}, nil
	}

	solRoot, err := os.OpenRoot(solutionAbs)
	if err != nil {
		return nil, fmt.Errorf("open solution root: %w", err)
	}
	defer solRoot.Close()

	var relFiles []string
	contents := make(map[string][]byte)
	infos := make(map[string]os.FileInfo)
	err = fs.WalkDir(solRoot.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden inside solution directory: %s", rel)
		}
		entryInfo, lerr := solRoot.Lstat(rel)
		if lerr != nil {
			return lerr
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink forbidden inside solution directory: %s", rel)
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".lean") {
			return nil
		}
		if !entryInfo.Mode().IsRegular() {
			return fmt.Errorf("non-regular lean file forbidden in solution: %s", rel)
		}
		fullPath := filepath.Join(solutionAbs, filepath.FromSlash(rel))
		if filepath.Clean(fullPath) == filepath.Clean(challengeAbs) {
			return errors.New("solution directory contains Challenge.lean")
		}
		if strings.EqualFold(filepath.Base(rel), "Challenge.lean") {
			return errors.New("solution directory shadows Challenge.lean")
		}
		raw, st, rerr := readFileFromRootNoFollow(solRoot, rel, maxLeanSourceBytes, rel)
		if rerr != nil {
			return rerr
		}
		if chalInfo != nil && os.SameFile(st, chalInfo) {
			return errors.New("solution directory contains hardlink to Challenge.lean")
		}
		slashRel := filepath.ToSlash(rel)
		relFiles = append(relFiles, slashRel)
		contents[slashRel] = raw
		infos[slashRel] = st
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(relFiles) == 0 {
		return nil, errors.New("no .lean files found in solution directory")
	}
	sort.Strings(relFiles)

	importsSolSol := false
	for _, rel := range relFiles {
		for _, imp := range ParseImports(string(contents[rel])) {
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
			info:       infos[rel],
		})
	}
	return entries, nil
}

func writeReceipt(path string, r Receipt) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicRoot(path, append(raw, '\n'), 0o644, "receipt")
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
	data, _, err := readRegularFileNoFollow(src, maxOleanBytes, "artifact_src")
	if err != nil {
		return err
	}
	return writeFileAtomicRoot(dst, data, perm, "artifact_dst")
}

func classifyStaticForbidden(forb []string, scope string) (code, detail string) {
	uniq := uniqueSorted(forb)
	if len(uniq) == 1 && uniq[0] == "axiom" {
		return "UNAPPROVED_AXIOM", fmt.Sprintf("unapproved axiom declaration detected in %s before compilation", scope)
	}
	return "FORBIDDEN_CONSTRUCT", fmt.Sprintf("forbidden constructs detected in %s before compilation: %s", scope, strings.Join(uniq, ", "))
}

func classifySandboxedFailure(stage string, out string, err error) (code, detail string) {
	if isOutputLimitError(err) {
		return "COMPILE_ERROR", "output_limit_exceeded"
	}
	if isSandboxError(err) {
		return "SANDBOX_ERROR", fmt.Sprintf("%s sandbox failure: %s", stage, strings.TrimSpace(out))
	}
	return "COMPILE_ERROR", fmt.Sprintf("%s failed: %s", stage, strings.TrimSpace(out))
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
// unconditional pre-compilation static screening on both Challenge and Solution,
// FD-pinned O_NOFOLLOW I/O, input/output overlap & hardlink protection,
// minimal-root Linux kernel sandboxing (bwrap), 3-stage directory isolation,
// and a standalone Lean.importModules (loadExts := false) auditor.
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

	receiptWritable := false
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
		if receiptWritable {
			_ = writeReceipt(opts.ReceiptPath, receipt)
		}
		if err == nil && receipt.Status != "verified" {
			err = fmt.Errorf("verification rejected (%s): %s", code, detail)
		}
		return receipt, err
	}

	// P1-5: Validate ReceiptPath symlink chain & input/LeanRoot overlap BEFORE ANY WRITE.
	if opts.ReceiptPath != "" {
		if err := validateReceiptDisjoint(opts); err != nil {
			return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
		}
		receiptWritable = true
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

	// Reject any symlink anywhere in the ancestor chain BEFORE resolving paths.
	if err := rejectSymlinkChain(opts.ChallengePath, "Challenge.lean"); err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}
	if err := rejectSymlinkChain(opts.SolutionPath, "Solution"); err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}

	challengeAbs, err := filepath.Abs(opts.ChallengePath)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	solutionAbs, err := filepath.Abs(opts.SolutionPath)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	chalInfo, err := openRegularNoFollowStat(challengeAbs, "Challenge.lean")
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

	solEntries, err := collectSolutionFiles(challengeAbs, chalInfo, solutionAbs)
	if err != nil {
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}
	if err := checkReceiptAgainstSolutionEntries(opts.ReceiptPath, solEntries); err != nil {
		receiptWritable = false
		return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
	}

	// AW-01 / SEC-02: Unconditionally scan Challenge.lean BEFORE any Lean invocation.
	chalSorry, chalForbidden := ScanStaticForbidden(string(challengeBytes))
	if chalSorry > 0 {
		receipt.SorryCount = chalSorry
		return finalize("SORRY_DETECTED", "sorry/admit token detected in Challenge.lean before compilation", nil)
	}
	if len(chalForbidden) > 0 {
		code, detail := classifyStaticForbidden(chalForbidden, "Challenge.lean")
		return finalize(code, detail, nil)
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

	if staticSorryTotal > 0 {
		return finalize("SORRY_DETECTED", "sorry/admit token detected in solution files before compilation", nil)
	}
	if len(staticForbidden) > 0 {
		code, detail := classifyStaticForbidden(staticForbidden, "solution files")
		return finalize(code, detail, nil)
	}

	order, err := TopoSortModules(depGraph)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}

	// P0-1: Mandatory Linux kernel sandbox (minimal-root bwrap) — fail closed if missing.
	bwrapBin, err := resolveBwrapBin(opts.BwrapPath)
	if err != nil {
		return finalize("SANDBOX_ERROR", err.Error(), err)
	}

	leanRoot, err := FindLeanRoot(opts.LeanRoot)
	if err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if opts.ReceiptPath != "" {
		if err := ensurePathsDisjoint(opts.ReceiptPath, leanRoot, "LeanRoot", false); err != nil {
			receiptWritable = false
			return finalize("FORBIDDEN_CONSTRUCT", err.Error(), err)
		}
	}

	leanBin, checkerBin, toolchainDir, err := resolveToolchainBins(leanRoot)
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

	var toolchainRO []string
	if toolchainDir != "" {
		toolchainRO = append(toolchainRO, toolchainDir)
	}

	verOut, verr := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  challengeTmpDir,
		TmpDir:   challengeTmpDir,
		ROBind:   toolchainRO,
		RWBind:   []string{challengeTmpDir},
	}, leanBin, "--version")
	if verr != nil {
		return finalize("SANDBOX_ERROR", fmt.Sprintf("bwrap sandbox probe failed: %s", strings.TrimSpace(verOut)), verr)
	}
	receipt.LeanVersion = strings.TrimSpace(verOut)
	receipt.SandboxEnforced = true
	receipt.SandboxBackend = sandboxBackendBwrap

	// STAGE 1: Compile immutable Challenge.lean inside minimal-root bwrap.
	challengeLeanPath, sysroot, mathlibDirs, err := buildLeanPath(ctx, bwrapBin, leanBin, toolchainDir, leanRoot, workRoot, []string{challengeOleanDir}, challengeTmpDir)
	if err != nil {
		code, detail := classifySandboxedFailure("Challenge.lean leanpath", err.Error(), err)
		return finalize(code, detail, err)
	}
	baseLeanRO := append(append([]string{}, toolchainRO...), mathlibDirs...)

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
		Sysroot:  sysroot,
		ROBind:   append(append([]string{}, baseLeanRO...), challengeSrcDir),
		RWBind:   []string{challengeOleanDir, challengeTmpDir},
	}, leanBin, "--root="+challengeSrcDir, "-o", trustedChallengeOlean, stageChallengeFile); cerr != nil {
		code, detail := classifySandboxedFailure("Challenge.lean", out, cerr)
		return finalize(code, detail, cerr)
	}
	trustedChallengeOleanBytes, _, err := readRegularFileNoFollow(trustedChallengeOlean, maxOleanBytes, "Challenge.olean")
	if err != nil {
		return finalize("COMPILE_ERROR", fmt.Sprintf("read trusted Challenge.olean: %v", err), err)
	}
	trustedChallengeOleanHash := sha256Hex(trustedChallengeOleanBytes)

	// STAGE 2: Compile untrusted Solution/ inside minimal-root bwrap.
	if err := writeFileAtomicRoot(filepath.Join(solChallengeRODir, "Challenge.lean"), challengeBytes, 0o444, "ro_challenge_lean"); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if err := writeFileAtomicRoot(filepath.Join(solChallengeRODir, "Challenge.olean"), trustedChallengeOleanBytes, 0o444, "ro_challenge_olean"); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	if err := os.Chmod(solChallengeRODir, 0o555); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	// ro_challenge appears BEFORE solOleanDir so untrusted Solution cannot shadow Challenge.olean.
	solLeanPath, solSysroot, solMathlibDirs, err := buildLeanPath(ctx, bwrapBin, leanBin, toolchainDir, leanRoot, workRoot, []string{solChallengeRODir, solOleanDir}, solTmpDir)
	if err != nil {
		code, detail := classifySandboxedFailure("Solution leanpath", err.Error(), err)
		return finalize(code, detail, err)
	}
	solBaseRO := append(append([]string{}, toolchainRO...), solMathlibDirs...)

	// Stage all untrusted Solution sources into solSrcDir BEFORE entering sandbox.
	for _, mod := range order {
		ent := byMod[mod]
		dst := filepath.Join(solSrcDir, ent.stageRel)
		if err := writeFileAtomicRoot(dst, []byte(ent.content), 0o444, ent.stageRel); err != nil {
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
			Sysroot:  solSysroot,
			ROBind:   append(append([]string{}, solBaseRO...), solSrcDir, solChallengeRODir),
			RWBind:   []string{solOleanDir, solTmpDir},
		}, leanBin, "--root="+solSrcDir, "-o", olean, dst)
		if strings.Contains(out, "declaration uses 'sorry'") {
			compilerSorryWarnings += strings.Count(out, "declaration uses 'sorry'")
		}
		if cerr != nil {
			code, detail := classifySandboxedFailure(mod, out, cerr)
			return finalize(code, detail, cerr)
		}
	}
	if compilerSorryWarnings > receipt.SorryCount {
		receipt.SorryCount = compilerSorryWarnings
	}

	// STAGE 3: Copy ONLY the original immutable Challenge.olean plus expected Solution/*.olean
	// artifacts into fresh stage_audit/, then run the standalone pure-data auditor.lean
	// (ZERO import of Challenge/Solution; Lean.importModules loadExts := false) and leanchecker
	// inside minimal-root bwrap with stage_audit/olean mounted READ-ONLY.
	auditChallengeOlean := filepath.Join(auditOleanDir, "Challenge.olean")
	if err := writeFileAtomicRoot(auditChallengeOlean, trustedChallengeOleanBytes, 0o444, "audit_challenge_olean"); err != nil {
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

	auditLeanPath, auditSysroot, auditMathlibDirs, err := buildLeanPath(ctx, bwrapBin, leanBin, toolchainDir, leanRoot, workRoot, []string{auditOleanDir}, auditTmpDir)
	if err != nil {
		code, detail := classifySandboxedFailure("Audit leanpath", err.Error(), err)
		return finalize(code, detail, err)
	}
	auditBaseRO := append(append([]string{}, toolchainRO...), auditMathlibDirs...)

	stageAuditFile := filepath.Join(auditSrcDir, "auditor.lean")
	if err := writeFileAtomicRoot(stageAuditFile, []byte(auditorSource), 0o444, "auditor.lean"); err != nil {
		return finalize("COMPILE_ERROR", err.Error(), err)
	}
	auditSpec := sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  auditSrcDir,
		TmpDir:   auditTmpDir,
		LeanPath: auditLeanPath,
		Sysroot:  auditSysroot,
		ROBind:   append(append([]string{}, auditBaseRO...), auditSrcDir, auditOleanDir),
		RWBind:   []string{auditTmpDir},
	}
	auditArgs := []string{
		"--run", stageAuditFile,
		"--target", opts.TargetDecl,
		"--challenge-decl", opts.ChallengeDecl,
		"--solution-mods", strings.Join(order, ","),
		"--lean-path", auditLeanPath,
		"--sysroot", auditSysroot,
	}
	auditOut, auditErr := runSandboxedTool(ctx, bwrapBin, auditSpec, leanBin, auditArgs...)
	if auditErr != nil && isOutputLimitError(auditErr) {
		return finalize("COMPILE_ERROR", "output_limit_exceeded", auditErr)
	}
	if auditErr != nil && isSandboxError(auditErr) {
		return finalize("SANDBOX_ERROR", fmt.Sprintf("auditor sandbox failure: %s", strings.TrimSpace(auditOut)), auditErr)
	}
	if rejectCode, rejectDetail := parseReject(auditOut); rejectCode != "" {
		if rejectCode == "SORRY_DETECTED" && receipt.SorryCount == 0 {
			receipt.SorryCount = 1
		}
		return finalize(rejectCode, rejectDetail, nil)
	}
	if auditErr != nil {
		return finalize("COMPILE_ERROR", fmt.Sprintf("auditor failed: %s", strings.TrimSpace(auditOut)), auditErr)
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

	// Independent kernel replay via leanchecker inside minimal-root bwrap against read-only stage_audit/olean.
	checkMods := append([]string{"Challenge"}, order...)
	if out, lerr := runSandboxedTool(ctx, bwrapBin, auditSpec, checkerBin, checkMods...); lerr != nil {
		if isOutputLimitError(lerr) {
			return finalize("COMPILE_ERROR", "output_limit_exceeded", lerr)
		}
		if isSandboxError(lerr) {
			return finalize("SANDBOX_ERROR", fmt.Sprintf("leanchecker sandbox failure on %v: %s", checkMods, strings.TrimSpace(out)), lerr)
		}
		return finalize("LEANCHECKER_FAILED", fmt.Sprintf("leanchecker failed on %v: %s", checkMods, strings.TrimSpace(out)), lerr)
	}
	if afterBytes, _, rerr := readRegularFileNoFollow(auditChallengeOlean, maxOleanBytes, "audit_challenge_olean"); rerr != nil || sha256Hex(afterBytes) != trustedChallengeOleanHash {
		return finalize("FORBIDDEN_CONSTRUCT", "immutable Challenge.olean integrity check failed", rerr)
	}
	receipt.LeancheckerPass = true
	receipt.Status = "verified"
	receipt.FailureCode = ""
	receipt.ElapsedMS = time.Since(start).Milliseconds()
	if receiptWritable {
		if err := writeReceipt(opts.ReceiptPath, receipt); err != nil {
			return receipt, err
		}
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
