"""Shared strict validation helpers for Autoresearcher v6 publication artifacts (P0-4)."""

from __future__ import annotations

import math
from typing import Any


def validate_evolution_history(evolution: dict[str, Any] | None) -> list[dict[str, Any]]:
    """Validate optional evolution trajectory data fail-closed without synthesizing defaults.

    Returns an empty list when `evolution` is None or `history` is empty/absent.
    Raises ValueError if `history` is non-empty and any entry lacks a real finite numeric `best_fitness`.
    """
    if evolution is None:
        return []
    if not isinstance(evolution, dict):
        raise ValueError("evolution log must be a JSON object")
    hist = evolution.get("history")
    if hist is None or hist == []:
        return []
    if not isinstance(hist, list):
        raise ValueError("evolution.history must be a list")

    validated: list[dict[str, Any]] = []
    for i, item in enumerate(hist):
        if not isinstance(item, dict):
            raise ValueError(f"malformed evolution history entry[{i}]: expected JSON object")
        if "best_fitness" not in item:
            raise ValueError(f"malformed evolution history entry[{i}]: missing numeric best_fitness")
        bf = item["best_fitness"]
        if isinstance(bf, bool) or not isinstance(bf, (int, float)) or not math.isfinite(float(bf)):
            raise ValueError(
                f"malformed evolution history entry[{i}]: best_fitness must be a finite number, got {bf!r}"
            )
        if "generation" in item:
            g = item["generation"]
            if isinstance(g, bool) or not isinstance(g, int):
                raise ValueError(
                    f"malformed evolution history entry[{i}]: generation must be an integer, got {g!r}"
                )
        if "pruned_branches" in item:
            pb = item["pruned_branches"]
            if isinstance(pb, bool) or not isinstance(pb, int):
                raise ValueError(
                    f"malformed evolution history entry[{i}]: pruned_branches must be an integer, got {pb!r}"
                )
        validated.append(item)
    return validated
