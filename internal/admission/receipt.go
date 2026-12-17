package admission

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"syscall"
	"time"

	"autoresearcher/internal/novelty"
)

const (
	ReceiptSchema = "ar.falsify.receipt.v1"
	receiptDomain = "autoresearcher/v6/falsify/v1\x00"
	minPoints     = 10
)

type Receipt struct {
	SchemaVersion        string `json:"schema_version"`
	RunID                string `json:"run_id"`
	ProblemID            string `json:"problem_id"`
	ChallengeSHA256      string `json:"challenge_sha256"`
	ScriptSHA256         string `json:"script_sha256"`
	SamplePointsSHA256   string `json:"sample_points_sha256"`
	SelfTestRefuted      bool   `json:"self_test_refuted"`
	PythonBSHA256        string `json:"python_b_sha256"`
	PythonBOSHA256       string `json:"python_bo_sha256"`
	ExecutedAt           string `json:"executed_at"`
	Survived             bool   `json:"survived"`
	CounterexamplesFound int    `json:"counterexamples_found"`
	ExactArithmetic      bool   `json:"exact_arithmetic"`
	CheckedPoints        int    `json:"checked_points"`
	Signature            []byte `json:"signature,omitzero"`
}

func (r Receipt) message() ([]byte, error) {
	r.Signature = nil
	b, err := novelty.Canonical(r)
	return append([]byte(receiptDomain), b...), err
}

func (r Receipt) validSignal() bool {
	_, err := time.Parse(time.RFC3339, r.ExecutedAt)
	return err == nil && strings.HasSuffix(r.ExecutedAt, "Z") && r.SelfTestRefuted && r.Survived &&
		r.CounterexamplesFound == 0 && r.ExactArithmetic && r.CheckedPoints >= minPoints &&
		validSHA(r.SamplePointsSHA256) && validSHA(r.PythonBSHA256) && r.PythonBSHA256 == r.PythonBOSHA256
}

func validReceipt(root *os.Root, p Problem, policy novelty.Policy) bool {
	var r Receipt
	if decode(root, ReceiptPath, maxInput, &r) != nil || r.SchemaVersion != ReceiptSchema || !r.validSignal() {
		return false
	}
	if r.RunID != p.RunID || r.ProblemID != p.ProblemID || r.ChallengeSHA256 != p.ChallengeSHA256 {
		return false
	}
	script, err := read(root, ScriptPath, maxInput)
	if err != nil || r.ScriptSHA256 != sha(script) {
		return false
	}
	msg, err := r.message()
	return err == nil && len(policy.SweepPub) == ed25519.PublicKeySize && ed25519.Verify(policy.SweepPub, msg, r.Signature)
}

var errKey = errors.New("trusted external owner-only 0600 sweep key required")

// Same private-key wire format and independent public-key binding as RunSweep.
// The key must also be outside the run even when it lives outside the checkout.
func sweepKey(path, repo, run string, pub []byte) (ed25519.PrivateKey, error) {
	abs, err := cleanPath(path)
	if err != nil || !outside(repo, abs) || !outside(run, abs) {
		return nil, errKey
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errKey
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Mode() != 0600 {
		return nil, errKey
	}
	stat := st.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return nil, errKey
	}
	b, err := contents(f, 512)
	if err != nil {
		return nil, errKey
	}
	defer clear(b)
	key := make(ed25519.PrivateKey, base64.StdEncoding.DecodedLen(len(b)))
	n, err := base64.StdEncoding.Strict().Decode(key, bytes.TrimSpace(b))
	if err != nil || n != ed25519.PrivateKeySize {
		return nil, errKey
	}
	key = key[:n]
	derived := ed25519.NewKeyFromSeed(key[:ed25519.SeedSize])
	defer clear(derived)
	if !key.Equal(derived) || !bytes.Equal(key[ed25519.SeedSize:], pub) {
		return nil, errKey
	}
	return key, nil
}
