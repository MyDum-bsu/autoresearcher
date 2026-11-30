"""Tests for engine.hypothesis_tree: branching tree with Lakatos discipline.

The tree logic is tested against a deterministic fake graveyard bank so
it does not depend on the memory subsystem. One integration test uses
the real GraveyardBank when it is importable.
"""

import dataclasses

import pytest

from engine.hypothesis_tree import (
    NODE_STATUSES,
    AssumptionAblation,
    HypothesisNode,
    HypothesisTree,
)

KILLED_STATEMENT = "invertible recourse and coordinate terminal bounds suffice for ADR exactness"
KILLING_WITNESS = "O1-fullrank-shear-gap"

BENIGN_STATEMENT = "affine decision rules are exact for one-stage linear programs with box uncertainty"


class FakeHit:
    def __init__(self, witness_id, refuted_hypothesis="legacy-hypothesis", reason="replay"):
        self.witness_id = witness_id
        self.refuted_hypothesis = refuted_hypothesis
        self.reason = reason


class FakeScreeningVerdict:
    def __init__(self, killed, matched_witnesses=(), elapsed_ms=0.0):
        self.killed = killed
        self.matched_witnesses = matched_witnesses
        self.elapsed_ms = elapsed_ms


class FakeGraveyardBank:
    """Deterministic test double matching the GraveyardBank interface."""

    def __init__(self, kill_fragments=("invertible recourse",)):
        self.kill_fragments = tuple(kill_fragments)
        self.screened = []

    def screen_conjecture(self, conjecture):
        if isinstance(conjecture, str):
            statement = conjecture
        else:
            statement = conjecture.get("statement", "")
        self.screened.append(statement)
        for fragment in self.kill_fragments:
            if fragment in statement:
                return FakeScreeningVerdict(
                    killed=True,
                    matched_witnesses=(FakeHit(KILLING_WITNESS),),
                    elapsed_ms=0.1,
                )
        return FakeScreeningVerdict(killed=False, matched_witnesses=(), elapsed_ms=0.1)


def make_tree():
    return HypothesisTree(graveyard=FakeGraveyardBank())


# ----------------------------------------------------------------------
# construction and proposal
# ----------------------------------------------------------------------

def test_node_statuses_exact():
    assert NODE_STATUSES == frozenset(
        {"proposed", "graveyard_killed", "falsified", "survived", "refined", "proved"}
    )


def test_propose_benign_statement_creates_proposed_node():
    tree = make_tree()
    node = tree.propose("H1", BENIGN_STATEMENT, assumptions=("linear costs",), taxonomy_tag="policy_class_exactness")
    assert node.status == "proposed"
    assert node.killing_witnesses == ()
    assert node.assumptions == ("linear costs",)
    assert node.taxonomy_tag == "policy_class_exactness"
    assert node.parent_id is None
    assert node.ordinal == 0


def test_propose_blank_fields_rejected():
    tree = make_tree()
    with pytest.raises(ValueError):
        tree.propose("", BENIGN_STATEMENT)
    with pytest.raises(ValueError):
        tree.propose("H1", "")
    with pytest.raises(ValueError):
        tree.propose("H1", "   ")


def test_duplicate_id_rejected():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    with pytest.raises(ValueError, match="duplicate_hypothesis"):
        tree.propose("H1", "a different statement entirely")


def test_unknown_parent_rejected():
    tree = make_tree()
    with pytest.raises(ValueError, match="unknown_parent"):
        tree.propose("H2", BENIGN_STATEMENT, parent_id="H-ghost")


def test_ordinals_increase_monotonically():
    tree = make_tree()
    a = tree.propose("H1", BENIGN_STATEMENT)
    b = tree.propose("H2", "another benign independent statement")
    assert a.ordinal < b.ordinal
    assert [n.ordinal for n in tree.nodes()] == sorted(n.ordinal for n in tree.nodes())


# ----------------------------------------------------------------------
# graveyard screening with the fake bank
# ----------------------------------------------------------------------

def test_graveyard_autokill_with_fake_bank():
    tree = make_tree()
    node = tree.propose("H1", KILLED_STATEMENT)
    assert node.status == "graveyard_killed"
    assert KILLING_WITNESS in node.killing_witnesses


