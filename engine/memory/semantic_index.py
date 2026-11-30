"""Layer 1 knowledge atlas + graveyard + literature semantic search index.

Deterministic, offline, zero-dependency TF-IDF / cosine similarity index over
four repo-relative sources:

  1. ``research/atlas/atlas.json``       — knowledge atlas nodes  (``atlas:<id>``)
  2. ``research/literature/catalog.json`` — literature papers     (``lit:<id>``)
  3. ``domains/ogu_aro/graveyard_witnesses/registry.json`` — refuted
     hypothesis witnesses                                          (``graveyard:<id>``)
  4. ``verification/lean/AroProofs/Inventory.lean`` — Lean proof
     declarations via :class:`engine.memory.proof_library.ProofLibrary`
                                                                         (``lean:<name>``)

The default backend is a word + character n-gram hybrid TF-IDF cosine index
mirroring the style of ``research/atlas/semantic_index.py``: lowercase
``[a-z0-9_]+`` word tokens with stopword removal, word bigrams, plus character
trigram enrichment of longer tokens so mathematical compound terms (e.g.
underscore-joined Lean declaration names) share signal with their components.
Scoring is field-weighted (cf. BM25F): short title-like "head" fields (atlas
``title_en``, paper titles, witness ids, Lean declaration names) carry
:data:`TITLE_WEIGHT` times the weight of body tokens, because they carry more
retrieval signal per token.

EMBEDDING BACKENDS: an :class:`EmbeddingBackend` may be injected explicitly.
Any network-backed implementation (e.g. Vertex AI) is strictly opt-in via
explicit injection by the caller — it is never the default, and no network
client is implemented or instantiated by this engine. When a backend is
injected, scoring is a simple cosine similarity over the backend vectors in
place of the offline TF-IDF vectors.

Determinism: identical input bytes produce identical scores, independent of
PYTHONHASHSEED — all scoring iterates over sorted token keys, never over
unordered sets or hash-ordered containers.
"""

from __future__ import annotations

import abc
import dataclasses
import json
import math
import pathlib
import re
from typing import Any, Sequence

from engine.memory.proof_library import ProofLibrary

# Path layout: <repo>/engine/memory/semantic_index.py — parents[2] is repo root.
_DEFAULT_REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
_ATLAS_RELATIVE = pathlib.Path("research/atlas/atlas.json")
_LITERATURE_RELATIVE = pathlib.Path("research/literature/catalog.json")
_GRAVEYARD_RELATIVE = pathlib.Path("domains/ogu_aro/graveyard_witnesses/registry.json")

_TOKEN_RE = re.compile(r"[a-z0-9_]+")
_STOPWORDS: frozenset[str] = frozenset(
    {
        "the", "and", "for", "with", "that", "this", "from", "into", "over",
        "under", "are", "was", "were", "been", "has", "have", "not", "but",
        "can", "all", "any", "its", "their", "when", "where", "which", "whose",
        "such", "also", "only", "each", "than", "then", "both", "via",
    }
)

# Atlas node keys whose string values must not enter document text:
# identifiers, hashes and URLs carry no semantic retrieval signal.
_ATLAS_SKIP_KEYS: frozenset[str] = frozenset({"id", "pdf_sha256", "sha256"})


def _tokenize(text: str) -> list[str]:
    """Deterministic word + bigram + character-trigram hybrid tokenizer."""
    lower = text.lower()
    raw_tokens = [
        token
        for token in _TOKEN_RE.findall(lower)
        if len(token) >= 2 and token not in _STOPWORDS
    ]
    bigrams = [
        f"{raw_tokens[i]}_{raw_tokens[i + 1]}" for i in range(len(raw_tokens) - 1)
    ]
    # Character trigram enrichment of longer tokens: mathematical compound
    # terms (e.g. underscore-joined Lean names) share signal with components.
    trigrams: list[str] = []
    for token in raw_tokens:
        if len(token) >= 5:
            trigrams.extend(
                f"~{token[i:i + 3]}" for i in range(len(token) - 2)
            )
    return raw_tokens + bigrams + trigrams


