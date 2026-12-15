"""Multi-island MAP-Elites evolutionary archive with dead-branch pruning telemetry."""

from __future__ import annotations

import math
import random
from dataclasses import dataclass, field
from typing import Any


@dataclass
class Candidate:
    cid: str
    genome: list[float]
    fitness: float
    descriptor: tuple[int, ...]
    generation: int
    island: int
    certified: bool = False
    rational_cert: dict[str, Any] = field(default_factory=dict)
    metadata: dict[str, Any] = field(default_factory=dict)
    parent_ids: list[str] = field(default_factory=list)

    def to_dict(self) -> dict[str, Any]:
        return {
            "cid": self.cid,
            "genome": [round(float(x), 8) for x in self.genome],
            "fitness": round(float(self.fitness), 8),
            "descriptor": list(self.descriptor),
            "generation": self.generation,
            "island": self.island,
            "certified": self.certified,
            "rational_cert": self.rational_cert,
            "metadata": self.metadata,
            "parent_ids": self.parent_ids,
        }


class IslandMAPElitesArchive:
    """Maintains island populations, a global MAP-Elites grid, and dead-branch pruning metrics."""

    def __init__(self, num_islands: int = 3, seed: int = 20261214) -> None:
        self.num_islands = max(1, num_islands)
        self.rng = random.Random(seed)
        self.islands: list[list[Candidate]] = [[] for _ in range(self.num_islands)]
        self.grid: dict[tuple[int, ...], Candidate] = {}
        self.best: Candidate | None = None
        self.pruned_branches: int = 0
        self.evaluated_count: int = 0
        self.certified_count: int = 0
        self.history: list[dict[str, Any]] = []

    def insert(self, cand: Candidate) -> bool:
        """Attempt to admit cand into its island and MAP-Elites niche; prune dominated branches."""
        self.evaluated_count += 1
        if cand.certified:
            self.certified_count += 1
        if not math.isfinite(cand.fitness):
            self.pruned_branches += 1
            return False

        existing = self.grid.get(cand.descriptor)
        admitted_grid = False
        if existing is None or cand.fitness > existing.fitness:
            self.grid[cand.descriptor] = cand
            admitted_grid = True
        else:
            # Dominated in niche -> prune branch.
            self.pruned_branches += 1

        isl = self.islands[cand.island % self.num_islands]
        isl.append(cand)
        isl.sort(key=lambda c: c.fitness, reverse=True)
        # Keep top elites per island; prune tail dead branches.
        max_island = 12
        if len(isl) > max_island:
            self.pruned_branches += len(isl) - max_island
            del isl[max_island:]

        if self.best is None or cand.fitness > self.best.fitness:
            self.best = cand
        return admitted_grid

    def select_parents(self, island: int) -> tuple[Candidate, Candidate]:
        pool = self.islands[island % self.num_islands]
        if not pool:
            pool = list(self.grid.values())
        if len(pool) == 1:
            return pool[0], pool[0]
        k = min(3, len(pool))
        p1 = max(self.rng.sample(pool, k), key=lambda c: c.fitness)
        p2 = max(self.rng.sample(pool, k), key=lambda c: c.fitness)
        return p1, p2

    def migrate(self) -> None:
        """Ring-migrate the top elite from each island to the next island."""
        if self.num_islands < 2:
            return
        elites = [isl[0] if isl else None for isl in self.islands]
        for idx, elite in enumerate(elites):
            if elite is None:
                continue
            target = (idx + 1) % self.num_islands
            clone = Candidate(
                cid=f"{elite.cid}-mig{target}",
                genome=list(elite.genome),
                fitness=elite.fitness,
                descriptor=elite.descriptor,
                generation=elite.generation,
                island=target,
                certified=elite.certified,
                rational_cert=dict(elite.rational_cert),
                metadata=dict(elite.metadata),
                parent_ids=[elite.cid],
            )
            self.islands[target].append(clone)
            self.islands[target].sort(key=lambda c: c.fitness, reverse=True)
            if len(self.islands[target]) > 12:
                self.islands[target] = self.islands[target][:12]

    def record_generation(self, gen: int, extra: dict[str, Any] | None = None) -> dict[str, Any]:
        entry: dict[str, Any] = {
            "generation": gen,
            "best_fitness": round(self.best.fitness, 8) if self.best else float("-inf"),
            "archive_niches": len(self.grid),
            "evaluated": self.evaluated_count,
            "certified": self.certified_count,
            "pruned_branches": self.pruned_branches,
        }
        if self.best and "bound" in self.best.metadata:
            entry["best_bound"] = self.best.metadata["bound"]
        if extra:
            entry.update(extra)
        self.history.append(entry)
        return entry
