# SPDX-License-Identifier: Apache-2.0
"""Tests for the derived to_judge key on verdict rows: which rows go to the witness's judge.

to_judge = verdict in (EVIDENCED, CONTRADICTED) and not withdrawn and (ruled or not low_confidence).
It lives on verdict rows only, never on the public register. All data here is made up.
"""
import hashlib
import importlib.util
import json
import os
import pathlib
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


V = _load("verdict", "verdict.py")
M = _load("merge_run", "merge_run.py")

PRIVATE = {"holder": "Example Co", "sha256": "b" * 64, "shown": "2026-01-02", "seen_by": "a reviewer"}
NOTE_LINE = "low-confidence contradiction, not for the witness's judge"


def prove(evidence):
    return {"evidence": evidence, "refs": ["sources/a.md#L1"], "note": "p"}


def disprove(contradiction, confidence=None):
    row = {"contradiction": contradiction, "refs": ["sources/a.md#L1"], "note": "d"}
    if confidence:
        row["confidence"] = confidence
    return row


def row(evidence, contradiction, confidence=None, ruling=None, private=None):
    return V.verdict_row("C-001", prove(evidence), disprove(contradiction, confidence), ruling=ruling, private=private)


class ToJudge(unittest.TestCase):
    def check(self, r, verdict, low, to_judge):
        self.assertEqual((r["verdict"], r["low_confidence"], r["to_judge"]), (verdict, low, to_judge))
        self.assertIsInstance(r["to_judge"], bool)

    def test_case01_artefact_low_contradiction_unruled(self):
        r = row("artefact", "yes", "low")
        self.check(r, "CONTRADICTED", True, False)
        self.assertNotEqual(r["verdict"], "EVIDENCED")

    def test_case02_restated_low_contradiction_unruled(self):
        self.check(row("restated", "yes", "low"), "CONTRADICTED", True, False)

    def test_case03_private_low_contradiction_unruled(self):
        r = row("none", "yes", "low", private=PRIVATE)
        self.check(r, "CONTRADICTED", True, False)
        self.assertNotEqual(r["verdict"], "EVIDENCE PRIVATE")

    def test_case04_low_contradiction_ruled_contradicted(self):
        self.check(row("artefact", "yes", "low", ruling={"verdict": "CONTRADICTED"}), "CONTRADICTED", True, True)

    def test_case05_artefact_no_contradiction(self):
        self.check(row("artefact", "no"), "EVIDENCED", False, True)

    def test_case06_high_contradiction(self):
        self.check(row("artefact", "yes", "high"), "CONTRADICTED", False, True)

    def test_case07_restated_no_contradiction(self):
        self.check(row("restated", "no"), "NO EVIDENCE PUBLISHED", False, False)

    def test_case08_private_no_contradiction(self):
        self.check(row("none", "no", private=PRIVATE), "EVIDENCE PRIVATE", False, False)

    def test_case09_withdrawn(self):
        r = row("artefact", "no", ruling={"verdict": V.WITHDRAWN})
        self.assertTrue(r["withdrawn"])
        self.assertEqual(r["verdict"], "EVIDENCED")
        self.assertFalse(r["to_judge"])

    def test_case10_low_contradiction_ruled_no_evidence(self):
        r = row("artefact", "yes", "low", ruling={"verdict": "NO EVIDENCE PUBLISHED"})
        self.assertEqual(r["verdict"], "NO EVIDENCE PUBLISHED")
        self.assertFalse(r["to_judge"])

    def test_case11_ruled_evidenced(self):
        r = row("artefact", "no", ruling={"verdict": "EVIDENCED"})
        self.assertEqual(r["verdict"], "EVIDENCED")
        self.assertTrue(r["to_judge"])

    def test_to_judge_is_always_true_or_false(self):
        # A missing or null value would be read downstream as an old run or as "not sent", so every row written
        # must carry a real boolean, whatever the grades, confidence, ruling, record or low-confidence rule.
        rulings = [None, {}, {"verdict": V.WITHDRAWN}] + [{"verdict": v} for v in V.VERDICTS]
        n = 0
        for low_rule in sorted(V.LOW_RULES):
            for evidence in V.PROVE_GRADES:
                for contradiction in V.DISPROVE_GRADES:
                    for confidence in (None, "low", "high"):
                        for ruling in rulings:
                            for private in (None, PRIVATE):
                                for uncovered in (None, [], ["No token"]):
                                    d = disprove(contradiction, confidence)
                                    p = prove(evidence)
                                    if uncovered is not None:
                                        p["uncovered"] = uncovered
                                    r = V.verdict_row("C-001", p, d, ruling=ruling, low_rule=low_rule,
                                                      private=private)
                                    case = (low_rule, evidence, contradiction, confidence, ruling, private, uncovered)
                                    self.assertIn("to_judge", r)
                                    self.assertIs(type(r["to_judge"]), bool, case)
                                    self.assertIn("partial", r)
                                    self.assertIs(type(r["partial"]), bool, case)
                                    n += 1
        self.assertGreater(n, 100)


