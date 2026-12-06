"""Stage 6: Territory Dossier builder and anchor linter for Autoresearcher v3.

A Territory Dossier is a directory with six mandatory artifact groups:

1. ``01_positive_theory.md`` -- non-empty markdown stating the positive theory.
2. ``02_assumption_necessity.md`` and ``02_assumption_necessity.json`` -- the JSON
   is a non-empty list of row objects. Required keys: ``hypothesis_id``,
   ``dropped_assumption`` (both non-blank strings) and ``outcome`` (one of
   ``witness``, ``redundant``, ``unresolved``). Outcome ``witness`` requires a
   non-blank ``witness_id``. Optional key: ``note``. No other keys are allowed
   and ``(hypothesis_id, dropped_assumption)`` pairs must be unique.
3. ``03_phase_diagram.md`` (non-empty), ``phase_map.csv`` (header row plus at
   least one data row, consistent column count) and ``fig_phase_map.pdf``
   (non-empty, starting with the ``%PDF`` magic bytes).
4. ``04_applicability_verdict.md`` -- non-empty markdown.
5. ``05_manuscript_link.md`` -- markdown linking ``papers/<id>/main.tex`` and
   ``papers/<id>/main.pdf`` for the SAME paper id, both files existing inside
   the repository root.
6. ``06_frontier_spawns/`` -- a directory with 2 to 4 ``*.yaml`` child problem
   specs, each strictly validated by ``engine.spec_schema.load_problem_spec``
   (``spec_id`` must equal the file stem).

Parent-link convention for frontier spawns
------------------------------------------
The strict engine problem-spec schema forbids unknown top-level keys, so a spawn
cannot carry a ``parent_spec`` field. Instead every spawn YAML MUST declare its
parent inside ``central_question.targets``: the FIRST target entry must start
with the substring ``parent:`` followed by a non-blank parent spec id, e.g.::

    targets:
      - "parent: tier1_ogu_aro_bridge - extend closure scheduling to three closures"
      - "F5: ..."

This convention is validated here in the dossier builder, NOT in
``engine.spec_schema`` (which stays domain- and lineage-agnostic).

Anchor linting
--------------
``anchor_lint`` scans every ``.md`` file in the dossier (recursive, sorted) for:

* ``lean:<Dotted.Name>`` tokens -- must name a declaration listed via
  ``#print axioms`` in ``verification/lean/AroProofs/Inventory.lean``.
* markdown links ``[text](target)`` with repo-relative targets (external
  ``http(s)``/``mailto`` and pure ``#fragment`` links are not anchors and are
  not counted) -- the target must be canonical (no leading slash, no ``..``,
  no empty segments) and resolve to an existing file inside the repo root.
  A ``#fragment`` suffix is stripped before checking. Image links are ignored.
* ``corpus/....pdf`` path tokens -- each must be pinned by the trusted corpus
  manifest / omitted-PDF records according to the OGU-ARO domain adapter
  (imported lazily so the engine stays importable standalone).
* ``\\cite{key}`` / ``\\cite{key1,key2}`` tokens -- each key must be a paper id
  in ``research/literature/catalog.json``.

Fail-closed reference-data policy: if the Lean inventory or the literature
catalog is missing or malformed, the linter returns ``valid=False`` with the
single reference-data violation (``missing_lean_inventory`` /
``missing_literature_catalog``) and SKIPS the per-anchor checks of that family
rather than crashing or rubber-stamping. Corpus anchors whose grounding check
raises are treated as ungrounded.

Scaffolding is intentionally fail-closed: ``scaffold_dossier`` writes minimal
structural templates only. Its output still FAILS ``validate_dossier`` until a
real manuscript (``papers/<id>/main.tex`` + ``main.pdf`` inside the repo root)
and real, explicitly supplied frontier spawns exist -- a scaffolded dossier is a
skeleton to fill, never a pass.
"""

from __future__ import annotations

import csv
import dataclasses
import io
import json
import re
from pathlib import Path

import yaml

DEFAULT_REPO_ROOT = Path(__file__).resolve().parents[1]

