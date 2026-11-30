"""Branching hypothesis tree with Lakatos refute-then-refine discipline.

Lakatos discipline: refuted hypotheses are never overwritten or
deleted. When a conjecture is killed — by the graveyard bank before any
expensive work, or by an exact counterexample witness afterwards — the
node and its killing witnesses remain in the ledger forever. Refinement
spawns a child hypothesis that explicitly states the added assumption
or narrowed scope, and the child preserves the killing-witness link of
its refuted parent: the evidence of death is never lost.

The tree is an append-only ledger: node ids are never reused, never
deleted and never silently mutated. Status transitions are forward-only
and terminal states are immutable. Every past state of every node is
preserved in a per-node history audit trail.

This module is deterministic and uses no ``assert`` statements; it is
correct under ``python3 -O``. The graveyard bank is imported lazily on
first use so that importing this module never fails when the memory
subsystem is absent; screening itself fails closed if the bank cannot
be constructed.
"""

from __future__ import annotations

import dataclasses
from typing import Any

NODE_STATUSES = frozenset(
    {
        "proposed",
        "graveyard_killed",
        "falsified",
        "survived",
        "refined",
        "proved",
    }
)

TERMINAL_STATUSES = frozenset({"graveyard_killed", "falsified", "proved", "refined"})

# Forward-only transition lattice. Terminal statuses have no outgoing
# edges at all: any transition attempt on them raises immediately.
_FORWARD_TRANSITIONS = {
    "proposed": frozenset({"falsified", "survived", "proved", "refined"}),
    "survived": frozenset({"proved", "falsified", "refined"}),
}

ABLATION_OUTCOMES = frozenset({"witness", "redundant", "unresolved"})


def _nonblank(value: Any) -> bool:
    return isinstance(value, str) and bool(value.strip())


@dataclasses.dataclass(frozen=True)
class HypothesisNode:
    """One immutable node state in the hypothesis ledger."""

    id: str
    parent_id: str | None
    statement: str
    assumptions: tuple[str, ...]
    taxonomy_tag: str | None
    status: str
    killing_witnesses: tuple[str, ...]
    added_assumption: str | None
    scope_note: str | None
    ordinal: int


@dataclasses.dataclass(frozen=True)
class AssumptionAblation:
    """One row of the assumption-ablation matrix.

    Dropping an assumption either produces a witness against the
    strengthened claim ("witness"), shows the assumption was unnecessary
    ("redundant"), or remains "unresolved". A witness outcome requires
    the witness id that demonstrates the failure.
    """

    hypothesis_id: str
    dropped_assumption: str
    outcome: str
    witness_id: str | None = None
    note: str | None = None

    def __post_init__(self) -> None:
        if self.outcome not in ABLATION_OUTCOMES:
            raise ValueError("invalid_ablation_outcome")
        if self.outcome == "witness" and not _nonblank(self.witness_id):
            raise ValueError("witness_outcome_requires_witness_id")


