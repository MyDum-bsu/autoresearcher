package v5

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

func conformanceFixture(t *testing.T, spec string) (frozen, adapter) {
	t.Helper()
	f := frozen{
		Problem: problem{Oracle: "search", Conditions: json.RawMessage(spec), Authors: []string{"deterministic"}},
		Screen:  priorityReport{Leads: []string{}}, Authors: []string{"deterministic"}, RuntimeSHA: oracle.SHA([]byte("runtime")),
	}
	a, err := f.Problem.adapter()
	if err != nil {
		t.Fatal(err)
	}
	f.Pin, err = a.pin(t.Context(), f.Problem.Conditions)
	if err != nil {
		t.Fatal(err)
	}
	return f, a
}

func TestConformanceLedger(t *testing.T) {
	ctx := t.Context()
	discrete, _ := conformanceFixture(t, `{"kind":"discrete","half_size":4,"bound":2}`)
	selection, _ := conformanceFixture(t, `{"kind":"opr14","quota":1,"gamma":"1","bound":"0","items":[{"early":"1","nominal":"0","deviation":"0"}]}`)
	if discrete.Pin.EnvironmentSHA256 != selection.Pin.EnvironmentSHA256 {
		t.Fatal("expected both domains to share the search image")
	}
	s, err := openLedger(filepath.Join(t.TempDir(), "controls"), "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	nextRuntime, nextImage := selection, selection
	nextRuntime.RuntimeSHA = oracle.SHA([]byte("another executable"))
	nextImage.Pin.EnvironmentSHA256 = oracle.SHA([]byte("another verifier"))
	seen := map[string]bool{}
	for _, f := range []frozen{discrete, selection, nextRuntime, nextImage} {
		f.Parent = s.current
		if _, err := s.record("FROZEN", "", f); err != nil {
			t.Fatal(err)
		}
		if _, err := s.conformance(ctx, f, true); err == nil {
			t.Fatal("created or reused an unrelated control receipt during replay")
		}
		key, err := s.conformance(ctx, f, false)
		if err != nil || seen[key] {
			t.Fatalf("uncalibrated domain, runtime or environment: %v", err)
		}
		seen[key] = true
		before := s.head
		for _, replay := range []bool{true, false} {
			got, err := s.conformance(ctx, f, replay)
			if err != nil || got != key || s.head != before {
				t.Fatalf("unstable calibration: %q, %v", got, err)
			}
		}
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := s.conformance(stopped, f, false); !errors.Is(err, context.Canceled) {
			t.Fatal("cache hid an interrupted run")
		}
	}

	// A well-formed, hash-addressed receipt from a different known answer
	// must still fail the fixed controller expectations.
	poisoned := selection
	poisoned.RuntimeSHA = oracle.SHA([]byte("unqualified runtime"))
	bad, err := controlInputs(poisoned)
	if err != nil {
		t.Fatal(err)
	}
	bad.Negative.Certificate = bad.Positive.Certificate
	if _, err := s.record("CONFORMANT", "", bad); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conformance(ctx, poisoned, false); err == nil {
		t.Fatal("accepted a control receipt with the wrong negative certificate")
	}
}

func TestConformanceRejectsFaultyVerifier(t *testing.T) {
	f, real := conformanceFixture(t, `{"kind":"discrete","half_size":4,"bound":2}`)
	c, err := controlInputs(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.check(t.Context(), real); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*conformanceReceipt){
		func(c *conformanceReceipt) { c.Positive.Cases-- },
		func(c *conformanceReceipt) { c.Positive.Certificate = c.Negative.Certificate },
		func(c *conformanceReceipt) { c.Negative.Coverage = c.Positive.Coverage },
		func(c *conformanceReceipt) { c.Negative.Kind = "EXACT_BOUND" },
	} {
		changed := c
		mutate(&changed)
		if err := changed.check(t.Context(), real); err == nil {
			t.Fatal("accepted a wrong known answer")
		}
	}
	a := real
	a.verify = func(ctx context.Context, raw json.RawMessage, pin oracle.Pin, ev oracle.Evidence) error {
		if pin.StatementSHA256 == c.Positive.Statement && string(raw) == string(c.Negative.Input) {
			return context.DeadlineExceeded
		}
		return real.verify(ctx, raw, pin, ev)
	}
	if err := c.check(t.Context(), a); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("mistook an infrastructure timeout for a changed-spec rejection: %v", err)
	}
	a = real
	a.prove = func(ctx context.Context, raw, proposal json.RawMessage) (oracle.Evidence, error) {
		if proposal != nil {
			return oracle.Evidence{Kind: "PROVED"}, oracle.ErrCandidate
		}
		return real.prove(ctx, raw, proposal)
	}
	if err := c.check(t.Context(), a); err == nil {
		t.Fatal("ignored evidence minted on malformed input")
	}
	a = real
	a.attack = func(ctx context.Context, raw json.RawMessage) (oracle.Attack, error) {
		if ctx.Err() != nil {
			return oracle.Attack{Counterexample: []byte("{}")}, context.Canceled
		}
		return real.attack(ctx, raw)
	}
	if err := c.check(t.Context(), a); err == nil {
		t.Fatal("accepted a canceled search as a disproof")
	}
}
