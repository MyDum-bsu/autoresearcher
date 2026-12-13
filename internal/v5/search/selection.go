package search

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"math/bits"
	"slices"
	"strings"

	"autoresearcher/internal/v5/oracle"
)

// One-group selection, Goerigk–Henke–Wulf 2602.16465v1, physical pp. 2–5.
// The scoped question has one shared continuous relative budget. Second-stage
// purchases are binary and may observe the entire price vector.
const selectionType = "exists S subset items, |S|<=quota, forall real delta in [0,1]^items with sum(delta)<=gamma, exists T subset items\\S, |T|=quota-|S|, sum_S early + sum_T(nominal + deviation*delta)<=bound"

type selectionSpec struct {
	Kind  string `json:"kind"`
	Quota int    `json:"quota"`
	Gamma string `json:"gamma"`
	Bound string `json:"bound"`
	Items []struct {
		Early     string `json:"early"`
		Nominal   string `json:"nominal"`
		Deviation string `json:"deviation"`
	} `json:"items"`
}

type item struct{ early, nominal, deviation *big.Rat }

type selection struct {
	items        []item
	quota        int
	gamma, bound *big.Rat
}

func rational(s string, limit int) (*big.Rat, error) {
	// Filter the alphabet first. Rat.SetString also accepts exponents.
	if len(s) > 0 && len(s) <= limit && strings.Trim(s, "0123456789/") == "" {
		if r, ok := new(big.Rat).SetString(s); ok && r.RatString() == s {
			return r, nil
		}
	}
	return nil, errors.New("expected a bounded nonnegative integer or reduced rational string")
}

func (s selectionSpec) parse() (selection, error) {
	p := selection{quota: s.Quota}
	n := len(s.Items)
	if n > 16 || s.Quota < 1 || s.Quota > n || p.choiceCount(n) > 4096 {
		return p, errors.New("require 1 <= quota <= items <= 16 and at most 4096 early sets")
	}
	var err error
	if p.gamma, err = rational(s.Gamma, 128); err != nil {
		return p, err
	}
	if p.bound, err = rational(s.Bound, 128); err != nil {
		return p, err
	}
	for _, raw := range s.Items {
		var it item
		if it.early, err = rational(raw.Early, 128); err != nil {
			return p, err
		}
		if it.nominal, err = rational(raw.Nominal, 128); err != nil {
			return p, err
		}
		if it.deviation, err = rational(raw.Deviation, 128); err != nil {
			return p, err
		}
		p.items = append(p.items, it)
	}
	return p, nil
}

func (p selection) choiceCount(n int) int {
	count := 0
	for k := 0; k <= p.quota; k++ {
		count += int(new(big.Int).Binomial(int64(n), int64(k)).Int64())
	}
	return count
}

func integer(n int) *big.Rat        { return big.NewRat(int64(n), 1) }
func add(x, y *big.Rat) *big.Rat    { return new(big.Rat).Add(x, y) }
func sub(x, y *big.Rat) *big.Rat    { return new(big.Rat).Sub(x, y) }
func mul(x, y *big.Rat) *big.Rat    { return new(big.Rat).Mul(x, y) }
func divide(x, y *big.Rat) *big.Rat { return new(big.Rat).Quo(x, y) }

func encodeVector(values []*big.Rat) []string {
	strs := make([]string, len(values))
	for i, x := range values {
		strs[i] = x.RatString()
	}
	return strs
}

// For a fixed threshold x, both the attack and the upper-bound search are
// fractional knapsacks. Each segment has a piecewise affine capacity in x.
type segment struct {
	index              int
	price, base, width *big.Rat
	complement         bool
}

func (s segment) capacity(x *big.Rat) *big.Rat {
	amount := integer(1)
	if s.width.Sign() != 0 {
		if x.Cmp(s.base) <= 0 {
			amount = integer(0)
		} else if diff := sub(x, s.base); diff.Cmp(s.width) < 0 {
			amount = divide(diff, s.width)
		}
	}
	if s.complement {
		return sub(integer(1), amount)
	}
	return amount
}

// The greedy fill is affine between endpoints, except when a prefix crosses
// the capacity limit. Include those crossings by exact linear interpolation.
func knots(parts []segment, endpoints []*big.Rat, limit *big.Rat) []*big.Rat {
	cmp := (*big.Rat).Cmp
	slices.SortFunc(endpoints, cmp)
	grid := slices.CompactFunc(endpoints, func(a, b *big.Rat) bool { return a.Cmp(b) == 0 })
	points := slices.Clone(grid)
	for i, lo := range grid[:len(grid)-1] {
		hi := grid[i+1]
		left, right := integer(0), integer(0)
		for _, s := range parts {
			left.Add(left, s.capacity(lo))
			right.Add(right, s.capacity(hi))
			if left.Cmp(limit)*right.Cmp(limit) < 0 {
				f := divide(sub(limit, left), sub(right, left))
				points = append(points, add(lo, mul(sub(hi, lo), f)))
			}
		}
	}
	slices.SortFunc(points, cmp)
	return slices.CompactFunc(points, func(a, b *big.Rat) bool { return a.Cmp(b) == 0 })
}

