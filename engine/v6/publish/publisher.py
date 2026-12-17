"""End-to-end publication bundle generator invoked by `ar-v6 publish`.

Fail-closed guarantees (P0-4 & P1-6):
  - Rejects any symlink anywhere along the ancestor chain of Challenge, Solution, receipt,
    verifier binary, or output paths.
  - Requires a live executable `--verifier-bin` (`ar-v6`) and ALWAYS runs a fresh live
    `ar-v6 verify` replay against the on-disk Challenge.lean and Solution/ before publishing.
  - Rejects missing/invalid/unverified/forged `audit-receipt.json` (requires status=="verified",
    comparator_pass is True, leanchecker_pass is True, sorry_count == 0, allowed axioms,
    sandbox_enforced is True on live replay, and 100% match between supplied receipt and live
    replay on challenge_sha256, solution_files digests, target_decl, resolved_proof_decl,
    resolved_goal_decl, challenge_decl, and axioms).
  - Refuses malformed evolution trajectories missing real numeric `best_fitness` (zero synthetic 0.0).
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile
from typing import Any

from engine.v6.compressor import replay_args, replay_env
from engine.v6.path_guard import reject_symlink_chain
from engine.v6.publish.dag_parser import parse_lemma_dag
from engine.v6.publish.explorer import write_explorer_html
from engine.v6.publish.figures import generate_all_figures
from engine.v6.publish.paper import compile_paper_pdf, render_paper_tex
from engine.v6.publish.validation import validate_evolution_history
from engine.v6.telemetry_db import build_report

ALLOWED_AXIOMS = frozenset({"propext", "Classical.choice", "Quot.sound"})
HEX64_RE = re.compile(r"^[0-9a-f]{64}$")


def _sha256_file(path: pathlib.Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _collect_solution_digests(solution: pathlib.Path) -> dict[str, str]:
    reject_symlink_chain(solution, "Solution")
    if solution.is_symlink():
        raise ValueError(f"symlink forbidden at solution path: {solution}")
    if not solution.exists():
        raise FileNotFoundError(f"solution path not found: {solution}")
    if solution.is_file():
        return {solution.name: _sha256_file(solution)}
    if not solution.is_dir():
        raise ValueError(f"solution path must be a regular file or directory: {solution}")

    sol_root = solution.resolve()
    digests: dict[str, str] = {}
    for dirpath, dirnames, filenames in os.walk(solution, followlinks=False):
        dp = pathlib.Path(dirpath)
        if dp.is_symlink():
            raise ValueError(f"symlink directory forbidden inside Solution: {dp}")
        for dname in list(dirnames):
            cdir = dp / dname
            if cdir.is_symlink():
                raise ValueError(f"symlink forbidden inside Solution: {cdir}")
            if dname.startswith("."):
                dirnames.remove(dname)
        for fname in sorted(filenames):
            child = dp / fname
            if child.is_symlink():
                raise ValueError(f"symlink forbidden inside Solution: {child}")
            if not fname.endswith(".lean"):
                continue
            if not child.is_file():
                raise ValueError(f"non-regular file forbidden inside Solution: {child}")
            if not child.resolve().is_relative_to(sol_root):
                raise ValueError(f"path escape outside Solution root: {child}")
            rel = "Solution/" + child.relative_to(solution).as_posix()
            digests[rel] = _sha256_file(child)
    if not digests:
        raise ValueError(f"no .lean files found under solution path: {solution}")
    return digests


def _solution_digest_map(receipt: dict[str, Any]) -> dict[str, str]:
    rec_sol_list = receipt.get("solution_files")
    if not isinstance(rec_sol_list, list) or not rec_sol_list:
        raise ValueError("audit receipt missing non-empty solution_files inventory")
    rec_sol_map: dict[str, str] = {}
    for entry in rec_sol_list:
        if not isinstance(entry, dict):
            raise ValueError("invalid solution_files entry in audit receipt")
        p_key = str(entry.get("path") or "")
        sha_val = str(entry.get("sha256") or "").lower()
        if not p_key or not HEX64_RE.match(sha_val):
            raise ValueError(f"invalid solution_files entry digest: {entry!r}")
        if p_key in rec_sol_map:
            raise ValueError(f"duplicate solution_files entry in receipt: {p_key}")
        rec_sol_map[p_key] = sha_val
    return rec_sol_map


def validate_receipt_and_sources(
    challenge: pathlib.Path,
    solution: pathlib.Path,
    receipt_path: pathlib.Path,
) -> dict[str, Any]:
    """Fail-closed validation binding on-disk Challenge/Solution digests to a verified receipt."""
    reject_symlink_chain(challenge, "Challenge.lean")
    reject_symlink_chain(solution, "Solution")
    reject_symlink_chain(receipt_path, "receipt")

    if receipt_path.is_symlink():
        raise ValueError(f"symlink forbidden at receipt path: {receipt_path}")
    if not receipt_path.is_file():
        raise FileNotFoundError(f"audit receipt missing: {receipt_path}")
    try:
        raw_text = receipt_path.read_text(encoding="utf-8")
        receipt = json.loads(raw_text)
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid JSON in audit receipt {receipt_path}: {exc}") from exc

    if not isinstance(receipt, dict) or not receipt:
        raise ValueError("audit receipt is empty or not a JSON object")
    if receipt.get("outcome") == "archive_replay":
        raise ValueError("refusing to publish archive_replay receipt (SEC-09)")
    if receipt.get("status") != "verified":
        raise ValueError(f"refusing to publish unverified receipt (status={receipt.get('status')!r})")
    if receipt.get("comparator_pass") is not True:
        raise ValueError("refusing to publish receipt with comparator_pass != true")
    if receipt.get("leanchecker_pass") is not True:
        raise ValueError("refusing to publish receipt with leanchecker_pass != true")
    if receipt.get("sorry_count") != 0:
        raise ValueError(f"refusing to publish receipt with sorry_count={receipt.get('sorry_count')!r}")

    for decl_key in ("target_decl", "resolved_proof_decl", "resolved_goal_decl", "challenge_decl"):
        decl_val = receipt.get(decl_key)
        if not isinstance(decl_val, str) or not decl_val.strip():
            raise ValueError(f"audit receipt missing non-empty {decl_key}")

    axioms = receipt.get("axioms")
    if not isinstance(axioms, list) or not all(isinstance(a, str) for a in axioms):
        raise ValueError("audit receipt missing valid axioms list")
    bad_axioms = sorted(set(axioms) - ALLOWED_AXIOMS)
    if bad_axioms:
        raise ValueError(f"audit receipt contains unapproved axioms: {bad_axioms}")

    if challenge.is_symlink():
        raise ValueError(f"symlink forbidden at Challenge.lean: {challenge}")
    if not challenge.is_file():
        raise FileNotFoundError(f"Challenge.lean not found: {challenge}")

    rec_chal_sha = str(receipt.get("challenge_sha256") or "").lower()
    if not HEX64_RE.match(rec_chal_sha):
        raise ValueError("audit receipt missing valid 64-hex challenge_sha256")
    actual_chal_sha = _sha256_file(challenge)
    if actual_chal_sha != rec_chal_sha:
        raise ValueError(
            f"Challenge.lean SHA-256 mismatch: disk={actual_chal_sha} != receipt={rec_chal_sha}"
        )

    rec_sol_map = _solution_digest_map(receipt)
    actual_sol_map = _collect_solution_digests(solution)
    if set(actual_sol_map.keys()) != set(rec_sol_map.keys()):
        raise ValueError(
            "Solution file set mismatch between disk and receipt: "
            f"disk={sorted(actual_sol_map)} != receipt={sorted(rec_sol_map)}"
        )
    for rel_path, expected_sha in rec_sol_map.items():
        if actual_sol_map[rel_path] != expected_sha:
            raise ValueError(
                f"Solution file SHA-256 mismatch for {rel_path}: "
                f"disk={actual_sol_map[rel_path]} != receipt={expected_sha}"
            )
    return receipt


def _run_live_verifier_replay(
    *,
    verifier_bin: pathlib.Path,
    challenge: pathlib.Path,
    solution: pathlib.Path,
    target_decl: str,
    challenge_decl: str = "",
) -> dict[str, Any]:
    """Execute live sandboxed `ar-v6 verify` replay and return the authenticated live receipt."""
    reject_symlink_chain(verifier_bin, "verifier_bin")
    if not verifier_bin.is_file() or not os.access(verifier_bin, os.X_OK):
        raise ValueError(f"mandatory --verifier-bin missing or not executable: {verifier_bin}")

    with tempfile.TemporaryDirectory(prefix="ar-v6-pub-replay-") as tmp:
        live_receipt_path = pathlib.Path(tmp) / "live_audit_receipt.json"
        cmd = [
            str(verifier_bin),
            "verify",
            "--challenge",
            str(challenge),
            "--solution",
            str(solution),
            "--target",
            target_decl,
            "--receipt",
            str(live_receipt_path),
            *replay_args(),
        ]
        if challenge_decl:
            cmd.extend(["--challenge-decl", challenge_decl])
        proc = subprocess.run(
            cmd,
            env=replay_env(),
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=300,
        )
        if proc.returncode != 0:
            raise ValueError(f"live verifier replay rejected target {target_decl!r} (exit {proc.returncode})")
        if not live_receipt_path.is_file():
            raise ValueError("live verifier replay exited 0 without writing audit receipt")
        live_receipt = validate_receipt_and_sources(challenge, solution, live_receipt_path)
        if live_receipt.get("sandbox_enforced") is not True:
            raise ValueError("live verifier replay did not enforce sandbox_enforced=true")
        return live_receipt


def _assert_receipts_match(supplied: dict[str, Any], live: dict[str, Any]) -> None:
    """Assert 100% agreement between a caller-supplied receipt and the live verifier replay."""
    if supplied.get("outcome") == "archive_replay" or live.get("outcome") == "archive_replay":
        raise ValueError("refusing to publish archive_replay receipt (SEC-09)")
    for bool_key in ("comparator_pass", "leanchecker_pass"):
        if supplied.get(bool_key) is not True or live.get(bool_key) is not True:
            raise ValueError(f"receipt mismatch on {bool_key}")
    if supplied.get("status") != "verified" or live.get("status") != "verified":
        raise ValueError("receipt status mismatch against live verifier replay")
    if supplied.get("sorry_count") != 0 or live.get("sorry_count") != 0:
        raise ValueError("receipt sorry_count mismatch against live verifier replay")

    if str(supplied.get("challenge_sha256", "")).lower() != str(live.get("challenge_sha256", "")).lower():
        raise ValueError("supplied receipt challenge_sha256 disagrees with live verifier replay")

    if _solution_digest_map(supplied) != _solution_digest_map(live):
        raise ValueError("supplied receipt solution_files digests disagree with live verifier replay")

    for decl_key in ("target_decl", "resolved_proof_decl", "resolved_goal_decl", "challenge_decl"):
        sup_val = supplied.get(decl_key)
        live_val = live.get(decl_key)
        if not isinstance(sup_val, str) or not sup_val.strip():
            raise ValueError(f"supplied receipt missing non-empty {decl_key}")
        if not isinstance(live_val, str) or not live_val.strip():
            raise ValueError(f"live verifier receipt missing non-empty {decl_key}")
        if sup_val != live_val:
            raise ValueError(
                f"supplied receipt {decl_key}={sup_val!r} != live verifier {decl_key}={live_val!r}"
            )

    if set(supplied.get("axioms") or []) != set(live.get("axioms") or []):
        raise ValueError(
            f"supplied receipt axioms={supplied.get('axioms')!r} != live verifier axioms={live.get('axioms')!r}"
        )


def _guard_child_artifact(path: pathlib.Path, label: str) -> pathlib.Path:
    reject_symlink_chain(path, label)
    if path.is_symlink():
        raise ValueError(f"symlink forbidden at {label}: {path}")
    return path


def publish_bundle(
    *,
    challenge: pathlib.Path,
    solution: pathlib.Path,
    out_dir: pathlib.Path,
    receipt_path: pathlib.Path | None = None,
    verifier_bin: pathlib.Path | None = None,
    target_decl: str = "",
    challenge_decl: str = "",
    title: str = "Autoresearcher Verified Proof",
    telemetry_db: pathlib.Path | None = None,
    evolution_log: pathlib.Path | None = None,
    screenshot: bool = False,
) -> dict[str, Any]:
    # P1-6: Full ancestor-chain symlink checks on EVERY input/output/child path BEFORE any work.
    reject_symlink_chain(challenge, "Challenge.lean")
    reject_symlink_chain(solution, "Solution")
    reject_symlink_chain(out_dir, "out")
    if verifier_bin is not None:
        reject_symlink_chain(verifier_bin, "verifier_bin")
    if receipt_path is not None:
        reject_symlink_chain(receipt_path, "receipt")
    if telemetry_db is not None:
        reject_symlink_chain(telemetry_db, "telemetry_db")
    if evolution_log is not None:
        reject_symlink_chain(evolution_log, "evolution_log")

    planned_children = [
        ("audit-receipt.json", out_dir / "audit-receipt.json"),
        ("explorer.html", out_dir / "explorer.html"),
        ("fig_dag.pdf", out_dir / "fig_dag.pdf"),
        ("fig_evolution.pdf", out_dir / "fig_evolution.pdf"),
        ("fig_geometry.pdf", out_dir / "fig_geometry.pdf"),
        ("paper.tex", out_dir / "paper.tex"),
        ("paper.pdf", out_dir / "paper.pdf"),
        ("paper.aux", out_dir / "paper.aux"),
        ("paper.log", out_dir / "paper.log"),
        ("paper.out", out_dir / "paper.out"),
    ]
    if screenshot:
        planned_children.append(("explorer_desktop.png", out_dir / "explorer_desktop.png"))
    for child_label, child_path in planned_children:
        _guard_child_artifact(child_path, child_label)

    # P0-4: Live verifier replay is MANDATORY — fail closed if --verifier-bin is omitted or unusable.
    if verifier_bin is None:
        raise ValueError("missing required --verifier-bin; publish refuses unauthenticated receipts without live replay")

    supplied_receipt: dict[str, Any] | None = None
    if receipt_path is not None:
        supplied_receipt = validate_receipt_and_sources(challenge, solution, receipt_path)

    eff_target = target_decl.strip() or (
        str(supplied_receipt["target_decl"]).strip() if supplied_receipt is not None else ""
    )
    if not eff_target:
        raise ValueError("target_decl is required (via --target or a valid --receipt)")
    if supplied_receipt is not None and eff_target != supplied_receipt["target_decl"]:
        raise ValueError(
            f"--target {eff_target!r} disagrees with supplied receipt target_decl {supplied_receipt['target_decl']!r}"
        )

    # P0-4: NEVER read challenge_decl from an untrusted --receipt JSON to steer live replay!
    # Only an explicit CLI --challenge-decl flag may bind a differently named Challenge specification.
    eff_challenge_decl = challenge_decl.strip()

    # Validate evolution log strictly BEFORE live replay or creating out_dir.
    evolution_data: dict[str, Any] | None = None
    if evolution_log is not None:
        reject_symlink_chain(evolution_log, "evolution_log")
        if not evolution_log.is_file():
            raise FileNotFoundError(f"evolution log not found: {evolution_log}")
        evolution_data = json.loads(evolution_log.read_text(encoding="utf-8"))
        validate_evolution_history(evolution_data)

    live_receipt = _run_live_verifier_replay(
        verifier_bin=verifier_bin,
        challenge=challenge,
        solution=solution,
        target_decl=eff_target,
        challenge_decl=eff_challenge_decl,
    )
    if supplied_receipt is not None:
        _assert_receipts_match(supplied_receipt, live_receipt)

    dag = parse_lemma_dag(
        challenge,
        solution,
        target_decl=eff_target,
        resolved_proof_decl=str(live_receipt["resolved_proof_decl"]),
        resolved_goal_decl=str(live_receipt["resolved_goal_decl"]),
    )

    telemetry_report: dict[str, Any] | None = None
    if telemetry_db is not None:
        reject_symlink_chain(telemetry_db, "telemetry_db")
        if telemetry_db.is_file():
            telemetry_report = build_report(telemetry_db)

    reject_symlink_chain(out_dir, "out")
    out_dir.mkdir(parents=True, exist_ok=True)
    dest_receipt = _guard_child_artifact(out_dir / "audit-receipt.json", "audit-receipt.json")
    dest_receipt.write_text(json.dumps(live_receipt, indent=2) + "\n", encoding="utf-8")

    explorer_target = _guard_child_artifact(out_dir / "explorer.html", "explorer.html")
    explorer_path = write_explorer_html(
        explorer_target,
        title=title,
        receipt=live_receipt,
        dag=dag,
        telemetry=telemetry_report,
        evolution=evolution_data,
    )

    for fig_name in ("fig_dag.pdf", "fig_evolution.pdf", "fig_geometry.pdf"):
        _guard_child_artifact(out_dir / fig_name, fig_name)
    figs = generate_all_figures(dag, evolution_data, telemetry_report, out_dir)
    tex_src = render_paper_tex(
        title=title,
        receipt=live_receipt,
        dag=dag,
        telemetry=telemetry_report,
        evolution=evolution_data,
    )
    tex_path = _guard_child_artifact(out_dir / "paper.tex", "paper.tex")
    for aux_name in ("paper.pdf", "paper.aux", "paper.log", "paper.out"):
        _guard_child_artifact(out_dir / aux_name, aux_name)
    tex_path.write_text(tex_src, encoding="utf-8")
    pdf_path = compile_paper_pdf(tex_path)

    screenshot_path = ""
    if screenshot:
        from engine.v6.publish.audit_explorer import audit_explorer_html

        png = _guard_child_artifact(out_dir / "explorer_desktop.png", "explorer_desktop.png")
        audit_explorer_html(explorer_path, screenshot_path=png)
        screenshot_path = str(png)

    return {
        "out_dir": str(out_dir),
        "audit_receipt": str(dest_receipt),
        "explorer_html": str(explorer_path),
        "paper_tex": str(tex_path),
        "paper_pdf": str(pdf_path),
        "figures": {k: str(v) for k, v in figs.items()},
        "dag_nodes": dag["node_count"],
        "dag_edges": dag["edge_count"],
        "screenshot": screenshot_path,
        "live_verified": True,
        "sandbox_backend": live_receipt.get("sandbox_backend", ""),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Autoresearcher v6 publication bundle builder.")
    parser.add_argument("--challenge", required=True, type=pathlib.Path)
    parser.add_argument("--solution", required=True, type=pathlib.Path)
    parser.add_argument("--receipt", type=pathlib.Path, default=None)
    parser.add_argument("--target", default="")
    parser.add_argument("--challenge-decl", default="")
    parser.add_argument("--verifier-bin", required=True, type=pathlib.Path)
    parser.add_argument("--out", required=True, type=pathlib.Path)
    parser.add_argument("--title", default="Autoresearcher Verified Proof")
    parser.add_argument("--telemetry-db", type=pathlib.Path, default=None)
    parser.add_argument("--evolution-log", type=pathlib.Path, default=None)
    parser.add_argument("--screenshot", action="store_true")
    args = parser.parse_args()

    try:
        res = publish_bundle(
            challenge=args.challenge,
            solution=args.solution,
            receipt_path=args.receipt,
            verifier_bin=args.verifier_bin,
            target_decl=args.target,
            challenge_decl=args.challenge_decl,
            out_dir=args.out,
            title=args.title,
            telemetry_db=args.telemetry_db,
            evolution_log=args.evolution_log,
            screenshot=args.screenshot,
        )
    except (ValueError, FileNotFoundError, json.JSONDecodeError) as exc:
        print(f"publish rejected: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(res, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
