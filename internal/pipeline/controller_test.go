package pipeline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/v6/verifier"
)

func proofOptions(r *runfixture.Run, command string) ProofOptions {
	return ProofOptions{RunDir: r.Dir, PolicyPath: r.K.Config.PolicyPath, WorkerCmd: command, PollInterval: 5 * time.Millisecond}
}

const runaway = `set -eu
trap '' TERM
echo $$ > leader
sleep 120 & echo $! > child
wave() {
    printf '{"waves_completed":%d}' "$1" > wave.tmp
    mv wave.tmp 04_proof/wave_state.json
}
`

func dead(t *testing.T, r *runfixture.Run) {
	t.Helper()
	for _, file := range []string{"leader", "child"} {
		pid, err := strconv.Atoi(strings.TrimSpace(string(load(t, r.Path(file)))))
		must(t, err)
		deadline := time.Now().Add(time.Second)
		for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			// A sandbox PID 1 need not reap a killed grandchild immediately.
			stat, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
			if strings.Contains(string(stat), ") Z ") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s process %d still live", file, pid)
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func expectStop(t *testing.T, r *runfixture.Run, meta RunMeta, err error) GuardState {
	t.Helper()
	want := exhausted
	if r.P.Mode == admission.Moonshot {
		want = barrier
	}
	if !errors.Is(err, ErrGuardStop) || meta.Status != want || meta != artifact[RunMeta](t, r, metaPath) {
		t.Fatalf("incorrect guard result: %+v, %v", meta, err)
	}
	dead(t, r)
	checkedProof(t, r)
	assertAbsent(t, r.Path(auditPath))
	return artifact[GuardState](t, r, guardPath)
}

func TestPollTicksNeverChargeAndWallKillsGroup(t *testing.T) {
	t.Parallel()
	r := sample(t)
	moonshot(t, r)
	cmd := runaway + `echo 'theorem unfinished : True := by sorry' > 04_proof/Solution/Main.lean
sleep 0.1
grep -q '"waves_completed":0' 04_proof/guard_state.json
grep -q '"consecutive_stall_waves":0' 04_proof/guard_state.json
touch survived_polls
wait`
	o := proofOptions(r, cmd)
	o.TelemetryDB = filepath.Join(t.TempDir(), "guard.db")
	start := time.Now()
	m, err := proofRun(t.Context(), o, verifier.Verify, 400*time.Millisecond)
	if time.Since(start) < 400*time.Millisecond {
		t.Fatal("wall limit charged prematurely")
	}
	g := expectStop(t, r, m, err)
	if g.WavesCompleted != 0 || g.ConsecutiveStallWaves != 0 || m.WavesUsed != 0 {
		t.Fatal(g)
	}
	must(t, fileExists(r.Path("survived_polls")))
	assertAbsent(t, strings.TrimSuffix(o.TelemetryDB, ".db")+".jsonl")
	report := string(load(t, r.Path(barrierPath)))
	for _, want := range []string{"elapsed:", "waves_used: 0", "sorry_count: 1", "forbidden:", "last_verifier_failure_code:", "last_verifier_failure_detail:"} {
		if !strings.Contains(report, want) {
			t.Fatal(report)
		}
	}
}

func fileExists(path string) error {
	_, err := os.Stat(path)
	return err
}

func TestConfirmedWavesResetStallAndStreamTelemetry(t *testing.T) {
	t.Parallel()
	r := sample(t)
	r.P.BudgetCap.MaxWaves = 3
	admit(t, r)
	must(t, os.MkdirAll(r.Path(solutionDir), 0700))
	r.Put(t, mainPath, []byte("sorry sorry sorry"))
	cmd := runaway + `wave 1
until grep -q '"waves_completed":1' 04_proof/guard_state.json; do sleep 0.01; done
wave 1
sleep 0.1
grep -q '"consecutive_stall_waves":1' 04_proof/guard_state.json
echo 'sorry sorry' > main.tmp
mv main.tmp 04_proof/Solution/Main.lean
wave 2
until grep -q '"waves_completed":2' 04_proof/guard_state.json; do sleep 0.01; done
grep -q '"consecutive_stall_waves":0' 04_proof/guard_state.json
wave 3
wait`
	o := proofOptions(r, cmd)
	o.TelemetryDB = filepath.Join(t.TempDir(), "guard.db")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	m, err := ProofRun(ctx, o)
	g := expectStop(t, r, m, err)
	if g != (GuardState{WavesCompleted: 3, ConsecutiveStallWaves: 1, BestSorryCount: 2}) {
		t.Fatalf("wrong wave accounting %+v", g)
	}
	assertAbsent(t, r.Path(barrierPath))
	db, err := sql.Open("sqlite", o.TelemetryDB)
	must(t, err)
	defer db.Close()
	var events string
	must(t, db.QueryRow(`SELECT group_concat(source || ':' || wave || ':' || sorry_before || '>' || sorry_after, ',' ORDER BY id) FROM lemma_events`).Scan(&events))
	if events != "proof_guard:1:3>3,proof_guard:2:3>2,proof_guard:3:2>2" {
		t.Fatal(events)
	}
}

func TestStallPreservesAgentBarrier(t *testing.T) {
	t.Parallel()
	r := sample(t)
	moonshot(t, r)
	cmd := runaway + `echo 'Unresolved dependency.' > 04_proof/BARRIER_REPORT.md
wave 1
wait`
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	m, err := ProofRun(ctx, proofOptions(r, cmd))
	g := expectStop(t, r, m, err)
	if g.ConsecutiveStallWaves != 1 || g.WavesCompleted != 1 || string(load(t, r.Path(barrierPath))) != "Unresolved dependency.\n" {
		t.Fatal(g)
	}
}

func TestVerifierCannotBlockEnforcement(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"waves", "wall"} {
		t.Run(limit, func(t *testing.T) {
			r := sample(t)
			moonshot(t, r)
			cmd := runaway + "printf %s " + shellArg(solution) + " > " + mainPath + "\n"
			if limit == "waves" {
				cmd += "until test -f checking; do sleep 0.01; done\nwave 1\n"
			}
			var called atomic.Bool
			verify := func(ctx context.Context, opts verifier.Options) (verifier.Receipt, error) {
				called.Store(true)
				if err := os.WriteFile(r.Path("checking"), nil, 0600); err != nil {
					return verifier.Receipt{}, err
				}
				<-ctx.Done()
				return verifier.Receipt{}, ctx.Err()
			}
			m, err := proofRun(t.Context(), proofOptions(r, cmd+"wait"), verify, 450*time.Millisecond)
			g := expectStop(t, r, m, err)
			if !called.Load() || (limit == "waves") != (g.WavesCompleted == 1) {
				t.Fatal(g)
			}
		})
	}
}

func TestEarlyProofUsesVerifierAndTerminates(t *testing.T) {
	t.Parallel()
	r := sample(t)
	admit(t, r)
	o := proofOptions(r, runaway+"printf %s "+shellArg(solution)+" > "+mainPath+"\nwait")
	o.LeanRoot = t.TempDir()
	var calls atomic.Int32
	verify := func(ctx context.Context, opts verifier.Options) (verifier.Receipt, error) {
		calls.Add(1)
		if opts.LeanRoot != o.LeanRoot || opts.SolutionPath != r.Path(solutionDir) || opts.Clearance.ReplayArchive || opts.TargetDecl != r.P.TargetDecl {
			return verifier.Receipt{}, errors.New("bad options")
		}
		_, err := opts.Preflight(ctx)
		return verified(r), err
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	m, err := proofRun(ctx, o, verify, time.Minute)
	must(t, err)
	if m.Status != proved || m.WavesUsed != 0 || calls.Load() != 1 {
		t.Fatal(m, calls.Load())
	}
	dead(t, r)
	runCheck(t, r, 5, 0, "")
	if _, err := ProofRun(ctx, o); err == nil {
		t.Fatal("reused a finished run")
	}
}

func TestVerifierFailureIsNotProof(t *testing.T) {
	t.Parallel()
	r := sample(t)
	moonshot(t, r)
	cmd := runaway + `echo 'def stub := 0' > 04_proof/Solution/Main.lean
wait`
	var calls atomic.Int32
	verify := func(context.Context, verifier.Options) (verifier.Receipt, error) {
		calls.Add(1)
		return verifier.Receipt{Status: "rejected", FailureCode: "STATEMENT_DRIFT", FailureDetail: "missing theorem"}, errors.New("reject")
	}
	m, err := proofRun(t.Context(), proofOptions(r, cmd), verify, 300*time.Millisecond)
	expectStop(t, r, m, err)
	text := string(load(t, r.Path(barrierPath)))
	if calls.Load() != 1 || !strings.Contains(text, "STATEMENT_DRIFT") || !strings.Contains(text, "missing theorem") {
		t.Fatal(calls.Load(), text)
	}
}

func TestWorkerFailuresAndAdmissionFence(t *testing.T) {
	t.Parallel()
	r := sample(t)
	o := proofOptions(r, "touch started")
	r.P.StructuredCriteria.PublicationFit.Score--
	r.WriteProblem(t)
	card, err := admission.Admit(r.Dir, r.K.Config.PolicyPath)
	must(t, err)
	if _, err := ProofRun(t.Context(), o); err == nil {
		t.Fatal("HOLD launched")
	}
	card.Verdict = admission.Admitted
	testkeys.Write(t, r.Path(admission.ScorecardPath), card)
	if _, err := ProofRun(t.Context(), o); err == nil {
		t.Fatal("forged admission launched")
	}
	assertAbsent(t, r.Path("started"), r.Path(proofDir))
	r.P.StructuredCriteria.PublicationFit.Score++
	admit(t, r)
	must(t, os.Symlink(t.TempDir(), r.Path(proofDir)))
	if _, err := ProofRun(t.Context(), o); err == nil {
		t.Fatal("unsafe output path")
	}
	assertAbsent(t, r.Path("started"))
	for _, cmd := range []string{"exit 1", `echo '{"waves_completed":-1}' > 04_proof/wave_state.json; exec sleep 30`} {
		f := sample(t)
		admit(t, f)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		_, err := ProofRun(ctx, proofOptions(f, cmd))
		cancel()
		if err == nil || errors.Is(err, ErrGuardStop) || errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		assertAbsent(t, f.Path(metaPath))
	}
}

func TestHerdrTransport(t *testing.T) {
	// Exercise the actual launch/monitor/keep/kill argv without contacting Herdr.
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HC_TEST", bin)
	must(t, os.WriteFile(filepath.Join(bin, "hc-space"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$HC_TEST/start\"\n"), 0700))
	must(t, os.WriteFile(filepath.Join(bin, "hc"), []byte(`#!/bin/sh
printf '%s\n' "$*" >> "$HC_TEST/commands"
if [ "$1" = get ]; then
    printf '%s\n' '{"state":"live","turn":1,"status":{"state":"idle"}}'
fi
`), 0700))
	for _, family := range []string{"google", "openai"} {
		r := sample(t)
		if family == "openai" {
			r.P.ProverFamily, r.P.ProverModel, r.P.ReviewerFamily = family, "gpt-6.3-astra-persistent", "google"
			r.Rebind(t)
		}
		moonshot(t, r)
		o := proofOptions(r, "")
		o.LeanRoot = "lean directory"
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		m, err := ProofRun(ctx, o)
		cancel()
		if !errors.Is(err, ErrGuardStop) || m.Status != barrier || m.WavesUsed != 1 {
			t.Fatal(m, err)
		}
		start := strings.Split(strings.TrimSpace(string(load(t, filepath.Join(bin, "start")))), "\n")
		if len(start) != 8 || start[0] != "Autoresearcher" || start[1] != "--bg" || start[5] != r.Dir || start[6] != r.P.WorkerTemplate() {
			t.Fatal(start)
		}
		for _, arg := range []string{`/goal --wall 1m --waves 3 --no-progress 1 --verify "`, " verify ", "--lean-root", "--clearance-policy", r.P.TargetDecl, "--solution"} {
			if !strings.Contains(start[7], arg) {
				t.Fatal(start[7])
			}
		}
		commands := string(load(t, filepath.Join(bin, "commands")))
		if !strings.HasSuffix(commands, "get --json "+start[3]+"\nkeep --off "+start[3]+"\nkill "+start[3]+"\n") {
			t.Fatal(commands)
		}
	}
}
