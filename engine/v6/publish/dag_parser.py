"""Parse Lean 4 Challenge & Solution modules into a verified Lemma Dependency DAG."""

from __future__ import annotations

import os
import pathlib
import re
from dataclasses import dataclass
from typing import Any

from engine.v6.lean_lsp import strip_comments_preserve_offsets
from engine.v6.path_guard import reject_symlink_chain

DECL_RE = re.compile(
    r"(?m)^(?:(?:private|protected|noncomputable)\s+)*"
    r"(theorem|lemma|def|abbrev|structure|inductive)\s+([A-Za-z_][A-Za-z0-9_.']*)"
)
SCOPE_RE = re.compile(r"(?m)^\s*(namespace|section|end)(?:\s+([A-Za-z_][A-Za-z0-9_.']*))?\s*$")
DOC_RE = re.compile(r"/--\s*((?:(?!-/).)*?)\s*-/\s*\Z", re.S)


@dataclass
class LemmaNode:
    id: str
    short_name: str
    qual_name: str
    kind: str
    file: str
    line_start: int
    line_end: int
    docstring: str
    signature: str
    source: str
    is_challenge: bool
    is_target: bool
    deps: list[str]
    dependents: list[str]
    layer: int = 0

    def to_dict(self) -> dict[str, Any]:
        return {
            "id": self.id,
            "short_name": self.short_name,
            "qual_name": self.qual_name,
            "kind": self.kind,
            "file": self.file,
            "line_start": self.line_start,
            "line_end": self.line_end,
            "docstring": self.docstring,
            "signature": self.signature,
            "source": self.source,
            "is_challenge": self.is_challenge,
            "is_target": self.is_target,
            "deps": self.deps,
            "dependents": self.dependents,
            "layer": self.layer,
        }


def _namespace_at_offsets(masked: str, offsets: list[int]) -> list[str]:
    """Compute active Lean namespace prefix at each character offset."""
    events = [(m.start(), m.group(1), m.group(2) or "") for m in SCOPE_RE.finditer(masked)]
    stack: list[tuple[str, list[str]]] = []
    ev_idx = 0
    prefixes: list[str] = []
    for off in offsets:
        while ev_idx < len(events) and events[ev_idx][0] < off:
            _, kw, name = events[ev_idx]
            ev_idx += 1
            if kw == "namespace" and name:
                stack.append(("namespace", name.split(".")))
            elif kw == "section":
                stack.append(("section", name.split(".") if name else []))
            elif kw == "end":
                if not stack:
                    continue
                if not name:
                    stack.pop()
                else:
                    end_parts = name.split(".")
                    for j in range(len(stack) - 1, -1, -1):
                        if stack[j][1] == end_parts:
                            del stack[j]
                            break
        ns_parts: list[str] = []
        for kind, parts in stack:
            if kind == "namespace":
                ns_parts.extend(parts)
        prefixes.append(".".join(ns_parts))
    return prefixes


def _collect_lean_files(challenge: pathlib.Path, solution: pathlib.Path) -> list[tuple[str, pathlib.Path, bool]]:
    reject_symlink_chain(challenge, "Challenge.lean")
    reject_symlink_chain(solution, "Solution")
    if challenge.is_symlink():
        raise ValueError(f"symlink forbidden at Challenge.lean: {challenge}")
    if solution.is_symlink():
        raise ValueError(f"symlink forbidden at Solution: {solution}")
    files: list[tuple[str, pathlib.Path, bool]] = []
    if not challenge.is_file():
        raise FileNotFoundError(f"Challenge.lean not found: {challenge}")
    files.append(("Challenge.lean", challenge, True))
    if solution.is_file():
        if solution.resolve() != challenge.resolve():
            files.append((solution.name, solution, False))
    elif solution.is_dir():
        sol_root = solution.resolve()
        lean_paths: list[pathlib.Path] = []
        for dirpath, dirnames, filenames in os.walk(solution, followlinks=False):
            dp = pathlib.Path(dirpath)
            if dp.is_symlink():
                raise ValueError(f"symlink directory forbidden inside Solution: {dp}")
            # Skip hidden directories while still rejecting symlinked entries.
            for dname in list(dirnames):
                child_dir = dp / dname
                if child_dir.is_symlink():
                    raise ValueError(f"symlink forbidden inside Solution: {child_dir}")
                if dname.startswith("."):
                    dirnames.remove(dname)
            for fname in filenames:
                child = dp / fname
                if child.is_symlink():
                    raise ValueError(f"symlink forbidden inside Solution: {child}")
                if not fname.endswith(".lean"):
                    continue
                if not child.is_file():
                    raise ValueError(f"non-regular Lean file forbidden inside Solution: {child}")
                if not child.resolve().is_relative_to(sol_root):
                    raise ValueError(f"path escape outside Solution root: {child}")
                lean_paths.append(child)
        for p in sorted(lean_paths):
            rel = "Solution/" + p.relative_to(solution).as_posix()
            files.append((rel, p, False))
    else:
        raise FileNotFoundError(f"Solution path not found: {solution}")
    return files


