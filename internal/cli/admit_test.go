package cli

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"os"
	"strings"
	"testing"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty/testdata/testkeys"
)

func admissionCommand(t *testing.T, code int, args ...string) (string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if got := Run(t.Context(), args, &out, &stderr); got != code {
		t.Fatalf("%s returned %d, want %d: %s %s", args[0], got, code, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func TestAdmitCommands(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	policy := r.K.Config.PolicyPath
	args := []string{"admit", "--run-dir", r.Dir, "--clearance-policy", policy}
	for _, tc := range []struct{ family, model, reviewer, template string }{
		{"google", "gemini-4-neon", "openai", "pi-neon-persist"},
		{"openai", "gpt-6.3-astra-persistent", "google", "pi-astra-persist"},
	} {
		r.P.ProverFamily, r.P.ProverModel, r.P.ReviewerFamily = tc.family, tc.model, tc.reviewer
		r.Rebind(t)
		out, stderr := admissionCommand(t, 0, append(args, "--json")...)
		var got struct {
			admission.Scorecard
			Command string `json:"proof_run_command"`
		}
		if err := json.Unmarshal([]byte(out), &got, json.RejectUnknownMembers(true), jsontext.AllowDuplicateNames(false)); err != nil {
			t.Fatal(err)
		}
		if stderr != "" || got.Verdict != "ADMIT" || got.WorkerTemplate != tc.template || got.Command != proofCommand(r.Dir, policy) || !strings.HasPrefix(got.Command, "autoresearcher proof-run --run-dir ") {
			t.Fatal(out, stderr)
		}
		if err := admission.CheckScorecard(r.Dir, got.Scorecard); err != nil {
			t.Fatal(err)
		}
	}
	r.P.Mode = admission.Moonshot
	r.P.BudgetCap = admission.BudgetCap{MaxWallMinutes: 90, MaxWaves: 3, StallWaves: 1, RequireBarrierArtifactOnStop: true}
	r.WriteProblem(t)
	out, _ := admissionCommand(t, 0, args...)
	if !strings.Contains(out, "ADMIT_BOUNDED_MOONSHOT") || !strings.Contains(out, "pi-astra-persist") || !strings.Contains(out, "autoresearcher proof-run") {
		t.Fatal(out)
	}
	r.P.StructuredCriteria.ScientificImpact.Score = 7
	r.WriteProblem(t)
	out, _ = admissionCommand(t, 2, append(args, "--json")...)
	if !strings.Contains(out, `"verdict":"HOLD"`) || strings.Contains(out, "proof-run") {
		t.Fatal(out)
	}
	r.R.Signature[0] ^= 1
	testkeys.Write(t, r.Path(admission.ReceiptPath), r.R)
	out, _ = admissionCommand(t, 2, append(args, "--json")...)
	if !strings.Contains(out, `"verdict":"REJECT"`) || !strings.Contains(out, `"hard_fail":true`) || strings.Contains(out, "proof-run") {
		t.Fatal(out)
	}
	if cmd := proofCommand("a' b", "$(exit)"); cmd != `autoresearcher proof-run --run-dir 'a'\'' b' --clearance-policy '$(exit)'` {
		t.Fatal(cmd)
	}
}

func TestAdmitPolicyErrorPreservesScorecard(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	args := []string{"admit", "--run-dir", r.Dir, "--json"}
	admissionCommand(t, 0, append(args, "--clearance-policy", r.K.Config.PolicyPath)...)
	path := r.Path(admission.ScorecardPath)
	before, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(before, []byte(`"verdict":"ADMIT"`)) {
		t.Fatal("missing positive control", err)
	}
	policies := r.UntrustedPolicies(t)
	policies["omitted"] = ""
	for name, policy := range policies {
		t.Run(name, func(t *testing.T) {
			cmd := args
			if policy != "" {
				cmd = append(cmd, "--clearance-policy", policy)
			}
			out, stderr := admissionCommand(t, 2, cmd...)
			if out != "" || !strings.Contains(stderr, "--clearance-policy") {
				t.Fatalf("missing policy diagnostic: stdout=%q stderr=%q", out, stderr)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("policy failure overwrote scorecard", err)
			}
		})
	}
}

func TestAdmissionCLIRejectsOverrides(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	common := []string{"--run-dir", r.Dir, "--clearance-policy", r.K.Config.PolicyPath}
	for _, command := range []string{"admit", "falsify-run"} {
		if !strings.Contains(UsageText(), command) {
			t.Fatal("missing help", command)
		}
		admissionCommand(t, 2, command)
		args := append([]string{command}, common...)
		for _, flag := range []string{"--now", "--archive-manifest", "extra"} {
			admissionCommand(t, 2, append(args, flag, "value")...)
		}
	}
	args := append([]string{"falsify-run"}, common...)
	admissionCommand(t, 2, args...)
	args = append(args, "--sweep-key", r.SweepKey, "--json")
	for _, val := range []string{"-1", "0", "9223372036854775807"} {
		admissionCommand(t, 2, append(args, "--timeout-sec", val)...)
	}
	if err := os.Chmod(r.SweepKey, 0644); err != nil {
		t.Fatal(err)
	}
	out, stderr := admissionCommand(t, 2, args...)
	if out != "" || !strings.Contains(stderr, "0600") {
		t.Fatal(out, stderr)
	}
	if err := os.Chmod(r.SweepKey, 0600); err != nil {
		t.Fatal(err)
	}
	admissionCommand(t, 2, append(args, "--repo-root", r.Dir)...)
	r.B.SweepSignature[0] ^= 1
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	out, stderr = admissionCommand(t, 2, args...)
	if out != "" || !strings.Contains(stderr, "live novelty clearance") {
		t.Fatal(out, stderr)
	}
	if _, err := os.Stat(r.Path(admission.ScorecardPath)); !os.IsNotExist(err) {
		t.Fatal("invalid flags must not write a scorecard")
	}
}
