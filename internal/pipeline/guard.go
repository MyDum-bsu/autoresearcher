package pipeline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/telemetry"
)

// SQLite and its JSONL mirror reopen names, so validate the entire output
// family, including pre-existing sidecars, before opening the store.
func openLedger(runDir, name string) (*telemetry.Store, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(runDir, abs)
	if err != nil || filepath.IsLocal(rel) {
		return nil, errors.New("--telemetry-db must be outside the worker run directory")
	}
	if err := checkLedgerFiles(abs); err != nil {
		return nil, err
	}
	return telemetry.Open(name)
}

func checkLedgerFiles(abs string) error {
	for dir := filepath.Dir(abs); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		st, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !st.IsDir() {
			return errUnsafe
		}
	}
	base := strings.TrimSuffix(abs, ".db")
	if filepath.Base(abs) == ".db" {
		base = abs
	}
	for _, path := range []string{abs, abs + "-wal", abs + "-shm", abs + "-journal", base + ".jsonl"} {
		st, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !regular(st) {
			return errUnsafe
		}
	}
	return nil
}

func (c *controller) capped() bool {
	cap := c.problem.BudgetCap
	return c.guard.WavesCompleted >= cap.MaxWaves || c.guard.ConsecutiveStallWaves >= cap.StallWaves
}

// Only a confirmed boundary changes the counters. The first real source
// establishes a baseline; an empty initial wave, in contrast, is a stall.
func (c *controller) boundary(ctx context.Context) error {
	g := &c.guard
	before := g.BestSorryCount
	g.WavesCompleted++
	switch {
	case c.current.fingerprint == "":
		g.ConsecutiveStallWaves++
	case !c.baseline:
		before, c.baseline = c.current.sorry, true
		g.BestSorryCount, g.ConsecutiveStallWaves = before, 0
	case c.current.sorry < before:
		g.BestSorryCount, g.ConsecutiveStallWaves = c.current.sorry, 0
	default:
		g.ConsecutiveStallWaves++
	}
	if c.capped() {
		// Kill before any I/O. A clean final snapshot still gets kernel time.
		_ = c.worker.stop()
	}
	stateErr := publish(c.root, guardPath, *g)
	return errors.Join(stateErr, c.logWave(ctx, before))
}

func (c *controller) logWave(ctx context.Context, before int) error {
	if c.store == nil {
		return nil
	}
	if err := checkLedgerFiles(c.store.DBPath); err != nil {
		return err
	}
	if c.capped() || c.worker.ended() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
	}
	_, err := c.store.LogEvent(ctx, telemetry.Event{
		Source: "proof_guard", Stage: "04_proof", RunID: c.problem.RunID,
		Track: c.problem.Track, ProblemID: c.problem.ProblemID, LemmaName: c.problem.TargetDecl,
		Wave: c.guard.WavesCompleted, SorryBefore: before, SorryAfter: c.current.sorry,
	})
	return err
}

func (c *controller) stopped(elapsed time.Duration, cause error) (RunMeta, error) {
	status := exhausted
	var reportErr error
	if c.problem.Mode == admission.Moonshot {
		status = barrier
		reportErr = c.barrierReport(elapsed)
	}
	meta, err := c.finalize(elapsed, status)
	if !errors.Is(cause, ErrGuardStop) {
		cause = errors.Join(ErrGuardStop, cause)
	}
	return meta, errors.Join(cause, reportErr, err)
}

func (c *controller) finalize(elapsed time.Duration, status string) (RunMeta, error) {
	// Report charged time, excluding cleanup after the hardware deadline.
	minutes := int((min(elapsed, c.limit) + time.Minute - 1) / time.Minute)
	m := RunMeta{ProverFamily: c.problem.ProverFamily, WallMinutes: minutes, WavesUsed: c.guard.WavesCompleted, Status: status}
	// Re-publish the controller's own state, not mutable worker assertions.
	return m, errors.Join(publish(c.root, guardPath, c.guard), publish(c.root, metaPath, m))
}

func (c *controller) barrierReport(elapsed time.Duration) error {
	b, err := read(c.root, barrierPath, maxDocument)
	if err == nil && len(bytes.TrimSpace(b)) > 0 {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Refresh after termination, even when the timer fired between polls.
	if last, err := scan(c.root); err == nil {
		c.current = last
	}
	text := fmt.Sprintf(`# Proof barrier

- elapsed: %s
- waves_used: %d
- consecutive_stall_waves: %d
- sorry_count: %d
- forbidden: %q
- last_verifier_failure_code: %q
- last_verifier_failure_detail: %q
`, elapsed, c.guard.WavesCompleted, c.guard.ConsecutiveStallWaves, c.current.sorry,
		strings.Join(c.current.forbidden, ", "), c.last.FailureCode, c.last.FailureDetail)
	return write(c.root, barrierPath, []byte(text))
}
