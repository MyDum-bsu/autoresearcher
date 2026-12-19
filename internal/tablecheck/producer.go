// Package tablecheck compares a bounded LaTeX grammar to independent metrics.
package tablecheck

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
)

type Metrics struct {
	Version  string   `json:"schema_version"`
	Producer string   `json:"producer"`
	Digest   string   `json:"producer_sha256"`
	Tables   []Table  `json:"tables"`
	Scalars  []Scalar `json:"scalars"`
}
type Table struct {
	Label   string   `json:"label"`
	Headers []Header `json:"header_checks"`
	Skip    []string `json:"skip_row_keys"`
	Cells   []Cell   `json:"cells"`
}
type Header struct {
	Col      int    `json:"col"`
	Contains string `json:"contains"`
}
type Rule struct {
	Mode string `json:"mode"`
	Abs  string `json:"abs_tol,omitempty"`
	Rel  string `json:"rel_tol,omitempty"`
}
type Cell struct {
	Row      string `json:"row_key"`
	Col      int    `json:"col"`
	Expected string `json:"expected"`
	Rule
}
type Scalar struct {
	Name   string `json:"name"`
	Type   string `json:"anchor_type"`
	Anchor string `json:"anchor"`
	Value  string `json:"value"`
	Rule
}

// The registry is closed: no runtime registration and no drafter parameters.
func builtin(name string) func() Metrics {
	switch name {
	case "star-convex":
		return StarConvex
	case "bsu-t1-noisy-adr":
		return BSUT1NoisyADR
	}
	return nil
}

func IsBuiltinProducer(name string) bool { return builtin(name) != nil }

// BuiltinMetrics always returns a fresh computation, not a mutable cache.
func BuiltinMetrics(name string) (Metrics, bool) {
	if f := builtin(name); f != nil {
		return f(), true
	}
	return Metrics{}, false
}

func f(i int) *big.Float             { return new(big.Float).SetPrec(256).SetInt64(int64(i)) }
func add(a, b *big.Float) *big.Float { return f(0).Add(a, b) }
func sub(a, b *big.Float) *big.Float { return f(0).Sub(a, b) }
func mul(a, b *big.Float) *big.Float { return f(0).Mul(a, b) }
func div(a, b *big.Float) *big.Float { return f(0).Quo(a, b) }
func sqrt(a *big.Float) *big.Float   { return f(0).Sqrt(a) }
func pow(x *big.Float, n int) *big.Float {
	y := f(1)
	for ; n > 0; n >>= 1 {
		if n&1 != 0 {
			y = mul(y, x)
		}
		x = mul(x, x)
	}
	return y
}

// Float64 only seeds Newton iteration. The fixed, positive radicands here
// are in [1,16]; each step doubles the number of correct digits near the root.
func root(x *big.Float, n int) *big.Float {
	seed, _ := x.Float64()
	y := f(0).SetFloat64(math.Pow(seed, 1/float64(n)))
	for range 7 {
		y = div(add(mul(f(n-1), y), div(x, pow(y, n-1))), f(n))
	}
	return y
}
func recA(num, den, n int) *big.Float {
	kappa := div(f(num), f(den))
	// Factor x-kappa out of the two powers. W=(1-s)*(4/x)^(4/(4-kappa)).
	w := func(i int) *big.Float {
		if i == n {
			return f(0)
		}
		s := div(f(i), f(n))
		x := sub(f(4), mul(sub(f(4), kappa), s))
		return mul(sub(f(1), s), pow(root(div(f(4), x), 4*den-num), 4*den))
	}
	a, prev := f(0), f(1)
	for i := 1; i <= n; i++ {
		next := w(i)
		a = add(add(a, next), sqrt(mul(mul(kappa, sub(prev, next)), a)))
		prev = next
	}
	return a
}
func a3(n int) *big.Float {
	a := f(1)
	for i := 1; i < n; i++ {
		d := sub(a, f(1))
		h := div(sub(sqrt(add(mul(d, d), mul(f(8), a))), d), f(2))
		a = add(a, h)
	}
	return mul(f(2), a)
}
func StarConvex() Metrics {
	t := Table{Label: "tab:pep", Headers: []Header{{1, "$N$"}, {3, "Thm A1"}, {4, "Thm A2"}, {6, "Thm A3"}, {8, "Thm A4"}}, Skip: []string{"Slope"}}
	for _, n := range []int{1, 2, 3, 5, 7, 10, 15, 20, 40, 60} {
		a4 := f(2 * n)
		if n > 6 {
			a4 = add(f(12), mul(div(f(7), f(2)), recA(1, 4, n-6)))
		}
		for j, v := range []*big.Float{mul(f(2), recA(1, 1, n)), mul(f(2), recA(3, 2, n)), a3(n), a4} {
			r, _ := v.Rat(nil)
			// Binary floats are dyadic; this many places is exact, not a print rounding.
			t.Cells = append(t.Cells, Cell{strconv.Itoa(n), t.Headers[j+1].Col, r.FloatString(r.Denom().BitLen() - 1), Rule{Mode: "abs", Abs: "0.005"}})
		}
	}
	raw, _ := json.Marshal(t)
	return Metrics{"ar.metrics.v1", "star-convex", fmt.Sprintf("%x", sha256.Sum256(raw)), []Table{t}, []Scalar{}}
}
