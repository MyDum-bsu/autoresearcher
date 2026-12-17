package lean

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

// If x0+x1 items fit the quota x2 and x2 ≤ budget x3, then spending
// two units on each x0 item and one on each x1 item costs at most 2*x3.
var valid = json.RawMessage(`{"declaration":"purchase_budget","hypotheses":[[1,1,-1,0,0],[0,0,1,-1,0]],"conclusion":[2,1,0,-2,0],"witness":[2,1,4,5],"grid_max":5}`)
var falseBound = bytes.Replace(valid, []byte("0,-2,0]"), []byte("0,-1,0]"), 1)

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
