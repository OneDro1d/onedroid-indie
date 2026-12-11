# SPDX-License-Identifier: Apache-2.0
"""The asker's questions in the rank step: where they come from, what the ranker reads, how the answers name the questions
a claim answers, the order that follows, and the select step. No Claude Code, no model, no network."""
import json
import pathlib
import sys
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import mcp_server  # noqa: E402
import rank  # noqa: E402
import test_rank as TR  # noqa: E402
import test_session as TS  # noqa: E402

run_cli = TS.run_cli
QUESTIONS = ["Does it work offline?", "What does support promise?"]


def item(cid, importance="high", answers=None, why="A reader would act on it."):
    row = {"id": cid, "importance": importance, "why": why}
    if answers is not None:
        row["answers"] = answers
    return row


class WithQuestions(TR.Base):
    def asked_run(self, n=5, name="acme-r1", questions=QUESTIONS):
        """A listed run whose settings file (beside the run folder, as `onedroid audit` writes it) holds the questions."""
        run = TR.listed_run(self.root, n, name=name)
        if questions is not None:
            TS.write_json(self.root / f"{name}.onedroid.json", {"public": False, "max": 25, "importance": "high",
                                                                 "questions": questions})
        return run

    def planned(self, n=5, **kw):
        run = self.asked_run(n, **kw)
        self.assertEqual(run_cli(["rank", "next", run, "--header-only"])[0], 0)
        return run

    def accept(self, run, items):
        self.write_answers(run, {"r001": {"ranking": items}})
        return run_cli(["rank", "accept", run, run / "rank" / "answers.json"])

    def ranking(self, run):
        return TS.read_json(run / "ranking.json")["ranking"]


class RankNext(WithQuestions):
    def test_the_questions_go_into_the_run_folder(self):
        run = self.asked_run()
        self.assertFalse((run / "questions.json").exists())
        self.assertEqual(run_cli(["rank", "next", run, "--header-only"])[0], 0)
        self.assertEqual(TS.read_json(run / "questions.json"), {"questions": QUESTIONS})

    def test_the_ranker_reads_the_numbered_questions_and_still_no_check_result(self):
        run = self.planned()
        server = mcp_server.Server(self.root, "test")
        text, is_error = server.call("task", {"run": str(run), "unit": "r001", "lease": "none"})
        self.assertFalse(is_error, text)
        self.assertIn("## Questions\n1. Does it work offline?\n2. What does support promise?\n", text)
        self.assertLess(text.index("## Questions"), text.index("## Claims"))
        rows = [json.loads(line) for line in text.split("## Claims\n", 1)[1].splitlines()]
        self.assertEqual(len(rows), 5)
        for word in ("verdict", "refs", "sources/"):
            self.assertNotIn(word, text)

    def test_the_task_is_the_task_it_was_without_questions(self):
        run = TR.listed_run(self.root, 3)
        line = json.loads(run_cli(["rank", "next", run])[1])
        self.assertNotIn("Questions", line["task"])
        self.assertFalse((run / "questions.json").exists())
        self.assertNotIn("questions", TS.read_json(run / "rank" / "plan.json"))

    def test_a_questions_json_already_in_the_run_is_the_asker(self):
        run = TR.listed_run(self.root, 3)
        TS.write_json(run / "questions.json", {"questions": ["Who owns the data?"]})
        line = json.loads(run_cli(["rank", "next", run])[1])
        self.assertIn("## Questions\n1. Who owns the data?\n", line["task"])

    def test_bad_questions_are_refused(self):
        for name, bad in (("empty", []), ("too many", [f"Q{i}?" for i in range(21)]), ("blank", ["ok?", "  "]),
                          ("not text", ["ok?", 3]), ("not a list", "What?")):
            with self.subTest(name):
                run = self.asked_run(3, name=name.replace(" ", "-"), questions=bad)
                self.refused(["rank", "next", run], "QUESTIONS_INVALID")
                self.assertFalse((run / "rank" / "plan.json").exists())

    def test_the_questions_cannot_change_between_next_and_accept(self):
        run = self.planned(3)
        TS.write_json(run / "questions.json", {"questions": ["Something else?"]})
        got = self.accept(run, [item("C-001", answers=[1]), item("C-002", answers=[]), item("C-003", answers=[])])
        self.assertEqual(got[0], 3)
        self.assertTrue(got[2].startswith("NOT_PLANNED: "), got[2])
        self.assertFalse((run / "ranking.json").exists())


