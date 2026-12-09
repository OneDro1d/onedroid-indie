# SPDX-License-Identifier: Apache-2.0
"""D104 A: the breaker (askback draw / accept, the task tool's unit "breaker"). Every yes of the witness's judge, and
every can't-tell, is asked once more by another agent: list the claim's facts, name one the evidence does not show."""
import io
import json
import os
import pathlib
import re
import sys
import tempfile
import unittest
from unittest import mock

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


def register_row(cid, verdict="evidenced"):
    return {"schema": "argus-claims/register@1", "run_id": "a-test", "domain": "example.com", "id": cid,
            "text": f"Claim {cid}.", "source": "https://example.com/", "locator": "sources/page.html L1",
            "sha256": "0" * 64, "verdict": verdict, "ruled": False, "refs": [{"pass": "prove", **REF}], "also_at": []}


class RegisterUnproven(unittest.TestCase):
    """register@1 gains the verdict "unproven" (added within @1, like evidence_private): an evidenced claim whose author
    marked it unproven after the witness could not tell. `missing` is the fact the second agent named, when it named one."""

    def test_the_author_s_unproven_becomes_the_verdict(self):
        rows = [register_row("C-001"), register_row("C-002"), register_row("C-003", "contradicted")]
        revised = {"C-001": {"action": "unproven", "missing": "since 1990"},
                   "C-002": {"action": "unproven", "missing": None},
                   "C-003": {"action": "unproven", "missing": "x"}}
        out = {r["id"]: r for r in askback.R.apply_revisions(rows, revised)}
        self.assertEqual((out["C-001"]["verdict"], out["C-001"]["missing"]), ("unproven", "since 1990"))
        self.assertEqual(out["C-002"]["verdict"], "unproven")
        self.assertNotIn("missing", out["C-002"])  # no fact named: no field
        self.assertEqual(out["C-003"]["verdict"], "contradicted")  # only an evidenced claim goes to the witness's judge
        for r in out.values():
            askback.R.validate_row(r)

    def test_other_actions_stay_evidenced_only_when_shown(self):
        # #40 changed this: before, evidence, split and propose left the row evidenced whatever the second judgement said
        whys = {"split": "fact-not-shown", "evidence": "added-evidence", "propose": "proposed-wording"}
        for action, why in whys.items():
            rev = {"C-001": {"action": action, "missing": "m", "facts": [{"fact": "a"}, {"fact": "b"}]}}
            (row,) = askback.R.apply_revisions([register_row("C-001")], rev)
            self.assertEqual((row["verdict"], row["why"]), ("unproven", why), action)
            shown = {"C-001.1", "C-001.2"} if action == "split" else {"C-001"}
            (row,) = askback.R.apply_revisions([register_row("C-001")], rev, shown)
            self.assertEqual(row["verdict"], "evidenced", action)

    def test_missing_only_on_an_unproven_row(self):
        row = dict(register_row("C-001"), missing="since 1990")
        with self.assertRaises(ValueError):
            askback.R.validate_row(row)
        unproven = dict(register_row("C-001", "unproven"), why="author")
        with self.assertRaises(ValueError):
            askback.R.validate_row(dict(unproven, missing=""))
        askback.R.validate_row(dict(unproven, missing="since 1990"))
        askback.R.validate_row(unproven)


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
        self.assertEqual(json.loads(out), {"rows": 2, "red": 1, "missing": 1, "model": askback.AGENT_MODEL})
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
                                           witness("C-002", "SUPPORTED", "judged-supported", "r2"),
                                           witness("C-003", "SUPPORTED", "judged-supported", "r3")])
        (self.run / "askback").mkdir()
        jsonl(self.run / "askback" / "breaker.jsonl", [
            {"id": "C-001", "question": "missing", "record_id": "r1", "facts": ["a", "since 1990"],
             "not_shown": "since 1990", "note": ""},
            {"id": "C-002", "question": "yes", "record_id": "r2", "facts": ["b"], "not_shown": None, "note": ""},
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

    def test_only_a_cant_tell_goes_back(self):
        line = self.draw()
        self.assertEqual(line["ids"], ["C-001"])  # a yes, red (C-003) or not (C-002), is not sent back
        item = json.loads(line["task"].split("\n\n", 2)[2].splitlines()[0])
        self.assertEqual(item["missing"], "since 1990")
        self.assertEqual(item["evidence"], [REF])
        self.assertTrue(line["task"].startswith(f"ARGUS-CLAIMS-REVISE run={self.run.resolve()} "))

    def test_every_cant_tell_goes_back_even_with_no_missing_fact_named(self):
        # D104 A: every can't-tell goes back. When the breaker found every fact shown, it goes with "missing" null
        jsonl(self.run / "askback" / "breaker.jsonl", [
            {"id": "C-001", "question": "missing", "record_id": "r1", "facts": ["a"], "not_shown": None, "note": ""}])
        line = self.draw()
        self.assertEqual(line["ids"], ["C-001"])
        item = json.loads(line["task"].split("\n\n", 2)[2].splitlines()[0])
        self.assertIsNone(item["missing"])
        code, _out, err = self.accept([self.row()])
        self.assertEqual(code, 0, err)
        (revised,) = [json.loads(x) for x in (self.run / "askback" / "revised.jsonl").read_text().splitlines()]
        self.assertIsNone(revised["missing"])

    def test_a_split_is_checked_and_its_facts_go_to_the_witness_and_the_breaker(self):
        self.draw()
        facts = [{"fact": "Acme builds houses (claim number 1).", "refs": [REF]},
                 {"fact": "Acme has built since 1990 (claim number 1).", "refs": [{"ref": "sources/page.html#L2", "quote": "Since 1990."}]}]
        code, out, err = self.accept([self.row(action="split", facts=facts, note="Two facts.")])
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["split"], 1)
        rev = askback.revisions(self.run)["C-001"]
        self.assertEqual([f["fact"] for f in rev["facts"]], ["Acme builds houses (claim number 1).", "Acme has built since 1990 (claim number 1)."])
        history = [json.loads(x) for x in (self.run / "askback" / "history.jsonl").read_text().splitlines()]
        self.assertEqual(history[-1]["kind"], "revision")
        self.assertEqual(history[-1]["facts"], ["Acme builds houses (claim number 1).", "Acme has built since 1990 (claim number 1)."])
        self.assertEqual(self.draw(), {"unit": None})  # one round a claim
        judged = askback.judged_claims(self.run, askback._by_id(self.run / "verdicts.jsonl"),
                                       askback._by_id(self.run / "prove.jsonl"))
        self.assertIn(("C-001.2", "Acme has built since 1990 (claim number 1).", [{"ref": "sources/page.html#L2", "quote": "Since 1990."}]),
                      judged)
        with (self.run / "witness.jsonl").open("a", encoding="utf-8") as f:
            f.write(json.dumps(witness("C-001.2", "SUPPORTED", "judged-supported", "r12")) + "\n")
        code, out, err = TS.run_cli(["askback", "draw", self.run])
        self.assertEqual(code, 0, err)
        self.assertIn("C-001.2", json.loads(out)["ids"])

    def test_a_reviser_split_goes_through_the_coverage_check_naming_the_dropped_word(self):
        # the same list as `split accept` (coverage.py); the facts are the author's own sentences, so no verbatim rule
        q2 = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
        cases = {
            "1": [{"fact": "Acme makes a claim.", "refs": [REF]}, {"fact": "Acme says so.", "refs": [q2]}],
        }
        for word, facts in cases.items():
            self.draw()
            code, _out, err = self.accept([self.row(action="split", facts=facts, note="Two.")])
            self.assertEqual(code, 3, err)
            self.assertTrue(err.startswith("REVISE_INVALID: "), err)
            self.assertIn(f"'{word}'", err)
            self.assertFalse((self.run / "askback" / "revised.jsonl").exists())
        rows = [json.loads(x) for x in (self.run / "claims.jsonl").read_text().splitlines()]
        rows[0]["claim"] = "Acme does not store prompts since 1990."
        (self.run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
        for word, facts in {"not": ["Acme stores prompts since 1990.", "Acme does store prompts."],
                            "since": ["Acme does not store prompts.", "Acme stored prompts in 1990."]}.items():
            self.draw()
            both = [{"fact": f, "refs": [REF if n == 0 else q2]} for n, f in enumerate(facts)]
            code, _out, err = self.accept([self.row(action="split", facts=both, note="Two.")])
            self.assertEqual(code, 3, err)
            self.assertIn(f"'{word}'", err)
        self.draw()
        ok = [{"fact": "Acme does not store prompts.", "refs": [REF]}, {"fact": "Acme has not stored them since 1990.", "refs": [q2]}]
        code, _out, err = self.accept([self.row(action="split", facts=ok, note="Two.")])
        self.assertEqual(code, 0, err)

    def set_claim(self, text):
        rows = [json.loads(x) for x in (self.run / "claims.jsonl").read_text().splitlines()]
        rows[0]["claim"] = text
        (self.run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")

    def split_rows(self, *facts):
        q2 = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
        return [self.row(action="split", note="Two.", facts=[{"fact": f, "refs": [REF if n == 0 else q2]}
                                                             for n, f in enumerate(facts)])]

    def test_r2_a_reviser_split_counts_numbers_with_multiplicity_and_has_fractions_and_hedges(self):
        cases = {"5": ("The plan has 5 seats and 5 rooms", ["The plan has 5 seats.", "The plan has rooms."]),
                 "half": ("Latency is half in March", ["Latency is in March.", "Latency is low."]),
                 "may": ("The service may restart nightly", ["The service restarts.", "It runs nightly."])}
        for word, (claim, facts) in cases.items():
            with self.subTest(word):
                self.set_claim(claim)
                self.draw()
                code, _out, err = self.accept(self.split_rows(*facts))
                self.assertEqual(code, 3, err)
                self.assertTrue(err.startswith("REVISE_INVALID: "), err)
                self.assertIn(f"'{word}'", err)

    def test_61_a_reviser_split_that_drops_or_is_refused_and_one_that_keeps_it_passes(self):
        self.set_claim("Acme exports CSV or PDF")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme exports CSV.", "Acme exports PDF."))
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("REVISE_INVALID: "), err)
        self.assertIn("'or'", err)
        self.assertIn("(coverage or)", err)
        self.assertFalse((self.run / "askback" / "revised.jsonl").exists())
        self.set_claim("Acme exports CSV or PDF")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme exports CSV.", "Acme exports PDF or CSV."))
        self.assertEqual(code, 3, err)
        self.assertIn("(cut at or)", err)
        self.set_claim("Acme exports CSV or PDF and runs on Linux")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme exports CSV or PDF.", "Acme runs on Linux."))
        self.assertEqual(code, 0, err)

    def test_r4_a_reviser_fact_may_not_end_on_a_word_that_limits_it_and_says_dangling(self):
        self.set_claim("Acme does not store prompts since 1990.")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme does not.", "Acme stores prompts since 1990"))
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("REVISE_INVALID: "), err)
        self.assertIn("dangling not", err)
        self.assertFalse((self.run / "askback" / "revised.jsonl").exists())

    def test_every_refs_list_over_the_limit_is_named_in_one_refusal(self):
        # a run whose reviser kept every still-needed reference: rows 1 and 4 held 10 and 14; the refusal named row 1
        # only, and the one retry, which fixed row 1, was refused at row 4. Now one refusal names them all.
        jsonl(self.run / "witness.jsonl", [witness("C-001", "CANNOT_WITNESS", "judged-silent", "r1"),
                                           witness("C-002", "CANNOT_WITNESS", "judged-silent", "r2"),
                                           witness("C-003", "SUPPORTED", "judged-supported", "r3")])
        jsonl(self.run / "askback" / "breaker.jsonl", [
            {"id": "C-001", "question": "missing", "record_id": "r1", "facts": ["a"], "not_shown": "a", "note": ""},
            {"id": "C-002", "question": "missing", "record_id": "r2", "facts": ["b"], "not_shown": "b", "note": ""},
            {"id": "C-003", "question": "yes", "record_id": "r3", "facts": ["c"], "not_shown": None, "note": ""}])
        self.assertEqual(self.draw()["ids"], ["C-001", "C-002"])
        rows = [self.row(action="evidence", refs=[REF] * 10, note="Found."),
                self.row(id="C-002", action="evidence", refs=[REF] * 14, note="Found.")]
        code, _out, err = self.accept(rows)
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("REVISE_INVALID: row 1 (10 refs), row 2 (14 refs): refs must be a list of 1 to 8"), err)
        self.assertIn("keep the ones that show the missing part", err)
        self.assertFalse((self.run / "askback" / "revised.jsonl").exists())  # all or nothing
        # a part's list is named with its place; a list of 8 is no problem
        self.draw()
        split = [{"fact": "Acme builds houses (claim number 1).", "refs": [REF] * 9},
                 {"fact": "Acme says so (claim number 1).", "refs": [REF] * 8}]
        code, _out, err = self.accept([self.row(action="split", facts=split, note="Two."),
                                       self.row(id="C-002", action="evidence", refs=[REF] * 9, note="Found.")])
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("REVISE_INVALID: row 1 facts[0] (9 refs), row 2 (9 refs): "), err)

    def test_the_reviser_is_told_the_limit(self):
        agent = (pathlib.Path(askback.__file__).resolve().parent.parent / "agents" / "reviser.md").read_text(encoding="utf-8")
        self.assertIn(f"holds 1 to {askback.MAX_REFS} references: keep the ones that show the missing part", agent)

    def test_r5_a_reviser_fact_with_an_ordinal_holds_it(self):
        self.set_claim("Acme won the 1st prize and the 2nd prize.")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme won the 1st prize.", "Acme won the 2nd prize."))
        self.assertEqual(code, 0, err)

    # every content word of the claim is held by some fact: the reviser's split, by stems --------------------------------
    def refused_word(self, claim, *facts):
        """Accept a split of `claim` into `facts` and return the word the refusal names as dropped."""
        self.set_claim(claim)
        self.draw()
        code, _out, err = self.accept(self.split_rows(*facts))
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("REVISE_INVALID: "), err)
        self.assertRegex(err, r"row 1: the split drops '[^']+' of the claim")
        self.assertFalse((self.run / "askback" / "revised.jsonl").exists())
        found = re.search(r"\(coverage (.+)\)\s*$", err)
        self.assertIsNotNone(found, err)
        return found.group(1)

    def test_a_second_fact_may_not_repeat_the_first_and_drop_a_word_of_the_claim(self):
        err_word = self.refused_word("Ships in March and supports exports", "It ships in March.", "It ships in March.")
        self.assertEqual(err_word, "supports")

    def test_the_refusal_ends_with_the_coverage_word_in_todays_shape(self):
        self.set_claim("Ships in March and supports exports")
        self.draw()
        code, _out, err = self.accept(self.split_rows("It ships in March.", "It ships in March."))
        self.assertEqual(code, 3, err)
        self.assertIn("row 1: the split drops 'supports' of the claim", err)
        self.assertTrue(err.rstrip().endswith("(coverage supports)"), err)

    def test_a_split_that_changes_only_tense_and_plural_is_accepted(self):
        self.set_claim("Ships in March and supports exports")
        self.draw()
        code, _out, err = self.accept(self.split_rows("It shipped in March.", "It supported exports."))
        self.assertEqual(code, 0, err)

    def test_the_claims_verb_is_kept_a_synonym_is_refused_and_the_verb_accepted(self):
        self.assertEqual(self.refused_word("Stores logs for 30 days", "It keeps logs.", "It keeps them for 30 days."), "Stores")
        self.draw()
        code, _out, err = self.accept(self.split_rows("It stores logs.", "It stores them for 30 days."))
        self.assertEqual(code, 0, err)

    def test_support_for_supply_and_generate_for_general_are_refused(self):
        self.assertEqual(self.refused_word("Acme supports exports", "Acme supplies exports.", "Acme has exports."), "supports")
        self.assertEqual(self.refused_word("Acme builds general tools", "Acme builds tools.", "Acme generates tools."), "general")

    def test_a_word_the_claim_says_twice_must_be_in_the_facts_twice(self):
        self.assertEqual(self.refused_word("Exports CSV and exports PDF", "It exports CSV.", "It supports PDF."), "exports")
        self.draw()
        code, _out, err = self.accept(self.split_rows("It exports CSV.", "It exports PDF."))
        self.assertEqual(code, 0, err)

    def test_stop_words_of_the_claim_are_never_required(self):
        self.set_claim("It is the fastest")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Fastest here.", "Fastest there."))
        self.assertEqual(code, 0, err)

    def test_two_letter_all_caps_tokens_stay_required(self):
        for tok in ("EU", "US", "UK", "AI"):
            with self.subTest(tok):
                self.assertEqual(self.refused_word(f"Acme ships in the {tok} and exports", "Acme ships in Europe.",
                                                   "Acme exports."), tok)

    def test_a_two_letter_all_caps_token_that_starts_the_claim_stays_required(self):
        self.assertEqual(self.refused_word("US customers pay monthly", "Customers pay.", "Customers pay monthly."), "US")

    def test_a_lower_case_mixed_token_with_a_digit_is_caught_by_the_word_coverage(self):
        # no class finds the digit of v2 (the numbers class needs a figure that no letter touches), so the word coverage must
        self.assertEqual(self.refused_word("Acme supports API v2", "Acme supports API.", "Acme supports exports."), "v2")

    def test_capitalised_mixed_tokens_with_a_digit_are_refused_when_dropped(self):
        cases = {"S3": ("Acme stores data in S3", "Acme stores data.", "Acme stores data again."),
                 "P3": ("Acme runs on P3", "Acme runs.", "Acme runs again."),
                 "X2": ("Acme sells Model X2", "Acme sells Model.", "Acme sells Model again.")}
        for tok, (claim, *facts) in cases.items():
            with self.subTest(tok):
                self.assertEqual(self.refused_word(claim, *facts), tok)

    def test_mixed_tokens_with_a_digit_held_by_a_fact_are_accepted(self):
        self.set_claim("Acme supports API v2 and stores data in S3")
        self.draw()
        code, _out, err = self.accept(self.split_rows("Acme supports API v2.", "Acme stores data in S3."))
        self.assertEqual(code, 0, err)

    def test_added_evidence_joins_the_claims_references(self):
        self.draw()
        new = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
        code, _out, err = self.accept([self.row(action="evidence", refs=[new], note="Line 2.")])
        self.assertEqual(code, 0, err)
        judged = dict((cid, refs) for cid, _w, refs in askback.judged_claims(
            self.run, askback._by_id(self.run / "verdicts.jsonl"), askback._by_id(self.run / "prove.jsonl")))
        self.assertEqual(judged["C-001"], [REF, new])

    def test_an_unproven_answer_is_the_claims_state_in_the_register(self):
        # run 11's shape: EVIDENCED by the prove pass, the witness could not tell, the author marked it unproven. The
        # register a reader uses must not keep saying "evidenced" for it.
        jsonl(self.run / "register.jsonl", [register_row("C-001"), register_row("C-002")])
        self.draw()
        code, _out, err = self.accept([self.row(note="Nothing shows it.")])
        self.assertEqual(code, 0, err)
        rows = {r["id"]: r for r in map(json.loads, (self.run / "register.jsonl").read_text().splitlines())}
        self.assertEqual(rows["C-001"]["verdict"], "unproven")
        self.assertEqual(rows["C-001"]["missing"], "since 1990")
        self.assertEqual(rows["C-002"]["verdict"], "evidenced")  # a claim nobody sent back is left as it was
        self.assertNotIn("missing", rows["C-002"])
        for r in rows.values():
            askback.R.validate_row(r)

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


