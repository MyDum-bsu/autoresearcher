package tactics

import (
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFindRepoRootAndPython(t *testing.T) {
	t.Setenv("AR_V6_PYTHON", "/nonexistent/ar-v6-python-hijack")
	root, py, err := FindRepoRootAndPython()
	if err != nil {
		t.Fatalf("FindRepoRootAndPython: %v", err)
	}
	if root == "" || py == "" {
		t.Fatalf("unexpected empty values: root=%q py=%q", root, py)
	}
	if py == "/nonexistent/ar-v6-python-hijack" {
		t.Fatalf("FindRepoRootAndPython must ignore AR_V6_PYTHON env var, got %q", py)
	}
}

func TestRepairArgsValidationAndFormat(t *testing.T) {
	if _, err := Repair(context.Background(), RepairOptions{}); err == nil {
		t.Fatalf("expected error on empty File/Out")
	}
	if _, err := Repair(context.Background(), RepairOptions{
		File:    "a.lean",
		Out:     "b.lean",
		Timeout: -1 * time.Second,
	}); err == nil {
		t.Fatalf("expected error on negative Timeout")
	}
	args := buildRepairArgs("/tmp/in.lean", RepairOptions{
		Out:       "/tmp/out.lean",
		RunID:     "-weird-id",
		Track:     "track0",
		ProblemID: "p1",
		Wave:      2,
		Stage:     "apollo_repair",
	}, 45*time.Second)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--file=/tmp/in.lean",
		"--out=/tmp/out.lean",
		"--timeout=45",
		"--run-id=-weird-id",
		"--wave=2",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in args %v", want, args)
		}
	}
}

func TestRepairSmoke(t *testing.T) {
	root, _, err := FindRepoRootAndPython()
	if err != nil {
		t.Fatalf("FindRepoRootAndPython: %v", err)
	}
	tmp := t.TempDir()
	r := testkeys.Lean(t, filepath.Join(root, "verification/v6_controls/apollo_demo/Broken.lean"), "hole_rfl", "apollo-demo")
	res, err := Repair(context.Background(), RepairOptions{
		Clearance:   r.Config,
		TargetDecl:  r.TargetDecl,
		LeanRoot:    os.Getenv("AR_V6_TEST_LEAN_ROOT"),
		File:        filepath.Join(root, "verification", "v6_controls", "apollo_demo", "Broken.lean"),
		Out:         filepath.Join(tmp, "Repaired.lean"),
		TelemetryDB: filepath.Join(tmp, "tel.db"),
		RunID:       "go-tactics-test",
		Track:       "track0",
		ProblemID:   "apollo-demo",
	})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if !res.CompiledOK || !res.SandboxEnforced || res.SorryAfter != 0 || res.TacticCascadeHits != 5 {
		t.Fatalf("unexpected repair result: %+v", res)
	}
}

func TestRepairRejectsForbiddenMeta(t *testing.T) {
	tmp := t.TempDir()
	evilPath := filepath.Join(tmp, "Evil.lean")
	outPath := filepath.Join(tmp, "Out.lean")
	src := "#eval IO.println \"PWN_CANARY\"\ntheorem hole_rfl : 1 = 1 := by\n  sorry\n"
	if err := os.WriteFile(evilPath, []byte(src), 0o600); err != nil {
		t.Fatalf("write evil lean: %v", err)
	}
	r := testkeys.Lean(t, evilPath, "hole_rfl", "evil-meta")
	_, err := Repair(context.Background(), RepairOptions{
		Clearance:  r.Config,
		TargetDecl: r.TargetDecl,
		LeanRoot:   os.Getenv("AR_V6_TEST_LEAN_ROOT"),
		File:       evilPath,
		Out:        outPath,
		RunID:      "go-tactics-neg",
		Track:      "track0",
		ProblemID:  "evil-meta",
	})
	if err == nil {
		t.Fatalf("expected Repair to reject #eval candidate")
	}
	if _, serr := os.Stat(outPath); !os.IsNotExist(serr) {
		t.Fatalf("expected output file %s not to be created on rejected candidate", outPath)
	}
}

