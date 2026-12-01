"""Export a verified Territory Dossier as a NotebookLM Plus reading bundle.

The exporter is offline and deterministic. It copies only reviewable dossier
sources and the English manuscript, adds a grounded reference summary, writes a
SHA-256 manifest with relative paths only, and can additionally produce a
deterministic zip archive. It never uploads anything.
"""

from __future__ import annotations

import argparse
import dataclasses
import hashlib
import json
import re
import shutil
import sys
import zipfile
from pathlib import Path
from typing import Any

from engine.dossier_builder import anchor_lint, validate_dossier

EXPORTED_EXTENSIONS = frozenset({".md", ".json", ".csv", ".pdf", ".yaml", ".tex"})
_CITE_RE = re.compile(r"\\cite\{([^}]*)\}")
_CORPUS_RE = re.compile(r"corpus/[^\s)\]]+\.pdf")
_LEAN_RE = re.compile(r"lean:([A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)+)")
_MD_LINK_RE = re.compile(r"(?<!!)\[[^\]]*\]\(([^)\s]+)\)")
_MANUSCRIPT_RE = re.compile(r"papers/([^/]+)/main\.(tex|pdf)\Z")


class NotebookLMExportError(ValueError):
    """Raised when a dossier cannot produce a clean NotebookLM bundle."""


@dataclasses.dataclass(frozen=True)
class NotebookLMBundleResult:
    bundle_dir: Path
    manifest_path: Path
    zip_path: Path | None
    file_count: int
    total_bytes: int
    bundle_sha256: str

    def to_dict(self) -> dict[str, Any]:
        return {
            "bundle_dir": self.bundle_dir.name,
            "manifest_path": self.manifest_path.name,
            "zip_path": self.zip_path.name if self.zip_path else None,
            "file_count": self.file_count,
            "total_bytes": self.total_bytes,
            "bundle_sha256": self.bundle_sha256,
        }


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _write_text_atomic(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f".{path.name}.tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def _load_catalog(repo_root: Path) -> dict[str, dict[str, Any]]:
    path = repo_root / "research" / "literature" / "catalog.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError) as exc:
        raise NotebookLMExportError("missing_or_malformed_literature_catalog") from exc
    papers = data.get("papers") if isinstance(data, dict) else None
    if not isinstance(papers, list):
        raise NotebookLMExportError("missing_or_malformed_literature_catalog")
    return {
        str(paper["id"]): paper
        for paper in papers
        if isinstance(paper, dict) and isinstance(paper.get("id"), str)
    }


def _load_manifest(repo_root: Path) -> dict[str, str]:
    path = repo_root / "corpus" / "MANIFEST.md"
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError) as exc:
        raise NotebookLMExportError("missing_or_unreadable_corpus_manifest") from exc
    out: dict[str, str] = {}
    row_re = re.compile(r"^([a-f0-9]{64})\s{2,}(corpus/\S+)\s*$")
    for line in lines:
        match = row_re.match(line.strip())
        if match:
            digest, rel = match.groups()
            out[rel] = digest
    return out


def _iter_dossier_files(dossier: Path) -> list[Path]:
    files: list[Path] = []
    for path in sorted(dossier.rglob("*"), key=lambda p: p.relative_to(dossier).as_posix()):
        if not path.is_file():
            continue
        if any(part.startswith(".") or part == "__pycache__" for part in path.parts):
            continue
        if path == dossier / "notebooklm_manifest.json":
            # The reserved export receipt cannot hash itself.
            continue
        if path.suffix.lower() in EXPORTED_EXTENSIONS:
            files.append(path)
    if not files:
        raise NotebookLMExportError("dossier has no exportable source files")
    return files


def _scan_markdown(files: list[Path]) -> tuple[set[str], set[str], set[str]]:
    cites: set[str] = set()
    corpus: set[str] = set()
    lean: set[str] = set()
    for path in files:
        if path.suffix.lower() not in {".md", ".tex"}:
            continue
        try:
            text = path.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            continue
        for match in _CITE_RE.finditer(text):
            cites.update(key.strip() for key in match.group(1).split(",") if key.strip())
        corpus.update(match.group(0) for match in _CORPUS_RE.finditer(text))
        lean.update(match.group(1) for match in _LEAN_RE.finditer(text))
    return cites, corpus, lean


