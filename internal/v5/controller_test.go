package v5

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/v5/oracle"
)

// A Go test process is built from the working tree. Only this test harness
// supplies the stamp of its disposable local checkout to the interpreter.
func snapshotBuild(sha string) *debug.BuildInfo {
	return &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs", Value: "git"},
		{Key: "vcs.revision", Value: sha},
		{Key: "vcs.modified", Value: "false"},
	}}
}

func executeFixture(ctx context.Context, args []string, clock func() time.Time, sha string) (Result, error) {
	return execute(ctx, args, clock, snapshotBuild(sha))
}

func TestControllerBuildRevision(t *testing.T) {
	sha := strings.Repeat("a", 40)
	if revision, err := buildRevision(snapshotBuild(sha)); err != nil || revision != sha {
		t.Fatalf("clean stamp: %q %v", revision, err)
	}
	invalid := func(info *debug.BuildInfo) {
		t.Helper()
		if got, err := buildRevision(info); err == nil || got != "" {
			t.Fatal("accepted invalid build metadata", info)
		}
	}
	invalid(nil)
	invalid(&debug.BuildInfo{})
	invalid(snapshotBuild(strings.Repeat("0", 40)))
	for i, bad := range []string{"hg", sha[:12], "true"} {
		info := snapshotBuild(sha)
		info.Settings[i].Value = bad
		invalid(info)
		info = snapshotBuild(sha)
		info.Settings = slices.Delete(info.Settings, i, i+1)
		invalid(info)
		info = snapshotBuild(sha)
		info.Settings = append(info.Settings, info.Settings[i])
		invalid(info)
	}
	state := filepath.Join(t.TempDir(), "state")
	args := []string{"freeze", "--state", state, "--spec", "missing", "--sha", sha}
	for _, info := range []*debug.BuildInfo{nil, snapshotBuild(strings.Repeat("b", 40))} {
		if result, err := execute(t.Context(), args, time.Now, info); err == nil || result.Status != "BUILD_REJECTED" || result.PublicationEligible {
			t.Fatalf("freeze with missing or mismatched stamp: %+v %v", result, err)
		}
	}
	for _, action := range []string{"run", "replay", "review", "gate"} {
		args := []string{action, "--state", state, "--pin", emptyHead, "--id", "example"}
		if action == "review" {
			args = append(args, "--receipt", "missing")
		}
		if result, err := execute(t.Context(), args, time.Now, nil); err == nil || result.Status != "BUILD_REJECTED" || result.PublicationEligible {
			t.Fatalf("%s without a build stamp: %+v %v", action, result, err)
		}
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("invalid build created a ledger")
	}
}

func TestProposalIdentity(t *testing.T) {
	for _, pair := range [][2]string{
		{`{"early":[-0]}`, `{"early":[0]}`},
		{`{ "text": "-0", "a": [-0, -0, 9007199254740993] }`, `{"a":[0,0,9007199254740993],"text":"-0"}`},
		{`{"-0":[-0,9223372036854775807,-9223372036854775808]}`, `{"-0":[0,9223372036854775807,-9223372036854775808]}`},
	} {
		got, err := proposalIdentity([]byte(pair[0]))
		if err != nil || got.Raw != oracle.SHA([]byte(pair[0])) || got.Key != oracle.SHA([]byte(pair[1])) || got.Key == got.Raw {
			t.Fatalf("unexpected dispatch identity %q: %+v %v", pair[0], got, err)
		}
	}
}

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

func TestStrictCLI(t *testing.T) {
	for _, args := range [][]string{
		nil, {"extend"}, {"history"}, {"history", "--state", "s", "--head", "bad"},
		{"run", "--state", "s", "--pin", emptyHead, "--id", "../x"},
		{"freeze", "--state", "s", "--spec", "p", "--sha", "HEAD"},
		{"replay", "--id", "a", "--pin", emptyHead, "--state", "s", "--resume"},
		{"gate", "--id", "a", "--pin", emptyHead, "--state", "s", "--accept"},
		{"run", "--id", "a", "--pin", emptyHead, "--state", "s", "--id", "b"},
	} {
		if r, err := Execute(t.Context(), args); err == nil || r.Status != "ARGUMENT_REJECTED" || r.PublicationEligible {
			t.Errorf("accepted %v: %+v", args, r)
		}
	}
	// A promoted bytes.Buffer.ReadFrom would bypass the Write limit.
	var capture boundedOutput
	reader := struct{ io.Reader }{bytes.NewReader(make([]byte, (1<<20)+1))}
	if _, err := io.Copy(&capture, reader); err == nil {
		t.Error("oversize command output was accepted")
	}
}

func TestAbsoluteInterpreter(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	launcher := filepath.Join(dir, "python3")
	if err := os.Symlink(python, launcher); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	output, err := commandAt(t.Context(), t.TempDir(), "python3", "-B", "-P", "-c", "import sys; print(sys.executable)")
	if err != nil || strings.TrimSpace(string(output)) != launcher {
		t.Fatalf("private launcher lost when child PATH was scrubbed: %q %v", output, err)
	}
}

func TestLedgerIsolation(t *testing.T) {
	temp := t.TempDir()
	state := filepath.Join(temp, "state")
	open := func() *ledger {
		t.Helper()
		l, err := openLedger(state, "", true)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := open()
	if _, err := openLedger(state, "", true); err == nil {
		t.Fatal("concurrent writer admitted")
	}
	// Simulate a crash between object publication and the first HEAD update.
	if _, err := l.put("uncommitted"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.put(map[string]any{"null": nil}); err == nil {
		t.Fatal("invalid event committed")
	}
	l.close()
	l = open()
	f := frozen{Problem: problem{Authors: []string{"human"}, Conditions: []byte(`{}`)}, Screen: priorityReport{Leads: []string{}}, Authors: []string{"human"}}
	digest, err := l.record("FROZEN", "", f)
	if err != nil {
		t.Fatal(err)
	}
	head := l.head
	if _, err := l.record("SEARCHING", "case", "intent"); err != nil {
		t.Fatal(err)
	}
	last := l.head
	l.close()
	if _, err := openLedger(state, head, false); err == nil {
		t.Fatal("stale checkpoint admitted")
	}
	checkpoint := filepath.Join(state, "HEAD")
	if err := os.Chmod(checkpoint, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(checkpoint, []byte(head), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openLedger(state, last, false); err == nil {
		t.Fatal("rolled-back ledger admitted")
	}
	name := filepath.Join(state, digest+".json")
	if err := os.Chmod(name, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openLedger(state, "", true); err == nil {
		t.Fatal("changed frozen content admitted")
	}
	alias := filepath.Join(temp, "alias")
	if err := os.Symlink(state, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := openLedger(filepath.Join(alias, "child"), "", true); err == nil {
		t.Fatal("symbolic link parent accepted")
	}
	if _, err := os.Stat(filepath.Join(state, "child")); !os.IsNotExist(err) {
		t.Fatal("created state through a symbolic link")
	}
	if _, err := readInput(alias); err == nil {
		t.Fatal("accepted symbolic link input")
	}
	if _, err := openLedger(filepath.Join(".", "STATE"), "", true); err == nil {
		t.Fatal("checkout state accepted")
	}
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
