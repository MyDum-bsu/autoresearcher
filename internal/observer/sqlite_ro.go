package observer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

const (
	defaultReadBudget = 500 * time.Millisecond
	maxRowBytes       = 1 << 20
	maxAdapterRows    = 100000
	sqliteHeaderMagic = "SQLite format 3\x00"
)

type Reading struct {
	Name           string   `json:"name"`
	Gen            string   `json:"db_gen"`
	Stale          bool     `json:"stale"`
	Schemas        []string `json:"schemas"`
	Rows           []Event  `json:"-"`
	version        int64
	closedWAL      bool
	stamp          fileStamp
	header         [100]byte
	lemmaHasSource bool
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
	root                 *dbRoot
	names                []string
	open                 map[string]*connection
	last                 map[string]Reading
	budget               time.Duration
	beforePersistentOpen func(name string) // test hook for WAL TOCTOU recheck coverage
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
	return buildReadOnlyDSN(absPath, false)
}

func buildReadOnlyDSN(absPath string, immutable bool) (string, error) {
	trimmed := strings.TrimSpace(absPath)
	if trimmed == "" || trimmed != absPath || strings.ContainsRune(absPath, 0) ||
		strings.HasPrefix(absPath, ":") || strings.HasPrefix(strings.ToLower(absPath), "file:") ||
		!filepath.IsAbs(absPath) {
		return "", errUntrusted
	}
	rawQuery := "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(2000)"
	if immutable {
		rawQuery = "mode=ro&immutable=1&_pragma=query_only(1)&_pragma=busy_timeout(2000)"
	}
	// Encode the path separately so characters like '?' or '#' cannot inject DSN parameters.
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: rawQuery,
	}
	return u.String(), nil
}

func openReader(ctx context.Context, absPath string) (*sql.DB, error) {
	return openReaderWithOptions(ctx, absPath, defaultReadBudget, false)
}

func openReaderWithOptions(ctx context.Context, absPath string, budget time.Duration, immutable bool) (*sql.DB, error) {
	dsn, err := buildReadOnlyDSN(absPath, immutable)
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

// inspectSQLiteHeader reads the 100-byte SQLite database header through the pinned root.
func inspectSQLiteHeader(root *os.Root, name string) (isWAL bool, header [100]byte, ok bool, err error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, header, false, errMissing
		}
		return false, header, false, errUntrusted
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return false, header, false, errUntrusted
	}
	if _, err := io.ReadFull(f, header[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, header, false, nil
		}
		return false, header, false, errRead
	}
	if string(header[:16]) != sqliteHeaderMagic {
		return false, header, false, nil
	}
	return header[18] == 2 && header[19] == 2, header, true, nil
}

// readClosedWAL reads a cleanly checkpointed, closed WAL database via an ephemeral
// immutable=1 connection bracketed by pre/post Lstat + header + absent-sidecar checks,
// so reading never materializes -wal/-shm sidecars in a writable directory.
func (r *Readers) readClosedWAL(name string, preIDs fileSet, preHdr [100]byte) (reading Reading, racedLive bool, err error) {
	if old, ok := r.last[name]; ok && !old.Stale && old.closedWAL &&
		old.Gen == preIDs.gen && old.stamp == preIDs.stamp && old.header == preHdr {
		return old, false, nil
	}
	db, err := openReaderWithOptions(context.Background(), filepath.Join(r.root.dir, name), r.readBudget(), true)
	if err != nil {
		return Reading{}, false, err
	}
	ephemeral := &connection{db: db, ids: preIDs, name: name}
	reading, readErr := ephemeral.read(r.readBudget())
	ephemeral.close()

	postIDs, postErr := r.root.check(name, false)
	if postErr != nil {
		return Reading{}, false, postErr
	}
	postWAL, postHdr, postOK, postHdrErr := inspectSQLiteHeader(r.root.root, name)
	if postHdrErr != nil {
		return Reading{}, false, postHdrErr
	}
	if postIDs.wal != "" || postIDs.shm != "" || postIDs.journal ||
		postIDs.gen != preIDs.gen || postIDs.stamp != preIDs.stamp ||
		!postOK || !postWAL || postHdr != preHdr {
		// A writer raced in mid-read; discard the immutable snapshot and let
		// the caller retry once via normal mode=ro if live WAL/SHM now exist.
		return Reading{}, postIDs.wal != "" && postIDs.shm != "", errRead
	}
	if readErr != nil {
		return Reading{}, false, readErr
	}
	reading.closedWAL = true
	reading.stamp = preIDs.stamp
	reading.header = preHdr
	return reading, false, nil
}

var (
	errRead      = errors.New("SQLite snapshot unavailable")
	errClosedWAL = errors.New("closed WAL requires ephemeral immutable read")
)

