#!/usr/bin/env python3
"""Semantic Index for the Mathematical Atlas (`research/atlas/atlas.json`).

Supports three backends:
  1. `offline_tfidf` (default): 100% offline, deterministic word + character n-gram TF-IDF
     cosine similarity index with zero external dependencies or network calls.
  2. `gemini` (explicit `--live` opt-in): direct Gemini API `batchEmbedContents` using
     `gemini-embedding-2` (3072 dimensions, up to 100 texts/call) through `GEMINI_API_KEY`.
     If no key is available, the fail-closed fallback is Vertex `gemini-embedding-2-preview`
     in `us-central1` through the google-genai SDK when explicitly allowed.
  3. `vertex` (explicit `--live` opt-in): legacy Vertex AI Embeddings API using ADC; only
     `gemini-embedding-2-preview`, `gemini-embedding-001`, and `text-embedding-005` are in
     the explicit allowlist. Legacy models are never the default.

Live modes use a hard cumulative USD budget ceiling (`--max-usd`, default $0.05) and a
persistent JSON cache keyed by `atlas_sha256 + backend + active embedding model`.

CLI:
  python3 -m research.atlas.semantic_index build [--live --model gemini-embedding-2 --max-usd 0.05]
  python3 -m research.atlas.semantic_index search --query "..." --top-k 5
  python3 -m research.atlas.semantic_index check-duplicate --title "..." --statement "..."
"""

from __future__ import annotations

import argparse
import collections
import dataclasses
import datetime as dt
import hashlib
import json
import math
import os
import pathlib
import re
import subprocess
import sys
import urllib.error
import urllib.request
from typing import Any

REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
ATLAS_JSON_DEFAULT = REPO_ROOT / "research" / "atlas" / "atlas.json"
DEFAULT_CACHE_PATH = REPO_ROOT / "tmp" / "atlas-semantic-index.json"

DEFAULT_EMBEDDING_MODEL = "gemini-embedding-2"
DEFAULT_VERTEX_EMBEDDING_MODEL = "gemini-embedding-2-preview"
GEMINI_API_MODELS: tuple[str, ...] = ("gemini-embedding-2", "gemini-embedding-001")
VERTEX_MODELS: tuple[str, ...] = (
    "gemini-embedding-2-preview",
    "gemini-embedding-001",
    "text-embedding-005",
)
EMBEDDING_MODELS: tuple[str, ...] = tuple(dict.fromkeys((*GEMINI_API_MODELS, *VERTEX_MODELS)))
EMBEDDING_DIMENSIONS: dict[str, int] = {
    "gemini-embedding-2": 3072,
    "gemini-embedding-2-preview": 3072,
    "gemini-embedding-001": 3072,
    "text-embedding-005": 768,
}
# Official API batch limits; gemini-embedding-2 supports batchEmbedContents up to 100 texts.
GEMINI_API_MAX_BATCH_SIZE: dict[str, int] = {
    "gemini-embedding-2": 100,
    "gemini-embedding-001": 1,
}
VERTEX_MAX_BATCH_SIZE: dict[str, int] = {
    "gemini-embedding-2-preview": 100,
    "gemini-embedding-001": 1,
    "text-embedding-005": 5,
}
# Conservative USD per 1,000 characters/units estimate for embedding APIs.
GEMINI_API_USD_PER_1K_CHARS: dict[str, float] = {
    "gemini-embedding-2": 0.00015,
    "gemini-embedding-001": 0.00015,
}
VERTEX_USD_PER_1K_CHARS: dict[str, float] = {
    "gemini-embedding-2-preview": 0.00015,
    "gemini-embedding-001": 0.00015,
    "text-embedding-005": 0.000025,
}

_TOKEN_RE = re.compile(r"[a-z0-9_]+")
_STOPWORDS: frozenset[str] = frozenset(
    {
        "the",
        "and",
        "for",
        "with",
        "that",
        "this",
        "from",
        "into",
        "over",
        "under",
        "are",
        "was",
        "were",
        "been",
        "has",
        "have",
        "not",
        "but",
        "can",
        "all",
        "any",
        "its",
        "their",
        "when",
        "where",
        "which",
        "whose",
        "such",
        "also",
        "only",
        "each",
        "than",
        "then",
        "both",
        "via",
    }
)


class SemanticIndexError(RuntimeError):
    """Raised on semantic index configuration, cache, or backend errors."""


