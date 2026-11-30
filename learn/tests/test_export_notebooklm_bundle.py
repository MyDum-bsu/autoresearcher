"""Unit tests for the deterministic NotebookLM Plus bundle exporter."""

from __future__ import annotations

import json
import pathlib
import tempfile
import unittest
import zipfile

from engine.tests.test_dossier_builder import build_tmp_repo, write_valid_dossier
from learn.export_notebooklm_bundle import (
    NotebookLMExportError,
    export_notebooklm_bundle,
)


class TestNotebookLMBundleExport(unittest.TestCase):
    def test_verified_dossier_exports_manifest_summary_manuscript_and_deterministic_zip(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-notebooklm-") as tmp:
            base = pathlib.Path(tmp)
            repo = build_tmp_repo(base / "repo")
            dossier = write_valid_dossier(base / "dossier")
            out1 = base / "bundle1"
            out2 = base / "bundle2"
            r1 = export_notebooklm_bundle(dossier, out1, repo_root=repo, zip_output=True)
            r2 = export_notebooklm_bundle(dossier, out2, repo_root=repo, zip_output=True)

            self.assertTrue((out1 / "manifest.json").is_file())
            self.assertTrue((out1 / "grounded_reference_summary.md").is_file())
            self.assertTrue((out1 / "grounded_reference_summary.json").is_file())
            self.assertTrue((out1 / "manuscript" / "main.tex").is_file())
            self.assertTrue((out1 / "manuscript" / "main.pdf").is_file())
            self.assertTrue((out1 / "dossier" / "phase_map.csv").is_file())
            manifest = json.loads((out1 / "manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["file_count"], r1.file_count)
            self.assertGreater(r1.total_bytes, 0)
            self.assertEqual(len(manifest["bundle_sha256"]), 64)
            raw = json.dumps(manifest, ensure_ascii=False)
            self.assertNotIn(str(repo), raw)
            self.assertNotIn("/home/", raw)
            for entry in manifest["files"]:
                self.assertFalse(pathlib.PurePosixPath(entry["path"]).is_absolute())
                self.assertEqual(len(entry["sha256"]), 64)
            self.assertIsNotNone(r1.zip_path)
            self.assertEqual(r1.zip_path.read_bytes(), r2.zip_path.read_bytes())
            with zipfile.ZipFile(r1.zip_path) as zf:
                self.assertIn("manifest.json", zf.namelist())
                self.assertIn("grounded_reference_summary.md", zf.namelist())
                self.assertTrue(all(info.date_time == (1980, 1, 1, 0, 0, 0) for info in zf.infolist()))

    def test_unverified_or_ungrounded_dossier_is_rejected_fail_closed(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-notebooklm-bad-") as tmp:
            base = pathlib.Path(tmp)
            repo = build_tmp_repo(base / "repo")
            bad = base / "bad-dossier"
            bad.mkdir()
            (bad / "01_positive_theory.md").write_text("# incomplete\n", encoding="utf-8")
            with self.assertRaises(NotebookLMExportError):
                export_notebooklm_bundle(bad, base / "out", repo_root=repo)

    def test_no_validate_mode_is_explicit_and_local_only(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-notebooklm-draft-") as tmp:
            base = pathlib.Path(tmp)
            repo = build_tmp_repo(base / "repo")
            dossier = write_valid_dossier(base / "dossier")
            # Remove a mandatory dossier artifact: explicit no-validate export still works locally.
            (dossier / "04_applicability_verdict.md").unlink()
            with self.assertRaises(NotebookLMExportError):
                export_notebooklm_bundle(dossier, base / "strict", repo_root=repo)
            result = export_notebooklm_bundle(dossier, base / "draft", repo_root=repo, require_valid=False)
            self.assertTrue(result.manifest_path.is_file())


if __name__ == "__main__":
    unittest.main()
