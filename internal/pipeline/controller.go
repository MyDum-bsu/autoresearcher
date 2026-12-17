package pipeline

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/verifier"
)

// ProofOptions deliberately has no archive, clock or verifier override.
type ProofOptions struct {
	RunDir, PolicyPath, TelemetryDB, LeanRoot, WorkerCmd string
	PollInterval                                         time.Duration
}

var ErrGuardStop = errors.New("PROOF_GUARD_STOP")

type verifyFunc func(context.Context, verifier.Options) (verifier.Receipt, error)

type verification struct {
	receipt verifier.Receipt
	err     error
}

type controller struct {
	*run
	store    *telemetry.Store
	worker   worker
	verify   verifyFunc
	opts     verifier.Options
	started  time.Time
	limit    time.Duration
	guard    GuardState
	baseline bool
	current  screen
	last     verifier.Receipt
	attempt  string
	checking <-chan verification
}

// ProofRun consumes a fresh, live admission. A hardware limit returns the
// finalized metadata together with ErrGuardStop, never a successful proof.
func ProofRun(ctx context.Context, opts ProofOptions) (RunMeta, error) {
	return proofRun(ctx, opts, verifier.Verify, time.Minute)
}

// The clock unit is injectable only by in-package tests. Production uses an
// actual monotonic deadline independent of poll frequency and verifier latency.
func proofRun(ctx context.Context, opts ProofOptions, verify verifyFunc, minute time.Duration) (RunMeta, error) {
	if opts.PollInterval <= 0 {
		return RunMeta{}, errors.New("positive --poll-interval required")
	}
	root, err := openDir(opts.RunDir)
	if err != nil {
		return RunMeta{}, err
	}
	defer root.Close()
	r := &run{root: root, policyPath: opts.PolicyPath}
	if err := r.liveAdmission(ctx); err != nil {
		return RunMeta{}, err
	}
	if opts.LeanRoot != "" {
		opts.LeanRoot, err = filepath.Abs(opts.LeanRoot)
		if err != nil {
			return RunMeta{}, err
		}
	}
	c := &controller{run: r, verify: verify, opts: r.verifierOptions(opts.LeanRoot), limit: time.Duration(r.problem.BudgetCap.MaxWallMinutes) * minute}
	if opts.TelemetryDB != "" {
		c.store, err = openLedger(opts.TelemetryDB)
		if err != nil {
			return RunMeta{}, err
		}
		defer c.store.Close()
	}
	if err := c.prepare(); err != nil {
		return RunMeta{}, err
	}
	// Opening SQLite or scanning an initial proof can outlast the last
	// seconds of a valid TTL. Recheck the signed bundle at the launch edge.
	if err := r.freshForLaunch(); err != nil {
		return RunMeta{}, err
	}
	return c.execute(ctx, opts)
}

func (r *run) liveAdmission(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.intake(); err != nil {
		return err
	}
	// Evaluate itself checks the live signed clearance, exact manifest, local
	// Layer 1, signed falsification and all intake gates. Unlike Check, the
	// controller never enters archival Stage 2 or accepts a HOLD prefix.
	return r.scorecard(true)
}

func (r *run) freshForLaunch() error {
	b, err := r.boundBundle()
	if err != nil {
		return err
	}
	return novelty.VerifyClearance(b, r.policy, r.problem.ProverFamily, time.Now())
}

