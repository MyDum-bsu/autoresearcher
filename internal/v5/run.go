package v5

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"autoresearcher/internal/v5/oracle"
	"autoresearcher/internal/v5/review"
)

// A deterministic run has three commitments. The screen precedes access to
// candidate bytes, the checked result links that screen, and a fresh replay
// binds the result and its dependencies into the review subject.
type screening struct {
	Pin         string         `json:"pin_sha256"`
	Controls    string         `json:"controls_sha256"`
	Conformance string         `json:"conformance_sha256"`
	Priority    priorityReport `json:"priority"`
	Attack      oracle.Attack  `json:"attack"`
}

type observation struct {
	Screen    string          `json:"screen_sha256"`
	Candidate []byte          `json:"candidate_bytes,omitempty"`
	Evidence  oracle.Evidence `json:"evidence"`
}

type replayReceipt struct {
	Version  int    `json:"schema_version"`
	Pin      string `json:"pin_sha256"`
	Attempt  string `json:"search_event_sha256"`
	Screen   string `json:"screen_sha256"`
	Result   string `json:"result_sha256"`
	Verifier string `json:"environment_sha256"`
}

type signedReview struct {
	Receipt []byte   `json:"receipt_bytes"`
	Authors []string `json:"authors"`
}

// The input mode is known before the screen. The controller only commits
// proposal bytes at dispatch, once the screen authorizes opening the input.
type intent struct {
	Nonce    string `json:"nonce"`
	External bool   `json:"external"`
}

type dispatch struct {
	Key string `json:"canonical_sha256"`
	Raw string `json:"raw_sha256,omitempty"`
}

// Canonical identity suppresses a repeated dead branch. Resuming a dispatch
// also requires the exact original bytes, including whitespace.
func proposalIdentity(raw []byte) (dispatch, error) {
	if raw == nil {
		return dispatch{Key: oracle.SHA(nil)}, nil
	}
	d := dispatch{Raw: oracle.SHA(raw)}
	key := jsontext.Value(slices.Clone(raw))
	if err := key.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return d, err
	}
	// JSON integers have just one alternate spelling, -0. Go's general
	// integer canonicalizer rounds values beyond 2^53 through float64.
	// Drop the minus sign only for exact numeric zero tokens.
	if bytes.Contains(key, []byte("-0")) {
		dec := jsontext.NewDecoder(bytes.NewReader(key))
		var normalized []byte
		start := 0
		for dec.PeekKind() != 0 {
			token, err := dec.ReadToken()
			if err != nil {
				return d, err
			}
			if token.Kind() == '0' && token.String() == "-0" {
				end := int(dec.InputOffset())
				normalized = append(normalized, key[start:end-2]...)
				start = end - 1
			}
		}
		if start > 0 {
			key = append(normalized, key[start:]...)
		}
	}
	d.Key = oracle.SHA(key)
	return d, nil
}

func readProposal(path string) ([]byte, dispatch, error) {
	var raw []byte
	if path != "" {
		var err error
		raw, err = readInput(path)
		if err != nil || len(raw) == 0 {
			return nil, dispatch{}, errors.New("missing or unreadable proposal")
		}
	}
	d, err := proposalIdentity(raw)
	return raw, d, err
}

func boundedFailure(ctx context.Context, err error, fallback string) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return "HOLD_TIMEOUT"
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return "HOLD_INTERRUPTED"
	case errors.Is(err, oracle.ErrCandidate):
		return "HOLD_INVALID_PROPOSAL"
	default:
		return fallback
	}
}

func (s *ledger) hold(id string, result Result, code string) (Result, error) {
	result.Status = code
	result.Reason += map[string]string{
		"HOLD_SCREEN":            "Check the archived Graveyard and T1-T7 outputs in both Python modes, adapter controls and the frozen priority index before retrying.",
		"HOLD_CANDIDATE":         "Supply one nonempty JSON object in a regular file of at most 1 MiB with no symbolic links.",
		"HOLD_AUTHOR":            "External proposals require material author provenance in the approved problem.",
		"HOLD_PRIORITY":          "Refresh the nearest-result comparison and bind its two implication directions to the exact statement.",
		"HOLD_CHECKOUT":          "Restore the frozen checkout before retrying.",
		"HOLD_VERIFICATION":      "No certificate was established. Check the verifier environment, controls and proof obligations.",
		"HOLD_INVALID_PROPOSAL":  "Proposal rejected. Check the proof body or feasible set against the closed oracle contract.",
		"HOLD_DUPLICATE_ATTEMPT": "This canonical proposal has already failed. Submit a different proposal.",
		"HOLD_TIMEOUT":           "The bounded check timed out. Reconcile local resources before a new attempt.",
		"HOLD_INTERRUPTED":       "The bounded check was interrupted. Restore the environment before a new attempt.",
		"SCOOPED":                "A scoped prior result already implies this target.",
	}[code]
	_, err := s.record(code, id, result)
	return result, err
}

