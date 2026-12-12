package search

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"math/big"
	"math/bits"
	"slices"

	"autoresearcher/internal/v5/oracle"
)

const overlapType = "n=half_size, exists A subset {1,...,2n}, |A|=n, B={1,...,2n}\\A, forall integer k, count((a,b) in A x B with a-b=k)<=bound"

type overlap struct {
	Kind  string `json:"kind"`
	N     int    `json:"half_size"`
	Bound *int   `json:"bound"`
}

type partition struct {
	A     []int `json:"a"`
	Lags  []int `json:"lag_counts"` // from 1-2n through 2n-1
	Upper int   `json:"upper"`
}

type overlapCertificate struct {
	Statement string     `json:"statement_sha256"`
	Cases     int        `json:"cases"`
	Coverage  string     `json:"coverage_sha256"`
	Lower     int        `json:"lower"`
	Plan      *partition `json:"plan,omitempty"`
}

// Record each balanced partition, not just the winner. The replay path
// below enumerates by a different method in the same increasing mask order.
func record(h hash.Hash, mask, peak int) {
	var row [5]byte
	binary.BigEndian.PutUint32(row[:4], uint32(mask))
	row[4] = byte(peak)
	h.Write(row[:])
}

// Index 0 in a mask denotes element 1. A right shift of A counts a-b>0.
func (d overlap) score(mask int, counts []int) int {
	b := (1<<(2*d.N) - 1) ^ mask
	center := 2*d.N - 1
	peak := 0
	for k := 1; k <= center; k++ {
		pos := bits.OnesCount(uint((mask >> k) & b))
		neg := bits.OnesCount(uint((b >> k) & mask))
		peak = max(peak, pos, neg)
		if counts != nil {
			counts[center+k], counts[center-k] = pos, neg
		}
	}
	return peak
}

func (d overlap) scan(ctx context.Context, statement string) (overlapCertificate, int, error) {
	proof := overlapCertificate{Statement: statement, Lower: d.N + 1}
	best := 0
	h := sha256.New()
	h.Write([]byte(statement))
	for mask := 0; mask < 1<<(2*d.N); mask++ {
		if bits.OnesCount(uint(mask)) != d.N {
			continue
		}
		if err := ctx.Err(); err != nil {
			return proof, 0, err
		}
		peak := d.score(mask, nil)
		record(h, mask, peak)
		proof.Cases++
		if peak < proof.Lower {
			proof.Lower, best = peak, mask
		}
	}
	proof.Coverage = hex.EncodeToString(h.Sum(nil))
	return proof, best, ctx.Err()
}

func (d overlap) attack(ctx context.Context, statement string) (oracle.Attack, error) {
	proof, _, err := d.scan(ctx, statement)
	if err != nil {
		return oracle.Attack{}, err
	}
	a := oracle.Attack{Cases: proof.Cases, CoverageSHA256: proof.Coverage}
	if proof.Lower > *d.Bound {
		a.Counterexample, err = certificate(proof)
	}
	return a, err
}

func (d overlap) prove(ctx context.Context, statement string, candidate json.RawMessage) (json.RawMessage, error) {
	proof, best, err := d.scan(ctx, statement)
	if err != nil {
		return nil, err
	}
	if proof.Lower > *d.Bound {
		return nil, errors.New("overlap threshold refuted")
	}
	if candidate != nil {
		var proposal struct {
			A []int `json:"a"`
		}
		if err := oracle.Decode(candidate, &proposal); err != nil {
			return nil, err
		}
		best, err = subset(proposal.A, 1, 2*d.N)
		if err != nil || len(proposal.A) != d.N {
			return nil, errors.New("invalid partition")
		}
	}
	counts := make([]int, 4*d.N-1)
	peak := d.score(best, counts)
	if peak != proof.Lower {
		return nil, errors.New("partition fails to close the gap")
	}
	proof.Plan = &partition{indices(best, 1), counts, peak}
	return certificate(proof)
}

// Verify by direct pair differences and equal-weight bit patterns. No
// approximation, one-sided lag restriction or symmetry reduction is used.
func (d overlap) verify(ctx context.Context, statement string, ev oracle.Evidence) error {
	var proof overlapCertificate
	if err := oracle.Decode(ev.Certificate, &proof); err != nil {
		return err
	}
	if statement != proof.Statement || proof.Cases != int(new(big.Int).Binomial(int64(2*d.N), int64(d.N)).Int64()) {
		return errors.New("wrong overlap subject or incomplete coverage")
	}
	winning := 0
	if ev.Kind == exact {
		if proof.Plan == nil || len(proof.Plan.A) != d.N || proof.Plan.Upper != proof.Lower || proof.Lower > *d.Bound {
			return errors.New("missing or inconsistent overlap bound")
		}
		var err error
		winning, err = subset(proof.Plan.A, 1, 2*d.N)
		if err != nil {
			return err
		}
	} else if proof.Plan != nil || proof.Lower <= *d.Bound {
		return errors.New("no strict overlap violation")
	}
	h := sha256.New()
	h.Write([]byte(statement))
	checked, best := 0, d.N+1
	counts := make([]int, 4*d.N-1)
	for mask := (1 << d.N) - 1; mask < 1<<(2*d.N); {
		if err := ctx.Err(); err != nil {
			return err
		}
		clear(counts)
		for a := 1; a <= 2*d.N; a++ {
			if mask&(1<<(a-1)) == 0 {
				continue
			}
			for b := 1; b <= 2*d.N; b++ {
				if mask&(1<<(b-1)) == 0 {
					counts[2*d.N-1+a-b]++
				}
			}
		}
		peak := slices.Max(counts)
		if mask == winning && (peak != proof.Plan.Upper || !slices.Equal(counts, proof.Plan.Lags)) {
			return errors.New("incorrect signed overlap counts")
		}
		best = min(best, peak)
		record(h, mask, peak)
		checked++
		// Gosper's next integer with the same number of set bits.
		u := mask & -mask
		v := mask + u
		mask = v | (((v ^ mask) >> 2) / u)
	}
	if checked != proof.Cases || best != proof.Lower || hex.EncodeToString(h.Sum(nil)) != proof.Coverage {
		return errors.New("overlap replay mismatch")
	}
	return ctx.Err()
}