def _allocate_node_id(
    *,
    raw_name: str,
    qual_name: str,
    file_label: str,
    line_start: int,
    seen_ids: set[str],
) -> str:
    """Allocate a deterministic, globally unique DAG node identifier."""
    candidates: list[str] = [raw_name]
    if qual_name and qual_name != raw_name:
        candidates.append(qual_name)
    stem = pathlib.Path(file_label).stem
    if stem:
        candidates.append(f"{stem}.{raw_name}")
    candidates.append(f"{file_label}:{qual_name or raw_name}")
    candidates.append(f"{file_label}:L{line_start}:{qual_name or raw_name}")
    for cand in candidates:
        if cand and cand not in seen_ids:
            seen_ids.add(cand)
            return cand
    base = f"{file_label}:L{line_start}:{qual_name or raw_name}"
    idx = 2
    while f"{base}#{idx}" in seen_ids:
        idx += 1
    nid = f"{base}#{idx}"
    seen_ids.add(nid)
    return nid


def parse_lemma_dag(
    challenge_path: pathlib.Path,
    solution_path: pathlib.Path,
    target_decl: str = "",
    *,
    resolved_proof_decl: str = "",
    resolved_goal_decl: str = "",
) -> dict[str, Any]:
    """Extract declarations and inter-lemma reference edges from real Lean 4 source files.

    Fail-closed (P0-4): never guesses a fallback target theorem; raises
    `ValueError("target_decl_not_found_in_solution: ...")` when `target_decl` does not
    match a real theorem/lemma declaration in Solution.
    """
    target_decl = target_decl.strip()
    resolved_proof_decl = resolved_proof_decl.strip()
    resolved_goal_decl = resolved_goal_decl.strip()
    if not target_decl:
        raise ValueError("target_decl_not_found_in_solution: target_decl is empty")

    files = _collect_lean_files(challenge_path, solution_path)
    nodes: list[LemmaNode] = []
    seen_ids: set[str] = set()

    for label, fpath, is_chal in files:
        raw = fpath.read_text(encoding="utf-8")
        masked = strip_comments_preserve_offsets(raw)
        matches = list(DECL_RE.finditer(masked))
        ns_prefixes = _namespace_at_offsets(masked, [m.start() for m in matches])
        for idx, m in enumerate(matches):
            kind = m.group(1)
            raw_name = m.group(2)
            short = raw_name.split(".")[-1]
            ns = ns_prefixes[idx]
            qual_name = f"{ns}.{raw_name}" if ns else raw_name
            start_off = m.start()
            end_off = matches[idx + 1].start() if idx + 1 < len(matches) else len(raw)
            # Trim trailing `end Namespace` or trailing blank lines from chunk.
            chunk = raw[start_off:end_off].rstrip()
            chunk_lines = chunk.splitlines()
            while chunk_lines and re.match(r"^\s*end(?:\s+\S+)?\s*$", chunk_lines[-1]):
                chunk_lines.pop()
            while chunk_lines and chunk_lines[-1].strip() == "":
                chunk_lines.pop()
            source_snippet = "\n".join(chunk_lines)
            line_start = raw.count("\n", 0, start_off) + 1
            line_end = line_start + max(0, len(chunk_lines) - 1)

            # Extract preceding docstring if any.
            prefix = raw[max(0, start_off - 600) : start_off]
            dm = DOC_RE.search(prefix)
            docstring = " ".join(dm.group(1).split()) if dm else ""

            # Signature is lines up to `:=`.
            sig_part = source_snippet.split(":=", 1)[0].strip()
            signature = " ".join(sig_part.split())

            nid = _allocate_node_id(
                raw_name=raw_name,
                qual_name=qual_name,
                file_label=label,
                line_start=line_start,
                seen_ids=seen_ids,
            )

            nodes.append(
                LemmaNode(
                    id=nid,
                    short_name=short,
                    qual_name=qual_name,
                    kind=kind,
                    file=label,
                    line_start=line_start,
                    line_end=line_end,
                    docstring=docstring,
                    signature=signature,
                    source=source_snippet,
                    is_challenge=is_chal,
                    is_target=False,
                    deps=[],
                    dependents=[],
                )
            )

    # P0-4 fail-closed: ALWAYS resolve target_decl in Solution independently (never bypass via resolved_proof_decl),
    # and when resolved_proof_decl is also given require both to resolve to the EXACT SAME parsed declaration!
    def _matches_target(node: LemmaNode) -> bool:
        if node.is_challenge or node.kind not in ("theorem", "lemma"):
            return False
        if "." in target_decl:
            return node.qual_name == target_decl
        return node.short_name == target_decl and (
            node.qual_name == target_decl or node.qual_name.startswith("Solution.")
        )

    target_matches = [n for n in nodes if _matches_target(n)]
    if len(target_matches) == 0:
        raise ValueError(
            f"target_decl_not_found_in_solution: requested target_decl={target_decl!r} "
            f"(resolved_proof_decl={resolved_proof_decl!r}) not found in Solution"
        )
    if len(target_matches) > 1:
        raise ValueError(
            f"target_decl_ambiguous_in_solution: requested target_decl={target_decl!r} "
            f"matched {[n.qual_name for n in target_matches]}"
        )

    target_node = target_matches[0]
    if resolved_proof_decl:
        resolved_matches = [
            n
            for n in nodes
            if not n.is_challenge and n.kind in ("theorem", "lemma") and n.qual_name == resolved_proof_decl
        ]
        if len(resolved_matches) != 1:
            raise ValueError(
                f"resolved_proof_decl_not_found_in_solution: resolved_proof_decl={resolved_proof_decl!r} "
                f"matched {[n.qual_name for n in resolved_matches]}"
            )
        proof_node = resolved_matches[0]
        if target_node is not proof_node:
            raise ValueError(
                f"target_decl_mismatch: target_decl={target_decl!r} resolved to {target_node.qual_name!r}, "
                f"!= resolved_proof_decl={resolved_proof_decl!r}"
            )
    target_node.is_target = True

    if resolved_goal_decl:
        goal_matches = [n for n in nodes if n.is_challenge and n.qual_name == resolved_goal_decl]
        if len(goal_matches) != 1:
            raise ValueError(
                f"resolved_goal_decl_not_found_in_challenge: resolved_goal_decl={resolved_goal_decl!r} "
                f"matched {[n.qual_name for n in goal_matches]}"
            )

    # Build directed dependency edges (u -> v means v references u in its source body).
    by_id = {n.id: n for n in nodes}
    edges: list[dict[str, str]] = []
    for v in nodes:
        body_clean = strip_comments_preserve_offsets(v.source)
        # Skip the declaration header name itself.
        body_after_name = body_clean.split(v.short_name, 1)[-1]
        for u in nodes:
            if u is v:
                continue
            # Challenge specification node links into target theorem only under strict explicit/exact binding.
            if u.is_challenge and v.is_target and (
                (resolved_goal_decl and u.qual_name == resolved_goal_decl)
                or (
                    not resolved_goal_decl
                    and (u.qual_name == target_decl or u.qual_name == f"Challenge.{target_decl}")
                )
            ):
                if u.id not in v.deps:
                    v.deps.append(u.id)
                    u.dependents.append(v.id)
                    edges.append({"from": u.id, "to": v.id, "relation": "spec_lock"})
                continue
            if re.search(rf"(?<![A-Za-z0-9_']){re.escape(u.short_name)}(?![A-Za-z0-9_'])", body_after_name):
                if u.id not in v.deps:
                    v.deps.append(u.id)
                    u.dependents.append(v.id)
                    edges.append({"from": u.id, "to": v.id, "relation": "uses"})

    # Assign topological layers (longest path from roots) for clean left-to-right / top-to-bottom DAG layout.
    memo: dict[str, int] = {}

    def depth(nid: str, visiting: set[str]) -> int:
        if nid in memo:
            return memo[nid]
        if nid in visiting:
            return 0
        visiting.add(nid)
        node = by_id[nid]
        if not node.deps:
            d = 0
        else:
            d = 1 + max(depth(p, visiting) for p in node.deps if p in by_id)
        visiting.remove(nid)
        memo[nid] = d
        return d

    for n in nodes:
        n.layer = depth(n.id, set())

    # Push target theorem cleanly to the rightmost/final layer if tied.
    max_layer = max((n.layer for n in nodes), default=0)
    for n in nodes:
        if n.is_target and max_layer > 0 and n.layer < max_layer:
            n.layer = max_layer

    return {
        "nodes": [n.to_dict() for n in nodes],
        "edges": edges,
        "file_count": len(files),
        "node_count": len(nodes),
        "edge_count": len(edges),
    }
