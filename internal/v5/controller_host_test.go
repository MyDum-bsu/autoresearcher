//go:build host_lean

package v5

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/v5/oracle"
)

// Use a clean local snapshot. The test suite never stages, commits or touches
// the operator's checkout, including while this module is under development.
func offlineFixture(t *testing.T) (repo, state, sha string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	tree := filepath.Join(temp, "checkout")
	cmd := exec.CommandContext(t.Context(), "git", "-c", "protocol.allow=never", "-c", "protocol.file.allow=always", "clone", "--quiet", "--local", "--no-hardlinks", repo, tree)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local snapshot: %v (%s)", err, log)
	}
	t.Chdir(tree)
	out, err := command(t.Context(), "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return repo, filepath.Join(temp, "state"), strings.TrimSpace(string(out))
}

func TestPriorityControl(t *testing.T) {
	repo, _, _ := offlineFixture(t)
	f, err := describe(t.Context(), filepath.Join(repo, "examples/v5/discrete.json"))
	if err != nil || f.Screen.Verdict != "OFFLINE_ONLY" {
		t.Fatalf("screen: %+v %v", f.Screen, err)
	}
	row := &f.Problem.Priority.Comparisons[0]
	check := func(want string) {
		t.Helper()
		report, err := screen(f.Problem, f.Pin)
		if err != nil || report.Verdict != want {
			t.Fatalf("wanted %s, got %+v %v", want, report, err)
		}
	}
	row.Assumptions, row.Conclusion = "yes", "yes"
	check("SCOOPED")
	row.Conclusion = "unknown"
	check("UNKNOWN")
	row.Conclusion = "no"
	row.SHA256 = oracle.SHA([]byte("stale"))
	check("UNKNOWN")
	// A known partition beats this exact target, even with all self-declared
	// comparison data removed. Similar titles alone cannot decide a claim.
	f.Problem.Priority = priority{}
	f.Problem.Conditions = []byte(`{"bound":2,"kind":"discrete","half_size":3}`)
	f.Pin, err = f.Problem.check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check("SCOOPED")
	f.Problem.Conditions = []byte(`{"bound":1,"kind":"discrete","half_size":3}`)
	f.Pin, err = f.Problem.check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check("UNKNOWN")
}

func TestTrackedSnapshot(t *testing.T) {
	_, _, sha := offlineFixture(t)
	if err := checkout(t.Context(), sha); err != nil {
		t.Fatal(err)
	}
	// An ignored import with a stale bytecode extension must not enter a
	// checkout that executes the historical controls.
	if err := os.WriteFile("sitecustomize.pyc", []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := inspectTree(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "sitecustomize.pyc")); !os.IsNotExist(err) {
		t.Fatal("copied ignored import")
	}
	if _, err := os.Stat(filepath.Join(dst, "verification/falsifiers/battery_t1_t7.py")); err != nil {
		t.Fatal(err)
	}
	if err := checkout(t.Context(), strings.Repeat("0", 40)); err == nil {
		t.Fatal("wrong SHA accepted")
	}
	if _, err := command(t.Context(), "git", "update-index", "--assume-unchanged", "AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("AGENTS.md", []byte("hidden mutation"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkout(t.Context(), sha); err == nil {
		t.Fatal("hidden change accepted")
	}
}

