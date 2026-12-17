package pipeline

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/v6/verifier"
)

const mockHC = `#!/bin/sh
set -eu
printf '%s\n' "$1" >> "$HC_TEST/commands"
IFS= read -r name < "$HC_TEST/name" || :
case "$1" in
wait)
    test "$2 $3 $4" = "--timeout 150 $name"
    printf '%s' "$3" > "$HC_TEST/wait-timeout" ;;
send)
    test "$#" = 3 && test "$2" = "$name" || exit 2
    printf '%s' "$3" > "$HC_TEST/goal"
    if test -f "$HC_TEST/proof"; then cp "$HC_TEST/proof" "$HC_MAIN"; fi
    printf '%s\n' '{"type":"compaction","details":{"source":"pi-persistent-wave","version":1,"snapshot":{"goal":{"status":"active","currentWave":2}}}}' > "$HC_SESSION/new.jsonl"
    ;;
get)
    test "$2" = '--json'
    if test -f "$HC_TEST/goal"; then
        printf '%s\n' "$HC_REPLY"
    else
        printf '%s\n' "$HC_STARTUP"
    fi ;;
keep) test "$2" = '--off'; exit "$HC_STOP" ;;
kill) exit "$HC_STOP" ;;
*) exit 2 ;;
esac
`

func fakeHerdr(t *testing.T, cwd string, fallback bool) string {
	t.Helper()
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HC_TEST", bin)
	t.Setenv("HC_STOP", "0")
	t.Setenv("HC_MAIN", filepath.Join(cwd, mainPath))
	t.Setenv("HC_STARTUP", `{"state":"live","turn":7,"status":{"state":"idle"}}`)
	t.Setenv("HC_REPLY", `{"state":"live","turn":7,"status":{"state":"working"}}`)
	dir := filepath.Join(home, ".pi/agent/sessions", "--"+strings.ReplaceAll(cwd[1:], "/", "-")+"--")
	t.Setenv("HC_SESSION", dir)
	must(t, os.MkdirAll(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, "old.jsonl"), []byte("invalid prior session\n"), 0600))
	must(t, os.WriteFile(filepath.Join(bin, "hc"), []byte(mockHC), 0700))
	spaceDir := bin
	if fallback {
		spaceDir = filepath.Join(home, ".local/bin")
		must(t, os.MkdirAll(spaceDir, 0700))
	}
	must(t, os.WriteFile(filepath.Join(spaceDir, "hc-space"), []byte(`#!/bin/sh
set -eu
echo start >> "$HC_TEST/commands"
printf '%s\n' "$@" > "$HC_TEST/start"
printf '%s' "$4" > "$HC_TEST/name"
`), 0700))
	return bin
}

func checkDelivery(t *testing.T, r *runfixture.Run, bin, leanRoot string) {
	t.Helper()
	start := strings.Split(strings.TrimSpace(string(load(t, filepath.Join(bin, "start")))), "\n")
	name := string(load(t, filepath.Join(bin, "name")))
	if len(name) > 32 || !regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`).MatchString(name) {
		t.Fatal(name)
	}
	want := []string{"Autoresearcher", "--bg", "--name", name, "--cwd", r.Dir, r.P.WorkerTemplate()}
	if !slices.Equal(start, want) {
		t.Fatal("template launch must be task-free", start)
	}
	if trace := string(load(t, filepath.Join(bin, "commands"))); trace != "start\nwait\nget\nsend\nget\nkeep\nkill\n" {
		t.Fatal(trace)
	}
	goal := string(load(t, filepath.Join(bin, "goal")))
	if !strings.HasPrefix(goal, `/goal --wall 1m --waves 3 --no-progress 1 --verify "`) {
		t.Fatal(goal)
	}
	args := parseVerifierArgs(t, goal)
	for flag, value := range map[string]string{"--lean-root": leanRoot, "--clearance-policy": r.K.Config.PolicyPath, "--solution": r.Path(solutionDir), "--target": r.P.TargetDecl} {
		i := slices.Index(args, flag)
		if i < 0 || i+1 >= len(args) || args[i+1] != value {
			t.Fatal("argument failed PTY and shell round trip", flag, args)
		}
	}
}

func parseVerifierArgs(t *testing.T, goal string) []string {
	t.Helper()
	// pi-persistent decodes escaped backslashes and quotes inside --verify.
	_, raw, _ := strings.Cut(goal, "--verify ")
	raw, _, _ = strings.Cut(raw, " Prove the immutable")
	cmd, err := strconv.Unquote(raw)
	must(t, err)
	_, args, found := strings.Cut(cmd, " verify ")
	if !found {
		t.Fatal(cmd)
	}
	// Run only the argument parser, never the verifier executable or a model.
	out, err := exec.Command("/bin/sh", "-c", `set -- `+args+`; printf '%s\0' "$@"`).Output()
	must(t, err)
	return strings.Split(string(out), "\x00")
}

