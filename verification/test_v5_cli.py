"""Exercise the production Go entry point built from the exact clean Git checkout."""

import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def test_v5_cli_rejects_duplicate_fields(tmp_path):
    env = {
        "HOME": os.environ["HOME"],
        "PATH": f"{Path(sys.executable).parent}{os.pathsep}{os.environ['PATH']}",
        "GIT_ALLOW_PROTOCOL": "file",
        "GIT_CONFIG_GLOBAL": os.devnull,
        "GIT_CONFIG_NOSYSTEM": "1",
        "GIT_TERMINAL_PROMPT": "0",
        "GOENV": "off",
        "GOWORK": "off",
        "GOPROXY": "off",
        "GOTOOLCHAIN": "local",
        "GOSUMDB": "off",
        "GOTELEMETRY": "off",
        "XDG_CONFIG_HOME": str(tmp_path / "config"),
    }
    if "GOCACHE" in os.environ:
        env["GOCACHE"] = os.environ["GOCACHE"]
    binary = tmp_path / "ar-v5"
    checkout = tmp_path / "checkout"
    state = tmp_path / "state"
    spec = ROOT / "examples/v5/discrete.json"

    def command(*args, cwd=ROOT, check=True):
        return subprocess.run(
            args, cwd=cwd, env=env, capture_output=True, text=True, timeout=960, check=check
        )

    command("go", "telemetry", "off")
    command("go", "build", "-buildvcs=true", "-o", binary, "./cmd/ar-v5")
    command("git", "clone", "--quiet", "--local", "--no-hardlinks", ROOT, checkout)
    sha = command("git", "rev-parse", "HEAD", cwd=checkout).stdout.strip()

    def invoke(code, status, *args, executable=binary):
        process = command(executable, *args, cwd=checkout, check=False)
        assert process.returncode == code, (process.stdout, process.stderr)
        result = json.loads(process.stdout)
        assert result["status"] == status, result
        assert result["publication_eligible"] is False
        return result

    duplicate = tmp_path / "duplicate.json"
    duplicate.write_text('{"schema_version":1,' + spec.read_text().lstrip()[1:])
    invoke(1, "DESCRIPTION_REJECTED", "describe", "--spec", duplicate)
    unstamped = tmp_path / "unstamped"
    command("go", "build", "-buildvcs=false", "-o", unstamped, "./cmd/ar-v5")
    freeze = ("freeze", "--spec", spec, "--state", state, "--sha")
    invoke(1, "BUILD_REJECTED", *freeze, sha, executable=unstamped)
    other = sha[:-1] + ("1" if sha[-1] == "0" else "0")
    invoke(1, "BUILD_REJECTED", *freeze, other)
    assert not state.exists()
    frozen = invoke(0, "FROZEN", *freeze, sha)
    duplicate.write_bytes(b'{"a":[1,2,3,4],"a":[1,2,4,8]}')
    run = ("run", "--state", state, "--pin", frozen["pin_sha256"], "--id", "duplicate")
    held = invoke(2, "HOLD_CANDIDATE", *run, "--candidate", duplicate)
    assert held["attack"]["cases"] == 70
    assert held["candidate_sha256"] == hashlib.sha256(duplicate.read_bytes()).hexdigest()
    assert "evidence" not in held
