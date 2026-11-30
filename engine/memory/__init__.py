"""Three-layer scientific memory of the Autoresearcher v3 engine.

Layer 1 — :mod:`engine.memory.semantic_index`: deterministic offline
TF-IDF/cosine knowledge atlas + graveyard + literature search.

Layer 2 — :mod:`engine.memory.graveyard`: executable trap bank; a conservative
zero-token pre-screen encoding known refuted obstruction signatures.

Layer 3 — :mod:`engine.memory.proof_library`: reusable proof & method library
parsed from the Lean proof inventory.
"""

from engine.memory.graveyard import GraveyardBank, ScreeningVerdict, WitnessHit
from engine.memory.proof_library import GADGET_PATTERNS, ProofDecl, ProofLibrary
from engine.memory.semantic_index import EmbeddingBackend, SearchResult, SemanticIndex

__all__ = [
    "EmbeddingBackend",
    "GADGET_PATTERNS",
    "GraveyardBank",
    "ProofDecl",
    "ProofLibrary",
    "ScreeningVerdict",
    "SearchResult",
    "SemanticIndex",
    "WitnessHit",
]
