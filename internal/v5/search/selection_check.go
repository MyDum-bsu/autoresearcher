package search

import (
	"context"
	"errors"
	"math/big"
	"slices"

	"autoresearcher/internal/v5/oracle"
)

// Check a vector against the original unit box. Interpolation can introduce
// denominators much larger than those of the instance coefficients.
func unitVector(raw []string, n int) ([]*big.Rat, *big.Rat, error) {
	if len(raw) != n {
		return nil, nil, errors.New("wrong selection vector dimension")
	}
	values, sum := make([]*big.Rat, n), integer(0)
	for i, s := range raw {
		v, err := rational(s, 8192)
		if err != nil || v.Cmp(integer(1)) > 0 {
			return nil, nil, errors.New("invalid unit-interval rational")
		}
		values[i] = v
		sum.Add(sum, v)
	}
	return values, sum, nil
}

// Verify an actual attack for every first-stage choice, including the empty
// set. Strictly increasing masks and a binomial count imply full coverage.
// Each attack only needs to be feasible. Its cheapest binary completion is
// evaluated directly, independently of the optimizer's threshold formulas.
func (p selection) checkAttacks(ctx context.Context, attacks []scenario) (*big.Rat, error) {
	n := len(p.items)
	if len(attacks) != p.choiceCount(n) {
		return nil, errors.New("incomplete first-stage coverage")
	}
	var lower *big.Rat
	prev := -1
	for _, a := range attacks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		first, err := subset(a.Early, 0, n)
		if err != nil || first <= prev || len(a.Early) > p.quota {
			return nil, errors.New("invalid first-stage coverage")
		}
		prev = first
		delta, spent, err := unitVector(a.Delta, n)
		if err != nil || spent.Cmp(p.gamma) > 0 {
			return nil, errors.New("infeasible selection attack")
		}
		total := integer(0)
		var prices []*big.Rat
		for i, it := range p.items {
			if first&(1<<i) != 0 {
				total.Add(total, it.early)
			} else {
				prices = append(prices, add(it.nominal, mul(it.deviation, delta[i])))
			}
		}
		slices.SortFunc(prices, (*big.Rat).Cmp)
		for _, price := range prices[:p.quota-len(a.Early)] {
			total.Add(total, price)
		}
		if lower == nil || total.Cmp(lower) < 0 {
			lower = total
		}
	}
	return lower, nil
}

// For any observed prices, selecting the q cheapest remaining items costs
// at most a fractional vector of mass q. The worst cost of that vector is
// its nominal cost plus the largest gamma exposures (fractional last slot).
// Thus a valid plan witnesses a robust upper bound for *binary* recourse.
func (p selection) checkPlan(w plan) (*big.Rat, error) {
	first, err := subset(w.Early, 0, len(p.items))
	if err != nil || len(w.Early) > p.quota {
		return nil, errors.New("infeasible early purchase")
	}
	y, sum, err := unitVector(w.Mass, len(p.items))
	if err != nil || sum.Cmp(integer(p.quota-len(w.Early))) != 0 {
		return nil, errors.New("infeasible residual mass")
	}
	total := integer(0)
	var exposures []*big.Rat
	for i, it := range p.items {
		if first&(1<<i) != 0 {
			if y[i].Sign() != 0 {
				return nil, errors.New("duplicate purchase")
			}
			total.Add(total, it.early)
		} else {
			total.Add(total, mul(it.nominal, y[i]))
			exposures = append(exposures, mul(it.deviation, y[i]))
		}
	}
	slices.SortFunc(exposures, func(a, b *big.Rat) int { return b.Cmp(a) })
	left := new(big.Rat).Set(p.gamma)
	for _, x := range exposures {
		if left.Cmp(integer(1)) < 0 {
			total.Add(total, mul(left, x))
			break
		}
		total.Add(total, x)
		left.Sub(left, integer(1))
	}
	return total, nil
}

func (p selection) verify(ctx context.Context, statement string, ev oracle.Evidence) error {
	var proof selectionCertificate
	if err := oracle.Decode(ev.Certificate, &proof); err != nil {
		return err
	}
	if proof.Statement != statement {
		return errors.New("wrong selection subject")
	}
	lower, err := p.checkAttacks(ctx, proof.Attacks)
	if err != nil {
		return err
	}
	if lower.RatString() != proof.Lower {
		return errors.New("selection lower bound mismatch")
	}
	if ev.Kind == refuted {
		if proof.Plan != nil || lower.Cmp(p.bound) <= 0 {
			return errors.New("no strict selection violation")
		}
		return ctx.Err()
	}
	if proof.Plan == nil {
		return errors.New("missing robust plan")
	}
	upper, err := p.checkPlan(*proof.Plan)
	if err != nil {
		return err
	}
	if upper.RatString() != proof.Plan.Upper || upper.Cmp(lower) != 0 || upper.Cmp(p.bound) > 0 {
		return errors.New("selection bound is not exact or exceeds the threshold")
	}
	return ctx.Err()
}
