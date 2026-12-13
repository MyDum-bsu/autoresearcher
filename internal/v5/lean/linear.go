// Package lean checks implications between affine inequalities on naturals.
// Only the verifier ever constructs Lean source. There is no user-supplied
// source, imports, elaborator, tool invocation, or axiom policy.
package lean

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"autoresearcher/internal/v5/oracle"
)

// A row [a0,...,an-1,k] denotes a·x+k ≤ 0. Negative terms move to the
// right in Lean so that Nat subtraction never changes the problem.
type row []int64

type problem struct {
	Declaration string  `json:"declaration"`
	Hypotheses  []row   `json:"hypotheses"`
	Conclusion  row     `json:"conclusion"`
	Witness     []int64 `json:"witness"`
	GridMax     int64   `json:"grid_max"`
}

var name = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,63}$`)

func decode(data json.RawMessage) (problem, error) {
	var p problem
	if len(data) > 16<<10 || oracle.Decode(data, &p) != nil || !name.MatchString(p.Declaration) {
		return p, errors.New("invalid Lean problem or declaration")
	}
	n := len(p.Witness)
	if n < 1 || n > 8 || len(p.Hypotheses) < 1 || len(p.Hypotheses) > 16 ||
		p.GridMax < 1 || p.GridMax > 1000 {
		return p, errors.New("unsupported Lean dimensions or grid")
	}
	size := int64(1)
	for _, value := range p.Witness {
		size *= p.GridMax + 1
		if size > 1_000_000 || value < 0 || value > p.GridMax {
			return p, errors.New("Lean grid too large or witness outside grid")
		}
	}
	var used uint16
	for _, r := range append(slices.Clone(p.Hypotheses), p.Conclusion) {
		if len(r) != n+1 {
			return p, errors.New("Lean row dimension mismatch")
		}
		var variables uint16
		for i, a := range r {
			if a < -1e9 || a > 1e9 {
				return p, errors.New("Lean coefficient exceeds exact arithmetic bound")
			}
			if i < n && a != 0 {
				variables |= 1 << i
			}
		}
		if slices.Max(r) <= 0 || variables == 0 {
			return p, errors.New("constant or tautological Lean inequality")
		}
		used |= variables
	}
	if bits.OnesCount16(used) != n {
		return p, errors.New("unused Lean variable")
	}
	for _, h := range p.Hypotheses {
		if h.residual(p.Witness) > 0 {
			return p, errors.New("Lean witness violates a premise")
		}
		if h.weakenedBy(p.Conclusion) {
			return p, errors.New("Lean conclusion merely repeats or relaxes a premise")
		}
	}
	return p, nil
}

// Only for comparing bounds. A validated nonconstant row has a positive
// coefficient gcd g. Since (a/g)·x is integral, the equivalent constant is
// ceil(k/g), including when k < 0. Keep the original row for the Lean type.
func (r row) primitive() row {
	last := len(r) - 1
	var g int64
	for _, a := range r[:last] {
		if a < 0 {
			a = -a
		}
		for a != 0 {
			g, a = a, g%a
		}
	}
	out := make(row, len(r))
	for i, a := range r {
		out[i] = a / g
	}
	if r[last]%g > 0 {
		out[last]++
	}
	return out
}

func (r row) weakenedBy(c row) bool {
	a, b := r.primitive(), c.primitive()
	// If b ≤ λa componentwise for λ ≥ 0, then b·(x,1) ≤ λa·(x,1)
	// for every natural assignment. Positive entries of a impose lower
	// bounds on λ. The least admissible λ must satisfy every upper bound
	// from negative entries and b[i] ≤ 0 wherever a[i] is zero.
	num, den := int64(0), int64(1)
	for i, v := range a {
		if v > 0 && b[i]*den > num*v {
			num, den = b[i], v
		}
	}
	// The validated coefficient limit bounds each exact product by 10^18.
	for i, v := range a {
		if b[i]*den > num*v {
			return false
		}
	}
	return true
}

// MatchesTransitivity recognizes only the two-step chain on three distinct
// variables. A positive scale on each comparison and permutations of the
// variables or hypotheses preserve the implication. This priority check
// never rewrites the statement used by the prover or the signature audit.
func MatchesTransitivity(spec json.RawMessage, pin oracle.Pin) (bool, error) {
	p, err := decode(spec)
	if err != nil {
		return false, err
	}
	if got := p.statement(); got.Statement != pin.Statement || got.Type != pin.Type || got.StatementSHA256 != pin.StatementSHA256 {
		return false, oracle.ErrPinMismatch
	}
	if len(p.Witness) != 3 || len(p.Hypotheses) != 2 {
		return false, nil
	}
	type edge struct{ from, to int }
	var comparisons [3]edge
	for i, r := range []row{p.Hypotheses[0], p.Hypotheses[1], p.Conclusion} {
		if r[3] != 0 {
			return false, nil
		}
		a := r.primitive()
		x, y := slices.Index(a, int64(1)), slices.Index(a, int64(-1))
		if x < 0 || y < 0 || a[0]+a[1]+a[2] != 0 {
			return false, nil
		}
		comparisons[i] = edge{x, y}
	}
	first, second, target := comparisons[0], comparisons[1], comparisons[2]
	if first.from != target.from {
		first, second = second, first
	}
	return first.from == target.from && first.to == second.from && second.to == target.to, nil
}

// Exact on the entire accepted grid: |a·x+k| ≤ 8*1000*10^9 + 10^9.
func (r row) residual(x []int64) int64 {
	v := r[len(x)]
	for i, value := range x {
		v += r[i] * value
	}
	return v
}

func (r row) lean(vars []string) string {
	var left, right []string
	for i, a := range r {
		if a == 0 {
			continue
		}
		side := &left
		if a < 0 {
			a, side = -a, &right
		}
		s := strconv.FormatInt(a, 10)
		if i < len(vars) {
			if a == 1 {
				s = vars[i]
			} else {
				s += " * " + vars[i]
			}
		}
		*side = append(*side, s)
	}
	sum := func(ts []string) string {
		if len(ts) == 0 {
			return "0"
		}
		return strings.Join(ts, " + ")
	}
	return sum(left) + " ≤ " + sum(right)
}

func (p problem) statement() oracle.Pin {
	vars := make([]string, len(p.Witness))
	for i := range vars {
		vars[i] = "x" + strconv.Itoa(i)
	}
	var clauses []string
	for _, h := range p.Hypotheses {
		clauses = append(clauses, h.lean(vars))
	}
	clauses = append(clauses, p.Conclusion.lean(vars))
	sig := "∀ (" + strings.Join(vars, " ") + " : Nat), " + strings.Join(clauses, " → ")
	s := "theorem Candidate." + p.Declaration + " : " + sig
	return oracle.Pin{Statement: s, StatementSHA256: oracle.SHA([]byte(s)), Type: sig}
}

type counterexample struct {
	StatementSHA256 string  `json:"statement_sha256"`
	CoverageSHA256  string  `json:"coverage_sha256"`
	Assignment      []int64 `json:"assignment"`
	Violation       int64   `json:"violation"`
}

type controls struct {
	Ray       []int64   `json:"feasible_ray"`
	Ablations [][]int64 `json:"ablation_witnesses"`
}

// Scan every point in lexicographic order. For a false implication retain
// the violating point of least total mass, breaking ties lexicographically.
// For a survivor require independent drop-one counterexamples and a ray on
// which some variable in the conclusion grows without bound.
func (p problem) scan(ctx context.Context) (oracle.Attack, controls, error) {
	var result oracle.Attack
	ex := controls{Ablations: make([][]int64, len(p.Hypotheses))}
	var bad counterexample
	var best int64
	hasher := sha256.New()
	canonical, _ := json.Marshal(p)
	hasher.Write(canonical)
	x := make([]int64, len(p.Witness))
	var entry [10]byte
	for {
		if err := ctx.Err(); err != nil {
			return result, ex, err
		}
		var mask uint16
		ray := ex.Ray == nil
		for i, h := range p.Hypotheses {
			r := h.residual(x)
			if r > 0 {
				mask |= 1 << i
			}
			ray = ray && r <= h[len(x)] // a·x ≤ 0
		}
		if ray {
			for i, v := range x {
				if v != 0 && p.Conclusion[i] != 0 {
					ex.Ray = slices.Clone(x)
					break
				}
			}
		}
		violation := p.Conclusion.residual(x)
		if violation > 0 {
			switch bits.OnesCount16(mask) {
			case 0:
				var mass int64
				for _, v := range x {
					mass += v
				}
				if bad.Assignment == nil || mass < best {
					bad = counterexample{Assignment: slices.Clone(x), Violation: violation}
					best = mass
				}
			case 1:
				i := bits.TrailingZeros16(mask)
				if ex.Ablations[i] == nil {
					ex.Ablations[i] = slices.Clone(x)
				}
			}
		}
		binary.BigEndian.PutUint16(entry[:2], mask)
		binary.BigEndian.PutUint64(entry[2:], uint64(violation))
		hasher.Write(entry[:])
		result.Cases++
		i := len(x) - 1
		for i >= 0 && x[i] == p.GridMax {
			x[i] = 0
			i--
		}
		if i < 0 {
			break
		}
		x[i]++
	}
	result.CoverageSHA256 = fmt.Sprintf("%x", hasher.Sum(nil))
	if bad.Assignment != nil {
		bad.StatementSHA256 = p.statement().StatementSHA256
		bad.CoverageSHA256 = result.CoverageSHA256
		result.Counterexample, _ = json.Marshal(bad)
	}
	return result, ex, nil
}

// Attack yields either exact finite coverage or a concrete disproof to be
// checked in the original proposition by Verify. A survivor is never a proof.
func Attack(ctx context.Context, spec json.RawMessage) (oracle.Attack, error) {
	p, err := decode(spec)
	if err != nil {
		return oracle.Attack{}, err
	}
	result, _, err := p.scan(ctx)
	return result, err
}
