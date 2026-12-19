package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/paper"
	"autoresearcher/internal/pipeline"
	"autoresearcher/internal/v6/verifier"
)

func cmdPaperRun(ctx context.Context, args []string, cfg runConfig) (int, error) {
	var a admissionFlags
	var o pipeline.PaperOptions
	flags := flag.NewFlagSet("paper-run", flag.ContinueOnError)
	flags.StringVar(&o.VenueProfile, "venue-profile", "", "math-optimization (default), ml-theory, formal-math")
	flags.StringVar(&o.CredentialsEnv, "credentials-env", "", "external 0600 registry credentials file")
	flags.BoolVar(&o.StopAfterDraft, "stop-after-draft", false, "pause after independently verified Stage 6")
	flags.IntVar(&o.MaxRounds, "max-rounds", 3, "maximum review rounds (1..3)")
	if err := a.parse(flags, args, cfg.stderr); err != nil {
		return 2, err
	}
	if o.MaxRounds < 1 || o.MaxRounds > 3 {
		return 2, errors.New("--max-rounds must be 1..3")
	}
	o.RunDir, o.PolicyPath = a.runDir, a.policy
	result, err := pipeline.PaperRun(ctx, o)
	if err != nil {
		return 2, fmt.Errorf("paper-run: %w", err)
	}
	if a.json {
		err = admissionJSON(cfg.stdout, result)
	} else {
		_, err = fmt.Fprintf(cfg.stdout, "%s (round %d, internal assessment only)\n", result.Outcome, result.Round)
	}
	if err != nil {
		return 2, err
	}
	return result.ExitCode(), nil
}

func cmdPaperOverrideSign(ctx context.Context, args []string, cfg runConfig) (int, error) {
	var a admissionFlags
	var o pipeline.PaperOverrideOptions
	flags := flag.NewFlagSet("paper-override-sign", flag.ContinueOnError)
	flags.StringVar(&o.TargetOutcome, "target-outcome", "", "ADVANCE_TO_PC, ADVANCE_TO_CONTOUR3, ARCHIVE_ONLY or READY_FOR_ARXIV")
	flags.StringVar(&o.Rationale, "rationale", "", "owner rationale, at least 20 non-space characters")
	flags.IntVar(&o.Round, "round", 0, "pin the pending round (1..3)")
	flags.StringVar(&o.TargetArtifactSHA256, "target-artifact-sha256", "", "pin the exact attempt, review or immutable decision")
	flags.Func("finding-sha256", "pin a canonical finding digest (repeat for the complete set)", func(s string) error {
		o.FindingSHA256 = append(o.FindingSHA256, s)
		return nil
	})
	if err := a.parse(flags, args, cfg.stderr); err != nil {
		return 2, err
	}
	o.RunDir, o.PolicyPath = a.runDir, a.policy
	env, err := pipeline.PaperOverrideSign(ctx, o)
	if err != nil {
		return 2, fmt.Errorf("paper-override-sign: %w", err)
	}
	if a.json {
		err = admissionJSON(cfg.stdout, env)
	} else {
		_, err = fmt.Fprintf(cfg.stdout, "Signed %s for round %d (%d findings); rerun paper-run to verify and apply.\n", o.TargetOutcome, env.Override.Round, len(env.Override.OverriddenFindings))
	}
	if err != nil {
		return 2, err
	}
	return 0, nil
}

// Diagnostics operate on private copies. A fresh lint or HTTP resolution must
// not mutate an already authenticated manuscript, snapshot or running job.
func diagnosticInput(root *os.Root, name string, limit int64) ([]byte, error) {
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		if st, err := root.Lstat(parent); err != nil || !st.IsDir() {
			return nil, errors.New("unsafe or missing diagnostic input directory")
		}
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errors.New("unsafe diagnostic input")
	}
	raw, err := readBounded(f, limit)
	if err != nil {
		return nil, fmt.Errorf("empty, oversized or unreadable diagnostic file %s", name)
	}
	return raw, nil
}