def _write_reference_summary(
    bundle_dir: Path,
    files: list[Path],
    repo_root: Path,
) -> None:
    cites, corpus, lean = _scan_markdown(files)
    catalog = _load_catalog(repo_root)
    manifest = _load_manifest(repo_root)
    records: dict[str, Any] = {
        "schema_version": 1,
        "citations": [],
        "corpus_anchors": [],
        "lean_declarations": sorted(lean),
    }
    lines = [
        "# Grounded reference summary",
        "",
        "This summary contains repo-relative anchors and SHA-256 pins only. It is generated locally for NotebookLM Plus and is not an upload receipt.",
        "",
        "## Citations",
    ]
    for key in sorted(cites):
        paper = catalog.get(key)
        if paper is None:
            raise NotebookLMExportError(f"ungrounded citation in export input: {key}")
        record = {
            "id": key,
            "title": str(paper.get("title") or ""),
            "corpus_path": paper.get("corpus_path"),
            "pdf_sha256": paper.get("pdf_sha256"),
            "page_count": paper.get("page_count"),
        }
        records["citations"].append(record)
        lines.append(f"- `{key}`: {record['title']} (`{record['corpus_path']}`, sha256 `{record['pdf_sha256']}`)")
    if not cites:
        lines.append("- None")
    lines.extend(["", "## Corpus anchors"])
    for rel in sorted(corpus):
        digest = manifest.get(rel)
        if digest is None:
            raise NotebookLMExportError(f"ungrounded corpus anchor in export input: {rel}")
        records["corpus_anchors"].append({"path": rel, "sha256": digest})
        lines.append(f"- `{rel}` sha256 `{digest}`")
    if not corpus:
        lines.append("- None")
    lines.extend(["", "## Lean declarations"])
    if lean:
        lines.extend(f"- `{name}`" for name in sorted(lean))
    else:
        lines.append("- None")
    lines.append("")
    _write_text_atomic(bundle_dir / "grounded_reference_summary.md", "\n".join(lines))
    _write_text_atomic(
        bundle_dir / "grounded_reference_summary.json",
        json.dumps(records, indent=2, sort_keys=True, ensure_ascii=False) + "\n",
    )


def _manuscript_paths(dossier: Path, repo_root: Path) -> list[Path]:
    link_file = dossier / "05_manuscript_link.md"
    if not link_file.is_file():
        return []
    try:
        text = link_file.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return []
    paths: list[Path] = []
    for match in _MD_LINK_RE.finditer(text):
        target = match.group(1).split("#", 1)[0].strip("<>")
        rel = _MANUSCRIPT_RE.match(target)
        if rel is None:
            continue
        path = repo_root / target
        if path.is_file() and path not in paths:
            paths.append(path)
    return sorted(paths, key=lambda p: p.name)


def _copy_export_files(dossier: Path, bundle_dir: Path, repo_root: Path) -> list[Path]:
    copied: list[Path] = []
    files = _iter_dossier_files(dossier)
    for src in files:
        rel = src.relative_to(dossier).as_posix()
        dst = bundle_dir / "dossier" / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, dst)
        copied.append(dst)
    manuscript_paths = _manuscript_paths(dossier, repo_root)
    for src in manuscript_paths:
        dst = bundle_dir / "manuscript" / src.name
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, dst)
        copied.append(dst)
    _write_reference_summary(bundle_dir, files, repo_root)
    copied.extend(
        [
            bundle_dir / "grounded_reference_summary.md",
            bundle_dir / "grounded_reference_summary.json",
        ]
    )
    return copied


