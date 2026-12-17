package observer

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/observer/testdata/testdb"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/verifier"
)

const legacySchema = `CREATE TABLE lemma_events(
id INTEGER PRIMARY KEY, created_at TEXT DEFAULT '2026-12-01T00:00:00Z', run_id TEXT DEFAULT 'showcase',
track TEXT DEFAULT 'track1', wave INTEGER DEFAULT 1, problem_id TEXT, lemma_name TEXT DEFAULT 'v6_pos_target',
stage TEXT DEFAULT 'verify', sorry_before INTEGER, sorry_after INTEGER DEFAULT 0, sorry_velocity REAL,
tactic_cascade_attempts INTEGER,tactic_cascade_hits INTEGER,tactic_cascade_hit_rate REAL,
repl_latency_ms REAL, comparator_pass INTEGER DEFAULT 1, pass_at_k REAL,tokens_in INTEGER,tokens_out INTEGER,
cost_usd REAL, notes TEXT);`
const legacyTwo = `INSERT INTO lemma_events(stage,repl_latency_ms) VALUES ('verify',25101),('grh_compress',25032);`
const candidateSchema = `CREATE TABLE candidate_events (
id INTEGER PRIMARY KEY, created_at TEXT DEFAULT '2026-12-01T00:01:00.000Z', payload TEXT NOT NULL,
track TEXT AS (payload->>'track'), candidate_id TEXT AS (payload->>'candidate_id'),
gate_id INTEGER AS (payload->>'gate_id'), verdict TEXT AS (payload->>'$.verdict.verdict'),
outcome TEXT AS (payload->>'outcome'), wall_ms REAL AS (payload->>'wall_ms'),
tokens_in INTEGER AS (payload->>'tokens_in'), tokens_out INTEGER AS (payload->>'tokens_out'),
cost_usd REAL AS (payload->>'cost_usd'),lean_attempts INTEGER AS (payload->>'lean_attempts'),
sorry_before INTEGER AS (payload->>'sorry_before'),sorry_after INTEGER AS (payload->>'sorry_after'));`
const candidateGate = `INSERT INTO candidate_events(payload) VALUES
('{"track":"track1","candidate_id":"c","verdict":{"verdict":"PASS_NOVEL","reason":"evidence found","evidence":["a","b"]}}');`

func candidateRow(sha string) string {
	return fmt.Sprintf(`INSERT INTO candidate_events(payload) VALUES
('{"track":"track1","candidate_id":"c","gate_id":1,"target":"v6_pos_target","challenge_sha256":"%s","outcome":"verified","tokens_in":0,"wall_ms":58.5,"cost_usd":0.02,"lean_attempts":1,"sorry_after":0}');`, sha)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	return dir
}

func reader(t *testing.T, dir string, names ...string) *Readers {
	t.Helper()
	r, err := OpenReaders(dir, names)
	must(t, err)
	t.Cleanup(r.Close)
	return r
}

func TestAdaptersAndHonestMetrics(t *testing.T) {
	sha := strings.Repeat("a", 64)
	for _, mode := range []string{"lemma", "candidate", "mixed"} {
		t.Run(mode, func(t *testing.T) {
			dir := privateDir(t)
			w := testdb.Open(t, filepath.Join(dir, "data.db"))
			if mode != "candidate" {
				w.Exec(t, legacySchema+legacyTwo)
			}
			if mode != "lemma" {
				w.Exec(t, candidateSchema+candidateGate+candidateRow(sha)+candidateRow(sha))
			}
			dbs := reader(t, dir, "data.db").Tick()
			if dbs[0].Stale {
				t.Fatal("stale")
			}
			now := time.Date(2026, 12, 1, 0, 1, 0, 0, time.UTC)
			m, events := summarize(dbs, nil, now)
			if mode == "lemma" {
				if m.Verified != 0 || m.Legacy != 2 || m.Novel != 0 || m.Active != 1 || events[0].Status != "legacy_comparator" {
					t.Fatalf("comparator alone inflated metrics: %+v", m)
				}
			} else {
				if m.Verified != 1 || m.Novel != 1 || value(events[0].GateID) != 0 || value(events[0].Reason) != "evidence found" || strings.Join(events[0].Evidence, ",") != "a,b" ||
					value(events[1].WallMS) != 58.5 || value(events[1].ChallengeSHA) != sha || value(events[1].Target) != "v6_pos_target" || value(events[1].GateID) != 1 ||
					value(events[1].LeanAttempts) != 1 || value(events[1].CostUSD) != 0.02 {
					t.Fatalf("generated columns or payload lost: %+v %+v", m, events)
				}
				b, err := json.Marshal(events[1])
				must(t, err)
				for _, pair := range []string{`"tokens_in":0`, `"tokens_out":null`, `"repl_latency_ms":null`, `"comparator_pass":null`} {
					if !strings.Contains(string(b), pair) {
						t.Fatalf("null semantics: %s", b)
					}
				}
			}
			if mode == "mixed" && (len(dbs[0].Schemas) != 2 || m.Events != 5 || m.Legacy != 2) {
				t.Fatal(m)
			}
			if m.Owner != "unknown / manual" || m.Apollo != nil {
				t.Fatal(m)
			}
		})
	}
}

