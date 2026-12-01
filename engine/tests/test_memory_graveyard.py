"""Tests for engine.memory.graveyard — Layer 2 executable trap bank."""

from __future__ import annotations

import json
import pathlib

import pytest

from engine.memory.graveyard import GraveyardBank, ScreeningVerdict, WitnessHit

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
REGISTRY_PATH = REPO_ROOT / "domains" / "ogu_aro" / "graveyard_witnesses" / "registry.json"


def _registry_texts() -> dict[str, str]:
    data = json.loads(REGISTRY_PATH.read_text(encoding="utf-8"))
    return {entry["id"]: entry["refuted_hypothesis"] for entry in data["witnesses"]}


@pytest.fixture()
def bank() -> GraveyardBank:
    return GraveyardBank()


# ---------------------------------------------------------------------------
# Mandatory self-consistency: every refuted hypothesis text re-asserted as a
# conjecture statement MUST be killed by its own witness.
# ---------------------------------------------------------------------------

def test_all_registered_witnesses_self_kill(bank: GraveyardBank) -> None:
    texts = _registry_texts()
    expected_ids = {
        "D1", "D2", "E-rank1", "A-S1", "O8-sion-gap", "O4-supermodular-synergy",
        "O1-fullrank-shear-gap", "O2-separable-lifting-gap", "T2-xu-burer-soc",
        "T3-chen-zhang", "T4-gtw25", "T5-beg18", "P1-memory-merge-loss",
        "P5-causal-local-affine-gap",
    }
    assert set(texts) == expected_ids
    assert bank.witness_count == 14
    for witness_id, refuted_text in sorted(texts.items()):
        verdict = bank.screen_conjecture(refuted_text)
        assert verdict.killed, f"{witness_id} failed to self-kill"
        assert witness_id in verdict.witness_ids, (
            f"{witness_id} not among matched witnesses {verdict.witness_ids}"
        )
        assert verdict.elapsed_ms < 100.0
        hit = next(h for h in verdict.matched_witnesses if h.witness_id == witness_id)
        assert isinstance(hit, WitnessHit)
        assert hit.refuted_hypothesis == refuted_text
        assert hit.reason


def test_verdict_type_and_sorted_ids(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(_registry_texts()["D2"])
    assert isinstance(verdict, ScreeningVerdict)
    assert verdict.killed
    # D1 and D2 co-fire on the D2 text; ids come out sorted.
    assert "D2" in verdict.witness_ids
    assert tuple(sorted(verdict.witness_ids)) == verdict.witness_ids
    assert isinstance(verdict.matched_witnesses, tuple)


# ---------------------------------------------------------------------------
# Structured conjectures (mapping with statement/assumptions/features).
# ---------------------------------------------------------------------------

def test_o1_structured_features_killed(bank: GraveyardBank) -> None:
    conjecture = {
        "statement": "Invertible recourse suffices for ADR exactness",
        "features": {
            "claim": "adr_exactness",
            "recourse": "invertible",
            "terminal": "coordinate bounds",
        },
    }
    verdict = bank.screen_conjecture(conjecture)
    assert verdict.killed
    assert "O1-fullrank-shear-gap" in verdict.witness_ids


def test_t2_affine_soc_euclidean_ball_killed(bank: GraveyardBank) -> None:
    conjecture = {
        "statement": "Affine policies are exact and close the gap for "
        "second-order cone temporal network uncertainty on a Euclidean ball",
        "taxonomy": "temporal-network",
    }
    verdict = bank.screen_conjecture(conjecture)
    assert verdict.killed
    assert "T2-xu-burer-soc" in verdict.witness_ids


def test_t3_unlifted_adr_cross_polytope_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "Unlifted ADR is exact on the N-vs-1 cross-polytope uncertainty set"
    )
    assert verdict.killed
    assert "T3-chen-zhang" in verdict.witness_ids


def test_t4_expected_cost_as_worst_case_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "Affine recourse preserves the expected cost, therefore affine policies "
        "are optimal in the worst-case comparison"
    )
    assert verdict.killed
    assert "T4-gtw25" in verdict.witness_ids


def test_t5_fixed_nonnegative_covering_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "Fixed nonnegative covering recourse implies affine optimality "
        "for two-stage robust programs"
    )
    assert verdict.killed
    assert "T5-beg18" in verdict.witness_ids


