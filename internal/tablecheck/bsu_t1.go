package tablecheck

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
)

// Keep the arguments immutable: intermediate values are shared by the phase
// slice, the paired noiseless experiment and the scalar anchors.
func plus(x, y *big.Rat) *big.Rat  { return new(big.Rat).Add(x, y) }
func minus(x, y *big.Rat) *big.Rat { return new(big.Rat).Sub(x, y) }
func times(x, y *big.Rat) *big.Rat { return new(big.Rat).Mul(x, y) }
func ratio(x, y *big.Rat) *big.Rat { return new(big.Rat).Quo(x, y) }
func negate(x *big.Rat) *big.Rat   { return new(big.Rat).Neg(x) }
func greater(x, y *big.Rat) *big.Rat {
	if x.Cmp(y) > 0 {
		return x
	}
	return y
}
func lesser(x, y *big.Rat) *big.Rat {
	if x.Cmp(y) < 0 {
		return x
	}
	return y
}

// Solve the fibre LP at every change of active endpoint. On each intervening
// chamber the three bounds on eta are affine, so their maximum occurs at an
// endpoint. The endpoint-only relaxation ignores the common observation.
func noisyADR(r, d, u *big.Rat) (k, vertex, opt, aff *big.Rat) {
	zero, one := new(big.Rat), big.NewRat(1, 1)
	vertex = greater(zero, minus(r, u))
	opt = zero
	for _, y := range []*big.Rat{negate(plus(r, d)), minus(d, r), minus(r, d), plus(r, d)} {
		lo, hi := greater(negate(r), minus(y, d)), lesser(r, plus(y, d))
		opt = greater(opt, ratio(minus(hi, lo), big.NewRat(2, 1)))
		opt = greater(opt, greater(minus(hi, u), minus(negate(lo), u)))
	}
	// Symmetry eliminates the intercept. Minimize the four-corner envelope
	// over its breakpoints and feasible endpoints, preferring zero on a tie.
	cap := ratio(u, plus(r, d))
	k, aff = zero, r
	for _, t := range []*big.Rat{negate(cap), lesser(one, cap), cap} {
		cost := zero
		for _, x := range []*big.Rat{negate(r), r} {
			for _, v := range []*big.Rat{negate(d), d} {
				residual := minus(x, times(t, plus(x, v)))
				cost = greater(cost, new(big.Rat).Abs(residual))
			}
		}
		if cost.Cmp(aff) < 0 {
			k, aff = t, cost
		}
	}
	return
}

func exactDecimal(q *big.Rat) string {
	n, exact := q.FloatPrec()
	if !exact {
		panic("nonterminating BSU grid value")
	} // fixed compiled grid only
	return q.FloatString(n)
}

func bsuTable(label string, headers ...string) Table {
	t := Table{Label: label, Skip: []string{}}
	for i, h := range headers {
		t.Headers = append(t.Headers, Header{i + 1, h})
	}
	return t
}

func bsuRow(t *Table, row ...*big.Rat) {
	key := exactDecimal(row[0])
	for j, value := range row {
		t.Cells = append(t.Cells, Cell{key, j + 1, exactDecimal(value), Rule{Mode: "exact_str"}})
	}
}

// BSUT1NoisyADR computes the 149 exact cells and nine scalar anchors without
// reading a manuscript, a supplied metrics file or any external code.
func BSUT1NoisyADR() Metrics {
	phase := bsuTable("tab:phase", `$U$`, `$\delta$`, `$k_\star$`, `$V_{\rm v}$`, `$V$`, `$A$`, `$A-V$`)
	jump := bsuTable("tab:transition", `$s$`, `$\rho$`, `$U$`, `$V$`, `$A$`, `$Q_0$`, `$Q$`)
	sep := bsuTable("tab:separation", `$\delta$`, `$V_{\rm v}$`, `$V$`, `$A$`, `$J(0)$`)
	m := Metrics{Version: "ar.metrics.v1", Producer: "bsu-t1-noisy-adr"}
	anchor := func(name string, v *big.Rat) {
		m.Scalars = append(m.Scalars, Scalar{name, "comment_tag", "@metric:" + name, exactDecimal(v), Rule{Mode: "exact_str"}})
	}
	one, three := big.NewRat(1, 1), big.NewRat(3, 1)
	var floor, exact *big.Rat
	phasePoint := func(u, d *big.Rat) {
		k, vertex, opt, aff := noisyADR(three, d, u)
		bsuRow(&phase, u, d, k, vertex, opt, aff, minus(aff, opt))
		if d.Cmp(one) == 0 {
			if floor == nil && opt.Cmp(d) == 0 {
				floor = u
			}
			if exact == nil && aff.Cmp(opt) == 0 {
				exact = u
			}
		}
	}
	for j := int64(1); j <= 9; j++ {
		phasePoint(big.NewRat(j, 2), one)
	}
	// Include both the noise-dominated boundary and its interior.
	phasePoint(big.NewRat(5, 1), three)
	phasePoint(big.NewRat(6, 1), big.NewRat(4, 1))
	anchor("phase.floor-cap", floor)
	anchor("phase.exact-cap", exact)
	for _, d := range []*big.Rat{big.NewRat(1, 8), big.NewRat(1, 5), big.NewRat(3, 4), one, big.NewRat(3, 2), big.NewRat(2, 1)} {
		_, vertex, opt, aff := noisyADR(three, d, three)
		bsuRow(&sep, d, vertex, opt, aff, three)
		if d.Cmp(one) == 0 {
			anchor("separation.vertex", vertex)
			anchor("separation.opt", opt)
			anchor("separation.affine", aff)
			anchor("separation.zero", three)
		}
	}
	var firstS, firstQ *big.Rat
	for _, den := range []int64{4, 10, 20, 100, 1000, 10000} {
		s := big.NewRat(1, den)
		r, u := minus(one, s), minus(one, plus(s, s))
		_, _, v, a := noisyADR(r, s, u)
		_, _, v0, a0 := noisyADR(r, new(big.Rat), u)
		q0, q := ratio(a0, v0), ratio(a, v)
		bsuRow(&jump, s, r, u, v, a, q0, q)
		switch den {
		case 4:
			firstS, firstQ = s, q
			anchor("transition.baseline", q0)
		case 10:
			// Extrapolate the linear ratio, never evaluate A/V at V=0.
			slope := ratio(minus(firstQ, q), minus(firstS, s))
			anchor("transition.limit", minus(firstQ, times(slope, firstS)))
		case 1000:
			anchor("transition.sample", q)
		}
	}
	m.Tables = []Table{phase, jump, sep}
	// Bind the computed tuples, not the hash of a historical Python script.
	raw, _ := json.Marshal(m)
	m.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return m
}
