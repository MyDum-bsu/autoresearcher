package v5

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"autoresearcher/internal/v5/oracle"
)

type boundedOutput struct{ buf bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > (1<<20)-b.buf.Len() {
		return 0, errors.New("subprocess exceeded output limit")
	}
	return b.buf.Write(p)
}

// Only controller-owned argument vectors reach this function. Do not inherit
// user hooks, credentials, proxy settings, PYTHONPATH or Git redirections.
func command(ctx context.Context, path string, args ...string) ([]byte, error) {
	return commandAt(ctx, "", path, args...)
}

func commandAt(ctx context.Context, dir, path string, args ...string) ([]byte, error) {
	var output boundedOutput
	// Python locates its venv from argv[0]. Preserve the absolute venv
	// launcher even when the child PATH intentionally excludes that venv.
	program, err := exec.LookPath(path)
	if err != nil || !filepath.IsAbs(program) {
		return nil, errors.New("missing absolute offline tool")
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "PYTHONHASHSEED=0", "LC_ALL=C.UTF-8",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_ALLOW_PROTOCOL=file", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("offline %s check: %w", filepath.Base(path), err)
	}
	return output.buf.Bytes(), nil
}

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// The executable digest pins the exact bytes for replay. Its build stamp
// separately establishes which clean Git revision supplied those bytes.
func buildRevision(info *debug.BuildInfo) (string, error) {
	if info == nil {
		return "", errors.New("missing controller build information")
	}
	stamp := make(map[string]string)
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs", "vcs.revision", "vcs.modified":
			if _, duplicate := stamp[setting.Key]; duplicate {
				return "", errors.New("ambiguous controller build information")
			}
			stamp[setting.Key] = setting.Value
		}
	}
	revision := stamp["vcs.revision"]
	if stamp["vcs"] != "git" || stamp["vcs.modified"] != "false" ||
		!commitRE.MatchString(revision) || strings.Trim(revision, "0") == "" {
		return "", errors.New("build ar-v5 from a clean Git checkout with -buildvcs=true")
	}
	return revision, nil
}

