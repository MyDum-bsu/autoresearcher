package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/admission"
)

func TestNoLedgerAliases(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	sentinel := filepath.Join(other, "sentinel")
	must(t, os.WriteFile(sentinel, []byte("untouched"), 0600))
	must(t, os.Symlink(other, filepath.Join(dir, "linked")))
	must(t, os.Symlink(sentinel, filepath.Join(dir, "mirror.jsonl")))
	must(t, os.Link(sentinel, filepath.Join(dir, "ledger.db-wal")))
	for _, name := range []string{"linked/new.db", "mirror.db", "ledger.db"} {
		if store, err := openLedger(filepath.Join(dir, name)); err == nil {
			store.Close()
			t.Fatal("unsafe telemetry path accepted", name)
		}
	}
	assertAbsent(t, filepath.Join(other, "new.db"), filepath.Join(dir, "mirror.db"))
	if string(load(t, sentinel)) != "untouched" {
		t.Fatal("telemetry modified linked file")
	}
}

func TestWaveAccountingStartsAtFirstSource(t *testing.T) {
	r := sample(t)
	root, err := openDir(r.Dir)
	must(t, err)
	defer root.Close()
	c := &controller{run: &run{root: root, problem: r.P}}
	must(t, c.prepare())
	count := 0
	stopped := false
	c.worker = worker{
		completed: func(context.Context) (int, error) { return count, nil },
		stop:      func() error { stopped = true; return nil },
	}
	for _, src := range []string{"", "axiom invalid : True", "theorem missing : True := by sorry"} {
		r.Put(t, mainPath, []byte(src))
		must(t, c.observe(t.Context()))
		if c.current.ready() || c.guard != (GuardState{}) {
			t.Fatal("poll promoted unfinished input", c.current, c.guard)
		}
	}
	for i, src := range []string{"sorry sorry", "sorry", "sorry sorry", "sorry"} {
		r.Put(t, mainPath, []byte(src))
		before := c.guard
		must(t, c.observe(t.Context()))
		if c.guard != before {
			t.Fatal("file changes consumed a wave")
		}
		count++
		err := c.observe(t.Context())
		if i == 3 {
			if !errors.Is(err, ErrGuardStop) || !stopped || c.guard.ConsecutiveStallWaves != 2 {
				t.Fatal("regaining a previous best is not progress", err, c.guard)
			}
			break
		}
		must(t, err)
		if stopped || c.guard.BestSorryCount != max(1, 2-i) {
			t.Fatal(c.guard)
		}
	}
	count--
	if c.observe(t.Context()) == nil {
		t.Fatal("accepted regressing watermark")
	}
}

func TestUnsafeOutputCannotPreventHardStop(t *testing.T) {
	f := sample(t)
	root, err := openDir(f.Dir)
	must(t, err)
	defer root.Close()
	f.P.BudgetCap = admission.BudgetCap{MaxWallMinutes: 1, MaxWaves: 1, StallWaves: 1}
	c := &controller{run: &run{root: root, problem: f.P}}
	must(t, c.prepare())
	must(t, os.Symlink(f.Path(admission.ChallengePath), f.Path(mainPath)))
	killed := false
	c.worker = worker{
		completed: func(context.Context) (int, error) { return 1, nil },
		stop:      func() error { killed = true; return nil },
	}
	if !errors.Is(c.observe(t.Context()), ErrGuardStop) || !killed || c.current.ready() {
		t.Fatal("unsafe worker output bypassed wave cap")
	}
}