func TestLegacyLinkedReceiptAndAggregation(t *testing.T) {
	dir := privateDir(t)
	ar := privateDir(t)
	sha := fixtureAR(t, ar)
	c, err := OpenCatalog(ar, "", "")
	must(t, err)
	defer c.Close()
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, legacySchema+legacyTwo)
	r := reader(t, dir, "db")
	m, events := summarize(r.Tick(), c.List(), time.Now())
	if m.Verified != 1 || m.Legacy != 2 || events[0].ArchiveID == "" || events[0].Status != "legacy_comparator" {
		t.Fatalf("linked v6_pos_target: %+v", m)
	}
	other := c.List()[0]
	other.ID, other.SHA = "other_id", digest([]byte("another challenge"))
	ambiguous, rows := summarize(r.Tick(), append(c.List(), other), time.Now())
	if ambiguous.Verified != 0 || ambiguous.Legacy != 2 || rows[0].ArchiveID != "" {
		t.Fatal("ambiguous legacy receipt was linked")
	}
	w.Exec(t, candidateSchema+candidateRow(sha)+candidateRow(sha)+`
INSERT INTO lemma_events(stage,repl_latency_ms,tactic_cascade_attempts,tactic_cascade_hits,notes) VALUES
 ('tactic',5,2,2,'COMPILE_ERROR'),('tactic',0,8,1,''),('alphaevolve_search',1,0,0,''),
 ('loop_dry_run',700,80,79,'');
INSERT INTO lemma_events(stage,repl_latency_ms,notes) VALUES ('verify',-1,'Bearer hidden-log-value');`)
	m, events = summarize(r.Tick(), c.List(), time.Now())
	if m.Verified != 1 || m.Events != 8 || m.Errors != 1 || value(m.Apollo) != 0.3 || value(m.Median) != 12553 {
		t.Fatalf("metric drift: %+v", m)
	}
	var classified bool
	for _, e := range events {
		if value(e.Notes) == "COMPILE_ERROR" && value(e.SorryAfter) == 0 && e.Status == "compile_error" {
			classified = true
		}
		if strings.Contains(value(e.Notes), "hidden-log-value") {
			t.Fatal("leaked secret")
		}
	}
	if !classified {
		t.Fatal("compile failure reported as passing")
	}
	w.Exec(t, `INSERT INTO candidate_events(payload) SELECT json_set(payload,'$.track','track2') FROM candidate_events WHERE id=1;`)
	m, _ = summarize(r.Tick(), c.List(), time.Now())
	if m.Verified != 2 {
		t.Fatal("distinct track collapsed")
	}
}

func TestIndependentTargetIdentity(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	row := candidateRow(digest([]byte("challenge")))
	w.Exec(t, candidateSchema+row+row)
	r := reader(t, dir, "db")
	for i, sql := range []string{
		candidateRow(digest([]byte("other challenge"))),
		strings.Replace(row, "v6_pos_target", "other_target", 1),
	} {
		w.Exec(t, sql+sql)
		m, _ := summarize(r.Tick(), nil, time.Now())
		if m.Verified != i+2 {
			t.Fatalf("distinct identity %d: got %d targets, want %d", i, m.Verified, i+2)
		}
	}
}

func TestMeasuredZeroAndActiveRuns(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, legacySchema+`INSERT INTO lemma_events(comparator_pass,tactic_cascade_hits,tactic_cascade_attempts) VALUES (0,0,8);`)
	r := reader(t, dir, "db")
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	dbs := r.Tick()
	m, rows := summarize(dbs, nil, now)
	if m.Apollo == nil || *m.Apollo != 0 || m.Legacy != 0 || rows[0].Comparator == nil || *rows[0].Comparator || m.Active != 1 {
		t.Fatalf("zero or comparator lost: %+v", m)
	}
	for _, at := range []time.Time{now.Add(-time.Second), now.Add(2*time.Minute + time.Second)} {
		if m, _ := summarize(dbs, nil, at); m.Active != 0 {
			t.Fatalf("old/future event active at %s", at)
		}
	}
	dbs[0].Stale = true
	if m, _ := summarize(dbs, nil, now); m.Active != 0 {
		t.Fatal("stale reading counted as active")
	}
	w.Exec(t, `UPDATE lemma_events SET tactic_cascade_attempts=0;`)
	if m, _ := summarize(r.Tick(), nil, now); m.Apollo != nil {
		t.Fatal("0/0 must be null")
	}
}

func TestExclusiveDeleteLockAndRecovery(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, "PRAGMA journal_mode=DELETE;"+legacySchema+legacyTwo)
	r := reader(t, dir, "db")
	if s := r.Tick()[0]; s.Stale || len(s.Rows) != 2 {
		t.Fatal(s)
	}
	r.budget = 100 * time.Millisecond
	w.Exec(t, "BEGIN EXCLUSIVE; DELETE FROM lemma_events;")
	start := time.Now()
	s := r.Tick()[0]
	if elapsed := time.Since(start); !s.Stale || elapsed >= 400*time.Millisecond || elapsed < 70*time.Millisecond || len(s.Rows) != 2 {
		t.Fatalf("exclusive lock: stale=%v elapsed=%v rows=%d", s.Stale, elapsed, len(s.Rows))
	}
	w.Exec(t, "COMMIT;")
	r.budget = defaultReadBudget
	if s = r.Tick()[0]; s.Stale || len(s.Rows) != 0 {
		t.Fatal("did not recover after unlock")
	}
}

func TestWALCommittedSnapshotAndPersistentVersion(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, "PRAGMA journal_mode=WAL;"+legacySchema+legacyTwo)
	r := reader(t, dir, "db")
	w.Exec(t, "BEGIN IMMEDIATE; INSERT INTO lemma_events DEFAULT VALUES;")
	start := time.Now()
	s := r.Tick()[0]
	if elapsed := time.Since(start); s.Stale || len(s.Rows) != 2 || elapsed >= 500*time.Millisecond {
		t.Fatalf("uncommitted WAL read: stale=%v elapsed=%s rows=%d", s.Stale, elapsed, len(s.Rows))
	}
	c := r.open[s.Gen]
	if c == nil {
		t.Fatal("no connection")
	}
	w.Exec(t, "COMMIT;")
	next := r.Tick()[0]
	if next.Stale || r.open[s.Gen] != c || len(next.Rows) != 3 || next.version == s.version {
		t.Fatal("external commit missed")
	}
	if unchanged := r.Tick()[0]; unchanged.version != next.version || &unchanged.Rows[0] != &next.Rows[0] {
		t.Fatal("did not reuse committed snapshot")
	}
}

func checkpointedWAL(t *testing.T) string {
	t.Helper()
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, "PRAGMA journal_mode=WAL;"+candidateSchema+candidateGate)
	w.Close()
	for _, file := range []string{"db-wal", "db-shm"} {
		if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected closed WAL without %s", file)
		}
	}
	return dir
}

func TestCheckpointedWALAndShortLivedWriters(t *testing.T) {
	dir := checkpointedWAL(t)
	assertNoSidecars := func(stage string) {
		t.Helper()
		for _, file := range []string{"db-wal", "db-shm"} {
			if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s: reader created %s in writable directory", stage, file)
			}
		}
	}
	r := reader(t, dir, "db")
	s := r.Tick()[0]
	if s.Stale || len(s.Rows) != 1 || r.open[s.Gen] != nil {
		t.Fatalf("initial closed WAL snapshot failed or leaked handle: %+v open=%d", s, len(r.open))
	}
	assertNoSidecars("initial tick")
	if next := r.Tick()[0]; next.Stale || len(next.Rows) != 1 || &next.Rows[0] != &s.Rows[0] || len(r.open) != 0 {
		t.Fatal("closed WAL cache reuse failed or leaked handle on second tick")
	}
	assertNoSidecars("second tick")
	for n := 2; n <= 4; n++ {
		w := testdb.Open(t, filepath.Join(dir, "db"))
		w.Exec(t, candidateGate)
		w.Close()
		assertNoSidecars(fmt.Sprintf("writer %d close", n))
		if d := r.Tick()[0]; d.Stale || len(d.Rows) != n || d.Gen != s.Gen || len(r.open) != 0 {
			t.Fatalf("missed commit %d: %+v", n, d)
		}
		assertNoSidecars(fmt.Sprintf("reader tick after commit %d", n))
	}
}

