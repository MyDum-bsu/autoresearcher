package observer

import (
	"slices"
	"strings"
	"time"
)

// Pointers distinguish a measured zero from an absent metric in either schema.
type Event struct {
	ID            int64    `json:"id"`
	DB            string   `json:"db"`
	Table         string   `json:"table"`
	CreatedAt     string   `json:"created_at"`
	Track         string   `json:"track"`
	RunID         *string  `json:"run_id"`
	Wave          *int64   `json:"wave"`
	ProblemID     *string  `json:"problem_id"`
	LemmaName     *string  `json:"lemma_name"`
	Stage         *string  `json:"stage"`
	Source        *string  `json:"source,omitempty"`
	SorryBefore   *int64   `json:"sorry_before"`
	SorryAfter    *int64   `json:"sorry_after"`
	SorryVelocity *float64 `json:"sorry_velocity"`
	Attempts      *int64   `json:"tactic_cascade_attempts"`
	Hits          *int64   `json:"tactic_cascade_hits"`
	HitRate       *float64 `json:"tactic_cascade_hit_rate"`
	Latency       *float64 `json:"repl_latency_ms"`
	Comparator    *bool    `json:"comparator_pass"`
	PassAtK       *float64 `json:"pass_at_k"`
	TokensIn      *int64   `json:"tokens_in"`
	TokensOut     *int64   `json:"tokens_out"`
	CostUSD       *float64 `json:"cost_usd"`
	Notes         *string  `json:"notes"`
	CandidateID   *string  `json:"candidate_id"`
	GateID        *int64   `json:"gate_id"`
	Verdict       *string  `json:"verdict"`
	Outcome       *string  `json:"outcome"`
	WallMS        *float64 `json:"wall_ms"`
	LeanAttempts  *int64   `json:"lean_attempts"`
	ChallengeSHA  *string  `json:"challenge_sha256"`
	Target        *string  `json:"target"`
	Reason        *string  `json:"reason"`
	Evidence      []string `json:"evidence"`
	Status         string   `json:"status"`
	ArchiveID      string   `json:"archive_id,omitempty"`
	created        time.Time
	hasSource      bool
	prepared       bool
	sourceVerified bool
}

func (e Event) sourceTracked() bool {
	return e.hasSource || e.Source != nil
}

func (e Event) verifiedBySource() bool {
	if e.prepared {
		return e.sourceVerified
	}
	return !e.sourceTracked() || value(e.Source) == "verifier"
}

func value[T any](p *T) (v T) {
	if p != nil {
		return *p
	}
	return v
}

func (e *Event) prepare() {
	// Classification uses complete values. A long compiler log can put
	// COMPILE_ERROR after the displayed excerpt or a redacted credential.
	compileError := slices.ContainsFunc(e.Evidence, func(item string) bool {
		return strings.Contains(strings.ToUpper(item), "COMPILE_ERROR")
	})
	for _, s := range []*string{e.Notes, e.Reason, e.Outcome, e.Verdict, e.Stage} {
		if s != nil && strings.Contains(strings.ToUpper(*s), "COMPILE_ERROR") {
			compileError = true
		}
	}
	// Evaluate source attestation on the RAW value BEFORE clean() strips control
	// characters, so crafted strings like "veri\rfier" can never pass as "verifier".
	rawSource := ""
	if e.Source != nil {
		rawSource = *e.Source
	}
	e.sourceVerified = !e.sourceTracked() || rawSource == "verifier"
	e.prepared = true

	e.created, _ = time.Parse(time.RFC3339Nano, e.CreatedAt)
	e.Track = clean(e.Track, 256)
	e.CreatedAt = clean(e.CreatedAt, 64)
	for _, s := range []*string{e.RunID, e.ProblemID, e.LemmaName, e.Stage, e.Source, e.CandidateID, e.Verdict, e.Outcome, e.ChallengeSHA, e.Target} {
		if s != nil {
			*s = clean(*s, 512)
		}
	}
	for _, s := range []*string{e.Notes, e.Reason} {
		if s != nil {
			*s = clean(*s, 2048)
		}
	}
	if len(e.Evidence) > 32 {
		e.Evidence = e.Evidence[:32]
	}
	for i, s := range e.Evidence {
		e.Evidence[i] = clean(s, 256)
	}
	switch {
	case compileError:
		e.Status = "compile_error"
	case e.Table == "lemma_events" && value(e.Comparator):
		// Never copy raw e.Source into e.Status (e.g. source='verified' must not
		// collide with candidate_events 'verified' status).
		switch {
		case e.sourceVerified:
			e.Status = "legacy_comparator"
		case rawSource == "archive_replay":
			e.Status = "archive_replay"
		default:
			e.Status = "unattested_comparator"
		}
	case e.Table == "lemma_events":
		e.Status = "observed"
	case e.Table == "candidate_events" && value(e.Outcome) == "verified":
		e.Status = "incomplete_evidence"
		if digestPattern.MatchString(value(e.ChallengeSHA)) && strings.TrimSpace(value(e.Target)) != "" && strings.TrimSpace(e.Track) != "" && (e.SorryAfter == nil || *e.SorryAfter == 0) {
			e.Status = "verified"
		}
	case value(e.Outcome) != "":
		e.Status = value(e.Outcome)
	case value(e.Verdict) != "" && value(e.Verdict) != "verified":
		e.Status = value(e.Verdict)
	default:
		e.Status = "observed"
	}
}