func (r *Readers) readPersistent(name string, ids fileSet, live map[string]*connection, requireLiveWAL bool) (Reading, error) {
	c := r.open[ids.gen]
	if c == nil || !c.ids.sameHandles(ids) || c.name != name || c.db == nil {
		if c != nil {
			c.close()
			delete(r.open, ids.gen)
		}
		if r.beforePersistentOpen != nil {
			r.beforePersistentOpen(name)
		}
		var err error
		ids, err = r.root.check(name, true)
		if err != nil {
			return Reading{}, err
		}
		if requireLiveWAL && (ids.wal == "" || ids.shm == "") {
			// Sidecars vanished between classification and open; never open
			// persistent mode=ro or SQLite would recreate -wal/-shm.
			return Reading{}, errClosedWAL
		}
		if ids.wal == "" && ids.shm == "" && !ids.journal {
			walHdr, _, hdrOK, hdrErr := inspectSQLiteHeader(r.root.root, name)
			if hdrErr != nil {
				return Reading{}, hdrErr
			}
			if hdrOK && walHdr {
				return Reading{}, errClosedWAL
			}
		}
		db, err := openReaderWithOptions(context.Background(), filepath.Join(r.root.dir, name), r.readBudget(), false)
		if err != nil {
			return Reading{}, err
		}
		c = &connection{db: db, ids: ids, name: name}
	}
	previous := c.last.version
	reading, err := c.read(r.readBudget())
	// SQLite can initialize WAL coordination files on a journal mode change.
	// Refresh without closing file descriptors, which would release POSIX locks.
	if err == nil && ids.wal == "" && reading.version != previous {
		current, checkErr := r.root.check(name, false)
		if checkErr == nil && current.gen != ids.gen {
			checkErr = errUntrusted
		}
		if checkErr != nil {
			c.close()
			return Reading{}, checkErr
		}
		c.ids = current
	}
	if c.db != nil {
		live[ids.gen] = c
	}
	return reading, err
}

func (r *Readers) tryReadClosedWAL(name string, live map[string]*connection, allowLiveRetry bool) (Reading, fileSet, error) {
	preIDs, err := r.root.check(name, true)
	if err != nil {
		return Reading{}, preIDs, err
	}
	if preIDs.wal != "" || preIDs.shm != "" || preIDs.journal {
		if allowLiveRetry && preIDs.wal != "" && preIDs.shm != "" {
			reading, pErr := r.readPersistent(name, preIDs, live, true)
			return reading, preIDs, pErr
		}
		return Reading{}, preIDs, errRead
	}
	walHdr, preHdr, hdrOK, err := inspectSQLiteHeader(r.root.root, name)
	if err != nil {
		return Reading{}, preIDs, err
	}
	if !hdrOK || !walHdr {
		return Reading{}, preIDs, errRead
	}
	if old := r.open[preIDs.gen]; old != nil {
		old.close()
		delete(r.open, preIDs.gen)
	}
	reading, racedLive, err := r.readClosedWAL(name, preIDs, preHdr)
	if err != nil && racedLive && allowLiveRetry {
		retryIDs, retryErr := r.root.check(name, false)
		if retryErr == nil && retryIDs.wal != "" && retryIDs.shm != "" {
			reading, err = r.readPersistent(name, retryIDs, live, true)
			return reading, retryIDs, err
		}
	}
	return reading, preIDs, err
}

