"""Layer 3 reusable proof & method library: parsed index of the Lean inventory.

Parses ``verification/lean/AroProofs/Inventory.lean`` (repo-relative), whose
structure is a sequence of ``-- <track header>`` comment lines each followed
by a group of ``#print axioms <Dotted.Name>`` declaration lines. Every
declaration is assigned to the canonical track key of its preceding header and
tagged with deterministic "gadget" keywords (proof-method archetypes) so the
engine can retrieve reusable proof methods by track, gadget or free text.

This module is fully offline and deterministic: no network, no subprocess,
stdlib only.
"""

from __future__ import annotations

import dataclasses
import pathlib
import re

# Path layout: <repo>/engine/memory/proof_library.py — parents[2] is the repo root.
_DEFAULT_REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
_INVENTORY_RELATIVE = pathlib.Path("verification/lean/AroProofs/Inventory.lean")

#: Canonical gadget names exported for engine-wide reuse.
GADGET_PATTERNS: tuple[str, ...] = (
    "support_functions",
    "extreme_point_selectors",
    "barycentric_syzygies",
    "sion_quantifier_gaps",
    "kuhn_diagonal_hinge",
)

# Ordered (regex, canonical track key) table. Longest / most-specific tokens
# MUST come first: composite headers such as ``O1/O2/O5`` also contain the
# single tokens ``O1`` and ``F3``-adjacent text, so ordering is load-bearing.
_TRACK_RULES: tuple[tuple[re.Pattern[str], str], ...] = tuple(
    (re.compile(pattern), key)
    for pattern, key in (
        (r"O1/O2/O5", "O1/O2/O5"),
        (r"O4/O7", "O4/O7"),
        (r"O2/O5", "O2/O5-Lifting"),  # Autonomous Cycle 04 lifting header.
        (r"^Scalar durable inventory:", "P6"),
        (r"^One-closure F4:", "F4-Envelope"),
        (r"F1/F2", "F1/F2"),
        (r"P1-P3|Aroform", "P1-P3"),
        (r"\bF3\b", "F3"),
        (r"\bF4\b", "F4"),
        (r"\bG2\b", "G2"),
        (r"\bO8\b", "O8"),
        (r"\bO4\b", "O4"),
        (r"\bG1\b", "G1"),
        (r"\bO1\b", "O1"),
    )
)

_PRINT_AXIOMS_RE = re.compile(r"^#print\s+axioms\s+([A-Za-z0-9_.']+)\s*$")
_COMMENT_RE = re.compile(r"^--\s?(.*)$")
_IMPORT_RE = re.compile(r"^import\s+\S")

_MIN_DECL_COUNT = 86


@dataclasses.dataclass(frozen=True)
class ProofDecl:
    """One Lean declaration of the proof inventory with its track metadata."""

    name: str
    track: str
    header: str
    gadgets: tuple[str, ...]


def _track_for_header(header: str) -> str:
    """Map a comment header line to its canonical track key."""
    for pattern, key in _TRACK_RULES:
        if pattern.search(header):
            return key
    raise ValueError("unknown_inventory_track_header")


def _gadgets_for(name: str, header: str, track: str) -> tuple[str, ...]:
    """Deterministic keyword gadget tagging over lowercase name + header."""
    text = f"{name} {header}".lower()
    gadgets: list[str] = []
    if "support" in text or "tightening" in text or "robust_row" in text:
        gadgets.append("support_functions")
    if (
        "vertex" in text
        or "extreme" in text
        or "borel" in text
        or "zonotopevertices" in text
    ):
        gadgets.append("extreme_point_selectors")
    if "syzygy" in text or "barycentric" in text:
        gadgets.append("barycentric_syzygies")
    if (
        "quantifier" in text
        or "maximin" in text
        or "zero_gap" in text
        or track == "O8"
    ):
        gadgets.append("sion_quantifier_gaps")
    if "diagonal" in text or "hinge" in text:
        gadgets.append("kuhn_diagonal_hinge")
    return tuple(gadgets)


