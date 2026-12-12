package v5

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"autoresearcher/internal/v5/oracle"
)

// All inputs here are fixed public controls. A CONFORMANT event has no run
// ID and cannot serve as evidence for the research question. The screening
// digest commits the result and, transitively, the external review subject.
type conformanceReceipt struct {
	Runtime     string      `json:"runtime_sha256"`
	Environment string      `json:"environment_sha256"`
	Domain      string      `json:"domain"`
	Positive    knownAnswer `json:"positive"`
	Negative    knownAnswer `json:"negative"`
	Changed     string      `json:"changed_specification"`
	Malformed   string      `json:"malformed_proposal"`
	Interrupted string      `json:"resource_failure"`
}

type knownAnswer struct {
	Description string          `json:"description"`
	Input       json.RawMessage `json:"conditions"`
	Kind        string          `json:"kind"`
	Cases       int             `json:"cases"`
	Statement   string          `json:"statement_sha256"`
	Coverage    string          `json:"coverage_sha256"`
	Certificate string          `json:"certificate_sha256"`
}

const malformedProposal = `{"score":0}`

// Requalify these exact digests against the displayed answers whenever an
// adapter changes its type, enumeration, canonical witness or Lean sources.
func controlInputs(f frozen) (conformanceReceipt, error) {
	c := conformanceReceipt{
		Runtime: f.RuntimeSHA, Environment: f.Pin.EnvironmentSHA256, Domain: f.Problem.Oracle,
		Changed:     "Positive pin and certificate on the negative problem returned ErrPinMismatch.",
		Malformed:   "The undeclared score field in " + malformedProposal + " returned ErrCandidate without evidence.",
		Interrupted: "A pre-canceled attack returned context.Canceled without a counterexample.",
	}
	if !hashRE.MatchString(c.Runtime) || !hashRE.MatchString(c.Environment) {
		return c, errors.New("missing adapter calibration identity")
	}
	if c.Domain == "search" {
		var spec struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(f.Problem.Conditions, &spec); err != nil {
			return c, err
		}
		c.Domain += "/" + spec.Kind
	}
	switch c.Domain {
	case "lean":
		const chain = `{"declaration":"v5_control","hypotheses":[[1,-1,0,0],[0,1,-1,0]],"conclusion":[1,0,-1,`
		const grid = `],"witness":[0,0,0],"grid_max":1}`
		c.Positive = knownAnswer{
			"Transitivity of the natural order", json.RawMessage(chain + "0" + grid), "PROVED", 8,
			"eff4dec025daa3d1ea9c22d36ca061c3f12e58af9b335306e4e0487e9c33cb9b",
			"d50f0bbf4376d53cd53a002c8cf2d1f10a0a653c775b27b9c5da65976935f907",
			"7fba947da94fb1f96804b8d88e2e5c4a855769091abade63d100960a665523b6",
		}
		c.Negative = knownAnswer{
			"The zero triple refutes a strict conclusion", json.RawMessage(chain + "1" + grid), "COUNTEREXAMPLE", 8,
			"d92b771b86b60dcdd66f9a1f92ac0efb85edaa6cf3ecf00c880229c40dfdf818",
			"f3e95d2948d12b8dbe63bc4c47e9ad47a31be7ffe1d6071793978ba33a353136",
			"0de82d9b8b98c55b14d26db21d091c434c489486186809fb1e298ad579bfb160",
		}
	case "search/discrete":
		c.Positive = knownAnswer{
			"A = {1,2,4} attains peak 2", json.RawMessage(`{"kind":"discrete","half_size":3,"bound":2}`), "EXACT_BOUND", 20,
			"bece7f6528539ffd81d0b27f5fb7856a2dde1edf6acb9eaa7c84c864ea2134e8",
			"317f099778112696c77ff7c69c1b21b4121e7c1ee999f41f3cbc3633ae311e11",
			"84fb00fc81c81ba06e591488c8f570af16f7d9a1af26b61cb01641cec762105c",
		}
		c.Negative = knownAnswer{
			"No balanced six-position set has peak 1", json.RawMessage(`{"kind":"discrete","half_size":3,"bound":1}`), "COUNTEREXAMPLE", 20,
			"fd1e2b623aa217b601ef5d92690c25bfc629c9b13b29c176969955731d028847",
			"e0f623556a9808ac83d75f4423c2c25ccc17511063b222d143617ca140ff93d7",
			"5cb69d3056a87c03e7e19297ca9ea67dbd9655661a0e49a5d2330f85567eec41",
		}
	case "search/opr14":
		const budget = `{"kind":"opr14","quota":1,"gamma":"1/3","bound":"`
		const items = `","items":[{"early":"1","nominal":"0","deviation":"3"},{"early":"1","nominal":"0","deviation":"2"}]}`
		c.Positive = knownAnswer{
			"Mass (2/5,3/5) certifies cost 2/5", json.RawMessage(budget + "2/5" + items), "EXACT_BOUND", 3,
			"15b90811d2c1f458e645f47a6866f6c461fbb7b82a9f9705259076778f172377",
			"0f4400beedffee26ba3bc0700e7b125f1bfb9a9112c324d53b9a0055f3a6f42a",
			"275273f27cbf0bed6ee4d51b719721e9d99929d2110d848b6c14086769af6fcf",
		}
		c.Negative = knownAnswer{
			"Attack (2/15,1/5) refutes cost 1/3", json.RawMessage(budget + "1/3" + items), "COUNTEREXAMPLE", 3,
			"0ed6382e108ea968a19a2fe7a1641796abf9c410654556959ef538efc1b7e8c0",
			"5f02485ef1ffb1ea396017aff1fb49d8255e750d86989a8ae56d47a5f51a2e1b",
			"5f02485ef1ffb1ea396017aff1fb49d8255e750d86989a8ae56d47a5f51a2e1b",
		}
	default:
		return c, errors.New("no control suite for adapter")
	}
	return c, nil
}