func (r *Readers) tickOne(name string, seenGen map[string]bool, live map[string]*connection) (Reading, bool) {
	ids, err := r.root.check(name, false)
	if ids.gen != "" {
		if seenGen[ids.gen] {
			return Reading{}, false
		}
		seenGen[ids.gen] = true
	}
	var reading Reading
	if err == nil {
		useClosedWAL := false
		if ids.wal == "" && ids.shm == "" && !ids.journal {
			var preIDs fileSet
			preIDs, err = r.root.check(name, true)
			if err == nil {
				ids = preIDs
				if preIDs.wal == "" && preIDs.shm == "" && !preIDs.journal {
					var walHdr, hdrOK bool
					walHdr, _, hdrOK, err = inspectSQLiteHeader(r.root.root, name)
					if err == nil && hdrOK && walHdr {
						useClosedWAL = true
					}
				}
			}
		}
		if err == nil && useClosedWAL {
			reading, ids, err = r.tryReadClosedWAL(name, live, true)
		} else if err == nil {
			requireLiveWAL := ids.wal != "" || ids.shm != ""
			reading, err = r.readPersistent(name, ids, live, requireLiveWAL)
			if errors.Is(err, errClosedWAL) {
				// Sidecars vanished (or DB switched to closed WAL) before open:
				// reclassify cleanly to the ephemeral immutable path without creating files.
				reading, ids, err = r.tryReadClosedWAL(name, live, false)
			}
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
	if !reading.Stale {
		r.last[name] = reading
	}
	return reading, true
}

func (r *Readers) Tick() []Reading {
	list := make([]Reading, 0, len(r.names))
	seenGen := make(map[string]bool)
	live := make(map[string]*connection)
	for _, name := range r.names {
		if reading, keep := r.tickOne(name, seenGen, live); keep {
			list = append(list, reading)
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

func boundedExpr(col string) string {
	return fmt.Sprintf("CASE WHEN length(CAST(%s AS BLOB)) > %d THEN '' ELSE %s END", col, maxRowBytes, col)
}

func oversizedExpr(col string) string {
	return fmt.Sprintf("COALESCE(length(CAST(%s AS BLOB)) > %d, 0)", col, maxRowBytes)
}

func buildAdapterQuery(table, fields string, cols map[string]bool) (string, error) {
	if !cols["id"] || !cols["track"] || !cols["created_at"] {
		return "", errRead
	}
	var pairs []string
	var overChecks []string
	for _, field := range strings.Fields(fields) {
		if !cols[field] {
			continue
		}
		var expr string
		switch {
		case field == "comparator_pass":
			expr = "json(CASE comparator_pass WHEN 1 THEN 'true' WHEN 0 THEN 'false' END)"
		case table == "lemma_events" && field == "source":
			// Preserve SQLite storage classes: never coerce a BLOB into a trusted verifier label.
			expr = fmt.Sprintf("CASE WHEN length(CAST(source AS BLOB)) > %d THEN '' WHEN typeof(source) = 'text' THEN source ELSE '' END", maxRowBytes)
			overChecks = append(overChecks, oversizedExpr(field))
		default:
			expr = boundedExpr(field)
			overChecks = append(overChecks, oversizedExpr(field))
		}
		pairs = append(pairs, fmt.Sprintf("'%s',%s", field, expr))
	}
	if table == "candidate_events" {
		if !cols["payload"] {
			return "", errRead
		}
		overChecks = append(overChecks, oversizedExpr("payload"))
		payloadGuard := fmt.Sprintf("length(CAST(payload AS BLOB)) > %d", maxRowBytes)
		pairs = append(pairs,
			fmt.Sprintf("'challenge_sha256',CASE WHEN %s THEN NULL ELSE json_extract(payload,'$.challenge_sha256') END", payloadGuard),
			fmt.Sprintf("'target',CASE WHEN %s THEN NULL ELSE json_extract(payload,'$.target') END", payloadGuard),
			fmt.Sprintf("'reason',CASE WHEN %s THEN NULL ELSE json_extract(payload,'$.verdict.reason') END", payloadGuard),
			fmt.Sprintf("'evidence',CASE WHEN %s THEN NULL ELSE json_extract(payload,'$.verdict.evidence') END", payloadGuard))
	}
	overExpr := "0"
	if len(overChecks) > 0 {
		overExpr = "(" + strings.Join(overChecks, " OR ") + ")"
	}
	inner := "SELECT json_object(" + strings.Join(pairs, ",") + ") AS _ar_obj, " + overExpr + " AS _ar_over FROM " + table
	if table == "lemma_events" && cols["stage"] {
		inner += " WHERE stage IS NOT 'loop_dry_run'"
	}
	if table == "candidate_events" && cols["outcome"] {
		inner += " WHERE outcome IS NOT 'loop_dry_run'"
	}
	inner += fmt.Sprintf(" ORDER BY id LIMIT %d", maxAdapterRows+1)

	// Force SQLite to materialize all <= LIMIT rows in a TEMP B-TREE inside the
	// very first sqlite3_step while modernc.org/sqlite's progress handler is armed.
	return fmt.Sprintf(
		"SELECT CASE WHEN _ar_over != 0 OR COALESCE(length(CAST(_ar_obj AS BLOB)) > %d, 0) THEN '' ELSE _ar_obj END, "+
			"CASE WHEN _ar_over != 0 OR COALESCE(length(CAST(_ar_obj AS BLOB)) > %d, 0) THEN 1 ELSE 0 END "+
			"FROM (SELECT _ar_obj, _ar_over, row_number() OVER () AS _ar_ord FROM (%s)) "+
			"ORDER BY (_ar_ord + 0) ASC",
		maxRowBytes, maxRowBytes, inner,
	), nil
}

func streamJSONRows(ctx context.Context, tx *sql.Tx, query string, emit func([]byte) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return errRead
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		if ctx.Err() != nil {
			return errRead
		}
		count++
		if count > maxAdapterRows {
			return errRead
		}
		var raw string
		var oversized int
		if err := rows.Scan(&raw, &oversized); err != nil || oversized != 0 || len(raw) > maxRowBytes {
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
		if a.table == "lemma_events" && cols["source"] {
			result.lemmaHasSource = true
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
		if row.table == "lemma_events" {
			e.hasSource = result.lemmaHasSource
		}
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
