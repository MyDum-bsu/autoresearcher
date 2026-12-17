package observer

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdint.h>
#include <stdlib.h>
#include <time.h>

typedef struct {
	sqlite3 *db;
	int64_t deadline;
} observer_reader;

static int64_t monotonic_ns(void) {
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (int64_t)ts.tv_sec * 1000000000LL + ts.tv_nsec;
}
static int expired(void *ctx) {
	return monotonic_ns() >= ((observer_reader *)ctx)->deadline;
}
static int wait_for_lock(void *ctx, int iteration) {
	int64_t left = ((observer_reader *)ctx)->deadline - monotonic_ns();
	if (left <= 0) return 0;
	struct timespec slice = {0, left > 5000000 ? 5000000 : (long)left};
	nanosleep(&slice, NULL);
	return !expired(ctx);
}
static observer_reader *open_reader(const char *path) {
	observer_reader *r = calloc(1, sizeof(*r));
	if (!r) return NULL;
	if (sqlite3_open_v2(path, &r->db, SQLITE_OPEN_READONLY, NULL) != SQLITE_OK
	    || sqlite3_db_readonly(r->db, "main") != 1
	    || sqlite3_busy_handler(r->db, wait_for_lock, r) != SQLITE_OK) {
		sqlite3_close(r->db);
		free(r);
		return NULL;
	}
	sqlite3_limit(r->db, SQLITE_LIMIT_LENGTH, 1024*1024);
	sqlite3_progress_handler(r->db, 1000, expired, r);
	return r;
}
static void start_budget(observer_reader *r) {
	r->deadline = monotonic_ns() + 100000000LL;
}
static int read_step(observer_reader *r, sqlite3_stmt *s) {
	if (expired(r)) return SQLITE_INTERRUPT;
	return sqlite3_step(s);
}
static void end_read(observer_reader *r) {
	// No writes to undo. Release the read lock even after an interrupt.
	if (!sqlite3_get_autocommit(r->db))
		sqlite3_exec(r->db, "ROLLBACK", NULL, NULL, NULL);
}
static void close_reader(observer_reader *r) {
	sqlite3_close(r->db);
	free(r);
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"
)

type Reading struct {
	Name    string   `json:"name"`
	Gen     string   `json:"db_gen"`
	Stale   bool     `json:"stale"`
	Schemas []string `json:"schemas"`
	Rows    []Event  `json:"-"`
	version int64
}

type connection struct {
	handle *C.observer_reader
	ids    fileSet
	name   string
	last   Reading
}

func (c *connection) close() {
	if c.handle != nil {
		C.close_reader(c.handle)
		c.handle = nil
	}
}

// Readers has a single owner, the sampling goroutine. The inode (not a path
// alias) owns the connection and its private PRAGMA data_version counter.
type Readers struct {
	root  *dbRoot
	names []string
	open  map[string]*connection
	last  map[string]Reading
}

