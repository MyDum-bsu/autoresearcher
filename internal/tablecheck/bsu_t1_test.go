package tablecheck

import (
	"crypto/sha256"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"
)

func TestBSUT1ExactOracle(t *testing.T) {
	const name = "bsu-t1-noisy-adr"
	if !IsBuiltinProducer(name) || !IsBuiltinProducer("star-convex") || IsBuiltinProducer("build_tables.py") {
		t.Fatal("unexpected registry")
	}
	m, ok := BuiltinMetrics(name)
	if !ok || !digest.MatchString(m.Digest) {
		t.Fatal("missing identity")
	}
	if err := Run("testdata/bsu_t1.tex", name, "", "tab:phase"); err != nil {
		t.Fatal(err)
	}
	// Canonical SHA-256 of the pilot table_metrics.json, excluding only the
	// old script identity (producer_sha256 replaced by an empty string).
	m.Digest = ""
	raw, err := json.Marshal(m)
	wire := jsontext.Value(raw)
	if err != nil || wire.Canonicalize() != nil || fmt.Sprintf("%x", sha256.Sum256(wire)) != "26455f348af21a7e76c5410e5818f726552ee4b105b3fbaef3014e919f18462f" {
		t.Fatal("pilot parity: expected all 149 cells, 19 headers and nine anchors")
	}
	// Off-grid values cannot be derived by rounding the printed rows.
	k, vertex, opt, aff := noisyADR(big.NewRat(2, 1), big.NewRat(1, 1), big.NewRat(1, 1))
	if k.RatString() != "1/3" || vertex.RatString() != "1" || opt.RatString() != "1" || aff.RatString() != "5/3" {
		t.Fatal(k, vertex, opt, aff)
	}
}

func TestBSURejectForgedValues(t *testing.T) {
	b, err := os.ReadFile("testdata/bsu_t1.tex")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"2.75", "2.750"}, {"0.00029996", "0.0003"}, {"$Q=2.996$", "$Q=3$"}, {"$J(0)$", "$J(1)$"}, {`\bottomrule`, `9 & 3 & 0 & 0 & 3 & 3 & 0 \\ \bottomrule`}} {
		if Check(strings.Replace(string(b), pair[0], pair[1], 1), BSUT1NoisyADR()) == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	m := BSUT1NoisyADR()
	m.Scalars = m.Scalars[1:]
	if Check(string(b), m) == nil {
		t.Fatal("accepted missing anchor")
	}
	m = BSUT1NoisyADR()
	m.Tables[0].Cells[5].Expected = "8"
	if Check(strings.Replace(string(b), "2.75", "8", 1), m) == nil {
		t.Fatal("accepted forged producer")
	}
}
