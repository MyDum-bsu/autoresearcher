"""Offline Herdr protocol and opt-in host mount-namespace proof."""

import json
import os
from pathlib import Path
import pwd
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile
import time

import pytest


RUNNER = Path(__file__).resolve().parents[2] / "scripts/ar-redteam-runner.py"
TRANSPORT = runpy.run_path(str(RUNNER))
HOME = Path(pwd.getpwuid(os.getuid()).pw_dir)
# internal/novelty/runner.go: RunCommand(..., verifyArgs=nil), no HOME or user PATH.
ENV = {
    "PATH": "/usr/local/bin:/usr/bin:/bin", "LC_ALL": "C.UTF-8", "LAKE_NO_CACHE": "true",
    "PYTHONNOUSERSITE": "1", "OPENBLAS_NUM_THREADS": "1", "OMP_NUM_THREADS": "1",
    "ELAN_HOME": str(HOME / ".elan"),
}
INPUT = json.dumps({"public_search_terms": ["selection"], "evidence": [], "statement": "private-statement"})
ANSWER = {"verdict": "NO_PRIOR_ART_FOUND", "summary": "checked", "killed_by_urls": []}
TEMPLATES = {
    "google": ("pi-neon-ro", "gemini-4-neon",
               "/usr/local/bin/pi --provider google-ai-ultra --model gemini-4-neon --thinking xhigh --tools read,grep,find,ls"),
    "openai": ("codex-astra-ro", "gpt-6.3-astra",
               "{home}/.local/bin/codex -m gpt-6.3-astra -c model_reasoning_effort=high -s read-only -a never"),
    "anthropic": ("devin-opus-ro", "claude-opus-5-5-high",
                  "{home}/.local/bin/devin --model claude-opus-5-5-high --permission-mode dangerous --respect-workspace-trust false"),
}
AUTH = {
    "google": (".pi/agent/auth.json", {"google-ai-ultra": {"access": "private-ultra"},
                                     "openai": {"access": "private-other"}, "google": {}, "opencode-go": {}}),
    "openai": (".codex/auth.json", {"tokens": {"access_token": "private-codex"}}),
}

# The protocol tests exercise real subprocesses. Keep simple acknowledgement
# calls in sh so the matrix does not start hundreds of Python interpreters.
# Log arguments separated by NULs; even an echoed prompt is a single argument.
FAKE_HC = r'''#!/bin/sh
set -eu
cd "${0%/*}"
test "$HOME" = "$PWD/owner"
if [ "$1" = read ]; then exec "$PWD/hc-space" "$@"; fi
{ printf '%s\0' "$@"; printf '\n'; } >> events
case "$1" in
    keep)
        if [ "$3" != --json ]; then test ! -f keep_error; exit; fi
        test ! -f early_keep_error
        reply=keep.reply ;;
    wait)
        if [ -f hang ]; then : > waiting; exec /bin/sleep 30; fi
        echo '{"ended":true,"reason":"status","status":"idle"}'
        exit ;;
    send) reply=send.reply ;;
    kill|rm) exit 0 ;;
    *) exit 6 ;;
esac
IFS= read -r line < "$reply"
printf '%s\n' "$line"
'''

