package observer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	defaultReadBudget = 500 * time.Millisecond
	maxRowBytes       = 1 << 20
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
	db   *sql.DB
	ids  fileSet
	name string
	last Reading
}

func (c *connection) close() {
	if c.db != nil {
		_ = c.db.Close()
		c.db = nil
	}
}

// Readers has a single owner, the sampling goroutine. The inode (not a path
// alias) owns the connection and its private PRAGMA data_version counter.
type Readers struct {
	root   *dbRoot
	names  []string
	open   map[string]*connection
	last   map[string]Reading
	budget time.Duration
}

func (r *Readers) readBudget() time.Duration {
	if r != nil && r.budget > 0 {
		return r.budget
	}
	return defaultReadBudget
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

func readOnlyDSN(absPath string) (string, error) {
	trimmed := strings.TrimSpace(absPath)
	if trimmed == "" || trimmed != absPath || strings.ContainsRune(absPath, 0) ||
		strings.HasPrefix(absPath, ":") || strings.HasPrefix(strings.ToLower(absPath), "file:") ||
		!filepath.IsAbs(absPath) {
		return "", errUntrusted
	}
	// Encode the path separately so characters like '?' or '#' cannot inject DSN parameters.
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(2000)",
	}
	return u.String(), nil
}

func openReader(ctx context.Context, absPath string) (*sql.DB, error) {
	return openReaderWithBudget(ctx, absPath, defaultReadBudget)
}

func openReaderWithBudget(ctx context.Context, absPath string, budget time.Duration) (*sql.DB, error) {
	dsn, err := readOnlyDSN(absPath)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errMissing
		}
		return nil, errUntrusted
	}
	if !st.Mode().IsRegular() {
		return nil, errUntrusted
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errMissing
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)

	if budget <= 0 {
		budget = defaultReadBudget
	}
	openCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	conn, err := db.Conn(openCtx)
	if err != nil {
		_ = db.Close()
		return nil, errMissing
	}
	var ro bool
	err = conn.Raw(func(driverConn any) error {
		checker, ok := driverConn.(interface{ IsReadOnly(string) (bool, error) })
		if !ok {
			return errRead
		}
		var checkErr error
		ro, checkErr = checker.IsReadOnly("main")
		return checkErr
	})
	_ = conn.Close()
	if err != nil || !ro {
		_ = db.Close()
		return nil, errRead
	}
	return db, nil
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
		if err == nil && (c == nil || c.ids != ids || c.name != name || c.db == nil) {
			if c != nil {
				c.close()
			}
			ids, err = r.root.check(name, true)
			if err == nil {
				db, openErr := openReaderWithBudget(context.Background(), filepath.Join(r.root.dir, name), r.readBudget())
				if openErr != nil {
					err = openErr
				} else {
					c = &connection{db: db, ids: ids, name: name}
				}
			}
		}
		var reading Reading
		if err == nil {
			previous := c.last.version
			reading, err = c.read(r.readBudget())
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
			if c.db != nil {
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

var adapters = []struct {
	table  string
	fields string
}{
	{"lemma_events", "id created_at run_id track wave problem_id lemma_name stage source sorry_before sorry_after sorry_velocity tactic_cascade_attempts tactic_cascade_hits tactic_cascade_hit_rate repl_latency_ms comparator_pass pass_at_k tokens_in tokens_out cost_usd notes"},
	{"candidate_events", "id created_at track candidate_id gate_id verdict outcome wall_ms tokens_in tokens_out cost_usd lean_attempts sorry_before sorry_after"},
}

// SQL and all identifiers are compile-time adapter constants. Never splice a
// column name reported by a database, an argument or an HTTP client into SQL.
func tableColumns(ctx context.Context, tx *sql.Tx, table string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_xinfo("+table+")")
	if err != nil {
		return nil, errRead
	}
	defer rows.Close()
	header, err := rows.Columns()
	if err != nil || len(header) < 2 {
		return nil, errRead
	}
	cols := map[string]bool{}
	var name string
	var discard any
	dest := make([]any, len(header))
	for i := range dest {
		dest[i] = &discard
	}
	dest[1] = &name
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, errRead
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, errRead
	}
	return cols, nil
}

func buildAdapterQuery(table, fields string, cols map[string]bool) (string, error) {
	if !cols["id"] || !cols["track"] || !cols["created_at"] {
		return "", errRead
	}
	var pairs []string
	for _, field := range strings.Fields(fields) {
		if !cols[field] {
			continue
		}
		expr := field
		if field == "comparator_pass" {
			expr = "json(CASE comparator_pass WHEN 1 THEN 'true' WHEN 0 THEN 'false' END)"
		}
		pairs = append(pairs, fmt.Sprintf("'%s',%s", field, expr))
	}
	if table == "candidate_events" {
		if !cols["payload"] {
			return "", errRead
		}
		pairs = append(pairs,
			"'challenge_sha256',json_extract(payload,'$.challenge_sha256')",
			"'target',json_extract(payload,'$.target')",
			"'reason',json_extract(payload,'$.verdict.reason')",
			"'evidence',json_extract(payload,'$.verdict.evidence')")
	}
	query := "SELECT json_object(" + strings.Join(pairs, ",") + ") FROM " + table
	if table == "lemma_events" && cols["stage"] {
		query += " WHERE stage IS NOT 'loop_dry_run'"
	}
	if table == "candidate_events" && cols["outcome"] {
		query += " WHERE outcome IS NOT 'loop_dry_run'"
	}
	return query + " ORDER BY id", nil
}

func streamJSONRows(ctx context.Context, tx *sql.Tx, query string, emit func([]byte) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return errRead
	}
	defer rows.Close()
	for rows.Next() {
		if ctx.Err() != nil {
			return errRead
		}
		var raw string
		if err := rows.Scan(&raw); err != nil || len(raw) > maxRowBytes {
			return errRead
		}
		if err := emit([]byte(raw)); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return errRead
	}
	return nil
}

func (c *connection) capture(budget time.Duration, collect func(string, []byte)) (Reading, error) {
	var result Reading
	if budget <= 0 {
		budget = defaultReadBudget
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()

	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, errRead
	}
	// No writes to undo. Release the read lock even after an interrupt.
	defer func() { _ = tx.Rollback() }()

	if err := tx.QueryRowContext(ctx, "PRAGMA data_version").Scan(&result.version); err != nil {
		return result, errRead
	}
	if c.last.Gen != "" && c.last.version == result.version {
		return result, nil
	}
	for _, a := range adapters {
		cols, err := tableColumns(ctx, tx, a.table)
		if err != nil {
			return result, errRead
		}
		if len(cols) == 0 {
			continue
		}
		query, err := buildAdapterQuery(a.table, a.fields, cols)
		if err != nil {
			return result, err
		}
		result.Schemas = append(result.Schemas, a.table)
		err = streamJSONRows(ctx, tx, query, func(data []byte) error {
			collect(a.table, data)
			return nil
		})
		if err != nil {
			return result, err
		}
	}
	if len(result.Schemas) == 0 || ctx.Err() != nil {
		return result, errRead
	}
	return result, nil
}

func (c *connection) read(budget time.Duration) (Reading, error) {
	// Keep decoding, secret filtering and sorting out of the writer's way.
	type record struct {
		table string
		data  []byte
	}
	var records []record
	result, err := c.capture(budget, func(table string, data []byte) {
		records = append(records, record{table, data})
	})
	if err != nil {
		// An interrupted read may discard the underlying pooled handle, whose
		// replacement restarts PRAGMA data_version at 1. Force a fresh read next tick.
		c.last = Reading{}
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
