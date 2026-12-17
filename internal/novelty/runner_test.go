package novelty

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerCredentialEchoIsNeverSigned(t *testing.T) {
	t.Parallel()
	p, c, owner := signing(t)
	m, s := sample(), withEnv(t, fixtureEnv, nil)
	c.PrivateBinding, c.PrivateBindingSignature = signPrivateBinding(owner, m)
	c.Runner = writeTest(t, "echo", `#!/bin/sh
printf '%s\n' '{"served_model":"model","verdict":"NO_PRIOR_ART_FOUND","summary":"s2-fixture-\u0076alue","killed_by_urls":[]}'
`, 0700)
	b, _, err := RunSweep(t.Context(), s, m, p, c)
	if err != errWire || len(b.VoteSignature) != 0 || b.Vote.Summary != "" {
		t.Fatal("credential echo in transport response was not rejected")
	}
}

func TestRunnerEncodedURLNeverSigned(t *testing.T) {
	t.Parallel()
	p, c, owner := signing(t)
	m, s := sample(), withEnv(t, fixtureEnv, nil)
	c.PrivateBinding, c.PrivateBindingSignature = signPrivateBinding(owner, m)
	c.Runner = writeTest(t, "echo-url", `#!/bin/sh
printf '%s\n' '{"served_model":"model","verdict":"PRIOR_ART_FOUND","summary":"hit","killed_by_urls":["https://example.org/s2-fixture-%76alue"]}'
`, 0700)
	b, _, err := RunSweep(t.Context(), s, m, p, c)
	if err != errWire || len(b.VoteSignature) != 0 || len(b.Vote.KilledByURLs) != 0 {
		t.Fatal("escaped credential in transport URL reached a vote")
	}
}

func TestPrivateCredentialNeverReachesRunner(t *testing.T) {
	t.Parallel()
	p, c, _ := signing(t)
	p.AllowPrivate = true
	c.Runner = writeTest(t, "spy", `#!/bin/sh
printf x >> invocations
printf '%s\n' '{"served_model":"model","verdict":"NO_PRIOR_ART_FOUND","summary":"checked","killed_by_urls":[]}'
`, 0700)
	counter := filepath.Join(filepath.Dir(c.Runner), "invocations")
	for _, field := range []string{"statement", "challenge"} {
		s := withEnv(t, fixtureEnv, nil)
		m := sample()
		if field == "statement" {
			s.S2KeyFile = writeTest(t, "key", `raw\backslash`, 0600)
			m.Statement = `private raw\backslash statement`
		} else {
			challenge := sampleChallenge + "-- s2-fixture-value\n"
			s.ChallengePath = writeTest(t, "Challenge.lean", challenge, 0600)
			m.ChallengeSHA256 = sha([]byte(challenge))
		}
		b, _, err := RunSweep(t.Context(), s, m, p, c)
		if err != errWire || len(b.SweepSignature) != 0 || len(b.VoteSignature) != 0 {
			t.Fatal("tainted input reached signing", field, err)
		}
		if _, err := os.Stat(counter); !os.IsNotExist(err) {
			t.Fatal("tainted input reached runner", field)
		}
	}
	if _, _, err := RunSweep(t.Context(), withEnv(t, fixtureEnv, nil), sample(), p, c); err != nil {
		t.Fatal("clean positive control failed", err)
	}
	if calls, err := os.ReadFile(counter); err != nil || string(calls) != "x" {
		t.Fatal("expected one clean runner invocation", err)
	}
}

func TestDisallowedFamilyNeverLaunches(t *testing.T) {
	t.Parallel()
	p, c, owner := signing(t)
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p.RedTeamPubs["anthropic"] = pub
	p.ModelFamilyMap["reserved"] = "anthropic"
	c.Family = "anthropic"
	c.RedTeamKey = writeTest(t, "family-key", base64.StdEncoding.EncodeToString(key), 0600)
	c.Runner = writeTest(t, "spy", `#!/bin/sh
printf x >> invocations
printf '%s\n' '{"served_model":"reserved","verdict":"NO_PRIOR_ART_FOUND","summary":"checked","killed_by_urls":[]}'
`, 0700)
	counter := filepath.Join(filepath.Dir(c.Runner), "invocations")
	if err := os.WriteFile(counter, nil, 0600); err != nil {
		t.Fatal(err)
	}
	checkCalls := func(want int) {
		t.Helper()
		raw, err := os.ReadFile(counter)
		if err != nil || len(raw) != want {
			t.Fatalf("runner calls=%d, want %d, err=%v", len(raw), want, err)
		}
	}
	m, s := sample(), mock(t, nil)
	c.PrivateBinding, c.PrivateBindingSignature = signPrivateBinding(owner, m)
	p.AllowedRedTeamFamilies = []string{"google", "openai"}
	if _, r, err := RunSweep(t.Context(), s, m, p, c); err == nil || !strings.Contains(err.Error(), "not allowed") || r.State != Incomplete {
		t.Fatalf("disallowed sweep: %s %v", r.State, err)
	}
	checkCalls(0)
	// The same runner, key, served model and request really can launch.
	p.AllowedRedTeamFamilies = []string{"anthropic"}
	if _, _, err := RunSweep(t.Context(), s, m, p, c); err != nil {
		t.Fatal(err)
	}
	checkCalls(1)
}