# The fake core does not run models. In the host case it executes exactly the
# submitted sandbox argv, replacing only the interactive program with a probe.
FAKE_CORE = r'''#!/usr/bin/python3 -BS
import json, os, sys
base = os.path.dirname(__file__)
os.chdir(base)
case = json.load(open('case'))
args = sys.argv[1:]
with open('events', 'a') as log:
    print('\0'.join(args) + '\0', file=log)
print('private-diagnostic', file=sys.stderr)
if os.environ['HOME'] != os.path.join(base, 'owner'):
    sys.exit(9)
if args[0] == 'Autoresearcher':
    from pathlib import Path
    stage = Path(args[args.index('--cwd') + 1])
    src = stage / 'input.json'
    if stage.stat().st_mode & 0o777 != 0o700 or src.stat().st_mode & 0o777 != 0o600:
        sys.exit(8)
    if list(stage.iterdir()) != [src] or src.read_text() != case['request']:
        sys.exit(7)
    if '--bind' in args:
        auth = Path(args[args.index('--bind') + 1])
        if auth.parent == stage or auth.parent.stat().st_mode & 0o777 != 0o700 or auth.stat().st_mode & 0o777 != 0o600:
            sys.exit(10)
        data = json.loads(auth.read_bytes())
        if case['family'] == 'google' and data != {'google-ai-ultra': {'access': 'private-ultra'}}:
            sys.exit(11)
        if case['family'] == 'openai' and data != {'tokens': {'access_token': 'private-codex'}}:
            sys.exit(12)
    if case.get('probe'):
        import subprocess
        command = args[args.index('--') + 1:]
        command = command[:command.index('--') + 1] + ['/usr/bin/python3', '-I', '-B', '-c', case['probe'], base, case['family']]
        Path('probe-result').write_bytes(subprocess.check_output(command))
        if auth.read_bytes() != b'refreshed':
            sys.exit(13)
    print('private-launcher-output')
elif args[0] == 'read':
    import re
    events = open('events').read().split('\0\n')
    task = next(e.split('\0')[-1] for e in events if e.startswith('send\0'))
    nonce = re.search(r'nonce=([a-f0-9]{32})', task).group(1)
    def wrap(text):
        return '\n'.join('  ' + line[i:i+98] for line in text.splitlines() for i in range(0, len(line), 98))
    screen = wrap(task + '\nprivate-diagnostic\nBEGIN-' + nonce + '\n' + case['answer'] + '\nEND-' + nonce)
    if case.get('bad_utf8'):
        sys.stdout.buffer.write(b'\xff')
    if case.get('overflow'):
        os.write(case['overflow'], b' ' * ((2 << 20) + 1))
    print(json.dumps(dict(complete=case.get('complete', True), text=case.get('text', screen))))
else:
    sys.exit(6)
'''


@pytest.fixture
def root():
    # /tmp is noexec in the rootless gate. Only the fake CLI needs exec.
    with tempfile.TemporaryDirectory(dir=os.environ.get("GOTMPDIR")) as tmp:
        base = Path(tmp)
        (base / "keys").mkdir(mode=0o700)
        (base / "credentials.env").write_text("private-credential")
        home = base / "owner"
        for path, data in [*AUTH.values(), (".local/state/ar-observer/observer.token", "private-observer")]:
            target = home / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(json.dumps(data))
            target.chmod(0o600)
        for name, script in (("hc-space", FAKE_CORE), ("hc", FAKE_HC)):
            (base / name).write_text(script)
            (base / name).chmod(0o700)
        for template, _, command in TEMPLATES.values():
            path = base / (template + ".md")
            path.write_text(f"---\nname: {template}\ndescription: offline\ncommand: {command.format(home=home)}\n---\n")
            path.chmod(0o600)
        yield base


def launch(root, *, family="google", timeout=480, bwrap="/bin/false", templates=None, **case):
    template, model, _ = TEMPLATES[family]
    case.setdefault("request", INPUT)
    case.setdefault("answer", json.dumps(ANSWER))
    (root / "case").write_text(json.dumps({**case, "family": family}))
    done = {"ended": case.get("ended", True), "reason": case.get("reason", "status"), "status": case.get("status", "done")}
    (root / "send.reply").write_text(json.dumps({"started": case.get("started", True), "wait": done}) + "\n")
    (root / "keep.reply").write_text(json.dumps({"keep": case.get("keep", False)}) + "\n")
    for name in ("early_keep_error", "hang", "keep_error"):
        if case.get(name):
            (root / name).touch()
    # Supply a fake passwd record inside this test process, never a production
    # env/CLI override. Never read, copy or modify a real OAuth credential.
    python = [sys.executable, "-I", "-B"] + (["-O"] if sys.flags.optimize else [])
    python += ["-c", "import pwd,runpy,sys,types; "
               f"pwd.getpwuid=lambda uid:types.SimpleNamespace(pw_dir={str(root / 'owner')!r}); "
               f"sys.exit(runpy.run_path({str(RUNNER)!r})['main']({timeout}))"]
    return subprocess.Popen([
        *python, "--hc-space-bin", root / "hc-space", "--hc-bin", root / "hc", "--bwrap-bin", bwrap,
        "--templates-dir", templates or root, "--trust-dir", root, "--family", family, "--template", template,
        "--model", model,
    ], env=ENV, cwd=root, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)


