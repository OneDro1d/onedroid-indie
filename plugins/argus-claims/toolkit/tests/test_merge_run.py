# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/todo.py and toolkit/merge_run.py .

The to-do categories are counted separately from the kinds and classes of the rows.
"""
import collections
import contextlib
import importlib.util
import io
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"
R4, R5, R6 = (RUNS / f"onedroid-2026-10-28-r{n}" for n in (4, 5, 6))


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


T = _load("todo", "todo.py")
M = _load("merge_run", "merge_run.py")


def row(cid="C-001", verdict="NO EVIDENCE PUBLISHED", withdrawn=False):
    return {"id": cid, "verdict": verdict, "withdrawn": withdrawn}


def claim(kind="status", checkability="A"):
    return {"kind": kind, "checkability": checkability}


class PublicSourceRow(unittest.TestCase):
    """report.md's sources table names a local file by its base name, never its absolute path (the owner's home folder
    and user name): the same rule as register.public_source (trilix, 2 Dec 2026)."""

    def test_a_file_row_keeps_only_the_base_name(self):
        line = "| file:///home/u/wt/d104-test-page.md | sources/local-d104-test-page-md.md | 200 | 850 | " + "f" * 64 + " |"
        out = M.public_source_row(line)
        self.assertNotIn("/home/u", out)
        self.assertTrue(out.startswith("| file://d104-test-page.md | sources/local-d104-test-page-md.md | 200 |"), out)

    def test_a_url_row_is_unchanged(self):
        line = "| https://ex.com/a | sources/a.html | 200 | 9 | " + "a" * 64 + " |"
        self.assertEqual(M.public_source_row(line), line)


class Categories(unittest.TestCase):
    def category(self, kind, checkability, contradiction="no"):
        item = T.todo_row(row(), claim(kind, checkability), {"refs": []}, {"contradiction": contradiction, "refs": []})
        return item["category"]

    def test_the_table(self):
        for kind, chk, want in (("number", "A", "owner_number"), ("comparison", "C", "owner_number"),
                                ("capability", "A", "publish_artefact"), ("process", "A", "publish_artefact"), ("licence", "A", "publish_artefact"),
                                ("capability", "B", "product_gap"), ("process", "B", "product_gap"), ("licence", "B", "product_gap"),
                                ("status", "A", "copy"), ("status", "B", "copy"), ("conduct", "B", "copy"), ("capability", "C", "copy")):
            self.assertEqual(self.category(kind, chk), want, (kind, chk))

    def test_an_unverifiable_row_keeps_its_earlier_category(self):
        self.assertEqual(self.category("number", "B", "unverifiable"), "owner_number")
        self.assertEqual(self.category("capability", "B", "unverifiable"), "product_gap")
        self.assertEqual(self.category("process", "A", "unverifiable"), "publish_artefact")

    def test_an_unverifiable_process_claim_is_copy(self):
        self.assertEqual(self.category("process", "B", "unverifiable"), "copy")
        self.assertEqual(self.category("licence", "B", "unverifiable"), "copy")

    def test_every_kind_and_class_has_a_category(self):
        for kind in ("capability", "status", "number", "licence", "process", "conduct", "comparison"):
            for chk in "ABC":
                self.assertIn(self.category(kind, chk), T.CATEGORIES)

    def test_a_no_evidence_item_points_at_the_prove_refs(self):
        prove = {"refs": ["repo#not-found", {"ref": "sources/a.md#L1", "quote": "x"}]}
        got = T.todo_row(row(), claim(), prove, {"refs": ["sources/other.md#L9"]})
        self.assertEqual(got["refs"], ["repo#not-found", "sources/a.md#L1"])

    def test_only_rows_with_something_to_do(self):
        for verdict in ("EVIDENCED", "EVIDENCE PRIVATE"):
            self.assertIsNone(T.todo_row(row(verdict=verdict), claim(), {}, {}))
        self.assertIsNone(T.todo_row(row(withdrawn=True), claim(), {}, {}))


class Contradictions(unittest.TestCase):
    def item(self, disprove):
        return T.todo_row(row(verdict="CONTRADICTED"), claim(), {}, disprove)

    def test_both_sides_are_named(self):
        got = self.item({"sides": [{"ref": "sources/a.md#L1", "quote": "x"}, {"ref": "sources/b.md#L2", "quote": "y"}], "refs": []})
        self.assertEqual(got["category"], "copy")
        self.assertEqual(got["action"], "make sources/a.md#L1 and sources/b.md#L2 agree")
        self.assertEqual(got["refs"], ["sources/a.md#L1", "sources/b.md#L2"])

    def test_an_imported_row_uses_its_refs(self):
        got = self.item({"refs": ["sources/a.md#L1", "sources/b.md#L2", "sources/c.md#L3"]})
        self.assertEqual(got["action"], "make sources/a.md#L1 and sources/b.md#L2 agree")
        self.assertEqual(len(got["refs"]), 3)

    def test_one_ref_still_reads(self):
        self.assertEqual(self.item({"refs": ["sources/a.md#L1"]})["action"], "make the claim and sources/a.md#L1 agree")










if __name__ == "__main__":
    unittest.main()
