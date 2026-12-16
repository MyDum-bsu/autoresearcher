package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"

	"autoresearcher/internal/novelty"
)

type Metrics struct {
	Usage
	SorryBurned     int      `json:"sorry_burned"`
	Passed          int      `json:"passed"`
	Duplicate       int      `json:"duplicates"`
	Weaker          int      `json:"weaker_bounds"`
	Manual          int      `json:"manual"`
	Offline         int      `json:"offline"`
	Replays         int      `json:"archive_replay"`
	Verified        int      `json:"verified_novel"`
	DeadEnds        int      `json:"dead_ends"`
	CostPerVerified *float64 `json:"cost_per_verified_usd"`
}
type CandidateRow struct {
	Track string `json:"track"`
	ID    string `json:"candidate_id"`
	Metrics
}
type Day struct {
	Date string `json:"date"`
	Metrics
}
type Report struct {
	Total      Metrics             `json:"total"`
	Tracks     map[string]*Metrics `json:"tracks"`
	Candidates []CandidateRow      `json:"candidates"`
	Trend      []Day               `json:"trend"`
}

func (m *Metrics) add(e event) {
	m.WallMS += e.WallMS
	m.TokensIn += e.TokensIn
	m.TokensOut += e.TokensOut
	m.LeanAttempts += e.LeanAttempts
	m.CostUSD += e.CostUSD
	m.SorryBefore += e.SorryBefore
	m.SorryAfter += e.SorryAfter
	m.SorryBurned += e.SorryBefore - e.SorryAfter
	if e.Verdict != nil {
		switch e.Verdict.Verdict {
		case novelty.Pass:
			m.Passed++
		case novelty.Duplicate:
			m.Duplicate++
		case novelty.Weaker:
			m.Weaker++
		case novelty.Manual:
			m.Manual++
		}
	}
	switch e.Outcome {
	case "offline":
		m.Offline++
	case "archive_replay":
		m.Replays++
	case "verified":
		m.Verified++
	case "dead_end":
		m.DeadEnds++
	}
	if m.Verified > 0 {
		cost := m.CostUSD / float64(m.Verified)
		m.CostPerVerified = &cost
	}
}

// Legacy comparator passes and witness certificates have no novelty evidence.
// Only gated, successful verifier events can contribute to the numerator.
const legacySQL = `SELECT json_object('day',substr(created_at,1,10),'track',track,
 'candidate_id',coalesce(nullif(problem_id,''),nullif(lemma_name,''),run_id),
 'wall_ms',repl_latency_ms,'tokens_in',tokens_in,'tokens_out',tokens_out,
 'cost_usd',cost_usd,'sorry_before',sorry_before,'sorry_after',sorry_after,
 'outcome',CASE WHEN stage='archive_replay' THEN 'archive_replay' ELSE '' END,
 'lean_attempts',CASE WHEN stage IN ('verify','archive_replay') THEN 1 ELSE tactic_cascade_attempts END)
 FROM lemma_events WHERE stage!='loop_dry_run' ORDER BY id`

func readLedger(tx *sql.Tx, query string, aggregate func(string) error) error {
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := aggregate(raw); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) Stats() (Report, error) {
	r := Report{Tracks: map[string]*Metrics{}, Candidates: []CandidateRow{}, Trend: []Day{}}
	days := map[string]*Metrics{}
	type key struct{ track, id string }
	candidates := map[key]*Metrics{}
	proofs := map[[3]string]bool{}
	aggregate := func(raw string) error {
		var row struct {
			event
			Day string `json:"day"`
		}
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			return err
		}
		e := row.event
		if e.Outcome == "verified" {
			// Replaying the same statement still costs time, but is not a new theorem.
			k := [3]string{e.Track, e.ChallengeSHA, e.Target}
			if proofs[k] {
				e.Outcome = ""
			}
			proofs[k] = true
		}
		k := key{e.Track, e.ID}
		if candidates[k] == nil {
			candidates[k] = &Metrics{}
		}
		if r.Tracks[e.Track] == nil {
			r.Tracks[e.Track] = &Metrics{}
		}
		if days[row.Day] == nil {
			days[row.Day] = &Metrics{}
		}
		for _, m := range []*Metrics{&r.Total, candidates[k], r.Tracks[e.Track], days[row.Day]} {
			m.add(e)
		}
		return nil
	}
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if err := readLedger(tx, legacySQL, aggregate); err != nil {
		return r, err
	}
	const candidatesSQL = `SELECT json_set(payload,'$.day',substr(created_at,1,10)) FROM candidate_events ORDER BY id`
	if err := readLedger(tx, candidatesSQL, aggregate); err != nil {
		return r, err
	}
	for k, m := range candidates {
		r.Candidates = append(r.Candidates, CandidateRow{k.track, k.id, *m})
	}
	sort.Slice(r.Candidates, func(i, j int) bool {
		a, b := r.Candidates[i], r.Candidates[j]
		if a.Track == b.Track {
			return a.ID < b.ID
		}
		return a.Track < b.Track
	})
	for day, m := range days {
		r.Trend = append(r.Trend, Day{day, *m})
	}
	sort.Slice(r.Trend, func(i, j int) bool { return r.Trend[i].Date < r.Trend[j].Date })
	return r, nil
}
