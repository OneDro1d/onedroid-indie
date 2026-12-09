# SPDX-License-Identifier: Apache-2.0
"""Rank, label and select: `rank next`, `rank accept`, `select`, the ranker's task through the MCP server, the plugin's
status for a resumed run, and what the gates make of a selected run. No Claude Code, no model, no network."""
import json
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import gates  # noqa: E402
import mcp_server  # noqa: E402
import rank  # noqa: E402
import test_gates as TG  # noqa: E402
import test_session as TS  # noqa: E402

run_cli = TS.run_cli


def listed_run(root, n=31, name="acme-r1"):
    """A run that is listed and nothing more: claims.jsonl, no checks.jsonl."""
    run = TS.make_run(root, name=name, n=n)
    (run / "checks.jsonl").unlink()
    return run


def answer(ids, labels, why="A reader would act on it."):
    """One shard's answer: the ids in this order, each with the label labels[i % len(labels)]."""
    return {"ranking": [{"id": i, "importance": labels[n % len(labels)], "why": why} for n, i in enumerate(ids)]}


def ids_of(run):
    return [json.loads(line)["id"] for line in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def ranked(self, n, plan):
        """A run of n claims ranked as plan says: plan = [(label, how many), ...] in the ranker's order."""
        run = listed_run(self.root, n)
        self.assertEqual(run_cli(["rank", "next", run, "--header-only"])[0], 0)
        labels = [label for label, count in plan for _ in range(count)]
        self.assertEqual(len(labels), n)
        items = [{"id": TS.cid(i + 1), "importance": labels[i], "why": f"Why {i + 1}."} for i in range(n)]
        self.write_answers(run, {"r001": {"ranking": items}})
        code, out, err = run_cli(["rank", "accept", run, run / "rank" / "answers.json"])
        self.assertEqual(code, 0, err)
        return run

    def write_answers(self, run, value):
        (run / "rank").mkdir(exist_ok=True)
        TS.write_json(run / "rank" / "answers.json", value)

    def select(self, run, *flags):
        code, out, err = run_cli(["select", run, *flags])
        return code, (json.loads(out) if code == 0 else None), err

    def refused(self, argv, code):
        got = run_cli(argv)
        self.assertEqual(got[0], 3, got)
        self.assertTrue(got[2].startswith(code + ": "), got[2])
        return got[2]


class RankNext(Base):
    def test_one_header_line_per_shard_and_a_plan(self):
        run = listed_run(self.root, 31)
        code, out, err = run_cli(["rank", "next", run, "--header-only"])
        self.assertEqual(code, 0, err)
        lines = [json.loads(line) for line in out.splitlines()]
        self.assertEqual(lines, [{"shard": "r001", "header": f"ARGUS-CLAIMS-RANKER run={run.resolve()} shard=r001"}])
        plan = TS.read_json(run / "rank" / "plan.json")
        self.assertEqual(plan, {"shards": [{"shard": "r001", "ids": [TS.cid(i) for i in range(1, 32)]}]})

    def test_without_the_flag_the_line_holds_the_whole_task(self):
        run = listed_run(self.root, 3)
        line = json.loads(run_cli(["rank", "next", run])[1])
        self.assertTrue(line["task"].startswith("ARGUS-CLAIMS-RANKER run="))
        self.assertIn("publisher: Acme\ndomain: acme.example", line["task"])

    def test_a_long_list_is_cut_into_shards_in_file_order(self):
        run = listed_run(self.root, 7)
        old = rank.SHARD_CLAIMS
        rank.SHARD_CLAIMS = 3
        self.addCleanup(setattr, rank, "SHARD_CLAIMS", old)
        out = run_cli(["rank", "next", run, "--header-only"])[1].splitlines()
        self.assertEqual([json.loads(line)["shard"] for line in out], ["r001", "r002", "r003"])
        plan = TS.read_json(run / "rank" / "plan.json")["shards"]
        self.assertEqual([len(s["ids"]) for s in plan], [3, 3, 1])
        self.assertEqual([i for s in plan for i in s["ids"]], [TS.cid(i) for i in range(1, 8)])

    def test_refusals(self):
        run = TS.make_run(self.root, name="checked", n=3)  # has checks.jsonl
        self.refused(["rank", "next", run], "CHECKED")
        unlisted = listed_run(self.root, 3, name="unlisted")
        (unlisted / "claims.jsonl").unlink()
        self.refused(["rank", "next", unlisted], "NOT_LISTED")
        service = listed_run(self.root, 3, name="svc")
        TS.write_json(service / "run.json", {**TS.read_json(service / "run.json"), "front_door": "service"})
        self.refused(["rank", "next", service], "WRONG_DOOR")
        done = self.ranked(3, [("high", 3)])
        self.refused(["rank", "next", done], "RANKED")

    def test_the_task_the_ranker_reads(self):
        run = listed_run(self.root, 3)
        run_cli(["rank", "next", run, "--header-only"])
        server = mcp_server.Server(self.root, "test")
        text, is_error = server.call("task", {"run": str(run), "unit": "r001", "lease": "none"})
        self.assertFalse(is_error, text)
        self.assertTrue(text.startswith(f"ARGUS-CLAIMS-RANKER run={run.resolve()} shard=r001\n"))
        rows = [json.loads(line) for line in text.split("## Claims\n", 1)[1].splitlines()]
        self.assertEqual([r["id"] for r in rows], ["C-001", "C-002", "C-003"])
        self.assertEqual(set(rows[0]), {"id", "kind", "checkability", "page", "claim"})
        self.assertEqual(rows[0]["page"], "https://acme.example/")
        self.assertEqual(rows[0]["claim"], "Acme claim number 1.")
        # a ranker sees the claims and nothing a check or a grader made
        for word in ("verdict", "evidence", "refs", "sources/"):
            self.assertNotIn(word, text)

    def test_the_task_is_gone_for_an_unplanned_shard_and_once_ranked(self):
        run = listed_run(self.root, 3)
        server = mcp_server.Server(self.root, "test")
        self.assertEqual(server.call("task", {"run": str(run), "unit": "r001", "lease": "none"}),
                         (mcp_server.SHARD_GONE, True))  # no plan yet
        run_cli(["rank", "next", run, "--header-only"])
        self.assertEqual(server.call("task", {"run": str(run), "unit": "r002", "lease": "none"}),
                         (mcp_server.SHARD_GONE, True))
        self.write_answers(run, {"r001": answer(["C-001", "C-002", "C-003"], ["high"])})
        self.assertEqual(run_cli(["rank", "accept", run, run / "rank" / "answers.json"])[0], 0)
        self.assertEqual(server.call("task", {"run": str(run), "unit": "r001", "lease": "none"}),
                         (mcp_server.SHARD_GONE, True))


class RankAccept(Base):
    def plan(self, n=4):
        run = listed_run(self.root, n)
        run_cli(["rank", "next", run, "--header-only"])
        return run, [TS.cid(i) for i in range(1, n + 1)]

    def accept(self, run, value):
        self.write_answers(run, value)
        return run_cli(["rank", "accept", run, run / "rank" / "answers.json"])

    def test_a_good_answer_writes_ranking_json_in_the_rankers_order(self):
        run, ids = self.plan()
        order = ["C-003", "C-001", "C-004", "C-002"]
        code, out, err = self.accept(run, {"r001": answer(order, ["high", "high", "medium", "low"])})
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out), {"ranked": 4, "shards": 1, "high": 2, "medium": 1, "low": 1})
        ranking = TS.read_json(run / "ranking.json")["ranking"]
        self.assertEqual([r["id"] for r in ranking], order)
        self.assertEqual(ranking[0], {"id": "C-003", "importance": "high", "why": "A reader would act on it."})

    def test_a_bad_answer_is_refused_and_writes_nothing(self):
        run, ids = self.plan()
        good = answer(ids, ["high", "medium"])["ranking"]
        cases = {
            "an id missing": {"ranking": good[:-1]},
            "an id twice": {"ranking": good[:3] + [good[0]]},
            "an unknown label": {"ranking": [{**good[0], "importance": "urgent"}] + good[1:]},
            "an id that isn't a claim": {"ranking": [{**good[0], "id": "C-099"}] + good[1:]},
            "no reason": {"ranking": [{**good[0], "why": "  "}] + good[1:]},
            "a reason that isn't text": {"ranking": [{**good[0], "why": 3}] + good[1:]},
            "an item without its reason": {"ranking": [{"id": good[0]["id"], "importance": "high"}] + good[1:]},
            "an item without its id": {"ranking": [{"importance": "high", "why": "w"}] + good[1:]},
            "an extra key on the answer": {"ranking": good, "note": "x"},
            "no ranking list": {"order": good},
            "not an object": [good],
        }
        for name, bad in cases.items():
            with self.subTest(name):
                code, _out, err = self.accept(run, {"r001": bad})
                self.assertEqual(code, 3)
                self.assertTrue(err.startswith("RANKING_INVALID: r001: "), err)
                self.assertFalse((run / "ranking.json").exists())
        for name, whole in (("a shard missing", {}), ("a shard not planned", {"r001": {"ranking": good}, "r002": {"ranking": []}})):
            with self.subTest(name):
                self.assertEqual(self.accept(run, whole)[0], 3)
                self.assertFalse((run / "ranking.json").exists())

    def test_a_key_the_format_has_not_on_an_item_is_dropped_and_counted(self):
        # A ranker of a long shard sometimes adds a key to one item ("kind_note": null, "kind": "conduct"; run
        # a-20261209T085355, 416 claims). The ranking itself is whole, so the run goes on: the key is dropped, and the
        # line says how many were.
        run, ids = self.plan()
        good = answer(ids, ["high", "medium"])["ranking"]
        extra = [{**good[0], "kind_note": None}, good[1], {**good[2], "kind": "conduct", "rank": 3}, good[3]]
        code, out, err = self.accept(run, {"r001": {"ranking": extra}})
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out), {"ranked": 4, "shards": 1, "high": 2, "medium": 2, "low": 0,
                                           "extra_keys_dropped": 3})
        for row in TS.read_json(run / "ranking.json")["ranking"]:
            self.assertEqual(set(row), {"id", "importance", "why"})

    def test_the_refusal_names_the_problem(self):
        run, ids = self.plan()
        good = answer(ids, ["high"])["ranking"]
        self.assertIn("C-004 is missing", self.accept(run, {"r001": {"ranking": good[:-1]}})[2])
        self.assertIn("C-001 appears twice", self.accept(run, {"r001": {"ranking": good + [good[0]]}})[2])
        self.assertIn("'urgent'", self.accept(run, {"r001": {"ranking": [{**good[0], "importance": "urgent"}] + good[1:]}})[2])

    def test_a_ranking_is_accepted_once_and_not_without_a_plan(self):
        run, ids = self.plan()
        self.assertEqual(self.accept(run, {"r001": answer(ids, ["high"])})[0], 0)
        self.assertTrue(self.accept(run, {"r001": answer(ids, ["high"])})[2].startswith("RANKED: "))
        fresh = listed_run(self.root, 3, name="fresh")
        (fresh / "rank").mkdir()
        TS.write_json(fresh / "rank" / "answers.json", {})
        self.refused(["rank", "accept", fresh, fresh / "rank" / "answers.json"], "NOT_PLANNED")

    def test_the_order_follows_the_labels_when_an_answer_puts_them_out_of_order(self):
        run, ids = self.plan()
        out_of_order = {"r001": {"ranking": [
            {"id": "C-001", "importance": "medium", "why": "w"}, {"id": "C-002", "importance": "high", "why": "w"},
            {"id": "C-003", "importance": "low", "why": "w"}, {"id": "C-004", "importance": "high", "why": "w"}]}}
        self.assertEqual(self.accept(run, out_of_order)[0], 0)
        self.assertEqual([r["id"] for r in TS.read_json(run / "ranking.json")["ranking"]],
                         ["C-002", "C-004", "C-001", "C-003"])

    def test_shards_merge_into_one_global_order(self):
        # shard 1 has two high claims, shard 2 four: each claim's place among its shard's claims of its label decides,
        # so the two shards interleave in proportion to their size; ties go to the earlier shard
        a = [{"id": "A1", "importance": "high", "why": "w"}, {"id": "A2", "importance": "high", "why": "w"},
             {"id": "A3", "importance": "low", "why": "w"}]
        b = [{"id": "B1", "importance": "high", "why": "w"}, {"id": "B2", "importance": "high", "why": "w"},
             {"id": "B3", "importance": "high", "why": "w"}, {"id": "B4", "importance": "high", "why": "w"},
             {"id": "B5", "importance": "medium", "why": "w"}, {"id": "B6", "importance": "low", "why": "w"}]
        got = [i["id"] for i in rank.merge([a, b])]
        # high: A1 .25, A2 .75, B1 .125, B2 .375, B3 .625, B4 .875; medium: B5; low: A3 .5, B6 .5 (A first)
        self.assertEqual(got, ["B1", "A1", "B2", "B3", "A2", "B4", "B5", "A3", "B6"])
        self.assertEqual(got, [i["id"] for i in rank.merge([a, b])])  # deterministic
        self.assertEqual([i["id"] for i in rank.merge([b[:2]])], ["B1", "B2"])  # one shard: the ranker's order

    def test_several_shards_end_to_end(self):
        run = listed_run(self.root, 7)
        old = rank.SHARD_CLAIMS
        rank.SHARD_CLAIMS = 4
        self.addCleanup(setattr, rank, "SHARD_CLAIMS", old)
        run_cli(["rank", "next", run, "--header-only"])
        value = {"r001": answer(["C-001", "C-002", "C-003", "C-004"], ["high", "low"]),
                 "r002": answer(["C-005", "C-006", "C-007"], ["high", "medium"])}
        code, out, err = self.accept(run, value)
        self.assertEqual(code, 0, err)
        ranking = TS.read_json(run / "ranking.json")["ranking"]
        self.assertEqual(sorted(r["id"] for r in ranking), [TS.cid(i) for i in range(1, 8)])
        # r001: C-001 high, C-002 low, C-003 high, C-004 low; r002: C-005 high, C-006 medium, C-007 high
        self.assertEqual([r["importance"] for r in ranking], ["high"] * 4 + ["medium"] + ["low"] * 2)
        self.assertEqual([r["id"] for r in ranking][:4], ["C-001", "C-005", "C-003", "C-007"])

    def test_the_dropped_keys_of_every_shard_are_counted(self):
        # A run of over SHARD_CLAIMS claims has several rankers, and any of them may add a key. The count is the sum
        # over all shards: 2 in r001 and 1 in r002 make 3 (counting one shard alone gives 2 or 1).
        run = listed_run(self.root, 7)
        old = rank.SHARD_CLAIMS
        rank.SHARD_CLAIMS = 4
        self.addCleanup(setattr, rank, "SHARD_CLAIMS", old)
        run_cli(["rank", "next", run, "--header-only"])
        first = answer(["C-001", "C-002", "C-003", "C-004"], ["high", "low"])["ranking"]
        second = answer(["C-005", "C-006", "C-007"], ["high", "medium"])["ranking"]
        first[0] = {**first[0], "kind_note": None}
        first[3] = {**first[3], "kind": "conduct"}
        second[1] = {**second[1], "rank": 2}
        code, out, err = self.accept(run, {"r001": {"ranking": first}, "r002": {"ranking": second}})
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["extra_keys_dropped"], 3)
        self.assertEqual(json.loads(out)["shards"], 2)
        for row in TS.read_json(run / "ranking.json")["ranking"]:
            self.assertEqual(set(row), {"id", "importance", "why"})


