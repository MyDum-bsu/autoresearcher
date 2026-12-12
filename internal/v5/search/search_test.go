package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"autoresearcher/internal/v5/oracle"
)

// H2, W=1. Three ordinary denominators (2,2,2), flags (2,1,1), one anchor.
const tiny = `{"kind":"opr14","quota":3,"gamma":"1","bound":"44","items":[
{"early":"17","nominal":"14","deviation":"24"},
{"early":"17","nominal":"16","deviation":"24"},
{"early":"17","nominal":"16","deviation":"24"},
{"early":"17","nominal":"0","deviation":"12"}]}`

const four = `{"kind":"discrete","half_size":4,"bound":2}`

func exercise(t *testing.T, raw string, cases int, wantKind string) oracle.Evidence {
	t.Helper()
	ctx, spec := t.Context(), json.RawMessage(raw)
	pin, err := Pin(ctx, spec)
	if err != nil || pin.StatementSHA256 != oracle.SHA([]byte(pin.Statement)) || len(pin.EnvironmentSHA256) != 64 {
		t.Fatalf("invalid pin %+v: %v", pin, err)
	}
	a, err := Attack(ctx, spec)
	if err != nil || a.Cases != cases || len(a.CoverageSHA256) != 64 {
		t.Fatalf("unexpected attack %+v: %v", a, err)
	}
	b, err := Attack(ctx, spec)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("attack not replayable: %v", err)
	}
	ev := oracle.Evidence{Kind: refuted, Certificate: a.Counterexample}
	if a.Counterexample == nil {
		ev, err = Prove(ctx, spec, nil)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := Prove(ctx, spec, nil)
		if err != nil || !reflect.DeepEqual(ev, replay) {
			t.Fatalf("proof not replayable: %v", err)
		}
	} else if _, err := Prove(ctx, spec, nil); err == nil {
		t.Fatal("synthesized proof despite a counterexample")
	}
	if err := Verify(ctx, spec, pin, ev); err != nil || ev.Kind != wantKind {
		t.Fatalf("unexpected evidence %s %s: %v", ev.Kind, ev.Certificate, err)
	}
	pin.Type += " altered"
	if Verify(ctx, spec, pin, ev) == nil {
		t.Fatal("accepted altered pin")
	}
	return ev
}

func TestSelection(t *testing.T) {
	all := strings.Replace(tiny, `"quota":3`, `"quota":4`, 1)
	for _, tt := range []struct {
		name, raw   string
		cases       int
		kind, lower string
	}{
		{"H2 boundary", tiny, 15, exact, "44"},
		{"strict gap", strings.Replace(tiny, `"44"`, `"43"`, 1), 15, refuted, "44"},
		// All four are required. Buy the ordinary items early, defer the
		// anchor (3*17 + 12). Deferring any ordinary item costs at least 46+24.
		{"wrong quota", all, 16, refuted, "63"},
		{"quota four boundary", strings.Replace(all, `"44"`, `"63"`, 1), 16, exact, "63"},
		{"zero budget", strings.Replace(tiny, `"gamma":"1"`, `"gamma":"0"`, 1), 15, exact, "30"},
		{"fractional budget", strings.Replace(tiny, `"gamma":"1"`, `"gamma":"1/3"`, 1), 15, exact, "36"},
		{"extra budget", strings.Replace(tiny, `"gamma":"1"`, `"gamma":"3/2"`, 1), 15, refuted, "46"},
		{"relative budget", `{"kind":"opr14","quota":1,"gamma":"1/3","bound":"2/5","items":[{"early":"1","nominal":"0","deviation":"3"},{"early":"1","nominal":"0","deviation":"2"}]}`, 3, exact, "2/5"},
		{"large cost", `{"kind":"opr14","quota":1,"gamma":"1","bound":"32722231302706729297","items":[{"early":"32722231302706729297","nominal":"32722231302706729296","deviation":"2"}]}`, 2, exact, "32722231302706729297"},
		{"zero deviation", `{"kind":"opr14","quota":1,"gamma":"2","bound":"0","items":[{"early":"1","nominal":"0","deviation":"0"}]}`, 2, exact, "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ev := exercise(t, tt.raw, tt.cases, tt.kind)
			var proof selectionCertificate
			if err := oracle.Decode(ev.Certificate, &proof); err != nil || proof.Lower != tt.lower {
				t.Fatalf("want lower=%s, got %s: %v", tt.lower, ev.Certificate, err)
			}
			if tt.name == "relative budget" && (!reflect.DeepEqual(proof.Attacks[0].Delta, []string{"2/15", "1/5"}) ||
				!reflect.DeepEqual(proof.Plan.Mass, []string{"2/5", "3/5"})) {
				t.Fatalf("missing interior optimum: %s", ev.Certificate)
			}
		})
	}
}