func (k knownAnswer) check(ctx context.Context, a adapter) (oracle.Pin, oracle.Evidence, error) {
	var ev oracle.Evidence
	pin, err := a.pin(ctx, k.Input)
	if err != nil {
		return pin, ev, err
	}
	attack, err := a.attack(ctx, k.Input)
	if err != nil {
		return pin, ev, err
	}
	if pin.StatementSHA256 != k.Statement || oracle.SHA([]byte(pin.Statement)) != k.Statement ||
		pin.Type == "" || !hashRE.MatchString(pin.EnvironmentSHA256) ||
		attack.Cases != k.Cases || attack.CoverageSHA256 != k.Coverage ||
		(attack.Counterexample != nil) != (k.Kind == "COUNTEREXAMPLE") {
		return pin, ev, errors.New("unexpected control statement or attack")
	}
	if attack.Counterexample != nil {
		ev = oracle.Evidence{Kind: "COUNTEREXAMPLE", Certificate: attack.Counterexample}
	} else {
		ev, err = a.prove(ctx, k.Input, nil)
		if err != nil {
			return pin, ev, err
		}
	}
	if ev.Kind != k.Kind || oracle.SHA(ev.Certificate) != k.Certificate {
		return pin, ev, errors.New("unexpected control certificate")
	}
	return pin, ev, a.verify(ctx, k.Input, pin, ev)
}

// A failed verifier, timeout or unavailable dependency cannot stand in for
// rejection of a deliberately invalid proposal.
func expectRejection(probe string, got, want error) error {
	if got == nil {
		return fmt.Errorf("%s was accepted", probe)
	}
	if !errors.Is(got, want) {
		return fmt.Errorf("%s failed unexpectedly: %w", probe, got)
	}
	return nil
}

func (c conformanceReceipt) check(ctx context.Context, a adapter) error {
	pin, ev, err := c.Positive.check(ctx, a)
	if err != nil {
		return fmt.Errorf("positive control: %w", err)
	}
	if _, _, err := c.Negative.check(ctx, a); err != nil {
		return fmt.Errorf("negative control: %w", err)
	}
	err = a.verify(ctx, c.Negative.Input, pin, ev)
	if err := expectRejection("changed specification", err, oracle.ErrPinMismatch); err != nil {
		return err
	}
	bad, err := a.prove(ctx, c.Positive.Input, json.RawMessage(malformedProposal))
	if err := expectRejection("malformed proposal", err, oracle.ErrCandidate); err != nil {
		return err
	}
	if bad.Kind != "" || bad.Certificate != nil {
		return errors.New("malformed proposal produced evidence")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	attack, err := a.attack(stopped, c.Positive.Input)
	if err := expectRejection("canceled attack", err, context.Canceled); err != nil {
		return err
	}
	if attack.Counterexample != nil {
		return errors.New("canceled attack produced a counterexample")
	}
	return ctx.Err()
}

func (s *ledger) conformance(ctx context.Context, f frozen, replay bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	want, err := controlInputs(f)
	if err != nil {
		return "", err
	}
	for _, e := range s.events {
		if e.Kind != "CONFORMANT" {
			continue
		}
		var got conformanceReceipt
		if err := s.get(e.Object, &got); err != nil {
			return "", err
		}
		if got.Domain == want.Domain && got.Runtime == want.Runtime && got.Environment == want.Environment {
			if !sameJSON(got, want) || e.RunID != "" {
				return "", errors.New("invalid adapter control receipt")
			}
			return e.Object, nil
		}
	}
	if replay {
		return "", errors.New("missing adapter control receipt")
	}
	a, err := f.Problem.adapter()
	if err != nil {
		return "", err
	}
	if err := want.check(ctx, a); err != nil {
		return "", &controlFailure{"adapter controls for " + want.Domain, err}
	}
	return s.record("CONFORMANT", "", want)
}