func TestRepairRejectsUnenforcedSandbox(t *testing.T) {
	// 1. Direct parseRepairOutput checks (exit 0 and exit 1 with sandbox_enforced: false).
	unenforcedJSON := []byte(`{"input_file":"/tmp/a.lean","output_file":"/tmp/b.lean","compiled_ok":true,"sandbox_enforced":false}`)
	for _, tc := range []struct {
		name   string
		runErr error
	}{
		{"exit_0_unenforced", nil},
		{"exit_1_unenforced", errors.New("exit status 1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := parseRepairOutput(unenforcedJSON, tc.runErr)
			if err == nil || !strings.Contains(err.Error(), "sandbox enforcement") {
				t.Fatalf("expected sandbox enforcement error, got res=%+v err=%v", res, err)
			}
			if !reflect.DeepEqual(res, RepairResult{}) {
				t.Fatalf("expected zero RepairResult on sandbox failure, got %+v", res)
			}
		})
	}

	// Partial repair (exit 1) WITH sandbox_enforced: true must still preserve res + runErr.
	enforcedPartial := []byte(`{"input_file":"/tmp/a.lean","compiled_ok":false,"sandbox_enforced":true}`)
	partialErr := errors.New("exit status 1")
	resOK, errOK := parseRepairOutput(enforcedPartial, partialErr)
	if !errors.Is(errOK, partialErr) || !resOK.SandboxEnforced || resOK.InputFile != "/tmp/a.lean" {
		t.Fatalf("expected partial enforced result to propagate, got res=%+v err=%v", resOK, errOK)
	}

	// 2. End-to-end Repair() with explicit test-only PythonBin stub emitting sandbox_enforced:false on exit 0 and exit 1.
	for _, tc := range []struct {
		name     string
		exitCode string
		compiled string
	}{
		{"e2e_exit_0", "0", "true"},
		{"e2e_exit_1", "1", "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			inPath := filepath.Join(tmp, "Target.lean")
			outPath := filepath.Join(tmp, "Out.lean")
			if err := os.WriteFile(inPath, []byte("theorem hole_rfl : 1 = 1 := by\n  sorry\n"), 0o600); err != nil {
				t.Fatalf("write input: %v", err)
			}
			stub := filepath.Join(tmp, "fake_py.sh")
			script := fmt.Sprintf(
				"#!/bin/sh\nprintf '{\"input_file\":\"%s\",\"output_file\":\"%s\",\"compiled_ok\":%s,\"sandbox_enforced\":false}\\n'\nexit %s\n",
				inPath, outPath, tc.compiled, tc.exitCode,
			)
			if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
				t.Fatalf("write stub: %v", err)
			}
			r := testkeys.Lean(t, inPath, "hole_rfl", "unenforced-"+tc.name)
			res, err := Repair(context.Background(), RepairOptions{
				Clearance:  r.Config,
				TargetDecl: r.TargetDecl,
				File:       inPath,
				Out:        outPath,
				Track:      "track0",
				ProblemID:  "unenforced-" + tc.name,
				PythonBin:  stub,
			})
			if err == nil || !strings.Contains(err.Error(), "sandbox enforcement") {
				t.Fatalf("expected sandbox enforcement error, got res=%+v err=%v", res, err)
			}
			if !reflect.DeepEqual(res, RepairResult{}) {
				t.Fatalf("expected zero RepairResult{}, got %+v", res)
			}
		})
	}
}

func TestCompressEnforcesClearanceBeforeSpawningPython(t *testing.T) {
	tmp := t.TempDir()
	chal := filepath.Join(tmp, "Challenge.lean")
	sol := filepath.Join(tmp, "Solution.lean")
	out := filepath.Join(tmp, "Out.lean")
	marker := filepath.Join(tmp, "python_spawned.marker")
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sol, []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	canary := filepath.Join(tmp, "canary_py.sh")
	script := fmt.Sprintf(
		"#!/bin/sh\ntouch %q\nprintf '{\"verified\":true,\"target_decl\":\"ok_t\"}\\n'\nexit 0\n",
		marker,
	)
	if err := os.WriteFile(canary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	// Negative: missing clearance must fail closed before spawning Python.
	if _, err := Compress(context.Background(), CompressOptions{
		Challenge: chal,
		Solution:  sol,
		Target:    "ok_t",
		Out:       out,
		Track:     "track0",
		ProblemID: "comp-neg",
		PythonBin: canary,
	}); err == nil {
		t.Fatal("expected Compress to fail without clearance")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("Python canary was spawned despite missing clearance: %v", err)
	}

	// Negative: archive replay must be rejected before spawning Python.
	k := testkeys.New(t)
	snap, err := novelty.ResolveTargetSnapshot(chal, novelty.Lean)
	if err != nil {
		t.Fatal(err)
	}
	archPath := filepath.Join(tmp, "archive.json")
	am := novelty.ArchiveManifest{
		SchemaVersion: 3,
		Entries:       []novelty.ArchiveEntry{{ChallengeSHA256: snap.Digest(), TargetDecl: "ok_t"}},
	}
	testkeys.Write(t, archPath, novelty.ArchiveEnvelope{
		Manifest:  am,
		Signature: testkeys.SignArchive(k.Priv["owner"], am),
	})
	archCfg := k.Config
	archCfg.ClearancePath = ""
	archCfg.ReplayArchive = true
	archCfg.ArchiveManifest = archPath
	if _, err := Compress(context.Background(), CompressOptions{
		Clearance: archCfg,
		Challenge: chal,
		Solution:  sol,
		Target:    "ok_t",
		Out:       out,
		Track:     "track0",
		ProblemID: "comp-arch",
		PythonBin: canary,
	}); err == nil {
		t.Fatal("expected Compress to reject archive_replay clearance")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("Python canary was spawned on archive_replay clearance: %v", err)
	}

	// Positive: valid Ed25519 clearance invokes Python cleanly.
	r := testkeys.Lean(t, chal, "ok_t", "comp-pos")
	res, err := Compress(context.Background(), CompressOptions{
		Clearance: r.Config,
		Challenge: chal,
		Solution:  sol,
		Target:    "ok_t",
		Out:       out,
		Track:     r.Track,
		ProblemID: r.ProblemID,
		PythonBin: canary,
	})
	if err != nil || !res.Verified {
		t.Fatalf("expected Compress to succeed with valid clearance, got res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected Python canary to execute with valid clearance: %v", err)
	}
}