class HypothesisTree:
    """Append-only branching hypothesis ledger with graveyard screening."""

    def __init__(self, graveyard: Any = None) -> None:
        self._graveyard = graveyard
        self._nodes: dict[str, HypothesisNode] = {}
        self._history: dict[str, list[HypothesisNode]] = {}
        self._ablations: list[AssumptionAblation] = []
        self._ordinal_counter = 0

    # ------------------------------------------------------------------
    # graveyard screening
    # ------------------------------------------------------------------
    def _bank(self) -> Any:
        """Return the graveyard bank, lazily constructing the real one.

        Importing is deferred to first use so this module always loads.
        Screening is mandatory, so absence of the bank at runtime fails
        closed with a RuntimeError rather than skipping the screen.
        """
        if self._graveyard is not None:
            return self._graveyard
        try:
            from engine.memory.graveyard import GraveyardBank
        except ImportError as exc:
            raise RuntimeError(
                "graveyard_unavailable: engine.memory.graveyard is required "
                "for mandatory pre-screening of conjectures"
            ) from exc
        self._graveyard = GraveyardBank()
        return self._graveyard

    def _screen(self, statement: str, assumptions: tuple[str, ...], taxonomy_tag: str | None) -> tuple[str, ...]:
        conjecture = {
            "statement": statement,
            "assumptions": list(assumptions),
            "taxonomy": taxonomy_tag or "",
            "features": {},
        }
        verdict = self._bank().screen_conjecture(conjecture)
        if not getattr(verdict, "killed", False):
            return ()
        witnesses: list[str] = []
        for hit in getattr(verdict, "matched_witnesses", ()):
            witness_id = getattr(hit, "witness_id", None)
            if _nonblank(witness_id) and witness_id not in witnesses:
                witnesses.append(witness_id)
        return tuple(witnesses)

    # ------------------------------------------------------------------
    # node creation
    # ------------------------------------------------------------------
    def _create_node(
        self,
        node_id: str,
        statement: str,
        assumptions: tuple[str, ...],
        taxonomy_tag: str | None,
        parent_id: str | None,
        added_assumption: str | None,
        scope_note: str | None,
        inherited_witnesses: tuple[str, ...] = (),
    ) -> HypothesisNode:
        if not _nonblank(node_id):
            raise ValueError("blank_node_id")
        if not _nonblank(statement):
            raise ValueError("blank_statement")
        if node_id in self._nodes:
            raise ValueError("duplicate_hypothesis")
        if parent_id is not None and parent_id not in self._nodes:
            raise ValueError("unknown_parent")

        # Screen the conjecture BEFORE anything expensive. A graveyard
        # hit means the conjecture is already refuted by replayed
        # evidence; the node is born dead and can never transition.
        own_witnesses = self._screen(statement, assumptions, taxonomy_tag)
        if inherited_witnesses or own_witnesses:
            killing_witnesses = tuple(sorted(set(own_witnesses) | set(inherited_witnesses)))
        else:
            killing_witnesses = ()
        status = "graveyard_killed" if own_witnesses else "proposed"

        node = HypothesisNode(
            id=node_id,
            parent_id=parent_id,
            statement=statement,
            assumptions=tuple(assumptions),
            taxonomy_tag=taxonomy_tag,
            status=status,
            killing_witnesses=killing_witnesses,
            added_assumption=added_assumption,
            scope_note=scope_note,
            ordinal=self._ordinal_counter,
        )
        self._ordinal_counter += 1
        self._nodes[node_id] = node
        self._history[node_id] = [node]
        return node

    def propose(
        self,
        node_id: str,
        statement: str,
        assumptions: tuple[str, ...] = (),
        taxonomy_tag: str | None = None,
        parent_id: str | None = None,
        added_assumption: str | None = None,
        scope_note: str | None = None,
    ) -> HypothesisNode:
        """Propose a new root or child hypothesis after graveyard screening."""
        return self._create_node(
            node_id=node_id,
            statement=statement,
            assumptions=tuple(assumptions),
            taxonomy_tag=taxonomy_tag,
            parent_id=parent_id,
            added_assumption=added_assumption,
            scope_note=scope_note,
        )

    def refine(
        self,
        parent_id: str,
        node_id: str,
        statement: str,
        assumptions: tuple[str, ...] = (),
        added_assumption: str | None = None,
        scope_note: str | None = None,
        taxonomy_tag: str | None = None,
    ) -> HypothesisNode:
        """Spawn a refinement child from a refuted parent.

        The parent must be graveyard-killed or falsified. The child
        inherits the parent's killing witnesses — the evidence of death
        is never lost — and must state the added assumption or narrowed
        scope explicitly. The parent's status is never mutated.
        """
        if parent_id not in self._nodes:
            raise ValueError("unknown_parent")
        parent = self._nodes[parent_id]
        if parent.status not in ("graveyard_killed", "falsified"):
            raise ValueError("parent_not_refuted")
        if not _nonblank(added_assumption) and not _nonblank(scope_note):
            raise ValueError("empty_refinement")
        return self._create_node(
            node_id=node_id,
            statement=statement,
            assumptions=tuple(assumptions),
            taxonomy_tag=taxonomy_tag if taxonomy_tag is not None else parent.taxonomy_tag,
            parent_id=parent_id,
            added_assumption=added_assumption,
            scope_note=scope_note,
            inherited_witnesses=parent.killing_witnesses,
        )

    # ------------------------------------------------------------------
    # status transitions (forward-only, terminal states immutable)
    # ------------------------------------------------------------------
    def _transition(self, node_id: str, target: str, witness_id: str | None = None) -> HypothesisNode:
        if node_id not in self._nodes:
            raise ValueError("unknown_hypothesis")
        node = self._nodes[node_id]
        if node.status in TERMINAL_STATUSES:
            raise ValueError("immutable_terminal_node")
        if target not in _FORWARD_TRANSITIONS.get(node.status, frozenset()):
            raise ValueError("illegal_transition")

        killing_witnesses = node.killing_witnesses
        if target == "falsified":
            if not _nonblank(witness_id):
                raise ValueError("blank_witness_id")
            if witness_id not in killing_witnesses:
                killing_witnesses = tuple(killing_witnesses) + (witness_id,)

        new_node = dataclasses.replace(node, status=target, killing_witnesses=killing_witnesses)
        self._nodes[node_id] = new_node
        self._history[node_id].append(new_node)
        return new_node

    def mark_falsified(self, node_id: str, witness_id: str) -> HypothesisNode:
        return self._transition(node_id, "falsified", witness_id=witness_id)

    def mark_survived(self, node_id: str) -> HypothesisNode:
        return self._transition(node_id, "survived")

    def mark_proved(self, node_id: str) -> HypothesisNode:
        return self._transition(node_id, "proved")

    def mark_refined(self, node_id: str) -> HypothesisNode:
        return self._transition(node_id, "refined")

    # ------------------------------------------------------------------
    # assumption ablation matrix
    # ------------------------------------------------------------------
    def record_ablation(self, ablation: AssumptionAblation) -> None:
        if ablation.hypothesis_id not in self._nodes:
            raise ValueError("unknown_hypothesis")
        self._ablations.append(ablation)

    def record_ablation_row(
        self,
        hypothesis_id: str,
        dropped_assumption: str,
        outcome: str,
        witness_id: str | None = None,
        note: str | None = None,
    ) -> AssumptionAblation:
        ablation = AssumptionAblation(
            hypothesis_id=hypothesis_id,
            dropped_assumption=dropped_assumption,
            outcome=outcome,
            witness_id=witness_id,
            note=note,
        )
        self.record_ablation(ablation)
        return ablation

    def ablations(self) -> tuple[AssumptionAblation, ...]:
        return tuple(self._ablations)

    # ------------------------------------------------------------------
    # read-only access
    # ------------------------------------------------------------------
    def nodes(self) -> tuple[HypothesisNode, ...]:
        return tuple(self._nodes.values())

    def get(self, node_id: str) -> HypothesisNode:
        if node_id not in self._nodes:
            raise ValueError("unknown_hypothesis")
        return self._nodes[node_id]

    def history(self, node_id: str) -> tuple[HypothesisNode, ...]:
        if node_id not in self._history:
            raise ValueError("unknown_hypothesis")
        return tuple(self._history[node_id])
