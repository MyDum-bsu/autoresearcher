"""APOLLO-style Cheap-First Tactic Repair Cascade for Lean 4.

Attempts deterministic tactics in strictly escalating cost order:
    rfl -> simp -> omega -> ring -> norm_num -> linarith -> nlinarith -> decide -> aesop
before escalating any remaining sorry holes to an optional LLM repair callback.
Records attempts, hits, hit rate, REPL latency, and sorry burn directly to SQLite + JSONL telemetry.
"""

from __future__ import annotations

import argparse
import json
import pathlib
import re
import subprocess
import tempfile
import time
from collections.abc import Callable
from typing import Any

from engine.v6.lean_lsp import build_lean_env, check_lean_file, extract_sorry_holes
from engine.v6.path_guard import reject_symlink_chain
from engine.v6.telemetry_db import log_event

CHEAP_TACTIC_CASCADE: tuple[str, ...] = (
    "rfl",
    "simp",
    "omega",
    "ring",
    "norm_num",
    "linarith",
    "nlinarith",
    "decide",
    "aesop",
)

# Lean 4 macro inserted ONLY in a temporary scratch copy to probe all sorry holes
# in a single Mathlib-warm Lean process while preserving strict escalating cost order.
PROBE_MACRO_PREAMBLE = """
open Lean Elab Tactic in
elab "apollo_probe_" idx:num : tactic => do
  let tactics : List (String × TSyntax `tactic) := [
    ("rfl",       ← `(tactic| rfl)),
    ("simp",      ← `(tactic| simp)),
    ("omega",     ← `(tactic| omega)),
    ("ring",      ← `(tactic| ring)),
    ("norm_num",  ← `(tactic| norm_num)),
    ("linarith",  ← `(tactic| linarith)),
    ("nlinarith", ← `(tactic| nlinarith)),
    ("decide",    ← `(tactic| decide)),
    ("aesop",     ← `(tactic| aesop))
  ]
  let mut attempts : Nat := 0
  let mut solved := false
  for (name, stx) in tactics do
    attempts := attempts + 1
    let saved ← saveState
    try
      evalTactic stx
      if (← getUnsolvedGoals).isEmpty then
        logInfo m!"APOLLO_HIT:{idx.getNat}:{name}:{attempts}"
        solved := true
        break
      else
        restoreState saved
    catch _ =>
      restoreState saved
  unless solved do
    logInfo m!"APOLLO_MISS:{idx.getNat}:{attempts}"
    evalTactic (← `(tactic| sorry))
"""


def _insert_probe_preamble(source: str) -> str:
    """Insert PROBE_MACRO_PREAMBLE right after the contiguous leading `import` header."""
    lines = source.splitlines(keepends=True)
    insert_idx = 0
    seen_import = False
    for i, line in enumerate(lines):
        stripped = line.strip()
        if stripped.startswith("import "):
            insert_idx = i + 1
            seen_import = True
        elif stripped == "" or stripped.startswith("--"):
            if seen_import:
                insert_idx = i + 1
        else:
            break
    header = "".join(lines[:insert_idx])
    rest = "".join(lines[insert_idx:])
    extra_imports = "import Lean\n"
    if "import Mathlib.Tactic.Ring" not in header and "import Mathlib" not in header:
        extra_imports += "import Mathlib.Tactic.Ring\n"
    if "import Mathlib.Tactic.Linarith" not in header and "import Mathlib" not in header:
        extra_imports += "import Mathlib.Tactic.Linarith\n"
    if "import Mathlib.Tactic.NormNum" not in header and "import Mathlib" not in header:
        extra_imports += "import Mathlib.Tactic.NormNum\n"
    if "import Aesop" not in header and "import Mathlib" not in header:
        extra_imports += "import Aesop\n"
    return header + extra_imports + PROBE_MACRO_PREAMBLE + "\n" + rest


def _replace_holes(source: str, replacements: dict[int, str]) -> str:
    holes = extract_sorry_holes(source)
    out = source
    for hole in reversed(holes):
        rep = replacements.get(hole.index)
        if rep is not None:
            out = out[: hole.start_offset] + rep + out[hole.end_offset :]
    return out


