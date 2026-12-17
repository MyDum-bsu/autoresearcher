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
	r.budget = 100 * time.Millisecond
	if s := r.Tick()[0]; s.Stale || len(s.Rows) != 2 {
		t.Fatal(s)
	}
	w.Exec(t, "BEGIN EXCLUSIVE; DELETE FROM lemma_events;")
	start := time.Now()
	s := r.Tick()[0]
	if elapsed := time.Since(start); !s.Stale || elapsed >= 200*time.Millisecond || elapsed < 70*time.Millisecond || len(s.Rows) != 2 {
		t.Fatalf("exclusive lock: stale=%v elapsed=%v rows=%d", s.Stale, elapsed, len(s.Rows))
	}
	w.Exec(t, "COMMIT;")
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
	if elapsed := time.Since(start); s.Stale || len(s.Rows) != 2 || elapsed >= 100*time.Millisecond {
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
	r := reader(t, dir, "db")
	s := r.Tick()[0]
	c := r.open[s.Gen]
	if s.Stale || len(s.Rows) != 1 || c == nil || c.ids.wal == "" || c.ids.shm == "" {
		t.Fatalf("initial WAL snapshot or sidecar identities missing: %+v", s)
	}
	if next := r.Tick()[0]; next.Stale || r.open[s.Gen] != c || next.version != s.version {
		t.Fatal("connection churn on second tick")
	}
	for n := 2; n <= 4; n++ {
		w := testdb.Open(t, filepath.Join(dir, "db"))
		w.Exec(t, candidateGate)
		w.Close()
		if d := r.Tick()[0]; d.Stale || len(d.Rows) != n || d.Gen != s.Gen {
			t.Fatalf("missed commit %d: %+v", n, d)
		}
	}
}

func TestMissingWALStaysReadOnly(t *testing.T) {
	dir := checkpointedWAL(t)
	must(t, os.Chmod(dir, 0500))
	defer os.Chmod(dir, 0700)
	r := reader(t, dir, "db", "absent.db")
	for _, db := range r.Tick() {
		if !db.Stale {
			t.Errorf("expected stale %q", db.Name)
		}
	}
	for _, file := range []string{"db-wal", "db-shm", "absent.db"} {
		if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reader created %s", file)
		}
	}
	must(t, os.Chmod(dir, 0700))
	if s := r.Tick()[0]; s.Stale || len(s.Rows) != 1 {
		t.Fatal("WAL recovery failed")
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
	if elapsed := time.Since(start); !s.Stale || elapsed >= 200*time.Millisecond || elapsed < 70*time.Millisecond {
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
			w.Close()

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
