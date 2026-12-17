package admission

import (
	"bytes"
	"context"
	"crypto/ed25519"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"time"

	"autoresearcher/internal/novelty"
)

//go:embed sandbox.py
var launcher string

type FalsifyOptions struct {
	RunDir     string
	PolicyPath string
	SweepKey   string
	RepoRoot   string
	Timeout    time.Duration
}

// python never searches an author-controlled PATH or forwards the caller's
// environment, arguments, or child diagnostics. Every process shares one wall
// deadline; cancellation kills its entire process group, including replay jobs.
func python(ctx context.Context, dir string, optimized bool, stdin []byte, args ...string) ([]byte, error) {
	flags := []string{"-B"}
	if optimized {
		flags = append(flags, "-O")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", append(flags, args...)...)
	novelty.ProcessGroup(cmd)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C.UTF-8", "PYTHONHASHSEED=0", "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1"}
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr novelty.LimitedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || stdout.Overflow || stderr.Overflow {
		return nil, errors.New("Python check failed or exceeded output limit")
	}
	return []byte(stdout.String()), nil
}

// Run exactly the snapshot that was hashed, not a path reopened by Python.
func candidate(ctx context.Context, script []byte, optimized bool, mode, challenge string) ([]byte, error) {
	data, err := python(ctx, "/", optimized, script, "-I", "-S", "-c", launcher, ScriptPath, "--mode", mode, "--challenge-nonce", challenge)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCanned, err)
	}
	return data, nil
}

func verifyCandidate(ctx context.Context, script []byte, optimized bool, challenge string) (verification, error) {
	data, err := candidate(ctx, script, optimized, "verify", challenge)
	if err != nil {
		return verification{}, err
	}
	return verifyTrace(data, challenge)
}

func checkCandidate(ctx context.Context, script []byte) (Receipt, error) {
	challenge := nonce()
	plain, err := verifyCandidate(ctx, script, false, challenge)
	if err != nil {
		return Receipt{}, err
	}
	optimized, err := verifyCandidate(ctx, script, true, challenge)
	if err != nil {
		return Receipt{}, err
	}
	if !bytes.Equal(plain.stdout, optimized.stdout) {
		return Receipt{}, fmt.Errorf("%w: optimized trace differs", ErrCanned)
	}
	// Echoing the nonce beside a fixed table is not binding the evaluation
	// grid to it. Perturb the challenge independently before testing refutation.
	probe, err := verifyCandidate(ctx, script, false, nonce())
	if err != nil {
		return Receipt{}, err
	}
	if slices.Equal(plain.grid, probe.grid) {
		return Receipt{}, fmt.Errorf("%w: static sample grid", ErrCanned)
	}
	negative := nonce()
	result, err := candidate(ctx, script, false, "self-test-refute", negative)
	if err != nil {
		return Receipt{}, err
	}
	if !refuted(result, negative) {
		return Receipt{}, fmt.Errorf("%w: negative control did not refute", ErrCanned)
	}
	return Receipt{
		SchemaVersion: ReceiptSchema, ScriptSHA256: sha(script), SamplePointsSHA256: sha(plain.points),
		PythonBSHA256: sha(plain.stdout), PythonBOSHA256: sha(optimized.stdout),
		SelfTestRefuted: true, Survived: true, ExactArithmetic: true, CheckedPoints: plain.count,
		ExecutedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (i intake) authorized(root *os.Root) bool {
	return i.problem.BudgetCap.Valid(i.problem.Mode) && i.validSpec(root) && i.cleared(root, live)
}

// FalsifyRun never signs a caller-supplied report. Only live authorization and
// actual executions of all controls and the pinned candidate can reach signing.
func FalsifyRun(ctx context.Context, opts FalsifyOptions) (Receipt, error) {
	if opts.Timeout <= 0 {
		return Receipt{}, errors.New("positive falsification timeout required")
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	root, err := openDir(opts.RunDir)
	if err != nil {
		return Receipt{}, err
	}
	defer root.Close()
	i, err := readIntake(root, opts.PolicyPath)
	if err != nil || !i.authorized(root) {
		return Receipt{}, errors.New("valid intake and live novelty clearance required")
	}
	controls, err := pinnedControls(opts.RepoRoot)
	if err != nil {
		return Receipt{}, err
	}
	key, err := sweepKey(opts.SweepKey, controls.repo, root.Name(), i.policy.SweepPub)
	if err != nil {
		return Receipt{}, err
	}
	defer clear(key)
	script, err := read(root, ScriptPath, maxInput)
	if err != nil {
		return Receipt{}, ErrCanned
	}
	if err := controls.run(ctx, i.problem.DomainProfile); err != nil {
		return Receipt{}, err
	}
	r, err := checkCandidate(ctx, script)
	if err != nil {
		return Receipt{}, err
	}
	// Reopen and compare the inputs after a potentially long calibration.
	// No receipt after a swap, policy rotation, DND update or clearance expiry.
	fresh, err := readIntake(root, opts.PolicyPath)
	if err != nil || !reflect.DeepEqual(i, fresh) || !fresh.authorized(root) {
		return Receipt{}, errors.New("falsification inputs changed or expired")
	}
	return i.sign(ctx, root, r, key)
}

func (i intake) sign(ctx context.Context, root *os.Root, r Receipt, key ed25519.PrivateKey) (Receipt, error) {
	script, err := read(root, ScriptPath, maxInput)
	if err != nil || r.ScriptSHA256 != sha(script) {
		return Receipt{}, errors.New("falsification script changed")
	}
	r.RunID, r.ProblemID, r.ChallengeSHA256 = i.problem.RunID, i.problem.ProblemID, i.problem.ChallengeSHA256
	msg, err := r.message()
	if err != nil {
		return Receipt{}, err
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	r.Signature = ed25519.Sign(key, msg)
	return r, publish(root, ReceiptPath, r)
}
