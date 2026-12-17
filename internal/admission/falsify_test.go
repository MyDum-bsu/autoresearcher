package admission

import (
	"bytes"
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/v6/tracks"
)

//go:embed testdata/runfixture/falsify.py
var goodScript string

func TestExactRunner(t *testing.T) {
	t.Parallel()
	r, err := checkCandidate(t.Context(), []byte(goodScript))
	if err != nil || !r.validSignal() || r.CheckedPoints != 10 || r.ScriptSHA256 != sha([]byte(goodScript)) || r.PythonBSHA256 != r.PythonBOSHA256 {
		t.Fatalf("signal %+v: %v", r, err)
	}
	// Publish a real runner result, without substituting any precomputed fields.
	root, err := openDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("03_falsify", 0700); err != nil {
		t.Fatal(err)
	}
	k := testkeys.New(t)
	i := intake{problem: Problem{RunID: "example", ProblemID: "square", ChallengeSHA256: sha([]byte("challenge"))}, policy: k.P}
	if err := root.WriteFile(ScriptPath, []byte(goodScript), 0600); err != nil {
		t.Fatal(err)
	}
	signed, err := i.sign(t.Context(), root, r, k.Priv["sweep"])
	if err != nil || !validReceipt(root, i.problem, i.policy) || !signed.validSignal() {
		t.Fatal("invalid signed signal", err)
	}
	if err := root.WriteFile(ScriptPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := i.sign(t.Context(), root, r, k.Priv["sweep"]); err == nil {
		t.Fatal("script changed during execution")
	}
	// Verify the receipt hashes independently against Python's lossless json.dumps.
	out, err := candidate(t.Context(), []byte(goodScript), candidateOptions{mode: "verify", challenge: strings.Repeat("9", 64)})
	if err != nil {
		t.Fatal(err)
	}
	v, err := verifyTrace(out, strings.Repeat("9", 64))
	if err != nil {
		t.Fatal(err)
	}
	const canonical = `import json,sys,hashlib
v=json.load(sys.stdin)
for item in (v,v["sample_points"]):
    print(hashlib.sha256(json.dumps(item,sort_keys=True,separators=(",",":")).encode()).hexdigest())`
	want, err := python(t.Context(), pythonOptions{dir: "/", stdin: out}, "-I", "-S", "-c", canonical)
	if err != nil || string(want) != sha(v.stdout)+"\n"+sha(v.points)+"\n" {
		t.Fatal("lossy integer canonicalization", err)
	}
}

func TestCannedAndInvalidScripts(t *testing.T) {
	t.Parallel()
	const twoBranches = `import json,sys
ok = "verify" in sys.argv
print(json.dumps(dict(challenge_nonce="fixed",survived=ok,counterexamples_found=int(not ok),exact_arithmetic=True,
    sample_points=[dict(id=str(i),lhs_num=i,lhs_den=1,rhs_num=i,rhs_den=1,residual_num=0,residual_den=1) for i in range(10)],
    witnesses=[] if ok else ["fixed"])))`
	for name, tc := range map[string][2]string{
		"constant":                  {goodScript, `print('{"survived":true}')`},
		"two branches":              {goodScript, twoBranches},
		"just echo nonce":           {"int(args.challenge_nonce, 16)", "1"},
		"just rename ids":           {"x = Fraction(seed + i, 3)", "x = Fraction(i,3); i = str(seed)+str(i)"},
		"different optimized":       {"id=str(i)", "id=str(i)+str(__debug__)"},
		"off by one beyond 2^53":    {"lhs_num=lhs.numerator", "lhs_num=lhs.numerator+1"},
		"denominator zero":          {"rhs_den=rhs.denominator", "rhs_den=0"},
		"residual denominator zero": {"residual_den=residual.denominator", "residual_den=0"},
		"float":                     {"residual_num=residual.numerator", "residual_num=0.0"},
		"exponent":                  {"residual_num=residual.numerator", `residual_num="0e3"`},
		"duplicate ids":             {"id=str(i)", `id="same"`},
		"empty ids":                 {"id=str(i)", `id=" "`},
		"short grid":                {"range(10)", "range(9)"},
		"inflated count":            {"checked_points=len(points)", "checked_points=30"},
		"no variation":              {"seed + i", "seed"},
		"wrong survivor":            {"survived=not witnesses", "survived=False"},
		"counterexample":            {"counterexamples_found=len(witnesses)", "counterexamples_found=1"},
		"not exact":                 {"exact_arithmetic=True", "exact_arithmetic=False"},
		"unknown field":             {"lhs_num=lhs.numerator", "extra=0,lhs_num=lhs.numerator"},
		"no negative control":       {`args.mode == "self-test-refute"`, "False"},
		"assert-only refutation":    {"if residual:", "try:\n        assert not residual\n    except AssertionError:"},
		"blank witness":             {"witnesses=witnesses", `witnesses=["   "] if witnesses else []`},
		"no negative witness":       {"witnesses=witnesses", "witnesses=[]"},
		"no negative count":         {"counterexamples_found=len(witnesses)", "counterexamples_found=0"},
		"wrong negative nonce":      {"challenge_nonce=args.challenge_nonce", `challenge_nonce="static" if witnesses else args.challenge_nonce`},
		"failed process":            {goodScript, `raise SystemExit(1)`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			script := strings.Replace(goodScript, tc[0], tc[1], 1)
			if script == goodScript {
				t.Fatal("fixture mutation missing")
			}
			_, err := checkCandidate(t.Context(), []byte(script))
			if !errors.Is(err, ErrCanned) {
				t.Fatalf("accepted bad signal: %v", err)
			}
			if name == "assert-only refutation" && !strings.Contains(err.Error(), "optimized=true") {
				t.Fatalf("expected only the optimized negative control to fail: %v", err)
			}
		})
	}
}