func TestMissingWALStaysReadOnly(t *testing.T) {
	dir := checkpointedWAL(t)
	// Also stage a dirty WAL DB (-wal present, -shm absent) before making dir 0500.
	dirtyPath := filepath.Join(dir, "dirty.db")
	w := testdb.Open(t, dirtyPath)
	w.Exec(t, "PRAGMA journal_mode=WAL;"+candidateSchema+candidateGate)
	w.Close()
	save(t, dir, "dirty.db-wal", "dirty-wal-bytes")

	must(t, os.Chmod(dir, 0500))
	defer os.Chmod(dir, 0700)
	r := reader(t, dir, "db", "dirty.db", "absent.db")
	dbs := r.Tick()
	if len(dbs) != 3 {
		t.Fatalf("expected 3 readings, got %d", len(dbs))
	}
	// Cleanly checkpointed closed WAL reads via immutable=1 without creating sidecars.
	if dbs[0].Stale || len(dbs[0].Rows) != 1 {
		t.Fatalf("expected clean closed WAL readable in 0500 dir, got stale=%v rows=%d", dbs[0].Stale, len(dbs[0].Rows))
	}
	// Dirty WAL (-wal present, -shm absent) MUST NEVER use immutable=1 and MUST stay Stale.
	if !dbs[1].Stale || len(dbs[1].Rows) != 0 {
		t.Fatalf("dirty WAL without -shm must stay stale, got stale=%v rows=%d", dbs[1].Stale, len(dbs[1].Rows))
	}
	// Absent DB stays Stale without being created.
	if !dbs[2].Stale || len(dbs[2].Rows) != 0 {
		t.Fatalf("absent DB must stay stale, got stale=%v rows=%d", dbs[2].Stale, len(dbs[2].Rows))
	}
	for _, file := range []string{"db-wal", "db-shm", "dirty.db-shm", "absent.db"} {
		if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reader created %s", file)
		}
	}
	must(t, os.Chmod(dir, 0700))
	must(t, os.Remove(filepath.Join(dir, "dirty.db-wal")))
	after := r.Tick()
	if after[0].Stale || len(after[0].Rows) != 1 || after[1].Stale || len(after[1].Rows) != 1 {
		t.Fatalf("recovery failed after restoring permissions/checkpoint: %+v", after)
	}
	for _, file := range []string{"db-wal", "db-shm", "dirty.db-wal", "dirty.db-shm"} {
		if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reader created %s after recovery", file)
		}
	}
}

func TestQueryExecutionDeadline(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, `CREATE VIEW lemma_events AS WITH RECURSIVE f(n) AS
	(SELECT 0 UNION ALL SELECT n+1 FROM f WHERE n<100000000)
	SELECT sum(n) id,'track' track,'now' created_at FROM f;`)
	r := reader(t, dir, "db")
	r.budget = 100 * time.Millisecond
	start := time.Now()
	s := r.Tick()[0]
	if elapsed := time.Since(start); !s.Stale || elapsed >= 400*time.Millisecond || elapsed < 70*time.Millisecond {
		t.Fatalf("progress budget: stale=%v elapsed=%v", s.Stale, elapsed)
	}
}

func TestDBRotationAndRecheck(t *testing.T) {
	dir := privateDir(t)
	db := filepath.Join(dir, "db")
	w := testdb.Open(t, db)
	w.Exec(t, legacySchema+legacyTwo)
	w.Close()
	r := reader(t, dir, "db")
	a := r.Tick()[0]
	temp := filepath.Join(dir, "replacement")
	w = testdb.Open(t, temp)
	w.Exec(t, legacySchema)
	w.Close()
	must(t, os.Rename(temp, db))
	b := r.Tick()[0]
	if a.Stale || b.Stale || a.Gen == b.Gen || len(b.Rows) != 0 || len(r.open) != 1 {
		t.Fatal("rotation missed")
	}
	must(t, os.Symlink(db, db+"-wal"))
	if !r.Tick()[0].Stale || len(r.open) != 0 {
		t.Fatal("sidecar substitution not rejected")
	}
}

func TestDBRootAndSidecars(t *testing.T) {
	for _, mode := range []string{"db", "-wal", "-shm", "-journal", "ancestor", "root", "0775", "0777", "outside", "traversal", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			dir := privateDir(t)
			subdir := filepath.Join(dir, "parent")
			must(t, os.Mkdir(subdir, 0700))
			db := filepath.Join(subdir, "db")
			w := testdb.Open(t, db)
			w.Exec(t, legacySchema)
			w.Close()
			files := []string{"parent/db"}
			switch mode {
			case "db":
				must(t, os.Symlink("db", db+"link"))
				files[0] += "link"
			case "-wal", "-shm", "-journal":
				must(t, os.Symlink("db", db+mode))
			case "ancestor":
				must(t, os.Symlink("parent", filepath.Join(dir, "symlink")))
				files[0] = "symlink/db"
			case "root":
				ln := filepath.Join(privateDir(t), "root")
				must(t, os.Symlink(dir, ln))
				dir = ln
			case "0775":
				must(t, os.Chmod(subdir, 0775))
			case "0777":
				must(t, os.Chmod(subdir, 0777))
			case "outside":
				files[0] = filepath.Join(privateDir(t), "foreign.db")
			case "traversal":
				files[0] = "parent/../parent/db"
			case "duplicate":
				files = append(files, db)
			}
			if r, err := OpenReaders(dir, files); err == nil {
				r.Close()
				t.Fatal("unsafe database accepted")
			}
		})
	}
}