F01 = "01_positive_theory.md"
F02_MD = "02_assumption_necessity.md"
F02_JSON = "02_assumption_necessity.json"
F03 = "03_phase_diagram.md"
F03_CSV = "phase_map.csv"
F03_FIG = "fig_phase_map.pdf"
F04 = "04_applicability_verdict.md"
F05 = "05_manuscript_link.md"
D06 = "06_frontier_spawns"

NECESSITY_REQUIRED = ("hypothesis_id", "dropped_assumption", "outcome")
NECESSITY_ALLOWED = frozenset((*NECESSITY_REQUIRED, "witness_id", "note"))
NECESSITY_OUTCOMES = frozenset(("witness", "redundant", "unresolved"))

SPAWN_MIN = 2
SPAWN_MAX = 4
PARENT_PREFIX = "parent:"

_LEAN_TOKEN_RE = re.compile(r"lean:([A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)+)")
_MD_LINK_RE = re.compile(r"(?<!!)\[[^\]]*\]\(([^)\s]+)\)")
_CORPUS_TOKEN_RE = re.compile(r"corpus/[^\s)\]]+\.pdf")
_CITE_RE = re.compile(r"\\cite\{([^}]*)\}")
_LEAN_DECL_RE = re.compile(
    r"^[ \t]*#print[ \t]+axioms[ \t]+"
    r"([A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)+)[ \t]*$",
    re.MULTILINE,
)
_MANUSCRIPT_RE = re.compile(r"papers/([^/]+)/main\.(tex|pdf)\Z")
_EXTERNAL_LINK_PREFIXES = ("http://", "https://", "mailto:", "#")

_MANUSCRIPT_LEAK_RULES: tuple[tuple[str, re.Pattern[str]], ...] = (
    (
        "unattested_draft",
        re.compile(r"\bunattested(?:\\_|_)draft\b", re.IGNORECASE),
    ),
    (
        "sha256_hash",
        re.compile(
            r"(?<![0-9A-Fa-f])(?:[0-9A-Fa-f]{64}|[0-9A-Fa-f]{32}(?:\\,|\s+)[0-9A-Fa-f]{32})(?![0-9A-Fa-f])"
        ),
    ),
    (
        "repo_internal_path",
        re.compile(
            r"\b(?:domains|engine|research|verification|pipeline|learn)\.[A-Za-z_](?:[A-Za-z0-9]|\\?_)*(?:\.[A-Za-z_](?:[A-Za-z0-9]|\\?_)*)*\b"
        ),
    ),
    (
        "graveyard_id",
        re.compile(r"\bGraveyard(?:\s+(?:IDs?|witness(?:es)?|bank|memory))?\b", re.IGNORECASE),
    ),
    (
        "run_id",
        re.compile(r"\bRun[-_ ]?02\b", re.IGNORECASE),
    ),
    (
        "physical_pages",
        re.compile(r"\bphysical\s+pp?\.", re.IGNORECASE),
    ),
)


@dataclasses.dataclass(frozen=True)
class DossierVerdict:
    valid: bool
    violations: tuple[str, ...]


@dataclasses.dataclass(frozen=True)
class AnchorLintVerdict:
    valid: bool
    violations: tuple[str, ...]
    checked: int


@dataclasses.dataclass(frozen=True)
class ManuscriptHygieneVerdict:
    valid: bool
    violations: tuple[str, ...]
    checked: int


def _nonblank(value) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _is_canonical_repo_relative(target: str) -> bool:
    if not isinstance(target, str) or not target or "\\" in target or "\x00" in target:
        return False
    if target.startswith("/") or target.endswith("/"):
        return False
    parts = target.split("/")
    return all(part not in ("", ".", "..") for part in parts)


def _resolve_root(repo_root) -> Path:
    return Path(repo_root).resolve() if repo_root is not None else DEFAULT_REPO_ROOT


def _require_dir(dossier_dir) -> Path:
    path = Path(dossier_dir)
    if not path.is_dir():
        raise ValueError(f"dossier_dir_missing: {path}")
    return path


def _check_markdown_nonempty(path: Path, missing_code: str, empty_code: str) -> list[str]:
    if not path.is_file():
        return [missing_code]
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return [empty_code]
    if not text.strip():
        return [empty_code]
    return []