KEY = "sk-or-v1-TESTKEY0123456789"


class FakeResponse:
    def __init__(self, status, body):
        self.status, self._body = status, body

    def read(self, n=-1):
        return self._body

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


class FakeOpenRouter:
    """urlopen for openrouter.complete: answers in turn, every request kept."""

    def __init__(self, *answers):
        self.answers, self.requests = list(answers), []

    def __call__(self, request, timeout):
        self.requests.append(request)
        status, body, headers = self.answers.pop(0)
        if status != 200:
            import email.message
            import urllib.error
            msg = email.message.Message()
            for k, v in (headers or {}).items():
                msg[k] = v
            raise urllib.error.HTTPError(request.full_url, status, "no", msg, io.BytesIO(b'{"error": "secret body"}'))
        return FakeResponse(200, body)


def completion(content, model="openai/gpt-6.2-sol-20261120", cost=0.0123):
    return json.dumps({"model": model, "choices": [{"message": {"role": "assistant", "content": content}}],
                       "usage": {"prompt_tokens": 1000, "completion_tokens": 200, "cost": cost}}).encode()


class AskThroughOpenRouter(unittest.TestCase):
    """askback ask: the breaker on another maker's model, through OpenRouter, with the key in one header only."""

    setUp, tearDown = Breaker.setUp, Breaker.tearDown

    ROWS = {"rows": [{"id": "C-001", "facts": ["Acme builds houses.", "Acme has built since 1990."],
                      "not_shown": "Acme has built since 1990.", "note": "No quote gives a year."},
                     {"id": "C-002", "facts": ["Acme has 30 staff."], "not_shown": "Acme has 30 staff.",
                      "note": "No count."}]}

    def ask(self, fake, env=None, sleep=None):
        values = {"OPENROUTER_API_KEY": KEY} if env is None else env
        with mock.patch.dict(os.environ, values, clear=False):
            if "OPENROUTER_API_KEY" not in values:
                os.environ.pop("OPENROUTER_API_KEY", None)
            return askback.ask(self.run, urlopen=fake, sleep=sleep or (lambda s: None))

    def files_text(self):
        return "".join(p.read_text(encoding="utf-8", errors="replace") for p in self.run.rglob("*") if p.is_file())

    def test_no_key_refuses_before_anything_is_drawn(self):
        fake = FakeOpenRouter()
        with self.assertRaises(askback.S.Refusal) as caught:
            self.ask(fake, env={})
        self.assertEqual(caught.exception.code, "NO_BREAKER_KEY")
        self.assertEqual(fake.requests, [])
        self.assertFalse(askback.lease_path(self.run).exists())

    def test_the_cli_says_no_breaker_key(self):
        with mock.patch.dict(os.environ, {}, clear=False):
            os.environ.pop("OPENROUTER_API_KEY", None)
            code, _out, err = TS.run_cli(["askback", "ask", self.run])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("NO_BREAKER_KEY: "), err)

    def test_an_answer_is_accepted_with_its_model_and_cost(self):
        fake = FakeOpenRouter((200, completion(json.dumps(self.ROWS)), None))
        out = self.ask(fake)
        self.assertEqual(out, {"rows": 2, "red": 1, "missing": 1, "model": "openai/gpt-6.2-sol-20261120",
                               "cost_usd": 0.0123})
        rows = [json.loads(x) for x in (self.run / "askback" / "breaker.jsonl").read_text().splitlines()]
        self.assertEqual({r["model"] for r in rows}, {"openai/gpt-6.2-sol-20261120"})
        history = [json.loads(x) for x in (self.run / "askback" / "history.jsonl").read_text().splitlines()]
        self.assertEqual({h["model"] for h in history}, {"openai/gpt-6.2-sol-20261120"})
        spend = [json.loads(x) for x in (self.run / "askback" / "spend.jsonl").read_text().splitlines()]
        self.assertEqual([(s["model"], s["asked"], s["cost_usd"], s["rows"]) for s in spend],
                         [("openai/gpt-6.2-sol-20261120", askback.BREAKER_MODEL, 0.0123, 2)])
        self.assertFalse(askback.lease_path(self.run).exists())
        (request,) = fake.requests
        self.assertEqual(request.full_url, "https://openrouter.ai/api/v1/chat/completions")
        body = json.loads(request.data)
        self.assertEqual(body["model"], askback.BREAKER_MODEL)
        self.assertEqual(body["messages"][0]["content"], askback.API_SYSTEM)
        user = body["messages"][1]["content"]
        self.assertTrue(user.startswith("## Run\npublisher: "), user[:80])
        self.assertIn('"id": "C-001"', user)
        self.assertNotIn("C-003", user)  # a no is not asked
        self.assertNotIn(str(self.run.resolve()), user)  # the local path and the lease stay here
        self.assertNotIn("lease=", user)
        # the key: one unredirected header, nowhere else
        self.assertEqual(request.unredirected_hdrs, {"Authorization": "Bearer " + KEY})
        self.assertNotIn(KEY, json.dumps(dict(request.headers)))
        self.assertNotIn(KEY, request.data.decode())
        self.assertNotIn(KEY, self.files_text())
        self.assertNotIn(KEY, json.dumps(out))
        self.assertEqual(self.ask(FakeOpenRouter()), {"unit": None})  # asked once per record; no call when none

    def test_the_model_can_be_named(self):
        fake = FakeOpenRouter((200, completion(json.dumps(self.ROWS), model="x-ai/grok-4.7"), None))
        out = self.ask(fake, env={"OPENROUTER_API_KEY": KEY, askback.MODEL_ENV: "x-ai/grok-4.7"})
        self.assertEqual(json.loads(fake.requests[0].data)["model"], "x-ai/grok-4.7")
        self.assertEqual(out["model"], "x-ai/grok-4.7")

    def test_a_named_model_of_the_graders_or_a_judges_maker_is_refused(self):
        for model in ("anthropic/claude-sonnet-5.5", "google/gemini-4-neon", "Nace-AI/drex-max",
                      "openrouter/auto",  # a router may pick any maker, the graders' too (trilix's probe)
                      "~anthropic/claude-sonnet-latest",  # an alias
                      "openai/gpt-6.2-sol:free",  # a variant
                      "somenewmaker/model-1",  # a maker not on the list: refused by default
                      "gpt-6.2-sol"):  # no maker

            with self.subTest(model=model):
                fake = FakeOpenRouter()
                with self.assertRaises(askback.S.Refusal) as caught:
                    self.ask(fake, env={"OPENROUTER_API_KEY": KEY, askback.MODEL_ENV: model})
                self.assertEqual(caught.exception.code, "BREAKER_MODEL_REFUSED")
                self.assertEqual(fake.requests, [])
                self.assertFalse(askback.lease_path(self.run).exists())  # refused before anything is drawn

    def test_a_refused_key_is_named_without_the_key_or_the_body(self):
        fake = FakeOpenRouter((401, b"", None))
        with self.assertRaises(askback.S.Refusal) as caught:
            self.ask(fake)
        self.assertEqual((caught.exception.code, caught.exception.detail),
                         ("BREAKER_UNANSWERED", "OpenRouter gave no answer: KEY_REJECTED"))
        self.assertFalse((self.run / "askback" / "breaker.jsonl").exists())
        self.assertNotIn(KEY, self.files_text())

    def test_a_rate_limit_waits_and_tries_again(self):
        waits = []
        fake = FakeOpenRouter((429, b"", {"retry-after": "7"}), (500, b"", None),
                              (200, completion(json.dumps(self.ROWS)), None))
        out = self.ask(fake, sleep=waits.append)
        self.assertEqual(out["rows"], 2)
        self.assertEqual(waits, [7.0, 2])
        self.assertEqual(len(fake.requests), 3)

    def test_a_server_that_keeps_failing_is_unanswered(self):
        fake = FakeOpenRouter((502, b"", None), (502, b"", None), (502, b"", None))
        with self.assertRaises(askback.S.Refusal) as caught:
            self.ask(fake)
        self.assertEqual(caught.exception.detail, "OpenRouter gave no answer: HTTP_502")
        self.assertEqual(len(fake.requests), 3)

    def test_an_answer_that_breaks_the_rules_is_refused_like_the_agents(self):
        cases = {
            "prose around two objects": "Here: " + json.dumps(self.ROWS) + " and " + json.dumps(self.ROWS),
            "a not_shown that is not one of its facts": json.dumps({"rows": [
                dict(self.ROWS["rows"][0], not_shown="Something else."), self.ROWS["rows"][1]]}),
            "a claim left out": json.dumps({"rows": self.ROWS["rows"][:1]}),
            "an empty answer": "   ",
        }
        for name, content in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(askback.S.Refusal) as caught:
                    self.ask(FakeOpenRouter((200, completion(content), None)))
                want = "BREAKER_UNANSWERED" if name == "an empty answer" else "BREAKER_INVALID"
                self.assertEqual(caught.exception.code, want, caught.exception.detail)
                self.assertFalse((self.run / "askback" / "breaker.jsonl").exists())

    def test_a_redirect_is_refused(self):
        def redirecting(request, timeout):
            request.redirect_dict = {"https://elsewhere.example/": 1}
            return FakeResponse(200, completion(json.dumps(self.ROWS)))
        with self.assertRaises(askback.S.Refusal) as caught:
            self.ask(redirecting)
        self.assertEqual(caught.exception.detail, "OpenRouter gave no answer: REDIRECTED")


if __name__ == "__main__":
    unittest.main()