func (c *controller) prepare() error {
	for _, dir := range []string{proofDir, solutionDir, verifyDir} {
		if err := c.root.Mkdir(dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := checkDir(c.root, dir); err != nil {
			return err
		}
	}
	// One controller per run: stale wave records or concurrent launches must
	// not reset an already consumed budget or inherit someone else's proof.
	for _, name := range []string{wavePath, metaPath, auditPath} {
		if _, err := inspect(c.root, name); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("proof run already contains worker output")
		}
	}
	initial, err := scan(c.root)
	if err != nil {
		return err
	}
	c.current, c.guard.BestSorryCount = initial, initial.sorry
	c.baseline = initial.fingerprint != ""
	f, err := c.root.OpenFile(guardPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errors.New("cannot claim proof guard for this run")
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publish(c.root, guardPath, c.guard)
}

func (c *controller) execute(parent context.Context, opts ProofOptions) (RunMeta, error) {
	if err := parent.Err(); err != nil {
		return RunMeta{}, err
	}
	c.started = time.Now()
	ctx, cancel := context.WithDeadline(parent, c.started.Add(c.limit))
	defer cancel()
	var err error
	if opts.WorkerCmd == "" {
		c.worker, err = herdrWorker(ctx, c.run, c.opts)
	} else {
		c.worker, err = localWorker(c.root, opts.WorkerCmd)
	}
	if err != nil {
		return RunMeta{}, err
	}
	// Even a slow disk, SQLite lock or blocking verifier cannot delay the kill.
	stopTimer := context.AfterFunc(ctx, func() { _ = c.worker.stop() })
	defer stopTimer()
	err = c.monitor(ctx, opts.PollInterval)
	elapsed := time.Since(c.started)
	cancel()
	stopErr := c.worker.stop()
	if c.checking != nil {
		// Verify honours cancellation; reap its sandbox before returning.
		<-c.checking
	}
	if elapsed >= c.limit || errors.Is(err, ErrGuardStop) {
		if err == context.DeadlineExceeded {
			err = nil
		}
		return c.stopped(elapsed, errors.Join(stopErr, err))
	}
	if err != nil || stopErr != nil {
		return RunMeta{}, errors.Join(err, stopErr)
	}
	return c.success(elapsed)
}

func (c *controller) monitor(ctx context.Context, poll time.Duration) error {
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	exit, ended := c.worker.exited, false
	var result *verification
	for {
		if err := c.observe(ctx); err != nil {
			return err
		}
		if c.accept(result) {
			return nil
		}
		result = nil
		c.tryVerify(ctx)
		if ended && c.checking == nil {
			return errors.New("worker exited without verified proof or guard stop")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-exit:
			exit, ended = nil, true // final observation even on a short-lived worker
		case v := <-c.checking:
			c.checking, result = nil, &v
		}
	}
}

func (c *controller) observe(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	completed, err := c.worker.completed(ctx)
	if err != nil {
		return err
	}
	if completed < c.guard.WavesCompleted {
		return errors.New("worker wave counter regressed")
	}
	atLimit := completed >= c.problem.BudgetCap.MaxWaves
	if atLimit {
		// The wave limit is already certain. Stop before scanning even a
		// large solution tree. stop is idempotent and execute checks its error.
		_ = c.worker.stop()
	}
	current, err := scan(c.root)
	if err != nil {
		if !atLimit {
			return err
		}
		// Unsafe output cannot veto independent stop finalization.
		current = screen{forbidden: []string{"unsafe_solution"}}
	}
	c.current = current
	// The ticker only requests an observation. No new watermark, no charge.
	for c.guard.WavesCompleted < completed {
		if err := c.boundary(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (c *controller) tryVerify(ctx context.Context) {
	if c.checking != nil || !c.current.ready() || c.current.fingerprint == c.attempt {
		return
	}
	c.attempt = c.current.fingerprint
	ch := make(chan verification, 1)
	c.checking = ch
	go func() {
		receipt, err := c.verify(ctx, c.opts)
		ch <- verification{receipt, err}
	}()
}

func (c *controller) accept(v *verification) bool {
	if v == nil {
		return false
	}
	c.last = v.receipt
	if v.err != nil || v.receipt.Status != "verified" {
		return false
	}
	// Never claim success for a previous revision of a changing solution.
	return c.current.ready() && c.current.fingerprint == c.attempt
}

func (c *controller) success(elapsed time.Duration) (RunMeta, error) {
	if err := c.verifyReceipt(c.last); err != nil {
		return RunMeta{}, err
	}
	if err := publish(c.root, auditPath, c.last); err != nil {
		return RunMeta{}, err
	}
	return c.finalize(elapsed, proved)
}