func checkout(ctx context.Context, commit string) error {
	if !commitRE.MatchString(commit) {
		return errors.New("expected full Git SHA")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	prefix, err := command(ctx, "git", "rev-parse", "--show-prefix")
	if err != nil || string(prefix) != "\n" {
		return errors.New("run from the repository root")
	}
	status, err := command(ctx, "git", "-c", "core.fsmonitor=false", "status", "--porcelain=v2", "--branch", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(status, []byte("# branch.oid "+commit+"\n")) {
		return errors.New("candidate Git SHA mismatch")
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(status)), "\n") {
		if !strings.HasPrefix(line, "# branch.") {
			return errors.New("dirty candidate checkout")
		}
	}
	return inspectTree(ctx, "")
}

// Git status alone can miss an assume-unchanged file. Check every tracked blob
// against its Git object ID, rejecting special modes and sparse entries. Only
// these bytes enter the helper's temporary import root, excluding ignored
// Python modules, bytecode and caches. SHA-1 is used solely for Git object IDs.
func inspectTree(ctx context.Context, dst string) error {
	entries, err := command(ctx, "git", "ls-files", "--stage", "-v", "-z")
	if err != nil || len(entries) == 0 {
		return errors.New("missing Git index")
	}
	for _, entry := range bytes.Split(entries[:len(entries)-1], []byte{0}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(header)
		if !ok || !filepath.IsLocal(name) || len(fields) != 4 || fields[0] != "H" || (fields[1] != "100644" && fields[1] != "100755") || fields[3] != "0" {
			return errors.New("unsupported, unresolved or hidden Git entry")
		}
		if real, err := filepath.EvalSymlinks(name); err != nil || real != name {
			return errors.New("missing or linked checkout file")
		}
		f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		data, err := readBounded(f, 64<<20)
		f.Close()
		if err != nil {
			return err
		}
		h := sha1.New()
		fmt.Fprintf(h, "blob %d\x00", len(data))
		h.Write(data)
		if hex.EncodeToString(h.Sum(nil)) != fields[2] {
			return errors.New("tracked file mismatch")
		}
		if dst != "" {
			target := filepath.Join(dst, name)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			// The archived D2 replay copies its fixture twice, preserving
			// permissions. Only the private disposable copy is writable.
			if err := os.WriteFile(target, data, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

const (
	graveyard = "domains.ogu_aro.graveyard_witnesses.replay"
	battery   = "verification.falsifiers.battery_t1_t7"
	// Expected standard outputs of the entire original 14-witness registry
	// and the T1-T7 JSON battery. Changing a checker requires re-qualification.
	graveyardSHA = "d38dba7e4622f358143aa4446ba5e4eedf7021217ae23f7499a76a55841a7ae2"
	batterySHA   = "381c9f04a80efb39b85b1b97419889ff15f863d6b33fe9c37509683f97b2010e"
)

func runtimePin(ctx context.Context, commit string) (string, error) {
	path, err := exec.LookPath("python3")
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, program := range []string{exe, path} {
		f, err := os.Open(program)
		if err != nil {
			return "", err
		}
		defer f.Close()
		sha := sha256.New()
		if _, err = io.Copy(sha, f); err != nil {
			return "", err
		}
		h.Write(sha.Sum(nil))
	}
	version, err := command(ctx, path, "-P", "-B", "-c",
		"import sys, importlib.metadata as md; print(sys.version, *(md.version(p) for p in ('sympy','PyYAML','pypdf')))")
	if err != nil {
		return "", err
	}
	fmt.Fprintf(h, "\n%s\n%s\n%s\n%s\n%s", version, runtime.Version(), commit, graveyardSHA, batterySHA)
	return hex.EncodeToString(h.Sum(nil)), nil
}

type calibration struct {
	RuntimeSHA256   string           `json:"runtime_sha256"`
	GraveyardOutput string           `json:"graveyard_output"`
	BatteryOutput   string           `json:"battery_output"`
	Receipts        []controlReceipt `json:"receipts"`
}

type controlReceipt struct {
	Argv         []string `json:"argv"`
	StdoutSHA256 string   `json:"stdout_sha256"`
}

// Retain the failed controller action without retaining process output.
type controlFailure struct {
	command string
	cause   error
}

func (e *controlFailure) Error() string { return fmt.Sprintf("%s failed: %v", e.command, e.cause) }
func (e *controlFailure) Unwrap() error { return e.cause }

func controlPlan() []controlReceipt {
	var plan []controlReceipt
	for _, mod := range []string{graveyard, battery} {
		for _, optimized := range []bool{false, true} {
			argv := []string{"python3", "-B"}
			if optimized {
				argv = append(argv, "-O")
			}
			argv = append(argv, "-m", mod)
			digest := graveyardSHA
			if mod == battery {
				argv = append(argv, "--json")
				digest = batterySHA
			}
			plan = append(plan, controlReceipt{Argv: argv, StdoutSHA256: digest})
		}
	}
	return plan
}

func (c calibration) verify(runtimeSHA string) error {
	if c.RuntimeSHA256 != runtimeSHA || oracle.SHA([]byte(c.GraveyardOutput)) != graveyardSHA ||
		oracle.SHA([]byte(c.BatteryOutput)) != batterySHA || !sameJSON(c.Receipts, controlPlan()) {
		return errors.New("untrusted calibration receipt")
	}
	// The exact digest pins all IDs, order, numeric results and verdicts.
	// Also guard the count at the boundary against a mistaken roster update.
	if len(strings.Split(strings.TrimSpace(c.GraveyardOutput), "\n")) != 14 {
		return errors.New("incomplete Graveyard")
	}
	var report struct {
		Cases []struct {
			ID     string `json:"case_id"`
			Passed bool   `json:"passed"`
		} `json:"cases"`
	}
	if err := json.Unmarshal([]byte(c.BatteryOutput), &report); err != nil || len(report.Cases) != 7 {
		return errors.New("incomplete T1-T7 battery")
	}
	for i, row := range report.Cases {
		if row.ID != fmt.Sprintf("T%d", i+1) || !row.Passed {
			return errors.New("failed T1-T7 control")
		}
	}
	return nil
}

func (s *ledger) controls(ctx context.Context, runtimeSHA string, replay bool) (string, error) {
	for _, event := range s.events {
		if event.Kind == "CALIBRATED" {
			var c calibration
			if err := s.get(event.Object, &c); err != nil {
				return "", err
			}
			if c.RuntimeSHA256 == runtimeSHA {
				return event.Object, c.verify(runtimeSHA)
			}
		}
	}
	if replay {
		return "", errors.New("missing committed calibration")
	}
	dir, err := os.MkdirTemp("", "ar-v5-controls-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := inspectTree(ctx, dir); err != nil {
		return "", err
	}
	cal := calibration{RuntimeSHA256: runtimeSHA}
	for _, item := range controlPlan() {
		out, err := commandAt(ctx, dir, item.Argv[0], item.Argv[1:]...)
		if err == nil && oracle.SHA(out) != item.StdoutSHA256 {
			err = errors.New("unexpected output SHA-256")
		}
		if err != nil {
			return "", &controlFailure{strings.Join(item.Argv, " "), err}
		}
		if item.StdoutSHA256 == graveyardSHA {
			cal.GraveyardOutput = string(out)
		} else {
			cal.BatteryOutput = string(out)
		}
		cal.Receipts = append(cal.Receipts, item)
	}
	if err := cal.verify(runtimeSHA); err != nil {
		return "", err
	}
	return s.record("CALIBRATED", "", cal)
}
