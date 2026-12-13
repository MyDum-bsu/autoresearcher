package lean

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

// If x0+x1 items fit the quota x2 and x2 ≤ budget x3, then spending
// two units on each x0 item and one on each x1 item costs at most 2*x3.
var valid = json.RawMessage(`{"declaration":"purchase_budget","hypotheses":[[1,1,-1,0,0],[0,0,1,-1,0]],"conclusion":[2,1,0,-2,0],"witness":[2,1,4,5],"grid_max":5}`)
var falseBound = bytes.Replace(valid, []byte("0,-2,0]"), []byte("0,-1,0]"), 1)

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

func TestRejectUntrustedBody(t *testing.T) {
	for _, raw := range []string{
		"null", "{}", `{"body":"by omega","type":"True"}`, `{"body":"by omega","body":"by omega"}`,
		`{"body":"theorem purchase_budget : True := by trivial"}`, `{"body":"by sorry"}`,
		`{"body":"by admit"}`, `{"body":"axiom bad : False"}`, `{"body":"by native_decide"}`,
		`{"body":"by omega\n#eval 0"}`, `{"body":"by omega\nrun_cmd do IO.println 1"}`,
	} {
		if _, err := Prove(t.Context(), valid, []byte(raw)); !errors.Is(err, oracle.ErrCandidate) {
			t.Errorf("expected proposal rejection for %s, got %v", raw, err)
		}
	}
}

func TestRejectVacuityAndTriviality(t *testing.T) {
	for old, replacement := range map[string]string{
		"purchase_budget": "bad;run_cmd",
		"2,1,4,5":         "2,1,1,5",    // invalid premise witness
		"2,1,0,-2,0":      "1,1,-1,0,0", // copied hypothesis
		"1,1,-1,0,0":      "1000000001,0,0,0,-1",
		"0,0,1,-1,0":      "0,0,0,0,0",
		`"grid_max":5`:    `"grid_max":1000`,
	} {
		mutated := bytes.Replace(valid, []byte(old), []byte(replacement), 1)
		if _, err := decode(mutated); err == nil {
			t.Errorf("accepted %s", mutated)
		}
	}
	unused := []byte(`{"declaration":"unused","hypotheses":[[1,-1,0,0]],"conclusion":[1,-2,0,0],"witness":[1,2,0],"grid_max":3}`)
	if _, err := decode(unused); err == nil || !strings.Contains(err.Error(), "unused Lean variable") {
		t.Fatalf("expected unused variable rejection, got %v", err)
	}
	for _, bad := range []string{
		`{"declaration":"dup","hypotheses":[[1,-1,0],[1,-1,0]],"conclusion":[3,-4,0],"witness":[0,0],"grid_max":3}`,
		`{"declaration":"fixed","hypotheses":[[1,1,-1]],"conclusion":[2,1,-2],"witness":[0,0],"grid_max":3}`,
	} {
		if _, err := Prove(t.Context(), []byte(bad), nil); err == nil {
			t.Fatalf("redundant or finite statement accepted: %s", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Prove(ctx, valid, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestUntrustedToolchain(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ELAN_HOME", root)
	dir := filepath.Join(root, "toolchains", release)
	for _, path := range []string{"bin/lean", "bin/leanchecker", "lib/lean/Init.olean"} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("unauthorized"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Pin(t.Context(), valid); err == nil || !strings.Contains(err.Error(), "untrusted Lean") {
		t.Fatalf("fake toolchain was not rejected before execution: %v", err)
	}
}
