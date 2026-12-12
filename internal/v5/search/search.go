// Package search decides two bounded optimization questions. Its evidence is
// instance-specific. Neither exhaustive search implies an asymptotic theorem.
package search

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"runtime"

	"autoresearcher/internal/v5/oracle"
)

const (
	maxCertificate = 4 << 20
	exact          = "EXACT_BOUND"
	refuted        = "COUNTEREXAMPLE"
)

// Bind the rules actually compiled, including the resource envelope.
//
//go:embed search.go selection.go selection_check.go overlap.go
var sources embed.FS

type problem interface {
	attack(context.Context, string) (oracle.Attack, error)
	prove(context.Context, string, json.RawMessage) (json.RawMessage, error)
	verify(context.Context, string, oracle.Evidence) error
}

// Pin derives the precise quantifiers and all coefficients independently of a proposal.
func Pin(ctx context.Context, spec json.RawMessage) (oracle.Pin, error) {
	_, pin, err := load(ctx, spec)
	return pin, err
}

func load(ctx context.Context, spec json.RawMessage) (problem, oracle.Pin, error) {
	var pin oracle.Pin
	if err := ctx.Err(); err != nil {
		return nil, pin, err
	}
	var fields map[string]json.RawMessage
	if err := oracle.Decode(spec, &fields); err != nil {
		return nil, pin, err
	}
	var p problem
	var data any
	var kind string
	if err := oracle.Decode(fields["kind"], &kind); err != nil {
		return nil, pin, errors.New("missing problem kind")
	}
	switch kind {
	case "opr14":
		var s selectionSpec
		if err := oracle.Decode(spec, &s); err != nil {
			return nil, pin, err
		}
		q, err := s.parse()
		if err != nil {
			return nil, pin, err
		}
		p, data, pin.Type = q, s, selectionType
	case "discrete":
		var d overlap
		if err := oracle.Decode(spec, &d); err != nil {
			return nil, pin, err
		}
		if d.N < 2 || d.N > 10 || d.Bound == nil || *d.Bound < 0 || *d.Bound >= d.N {
			return nil, pin, errors.New("require 2 <= half_size <= 10 and 0 <= bound < half_size")
		}
		p, data, pin.Type = d, d, overlapType
	default:
		return nil, pin, errors.New("unknown optimization problem")
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, pin, err
	}
	pin.Statement = pin.Type + "\n" + string(encoded)
	pin.StatementSHA256 = oracle.SHA([]byte(pin.Statement))
	manifest := runtime.Version() + "/" + runtime.GOOS + "/" + runtime.GOARCH
	files, err := sources.ReadDir(".")
	if err != nil {
		return nil, pin, err
	}
	for _, f := range files {
		b, err := sources.ReadFile(f.Name())
		if err != nil {
			return nil, pin, err
		}
		manifest += "\n" + f.Name() + " " + oracle.SHA(b)
	}
	pin.EnvironmentSHA256 = oracle.SHA([]byte(manifest))
	return p, pin, nil
}

// Attack searches for a disproof of the frozen inequality, without accepting a
// candidate or treating failure to refute as a proof.
func Attack(ctx context.Context, spec json.RawMessage) (oracle.Attack, error) {
	p, pin, err := load(ctx, spec)
	if err != nil {
		return oracle.Attack{}, err
	}
	return p.attack(ctx, pin.StatementSHA256)
}

// Prove constructs a zero-gap bound. A candidate can suggest a feasible set
// only. The independent checker still derives both sides of the bound.
func Prove(ctx context.Context, spec, candidate json.RawMessage) (oracle.Evidence, error) {
	p, pin, err := load(ctx, spec)
	if err != nil {
		return oracle.Evidence{}, err
	}
	b, err := p.prove(ctx, pin.StatementSHA256, candidate)
	if err != nil {
		if candidate != nil && ctx.Err() == nil {
			return oracle.Evidence{}, fmt.Errorf("%w: %w", oracle.ErrCandidate, err)
		}
		return oracle.Evidence{}, err
	}
	return oracle.Evidence{Kind: exact, Certificate: b}, nil
}

// Verify reads only a fresh instance, the controller's pin, and the certificate.
func Verify(ctx context.Context, spec json.RawMessage, pin oracle.Pin, ev oracle.Evidence) error {
	p, current, err := load(ctx, spec)
	if err != nil {
		return err
	}
	if pin != current {
		return oracle.ErrPinMismatch
	}
	if (ev.Kind != exact && ev.Kind != refuted) || len(ev.Certificate) > maxCertificate {
		return errors.New("invalid optimization evidence kind or size")
	}
	return p.verify(ctx, pin.StatementSHA256, ev)
}

func certificate(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if len(b) > maxCertificate {
		return nil, errors.New("optimization certificate exceeds 4 MiB")
	}
	return b, err
}

// Index bases follow the original models, 0 for selection and 1 for overlap.
func indices(mask, base int) []int {
	out := make([]int, 0, bits.OnesCount(uint(mask)))
	for i := base; mask != 0; mask, i = mask>>1, i+1 {
		if mask&1 != 0 {
			out = append(out, i)
		}
	}
	return out
}

func subset(ids []int, base, size int) (int, error) {
	if ids == nil {
		return 0, errors.New("missing index set")
	}
	mask := 0
	for i, id := range ids {
		if id < base || id >= base+size || i > 0 && id <= ids[i-1] {
			return 0, fmt.Errorf("expected strictly increasing indices in [%d,%d)", base, base+size)
		}
		mask |= 1 << (id - base)
	}
	return mask, nil
}
