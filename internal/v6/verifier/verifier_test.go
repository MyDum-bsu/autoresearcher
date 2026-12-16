package verifier

import (
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func verifyControl(t *testing.T, ctx context.Context, o Options) (Receipt, error) {
	t.Helper()
	path, err := filepath.EvalSymlinks(o.ChallengePath)
	if err != nil {
		t.Fatal(err)
	}
	k := testkeys.New(t)
	o.Clearance = k.Config
	o.Track = "track0"
	o.ProblemID = "control"
	params := map[string]any{}
	if o.ChallengeDecl != "" {
		params["challenge_decl"] = o.ChallengeDecl
	}
	k.Issue(t, novelty.Request{Config: k.Config, Track: o.Track, ProblemID: o.ProblemID, Kind: novelty.Lean, TargetDecl: o.TargetDecl, Path: path, Params: params})
	if hint := os.Getenv("AR_V6_TEST_LEAN_ROOT"); hint != "" && strings.HasSuffix(o.LeanRoot, "verification/lean") {
		o.LeanRoot = hint
	}
	return Verify(ctx, o)
}

func TestZeroDriftControls(t *testing.T) {
	leanRoot, err := FindLeanRoot("")
	if err != nil {
		t.Fatalf("FindLeanRoot: %v", err)
	}
	repoRoot := filepath.Dir(filepath.Dir(leanRoot))
	ctrlDir := filepath.Join(repoRoot, "verification", "v6_controls")
	tmp := t.TempDir()
	ctx := context.Background()

	// Positive control: multi-lemma Mathlib 4 DAG.
	posReceipt, err := verifyControl(t, ctx, Options{
		ChallengePath: filepath.Join(ctrlDir, "pos_mathlib_dag", "Challenge.lean"),
		SolutionPath:  filepath.Join(ctrlDir, "pos_mathlib_dag", "Solution"),
		TargetDecl:    "v6_pos_target",
		ReceiptPath:   filepath.Join(tmp, "pos.json"),
		LeanRoot:      leanRoot,
	})
	if err != nil {
		t.Fatalf("positive control failed: %v (receipt=%+v)", err, posReceipt)
	}
	if posReceipt.Status != "verified" || !posReceipt.ComparatorPass || !posReceipt.LeancheckerPass || posReceipt.SorryCount != 0 {
		t.Fatalf("unexpected positive receipt: %+v", posReceipt)
	}
	if !posReceipt.SandboxEnforced || posReceipt.SandboxBackend != sandboxBackendBwrap {
		t.Fatalf("expected bwrap sandbox enforced in receipt, got %+v", posReceipt)
	}
	if posReceipt.ResolvedGoalDecl != "Challenge.v6_pos_target" || posReceipt.ResolvedProofDecl != "Solution.Main.v6_pos_target" {
		t.Fatalf("unexpected resolved declarations: %+v", posReceipt)
	}
	if posReceipt.ChallengeDecl != "Challenge.v6_pos_target" {
		t.Fatalf("expected non-empty default challenge_decl=Challenge.v6_pos_target, got %+v", posReceipt)
	}
	rawPosJSON, err := os.ReadFile(filepath.Join(tmp, "pos.json"))
	if err != nil {
		t.Fatalf("read pos.json: %v", err)
	}
	var posMap map[string]any
	if err := json.Unmarshal(rawPosJSON, &posMap); err != nil {
		t.Fatalf("unmarshal pos.json: %v", err)
	}
	for k, want := range map[string]string{
		"target_decl":         "v6_pos_target",
		"resolved_proof_decl": "Solution.Main.v6_pos_target",
		"resolved_goal_decl":  "Challenge.v6_pos_target",
		"challenge_decl":      "Challenge.v6_pos_target",
	} {
		got, _ := posMap[k].(string)
		if got != want {
			t.Fatalf("pos.json[%q]=%q, want %q (json=%s)", k, got, want, string(rawPosJSON))
		}
	}

	// Adversarial negative controls (including P1-5 neg_partial_def).
	negCases := []struct {
		dir       string
		wantCodes []string
	}{
		{"neg_statement_drift", []string{"STATEMENT_DRIFT"}},
		{"neg_transitive_sorry", []string{"SORRY_DETECTED", "UNAPPROVED_AXIOM"}},
		{"neg_custom_axiom", []string{"UNAPPROVED_AXIOM"}},
		{"neg_native_decide", []string{"FORBIDDEN_CONSTRUCT", "UNAPPROVED_AXIOM"}},
		{"neg_partial_def", []string{"FORBIDDEN_CONSTRUCT"}},
	}
	for _, tc := range negCases {
		t.Run(tc.dir, func(t *testing.T) {
			rec, err := verifyControl(t, ctx, Options{
				ChallengePath: filepath.Join(ctrlDir, tc.dir, "Challenge.lean"),
				SolutionPath:  filepath.Join(ctrlDir, tc.dir, "Solution"),
				TargetDecl:    "v6_neg_target",
				ReceiptPath:   filepath.Join(tmp, tc.dir+".json"),
				LeanRoot:      leanRoot,
			})
			if err == nil || rec.Status != "rejected" {
				t.Fatalf("%s unexpectedly passed: err=%v receipt=%+v", tc.dir, err, rec)
			}
			matched := false
			for _, wc := range tc.wantCodes {
				if rec.FailureCode == wc {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("%s failure_code=%q, want one of %v (detail=%s)", tc.dir, rec.FailureCode, tc.wantCodes, rec.FailureDetail)
			}
		})
	}
}

func TestP02GoalBindingAndSuffixCollisionRejected(t *testing.T) {
	leanRoot, err := FindLeanRoot("")
	if err != nil {
		t.Fatalf("FindLeanRoot: %v", err)
	}
	ctx := context.Background()

	// Exact Codex R2 exploit: Challenge has SOLE `TargetProp : True`, while `--target Solution.other`
	// is requested WITHOUT `--challenge-decl`. MUST FAIL CLOSED with missing_explicit_goal_binding!
	t.Run("codex_r2_sole_targetprop_solution_other_rejected", func(t *testing.T) {
		tmp := t.TempDir()
		chal := filepath.Join(tmp, "Challenge.lean")
		solDir := filepath.Join(tmp, "Solution")
		if err := os.MkdirAll(solDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chal, []byte("def TargetProp : Prop := True\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem other : True := trivial\nend Solution\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "Solution.other",
			LeanRoot:      leanRoot,
		})
		if err == nil || rec.Status != "rejected" || rec.FailureCode != "STATEMENT_DRIFT" || !strings.Contains(rec.FailureDetail, "missing_explicit_goal_binding") {
			t.Fatalf("expected STATEMENT_DRIFT:missing_explicit_goal_binding for Codex R2 exploit, got err=%v receipt=%+v", err, rec)
		}

		// Opt-in explicit `--challenge-decl TargetProp` MUST verify cleanly with exact Expr.equal!
		recOpt, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "Solution.other",
			ChallengeDecl: "TargetProp",
			LeanRoot:      leanRoot,
		})
		if err != nil || recOpt.Status != "verified" || recOpt.ResolvedGoalDecl != "TargetProp" || recOpt.ResolvedProofDecl != "Solution.other" || recOpt.ChallengeDecl != "TargetProp" {
			t.Fatalf("expected explicit --challenge-decl TargetProp to verify, got err=%v receipt=%+v", err, recOpt)
		}
	})

	// Exact Codex R1 exploit: Challenge has TargetProp : True AND requested : 1 = 1,
	// while Solution declares Demo.requested : True. Must be REJECTED!
	t.Run("codex_targetprop_and_demo_requested_exploit", func(t *testing.T) {
		tmp := t.TempDir()
		chal := filepath.Join(tmp, "Challenge.lean")
		solDir := filepath.Join(tmp, "Solution")
		if err := os.MkdirAll(solDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chal, []byte("def TargetProp : Prop := True\ntheorem requested : 1 = 1 := rfl\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Demo\ntheorem requested : True := trivial\nend Demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "requested",
			LeanRoot:      leanRoot,
		})
		if err == nil || rec.Status != "rejected" || rec.FailureCode != "STATEMENT_DRIFT" {
			t.Fatalf("expected STATEMENT_DRIFT rejection for Codex exploit, got err=%v receipt=%+v", err, rec)
		}
	})

	// Even if Solution puts wrong type under Solution.requested, TargetProp must NOT override requested.
	t.Run("targetprop_cannot_override_named_goal", func(t *testing.T) {
		tmp := t.TempDir()
		chal := filepath.Join(tmp, "Challenge.lean")
		solDir := filepath.Join(tmp, "Solution")
		if err := os.MkdirAll(solDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chal, []byte("def TargetProp : Prop := True\ntheorem requested : 1 = 1 := rfl\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem requested : True := trivial\nend Solution\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "requested",
			LeanRoot:      leanRoot,
		})
		if err == nil || rec.Status != "rejected" || rec.FailureCode != "STATEMENT_DRIFT" {
			t.Fatalf("expected STATEMENT_DRIFT when Solution.requested proves True instead of 1=1, got err=%v receipt=%+v", err, rec)
		}
	})

	// Ambiguous suffix collision in Solution (Solution.requested + Demo.requested) must be REJECTED.
	t.Run("ambiguous_solution_suffix_collision_rejected", func(t *testing.T) {
		tmp := t.TempDir()
		chal := filepath.Join(tmp, "Challenge.lean")
		solDir := filepath.Join(tmp, "Solution")
		if err := os.MkdirAll(solDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chal, []byte("namespace Challenge\ndef requested : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Demo\ntheorem requested : True := trivial\nend Demo\nnamespace Solution\ntheorem requested : 1 = 1 := rfl\nend Solution\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "requested",
			LeanRoot:      leanRoot,
		})
		if err == nil || rec.Status != "rejected" || rec.FailureCode != "STATEMENT_DRIFT" {
			t.Fatalf("expected STATEMENT_DRIFT for suffix collision, got err=%v receipt=%+v", err, rec)
		}
	})

	// Valid exact named target under Challenge.<target> must VERIFY.
	t.Run("valid_exact_named_target_passes", func(t *testing.T) {
		tmp := t.TempDir()
		chal := filepath.Join(tmp, "Challenge.lean")
		solDir := filepath.Join(tmp, "Solution")
		if err := os.MkdirAll(solDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chal, []byte("namespace Challenge\ndef requested : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem requested : 1 = 1 := rfl\nend Solution\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, err := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  solDir,
			TargetDecl:    "requested",
			LeanRoot:      leanRoot,
		})
		if err != nil || rec.Status != "verified" || rec.ResolvedGoalDecl != "Challenge.requested" || rec.ResolvedProofDecl != "Solution.requested" || rec.ChallengeDecl != "Challenge.requested" {
			t.Fatalf("expected exact named target to verify, got err=%v receipt=%+v", err, rec)
		}
	})

	// P0-2 R3 closure: <target>_spec and Challenge.<target>_spec MUST be rejected without --challenge-decl!
	t.Run("target_spec_implicit_fallback_rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			chalSrc      string
			explicitDecl string
			wantGoal     string
		}{
			{
				name:         "qualified_challenge_target_spec",
				chalSrc:      "namespace Challenge\ndef requested_spec : Prop := 1 = 1\nend Challenge\n",
				explicitDecl: "Challenge.requested_spec",
				wantGoal:     "Challenge.requested_spec",
			},
			{
				name:         "unqualified_target_spec",
				chalSrc:      "def requested_spec : Prop := 1 = 1\n",
				explicitDecl: "requested_spec",
				wantGoal:     "requested_spec",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tmp := t.TempDir()
				chal := filepath.Join(tmp, "Challenge.lean")
				solDir := filepath.Join(tmp, "Solution")
				if err := os.MkdirAll(solDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(chal, []byte(tc.chalSrc), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem requested : 1 = 1 := rfl\nend Solution\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				rec, err := verifyControl(t, ctx, Options{
					ChallengePath: chal,
					SolutionPath:  solDir,
					TargetDecl:    "requested",
					LeanRoot:      leanRoot,
				})
				if err == nil || rec.Status != "rejected" || rec.FailureCode != "STATEMENT_DRIFT" || !strings.Contains(rec.FailureDetail, "missing_explicit_goal_binding") {
					t.Fatalf("expected STATEMENT_DRIFT:missing_explicit_goal_binding for %s without --challenge-decl, got err=%v receipt=%+v", tc.name, err, rec)
				}
				recOpt, err := verifyControl(t, ctx, Options{
					ChallengePath: chal,
					SolutionPath:  solDir,
					TargetDecl:    "requested",
					ChallengeDecl: tc.explicitDecl,
					LeanRoot:      leanRoot,
				})
				if err != nil || recOpt.Status != "verified" || recOpt.ResolvedGoalDecl != tc.wantGoal || recOpt.ChallengeDecl != tc.explicitDecl {
					t.Fatalf("expected explicit --challenge-decl %s to verify, got err=%v receipt=%+v", tc.explicitDecl, err, recOpt)
				}
			})
		}
	})
}

