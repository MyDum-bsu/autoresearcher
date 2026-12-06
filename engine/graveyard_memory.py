"""Read-only view of the OGU/ARO witness registry and its research frontier.

``lookup`` accepts exact historical names (case insensitive); it does not classify
free text. ``to_json`` exports the same records keyed by canonical ID and typed
edges between them. Loading memory neither runs a checker nor attests a claim.
"""

from __future__ import annotations

import json
import os
import tempfile
from collections.abc import Mapping, Sequence
from copy import deepcopy
from pathlib import Path
from typing import Any
from xml.etree.ElementTree import Element, SubElement, indent, tostring

from engine.live_adapters import redact_secrets

_REGISTRY = "domains/ogu_aro/graveyard_witnesses/registry.json"
_ATLAS = "research/atlas/atlas.json"
_FRONTIER = "engine/memory/v4_frontier.json"


def _load(root: Path, path: str) -> dict:
    document = json.loads((root / path).read_text(encoding="utf-8"))
    if document["schema_version"] != 1:
        raise ValueError(f"Unsupported schema in {path}")
    return document


def _check_refs(checks: list[dict]) -> list[str]:
    """Locate trusted replay specs as data; never import/execute a witness."""
    refs = []
    for check in checks:
        if "script" in check:
            refs.append(check["script"])
        else:
            refs.append(check["module"].replace(".", "/") + ".py#" + check["function"])
    return refs


def _sync_dir(path: Path) -> None:
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