func TestNestedDBTrustAndSpecialNames(t *testing.T) {
	dir := privateDir(t)
	mid := filepath.Join(dir, "mid")
	must(t, os.MkdirAll(filepath.Join(mid, "leaf"), 0700))
	const db = "mid/leaf/db"
	w := testdb.Open(t, filepath.Join(dir, db))
	w.Exec(t, legacySchema+legacyTwo)
	w.Close()
	r := reader(t, dir, db)
	if d := r.Tick()[0]; d.Stale || len(d.Rows) != 2 {
		t.Fatal("valid nested database rejected")
	}
	reject := func(name string) {
		t.Helper()
		if opened, err := OpenReaders(dir, []string{name}); !errors.Is(err, errUntrusted) {
			if opened != nil {
				opened.Close()
			}
			t.Fatalf("expected untrusted %q, got %v", name, err)
		}
	}
	for _, name := range []string{":memory:", "file:db", "FILE:db?mode=ro"} {
		reject(name)
	}
	for _, parent := range []string{dir, mid} {
		must(t, os.Chmod(parent, 0775))
		reject(db)
		must(t, os.Chmod(parent, 0700))
	}
	must(t, os.Symlink("mid", filepath.Join(dir, "link")))
	reject("link/leaf/db")
}

func TestNullableSumsAndRecentWindow(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "db"))
	w.Exec(t, legacySchema+candidateSchema+`
INSERT INTO lemma_events(tactic_cascade_hits,tactic_cascade_attempts) VALUES (NULL,8);`)
	r := reader(t, dir, "db")
	m, _ := summarize(r.Tick(), nil, time.Now())
	if m.Apollo != nil {
		t.Fatal("missing hit measurements became a measured zero")
	}
	// SUM ignores null values in each operand independently. Both newer
	// candidate dry runs and legacy dry runs must leave the visible list intact.
	w.Exec(t, `
INSERT INTO lemma_events(tactic_cascade_hits,tactic_cascade_attempts) VALUES (1,2);
WITH RECURSIVE ids(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM ids WHERE i<160)
INSERT INTO candidate_events(payload) SELECT '{"track":"track1","candidate_id":"demo","outcome":"loop_dry_run"}' FROM ids;`)
	m, recent := summarize(r.Tick(), nil, time.Now())
	if value(m.Apollo) != 0.1 || m.Events != 2 || len(recent) != 2 {
		t.Fatalf("partial metrics or dry runs changed the ledger: Apollo %v, %d events, %d visible", value(m.Apollo), m.Events, len(recent))
	}
}

func TestReadOnlyRejectsWritesAndDSNInjection(t *testing.T) {
	dir := privateDir(t)
	weirdName := "odd?mode=rwc&cache=shared#frag.db"
	for _, name := range []string{"ro.db", weirdName} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			w := testdb.Open(t, path)
			w.Exec(t, "PRAGMA journal_mode=WAL;"+legacySchema+legacyTwo)
			// Keep writer open so live -wal/-shm exist and r.open holds a persistent mode=ro handle.

			r := reader(t, dir, name)
			s := r.Tick()[0]
			if s.Stale || len(s.Rows) != 2 {
				t.Fatalf("expected 2 rows from %q, got stale=%v rows=%d", name, s.Stale, len(s.Rows))
			}
			conn := r.open[s.Gen]
			if conn == nil || conn.db == nil {
				t.Fatal("missing live read-only handle")
			}

			writes := []string{
				`INSERT INTO lemma_events(track, notes) VALUES ('pwn', 'forged')`,
				`CREATE TABLE rogue(id INTEGER PRIMARY KEY)`,
				`UPDATE lemma_events SET track='pwn'`,
				`DELETE FROM lemma_events`,
			}
			for _, stmt := range writes {
				if _, err := conn.db.ExecContext(t.Context(), stmt); err == nil {
					t.Fatalf("read-only connection allowed write %q", stmt)
				}
			}
			// Even if query_only is toggled off on the session, mode=ro MUST still block writes.
			_, _ = conn.db.ExecContext(t.Context(), `PRAGMA query_only = 0`)
			for _, stmt := range writes[:2] {
				if _, err := conn.db.ExecContext(t.Context(), stmt); err == nil {
					t.Fatalf("mode=ro allowed write after PRAGMA query_only=0: %q", stmt)
				}
			}
			_, _ = conn.db.ExecContext(t.Context(), `PRAGMA query_only = 1`)

			// Confirm DB contents remain unmodified.
			if after := r.Tick()[0]; after.Stale || len(after.Rows) != 2 {
				t.Fatalf("database mutated after rejected writes: stale=%v rows=%d", after.Stale, len(after.Rows))
			}
			w.Close()

			// Also verify closed-WAL ephemeral immutable=1 handle rejects writes and creates no sidecars.
			immDB, err := openReaderWithOptions(t.Context(), path, defaultReadBudget, true)
			must(t, err)
			for _, stmt := range writes[:2] {
				if _, err := immDB.ExecContext(t.Context(), stmt); err == nil {
					_ = immDB.Close()
					t.Fatalf("immutable=1 connection allowed write %q", stmt)
				}
			}
			_ = immDB.Close()
		})
	}

	// Opening a missing path with embedded query params must fail closed without creating any file.
	missingInjected := filepath.Join(dir, "never?mode=rwc.db")
	if db, err := openReader(t.Context(), missingInjected); err == nil {
		_ = db.Close()
		t.Fatal("openReader succeeded on missing file")
	}
	for _, candidate := range []string{"never?mode=rwc.db", "never"} {
		if _, err := os.Lstat(filepath.Join(dir, candidate)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("openReader created %q", candidate)
		}
	}

	// Reject URI, relative, empty, NUL, directory, and symlink paths directly in openReader/readOnlyDSN.
	for _, bad := range []string{"", " ", "relative.db", ":memory:", "file:/tmp/x.db", "FILE:/tmp/x.db?mode=rwc", filepath.Join(dir, "bad\x00.db")} {
		if _, err := readOnlyDSN(bad); !errors.Is(err, errUntrusted) {
			t.Fatalf("readOnlyDSN accepted %q: %v", bad, err)
		}
	}
	if db, err := openReader(t.Context(), dir); !errors.Is(err, errUntrusted) {
		if db != nil {
			_ = db.Close()
		}
		t.Fatalf("openReader accepted directory: %v", err)
	}
	sym := filepath.Join(dir, "sym.db")
	must(t, os.Symlink(filepath.Join(dir, "ro.db"), sym))
	if db, err := openReader(t.Context(), sym); !errors.Is(err, errUntrusted) {
		if db != nil {
			_ = db.Close()
		}
		t.Fatalf("openReader accepted symlink: %v", err)
	}
}