def test_d1_d2_pairwise_to_joint_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "Pairwise compatible continuations imply joint compatibility: a common "
        "continuation exists on the whole state cell"
    )
    assert verdict.killed
    assert "D1" in verdict.witness_ids or "D2" in verdict.witness_ids


def test_o4_universal_submodularity_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "The closure observation gain is submodular on every LTI system"
    )
    assert verdict.killed
    assert "O4-supermodular-synergy" in verdict.witness_ids


def test_o4_universal_dominance_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "The early measurement date universally dominates every closure "
        "scheduling alternative"
    )
    assert verdict.killed
    assert "O4-supermodular-synergy" in verdict.witness_ids


def test_o8_quantifier_exchange_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "For scalar dynamics the minimax and maximin quantifiers can be "
        "exchanged without loss"
    )
    assert verdict.killed
    assert "O8-sion-gap" in verdict.witness_ids


def test_e_rank1_and_as1_killed(bank: GraveyardBank) -> None:
    verdict_e = bank.screen_conjecture(
        "Rank at most one plus pairwise compatibility suffice to guarantee "
        "joint feasibility"
    )
    assert verdict_e.killed
    assert "E-rank1" in verdict_e.witness_ids
    verdict_a = bank.screen_conjecture(
        "Rank at most one is necessary for any pairwise-to-joint guarantee"
    )
    assert verdict_a.killed
    assert "A-S1" in verdict_a.witness_ids


def test_o2_separable_lifting_killed(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        "Coordinate-separable lifting always suffices to close the bridge ADR "
        "gap on box uncertainty"
    )
    assert verdict.killed
    assert "O2-separable-lifting-gap" in verdict.witness_ids


def test_object_with_attributes_input(bank: GraveyardBank) -> None:
    class Conjecture:
        statement = "Unlifted ADR is exact for the N-vs-1 cross-polytope instance."
        assumptions = []

    verdict = bank.screen_conjecture(Conjecture())
    assert verdict.killed
    assert "T3-chen-zhang" in verdict.witness_ids


# ---------------------------------------------------------------------------
# Timing: full-bank pre-screen is sub-100ms per conjecture.
# ---------------------------------------------------------------------------

def test_prescreen_timing_budget(bank: GraveyardBank) -> None:
    texts = _registry_texts()
    broken = list(texts.values())[:8]
    assert len(broken) >= 8
    for statement in broken:
        verdict = bank.screen_conjecture(statement)
        assert verdict.elapsed_ms < 100.0


# ---------------------------------------------------------------------------
# Positive escapes: proved-positive sufficient conditions must NOT be killed.
# ---------------------------------------------------------------------------

def test_positive_escapes_not_killed(bank: GraveyardBank) -> None:
    controls = [
        # Diagonal recourse ADR exactness is proved in Lean; also carries no
        # full-rank/invertible signature at all.
        "for all n >= 1, diagonal recourse yields ADR exactness on the 2D box",
        # Simplex exactness is proved in Lean.
        "affine policies are exact on simplex uncertainty",
        # Unconstrained-terminal zero-gap hierarchy is proved in Lean; here the
        # escape condition sits in the assumptions where it belongs.
        {
            "statement": "the minimax and maximin values coincide",
            "assumptions": ["the terminal cost is unconstrained"],
        },
        # Diagonal-hinge lifting IS proved exact on the 2D box in Lean.
        {
            "statement": "coordinate-separable lifts close the bridge ADR gap "
            "on a box exactly",
            "assumptions": ["the lifting is of diagonal-hinge form"],
        },
        # Escape exercised even though the statement matches the O1 signature.
        {
            "statement": "invertible recourse suffices for ADR exactness",
            "assumptions": ["the recourse matrix is diagonal"],
        },
        # Escape through the simplex positive result.
        {
            "statement": "invertible recourse matrices give exact ADR",
            "assumptions": ["uncertainty set is a simplex"],
        },
        # Generic parametric theorem unrelated to any trap.
        "exact finite-vertex LP reformulation for zonotope observations",
    ]
    for conjecture in controls:
        verdict = bank.screen_conjecture(conjecture)
        assert not verdict.killed, (
            f"positive control wrongly killed by {verdict.witness_ids}: {conjecture}"
        )


