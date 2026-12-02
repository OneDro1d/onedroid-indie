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
            witness("C-002", "NOT_SUPPORTED", "judged-silent", "r2"),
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

    def test_a_cannot_witness_is_asked_what_is_missing(self):
        jsonl(self.run / "witness.jsonl", [witness("C-001", "CANNOT_WITNESS", "", "r1")])
        line = self.draw()
        self.assertEqual(line["ids"], ["C-001"])
        self.assertIn('"question": "missing"', line["task"])

    def test_nothing_to_ask(self):
        jsonl(self.run / "witness.jsonl", [witness("C-003", "NOT_SUPPORTED", "judged-contradicted", "r3")])
        self.assertEqual(self.draw(), {"unit": None})


class Revise(unittest.TestCase):
    """D104 A: a can't-tell goes back to its author with what is missing, once; the claim as written stands."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.run = TS.make_run(self.root, n=3)
        ids = [TS.cid(i) for i in range(1, 4)]
        jsonl(self.run / "verdicts.jsonl", [{"id": i, "verdict": "EVIDENCED"} for i in ids])
        jsonl(self.run / "prove.jsonl", [{"id": i, "evidence": "artefact", "refs": [REF], "note": "", "uncovered": []}
                                         for i in ids])
        jsonl(self.run / "witness.jsonl", [witness("C-001", "CANNOT_WITNESS", "judged-silent", "r1"),
                                           witness("C-002", "CANNOT_WITNESS", "judged-silent", "r2"),
                                           witness("C-003", "SUPPORTED", "judged-supported", "r3")])
        (self.run / "askback").mkdir()
        jsonl(self.run / "askback" / "breaker.jsonl", [
            {"id": "C-001", "question": "missing", "record_id": "r1", "facts": ["a", "since 1990"],
             "not_shown": "since 1990", "note": ""},
            {"id": "C-002", "question": "missing", "record_id": "r2", "facts": ["b"], "not_shown": None, "note": ""},
            {"id": "C-003", "question": "yes", "record_id": "r3", "facts": ["c"], "not_shown": "c", "note": ""}])

    def tearDown(self):
        self._tmp.cleanup()

    def draw(self):
        code, out, err = TS.run_cli(["revise", "draw", self.run])
        self.assertEqual(code, 0, err)
        return json.loads(out)

    def accept(self, rows):
        path = self.root / "revise-report.json"
        path.write_text(json.dumps({"rows": rows}), encoding="utf-8")
        return TS.run_cli(["revise", "accept", self.run, path])

    def row(self, **kw):
        return {"id": "C-001", "action": "unproven", "facts": [], "refs": [], "wording": None, "note": "Looked.", **kw}

    def test_only_a_cant_tell_with_a_missing_fact_goes_back(self):
        line = self.draw()
        self.assertEqual(line["ids"], ["C-001"])
        item = json.loads(line["task"].split("\n\n", 2)[2].splitlines()[0])
        self.assertEqual(item["missing"], "since 1990")
        self.assertEqual(item["evidence"], [REF])
        self.assertTrue(line["task"].startswith(f"ARGUS-CLAIMS-REVISE run={self.run.resolve()} "))

    def test_a_split_is_checked_and_its_facts_go_to_the_witness_and_the_breaker(self):
        self.draw()
        facts = [{"fact": "Acme builds houses.", "refs": [REF]},
                 {"fact": "Acme has built since 1990.", "refs": [{"ref": "sources/page.html#L2", "quote": "Since 1990."}]}]
        code, out, err = self.accept([self.row(action="split", facts=facts, note="Two facts.")])
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["split"], 1)
        rev = askback.revisions(self.run)["C-001"]
        self.assertEqual([f["fact"] for f in rev["facts"]], ["Acme builds houses.", "Acme has built since 1990."])
        history = [json.loads(x) for x in (self.run / "askback" / "history.jsonl").read_text().splitlines()]
        self.assertEqual(history[-1]["kind"], "revision")
        self.assertEqual(history[-1]["facts"], ["Acme builds houses.", "Acme has built since 1990."])
        self.assertEqual(self.draw(), {"unit": None})  # one round a claim
        judged = askback.judged_claims(self.run, askback._by_id(self.run / "verdicts.jsonl"),
                                       askback._by_id(self.run / "prove.jsonl"))
        self.assertIn(("C-001.2", "Acme has built since 1990.", [{"ref": "sources/page.html#L2", "quote": "Since 1990."}]),
                      judged)
        with (self.run / "witness.jsonl").open("a", encoding="utf-8") as f:
            f.write(json.dumps(witness("C-001.2", "SUPPORTED", "judged-supported", "r12")) + "\n")
        code, out, err = TS.run_cli(["askback", "draw", self.run])
        self.assertEqual(code, 0, err)
        self.assertIn("C-001.2", json.loads(out)["ids"])

    def test_added_evidence_joins_the_claims_references(self):
        self.draw()
        new = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
        code, _out, err = self.accept([self.row(action="evidence", refs=[new], note="Line 2.")])
        self.assertEqual(code, 0, err)
        judged = dict((cid, refs) for cid, _w, refs in askback.judged_claims(
            self.run, askback._by_id(self.run / "verdicts.jsonl"), askback._by_id(self.run / "prove.jsonl")))
        self.assertEqual(judged["C-001"], [REF, new])

    def test_a_proposal_never_replaces_the_claim(self):
        self.draw()
        code, _out, err = self.accept([self.row(action="propose", wording="Acme builds houses.", note="Weaker.")])
        self.assertEqual(code, 0, err)
        judged = {cid: w for cid, w, _r in askback.judged_claims(
            self.run, askback._by_id(self.run / "verdicts.jsonl"), askback._by_id(self.run / "prove.jsonl"))}
        self.assertEqual(judged["C-001"], "Acme claim number 1.")
        history = [json.loads(x) for x in (self.run / "askback" / "history.jsonl").read_text().splitlines()]
        self.assertEqual((history[-1]["kind"], history[-1]["wording"]), ("proposal", "Acme builds houses."))

    def test_answers_that_are_refused(self):
        bad_quote = {"ref": "sources/page.html#L1", "quote": "Since 1990."}
        own = {"ref": "sources/page.html#L1", "quote": "Acme claim number 1."}
        cases = {
            "a quote not at its place": self.row(action="evidence", refs=[bad_quote]),
            "no new reference": self.row(action="evidence", refs=[REF]),
            "a split of one fact": self.row(action="split", facts=[{"fact": "x", "refs": [REF]}]),
            "a split fact with no reference": self.row(action="split", facts=[{"fact": "x", "refs": []},
                                                                              {"fact": "y", "refs": [REF]}]),
            "a proposal of the same words": self.row(action="propose", wording="Acme claim number 1."),
            "an unknown action": self.row(action="weaken"),
            "a split that also rewords": self.row(action="split", wording="x",
                                                  facts=[{"fact": "x", "refs": [REF]}, {"fact": "y", "refs": [REF]}]),
            "no note": self.row(note=""),
            "a fact backed only by its own sentence": self.row(action="split", facts=[
                {"fact": "We build houses.", "refs": [REF]},
                {"fact": "Since 1990.", "refs": [{"ref": "sources/page.html#L2", "quote": "Since 1990."}]}]),
        }
        for name, row in cases.items():
            with self.subTest(name=name):
                self.draw()
                code, _out, err = self.accept([row])
                self.assertEqual(code, 3, (name, err))
                self.assertTrue(err.startswith("REVISE_INVALID: "), err)
                self.assertFalse((self.run / "askback" / "revised.jsonl").exists())
        del own

    def test_no_accept_without_a_draw(self):
        code, _out, err = self.accept([self.row()])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("NOT_DRAWN: "), err)

    def test_the_task_tool_gives_the_reviser_its_task_and_its_tools(self):
        line = self.draw()
        server = mcp_server.Server(self.root, "source", None)
        ids = {"run": str(self.run.resolve()), "unit": "revise", "lease": line["lease"]}
        text, error = server._task(ids)
        self.assertFalse(error, text)
        self.assertEqual(text, line["task"])
        self.assertIsNotNone(mcp_server._lease(self.run.resolve(), "revise", line["lease"], askback.S._now()))


if __name__ == "__main__":
    unittest.main()
