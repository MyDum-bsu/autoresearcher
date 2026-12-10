"""Offline contract tests for the Google Cloud Build CI pipeline (cloudbuild.yaml)."""

from __future__ import annotations

import pathlib
import re

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]
CLOUDBUILD_PATH = ROOT / "cloudbuild.yaml"
LEGACY_GHA_PATH = ROOT / ".github" / "workflows" / "ci.yml"
README_PATH = ROOT / "README.md"
DOCS_PATH = ROOT / "docs" / "CLOUD_BUILD_CI.md"

UNESCAPED_DOLLAR_RE = re.compile(r"(?<!\$)\$(?!\$)(?:[A-Za-z_][A-Za-z0-9_]*|\{|\()")
FORBIDDEN_HOST_OR_SECRET_RES = (
    re.compile(r"(?:/ho" + r"me/|/me" + r"dia/|/Us" + r"ers/|[A-Za-z]:\\Us" + r"ers\\)"),
    re.compile(r"(?:gh" + r"p_|github_" + r"pat_|AK" + r"IA[0-9A-Z]{16}|AI" + r"za[0-9A-Za-z\-_]{35})"),
    re.compile(r"127\.0\.0\.1:44" + r"100|localhost:44" + r"100"),
)


def _load_cloudbuild() -> dict:
    raw = CLOUDBUILD_PATH.read_text(encoding="utf-8")
    data = yaml.safe_load(raw)
    assert isinstance(data, dict)
    return data


def _step_by_id(cfg: dict, step_id: str) -> dict:
    steps = cfg.get("steps", [])
    matches = [s for s in steps if isinstance(s, dict) and s.get("id") == step_id]
    assert len(matches) == 1, f"expected single step id={step_id!r}, got {len(matches)}"
    return matches[0]


def test_github_actions_workflow_retired() -> None:
    assert not LEGACY_GHA_PATH.exists(), ".github/workflows/ci.yml must remain retired"


def test_cloudbuild_structure_logging_and_escaping() -> None:
    raw = CLOUDBUILD_PATH.read_text(encoding="utf-8")
    cfg = _load_cloudbuild()

    assert cfg.get("options", {}).get("logging") == "CLOUD_LOGGING_ONLY"
    # Default worker pool keeps builds on Cloud Build's Always Free tier.
    assert "machineType" not in cfg.get("options", {})
    assert re.fullmatch(r"\d+s", str(cfg.get("timeout", "")))

    for pat in FORBIDDEN_HOST_OR_SECRET_RES:
        assert pat.search(raw) is None, f"forbidden pattern matched in cloudbuild.yaml: {pat.pattern}"

    for step in cfg["steps"]:
        script_args = " ".join(str(a) for a in step.get("args", []))
        assert UNESCAPED_DOLLAR_RE.search(script_args) is None, (
            f"step {step.get('id')!r} has an unescaped single-$ shell token; "
            "Cloud Build requires $$ for shell variables and command substitutions"
        )


def test_python_verify_step_contract() -> None:
    cfg = _load_cloudbuild()
    step = _step_by_id(cfg, "python-verify")
    assert step["name"].startswith("python:3.12")
    body = "\n".join(str(a) for a in step["args"])

    for pkg in ("pyyaml", "sympy", "pypdf", "pytest", "numpy", "scipy"):
        assert pkg in body, f"python-verify must install {pkg}"

    for target in (
        "verify-public-hygiene",
        "git archive HEAD",
        "verify-m0",
        "verify-counterexamples",
        "verify-corpus",
        "verify-transfer",
        "verify-falsifiers",
        "verify-lean",
        "verify-literature",
        "verify-discovery",
        "verify-remote",
        "verify-run02",
        "verify-learn",
        "verification/gates/verify_guides.py --no-style",
        "pytest",
        "engine domains",
    ):
        assert target in body, f"python-verify missing required command/target: {target}"


def test_lean_verify_step_contract() -> None:
    cfg = _load_cloudbuild()
    step = _step_by_id(cfg, "lean-verify")
    body = "\n".join(str(a) for a in step["args"])

    for token in (
        "elan-init.sh",
        "verification/lean/lean-toolchain",
        "lake exe cache get || true",
        "LEAN_NUM_THREADS=1 lake build",
        "AroProofs.Inventory",
        "BridgeFormalV2.Model",
        "BridgeFormalV2.Goals",
        "verify-lean",
        "verify-lean-compile",
        "verify-atlas",
        "verify-claim",
        "test_ogu_live_controls_and_lean_receipt",
    ):
        assert token in body, f"lean-verify missing required command/target: {token}"


def test_readme_and_docs_match_cloudbuild_ci() -> None:
    readme = README_PATH.read_text(encoding="utf-8")
    assert "actions/workflows/ci.yml" not in readme
    assert ".github/workflows/ci.yml" not in readme
    assert "cloudbuild.yaml" in readme
    assert "Google_Cloud_Build" in readme

    docs = DOCS_PATH.read_text(encoding="utf-8")
    assert "gcloud builds triggers create github" in docs
    assert "MyDum-bsu" in docs and "autoresearcher" in docs
    for pat in FORBIDDEN_HOST_OR_SECRET_RES:
        assert pat.search(docs) is None