@dataclasses.dataclass(frozen=True)
class SearchResult:
    """One semantic search hit. ``score`` is deterministic given identical
    input bytes (cosine similarity in [0, 1])."""

    doc_id: str
    source: str
    score: float
    title: str


class EmbeddingBackend(abc.ABC):
    """Pluggable embedding backend interface.

    Any network-backed implementation (e.g. Vertex AI) is strictly opt-in via
    explicit injection by the caller: it is never the default and is never
    instantiated by the engine itself.
    """

    @abc.abstractmethod
    def embed(self, texts: list[str]) -> list[list[float]]:
        """Return one embedding vector per input text, deterministically."""
        raise NotImplementedError


#: Weight of head (title-like) tokens relative to body tokens in the TF-IDF
#: vectors. Field-weighted scoring is standard IR practice (cf. BM25F): short
#: title-like fields carry more signal per token than body text.
TITLE_WEIGHT = 2.0


@dataclasses.dataclass(frozen=True)
class _Document:
    doc_id: str
    source: str
    title: str  # display title reported in SearchResult
    head: str  # short high-signal text (title-like), weighted in TF-IDF
    body: str  # remaining document text

    @property
    def text(self) -> str:
        return f"{self.head}\n{self.body}"


def _atlas_document_body(node: dict[str, Any]) -> str:
    """kind + all non-empty scalar string values of simple keys except the
    title (which forms the weighted head), skipping identifiers/hashes/urls."""
    parts: list[str] = []
    kind = node.get("kind")
    if isinstance(kind, str) and kind.strip():
        parts.append(kind.strip())
    for key, value in node.items():
        if key in _ATLAS_SKIP_KEYS or key == "title_en" or not isinstance(value, str):
            continue
        lowered = key.lower()
        if "sha" in lowered or "hash" in lowered or "url" in lowered:
            continue
        if value.strip():
            parts.append(value.strip())
    return "\n".join(parts)


def _load_documents(repo_root: pathlib.Path) -> tuple[_Document, ...]:
    """Load and validate all four sources; fail closed with ValueError."""
    documents: list[_Document] = []

    atlas_path = repo_root / _ATLAS_RELATIVE
    lit_path = repo_root / _LITERATURE_RELATIVE
    graveyard_path = repo_root / _GRAVEYARD_RELATIVE
    for path in (atlas_path, lit_path, graveyard_path):
        if not path.is_file():
            raise ValueError(f"semantic_index_source_missing:{path.name}")

    try:
        atlas = json.loads(atlas_path.read_text(encoding="utf-8"))
        nodes = atlas["nodes"]
        if not isinstance(nodes, list) or not nodes:
            raise KeyError("nodes")
    except (KeyError, TypeError, json.JSONDecodeError) as exc:
        raise ValueError("semantic_index_malformed_atlas") from exc
    for node in nodes:
        if not isinstance(node, dict) or not node.get("id"):
            raise ValueError("semantic_index_malformed_atlas")
        node_id = str(node["id"])
        title = str(node.get("title_en") or node_id)
        documents.append(
            _Document(
                doc_id=f"atlas:{node_id}",
                source="atlas",
                title=title,
                head=title,
                body=_atlas_document_body(node),
            )
        )

    try:
        catalog = json.loads(lit_path.read_text(encoding="utf-8"))
        papers = catalog["papers"]
        if not isinstance(papers, list) or not papers:
            raise KeyError("papers")
    except (KeyError, TypeError, json.JSONDecodeError) as exc:
        raise ValueError("semantic_index_malformed_literature") from exc
    for paper in papers:
        if not isinstance(paper, dict) or not paper.get("id") or not paper.get("title"):
            raise ValueError("semantic_index_malformed_literature")
        paper_id = str(paper["id"])
        key_results = paper.get("key_results") or []
        if not isinstance(key_results, list):
            raise ValueError("semantic_index_malformed_literature")
        body = "\n".join(
            part
            for part in (
                str(paper.get("abstract") or ""),
                " ".join(str(item) for item in key_results),
                str(paper.get("venue") or ""),
            )
            if part.strip()
        )
        documents.append(
            _Document(
                doc_id=f"lit:{paper_id}",
                source="literature",
                title=str(paper["title"]),
                head=str(paper["title"]),
                body=body,
            )
        )

    try:
        registry = json.loads(graveyard_path.read_text(encoding="utf-8"))
        witnesses = registry["witnesses"]
        if not isinstance(witnesses, list) or not witnesses:
            raise KeyError("witnesses")
    except (KeyError, TypeError, json.JSONDecodeError) as exc:
        raise ValueError("semantic_index_malformed_graveyard") from exc
    for witness in witnesses:
        if not isinstance(witness, dict) or not witness.get("id"):
            raise ValueError("semantic_index_malformed_graveyard")
        witness_id = str(witness["id"])
        hypothesis = str(witness.get("refuted_hypothesis") or "")
        documents.append(
            _Document(
                doc_id=f"graveyard:{witness_id}",
                source="graveyard",
                title=hypothesis or witness_id,
                head=witness_id,
                body=hypothesis,
            )
        )

    # Layer-3 proof library: one document per Lean declaration.
    library = ProofLibrary(repo_root=repo_root)
    for decl in library.catalog():
        documents.append(
            _Document(
                doc_id=f"lean:{decl.name}",
                source="lean",
                title=decl.name,
                head=decl.name,
                body=decl.header,
            )
        )

    return tuple(documents)