def _run_batched_probe(
    source: str,
    *,
    lean_root: pathlib.Path | None = None,
) -> tuple[dict[int, str], int, int, float]:
    """Run one Lean invocation that tries the escalating tactic cascade on every hole."""
    holes = extract_sorry_holes(source)
    if not holes:
        return {}, 0, 0, 0.0
    probe_map = {h.index: f"apollo_probe_ {h.index}" for h in holes}
    probed_body = _replace_holes(source, probe_map)
    probed_src = _insert_probe_preamble(probed_body)

    lean_bin, env = build_lean_env(lean_root=lean_root)
    with tempfile.TemporaryDirectory(prefix="ar-v6-apollo-") as tmp:
        probe_file = pathlib.Path(tmp) / "ApolloProbe.lean"
        probe_file.write_text(probed_src, encoding="utf-8")
        t0 = time.perf_counter()
        proc = subprocess.run(
            [lean_bin, str(probe_file)],
            env=env,
            capture_output=True,
            text=True,
            timeout=120,
        )
        latency_ms = round((time.perf_counter() - t0) * 1000.0, 2)
    combined = proc.stdout + "\n" + proc.stderr
    winners: dict[int, str] = {}
    attempts = 0
    hits = 0
    for m in re.finditer(r"APOLLO_HIT:(\d+):([a-z_]+):(\d+)", combined):
        h_idx = int(m.group(1))
        tac = m.group(2)
        att = int(m.group(3))
        winners[h_idx] = tac
        attempts += att
        hits += 1
    for m in re.finditer(r"APOLLO_MISS:(\d+):(\d+)", combined):
        attempts += int(m.group(2))
    return winners, hits, attempts, latency_ms


def _run_sequential_fallback(
    source: str,
    hole_indices: list[int],
    *,
    lean_root: pathlib.Path | None = None,
) -> tuple[dict[int, str], int, int, float]:
    """Deterministic fallback trying each tactic individually if batched probe missed."""
    winners: dict[int, str] = {}
    attempts = 0
    hits = 0
    total_ms = 0.0
    current = source
    for h_idx in hole_indices:
        for tac in CHEAP_TACTIC_CASCADE:
            attempts += 1
            cand = _replace_holes(current, {h_idx: tac})
            with tempfile.TemporaryDirectory(prefix="ar-v6-apollo-seq-") as tmp:
                f = pathlib.Path(tmp) / "Candidate.lean"
                f.write_text(cand, encoding="utf-8")
                res = check_lean_file(f, lean_root=lean_root)
            total_ms += float(res["elapsed_ms"])
            # Accept if file compiles cleanly without errors on this hole.
            has_err = any(d.get("severity") == "error" for d in res["diagnostics"])
            if res["ok"] and not has_err:
                winners[h_idx] = tac
                hits += 1
                break
    return winners, hits, attempts, round(total_ms, 2)


