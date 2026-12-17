package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
)

type admissionFlags struct {
	runDir, policy string
	json           bool
}

func (a *admissionFlags) parse(fs *flag.FlagSet, args []string, stderr io.Writer) error {
	fs.SetOutput(stderr)
	fs.StringVar(&a.runDir, "run-dir", "", "research run directory")
	fs.StringVar(&a.policy, "clearance-policy", "", "trusted policy outside workspace")
	fs.BoolVar(&a.json, "json", false, "print JSON")
	if err := validateFlagArgs(fs, args); err != nil {
		return err
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || a.runDir == "" || a.policy == "" {
		return errors.New("require --run-dir and --clearance-policy without positional arguments")
	}
	return nil
}

func admissionJSON(out io.Writer, v any) error {
	data, err := novelty.Canonical(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}

func proofCommand(runDir, policy string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	return "autoresearcher proof-run --run-dir " + quote(runDir) + " --clearance-policy " + quote(policy)
}

func cmdAdmit(ctx context.Context, args []string, cfg runConfig) (int, error) {
	var a admissionFlags
	if err := a.parse(flag.NewFlagSet("admit", flag.ContinueOnError), args, cfg.stderr); err != nil {
		return 2, err
	}
	if err := ctx.Err(); err != nil {
		return 2, err
	}
	card, err := admission.Admit(a.runDir, a.policy)
	if err != nil {
		return 2, fmt.Errorf("admit: %w", err)
	}
	report := struct {
		admission.Scorecard
		Command string `json:"proof_run_command,omitzero"`
	}{Scorecard: card}
	code := 2
	if card.Admitted() {
		code = 0
		report.Command = proofCommand(a.runDir, a.policy)
	}
	if a.json {
		return code, admissionJSON(cfg.stdout, report)
	}
	fmt.Fprintf(cfg.stdout, "%s %d/40\n", card.Verdict, card.Sum)
	if card.Admitted() {
		fmt.Fprintln(cfg.stdout, "Worker:", card.WorkerTemplate)
		fmt.Fprintln(cfg.stdout, report.Command)
	}
	return code, nil
}