func (s *ledger) attack(ctx context.Context, f frozen, replay bool) (screening, error) {
	var r screening
	r.Pin = s.current
	var err error
	r.Priority, err = screen(f.Problem, f.Pin)
	if err != nil || !sameJSON(r.Priority, f.Screen) {
		return r, errors.New("priority source changed")
	}
	r.Controls, err = s.controls(ctx, f.RuntimeSHA, replay)
	if err != nil {
		return r, err
	}
	r.Conformance, err = s.conformance(ctx, f, replay)
	if err != nil {
		return r, err
	}
	a, err := f.Problem.adapter()
	if err != nil {
		return r, err
	}
	r.Attack, err = a.attack(ctx, f.Problem.Conditions)
	if err != nil {
		return r, err
	}
	if r.Attack.Cases < 1 || !hashRE.MatchString(r.Attack.CoverageSHA256) {
		return r, errors.New("empty or invalid attack coverage")
	}
	return r, nil
}

func (f frozen) certify(ctx context.Context, screen screening, candidate []byte) (oracle.Evidence, error) {
	a, err := f.Problem.adapter()
	if err != nil {
		return oracle.Evidence{}, err
	}
	var ev oracle.Evidence
	if screen.Attack.Counterexample != nil {
		if candidate != nil {
			return ev, errors.New("candidate on a refuted branch")
		}
		ev = oracle.Evidence{Kind: "COUNTEREXAMPLE", Certificate: screen.Attack.Counterexample}
	} else {
		if screen.Priority.Verdict != "OFFLINE_ONLY" {
			return ev, errors.New("missing priority clearance")
		}
		ev, err = a.prove(ctx, f.Problem.Conditions, candidate)
		if err != nil {
			return ev, err
		}
		if (f.Problem.Oracle == "lean" && ev.Kind != "PROVED") || (f.Problem.Oracle == "search" && ev.Kind != "EXACT_BOUND") {
			return ev, errors.New("unsupported evidence grade")
		}
	}
	return ev, a.verify(ctx, f.Problem.Conditions, f.Pin, ev)
}

