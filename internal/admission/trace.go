package admission

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"autoresearcher/internal/novelty"
)

var ErrCanned = errors.New("CANNED_OR_MISSING_FALSIFY_CHECK")

// Keep integer tokens as written until checked with big.Int. In particular,
// decoding through interface{} or JCS float canonicalization loses bits above 2^53.
type samplePoint struct {
	ID          jsontext.Value `json:"id"`
	LHSNum      jsontext.Value `json:"lhs_num"`
	LHSDen      jsontext.Value `json:"lhs_den"`
	RHSNum      jsontext.Value `json:"rhs_num"`
	RHSDen      jsontext.Value `json:"rhs_den"`
	ResidualNum jsontext.Value `json:"residual_num"`
	ResidualDen jsontext.Value `json:"residual_den"`
}

type trace struct {
	ChallengeNonce       string           `json:"challenge_nonce"`
	Survived             bool             `json:"survived"`
	CounterexamplesFound int              `json:"counterexamples_found"`
	ExactArithmetic      *bool            `json:"exact_arithmetic,omitzero"`
	CheckedPoints        *int             `json:"checked_points,omitzero"`
	SamplePoints         []samplePoint    `json:"sample_points,omitzero"`
	Witnesses            []jsontext.Value `json:"witnesses,omitzero"`
}

var decimal = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)

// Python may serialize large integers as decimal strings. Neither form permits
// a fraction, exponent, decimal point, implicit zero or floating-point coercion.
func scalar(raw jsontext.Value) string {
	if raw.Kind() == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	} else if decimal.Match(raw) {
		return string(raw)
	}
	return ""
}

func integer(raw jsontext.Value) *big.Int {
	s := scalar(raw)
	if len(s) > 4096 || !decimal.MatchString(s) {
		return nil
	}
	n, _ := new(big.Int).SetString(s, 10)
	return n
}

func rational(num, den jsontext.Value) *big.Rat {
	n, d := integer(num), integer(den)
	if n == nil || d == nil || d.Sign() == 0 {
		return nil
	}
	return new(big.Rat).SetFrac(n, d)
}

func (p samplePoint) checkedPair() string {
	lhs := rational(p.LHSNum, p.LHSDen)
	rhs := rational(p.RHSNum, p.RHSDen)
	residual := rational(p.ResidualNum, p.ResidualDen)
	if lhs == nil || rhs == nil || residual == nil || new(big.Rat).Sub(lhs, rhs).Cmp(residual) != 0 {
		return ""
	}
	return lhs.RatString() + ":" + rhs.RatString()
}

func (t trace) grid() ([]string, error) {
	if len(t.SamplePoints) < minPoints || t.CheckedPoints != nil && *t.CheckedPoints != len(t.SamplePoints) {
		return nil, ErrCanned
	}
	seen := map[string]bool{}
	pairs := make([]string, 0, len(t.SamplePoints))
	for _, p := range t.SamplePoints {
		id := strings.TrimSpace(scalar(p.ID))
		pair := p.checkedPair()
		if id == "" || seen[id] || pair == "" {
			return nil, ErrCanned
		}
		seen[id] = true
		pairs = append(pairs, pair)
	}
	// Renaming or reordering points, or rescaling fractions, is not a probe.
	slices.Sort(pairs)
	pairs = slices.Compact(pairs)
	if len(pairs) < minPoints {
		return nil, ErrCanned
	}
	return pairs, nil
}

type verification struct {
	stdout jsontext.Value
	points jsontext.Value
	grid   []string
	count  int
}

func verifyTrace(data []byte, wantNonce string) (verification, error) {
	var t trace
	if novelty.Decode(data, &t) != nil || t.ChallengeNonce != wantNonce || !t.Survived || t.CounterexamplesFound != 0 ||
		t.ExactArithmetic == nil || !*t.ExactArithmetic || len(t.Witnesses) != 0 {
		return verification{}, ErrCanned
	}
	grid, err := t.grid()
	if err != nil {
		return verification{}, err
	}
	points, err := json.Marshal(t.SamplePoints)
	out := verification{jsontext.Value(data).Clone(), points, grid, len(t.SamplePoints)}
	order := jsontext.ReorderRawObjects(true)
	if err != nil || out.points.Format(order) != nil || out.stdout.Format(order) != nil {
		return verification{}, ErrCanned
	}
	return out, nil
}

func emptyWitness(w jsontext.Value) bool {
	if w.Compact() != nil {
		return true
	}
	switch w.Kind() {
	case '"':
		return strings.TrimSpace(scalar(w)) == ""
	case 'n':
		return true
	case '{', '[':
		return len(w) == 2
	}
	return false
}

func refuted(data []byte, wantNonce string) bool {
	var t trace
	if novelty.Decode(data, &t) != nil || t.ChallengeNonce != wantNonce || t.Survived {
		return false
	}
	if t.ExactArithmetic != nil && !*t.ExactArithmetic {
		return false
	}
	return len(t.Witnesses) > 0 && t.CounterexamplesFound >= len(t.Witnesses) && !slices.ContainsFunc(t.Witnesses, emptyWitness)
}
