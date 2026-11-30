# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/verdict.py, the one verdict rule (00-overview, R-05.1).

Golden counts are the PUBLISHED ones, read from the live onedroid.ai/evidence/onedroid.ai change log and the run
records (not computed by this code): a test that only re-checks our own arithmetic proves nothing.
"""
import contextlib
import importlib.util
import io
import itertools
import json
import os
import pathlib
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"
JUDGES = pathlib.Path(TOOLKIT).parent / "testdata" / "judge"


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


V = _load("verdict", "verdict.py")


def prove(evidence="none", note="n"):
    return {"evidence": evidence, "refs": ["x#L1"], "note": note}


def disprove(contradiction="no", note="n", confidence=None):
    row = {"contradiction": contradiction, "refs": ["x#L1"], "note": note}
    if confidence:
        row["confidence"] = confidence
    return row


class VerdictRule(unittest.TestCase):
    def test_contradiction_wins_over_artefact(self):
        r = V.verdict_row("C-001", prove("artefact"), disprove("yes", confidence="high"))
        self.assertEqual(r["verdict"], "CONTRADICTED")

    def test_artefact_is_evidenced(self):
        self.assertEqual(V.verdict_row("C-001", prove("artefact"), disprove("no"))["verdict"], "EVIDENCED")

    def test_restated_and_none_are_no_evidence(self):
        for ev in ("restated", "none"):
            self.assertEqual(V.verdict_row("C-001", prove(ev), disprove("unverifiable"))["verdict"],
                             "NO EVIDENCE PUBLISHED")

    def test_low_confidence_from_the_field(self):
        r = V.verdict_row("C-001", prove(), disprove("yes", confidence="low"))
        self.assertTrue(r["low_confidence"])
        self.assertEqual(r["rule"], "confidence-field")
        self.assertFalse(V.verdict_row("C-001", prove(), disprove("yes", confidence="medium"))["low_confidence"])

    def test_low_confidence_from_note_text_for_imported_runs(self):
        low = V.verdict_row("C-001", prove(), disprove("yes", note="Low confidence: reconcilable."), low_rule="note-text")
        self.assertTrue(low["low_confidence"])
        self.assertEqual(low["rule"], "note-text")
        for note in ("below the confidence bar", "we allow confidence", "low"):
            r = V.verdict_row("C-001", prove(), disprove("yes", note=note), low_rule="note-text")
            self.assertFalse(r["low_confidence"], note)

    def test_low_confidence_only_on_contradicted(self):
        r = V.verdict_row("C-001", prove("artefact"), disprove("no", confidence="low"))
        self.assertFalse(r["low_confidence"])

    def test_ruling_overrides_the_passes(self):
        r = V.verdict_row("C-006", prove("artefact"), disprove("no"),
                          ruling={"verdict": "NO EVIDENCE PUBLISHED", "note": "derived figure"})
        self.assertEqual(r["verdict"], "NO EVIDENCE PUBLISHED")
        self.assertTrue(r["ruled"])
        self.assertFalse(r["withdrawn"])

    def test_withdrawn_keeps_the_pass_verdict_but_is_flagged(self):
        r = V.verdict_row("C-042", prove(), disprove("yes", confidence="high"), ruling={"verdict": "WITHDRAWN", "note": "x"})
        self.assertTrue(r["withdrawn"])
        self.assertEqual(r["verdict"], "CONTRADICTED")

    def test_unknown_ruling_is_ignored(self):
        r = V.verdict_row("C-001", prove("artefact"), disprove("no"), ruling={"verdict": "TRUE"})
        self.assertEqual(r["verdict"], "EVIDENCED")
        self.assertFalse(r["ruled"])

    def test_bad_enum_is_rejected(self):
        with self.assertRaises(ValueError):
            V.verdict_row("C-001", prove("maybe"), disprove("no"))
        with self.assertRaises(ValueError):
            V.verdict_row("C-001", prove("none"), disprove("perhaps"))

    def test_missing_pass_row_is_never_defaulted(self):
        with self.assertRaises(V.MissingPassRow) as ctx:
            V.verdicts(["C-001", "C-002"], {"C-001": prove()}, {"C-001": disprove(), "C-002": disprove()})
        self.assertIn("C-002", str(ctx.exception))

    def test_counts_exclude_withdrawn(self):
        rows = V.verdicts(["C-001", "C-002", "C-003"],
                          {"C-001": prove("artefact"), "C-002": prove(), "C-003": prove()},
                          {"C-001": disprove(), "C-002": disprove("yes", confidence="low"), "C-003": disprove()},
                          judge={"C-003": {"verdict": "WITHDRAWN", "note": "x"}})
        c = V.counts(rows)
        self.assertEqual((c["EVIDENCED"], c["CONTRADICTED"], c["NO EVIDENCE PUBLISHED"], c["low"], c["total"],
                          c["withdrawn"]), (1, 1, 0, 1, 2, 1))


class PrivateEvidence(unittest.TestCase):
    """, 1 Nov: a word set by a record, never by a pass, in the order gen-evidence-page.py's verdict has it."""
    RECORD = {"holder": "Acme", "sha256": "b" * 64, "shown": "2026-11-01", "seen_by": "s"}

    def test_a_record_on_a_no_evidence_claim_gives_the_word(self):
        for ev in ("restated", "none"):
            r = V.verdict_row("C-001", prove(ev), disprove("unverifiable"), private=self.RECORD)
            self.assertEqual(r["verdict"], "EVIDENCE PRIVATE")

    def test_a_record_never_overrides_the_passes(self):
        self.assertEqual(V.verdict_row("C-001", prove("artefact"), disprove("no"), private=self.RECORD)["verdict"], "EVIDENCED")
        self.assertEqual(V.verdict_row("C-001", prove(), disprove("yes", confidence="high"), private=self.RECORD)["verdict"],
                         "CONTRADICTED")

    def test_a_ruling_comes_before_a_record(self):
        r = V.verdict_row("C-001", prove(), disprove(), ruling={"verdict": "NO EVIDENCE PUBLISHED"}, private=self.RECORD)
        self.assertEqual(r["verdict"], "NO EVIDENCE PUBLISHED")

    def test_counts_name_the_word_only_when_it_is_used(self):
        rows = V.verdicts(["C-001", "C-002"], {"C-001": prove(), "C-002": prove()}, {"C-001": disprove(), "C-002": disprove()})
        self.assertNotIn("EVIDENCE PRIVATE", V.counts(rows))
        rows = V.verdicts(["C-001", "C-002"], {"C-001": prove(), "C-002": prove()}, {"C-001": disprove(), "C-002": disprove()},
                          private={"C-002": self.RECORD})
        c = V.counts(rows)
        self.assertEqual((c["EVIDENCE PRIVATE"], c["NO EVIDENCE PUBLISHED"], c["total"]), (1, 1, 2))


    def test_load_run_reads_the_record_from_the_run_folder(self):
        with tempfile.TemporaryDirectory() as t:
            run = pathlib.Path(t)
            for name, row in (("claims.jsonl", {"id": "C-001"}), ("prove.jsonl", {"id": "C-001", **prove()}),
                              ("disprove.jsonl", {"id": "C-001", **disprove()})):
                (run / name).write_text(json.dumps(row) + "\n", encoding="utf-8")
            self.assertEqual(V.load_run(run)[0]["verdict"], "NO EVIDENCE PUBLISHED")
            (run / "private-evidence.json").write_text(json.dumps({"C-001": self.RECORD}), encoding="utf-8")
            self.assertEqual(V.load_run(run)[0]["verdict"], "EVIDENCE PRIVATE")


# (run folder, low-confidence rule, published total, E, C, low, N). Sources: the live change log on
# onedroid.ai/evidence/onedroid.ai (fetched 2026-10-29), HOLDOUT-orchestrator.md of r6, the 28 Oct product brief.
PUBLISHED = [
    ("onedroid-2026-10-27-rerun", 227, 78, 51, 41, 98),
    ("onedroid-2026-10-28", 510, 184, 34, None, 292),
    ("onedroid-2026-10-28-r4", 602, 239, 12, None, 351),
    ("onedroid-2026-10-28-r5", 629, 244, 4, 4, 381),
    ("onedroid-2026-10-28-r6", 629, 282, 10, 9, 337),
]










if __name__ == "__main__":
    unittest.main()
