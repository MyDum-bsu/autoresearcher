package v5

import (
	"errors"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

func TestPriorityTransitivity(t *testing.T) {
	t.Chdir("../..")
	for _, tc := range []struct {
		conclusion, target, verdict string
	}{
		{"[0,-5,5,0]", "5 * x2 ≤ 5 * x1", "SCOOPED"},
		{"[0,-5,5,1]", "5 * x2 + 1 ≤ 5 * x1", "UNKNOWN"},
		{"[0,5,-5,0]", "5 * x1 ≤ 5 * x2", "UNKNOWN"},
	} {
		p := problem{Oracle: "lean", Conditions: []byte(`{"declaration":"alternate","hypotheses":[[3,-3,0,0],[-2,0,2,0]],"conclusion":` + tc.conclusion + `,"witness":[0,0,0],"grid_max":1}`)}
		sig := "∀ (x0 x1 x2 : Nat), 3 * x0 ≤ 3 * x1 → 2 * x2 ≤ 2 * x0 → " + tc.target
		s := "theorem Candidate.alternate : " + sig
		pin := oracle.Pin{Type: sig, Statement: s, StatementSHA256: oracle.SHA([]byte(s))}
		result, err := screen(p, pin)
		if err != nil || result.Verdict != tc.verdict || result.Anchor.ID != "lean:transitive" {
			t.Fatalf("screen %s: %+v %v", s, result, err)
		}
		pin.Type = "True"
		if _, _, err := prior(p, pin); !errors.Is(err, oracle.ErrPinMismatch) {
			t.Fatalf("mismatched Lean type accepted: %v", err)
		}
	}
}
