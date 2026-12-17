"""grh-lean-style 3-Stage Proof Compression with mandatory Zero-Drift re-verification.

Stages:
  1. Prune unused `have` / `let` local bindings and dead blank-line bloat.
  2. Simplify redundant tactic blocks (`simp; simp`, `simp only []`, single-line `by` collapses).
  3. Coalesce adjacent single-step `rw [...]` lines into compact tactic lists.

Fail-closed guarantees:
  - Rejects symlinks in Challenge or Solution trees and refuses overlapping or populated `--out`.
  - Requires `--verifier-bin` to exist, run, exit 0, and emit a verified zero-drift receipt
    (`status == "verified"`, `comparator_pass == True`, `leanchecker_pass == True`, `sorry_count == 0`).
  - Records loc_before, loc_after, and compression_ratio into SQLite + JSONL telemetry.
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import time
from collections.abc import Callable
from typing import Any

from engine.v6.path_guard import reject_symlink_chain
from engine.v6.telemetry_db import log_event

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]


def _stage1_prune_unused_bindings(src: str) -> str:
    """Prune local `have name ...` / `let name ...` bindings unused in the rest of their declaration."""
    lines = src.splitlines()
    decl_starts = [
        i
        for i, ln in enumerate(lines)
        if re.match(r"^(?:theorem|lemma|def|private\s+lemma|private\s+theorem)\b", ln.strip())
    ]
    if not decl_starts:
        decl_starts = [0]
    decl_ranges: list[tuple[int, int]] = []
    for idx, start in enumerate(decl_starts):
        end = decl_starts[idx + 1] if idx + 1 < len(decl_starts) else len(lines)
        decl_ranges.append((start, end))

    drop_indices: set[int] = set()
    for start, end in decl_ranges:
        for i in range(start, end):
            m = re.match(r"^\s+(?:have|let)\s+([A-Za-z_][A-Za-z0-9_']*)\s*(?::|=|:=)", lines[i])
            if not m:
                continue
            ident = m.group(1)
            if lines[i].rstrip().endswith("by") or lines[i].rstrip().endswith(":="):
                continue
            tail = "\n".join(lines[i + 1 : end])
            has_ctx_tactic = bool(
                re.search(r"\b(?:linarith|nlinarith|omega|simp|aesop|assumption|contradiction|grind)\b", tail)
            )
            if has_ctx_tactic and not ident.startswith("_"):
                continue
            if not re.search(rf"(?<![A-Za-z0-9_']){re.escape(ident)}(?![A-Za-z0-9_'])", tail):
                drop_indices.add(i)

    kept = [ln for i, ln in enumerate(lines) if i not in drop_indices]
    collapsed: list[str] = []
    for ln in kept:
        if ln.strip() == "" and collapsed and collapsed[-1].strip() == "":
            continue
        collapsed.append(ln)
    return "\n".join(collapsed).rstrip() + "\n"


def _stage2_simplify_tactics(src: str) -> str:
    """Collapse redundant simp steps and trivial two-line `:= by\\n  <single>` proofs."""
    out = re.sub(r"\bsimp\s*;\s*simp\b", "simp", src)
    out = re.sub(r"(?m)^\s*simp only \[\]\s*\n", "", out)
    out = re.sub(
        r":=\s*by\n([ \t]+)(exact [^\n]+|ring|omega|linarith|nlinarith|rfl|simp|norm_num)\n(?=\s*\n|\s*end\b|\s*/--|\s*(?:theorem|lemma|def)\b|\Z)",
        r":= by \2\n",
        out,
    )
    return out


def _stage3_coalesce_rewrites(src: str) -> str:
    """Merge consecutive identical-indent `rw [a]` + `rw [b]` lines into `rw [a, b]`."""
    lines = src.splitlines()
    out: list[str] = []
    i = 0
    while i < len(lines):
        m1 = re.match(r"^([ \t]+)rw \[([^\[\]\n]+)\]\s*$", lines[i])
        if m1 and i + 1 < len(lines):
            indent = m1.group(1)
            m2 = re.match(rf"^{re.escape(indent)}rw \[([^\[\]\n]+)\]\s*$", lines[i + 1])
            if m2:
                out.append(f"{indent}rw [{m1.group(2).strip()}, {m2.group(1).strip()}]")
                i += 2
                continue
        out.append(lines[i])
        i += 1
    return "\n".join(out).rstrip() + "\n"


STAGES: tuple[tuple[str, Callable[[str], str]], ...] = (
    ("stage1_prune_unused_bindings", _stage1_prune_unused_bindings),
    ("stage2_simplify_tactics", _stage2_simplify_tactics),
    ("stage3_coalesce_rewrites", _stage3_coalesce_rewrites),
)


def _validate_no_symlinks(path: pathlib.Path, label: str) -> None:
    reject_symlink_chain(path, label)
    if path.is_symlink():
        raise ValueError(f"symlink forbidden at {label}: {path}")
    if not path.exists():
        raise FileNotFoundError(f"{label} does not exist: {path}")
    root_res = path.resolve()
    if path.is_dir():
        for dirpath, dirnames, filenames in os.walk(path, followlinks=False):
            dp = pathlib.Path(dirpath)
            if dp.is_symlink():
                raise ValueError(f"symlink directory forbidden inside {label}: {dp}")
            for name in list(dirnames) + list(filenames):
                child = dp / name
                if child.is_symlink():
                    raise ValueError(f"symlink forbidden inside {label}: {child}")
                if not child.resolve().is_relative_to(root_res):
                    raise ValueError(f"path escape outside {label}: {child}")
    elif not path.is_file():
        raise ValueError(f"{label} must be a regular file or directory: {path}")


def _validate_out_path(challenge_path: pathlib.Path, solution_path: pathlib.Path, out_path: pathlib.Path) -> None:
    reject_symlink_chain(challenge_path, "challenge")
    reject_symlink_chain(solution_path, "solution")
    reject_symlink_chain(out_path, "output")
    if out_path.is_symlink():
        raise ValueError(f"output path must not be a symlink: {out_path}")
    sol_res = solution_path.resolve()
    chal_res = challenge_path.resolve()
    out_res = out_path.resolve()

    for label, ref in (("solution", sol_res), ("challenge", chal_res)):
        if out_res == ref or ref in out_res.parents or out_res in ref.parents:
            raise ValueError(f"output path {out_path} overlaps with {label} path {ref}")

    if out_path.exists():
        if out_path.is_file():
            raise ValueError(f"refusing to overwrite existing output file: {out_path}")
        if out_path.is_dir():
            if any(out_path.iterdir()):
                raise ValueError(f"refusing to overwrite populated output directory: {out_path}")
        else:
            raise ValueError(f"output path already exists and is not an empty directory: {out_path}")


def _count_dir_loc(sol_path: pathlib.Path) -> int:
    if sol_path.is_file():
        return len(sol_path.read_text(encoding="utf-8").splitlines())
    return sum(
        len(p.read_text(encoding="utf-8").splitlines())
        for p in sorted(sol_path.rglob("*.lean"))
    )


def _copy_to_scratch(src: pathlib.Path, dst: pathlib.Path) -> None:
    """Copy src into an internal temporary scratch location (never a user destination)."""
    if dst.exists():
        if dst.is_dir():
            shutil.rmtree(dst)
        else:
            dst.unlink()
    if src.is_dir():
        shutil.copytree(src, dst, symlinks=False)
    else:
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)


def _write_clean_output(src: pathlib.Path, dst: pathlib.Path) -> None:
    """Copy verified output into a previously validated clean/non-existent user output path."""
    reject_symlink_chain(dst, "output")
    if src.is_dir():
        if dst.exists():
            if any(dst.iterdir()):
                raise ValueError(f"refusing to write into non-empty output directory: {dst}")
            shutil.copytree(src, dst, symlinks=False, dirs_exist_ok=True)
        else:
            shutil.copytree(src, dst, symlinks=False)
    else:
        if dst.exists():
            raise ValueError(f"refusing to overwrite existing output path: {dst}")
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)


def _apply_stage_to_path(sol_path: pathlib.Path, fn: Callable[[str], str]) -> bool:
    changed = False
    files = [sol_path] if sol_path.is_file() else sorted(sol_path.rglob("*.lean"))
    for p in files:
        before = p.read_text(encoding="utf-8")
        after = fn(before)
        if after != before:
            p.write_text(after, encoding="utf-8")
            changed = True
    return changed


def _receipt_is_strictly_verified(receipt: dict[str, Any], target: str) -> bool:
    if not isinstance(receipt, dict):
        return False
    return (
        receipt.get("status") == "verified"
        and receipt.get("outcome") != "archive_replay"
        and receipt.get("comparator_pass") is True
        and receipt.get("leanchecker_pass") is True
        and receipt.get("sandbox_enforced") is True
        and receipt.get("sorry_count") == 0
        and receipt.get("target_decl") == target
    )


def replay_args() -> list[str]:
    """Only forward authority flags; never override challenge, solution or receipt."""
    args = json.loads(os.environ.get("AR_V6_VERIFY_ARGS", "[]"))
    if not isinstance(args, list) or not all(isinstance(arg, str) for arg in args):
        raise ValueError("invalid verifier configuration")
    allowed = {
        "--domain", "--track", "--problem-id", "--prover-family",
        "--clearance-policy", "--clearance", "--archive-manifest", "--replay-archive",
    }
    it = iter(args)
    for option in it:
        if option not in allowed:
            raise ValueError("unexpected verifier configuration option")
        allowed.remove(option)
        if option != "--replay-archive" and next(it, None) is None:
            raise ValueError("missing verifier configuration value")
    return args


def replay_env() -> dict[str, str]:
    allowed = ("PATH", "HOME", "ELAN_HOME", "LANG", "LC_ALL", "LEAN_NUM_THREADS")
    return {key: os.environ[key] for key in allowed if key in os.environ}


def _verify_zero_drift(
    verifier_bin: pathlib.Path,
    challenge: pathlib.Path,
    solution: pathlib.Path,
    target: str,
) -> tuple[bool, dict[str, Any]]:
    reject_symlink_chain(verifier_bin, "verifier_bin")
    if not verifier_bin.is_file() or not os.access(verifier_bin, os.X_OK):
        return False, {"error": f"verifier binary missing or not executable: {verifier_bin}"}
    with tempfile.TemporaryDirectory(prefix="ar-v6-comp-ver-") as tmp:
        receipt_path = pathlib.Path(tmp) / "receipt.json"
        proc = subprocess.run(
            [
                str(verifier_bin),
                "verify",
                "--challenge",
                str(challenge),
                "--solution",
                str(solution),
                "--target",
                target,
                "--receipt",
                str(receipt_path),
                *replay_args(),
            ],
            env=replay_env(),
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=240,
        )
        receipt: dict[str, Any] = {}
        if receipt_path.is_file():
            try:
                parsed = json.loads(receipt_path.read_text(encoding="utf-8"))
                if isinstance(parsed, dict):
                    receipt = parsed
            except json.JSONDecodeError:
                receipt = {}
        ok = proc.returncode == 0 and _receipt_is_strictly_verified(receipt, target)
        return ok, receipt


def compress_solution(
    challenge_path: pathlib.Path,
    solution_path: pathlib.Path,
    target_decl: str,
    out_path: pathlib.Path,
    *,
    verifier_bin: pathlib.Path | None = None,
    telemetry_db: pathlib.Path | None = None,
    run_id: str = "compress-run",
    track: str = "track0",
    problem_id: str = "",
) -> dict[str, Any]:
    """Compress a Lean solution in 3 stages, fail-closed requiring zero-drift verification."""
    if verifier_bin is None:
        preferred = REPO_ROOT / "bin/autoresearcher"
        verifier_bin = preferred if preferred.is_file() else (REPO_ROOT / "bin/ar-v6")
    t0 = time.perf_counter()

    _validate_no_symlinks(challenge_path, "challenge")
    if not challenge_path.is_file():
        raise ValueError(f"challenge must be a regular file: {challenge_path}")
    _validate_no_symlinks(solution_path, "solution")
    _validate_out_path(challenge_path, solution_path, out_path)
    reject_symlink_chain(verifier_bin, "verifier_bin")
    if telemetry_db is not None:
        reject_symlink_chain(telemetry_db, "telemetry_db")

    loc_before = _count_dir_loc(solution_path)

    # P0-3 fail-closed: verifier binary MUST exist and be executable before claiming success.
    if not verifier_bin.is_file() or not os.access(verifier_bin, os.X_OK):
        elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
        result = {
            "challenge": str(challenge_path),
            "solution_in": str(solution_path),
            "solution_out": str(out_path),
            "target_decl": target_decl,
            "loc_before": loc_before,
            "loc_after": loc_before,
            "loc_saved": 0,
            "compression_ratio": 1.0,
            "applied_stages": [],
            "reverted_stages": [],
            "verified": False,
            "error": f"verifier binary missing or not executable: {verifier_bin}",
            "elapsed_ms": elapsed_ms,
            "receipt": {},
        }
        if telemetry_db is not None:
            log_event(
                telemetry_db,
                {
                    "run_id": run_id,
                    "track": track,
                    "problem_id": problem_id or target_decl,
                    "wave": 1,
                    "stage": "grh_compress",
                    "source": "compress",
                    "lemma_name": target_decl,
                    "sorry_before": 0,
                    "sorry_after": 0,
                    "pass_at_k": 0.0,
                    "repl_latency_ms": elapsed_ms,
                    "comparator_pass": False,
                    "loc_before": loc_before,
                    "loc_after": loc_before,
                    "compression_ratio": 1.0,
                    "notes": "verifier_bin_missing",
                },
            )
        return result

    applied_stages: list[str] = []
    reverted_stages: list[str] = []
    verified = False
    receipt: dict[str, Any] = {}
    loc_after = loc_before

    with tempfile.TemporaryDirectory(prefix="ar-v6-compress-work-") as tmp:
        tmp_dir = pathlib.Path(tmp)
        work_out = tmp_dir / "working"
        _copy_to_scratch(solution_path, work_out)

        for stage_name, fn in STAGES:
            cand = tmp_dir / stage_name
            _copy_to_scratch(work_out, cand)
            changed = _apply_stage_to_path(cand, fn)
            if not changed:
                continue
            _copy_to_scratch(cand, work_out)
            applied_stages.append(stage_name)

        verified, receipt = _verify_zero_drift(verifier_bin, challenge_path, work_out, target_decl)
        if not verified and applied_stages:
            # Fail-closed: try stage-by-stage rollback; if still failing, test unmodified input.
            _copy_to_scratch(solution_path, work_out)
            applied_stages = []
            for stage_name, fn in STAGES:
                cand = tmp_dir / (stage_name + "_retry")
                _copy_to_scratch(work_out, cand)
                if not _apply_stage_to_path(cand, fn):
                    continue
                ok_s, rec_s = _verify_zero_drift(verifier_bin, challenge_path, cand, target_decl)
                if ok_s:
                    _copy_to_scratch(cand, work_out)
                    applied_stages.append(stage_name)
                    receipt = rec_s
                    verified = True
                else:
                    reverted_stages.append(stage_name)
            if not verified:
                verified, receipt = _verify_zero_drift(
                    verifier_bin, challenge_path, work_out, target_decl
                )

        if verified:
            _write_clean_output(work_out, out_path)
            loc_after = _count_dir_loc(out_path)
        else:
            loc_after = loc_before

    ratio = round(loc_after / loc_before, 6) if loc_before > 0 else 1.0
    elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)

    result = {
        "challenge": str(challenge_path),
        "solution_in": str(solution_path),
        "solution_out": str(out_path),
        "target_decl": target_decl,
        "loc_before": loc_before,
        "loc_after": loc_after,
        "loc_saved": loc_before - loc_after,
        "compression_ratio": ratio,
        "applied_stages": applied_stages,
        "reverted_stages": reverted_stages,
        "verified": verified,
        "elapsed_ms": elapsed_ms,
        "receipt": receipt,
    }

    if telemetry_db is not None:
        log_event(
            telemetry_db,
            {
                "run_id": run_id,
                "track": track,
                "problem_id": problem_id or target_decl,
                "wave": 1,
                "stage": "grh_compress",
                "source": "compress",
                "lemma_name": target_decl,
                "sorry_before": 0,
                "sorry_after": 0,
                "pass_at_k": 1.0 if verified else 0.0,
                "repl_latency_ms": elapsed_ms,
                "comparator_pass": bool(verified),
                "loc_before": loc_before,
                "loc_after": loc_after,
                "compression_ratio": ratio,
                "notes": f"applied={applied_stages} reverted={reverted_stages}",
            },
        )
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description="grh-lean 3-stage Lean proof compressor.")
    parser.add_argument("--challenge", required=True, type=pathlib.Path)
    parser.add_argument("--solution", required=True, type=pathlib.Path)
    parser.add_argument("--target", required=True)
    parser.add_argument("--out", required=True, type=pathlib.Path)
    parser.add_argument("--verifier-bin", type=pathlib.Path, default=None)
    parser.add_argument("--telemetry-db", type=pathlib.Path, default=None)
    parser.add_argument("--run-id", default="compress-run")
    parser.add_argument("--track", default="track0")
    parser.add_argument("--problem-id", default="")
    args = parser.parse_args()

    try:
        res = compress_solution(
            args.challenge,
            args.solution,
            args.target,
            args.out,
            verifier_bin=args.verifier_bin,
            telemetry_db=args.telemetry_db,
            run_id=args.run_id,
            track=args.track,
            problem_id=args.problem_id,
        )
    except (ValueError, FileNotFoundError) as exc:
        print(json.dumps({"verified": False, "error": str(exc)}, indent=2))
        print(f"compress rejected: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(res, indent=2))
    return 0 if res["verified"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