def _check_necessity_json(path: Path) -> list[str]:
    violations: list[str] = []
    if not path.is_file():
        return ["missing_02_assumption_necessity_json"]
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError):
        return ["malformed_02_assumption_necessity_json"]
    if not isinstance(data, list):
        return ["invalid_necessity_json_shape"]
    if not data:
        return ["empty_necessity_json"]
    seen: set[tuple[str, str]] = set()
    for index, row in enumerate(data):
        if not isinstance(row, dict):
            violations.append(f"invalid_necessity_row:{index}:not_a_mapping")
            continue
        for key in sorted(set(row) - NECESSITY_ALLOWED):
            violations.append(f"invalid_necessity_row:{index}:unknown_key:{key}")
        for key in NECESSITY_REQUIRED:
            if key not in row:
                violations.append(f"invalid_necessity_row:{index}:missing_{key}")
        hypothesis = row.get("hypothesis_id")
        dropped = row.get("dropped_assumption")
        outcome = row.get("outcome")
        if "hypothesis_id" in row and not _nonblank(hypothesis):
            violations.append(f"invalid_necessity_row:{index}:blank_hypothesis_id")
        if "dropped_assumption" in row and not _nonblank(dropped):
            violations.append(f"invalid_necessity_row:{index}:blank_dropped_assumption")
        if "outcome" in row and outcome not in NECESSITY_OUTCOMES:
            violations.append(f"invalid_necessity_row:{index}:bad_outcome")
        if outcome == "witness" and not _nonblank(row.get("witness_id")):
            violations.append(f"invalid_necessity_row:{index}:witness_requires_witness_id")
        if "witness_id" in row and not isinstance(row["witness_id"], str):
            violations.append(f"invalid_necessity_row:{index}:bad_witness_id")
        if "note" in row and not isinstance(row["note"], str):
            violations.append(f"invalid_necessity_row:{index}:bad_note")
        if _nonblank(hypothesis) and _nonblank(dropped):
            pair = (hypothesis, dropped)
            if pair in seen:
                violations.append(f"duplicate_necessity_row:{hypothesis}:{dropped}")
            seen.add(pair)
    return violations


def _check_phase_csv(path: Path) -> list[str]:
    if not path.is_file():
        return ["missing_phase_map_csv"]
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return ["empty_phase_map_csv"]
    if not text.strip():
        return ["empty_phase_map_csv"]
    rows = list(csv.reader(io.StringIO(text)))
    rows = [row for row in rows if row]
    if not rows or not any(cell.strip() for cell in rows[0]):
        return ["empty_phase_map_csv"]
    width = len(rows[0])
    if any(len(row) != width for row in rows):
        return ["ragged_phase_map_csv"]
    if len(rows) < 2:
        return ["missing_phase_map_data_rows"]
    return []


def _check_phase_fig(path: Path) -> list[str]:
    if not path.is_file():
        return ["missing_fig_phase_map_pdf"]
    try:
        blob = path.read_bytes()
    except OSError:
        return ["empty_fig_phase_map_pdf"]
    if not blob:
        return ["empty_fig_phase_map_pdf"]
    if not blob.startswith(b"%PDF"):
        return ["bad_fig_phase_map_magic"]
    return []


def _check_manuscript_link(path: Path, repo_root: Path) -> list[str]:
    violations = _check_markdown_nonempty(
        path, "missing_05_manuscript_link", "empty_05_manuscript_link"
    )
    if violations:
        return violations
    text = path.read_text(encoding="utf-8")
    tex_ids: set[str] = set()
    pdf_ids: set[str] = set()
    for match in _MD_LINK_RE.finditer(text):
        target = match.group(1).split("#", 1)[0].strip("<>")
        rel = _MANUSCRIPT_RE.match(target)
        if rel is None:
            continue
        (tex_ids if rel.group(2) == "tex" else pdf_ids).add(rel.group(1))
    if not tex_ids:
        violations.append("missing_manuscript_tex_link")
    if not pdf_ids:
        violations.append("missing_manuscript_pdf_link")
    if tex_ids and pdf_ids:
        common = tex_ids & pdf_ids
        if not common:
            violations.append("manuscript_link_id_mismatch")
        else:
            for paper_id in sorted(common):
                tex = repo_root / "papers" / paper_id / "main.tex"
                pdf = repo_root / "papers" / paper_id / "main.pdf"
                if not (tex.is_file() and pdf.is_file()):
                    violations.append(f"missing_manuscript_files:{paper_id}")
    return violations