def _cosine_sparse(
    query_vec: dict[str, float], doc_vec: dict[str, float]
) -> float:
    """Cosine similarity over sparse token->weight dicts; deterministic
    because accumulation iterates over sorted keys."""
    if not query_vec or not doc_vec:
        return 0.0
    smaller, larger = (query_vec, doc_vec) if len(query_vec) <= len(doc_vec) else (doc_vec, query_vec)
    dot = 0.0
    for token in sorted(smaller):
        if token in larger:
            dot += smaller[token] * larger[token]
    if dot <= 0.0:
        return 0.0
    norm_q = math.sqrt(sum(query_vec[token] ** 2 for token in sorted(query_vec)))
    norm_d = math.sqrt(sum(doc_vec[token] ** 2 for token in sorted(doc_vec)))
    if norm_q <= 0.0 or norm_d <= 0.0:
        return 0.0
    return dot / (norm_q * norm_d)


def _cosine_dense(vec_a: Sequence[float], vec_b: Sequence[float]) -> float:
    dot = 0.0
    norm_a = 0.0
    norm_b = 0.0
    for xa, xb in zip(vec_a, vec_b):
        dot += xa * xb
        norm_a += xa * xa
        norm_b += xb * xb
    if dot <= 0.0 or norm_a <= 0.0 or norm_b <= 0.0:
        return 0.0
    return dot / (math.sqrt(norm_a) * math.sqrt(norm_b))


