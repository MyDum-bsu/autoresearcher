"""F8-contract: real runner code, ephemeral synthetic authority, no providers."""

import base64
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
from types import SimpleNamespace

import pytest


RUNNER = Path(__file__).resolve().parents[2] / "scripts/ar-pc-runner.py"
PC = runpy.run_path(str(RUNNER))
ROLES = ("router", "formalist", "a_star", "editor", "drafter")


def config(trust, family="google", role="formalist"):
    return SimpleNamespace(role=role, family=family, model=PC["MODELS"][family], hc_bin="/test/hc",
                           hc_space_bin="/test/hc-space", bwrap_bin="/test/bwrap", trust_dir=str(trust))


def has(argv, *words):
    return any(argv[i:i+len(words)] == list(map(str, words)) for i in range(len(argv)))


@pytest.mark.parametrize("role", ROLES)
@pytest.mark.parametrize("family", ["google", "openai", "anthropic"])
def test_bwrap_role_mounts_and_tools(tmp_path, role, family):
    home, trust, evidence = tmp_path / "home", tmp_path / "trust", tmp_path / "evidence"
    staging = tmp_path / "staging" if role == "drafter" else None
    args = config(trust, family, role)
    cmd = PC["sandbox"](args, home, evidence, [], staging)
    assert cmd[0] == args.bwrap_bin
    for flag in ("--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try",
                 "--clearenv", "--unshare-user", "--disable-userns"):
        assert flag in cmd
    assert has(cmd, "--cap-drop", "ALL") and has(cmd, "--setenv", "HOME", home)
    assert has(cmd, "--tmpfs", home) and has(cmd, "--tmpfs", trust / "keys")
    for path in (trust / "credentials.env", home / ".local/state/ar-observer/observer.token"):
        assert has(cmd, "--ro-bind", "/dev/null", path)
    assert has(cmd, "--ro-bind", evidence, evidence) and has(cmd, "--chdir", evidence, "--")
    assert cmd.count("--bind") == int(role == "drafter")
    if staging:
        assert has(cmd, "--bind", staging, "/out")
    for path in (home, trust, tmp_path, "/tmp", "/proc", "/"):
        assert not any(has(cmd, flag, path, path) for flag in ("--ro-bind", "--ro-bind-try", "--bind"))
    assert not any("07_referee/rounds/" in arg or ".ed25519" in arg for arg in cmd)
    with pytest.raises(ValueError):
        PC["sandbox"](args, home, evidence, [], None if staging else tmp_path / "unsafe")
    inner = PC["command"](args, home)
    assert args.model in inner
    if family == "anthropic":
        assert has(inner, "--permission-mode", "auto", "--process-model", "in-process")
        assert "dangerous" not in inner
    else:
        tools = "read,grep,find,ls" + (",write,edit" if staging else "")
        assert has(inner, "--tools", tools, "--no-mcp", "--no-extensions", "--no-session", "--no-context-files",
                   "--no-skills", "--no-approve")


def test_five_existing_keys_only(tmp_path):
    trust = tmp_path / "trust"
    trust.mkdir(mode=0o700)
    keys = trust / "keys"
    keys.mkdir(mode=0o700)
    roles = ("owner", "sweep", "redteam-google", "redteam-openai", "redteam-anthropic")
    expected = {keys / (name + ".ed25519") for name in roles}
    for path in expected:
        path.write_bytes(base64.b64encode(os.urandom(64)) + b"\n")
        path.chmod(0o600)
    before = {path: path.read_bytes() for path in expected}
    assert PC["key_paths"](trust) == expected
    assert before == {path: path.read_bytes() for path in keys.iterdir()}
    path = keys / "redteam-openai.ed25519"
    path.chmod(0o644)
    with pytest.raises(ValueError):
        PC["key_paths"](trust)
    path.chmod(0o600)
    os.link(path, tmp_path / "link")
    with pytest.raises(ValueError):
        PC["key_paths"](trust)
    (tmp_path / "link").unlink()
    path.rename(keys / "openai.key")
    with pytest.raises(ValueError):
        PC["key_paths"](trust)