def test_e_rank1_escape_via_individual_feasibility(bank: GraveyardBank) -> None:
    verdict = bank.screen_conjecture(
        {
            "statement": "rank at most one and pairwise compatibility suffice "
            "for a joint continuation",
            "assumptions": ["individual feasibility of every history"],
        }
    )
    assert "E-rank1" not in verdict.witness_ids


# ---------------------------------------------------------------------------
# Dynamic witness registration.
# ---------------------------------------------------------------------------

def test_register_witness_dynamic(bank: GraveyardBank) -> None:
    bank.register_witness(
        "X-test-1",
        "unit test witness: frobnicate matrices commute",
        [
            (
                ("frobnicate",),
                ("commute",),
            )
        ],
    )
    assert bank.witness_count == 15
    assert "X-test-1" in bank.witness_ids
    verdict = bank.screen_conjecture("all frobnicate matrices commute")
    assert verdict.killed
    assert "X-test-1" in verdict.witness_ids


def test_register_witness_escape_group(bank: GraveyardBank) -> None:
    bank.register_witness(
        "X-test-2",
        "unit test witness: symplectic liftings are exact",
        [(("symplectic",), ("exact",))],
        escape_groups=(("compactly supported",),),
    )
    killed = bank.screen_conjecture("symplectic liftings are exact")
    assert "X-test-2" in killed.witness_ids
    escaped = bank.screen_conjecture(
        {
            "statement": "symplectic liftings are exact",
            "assumptions": ["compactly supported symbols"],
        }
    )
    assert "X-test-2" not in escaped.witness_ids


def test_register_duplicate_id_raises(bank: GraveyardBank) -> None:
    for builtin_id in ("D1", "T5-beg18", "O8-sion-gap"):
        with pytest.raises(ValueError):
            bank.register_witness(builtin_id, "overwrite attempt", [(("x",),)])
    bank.register_witness("X-test-dup", "text", [(("y",),)])
    with pytest.raises(ValueError):
        bank.register_witness("X-test-dup", "text", [(("y",),)])
    # Builtins are immutable: screening behaviour for D1 unchanged.
    assert bank.witness_count == 15
    verdict = bank.screen_conjecture(_registry_texts()["D1"])
    assert "D1" in verdict.witness_ids


# ---------------------------------------------------------------------------
# Registry consistency.
# ---------------------------------------------------------------------------

def test_registry_consistency_loads_cleanly() -> None:
    bank = GraveyardBank(repo_root=REPO_ROOT)
    assert bank.witness_count == 14
    assert set(bank.witness_ids) == set(_registry_texts())


def test_standalone_without_registry(tmp_path: pathlib.Path) -> None:
    # An empty directory acts as a repo root without the registry: the bank
    # must still operate standalone (engine portability).
    bank = GraveyardBank(repo_root=tmp_path)
    assert bank.witness_count == 14
    verdict = bank.screen_conjecture(_registry_texts()["T2-xu-burer-soc"])
    assert verdict.killed


def test_registry_mismatch_raises(tmp_path: pathlib.Path) -> None:
    target = tmp_path / "domains" / "ogu_aro" / "graveyard_witnesses"
    target.mkdir(parents=True)
    (target / "registry.json").write_text(
        json.dumps({"witnesses": [{"id": "D1", "refuted_hypothesis": "tampered"}]}),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="graveyard_registry_mismatch"):
        GraveyardBank(repo_root=tmp_path)


def test_reconstruction_excludes_memory_merge_witness(bank: GraveyardBank) -> None:
    witness = "P1-memory-merge-loss"
    text = _registry_texts()[witness]
    assert witness in bank.screen_conjecture(text).witness_ids
    restricted = {"statement": text, "assumptions": ["injective on reachable histories"]}
    assert witness not in bank.screen_conjecture(restricted).witness_ids


def test_simplex_projection_excludes_p5_causal_gluing_witness(bank: GraveyardBank) -> None:
    witness = "P5-causal-local-affine-gap"
    text = _registry_texts()[witness]
    assert witness in bank.screen_conjecture(text).witness_ids
    restricted = {"statement": text, "assumptions": ["product of simplices"]}
    assert witness not in bank.screen_conjecture(restricted).witness_ids
