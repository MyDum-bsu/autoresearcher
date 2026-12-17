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
func openLedger(name string) (*telemetry.Store, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	for dir := filepath.Dir(abs); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		st, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !st.IsDir() {
			return nil, errUnsafe
		}
	}
	if err := checkLedgerFiles(abs); err != nil {
		return nil, err
	}
	return telemetry.Open(name)
}

func checkLedgerFiles(abs string) error {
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

// boundary is the only writer of either counter. A new personal best, not
// merely a decrease from the previous wave, breaks the stall streak.
func (c *controller) boundary(ctx context.Context) error {
	g, cap := &c.guard, c.problem.BudgetCap
	// An initially empty directory is not a zero-sorry solution. Establish
	// the first real baseline only at a boundary, without crediting progress.
	if !c.baseline && c.current.fingerprint != "" {
		g.BestSorryCount, c.baseline = c.current.sorry, true
	}
	before := g.BestSorryCount
	g.WavesCompleted++
	if c.current.fingerprint != "" && c.current.sorry < before {
		g.BestSorryCount, g.ConsecutiveStallWaves = c.current.sorry, 0
	} else {
		g.ConsecutiveStallWaves++
	}
	var stop error
	if g.WavesCompleted >= cap.MaxWaves || g.ConsecutiveStallWaves >= cap.StallWaves {
		// No disk write or telemetry transaction may precede enforcement.
		_ = c.worker.stop()
		stop = ErrGuardStop
	}
	stateErr := publish(c.root, guardPath, *g)
	return errors.Join(stop, stateErr, c.logWave(ctx, before))
}

func (c *controller) logWave(ctx context.Context, before int) error {
	if c.store == nil {
		return nil
	}
	if err := checkLedgerFiles(c.store.DBPath); err != nil {
		return err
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
