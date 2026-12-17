package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"time"

	"autoresearcher/internal/admission"
)

func cmdFalsifyRun(ctx context.Context, args []string, cfg runConfig) (int, error) {
	fs := flag.NewFlagSet("falsify-run", flag.ContinueOnError)
	key := fs.String("sweep-key", "", "external owner-only 0600 sweep signing key")
	repo := fs.String("repo-root", cfg.repoRoot, "operator checkout containing trusted controls")
	seconds := fs.Int64("timeout-sec", 180, "total falsification wall timeout in seconds")
	var a admissionFlags
	if err := a.parse(fs, args, cfg.stderr); err != nil {
		return 2, err
	}
	if *key == "" || *seconds <= 0 || *seconds > math.MaxInt64/int64(time.Second) {
		return 2, errors.New("require --sweep-key and a positive --timeout-sec")
	}
	r, err := admission.FalsifyRun(ctx, admission.FalsifyOptions{
		RunDir: a.runDir, PolicyPath: a.policy, SweepKey: *key, RepoRoot: *repo,
		Timeout: time.Duration(*seconds) * time.Second,
	})
	if err != nil {
		return 2, err
	}
	if a.json {
		return 0, admissionJSON(cfg.stdout, r)
	}
	_, err = fmt.Fprintf(cfg.stdout, "SIGNED %s (%d exact points)\n", admission.ReceiptPath, r.CheckedPoints)
	return 0, err
}