class RankAccept(WithQuestions):
    def test_each_item_names_the_questions_it_answers_and_keeps_its_old_fields(self):
        run = self.planned(3)
        code, out, err = self.accept(run, [item("C-001", answers=[2]), item("C-002", answers=[]), item("C-003", answers=[1, 2])])
        self.assertEqual(code, 0, err)
        ranking = self.ranking(run)
        by_id = {r["id"]: r for r in ranking}
        self.assertEqual(by_id["C-003"], {"id": "C-003", "importance": "high", "why": "A reader would act on it.",
                                           "answers": [1, 2]})
        self.assertEqual(by_id["C-002"]["answers"], [])
        for r in ranking:  # an older reader still finds id, importance and why
            self.assertTrue({"id", "importance", "why"} <= set(r))

    def test_with_questions_every_item_must_say_what_it_answers(self):
        run = self.planned(3)
        good = [item("C-001", answers=[1]), item("C-002", answers=[]), item("C-003", answers=[])]
        cases = {
            "no answers key": [item("C-001")] + good[1:],
            "a question that wasn't asked": [item("C-001", answers=[3])] + good[1:],
            "question zero": [item("C-001", answers=[0])] + good[1:],
            "a number twice": [item("C-001", answers=[1, 1])] + good[1:],
            "not numbers": [item("C-001", answers=["1"])] + good[1:],
            "a boolean": [item("C-001", answers=[True])] + good[1:],
            "not a list": [item("C-001", answers=1)] + good[1:],
        }
        for name, bad in cases.items():
            with self.subTest(name):
                code, _out, err = self.accept(run, bad)
                self.assertEqual(code, 3)
                self.assertTrue(err.startswith("RANKING_INVALID: r001: "), err)
                self.assertFalse((run / "ranking.json").exists())
        self.assertEqual(self.accept(run, good)[0], 0)

    def test_without_questions_an_answers_key_is_an_extra_key_and_is_dropped(self):
        run = TR.listed_run(self.root, 2)
        run_cli(["rank", "next", run, "--header-only"])
        code, out, err = self.accept(run, [item("C-001", answers=[1]), item("C-002")])
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["extra_keys_dropped"], 1)
        self.assertEqual(self.ranking(run)[0], {"id": "C-001", "importance": "high", "why": "A reader would act on it."})

    def test_claims_that_answer_a_question_come_first_whatever_their_label(self):
        run = self.planned(5)
        # C-005 (low) answers question 1 and C-004 (medium) question 2; the other three answer nothing
        code, _out, err = self.accept(run, [item("C-001", answers=[]), item("C-002", answers=[]),
                                            item("C-003", "medium", []), item("C-004", "medium", [2]),
                                            item("C-005", "low", [1])])
        self.assertEqual(code, 0, err)
        self.assertEqual([r["id"] for r in self.ranking(run)], ["C-005", "C-004", "C-001", "C-002", "C-003"])

    def test_two_claims_for_one_question_keep_the_rankers_order_and_a_claim_for_two_is_taken_once(self):
        run = self.planned(5)
        items = [item("C-001", answers=[2]), item("C-002", answers=[1, 2]), item("C-003", answers=[1]),
                 item("C-004", "medium", []), item("C-005", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        # turn 1 takes C-002 (question 1, and it answers 2 too), turn 2 C-001 (question 2), round two C-003 (question 1)
        self.assertEqual([r["id"] for r in self.ranking(run)], ["C-002", "C-001", "C-003", "C-004", "C-005"])

    def test_shards_put_every_answering_claim_before_every_other(self):
        a = [item("A1", answers=[]), item("A2", answers=[2]), item("A3", "low", [])]
        b = [item("B1", answers=[]), item("B2", "low", [1])]
        got = [i["id"] for i in rank.merge([a, b])]
        self.assertEqual(got[:2], ["B2", "A2"])
        self.assertEqual(sorted(got[2:]), ["A1", "A3", "B1"])
        # without any answers the merge is what it was: high A1 .25, B1 .5, A2 .75; low A3 .5, B2 .5 (shard a first)
        plain = [{k: v for k, v in i.items() if k != "answers"} for i in a + b]
        self.assertEqual([i["id"] for i in rank.merge([plain[:3], plain[3:]])], ["A1", "B1", "A2", "A3", "B2"])

    def test_the_questions_take_turns_best_claim_first(self):
        # six medium claims answer question 1, two high ones question 2, one high one answers nothing
        shard = [item(f"M{n}", "medium", [1]) for n in range(1, 7)]
        shard += [item("H1", answers=[2]), item("H2", answers=[2]), item("H3", answers=[])]
        got = [i["id"] for i in rank.merge([shard])]
        # question 1's best, question 2's best, then each again; question 2 has nothing left after two rounds
        self.assertEqual(got, ["M1", "H1", "M2", "H2", "M3", "M4", "M5", "M6", "H3"])

    def test_a_claim_for_two_questions_is_taken_once_at_its_first_turn(self):
        shard = [item("A", answers=[1, 2]), item("B", answers=[1]), item("C", "medium", [2]), item("D", "low", [])]
        # turn 1 takes A (best for question 1), turn 2 takes C (A is gone), round two takes B
        self.assertEqual([i["id"] for i in rank.merge([shard])], ["A", "C", "B", "D"])

    def test_the_turns_go_across_shards_by_the_old_key(self):
        a = [item("A1", answers=[1]), item("A2", answers=[2]), item("A3", "low", [])]
        b = [item("B1", answers=[2]), item("B2", answers=[1]), item("B3", answers=[])]
        # the old key of the high claims: B1 1/6, A1 .25, B2 .5, A2 .75, B3 5/6
        # round 1: question 1 takes A1, question 2 takes B1; round 2: B2, then A2; then the rest
        self.assertEqual([i["id"] for i in rank.merge([a, b])], ["A1", "B1", "B2", "A2", "B3", "A3"])

    def test_without_questions_the_merge_is_what_it_was(self):
        def row(cid, label):
            return {"id": cid, "importance": label, "why": "w"}
        a = [row("A1", "high"), row("A2", "medium"), row("A3", "high"), row("A4", "low")]
        b = [row("B1", "medium"), row("B2", "high"), row("B3", "high")]
        want = ["A1", "B2", "A3", "B3", "A2", "B1", "A4"]
        self.assertEqual([i["id"] for i in rank.merge([a, b])], want)
        # an answers key that is empty everywhere is no question either
        empty = [[dict(i, answers=[]) for i in a], [dict(i, answers=[]) for i in b]]
        self.assertEqual([i["id"] for i in rank.merge(empty)], want)


class Select(WithQuestions):
    def test_a_claim_that_answers_a_question_is_selected_below_the_floor(self):
        run = self.planned(5)
        items = [item("C-001", answers=[]), item("C-002", answers=[]), item("C-003", "low", [1]),
                 item("C-004", "medium", []), item("C-005", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        code, sel, err = self.select(run, "--max", "25", "--importance", "high")
        self.assertEqual(code, 0, err)
        self.assertEqual(sel["selected"], ["C-003", "C-001", "C-002"])
        self.assertEqual(sel["left_out"], {"high": 0, "medium": 1, "low": 1})
        self.assertEqual(set(sel), {"max", "importance", "listed", "selected", "left_out"})

    def test_the_maximum_still_cuts_and_the_questions_come_first_in_the_cut(self):
        run = self.planned(5)
        items = [item("C-001", answers=[]), item("C-002", answers=[]), item("C-003", answers=[]),
                 item("C-004", "low", [1]), item("C-005", "low", [2])]
        self.assertEqual(self.accept(run, items)[0], 0)
        sel = self.select(run, "--max", "3")[1]
        self.assertEqual(sel["selected"], ["C-004", "C-005", "C-001"])

    def test_pinned_claims_come_first_whatever_their_label_and_max_at_the_pins_keeps_only_them(self):
        # TS.make_run lists "Acme claim number {i}." for i = 1..n
        questions = ['Which ("Acme claim number 4.")?', 'Does it work offline?', 'And ("Acme claim number 2.")?']
        run = self.planned(5, questions=questions)
        items = [item("C-001", answers=[2]), item("C-003", answers=[]), item("C-002", "low", []),
                 item("C-005", "medium", []), item("C-004", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        self.assertEqual(self.select(run, "--max", "2")[1]["selected"], ["C-002", "C-004"])

    def test_a_max_below_the_number_of_pins_still_selects_every_pin(self):
        run = self.planned(5, name="p3", questions=['A ("Acme claim number 5.")?', 'B ("Acme claim number 3.")?',
                                                    'C ("Acme claim number 1.")?'])
        items = [item("C-001", "low", []), item("C-002", answers=[]), item("C-003", "low", []),
                 item("C-004", answers=[]), item("C-005", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        sel = self.select(run, "--max", "1")[1]
        self.assertEqual(sel["selected"], ["C-001", "C-003", "C-005"])
        self.assertEqual(sel["max"], 1)

    def test_a_pinned_claim_that_is_also_eligible_is_selected_once_and_takes_one_max_slot(self):
        # the pin is labelled high and answers a question, so it is eligible on its own too: it must not come back in
        # the claims after the pins, where it would show twice and take a second --max slot (trilix M10, rank.select)
        run = self.planned(5, name="p4", questions=['Which ("Acme claim number 3.")?'])
        items = [item("C-003", answers=[1]), item("C-001", answers=[]), item("C-002", "medium", []),
                 item("C-004", "low", []), item("C-005", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        self.assertEqual(self.select(run, "--max", "2")[1]["selected"], ["C-003", "C-001"])

    def test_pinned_claims_first_then_the_usual_order(self):
        run = self.planned(5, name="p2", questions=['Which ("Acme claim number 5.")?', 'Does it work offline?'])
        items = [item("C-001", answers=[2]), item("C-002", answers=[]), item("C-003", "low", []),
                 item("C-004", "medium", []), item("C-005", "low", [])]
        self.assertEqual(self.accept(run, items)[0], 0)
        self.assertEqual(self.select(run, "--max", "25", "--importance", "high")[1]["selected"],
                         ["C-005", "C-001", "C-002"])

    def test_without_questions_select_is_unchanged(self):
        run = self.ranked_plain()
        sel = self.select(run, "--max", "25", "--importance", "high")[1]
        self.assertEqual(sel["selected"], ["C-001", "C-002"])

    def test_with_a_small_maximum_every_answered_question_still_gets_a_claim(self):
        run = self.planned(9)
        items = [item(f"C-00{n}", "medium", [1]) for n in range(1, 7)]
        items += [item("C-007", answers=[2]), item("C-008", answers=[2]), item("C-009", answers=[])]
        self.assertEqual(self.accept(run, items)[0], 0)
        self.assertEqual([r["id"] for r in self.ranking(run)],
                         ["C-001", "C-007", "C-002", "C-008", "C-003", "C-004", "C-005", "C-006", "C-009"])
        sel = self.select(run, "--max", "5")[1]
        self.assertEqual(sel["selected"], ["C-001", "C-007", "C-002", "C-008", "C-003"])
        answers = {r["id"]: r["answers"] for r in self.ranking(run)}
        self.assertTrue(any(2 in answers[i] for i in sel["selected"]))

    def test_a_maximum_of_the_number_of_questions_gives_each_answered_question_a_claim(self):
        run = self.planned(9, name="two")
        items = [item(f"C-00{n}", "medium", [1]) for n in range(1, 7)]
        items += [item("C-007", answers=[2]), item("C-008", answers=[2]), item("C-009", answers=[])]
        self.assertEqual(self.accept(run, items)[0], 0)
        self.assertEqual(self.select(run, "--max", "2")[1]["selected"], ["C-001", "C-007"])

    def ranked_plain(self):
        run = TR.listed_run(self.root, 3, name="plain")
        run_cli(["rank", "next", run, "--header-only"])
        self.write_answers(run, {"r001": {"ranking": [item("C-001"), item("C-002"), item("C-003", "low")]}})
        self.assertEqual(run_cli(["rank", "accept", run, run / "rank" / "answers.json"])[0], 0)
        return run


class RankerInstructions(unittest.TestCase):
    def test_the_ranker_is_told_about_the_questions_and_the_order_stays_blind_to_checks(self):
        text = (TOOLKIT.parent / "agents" / "ranker.md").read_text(encoding="utf-8")
        self.assertIn("## Questions", text)
        self.assertIn('"answers"', text)
        self.assertIn("before any of them exist", text)  # the guarantee is still said


if __name__ == "__main__":
    unittest.main()