// For q remaining purchases and prices v the sum of the q cheapest is
// max_x [q*x - sum_i (x-v_i)_+]. At a fixed x spend gamma by decreasing
// deviation up to each item's clamp((x-nominal)/deviation,0,1).
//
// To construct an upper bound instead, fill q units by increasing unit cost.
// Item i contributes y at cost c_i*y + (D_i*y-x)_+, with a shared gamma*x
// charge. Verification needs neither optimization identity (selection_check.go).
func (p selection) optimize(first int, attack bool) (*big.Rat, []string) {
	early := integer(0)
	q := integer(p.quota - bits.OnesCount(uint(first)))
	grid := []*big.Rat{integer(0)}
	var parts []segment
	for i, it := range p.items {
		c, d := it.nominal, it.deviation
		switch {
		case first&(1<<i) != 0:
			early.Add(early, it.early)
		case attack:
			grid = append(grid, c, add(c, d))
			if d.Sign() > 0 {
				parts = append(parts, segment{i, d, c, d, false})
			}
		default:
			grid = append(grid, d)
			parts = append(parts, segment{i, c, integer(0), d, false}, segment{i, add(c, d), integer(0), d, true})
		}
	}
	limit := q
	if attack {
		limit = p.gamma
	}
	slices.SortStableFunc(parts, func(a, b segment) int {
		if attack {
			return b.price.Cmp(a.price)
		}
		return a.price.Cmp(b.price)
	})
	var best *big.Rat
	var witness []*big.Rat
	for _, x := range knots(parts, grid, limit) {
		quantity := make([]*big.Rat, len(p.items))
		for i := range quantity {
			quantity[i] = integer(0)
		}
		value := new(big.Rat).Set(early)
		if attack {
			value.Add(value, mul(q, x))
			for i, it := range p.items {
				if first&(1<<i) == 0 && x.Cmp(it.nominal) > 0 {
					value.Sub(value, sub(x, it.nominal))
				}
			}
		} else {
			value.Add(value, mul(p.gamma, x))
		}
		left := new(big.Rat).Set(limit)
		for _, s := range parts {
			if left.Sign() == 0 {
				break
			}
			amount := s.capacity(x)
			if amount.Cmp(left) > 0 {
				amount = left
			}
			quantity[s.index].Add(quantity[s.index], amount)
			value.Add(value, mul(s.price, amount))
			left.Sub(left, amount)
		}
		if best == nil || attack && value.Cmp(best) > 0 || !attack && value.Cmp(best) < 0 {
			best, witness = value, quantity
		}
	}
	return best, encodeVector(witness)
}

type scenario struct {
	Early []int    `json:"early"`
	Delta []string `json:"delta"`
}

type plan struct {
	Early []int    `json:"early"`
	Mass  []string `json:"mass"`
	Upper string   `json:"upper"`
}

type selectionCertificate struct {
	Statement string     `json:"statement_sha256"`
	Lower     string     `json:"lower"`
	Attacks   []scenario `json:"attacks"`
	Plan      *plan      `json:"plan,omitempty"`
}

func (p selection) scan(ctx context.Context, statement string) (selectionCertificate, int, *big.Rat, error) {
	proof := selectionCertificate{Statement: statement}
	first, size := 0, 0
	var best *big.Rat
	for mask := 0; mask < 1<<len(p.items); mask++ {
		if bits.OnesCount(uint(mask)) > p.quota {
			continue
		}
		if err := ctx.Err(); err != nil {
			return proof, 0, nil, err
		}
		v, delta := p.optimize(mask, true)
		if best == nil || v.Cmp(best) < 0 {
			first, best = mask, v
		}
		for _, x := range delta {
			size += len(x)
		}
		if size > maxCertificate {
			return proof, 0, nil, errors.New("scenario budget exceeded")
		}
		proof.Attacks = append(proof.Attacks, scenario{indices(mask, 0), delta})
	}
	proof.Lower = best.RatString()
	return proof, first, best, ctx.Err()
}

func (p selection) attack(ctx context.Context, statement string) (oracle.Attack, error) {
	disproof, _, v, err := p.scan(ctx, statement)
	if err != nil {
		return oracle.Attack{}, err
	}
	b, err := certificate(disproof)
	if err != nil {
		return oracle.Attack{}, err
	}
	a := oracle.Attack{Cases: len(disproof.Attacks), CoverageSHA256: oracle.SHA(b)}
	if v.Cmp(p.bound) > 0 {
		a.Counterexample = b
	}
	return a, nil
}

func (p selection) prove(ctx context.Context, statement string, candidate json.RawMessage) (json.RawMessage, error) {
	proof, first, lower, err := p.scan(ctx, statement)
	if err != nil {
		return nil, err
	}
	if lower.Cmp(p.bound) > 0 {
		return nil, errors.New("selection threshold refuted")
	}
	if candidate != nil {
		var proposal struct {
			Early []int `json:"early"`
		}
		if err := oracle.Decode(candidate, &proposal); err != nil {
			return nil, err
		}
		first, err = subset(proposal.Early, 0, len(p.items))
		if err != nil || len(proposal.Early) > p.quota {
			return nil, errors.New("invalid first-stage purchase")
		}
	}
	upper, mass := p.optimize(first, false)
	if upper.Cmp(lower) != 0 {
		return nil, errors.New("first-stage purchase fails to close the gap")
	}
	proof.Plan = &plan{indices(first, 0), mass, upper.RatString()}
	return certificate(proof)
}