def test_screening_receives_full_conjecture():
    bank = FakeGraveyardBank()
    tree = HypothesisTree(graveyard=bank)
    tree.propose("H1", BENIGN_STATEMENT, assumptions=("A1",), taxonomy_tag="ldr_sparsity")
    assert bank.screened == [BENIGN_STATEMENT]


def test_screening_happens_before_duplicate_check_ordering():
    # duplicate detection must still fire even for a killed statement:
    # ids are never reused regardless of outcome.
    tree = make_tree()
    tree.propose("H1", KILLED_STATEMENT)
    with pytest.raises(ValueError, match="duplicate_hypothesis"):
        tree.propose("H1", KILLED_STATEMENT)


# ----------------------------------------------------------------------
# integration with the real graveyard bank (when available)
# ----------------------------------------------------------------------

def test_real_graveyard_autokill_integration():
    graveyard_module = pytest.importorskip("engine.memory.graveyard")
    tree = HypothesisTree(graveyard=graveyard_module.GraveyardBank())
    node = tree.propose("H1", KILLED_STATEMENT)
    assert node.status == "graveyard_killed"
    assert KILLING_WITNESS in node.killing_witnesses


# ----------------------------------------------------------------------
# refinement (Lakatos refute-then-refine)
# ----------------------------------------------------------------------

def test_refine_from_graveyard_killed_parent_preserves_witnesses():
    tree = make_tree()
    parent = tree.propose("H1", KILLED_STATEMENT)
    child = tree.refine(
        "H1",
        "H1a",
        BENIGN_STATEMENT + " with compact down-monotone recourse",
        added_assumption="recourse matrix is compact down-monotone",
    )
    assert child.parent_id == "H1"
    assert child.added_assumption == "recourse matrix is compact down-monotone"
    assert KILLING_WITNESS in child.killing_witnesses
    # parent never mutated: still graveyard_killed with its witnesses
    assert tree.get("H1").status == "graveyard_killed"
    assert tree.get("H1") == parent


def test_refine_from_falsified_parent():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.mark_falsified("H1", "W-exact-counterexample")
    child = tree.refine(
        "H1",
        "H1b",
        BENIGN_STATEMENT + " under diagonal uncertainty",
        scope_note="restricted to diagonal uncertainty sets",
    )
    assert child.parent_id == "H1"
    assert "W-exact-counterexample" in child.killing_witnesses


def test_refine_child_witness_union_sorted_unique():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.mark_falsified("H1", "W2")
    child = tree.refine("H1", "H1c", KILLED_STATEMENT, added_assumption="extra structure")
    # child is itself graveyard-killed AND inherits the parent witness
    assert child.status == "graveyard_killed"
    assert child.killing_witnesses == tuple(sorted(set(child.killing_witnesses)))
    assert "W2" in child.killing_witnesses
    assert KILLING_WITNESS in child.killing_witnesses


def test_refine_from_unrefuted_parent_rejected():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    with pytest.raises(ValueError, match="parent_not_refuted"):
        tree.refine("H1", "H1x", BENIGN_STATEMENT, added_assumption="anything")
    tree.mark_survived("H1")
    with pytest.raises(ValueError, match="parent_not_refuted"):
        tree.refine("H1", "H1y", BENIGN_STATEMENT, added_assumption="anything")


def test_refine_unknown_parent_rejected():
    tree = make_tree()
    with pytest.raises(ValueError, match="unknown_parent"):
        tree.refine("H-ghost", "H1", BENIGN_STATEMENT, added_assumption="x")


def test_empty_refinement_rejected():
    tree = make_tree()
    tree.propose("H1", KILLED_STATEMENT)
    with pytest.raises(ValueError, match="empty_refinement"):
        tree.refine("H1", "H1a", BENIGN_STATEMENT)
    with pytest.raises(ValueError, match="empty_refinement"):
        tree.refine("H1", "H1a", BENIGN_STATEMENT, added_assumption="  ", scope_note=None)


# ----------------------------------------------------------------------
# status transitions and immutability
# ----------------------------------------------------------------------

def test_forward_transition_proposed_survived_proved():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    assert tree.mark_survived("H1").status == "survived"
    assert tree.mark_proved("H1").status == "proved"


def test_proposed_to_falsified_requires_witness():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    with pytest.raises(ValueError):
        tree.mark_falsified("H1", "")
    node = tree.mark_falsified("H1", "W-counterexample-1")
    assert node.status == "falsified"
    assert "W-counterexample-1" in node.killing_witnesses


