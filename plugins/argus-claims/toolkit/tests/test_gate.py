# SPDX-License-Identifier: Apache-2.0
"""Tests for gate.py, fixture-only.

    python3 -I -m unittest discover -s toolkit/tests -v
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import pathlib
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLS = os.path.dirname(HERE)
spec = importlib.util.spec_from_file_location("gate", os.path.join(TOOLS, "gate.py"))
G = importlib.util.module_from_spec(spec)
spec.loader.exec_module(G)


def write_jsonl(path, rows):
    path.write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")


def make_run(root, status="kept"):
    root.mkdir(parents=True, exist_ok=True)
    (root / "sources").mkdir()
    body = b"page text\n"
    (root / "sources" / "a.md").write_bytes(body)
    (root / "sources.sha256").write_text(hashlib.sha256(body).hexdigest() + "  sources/a.md\n", encoding="utf-8")
    (root / "run.json").write_text(json.dumps({"publisher": "P", "domain": "p.example", "hosts": ["p.example"],
                                               "fetched_at": "2026-11-01T00:00:00Z"}), encoding="utf-8")
    ids = ["C-001", "C-002"]
    write_jsonl(root / "claims.jsonl", [{"id": i, "claim": "x", "status": status} for i in ids])
    write_jsonl(root / "checks.jsonl", [{"id": i} for i in ids])
    write_jsonl(root / "prove.jsonl", [{"id": "C-001", "evidence": "artefact", "refs": ["sources/a.md#L1"], "note": "n"},
                                       {"id": "C-002", "evidence": "none", "refs": [], "note": "n"}])
    write_jsonl(root / "disprove.jsonl", [{"id": "C-001", "contradiction": "no", "refs": ["sources/a.md#L1"], "note": "n"},
                                          {"id": "C-002", "contradiction": "unverifiable", "refs": [], "note": "n"}])
    write_jsonl(root / "holdout.jsonl", [{"id": "C-001", "prove": ["artefact"], "disprove": ["no"]}, {"id": "C-002", "prove": ["none"]}])
    return root


def run_check(run, holdout=True, previous=None, seed="seed"):
    out = io.StringIO()
    with contextlib.redirect_stdout(out):
        code = G.check(run, run / "holdout.jsonl" if holdout else None, previous, seed)
    return code, out.getvalue()


class GateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)
        self.run_dir = make_run(self.root / "run")

    def assertFails(self, name, **kw):
        code, out = run_check(self.run_dir, **kw)
        self.assertEqual(code, 1, out)
        self.assertIn("FAIL " + name, out)

    def test_clean_run_passes_and_prints_hashes(self):
        code, out = run_check(self.run_dir)
        self.assertEqual(code, 0, out)
        self.assertIn("ALL GATES PASSED", out)
        self.assertIn(G.sha(self.run_dir / "prove.jsonl") + "  prove.jsonl", out)

    def test_no_holdout_fails(self):
        self.assertFails("holdout agreement", holdout=False)

    def test_holdout_disagreement_fails(self):
        write_jsonl(self.run_dir / "holdout.jsonl", [{"id": "C-001", "prove": ["restated"]}, {"id": "C-002"}])
        self.assertFails("holdout agreement")

    def test_holdout_accepts_listed_alternatives(self):
        write_jsonl(self.run_dir / "holdout.jsonl", [{"id": "C-001", "disprove": ["yes", "no"]}, {"id": "C-002"}])
        self.assertEqual(run_check(self.run_dir)[0], 0)

    def test_holdout_leaving_out_a_drawn_id_fails(self):
        write_jsonl(self.run_dir / "holdout.jsonl", [{"id": "C-001"}])
        self.assertFails("holdout agreement")

    def test_drawn_id_check_can_be_skipped_for_old_records(self):
        write_jsonl(self.run_dir / "holdout.jsonl", [{"id": "C-001"}])
        code, out = run_check(self.run_dir, seed=None)
        self.assertEqual(code, 0, out)
        self.assertIn("drawn ids not checked", out)

    def test_missing_id_in_a_pass_fails(self):
        write_jsonl(self.run_dir / "disprove.jsonl", [{"id": "C-001", "contradiction": "no", "refs": ["r"], "note": "n"}])
        self.assertFails("disprove ids")

    def test_reordered_pass_fails(self):
        rows = G.jsonl(self.run_dir / "prove.jsonl")
        write_jsonl(self.run_dir / "prove.jsonl", list(reversed(rows)))
        self.assertFails("prove ids")

    def test_duplicate_claim_id_fails(self):
        write_jsonl(self.run_dir / "claims.jsonl", [{"id": "C-001"}, {"id": "C-001"}])
        self.assertFails("claims ids")

    def test_verdict_word_outside_the_set_fails(self):
        rows = G.jsonl(self.run_dir / "prove.jsonl")
        rows[0]["evidence"] = "true"
        write_jsonl(self.run_dir / "prove.jsonl", rows)
        self.assertFails("prove grades")

    def test_grade_without_refs_fails(self):
        rows = G.jsonl(self.run_dir / "disprove.jsonl")
        rows[0]["refs"] = []
        write_jsonl(self.run_dir / "disprove.jsonl", rows)
        self.assertFails("disprove grades")

    def test_changed_source_fails(self):
        (self.run_dir / "sources" / "a.md").write_bytes(b"edited\n")
        self.assertFails("sources hashes")

    def test_unlisted_source_fails(self):
        (self.run_dir / "sources" / "b.md").write_bytes(b"extra\n")
        self.assertFails("sources hashes")

    def test_missing_pass_file_fails_without_crashing(self):
        (self.run_dir / "prove.jsonl").unlink()
        self.assertFails("prove ids")

    def test_carried_ids_pass_against_previous(self):
        prev = make_run(self.root / "prev")
        self.assertEqual(run_check(self.run_dir, previous=prev)[0], 0)

    def test_new_status_on_a_used_id_fails(self):
        prev = make_run(self.root / "prev")
        run = make_run(self.root / "next", status="new")
        code, out = run_check(run, previous=prev)
        self.assertEqual(code, 1)
        self.assertIn("FAIL carried ids", out)

    def test_draw_is_repeatable(self):
        first, second = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(first):
            self.assertEqual(G.draw(self.run_dir, 1, "seed"), 0)
        with contextlib.redirect_stdout(second):
            G.draw(self.run_dir, 1, "seed")
        self.assertEqual(first.getvalue(), second.getvalue())

    def test_draw_refused_before_both_passes_are_merged(self):
        (self.run_dir / "disprove.jsonl").unlink()
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(G.draw(self.run_dir, 1, "seed"), 2)
        self.assertIn("refused", out.getvalue())

    def test_draw_seed_defaults_to_the_run_directory_name(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(G.main(["draw", str(self.run_dir), "--n", "1"]), 0)
        self.assertEqual(out.getvalue().strip(), G.drawn_ids(self.run_dir, 1, "run")[0])


if __name__ == "__main__":
    unittest.main()