class SemanticBudgetError(SemanticIndexError):
    """Raised when estimated Vertex AI embedding spend exceeds `--max-usd`."""


def _sha256_file(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _node_document_text(node: dict[str, Any]) -> str:
    """Build canonical English+structural text representation for an Atlas node."""
    parts = [
        str(node.get("id", "")),
        str(node.get("kind", "")),
        str(node.get("domain", "")),
        str(node.get("status", "")),
        str(node.get("title_en", "")),
        str(node.get("statement_en", "")),
    ]
    fscope = node.get("formalized_scope")
    if isinstance(fscope, dict):
        parts.append(str(fscope.get("proved_in_lean", "")))
        parts.append(str(fscope.get("not_proved_in_lean", "")))
    return "\n".join(p.strip() for p in parts if p and p.strip())


def _tokenize(text: str) -> list[str]:
    """Deterministic word + bigram tokenizer for mathematical English text."""
    lower = text.lower()
    raw_tokens = [t for t in _TOKEN_RE.findall(lower) if len(t) >= 2 and t not in _STOPWORDS]
    bigrams = [f"{raw_tokens[i]}_{raw_tokens[i + 1]}" for i in range(len(raw_tokens) - 1)]
    return raw_tokens + bigrams


def estimate_vertex_usd(texts: list[str], model: str) -> float:
    """Estimate exact unrounded Vertex AI Embeddings cost in USD from total character count."""
    if model not in VERTEX_USD_PER_1K_CHARS:
        raise SemanticIndexError(f"Unsupported Vertex embedding model: {model!r}")
    total_chars = sum(len(t) for t in texts)
    rate = VERTEX_USD_PER_1K_CHARS[model]
    return (total_chars / 1000.0) * rate


def estimate_gemini_api_usd(texts: list[str], model: str) -> float:
    """Estimate exact unrounded Gemini API embedding cost in USD."""
    if model not in GEMINI_API_USD_PER_1K_CHARS:
        raise SemanticIndexError(f"Unsupported Gemini API embedding model: {model!r}")
    total_chars = sum(len(t) for t in texts)
    return (total_chars / 1000.0) * GEMINI_API_USD_PER_1K_CHARS[model]


def validate_embedding_dimension(values: list[float], model: str) -> list[float]:
    """Fail closed when an embedding response has the wrong dimensionality."""
    expected = EMBEDDING_DIMENSIONS.get(model)
    if expected is not None and model in {"gemini-embedding-2", "gemini-embedding-2-preview"} and len(values) != expected:
        raise SemanticIndexError(
            f"Embedding dimension mismatch for {model}: {len(values)} != {expected}"
        )
    return values


def _get_adc_access_token() -> str:
    env_tok = os.environ.get("VERTEX_ACCESS_TOKEN", "").strip()
    if env_tok:
        return env_tok
    proc = subprocess.run(
        ["gcloud", "auth", "application-default", "print-access-token"],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0 or not proc.stdout.strip():
        raise SemanticIndexError(
            "Unable to obtain ADC access token via "
            "`gcloud auth application-default print-access-token`"
        )
    return proc.stdout.strip()


def _resolve_gcp_project(explicit_project: str | None = None) -> str:
    if explicit_project and explicit_project.strip():
        return explicit_project.strip()
    for env_key in ("GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "VERTEX_PROJECT"):
        val = os.environ.get(env_key, "").strip()
        if val:
            return val
    proc = subprocess.run(
        ["gcloud", "config", "get-value", "project"],
        capture_output=True,
        text=True,
        check=False,
    )
    proj = proc.stdout.strip()
    if proc.returncode != 0 or not proj or proj == "(unset)":
        raise SemanticIndexError(
            "Unable to resolve GCP project; pass --project or set GOOGLE_CLOUD_PROJECT"
        )
    return proj


def _call_vertex_embeddings(
    texts: list[str],
    *,
    model: str,
    project: str,
    location: str,
    max_usd: float,
    task_type: str = "RETRIEVAL_DOCUMENT",
    http_requester: Any = None,
) -> list[list[float]]:
    """Call Vertex AI predict endpoint for embeddings with strict USD budget guard."""
    if model not in VERTEX_MODELS:
        raise SemanticIndexError(f"Unsupported Vertex model {model!r}; expected {VERTEX_MODELS}")
    if (
        not isinstance(max_usd, (int, float))
        or isinstance(max_usd, bool)
        or not math.isfinite(max_usd)
        or max_usd <= 0
    ):
        raise SemanticBudgetError(f"max_usd must be finite and > 0, got {max_usd!r}")
    est_usd = estimate_vertex_usd(texts, model)
    if est_usd > max_usd:
        raise SemanticBudgetError(
            f"Estimated Vertex Embeddings cost (${est_usd:.6f}) exceeds --max-usd (${max_usd:.6f})"
        )

    url = (
        f"https://{location}-aiplatform.googleapis.com/v1/projects/{project}"
        f"/locations/{location}/publishers/google/models/{model}:predict"
    )
    vectors: list[list[float]] = []
    batch_size = VERTEX_MAX_BATCH_SIZE[model]

    if http_requester is not None:
        for i in range(0, len(texts), batch_size):
            batch = texts[i : i + batch_size]
            body = {
                "instances": [{"content": t, "task_type": task_type} for t in batch],
            }
            resp = http_requester(url, body)
            preds = resp.get("predictions", [])
            if len(preds) != len(batch):
                raise SemanticIndexError(
                    f"Vertex response prediction count mismatch: {len(preds)} != {len(batch)}"
                )
            for p in preds:
                vals = p["embeddings"]["values"]
                vectors.append(validate_embedding_dimension([float(x) for x in vals], model))
        return vectors

    token = _get_adc_access_token()
    for i in range(0, len(texts), batch_size):
        batch = texts[i : i + batch_size]
        payload = json.dumps(
            {"instances": [{"content": t, "task_type": task_type} for t in batch]}
        ).encode("utf-8")
        req = urllib.request.Request(
            url,
            data=payload,
            headers={
                "Authorization": f"Bearer {token}",
                "Content-Type": "application/json; charset=utf-8",
            },
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                data = json.loads(resp.read().decode("utf-8"))
        except urllib.error.URLError as exc:
            raise SemanticIndexError(f"Vertex AI Embeddings HTTP error: {exc}") from exc

        preds = data.get("predictions", [])
        if len(preds) != len(batch):
            raise SemanticIndexError(
                f"Vertex response prediction count mismatch: {len(preds)} != {len(batch)}"
            )
        for p in preds:
            vals = p["embeddings"]["values"]
            vectors.append(validate_embedding_dimension([float(x) for x in vals], model))
    return vectors


def _call_gemini_api_embeddings(
    texts: list[str],
    *,
    model: str,
    max_usd: float,
    task_type: str = "RETRIEVAL_DOCUMENT",
    http_requester: Any = None,
    api_key: str | None = None,
) -> list[list[float]]:
    """Call Gemini API ``batchEmbedContents`` with batches of at most 100 texts."""
    if model not in GEMINI_API_MODELS:
        raise SemanticIndexError(f"Unsupported Gemini API model {model!r}; expected {GEMINI_API_MODELS}")
    if (
        not isinstance(max_usd, (int, float))
        or isinstance(max_usd, bool)
        or not math.isfinite(max_usd)
        or max_usd <= 0
    ):
        raise SemanticBudgetError(f"max_usd must be finite and > 0, got {max_usd!r}")
    est_usd = estimate_gemini_api_usd(texts, model)
    if est_usd > max_usd:
        raise SemanticBudgetError(
            f"Estimated Gemini API Embeddings cost (${est_usd:.6f}) exceeds --max-usd (${max_usd:.6f})"
        )
    url = f"https://generativelanguage.googleapis.com/v1beta/models/{model}:batchEmbedContents"
    batch_size = GEMINI_API_MAX_BATCH_SIZE[model]
    vectors: list[list[float]] = []

    def parse_response(data: dict[str, Any], expected_count: int) -> None:
        embeddings = data.get("embeddings", [])
        if len(embeddings) != expected_count:
            raise SemanticIndexError(
                f"Gemini API embedding count mismatch: {len(embeddings)} != {expected_count}"
            )
        for item in embeddings:
            vals = item.get("values") if isinstance(item, dict) else None
            if not isinstance(vals, list):
                raise SemanticIndexError("Gemini API embedding item lacks values")
            vectors.append(validate_embedding_dimension([float(x) for x in vals], model))

    if http_requester is not None:
        for i in range(0, len(texts), batch_size):
            batch = texts[i : i + batch_size]
            body = {
                "requests": [
                    {
                        "model": f"models/{model}",
                        "content": {"parts": [{"text": text}]},
                        "taskType": task_type,
                    }
                    for text in batch
                ]
            }
            parse_response(http_requester(url, body), len(batch))
        return vectors

    key = (api_key or os.environ.get("GEMINI_API_KEY", "")).strip()
    if not key:
        raise SemanticIndexError("GEMINI_API_KEY missing; Gemini API embedding is fail-closed")
    for i in range(0, len(texts), batch_size):
        batch = texts[i : i + batch_size]
        payload = json.dumps(
            {
                "requests": [
                    {
                        "model": f"models/{model}",
                        "content": {"parts": [{"text": text}]},
                        "taskType": task_type,
                    }
                    for text in batch
                ]
            }
        ).encode("utf-8")
        req = urllib.request.Request(
            url,
            data=payload,
            headers={
                "x-goog-api-key": key,
                "Content-Type": "application/json; charset=utf-8",
            },
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                data = json.loads(resp.read().decode("utf-8"))
        except urllib.error.URLError as exc:
            raise SemanticIndexError(f"Gemini API Embeddings HTTP error: {exc}") from exc
        parse_response(data, len(batch))
    return vectors


def _extract_genai_embedding_values(response: Any, expected_count: int, model: str) -> list[list[float]]:
    """Extract embedding vectors from known google-genai response shapes."""
    embeddings = getattr(response, "embeddings", None)
    if embeddings is None and isinstance(response, dict):
        embeddings = response.get("embeddings")
    if embeddings is None:
        raise SemanticIndexError("google-genai embed response lacks embeddings")
    if len(embeddings) != expected_count:
        raise SemanticIndexError(
            f"google-genai embedding count mismatch: {len(embeddings)} != {expected_count}"
        )
    vectors: list[list[float]] = []
    for item in embeddings:
        if isinstance(item, dict):
            vals = item.get("values")
        else:
            vals = getattr(item, "values", None)
        if not isinstance(vals, list):
            raise SemanticIndexError("google-genai embedding item lacks values")
        vectors.append(validate_embedding_dimension([float(x) for x in vals], model))
    return vectors


def _call_vertex_genai_embeddings(
    texts: list[str],
    *,
    model: str,
    project: str,
    location: str = "us-central1",
    task_type: str = "RETRIEVAL_DOCUMENT",
    client: Any = None,
) -> list[list[float]]:
    """Call Vertex through google-genai; used as the gemini-embedding-2 fallback."""
    if model != DEFAULT_VERTEX_EMBEDDING_MODEL:
        raise SemanticIndexError(
            f"google-genai Vertex fallback supports only {DEFAULT_VERTEX_EMBEDDING_MODEL}, got {model!r}"
        )
    if location != "us-central1":
        raise SemanticIndexError("gemini-embedding-2-preview Vertex fallback requires us-central1")
    if client is None:
        try:
            from google import genai  # type: ignore[import-not-found]
        except ImportError as exc:
            raise SemanticIndexError(
                "google-genai SDK is required for the Vertex gemini-embedding-2-preview fallback"
            ) from exc
        client = genai.Client(vertexai=True, project=project, location=location)
    models = getattr(client, "models", None)
    if models is None or not hasattr(models, "embed_content"):
        raise SemanticIndexError("google-genai client lacks models.embed_content")
    vectors: list[list[float]] = []
    batch_size = VERTEX_MAX_BATCH_SIZE[model]
    for i in range(0, len(texts), batch_size):
        batch = texts[i : i + batch_size]
        response = models.embed_content(
            model=model,
            contents=batch,
            config={"task_type": task_type, "output_dimensionality": EMBEDDING_DIMENSIONS[model]},
        )
        vectors.extend(_extract_genai_embedding_values(response, len(batch), model))
    return vectors


def _cosine_dense(a: list[float], b: list[float]) -> float:
    if len(a) != len(b) or not a:
        return 0.0
    dot = sum(x * y for x, y in zip(a, b, strict=True))
    na = math.sqrt(sum(x * x for x in a))
    nb = math.sqrt(sum(y * y for y in b))
    if na == 0.0 or nb == 0.0:
        return 0.0
    return dot / (na * nb)


def _cosine_sparse(a: dict[str, float], b: dict[str, float]) -> float:
    if not a or not b:
        return 0.0
    if len(a) > len(b):
        a, b = b, a
    dot = sum(v * b[k] for k, v in a.items() if k in b)
    na = math.sqrt(sum(v * v for v in a.values()))
    nb = math.sqrt(sum(v * v for v in b.values()))
    if na == 0.0 or nb == 0.0:
        return 0.0
    return dot / (na * nb)


@dataclasses.dataclass(frozen=True)
class SearchMatch:
    node_id: str
    kind: str
    status: str
    domain: str
    title_en: str
    score: float

    def to_dict(self) -> dict[str, Any]:
        return dataclasses.asdict(self)


class SemanticAtlasIndex:
    """Offline-first / Vertex-capable semantic index over `research/atlas/atlas.json`."""

    def __init__(
        self,
        *,
        atlas_path: pathlib.Path = ATLAS_JSON_DEFAULT,
        backend: str = "offline_tfidf",
        model: str = DEFAULT_EMBEDDING_MODEL,
        cache_path: pathlib.Path | None = None,
        project: str | None = None,
        location: str = "us-central1",
        max_usd: float = 0.05,
        http_requester: Any = None,
        gemini_requester: Any = None,
        api_key: str | None = None,
        vertex_genai_client: Any = None,
        allow_vertex_fallback: bool = True,
    ) -> None:
        if backend not in {"offline_tfidf", "vertex", "gemini"}:
            raise SemanticIndexError(f"Unsupported backend {backend!r}")
        if backend == "vertex" and model not in VERTEX_MODELS:
            raise SemanticIndexError(f"Unsupported Vertex model {model!r}")
        if backend == "gemini" and model not in GEMINI_API_MODELS:
            raise SemanticIndexError(f"Unsupported Gemini API model {model!r}")
        self.atlas_path = atlas_path.resolve()
        if not self.atlas_path.is_file():
            raise SemanticIndexError(f"Atlas JSON not found: {self.atlas_path}")
        self.backend = backend
        self.requested_model = model
        self.model = model if backend in {"vertex", "gemini"} else "tfidf-word-bigram-v1"
        self.cache_path = cache_path.resolve() if cache_path else None
        self.project = project
        self.location = location
        if (
            not isinstance(max_usd, (int, float))
            or isinstance(max_usd, bool)
            or not math.isfinite(max_usd)
            or max_usd <= 0
        ):
            raise SemanticBudgetError(f"max_usd must be finite and > 0, got {max_usd!r}")
        self.max_usd = float(max_usd)
        self.http_requester = http_requester
        self.gemini_requester = gemini_requester
        self._api_key = api_key
        self.vertex_genai_client = vertex_genai_client
        self.allow_vertex_fallback = bool(allow_vertex_fallback)
        self.embedding_api = "offline_tfidf" if backend == "offline_tfidf" else "unresolved"
        if backend == "vertex":
            self.embedding_api = "vertex_predict"
        elif backend == "gemini":
            direct = bool(
                gemini_requester is not None
                or http_requester is not None
                or (api_key or os.environ.get("GEMINI_API_KEY", "")).strip()
            )
            if direct:
                self.embedding_api = "gemini_api"
            elif allow_vertex_fallback:
                self.embedding_api = "vertex_genai_fallback"
                self.model = (
                    DEFAULT_VERTEX_EMBEDDING_MODEL
                    if model == DEFAULT_EMBEDDING_MODEL
                    else model
                )
            else:
                raise SemanticIndexError(
                    "GEMINI_API_KEY missing and Vertex fallback disabled; live embedding is fail-closed"
                )

        self.atlas_sha256 = _sha256_file(self.atlas_path)
        self.nodes: list[dict[str, Any]] = []
        self.idf: dict[str, float] = {}
        self.sparse_vectors: dict[str, dict[str, float]] = {}
        self.dense_vectors: dict[str, list[float]] = {}
        self.cache_hit: bool = False
        self.estimated_usd: float = 0.0
        self.spent_chars: int = 0
        self.spent_usd: float = 0.0
        self._load_or_build()

    def _direct_gemini_available(self) -> bool:
        return bool(
            self.gemini_requester is not None
            or self.http_requester is not None
            or (self._api_key or os.environ.get("GEMINI_API_KEY", "")).strip()
        )

    def _live_embedding_plan(self) -> tuple[str, str, float]:
        """Return (api_kind, active_model, usd_per_1k_chars) for one live call."""
        if self.backend == "vertex":
            return "vertex_predict", self.requested_model, VERTEX_USD_PER_1K_CHARS[self.requested_model]
        if self.backend != "gemini":
            raise SemanticIndexError(f"Backend {self.backend!r} does not use live embeddings")
        if self._direct_gemini_available():
            return "gemini_api", self.requested_model, GEMINI_API_USD_PER_1K_CHARS[self.requested_model]
        if not self.allow_vertex_fallback:
            raise SemanticIndexError(
                "GEMINI_API_KEY missing and Vertex fallback disabled; live embedding is fail-closed"
            )
        fallback_model = (
            DEFAULT_VERTEX_EMBEDDING_MODEL
            if self.requested_model == DEFAULT_EMBEDDING_MODEL
            else self.requested_model
        )
        if fallback_model not in VERTEX_MODELS:
            raise SemanticIndexError(f"No Vertex fallback model for {self.requested_model!r}")
        return "vertex_genai_fallback", fallback_model, VERTEX_USD_PER_1K_CHARS[fallback_model]

    def _embed_texts_live(self, texts: list[str], *, task_type: str) -> list[list[float]]:
        api_kind, active_model, rate = self._live_embedding_plan()
        self.model = active_model
        self.embedding_api = api_kind
        chars = sum(len(t) for t in texts)
        projected_total = ((self.spent_chars + chars) / 1000.0) * rate
        if projected_total > self.max_usd:
            raise SemanticBudgetError(
                f"Cumulative embedding cost (${projected_total:.8f}) exceeds --max-usd (${self.max_usd:.8f})"
            )
        remaining = self.max_usd - (self.spent_chars / 1000.0) * rate
        # Charge characters BEFORE the outbound request so malformed/failed responses
        # still count against cumulative budget and cannot bypass --max-usd on retry.
        self.spent_chars += chars
        self.spent_usd = (self.spent_chars / 1000.0) * rate
        if api_kind == "gemini_api":
            return _call_gemini_api_embeddings(
                texts,
                model=active_model,
                max_usd=remaining,
                task_type=task_type,
                http_requester=self.gemini_requester or self.http_requester,
                api_key=self._api_key,
            )
        proj = (
            self.project
            if (self.http_requester is not None or self.vertex_genai_client is not None) and self.project
            else _resolve_gcp_project(self.project)
        )
        if api_kind == "vertex_genai_fallback":
            return _call_vertex_genai_embeddings(
                texts,
                model=active_model,
                project=proj,
                location=self.location,
                task_type=task_type,
                client=self.vertex_genai_client,
            )
        return _call_vertex_embeddings(
            texts,
            model=active_model,
            project=proj,
            location=self.location,
            max_usd=remaining,
            task_type=task_type,
            http_requester=self.http_requester,
        )

    def _load_or_build(self) -> None:
        raw_atlas = json.loads(self.atlas_path.read_text(encoding="utf-8"))
        nodes = raw_atlas.get("nodes", [])
        if not isinstance(nodes, list) or not nodes:
            raise SemanticIndexError("Atlas JSON contains no nodes")
        self.nodes = nodes

        if self.cache_path and self.cache_path.is_file():
            try:
                cached = json.loads(self.cache_path.read_text(encoding="utf-8"))
                if (
                    cached.get("schema_version") == 1
                    and cached.get("atlas_sha256") == self.atlas_sha256
                    and cached.get("backend") == self.backend
                    and cached.get("model") == self.model
                ):
                    if self.backend == "offline_tfidf":
                        self.idf = {str(k): float(v) for k, v in cached["idf"].items()}
                        self.sparse_vectors = {
                            str(nid): {str(k): float(v) for k, v in vec.items()}
                            for nid, vec in cached["sparse_vectors"].items()
                        }
                    else:
                        self.dense_vectors = {
                            str(nid): [float(x) for x in vec]
                            for nid, vec in cached["dense_vectors"].items()
                        }
                    self.cache_hit = True
                    self.estimated_usd = 0.0
                    return
            except (OSError, KeyError, ValueError, TypeError):
                # Corrupt/incompatible cache: rebuild cleanly
                pass

        docs = [_node_document_text(n) for n in self.nodes]
        if self.backend == "offline_tfidf":
            self._build_tfidf(docs)
        else:
            _api_kind, _active_model, rate = self._live_embedding_plan()
            doc_chars = sum(len(d) for d in docs)
            self.estimated_usd = round((doc_chars / 1000.0) * rate, 6)
            vecs = self._embed_texts_live(docs, task_type="RETRIEVAL_DOCUMENT")
            self.dense_vectors = {str(n["id"]): v for n, v in zip(self.nodes, vecs, strict=True)}

        if self.cache_path:
            self._save_cache()

    def _build_tfidf(self, docs: list[str]) -> None:
        n_docs = len(docs)
        tokenized = [_tokenize(d) for d in docs]
        df: collections.Counter[str] = collections.Counter()
        for toks in tokenized:
            for tok in set(toks):
                df[tok] += 1
        self.idf = {tok: math.log((1.0 + n_docs) / (1.0 + freq)) + 1.0 for tok, freq in df.items()}
        self.sparse_vectors = {}
        for node, toks in zip(self.nodes, tokenized, strict=True):
            self.sparse_vectors[str(node["id"])] = self._tfidf_vector(toks)

    def _tfidf_vector(self, tokens: list[str]) -> dict[str, float]:
        if not tokens:
            return {}
        tf = collections.Counter(tokens)
        total = float(len(tokens))
        vec: dict[str, float] = {}
        for tok, cnt in tf.items():
            idf_val = self.idf.get(tok, 1.0)
            vec[tok] = (cnt / total) * idf_val
        return vec

    def _save_cache(self) -> None:
        if not self.cache_path:
            return
        self.cache_path.parent.mkdir(parents=True, exist_ok=True)
        payload: dict[str, Any] = {
            "schema_version": 1,
            "atlas_sha256": self.atlas_sha256,
            "backend": self.backend,
            "model": self.model,
            "node_count": len(self.nodes),
            "built_at_utc": dt.datetime.now(dt.UTC).isoformat(timespec="seconds"),
        }
        if self.backend == "offline_tfidf":
            payload["idf"] = self.idf
            payload["sparse_vectors"] = self.sparse_vectors
        else:
            payload["dense_vectors"] = self.dense_vectors
        self.cache_path.write_text(
            json.dumps(payload, sort_keys=True, ensure_ascii=False), encoding="utf-8"
        )

    def metadata(self) -> dict[str, Any]:
        return {
            "atlas_sha256": self.atlas_sha256,
            "backend": self.backend,
            "model": self.model,
            "requested_model": self.requested_model,
            "embedding_api": self.embedding_api,
            "node_count": len(self.nodes),
            "cache_hit": self.cache_hit,
            "estimated_usd": self.estimated_usd,
        }

    def search(
        self,
        query: str,
        *,
        top_k: int = 5,
        kind: str | None = None,
        status: str | None = None,
    ) -> list[SearchMatch]:
        """Return top-k Atlas nodes ranked by cosine similarity to `query`."""
        if not query or not query.strip():
            raise SemanticIndexError("Search query must be non-empty")
        if top_k <= 0:
            raise SemanticIndexError(f"top_k must be > 0, got {top_k}")

        if self.backend == "offline_tfidf":
            q_vec_sparse = self._tfidf_vector(_tokenize(query))
            q_vec_dense: list[float] | None = None
        else:
            q_vec_dense = self._embed_texts_live([query], task_type="RETRIEVAL_QUERY")[0]
            q_vec_sparse = {}

        matches: list[SearchMatch] = []
        for node in self.nodes:
            if kind and node.get("kind") != kind:
                continue
            if status and node.get("status") != status:
                continue
            nid = str(node["id"])
            if self.backend == "offline_tfidf":
                score = _cosine_sparse(q_vec_sparse, self.sparse_vectors.get(nid, {}))
            else:
                if q_vec_dense is None:
                    raise SemanticIndexError("Dense query vector missing for vertex backend")
                score = _cosine_dense(q_vec_dense, self.dense_vectors.get(nid, []))
            matches.append(
                SearchMatch(
                    node_id=nid,
                    kind=str(node.get("kind", "")),
                    status=str(node.get("status", "")),
                    domain=str(node.get("domain", "")),
                    title_en=str(node.get("title_en", "")),
                    score=round(float(score), 4),
                )
            )

        matches.sort(key=lambda m: (-m.score, m.node_id))
        return matches[:top_k]

    def check_duplicate(
        self,
        title: str,
        statement: str,
        *,
        threshold: float = 0.78,
        top_k: int = 5,
        status_filter: str | None = None,
    ) -> dict[str, Any]:
        """Classify whether a candidate hypothesis duplicates an existing Atlas node."""
        combined = f"{title.strip()}\n{statement.strip()}".strip()
        matches = self.search(combined, top_k=top_k, status=status_filter)
        top_score = matches[0].score if matches else 0.0
        if top_score >= threshold:
            risk = "HIGH_DUPLICATE_RISK"
            is_dup = True
        elif top_score >= max(0.45, threshold - 0.23):
            risk = "MODERATE_OVERLAP"
            is_dup = False
        else:
            risk = "NOVEL_CANDIDATE"
            is_dup = False
        return {
            "is_duplicate": is_dup,
            "duplicate_risk": risk,
            "threshold": threshold,
            "top_score": top_score,
            "top_match": matches[0].to_dict() if matches else None,
            "matches": [m.to_dict() for m in matches],
            "backend": self.backend,
            "model": self.model,
            "atlas_sha256": self.atlas_sha256,
        }


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(
        prog="python3 -m research.atlas.semantic_index",
        description=(
            "Semantic index over research/atlas/atlas.json "
            "(offline TF-IDF default; --live for Gemini/Vertex embeddings)."
        ),
    )
    p.add_argument("--atlas", default=str(ATLAS_JSON_DEFAULT), help="Path to atlas.json.")
    p.add_argument("--cache", default=str(DEFAULT_CACHE_PATH), help="Path to index cache JSON.")
    p.add_argument(
        "--live",
        action="store_true",
        default=False,
        help="Use live Gemini/Vertex embeddings (default: offline TF-IDF).",
    )
    p.add_argument(
        "--model",
        choices=EMBEDDING_MODELS,
        default=DEFAULT_EMBEDDING_MODEL,
        help=(
            "Live embedding model. gemini-embedding-2 is the default; "
            "gemini-embedding-001/text-embedding-005 are legacy explicit opt-ins."
        ),
    )
    p.add_argument(
        "--backend",
        choices=("auto", "gemini", "vertex"),
        default="auto",
        help="Live embedding API backend (default: infer from model).",
    )
    p.add_argument("--project", default=None, help="GCP project ID (default: gcloud config).")
    p.add_argument("--location", default="us-central1", help="Vertex AI region.")
    p.add_argument("--max-usd", type=float, default=0.05, help="Hard USD budget cap for --live.")

    sub = p.add_subparsers(dest="command", required=True)
    sub.add_parser("build", help="Build or load cached Atlas semantic index.")

    p_search = sub.add_parser("search", help="Search similar Atlas nodes.")
    p_search.add_argument("--query", required=True, help="Search query text.")
    p_search.add_argument("--top-k", type=int, default=5, help="Number of results.")
    p_search.add_argument("--kind", default=None, help="Filter by node kind.")
    p_search.add_argument("--status", default=None, help="Filter by node status.")

    p_dup = sub.add_parser(
        "check-duplicate", help="Check candidate hypothesis for Atlas duplication."
    )
    p_dup.add_argument("--title", required=True, help="Candidate title.")
    p_dup.add_argument("--statement", required=True, help="Candidate mathematical statement.")
    p_dup.add_argument("--threshold", type=float, default=0.78, help="Duplicate cosine threshold.")
    p_dup.add_argument("--top-k", type=int, default=5, help="Number of similar nodes to return.")
    return p


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    try:
        if args.live:
            if args.backend != "auto":
                live_backend = args.backend
            else:
                live_backend = "vertex" if args.model in VERTEX_MODELS and args.model not in GEMINI_API_MODELS else "gemini"
        else:
            live_backend = "offline_tfidf"
        idx = SemanticAtlasIndex(
            atlas_path=pathlib.Path(args.atlas),
            backend=live_backend,
            model=args.model,
            cache_path=pathlib.Path(args.cache) if args.cache else None,
            project=args.project,
            location=args.location,
            max_usd=args.max_usd,
        )
        if args.command == "build":
            out: dict[str, Any] = {"status": "ok", **idx.metadata()}
        elif args.command == "search":
            matches = idx.search(args.query, top_k=args.top_k, kind=args.kind, status=args.status)
            out = {
                "status": "ok",
                **idx.metadata(),
                "query": args.query,
                "results": [m.to_dict() for m in matches],
            }
        else:
            out = idx.check_duplicate(
                args.title,
                args.statement,
                threshold=args.threshold,
                top_k=args.top_k,
            )
    except (SemanticIndexError, OSError, ValueError) as exc:
        print(f"SEMANTIC INDEX ERROR: {exc}", file=sys.stderr)
        return 2

    print(json.dumps(out, indent=2, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
