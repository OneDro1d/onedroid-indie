# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/register.py, the `register@1` JSONL a consumer reads (R-17)."""
import importlib.util
import json
import os
import pathlib
import shutil
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"

spec = importlib.util.spec_from_file_location("register", os.path.join(TOOLKIT, "register.py"))
R = importlib.util.module_from_spec(spec)
spec.loader.exec_module(R)


def rows_for(run, **kw):
    return R.build_register(RUNS / run, run_id="r-test", domain="onedroid.ai", **kw)








class PublishedSchemaInStep(unittest.TestCase):
    def test_schema_file_lists_exactly_the_validator_fields(self):
        schema = json.loads((pathlib.Path(TOOLKIT).parent / "schemas" / "register-1.schema.json").read_text(encoding="utf-8"))
        self.assertEqual(schema["required"], list(R.REQUIRED))
        self.assertEqual(list(schema["properties"]), list(R.REQUIRED) + list(R.OPTIONAL))
        self.assertEqual(schema["properties"]["schema"]["const"], R.SCHEMA)
        self.assertEqual(schema["properties"]["verdict"]["enum"], list(R.VERDICT_ENUM))  # grading's words, then unproven
        self.assertEqual(schema["properties"]["confidence"]["const"], "low")


class PublicSource(unittest.TestCase):
    """A file run's register names the file by its base name: the absolute path would show the owner's home folder and
    user name in a published report (trilix, 2 Dec 2026). URLs are unchanged."""

    def test_a_file_source_keeps_only_its_base_name(self):
        self.assertEqual(R.public_source("file:///home/u/my%20notes/d104-test-page.md"), "file://d104-test-page.md")

    def test_a_url_is_unchanged(self):
        self.assertEqual(R.public_source("https://ex.com/a/b"), "https://ex.com/a/b")

    def test_the_row_builder_never_writes_a_raw_source(self):
        src = pathlib.Path(TOOLKIT, "register.py").read_text(encoding="utf-8")
        self.assertNotIn('"source": first["url"]', src)
        self.assertNotIn('"source": s["url"]', src)


class Validation(unittest.TestCase):
    def good(self):
        return {"schema": "argus-claims/register@1", "run_id": "r-1", "domain": "ex.com", "id": "C-001",
                "text": "t", "source": "https://ex.com/", "locator": "sources/a.md L1", "sha256": "a" * 64,
                "verdict": "evidenced", "ruled": False,
                "refs": [{"pass": "prove", "ref": "sources/a.md#L1", "quote": "t"}], "also_at": []}

    def test_good_row_passes(self):
        R.validate_row(self.good())
        row = self.good()
        row.update(verdict="contradicted", confidence="low")
        R.validate_row(row)
        # a local file's run (onedroid audit <file>): its source is file:// and the path, as fetch caches it. Refused
        # before 2 Dec 2026, so every file audit stopped at merge (real run a-20261202T141835).
        row = self.good()
        row["source"] = "file:///home/u/notes.md"
        R.validate_row(row)

    def test_each_kind_of_bad_row_fails(self):
        bad = [("verdict", "EVIDENCED"), ("verdict", "true"), ("sha256", "abc"), ("id", "X-1"),
               ("schema", "argus-claims/register@2"), ("confidence", "high"),
               ("refs", [{"pass": "judge", "ref": "x"}]), ("source", "ftp://ex.com/"), ("source", "/home/u/notes.md")]
        for field, value in bad:
            row = self.good()
            row[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                R.validate_row(row)
        row = self.good()
        row["extra"] = 1
        with self.assertRaises(ValueError):
            R.validate_row(row)
        row = self.good()
        del row["text"]
        with self.assertRaises(ValueError):
            R.validate_row(row)

    def test_the_private_record_goes_with_the_word_and_nowhere_else(self):
        record = {"holder": "Acme", "sha256": "b" * 64, "shown": "2026-11-01"}
        row = self.good()
        row.update(verdict="evidence_private", private=record)
        R.validate_row(row)
        bad = [{"verdict": "evidence_private"}, {"private": record},
               {"verdict": "evidence_private", "private": {**record, "seen_by": "x"}},
               {"verdict": "evidence_private", "private": {**record, "sha256": "abc"}},
               {"verdict": "evidence_private", "private": {"holder": "Acme"}}]
        for change in bad:
            row = self.good()
            row.update(change)
            with self.subTest(change=change), self.assertRaises(ValueError):
                R.validate_row(row)


if __name__ == "__main__":
    unittest.main()