func TestCorruptedEmptyAndMissingDBGraceful(t *testing.T) {
	dir := privateDir(t)
	save(t, dir, "corrupt.db", "not a valid sqlite database\x00\xff\xfe")
	save(t, dir, "empty.db", "")

	r := reader(t, dir, "corrupt.db", "empty.db", "absent.db")
	readings := r.Tick()
	if len(readings) != 3 {
		t.Fatalf("expected 3 readings, got %d", len(readings))
	}
	for _, rd := range readings {
		if !rd.Stale || len(rd.Rows) != 0 {
			t.Fatalf("expected stale empty reading for %q, got stale=%v rows=%d", rd.Name, rd.Stale, len(rd.Rows))
		}
	}
	for _, sidecar := range []string{
		"corrupt.db-wal", "corrupt.db-shm",
		"empty.db-wal", "empty.db-shm",
		"absent.db", "absent.db-wal", "absent.db-shm",
	} {
		if _, err := os.Lstat(filepath.Join(dir, sidecar)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read-only observer created unexpected file %q", sidecar)
		}
	}
}

func TestUnifiedT02TelemetryStoreCompatibility(t *testing.T) {
	dir := privateDir(t)
	dbPath := filepath.Join(dir, "telemetry.db")
	store, err := telemetry.Open(dbPath)
	must(t, err)
	defer store.Close()

	ctx := t.Context()
	_, err = store.LogEvent(ctx, telemetry.Event{
		RunID:                 "run-t09",
		Track:                 "track1",
		ProblemID:             "prob-1",
		Wave:                  2,
		Stage:                 "verify",
		LemmaName:             "thm_verified",
		Source:                "verifier",
		ComparatorPass:        true,
		ReplLatencyMS:         42.5,
		TacticCascadeHits:     3,
		TacticCascadeAttempts: 5,
		TokensIn:              100,
		TokensOut:             50,
		CostUSD:               0.12,
	})
	must(t, err)
	_, err = store.LogEvent(ctx, telemetry.Event{
		RunID:     "run-t09",
		Track:     "track1",
		ProblemID: "prob-1",
		Stage:     "manual",
		Source:    "manual",
		Notes:     "operator note",
	})
	must(t, err)
	_, err = store.LogEvent(ctx, telemetry.Event{
		RunID:          "run-t09",
		Track:          "track1",
		ProblemID:      "prob-1",
		Stage:          "verify",
		ComparatorPass: true, // empty Source must default to legacy_unattested in T02
	})
	must(t, err)

	gate, err := store.RecordGate("track1", "cand-1", novelty.NoveltyVerdict{
		Verdict:  novelty.Pass,
		Reason:   "novel gap confirmed",
		Evidence: []string{"openalex:0"},
	}, false)
	must(t, err)

	sha := strings.Repeat("b", 64)
	must(t, store.RecordVerification(gate, verifier.Receipt{
		TargetDecl:      "Challenge.thm_verified",
		ChallengeSHA256: sha,
		ElapsedMS:       120,
		Status:          "verified",
		SandboxEnforced: true,
		ComparatorPass:  true,
		LeancheckerPass: true,
		SorryCount:      0,
	}, telemetry.Usage{TokensIn: 20, TokensOut: 10, CostUSD: 0.05}))

	r := reader(t, dir, "telemetry.db")
	dbs := r.Tick()
	if len(dbs) != 1 || dbs[0].Stale {
		t.Fatalf("failed to read live T02 telemetry store: %+v", dbs)
	}
	if !slices.Contains(dbs[0].Schemas, "lemma_events") || !slices.Contains(dbs[0].Schemas, "candidate_events") {
		t.Fatalf("expected both unified T02 schemas, got %v", dbs[0].Schemas)
	}

	sources := map[string]int{}
	for _, row := range dbs[0].Rows {
		if row.Table == "lemma_events" && row.Source != nil {
			sources[*row.Source]++
		}
	}
	for _, want := range []string{"verifier", "manual", "legacy_unattested"} {
		if sources[want] != 1 {
			t.Fatalf("missing lemma_events.source=%q in observer rows: %+v", want, sources)
		}
	}

	m, _ := summarize(dbs, nil, time.Now().UTC())
	if m.Events != 5 || m.Verified != 1 || m.Novel != 1 || value(m.Apollo) != 0.6 || value(m.Median) != 42.5 {
		t.Fatalf("unexpected metrics from unified T02 store: %+v", m)
	}
}

func TestZeroCGOInObserverPackages(t *testing.T) {
	cgoDirective := "#" + "cgo"
	sqliteHeader := "#" + "include <sqlite" + "3.h>"
	roots := []string{
		".",
		filepath.Join("..", "..", "cmd", "ar-observer"),
	}
	fset := token.NewFileSet()
	var checked int
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			checked++
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				if imp.Path.Value == `"C"` {
					t.Errorf("CGO import found in %s", path)
				}
			}
			for _, cg := range f.Comments {
				text := cg.Text()
				if strings.Contains(text, cgoDirective) || strings.Contains(text, sqliteHeader) {
					t.Errorf("CGO/sqlite header directive found in comment of %s", path)
				}
			}
			return nil
		})
		must(t, err)
	}
	if checked < 10 {
		t.Fatalf("expected to inspect observer and cmd/ar-observer Go files, only checked %d", checked)
	}
}

