package cli

import (
	"context"
	"errors"
	"flag"

	"autoresearcher/internal/novelty"
)

func cmdNoveltyDoctor(ctx context.Context, args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("novelty-doctor", flag.ContinueOnError)
	fs.SetOutput(cfg.stderr)
	s := novelty.Sweeper{Transport: cfg.transport}
	s.CredentialFlags(fs)
	policy := fs.String("clearance-policy", "", "trusted policy outside workspace")
	domain := fs.String("domain", "all", "optimization, bsu-control, conjectures-graphs, general-math, or all")
	fs.BoolVar(&s.Offline, "offline", false, "check configuration only; never contact providers")
	pretty := fs.Bool("json", false, "print indented JSON")
	if err := validateFlagArgs(fs, args); err != nil {
		return 2, err
	}
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 {
		return 2, errors.New("unexpected positional argument")
	}
	report := s.Doctor(ctx, *policy, *domain)
	if *pretty {
		return report.ExitCode(), printJSON(cfg.stdout, report)
	}
	return report.ExitCode(), writeJSONLine(cfg.stdout, report)
}
