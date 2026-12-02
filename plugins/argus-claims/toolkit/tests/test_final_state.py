# SPDX-License-Identifier: Apache-2.0
"""#40 and #41: the final state of a claim after its ask-back round, in register.jsonl and in report.md's label.

A claim still not shown after its one round must not read evidenced. After its round an evidenced claim stays evidenced
only when its current judgement is SUPPORTED (a split: every fact's) and the second question broke none; otherwise it is
unproven, and `why` names the reason. The register is refreshed at `revise accept` and again at `askback accept`, since
the second judgement happens between them. report.md is written before the witness: it says so.
"""
import json
import pathlib
import sys
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import askback  # noqa: E402
import test_askback as TA  # noqa: E402
import test_partly_proven as TP  # noqa: E402
import test_session as TS  # noqa: E402

NEW_REF = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
# the facts of "Acme claim number 1.": the split keeps its number (coverage.py)
FACTS = [{"fact": "Acme builds houses (claim number 1).", "refs": [TA.REF]},
         {"fact": "Acme has built since 1990 (claim number 1).", "refs": [NEW_REF]}]
OK = {"facts": ["a"], "not_shown": None, "note": ""}


class FinalState(unittest.TestCase):
    setUp = TA.Revise.setUp
    tearDown = TA.Revise.tearDown
    draw = TA.Revise.draw
    accept = TA.Revise.accept
    row = TA.Revise.row

    def register(self):
        rows = {r["id"]: r for r in map(json.loads, (self.run / "register.jsonl").read_text().splitlines())}
        for r in rows.values():
            askback.R.validate_row(r)
        return rows

    def judged_again(self, *lines):
        """The witness judges C-001 again: its first line is now an earlier answer, and these lines are current."""
        old = [json.loads(x) for x in (self.run / "witness.jsonl").read_text().splitlines()]
        old = [dict(w, superseded="its evidence changed") if w["claim_id"] == "C-001" else w for w in old]
        TA.jsonl(self.run / "witness.jsonl", old + list(lines))

    def second_question(self, rows):
        code, _out, err = TS.run_cli(["askback", "draw", self.run])
        self.assertEqual(code, 0, err)
        path = self.root / "breaker-report.json"
        path.write_text(json.dumps({"rows": rows}), encoding="utf-8")
        code, _out, err = TS.run_cli(["askback", "accept", self.run, path])
        self.assertEqual(code, 0, err)

    def send_back(self, **kw):
        TA.jsonl(self.run / "register.jsonl", [TA.register_row("C-001"), TA.register_row("C-002")])
        self.draw()
        code, _out, err = self.accept([self.row(**kw)])
        self.assertEqual(code, 0, err)

    def state(self, cid="C-001"):
        row = self.register()[cid]
        return row["verdict"], row.get("why")

    # added evidence ---------------------------------------------------------------------------------------------

    def test_added_evidence_not_yet_judged_again_is_unproven(self):
        self.send_back(action="evidence", refs=[NEW_REF], note="Line 2.")
        rows = self.register()
        self.assertEqual(self.state(), ("unproven", "added-evidence"))
        self.assertEqual(rows["C-001"]["missing"], "since 1990")
        self.assertEqual(self.state("C-002"), ("evidenced", None))  # a claim nobody sent back is left as it was

    def test_added_evidence_still_cant_tell_after_the_second_judgement_stays_unproven(self):
        self.send_back(action="evidence", refs=[NEW_REF], note="Line 2.")
        self.judged_again(TA.witness("C-001", "CANNOT_WITNESS", "judged-silent", "r1b"))
        self.second_question([dict(OK, id="C-001")])
        self.assertEqual(self.state(), ("unproven", "added-evidence"))

    def test_added_evidence_now_supported_and_unbroken_is_evidenced_again(self):
        self.send_back(action="evidence", refs=[NEW_REF], note="Line 2.")
        self.judged_again(TA.witness("C-001", "SUPPORTED", "judged-supported", "r1b"))
        self.second_question([dict(OK, id="C-001")])
        rows = self.register()
        self.assertEqual(self.state(), ("evidenced", None))
        self.assertNotIn("missing", rows["C-001"])

    def test_added_evidence_supported_but_broken_by_the_second_question_is_unproven(self):
        self.send_back(action="evidence", refs=[NEW_REF], note="Line 2.")
        self.judged_again(TA.witness("C-001", "SUPPORTED", "judged-supported", "r1b"))
        self.second_question([{"id": "C-001", "facts": ["a", "b"], "not_shown": "b", "note": ""}])
        self.assertEqual(self.state(), ("unproven", "added-evidence"))

    def test_a_partly_proven_claim_shown_after_its_round_gets_its_uncovered_clauses_back(self):
        # a partly proven claim keeps EVIDENCED, so it is judged and can go back. Unproven drops `uncovered`; when the
        # second judgement then shows it, the row is the graded one again, uncovered clauses included.
        TA.jsonl(self.run / "verdicts.jsonl", [{"id": "C-001", "verdict": "EVIDENCED", "partial": True},
                                               {"id": "C-002", "verdict": "EVIDENCED"}, {"id": "C-003", "verdict": "EVIDENCED"}])
        TA.jsonl(self.run / "prove.jsonl", [{"id": i, "evidence": "artefact", "refs": [TA.REF], "note": "",
                                             "uncovered": ["since 1990"] if i == "C-001" else []}
                                            for i in ("C-001", "C-002", "C-003")])
        TA.jsonl(self.run / "register.jsonl", [dict(TA.register_row("C-001"), uncovered=["since 1990"]),
                                               TA.register_row("C-002")])
        self.draw()
        code, _out, err = self.accept([self.row(action="evidence", refs=[NEW_REF], note="Line 2.")])
        self.assertEqual(code, 0, err)
        self.assertNotIn("uncovered", self.register()["C-001"])
        self.judged_again(TA.witness("C-001", "SUPPORTED", "judged-supported", "r1b"))
        self.second_question([dict(OK, id="C-001")])
        self.assertEqual(self.state(), ("evidenced", None))
        self.assertEqual(self.register()["C-001"].get("uncovered"), ["since 1990"])

    def test_the_newest_judgement_and_second_answer_decide_as_in_the_report(self):
        # trilix's parity S8 and S9 on #45: the newest current judgement, and the newest second answer to a record (askback
        # accept appends), decide, in the register as in the report (auditreport.go currentJudge / breakerNow).
        rev = {"C-001": {"id": "C-001", "action": "evidence", "missing": None}}
        s8 = [TA.witness("C-001", "SUPPORTED", "judged-supported", "r1"),
              TA.witness("C-001", "CANNOT_WITNESS", "judged-silent", "r2")]
        s9 = [TA.witness("C-001", "SUPPORTED", "judged-supported", "r1")]
        green = {"id": "C-001", "question": "yes", "record_id": "r1", "facts": ["a"], "not_shown": None, "note": ""}
        for name, lines, answers in (("S8", s8, [green]), ("S9", s9, [green, dict(green, not_shown="the price")])):
            TA.jsonl(self.run / "witness.jsonl", lines)
            TA.jsonl(self.run / "askback" / "breaker.jsonl", answers)
            (row,) = askback.R.apply_revisions([TA.register_row("C-001")], rev, askback.R.shown_ids(self.run))
            self.assertEqual((row["verdict"], row.get("why")), ("unproven", "added-evidence"), name)

    # split ------------------------------------------------------------------------------------------------------

    def test_a_split_with_one_fact_cant_tell_is_unproven(self):
        self.send_back(action="split", facts=FACTS, note="Two facts.")
        self.judged_again(TA.witness("C-001.1", "SUPPORTED", "judged-supported", "r11"),
                          TA.witness("C-001.2", "CANNOT_WITNESS", "judged-silent", "r12"))
        self.second_question([dict(OK, id="C-001.1"), dict(OK, id="C-001.2")])
        self.assertEqual(self.state(), ("unproven", "fact-not-shown"))

    def test_a_split_with_every_fact_supported_and_unbroken_is_evidenced(self):
        self.send_back(action="split", facts=FACTS, note="Two facts.")
        self.judged_again(TA.witness("C-001.1", "SUPPORTED", "judged-supported", "r11"),
                          TA.witness("C-001.2", "SUPPORTED", "judged-supported", "r12"))
        self.second_question([dict(OK, id="C-001.1"), dict(OK, id="C-001.2")])
        self.assertEqual(self.state(), ("evidenced", None))

    def test_a_split_with_a_fact_broken_by_the_second_question_is_unproven(self):
        self.send_back(action="split", facts=FACTS, note="Two facts.")
        self.judged_again(TA.witness("C-001.1", "SUPPORTED", "judged-supported", "r11"),
                          TA.witness("C-001.2", "SUPPORTED", "judged-supported", "r12"))
        self.second_question([dict(OK, id="C-001.1"), {"id": "C-001.2", "facts": ["x"], "not_shown": "x", "note": ""}])
        self.assertEqual(self.state(), ("unproven", "fact-not-shown"))

    # proposal and author ----------------------------------------------------------------------------------------

    def test_a_proposal_leaves_the_claim_unproven_for_its_own_reason(self):
        self.send_back(action="propose", wording="Acme builds houses.", note="Weaker.")
        self.assertEqual(self.state(), ("unproven", "proposed-wording"))

    def test_the_author_s_unproven_says_author(self):
        self.send_back(note="Nothing shows it.")
        self.assertEqual(self.state(), ("unproven", "author"))

    def test_the_rule_is_the_same_when_the_register_is_built_at_merge(self):
        # merge builds the register from the run folder alone: the same function decides
        rows = [TA.register_row("C-001"), TA.register_row("C-002")]
        revised = {"C-001": {"action": "evidence", "missing": None}}
        out = {r["id"]: r for r in askback.R.apply_revisions(rows, revised, shown=frozenset())}
        self.assertEqual((out["C-001"]["verdict"], out["C-001"]["why"]), ("unproven", "added-evidence"))
        out = {r["id"]: r for r in askback.R.apply_revisions(rows, revised, shown=frozenset({"C-001"}))}
        self.assertEqual(out["C-001"]["verdict"], "evidenced")


