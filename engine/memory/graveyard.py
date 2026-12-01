"""Layer 2 executable trap bank: deterministic in-process graveyard pre-screen.

This module is a conservative, zero-LLM-token pre-screen encoding the known
obstruction signatures of refuted hypotheses ("graveyard witnesses") as
hand-encoded substring predicate rules over normalized conjecture text.

IMPORTANT SEMANTICS: a kill means the conjecture re-asserts a pattern that has
already been refuted by a replayable counterexample witness. The absence of a
kill is NOT evidence of truth: the screen is purely syntactic, deliberately
conservative, and only encodes known obstruction signatures. Every rule is a
fast deterministic in-process predicate (sub-millisecond); a full-bank
pre-screen must stay well under 100 ms, uses zero LLM tokens and runs no
subprocess.

Matching model
--------------
The conjecture (plain string, mapping, or object with ``.statement`` /
``.assumptions`` attributes) is normalized into a lowercase,
whitespace-collapsed "haystack" built from the statement, the assumptions and
the flattened features (features flattened recursively as ``key=value`` pairs,
lists joined by spaces).

Each witness owns a list of alternative RULES. A rule matches when ALL of its
groups hit the haystack; a group is a tuple of alternative substrings and hits
when any alternative is a substring of the haystack. A witness KILLS the
conjecture when at least one of its rules matches AND no escape group hits the
assumptions/features portion of the haystack. Escape groups encode known
sufficient conditions (grounded in positive Lean results, see
``verification/lean/AroProofs/Inventory.lean``) that exclude the witness
instance: for example diagonal recourse, simplex geometry, diagonal-hinge
lifting and unconstrained terminal cost ARE proved exact in Lean, so a
conjecture that explicitly assumes them must not be killed.

Escapes deliberately scan only the assumptions/features portion, never the
statement: the refuted hypothesis texts themselves mention escape-flavoured
words in negated form (e.g. "even without individual feasibility", "without
condition (B)", "unlifted"), and a kill must still fire when such a text is
re-asserted as a conjecture statement.
"""

from __future__ import annotations

import dataclasses
import json
import pathlib
import time
from collections.abc import Mapping
from typing import Any, Iterable

# Path layout: <repo>/engine/memory/graveyard.py — parents[2] is the repo root.
_DEFAULT_REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
_REGISTRY_RELATIVE = pathlib.Path("domains/ogu_aro/graveyard_witnesses/registry.json")

# ---------------------------------------------------------------------------
# Builtin witness rules.
#
# Each entry: (witness_id, refuted_hypothesis, rules, escape_groups)
#   rules         — tuple of rules; each rule is a tuple of groups;
#                   each group is a tuple of alternative substrings.
#   escape_groups — tuple of groups evaluated against the assumptions+features
#                   haystack only.
#
# The refuted_hypothesis strings MUST equal the registry ground truth; the
# constructor validates them against
# domains/ogu_aro/graveyard_witnesses/registry.json when present.
# ---------------------------------------------------------------------------

