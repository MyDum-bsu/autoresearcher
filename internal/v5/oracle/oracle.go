// Package oracle defines the data boundary between the controller and its
// deterministic oracles. Search may submit a payload, never a checker.
package oracle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
)

// ErrCandidate identifies a permanent rejection of the proposal itself.
// Environmental errors must not blacklist the proposal or imply refutation.
var ErrCandidate = errors.New("invalid candidate")

// ErrPinMismatch identifies a changed subject or environment after the
// verifier independently rebuilt a valid pin. A failed rebuild is distinct.
var ErrPinMismatch = errors.New("statement, type or environment changed")

type Pin struct {
	Statement         string `json:"statement"`
	StatementSHA256   string `json:"statement_sha256"`
	Type              string `json:"type"`
	EnvironmentSHA256 string `json:"environment_sha256"`
}

type Attack struct {
	Cases          int             `json:"cases"`
	CoverageSHA256 string          `json:"coverage_sha256"`
	Counterexample json.RawMessage `json:"counterexample,omitempty"`
}

type Evidence struct {
	Kind        string          `json:"kind"`
	Certificate json.RawMessage `json:"certificate"`
}

func SHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Decode accepts one bounded I-JSON value and a closed, case-sensitive schema.
// The controller never interprets a null as a missing or zero-valued field.
// Numeric claims use integers or reduced rational strings, never floats.
func Decode(data []byte, dst any) error {
	if len(data) > 8<<20 {
		return errors.New("JSON exceeds 8 MiB")
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if dec.StackDepth() > 48 || token.Kind() == 'n' {
			return errors.New("null or excessive nesting")
		}
		if token.Kind() == '0' && bytes.ContainsAny([]byte(token.String()), ".eE") {
			return errors.New("decimal or exponential number")
		}
	}
	return jsonv2.Unmarshal(data, dst, jsonv2.RejectUnknownMembers(true))
}