// Third path for H2. Check the original quantifiers by explicit binary
// completions, without calling either the order-statistic or knot code.
func TestEveryH2Completion(t *testing.T) {
	ev := exercise(t, strings.Replace(tiny, `"44"`, `"43"`, 1), 15, refuted)
	var proof selectionCertificate
	if err := oracle.Decode(ev.Certificate, &proof); err != nil {
		t.Fatal(err)
	}
	const n = 4
	minimum := integer(1000)
	checked := 0
	for mask, a := range proof.Attacks {
		spent := integer(0)
		prices := make([]*big.Rat, n)
		for i, s := range a.Delta {
			if slices.Contains(a.Early, i) != (mask&(1<<i) != 0) {
				t.Fatalf("missing early set %d", mask)
			}
			d, ok := new(big.Rat).SetString(s)
			if !ok || d.Sign() < 0 || d.Cmp(integer(1)) > 0 {
				t.Fatalf("infeasible delta %q", s)
			}
			spent.Add(spent, d)
			prices[i] = add(integer([]int{14, 16, 16, 0}[i]), mul(d, integer([]int{24, 24, 24, 12}[i])))
		}
		if spent.Cmp(integer(1)) > 0 {
			t.Fatalf("budget overrun %s", spent)
		}
		for late := 0; late < 1<<n; late++ {
			if late&mask != 0 || bits.OnesCount(uint(late|mask)) != 3 {
				continue
			}
			checked++
			total := integer(17 * len(a.Early))
			for i, price := range prices {
				if late&(1<<i) != 0 {
					total.Add(total, price)
				}
			}
			if total.Cmp(minimum) < 0 {
				minimum = total
			}
		}
	}
	if checked != 32 || minimum.RatString() != "44" {
		t.Fatalf("completions=%d minimum=%s", checked, minimum)
	}
}

func TestOverlap(t *testing.T) {
	ev := exercise(t, four, 70, exact)
	var proof overlapCertificate
	if err := oracle.Decode(ev.Certificate, &proof); err != nil || proof.Lower != 2 ||
		!reflect.DeepEqual(proof.Plan.A, []int{2, 3, 4, 6}) ||
		!reflect.DeepEqual(proof.Plan.Lags, []int{0, 1, 2, 2, 2, 2, 2, 0, 2, 1, 1, 0, 1, 0, 0}) {
		t.Fatalf("n=4: %s, %v", ev.Certificate, err)
	}
	exercise(t, strings.Replace(four, `"bound":2`, `"bound":1`, 1), 70, refuted)
	exercise(t, `{"kind":"discrete","half_size":10,"bound":8}`, 184756, exact)
}

func TestUntrustedProposals(t *testing.T) {
	for _, tt := range []struct {
		spec, proposal string
		valid          bool
	}{
		{tiny, `{"early":[1]}`, true},
		{tiny, `{"early":[2]}`, true},
		{tiny, `{"early":[0]}`, false},
		{tiny, `{"early":[1,1]}`, false},
		{tiny, `{"early":[1],"score":0}`, false},
		{tiny, `{"early":[1],"lower":"44"}`, false},
		{tiny, `{"early":[1],"delta":[0,0,0,0]}`, false},
		{tiny, `{"early":[1],"early":[2]}`, false},
		{tiny, `{"early":[3,2]}`, false},
		{tiny, `{"early":[0,1,2,3]}`, false},
		{tiny, `{"early":[-1]}`, false},
		{tiny, `{}`, false},
		{four, `{"a":[2,3,4,6]}`, true},
		{four, `{"a":[2,3,4,6],"lower":2}`, false},
		{four, `{"a":[2,3,4,6],"score":2}`, false},
		{four, `{}`, false},
		{four, `{"a":[1,2,3,4]}`, false},
		{four, `{"a":[0,2,4,5]}`, false},
		{four, `{"a":[1,2,3,9]}`, false},
		{four, `{"a":[1,2,2,5]}`, false},
		{four, `{"a":[1,2,3]}`, false},
	} {
		spec := json.RawMessage(tt.spec)
		ev, err := Prove(t.Context(), spec, json.RawMessage(tt.proposal))
		if (err == nil) != tt.valid {
			t.Errorf("proposal %s: got %v, want accepted=%v", tt.proposal, err, tt.valid)
		}
		if err == nil {
			pin, err := Pin(t.Context(), spec)
			if err != nil || Verify(t.Context(), spec, pin, ev) != nil {
				t.Errorf("failed to verify %s", tt.proposal)
			}
		}
	}
}