def _load_spawn_spec(path: Path) -> str | None:
    """Validate one spawn spec strictly; return None if valid, else error detail."""
    try:
        from engine.spec_schema import load_problem_spec
    except ImportError:
        return "spec_schema_unavailable"
    try:
        load_problem_spec(path)
    except Exception as error:  # SpecValidationError is a ValueError; stay fail-closed.
        detail = re.sub(r"\s+", " ", str(error)).strip() or type(error).__name__
        return detail[:200]
    return None


def _check_spawn_parent_link(path: Path) -> bool:
    try:
        data = yaml.safe_load(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, yaml.YAMLError):
        return False
    if not isinstance(data, dict):
        return False
    question = data.get("central_question")
    if not isinstance(question, dict):
        return False
    targets = question.get("targets")
    if not isinstance(targets, list) or not targets or not isinstance(targets[0], str):
        return False
    first = targets[0]
    if not first.startswith(PARENT_PREFIX):
        return False
    return bool(first[len(PARENT_PREFIX):].strip())


def _check_spawns(spawn_dir: Path) -> list[str]:
    violations: list[str] = []
    if not spawn_dir.is_dir():
        return ["missing_06_frontier_spawns"]
    yamls = sorted(p for p in spawn_dir.glob("*.yaml") if p.is_file())
    if not SPAWN_MIN <= len(yamls) <= SPAWN_MAX:
        violations.append(f"spawn_count_out_of_range:{len(yamls)}")
    for path in yamls:
        error = _load_spawn_spec(path)
        if error is not None:
            violations.append(f"invalid_spawn_spec:{path.stem}:{error}")
        if not _check_spawn_parent_link(path):
            violations.append(f"spawn_missing_parent_link:{path.stem}")
    return violations


def _strip_latex_comments(text: str) -> str:
    """Strip unescaped LaTeX `%` comments line-by-line while preserving `\\%`."""
    cleaned_lines: list[str] = []
    for line in text.splitlines():
        cut = len(line)
        backslashes = 0
        for index, ch in enumerate(line):
            if ch == "\\":
                backslashes += 1
                continue
            if ch == "%" and backslashes % 2 == 0:
                cut = index
                break
            backslashes = 0
        cleaned_lines.append(line[:cut])
    return "\n".join(cleaned_lines)


def check_latex_manuscript_text(text: str, *, location: str = "manuscript.tex") -> tuple[str, ...]:
    """Scan rendered LaTeX text (outside `%` comments) for pipeline artifact leaks."""
    stripped = _strip_latex_comments(text)
    violations: list[str] = []
    for code, pattern in _MANUSCRIPT_LEAK_RULES:
        if pattern.search(stripped) is not None:
            violations.append(f"manuscript_leak:{code}:{location}")
    return tuple(sorted(set(violations)))


def _linked_manuscript_tex_paths(dossier: Path, repo_root: Path) -> list[tuple[Path, str]]:
    link_path = dossier / F05
    if not link_path.is_file():
        return []
    try:
        text = link_path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return []
    paper_ids: set[str] = set()
    for match in _MD_LINK_RE.finditer(text):
        target = match.group(1).split("#", 1)[0].strip("<>")
        rel = _MANUSCRIPT_RE.match(target)
        if rel is not None and rel.group(2) == "tex":
            paper_ids.add(rel.group(1))
    out: list[tuple[Path, str]] = []
    for paper_id in sorted(paper_ids):
        rel_str = f"papers/{paper_id}/main.tex"
        tex_path = repo_root / rel_str
        if tex_path.is_file():
            out.append((tex_path, rel_str))
    return out