@pytest.mark.parametrize("role", ROLES)
def test_scientific_framing_and_no_template_payload(role):
    nonce = "a" * 32
    text = PC["prompt"](role, nonce)
    assert "scientific" in text and "evidence" in text
    assert text.count(nonce) == 1 and "BEGIN-" + nonce not in text and "END-" + nonce not in text
    assert not re.search(r"APPROVE|REQUEST_CHANGES|code review|git|\.agents|spec-review", text)
    assert ("/out" in text) == (role == "drafter")


def answer(report="The proof is complete."):
    return {"report": report, "structured": {"schema_version": "ar.statement_audit.v1", "entries": [],
            "citation_semantics": [], "verdict": "APPROVE", "prior_finding_resolutions": []}}


def frame(obj):
    return {"complete": True, "text": "header\nBEGIN-id\n" + json.dumps(obj, indent=2) + "\nEND-id\n"}


@pytest.mark.parametrize("damage", ["partial", "truthy", "truncated", "missing-end", "missing-start", "ambiguous",
                                    "bad-object", "duplicate", "oversize", "broken-wrap"])
def test_truncated_or_ambiguous_channel_rejected(damage):
    result = frame(answer())
    if damage == "partial":
        result["complete"] = False
    elif damage == "truthy":
        result["complete"] = 1
    elif damage == "truncated":
        result["truncated"] = True
    elif damage == "missing-end":
        result["text"] = result["text"][:-6]
    elif damage == "missing-start":
        result["text"] = result["text"].replace("BEGIN-id", "")
    elif damage == "ambiguous":
        result["text"] += "END-id"
    elif damage == "bad-object":
        result["text"] = result["text"].replace("{", "[")
    elif damage == "duplicate":
        result["text"] = result["text"].replace('"report":', '"report":"changed","report":')
    elif damage == "oversize":
        result = frame(answer("x" * PC["LIMIT"]))
    else:
        result["text"] = result["text"].replace("proof", "pr\noof")
    with pytest.raises(ValueError):
        PC["response"](result, "id", ())


@pytest.mark.parametrize("family", ["google", "openai", "anthropic"])
def test_oauth_copy_filtered_and_echo_rejected_in_either_output(tmp_path, family):
    private = tmp_path / "private"
    private.mkdir(mode=0o700)
    if family == "anthropic":
        auth = tmp_path / ".local/share/devin/credentials.toml"
        raw = '[auth]\naccess_token="offline-only"\n'
    else:
        auth = tmp_path / ".pi/agent/auth.json"
        provider = "google-ai-ultra" if family == "google" else "openai"
        raw = json.dumps({provider: {"access": "offline-only"}, "other": {"access": "sibling"}})
    auth.parent.mkdir(parents=True)
    auth.write_text(raw)
    auth.chmod(0o600)
    mount, sensitive = PC["oauth_mount"](config(tmp_path, family), tmp_path, private)
    assert mount == ["--ro-bind", str(private / auth.name), str(auth)]
    assert "sibling" not in Path(mount[1]).read_text() and auth.read_text() == raw
    for echo in ("offline-only", "offline-%6fnly", "offline-%256fnly", base64.b64encode(b"offline-only").decode()):
        obj = answer()
        obj["structured"]["entries"].append({"detail": echo})
        for sample in (obj, answer(echo)):
            with pytest.raises(ValueError):
                PC["response"](frame(sample), "id", sensitive)
    auth.chmod(0o644)
    with pytest.raises(ValueError):
        PC["oauth_mount"](config(tmp_path, family), tmp_path, private)


@pytest.mark.parametrize("path", ["/etc/passwd", "../keys/owner.ed25519", "04_proof/Solution/../../secret.lean",
                                  "07_referee/rounds/r1/c1_review.json", "prior/editor_audit.json", "credentials.env",
                                  "observer.token", "06_paper/figure_inputs/../x.pdf", "06_paper/explorer/index.html",
                                  "04_proof/Solution/α.lean", "06_paper/pages/page-１.png"])
def test_no_sibling_or_escape_paths(path):
    assert not PC["allowed_input"](path, "formalist")


