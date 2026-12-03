"""Read-only view of the OGU/ARO witness registry and its research frontier.

``lookup`` accepts exact historical names (case insensitive); it does not classify
free text. ``to_json`` exports the same records keyed by canonical ID and typed
edges between them. Loading memory neither runs a checker nor attests a claim.
"""

from __future__ import annotations

import json
from copy import deepcopy
from pathlib import Path
from xml.etree.ElementTree import Element, SubElement, indent, tostring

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


class GraveyardMemory:
    """A deterministic snapshot of repo_root, with no cache or writable DB."""

    def __init__(self, repo_root: Path):
        registry = _load(repo_root, _REGISTRY)["witnesses"]
        atlas = {n["id"]: n for n in _load(repo_root, _ATLAS)["nodes"]}
        frontier = _load(repo_root, _FRONTIER)
        self._nodes: dict[str, dict] = {}
        self._keys: dict[str, str] = {}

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