def manuscript_hygiene_lint(
    target,
    repo_root=None,
    *,
    include_linked: bool = True,
) -> ManuscriptHygieneVerdict:
    """Reject pipeline artifact leaks inside LaTeX `.tex` manuscripts.

    Accepts either a single `.tex` file path or a dossier directory. For a
    dossier directory, scans every local `.tex` file and (when
    ``include_linked=True``) every `papers/<id>/main.tex` linked from
    ``05_manuscript_link.md``.
    """
    path = Path(target)
    root = _resolve_root(repo_root)
    files: list[tuple[Path, str]] = []
    if path.is_file():
        try:
            label = path.resolve().relative_to(root).as_posix()
        except ValueError:
            label = path.name
        files.append((path, label))
    elif path.is_dir():
        seen: set[Path] = set()
        for tex in sorted(
            (p for p in path.rglob("*.tex") if p.is_file()),
            key=lambda p: p.relative_to(path).as_posix(),
        ):
            resolved = tex.resolve()
            if resolved not in seen:
                seen.add(resolved)
                files.append((tex, tex.relative_to(path).as_posix()))
        if include_linked:
            for tex, rel_str in _linked_manuscript_tex_paths(path, root):
                resolved = tex.resolve()
                if resolved not in seen:
                    seen.add(resolved)
                    files.append((tex, rel_str))
    else:
        raise ValueError(f"manuscript_target_missing: {path}")

    violations: set[str] = set()
    checked = 0
    for tex_path, label in files:
        checked += 1
        try:
            text = tex_path.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            violations.add(f"unreadable_manuscript_tex:{label}")
            continue
        violations.update(check_latex_manuscript_text(text, location=label))
    ordered = sorted(violations)
    return ManuscriptHygieneVerdict(valid=not ordered, violations=tuple(ordered), checked=checked)


def validate_dossier(
    dossier_dir,
    repo_root=None,
    *,
    check_manuscript_hygiene: bool = False,
) -> DossierVerdict:
    """Validate all six artifact groups of a Territory Dossier.

    Collects every violation; never raises for content problems. Raises
    ValueError only when ``dossier_dir`` itself is missing or not a directory.
    Local ``*.tex`` files inside the dossier are always checked for pipeline
    artifact leaks; pass ``check_manuscript_hygiene=True`` to also require
    linked ``papers/<id>/main.tex`` manuscripts to pass leak hygiene.
    """
    path = _require_dir(dossier_dir)
    root = _resolve_root(repo_root)
    violations: list[str] = []
    violations += _check_markdown_nonempty(
        path / F01, "missing_01_positive_theory", "empty_01_positive_theory"
    )
    violations += _check_markdown_nonempty(
        path / F02_MD,
        "missing_02_assumption_necessity_md",
        "empty_02_assumption_necessity_md",
    )
    violations += _check_necessity_json(path / F02_JSON)
    violations += _check_markdown_nonempty(
        path / F03, "missing_03_phase_diagram", "empty_03_phase_diagram"
    )
    violations += _check_phase_csv(path / F03_CSV)
    violations += _check_phase_fig(path / F03_FIG)
    violations += _check_markdown_nonempty(
        path / F04, "missing_04_applicability_verdict", "empty_04_applicability_verdict"
    )
    violations += _check_manuscript_link(path / F05, root)
    violations += _check_spawns(path / D06)
    violations += list(
        manuscript_hygiene_lint(path, root, include_linked=check_manuscript_hygiene).violations
    )
    unique = sorted(set(violations))
    return DossierVerdict(valid=not unique, violations=tuple(unique))


def _minimal_pdf_bytes() -> bytes:
    """Deterministic minimal one-page PDF-1.4 document with correct xref offsets."""
    objects = [
        b"<</Type/Catalog/Pages 2 0 R>>",
        b"<</Type/Pages/Kids[3 0 R]/Count 1>>",
        b"<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]"
        b"/Resources<</Font<</F1 5 0 R>>>>/Contents 4 0 R>>",
        b"<</Length 76>>\nstream\n"
        b"BT /F1 14 Tf 72 720 Td (Territory dossier phase map placeholder) Tj ET\n"
        b"endstream",
        b"<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>",
    ]
    out = io.BytesIO()
    out.write(b"%PDF-1.4\n")
    offsets = []
    for index, body in enumerate(objects, start=1):
        offsets.append(out.tell())
        out.write(f"{index} 0 obj\n".encode("ascii"))
        out.write(body)
        out.write(b"\nendobj\n")
    xref_pos = out.tell()
    count = len(objects) + 1
    out.write(f"xref\n0 {count}\n".encode("ascii"))
    out.write(b"0000000000 65535 f \n")
    for offset in offsets:
        out.write(f"{offset:010d} 00000 n \n".encode("ascii"))
    out.write(
        f"trailer\n<</Size {count}/Root 1 0 R>>\nstartxref\n{xref_pos}\n%%EOF\n".encode("ascii")
    )
    return out.getvalue()