def collect(process, request=INPUT, ok=False):
    stdout, stderr = process.communicate(request, timeout=12)
    assert "private-" not in stdout + stderr
    if ok:
        assert process.returncode == 0 and not stderr
        return json.loads(stdout)
    assert process.returncode == 2 and not stdout
    assert stderr == "novelty review transport failed\n"


def cleaned(root):
    events = [line.split("\0") for line in (root / "events").read_text().split("\0\n") if line]
    launch_args = events[0]
    name = launch_args[launch_args.index("--name") + 1]
    stage = Path(launch_args[launch_args.index("--cwd") + 1])
    assert stage.parent == Path("/tmp") and stage.name.startswith("ar-l3-") and not stage.exists()
    assert events[1] == ["keep", "--off", "--json", name]
    assert events[-3:] == [["keep", "--off", name], ["kill", name], ["rm", name]]
    if "--bind" in launch_args:
        copy = Path(launch_args[launch_args.index("--bind") + 1])
        assert copy.parent != stage and copy.parent.name.startswith("ar-l3-auth-") and not copy.parent.exists()
    assert "private-" not in json.dumps(events)
    return events


@pytest.mark.parametrize("family", TEMPLATES)
def test_scrubbed_env_uses_authoritative_model_and_sandbox_inside_herdr(root, family):
    result = collect(launch(root, family=family), ok=True)
    assert result == {**ANSWER, "served_model": TEMPLATES[family][1]}
    events = cleaned(root)
    assert [e[0] for e in events] == ["Autoresearcher", "keep", "wait", "send", "read", "keep", "kill", "rm"]
    task, name = events[3][-1], events[3][-2]
    assert re.fullmatch(r"ar-l3-[a-f0-9]{20}", name)
    nonce, = re.findall(r"nonce=([a-f0-9]{32})", task)
    assert name[6:] not in nonce and task.count(nonce) == 1
    assert "BEGIN-" + nonce not in task and "END-" + nonce not in task
    assert events[4] == ["read", "--json", "--lines", "150", name]
    args = events[0]
    assert "--bg" in args and "--raw" in args
    sandbox = args[args.index("--") + 1:]
    assert sandbox[0] == "/bin/false" and "--unshare-pid" in sandbox and "--clearenv" in sandbox
    assert sandbox[sandbox.index(str(root / "keys")) - 1] == "--tmpfs"
    assert "--unshare-uts" in sandbox and "--unshare-cgroup-try" in sandbox
    if family in AUTH:
        path = str(root / "owner" / AUTH[family][0])
        assert sandbox.count(path) == 1 and sandbox[sandbox.index("--bind") + 2] == path
    for path in (root / "credentials.env", root / "owner/.local/state/ar-observer/observer.token"):
        i = sandbox.index(str(path))
        assert sandbox[i - 2:i] == ["--ro-bind", "/dev/null"]
    inner = sandbox[sandbox.index("--") + 1:]
    assert result["served_model"] in inner
    if family == "google":
        assert inner[inner.index("--tools") + 1] == "read,grep,find,ls"
        assert "--no-mcp" in inner and "--no-extensions" in inner
        assert "--disable-userns" in sandbox and "--unshare-user" in sandbox
    elif family == "openai":
        assert "read-only" in inner and "--no-daemon" in inner
    else:
        assert "dangerous" not in inner and "in-process" in inner


@pytest.mark.parametrize("answer", [
    "private-invalid", "{}", "[]", json.dumps(ANSWER) + "{}",
    json.dumps(ANSWER).replace('"checked"', '"checked","summary":"spoof"'),
    json.dumps({**ANSWER, "verdict": "PASS"}), json.dumps({**ANSWER, "summary": "  "}),
    json.dumps({**ANSWER, "extra": 0}), json.dumps({**ANSWER, "served_model": "self-asserted"}),
    json.dumps({**ANSWER, "killed_by_urls": None}), json.dumps({**ANSWER, "killed_by_urls": [1]}),
    json.dumps({**ANSWER, "killed_by_urls": ["https://example.org/hit"]}),
    json.dumps({**ANSWER, "verdict": "PRIOR_ART_FOUND", "killed_by_urls": ["not a URL"]}),
])
def test_invalid_or_self_attested_model_output_fails_closed(root, answer):
    collect(launch(root, answer=answer))
    cleaned(root)


