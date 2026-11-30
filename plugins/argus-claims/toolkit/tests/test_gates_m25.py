# SPDX-License-Identifier: Apache-2.0
"""Mutation round 25: builder tests for gates.py's surviving mutants (mut25/survivors-gates_py.json): the holdout
gate's exact entry on a session run and the fingerprint of a file name that isn't UTF-8
. Each test names the survivor ids it was written for. In process: no child process, no deadline."""
import hashlib
import json
import os
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import gate  # noqa: E402
import gates  # noqa: E402
import test_cli as TC  # noqa: E402
from test_session import cid, read_json, run_cli, write_json  # noqa: E402

AGREE = [{"id": "C-001", "prove": ["artefact"], "disprove": ["no"]},
         {"id": "C-002", "prove": ["none"], "disprove": ["yes"]},
         {"id": "C-003", "prove": ["restated"], "disprove": ["no"]}]  # test_session.GatesMerge's: the synth's grades


class MutationTwentyFive(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.synth = TC.make_synth(self.root / "synth")  # front_door session; a clean run otherwise
        (self.synth / "checks.jsonl").write_text("".join(json.dumps({"id": cid(i), "types": [], "checks": []}) + "\n"
                                                         for i in range(1, 4)), encoding="utf-8")

    def tearDown(self):
        self._tmp.cleanup()

    def holdout(self, rows):
        (self.synth / "holdout.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")

    def gate(self):
        result = gates.run_gates(self.synth)
        return result["outcome"], {g["id"]: g for g in result["gates"]}["holdout"]

    def detail(self):  # gate.py's own words for a failing holdout (: "gate.py's holdout agreement")
        return gate.gate_holdout(self.synth, self.synth / "holdout.jsonl", "synth")[1]

    def test_m25_the_holdout_gate_entry_exactly(self):  # 3 4 5 10 11 12 13
        self.assertEqual(self.gate(), ("blocked", {
            "id": "holdout", "kind": "hard", "result": "fail", "numbers": {}, "failing_ids": [],
            "detail": "no holdout.jsonl: a session run can't be published without one"}))
        self.holdout(AGREE)
        self.assertEqual(self.gate(), ("pass", {
            "id": "holdout", "kind": "soft", "result": "pass", "numbers": {"rows": 3, "left_out": 0, "disagreements": 0},
            "failing_ids": [], "detail": ""}))
        self.holdout([AGREE[0], {**AGREE[1], "disprove": ["no"]}, AGREE[2]])
        self.assertEqual(self.gate(), ("needs-acknowledgement", {
            "id": "holdout", "kind": "soft", "result": "fail", "numbers": {"rows": 3, "left_out": 0, "disagreements": 1},
            "failing_ids": ["C-002"], "detail": self.detail()}))
        self.holdout(AGREE[1:])  # a drawn id left out: no holdout, so hard
        self.assertEqual(self.gate(), ("blocked", {
            "id": "holdout", "kind": "hard", "result": "fail", "numbers": {"rows": 2, "left_out": 1, "disagreements": 0},
            "failing_ids": ["C-001"], "detail": self.detail()}))
        self.assertTrue(self.detail())

    def test_m25_a_holdout_that_does_not_read_is_a_hard_fail(self):  # 8 9 15 16 17
        for name, data in (("not JSON", b"{broken\n"), ("not UTF-8", b'{"id": "C-001\xff"}\n')):
            with self.subTest(name):
                (self.synth / "holdout.jsonl").write_bytes(data)
                try:
                    gate.jsonl(self.synth / "holdout.jsonl")
                except ValueError as exc:  # JSONDecodeError, UnicodeDecodeError
                    detail = f"{type(exc).__name__}: {exc}"
                self.assertEqual(self.gate(), ("blocked", {
                    "id": "holdout", "kind": "hard", "result": "fail", "numbers": {}, "failing_ids": [],
                    "detail": detail}))

    def test_m25_the_holdout_gate_after_an_assertion_failed(self):  # 14 18 19 21
        (self.synth / "prove.jsonl").write_text("", encoding="utf-8")  # A1 fails
        not_run = {"id": "holdout", "result": "n/a", "numbers": {}, "failing_ids": [],
                   "detail": "not run: an assertion failed"}
        self.assertEqual(self.gate(), ("blocked", {**not_run, "kind": "hard"}))  # no holdout.jsonl: hard
        self.holdout(AGREE)
        self.assertEqual(self.gate(), ("blocked", {**not_run, "kind": "soft"}))  # holdout.jsonl there: soft

    def test_m25_a_lock_or_temp_file_after_gates_leaves_merge_going(self):
        # a lock a later command takes, a temp file a crash leaves behind: neither is a gate input, so gates.json stays
        # current (round 25r G 1-4: .locks and .tmp are skipped as names starting with ".", gates.py line 623)
        meta = read_json(self.synth / "run.json")
        write_json(self.synth / "run.json", {**meta, "front_door": "service"})  # merge needs gates that pass
        self.assertEqual(run_cli(["gates", self.synth])[0], 0)
        for rel in (".locks/session.lock", ".locks/model-calls.lock", ".tmp/prove.jsonl.4242.140000000000"):
            path = self.synth / rel
            path.parent.mkdir(exist_ok=True)
            path.write_bytes(b"left behind")
        code, _out, err = run_cli(["merge", self.synth])
        self.assertEqual((code, err), (0, ""))
        self.assertTrue((self.synth / "report.md").is_file())

    def test_m25_a_file_name_that_is_not_utf8_is_fingerprinted(self):  # 20
        before = gates.inputs_sha256(self.synth)
        name = os.fsencode(str(self.synth)) + b"/notes-\xff.txt"  # os.walk gives it back as "notes-\udcff.txt"
        with open(name, "wb") as fh:
            fh.write(b"a note")
        after = gates.inputs_sha256(self.synth)
        self.assertNotEqual(after, before)
        h = hashlib.sha256()  # 's scheme, the name's own bytes
        for rel, path in sorted((p.relative_to(self.synth).as_posix(), p) for p in self.synth.rglob("*") if p.is_file()):
            h.update(os.fsencode(rel) + b"\0" + path.read_bytes() + b"\0")
        self.assertEqual(after, h.hexdigest())


if __name__ == "__main__":
    unittest.main()