func TestWrongEvidence(t *testing.T) {
	for _, raw := range []string{tiny, four} {
		spec, ctx := json.RawMessage(raw), t.Context()
		pin, err := Pin(ctx, spec)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := Prove(ctx, spec, nil)
		if err != nil {
			t.Fatal(err)
		}
		reject := func(kind string, b json.RawMessage) {
			t.Helper()
			if Verify(ctx, spec, pin, oracle.Evidence{Kind: kind, Certificate: b}) == nil {
				t.Errorf("accepted %s %s", kind, b)
			}
		}
		reject("PROVED", ev.Certificate)
		reject(refuted, ev.Certificate)
		reject(exact, json.RawMessage(`{"lower":"0","upper":"0"}`))
		if raw == tiny {
			for _, poison := range []func(*selectionCertificate){
				func(c *selectionCertificate) { c.Attacks = c.Attacks[1:] },
				func(c *selectionCertificate) { c.Attacks[1] = c.Attacks[0] },
				func(c *selectionCertificate) { c.Attacks[0].Delta[2] = "2" },
				func(c *selectionCertificate) { c.Attacks[0].Delta = []string{"1", "1", "0", "0"} },
				func(c *selectionCertificate) { c.Plan.Mass = []string{"0", "1", "1", "0"} },
				func(c *selectionCertificate) { c.Plan.Mass = []string{"0", "0", "1", "1"} },
				func(c *selectionCertificate) { c.Plan.Mass[2] = "0/1" },
				func(c *selectionCertificate) { c.Plan.Upper = "43" },
				func(c *selectionCertificate) { c.Lower = "43" },
				func(c *selectionCertificate) { c.Statement = strings.Repeat("0", 64) },
			} {
				var c selectionCertificate
				if err := oracle.Decode(ev.Certificate, &c); err != nil {
					t.Fatal(err)
				}
				poison(&c)
				b, err := certificate(c)
				if err != nil {
					t.Fatal(err)
				}
				reject(exact, b)
			}
		} else {
			for _, poison := range []func(*overlapCertificate){
				func(c *overlapCertificate) { c.Lower-- },
				func(c *overlapCertificate) { c.Plan.Lags[0]++ },
				func(c *overlapCertificate) { c.Plan.Lags[14]++ },
				func(c *overlapCertificate) { slices.Reverse(c.Plan.Lags) },
				func(c *overlapCertificate) { c.Cases-- },
				func(c *overlapCertificate) { c.Coverage = strings.Repeat("0", 64) },
				func(c *overlapCertificate) { c.Plan.A = []int{1, 2, 3, 4} },
			} {
				var c overlapCertificate
				if err := oracle.Decode(ev.Certificate, &c); err != nil {
					t.Fatal(err)
				}
				poison(&c)
				b, err := certificate(c)
				if err != nil {
					t.Fatal(err)
				}
				reject(exact, b)
			}
		}
	}
}

func TestInvalidSpec(t *testing.T) {
	specs := []string{`{}`, `null`, `{"kind":"missing"}`, `{"kind":"discrete","half_size":3}`, `{"kind":"discrete","half_size":11,"bound":3}`,
		strings.Replace(tiny, `"quota":3`, `"quota":5`, 1), strings.Replace(tiny, `"quota":3`, `"quota":0`, 1),
		strings.Replace(tiny, `"quota":3`, `"quota":3,"quota":3`, 1), strings.Replace(tiny, `"bound":"44"`, `"bound":44`, 1),
		strings.Replace(tiny, `"early":"17"`, `"Early":"17"`, 1), strings.Replace(tiny, `"early":"17"`, `"early":"17","late":"2"`, 1)}
	for _, key := range []string{`"kind":"opr14",`, `"quota":3,`, `"gamma":"1",`, `"bound":"44",`, `"early":"17",`, `"nominal":"14",`, `,"deviation":"24"`} {
		specs = append(specs, strings.Replace(tiny, key, "", 1))
	}
	for _, s := range []string{"", "1/0", "0/1", "2/2", "-1", "+1", "1.0", "1e1000000", "02", "0xAF", strings.Repeat("9", 129)} {
		specs = append(specs, strings.Replace(tiny, `"44"`, `"`+s+`"`, 1))
	}
	for _, s := range specs {
		if _, err := Pin(t.Context(), json.RawMessage(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, raw := range []string{tiny, four} {
		spec := json.RawMessage(raw)
		if _, err := Attack(ctx, spec); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := Prove(ctx, spec, nil); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := Verify(ctx, spec, oracle.Pin{}, oracle.Evidence{}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

// Confirm that the two independent constructions always yield a closed
// interval on a deterministic grid, including ties, degenerate and slack budgets.
func TestSelectionWitnessGrid(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261212, 14))
	for iter := 0; iter < 72; iter++ {
		n := 1 + rng.IntN(6)
		q := 1 + rng.IntN(n)
		var items []string
		for i := 0; i < n; i++ {
			items = append(items, fmt.Sprintf(`{"early":"%d","nominal":"%d","deviation":"%d"}`, rng.IntN(17), rng.IntN(12), rng.IntN(10)))
		}
		gamma := []string{"0", "1/3", "1", "3/2", "4/7", "7"}[iter%6]
		spec := json.RawMessage(fmt.Sprintf(`{"kind":"opr14","quota":%d,"gamma":"%s","bound":"100","items":[%s]}`, q, gamma, strings.Join(items, ",")))
		pin, err := Pin(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := Prove(t.Context(), spec, nil)
		if err != nil {
			t.Fatalf("spec %s: %v", spec, err)
		}
		if err := Verify(t.Context(), spec, pin, ev); err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		wrong := bytes.Replace(spec, []byte(`"100"`), []byte(`"101"`), 1)
		other, err := Pin(t.Context(), wrong)
		if err != nil || Verify(t.Context(), wrong, other, ev) == nil {
			t.Fatal("stale certificate accepted")
		}
	}
}