BUILTIN_WITNESSES: tuple[tuple[str, str, tuple, tuple], ...] = (
    (
        "D1",
        "D1-P1: distinct-pair compatibility at a cost bound implies joint "
        "compatibility on a measured-state fibre.",
        (
            (
                ("pairwise", "distinct-pair", "pair-wise"),
                ("joint", "jointly", "common continuation"),
                ("compatib", "continuation", "consistent"),
            ),
        ),
        (),
    ),
    (
        "D2",
        "D2-P1: pairwise compatible continuations guarantee a common "
        "continuation on the whole state cell.",
        (
            (
                ("pairwise",),
                ("common continuation", "joint", "jointly", "guarantee"),
                ("continuation", "compatib", "cell"),
            ),
        ),
        (),
    ),
    (
        "E-rank1",
        "D2-C1 with distinct pairs only: rank at most one and pairwise "
        "compatibility suffice even without individual feasibility.",
        (
            (
                ("rank",),
                ("pairwise",),
                (
                    "suffice",
                    "sufficient",
                    "imply",
                    "implies",
                    "guarantee",
                    "exact",
                    "feasib",
                ),
            ),
        ),
        (
            (
                "individual feasibility",
                "individually feasible",
                "per-history feasibility",
                "per_history_feasibility",
                "individual_feasibility",
            ),
        ),
    ),
    (
        "A-S1",
        "Rank at most one is necessary for a structural pairwise-to-joint "
        "guarantee. This positive coordinate-separable probe does not prove "
        "sufficiency for arbitrary rank two.",
        (
            (
                ("rank",),
                ("necessary", "necessity", "required", "require"),
                ("pairwise", "joint", "compatib", "continuation", "guarantee"),
            ),
        ),
        (),
    ),
    (
        "O8-sion-gap",
        "hyp-o8-1d-sion-zero-gap: scalar dynamics alone allow the minimax and "
        "maximin quantifiers to be exchanged.",
        (
            (
                ("quantifier", "minimax", "maximin", "min-max", "max-min", "sion"),
                (
                    "exchange",
                    "swap",
                    "commute",
                    "zero gap",
                    "zero-gap",
                    "zero_gap",
                    "no gap",
                    "equal",
                    "coincide",
                ),
            ),
        ),
        (
            (
                "unconstrained terminal",
                "unconstrained_terminal",
                "terminal kernel",
                "prefix-tightened",
                "prefix_tightened",
                "tightened",
                "unconstrained",
            ),
        ),
    ),
    (
        "O4-supermodular-synergy",
        "Closure gain G(R) is submodular on every LTI system (four-state "
        "synergy); neither date universally dominates (scalar contrasts).",
        (
            # Rule A: universal submodularity of the closure gain.
            (
                ("submodular", "supermodular", "diminishing return"),
                ("closure", "observation", "measurement", "schedul", "gain"),
            ),
            # Rule B: universal dominance of one measurement date.
            (
                ("dominat",),
                ("closure", "observation", "measurement", "schedul", "date"),
                ("universal", "always", "every", "all"),
            ),
        ),
        (),
    ),
    (
        "P1-memory-merge-loss",
        "Current-state merging always preserves the history value for a hidden persistent parameter.",
        (
            (
                ("current-state merging", "current state merging"),
                ("persistent parameter",),
                ("always preserves",),
            ),
        ),
        (("measurable reachable decoder", "injective on reachable histories"),),
    ),
    (
        "P5-causal-local-affine-gap",
        "Simplicity of the full 3-stage support polytope implies causal local affine feasibility under non-anticipativity.",
        (
            (
                ("simple", "simplicity"),
                ("3-stage", "three-stage", "causal", "non-anticipativ", "nonanticipativ"),
                ("local affine", "locally affine", "affine gluing", "local linear"),
            ),
        ),
        (
            (
                "product of simplices",
                "simplex projection",
                "simplex_projection",
                "fiber-preserving affine retraction",
                "fiber_preserving_affine_retraction",
                "product_or_simplex_projection",
            ),
        ),
    ),
    (
        "O1-fullrank-shear-gap",
        "H-O1-1: invertible recourse and coordinate terminal bounds suffice "
        "for ADR exactness.",
        (
            (
                (
                    "invertible",
                    "full rank",
                    "full-rank",
                    "fullrank",
                    "bijective",
                    "unimodular",
                ),
                ("recourse", "shear", "lifting", "matrix"),
                (
                    "exact",
                    "zero gap",
                    "zero-gap",
                    "zero_gap",
                    "no gap",
                    "close the gap",
                    "closes the gap",
                    "gap-free",
                    "suffice",
                ),
            ),
        ),
        (
            ("diagonal", "simplex", "unconstrained terminal", "unconstrained_terminal"),
        ),
    ),
    (
        "O2-separable-lifting-gap",
        "H-O2-1: coordinate-separable lifts always close the bridge ADR gap "
        "on a box.",
        (
            (
                (
                    "separable",
                    "coordinate-separable",
                    "coordinate separable",
                    "coordinatewise",
                    "coordinate-wise",
                ),
                ("lift", "lifting", "lifted", "feature"),
                (
                    "exact",
                    "close the gap",
                    "closes the gap",
                    "zero gap",
                    "zero-gap",
                    "zero_gap",
                    "no gap",
                    "close the bridge gap",
                    "suffice",
                    "always",
                ),
            ),
        ),
        (
            ("diagonal hinge", "diagonal-hinge", "diagonal_hinge", "hinge"),
        ),
    ),
    (
        "T2-xu-burer-soc",
        "Dense affine policies close the temporal-network gap on a Euclidean "
        "ball.",
        (
            (
                ("affine", "adr", "linear decision rule", "ldr"),
                (
                    "soc",
                    "second-order cone",
                    "second order cone",
                    "euclidean ball",
                    "ellipsoid",
                    "temporal network",
                    "temporal-network",
                ),
                (
                    "exact",
                    "close the gap",
                    "closes the gap",
                    "close the",
                    "closes the",
                    "zero gap",
                    "zero-gap",
                    "no gap",
                    "optimal",
                    "suffice",
                ),
            ),
        ),
        (),
    ),
    (
        "T3-chen-zhang",
        "Unlifted ADR is exact for the N-vs-1 cross-polytope instance.",
        (
            (
                (
                    "cross-polytope",
                    "cross polytope",
                    "crosspolytope",
                    "l1 ball",
                    "l1-ball",
                    "n-vs-1",
                ),
                ("adr", "affine", "unlifted", "linear decision"),
                (
                    "exact",
                    "zero gap",
                    "zero-gap",
                    "no gap",
                    "close the gap",
                    "optimal",
                    "suffice",
                ),
            ),
        ),
        (
            ("eaarc", "extremely affinely", "segregated", "lifted", "lifting", "ladr"),
        ),
    ),
    (
        "T4-gtw25",
        "Affine recourse preserves expected cost without condition (B); this "
        "is not a worst-case cost comparison.",
        (
            (
                ("expected", "expectation", "average"),
                ("worst",),
                ("affine", "recourse"),
                ("preserve", "exact", "equal", "same", "optimal", "coincide"),
            ),
        ),
        (
            ("condition b", "condition (b)", "condition_b", "condition-b"),
        ),
    ),
    (
        "T5-beg18",
        "Fixed nonnegative covering recourse implies affine optimality on the "
        "BEG separating family.",
        (
            (
                ("nonnegative", "non-negative", "fixed"),
                ("covering", "recourse"),
                ("affine",),
                ("optimal", "exact", "suffice", "implies", "imply"),
            ),
        ),
        (),
    ),
)


