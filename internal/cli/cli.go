// Package cli implements the unified Autoresearcher command-line interface
// shared by cmd/autoresearcher and the deprecated cmd/ar-v6 compatibility shim.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"autoresearcher/internal/version"
)

// AllowedEnvKeys defines the exact environment allowlist preserved by ScrubEnv.
// AR_V6_PYTHON is deliberately excluded so subprocess Python interpreters cannot
// be hijacked via the environment.
var AllowedEnvKeys = []string{
	"PATH",
	"HOME",
	"LANG",
	"LC_ALL",
	"ELAN_HOME",
	"LEAN_NUM_THREADS",
}

// ScrubEnv strips all environment variables outside AllowedEnvKeys.
func ScrubEnv() error {
	kept := make(map[string]string, len(AllowedEnvKeys))
	for _, k := range AllowedEnvKeys {
		if v, ok := os.LookupEnv(k); ok {
			kept[k] = v
		}
	}
	os.Clearenv()
	for _, k := range AllowedEnvKeys {
		if v, ok := kept[k]; ok {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// UsageText returns the unified CLI usage summary.
func UsageText() string {
	return fmt.Sprintf(`autoresearcher %s

Subcommands:
  version        Print release version and VCS revision
  novelty-check  Screen a candidate claim against DND and literature registries
  verify         Zero-drift Mathlib 4 Lean verifier (Challenge.lean + Solution/ + leanchecker)
  repair         APOLLO cheap-first tactic repair cascade
  compress       grh-lean 3-stage proof compression with zero-drift re-verification
  track          Do-Not-Duplicate gate (check-dup) & track catalogs (list)
  telemetry      SQLite + JSONL telemetry logging (log) & efficiency reports (report)
  stats          Summarize candidate ledger metrics (Markdown, JSON, HTML, SVG)
  table-check    Verify LaTeX tables against registered producers or metrics JSON
  explore        Generate local interactive proof explorer HTML
  publish        Generate Interactive Proof Explorer + vector figures + paper.pdf
  loop           Bounded or infinite multi-track discovery loop with stop-file support

Proof and discovery compute require --clearance-policy, --clearance, --prover-family,
and a track profile (--domain for track0).
`, version.BaseVersion())
}

// Main scrubs the process environment, optionally prints a 1-line deprecation
// notice to stderr, dispatches the CLI, and terminates the process.
func Main(args []string, deprecationNotice string) {
	if err := ScrubEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "environment scrub failed: %v\n", err)
		os.Exit(2)
	}
	if deprecationNotice != "" {
		fmt.Fprintln(os.Stderr, deprecationNotice)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := Run(ctx, args, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type runConfig struct {
	transport   http.RoundTripper
	pythonBin   string
	verifierBin string
}

// Run executes the unified CLI and writes any operational errors to stderr.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	code, err := runWithConfig(ctx, args, stdout, stderr, runConfig{})
	if err != nil {
		fmt.Fprintln(stderr, err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// RunResult executes the unified CLI with an optional custom HTTP transport
// (primarily for offline/mocked tests) and returns both exit code and error.
func RunResult(ctx context.Context, args []string, stdout, stderr io.Writer, transport http.RoundTripper) (int, error) {
	return runWithConfig(ctx, args, stdout, stderr, runConfig{transport: transport})
}

func runWithConfig(ctx context.Context, args []string, stdout, stderr io.Writer, cfg runConfig) (int, error) {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, UsageText())
		return 0, nil
	}
	if args[0] == "--version" || args[0] == "-version" {
		return cmdVersion(nil, stdout, stderr)
	}
	switch args[0] {
	case "version":
		return cmdVersion(args[1:], stdout, stderr)
	case "novelty-check":
		return cmdNoveltyCheck(ctx, args[1:], stdout, stderr, cfg)
	case "verify":
		return cmdVerify(ctx, args[1:], stdout, stderr)
	case "repair":
		return cmdRepair(ctx, args[1:], stdout, stderr, cfg)
	case "compress":
		return cmdCompress(ctx, args[1:], stdout, stderr, cfg)
	case "track":
		return cmdTrack(args[1:], stdout, stderr)
	case "telemetry":
		return cmdTelemetry(ctx, args[1:], stdout, stderr)
	case "stats":
		return cmdStats(args[1:], stdout, stderr)
	case "table-check":
		return cmdTableCheck(args[1:], stdout, stderr)
	case "explore":
		return cmdExplore(args[1:], stdout, stderr)
	case "publish":
		return cmdPublish(ctx, args[1:], stdout, stderr, cfg)
	case "loop":
		return cmdLoop(ctx, args[1:], stdout, stderr)
	default:
		return 2, fmt.Errorf("unknown subcommand %q\n%s", args[0], UsageText())
	}
}

func printJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func writeJSONLine(out io.Writer, v any) error {
	return json.NewEncoder(out).Encode(v)
}

func rejectVerifierBinOverride(string) error {
	return errors.New("--verifier-bin override is forbidden; verifier is locked to current executable")
}
