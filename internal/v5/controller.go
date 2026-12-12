package v5

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"autoresearcher/internal/v5/oracle"
	"autoresearcher/internal/v5/review"
)

// Result is the single JSON response of a controller command. An affirmative
// publication check never sends data, publishes a paper or signs as the owner.
type Result struct {
	Status              string           `json:"status"`
	PublicationEligible bool             `json:"publication_eligible"`
	Error               string           `json:"error,omitempty"`
	Reason              string           `json:"reason,omitempty"`
	PinSHA256           string           `json:"pin_sha256,omitempty"`
	HeadSHA256          string           `json:"head_sha256,omitempty"`
	RunID               string           `json:"run_id,omitempty"`
	ScreenSHA256        string           `json:"screen_sha256,omitempty"`
	ResultSHA256        string           `json:"result_sha256,omitempty"`
	CandidateSHA256     string           `json:"candidate_sha256,omitempty"`
	OraclePin           *oracle.Pin      `json:"oracle_pin,omitempty"`
	ChangedFields       []string         `json:"changed_fields,omitempty"`
	Priority            *priorityReport  `json:"priority,omitempty"`
	Attack              *oracle.Attack   `json:"attack,omitempty"`
	Evidence            *oracle.Evidence `json:"evidence,omitempty"`
	Subject             *review.Subject  `json:"subject,omitempty"`
	Decision            *review.Decision `json:"decision,omitempty"`
	History             []Event          `json:"history,omitempty"`
}

const Usage = `ar-v5 — offline research controller
  describe --spec FILE
  freeze   --state DIR --spec FILE --sha COMMIT [--policy FILE] [--parent PIN --reason TEXT]
  run      --state DIR --pin PIN --id ID [--candidate FILE] [--resume]
  replay   --state DIR --pin PIN --id ID
  review   --state DIR --pin PIN --id ID --receipt FILE
  gate     --state DIR --pin PIN --id ID
  history  --state DIR

Stateful commands also accept --head SHA256 for an external checkpoint.
Build with -buildvcs=true from the same clean revision used for freeze and replay.
Use a private state directory outside the clean checkout. See docs/V5_ENGINE.md.`

type options struct {
	action, state, head, spec, commit, policy, parent, reason, pin, id, candidate, receipt string
	resume                                                                                 bool
}

// Each flag has exactly one spelling and may appear at most once. In
// particular there is no implicit SHA, policy, acceptance or release mode.
func parse(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return o, errors.New("missing command")
	}
	o.action = args[0]
	fields := map[string]*string{"--state": &o.state, "--head": &o.head}
	switch o.action {
	case "describe":
		fields = map[string]*string{"--spec": &o.spec}
	case "freeze":
		fields["--spec"], fields["--sha"], fields["--policy"] = &o.spec, &o.commit, &o.policy
		fields["--parent"], fields["--reason"] = &o.parent, &o.reason
	case "history":
	case "run", "replay", "review", "gate":
		fields["--pin"], fields["--id"] = &o.pin, &o.id
		if o.action == "run" {
			fields["--candidate"] = &o.candidate
		}
		if o.action == "review" {
			fields["--receipt"] = &o.receipt
		}
	default:
		return o, errors.New("unknown command")
	}
	for i := 1; i < len(args); i++ {
		key := args[i]
		if key == "--resume" && o.action == "run" && !o.resume {
			o.resume = true
			continue
		}
		dst := fields[key]
		i++
		if dst == nil || *dst != "" || i >= len(args) || strings.TrimSpace(args[i]) == "" || strings.HasPrefix(args[i], "--") {
			return o, errors.New("unknown, missing or repeated option")
		}
		*dst = args[i]
	}
	if o.action != "describe" && o.state == "" || o.head != "" && !hashRE.MatchString(o.head) {
		return o, errors.New("missing --state or invalid --head")
	}
	if fields["--spec"] != nil && o.spec == "" || fields["--sha"] != nil && !commitRE.MatchString(o.commit) ||
		fields["--receipt"] != nil && o.receipt == "" || fields["--pin"] != nil && (!idRE.MatchString(o.id) || !hashRE.MatchString(o.pin)) {
		return o, errors.New("missing or invalid command arguments")
	}
	return o, nil
}

// Execute never reads a candidate-supplied path, invokes an adapter selected
// by the candidate or trusts a previous review without its ledger and pin.
func Execute(ctx context.Context, args []string) (result Result, err error) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		info = nil
	}
	return execute(ctx, args, time.Now, info)
}

func execute(ctx context.Context, args []string, now func() time.Time, info *debug.BuildInfo) (result Result, err error) {
	stage := "ARGUMENT"
	defer func() {
		if err != nil {
			result = Result{Status: stage + "_REJECTED", Error: err.Error(), PinSHA256: result.PinSHA256, HeadSHA256: result.HeadSHA256}
		}
	}()
	o, err := parse(args)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if o.action == "describe" {
		stage = "DESCRIPTION"
		f, err := describe(ctx, o.spec)
		return Result{Status: "DESCRIBED", OraclePin: &f.Pin, Priority: &f.Screen}, err
	}
	var revision string
	if o.action != "history" {
		stage = "BUILD"
		revision, err = buildRevision(info)
		if err != nil {
			return result, err
		}
	}
	if o.action == "freeze" {
		if revision != o.commit {
			return result, errors.New("controller build revision differs from --sha")
		}
		stage = "CHECKOUT"
		if err := checkout(ctx, o.commit); err != nil {
			return result, err
		}
	}
	stage = "STATE"
	s, err := openLedger(o.state, o.head, o.action == "freeze")
	if err != nil {
		return result, err
	}
	defer s.close()
	s.now = now
	defer func() { result.HeadSHA256, result.PinSHA256, result.RunID = s.head, s.current, o.id }()
	switch o.action {
	case "history":
		return Result{Status: "HISTORY", History: s.events}, nil
	case "freeze":
		stage = "FREEZE"
		return s.freeze(ctx, o)
	}
	stage = "PIN"
	f, err := s.validate(ctx, o.pin)
	if err != nil {
		return result, err
	}
	if revision != f.Commit {
		return result, errors.New("controller build revision differs from the frozen commit")
	}
	stage = strings.ToUpper(o.action)
	if o.action == "run" {
		return s.run(ctx, o, f)
	}
	result, err = s.audit(ctx, o, f)
	if err == nil && result.PublicationEligible && (o.action != "gate" || result.Decision == nil || !result.Decision.PublicationEligible) {
		err = fmt.Errorf("invalid decision transition")
	}
	return result, err
}