func (s *ledger) run(ctx context.Context, opts options, f frozen) (Result, error) {
	var result Result
	var last, previousIntent, previousScreen, previousProposal string
	var latest Event
	dead := make(map[string]bool)
	for _, e := range s.events {
		if e.Pin != s.current {
			continue
		}
		if e.RunID != "" {
			latest = e
		}
		switch e.Kind {
		case "EVIDENCED", "REFUTED", "SCOOPED":
			return result, errors.New("terminal result already recorded, replay the original run")
		case "HOLD_INVALID_PROPOSAL":
			dead[e.RunID] = true
		}
		if e.RunID == opts.id {
			last = e.Kind
			switch e.Kind {
			case "SEARCHING":
				previousIntent = e.Object
			case "ATTACKED":
				previousScreen = e.Object
			case "PROVING":
				previousProposal = e.Object
			}
		}
	}
	if latest.RunID != opts.id && slices.Contains([]string{"SEARCHING", "ATTACKED", "PROVING"}, latest.Kind) {
		return result, errors.New("an interrupted attempt must be resumed before starting another")
	}
	if last == "" && !opts.resume {
		if _, err := s.record("SEARCHING", opts.id, intent{rand.Text(), opts.candidate != ""}); err != nil {
			return result, err
		}
	} else if !opts.resume || !slices.Contains([]string{"SEARCHING", "ATTACKED", "PROVING"}, last) {
		return result, errors.New("run ID already used or no interrupted attempt to resume")
	} else {
		var started intent
		if err := s.get(previousIntent, &started); err != nil || started.Nonce == "" || started.External != (opts.candidate != "") {
			return result, errors.New("resume requires the original proposal mode")
		}
	}
	if previousProposal != "" && previousScreen == "" {
		return result, errors.New("dispatched proposal has no committed screen")
	}
	checked, err := s.attack(ctx, f, previousScreen != "")
	if err != nil {
		if previousScreen != "" {
			return result, fmt.Errorf("cannot reconstruct the committed screen: %w", err)
		}
		var failed *controlFailure
		if errors.As(err, &failed) {
			result.Reason = failed.Error() + ". "
		}
		return s.hold(opts.id, result, boundedFailure(ctx, err, "HOLD_SCREEN"))
	}
	result.Priority = &checked.Priority
	result.Attack = &checked.Attack
	if previousScreen == "" {
		result.ScreenSHA256, err = s.record("ATTACKED", opts.id, checked)
	} else {
		var prior screening
		if err = s.get(previousScreen, &prior); err != nil || !sameJSON(checked, prior) {
			return result, errors.New("screen changed during recovery")
		}
		result.ScreenSHA256 = previousScreen
	}
	if err != nil {
		return result, err
	}
	var candidate []byte
	if checked.Attack.Counterexample == nil {
		switch checked.Priority.Verdict {
		case "SCOOPED":
			return s.hold(opts.id, result, "SCOOPED")
		case "OFFLINE_ONLY":
		default:
			return s.hold(opts.id, result, "HOLD_PRIORITY")
		}
		// No candidate content is read and no proof synthesizer is invoked
		// until both the priority and falsification receipts are durable.
		if opts.candidate != "" && len(f.Problem.Authors) == 1 && f.Problem.Authors[0] == "deterministic" {
			return s.hold(opts.id, result, "HOLD_AUTHOR")
		}
		var proposal dispatch
		candidate, proposal, err = readProposal(opts.candidate)
		result.CandidateSHA256 = proposal.Raw
		if previousProposal != "" {
			// Bad recovery inputs must leave the pending dispatch resumable.
			var sent dispatch
			if err != nil || s.get(previousProposal, &sent) != nil || sent != proposal {
				return result, errors.New("resume requires the exact dispatched proposal")
			}
		} else {
			if err != nil {
				if opts.resume {
					return result, errors.New("resume requires a readable proposal")
				}
				return s.hold(opts.id, result, "HOLD_CANDIDATE")
			}
			for _, e := range s.events {
				if e.Pin != s.current || e.Kind != "PROVING" || !dead[e.RunID] {
					continue
				}
				var previous dispatch
				if err := s.get(e.Object, &previous); err != nil {
					return result, err
				}
				if previous.Key == proposal.Key {
					if opts.resume {
						return result, errors.New("cannot resume with a previously rejected proposal")
					}
					return s.hold(opts.id, result, "HOLD_DUPLICATE_ATTEMPT")
				}
			}
			if _, err := s.record("PROVING", opts.id, proposal); err != nil {
				return result, err
			}
		}
	}
	ev, err := f.certify(ctx, checked, candidate)
	if err != nil {
		return s.hold(opts.id, result, boundedFailure(ctx, err, "HOLD_VERIFICATION"))
	}
	if err := checkout(ctx, f.Commit); err != nil {
		return s.hold(opts.id, result, "HOLD_CHECKOUT")
	}
	result.Status = "EVIDENCED"
	if ev.Kind == "COUNTEREXAMPLE" {
		result.Status = "REFUTED"
	}
	result.Evidence = &ev
	if candidate == nil {
		result.CandidateSHA256 = oracle.SHA(ev.Certificate)
	}
	result.ResultSHA256, err = s.record(result.Status, opts.id, observation{result.ScreenSHA256, candidate, ev})
	return result, err
}