def parse_inventory(text: str) -> list[ProofDecl]:
    """Parse Inventory.lean text into an ordered list of ProofDecl.

    Raises ValueError("unknown_inventory_track_header") when a group header
    matches no track rule, and ValueError when a declaration appears without
    a preceding track header.
    """
    decls: list[ProofDecl] = []
    current_header: str | None = None
    current_track: str | None = None
    in_header = False
    for raw_line in text.splitlines():
        line = raw_line.strip()
        if not line or _IMPORT_RE.match(line):
            in_header = False
            continue
        comment = _COMMENT_RE.match(line)
        if comment:
            # A track heading may occupy multiple consecutive comment lines.
            # Only the first line names the track; retain the rest for search.
            if in_header:
                current_header = f"{current_header} {comment.group(1).strip()}"
            else:
                current_header = comment.group(1).strip()
                current_track = _track_for_header(current_header)
            in_header = True
            continue
        in_header = False
        printed = _PRINT_AXIOMS_RE.match(line)
        if printed:
            if current_header is None or current_track is None:
                raise ValueError(
                    "inventory_declaration_without_track_header"
                )
            name = printed.group(1)
            decls.append(
                ProofDecl(
                    name=name,
                    track=current_track,
                    header=current_header,
                    gadgets=_gadgets_for(name, current_header, current_track),
                )
            )
            continue
        # Any other line is ignored: the inventory is a controlled artifact.
    return decls


class ProofLibrary:
    """Reusable proof & method library over the Lean proof inventory."""

    def __init__(self, repo_root: object = None) -> None:
        root = pathlib.Path(repo_root) if repo_root is not None else _DEFAULT_REPO_ROOT
        inventory_path = root / _INVENTORY_RELATIVE
        if not inventory_path.is_file():
            raise ValueError("proof_inventory_missing")
        text = inventory_path.read_text(encoding="utf-8")
        decls = parse_inventory(text)
        if not decls:
            raise ValueError("proof_inventory_empty")
        names = [decl.name for decl in decls]
        if len(set(names)) != len(names):
            raise ValueError("proof_inventory_duplicate_declarations")
        if len(decls) < _MIN_DECL_COUNT:
            raise ValueError("proof_inventory_incomplete")
        self._decls: tuple[ProofDecl, ...] = tuple(decls)
        self._by_name: dict[str, ProofDecl] = {decl.name: decl for decl in self._decls}

    def catalog(self) -> tuple[ProofDecl, ...]:
        """All declarations in inventory order."""
        return self._decls

    def by_track(self) -> dict[str, tuple[ProofDecl, ...]]:
        """Declarations grouped by canonical track key, keys sorted."""
        grouped: dict[str, list[ProofDecl]] = {}
        for decl in self._decls:
            grouped.setdefault(decl.track, []).append(decl)
        return {key: tuple(grouped[key]) for key in sorted(grouped)}

    def by_gadget(self, gadget: str) -> tuple[ProofDecl, ...]:
        """Declarations tagged with the given gadget, in inventory order."""
        return tuple(decl for decl in self._decls if gadget in decl.gadgets)

    def search(self, query: str) -> tuple[ProofDecl, ...]:
        """Case-insensitive substring token match over declaration name+header.

        Every whitespace-separated query token must appear (as a substring) in
        the lowercase ``name + header`` text of the declaration.
        """
        tokens = [token for token in str(query).lower().split() if token]
        if not tokens:
            return ()
        results = [
            decl
            for decl in self._decls
            if all(token in f"{decl.name} {decl.header}".lower() for token in tokens)
        ]
        return tuple(results)

    def names(self) -> tuple[str, ...]:
        """All declaration names in inventory order."""
        return tuple(decl.name for decl in self._decls)

    def __contains__(self, name: object) -> bool:
        return name in self._by_name
