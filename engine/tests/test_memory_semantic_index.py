"""Tests for engine.memory.semantic_index — Layer 1 semantic search."""

from __future__ import annotations

import pathlib

import pytest

from engine.memory.semantic_index import EmbeddingBackend, SearchResult, SemanticIndex

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]


@pytest.fixture()
def index() -> SemanticIndex:
    return SemanticIndex()


def test_builds_over_real_repo(index: SemanticIndex) -> None:
    # 37 atlas nodes + 24 literature papers + 12 graveyard witnesses + 86 lean
    # declarations = 159 documents; allow slack for corpus growth.
    assert index.document_count > 100


def test_search_cross_polytope_hits(index: SemanticIndex) -> None:
    results = index.search("affine decision rule cross-polytope", top_k=5)
    assert results
    assert all(isinstance(result, SearchResult) for result in results)
    top_ids = [result.doc_id for result in results]
    # Robust pinned assertion: at least one top hit is a cross-polytope
    # related document from the lean, literature or atlas sources.
    assert any(
        "cross_polytope" in doc_id or "cz09" in doc_id or "t3-chen-zhang" in doc_id
        for doc_id in top_ids
    ), top_ids


def test_search_supermodular_synergy_hits_graveyard(index: SemanticIndex) -> None:
    results = index.search("supermodular synergy closure scheduling", top_k=5)
    top_ids = [result.doc_id for result in results]
    assert "graveyard:O4-supermodular-synergy" in top_ids, top_ids


def test_result_fields_and_ordering(index: SemanticIndex) -> None:
    results = index.search("minimax maximin quantifier gap", top_k=5)
    assert results
    scores = [result.score for result in results]
    assert scores == sorted(scores, reverse=True)
    for result in results:
        assert result.score > 0.0
        assert result.source in {"atlas", "literature", "graveyard", "lean"}
        assert result.title
        assert result.doc_id.startswith(
            ("atlas:", "lit:", "graveyard:", "lean:")
        )


def test_determinism_two_fresh_indexes() -> None:
    first = SemanticIndex()
    second = SemanticIndex()
    for query in (
        "affine decision rule cross-polytope",
        "supermodular synergy closure scheduling",
        "barycentric syzygy simplex exactness",
    ):
        results_a = first.search(query, top_k=8)
        results_b = second.search(query, top_k=8)
        assert tuple(r.doc_id for r in results_a) == tuple(r.doc_id for r in results_b)
        assert tuple(r.score for r in results_a) == tuple(r.score for r in results_b)


def test_blank_query_raises(index: SemanticIndex) -> None:
    with pytest.raises(ValueError):
        index.search("")
    with pytest.raises(ValueError):
        index.search("   \n\t  ")


def test_unknown_query_returns_empty(index: SemanticIndex) -> None:
    assert index.search("zzqqxxyy jjkkbbwwvv", top_k=3) == ()


def test_missing_sources_fail_closed(tmp_path: pathlib.Path) -> None:
    with pytest.raises(ValueError):
        SemanticIndex(repo_root=tmp_path)


class _LetterCountBackend(EmbeddingBackend):
    """Trivial deterministic fake embedder: 26-dim lowercase letter counts.
    Exercises the injected-backend scoring path without any network client."""

    def embed(self, texts: list[str]) -> list[list[float]]:
        vectors: list[list[float]] = []
        for text in texts:
            lowered = text.lower()
            vectors.append(
                [float(lowered.count(chr(ord("a") + offset))) for offset in range(26)]
            )
        return vectors


def test_injected_fake_backend_path() -> None:
    index = SemanticIndex(embedding_backend=_LetterCountBackend())
    assert index.document_count > 100
    results = index.search("cross polytope affine exactness", top_k=5)
    assert results
    assert all(result.score > 0.0 for result in results)
    # Deterministic: same backend, fresh index, identical scores.
    other = SemanticIndex(embedding_backend=_LetterCountBackend())
    again = other.search("cross polytope affine exactness", top_k=5)
    assert tuple(r.doc_id for r in results) == tuple(r.doc_id for r in again)
    assert tuple(r.score for r in results) == tuple(r.score for r in again)


def test_backend_vector_count_mismatch_raises() -> None:
    class _BadBackend(EmbeddingBackend):
        def embed(self, texts: list[str]) -> list[list[float]]:
            return [[0.0]]  # never one vector per text

    with pytest.raises(ValueError):
        SemanticIndex(embedding_backend=_BadBackend())
