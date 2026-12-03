"""Tests for engine.memory.proof_library — Layer 3 proof & method library."""

from __future__ import annotations

import pathlib

import pytest

from engine.memory.proof_library import (
    GADGET_PATTERNS,
    ProofDecl,
    ProofLibrary,
    parse_inventory,
)

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]

EXPECTED_TRACK_COUNTS = {
    "F1/F2": 10,
    "P1-P3": 5,
    "F3": 4,
    "F4": 9,
    "F4-Envelope": 15,
    "P6": 34,
    "G2": 7,
    "O4": 12,
    "G1": 9,
    "O1": 11,
    "O8": 10,
    "O4/O7": 8,
    "O1/O2/O5": 8,
    "O2/O5-Lifting": 12,
}


@pytest.fixture()
def library() -> ProofLibrary:
    return ProofLibrary()


def test_decl_count_and_no_duplicates(library: ProofLibrary) -> None:
    catalog = library.catalog()
    assert len(catalog) >= 86
    names = library.names()
    assert len(names) == len(catalog)
    assert len(set(names)) == len(names)
    assert all(isinstance(decl, ProofDecl) for decl in catalog)


def test_all_inventory_tracks_with_expected_counts(library: ProofLibrary) -> None:
    by_track = library.by_track()
    assert list(by_track) == sorted(by_track)
    assert set(by_track) == set(EXPECTED_TRACK_COUNTS)
    for track, expected in EXPECTED_TRACK_COUNTS.items():
        assert len(by_track[track]) == expected, track
        for decl in by_track[track]:
            assert decl.track == track
            assert decl.header


def test_named_anchors_present(library: ProofLibrary) -> None:
    anchors = (
        "AroProofs.Aroform.one_d_exactness",
        "AroProofs.BridgeZonotopeEnvelope.envelopeAt_iff_policy",
        "AroProofs.P6.refuted_parent_c83f2a6",
        "AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex",
        "AroProofs.BridgeO2LiftedADR.exists_bridge_2d_separable_strict_gap",
        "AroProofs.BridgeG1MarkovSufficiency.multistage_markov_eq_history_of_injective",
        "AroProofs.BridgeG1MarkovSufficiency.info_state_sufficiency_eq_history",
        "AroProofs.BridgeO4SubmodularSubclass.diminishing_returns_of_nested_revelation",
    )
    for anchor in anchors:
        assert anchor in library
        assert anchor in library.names()
    assert "AroProofs.DoesNotExist.nothing" not in library


def test_gadget_patterns_cover_all_five(library: ProofLibrary) -> None:
    assert len(GADGET_PATTERNS) == 5
    for gadget in GADGET_PATTERNS:
        assert len(library.by_gadget(gadget)) >= 1, gadget


def test_gadget_spot_checks(library: ProofLibrary) -> None:
    syzygy_decl = next(
        decl
        for decl in library.catalog()
        if decl.name == "AroProofs.BridgeO1ADRExactness.barycentric_syzygy_adr_coupling"
    )
    assert "barycentric_syzygies" in syzygy_decl.gadgets

    hinge_decl = next(
        decl
        for decl in library.catalog()
        if decl.name == "AroProofs.BridgeO2LiftedADR.diagonal_lifted_adr_exact_on_box2d"
    )
    assert "kuhn_diagonal_hinge" in hinge_decl.gadgets

    o8_decls = library.by_track()["O8"]
    assert o8_decls
    for decl in o8_decls:
        assert "sion_quantifier_gaps" in decl.gadgets

    support_decl = next(
        decl
        for decl in library.catalog()
        if decl.name == "AroProofs.BridgeG2ConicSupport.general_attained_support"
    )
    assert "support_functions" in support_decl.gadgets

    vertex_decl = next(
        decl
        for decl in library.catalog()
        if decl.name == "AroProofs.BridgeF4VertexLP.zonotopeVertices_finite"
    )
    assert "extreme_point_selectors" in vertex_decl.gadgets


def test_search_syzygy_nonempty(library: ProofLibrary) -> None:
    results = library.search("syzygy")
    assert results
    names = {decl.name for decl in results}
    assert "AroProofs.BridgeO1ADRExactness.barycentric_syzygy_adr_coupling" in names


def test_search_multi_token_and_empty(library: ProofLibrary) -> None:
    results = library.search("exact simplex")
    names = {decl.name for decl in results}
    assert "AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex" in names
    assert library.search("") == ()
    assert library.search("zzzz-no-such-token") == ()


def test_parse_inventory_unknown_header_raises() -> None:
    text = "-- Quantum Nonstandard Track (1 target)\n#print axioms Foo.bar\n"
    with pytest.raises(ValueError, match="unknown_inventory_track_header"):
        parse_inventory(text)


def test_parse_inventory_declaration_without_header_raises() -> None:
    with pytest.raises(ValueError):
        parse_inventory("#print axioms Foo.bar\n")


def test_parse_inventory_minimal_groups() -> None:
    text = (
        "import AroProofs.Aroform\n"
        "\n"
        "-- AroProofs.Aroform P1-P3 (1 core targets)\n"
        "#print axioms AroProofs.Aroform.one_d_exactness\n"
        "-- Autonomous Cycle 01 O8 (partial): Quantifier gap (1 target)\n"
        "#print axioms AroProofs.BridgeO8QuantifierGap.exists_strict_quantifier_gap_witness\n"
    )
    decls = parse_inventory(text)
    assert len(decls) == 2
    assert decls[0].track == "P1-P3"
    assert decls[1].track == "O8"
    assert "sion_quantifier_gaps" in decls[1].gadgets


def test_track_specificity_ordering() -> None:
    # Composite headers must win over single-token tracks.
    text = (
        "-- Cycle 03 O1/O2/O5 & F3: composite (1 target)\n"
        "#print axioms A.one\n"
        "-- Cycle 04 O2/O5: lifting (1 target)\n"
        "#print axioms A.two\n"
        "-- Cycle 02 O4/O7: scheduling (1 target)\n"
        "#print axioms A.three\n"
    )
    decls = parse_inventory(text)
    assert decls[0].track == "O1/O2/O5"
    assert decls[1].track == "O2/O5-Lifting"
    assert decls[2].track == "O4/O7"


def test_missing_inventory_raises(tmp_path: pathlib.Path) -> None:
    with pytest.raises(ValueError):
        ProofLibrary(repo_root=tmp_path)
