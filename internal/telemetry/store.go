// Package telemetry stores candidate decisions, runs and lemma events in one SQLite ledger.
package telemetry

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/verifier"
)

const DefaultDB = "state/telemetry.db"

//go:embed schema.sql
var schema string

type Store struct {
	DBPath string
	db     *sql.DB
}

func Open(path string) (*Store, error) {
	abs, err := databasePath(path)
	if err != nil {
		return nil, err
	}
	// Encode the filename separately so it cannot change driver options.
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(abs),
		RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initialize(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("open telemetry: %w", err)
	}
	return &Store{DBPath: abs, db: db}, nil
}

func databasePath(path string) (string, error) {
	name := strings.TrimSpace(path)
	first, _, _ := strings.Cut(name, "/")
	if name == "" || strings.ContainsAny(path, "\x00?") || strings.Contains(first, ":") ||
		strings.HasSuffix(path, "/") {
		return "", errors.New("invalid or non-persistent telemetry path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err == nil && !info.Mode().IsRegular() {
		return "", errors.New("telemetry database must be a regular file")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return abs, os.MkdirAll(filepath.Dir(abs), 0700)
}

// Switching a new file to WAL can fail immediately with SQLITE_BUSY when
// simultaneous openers upgrade their locks, even with busy_timeout set.
func enableWAL(db *sql.DB) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		var mode string
		err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode)
		if err == nil && mode != "wal" {
			return fmt.Errorf("expected WAL journal, got %q", mode)
		}
		var busy *sqlite.Error
		if !errors.As(err, &busy) || busy.Code()&0xff != sqlite3.SQLITE_BUSY || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func initialize(db *sql.DB) error {
	if err := enableWAL(db); err != nil {
		return err
	}
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	const hasSource = `SELECT EXISTS(SELECT 1 FROM pragma_table_info('lemma_events') WHERE name='source')`
	var present bool
	if err := db.QueryRow(hasSource).Scan(&present); err != nil || present {
		return err
	}
	// Recheck under BEGIN IMMEDIATE in case another Go or Python process
	// migrated the database between the initial check and the write lock.
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(hasSource).Scan(&present); err != nil {
		return err
	}
	if !present {
		if _, err := tx.Exec(`ALTER TABLE lemma_events ADD COLUMN source TEXT NOT NULL DEFAULT 'legacy_unattested'`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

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
	query := `INSERT INTO candidate_events(payload) VALUES (?1)`
	if e.GateID != 0 {
		query = `INSERT INTO candidate_events(payload) SELECT ?1 FROM candidate_events
 WHERE id=(?1->>'gate_id') AND track=(?1->>'track') AND candidate_id=(?1->>'candidate_id')
 AND verdict='PASS_NOVEL'`
	}
	var id int64
	err = s.db.QueryRow(query+" RETURNING id", string(data)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("no matching passing gate")
	}
	return id, err
}

type Gate struct {
	ID          int64  `json:"gate_id"`
	Track       string `json:"track"`
	CandidateID string `json:"candidate_id"`
	novelty.NoveltyVerdict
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
