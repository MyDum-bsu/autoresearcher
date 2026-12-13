package lean

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestIntegerBoundReduction(t *testing.T) {
	for _, tc := range []struct {
		from, to row
		weaker   bool
	}{
		{row{2, -2, 1}, row{1, -1, 1}, true},
		{row{1, -1, 1}, row{2, -2, 1}, true},
		{row{4, -4, -3}, row{1, -1, 0}, true},
		{row{3, -3, -4}, row{1, -1, 0}, false},
		{row{-6, 4, 3}, row{-3, 2, 2}, true},
		{row{-6, 4, 3}, row{-3, 2, 3}, false},
		{row{2, -2, 1}, row{-2, 2, 1}, false},
		{row{2, -3, 3}, row{1, -1, 1}, false},
		{row{1e9, -1e9, 999999999}, row{1, -1, 1}, true},
		{row{-1e9, 1e9, -999999999}, row{-1, 1, -1}, true},
	} {
		before := slices.Clone(tc.from)
		got := tc.from.weakenedBy(tc.to)
		if got != tc.weaker || !slices.Equal(tc.from, before) {
			t.Errorf("bound comparison %v -> %v: %v", tc.from, tc.to, got)
		}
	}
	// Include zero coefficients, both signs and both directions of
	// nondivisible rounding. Compare with direct integer evaluations.
	for i := int64(-5); i <= 5; i++ {
		for j := int64(-5); j <= 5; j++ {
			if i == 0 && j == 0 {
				continue
			}
			for k := int64(-7); k <= 7; k++ {
				r := row{i, j, k}
				n := r.primitive()
				for x := range int64(6) {
					for y := range int64(6) {
						v := []int64{x, y}
						if (r.residual(v) > 0) != (n.residual(v) > 0) {
							t.Fatalf("row %v changed to %v at %v", r, n, v)
						}
					}
				}
			}
		}
	}
	copy := json.RawMessage(`{"declaration":"rounding","hypotheses":[[2,-2,1]],"conclusion":[1,-1,1],"witness":[0,1],"grid_max":2}`)
	if _, err := decode(copy); err == nil || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("integer-equivalent conclusion admitted: %v", err)
	}
}

func TestMonotoneAdmission(t *testing.T) {
	for _, tc := range []struct {
		name    string
		h, c    row
		witness []int64
		reject  bool
	}{
		{"double right side", row{1, -1, 0}, row{1, -2, 0}, []int64{0, 0}, true},
		{"add free variable", row{1, -1, 0, 0}, row{1, -1, -1, 0}, []int64{0, 0, 0}, true},
		{"fractional interval", row{2, -3, 0}, row{1, -2, 0}, []int64{0, 0}, true},
		{"half only", row{2, -2, 1, 0}, row{1, -1, 0, 0}, []int64{0, 0, 0}, true},
		{"constant upper bound", row{2, 1, -4}, row{1, 0, -2}, []int64{0, 0}, true},
		{"constant lower bound", row{-3, 1, 6}, row{-1, 0, 2}, []int64{2, 0}, true},
		{"opposite sign", row{1, -1, 0}, row{-1, 1, 0}, []int64{0, 0}, false},
		{"zero coefficient", row{1, -1, 0, 0}, row{1, -1, 1, 0}, []int64{0, 0, 0}, false},
		{"zero constant", row{1, -1, 0}, row{1, -2, 1}, []int64{0, 0}, false},
		{"empty interval", row{2, -3, 0}, row{1, -1, 0}, []int64{0, 0}, false},
		{"strict upper bound", row{2, 1, -4}, row{1, 0, -1}, []int64{0, 0}, false},
		{"strict lower bound", row{-3, 1, 6}, row{-1, 0, 3}, []int64{2, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := problem{"monotone", []row{tc.h}, tc.c, tc.witness, 4}
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Attack(t.Context(), raw)
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "relaxes a premise") || result.Counterexample != nil {
					t.Fatalf("expected a trivial-claim rejection before search: %+v, %v", result, err)
				}
				return
			}
			var bad counterexample
			if err != nil || json.Unmarshal(result.Counterexample, &bad) != nil ||
				len(bad.Assignment) != len(tc.witness) || tc.h.residual(bad.Assignment) > 0 || tc.c.residual(bad.Assignment) <= 0 {
				t.Fatalf("expected an actual violating assignment: %s, %v", result.Counterexample, err)
			}
		})
	}
}