@pytest.mark.parametrize("name", [".hidden.pdf", "dir/.hidden.svg", "dir.v1/x.eps", "α.pdf", "nested/α.svg",
                                   "fig.tex", "fig.tikz", "fig.pgf", "fig.png", "fig.PDF"])
def test_vector_paths_match_the_sealed_inventory(tmp_path, name):
    for valid in ("x.pdf", "-_1/v2/fig.1.eps", "dir/_f.svg"):
        assert PC["allowed_input"]("06_paper/figure_inputs/" + valid, "formalist")
    assert not PC["allowed_input"]("06_paper/figure_inputs/" + name, "formalist")
    staging = draft_tree(tmp_path)
    path = staging / "figure_inputs" / name
    path.parent.mkdir(parents=True)
    path.write_bytes(b"figure")
    path.chmod(0o600)
    with pytest.raises(ValueError):
        PC["drafts"](staging, ())


def draft_tree(tmp_path):
    staging = tmp_path / "out"
    staging.mkdir()
    for filename in PC["DRAFT"]:
        (staging / filename).write_bytes(b"{}" if filename.endswith(".json") else b"safe")
        (staging / filename).chmod(0o600)
    assert set(PC["drafts"](staging, ())["files"]) == PC["DRAFT"]
    return staging


def test_hardlinked_draft_output_rejected(tmp_path):
    staging = draft_tree(tmp_path)
    (staging / "figure_inputs").mkdir()
    figure = staging / "figure_inputs/diagram.pdf"
    figure.write_bytes(b"vector")
    figure.chmod(0o600)
    assert "figure_inputs/diagram.pdf" in PC["drafts"](staging, ())["files"]
    os.link(figure, staging / "figure_inputs/copy.pdf")
    with pytest.raises(ValueError):
        PC["drafts"](staging, ())


def test_staging_and_rebutter_return_only_whitelisted_files(tmp_path):
    evidence, staging = tmp_path / "evidence", draft_tree(tmp_path)
    evidence.mkdir()
    name = "04_proof/Solution/Main.lean"
    request = {"task": "Write the proof", "bindings": {}, "evidence": {name: base64.b64encode(b"theorem").decode()}}
    assert PC["stage"](json.dumps(request).encode(), "drafter", evidence) == {}
    assert (evidence / name).read_bytes() == b"theorem"
    (staging / "figure_inputs").mkdir()
    leaked = staging / "figure_inputs/secret-echo.pdf"
    leaked.write_text("safe")
    with pytest.raises(ValueError):
        PC["drafts"](staging, ("secret-echo",))
    leaked.unlink()
    (staging / "claim_map.json").write_bytes(br'{"detail":"secret-\u0065cho"}')
    with pytest.raises(ValueError):
        PC["drafts"](staging, ("secret-echo",))
    (staging / "claim_map.json").write_bytes(b"{}")
    unexpected = staging / "build_tables.py"
    unexpected.write_text("invalid")
    with pytest.raises(ValueError):
        PC["drafts"](staging, ())
    unexpected.unlink()
    (staging / "paper.tex").write_bytes(b"secret-echo")
    with pytest.raises(ValueError):
        PC["drafts"](staging, ("secret-echo",))
    (staging / "paper.tex").unlink()
    (staging / "paper.tex").symlink_to(evidence / name)
    with pytest.raises(ValueError):
        PC["drafts"](staging, ())


@pytest.mark.parametrize("folder,relative", [("04_proof/Solution/", True), ("06_paper/pages/", False),
                                               ("06_paper/figure_inputs/", False)])
def test_read_only_inventory_is_exact(folder, relative):
    path = folder + "sample"
    record = {"path": path.split("/", 1)[1] if relative else path, "sha256": PC["digest"](b"original")}
    files = {path: b"original", "source": PC["canonical"]({"refs": [record]})}
    PC["check_inventory"](files, "source", "refs", folder)
    for altered in ({**files, path: b"changed"}, {**files, folder + "extra": b"unexpected"},
                    {"source": files["source"]}, {**files, "source": PC["canonical"]({"refs": [record, record]})}):
        with pytest.raises(ValueError):
            PC["check_inventory"](altered, "source", "refs", folder)