class Select(Base):
    def test_the_default_selects_at_most_25_all_high(self):
        run = self.ranked(40, [("high", 40)])
        code, sel, err = self.select(run, "--max", "25", "--importance", "high")
        self.assertEqual(code, 0, err)
        self.assertEqual(len(sel["selected"]), 25)
        self.assertEqual(sel["left_out"], {"high": 15, "medium": 0, "low": 0})
        self.assertEqual(run_cli(["select", run])[0], 3)  # already selected

    def test_the_default_when_no_flag_is_25_and_high(self):
        run = self.ranked(40, [("high", 30), ("medium", 10)])
        code, sel, err = self.select(run)
        self.assertEqual(code, 0, err)
        self.assertEqual((sel["max"], sel["importance"], len(sel["selected"])), (25, "high", 25))
        labels = {r["id"]: r["importance"] for r in TS.read_json(run / "ranking.json")["ranking"]}
        self.assertEqual({labels[i] for i in sel["selected"]}, {"high"})

    def test_40_high_give_25_and_8_high_give_8(self):
        run = self.ranked(40, [("high", 40)])
        self.assertEqual(len(self.select(run)[1]["selected"]), 25)
        run = self.ranked_in("few", 20, [("high", 8), ("medium", 12)])
        sel = self.select(run)[1]
        self.assertEqual(len(sel["selected"]), 8)
        self.assertEqual(sel["left_out"], {"high": 0, "medium": 12, "low": 0})

    def ranked_in(self, name, n, plan):
        run = listed_run(self.root, n, name=name)
        run_cli(["rank", "next", run, "--header-only"])
        labels = [label for label, count in plan for _ in range(count)]
        self.write_answers(run, {"r001": {"ranking": [
            {"id": TS.cid(i + 1), "importance": labels[i], "why": "w"} for i in range(n)]}})
        self.assertEqual(run_cli(["rank", "accept", run, run / "rank" / "answers.json"])[0], 0)
        return run

    def test_the_smaller_limit_wins_both_ways(self):
        run = self.ranked_in("a", 30, [("high", 10), ("medium", 15), ("low", 5)])
        sel = self.select(run, "--max", "5", "--importance", "medium")[1]
        self.assertEqual(len(sel["selected"]), 5)  # 25 are at or above medium, the max cuts to 5
        self.assertEqual(sel["left_out"], {"high": 5, "medium": 15, "low": 5})
        run = self.ranked_in("b", 30, [("high", 12), ("medium", 13), ("low", 5)])
        sel = self.select(run, "--max", "50", "--importance", "high")[1]
        self.assertEqual(len(sel["selected"]), 12)  # the floor cuts to 12, the max allows 50
        self.assertEqual(sel["left_out"], {"high": 0, "medium": 13, "low": 5})
        run = self.ranked_in("c", 30, [("high", 10), ("medium", 15), ("low", 5)])
        sel = self.select(run, "--max", "100", "--importance", "low")[1]
        self.assertEqual(len(sel["selected"]), 30)
        self.assertEqual(sel["left_out"], {"high": 0, "medium": 0, "low": 0})

    def test_the_order_is_the_rankers_order(self):
        run = listed_run(self.root, 6)
        run_cli(["rank", "next", run, "--header-only"])
        order = [("C-005", "high"), ("C-002", "high"), ("C-006", "high"), ("C-001", "medium"), ("C-004", "medium"),
                 ("C-003", "low")]
        self.write_answers(run, {"r001": {"ranking": [{"id": i, "importance": l, "why": "w"} for i, l in order]}})
        self.assertEqual(run_cli(["rank", "accept", run, run / "rank" / "answers.json"])[0], 0)
        sel = self.select(run, "--max", "4", "--importance", "medium")[1]
        self.assertEqual(sel["selected"], ["C-005", "C-002", "C-006", "C-001"])

    def test_what_is_written(self):
        run = self.ranked_in("w", 10, [("high", 4), ("medium", 6)])
        before = (run / "claims.jsonl").read_bytes()
        sel = self.select(run, "--max", "3", "--importance", "high")[1]
        self.assertEqual(set(sel), {"max", "importance", "listed", "selected", "left_out"})
        self.assertEqual(sel["listed"], 10)
        self.assertEqual(TS.read_json(run / "selection.json"), sel)
        self.assertEqual((run / "claims-all.jsonl").read_bytes(), before)  # the whole list, byte for byte
        lines = before.decode("utf-8").splitlines(keepends=True)
        kept = [line for line in lines if json.loads(line)["id"] in sel["selected"]]
        self.assertEqual((run / "claims.jsonl").read_text(encoding="utf-8"), "".join(kept))  # same lines, file order
        self.assertEqual(ids_of(run), ["C-001", "C-002", "C-003"])

    def test_refusals_change_nothing(self):
        unranked = listed_run(self.root, 3, name="unranked")
        self.refused(["select", unranked], "NOT_RANKED")
        run = self.ranked_in("r", 6, [("medium", 6)])
        before = (run / "claims.jsonl").read_bytes()
        self.refused(["select", run], "NOTHING_SELECTED")  # no high claim: nothing to check
        for flags in (["--max", "0"], ["--max", "-3"]):
            self.refused(["select", run, *flags], "SETTINGS_INVALID")
        self.assertEqual(run_cli(["select", run, "--importance", "urgent"])[0], 2)
        self.assertEqual((run / "claims.jsonl").read_bytes(), before)
        self.assertFalse((run / "claims-all.jsonl").exists() or (run / "selection.json").exists())
        self.assertEqual(self.select(run, "--importance", "medium")[0], 0)
        self.refused(["select", run, "--importance", "low"], "SELECTED")
        checked = TS.make_run(self.root, name="checked", n=3)
        self.refused(["select", checked], "CHECKED")

    def test_a_ranking_that_does_not_match_the_list_is_refused(self):
        run = self.ranked_in("m", 4, [("high", 4)])
        ranking = TS.read_json(run / "ranking.json")
        ranking["ranking"].pop()
        TS.write_json(run / "ranking.json", ranking)
        self.refused(["select", run], "RANKING_INVALID")

    def test_from_settings_reads_the_audits_settings_file(self):
        run = self.ranked_in("s", 30, [("high", 10), ("medium", 20)])
        TS.write_json(self.root / "s.onedroid.json", {"public": False, "max": 4, "importance": "medium"})
        code, out, err = run_cli(["select", run, "--from-settings"])
        self.assertEqual(code, 0, err)
        sel = json.loads(out)
        self.assertEqual((sel["max"], sel["importance"], len(sel["selected"])), (4, "medium", 4))

    def test_from_settings_without_the_file_is_25_and_high(self):
        run = self.ranked_in("d", 30, [("high", 30)])
        sel = json.loads(run_cli(["select", run, "--from-settings"])[1])
        self.assertEqual((sel["max"], sel["importance"], len(sel["selected"])), (25, "high", 25))

    def test_from_settings_refuses_a_bad_file_and_a_mix_with_flags(self):
        run = self.ranked_in("b", 5, [("high", 5)])
        for bad in ({"max": "many"}, {"max": 0}, {"importance": "top"}, {"max": True}):
            TS.write_json(self.root / "b.onedroid.json", bad)
            self.refused(["select", run, "--from-settings"], "SETTINGS_INVALID")
        self.refused(["select", run, "--from-settings", "--max", "3"], "INPUT_INVALID")
        self.assertFalse((run / "selection.json").exists())

    def test_a_crash_after_claims_json_is_finished_by_a_second_select(self):
        run = self.ranked_in("c", 10, [("high", 5), ("medium", 5)])
        sel = self.select(run, "--max", "3")[1]
        (run / "selection.json").unlink()  # the mark is written last: this is a select that stopped before it
        again = self.select(run, "--max", "3")[1]
        self.assertEqual(again, sel)
        self.assertEqual(len((run / "claims-all.jsonl").read_text(encoding="utf-8").splitlines()), 10)