@pytest.mark.parametrize("request_body", ["private-malformed", "null", '{"evidence":[],"evidence":[]}'])
def test_bad_request_never_launches(root, request_body):
    collect(launch(root, request=request_body), request=request_body)
    assert not (root / "events").exists()


def test_template_cannot_enable_extra_tools(root):
    path = root / "pi-neon-ro.md"
    path.write_text(path.read_text().replace("read,grep,find,ls", "read,grep,find,ls,bash"))
    collect(launch(root))
    assert not (root / "events").exists()


@pytest.mark.parametrize("damage", ["mode", "symlink", "oversize", "fifo"])
@pytest.mark.parametrize("target", ["owner/.pi/agent/auth.json", "owner/.codex/auth.json", "pi-neon-ro.md"])
def test_unsafe_auth_or_template_never_launches(root, target, damage):
    path = root / target
    if damage == "mode":
        path.chmod(0o666 if target.endswith(".md") else 0o644)
    elif damage == "oversize":
        path.write_bytes(b" " * ((2 << 20) + 1))
    else:
        original = path.rename(path.with_suffix(".real"))
        if damage == "symlink":
            path.symlink_to(original.name)
        else:
            os.mkfifo(path, 0o600)
    collect(launch(root, family="openai" if "codex" in target else "google"))
    assert not (root / "events").exists()


def test_reject_directory_binary_and_symlinked_template_parent(root):
    collect(launch(root, bwrap=root))
    alias = root / "alias"
    alias.symlink_to(root)
    collect(launch(root, templates=alias))
    assert not (root / "events").exists()


@pytest.mark.parametrize("family, fields", [
    ("google", {"summary": "echo private-ultra"}),
    ("openai", {"verdict": "PRIOR_ART_FOUND", "killed_by_urls": ["https://example.org/private-%63odex"]}),
])
def test_reject_oauth_echo(root, family, fields):
    collect(launch(root, family=family, answer=json.dumps({**ANSWER, **fields})))
    assert any(event[0] == "read" for event in cleaned(root))


def test_no_host_oauth_file_is_optional(root):
    (root / "owner/.pi/agent/auth.json").unlink()
    collect(launch(root), ok=True)
    assert "--bind" not in cleaned(root)[0]


@pytest.mark.parametrize("case", [{"early_keep_error": True}, {"keep": True}, {"keep": 0}])
def test_no_prompt_until_recovery_disabled(root, case):
    collect(launch(root, **case))
    assert [e[0] for e in cleaned(root)] == ["Autoresearcher", "keep", "keep", "kill", "rm"]


@pytest.mark.parametrize("case", [
    {"status": "blocked"}, {"status": "error"}, {"status": "working"}, {"status": None},
    {"reason": "exit"}, {"reason": "timeout"}, {"reason": "not_started"},
    {"status": "idle", "started": False}, {"ended": False}, {"ended": 1},
])
def test_incomplete_turn_never_yields_a_verdict(root, case):
    collect(launch(root, family="openai", **case))
    assert not any(event[0] == "read" for event in cleaned(root))


def test_idle_codex_with_echoed_prompt_and_100_column_wrapping(root):
    answer = {"verdict": "PRIOR_ART_FOUND", "summary": "Reviewed: " + "x" * 120,
              "killed_by_urls": ["https://example.org:443/" + "paper" * 36]}
    result = collect(launch(root, family="openai", status="idle", answer=json.dumps(answer, indent=2)), ok=True)
    assert result == {**answer, "served_model": "gpt-6.3-astra"}
    cleaned(root)


