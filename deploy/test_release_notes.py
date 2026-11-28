import importlib.util
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location("release_notes", Path(__file__).with_name("release-notes.py"))
NOTES = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(NOTES)


class ReleaseNotesTest(unittest.TestCase):
    def test_section_stops_at_next_version(self):
        text = "# Changelog\n## Unreleased\nLater\n## 0.1.1\n### Added\nNew\n## 0.1.0\nOld\n"
        self.assertEqual(NOTES.section(text, "0.1.1"), "### Added\nNew")

    def test_missing_empty_and_duplicate_sections_fail(self):
        for text in ("## 0.1.0\nOld", "## 0.1.1\n", "## 0.1.1\nOne\n## 0.1.1\nTwo"):
            with self.subTest(text=text), self.assertRaises(ValueError):
                NOTES.section(text, "0.1.1")

    def test_both_languages_and_exact_version(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "CHANGELOG.md").write_text("## 0.1.1\nClean install required\n", encoding="utf-8")
            (root / "CHANGELOG.ru.md").write_text("## 0.1.1\nТребуется чистая установка\n", encoding="utf-8")
            body = NOTES.release_notes(root, "v0.1.1")
            self.assertIn("Clean install required", body)
            self.assertIn("Требуется чистая установка", body)
            for tag in ("main", "0.1.1", "v0.1.10", "v0.1.1\n"):
                with self.subTest(tag=tag), self.assertRaises(ValueError):
                    NOTES.release_notes(root, tag)

    def test_current_changelogs(self):
        root = Path(__file__).resolve().parents[1]
        for tag in ("v0.1.0", "v0.1.1"):
            self.assertTrue(NOTES.release_notes(root, tag))


if __name__ == "__main__":
    unittest.main()