func TestNegativeTraceIsClosed(t *testing.T) {
	const ok = `{"challenge_nonce":"n","survived":false,"counterexamples_found":1,"witnesses":[{"x":1}]}`
	if !refuted([]byte(ok), "n") {
		t.Fatal("valid self-test rejected")
	}
	for _, tc := range [][2]string{
		{`"survived":false,`, ""}, {`"survived":false`, `"survived":null`},
		{`"survived":false`, `"survived":true,"survived":false`},
		{`{"x":1}`, `{"x":1,"x":2}`}, {`{"x":1}`, `null`}, {`{"x":1}`, `{}`},
		{`{"x":1}`, `[]`}, {`{"x":1}`, `" \t\u2003"`}, {`{"x":1}`, `{"x":1},{"x":2}`},
		{`"survived":false`, `"survived":false,"exact_arithmetic":false`},
		{`"challenge_nonce":"n"`, `"challenge_nonce":"n","other":1`},
	} {
		if refuted([]byte(strings.Replace(ok, tc[0], tc[1], 1)), "n") {
			t.Fatalf("accepted %v", tc)
		}
	}
}

func TestSandboxAndDeadline(t *testing.T) {
	t.Setenv("AR_PRIVATE_SENTINEL", "must-not-be-visible")
	sentinel := filepath.Join(t.TempDir(), "cannot-read")
	if err := os.WriteFile(sentinel, []byte("sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`import os, resource, socket
if "AR_PRIVATE_SENTINEL" in os.environ or "HOME" in os.environ or "PYTHONPATH" in os.environ:
    raise SystemExit(1)
for fn in [lambda: open(%q), lambda: open(%q,"w"), lambda: open("/proc/self/cmdline"), socket.socket,
           lambda: resource.prlimit(os.getppid(), resource.RLIMIT_FSIZE, (12345, 12345)),
           lambda: os.fork(), lambda: os.kill(os.getppid(), 0)]:
    try: fn()
    except PermissionError: continue
    raise SystemExit(2)
print("confined")`, sentinel, sentinel)
	opts := candidateOptions{mode: "verify", challenge: nonce()}
	out, err := candidate(t.Context(), []byte(script), opts)
	if err != nil || string(out) != "confined\n" {
		t.Fatal("unsafe Python environment", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	// A surviving child would keep the output pipe open until WaitDelay.
	_, err = python(ctx, pythonOptions{dir: "/"}, "-I", "-S", "-c", `import os,time; os.fork(); time.sleep(15)`)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("process group not stopped promptly: %v", err)
	}
	if _, err := candidate(t.Context(), []byte(`print("x" * (3 << 20))`), opts); !errors.Is(err, ErrCanned) {
		t.Fatalf("oversized stdout: %v", err)
	}
}

func TestExternalSweepKey(t *testing.T) {
	t.Parallel()
	k := testkeys.New(t)
	repo, run, trust := t.TempDir(), t.TempDir(), t.TempDir()
	key := base64.StdEncoding.EncodeToString(k.Priv["sweep"])
	write := func(dir, name, s string, perm os.FileMode) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(s), perm); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := write(trust, "valid", key+"\n", 0600)
	if value, err := sweepKey(path, repo, run, k.P.SweepPub); err != nil || !value.Equal(k.Priv["sweep"]) {
		t.Fatal(err)
	}
	symlink := filepath.Join(trust, "link")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Clone(k.Priv["sweep"])
	bad[0] ^= 1
	for _, input := range []string{
		symlink, write(repo, "inside", key, 0600), write(run, "inside", key, 0600), write(trust, "open", key, 0644),
		write(trust, "invalid", base64.StdEncoding.EncodeToString(bad), 0600), write(trust, "garbage", "not-a-key", 0600),
		write(trust, "other", base64.StdEncoding.EncodeToString(k.Priv["owner"]), 0600),
	} {
		if _, err := sweepKey(input, repo, run, k.P.SweepPub); !errors.Is(err, errKey) {
			t.Fatal("unsafe sweep key")
		}
	}
	if err := os.Link(path, filepath.Join(trust, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if _, err := sweepKey(path, repo, run, k.P.SweepPub); !errors.Is(err, errKey) {
		t.Fatal("hard-linked key accepted")
	}
}

func TestPinnedControlsAndReplay(t *testing.T) {
	t.Parallel()
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := pinnedControls(repo)
	if err != nil || len(pinned.ids) != 14 {
		t.Fatal("invalid repository pins", err)
	}
	if _, err := pinnedControls(t.TempDir()); err == nil {
		t.Fatal("allowed checkout substitution")
	}
	c := controls{repo: t.TempDir(), ids: map[string]bool{"D1": true, "D2": true}}
	write := func(rel, source string) {
		t.Helper()
		p := filepath.Join(c.repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	validReplay := `print("D1", "a"*64); print("D2", "b"*64)`
	validCases := `import json,sys
if sys.argv[1:] != ["--json"] or not sys.dont_write_bytecode: raise SystemExit(1)
print(json.dumps(dict(status="ok",passed=7,total=7,cases=[dict(case_id="T"+str(i),passed=True) for i in range(1,8)])))`
	const replayPath = "domains/ogu_aro/graveyard_witnesses/replay.py"
	const batteryPath = "verification/falsifiers/battery_t1_t7.py"
	write(replayPath, validReplay)
	write(batteryPath, validCases)
	if err := c.run(t.Context(), "bsu-control"); err != nil {
		t.Fatal(err)
	}
	if err := c.run(t.Context(), "optimization"); !errors.Is(err, ErrCanned) {
		t.Fatal("missing exact falsifiers accepted")
	}
	write("verification/falsifiers/tests/test_falsifiers.py", `import unittest
class TestExactLP(unittest.TestCase):
    def test_a(self): pass
    test_b = test_c = test_d = test_a
class TestSymPyCounterexampleTemplate(TestExactLP): pass`)
	if err := c.run(t.Context(), "general-math"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`print("D1", "a"*64)`, strings.Replace(validReplay, "D2", "D1", 1), strings.Replace(validReplay, "D2", "other", 1), strings.Replace(validReplay, "*64", "*63", 1), `if __debug__: ` + validReplay} {
		write(replayPath, bad)
		if err := c.run(t.Context(), "bsu-control"); !errors.Is(err, ErrCanned) {
			t.Fatal("accepted incomplete replay", err)
		}
	}
	write(replayPath, validReplay)
	for _, tc := range [][2]string{{"passed=7", "passed=6"}, {"total=7", "total=8"}, {"passed=True", "passed=__debug__"}, {"str(i)", "str(2)"}, {"range(1,8)", "range(1,7)"}} {
		write(batteryPath, strings.Replace(validCases, tc[0], tc[1], 1))
		if err := c.run(t.Context(), "bsu-control"); !errors.Is(err, ErrCanned) {
			t.Fatal("accepted incomplete battery", tc, err)
		}
	}
}

func TestDetachedSignatureDomain(t *testing.T) {
	k := testkeys.New(t)
	r := Receipt{SchemaVersion: ReceiptSchema, RunID: "run"}
	r.Signature = testkeys.SignDomain(k.Priv["sweep"], "autoresearcher/v6/falsify/v1\x00", r)
	msg, err := r.message()
	if err != nil || !ed25519.Verify(k.P.SweepPub, msg, r.Signature) {
		t.Fatal("wrong canonical signature domain")
	}
	if novelty.Decode([]byte(`{"schema_version":"ar.falsify.receipt.v1"}`), &r) == nil {
		t.Fatal("incomplete receipt accepted")
	}
}