func TestGoalControls(t *testing.T) {
	r := sample(t)
	c := testController(t, r)
	for _, control := range []byte{'\r', '\n', 0, 0x1b, 3, 4, 7, '\t', 0x1f, 0x7f} {
		o := c.opts
		o.ProblemID = "problem" + string(control)
		if _, err := goalCommand(c.run, o); err == nil {
			t.Fatalf("accepted ASCII control %d", control)
		}
	}
}

func TestHerdrLaunchAfterTurnZeroDone(t *testing.T) {
	r := sample(t)
	bin := fakeHerdr(t, r.Dir, false)
	t.Setenv("HC_STARTUP", `{"state":"live","turn":0,"status":{"state":"done"}}`)
	h := herdr{hc: filepath.Join(bin, "hc"), name: "proof", baseline: -1}
	const goal = "/goal prove"
	must(t, h.launch(t.Context(), filepath.Join(bin, "hc-space"), testController(t, r).run, goal))
	seconds, err := strconv.Atoi(string(load(t, filepath.Join(bin, "wait-timeout"))))
	must(t, err)
	if seconds < 120 {
		t.Fatalf("hc wait timeout = %ds, want at least 120s for the template intro", seconds)
	}
	if h.baseline != 0 || string(load(t, filepath.Join(bin, "goal"))) != goal {
		t.Fatal("expected standalone goal delivery after turn 0 settled")
	}
}

func TestHerdrSettlement(t *testing.T) {
	for _, state := range []string{"idle", "done", "error"} {
		term := terminal{State: "live", Turn: new(4)}
		term.Status.State = state
		if term.settled(4) || !term.settled(3) {
			t.Fatal("settlement must follow delivery", state)
		}
	}
	for _, reply := range []string{
		`{"state":"finished"}`, `{"state":"exited"}`, `{"state":"live","turn":8,"status":{"state":"idle"}}`,
	} {
		t.Run(reply, func(t *testing.T) {
			r := sample(t)
			bin := fakeHerdr(t, r.Dir, false)
			t.Setenv("HC_REPLY", reply)
			if !strings.Contains(reply, "live") {
				t.Setenv("HC_STOP", "1")
			}
			must(t, os.WriteFile(filepath.Join(bin, "proof"), []byte(solution), 0600))
			c := testController(t, r)
			c.limit = 5 * time.Second
			c.verify = func(context.Context, verifier.Options) (verifier.Receipt, error) { return verified(r), nil }
			meta, err := c.execute(t.Context(), ProofOptions{PollInterval: time.Hour})
			must(t, err)
			if !c.worker.ended() || meta.Status != proved || meta.WavesUsed != 1 {
				t.Fatal(meta)
			}
			must(t, c.worker.stop())
			if strings.Count(string(load(t, filepath.Join(bin, "commands"))), "kill\n") != 1 {
				t.Fatal("cleanup was not idempotent")
			}
		})
	}
}

func TestHerdrPiTerminalClosesWorkingTUI(t *testing.T) {
	f := sample(t)
	fakeHerdr(t, f.Dir, false)
	c := testController(t, f)
	w, err := herdrWorker(t.Context(), c.run, c.opts)
	must(t, err)
	t.Cleanup(func() { must(t, w.stop()) })
	n, err := w.completed(t.Context())
	must(t, err)
	if n != 1 || w.ended() {
		t.Fatal("active goal settled prematurely", n)
	}
	appendJournal(t, filepath.Join(os.Getenv("HC_SESSION"), "new.jsonl"), goalRecord(2, "blocked"))
	n, err = w.completed(t.Context())
	must(t, err)
	if n != 2 || !w.ended() {
		t.Fatal("terminal goal left an idle worker", n)
	}
}

func TestHerdrStopRechecksLiveness(t *testing.T) {
	h := herdr{hc: filepath.Join(t.TempDir(), "hc"), name: "proof"}
	for _, tc := range []struct {
		response string
		ok       bool
	}{
		{`{"error":{"kind":"not_found"}}`, true}, {`{"state":"finished"}`, true}, {`{"state":"exited"}`, true},
		{`{"state":"live","turn":0}`, false}, {`{"error":{"kind":"transport"}}`, false}, {"invalid", false},
	} {
		script := fmt.Sprintf("#!/bin/sh\nif test \"$1\" = get; then echo '%s' >&2; fi\nexit 1\n", tc.response)
		must(t, os.WriteFile(h.hc, []byte(script), 0700))
		if err := h.stop(); (err == nil) != tc.ok {
			t.Fatal(tc.response, err)
		}
	}
}
