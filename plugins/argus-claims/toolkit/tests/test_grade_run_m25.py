# SPDX-License-Identifier: Apache-2.0
"""Mutation round 25: builder tests for grade_run.py's surviving mutants (mut25/survivors-grade_run_py.json): the
append-once key (review 15 round 2 #01), the ledgers units reads, and the pass files. Each test names the
survivor ids it was written for. In process: no child process, no deadline."""
import json
import os
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import grade_run  # noqa: E402
from test_session import MODEL, cid, make_run, rows_for  # noqa: E402

KEY = ("pass", "unit", "attempt", "turn")


def call(**fields):
    """One model-calls.jsonl record as the session door writes it (session._record)."""
    rec = {"pass": "prove", "unit": "b001", "attempt": 1, "turn": 1, "model_requested": MODEL, "model_served": MODEL,
           "request_id": "req_1", "input_tokens": 12, "output_tokens": 78, "cost_usd": None, "stop_reason": "end_turn",
           "latency_ms": None, "prompt_sha256": "0" * 64, "status": "ok"}
    rec.update(fields)
    return rec


class MutationTwentyFive(unittest.TestCase):
    N = 31

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.run = make_run(self.root, n=self.N)
        self.calls = self.run / "model-calls.jsonl"
        self.ids = [cid(i) for i in range(1, self.N + 1)]

    def tearDown(self):
        self._tmp.cleanup()

    def stored(self):
        return [tuple(json.loads(x)[k] for k in KEY) for x in self.calls.read_text(encoding="utf-8").splitlines()]

    # the append-once key: (pass, unit, attempt, turn) ----------------------------------------------------------------

    def test_m25_rows_that_differ_in_one_key_field_are_both_stored(self):  # 13 14 15 16 17 18
        first = call()
        for field, value in (("pass", "disprove"), ("unit", "b002"), ("attempt", 2)):
            other = call(**{field: value})
            for how in ("one append each", "one append together"):
                with self.subTest(field=field, how=how):
                    if self.calls.exists():
                        self.calls.unlink()
                    if how == "one append each":
                        grade_run.append_calls(self.run, "acme-r1", [first], once=True)
                        grade_run.append_calls(self.run, "acme-r1", [other], once=True)
                    else:
                        grade_run.append_calls(self.run, "acme-r1", [first, other], once=True)
                    self.assertEqual(self.stored(), [tuple(first[k] for k in KEY), tuple(other[k] for k in KEY)])

    def test_m25_a_row_twice_in_one_append_is_stored_once(self):  # 10
        grade_run.append_calls(self.run, "acme-r1", [call(), call(), call(turn=2)], once=True)
        self.assertEqual(self.stored(), [("prove", "b001", 1, 1), ("prove", "b001", 1, 2)])

    def test_m25_a_stored_line_that_cannot_be_a_key_counts_for_nothing(self):  # 5 12
        odd = json.dumps({"pass": "prove", "unit": ["b001"], "attempt": 1, "turn": 1})  # a hand-edited row: no key
        deep = "[" * 100000 + "]" * 100000  # json.loads raises RecursionError on it
        self.calls.write_text(odd + "\n" + deep + "\n", encoding="utf-8")
        grade_run.append_calls(self.run, "acme-r1", [call()], once=True)
        lines = self.calls.read_text(encoding="utf-8").splitlines()
        self.assertEqual(lines[:2], [odd, deep])
        self.assertEqual(len(lines), 3)
        self.assertEqual(tuple(json.loads(lines[2])[k] for k in KEY), ("prove", "b001", 1, 1))

    def test_m25_nothing_to_append_touches_nothing(self):  # 6
        torn = b'{"pass": "prove", "unit": "b001", "attem'
        self.calls.write_bytes(torn)
        self.assertFalse((self.run / ".locks").exists())
        for once in (False, True):
            grade_run.append_calls(self.run, "acme-r1", [], once=once)
        self.assertEqual(self.calls.read_bytes(), torn)  # not even the torn tail is mended: nothing was appended
        self.assertFalse((self.run / ".locks").exists())  # and no lock was taken

    # units: reading the ledgers ----------------------------------------------------------------------------------------

    def test_m25_a_unit_with_rows_is_done_even_after_a_split(self):  # 9 7
        batch = self.ids[:15]
        ledger = {"unit": "b001", "ids": batch, "attempts": [{"attempt": 1, "outcome": "split"},
                                                             {"attempt": 2, "outcome": "ok"}],
                  "rows": rows_for("prove", batch)}
        grade_run._save_ledger(self.run, "prove", "b001", ledger)
        path = self.run / "grade" / "prove" / "b001.json"
        before = (path.read_bytes(), os.stat(path).st_ino)
        got = grade_run.units(self.run, self.ids)
        self.assertEqual(got[("prove", "b001")], ledger)
        self.assertNotIn(("prove", "b001.1"), got)  # a unit with rows has no halves to grade
        self.assertEqual((path.read_bytes(), os.stat(path).st_ino), before)
        self.assertEqual(grade_run.units(self.run, self.ids)[("prove", "b001")], ledger)  # and it still reads

    def test_m25_reading_a_split_unit_writes_nothing(self):  # 11
        batch = self.ids[:15]
        grade_run._save_ledger(self.run, "prove", "b001", {"unit": "b001", "ids": batch, "attempts": [
            {"attempt": 1, "outcome": "split"}], "into": ["b001.1", "b001.2"]})
        path = self.run / "grade" / "prove" / "b001.json"
        before = (path.read_bytes(), os.stat(path).st_ino, os.stat(path).st_mtime_ns)
        got = grade_run.units(self.run, self.ids)
        self.assertEqual([u for k, u in got if k == "prove"][:3], ["b001", "b001.1", "b001.2"])
        self.assertEqual((path.read_bytes(), os.stat(path).st_ino, os.stat(path).st_mtime_ns), before)

    # the pass files ------------------------------------------------------------------------------------------------------

    def test_m25_pass_files_are_written_only_when_the_rows_are_the_claims(self):  # 8
        ids = [cid(1), cid(2)]
        cases = {"a claim without a row": rows_for("prove", [cid(1)]),
                 "a row for no claim": rows_for("prove", [cid(1), cid(2), cid(3)])}
        for name, rows in cases.items():
            with self.subTest(name):
                ledgers = {("prove", "b001"): {"rows": rows}, ("disprove", "b001"): {"rows": rows_for("disprove", ids)}}
                with self.assertRaisesRegex(ValueError, r"\Aprove: the stored rows don't cover the claims\Z"):
                    grade_run.write_pass_files(self.run, ids, ledgers)
                self.assertFalse((self.run / "prove.jsonl").exists())


if __name__ == "__main__":
    unittest.main()