func TestP01BwrapSandboxEnforcesReadOnlyAndNoNet(t *testing.T) {
	bwrapBin, err := resolveBwrapBin("")
	if err != nil {
		t.Fatalf("resolveBwrapBin failed: %v", err)
	}
	ctx := context.Background()
	workRoot := t.TempDir()
	stageChallenge := filepath.Join(workRoot, "stage_challenge")
	stageSolOlean := filepath.Join(workRoot, "stage_solution", "olean")
	stageSolTmp := filepath.Join(workRoot, "stage_solution", "tmp")
	for _, d := range []string{stageChallenge, stageSolOlean, stageSolTmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(stageChallenge, "Challenge.olean"), []byte("immutable"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Writing to read-only bound stage_challenge inside bwrap MUST fail with "Read-only file system".
	spec := sandboxSpec{
		WorkRoot: workRoot,
		WorkDir:  stageSolTmp,
		TmpDir:   stageSolTmp,
		ROBind:   []string{stageChallenge},
		RWBind:   []string{stageSolOlean, stageSolTmp},
	}
	out, runErr := runSandboxedTool(ctx, bwrapBin, spec, "/bin/sh", "-c", "echo pwn > '"+filepath.Join(stageChallenge, "pwn.txt")+"'")
	if runErr == nil {
		t.Fatalf("expected write to ro-bound stage_challenge to fail, succeeded: %s", out)
	}
	if !strings.Contains(strings.ToLower(out), "read-only file system") {
		t.Fatalf("expected Read-only file system error, got: %s", out)
	}

	// 2. Network egress inside bwrap --unshare-net MUST be impossible.
	netOut, netErr := runSandboxedTool(ctx, bwrapBin, spec, "/usr/bin/python3", "-c",
		"import socket; s=socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.connect(('1.1.1.1', 53)); s.send(b'x')")
	if netErr == nil {
		t.Fatalf("expected outbound network egress to fail inside --unshare-net, succeeded: %s", netOut)
	}

	// 3. Verify host secret env vars are scrubbed inside bwrap (--clearenv).
	t.Setenv("AR_V6_BWRAP_SECRET_CANARY", "must-never-leak")
	envOut, envErr := runSandboxedTool(ctx, bwrapBin, spec, "/usr/bin/env")
	if envErr != nil {
		t.Fatalf("env inside bwrap failed: %v (%s)", envErr, envOut)
	}
	if strings.Contains(envOut, "AR_V6_BWRAP_SECRET_CANARY") || strings.Contains(envOut, "must-never-leak") {
		t.Fatalf("bwrap leaked host secret env var: %s", envOut)
	}

	// 4. Missing bwrap binary MUST fail closed with SANDBOX_ERROR.
	chal := filepath.Join(workRoot, "Challenge.lean")
	solDir := filepath.Join(workRoot, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, verr := verifyControl(t, ctx, Options{
		ChallengePath: chal,
		SolutionPath:  solDir,
		TargetDecl:    "ok_t",
		BwrapPath:     filepath.Join(workRoot, "nonexistent_bwrap"),
	})
	if verr == nil || rec.Status != "rejected" || rec.FailureCode != "SANDBOX_ERROR" || rec.SandboxEnforced {
		t.Fatalf("expected fail-closed SANDBOX_ERROR when bwrap missing, got err=%v receipt=%+v", verr, rec)
	}
}

func TestP01SandboxErrorUnifiedAcrossAllStages(t *testing.T) {
	leanRoot, err := FindLeanRoot("")
	if err != nil {
		t.Fatalf("FindLeanRoot: %v", err)
	}
	realBwrap, err := resolveBwrapBin("")
	if err != nil {
		t.Fatalf("resolveBwrapBin: %v", err)
	}
	ctx := context.Background()
	baseTmp := t.TempDir()
	chal := filepath.Join(baseTmp, "Challenge.lean")
	solDir := filepath.Join(baseTmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem ok_t : 1 = 1 := rfl\nend Solution\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Verify call numbering with a real bwrap pass-through first, then fail at each post-probe stage:
	// 1=probe(--version), 2=stage_challenge buildLeanPath, 3=stage_challenge compile,
	// 4=stage_solution buildLeanPath, 5=stage_solution compile,
	// 6=stage_audit buildLeanPath, 7=stage_audit V6Audit, 8=leanchecker.
	stageCases := []struct {
		name       string
		failOnCall int
	}{
		{"stage_challenge_compile", 3},
		{"stage_solution_leanpath", 4},
		{"stage_solution_compile", 5},
		{"stage_audit_v6audit", 7},
		{"stage_audit_leanchecker", 8},
	}

	for _, tc := range stageCases {
		t.Run(tc.name, func(t *testing.T) {
			caseTmp := t.TempDir()
			countFile := filepath.Join(caseTmp, "count")
			shimPath := filepath.Join(caseTmp, "bwrap_shim.sh")
			shimSrc := fmt.Sprintf(`#!/bin/sh
n=0
if [ -f '%s' ]; then
  n=$(cat '%s')
fi
n=$((n + 1))
printf '%%s' "$n" > '%s'
if [ "$n" -eq %d ]; then
  echo "bwrap: simulated sandbox failure on stage %s (call $n)" >&2
  exit 1
fi
exec '%s' "$@"
`, countFile, countFile, countFile, tc.failOnCall, tc.name, realBwrap)
			if err := os.WriteFile(shimPath, []byte(shimSrc), 0o755); err != nil {
				t.Fatal(err)
			}
			rec, verr := verifyControl(t, ctx, Options{
				ChallengePath: chal,
				SolutionPath:  solDir,
				TargetDecl:    "ok_t",
				LeanRoot:      leanRoot,
				BwrapPath:     shimPath,
			})
			if verr == nil || rec.Status != "rejected" || rec.FailureCode != "SANDBOX_ERROR" || rec.SandboxEnforced {
				t.Fatalf("%s: expected SANDBOX_ERROR (sandbox_enforced=false), got err=%v receipt=%+v", tc.name, verr, rec)
			}
		})
	}

	// Confirm genuine Lean compile errors inside working bwrap STILL classify as COMPILE_ERROR (not SANDBOX_ERROR).
	t.Run("genuine_lean_compile_error_stays_compile_error", func(t *testing.T) {
		badSol := filepath.Join(t.TempDir(), "BadSol")
		if err := os.MkdirAll(badSol, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(badSol, "Main.lean"), []byte("import Challenge\nnamespace Solution\ntheorem ok_t : 1 = 2 := rfl\nend Solution\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec, verr := verifyControl(t, ctx, Options{
			ChallengePath: chal,
			SolutionPath:  badSol,
			TargetDecl:    "ok_t",
			LeanRoot:      leanRoot,
		})
		if verr == nil || rec.Status != "rejected" || rec.FailureCode != "COMPILE_ERROR" || !rec.SandboxEnforced {
			t.Fatalf("expected COMPILE_ERROR with sandbox_enforced=true for Lean type error, got err=%v receipt=%+v", verr, rec)
		}
	})
}

func TestP01ScrubbedEnvAndPreCompileScreening(t *testing.T) {
	t.Setenv("AR_V6_SECRET_CANARY", "super-secret-value")
	env := buildScrubbedEnv("/tmp/leanpath", "/tmp/isolated")
	for _, kv := range env {
		if strings.HasPrefix(kv, "AR_V6_SECRET_CANARY=") {
			t.Fatalf("scrubbed env leaked host secret: %s", kv)
		}
	}
	foundNoCache := false
	foundTmp := false
	foundHome := false
	for _, kv := range env {
		if kv == "LAKE_NO_CACHE=true" {
			foundNoCache = true
		}
		if kv == "TMPDIR=/tmp/isolated" {
			foundTmp = true
		}
		if kv == "HOME=/tmp/isolated" {
			foundHome = true
		}
	}
	if !foundNoCache || !foundTmp || !foundHome {
		t.Fatalf("scrubbed env missing required keys: %v", env)
	}

	// Verify run_cmd / #eval / partial are rejected BEFORE compilation (even with nonexistent leanRoot!).
	tmp := t.TempDir()
	chal := filepath.Join(tmp, "Challenge.lean")
	solDir := filepath.Join(tmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\nrun_cmd IO.println \"pwn\"\ntheorem t : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := verifyControl(t, context.Background(), Options{
		ChallengePath: chal,
		SolutionPath:  solDir,
		TargetDecl:    "t",
		LeanRoot:      filepath.Join(tmp, "nonexistent_lean_root"),
	})
	if err == nil || rec.Status != "rejected" || rec.FailureCode != "FORBIDDEN_CONSTRUCT" {
		t.Fatalf("expected pre-compilation FORBIDDEN_CONSTRUCT, got err=%v receipt=%+v", err, rec)
	}
}

func TestP16SymlinkAndAncestorChainRejected(t *testing.T) {
	tmp := t.TempDir()
	outside := filepath.Join(tmp, "outside.lean")
	if err := os.WriteFile(outside, []byte("theorem leaked : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chal := filepath.Join(tmp, "Challenge.lean")
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef leaked : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	solDir := filepath.Join(tmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(solDir, "Main.lean")); err != nil {
		t.Fatal(err)
	}
	rec, err := verifyControl(t, context.Background(), Options{
		ChallengePath: chal,
		SolutionPath:  solDir,
		TargetDecl:    "leaked",
	})
	if err == nil || rec.Status != "rejected" || rec.FailureCode != "FORBIDDEN_CONSTRUCT" {
		t.Fatalf("expected symlink rejection, got err=%v receipt=%+v", err, rec)
	}

	// Ancestor-chain symlink (tmp/link_dir/Challenge.lean and tmp/link_dir/out/receipt.json) MUST be rejected!
	realDir := filepath.Join(tmp, "real_dir")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "Challenge.lean"), []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	realSol := filepath.Join(tmp, "real_sol")
	if err := os.MkdirAll(realSol, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realSol, "Main.lean"), []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(tmp, "link_dir")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	recAnc, errAnc := verifyControl(t, context.Background(), Options{
		ChallengePath: filepath.Join(linkDir, "Challenge.lean"),
		SolutionPath:  realSol,
		TargetDecl:    "ok_t",
	})
	if errAnc == nil || recAnc.Status != "rejected" || recAnc.FailureCode != "FORBIDDEN_CONSTRUCT" {
		t.Fatalf("expected ancestor symlink rejection on challenge, got err=%v receipt=%+v", errAnc, recAnc)
	}

	recOut, errOut := verifyControl(t, context.Background(), Options{
		ChallengePath: filepath.Join(realDir, "Challenge.lean"),
		SolutionPath:  realSol,
		TargetDecl:    "ok_t",
		ReceiptPath:   filepath.Join(linkDir, "nested", "receipt.json"),
	})
	if errOut == nil || recOut.Status != "rejected" || recOut.FailureCode != "FORBIDDEN_CONSTRUCT" {
		t.Fatalf("expected ancestor symlink rejection on receipt out path, got err=%v receipt=%+v", errOut, recOut)
	}

	// P1-6: copyFileStrict MUST reject ancestor-chain symlinks on BOTH src (.olean) and dst!
	if err := os.WriteFile(filepath.Join(realDir, "Main.olean"), []byte("fake-olean"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFileStrict(filepath.Join(linkDir, "Main.olean"), filepath.Join(tmp, "copied.olean"), 0o444); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected copyFileStrict to reject symlinked src ancestor chain, got err=%v", err)
	}
	if err := copyFileStrict(filepath.Join(realDir, "Main.olean"), filepath.Join(linkDir, "copied.olean"), 0o444); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected copyFileStrict to reject symlinked dst ancestor chain, got err=%v", err)
	}
}

func TestP15AuditTemplateRejectsCompiledPartialIndependently(t *testing.T) {
	leanRoot, err := FindLeanRoot("")
	if err != nil {
		t.Fatalf("FindLeanRoot: %v", err)
	}
	leanBin, _, err := resolveToolchainBins(leanRoot)
	if err != nil {
		t.Fatalf("resolveToolchainBins: %v", err)
	}
	bwrapBin, err := resolveBwrapBin("")
	if err != nil {
		t.Fatalf("resolveBwrapBin: %v", err)
	}
	ctx := context.Background()
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	oleanDir := filepath.Join(tmp, "olean")
	tmpSub := filepath.Join(tmp, "tmp")
	for _, d := range []string{srcDir, oleanDir, tmpSub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lp, err := buildLeanPath(ctx, bwrapBin, leanBin, leanRoot, tmp, []string{oleanDir}, tmpSub)
	if err != nil {
		t.Fatal(err)
	}
	chalFile := filepath.Join(srcDir, "Challenge.lean")
	if err := os.WriteFile(chalFile, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: tmp, WorkDir: srcDir, TmpDir: tmpSub, LeanPath: lp,
		ROBind: []string{srcDir}, RWBind: []string{oleanDir, tmpSub},
	}, leanBin, "--root="+srcDir, "-o", filepath.Join(oleanDir, "Challenge.olean"), chalFile); err != nil {
		t.Fatalf("compile Challenge: %v (%s)", err, out)
	}
	solFile := filepath.Join(srcDir, "Solution.lean")
	if err := os.WriteFile(solFile, []byte("import Challenge\npartial def badLoop (n : Nat) : Nat := badLoop (n + 1)\ntheorem ok_t : 1 = 1 := rfl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: tmp, WorkDir: srcDir, TmpDir: tmpSub, LeanPath: lp,
		ROBind: []string{srcDir}, RWBind: []string{oleanDir, tmpSub},
	}, leanBin, "--root="+srcDir, "-o", filepath.Join(oleanDir, "Solution.olean"), solFile); err != nil {
		t.Fatalf("compile Solution: %v (%s)", err, out)
	}
	auditSrc := strings.ReplaceAll(auditTemplate, "{{SOLUTION_IMPORTS}}", "import Solution")
	auditSrc = strings.ReplaceAll(auditSrc, "{{SOLUTION_MODULE_NAMES}}", "`Solution")
	auditSrc = strings.ReplaceAll(auditSrc, "{{TARGET_DECL}}", "ok_t")
	auditSrc = strings.ReplaceAll(auditSrc, "{{CHALLENGE_DECL}}", "")
	auditFile := filepath.Join(srcDir, "V6Audit.lean")
	if err := os.WriteFile(auditFile, []byte(auditSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runSandboxedTool(ctx, bwrapBin, sandboxSpec{
		WorkRoot: tmp, WorkDir: srcDir, TmpDir: tmpSub, LeanPath: lp,
		ROBind: []string{srcDir, oleanDir}, RWBind: []string{tmpSub},
	}, leanBin, "--root="+srcDir, auditFile)
	code, detail := parseReject(out)
	if err == nil || code != "FORBIDDEN_CONSTRUCT" {
		t.Fatalf("expected V6Audit.lean to reject compiled partial def independently of static.go, got err=%v code=%q detail=%q out=%s", err, code, detail, out)
	}
}
