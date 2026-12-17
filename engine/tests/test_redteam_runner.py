"""Offline Herdr protocol and opt-in host mount-namespace proof."""

import json
import os
from pathlib import Path
import pwd
import shutil
import signal
import subprocess
import sys
import tempfile
import time

import pytest


RUNNER = Path(__file__).resolve().parents[2] / "scripts/ar-redteam-runner.py"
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
               f"{HOME}/.local/bin/codex -m gpt-6.3-astra -c model_reasoning_effort=high -s read-only -a never"),
    "anthropic": ("devin-opus-ro", "claude-opus-5-5-high",
                  f"{HOME}/.local/bin/devin --model claude-opus-5-5-high --permission-mode dangerous --respect-workspace-trust false"),
}

# The fake core does not run models. In the host case it executes exactly the
# submitted sandbox argv, replacing only the interactive program with a probe.
FAKE_CORE = r'''#!/usr/bin/python3 -B
import json, os, pathlib, pwd, signal, subprocess, sys
p = pathlib.Path
base = p(__file__).parent
case = json.loads((base / 'case').read_text())
args = sys.argv[1:]
with (base / 'events').open('a') as log:
    print(json.dumps(args), file=log)
print('private-diagnostic', file=sys.stderr)
if os.environ['HOME'] != pwd.getpwuid(os.getuid()).pw_dir:
    sys.exit(9)
if args[0] == 'Autoresearcher':
    stage = p(args[args.index('--cwd') + 1])
    src = stage / 'input.json'
    if stage.stat().st_mode & 0o777 != 0o700 or src.stat().st_mode & 0o777 != 0o600:
        sys.exit(8)
    if list(stage.iterdir()) != [src] or src.read_text() != case['request']:
        sys.exit(7)
    if case.get('probe'):
        command = args[args.index('--') + 1:]
        command = command[:command.index('--') + 1] + ['/usr/bin/python3', '-B', '-c', case['probe'], str(base)]
        (base / 'probe-result').write_bytes(subprocess.check_output(command))
    print('private-launcher-output')
elif args[0] == 'wait':
    if case.get('hang'):
        (base / 'waiting').touch()
        signal.pause()
    print(json.dumps(dict(ended=True, reason='status', status='idle')))
elif args[0] == 'send':
    print(json.dumps(dict(started=True, wait=dict(ended=True, reason='status', status=case.get('status', 'done')))))
elif args[0] == 'read':
    nonce = args[-1].removeprefix('ar-l3-')
    print('tool output: private-diagnostic')
    print('  BEGIN-' + nonce)
    print(case['answer'])
    print('  END-' + nonce)
elif args[0] == 'keep' and case.get('keep_error'):
    sys.exit(1)
elif args[0] not in ('keep', 'kill'):
    sys.exit(6)
'''


@pytest.fixture
def root():
    # /tmp is noexec in the rootless gate. Only the fake CLI needs exec.
    with tempfile.TemporaryDirectory(dir=os.environ.get("GOTMPDIR")) as tmp:
        base = Path(tmp)
        (base / "keys").mkdir(mode=0o700)
        (base / "credentials.env").write_text("private-credential")
        for name in ("hc-space", "hc"):
            (base / name).write_text(FAKE_CORE)
            (base / name).chmod(0o700)
        for template, _, command in TEMPLATES.values():
            path = base / (template + ".md")
            path.write_text(f"---\nname: {template}\ndescription: offline\ncommand: {command}\n---\n")
            path.chmod(0o600)
        yield base


def launch(root, *, family="google", timeout=None, bwrap="/bin/false", **case):
    template, model, _ = TEMPLATES[family]
    case.setdefault("request", INPUT)
    case.setdefault("answer", json.dumps(ANSWER))
    (root / "case").write_text(json.dumps(case))
    python = [sys.executable, "-B"] + (["-O"] if sys.flags.optimize else [])
    if timeout is not None:
        # A shorter deadline through the internal entry point, not a runtime
        # environment override available to the production transport.
        python += ["-c", f"import runpy,sys; sys.exit(runpy.run_path({str(RUNNER)!r})['main']({timeout}))"]
    else:
        python.append(str(RUNNER))
    return subprocess.Popen([
        *python, "--hc-space-bin", root / "hc-space", "--hc-bin", root / "hc", "--bwrap-bin", bwrap,
        "--templates-dir", root, "--trust-dir", root, "--family", family, "--template", template,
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
    events = [json.loads(line) for line in (root / "events").read_text().splitlines()]
    launch_args = events[0]
    name = launch_args[launch_args.index("--name") + 1]
    stage = Path(launch_args[launch_args.index("--cwd") + 1])
    assert stage.parent == Path("/tmp") and stage.name.startswith("ar-l3-") and not stage.exists()
    assert events[-2:] == [["keep", "--off", name], ["kill", name]]
    assert "private-" not in json.dumps(events)
    return events


@pytest.mark.parametrize("family", TEMPLATES)
def test_scrubbed_env_uses_authoritative_model_and_sandbox_inside_herdr(root, family):
    result = collect(launch(root, family=family), ok=True)
    assert result == {**ANSWER, "served_model": TEMPLATES[family][1]}
    events = cleaned(root)
    assert [e[0] for e in events] == ["Autoresearcher", "wait", "send", "read", "keep", "kill"]
    args = events[0]
    assert "--bg" in args and "--raw" in args
    sandbox = args[args.index("--") + 1:]
    assert sandbox[0] == "/bin/false" and "--unshare-pid" in sandbox and "--clearenv" in sandbox
    assert sandbox[sandbox.index(str(root / "keys")) - 1] == "--tmpfs"
    masked = [root / "credentials.env"]
    token = HOME / ".local/state/ar-observer/observer.token"
    if token.exists():
        masked.append(token)
    for path in masked:
        i = sandbox.index(str(path))
        assert sandbox[i - 2:i] == ["--ro-bind", "/dev/null"]
    inner = sandbox[sandbox.index("--") + 1:]
    assert result["served_model"] in inner
    if family == "google":
        assert inner[inner.index("--tools") + 1] == "read,grep,find,ls"
        assert "--no-mcp" in inner and "--no-extensions" in inner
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


def test_blocked_agent_never_yields_a_verdict(root):
    collect(launch(root, status="blocked"))
    assert not any(event[0] == "read" for event in cleaned(root))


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
    def test_real_bwrap_sentinel_enoent(root):
        bwrap = shutil.which("bwrap")
        assert bwrap is not None
        sentinel = root / "keys/sentinel.ed25519"
        sentinel.write_bytes(b"private-sentinel")
        probe = r'''
import errno, os, pathlib, sys
root = pathlib.Path(sys.argv[1])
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
    if not path.exists() and path.name == "observer.token":
        continue
    if not path.is_char_device() or path.stat().st_rdev != os.stat("/dev/null").st_rdev:
        sys.exit(4)
print("ENOENT")
'''
        collect(launch(root, bwrap=bwrap, probe=probe), ok=True)
        assert (root / "probe-result").read_text() == "ENOENT\n"
        assert sentinel.read_bytes() == b"private-sentinel"
        cleaned(root)