def repair_file(
    input_path: pathlib.Path,
    output_path: pathlib.Path,
    *,
    lean_root: pathlib.Path | None = None,
    telemetry_db: pathlib.Path | None = None,
    run_id: str = "apollo-repair",
    track: str = "track0",
    problem_id: str = "",
    wave: int = 1,
    stage: str = "apollo_repair",
    llm_callback: Callable[[str, int, str], str | None] | None = None,
) -> dict[str, Any]:
    """Repair sorry holes using APOLLO cheap-first tactic cascade, verifying final Lean output."""
    reject_symlink_chain(input_path, "input_file")
    reject_symlink_chain(output_path, "output_file")
    if telemetry_db is not None:
        reject_symlink_chain(telemetry_db, "telemetry_db")
    source = input_path.read_text(encoding="utf-8")
    initial_holes = extract_sorry_holes(source)
    sorry_before = len(initial_holes)
    loc_before = len(source.splitlines())
    repair_rounds = 0

    winners, hits, attempts, probe_ms = _run_batched_probe(source, lean_root=lean_root)
    if sorry_before > 0:
        repair_rounds += 1

    # Fallback sequential cascade ONLY if batched probe failed to run (attempts == 0).
    unresolved = [h.index for h in initial_holes if h.index not in winners]
    fallback_ms = 0.0
    if unresolved and not winners and attempts == 0:
        seq_w, seq_h, seq_a, fallback_ms = _run_sequential_fallback(
            source, unresolved, lean_root=lean_root
        )
        winners.update(seq_w)
        hits += seq_h
        attempts += seq_a
        unresolved = [h.index for h in initial_holes if h.index not in winners]
        repair_rounds += 1

    # Optional LLM escalation strictly after cheap deterministic tactics are exhausted.
    llm_escalations = 0
    if unresolved and llm_callback is not None:
        repair_rounds += 1
        for h_idx in list(unresolved):
            hole = initial_holes[h_idx]
            suggestion = llm_callback(source, hole.line, hole.context_line)
            if suggestion:
                llm_escalations += 1
                winners[h_idx] = suggestion
        unresolved = [h.index for h in initial_holes if h.index not in winners]

    repaired_src = _replace_holes(source, winners)
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(repaired_src, encoding="utf-8")

    verify_res = check_lean_file(output_path, lean_root=lean_root)
    sorry_after = len(extract_sorry_holes(repaired_src))
    loc_after = len(repaired_src.splitlines())
    total_latency_ms = round(probe_ms + fallback_ms + float(verify_res["elapsed_ms"]), 2)
    hit_rate = round(hits / attempts, 6) if attempts > 0 else 0.0
    compiled_ok = bool(verify_res["ok"]) and sorry_after == 0

    result = {
        "input_file": str(input_path),
        "output_file": str(output_path),
        "sorry_before": sorry_before,
        "sorry_after": sorry_after,
        "sorry_velocity": float(sorry_before - sorry_after),
        "tactic_cascade_hits": hits,
        "tactic_cascade_attempts": attempts,
        "tactic_cascade_hit_rate": hit_rate,
        "llm_escalations": llm_escalations,
        "repair_rounds": repair_rounds,
        "repl_latency_ms": total_latency_ms,
        "compiled_ok": compiled_ok,
        "replacements": {str(k): v for k, v in sorted(winners.items())},
        "loc_before": loc_before,
        "loc_after": loc_after,
    }

    if telemetry_db is not None:
        log_event(
            telemetry_db,
            {
                "run_id": run_id,
                "track": track,
                "problem_id": problem_id or input_path.stem,
                "wave": wave,
                "stage": stage or "apollo_repair",
                "lemma_name": problem_id or input_path.stem,
                "sorry_before": sorry_before,
                "sorry_after": sorry_after,
                "pass_at_k": 1.0 if compiled_ok else 0.0,
                "tactic_cascade_hits": hits,
                "tactic_cascade_attempts": attempts,
                "tactic_cascade_hit_rate": hit_rate,
                "repl_latency_ms": total_latency_ms,
                "repair_rounds": repair_rounds,
                # P1-10: APOLLO compilation is NOT full zero-drift `ar-v6 verify` confirmation!
                "comparator_pass": False,
                "loc_before": loc_before,
                "loc_after": loc_after,
                "notes": f"cascade_replacements={json.dumps(result['replacements'])}",
            },
        )
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description="APOLLO cheap-first Lean 4 tactic repair cascade.")
    parser.add_argument("--file", required=True, type=pathlib.Path)
    parser.add_argument("--out", required=True, type=pathlib.Path)
    parser.add_argument("--lean-root", type=pathlib.Path, default=None)
    parser.add_argument("--telemetry-db", type=pathlib.Path, default=None)
    parser.add_argument("--run-id", default="apollo-repair")
    parser.add_argument("--track", default="track0")
    parser.add_argument("--problem-id", default="")
    parser.add_argument("--wave", type=int, default=1)
    parser.add_argument("--stage", default="apollo_repair")
    args = parser.parse_args()

    res = repair_file(
        args.file,
        args.out,
        lean_root=args.lean_root,
        telemetry_db=args.telemetry_db,
        run_id=args.run_id,
        track=args.track,
        problem_id=args.problem_id,
        wave=args.wave,
        stage=args.stage,
    )
    print(json.dumps(res, indent=2))
    return 0 if res["compiled_ok"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