class RegisterWhy(unittest.TestCase):
    def good(self, **kw):
        return dict(TA.register_row("C-001", "unproven"), why="author", **kw)

    def test_why_goes_with_unproven_and_nowhere_else(self):
        askback.R.validate_row(self.good())
        for why in ("author", "added-evidence", "fact-not-shown", "proposed-wording"):
            askback.R.validate_row(dict(self.good(), why=why))
        bad = [dict(TA.register_row("C-001", "unproven")),  # unproven with no why
               dict(self.good(), why="because"),
               dict(self.good(), why=""),
               dict(TA.register_row("C-001"), why="author")]  # why on an evidenced row
        for row in bad:
            with self.subTest(row=row.get("why"), verdict=row["verdict"]), self.assertRaises(ValueError):
                askback.R.validate_row(row)

    def test_the_schema_lists_why(self):
        schema = json.loads((TOOLKIT.parent / "schemas" / "register-1.schema.json").read_text(encoding="utf-8"))
        self.assertEqual(schema["properties"]["why"]["enum"],
                         ["author", "added-evidence", "fact-not-shown", "proposed-wording"])
        self.assertNotIn("why", schema["required"])


class ReportLabel(TP.Merge):
    """#41: report.md is written at merge, before the witness is asked; its verdict column says so and points to
    audit-report.md for the final state."""

    def test_the_verdict_column_is_the_grading_verdict_before_the_witness(self):
        text = (self.out / "report.md").read_text(encoding="utf-8")
        self.assertIn("| Grading verdict | Claims |", text)
        self.assertNotIn("| Verdict | Claims |", text)
        self.assertIn("before the witness", text)
        self.assertIn("audit-report.md", text)

    def test_a_claim_sent_back_is_unproven_in_the_register_built_at_merge(self):
        askback_dir = self.run_dir / "askback"
        askback_dir.mkdir()
        TA.jsonl(askback_dir / "revised.jsonl", [{"id": "C-001", "action": "evidence", "facts": [], "refs": [],
                                                   "wording": None, "note": "n", "missing": None}])
        out = self.out.parent / "out2"
        out.mkdir()
        TP.M.merge_run(self.run_dir, out, "r-test", "example.com")
        rows = {r["id"]: r for r in map(json.loads, (out / "register.jsonl").read_text().splitlines())}
        self.assertEqual((rows["C-001"]["verdict"], rows["C-001"].get("why")), ("unproven", "added-evidence"))
        self.assertEqual(rows["C-003"]["verdict"], "evidenced")


if __name__ == "__main__":
    unittest.main()
