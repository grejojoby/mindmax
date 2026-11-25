"""Check the import smoke test's fixture helpers without starting Docker or the application."""

import io
from pathlib import Path
import sys
import unittest
import zipfile

# The smoke scripts import each other as top-level modules, as they do when run directly.
sys.path.insert(0, str(Path(__file__).resolve().parent))
import import_smoke  # noqa: E402


class FixtureTests(unittest.TestCase):
    def test_zip_has_one_folder_includes_obsidian_and_valid_assets(self):
        with zipfile.ZipFile(io.BytesIO(import_smoke.vault_zip())) as archive:
            names = archive.namelist()
            self.assertTrue(all(name.startswith("vault/") for name in names))
            self.assertIn("vault/.obsidian/app.json", names)
            self.assertIn("vault/Home.md", names)
            self.assertEqual(archive.read("vault/assets/logo.png"), import_smoke.PNG)
            self.assertEqual(archive.read("vault/assets/spec.pdf"), import_smoke.PDF)

    def test_note_links_walks_nested_marks(self):
        doc = {"content": [{"content": [{"text": "x", "marks": [{"type": "bold"}, {"type": "link", "attrs": {"href": "#note=a"}}]}]}]}
        self.assertEqual(list(import_smoke.note_links(doc)), ["#note=a"])


if __name__ == "__main__":
    unittest.main()