func TestQueryExecutionDeadlineRow2AndMaterializePlan(t *testing.T) {
	t.Run("two-row-view-interrupts-row-2", func(t *testing.T) {
		dir := privateDir(t)
		w := testdb.Open(t, filepath.Join(dir, "db"))
		// Row 1 returns immediately (<1ms); row 2 evaluates a 100M-step recursive CTE.
		// Without outer TEMP B-TREE materialization, modernc.org/sqlite clears
		// Xsqlite3_progress_handler after row 1 and row 2 runs past the budget (~2s+).
		w.Exec(t, `CREATE VIEW lemma_events AS
			SELECT 1 AS id, 'track1' AS track, '2026-12-01T00:00:00Z' AS created_at
			UNION ALL
			SELECT max(n) AS id, 'track1' AS track, '2026-12-01T00:00:01Z' AS created_at FROM (
				WITH RECURSIVE f(n) AS (SELECT 2 UNION ALL SELECT n+1 FROM f WHERE n < 100000000)
				SELECT n FROM f
			);`)
		r := reader(t, dir, "db")
		r.budget = 100 * time.Millisecond
		start := time.Now()
		s := r.Tick()[0]
		elapsed := time.Since(start)
		if !s.Stale || elapsed >= 400*time.Millisecond || elapsed < 70*time.Millisecond {
			t.Fatalf("row-2 deadline failed: stale=%v elapsed=%v rows=%d", s.Stale, elapsed, len(s.Rows))
		}
	})

	t.Run("explain-query-plan-materializes-indexed-table", func(t *testing.T) {
		dir := privateDir(t)
		dbPath := filepath.Join(dir, "indexed.db")
		w := testdb.Open(t, dbPath)
		w.Exec(t, legacySchema+legacyTwo)
		w.Close()

		db, err := openReader(t.Context(), dbPath)
		must(t, err)
		defer db.Close()

		tx, err := db.BeginTx(t.Context(), nil)
		must(t, err)
		defer tx.Rollback()
		cols, err := tableColumns(t.Context(), tx, "lemma_events")
		must(t, err)
		query, err := buildAdapterQuery("lemma_events", adapters[0].fields, cols)
		must(t, err)

		rows, err := tx.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query)
		must(t, err)
		defer rows.Close()
		var details []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			must(t, rows.Scan(&id, &parent, &notused, &detail))
			details = append(details, detail)
		}
		must(t, rows.Err())
		plan := strings.Join(details, "\n")
		if !strings.Contains(plan, "USE TEMP B-TREE FOR ORDER BY") {
			t.Fatalf("expected outer TEMP B-TREE materialization in EXPLAIN QUERY PLAN, got:\n%s", plan)
		}
	})
}

func TestT02SourceGatesVerifiedTargetsWithRealArchive(t *testing.T) {
	dir := privateDir(t)
	ar := privateDir(t)
	fixtureAR(t, ar)
	cat, err := OpenCatalog(ar, "", "")
	must(t, err)
	defer cat.Close()
	if len(cat.List()) != 1 {
		t.Fatalf("expected 1 fixture archive, got %d", len(cat.List()))
	}

	dbPath := filepath.Join(dir, "telemetry.db")
	store, err := telemetry.Open(dbPath)
	must(t, err)
	defer store.Close()

	// Insert comparator_pass=1 rows for non-verifier sources matching the real archive's target.
	for _, src := range []string{"archive_replay", "legacy_unattested", "manual", "compress"} {
		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-gate",
			Track:          "track1",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         src,
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)
	}
	// Also test raw empty string and SQLite BLOB storage-class spoofing ("verifier" as BLOB).
	w := testdb.Open(t, dbPath)
	w.Exec(t, `INSERT INTO lemma_events(run_id, track, stage, lemma_name, comparator_pass, sorry_after, created_at, source) VALUES
		('run-gate', 'track1', 'verify', 'v6_pos_target', 1, 0, '2026-12-01T00:00:05Z', ''),
		('run-gate', 'track1', 'verify', 'v6_pos_target', 1, 0, '2026-12-01T00:00:06Z', X'7665726966696572');`)

	r := reader(t, dir, "telemetry.db")
	m, events := summarize(r.Tick(), cat.List(), time.Now().UTC())
	if m.Verified != 0 || m.Legacy != 0 {
		t.Fatalf("non-verifier sources incremented verified/legacy counts with real archive: %+v", m)
	}
	for _, e := range events {
		if e.ArchiveID != "" {
			t.Fatalf("non-verifier row linked to archive: %+v", e)
		}
	}

	// Archive track metadata guard: an archive bound to track1 must not credit track2.
	trackedArchives := append([]Archive(nil), cat.List()...)
	trackedArchives[0].Track = "track1"
	_, err = store.LogEvent(t.Context(), telemetry.Event{
		RunID:          "run-gate",
		Track:          "track2",
		Stage:          "verify",
		LemmaName:      "v6_pos_target",
		Source:         "verifier",
		ComparatorPass: true,
		SorryAfter:     0,
	})
	must(t, err)
	m, events = summarize(r.Tick(), trackedArchives, time.Now().UTC())
	if m.Verified != 0 {
		t.Fatalf("mismatched track verifier row credited archive target: %+v", m)
	}
	for _, e := range events {
		if e.ArchiveID != "" {
			t.Fatalf("mismatched track row linked to archive: %+v", e)
		}
	}

	// Matching track + source='verifier' + comparator_pass=1 MUST increment kernel_verified_targets.
	_, err = store.LogEvent(t.Context(), telemetry.Event{
		RunID:          "run-gate",
		Track:          "track1",
		Stage:          "verify",
		LemmaName:      "v6_pos_target",
		Source:         "verifier",
		ComparatorPass: true,
		SorryAfter:     0,
	})
	must(t, err)
	m, events = summarize(r.Tick(), trackedArchives, time.Now().UTC())
	if m.Verified != 1 || m.Legacy != 2 {
		t.Fatalf("matching verifier row failed to credit archive target: %+v", m)
	}
	var linked bool
	for _, e := range events {
		if e.Track == "track1" && value(e.Source) == "verifier" && e.ArchiveID == trackedArchives[0].ID {
			linked = true
		}
	}
	if !linked {
		t.Fatal("verifier row was not linked to matching track archive")
	}
}