def test_graveyard_killed_is_terminal_immediately():
    tree = make_tree()
    tree.propose("H1", KILLED_STATEMENT)
    for marker in (tree.mark_survived, tree.mark_proved, tree.mark_refined):
        with pytest.raises(ValueError, match="immutable_terminal_node"):
            marker("H1")
    with pytest.raises(ValueError, match="immutable_terminal_node"):
        tree.mark_falsified("H1", "W-late")


def test_falsified_node_cannot_become_survived_or_proved():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.mark_falsified("H1", "W1")
    with pytest.raises(ValueError, match="immutable_terminal_node"):
        tree.mark_survived("H1")
    with pytest.raises(ValueError, match="immutable_terminal_node"):
        tree.mark_proved("H1")


def test_terminal_nodes_reject_all_further_transitions():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.propose("H2", BENIGN_STATEMENT + " (second)")
    tree.mark_survived("H1")
    tree.mark_proved("H1")
    tree.mark_refined("H2")
    for terminal in ("H1", "H2"):
        with pytest.raises(ValueError, match="immutable_terminal_node"):
            tree.mark_survived(terminal)
        with pytest.raises(ValueError, match="immutable_terminal_node"):
            tree.mark_falsified(terminal, "W")


def test_survived_can_be_falsified_later():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.mark_survived("H1")
    node = tree.mark_falsified("H1", "W-late-counterexample")
    assert node.status == "falsified"


def test_history_audit_trail_preserves_original_states():
    tree = make_tree()
    original = tree.propose("H1", BENIGN_STATEMENT)
    tree.mark_survived("H1")
    tree.mark_proved("H1")
    history = tree.history("H1")
    assert len(history) == 3
    assert history[0] == original
    assert history[0].status == "proposed"
    assert history[1].status == "survived"
    assert history[2].status == "proved"
    # states are frozen snapshots; nothing overwritten
    assert len({id(state) for state in history}) == 3


def test_transition_of_unknown_node_rejected():
    tree = make_tree()
    with pytest.raises(ValueError):
        tree.mark_survived("H-ghost")


def test_nodes_tuple_in_insertion_order():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT)
    tree.propose("H2", "independent benign statement number two")
    tree.propose("H3", KILLED_STATEMENT)
    assert [n.id for n in tree.nodes()] == ["H1", "H2", "H3"]


def test_node_dataclass_is_frozen():
    tree = make_tree()
    node = tree.propose("H1", BENIGN_STATEMENT)
    assert isinstance(node, HypothesisNode)
    with pytest.raises(dataclasses.FrozenInstanceError):
        node.status = "proved"  # type: ignore[misc]


# ----------------------------------------------------------------------
# assumption ablation matrix
# ----------------------------------------------------------------------

def test_ablation_witness_outcome_requires_witness_id():
    with pytest.raises(ValueError):
        AssumptionAblation(hypothesis_id="H1", dropped_assumption="A1", outcome="witness")


def test_ablation_invalid_outcome_rejected():
    with pytest.raises(ValueError):
        AssumptionAblation(hypothesis_id="H1", dropped_assumption="A1", outcome="whatever")


def test_record_ablation_rows_in_order():
    tree = make_tree()
    tree.propose("H1", BENIGN_STATEMENT, assumptions=("A1", "A2"))
    tree.record_ablation_row("H1", "A1", "witness", witness_id="W1", note="strengthening dies")
    tree.record_ablation_row("H1", "A2", "redundant")
    tree.record_ablation_row("H1", "A1", "unresolved", note="second look")
    rows = tree.ablations()
    assert len(rows) == 3
    assert rows[0].outcome == "witness" and rows[0].witness_id == "W1"
    assert rows[1].outcome == "redundant"
    assert rows[2].outcome == "unresolved"


def test_record_ablation_unknown_hypothesis_rejected():
    tree = make_tree()
    with pytest.raises(ValueError):
        tree.record_ablation_row("H-ghost", "A1", "redundant")
    ablation = AssumptionAblation(hypothesis_id="H-ghost", dropped_assumption="A1", outcome="redundant")
    with pytest.raises(ValueError):
        tree.record_ablation(ablation)
