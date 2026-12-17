package pipeline

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
)

func TestNoLedgerAliases(t *testing.T) {
	dir, other, runDir := t.TempDir(), t.TempDir(), t.TempDir()
	sentinel := filepath.Join(other, "sentinel")
	must(t, os.WriteFile(sentinel, []byte("untouched"), 0600))
	must(t, os.Symlink(other, filepath.Join(dir, "linked")))
	must(t, os.Symlink(sentinel, filepath.Join(dir, "mirror.jsonl")))
	must(t, os.Link(sentinel, filepath.Join(dir, "ledger.db-wal")))
	for _, path := range []string{filepath.Join(dir, "linked/new.db"), filepath.Join(dir, "mirror.db"), filepath.Join(dir, "ledger.db"), filepath.Join(runDir, "new.db")} {
		if store, err := openLedger(runDir, path); err == nil {
			store.Close()
			t.Fatal("unsafe telemetry path accepted", path)
		}
	}
	assertAbsent(t, filepath.Join(other, "new.db"), filepath.Join(dir, "mirror.db"), filepath.Join(runDir, "new.db"))
	if string(load(t, sentinel)) != "untouched" {
		t.Fatal("telemetry modified linked file")
	}
}

func testController(t *testing.T, r *runfixture.Run) *controller {
	t.Helper()
	root, err := openDir(r.Dir)
	must(t, err)
	t.Cleanup(func() { root.Close() })
	c := &controller{run: &run{root: root, problem: r.P, challenge: []byte(challenge), policyPath: r.K.Config.PolicyPath}}
	c.opts = c.verifierOptions("")
	must(t, c.prepare())
	return c
}

func ledger(t *testing.T, c *controller) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.db")
	store, err := openLedger(c.root.Name(), path)
	must(t, err)
	c.store = store
	t.Cleanup(func() { must(t, store.Close()) })
	return path
}

func TestRuntimeLedgerSubstitution(t *testing.T) {
	for _, suffix := range []string{".jsonl", ".db-wal"} {
		for kind, link := range map[string]func(string, string) error{"symlink": os.Symlink, "hardlink": os.Link} {
			t.Run(kind+suffix, func(t *testing.T) {
				c := testController(t, sample(t))
				path := ledger(t, c)
				target := filepath.Join(filepath.Dir(path), "events"+suffix)
				sentinel := filepath.Join(t.TempDir(), "untouched")
				must(t, os.WriteFile(sentinel, []byte("clean"), 0600))
				if err := os.Rename(target, target+".saved"); err == nil {
					defer func() { must(t, os.Rename(target+".saved", target)) }()
				} else if !errors.Is(err, fs.ErrNotExist) {
					t.Fatal(err)
				}
				must(t, link(sentinel, target))
				defer func() { must(t, os.Remove(target)) }()
				if err := c.logWave(t.Context(), 3); !errors.Is(err, errUnsafe) || string(load(t, sentinel)) != "clean" {
					t.Fatal("accepted substituted telemetry output", err)
				}
			})
		}
	}
}

func TestPollDoesNotCreditEmptyOrUnsafeInput(t *testing.T) {
	r := sample(t)
	c := testController(t, r)
	c.worker.completed = func(context.Context) (int, error) { return 0, nil }
	for _, src := range []string{"", "axiom invalid : True", "theorem missing : True := by sorry"} {
		r.Put(t, mainPath, []byte(src))
		_, err := c.observe(t.Context(), nil)
		must(t, err)
		if c.current.ready() || c.guard != (GuardState{}) {
			t.Fatal("poll promoted unfinished input", c.current, c.guard)
		}
	}
}

func TestWaveAccountingStartsAtFirstSource(t *testing.T) {
	r := sample(t)
	c := testController(t, r)
	count, stopped := 0, false
	c.worker = worker{
		completed: func(context.Context) (int, error) { return count, nil },
		stop:      func() error { stopped = true; return nil },
	}
	for i, src := range []string{"sorry sorry", "sorry", "sorry sorry", "sorry"} {
		r.Put(t, mainPath, []byte(src))
		before := c.guard
		_, err := c.observe(t.Context(), nil)
		must(t, err)
		if c.guard != before {
			t.Fatal("file changes consumed a wave")
		}
		count++
		_, err = c.observe(t.Context(), nil)
		if i == 3 {
			if !errors.Is(err, ErrGuardStop) || !stopped || c.guard.ConsecutiveStallWaves != 2 {
				t.Fatal("regaining a previous best is not progress", err, c.guard)
			}
			break
		}
		must(t, err)
		want := GuardState{WavesCompleted: i + 1, ConsecutiveStallWaves: max(0, i-1), BestSorryCount: max(1, 2-i)}
		if stopped || c.guard != want {
			t.Fatal(c.guard, want)
		}
	}
	count--
	if _, err := c.observe(t.Context(), nil); err == nil {
		t.Fatal("accepted regressing watermark")
	}
}

func TestUnsafeOutputCannotPreventHardStop(t *testing.T) {
	for _, maxWaves := range []int{1, 3} {
		f := sample(t)
		f.P.BudgetCap = admission.BudgetCap{MaxWallMinutes: 1, MaxWaves: maxWaves, StallWaves: 1}
		c := testController(t, f)
		path := ledger(t, c)
		c.guard.BestSorryCount, c.baseline = 3, true
		must(t, os.Symlink(f.Path(admission.ChallengePath), f.Path(mainPath)))
		ctx, cancel := context.WithCancel(t.Context())
		c.worker = worker{
			completed: func(context.Context) (int, error) { return 1, nil },
			stop:      func() error { cancel(); return nil },
		}
		_, err := c.observe(ctx, nil)
		killed := ctx.Err() != nil
		cancel()
		if !errors.Is(err, ErrGuardStop) || !killed || c.current.ready() {
			t.Fatal("unsafe worker output bypassed cap", maxWaves, err)
		}
		checkNoProgressRow(t, path)
	}
}

func checkNoProgressRow(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	must(t, err)
	defer db.Close()
	var before, after int
	var velocity float64
	must(t, db.QueryRow(`SELECT sorry_before, sorry_after, sorry_velocity FROM lemma_events WHERE wave=1 AND source='proof_guard'`).Scan(&before, &after, &velocity))
	if before != 3 || after != before || velocity != 0 {
		t.Fatal("unsafe solution was logged as progress", before, after, velocity)
	}
}

func TestScanRetriesInventoryNotUnsafeAliases(t *testing.T) {
	f := sample(t)
	c := testController(t, f)
	f.Put(t, mainPath, []byte(solution))
	f.Put(t, solutionDir+"/Scratch.lean", []byte("sorry"))
	reads := 0
	result, err := scanWith(c.root, func(root *os.Root, name string, limit int64) ([]byte, error) {
		reads++
		if reads == 2 {
			must(t, root.Remove(name)) // deleted between WalkDir and open
		}
		return readOnce(root, name, limit)
	})
	must(t, err)
	if !result.ready() || reads != 3 {
		t.Fatal("expected a fresh complete inventory", reads, result)
	}
	for failure, want := range map[error]int{errUnsafe: 1, errRotated: 3, fs.ErrNotExist: 3} {
		reads = 0
		_, err := scanWith(c.root, func(*os.Root, string, int64) ([]byte, error) {
			reads++
			return nil, failure
		})
		if !errors.Is(err, failure) || reads != want {
			t.Fatal(failure, reads, err)
		}
	}
}
