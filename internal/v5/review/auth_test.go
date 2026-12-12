package review

import (
	"bytes"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestKeyEnrollment(t *testing.T) {
	raw := fixture(t).policy
	var policy Policy
	if err := decode(raw, &policy); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePolicy(raw); err != nil {
		t.Fatal(err)
	}
	invalid := func(data []byte) {
		t.Helper()
		if ValidatePolicy(data) == nil {
			t.Fatal("invalid policy accepted")
		}
	}
	invalid(bytes.Replace(raw, []byte(`"schema_version":1`), []byte(`"schema_version":2`), 1))
	invalid(bytes.Replace(raw, []byte(`"l1"`), []byte(`"L1"`), 1))
	invalid(bytes.Replace(raw, []byte(`"owner"`), []byte(`"owner":true,"owner"`), 1))
	invalid(bytes.Replace(raw, []byte(`"owner"`), []byte(`"unknown":true,"owner"`), 1))
	invalid(bytes.Replace(raw, []byte(`"google":"`), []byte(`"google":"\n`), 1))
	policy.Owner = policy.Google
	invalid(encode(t, policy))
	policy.Owner = slices.Clone(policy.Google)
	policy.Owner[31] ^= 128 // negating x does not produce an independent key
	invalid(encode(t, policy))
	policy.Owner = policy.Owner[:31]
	invalid(encode(t, policy))
	// Both x signs of the low-order points. The two order-eight y values
	// solve 121665 y^4 - 243332 y² + 121666 = 0 over the base field.
	for _, encoded := range []string{
		strings.Repeat("00", 32), "01" + strings.Repeat("00", 31),
		"ec" + strings.Repeat("ff", 30) + "7f",
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
		"ed" + strings.Repeat("ff", 30) + "7f", // y=p is noncanonical
		"02" + strings.Repeat("00", 31),        // no point with y=2
	} {
		var err error
		policy.Owner, err = hex.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		invalid(encode(t, policy))
		policy.Owner[31] |= 128
		invalid(encode(t, policy))
	}
}

func TestMissingZeroValue(t *testing.T) {
	r := fixture(t).reports[0]
	r.Novelty = 0
	raw := encode(t, r)
	var parsed Report
	if err := decode(raw, &parsed); err != nil || parsed != r {
		t.Fatal(parsed, err)
	}
	if err := decode(bytes.Replace(raw, []byte(`"novelty":0,`), nil, 1), &Report{}); err == nil {
		t.Fatal("missing rubric dimension accepted as zero")
	}
}
