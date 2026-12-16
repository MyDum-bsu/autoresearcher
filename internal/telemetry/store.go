// Package telemetry adds a candidate ledger alongside the v6 lemma_events table.
package telemetry

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

const DefaultDB = "state/telemetry.db"

// The JSON contains the complete verdict, including query and evidence IDs.
// Generated columns make the same data available to external SQLite readers.
const schema = `CREATE TABLE IF NOT EXISTS candidate_events (
 id INTEGER PRIMARY KEY,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 payload TEXT NOT NULL CHECK(json_valid(payload)),
 track TEXT AS (payload->>'track') NOT NULL,
 candidate_id TEXT AS (payload->>'candidate_id') NOT NULL,
 gate_id INTEGER AS (payload->>'gate_id') REFERENCES candidate_events(id),
 verdict TEXT AS (payload->>'$.verdict.verdict'),
 outcome TEXT AS (payload->>'outcome'),
 wall_ms REAL AS (payload->>'wall_ms'),
 tokens_in INTEGER AS (payload->>'tokens_in'),
 tokens_out INTEGER AS (payload->>'tokens_out'),
 cost_usd REAL AS (payload->>'cost_usd'),
 lean_attempts INTEGER AS (payload->>'lean_attempts'),
 sorry_before INTEGER AS (payload->>'sorry_before'),
 sorry_after INTEGER AS (payload->>'sorry_after')
)`

type Store struct {
	mu sync.Mutex
	db *C.sqlite3
}

func Open(path string) (*Store, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || strings.ContainsRune(path, 0) || strings.HasPrefix(trimmed, ":") || strings.HasPrefix(strings.ToLower(trimmed), "file:") {
		return nil, errors.New("invalid or non-persistent telemetry path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	s := &Store{}
	if C.sqlite3_open_v2(name, &s.db, C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_CREATE, nil) != C.SQLITE_OK {
		err := s.err()
		s.Close()
		return nil, err
	}
	mainName := C.CString("main")
	defer C.free(unsafe.Pointer(mainName))
	if C.GoString(C.sqlite3_db_filename(s.db, mainName)) == "" {
		s.Close()
		return nil, errors.New("telemetry database must be backed by a file")
	}
	C.sqlite3_busy_timeout(s.db, 5000)
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", schema} {
		if err := s.query(q, "", nil); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		C.sqlite3_close(s.db)
		s.db = nil
	}
}
func (s *Store) err() error { return fmt.Errorf("telemetry: %s", C.GoString(C.sqlite3_errmsg(s.db))) }

// Caller owns the connection lock. Only constant SQL is prepared.
func (s *Store) query(sql, arg string, read func(string) error) error {
	if s.db == nil {
		return errors.New("telemetry closed")
	}
	q := C.CString(sql)
	defer C.free(unsafe.Pointer(q))
	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(s.db, q, -1, &stmt, nil) != C.SQLITE_OK {
		return s.err()
	}
	// Bound memory must outlive the statement when using SQLITE_STATIC.
	var value *C.char
	if arg != "" {
		value = C.CString(arg)
		defer C.free(unsafe.Pointer(value))
	}
	defer C.sqlite3_finalize(stmt)
	if value != nil && C.sqlite3_bind_text(stmt, 1, value, -1, nil) != C.SQLITE_OK {
		return s.err()
	}
	for {
		switch C.sqlite3_step(stmt) {
		case C.SQLITE_DONE:
			return nil
		case C.SQLITE_ROW:
			if read != nil {
				raw := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, 0))))
				if err := read(raw); err != nil {
					return err
				}
			}
		default:
			return s.err()
		}
	}
}

type Usage struct {
	WallMS       float64 `json:"wall_ms"`
	TokensIn     int     `json:"tokens_in"`
	TokensOut    int     `json:"tokens_out"`
	CostUSD      float64 `json:"cost_usd"`
	LeanAttempts int     `json:"lean_attempts"`
	SorryBefore  int     `json:"sorry_before"`
	SorryAfter   int     `json:"sorry_after"`
}
type event struct {
	Track        string                  `json:"track"`
	ID           string                  `json:"candidate_id"`
	Candidate    *novelty.Candidate      `json:"candidate,omitempty"`
	Verdict      *novelty.NoveltyVerdict `json:"verdict,omitempty"`
	GateID       int64                   `json:"gate_id,omitempty"`
	Outcome      string                  `json:"outcome,omitempty"`
	Target       string                  `json:"target,omitempty"`
	ChallengeSHA string                  `json:"challenge_sha256,omitempty"`
	Usage
}