class GraveyardMemory:
    """Deterministic snapshot of repo_root with optional crash-safe runtime persistence."""

    def __init__(self, repo_root: Path, *, runtime_path: Path | None = None):
        registry = _load(repo_root, _REGISTRY)["witnesses"]
        atlas = {n["id"]: n for n in _load(repo_root, _ATLAS)["nodes"]}
        frontier = _load(repo_root, _FRONTIER)
        self._nodes: dict[str, dict] = {}
        self._keys: dict[str, str] = {}
        self._runtime_path: Path | None = (
            Path(runtime_path).expanduser().resolve() if runtime_path is not None else None
        )
        self._runtime_records: dict[str, dict[str, Any]] = {}

        # Never silently drop a new control (or infer that it is a refutation).
        annotations = frontier["registry_annotations"]
        if annotations.keys() != {row["id"] for row in registry}:
            raise ValueError("Frontier annotations do not cover the witness registry exactly")
        for row in registry:
            key = row["id"]
            self._add(key, {
                "claim": row["refuted_hypothesis"],
                "status": "refuted",
                "checks": row["checks"],
                "minimal_dimensions": row["minimal_dimensions"],
                "evidence": [f"{_REGISTRY}#{key}", *_check_refs(row["checks"])],
                **annotations[key],
            })

        for key, record in frontier["additional_records"].items():
            self._add(key, record)
        for key, aliases in frontier["atlas_records"].items():
            node = atlas[key]
            self._add(key, {
                "aliases": aliases,
                "status": node["status"],
                "claim": node["statement_en"],
                "evidence": [f"{_ATLAS}#{key}", *node["oracles"], *(
                    decl["file"] + "#" + decl["decl"] for decl in node["lean_decls"]
                )],
            })

        self._edges = []
        for source, relation, target in sorted(frontier["edges"]):
            if source not in self._nodes or target not in self._nodes:
                raise ValueError(f"Dangling frontier edge: {source} -> {target}")
            self._edges.append({"source": source, "relation": relation, "target": target})

        if self._runtime_path is not None and self._runtime_path.is_file():
            self._load_runtime_records()

    def _load_runtime_records(self) -> None:
        if self._runtime_path is None:
            return
        doc = json.loads(self._runtime_path.read_text(encoding="utf-8"))
        if not isinstance(doc, dict) or doc.get("schema_version") != 1:
            raise ValueError(f"Unsupported runtime graveyard schema in {self._runtime_path.name}")
        records = doc.get("records")
        if not isinstance(records, dict):
            raise ValueError(f"Malformed runtime graveyard records in {self._runtime_path.name}")
        for key, record in sorted(records.items()):
            if not isinstance(key, str) or not key.strip() or not isinstance(record, dict):
                raise ValueError("Invalid runtime graveyard record entry")
            if record.get("status") != "refuted":
                raise ValueError(f"Runtime graveyard only stores refuted counterexamples: {key!r}")
            stored = deepcopy(record)
            self._add(key, stored)
            self._runtime_records[key] = stored

    def _persist_runtime_records(self) -> None:
        if self._runtime_path is None:
            return
        self._runtime_path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        payload = json.dumps(
            {"schema_version": 1, "records": self._runtime_records},
            sort_keys=True,
            ensure_ascii=False,
            indent=2,
        ).encode("utf-8")
        with tempfile.NamedTemporaryFile(dir=self._runtime_path.parent, delete=False) as stream:
            tmp = Path(stream.name)
            try:
                stream.write(payload)
                stream.flush()
                os.fsync(stream.fileno())
                os.replace(tmp, self._runtime_path)
                _sync_dir(self._runtime_path.parent)
            finally:
                tmp.unlink(missing_ok=True)

    def record_counterexample(
        self,
        witness_id: str,
        *,
        claim: str,
        witness: str,
        evidence: Sequence[str] = (),
        aliases: Sequence[str] = (),
        minimal_dimensions: Mapping[str, int] | None = None,
        instance: Mapping[str, Any] | None = None,
    ) -> dict[str, Any]:
        """Persist a newly falsified counterexample so it enters <refuted_priors>."""
        if not isinstance(witness_id, str) or not witness_id.strip():
            raise ValueError("witness_id must be a non-empty string")
        if not isinstance(claim, str) or not claim.strip():
            raise ValueError("claim must be a non-empty string")
        if not isinstance(witness, str) or not witness.strip():
            raise ValueError("witness must be a non-empty string")

        key = redact_secrets(witness_id.strip())
        clean_claim = redact_secrets(claim.strip())
        clean_witness = redact_secrets(witness.strip())
        clean_aliases = [redact_secrets(str(a).strip()) for a in aliases if str(a).strip()]
        clean_evidence = [redact_secrets(str(e).strip()) for e in evidence if str(e).strip()]

        record: dict[str, Any] = {
            "status": "refuted",
            "claim": clean_claim,
            "witness": clean_witness,
            "evidence": clean_evidence,
        }
        if clean_aliases:
            record["aliases"] = clean_aliases
        if minimal_dimensions is not None:
            record["minimal_dimensions"] = {str(k): int(v) for k, v in minimal_dimensions.items()}
        if instance is not None:
            record["instance"] = deepcopy(dict(instance))

        existing = self.lookup(key)
        if existing is not None:
            if (
                existing.get("status") == "refuted"
                and existing.get("claim") == clean_claim
                and existing.get("witness") == clean_witness
            ):
                return existing
            raise ValueError(f"Conflicting graveyard witness already exists for {key!r}")

        self._add(key, record)
        self._runtime_records[key] = deepcopy(record)
        self._persist_runtime_records()
        return deepcopy(self._nodes[key])

    def _add(self, key: str, record: dict) -> None:
        for name in [key, *record.get("aliases", [])]:
            normalized = name.strip().casefold()
            if normalized in self._keys:
                raise ValueError(f"Ambiguous graveyard ID or alias: {name}")
            self._keys[normalized] = key
        self._nodes[key] = {"id": key, **record}

    def lookup(self, key: str) -> dict | None:
        """Return an isolated JSON record, or None (not evidence of truth)."""
        canonical = self._keys.get(key.strip().casefold())
        return None if canonical is None else deepcopy(self._nodes[canonical])

    def match_prior(self, name_or_statement: str) -> dict | None:
        """Block registered IDs/aliases or verbatim claims (ignoring case/whitespace).

        Do not classify paraphrases or a changed set of assumptions as refutations.
        """
        named = self.lookup(name_or_statement)
        if named:
            return named
        normalized = ' '.join(name_or_statement.casefold().split())
        return next((deepcopy(node) for node in self._nodes.values()
                     if node['status'] == 'refuted' and
                     ' '.join(node['claim'].casefold().split()) == normalized), None)

    def frontier_graph(self) -> dict:
        """Nodes are keyed by ID; edges explain relations, not review verdicts."""
        return {
            "schema_version": 1,
            "nodes": deepcopy(self._nodes),
            "edges": deepcopy(self._edges),
        }

    def to_json(self) -> str:
        return json.dumps(self.frontier_graph(), sort_keys=True, ensure_ascii=False, indent=2)

    def refuted_priors(self) -> str:
        """Prompt prefix: only false parents, each with a retrievable witness ID."""
        block = Element("refuted_priors")
        for key, record in sorted(self._nodes.items()):
            if record["status"] == "refuted":
                SubElement(block, "prior", id=key).text = f'{record["claim"]} {record["witness"]}'
        indent(block, space="  ")
        return tostring(block, encoding="unicode")
