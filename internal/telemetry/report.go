package telemetry

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"strconv"
)

// TrackSummary aggregates telemetry metrics for a single research track.
type TrackSummary struct {
	TotalEvents           int     `json:"total_events"`
	ProvedLemmas          int     `json:"proved_lemmas"`
	ProvedUnits           int     `json:"proved_units"`
	ComparatorPassed      int     `json:"comparator_passed"`
	SorryBurned           int     `json:"sorry_burned"`
	SorryVelocity         float64 `json:"sorry_velocity"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts"`
	TacticCascadeHitRate  float64 `json:"tactic_cascade_hit_rate"`
	MedianReplLatencyMS   float64 `json:"median_repl_latency_ms"`
	AvgCompressionRatio   float64 `json:"avg_compression_ratio"`
	TotalCostUSD          float64 `json:"total_cost_usd"`
	CostPerProvedLemma    float64 `json:"cost_per_proved_lemma"`
	TotalPrunedBranches   int     `json:"total_pruned_branches"`
	PruningRate           float64 `json:"pruning_rate"`
	PassRate              float64 `json:"pass_rate"`
}

// LemmaReport summarizes all events and includes the 50 most recent in ID order.
type LemmaReport struct {
	SchemaVersion string `json:"schema_version"`
	DBPath        string `json:"db_path"`
	JSONLPath     string `json:"jsonl_path"`
	TotalRuns     int    `json:"total_runs"`
	TrackSummary
	PerTrack map[string]TrackSummary `json:"per_track"`
	Events   []Event                 `json:"events"`
}

type summary struct {
	TrackSummary
	latencies        []float64
	cost             compensatedSum
	compressionTotal compensatedSum
	compressionCount int
}

// Neumaier summation keeps small terms through the final decimal rounding.
type compensatedSum struct {
	sum, correction float64
}

func (s *compensatedSum) add(x float64) {
	next := s.sum + x
	if math.Abs(s.sum) >= math.Abs(x) {
		s.correction += (s.sum - next) + x
	} else {
		s.correction += (x - next) + s.sum
	}
	s.sum = next
}

func (s compensatedSum) value() float64 { return s.sum + s.correction }

func (s *summary) add(e Event) {
	s.TotalEvents++
	if e.ComparatorPass && e.Source == "verifier" {
		s.ProvedLemmas++
	}
	s.SorryBurned += max(0, e.SorryBefore-e.SorryAfter)
	s.TacticCascadeHits += e.TacticCascadeHits
	s.TacticCascadeAttempts += e.TacticCascadeAttempts
	s.cost.add(e.CostUSD)
	s.TotalPrunedBranches += e.PrunedBranches
	if e.ReplLatencyMS > 0 {
		s.latencies = append(s.latencies, e.ReplLatencyMS)
	}
	if e.CompressionRatio > 0 {
		s.compressionCount++
		s.compressionTotal.add(e.CompressionRatio)
	}
}

// Match Python's decimal round-to-even, including halfway values that would
// lose precision if the float were multiplied by a power of ten first.
func round(v float64, places int) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', places, 64), 64)
	return rounded
}

func (s *summary) result() TrackSummary {
	m := s.TrackSummary
	m.ProvedUnits, m.ComparatorPassed = m.ProvedLemmas, m.ProvedLemmas
	if m.TotalEvents > 0 {
		m.PassRate = round(float64(m.ProvedLemmas)/float64(m.TotalEvents), 6)
		m.SorryVelocity = round(float64(m.SorryBurned)/float64(m.TotalEvents), 4)
	}
	if m.TacticCascadeAttempts > 0 {
		m.TacticCascadeHitRate = round(float64(m.TacticCascadeHits)/float64(m.TacticCascadeAttempts), 6)
	}
	if n := len(s.latencies); n > 0 {
		slices.Sort(s.latencies)
		m.MedianReplLatencyMS = round((s.latencies[(n-1)/2]+s.latencies[n/2])/2, 3)
	}
	m.AvgCompressionRatio = 1
	if s.compressionCount > 0 {
		m.AvgCompressionRatio = round(s.compressionTotal.value()/float64(s.compressionCount), 6)
	}
	m.TotalCostUSD = round(s.cost.value(), 6)
	m.CostPerProvedLemma = round(m.TotalCostUSD/float64(max(1, m.ProvedLemmas)), 6)
	m.PruningRate = round(float64(m.TotalPrunedBranches)/float64(max(1, m.TotalEvents+m.TotalPrunedBranches)), 6)
	return m
}

func readEvent(rows *sql.Rows) (Event, error) {
	var e Event
	// Keep SQLite storage classes intact. Scanning a BLOB directly into a
	// string would turn a byte sequence into a trusted verifier label.
	var pass, source any
	err := rows.Scan(&e.ID, &e.RunID, &e.Track, &e.ProblemID, &e.Wave, &e.Stage, &e.LemmaName,
		&e.TokensIn, &e.TokensOut, &e.CostUSD, &e.SorryBefore, &e.SorryAfter, &e.SorryVelocity,
		&e.PassAtK, &e.TacticCascadeHits, &e.TacticCascadeAttempts, &e.TacticCascadeHitRate,
		&e.ReplLatencyMS, &e.RepairRounds, &e.PrunedBranches, &pass,
		&e.LOCBefore, &e.LOCAfter, &e.CompressionRatio, &e.Notes, &e.CreatedAt, &source)
	e.ComparatorPass = pass == int64(1)
	if text, ok := source.(string); ok {
		e.Source = text
	} else {
		e.Source = "legacy_unattested"
	}
	return e, err
}

// Report reads the run count and all events from the same WAL snapshot.
func (s *Store) Report(ctx context.Context) (LemmaReport, error) {
	r := LemmaReport{
		SchemaVersion: "ar-v6.telemetry.v1", DBPath: s.DBPath, JSONLPath: s.jsonlPath(),
		PerTrack: map[string]TrackSummary{}, Events: []Event{},
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return LemmaReport{}, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM runs").Scan(&r.TotalRuns); err != nil {
		return LemmaReport{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id, "+eventColumns+" FROM lemma_events ORDER BY id")
	if err != nil {
		return LemmaReport{}, err
	}
	defer rows.Close()
	var total summary
	tracks := map[string]*summary{}
	for rows.Next() {
		e, err := readEvent(rows)
		if err != nil {
			return LemmaReport{}, err
		}
		total.add(e)
		track := e.Track
		if track == "" {
			track = "unassigned"
		}
		if tracks[track] == nil {
			tracks[track] = &summary{}
		}
		tracks[track].add(e)
		r.Events = append(r.Events, e)
		if len(r.Events) > 50 {
			r.Events = r.Events[1:]
		}
	}
	if err := rows.Err(); err != nil {
		return LemmaReport{}, err
	}
	r.TrackSummary = total.result()
	for track, group := range tracks {
		r.PerTrack[track] = group.result()
	}
	return r, nil
}