func (s *Store) append(e event) (int64, error) {
	if strings.TrimSpace(e.Track) == "" || strings.TrimSpace(e.ID) == "" || e.CostUSD < 0 || e.WallMS < 0 || min(e.TokensIn, e.TokensOut, e.SorryBefore, e.SorryAfter, e.LeanAttempts) < 0 {
		return 0, errors.New("invalid telemetry event")
	}
	data, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sql := `INSERT INTO candidate_events(payload) VALUES (?1)`
	if e.GateID != 0 {
		sql = `INSERT INTO candidate_events(payload) SELECT ?1 FROM candidate_events
 WHERE id=(?1->>'gate_id') AND track=(?1->>'track') AND candidate_id=(?1->>'candidate_id')
 AND verdict='PASS_NOVEL'`
	}
	if err := s.query(sql, string(data), nil); err != nil {
		return 0, err
	}
	if C.sqlite3_changes(s.db) != 1 {
		return 0, errors.New("no matching passing gate")
	}
	return int64(C.sqlite3_last_insert_rowid(s.db)), nil
}

type Gate struct {
	ID          int64  `json:"gate_id"`
	Track       string `json:"track"`
	CandidateID string `json:"candidate_id"`
	novelty.NoveltyVerdict
}

// Screen returns a usable gate only after the decision has been committed.
func (s *Store) Screen(ctx context.Context, reg *tracks.DNDRegistry, track string, c novelty.Candidate, lit novelty.Literature) (Gate, error) {
	start := time.Now()
	v, err := novelty.Check(ctx, reg, c, lit)
	if err != nil {
		return Gate{}, err
	}
	id, err := s.append(event{Track: track, ID: c.ProblemID, Candidate: &c, Verdict: &v, Usage: Usage{WallMS: float64(time.Since(start)) / float64(time.Millisecond)}})
	if err != nil {
		return Gate{}, err
	}
	return Gate{id, track, c.ProblemID, v}, nil
}

// RecordGate only records the decision; it is never an execution capability.
func (s *Store) RecordGate(track, id string, v novelty.NoveltyVerdict, offline bool) (Gate, error) {
	outcome := ""
	if offline {
		outcome = "offline"
	}
	row, err := s.append(event{Track: track, ID: id, Verdict: &v, Outcome: outcome})
	return Gate{row, track, id, v}, err
}
func (s *Store) RecordReplay(track, id string, r verifier.Receipt) error {
	_, err := s.append(event{Track: track, ID: id, Outcome: "archive_replay", Target: r.TargetDecl, ChallengeSHA: r.ChallengeSHA256, Usage: Usage{LeanAttempts: 1, WallMS: float64(r.ElapsedMS)}})
	return err
}

func (s *Store) RecordSearch(g Gate, u Usage, exhausted bool) error {
	outcome := "search"
	if exhausted {
		outcome = "dead_end"
	}
	return s.record(g, event{Usage: u, Outcome: outcome})
}

func (s *Store) RecordVerification(g Gate, r verifier.Receipt, u Usage) error {
	u.LeanAttempts = 1
	u.WallMS = float64(r.ElapsedMS)
	u.SorryAfter = r.SorryCount
	outcome := "dead_end"
	if r.Status == "verified" && r.ComparatorPass && r.LeancheckerPass && r.SandboxEnforced && r.SorryCount == 0 && r.TargetDecl != "" && r.ChallengeSHA256 != "" {
		outcome = "verified"
	}
	return s.record(g, event{Usage: u, Outcome: outcome, Target: r.TargetDecl, ChallengeSHA: r.ChallengeSHA256})
}

func (s *Store) record(g Gate, e event) error {
	if g.ID <= 0 || g.Verdict != novelty.Pass {
		return errors.New("proof blocked by novelty gate")
	}
	e.GateID, e.ID, e.Track = g.ID, g.CandidateID, g.Track
	_, err := s.append(e)
	return err
}