class Status(Base):
    def status(self, run):
        code, out, err = run_cli(["plugin", "status", run])
        self.assertEqual(code, 0, err)
        return json.loads(out)["next"]

    def test_a_resumed_run_picks_up_at_rank_then_select_then_check(self):
        run = TS.complete_fetch(listed_run(self.root, 5))
        self.assertEqual(self.status(run), "rank")
        run_cli(["rank", "next", run, "--header-only"])
        self.assertEqual(self.status(run), "rank")  # planned, not ranked
        self.write_answers(run, {"r001": answer([TS.cid(i) for i in range(1, 6)], ["high"])})
        run_cli(["rank", "accept", run, run / "rank" / "answers.json"])
        self.assertEqual(self.status(run), "select")
        run_cli(["select", run])
        self.assertEqual(self.status(run), "split")  # one fact per claim, after select
        (run / "split.json").write_text("{}", encoding="utf-8")
        self.assertEqual(self.status(run), "check")

    def test_a_run_already_checked_goes_on_whatever_it_holds(self):
        run = TS.make_run(self.root, name="old", n=3)
        TS.write_json(run / "http-cache.json", {})
        self.assertNotIn(self.status(run), ("rank", "select"))


class GatesAcceptASelectedRun(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def selected_run(self):
        """test_gates' clean run (three claims, passes every gate), ranked and cut to the two high ones, with the
        passes the grading would have written for those two."""
        run = TG.make_run(self.root)
        meta = TS.read_json(run / "run.json")
        meta.update(run_id="run", front_door="session", exclusions=[])
        TS.write_json(run / "run.json", meta)
        run_cli(["rank", "next", run, "--header-only"])
        labels = {"C-001": "high", "C-002": "low", "C-003": "high"}
        (run / "rank").mkdir(exist_ok=True)
        TS.write_json(run / "rank" / "answers.json", {"r001": {"ranking": [
            {"id": i, "importance": labels[i], "why": "w"} for i in ("C-001", "C-003", "C-002")]}})
        self.assertEqual(run_cli(["rank", "accept", run, run / "rank" / "answers.json"])[0], 0)
        self.assertEqual(run_cli(["select", run, "--max", "25", "--importance", "high"])[0], 0)
        # the holdout gate wants a holdout.jsonl of a session run; it is not what these tests are about
        TS.write_json(run / "run.json", {**TS.read_json(run / "run.json"), "front_door": "service"})
        for name, rows in (("prove.jsonl", TG.PROVE), ("disprove.jsonl", TG.DISPROVE)):
            (run / name).write_text(TG._rows([r for r in rows if r["id"] != "C-002"]), encoding="utf-8")
        return run

    def test_the_assertions_and_the_hard_gates_pass(self):
        run = self.selected_run()
        self.assertEqual(ids_of(run), ["C-001", "C-003"])
        result = gates.run_gates(run)
        by = {g["id"]: g for g in result["gates"]}
        self.assertEqual(by["A1"]["result"], "pass", by["A1"])
        self.assertEqual(by["A2"]["result"], "pass", by["A2"])
        self.assertEqual(result["outcome"], "pass", result)

    def test_g5_counts_what_the_lister_proposed_not_the_selection(self):
        run = self.selected_run()
        (run / "lister-rejects.jsonl").write_text("".join(
            json.dumps({"shard": "s001", "proposed_text": f"x{i}", "reason": "not-verbatim"}) + "\n" for i in range(2)),
            encoding="utf-8")
        # 3 listed claims, all new, and 2 rejects: 2 of 5 is over the 2% limit however the claims are counted, so list more
        rows = [{"id": f"C-{n:03d}", "claim": f"c{n}", "kind": "number", "checkability": "A", "status": "new",
                 "sources": [{"url": "https://acme.example/", "locator": "sources/site.md L2"}]} for n in range(1, 201)]
        (run / "claims-all.jsonl").write_text(TG._rows(rows), encoding="utf-8")
        self.assertEqual(gates.g5_lister(run)["result"], "pass")  # 2 of 202 is 1%
        (run / "claims-all.jsonl").unlink()  # without the whole list, 2 of 4 would fail it
        self.assertEqual(gates.g5_lister(run)["result"], "fail")


class Holdout(Base):
    def test_fewer_than_21_selected_claims_are_all_drawn(self):
        import gate
        run = self.ranked_in_checked(8)
        self.assertEqual(gate.drawn_ids(run, gate.DRAW_N, "acme-r1"), [TS.cid(i) for i in range(1, 9)])

    def test_more_than_21_draw_21(self):
        import gate
        run = self.ranked_in_checked(25)
        drawn = gate.drawn_ids(run, gate.DRAW_N, "acme-r1")
        self.assertEqual(len(drawn), 21)
        self.assertEqual(len(set(drawn)), 21)

    def ranked_in_checked(self, n):
        """n selected claims with their check rows, as check would have written them."""
        run = listed_run(self.root, n + 5)
        run_cli(["rank", "next", run, "--header-only"])
        items = [{"id": TS.cid(i + 1), "importance": "high" if i < n else "low", "why": "w"} for i in range(n + 5)]
        self.write_answers(run, {"r001": {"ranking": items}})
        run_cli(["rank", "accept", run, run / "rank" / "answers.json"])
        self.assertEqual(run_cli(["select", run])[0], 0)
        (run / "checks.jsonl").write_text("".join(json.dumps({"id": i, "types": [], "checks": []}) + "\n"
                                                  for i in ids_of(run)), encoding="utf-8")
        return run


if __name__ == "__main__":
    unittest.main()