@dataclasses.dataclass(frozen=True)
class WitnessHit:
    """One graveyard witness whose refuted pattern matched the conjecture."""

    witness_id: str
    refuted_hypothesis: str
    reason: str


@dataclasses.dataclass(frozen=True)
class ScreeningVerdict:
    """Outcome of a graveyard pre-screen. ``killed`` means the conjecture
    re-asserts at least one refuted pattern; absence of a kill is NOT evidence
    of truth."""

    killed: bool
    matched_witnesses: tuple[WitnessHit, ...]
    elapsed_ms: float

    @property
    def witness_ids(self) -> tuple[str, ...]:
        """Sorted ids of the matched witnesses."""
        return tuple(sorted(hit.witness_id for hit in self.matched_witnesses))


def _normalize(text: str) -> str:
    """Lowercase and collapse all whitespace runs to single spaces."""
    return " ".join(str(text).lower().split())


def _flatten_features(features: Any, prefix: str = "") -> list[str]:
    """Flatten a features mapping into ``key=value`` strings, recursively.

    Nested mappings extend the key path with dots; lists/tuples are joined by
    spaces into a single value. Keys are sorted for canonical deterministic
    output independent of input ordering.
    """
    parts: list[str] = []
    if isinstance(features, Mapping):
        for key in sorted(features, key=str):
            value = features[key]
            path = f"{prefix}.{key}" if prefix else str(key)
            if isinstance(value, Mapping):
                parts.extend(_flatten_features(value, path))
            elif isinstance(value, (list, tuple)):
                joined = " ".join(str(item) for item in value)
                parts.append(f"{path}={joined}")
            else:
                parts.append(f"{path}={value}")
    elif features is not None:
        parts.append(f"{prefix}={features}" if prefix else str(features))
    return parts


def _coerce_conjecture(conjecture: Any) -> tuple[str, list[str], Any]:
    """Extract (statement, assumptions, features) from supported inputs."""
    if isinstance(conjecture, str):
        return conjecture, [], {}
    if isinstance(conjecture, Mapping):
        statement = str(conjecture.get("statement", "") or "")
        assumptions = conjecture.get("assumptions", []) or []
        features = conjecture.get("features", {}) or {}
    else:
        statement = str(getattr(conjecture, "statement", "") or "")
        assumptions = getattr(conjecture, "assumptions", []) or []
        features = getattr(conjecture, "features", {}) or {}
    if isinstance(assumptions, str):
        assumptions = [assumptions]
    return statement, [str(a) for a in assumptions], features


def _group_hit_alternative(group: tuple[str, ...], haystack: str) -> str | None:
    """Return the first alternative of the group hitting the haystack, if any."""
    for alternative in group:
        if alternative in haystack:
            return alternative
    return None