func TestOversizedCellRejectedInSQLite(t *testing.T) {
	t.Run("lemma-events-ascii-and-utf8-over-1mib", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			val  string
		}{
			{"ascii", strings.Repeat("x", maxRowBytes+1024)},
			// 600k 2-byte UTF-8 runes = 1.2 MiB bytes (> maxRowBytes) despite < maxRowBytes runes.
			{"multibyte-utf8", strings.Repeat("é", maxRowBytes/2+1024)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := privateDir(t)
				dbPath := filepath.Join(dir, "big.db")
				w := testdb.Open(t, dbPath)
				w.Exec(t, legacySchema)
				w.Exec(t, fmt.Sprintf("INSERT INTO lemma_events(notes) VALUES ('%s');", tc.val))
				w.Close()

				// Verify SQL itself returns empty payload + oversized=1 without allocating >1 MiB in Go.
				db, err := openReader(t.Context(), dbPath)
				must(t, err)
				tx, err := db.BeginTx(t.Context(), nil)
				must(t, err)
				cols, err := tableColumns(t.Context(), tx, "lemma_events")
				must(t, err)
				q, err := buildAdapterQuery("lemma_events", adapters[0].fields, cols)
				must(t, err)
				var raw string
				var oversized int
				must(t, tx.QueryRowContext(t.Context(), q).Scan(&raw, &oversized))
				_ = tx.Rollback()
				_ = db.Close()
				if raw != "" || oversized != 1 {
					t.Fatalf("SQLite did not suppress oversized cell before Go scan: len(raw)=%d oversized=%d", len(raw), oversized)
				}

				r := reader(t, dir, "big.db")
				if s := r.Tick()[0]; !s.Stale || len(s.Rows) != 0 {
					t.Fatalf("oversized lemma_events cell not rejected: stale=%v rows=%d", s.Stale, len(s.Rows))
				}
			})
		}
	})

	t.Run("candidate-events-payload-over-1mib", func(t *testing.T) {
		dir := privateDir(t)
		dbPath := filepath.Join(dir, "bigcand.db")
		w := testdb.Open(t, dbPath)
		w.Exec(t, candidateSchema)
		bigPayload := fmt.Sprintf(`{"track":"track1","candidate_id":"c","outcome":"search","pad":"%s"}`, strings.Repeat("a", maxRowBytes+2048))
		w.Exec(t, fmt.Sprintf("INSERT INTO candidate_events(payload) VALUES ('%s');", bigPayload))
		w.Close()

		db, err := openReader(t.Context(), dbPath)
		must(t, err)
		tx, err := db.BeginTx(t.Context(), nil)
		must(t, err)
		cols, err := tableColumns(t.Context(), tx, "candidate_events")
		must(t, err)
		q, err := buildAdapterQuery("candidate_events", adapters[1].fields, cols)
		must(t, err)
		var raw string
		var oversized int
		must(t, tx.QueryRowContext(t.Context(), q).Scan(&raw, &oversized))
		_ = tx.Rollback()
		_ = db.Close()
		if raw != "" || oversized != 1 {
			t.Fatalf("SQLite did not suppress oversized candidate payload: len(raw)=%d oversized=%d", len(raw), oversized)
		}

		r := reader(t, dir, "bigcand.db")
		if s := r.Tick()[0]; !s.Stale || len(s.Rows) != 0 {
			t.Fatalf("oversized candidate_events payload not rejected: stale=%v rows=%d", s.Stale, len(s.Rows))
		}
	})
}

func TestWALTOCTOUVanishedSidecarsRecheck(t *testing.T) {
	t.Run("direct-readPersistent-rejects-vanished-sidecars", func(t *testing.T) {
		dir := checkpointedWAL(t)
		r := reader(t, dir, "db")
		realIDs, err := r.root.check("db", true)
		must(t, err)

		// Simulate tickOne observing a live WAL pair right before the writer closed.
		staleLive := realIDs
		staleLive.wal = "1:99991"
		staleLive.shm = "1:99992"
		live := map[string]*connection{}
		if _, err := r.readPersistent("db", staleLive, live, true); !errors.Is(err, errClosedWAL) {
			t.Fatalf("expected errClosedWAL when live sidecars vanished, got %v", err)
		}
		if len(live) != 0 || len(r.open) != 0 {
			t.Fatalf("persistent handle opened despite vanished sidecars: live=%d open=%d", len(live), len(r.open))
		}
		// Defense in depth: even requireLiveWAL=false refuses plain mode=ro on closed WAL.
		if _, err := r.readPersistent("db", realIDs, live, false); !errors.Is(err, errClosedWAL) {
			t.Fatalf("expected errClosedWAL on WAL-header DB with absent sidecars, got %v", err)
		}
		for _, suffix := range []string{"db-wal", "db-shm"} {
			if _, err := os.Lstat(filepath.Join(dir, suffix)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("readPersistent created %s", suffix)
			}
		}
	})

	t.Run("tickOne-reclassifies-on-vanished-sidecars-without-creating-files", func(t *testing.T) {
		dir := privateDir(t)
		dbPath := filepath.Join(dir, "db")
		w := testdb.Open(t, dbPath)
		w.Exec(t, "PRAGMA journal_mode=WAL;"+candidateSchema+candidateGate)

		r := reader(t, dir, "db")
		hookFired := false
		r.beforePersistentOpen = func(string) {
			hookFired = true
			// Writer closes and checkpoints cleanly right before readPersistent opens.
			w.Close()
		}
		s := r.Tick()[0]
		if !hookFired {
			t.Fatal("beforePersistentOpen hook did not fire")
		}
		if s.Stale || len(s.Rows) != 1 || len(r.open) != 0 {
			t.Fatalf("reclassification after vanished sidecars failed: stale=%v rows=%d open=%d", s.Stale, len(s.Rows), len(r.open))
		}
		for _, suffix := range []string{"db-wal", "db-shm"} {
			if _, err := os.Lstat(filepath.Join(dir, suffix)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("TOCTOU recheck created %s", suffix)
			}
		}
	})
}

func TestForgedSourceVerifiedAndControlCharRejected(t *testing.T) {
	t.Run("source-verified-without-archive", func(t *testing.T) {
		dir := privateDir(t)
		dbPath := filepath.Join(dir, "telemetry.db")
		store, err := telemetry.Open(dbPath)
		must(t, err)
		defer store.Close()

		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-forged",
			Track:          "track1",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         "verified",
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)

		r := reader(t, dir, "telemetry.db")
		m, events := summarize(r.Tick(), nil, time.Now().UTC())
		if m.Verified != 0 || m.Legacy != 0 {
			t.Fatalf("source='verified' inflated metrics with zero archives: %+v", m)
		}
		if len(events) != 1 || events[0].Status != "unattested_comparator" || events[0].ArchiveID != "" {
			t.Fatalf("expected unattested_comparator status, got %+v", events)
		}
	})

	t.Run("control-char-source-and-archive-replay-with-real-archive", func(t *testing.T) {
		dir := privateDir(t)
		ar := privateDir(t)
		fixtureAR(t, ar)
		cat, err := OpenCatalog(ar, "", "")
		must(t, err)
		defer cat.Close()

		dbPath := filepath.Join(dir, "telemetry.db")
		store, err := telemetry.Open(dbPath)
		must(t, err)
		defer store.Close()

		for _, rawSrc := range []string{"veri\rfier", "veri\x00fier", "\x1b[31mverifier\x1b[0m", "verified", "archive_replay"} {
			_, err = store.LogEvent(t.Context(), telemetry.Event{
				RunID:          "run-ctrl",
				Track:          "track1",
				Stage:          "verify",
				LemmaName:      "v6_pos_target",
				Source:         rawSrc,
				ComparatorPass: true,
				SorryAfter:     0,
			})
			must(t, err)
		}

		r := reader(t, dir, "telemetry.db")
		m, events := summarize(r.Tick(), cat.List(), time.Now().UTC())
		if m.Verified != 0 || m.Legacy != 0 {
			t.Fatalf("crafted control-char or untrusted source credited verified archive: %+v", m)
		}
		var replayCount, unattestedCount int
		for _, e := range events {
			if e.ArchiveID != "" || e.Status == "verified" || e.Status == "legacy_comparator" {
				t.Fatalf("untrusted source escaped gating: %+v", e)
			}
			switch e.Status {
			case "archive_replay":
				replayCount++
			case "unattested_comparator":
				unattestedCount++
			default:
				t.Fatalf("unexpected untrusted comparator status %q", e.Status)
			}
		}
		if replayCount != 1 || unattestedCount != 4 {
			t.Fatalf("unexpected status breakdown: archive_replay=%d unattested_comparator=%d", replayCount, unattestedCount)
		}
	})
}

