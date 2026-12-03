"""Offline study export: reproducible local notes, not a scientific acceptance gate."""

import hashlib
import json
import tempfile
from pathlib import Path

import pytest

from engine.study_guide_exporter import NOTICE, OPR02, export_opr02, main, render_bundle
from learn import REQUIRED_GUIDE_FILES
from learn.build_pack import build_study_pack

ROOT = Path(__file__).resolve().parents[2]


@pytest.fixture()
def scratch():
    parent = Path.home() / ".local/state/autoresearcher/tmp"
    parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="study-test-", dir=parent) as directory:
        yield Path(directory)


def small_bundle(root):
    evidence = root / "model.txt"
    evidence.write_bytes(b"Finite test model, version 1.\n")
    bundle = {
        "version": 1,
        "title": "Small model",
        "topic": "finite-model",
        "sections": {k: [f"Sample {k}."] for k in ("map", "propositions", "traps", "practice")},
        "evidence": {"model.txt": hashlib.sha256(evidence.read_bytes()).hexdigest()},
    }
    bundle["sections"]["propositions"].append({"source": "model.txt", "lines": [1, 1]})
    path = root / "small.json"
    path.write_text(json.dumps(bundle), encoding="utf-8")
    return path


def test_live_opr02_export_matches_checked_in_learnharness_pack(capsys):
    # Use the existing importer-facing validator; no server and no LearnHarness profile.
    pack = build_study_pack("opr-02", repo_root=ROOT, guides_root=ROOT / "learn/guides")
    notes = render_bundle(ROOT, OPR02).notes
    assert tuple(e.filename for e in pack.entries) == REQUIRED_GUIDE_FILES
    assert tuple(e.source_path.read_bytes() for e in pack.entries) == tuple(
        note.encode("utf-8") for note in notes
    )
    brief = export_opr02(ROOT)
    assert main(["--repo-root", str(ROOT)]) == 0
    assert capsys.readouterr().out == brief
    assert "AroProofs.BridgeZonotopeEnvelope" in brief and "envelopeAt_iff_policy" in brief
    assert "AroProofs.P6.terminal_buffer_exact" in brief
    assert "AroProofs.P6.refuted_parent_c83f2a6" in brief and "156 < 2046/13" in brief
    assert "perishable" in brief and "not a fresh kernel check" in brief and NOTICE in brief
    assert str(ROOT) not in brief


def test_other_bundle_and_idempotent_cli_export(scratch):
    bundle = small_bundle(scratch)
    args = ["--repo-root", str(scratch), "--bundle", bundle.name, "--guides-root", str(scratch)]
    assert main(args) == 0
    first = build_study_pack("finite-model", guides_root=scratch, repo_root=scratch)
    brief = render_bundle(scratch, Path(bundle.name))
    assert "OPR-02" not in brief.markdown()
    assert "`model.txt:1–1`\n\n```\nFinite test model, version 1.\n```" in brief.notes[1]
    assert brief.notes[0].startswith("# Small model — Intuition and model map\n")
    assert main(args) == 0
    second = build_study_pack("finite-model", guides_root=scratch, repo_root=scratch)
    assert second.entries == first.entries


@pytest.mark.parametrize("missing", [False, True], ids=["modified", "missing"])
def test_evidence_drift_blocks_export_before_writes(scratch, missing, capsys):
    bundle = small_bundle(scratch)
    if missing:
        (scratch / "model.txt").unlink()
    else:
        (scratch / "model.txt").write_bytes(b"Changed")
    dest = scratch / "guides"
    with pytest.raises(SystemExit) as err:
        main(["--repo-root", str(scratch), "--bundle", bundle.name, "--guides-root", str(dest)])
    assert err.value.code != 0
    capture = capsys.readouterr()
    assert not capture.out and "model.txt" in capture.err
    assert not dest.exists()


@pytest.mark.parametrize("name,span", [("not-pinned", [1, 1]), ("model.txt", [1, 2])])
def test_bad_excerpt_fails_closed(scratch, name, span):
    bundle = small_bundle(scratch)
    data = json.loads(bundle.read_text(encoding="utf-8"))
    data["sections"]["propositions"] = [{"source": name, "lines": span}]
    bundle.write_text(json.dumps(data), encoding="utf-8")
    with pytest.raises(ValueError):
        render_bundle(scratch, Path(bundle.name))


@pytest.mark.parametrize(
    ("field", "bad_value"),
    [
        ("topic", "../escape"),
        ("sections", {}),
        ("evidence", {}),
        ("evidence", {"../outside-file": "0" * 64}),
        ("verified", True),  # no status-setting field in a study bundle
    ],
)
def test_invalid_bundles_are_rejected(scratch, field, bad_value):
    bundle = small_bundle(scratch)
    data = json.loads(bundle.read_text(encoding="utf-8"))
    data[field] = bad_value
    bundle.write_text(json.dumps(data), encoding="utf-8")
    with pytest.raises(ValueError):
        render_bundle(scratch, Path(bundle.name))