func TestFalsificationFirst(t *testing.T) {
	repo, state, sha := offlineFixture(t)
	work := t.TempDir()
	var pin, head string
	call := func(want string, args ...string) Result {
		t.Helper()
		args = append(args, "--state", state)
		if head != "" {
			args = append(args, "--head", head)
		}
		got, err := executeFixture(t.Context(), args, time.Now, sha)
		if got.Status != want || (err != nil) != strings.HasSuffix(want, "_REJECTED") || got.PublicationEligible {
			t.Fatalf("%s: wanted %s, got %s %s %v", args[0], want, got.Status, got.Reason, err)
		}
		if err == nil {
			pin, head = got.PinSHA256, got.HeadSHA256
		}
		return got
	}
	example := func(name string) string { return filepath.Join(repo, "examples/v5", name+".json") }
	write := func(data string) string {
		t.Helper()
		path := filepath.Join(work, "input.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	revise := func(path string) Result {
		t.Helper()
		return call("FROZEN", "freeze", "--sha", sha, "--spec", path, "--parent", pin, "--reason", "Check a different finite threshold or comparison")
	}
	parent := call("FROZEN", "freeze", "--sha", sha, "--spec", example("opr14-refuted"))
	wrongBuild := oracle.SHA([]byte(sha))[:40]
	args := []string{"run", "--state", state, "--head", head, "--pin", pin, "--id", "wrong-build"}
	if got, err := executeFixture(t.Context(), args, time.Now, wrongBuild); err == nil ||
		got.Status != "PIN_REJECTED" || got.HeadSHA256 != head || got.PublicationEligible {
		t.Fatalf("run with different build revision: %+v %v", got, err)
	}
	badPath := filepath.Join(work, "absent")
	refuted := call("REFUTED", "run", "--pin", pin, "--id", "first", "--candidate", badPath)
	if refuted.Attack.Cases != 15 || refuted.Evidence.Kind != "COUNTEREXAMPLE" || refuted.CandidateSHA256 != oracle.SHA(refuted.Evidence.Certificate) {
		t.Fatalf("incorrect refutation: %+v", refuted)
	}
	replayed := call("REPLAYED", "replay", "--pin", pin, "--id", "first")
	if replayed.Subject.Kind != "COUNTEREXAMPLE" || !sameJSON(refuted.Evidence, replayed.Evidence) {
		t.Fatal("refutation changed")
	}
	call("HOLD_POLICY", "gate", "--pin", pin, "--id", "first")
	call("FREEZE_REJECTED", "freeze", "--sha", sha, "--spec", example("opr14"))
	call("RUN_REJECTED", "run", "--pin", pin, "--id", "second")
	data, err := os.ReadFile(example("opr14"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(data), `["openai"]`, `["google"]`, 1)
	unknown := strings.Replace(body, `"prior_implies_conclusion": "no"`, `"prior_implies_conclusion": "unknown"`, 1)
	change := revise(write(unknown))
	if !slices.Contains(change.ChangedFields, "/problem/conditions/bound") || change.PinSHA256 == parent.PinSHA256 {
		t.Fatalf("missing condition diff: %+v", change)
	}
	call("PIN_REJECTED", "replay", "--pin", parent.PinSHA256, "--id", "first")
	call("HOLD_PRIORITY", "run", "--pin", pin, "--id", "missing", "--candidate", badPath)
	known := strings.Replace(body, `"prior_implies_conclusion": "no"`, `"prior_implies_conclusion": "yes"`, 1)
	revise(write(known))
	call("SCOOPED", "run", "--pin", pin, "--id", "known", "--candidate", badPath)
	revise(write(body))
	call("HOLD_INVALID_PROPOSAL", "run", "--pin", pin, "--id", "invalid", "--candidate", write(`{"early":[0]}`))
	call("HOLD_DUPLICATE_ATTEMPT", "run", "--pin", pin, "--id", "repeat", "--candidate", write(`{ "early": [0] }`))
	call("HOLD_DUPLICATE_ATTEMPT", "run", "--pin", pin, "--id", "negative-zero", "--candidate", write(`{"early":[-0]}`))
	const valid = `{"early":[1]}`
	// Simulate a crash after dispatch. Rebinding the resumed candidate is
	// forbidden, as is laundering the interruption through a new ID.
	l, err := openLedger(state, head, false)
	if err != nil {
		t.Fatal(err)
	}
	var f frozen
	if err := l.get(pin, &f); err != nil {
		t.Fatal(err)
	}
	if _, err = l.record("SEARCHING", "pending", intent{Nonce: "test-recovery", External: true}); err != nil {
		t.Fatal(err)
	}
	rejectBeforeDispatch := func(path string) {
		t.Helper()
		before := l.head
		if _, err := l.run(t.Context(), options{id: "pending", resume: true, candidate: path}, f); err == nil || l.head != before {
			t.Fatal("recovery with incompatible inputs advanced a pending attempt")
		}
	}
	rejectBeforeDispatch("")
	checked, err := l.attack(t.Context(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.record("ATTACKED", "pending", checked); err != nil {
		t.Fatal(err)
	}
	rejectBeforeDispatch("")
	rejectBeforeDispatch(badPath)
	rejectBeforeDispatch(write("{"))
	rejectBeforeDispatch(write(`{"early":[0]}`))
	digest := oracle.SHA([]byte(valid))
	if _, err = l.record("PROVING", "pending", dispatch{digest, digest}); err != nil {
		t.Fatal(err)
	}
	head = l.head
	l.close()
	call("RUN_REJECTED", "run", "--pin", pin, "--id", "abandoned")
	rejectResume := func(flags ...string) {
		t.Helper()
		args := []string{"run", "--pin", pin, "--id", "pending", "--resume"}
		rejected := call("RUN_REJECTED", append(args, flags...)...)
		if rejected.HeadSHA256 != head {
			t.Fatalf("bad resume consumed the dispatch: %+v", rejected)
		}
	}
	rejectResume()
	rejectResume("--candidate", badPath)
	for _, bad := range []string{"", "{", `{"early":[2]}`, `{ "early":[1] }`, `{"early":[0]}`} {
		rejectResume("--candidate", write(bad))
	}
	call("RUN_REJECTED", "run", "--pin", pin, "--id", "still-pending")
	success := call("EVIDENCED", "run", "--pin", pin, "--id", "pending", "--resume", "--candidate", write(valid))
	if success.Evidence.Kind != "EXACT_BOUND" || success.CandidateSHA256 != digest {
		t.Fatal("candidate mismatch")
	}
	// A mismatched dispatch must fail even if the mathematical observation
	// can be independently verified. Mutate only this in-memory projection.
	l, err = openLedger(state, head, false)
	if err != nil {
		t.Fatal(err)
	}
	var otherProposal string
	for i, event := range l.events {
		if event.Kind != "PROVING" || event.Pin != pin {
			continue
		}
		switch event.RunID {
		case "invalid":
			otherProposal = event.Object
		case "pending":
			if otherProposal == "" || otherProposal == event.Object {
				t.Fatal("missing alternate dispatch")
			}
			l.events[i].Object = otherProposal
		}
	}
	if _, err := l.audit(t.Context(), options{action: "replay", id: "pending"}, f); err == nil || l.head != head {
		t.Fatal("replayed a different dispatch")
	}
	l.close()
	write("the external file has changed")
	call("HOLD_REPLAY", "gate", "--pin", pin, "--id", "pending")
	fresh := call("REPLAYED", "replay", "--pin", pin, "--id", "pending")
	second := call("REPLAYED", "replay", "--pin", pin, "--id", "pending")
	if !sameJSON(fresh.Subject, second.Subject) || fresh.Subject.CandidateSHA256 != digest ||
		!slices.Equal(fresh.Subject.Authors, []string{"google", "openai"}) || !sameJSON(success.Evidence, fresh.Evidence) {
		t.Fatalf("unstable or incomplete subject: %+v", fresh.Subject)
	}
	call("HOLD_SCOPE", "gate", "--pin", pin, "--id", "pending")
	log := call("HISTORY", "history")
	calibrations, conformance := 0, 0
	attacks := map[string]bool{}
	for _, e := range log.History {
		switch e.Kind {
		case "CALIBRATED":
			calibrations++
		case "CONFORMANT":
			conformance++
		case "ATTACKED":
			attacks[e.RunID] = true
		case "PROVING":
			if !attacks[e.RunID] || e.RunID == "first" || e.RunID == "known" || e.RunID == "missing" || e.RunID == "repeat" {
				t.Fatalf("early or repeated proof attempt: %+v", e)
			}
		}
	}
	if calibrations != 1 || conformance != 1 {
		t.Fatalf("expected one pinned calibration of each kind, got %d and %d", calibrations, conformance)
	}
	name := filepath.Join(state, success.ResultSHA256+".json")
	if err := os.Chmod(name, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(`{"forged":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	call("STATE_REJECTED", "gate", "--pin", pin, "--id", "pending")
}