class GraveyardBank:
    """Deterministic in-process bank of executable graveyard trap rules."""

    def __init__(self, repo_root: Any = None) -> None:
        self._repo_root = pathlib.Path(repo_root) if repo_root is not None else _DEFAULT_REPO_ROOT
        # Ordered witness table: id -> (refuted_hypothesis, rules, escape_groups).
        self._witnesses: dict[str, tuple[str, tuple, tuple]] = {}
        for witness_id, refuted_hypothesis, rules, escape_groups in BUILTIN_WITNESSES:
            self._witnesses[witness_id] = (refuted_hypothesis, rules, escape_groups)
        self._builtin_ids = frozenset(self._witnesses)
        self._validate_registry()

    def _validate_registry(self) -> None:
        """Cross-check builtin rules against the repo registry, if present.

        The engine must also operate standalone (portability), so a missing
        registry is tolerated; a present but inconsistent registry is a hard
        error — ground truth and executable rules must never drift apart.
        """
        registry_path = self._repo_root / _REGISTRY_RELATIVE
        if not registry_path.is_file():
            return
        try:
            data = json.loads(registry_path.read_text(encoding="utf-8"))
            entries = data["witnesses"]
            registry_map = {str(entry["id"]): str(entry["refuted_hypothesis"]) for entry in entries}
        except (KeyError, TypeError, ValueError) as exc:
            raise ValueError("graveyard_registry_mismatch") from exc
        if set(registry_map) != set(self._builtin_ids):
            raise ValueError("graveyard_registry_mismatch")
        for witness_id, text in registry_map.items():
            if self._witnesses[witness_id][0] != text:
                raise ValueError("graveyard_registry_mismatch")

    @property
    def witness_ids(self) -> tuple[str, ...]:
        """Witness ids in deterministic screening (registration) order."""
        return tuple(self._witnesses)

    @property
    def witness_count(self) -> int:
        return len(self._witnesses)

    def register_witness(
        self,
        witness_id: str,
        refuted_hypothesis: str,
        rules: Iterable,
        escape_groups: Iterable = (),
    ) -> None:
        """Register a dynamic counterexample witness.

        Raises ValueError on any duplicate/existing id: the builtin
        witnesses and previously registered witnesses are immutable and never
        overwritten.
        """
        witness_id = str(witness_id)
        if witness_id in self._witnesses:
            raise ValueError(f"duplicate_witness_id:{witness_id}")
        normalized_rules = tuple(
            tuple(tuple(str(alt) for alt in group) for group in rule) for rule in rules
        )
        normalized_escapes = tuple(
            tuple(str(alt) for alt in group) for group in escape_groups
        )
        self._witnesses[witness_id] = (
            str(refuted_hypothesis),
            normalized_rules,
            normalized_escapes,
        )

    def screen_conjecture(self, conjecture: Any) -> ScreeningVerdict:
        """Screen a conjecture against the trap bank.

        Accepts a plain string (statement only), a mapping with
        statement/assumptions/features keys, or an object with ``.statement``
        /``.assumptions`` attributes.
        """
        start = time.perf_counter()
        statement, assumptions, features = _coerce_conjecture(conjecture)
        feature_parts = _flatten_features(features)
        full_haystack = _normalize(
            " ".join([statement, *assumptions, *feature_parts])
        )
        # Escapes scan only the assumptions/features portion, never the
        # statement (see module docstring).
        escape_haystack = _normalize(" ".join([*assumptions, *feature_parts]))

        hits: list[WitnessHit] = []
        for witness_id, (refuted_hypothesis, rules, escape_groups) in self._witnesses.items():
            matched_reason: str | None = None
            for rule_index, rule in enumerate(rules):
                group_hits: list[str] = []
                matched_all = True
                for group in rule:
                    alternative = _group_hit_alternative(group, full_haystack)
                    if alternative is None:
                        matched_all = False
                        break
                    group_hits.append(alternative)
                if matched_all:
                    matched_reason = (
                        f"rule {rule_index} matched groups: "
                        + "; ".join(
                            f"group{gi}~'{hit}'" for gi, hit in enumerate(group_hits)
                        )
                    )
                    break
            if matched_reason is None:
                continue
            escaped = False
            for escape_group in escape_groups:
                if _group_hit_alternative(escape_group, escape_haystack) is not None:
                    escaped = True
                    break
            if escaped:
                continue
            hits.append(
                WitnessHit(
                    witness_id=witness_id,
                    refuted_hypothesis=refuted_hypothesis,
                    reason=matched_reason,
                )
            )

        elapsed_ms = (time.perf_counter() - start) * 1000.0
        return ScreeningVerdict(
            killed=bool(hits),
            matched_witnesses=tuple(hits),
            elapsed_ms=elapsed_ms,
        )
