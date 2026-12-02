# SPDX-License-Identifier: Apache-2.0
"""D104 A: the breaker (askback draw / accept, the task tool's unit "breaker"). Every yes of the witness's judge, and
every can't-tell, is asked once more by another agent: list the claim's facts, name one the evidence does not show."""
import json
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import askback  # noqa: E402
import mcp_server  # noqa: E402
import test_session as TS  # noqa: E402

REF = {"ref": "sources/page.html#L1", "quote": "We build houses."}


def witness(cid, outcome, finding, record, superseded=""):
    line = {"claim_id": cid, "method": "judge.supports", "assertion": True, "outcome": outcome, "finding": finding,
            "statement": "", "record_id": record, "link": "", "public": False, "credits": 11, "observation_ids": [],
            "note": ""}
    if superseded:
        line["superseded"] = superseded
    return line


def jsonl(path, rows):
    pathlib.Path(path).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")


class Breaker(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.run = TS.make_run(self.root, n=5)
        ids = [TS.cid(i) for i in range(1, 6)]
        jsonl(self.run / "verdicts.jsonl", [{"id": i, "verdict": "EVIDENCED" if i != "C-004" else "CONTRADICTED"}
                                             for i in ids])
        jsonl(self.run / "prove.jsonl", [{"id": i, "evidence": "artefact", "refs": [REF], "note": "", "uncovered": []}
                                         for i in ids])
        jsonl(self.run / "witness.jsonl", [
            witness("C-001", "SUPPORTED", "judged-supported", "r1"),
            witness("C-002", "CANNOT_WITNESS", "judged-silent", "r2"),
            witness("C-003", "NOT_SUPPORTED", "judged-contradicted", "r3"),
            witness("C-004", "SUPPORTED", "judged-supported", "r4"),  # a contradiction's yes: not this question
            witness("C-005", "SUPPORTED", "judged-supported", "r5-old", superseded="another verdict"),
            {"claim_id": "C-005", "method": "quote.in-source", "outcome": "SUPPORTED", "record_id": "q5"},
        ])

    def tearDown(self):
        self._tmp.cleanup()

    def draw(self):
        code, out, err = TS.run_cli(["askback", "draw", self.run])
        self.assertEqual(code, 0, err)
        return json.loads(out)

    def accept(self, value):
        path = self.root / "breaker-report.json"
        path.write_text(json.dumps(value), encoding="utf-8")
        return TS.run_cli(["askback", "accept", self.run, path])

    def answer(self, rows):
        return {"rows": rows}

    def test_who_is_asked_what(self):
        line = self.draw()
        self.assertEqual(line["unit"], "breaker")
        self.assertEqual(line["ids"], ["C-001", "C-002"])
        items = [json.loads(x) for x in line["task"].split("\n\n", 2)[2].splitlines()]
        self.assertEqual([(i["id"], i["question"]) for i in items], [("C-001", "yes"), ("C-002", "missing")])
        self.assertEqual(items[0]["evidence"], [REF])
        self.assertEqual(items[0]["claim"], "Acme claim number 1.")
        self.assertTrue(line["task"].startswith(f"ARGUS-CLAIMS-BREAKER run={self.run.resolve()} lease={line['lease']}\n"))

    def test_the_header_only_is_the_first_line(self):
        code, out, err = TS.run_cli(["askback", "draw", self.run, "--header-only"])
        self.assertEqual(code, 0, err)
        line = json.loads(out)
        self.assertNotIn("task", line)
        self.assertNotIn("\n", line["header"])
        self.assertTrue(line["header"].startswith("ARGUS-CLAIMS-BREAKER "))

    def test_the_task_tool_gives_the_same_task(self):
        line = self.draw()
        server = mcp_server.Server(self.root, "source", None)
        text, error = server._task({"run": str(self.run.resolve()), "unit": "breaker", "lease": line["lease"]})
        self.assertFalse(error, text)
        self.assertEqual(text, line["task"])
        text, error = server._task({"run": str(self.run.resolve()), "unit": "breaker", "lease": "0" * 32})
        self.assertTrue(error)

    def test_a_yes_with_a_fact_not_shown_is_red(self):
        self.draw()
        code, out, err = self.accept(self.answer([
            {"id": "C-001", "facts": ["Acme builds houses.", "Acme has built since 1990."],
             "not_shown": "Acme has built since 1990.", "note": "No quote gives a year."},
            {"id": "C-002", "facts": ["Acme has 30 staff."], "not_shown": "Acme has 30 staff.", "note": "No count."}]))
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out), {"rows": 2, "red": 1, "missing": 1})
        rows = [json.loads(x) for x in (self.run / "askback" / "breaker.jsonl").read_text().splitlines()]
        self.assertEqual([(r["id"], r["question"], r["record_id"], r["not_shown"]) for r in rows],
                         [("C-001", "yes", "r1", "Acme has built since 1990."), ("C-002", "missing", "r2", "Acme has 30 staff.")])
        history = [json.loads(x) for x in (self.run / "askback" / "history.jsonl").read_text().splitlines()]
        self.assertEqual([(h["claim_id"], h["kind"]) for h in history], [("C-001", "breaker"), ("C-002", "breaker")])
        self.assertFalse(askback.lease_path(self.run).exists())
        self.assertEqual(self.draw(), {"unit": None})  # each record is asked once

    def test_a_new_witness_answer_is_asked_again(self):
        self.draw()
        code, _out, err = self.accept(self.answer([
            {"id": "C-001", "facts": ["a"], "not_shown": None, "note": ""},
            {"id": "C-002", "facts": ["b"], "not_shown": None, "note": ""}]))
        self.assertEqual(code, 0, err)
        with (self.run / "witness.jsonl").open("a", encoding="utf-8") as f:
            f.write(json.dumps(witness("C-002", "SUPPORTED", "judged-supported", "r2-new")) + "\n")
        self.assertEqual(self.draw()["ids"], ["C-002"])

    def test_answers_that_are_refused(self):
        good = {"id": "C-001", "facts": ["a"], "not_shown": None, "note": ""}
        other = {"id": "C-002", "facts": ["b"], "not_shown": None, "note": ""}
        cases = {
            "a row missing": [good],
            "a fact not in facts": [dict(good, not_shown="c"), other],
            "no facts": [dict(good, facts=[]), other],
            "a key too many": [dict(good, verdict="ok"), other],
            "an id not asked": [good, other, dict(good, id="C-003")],
            "an id twice": [good, other, good],
        }
        for name, rows in cases.items():
            with self.subTest(name=name):
                self.draw()
                code, _out, err = self.accept(self.answer(rows))
                self.assertEqual(code, 3, name)
                self.assertTrue(err.startswith("BREAKER_INVALID: "), err)
                self.assertFalse((self.run / "askback" / "breaker.jsonl").exists())

    def test_no_accept_without_a_draw(self):
        code, _out, err = self.accept(self.answer([]))
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("NOT_DRAWN: "), err)

    def test_no_draw_before_the_witness(self):
        (self.run / "witness.jsonl").unlink()
        code, _out, err = TS.run_cli(["askback", "draw", self.run])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("NOT_WITNESSED: "), err)

    def test_nothing_to_ask(self):
        jsonl(self.run / "witness.jsonl", [witness("C-003", "NOT_SUPPORTED", "judged-contradicted", "r3")])
        self.assertEqual(self.draw(), {"unit": None})


if __name__ == "__main__":
    unittest.main()