_SCAFFOLD_TEXTS = {
    F01: """# Positive theory

State the positive theoretical results of this territory. For every claim name
the exact assumptions, the mechanism, and the verified evidence behind it.
Ground every citation: Lean declarations with lean-tokens naming declarations
of the verified inventory, literature with cite-keys of the literature catalog,
and corpus evidence with pinned corpus PDF paths from the trusted manifest.
""",
    F02_MD: """# Assumption necessity

Explain, for each row of the companion necessity JSON, which assumption was
dropped, what happened, and why the outcome (witness, redundant or unresolved)
matters for the positive theory.
""",
    F03: """# Phase diagram

Describe the phase map of the territory: which parameter regions are exact,
which are strict, and which are undecided. The machine-readable companion is
phase_map.csv and the rendered figure is fig_phase_map.pdf.
""",
    F04: """# Applicability verdict

State precisely where the results apply and where they do not: model classes,
dimensionality, information structures, and computational consequences.
""",
}

_SCAFFOLD_NECESSITY_ROW = {
    "hypothesis_id": "H-example-unresolved",
    "dropped_assumption": "example-assumption",
    "outcome": "unresolved",
    "note": "Replace this example row with real necessity experiments.",
}

_SCAFFOLD_CSV = "region,regime,evidence\nexample_region,undecided,replace with measured evidence\n"

_SCAFFOLD_MANUSCRIPT = """# Manuscript link

The English manuscript of this territory lives in the repository:

- [manuscript source](papers/{paper_id}/main.tex)
- [manuscript pdf](papers/{paper_id}/main.pdf)

Both files must exist inside the repository root before this dossier can pass.
"""


def _write_spawn(path: Path, spec) -> None:
    if isinstance(spec, dict):
        spec_id = spec.get("spec_id")
        if not _nonblank(spec_id):
            raise ValueError("spawn spec dict requires a non-blank spec_id")
        target = path / f"{spec_id}.yaml"
        target.write_text(yaml.safe_dump(spec, sort_keys=True, allow_unicode=True), encoding="utf-8")
    elif isinstance(spec, str):
        try:
            data = yaml.safe_load(spec)
        except yaml.YAMLError as error:
            raise ValueError(f"spawn spec text is malformed yaml: {error}") from error
        spec_id = data.get("spec_id") if isinstance(data, dict) else None
        if not _nonblank(spec_id):
            raise ValueError("spawn spec text must define a non-blank spec_id")
        target = path / f"{spec_id}.yaml"
        target.write_text(spec, encoding="utf-8")
    else:
        raise ValueError(f"unsupported spawn spec type: {type(spec).__name__}")


def scaffold_dossier(dossier_dir, *, paper_id, spawn_specs=()) -> None:
    """Create the dossier skeleton with minimal valid structural templates.

    ``spawn_specs`` is an iterable of dicts (dumped as YAML) or YAML text
    strings; each must define ``spec_id`` and SHOULD follow the parent-link
    convention documented in the module docstring. Spawns are never fabricated:
    only explicitly passed specs are written. Refuses to overwrite: raises
    ValueError if the target directory exists and is non-empty.

    NOTE (fail-closed by design): scaffold output still fails
    ``validate_dossier`` until the manuscript files exist inside the repo root
    and 2-4 valid spawn specs are present.
    """
    if not _nonblank(paper_id) or "/" in paper_id:
        raise ValueError(f"invalid paper_id: {paper_id!r}")
    path = Path(dossier_dir)
    if path.exists() and any(path.iterdir()):
        raise ValueError(f"dossier_dir_not_empty: {path}")
    path.mkdir(parents=True, exist_ok=True)
    for name, text in _SCAFFOLD_TEXTS.items():
        (path / name).write_text(text, encoding="utf-8")
    (path / F02_JSON).write_text(
        json.dumps([_SCAFFOLD_NECESSITY_ROW], indent=2) + "\n", encoding="utf-8"
    )
    (path / F03_CSV).write_text(_SCAFFOLD_CSV, encoding="utf-8")
    (path / F03_FIG).write_bytes(_minimal_pdf_bytes())
    (path / F05).write_text(
        _SCAFFOLD_MANUSCRIPT.format(paper_id=paper_id), encoding="utf-8"
    )
    spawn_dir = path / D06
    spawn_dir.mkdir(exist_ok=True)
    for spec in spawn_specs:
        _write_spawn(spawn_dir, spec)


