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
	MaxWavesOverride, MaxWallMinutesOverride             int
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

// ProofRun consumes a fresh, live admission. Wave limits stop model compute;
// the kernel may check the frozen last attempt until the wall deadline.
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
	return r.launchProof(ctx, opts, verify, minute)
}

// Use a private execution copy: neither the admitted problem on disk nor its
// clearance is rewritten. The worker and the guard see the same tighter cap.
func (r run) tighten(opts ProofOptions) (*run, error) {
	cap := &r.problem.BudgetCap
	waves, wall := opts.MaxWavesOverride, opts.MaxWallMinutesOverride
	if waves < 0 || waves > cap.MaxWaves || wall < 0 || wall > cap.MaxWallMinutes {
		return nil, errors.New("proof budget override outside intake cap")
	}
	if waves > 0 {
		cap.MaxWaves = waves
	}
	if wall > 0 {
		cap.MaxWallMinutes = wall
	}
	return &r, nil
}

func (r *run) launchProof(ctx context.Context, opts ProofOptions, verify verifyFunc, minute time.Duration) (RunMeta, error) {
	execution, err := r.tighten(opts)
	if err != nil {
		return RunMeta{}, err
	}
	if opts.LeanRoot != "" {
		opts.LeanRoot, err = filepath.Abs(opts.LeanRoot)
		if err != nil {
			return RunMeta{}, err
		}
	}
	c := &controller{run: execution, verify: verify, opts: r.verifierOptions(opts.LeanRoot), limit: time.Duration(execution.problem.BudgetCap.MaxWallMinutes) * minute}
	if opts.TelemetryDB != "" {
		c.store, err = openLedger(r.root.Name(), opts.TelemetryDB)
		if err != nil {
			return RunMeta{}, err
		}
		defer c.store.Close()
	}
	if err := c.prepare(); err != nil {
		return RunMeta{}, err
	}
	if err := syncHintsAtBoundary(c.root, 0); err != nil {
		return RunMeta{}, err
	}
	// Opening SQLite, scanning or syncing hints can outlast the last
	// seconds of a valid TTL. Recheck the signed bundle at the launch edge.
	if err := r.freshClearance(); err != nil {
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

func (r *run) freshClearance() error {
	b, err := r.boundBundle()
	if err != nil {
		return err
	}
	return novelty.VerifyClearance(b, r.policy, r.problem.ProverFamily, time.Now())
}

func (r *run) freshForLaunch() error {
	for _, name := range []string{wavePath, metaPath, auditPath} {
		if _, err := inspect(r.root, name); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("proof run already contains worker output")
		}
	}
	return nil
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
	if err := c.freshForLaunch(); err != nil {
		return err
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
		// Transport startup itself may consume a tightened wall budget.
		return c.finish(time.Since(c.started), err, nil)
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
	return c.finish(elapsed, err, stopErr)
}

func (c *controller) finish(elapsed time.Duration, err, stopErr error) (RunMeta, error) {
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
	var result *verification
	for {
		done, err := c.observe(ctx, result)
		if done || err != nil {
			return err
		}
		result = nil
		c.tryVerify(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-c.worker.exited: // final observation, even for short-lived workers
		case v := <-c.checking:
			c.checking, result = nil, &v
		}
	}
}

func (c *controller) observe(ctx context.Context, result *verification) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	completed, err := c.worker.completed(ctx)
	if err != nil {
		return false, err
	}
	ended := c.worker.ended()
	if err := c.refresh(completed, ended); err != nil {
		return false, err
	}
	// Decide receipt freshness before charging a simultaneous final wave.
	// Even a winning wave must be counted and logged exactly once.
	accepted := c.accept(result)
	if err := c.charge(ctx, completed); err != nil {
		return false, err
	}
	if err := syncHintsAtBoundary(c.root, c.guard.WavesCompleted); err != nil {
		if c.capped() {
			return false, errors.Join(ErrGuardStop, err)
		}
		return false, err
	}
	if accepted {
		return true, nil
	}
	if c.capped() || ended {
		return true, c.finishAttempt(ctx)
	}
	return false, ctx.Err()
}

func (c *controller) refresh(completed int, ended bool) error {
	if completed < c.guard.WavesCompleted {
		return errors.New("worker wave counter regressed")
	}
	cap := c.problem.BudgetCap
	atLimit := completed >= cap.MaxWaves
	if atLimit || ended {
		_ = c.worker.stop() // idempotent; execute collects the error
	}
	current, err := scan(c.root)
	if err != nil {
		remaining := cap.StallWaves - c.guard.ConsecutiveStallWaves
		if !atLimit && completed-c.guard.WavesCompleted < remaining {
			return err
		}
		// Unsafe worker output must not veto a stop or fake progress.
		current = screen{sorry: c.guard.BestSorryCount, forbidden: []string{"unsafe_solution"}}
	}
	c.update(current)
	return nil
}

func (c *controller) update(s screen) {
	// An observed edit invalidates the attempt, even if the worker later
	// restores the original bytes before an in-flight verifier returns.
	if s.fingerprint != c.current.fingerprint {
		c.attempt = ""
	}
	c.current = s
}

func (c *controller) charge(ctx context.Context, completed int) error {
	var err error
	for c.guard.WavesCompleted < completed && !c.capped() {
		err = errors.Join(err, c.boundary(ctx))
	}
	if err != nil && c.capped() {
		return errors.Join(ErrGuardStop, err)
	}
	return err
}

func (c *controller) stopCause(ctx context.Context) error {
	if c.capped() {
		return ErrGuardStop
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("worker exited without a verified proof")
}

// No further model compute is allowed. Re-scan after termination (a stall
// decision may have raced a final write), then await the matching kernel
// check or start one last check of the frozen bytes under the same deadline.
func (c *controller) finishAttempt(ctx context.Context) error {
	_ = c.worker.stop()
	frozen, err := scan(c.root)
	if err != nil || !frozen.ready() {
		return c.stopCause(ctx)
	}
	c.update(frozen)
	if c.checking != nil {
		if c.await(ctx) {
			return nil
		}
		if c.attempt == frozen.fingerprint || ctx.Err() != nil {
			return c.stopCause(ctx)
		}
	}
	c.attempt = ""
	c.tryVerify(ctx)
	if !c.await(ctx) {
		return c.stopCause(ctx)
	}
	return nil
}

func (c *controller) await(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case v := <-c.checking:
		c.checking = nil
		return c.accept(&v)
	}
}

func (c *controller) tryVerify(ctx context.Context) {
	if ctx.Err() != nil || c.checking != nil || !c.current.ready() || c.current.fingerprint == c.attempt {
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
