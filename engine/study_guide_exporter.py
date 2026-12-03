"""Render pinned theorem bundles as English LearnHarness v0.7.0 study notes, offline.

Plugin API: ``export_opr02(repo_root: Path) -> str`` (read only).
CLI: ``python -B -m engine.study_guide_exporter`` prints the combined Markdown.
Pass ``--guides-root learn/guides`` to write the four importable notes instead.
Validate locally: ``python -B -m learn.build_pack opr-02 --guides-root learn/guides``.

For another bundle, pass ``--bundle <repo-relative JSON path>``. See
``learn/bundles/opr-02.json`` for the v1 format: a topic slug, title, four
lists of Markdown blocks, and evidence paths mapped to SHA-256. A block can
also cite a pinned UTF-8 source verbatim via {"source": path, "lines": [lo, hi]}
(one-based inclusive). Pins do not check the dependency tree or replay proofs.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from dataclasses import dataclass
from pathlib import Path

from learn import MAX_IMPORT_BYTES, REQUIRED_GUIDE_FILES

OPR02 = Path("learn/bundles/opr-02.json")
SECTIONS = (
    ("map", "Intuition and model map"),
    ("propositions", "Propositions and proof chains"),
    ("traps", "Traps and counterexamples"),
    ("practice", "Practice and replay"),
)
NOTICE = "Local study material. Export does not verify a proof, record a review, or attest a result."


@dataclass(frozen=True)
class StudyBrief:
    topic: str
    notes: tuple[str, ...]  # in learn.REQUIRED_GUIDE_FILES order

    def markdown(self) -> str:
        return "\n---\n\n".join(self.notes)


def _repo_file(root: Path, relative: Path) -> Path:
    path = (root / relative).resolve()
    if relative.is_absolute() or ".." in relative.parts or not path.is_relative_to(root):
        raise ValueError(f"Expected a repository-relative path: {relative}")
    if not path.is_file():
        raise ValueError(f"Missing repository file: {relative}")
    return path


def _block(block: object, root: Path, evidence: dict[str, str]) -> str:
    if isinstance(block, str) and block.strip():
        return block.strip()
    if not isinstance(block, dict) or set(block) != {"source", "lines"}:
        raise ValueError("Expected a Markdown paragraph or a pinned source excerpt")
    name, span = block["source"], block["lines"]
    if not isinstance(name, str) or name not in evidence:
        raise ValueError(f"Excerpt must cite pinned evidence: {name}")
    if not isinstance(span, list) or len(span) != 2 or not all(type(n) is int for n in span):
        raise ValueError("Expected two inclusive line numbers")
    raw = _repo_file(root, Path(name)).read_bytes()
    if hashlib.sha256(raw).hexdigest() != evidence[name]:
        raise ValueError(f"Evidence changed during export: {name}")
    lines = raw.decode("utf-8").splitlines()
    lo, hi = span
    if not 1 <= lo <= hi <= len(lines):
        raise ValueError(f"Invalid excerpt range for {name}: {lo}–{hi}")
    snippet = "\n".join(lines[lo - 1:hi])
    return f"`{name}:{lo}–{hi}`\n\n```\n{snippet}\n```"


def render_bundle(repo_root: Path, bundle: Path) -> StudyBrief:
    """Validate evidence bytes before rendering; no subprocesses or network calls."""
    root = repo_root.resolve()
    data = json.loads(_repo_file(root, bundle).read_text(encoding="utf-8"))
    fields = {"version", "topic", "title", "sections", "evidence"}
    if not isinstance(data, dict) or set(data) != fields or data["version"] != 1:
        raise ValueError("Expected a v1 study bundle (version, topic, title, sections, evidence)")
    topic, title = data["topic"], data["title"]
    if not isinstance(topic, str) or not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,99}", topic):
        raise ValueError("Expected a lowercase topic slug")
    if not isinstance(title, str) or not title.strip() or len(title.splitlines()) != 1:
        raise ValueError("Expected a one-line title")
    evidence = data["evidence"]
    if not isinstance(evidence, dict) or not evidence:
        raise ValueError("Expected nonempty pinned evidence")
    citations = []
    for name, expected in sorted(evidence.items()):
        path = _repo_file(root, Path(name))
        with path.open("rb") as stream:
            actual = hashlib.file_digest(stream, "sha256").hexdigest()
        if actual != expected:
            raise ValueError(f"Evidence SHA-256 mismatch: {name} (checkout: {actual})")
        citations.append(f"- `{name}`: `{actual}`")

    sections = data["sections"]
    if not isinstance(sections, dict) or set(sections) != {key for key, _ in SECTIONS}:
        raise ValueError("Expected map, propositions, traps and practice sections")
    notes = []
    for key, heading in SECTIONS:
        blocks = sections[key]
        if not isinstance(blocks, list) or not blocks:
            raise ValueError(f"Expected a nonempty list of blocks in {key}")
        lines = [f"# {title} — {heading}", *(_block(b, root, evidence) for b in blocks)]
        if key == "practice":
            lines.extend([
                "## Evidence index (repository paths and SHA-256)", "\n".join(citations), NOTICE
            ])
        notes.append("\n\n".join(lines) + "\n")
    size = sum(len(n.encode("utf-8")) for n in notes)
    if any("\0" in n for n in notes) or size > MAX_IMPORT_BYTES:
        raise ValueError("Notes exceed LearnHarness text or size limits")
    return StudyBrief(topic, tuple(notes))


def export_opr02(repo_root: Path) -> str:
    """Return the live, pin-checked OPR-02 brief as UTF-8-ready Markdown."""
    return render_bundle(repo_root, OPR02).markdown()


def _write_notes(brief: StudyBrief, guides_root: Path) -> None:
    from engine.workflow_graph import persistent_path

    root = persistent_path(guides_root)
    folder = root / brief.topic
    if folder.is_symlink():
        raise ValueError("Expected a persistent local topic directory, not a temporary or linked one")
    paths = [folder / name for name in REQUIRED_GUIDE_FILES]
    if any(path.is_symlink() for path in paths):
        raise ValueError("Refusing to overwrite a linked guide file")
    folder.mkdir(parents=True, exist_ok=True)
    for path, text in zip(paths, brief.notes, strict=True):
        path.write_bytes(text.encode("utf-8"))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--bundle", type=Path, default=OPR02)
    parser.add_argument("--guides-root", type=Path, help="write TOPIC/*.md here instead of stdout")
    args = parser.parse_args(argv)
    try:
        brief = render_bundle(args.repo_root, args.bundle)
        if args.guides_root is None:
            sys.stdout.write(brief.markdown())
        else:
            _write_notes(brief, args.guides_root)
    except (OSError, ValueError) as exc:
        parser.exit(1, f"Cannot export study brief: {exc}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