def test_pc_run_identity_and_prior_report_binding():
    files = dict.fromkeys(PC["BINDINGS"], b"evidence")
    files.update({"06_paper/build_meta.json": b'{"figure_inputs":[]}',
                  "06_paper/pdf_visual_lint.json": b'{"pages":[]}',
                  "05_verify/audit-receipt.json": b'{"solution_files":[]}',
                  "prior/round_receipt.json": b"{}",
                  "prior/rebuttal_delta.json": PC["canonical"]({"report_sha256": PC["digest"](b"revision")})})
    bindings = {field + "_sha256": PC["digest"](files[path]) for path, field in PC["BINDINGS"].items()}
    bindings.update(run_id="round-trip", round=2, venue_profile="formal-math",
                    prior_round_receipt_sha256=PC["digest"](files["prior/round_receipt.json"]),
                    prior_rebuttal_delta_sha256=PC["digest"](files["prior/rebuttal_delta.json"]))
    PC["check_evidence"]("formalist", bindings, files)
    files["prior/rebuttal_delta.md"] = b"revision"
    PC["check_evidence"]("formalist", bindings, files)
    PC["check_evidence"]("formalist", dict(bindings, run_id="round 2!"), files)
    for invalid in (None, 1, [], "", " \t\n", " abc", "abc ", "a\tb", "a\nb", "a\x00b", "a\x7fb", "café"):
        with pytest.raises(ValueError):
            PC["check_evidence"]("formalist", dict(bindings, run_id=invalid), files)
    files["prior/rebuttal_delta.md"] += b"!"
    with pytest.raises(ValueError):
        PC["check_evidence"]("formalist", bindings, files)


def test_prior_report_requires_delta_json():
    with pytest.raises(ValueError):
        PC["check_evidence"]("drafter", {}, {"prior/rebuttal_delta.md": b"revision"})


def test_whole_turn_and_parent_owned_identity(monkeypatch, tmp_path):
    args = config(tmp_path)
    obj = answer("Complete report.\n" * 1000)
    obj["structured"]["entries"] = [{"finding_id": str(i)} for i in range(500)]
    events = []
    nonce = None

    def fake_call(cmd):
        nonlocal nonce
        events.append(cmd)
        if cmd[1] == "keep":
            return b'{"keep":false}'
        if cmd[1] == "wait":
            return b'{"ended":true,"status":"idle","reason":"status"}'
        if cmd[1] == "send":
            nonce = re.search(r"nonce=([0-9a-f]{32})", cmd[-1]).group(1)
            return b'{"started":true,"wait":{"ended":true,"status":"done","reason":"status"}}'
        if cmd[1] == "read":
            result = frame(obj)
            result["text"] = result["text"].replace("-id\n", "-" + nonce + "\n")
            return json.dumps(result).encode()
        return b""

    def mock_sign(route, domain, payload):
        assert route == args and domain == "pc-review" and events[-1][0] == "cleanup"
        assert payload["report_sha256"] == hashlib.sha256(obj["report"].encode()).hexdigest()
        assert payload["structured_output_sha256"] == hashlib.sha256(PC["canonical"](obj["structured"])).hexdigest()
        return "signed"

    scope = PC["review"].__globals__
    monkeypatch.setitem(scope, "call", fake_call)
    monkeypatch.setitem(scope, "sign", mock_sign)
    monkeypatch.setitem(PC["TRANSPORT"], "cleanup", lambda hc, name: events.append(["cleanup", hc, name]))
    result = PC["review"](args, tmp_path, tmp_path / "evidence", tmp_path / "private", None, {"round": 1})
    assert events[0][1:4] == ["Autoresearcher", "--bg", "--raw"]
    assert has(events[4], "read", "--json", "--lines", "100000")
    assert result["envelope"]["session_id"] == events[-1][2]
    assert result["envelope"]["signature"] == "signed"
    assert result["report"] == obj["report"] and json.loads(result["structured"]) == obj["structured"]