def _tiny_run(d):
    """A made-up run of three claims: C-001 case 1, C-002 case 4, C-003 case 6."""
    d = pathlib.Path(d)
    (d / "sources").mkdir(parents=True)
    page = b"Example page.\n"
    (d / "sources" / "a.md").write_bytes(page)
    sha = hashlib.sha256(page).hexdigest()
    (d / "sources.sha256").write_text(f"{sha}  sources/a.md\n", encoding="utf-8")
    (d / "claims.md").write_text("| Source URL | Local file | HTTP | Bytes | sha256 |\n|---|---|---|---|---|\n"
                                 f"| https://example.com/ | sources/a.md | 200 | {len(page)} | {sha} |\n", encoding="utf-8")
    (d / "run.json").write_text(json.dumps({"publisher": "Example", "fetched_at": "2026-01-01T00:00:00Z",
                                            "domain": "example.com", "hosts": ["example.com"]}), encoding="utf-8")
    ids = ("C-001", "C-002", "C-003")
    claims = [{"id": c, "claim": f"claim {c}", "kind": "status", "checkability": "A",
               "sources": [{"url": "https://example.com/", "locator": "sources/a.md L1"}]} for c in ids]
    proves = [dict(prove("artefact"), id=c) for c in ids]
    disproves = [dict(disprove("yes", "low"), id="C-001", note="note one"),
                 dict(disprove("yes", "low"), id="C-002", note="note two"),
                 dict(disprove("yes", "high"), id="C-003", note="note three")]
    for name, rows in (("claims.jsonl", claims), ("prove.jsonl", proves), ("disprove.jsonl", disproves)):
        (d / name).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
    (d / "judge.json").write_text(json.dumps({"C-002": {"verdict": "CONTRADICTED", "note": "kept"}}), encoding="utf-8")
    return d


class MergeAndReport(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.run_dir = _tiny_run(pathlib.Path(self.tmp.name) / "run")
        self.out = pathlib.Path(self.tmp.name) / "out"
        self.out.mkdir()
        M.merge_run(self.run_dir, self.out, "r-test", "example.com")

    def lines(self, name):
        return [json.loads(l) for l in (self.out / name).read_text(encoding="utf-8").splitlines() if l.strip()]

    def test_case12_verdict_rows_carry_to_judge_register_rows_do_not(self):
        verdicts = {r["id"]: r["to_judge"] for r in self.lines("verdicts.jsonl")}
        self.assertEqual(verdicts, {"C-001": False, "C-002": True, "C-003": True})
        for v in verdicts.values():
            self.assertIs(type(v), bool)  # written as JSON true/false, never null or 0/1
        register = self.lines("register.jsonl")
        self.assertEqual(len(register), 3)
        for r in register:
            self.assertNotIn("to_judge", r)

    def test_case13_report_marks_only_the_unruled_low_contradiction(self):
        lines = (self.out / "report.md").read_text(encoding="utf-8").splitlines()
        by_id = {cid: [l for l in lines if l.startswith(f"| {cid} |")] for cid in ("C-001", "C-002", "C-003")}
        for cid, found in by_id.items():
            self.assertEqual(len(found), 1, cid)
        self.assertIn(NOTE_LINE, by_id["C-001"][0])
        self.assertIn("note one", by_id["C-001"][0])
        self.assertNotIn(NOTE_LINE, by_id["C-002"][0])
        self.assertNotIn(NOTE_LINE, by_id["C-003"][0])


if __name__ == "__main__":
    unittest.main()