def _write_manifest(bundle_dir: Path, files: list[Path], repo_root: Path) -> dict[str, Any]:
    entries = []
    for path in sorted(files, key=lambda p: p.relative_to(bundle_dir).as_posix()):
        rel = path.relative_to(bundle_dir).as_posix()
        entries.append(
            {
                "path": rel,
                "sha256": _sha256_file(path),
                "size_bytes": path.stat().st_size,
            }
        )
    canonical = json.dumps(entries, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
    manifest = {
        "schema_version": 1,
        "bundle_type": "notebooklm-plus-reading-audio",
        "privacy": "relative-paths-only; no upload performed; no secrets included",
        "file_count": len(entries),
        "total_bytes": sum(entry["size_bytes"] for entry in entries),
        "bundle_sha256": hashlib.sha256(canonical).hexdigest(),
        "files": entries,
    }
    text = json.dumps(manifest, indent=2, sort_keys=True, ensure_ascii=False) + "\n"
    root_text = str(repo_root.resolve())
    home_text = str(Path.home().resolve())
    if root_text in text or home_text in text or "/home/" in text or "\\" in text:
        raise NotebookLMExportError("host path or unsafe path separator would enter manifest")
    _write_text_atomic(bundle_dir / "manifest.json", text)
    return manifest


def _write_deterministic_zip(bundle_dir: Path, zip_path: Path, manifest: dict[str, Any]) -> None:
    zip_path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
        for entry in manifest["files"]:
            rel = entry["path"]
            info = zipfile.ZipInfo(filename=rel, date_time=(1980, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            info.external_attr = 0o644 << 16
            archive.writestr(info, (bundle_dir / rel).read_bytes())
        rel = "manifest.json"
        info = zipfile.ZipInfo(filename=rel, date_time=(1980, 1, 1, 0, 0, 0))
        info.compress_type = zipfile.ZIP_DEFLATED
        info.external_attr = 0o644 << 16
        archive.writestr(info, (bundle_dir / rel).read_bytes())


def export_notebooklm_bundle(
    dossier_dir: str | Path,
    out_dir: str | Path,
    *,
    repo_root: str | Path | None = None,
    zip_output: bool = False,
    require_valid: bool = True,
) -> NotebookLMBundleResult:
    """Materialize a deterministic NotebookLM bundle directory and optional zip."""
    dossier = Path(dossier_dir)
    if not dossier.is_dir():
        raise NotebookLMExportError(f"dossier_dir_missing: {dossier}")
    root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]
    if require_valid:
        dossier_verdict = validate_dossier(dossier, root)
        if not dossier_verdict.valid:
            raise NotebookLMExportError(
                "unverified_territory_dossier:" + ",".join(dossier_verdict.violations)
            )
        lint = anchor_lint(dossier, root)
        if not lint.valid:
            raise NotebookLMExportError("ungrounded_dossier_anchors:" + ",".join(lint.violations))

    bundle = Path(out_dir)
    if bundle.exists() and any(bundle.iterdir()):
        raise NotebookLMExportError(f"output_dir_not_empty: {bundle}")
    bundle.mkdir(parents=True, exist_ok=True)
    copied = _copy_export_files(dossier, bundle, root)
    manifest = _write_manifest(bundle, copied, root)
    zip_path = None
    if zip_output:
        zip_path = bundle.with_name(bundle.name + ".zip")
        if zip_path.exists():
            raise NotebookLMExportError(f"zip_output_exists: {zip_path.name}")
        _write_deterministic_zip(bundle, zip_path, manifest)
    return NotebookLMBundleResult(
        bundle_dir=bundle,
        manifest_path=bundle / "manifest.json",
        zip_path=zip_path,
        file_count=int(manifest["file_count"]),
        total_bytes=int(manifest["total_bytes"]),
        bundle_sha256=str(manifest["bundle_sha256"]),
    )


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Export a local NotebookLM Plus bundle (no upload).")
    parser.add_argument("--dossier", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--zip", action="store_true", dest="zip_output")
    parser.add_argument("--no-validate", action="store_true", help="Export an unverified dossier for local inspection.")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        result = export_notebooklm_bundle(
            args.dossier,
            args.out,
            zip_output=bool(args.zip_output),
            require_valid=not args.no_validate,
        )
    except (NotebookLMExportError, ValueError, OSError) as exc:
        print(f"NOTEBOOKLM EXPORT ERROR: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result.to_dict(), indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