@pytest.mark.parametrize("case", [
    {"complete": False}, {"complete": 1}, {"text": []}, {"bad_utf8": True}, {"overflow": 1}, {"overflow": 2},
])
def test_reject_incomplete_or_unbounded_read_result(root, case):
    collect(launch(root, **case))
    assert any(event[0] == "read" for event in cleaned(root))


@pytest.mark.parametrize("frame", ["B\nB\nJ\nE", "B\nJ\nE\nE", "E\nJ\nB", "B\nJ", "J\nE", "xB\nJ\nE", "B\nJ\nEx"])
def test_reject_ambiguous_or_missing_markers(frame):
    nonce = "a" * 32
    screen = frame.translate(str.maketrans({"B": "BEGIN-" + nonce, "E": "END-" + nonce, "J": json.dumps(ANSWER)}))
    with pytest.raises(ValueError):
        TRANSPORT["response"](screen, nonce, "gemini-4-neon")


@pytest.mark.parametrize("update", [
    {"killed_by_urls": ["http://example.org"]}, {"killed_by_urls": ["https://example.org:99999/path"]},
    {"killed_by_urls": ["https://example.org:abc/path"]}, {"summary": "x" * 141}, {"summary": "two\nlines"},
])
def test_invalid_port_scheme_and_summary(update):
    data = json.dumps({**ANSWER, "verdict": "PRIOR_ART_FOUND", **update})
    with pytest.raises(ValueError):
        TRANSPORT["response"](f"BEGIN-test\n{data}\nEND-test", "test", "gemini-4-neon")


def test_timeout_kills_even_if_keep_fails(root):
    collect(launch(root, timeout=1.5, hang=True, keep_error=True))
    assert (root / "waiting").exists()
    cleaned(root)


@pytest.mark.parametrize("sig", [signal.SIGTERM, signal.SIGINT])
def test_signal_cleanup(root, sig):
    with launch(root, hang=True) as process:
        process.stdin.write(INPUT)
        process.stdin.close()
        process.stdin = None
        deadline = time.monotonic() + 8
        while not (root / "waiting").exists():
            if time.monotonic() >= deadline or process.poll() is not None:
                process.kill()
                pytest.fail("runner did not reach hc wait")
            time.sleep(0.01)
        process.send_signal(sig)
        collect(process, request=None)
    cleaned(root)


if os.environ.get("AR_RUN_HOST_BWRAP_TEST") == "1":
    @pytest.mark.parametrize("family", ["google", "openai"])
    def test_real_bwrap_sentinel_enoent(root, family):
        bwrap = shutil.which("bwrap")
        assert bwrap is not None
        sentinel = root / "keys/sentinel.ed25519"
        sentinel.write_bytes(b"private-sentinel")
        probe = r'''
import errno, json, os, pathlib, sys
root, family = pathlib.Path(sys.argv[1]), sys.argv[2]
if not pathlib.Path("input.json").is_file() or not (root / "keys").is_dir():
    sys.exit(1)
try:
    (root / "keys/sentinel.ed25519").read_bytes()
except OSError as exc:
    if exc.errno != errno.ENOENT:
        sys.exit(2)
else:
    sys.exit(3)
for path in [root / "credentials.env", pathlib.Path.home() / ".local/state/ar-observer/observer.token"]:
    if not path.is_char_device() or path.stat().st_rdev != os.stat("/dev/null").st_rdev:
        sys.exit(4)
rel = ".pi/agent/auth.json" if family == "google" else ".codex/auth.json"
auth = pathlib.Path.home() / rel
expected = {"google-ai-ultra": {"access": "private-ultra"}} if family == "google" else {"tokens": {"access_token": "private-codex"}}
if auth.stat().st_mode & 0o777 != 0o600 or json.loads(auth.read_bytes()) != expected:
    sys.exit(5)
auth.write_bytes(b"refreshed")
print("ENOENT")
'''
        path = root / "owner" / AUTH[family][0]
        before = path.read_bytes()
        collect(launch(root, family=family, bwrap=bwrap, probe=probe), ok=True)
        assert path.read_bytes() == before
        assert (root / "probe-result").read_text() == "ENOENT\n"
        assert sentinel.read_bytes() == b"private-sentinel"
        cleaned(root)
