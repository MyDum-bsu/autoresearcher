"""CLI runner for the AlphaEvolve-style evolutionary witness & exact rational certificate loop."""

from __future__ import annotations

import argparse
import json
import pathlib
import random
import time
from typing import Any

from engine.v6.evolve.evaluators import make_evaluator
from engine.v6.evolve.island_archive import Candidate, IslandMAPElitesArchive
from engine.v6.telemetry_db import log_event

EVALUATOR_CHOICES = (
    "delsarte_kissing",
    "robust_polytope",
    "frankl_entropy",
    "ramsey_coloring",
    "hadamard_paf",
    "lonely_runner",
    "formal_conjecture_witness",
    "ramsey_hadamard_lr",
    "formal_conjectures",
)


def run_evolution(
    *,
    problem: str,
    dim: int = 5,
    generations: int = 4,
    pop_size: int = 8,
    num_islands: int = 3,
    seed: int = 20261214,
    out_path: pathlib.Path | None = None,
    emit_lean_path: pathlib.Path | None = None,
    telemetry_db: pathlib.Path | None = None,
    run_id: str = "evolve-run",
    track: str = "track2",
    problem_id: str = "",
    wave: int = 1,
    params: dict[str, Any] | None = None,
) -> dict[str, Any]:
    t0 = time.perf_counter()
    evaluator = make_evaluator(problem, dim=dim, problem_id=problem_id, params=params)
    archive = IslandMAPElitesArchive(num_islands=num_islands, seed=seed)
    rng = random.Random(seed)
    best_lean_cert = ""

    for gen in range(generations):
        for i in range(pop_size):
            isl = i % num_islands
            if gen == 0:
                genome = evaluator.random_genome(rng)
                parents: list[str] = []
            else:
                p1, p2 = archive.select_parents(isl)
                child = evaluator.crossover(p1.genome, p2.genome, rng)
                genome = evaluator.mutate(child, rng, scale=max(0.04, 0.18 / (gen + 1)))
                parents = [p1.cid, p2.cid]
            ev = evaluator.evaluate(genome)
            cand = Candidate(
                cid=f"g{gen}-i{i}",
                genome=genome,
                fitness=ev.fitness,
                descriptor=ev.descriptor,
                generation=gen,
                island=isl,
                certified=ev.certified,
                rational_cert=ev.rational_cert,
                metadata=ev.metadata,
                parent_ids=parents,
            )
            archive.insert(cand)
            if archive.best is cand:
                # P1-8: NEVER retain or emit a Lean certificate when certified == False!
                best_lean_cert = ev.lean_cert_source if (ev.certified and ev.lean_cert_source) else ""
        if gen > 0 and gen % 2 == 0:
            archive.migrate()
        archive.record_generation(gen)

    elapsed_ms = round((time.perf_counter() - t0) * 1000.0, 2)
    best_is_certified = bool(archive.best is not None and archive.best.certified)
    lean_out_str = ""
    if emit_lean_path is not None and best_is_certified and best_lean_cert:
        emit_lean_path.parent.mkdir(parents=True, exist_ok=True)
        emit_lean_path.write_text(best_lean_cert, encoding="utf-8")
        lean_out_str = str(emit_lean_path)

    best_dict = archive.best.to_dict() if archive.best is not None else {}
    summary: dict[str, Any] = {
        "schema_version": "ar-v6.evolve.v1",
        "problem": problem,
        "problem_id": problem_id or problem,
        "dim": dim,
        "wave": int(wave),
        "params": dict(params or {}),
        "generations_completed": generations,
        "pop_size": pop_size,
        "num_islands": num_islands,
        "seed": seed,
        "best_fitness": best_dict.get("fitness", float("-inf")),
        "best_certified": best_is_certified,
        "best_candidate": best_dict,
        "rational_certificate": best_dict.get("rational_cert", {}),
        "evaluated_count": archive.evaluated_count,
        "certified_count": archive.certified_count,
        "pruned_branches": archive.pruned_branches,
        "archive_niches": len(archive.grid),
        "elapsed_ms": elapsed_ms,
        "lean_certificate_path": lean_out_str,
        "history": archive.history,
    }

    if out_path is not None:
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")

    if telemetry_db is not None:
        # P1-10 / P2-02: AlphaEvolve witness evaluation MUST log comparator_pass=False
        # until verified by `autoresearcher verify`, and record the actual loop wave number!
        log_event(
            telemetry_db,
            {
                "run_id": run_id,
                "track": track,
                "problem_id": problem_id or f"{problem}_d{dim}",
                "wave": int(wave),
                "stage": "alphaevolve_search",
                "source": "loop",
                "lemma_name": problem_id or f"{problem}_d{dim}",
                "sorry_before": 0,
                "sorry_after": 0,
                "pass_at_k": 1.0 if best_is_certified else 0.0,
                "repl_latency_ms": elapsed_ms,
                "pruned_branches": archive.pruned_branches,
                "comparator_pass": False,
                "best_score": float(summary["best_fitness"]),
                "notes": (
                    f"certified={best_is_certified} best_fitness={summary['best_fitness']} "
                    f"niches={summary['archive_niches']}"
                ),
            },
        )
    return summary


def main() -> int:
    parser = argparse.ArgumentParser(description="Autoresearcher v6 AlphaEvolve witness search runner.")
    parser.add_argument("--problem", required=True, choices=EVALUATOR_CHOICES)
    parser.add_argument("--dim", type=int, default=5)
    parser.add_argument("--params-json", default="", help="Optional JSON object of evaluator parameters")
    parser.add_argument("--generations", type=int, default=4)
    parser.add_argument("--pop-size", type=int, default=8)
    parser.add_argument("--islands", type=int, default=3)
    parser.add_argument("--seed", type=int, default=20261214)
    parser.add_argument("--out", type=pathlib.Path, default=None)
    parser.add_argument("--emit-lean", type=pathlib.Path, default=None)
    parser.add_argument("--telemetry-db", type=pathlib.Path, default=None)
    parser.add_argument("--run-id", default="evolve-run")
    parser.add_argument("--track", default="track2")
    parser.add_argument("--problem-id", default="")
    parser.add_argument("--wave", type=int, default=1)
    args = parser.parse_args()

    parsed_params: dict[str, Any] | None = None
    if args.params_json:
        loaded = json.loads(args.params_json)
        if not isinstance(loaded, dict):
            raise SystemExit("--params-json must decode to a JSON object")
        parsed_params = loaded

    res = run_evolution(
        problem=args.problem,
        dim=args.dim,
        generations=args.generations,
        pop_size=args.pop_size,
        num_islands=args.islands,
        seed=args.seed,
        out_path=args.out,
        emit_lean_path=args.emit_lean,
        telemetry_db=args.telemetry_db,
        run_id=args.run_id,
        track=args.track,
        problem_id=args.problem_id,
        wave=args.wave,
        params=parsed_params,
    )
    print(
        json.dumps(
            {
                "problem": res["problem"],
                "problem_id": res["problem_id"],
                "generations_completed": res["generations_completed"],
                "best_fitness": res["best_fitness"],
                "best_certified": res["best_certified"],
                "pruned_branches": res["pruned_branches"],
            }
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