// Rebuild from frozen bytes. A replay or gate recomputes both the attack and
// the certificate, including a new Lean process and independent verification.
// Receipt ingestion alone may use the already committed replay.
func (s *ledger) audit(ctx context.Context, opts options, f frozen) (Result, error) {
	var result Result
	var replaySHA, replayedAt, attempt, proposal string
	var started intent
	var receipts []json.RawMessage
	for i, e := range s.events {
		if e.Pin != s.current || e.RunID != opts.id {
			continue
		}
		switch e.Kind {
		case "SEARCHING":
			if err := s.get(e.Object, &started); err != nil || started.Nonce == "" {
				return result, errors.New("invalid search intent")
			}
			if i+1 < len(s.events) {
				attempt = s.events[i+1].Previous
			}
		case "ATTACKED":
			result.ScreenSHA256 = e.Object
		case "PROVING":
			proposal = e.Object
		case "EVIDENCED", "REFUTED":
			result.ResultSHA256 = e.Object
		case "REPLAYED":
			replaySHA = e.Object
			if replayedAt == "" {
				replayedAt = e.UTC
			}
		case "REVIEW_RECEIPT":
			var vote signedReview
			if err := s.get(e.Object, &vote); err != nil {
				return result, err
			}
			receipts = append(receipts, vote.Receipt)
		}
	}
	if result.ResultSHA256 == "" || result.ScreenSHA256 == "" || attempt == "" {
		return result, errors.New("run has no checked evidence")
	}
	var screen screening
	var obs observation
	if err := s.get(result.ScreenSHA256, &screen); err != nil || screen.Pin != s.current {
		return result, errors.New("missing screen for the frozen subject")
	}
	if err := s.get(result.ResultSHA256, &obs); err != nil || obs.Screen != result.ScreenSHA256 {
		return result, errors.New("missing result for the screen")
	}
	if screen.Attack.Counterexample != nil {
		if proposal != "" || obs.Candidate != nil {
			return result, errors.New("dispatched a proposal after a refutation")
		}
	} else {
		var sent dispatch
		actual, err := proposalIdentity(obs.Candidate)
		if err != nil || started.External != (obs.Candidate != nil) || s.get(proposal, &sent) != nil || sent != actual {
			return result, errors.New("observation differs from the dispatched proposal")
		}
	}
	result.Evidence = &obs.Evidence
	result.Priority = &screen.Priority
	if opts.action != "replay" && replaySHA == "" {
		result.Status = "HOLD_REPLAY"
		return result, nil
	}
	if opts.action != "review" {
		checked, err := s.attack(ctx, f, true)
		if err != nil || !sameJSON(checked, screen) {
			return result, errors.New("attack or priority replay failed")
		}
		ev, err := f.certify(ctx, checked, obs.Candidate)
		if err != nil || !sameJSON(ev, obs.Evidence) {
			return result, errors.New("certificate replay failed")
		}
		if err = checkout(ctx, f.Commit); err != nil {
			return result, err
		}
	}
	receipt := replayReceipt{1, s.current, attempt, result.ScreenSHA256, result.ResultSHA256, f.Pin.EnvironmentSHA256}
	if replaySHA != "" {
		var saved replayReceipt
		if err := s.get(replaySHA, &saved); err != nil || saved != receipt {
			return result, errors.New("replay receipt mismatch")
		}
	}
	if opts.action == "replay" {
		var err error
		if replaySHA, err = s.record("REPLAYED", opts.id, receipt); err != nil {
			return result, err
		}
		if replayedAt == "" {
			replayedAt = s.events[len(s.events)-1].UTC
		}
	}
	result.CandidateSHA256 = oracle.SHA(obs.Evidence.Certificate)
	if obs.Candidate != nil {
		result.CandidateSHA256 = oracle.SHA(obs.Candidate)
	}
	subject := review.Subject{
		Commit: f.Commit, Kind: obs.Evidence.Kind, PinSHA256: s.current, StatementSHA256: f.Pin.StatementSHA256,
		EvidenceSHA256: replaySHA, CandidateSHA256: result.CandidateSHA256, Authors: f.Authors,
		ReplayedAt: replayedAt,
	}
	result.Subject = &subject
	if opts.action == "replay" {
		result.Status = "REPLAYED"
		return result, nil
	}
	if screen.Priority.Verdict != "OFFLINE_ONLY" || obs.Evidence.Kind == "EXACT_BOUND" {
		result.Status = "HOLD_SCOPE"
		return result, nil
	}
	var incoming []byte
	if opts.action == "review" {
		var err error
		incoming, err = readInput(opts.receipt)
		if err != nil {
			return result, err
		}
		receipts = append(receipts, incoming)
	}
	decision, err := review.Evaluate(s.now().UTC(), f.Policy, subject, receipts)
	if err != nil {
		return result, fmt.Errorf("independent review: %w", err)
	}
	result.Decision = &decision
	if opts.action == "review" {
		if _, err := s.record("REVIEW_RECEIPT", opts.id, signedReview{incoming, decision.Authors}); err != nil {
			return result, err
		}
		decision.PublicationEligible = false
		result.Status = "RECORDED"
	} else {
		if decision.PublicationEligible && opts.head == "" {
			decision.Status = "HOLD_CHECKPOINT"
			decision.Reasons = append(decision.Reasons, decision.Status)
			decision.PublicationEligible = false
		}
		result.Status = decision.Status
		result.PublicationEligible = decision.PublicationEligible
	}
	return result, nil
}
