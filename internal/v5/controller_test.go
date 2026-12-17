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