func diagnosticCopy(root *os.Root, dir string, bib bool) ([]paper.FigureInput, error) {
	names := []string{"06_paper/paper.tex", "06_paper/references.bib"}
	const vectors = "06_paper/figure_inputs"
	if bib {
		names = append(names, admission.ExtractsPath)
	} else if _, err := root.Lstat(vectors); !errors.Is(err, fs.ErrNotExist) {
		if err := fs.WalkDir(root.FS(), vectors, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				if !d.Type().IsRegular() {
					return errors.New("unsafe figure input")
				}
				names = append(names, path)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	var figures []paper.FigureInput
	for _, name := range names {
		data, err := diagnosticInput(root, name, 32<<20)
		if err != nil {
			return nil, err
		}
		dest := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, data, 0600); err != nil {
			return nil, err
		}
		if strings.HasPrefix(name, vectors+"/") {
			figures = append(figures, paper.FigureInput{Path: name, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
		}
	}
	return figures, nil
}

type diagnostic struct {
	name, credentials string
	json              bool
}

func (d diagnostic) inspect(ctx context.Context, root *os.Root, cfg runConfig) (any, []paper.Contour0Finding, error) {
	if d.name == "proof-profile" {
		raw, err := diagnosticInput(root, "05_verify/audit-receipt.json", 4<<20)
		var receipt verifier.Receipt
		if err != nil || novelty.Decode(raw, &receipt) != nil {
			return nil, nil, errors.New("missing or invalid audit receipt")
		}
		profile, err := paper.AnalyzeProof(root, receipt)
		return profile, nil, err
	}
	tmp, err := os.MkdirTemp("", "ar-diagnostic-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(tmp)
	figures, err := diagnosticCopy(root, tmp, d.name == "bib-verify")
	if err != nil {
		return nil, nil, err
	}
	copyRoot, err := os.OpenRoot(tmp)
	if err != nil {
		return nil, nil, err
	}
	defer copyRoot.Close()
	if d.name == "bib-verify" {
		creds, err := novelty.LoadRegistryCredentials(d.credentials)
		if err != nil {
			return nil, nil, err
		}
		b, err := paper.VerifyBib(ctx, copyRoot, paper.BibOptions{Credentials: creds, Transport: cfg.transport})
		return b, b.Findings, err
	}
	l, err := paper.LintPDF(ctx, copyRoot, figures, paper.ToolOptions{})
	return l, l.Findings, err
}

func paperDiagnostic(name string) commandHandler {
	return func(ctx context.Context, args []string, cfg runConfig) (int, error) {
		flags := flag.NewFlagSet(name, flag.ContinueOnError)
		flags.SetOutput(cfg.stderr)
		dir := flags.String("run-dir", "", "research run directory")
		policy := flags.String("clearance-policy", "", "also require live Stage 5 validation")
		d := diagnostic{name: name}
		flags.BoolVar(&d.json, "json", true, "emit the diagnostic JSON document")
		if name == "bib-verify" {
			flags.StringVar(&d.credentials, "credentials-env", "", "external 0600 registry credentials file")
		}
		if err := validateFlagArgs(flags, args); err != nil {
			return 2, err
		}
		if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *dir == "" {
			return 2, errors.New("require --run-dir without positional arguments")
		}
		if *policy != "" {
			if _, err := pipeline.Check(ctx, pipeline.CheckOptions{RunDir: *dir, PolicyPath: *policy, ThroughStage: 5}); err != nil {
				return 2, err
			}
		}
		abs, err := filepath.Abs(*dir)
		real, resolveErr := filepath.EvalSymlinks(abs)
		if err != nil || resolveErr != nil || real != abs {
			return 2, errors.New("missing or unsafe run directory")
		}
		root, err := os.OpenRoot(abs)
		if err != nil {
			return 2, err
		}
		defer root.Close()
		report, findings, err := d.inspect(ctx, root, cfg)
		if err != nil {
			return 2, err
		}
		if d.json {
			err = admissionJSON(cfg.stdout, report)
		} else if profile, ok := report.(paper.ProofProfile); ok {
			_, err = fmt.Fprintf(cfg.stdout, "%s: %d modules, %d declarations\n", profile.ResolvedProofDecl, profile.ModuleCount, profile.DeclarationCounts.Total)
		} else {
			_, err = fmt.Fprintf(cfg.stdout, "%s: %d findings\n", name, len(findings))
		}
		if err != nil {
			return 2, err
		}
		if len(findings) > 0 {
			return 3, nil
		}
		return 0, nil
	}
}