type Metrics struct {
	Events   int      `json:"events"`
	Verified int      `json:"kernel_verified_targets"`
	Legacy   int      `json:"legacy_comparator_events"`
	Novel    int      `json:"novelty_passes"`
	Errors   int      `json:"compile_errors"`
	Apollo   *float64 `json:"apollo_hit_rate"`
	Median   *float64 `json:"median_repl_latency_ms"`
	Owner    string   `json:"owner_attested"`
	Active   int      `json:"active_runs"`
}

type targetKey struct{ track, sha, target string }

type untrackedArchiveKey struct{ sha, target string }

const recentLimit = 150

func summarize(readings []Reading, archives []Archive, now time.Time) (Metrics, []Event) {
	m := Metrics{Owner: "unknown / manual"}
	events := []Event{}
	var attempts, hits int64
	var measuredHits bool
	var latencies []float64
	targets := map[targetKey]bool{}
	verifiedByCandidate := map[untrackedArchiveKey]bool{}
	untrackedTargets := map[untrackedArchiveKey]bool{}
	active := map[[3]string]bool{}
	// An unqualified old name is only usable when its verified receipt is
	// unambiguous (and matches the event track when archive track metadata exists).
	// Keep the event itself classified as a legacy comparator.
	links := map[string]Archive{}
	trackLinks := map[[2]string]Archive{}
	for _, a := range archives {
		if a.Source != "ar" || a.Status != "verified" {
			continue
		}
		for _, name := range []string{a.Title, a.ProofDecl} {
			if name == "" {
				continue
			}
			if prev, ok := links[name]; ok && prev.SHA != a.SHA {
				links[name] = Archive{}
			} else {
				links[name] = a
			}
			if a.Track != "" {
				tk := [2]string{a.Track, name}
				if prev, ok := trackLinks[tk]; ok && prev.SHA != a.SHA {
					trackLinks[tk] = Archive{}
				} else {
					trackLinks[tk] = a
				}
			}
		}
	}
	matchArchive := func(track, name string) Archive {
		if track != "" {
			if a, ok := trackLinks[[2]string{track, name}]; ok {
				return a
			}
		}
		a := links[name]
		if a.ID != "" && a.Track != "" && a.Track != track {
			return Archive{}
		}
		return a
	}
	// Pre-scan which distinct tracks claim each un-tracked archive (a.Track == "")
	// via eligible lemma_events so multiple tracks can never inflate or misattribute
	// a single real verifier.Receipt that carries no track field.
	untrackedClaimers := map[untrackedArchiveKey]map[string]bool{}
	for _, r := range readings {
		for _, e := range r.Rows {
			stage := value(e.Stage)
			if stage == "loop_dry_run" || value(e.Outcome) == "loop_dry_run" {
				continue
			}
			if e.Table == "candidate_events" && e.Status == "verified" {
				verifiedByCandidate[untrackedArchiveKey{value(e.ChallengeSHA), value(e.Target)}] = true
				continue
			}
			if e.Table != "lemma_events" || e.Status != "legacy_comparator" || !e.verifiedBySource() ||
				strings.TrimSpace(e.Track) == "" || (e.SorryAfter != nil && *e.SorryAfter != 0) {
				continue
			}
			name := value(e.LemmaName)
			if name == "" {
				name = value(e.ProblemID)
			}
			if a := matchArchive(e.Track, name); a.ID != "" && a.Track == "" {
				uk := untrackedArchiveKey{a.SHA, a.Title}
				if untrackedClaimers[uk] == nil {
					untrackedClaimers[uk] = map[string]bool{}
				}
				untrackedClaimers[uk][e.Track] = true
			}
		}
	}
	for _, r := range readings {
		visible := 0
		for _, e := range r.Rows {
			stage := value(e.Stage)
			if stage == "loop_dry_run" || value(e.Outcome) == "loop_dry_run" {
				continue
			}
			m.Events++
			e.DB = r.Name
			if !r.Stale && !e.created.After(now) && now.Sub(e.created) <= 2*time.Minute {
				run := value(e.RunID)
				if run == "" {
					run = value(e.CandidateID)
				}
				if run != "" {
					active[[3]string{r.Name, e.Track, run}] = true
				}
			}
			switch e.Status {
			case "compile_error":
				m.Errors++
			case "legacy_comparator":
				if e.Table != "lemma_events" {
					break
				}
				m.Legacy++
				if !e.verifiedBySource() {
					break
				}
				name := value(e.LemmaName)
				if name == "" {
					name = value(e.ProblemID)
				}
				if a := matchArchive(e.Track, name); a.ID != "" && strings.TrimSpace(e.Track) != "" && (e.SorryAfter == nil || *e.SorryAfter == 0) {
					if a.Track != "" {
						e.ArchiveID = a.ID
						targets[targetKey{e.Track, a.SHA, a.Title}] = true
					} else {
						uk := untrackedArchiveKey{a.SHA, a.Title}
						if len(untrackedClaimers[uk]) == 1 {
							e.ArchiveID = a.ID
						}
						if !verifiedByCandidate[uk] {
							untrackedTargets[uk] = true
						}
					}
				}
			case "verified":
				if e.Table != "candidate_events" {
					break
				}
				k := targetKey{e.Track, value(e.ChallengeSHA), value(e.Target)}
				targets[k] = true
				if a := matchArchive(e.Track, k.target); a.ID != "" && a.SHA == k.sha {
					e.ArchiveID = a.ID
				}
			}
			if e.Table == "candidate_events" && value(e.Verdict) == "PASS_NOVEL" && e.Status != "compile_error" {
				m.Novel++
			}
			// Match SUM(hits) / SUM(attempts) even when one column
			// contains nulls. An entirely absent numerator stays null.
			if e.Attempts != nil {
				attempts += *e.Attempts
			}
			if e.Hits != nil {
				hits += *e.Hits
				measuredHits = true
			}
			if (stage == "verify" || stage == "tactic") && value(e.Latency) > 0 {
				latencies = append(latencies, *e.Latency)
			}
			// Per-database rows are already ordered by descending timestamp.
			if visible < recentLimit {
				events = append(events, e)
				visible++
			}
		}
	}
	if measuredHits && attempts > 0 {
		m.Apollo = new(float64(hits) / float64(attempts))
	}
	if n := len(latencies); n > 0 {
		slices.Sort(latencies)
		m.Median = new(latencies[(n-1)/2]/2 + latencies[n/2]/2)
	}
	m.Verified = len(targets) + len(untrackedTargets)
	m.Active = len(active)
	slices.SortStableFunc(events, func(a, b Event) int { return b.created.Compare(a.created) })
	return m, events[:min(len(events), recentLimit)]
}