func TestMonotoneBoundSoundness(t *testing.T) {
	// The cross-products differ by exactly one at the coefficient limit.
	// A floating-point comparison could incorrectly reject the reverse claim.
	const n = 1_000_000_000
	a, b := row{n - 1, 2 - n, 0}, row{n, 1 - n, 0}
	x := []int64{n - 1, n}
	if !a.weakenedBy(b) || b.weakenedBy(a) || b.residual(x) != 0 || a.residual(x) != 1 {
		t.Fatal("lost the one-unit separation at the rational boundary")
	}
	// Every rejection must be a valid implication in the original rows,
	// including rounded constants, zero entries, and a possible λ of zero.
	var rows []row
	for i := int64(-2); i <= 2; i++ {
		for j := int64(-2); j <= 2; j++ {
			if i != 0 || j != 0 {
				for k := int64(-2); k <= 2; k++ {
					rows = append(rows, row{i, j, k})
				}
			}
		}
	}
	for _, h := range rows {
		for _, c := range rows {
			if !h.weakenedBy(c) {
				continue
			}
			for i := range int64(5) {
				for j := range int64(5) {
					v := []int64{i, j}
					if h.residual(v) <= 0 && c.residual(v) > 0 {
						t.Fatalf("rejected false implication %v -> %v at %v", h, c, v)
					}
				}
			}
		}
	}
}

// Both implications require more than one premise, so neither should be
// rejected before the ablation and unboundedness controls run.
func TestIndependentPremiseControls(t *testing.T) {
	for _, tc := range []struct {
		name, spec, rejection string
		wantRay               bool
		wantAblation          []bool
	}{
		{
			"redundant purchase limit",
			`{"declaration":"limits","hypotheses":[[1,0,-1,0,0],[0,1,0,-1,0],[1,0,-1,0,0]],"conclusion":[2,1,-2,-1,0],"witness":[1,1,1,1],"grid_max":2}`,
			"missing Lean ablation for premise 0", true, []bool{false, true, false},
		},
		{
			"bounded square",
			`{"declaration":"finite","hypotheses":[[1,0,-1],[0,1,-1]],"conclusion":[1,1,-2],"witness":[1,1],"grid_max":2}`,
			"no unbounded feasible ray", false, []bool{true, true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := decode(json.RawMessage(tc.spec))
			if err != nil {
				t.Fatalf("premature rejection: %v", err)
			}
			attack, ex, err := p.scan(t.Context())
			if err != nil || attack.Counterexample != nil || (ex.Ray != nil) != tc.wantRay || len(ex.Ablations) != len(tc.wantAblation) {
				t.Fatalf("unexpected attack or controls: %+v, %+v, %v", attack, ex, err)
			}
			for i, want := range tc.wantAblation {
				if (ex.Ablations[i] != nil) != want {
					t.Fatalf("unexpected ablation for premise %d: %v", i, ex.Ablations[i])
				}
			}
			if _, err := p.modules("by omega", ex, nil); err == nil || !strings.Contains(err.Error(), tc.rejection) {
				t.Fatalf("expected %q before invoking Lean, got %v", tc.rejection, err)
			}
		})
	}
}

func TestTransitivityMappings(t *testing.T) {
	check := func(h1, h2, goal row, want bool) {
		t.Helper()
		p := problem{"renamed", []row{h1, h2}, goal, []int64{0, 0, 0}, 1}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		before := p.statement()
		got, err := MatchesTransitivity(raw, before)
		if err != nil || got != want || p.statement() != before {
			t.Fatalf("mapping of %s: %v, %v", raw, got, err)
		}
	}
	edge := func(i, j int, scale int64) row {
		a := make(row, 4)
		a[i], a[j] = scale, -scale
		return a
	}
	for i := range 3 {
		for j := range 3 {
			if i == j {
				continue
			}
			k := 3 - i - j
			left, right := edge(i, j, 1e9), edge(j, k, 3)
			check(left, right, edge(i, k, 19), true)
			check(right, left, edge(i, k, 19), true)
			check(left, right, edge(k, i, 1), false)
			check(left, edge(k, j, 3), edge(i, k, 1), false)
		}
	}
	left, right := edge(0, 1, 1), edge(1, 2, 1)
	check(left, right, row{2, 0, -1, 0}, false)
	check(left, right, row{1, 0, -1, 1}, false)
	check(left, right, row{1, 1, -1, 0}, false)
	check(row{1, -1, 0, -1}, right, edge(0, 2, 1), false)
}