def _load_lean_declarations(repo_root: Path) -> frozenset[str] | None:
    inventory = repo_root / "verification/lean/AroProofs/Inventory.lean"
    try:
        text = inventory.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    try:
        from verification.gates.verify_lean import strip_lean_comments_and_strings
    except ImportError:
        return None
    stripped = strip_lean_comments_and_strings(text)
    declarations = frozenset(_LEAN_DECL_RE.findall(stripped))
    return declarations or None


def _load_catalog_ids(repo_root: Path) -> frozenset[str] | None:
    catalog = repo_root / "research/literature/catalog.json"
    try:
        data = json.loads(catalog.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError):
        return None
    papers = data.get("papers") if isinstance(data, dict) else None
    if not isinstance(papers, list):
        return None
    ids = {paper.get("id") for paper in papers if isinstance(paper, dict)}
    ids.discard(None)
    if not all(isinstance(item, str) and item for item in ids):
        return None
    return frozenset(ids)


def _corpus_anchor_checker(repo_root: Path):
    adapter = None
    try:
        from domains.ogu_aro import OguAroDomainAdapter

        adapter = OguAroDomainAdapter(repo_root)
    except Exception:
        adapter = None

    def is_grounded(rel_path: str) -> bool:
        if adapter is None:
            return False
        try:
            return bool(adapter.check_corpus_anchor(rel_path))
        except Exception:
            return False

    return is_grounded


def anchor_lint(dossier_dir, repo_root=None) -> AnchorLintVerdict:
    """Scan every markdown file of the dossier for ungrounded anchors.

    Returns a fail-closed verdict: when the Lean inventory or the literature
    catalog itself is missing or malformed, the single reference-data violation
    is returned and the per-anchor checks of that family are skipped.
    ``checked`` counts every anchor occurrence examined, duplicates included,
    while violations are deduplicated and sorted.
    """
    path = _require_dir(dossier_dir)
    root = _resolve_root(repo_root)

    lean_decls = _load_lean_declarations(root)
    catalog_ids = _load_catalog_ids(root)
    is_corpus_grounded = _corpus_anchor_checker(root)

    violations: set[str] = set()
    if lean_decls is None:
        violations.add("missing_lean_inventory")
    if catalog_ids is None:
        violations.add("missing_literature_catalog")

    checked = 0
    md_files = sorted(
        (p for p in path.rglob("*.md") if p.is_file()),
        key=lambda p: p.relative_to(path).as_posix(),
    )
    for md_file in md_files:
        try:
            text = md_file.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            continue
        if lean_decls is not None:
            for match in _LEAN_TOKEN_RE.finditer(text):
                checked += 1
                name = match.group(1)
                if name not in lean_decls:
                    violations.add(f"ungrounded_lean_decl:{name}")
        for match in _MD_LINK_RE.finditer(text):
            raw_target = match.group(1).strip()
            if raw_target.startswith("<") and raw_target.endswith(">"):
                raw_target = raw_target[1:-1]
            if raw_target.startswith(_EXTERNAL_LINK_PREFIXES):
                continue
            checked += 1
            target = raw_target.split("#", 1)[0]
            if (
                not target
                or not _is_canonical_repo_relative(target)
                or not (root / target).is_file()
            ):
                violations.add(f"broken_file_link:{target or raw_target}")
        for match in _CORPUS_TOKEN_RE.finditer(text):
            checked += 1
            corpus_path = match.group(0)
            if not is_corpus_grounded(corpus_path):
                violations.add(f"ungrounded_corpus_anchor:{corpus_path}")
        if catalog_ids is not None:
            for match in _CITE_RE.finditer(text):
                for key in match.group(1).split(","):
                    key = key.strip()
                    if not key:
                        continue
                    checked += 1
                    if key not in catalog_ids:
                        violations.add(f"ungrounded_bib_anchor:{key}")
    ordered = sorted(violations)
    return AnchorLintVerdict(valid=not ordered, violations=tuple(ordered), checked=checked)