func TestRealVerifierReceiptWithoutTrackZeroCrossTrackInflation(t *testing.T) {
	t.Run("untracked-receipt-single-attribution-and-no-cross-track-inflation", func(t *testing.T) {
		dir := privateDir(t)
		ar := privateDir(t)
		// Real verifier.Receipt JSON has NO "track" field and lives under out/a/b/.
		fixtureAR(t, ar)
		cat, err := OpenCatalog(ar, "", "")
		must(t, err)
		defer cat.Close()
		if len(cat.List()) != 1 || cat.List()[0].Track != "" {
			t.Fatalf("expected single untracked real receipt archive, got %+v", cat.List())
		}

		dbPath := filepath.Join(dir, "telemetry.db")
		store, err := telemetry.Open(dbPath)
		must(t, err)
		defer store.Close()

		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-1",
			Track:          "track1",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         "verifier",
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)

		r := reader(t, dir, "telemetry.db")
		m, events := summarize(r.Tick(), cat.List(), time.Now().UTC())
		if m.Verified != 1 || len(events) != 1 || events[0].ArchiveID != cat.List()[0].ID {
			t.Fatalf("single-track real receipt attribution failed: m=%+v events=%+v", m, events)
		}

		// Adding a second distinct track claiming the same untracked receipt MUST NOT
		// inflate kernel_verified_targets to 2 or misattribute ArchiveID across tracks.
		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-2",
			Track:          "track2",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         "verifier",
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)

		m, events = summarize(r.Tick(), cat.List(), time.Now().UTC())
		if m.Verified != 1 {
			t.Fatalf("cross-track double counting on untracked receipt: got Verified=%d, want 1", m.Verified)
		}
		for _, e := range events {
			if e.ArchiveID != "" {
				t.Fatalf("ambiguous untracked receipt misattributed to track %q: %+v", e.Track, e)
			}
		}
	})

	t.Run("path-inferred-track-from-real-receipt-enforced-strictly", func(t *testing.T) {
		dir := privateDir(t)
		ar := privateDir(t)
		challenge := "namespace Challenge\ndef v6_pos_target : Prop := True\nend Challenge\n"
		solution := "namespace Solution.Main\nlemma helper : True := by trivial\ntheorem v6_pos_target : Challenge.v6_pos_target := by exact helper\nend Solution.Main\n"
		save(t, ar, "controls/demo/Challenge.lean", challenge)
		save(t, ar, "controls/demo/Solution/Main.lean", solution)
		rec := verifier.Receipt{
			SchemaVersion:     "ar-v6.audit.v1",
			Status:            "verified",
			TargetDecl:        "v6_pos_target",
			ChallengePath:     "controls/demo/Challenge.lean",
			ChallengeSHA256:   digest([]byte(challenge)),
			LeanVersion:       "Lean 4",
			ResolvedGoalDecl:  "Challenge.v6_pos_target",
			ResolvedProofDecl: "Solution.Main.v6_pos_target",
			Axioms:            []string{},
			ComparatorPass:    true,
			LeancheckerPass:   true,
			SandboxEnforced:   true,
			SandboxBackend:    "bwrap-unshare-net",
			SolutionFiles:     []verifier.FileDigest{{Path: "Solution/Main.lean", SHA256: digest([]byte(solution)), LOC: 4}},
		}
		b, err := json.Marshal(rec)
		must(t, err)
		if strings.Contains(string(b), `"track"`) {
			t.Fatal("verifier.Receipt unexpectedly contains track field")
		}
		save(t, ar, "out/track1/demo/audit-receipt.json", string(b))

		cat, err := OpenCatalog(ar, "", "")
		must(t, err)
		defer cat.Close()
		if len(cat.List()) != 1 || cat.List()[0].Track != "track1" {
			t.Fatalf("expected inferred Track='track1' from out/track1/demo/, got %+v", cat.List())
		}

		dbPath := filepath.Join(dir, "telemetry.db")
		store, err := telemetry.Open(dbPath)
		must(t, err)
		defer store.Close()

		// Wrong track must NOT match or increment Verified.
		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-wrong",
			Track:          "track2",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         "verifier",
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)
		r := reader(t, dir, "telemetry.db")
		m, events := summarize(r.Tick(), cat.List(), time.Now().UTC())
		if m.Verified != 0 || events[0].ArchiveID != "" {
			t.Fatalf("wrong track matched path-inferred track1 archive: m=%+v events=%+v", m, events)
		}

		// Matching track1 MUST match once.
		_, err = store.LogEvent(t.Context(), telemetry.Event{
			RunID:          "run-right",
			Track:          "track1",
			Stage:          "verify",
			LemmaName:      "v6_pos_target",
			Source:         "verifier",
			ComparatorPass: true,
			SorryAfter:     0,
		})
		must(t, err)
		m, events = summarize(r.Tick(), cat.List(), time.Now().UTC())
		if m.Verified != 1 {
			t.Fatalf("expected Verified=1 for matching track1, got %+v", m)
		}
		for _, e := range events {
			if e.Track == "track2" && e.ArchiveID != "" {
				t.Fatalf("track2 row misattributed to track1 archive: %+v", e)
			}
			if e.Track == "track1" && e.ArchiveID != cat.List()[0].ID {
				t.Fatalf("track1 row not linked to track1 archive: %+v", e)
			}
		}
	})
}