func OpenReaders(dir string, paths []string) (*Readers, error) {
	r := &Readers{open: make(map[string]*connection), last: make(map[string]Reading)}
	if len(paths) == 0 {
		return r, nil
	}
	var err error
	r.root, err = openDBRoot(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, path := range paths {
		name, err := r.root.relative(path)
		if err != nil || seen[name] {
			r.Close()
			return nil, errUntrusted
		}
		seen[name] = true
		if _, err = r.root.check(name, true); err != nil && !errors.Is(err, errMissing) {
			r.Close()
			return nil, err
		}
		r.names = append(r.names, name)
	}
	return r, nil
}

func (r *Readers) Close() {
	for _, c := range r.open {
		c.close()
	}
	if r.root != nil {
		r.root.root.Close()
	}
}

func (r *Readers) Tick() []Reading {
	list := make([]Reading, 0, len(r.names))
	live := make(map[string]*connection)
	for _, name := range r.names {
		ids, err := r.root.check(name, false)
		if _, duplicate := live[ids.gen]; duplicate && ids.gen != "" {
			continue
		}
		c := r.open[ids.gen]
		if err == nil && (c == nil || c.ids != ids || c.name != name || c.handle == nil) {
			if c != nil {
				c.close()
			}
			ids, err = r.root.check(name, true)
			if err == nil {
				path := C.CString(filepath.Join(r.root.dir, name))
				c = &connection{handle: C.open_reader(path), ids: ids, name: name}
				C.free(unsafe.Pointer(path))
				if c.handle == nil {
					err = errMissing
				}
			}
		}
		var reading Reading
		if err == nil {
			previous := c.last.version
			reading, err = c.read()
			// SQLite can initialize WAL coordination files on the first read
			// or after a journal mode change. Refresh without closing file
			// descriptors, which would release process-scoped POSIX locks.
			if err == nil && ids.wal == "" && reading.version != previous {
				var current fileSet
				current, err = r.root.check(name, false)
				if err == nil && current.gen != ids.gen {
					err = errUntrusted
				}
				if err != nil {
					c.close()
				} else {
					c.ids = current
				}
			}
			if c.handle != nil {
				live[ids.gen] = c
			}
		}
		if err != nil {
			// Never attribute old rows to a replacement inode.
			if errors.Is(err, errUntrusted) {
				delete(r.last, name)
			}
			if old := r.last[name]; old.Gen == ids.gen || ids.gen == "" {
				reading = old
			} else {
				reading = Reading{}
			}
			reading.Stale = true
		}
		reading.Name = name
		reading.Gen = ids.gen
		if reading.Schemas == nil {
			reading.Schemas = []string{}
		}
		list = append(list, reading)
		if !reading.Stale {
			r.last[name] = reading
		}
	}
	for gen, c := range r.open {
		if live[gen] != c {
			c.close()
		}
	}
	r.open = live
	return list
}

var errRead = errors.New("SQLite snapshot unavailable")

// SQL and all identifiers are compile-time adapter constants. Never splice a
// column name reported by a database, an argument or an HTTP client into SQL.
func (c *connection) query(sql string, row func(*C.sqlite3_stmt) error) error {
	s := C.CString(sql)
	defer C.free(unsafe.Pointer(s))
	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(c.handle.db, s, -1, &stmt, nil) != C.SQLITE_OK {
		return errRead
	}
	defer C.sqlite3_finalize(stmt)
	for {
		switch C.read_step(c.handle, stmt) {
		case C.SQLITE_DONE:
			return nil
		case C.SQLITE_ROW:
			if row != nil {
				if err := row(stmt); err != nil {
					return err
				}
			}
		default:
			return errRead
		}
	}
}

func column(stmt *C.sqlite3_stmt, i C.int) []byte {
	return C.GoBytes(unsafe.Pointer(C.sqlite3_column_text(stmt, i)), C.sqlite3_column_bytes(stmt, i))
}

var adapters = []struct {
	table  string
	fields string
}{
	{"lemma_events", "id created_at run_id track wave problem_id lemma_name stage sorry_before sorry_after sorry_velocity tactic_cascade_attempts tactic_cascade_hits tactic_cascade_hit_rate repl_latency_ms comparator_pass pass_at_k tokens_in tokens_out cost_usd notes"},
	{"candidate_events", "id created_at track candidate_id gate_id verdict outcome wall_ms tokens_in tokens_out cost_usd lean_attempts sorry_before sorry_after"},
}

func (c *connection) capture(collect func(string, []byte)) (Reading, error) {
	var result Reading
	C.start_budget(c.handle)
	defer C.end_read(c.handle)
	if err := c.query("BEGIN", nil); err != nil {
		return result, err
	}
	if err := c.query("PRAGMA data_version", func(s *C.sqlite3_stmt) error {
		result.version = int64(C.sqlite3_column_int64(s, 0))
		return nil
	}); err != nil {
		return result, err
	}
	if c.last.Gen != "" && c.last.version == result.version {
		return result, nil
	}
	for _, a := range adapters {
		cols := map[string]bool{}
		err := c.query("PRAGMA table_xinfo("+a.table+")", func(s *C.sqlite3_stmt) error {
			cols[string(column(s, 1))] = true
			return nil
		})
		if err != nil {
			return result, err
		}
		if len(cols) == 0 {
			continue
		}
		if !cols["id"] || !cols["track"] || !cols["created_at"] {
			return result, errRead
		}
		result.Schemas = append(result.Schemas, a.table)
		var pairs []string
		for _, field := range strings.Fields(a.fields) {
			if !cols[field] {
				continue
			}
			expr := field
			if field == "comparator_pass" {
				expr = "json(CASE comparator_pass WHEN 1 THEN 'true' WHEN 0 THEN 'false' END)"
			}
			pairs = append(pairs, fmt.Sprintf("'%s',%s", field, expr))
		}
		if a.table == "candidate_events" {
			if !cols["payload"] {
				return result, errRead
			}
			pairs = append(pairs,
				"'challenge_sha256',json_extract(payload,'$.challenge_sha256')",
				"'target',json_extract(payload,'$.target')",
				"'reason',json_extract(payload,'$.verdict.reason')",
				"'evidence',json_extract(payload,'$.verdict.evidence')")
		}
		query := "SELECT json_object(" + strings.Join(pairs, ",") + ") FROM " + a.table
		if a.table == "lemma_events" && cols["stage"] {
			query += " WHERE stage IS NOT 'loop_dry_run'"
		}
		err = c.query(query+" ORDER BY id", func(s *C.sqlite3_stmt) error {
			collect(a.table, column(s, 0))
			return nil
		})
		if err != nil {
			return result, err
		}
	}
	if len(result.Schemas) == 0 || C.expired(unsafe.Pointer(c.handle)) != 0 {
		return result, errRead
	}
	return result, nil
}

func (c *connection) read() (Reading, error) {
	// Keep decoding, secret filtering and sorting out of the writer's way.
	// column copies each projected JSON record before the next SQLite step.
	type record struct {
		table string
		data  []byte
	}
	var records []record
	result, err := c.capture(func(table string, data []byte) {
		records = append(records, record{table, data})
	})
	if err != nil {
		return Reading{}, err
	}
	if c.last.Gen != "" && c.last.version == result.version {
		return c.last, nil
	}
	result.Rows = make([]Event, len(records))
	for i, row := range records {
		e := &result.Rows[i]
		e.Table = row.table
		if json.Unmarshal(row.data, e) != nil {
			return Reading{}, errRead
		}
		e.prepare()
	}
	sort.SliceStable(result.Rows, func(i, j int) bool {
		return result.Rows[i].created.After(result.Rows[j].created)
	})
	result.Gen = c.ids.gen
	c.last = result
	return result, nil
}
