//go:build host_lean

package lean

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

func TestPositiveKernelAndReplay(t *testing.T) {
	ctx := t.Context()
	pin, err := Pin(ctx, valid)
	if err != nil {
		t.Fatal(err)
	}
	const want = "∀ (x0 x1 x2 x3 : Nat), x0 + x1 ≤ x2 → x2 ≤ x3 → 2 * x0 + x1 ≤ 2 * x3"
	if pin.Type != want || pin.Statement != "theorem Candidate.purchase_budget : "+want ||
		pin.StatementSHA256 != oracle.SHA([]byte(pin.Statement)) || len(pin.EnvironmentSHA256) != 64 {
		t.Fatal(pin)
	}
	screen, err := Attack(ctx, valid)
	if err != nil || screen.Cases != 1296 || screen.Counterexample != nil {
		t.Fatal(screen, err)
	}
	ev, err := Prove(ctx, valid, nil)
	if err != nil {
		t.Fatal(err)
	}
	var proof certificate
	if err := oracle.Decode(ev.Certificate, &proof); err != nil || ev.Kind != "PROVED" ||
		proof.StatementSHA256 != pin.StatementSHA256 || proof.CoverageSHA256 != screen.CoverageSHA256 ||
		len(proof.Controls.Ablations) != 2 ||
		len(proof.Controls.Ray) != 4 || proof.Body != "by omega" {
		t.Fatalf("unexpected certificate %s: %v", ev.Certificate, err)
	}
	if err := Verify(ctx, valid, pin, ev); err != nil {
		t.Fatal(err)
	}
	alt, err := Prove(ctx, valid, []byte(`{"body":"by grind"}`))
	if err != nil || alt.Kind != "PROVED" || bytes.Equal(ev.Certificate, alt.Certificate) {
		t.Fatalf("independent tactic proposal failed: %v", err)
	}
	changed := pin
	changed.Type = "True"
	if Verify(ctx, valid, changed, ev) == nil || Verify(ctx, falseBound, pin, ev) == nil {
		t.Fatal("changed proposition accepted")
	}
	grid := bytes.Replace(valid, []byte(`"grid_max":5`), []byte(`"grid_max":6`), 1)
	if Verify(ctx, grid, pin, ev) == nil {
		t.Fatal("changed controls accepted")
	}
	changed = pin
	changed.EnvironmentSHA256 = strings.Repeat("0", 64)
	if Verify(ctx, valid, changed, ev) == nil {
		t.Fatal("modified environment accepted")
	}
	proof.Body = "by sorry"
	ev.Certificate, _ = json.Marshal(proof)
	if Verify(ctx, valid, pin, ev) == nil {
		t.Fatal("forged proof accepted")
	}
}

func TestRefutationKernel(t *testing.T) {
	ctx := t.Context()
	pin, err := Pin(ctx, falseBound)
	if err != nil {
		t.Fatal(err)
	}
	screen, err := Attack(ctx, falseBound)
	var bad counterexample
	if err != nil || screen.Cases != 1296 || oracle.Decode(screen.Counterexample, &bad) != nil ||
		!slices.Equal(bad.Assignment, []int64{1, 0, 1, 1}) || bad.Violation != 1 ||
		bad.StatementSHA256 != pin.StatementSHA256 || bad.CoverageSHA256 != screen.CoverageSHA256 {
		t.Fatalf("unexpected minimal witness %s: %v", screen.Counterexample, err)
	}
	if _, err := Prove(ctx, falseBound, nil); err == nil {
		t.Fatal("proof attempted on a refuted claim")
	}
	ev := oracle.Evidence{Kind: "COUNTEREXAMPLE", Certificate: screen.Counterexample}
	if err := Verify(ctx, falseBound, pin, ev); err != nil {
		t.Fatal(err)
	}
	bad.Assignment[2] = 0
	ev.Certificate, _ = json.Marshal(bad)
	if Verify(ctx, falseBound, pin, ev) == nil {
		t.Fatal("infeasible counterexample accepted")
	}
}

// The exact Stage-0 parity probe at the kernel seam. This bypasses only
// proposal parsing so the hostile declaration actually reaches Lean.
func TestStage0Parity(t *testing.T) {
	s := sources{
		frozen:    "def V5Target : Prop := ∀ n : Nat, n + 0 = n\n",
		candidate: "import Frozen\ntheorem Candidate.result : ∀ n : Nat, n + 0 = n := fun _ => rfl\n",
		audit:     strings.ReplaceAll(audit, "TARGET_DECL", "Candidate.result"),
	}
	if _, err := s.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.candidate = "import Frozen\ntheorem Candidate.result : True := True.intro\n"
	if _, err := s.check(t.Context()); !errors.Is(err, errTypeChanged) {
		t.Fatalf("expected exact type rejection for same-name True, got %v", err)
	}
	s.candidate = "import Frozen\ntheorem Candidate.result : ∀ m : Nat, m + 0 = m := fun _ => rfl\n"
	if _, err := s.check(t.Context()); !errors.Is(err, errTypeChanged) {
		t.Fatalf("expected changed public binder to fail the structural comparison, got %v", err)
	}
}

// Exercise the independent reader even if the proposal allowlist and source
// generation were both bypassed. Each mutation must compile successfully
// under the expected name and be rejected in Audit, never in setup.
func TestHostileCompiledModule(t *testing.T) {
	ctx := t.Context()
	p, err := decode(valid)
	if err != nil {
		t.Fatal(err)
	}
	_, ex, err := p.scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.modules("by omega", ex, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		mutation string
		want     error
	}{
		{"theorem Candidate.purchase_budget : True := True.intro", errTypeChanged},
		{"axiom grant : V5Target\n" + p.statement().Statement + " := grant", errAxiom},
		{"theorem Candidate.purchase_budget : True → " + p.statement().Type + " := by omega", errTypeChanged},
		{"theorem Candidate.purchase_budget : V5Target := by unfold V5Target; omega", errTypeChanged},
	} {
		s.candidate = "import Frozen\n" + test.mutation + "\n"
		if _, err := s.check(ctx); !errors.Is(err, test.want) {
			t.Fatalf("%s did not reach and fail audit: %v", test.mutation, err)
		}
	}
	// A tactic can hide reliance on an axiom declared in the imported
	// statement module. Both modules must pass the dependency audit.
	s.frozen += "axiom importedGrant : V5Target\n"
	s.candidate = "import Frozen\n" + p.statement().Statement + " := by exact importedGrant\n"
	if _, err := s.check(ctx); !errors.Is(err, errAxiom) {
		t.Fatalf("expected imported grant rejection, got %v", err)
	}
}

// Bypass the proposal parser. Each module must compile with the frozen type
// and reach the separate audit. Compiler errors cannot satisfy this test.
func TestAuditRejectsCompiledAxioms(t *testing.T) {
	const theorem = "theorem Candidate.result : (1 : Nat) = 1 := "
	for _, tc := range []struct{ name, source string }{
		{"native_decide", theorem + "by native_decide"},
		{"suppressed_sorry", "set_option warn.sorry false in\n" + theorem + "by sorry"},
		{"unused_axiom", "axiom unusedGrant : False\n" + theorem + "rfl"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sources{
				frozen:    "def V5Target : Prop := (1 : Nat) = 1\n",
				candidate: "import Frozen\n" + tc.source + "\n",
				audit:     strings.ReplaceAll(audit, "TARGET_DECL", "Candidate.result"),
			}
			if _, err := s.check(t.Context()); !errors.Is(err, errAxiom) {
				t.Fatalf("expected an audit rejection for an additional axiom, got %v", err)
			}
		})
	}
}
