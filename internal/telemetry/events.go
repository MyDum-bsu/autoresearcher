package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Event mirrors a single row in the lemma_events SQLite table and JSONL mirror.
type Event struct {
	ID                    int     `json:"id,omitempty"`
	Source                string  `json:"source"`
	RunID                 string  `json:"run_id"`
	Track                 string  `json:"track"`
	ProblemID             string  `json:"problem_id"`
	Wave                  int     `json:"wave"`
	Stage                 string  `json:"stage"`
	LemmaName             string  `json:"lemma_name"`
	TokensIn              int     `json:"tokens_in"`
	TokensOut             int     `json:"tokens_out"`
	CostUSD               float64 `json:"cost_usd"`
	SorryBefore           int     `json:"sorry_before"`
	SorryAfter            int     `json:"sorry_after"`
	SorryVelocity         float64 `json:"sorry_velocity"`
	PassAtK               float64 `json:"pass_at_k"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64 `json:"tactic_cascade_hit_rate"`
	ReplLatencyMS         float64 `json:"repl_latency_ms"`
	RepairRounds          int     `json:"repair_rounds"`
	PrunedBranches        int     `json:"pruned_branches"`
	ComparatorPass        bool    `json:"comparator_pass"`
	LOCBefore             int     `json:"loc_before"`
	LOCAfter              int     `json:"loc_after"`
	CompressionRatio      float64 `json:"compression_ratio"`
	Notes                 string  `json:"notes"`
	CreatedAt             string  `json:"created_at,omitempty"`
}

// A stage name comes from the caller, including manual telemetry log. It
// cannot establish that a verifier ran. Only an explicit source can do so.
func (e *Event) defaults() {
	if e.RunID == "" {
		e.RunID = "default-run"
	}
	if e.CreatedAt == "" {
		e.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if e.Source == "" {
		switch e.Stage {
		case "manual", "archive_replay":
			e.Source = e.Stage
		case "compress", "grh_compress":
			e.Source = "compress"
		default:
			e.Source = "legacy_unattested"
		}
	}
	if e.SorryVelocity == 0 {
		e.SorryVelocity = float64(e.SorryBefore - e.SorryAfter)
	}
	if e.TacticCascadeHitRate == 0 && e.TacticCascadeAttempts > 0 {
		e.TacticCascadeHitRate = round(float64(e.TacticCascadeHits)/float64(e.TacticCascadeAttempts), 6)
	}
	if e.CompressionRatio == 0 && e.LOCBefore > 0 && e.LOCAfter > 0 {
		e.CompressionRatio = round(float64(e.LOCAfter)/float64(e.LOCBefore), 6)
	}
}

func (s *Store) jsonlPath() string {
	if filepath.Base(s.DBPath) == ".db" {
		return s.DBPath + ".jsonl"
	}
	return strings.TrimSuffix(s.DBPath, ".db") + ".jsonl"
}

func (s *Store) appendJSONL(record []byte) error {
	f, err := os.OpenFile(s.jsonlPath(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(record, '\n'))
	return errors.Join(err, f.Close())
}

const upsertRun = `INSERT INTO runs (
    run_id, track, problem_id, started_at, status, waves_completed, total_cost_usd, best_score
) VALUES (?, ?, ?, ?, 'active', max(0, ?), ?, max(0.0, ?))
ON CONFLICT(run_id) DO UPDATE SET
    track = coalesce(nullif(excluded.track, ''), runs.track),
    problem_id = coalesce(nullif(excluded.problem_id, ''), runs.problem_id),
    status = excluded.status,
    waves_completed = max(runs.waves_completed, excluded.waves_completed),
    total_cost_usd = runs.total_cost_usd + excluded.total_cost_usd,
    best_score = max(runs.best_score, excluded.best_score)`

const eventColumns = `run_id, track, problem_id, wave, stage, lemma_name,
    tokens_in, tokens_out, cost_usd, sorry_before, sorry_after, sorry_velocity,
    pass_at_k, tactic_cascade_hits, tactic_cascade_attempts, tactic_cascade_hit_rate,
    repl_latency_ms, repair_rounds, pruned_branches, comparator_pass,
    loc_before, loc_after, compression_ratio, notes, created_at, source`

func (e *Event) insert(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, upsertRun, e.RunID, e.Track, e.ProblemID,
		e.CreatedAt, e.Wave, e.CostUSD, e.PassAtK); err != nil {
		return err
	}
	const insert = `INSERT INTO lemma_events (` + eventColumns + `)
        VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`
	return tx.QueryRowContext(ctx, insert,
		e.RunID, e.Track, e.ProblemID, e.Wave, e.Stage, e.LemmaName,
		e.TokensIn, e.TokensOut, e.CostUSD, e.SorryBefore, e.SorryAfter, e.SorryVelocity,
		e.PassAtK, e.TacticCascadeHits, e.TacticCascadeAttempts, e.TacticCascadeHitRate,
		e.ReplLatencyMS, e.RepairRounds, e.PrunedBranches, e.ComparatorPass,
		e.LOCBefore, e.LOCAfter, e.CompressionRatio, e.Notes, e.CreatedAt, e.Source,
	).Scan(&e.ID)
}

// LogEvent commits the run and its event together before appending the JSONL mirror.
func (s *Store) LogEvent(ctx context.Context, e Event) (Event, error) {
	e.defaults()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Event{}, err
	}
	defer tx.Rollback()
	if err := e.insert(ctx, tx); err != nil {
		return Event{}, err
	}
	record, err := json.Marshal(e)
	if err != nil {
		return Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return Event{}, err
	}
	if err := s.appendJSONL(record); err != nil {
		return e, fmt.Errorf("telemetry event %d committed but JSONL append failed: %w", e.ID, err)
	}
	return e, nil
}
