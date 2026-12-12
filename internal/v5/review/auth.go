package review

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"

	"autoresearcher/internal/v5/oracle"
)

const domain = "autoresearcher/v5/review/v1\x00"

// Every wire field is mandatory, including false flags and zero scores.
// Reordering members for comparison preserves exact integers. Signatures
// always cover raw bytes.
func decode(raw []byte, out any) error {
	if err := oracle.Decode(raw, out); err != nil {
		return err
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return err
	}
	a, b := jsontext.Value(raw).Clone(), jsontext.Value(encoded)
	sortKeys := jsontext.ReorderRawObjects(true)
	if a.Format(sortKeys) != nil || b.Format(sortKeys) != nil || !bytes.Equal(a, b) {
		return errors.New("missing required field or noncanonical encoding")
	}
	return nil
}

// Inspect a signed object without giving malformed content any authority.
// Keep repeated fields separately so an invalid report cannot hide a veto.
// Every binding field must occur exactly once, and only strict decode of the
// complete payload can qualify a receipt for a positive decision.
type signedFields map[string][]json.RawMessage

func fieldsOf(raw []byte) signedFields {
	d := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true))
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil
	}
	fields := make(signedFields)
	for d.PeekKind() != '}' {
		key, err := d.ReadToken()
		if err != nil || key.Kind() != '"' {
			return nil
		}
		name := key.String()
		value, err := d.ReadValue()
		if err != nil {
			return nil
		}
		fields[name] = append(fields[name], json.RawMessage(value.Clone()))
	}
	if _, err := d.ReadToken(); err != nil {
		return nil
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return nil
	}
	return fields
}

func (fields signedFields) binding() (Binding, error) {
	var b Binding
	scope := make(map[string]json.RawMessage)
	for _, key := range []string{"schema_version", "subject", "manuscript_sha256", "parent_sha256", "issued_at", "expires_at"} {
		if len(fields[key]) != 1 {
			return b, errors.New("missing or ambiguous binding")
		}
		scope[key] = fields[key][0]
	}
	raw, err := json.Marshal(scope)
	if err != nil {
		return b, err
	}
	err = decode(raw, &b)
	return b, err
}

func (fields signedFields) veto() bool {
	for _, body := range fields["report"] {
		report := fieldsOf(body)
		for _, raw := range report["verdict"] {
			var verdict string
			if decode(raw, &verdict) == nil && (verdict == "REJECT" || verdict == "ABSTAIN") {
				return true
			}
		}
		for _, attack := range report["attack"] {
			for _, raw := range fieldsOf(attack)["disposition"] {
				var disposition string
				if decode(raw, &disposition) == nil && (disposition == "BLOCKING" || disposition == "COUNTEREXAMPLE") {
					return true
				}
			}
		}
	}
	return false
}

// This projection can only add conflicts. A malformed entry must not erase
// a recognizable family from the ancestry inherited by a revised problem.
func (fields signedFields) contributors() []string {
	var names []string
	for _, raw := range fields["authors"] {
		var list []json.RawMessage
		if jsonv2.Unmarshal(raw, &list, jsontext.AllowDuplicateNames(true)) != nil {
			continue
		}
		for _, item := range list {
			var name string
			if jsonv2.Unmarshal(item, &name) == nil && authors([]string{name}) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// Reject invalid points and small-order keys at enrollment. For Ed25519,
// x² = 121666(y² - 1)/(121666 - 121665y²) mod p. Points of order dividing
// eight have x=0, y=0 or y(2P)=0 (x²+y²=0). Only public data is used here.
// Equal y also catches a second enrollment of the negated public key.
func keyID(key []byte) (string, error) {
	if len(key) != ed25519.PublicKeySize {
		return "", errors.New("expected Ed25519 public key")
	}
	le := slices.Clone(key)
	le[31] &= 127
	slices.Reverse(le)
	y := new(big.Int).SetBytes(le)
	one := big.NewInt(1)
	p := new(big.Int).Sub(new(big.Int).Lsh(one, 255), big.NewInt(19))
	y2 := new(big.Int).Mul(y, y)
	den := new(big.Int).Mul(big.NewInt(121665), y2)
	den.Sub(big.NewInt(121666), den)
	if y.Sign() == 0 || y.Cmp(p) >= 0 || den.ModInverse(den, p) == nil {
		return "", errors.New("invalid Ed25519 public key")
	}
	x2 := new(big.Int).Sub(y2, one)
	x2.Mul(x2, big.NewInt(121666)).Mul(x2, den).Mod(x2, p)
	if big.Jacobi(x2, p) != 1 || y2.Add(y2, x2).Mod(y2, p).Sign() == 0 {
		return "", errors.New("invalid or weak Ed25519 public key")
	}
	return string(le), nil
}

func keys(raw json.RawMessage) (map[string]ed25519.PublicKey, error) {
	var p Policy
	if err := decode(raw, &p); err != nil {
		return nil, fmt.Errorf("review policy: %w", err)
	}
	if p.SchemaVersion != 1 {
		return nil, errors.New("unknown review policy version")
	}
	keys := map[string]ed25519.PublicKey{
		"l1": p.L1, "google": p.Google, "openai": p.OpenAI, "anthropic": p.Anthropic, "defense": p.Owner,
	}
	used := make(map[string]bool)
	for _, key := range keys {
		id, err := keyID(key)
		if err != nil {
			return nil, err
		}
		if used[id] {
			return nil, errors.New("review policy requires independent keys")
		}
		used[id] = true
	}
	keys["attestation"] = p.Owner
	return keys, nil
}

func ValidatePolicy(policy json.RawMessage) error {
	_, err := keys(policy)
	return err
}

// A manifest is in fixed role order, independent of critic delivery order.
// Each digest commits to both the signed message and its fixed-size signature.
type manifest map[string]string

func (m manifest) hash() string {
	var b strings.Builder
	b.WriteString(domain + "manifest\x00")
	for _, role := range []string{"l1", "google", "openai", "anthropic", "defense", "attestation"} {
		b.WriteString(m[role])
	}
	return oracle.SHA([]byte(b.String()))
}

func (m manifest) verify(raw json.RawMessage, keys map[string]ed25519.PublicKey) (Receipt, error) {
	var r Receipt
	if err := decode(raw, &r); err != nil {
		return r, err
	}
	if keys[r.Role] == nil || m[r.Role] != "" {
		return r, errors.New("unknown or repeated review role")
	}
	message := append([]byte(domain+r.Role+"\x00"), r.Payload...)
	if !ed25519.Verify(keys[r.Role], message, r.Signature) {
		return r, errors.New("invalid review signature")
	}
	m[r.Role] = oracle.SHA(append(message, r.Signature...))
	return r, nil
}