class SemanticIndex:
    """Deterministic offline semantic search index over the repo corpus.

    ``embedding_backend=None`` (the default) selects the offline TF-IDF
    backend. Injecting a backend switches scoring to cosine similarity over
    the backend's vectors; no network client is ever created by this class.
    """

    def __init__(self, repo_root: object = None, embedding_backend: EmbeddingBackend = None) -> None:
        root = pathlib.Path(repo_root) if repo_root is not None else _DEFAULT_REPO_ROOT
        self._repo_root = root
        self._backend = embedding_backend
        self._documents: tuple[_Document, ...] = ()
        self._tfidf_vectors: list[dict[str, float]] = []
        self._backend_vectors: list[list[float]] = []
        self._idf: dict[str, float] = {}
        self._built = False
        self.build()

    def build(self) -> None:
        """(Re)build the index eagerly from current source bytes."""
        documents = _load_documents(self._repo_root)
        if not documents:
            raise ValueError("semantic_index_empty_corpus")
        self._documents = documents
        self._tfidf_vectors = []
        self._backend_vectors = []
        self._idf = {}
        if self._backend is not None:
            vectors = self._backend.embed([doc.text for doc in documents])
            if len(vectors) != len(documents):
                raise ValueError("embedding_backend_vector_count_mismatch")
            self._backend_vectors = [list(map(float, vector)) for vector in vectors]
        else:
            self._tfidf_vectors, self._idf = self._build_tfidf_vectors(documents)
        self._built = True

    @staticmethod
    def _build_tfidf_vectors(
        documents: tuple[_Document, ...],
    ) -> tuple[list[dict[str, float]], dict[str, float]]:
        tokenized: list[tuple[list[str], list[str]]] = [
            (_tokenize(doc.head), _tokenize(doc.body)) for doc in documents
        ]
        doc_count = len(documents)
        document_frequency: dict[str, int] = {}
        for head_tokens, body_tokens in tokenized:
            for token in sorted(set(head_tokens) | set(body_tokens)):
                document_frequency[token] = document_frequency.get(token, 0) + 1

        idf = {
            token: math.log((1.0 + doc_count) / (1.0 + document_frequency[token])) + 1.0
            for token in sorted(document_frequency)
        }

        vectors: list[dict[str, float]] = []
        for head_tokens, body_tokens in tokenized:
            counts: dict[str, float] = {}
            for token in body_tokens:
                counts[token] = counts.get(token, 0.0) + 1.0
            for token in head_tokens:
                counts[token] = counts.get(token, 0.0) + TITLE_WEIGHT
            vector = {token: counts[token] * idf[token] for token in sorted(counts)}
            vectors.append(vector)
        return vectors, idf

    @property
    def document_count(self) -> int:
        return len(self._documents)

    def search(self, query: str, top_k: int = 5) -> tuple[SearchResult, ...]:
        """Cosine-similarity search; results sorted by descending score with
        ties broken by ascending doc_id. Zero-score documents are excluded.

        Raises ValueError on an empty/blank query (fail closed).
        """
        if not isinstance(query, str) or not query.strip():
            raise ValueError("empty_query")
        if top_k < 1:
            raise ValueError("invalid_top_k")
        if not self._built:
            self.build()

        if self._backend is not None:
            query_vectors = self._backend.embed([query])
            if len(query_vectors) != 1:
                raise ValueError("embedding_backend_vector_count_mismatch")
            query_vector = list(map(float, query_vectors[0]))
            scores = [
                _cosine_dense(query_vector, doc_vector)
                for doc_vector in self._backend_vectors
            ]
        else:
            query_tokens = _tokenize(query)
            counts: dict[str, int] = {}
            for token in query_tokens:
                counts[token] = counts.get(token, 0) + 1
            # Use document idf weights for the query vector as well.
            query_vec = self._query_tfidf_vector(counts)
            scores = [
                _cosine_sparse(query_vec, doc_vec) for doc_vec in self._tfidf_vectors
            ]

        ranked = sorted(
            range(len(self._documents)),
            key=lambda index: (-scores[index], self._documents[index].doc_id),
        )
        results: list[SearchResult] = []
        for index in ranked:
            score = scores[index]
            if score <= 0.0:
                continue
            document = self._documents[index]
            results.append(
                SearchResult(
                    doc_id=document.doc_id,
                    source=document.source,
                    score=score,
                    title=document.title,
                )
            )
            if len(results) >= top_k:
                break
        return tuple(results)

    def _query_tfidf_vector(self, counts: dict[str, int]) -> dict[str, float]:
        """Weight query tokens with the corpus idf of the current build."""
        vector: dict[str, float] = {}
        for token in sorted(counts):
            if token not in self._idf:
                continue
            vector[token] = counts[token] * self._idf[token]
        return vector
