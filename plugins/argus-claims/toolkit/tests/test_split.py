# SPDX-License-Identifier: Apache-2.0
"""One fact per claim (step 4c): `split next`, `split accept`, the children in claims.jsonl, the parent's computed verdict,
the register and the report. No Claude Code, no model, no network."""
import json
import pathlib
import re
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import coverage  # noqa: E402
import mcp_server  # noqa: E402
import merge_run  # noqa: E402
import register  # noqa: E402
import split  # noqa: E402
import test_session as TS  # noqa: E402
import verdict  # noqa: E402

run_cli = TS.run_cli
A11 = "Version 2 ships in March with 11 languages"
A11_KIDS = ["Version 2 ships", "ships in March", "with 11 languages"]  # spans only: check_children's unit cases
# the splitter's answer: the head goes in front of each part that starts after the claim's first word
A11_ANSWER = {"head": "Version 2 ships", "children": ["Version 2 ships", "in March", "with 11 languages"]}
A11_PARTS = ["Version 2 ships", "Version 2 ships in March", "Version 2 ships with 11 languages"]


def selected_run(root, texts, name="acme-r1"):
    """A run that is listed, ranked and selected and nothing more: claims.jsonl holds `texts` as C-001..., selection.json
    names them, no checks.jsonl."""
    run = TS.make_run(root, name=name, n=len(texts))
    (run / "checks.jsonl").unlink()
    rows = [json.loads(x) for x in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
    for row, text in zip(rows, texts):
        row["claim"] = text
    (run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
    (run / "claims-all.jsonl").write_bytes((run / "claims.jsonl").read_bytes())
    ids = [r["id"] for r in rows]
    TS.write_json(run / "ranking.json", {"ranking": [{"id": i, "importance": "high", "why": "x"} for i in ids]})
    TS.write_json(run / "selection.json", {"max": 25, "importance": "high", "listed": len(ids), "selected": ids,
                                           "left_out": {"high": 0, "medium": 0, "low": 0}})
    (run / "claims.md").write_text("| https://acme.example/ | sources/page.html | 200 | 10 | %s |\n" % TS.sha(TS.PAGE),
                                   encoding="utf-8")
    return run


def answers(run, **by_id):
    """The splitters' answer file: {"p001": {"splits": [{"id", "children"}, ...]}}, [] for a claim not named. A value is
    the children, or a dict of children with head and tail."""
    ids = [json.loads(x)["id"] for x in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]

    def item(i):
        given = by_id.get(i.replace("-", "_"), [])
        return {"id": i, **given} if isinstance(given, dict) else {"id": i, "children": given}
    value = {"p001": {"splits": [item(i) for i in ids]}}
    path = run / "split" / "answers.json"
    path.parent.mkdir(exist_ok=True)
    TS.write_json(path, value)
    return path


def rows_of(run, name="claims.jsonl"):
    return [json.loads(x) for x in (run / name).read_text(encoding="utf-8").splitlines()]


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def split(self, run, **by_id):
        self.assertEqual(run_cli(["split", "next", run, "--header-only"])[0], 0)
        return run_cli(["split", "accept", run, answers(run, **by_id)])

    def refused(self, argv, code):
        got = run_cli(argv)
        self.assertEqual(got[0], 3, got)
        self.assertTrue(got[2].startswith(code + ": "), got[2])


class SplitNext(Base):
    def test_one_header_line_per_shard_and_a_plan(self):
        run = selected_run(self.root, [A11, "Acme is free"])
        code, out, err = run_cli(["split", "next", run, "--header-only"])
        self.assertEqual(code, 0, err)
        self.assertEqual([json.loads(x) for x in out.splitlines()],
                         [{"shard": "p001", "header": f"ARGUS-CLAIMS-SPLITTER run={run.resolve()} shard=p001"}])
        self.assertEqual(TS.read_json(run / "split" / "plan.json"), {"shards": [{"shard": "p001", "ids": ["C-001", "C-002"]}]})

    def test_the_task_the_splitter_reads_holds_the_claims_and_nothing_a_check_made(self):
        run = selected_run(self.root, [A11])
        run_cli(["split", "next", run, "--header-only"])
        text, is_error = mcp_server.Server(self.root, "test").call("task", {"run": str(run), "unit": "p001", "lease": "none"})
        self.assertFalse(is_error, text)
        self.assertTrue(text.startswith(f"ARGUS-CLAIMS-SPLITTER run={run.resolve()} shard=p001\n"))
        row = json.loads(text.split("## Claims\n", 1)[1].splitlines()[0])
        self.assertEqual((row["id"], row["claim"]), ("C-001", A11))
        for word in ("verdict", "evidence", "refs", "sources/"):
            self.assertNotIn(word, text)

    def test_refusals(self):
        self.refused(["split", "next", TS.make_run(self.root, name="checked", n=2)], "NOT_SELECTED")
        unselected = selected_run(self.root, [A11], name="unselected")
        (unselected / "selection.json").unlink()
        self.refused(["split", "next", unselected], "NOT_SELECTED")
        checked = selected_run(self.root, [A11], name="chk")
        (checked / "checks.jsonl").write_text("", encoding="utf-8")
        self.refused(["split", "next", checked], "CHECKED")
        done = selected_run(self.root, [A11], name="done")
        self.assertEqual(self.split(done)[0], 0)
        self.refused(["split", "next", done], "SPLIT")

    def test_the_plugin_status_knows_the_step(self):
        run = TS.complete_fetch(selected_run(self.root, [A11]))
        out = run_cli(["plugin", "status", run])[1]
        self.assertEqual(json.loads(out)["next"], "split")
        self.assertEqual(self.split(run)[0], 0)
        self.assertEqual(json.loads(run_cli(["plugin", "status", run])[1])["next"], "check")

    def test_the_agent_and_the_skill_exist(self):
        plugin = TOOLKIT.parent
        agent = (plugin / "agents" / "splitter.md").read_text(encoding="utf-8")
        self.assertIn("name: splitter", agent)
        self.assertIn("mcp__plugin_argus-claims_tools__task", agent)
        skill = (plugin / "skills" / "run" / "SKILL.md").read_text(encoding="utf-8")
        self.assertIn("4c. T split next RUN --header-only", skill)
        self.assertIn("argus-claims:splitter", skill)


class A1(Base):
    """The design's A1.1 to A1.4."""

    def test_a1_1_three_facts_make_three_children_and_the_parent_is_evidenced_only_when_all_are(self):
        run = selected_run(self.root, [A11])
        code, out, err = self.split(run, C_001=A11_ANSWER)
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out), {"claims": 1, "split": 1, "facts": 3, "not_split": 0, "checked": 3})
        rows = rows_of(run)
        self.assertEqual([r["id"] for r in rows], ["C-001", "C-001.1", "C-001.2", "C-001.3"])
        self.assertEqual(rows[0]["children"], ["C-001.1", "C-001.2", "C-001.3"])
        self.assertEqual([(r["parent"], r["claim"]) for r in rows[1:]], [("C-001", k) for k in A11_PARTS])
        self.assertEqual(rows[1]["sources"], rows[0]["sources"])
        self.assertEqual(rows_of(run, "claims-all.jsonl")[0].get("children"), None)  # the lister's list is left as it was
        self.assertEqual(TS.read_json(run / "split.json")["split"], {"C-001": ["C-001.1", "C-001.2", "C-001.3"]})

    def grade(self, run, proves, disproves=None):
        kids = [r["id"] for r in rows_of(run) if "parent" in r]
        prove = [{"id": k, "evidence": e, "uncovered": [], "refs": [{"ref": "sources/page.html#L1", "quote": "We build houses."}]
                  if e == "artefact" else [], "note": "n"} for k, e in zip(kids, proves)]
        disprove = [{"id": k, "contradiction": c, "refs": [{"ref": "sources/page.html#L1", "quote": "We build houses."}]
                     if c == "yes" else [], "note": "n"} for k, c in zip(kids, disproves or ["no"] * len(kids))]
        for name, rows in (("prove.jsonl", prove), ("disprove.jsonl", disprove)):
            (run / name).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")

    def test_the_children_are_the_grading_units_and_the_parent_is_never_graded(self):
        run = selected_run(self.root, [A11, "Acme is free"])
        self.assertEqual(self.split(run, C_001=A11_ANSWER)[0], 0)
        import grade_request
        self.assertEqual([cid for cid, _ in grade_request.claims(run)], ["C-001.1", "C-001.2", "C-001.3", "C-002"])
        self.assertEqual(run_cli(["check", run])[0] in (0, 1, 3), True)
        checks = [r["id"] for r in rows_of(run, "checks.jsonl")] if (run / "checks.jsonl").exists() else []
        self.assertNotIn("C-001", checks)

    def test_the_parent_verdict_is_computed(self):
        run = selected_run(self.root, [A11])
        self.assertEqual(self.split(run, C_001=A11_ANSWER)[0], 0)
        self.grade(run, ["artefact"] * 3)
        got = {r["id"]: r for r in verdict.load_run_all(run)}
        self.assertEqual(got["C-001"]["verdict"], "EVIDENCED")
        self.assertEqual(got["C-001"]["children"], ["C-001.1", "C-001.2", "C-001.3"])
        self.grade(run, ["artefact", "none", "artefact"])
        got = {r["id"]: r for r in verdict.load_run_all(run)}
        self.assertEqual((got["C-001"]["verdict"], got["C-001"]["not_shown"]), ("NO EVIDENCE PUBLISHED", "C-001.2"))
        self.grade(run, ["artefact", "none", "artefact"], ["no", "no", "yes"])
        self.assertEqual({r["id"]: r for r in verdict.load_run_all(run)}["C-001"]["verdict"], "CONTRADICTED")
        self.assertFalse(any(r["id"] == "C-001" for r in verdict.load_run(run)))  # never a graded row

    def test_the_register_has_the_parent_with_its_computed_verdict_and_the_children_with_parent(self):
        run = selected_run(self.root, [A11])
        self.assertEqual(self.split(run, C_001=A11_ANSWER)[0], 0)
        self.grade(run, ["artefact", "none", "artefact"])
        rows = register.build_register(run, "acme-r1", "acme.example")
        for r in rows:
            register.validate_row(r)
        by_id = {r["id"]: r for r in rows}
        self.assertEqual([r["id"] for r in rows], ["C-001", "C-001.1", "C-001.2", "C-001.3"])
        self.assertEqual((by_id["C-001"]["verdict"], by_id["C-001"]["not_shown"], by_id["C-001"]["refs"]),
                         ("no_evidence_published", "C-001.2", []))
        self.assertEqual(by_id["C-001"]["children"], ["C-001.1", "C-001.2", "C-001.3"])
        self.assertEqual([by_id[k]["parent"] for k in ("C-001.1", "C-001.2", "C-001.3")], ["C-001"] * 3)
        self.assertEqual(by_id["C-001.1"]["verdict"], "evidenced")
        self.assertNotIn("parent", by_id["C-001"])

    def test_a1_2_a_split_that_drops_a_qualifier_or_a_date_is_refused_and_the_claim_stays_whole(self):
        run = selected_run(self.root, ["Acme supports up to 5 seats since March 2020", "Acme runs in Frankfurt and in London"])
        code, out, err = self.split(run, C_001=["Acme supports", "5 seats since March 2020"],
                                    C_002={"head": "Acme runs", "children": ["Acme runs in Frankfurt", "in London"]})
        self.assertEqual(code, 0, err)
        rows = rows_of(run)
        self.assertEqual([r["id"] for r in rows], ["C-001", "C-002", "C-002.1", "C-002.2"])
        self.assertEqual(rows[0]["split"], "not split: coverage up to")
        self.assertNotIn("children", rows[0])
        self.assertEqual(TS.read_json(run / "split.json")["not_split"], {"C-001": "not split: coverage up to"})
        run2 = selected_run(self.root, ["Acme supports 5 seats since March 2020"], name="dates")
        self.split(run2, C_001=["Acme supports 5 seats", "since"])
        self.assertEqual(rows_of(run2)[0]["split"], "not split: coverage March")

    def test_a1_3_a_one_fact_claim_is_not_split(self):
        run = selected_run(self.root, ["Acme is free", "Acme is open source"])
        code, out, err = self.split(run, C_002=["Acme is open source"])
        self.assertEqual(code, 0, err)
        rows = rows_of(run)
        self.assertEqual([r["id"] for r in rows], ["C-001", "C-002"])  # [] is not split
        self.assertNotIn("split", rows[0])
        self.assertEqual(rows[1]["split"], "not split: one part")  # one child is refused as one part
        self.assertEqual(json.loads(out)["not_split"], 1)

    def test_the_other_refusals_of_the_check_keep_the_claim_whole(self):
        text = "Acme builds houses and sells cars"
        cases = {"not a span": ["Acme builds houses", "Acme sells cars"], "nine children": [f"{w}" for w in text.split()] + ["x", "y", "z"],
                 "an empty child": ["Acme builds houses", " "]}
        for n, (name, kids) in enumerate(cases.items()):
            run = selected_run(self.root, [text], name=f"r{n}")
            self.assertEqual(self.split(run, C_001=kids)[0], 0, name)
            self.assertTrue(rows_of(run)[0]["split"].startswith("not split: "), name)
            self.assertNotIn("children", rows_of(run)[0])

    def test_the_whole_text_as_a_part_keeps_the_claim_whole(self):
        # it was accepted until the head and tail; a part that says the whole claim checks nothing apart (trilix, rule 3)
        text = "Acme builds houses and sells cars"
        run = selected_run(self.root, [text])
        self.assertEqual(self.split(run, C_001={"head": "Acme", "children": [text, "sells cars"]})[0], 0)
        self.assertEqual([r["id"] for r in rows_of(run)], ["C-001"])
        self.assertEqual(rows_of(run)[0]["split"], "not split: duplicate part")

    def test_the_answers_that_are_refused_as_answers(self):
        run = selected_run(self.root, [A11, "Acme is free"])
        run_cli(["split", "next", run, "--header-only"])
        good = {"id": "C-002", "children": []}
        cases = {"a claim missing": [{"id": "C-001", "children": []}], "an unknown id": [{"id": "C-009", "children": []}, good],
                 "an id twice": [{"id": "C-001", "children": []}, {"id": "C-001", "children": []}, good],
                 "children not texts": [{"id": "C-001", "children": [1, 2]}, good],
                 "an extra key": [{"id": "C-001", "children": [], "why": "x"}, good]}
        for name, items in cases.items():
            TS.write_json(run / "split" / "answers.json", {"p001": {"splits": items}})
            got = run_cli(["split", "accept", run, run / "split" / "answers.json"])
            self.assertEqual(got[0], 3, (name, got))
            self.assertTrue(got[2].startswith("SPLIT_INVALID: "), (name, got[2]))
            self.assertFalse((run / "split.json").exists(), name)
        self.refused(["split", "accept", selected_run(self.root, [A11], name="noplan"), run / "split" / "answers.json"], "NOT_PLANNED")


class Coverage(unittest.TestCase):
    """One test per class of the coverage list: the parent holds the word, and a split that drops it is
    "not split: coverage <word>"."""
    CASES = {
        "numbers": ("The plan has 11 languages and ships weekly", ["The plan has", "languages and ships weekly"], "11"),
        "number words": ("We have ten offices and open on Sundays", ["We have", "offices and open on Sundays"], "ten"),
        "dates": ("The beta opened in March and runs daily", ["The beta opened in", "and runs daily"], "March"),
        "years": ("Founded in 1999 by two engineers", ["Founded in", "by two engineers"], "1999"),
        "names": ("Data is stored in Frankfurt and mirrored daily", ["Data is stored in", "and mirrored daily"], "Frankfurt"),
        "qualifiers": ("Sessions last up to eight hours", ["Sessions last", "eight hours"], "up to"),
        "negation": ("The agent does not store prompts and keeps logs", ["The agent does", "store prompts and keeps logs"], "not"),
        "negation suffix": ("The agent doesn't store prompts", ["The agent", "store prompts"], "n't"),
        "comparison": ("Builds are faster than before", ["Builds are faster", "before"], "than"),
        "symbols percent": ("Uptime is 99.9% every month", ["Uptime is 99.9", "every month"], "%"),
        "symbols currency": ("Plans cost $5 a month", ["Plans cost", "5 a month"], "$"),
        "units": ("Responses take 200 ms on average", ["Responses take 200", "on average"], "ms"),
        "time bounds": ("Support continues until 2030", ["Support continues", "2030"], "until"),
    }

    def test_each_class(self):
        for name, (parent, kids, word) in self.CASES.items():
            with self.subTest(name):
                self.assertIn(word, [w for _c, w in coverage.required(parent)])
                self.assertEqual(coverage.dropped(parent, kids), word)
                self.assertEqual(split.check_children(parent, kids), f"coverage {word}")

    def test_every_class_is_in_the_one_list(self):
        classes = {cls for parent, _k, _w in self.CASES.values() for cls, _w2 in coverage.required(parent)}
        classes |= {cls for cls, _w in coverage.required("Latency dropped by half and the service may restart")}
        self.assertEqual(classes, set(coverage.CLASSES))

    def test_a_split_that_keeps_every_word_passes(self):
        for parent, kids in ((A11, A11_KIDS), ("Uptime is 99.9% every month", ["Uptime is 99.9%", "every month"]),
                             ("The agent does not store prompts", ["The agent does not store", "does not store prompts"])):
            self.assertIsNone(coverage.dropped(parent, kids), parent)

    def test_each_class_through_split_accept(self):
        with tempfile.TemporaryDirectory() as tmp:
            for n, (name, (parent, kids, word)) in enumerate(self.CASES.items()):
                run = selected_run(pathlib.Path(tmp), [parent], name=f"c{n}")
                self.assertEqual(run_cli(["split", "next", run, "--header-only"])[0], 0)
                self.assertEqual(run_cli(["split", "accept", run, answers(run, C_001=kids)])[0], 0, name)
                self.assertEqual(rows_of(run)[0]["split"], f"not split: coverage {word}", name)

    def test_the_list_lives_in_one_module(self):
        for name in ("split.py", "askback.py"):
            text = (TOOLKIT / name).read_text(encoding="utf-8")
            self.assertIn("coverage", text, name)
            for word in ("up to", "at least", "approximately", "without", "within"):
                self.assertNotIn(f'"{word}"', text, name)


class OneFactRules(Base):
    """The rules R1 to R5 of the second review: one named test each, plus one per new class and one for "dangling"."""
    FRACTIONS = ("half", "quarter", "third", "twice", "double", "triple", "percent", "per cent")
    HEDGES = ("may", "might", "could", "can", "will", "would", "should", "expected", "planned")

    def test_r1_every_word_outside_the_joiners_is_held_by_the_children_with_multiplicity(self):
        parent = "the team builds houses and sells cars"
        self.assertEqual(split.check_children(parent, ["the team builds houses", "the team builds houses"]), "coverage sells")
        self.assertEqual(split.check_children(parent, ["the team builds houses", "the team"]), "coverage sells")
        # a joiner may be dropped
        self.assertIsNone(split.check_children(parent, ["the team builds houses", "sells cars"]))
        # the same word used twice: its second use may not be dropped
        twice = "Tickets sold 5 on Monday and 5 on Friday"
        self.assertEqual(split.check_children(twice, ["Tickets sold 5 on Monday", "on Friday"]), "coverage 5")
        again = "the box holds red pens and red cups"
        self.assertEqual(split.check_children(again, ["the box holds red pens", "red pens"]), "coverage cups")
        self.assertEqual(split.check_children("the box holds pens that are red while the bin holds red cups",
                                              ["the box holds pens that are red", "the bin holds"]), "coverage red")

    def test_r1_through_split_accept_keeps_the_claim_whole(self):
        run = selected_run(self.root, ["the team builds houses and sells cars"])
        self.assertEqual(self.split(run, C_001=["the team builds houses", "the team builds houses"])[0], 0)
        self.assertEqual(rows_of(run)[0]["split"], "not split: coverage sells")

    def test_r2_the_reviser_check_has_fractions_and_hedges_and_counts_numbers_with_multiplicity(self):
        parent = "The plan has 5 seats and 5 rooms"
        kids = ["The plan has 5 seats.", "The plan has rooms."]
        self.assertEqual(coverage.dropped(parent, kids), "5")
        self.assertEqual(split.check_children(parent, kids, verbatim=False), "coverage 5")
        self.assertIsNone(split.check_children(parent, ["The plan has 5 seats.", "The plan has 5 rooms."], verbatim=False))
        self.assertTrue({"fractions", "hedges"} <= set(coverage.CLASSES))

    def test_r2_class_fractions(self):
        for word in self.FRACTIONS:
            with self.subTest(word):
                parent = f"Output stays {word} stable today"
                kids = ["Output stays stable", "It is today"]
                self.assertIn(("fractions", word), coverage.required(parent))
                self.assertEqual(coverage.dropped(parent, kids), word)
                self.assertEqual(split.check_children(parent, kids, verbatim=False), f"coverage {word}")
                self.assertIsNone(coverage.dropped(parent, [f"Output stays {word} stable", "It is today"]))

    def test_r2_class_hedges(self):
        for word in self.HEDGES:
            with self.subTest(word):
                parent = f"The service {word} restart nightly"
                kids = ["The service restarts", "It runs nightly"]
                self.assertIn(("hedges", word), coverage.required(parent))
                self.assertEqual(coverage.dropped(parent, kids), word)
                self.assertEqual(split.check_children(parent, kids, verbatim=False), f"coverage {word}")
                self.assertIsNone(coverage.dropped(parent, [f"The service {word} restart", "It runs nightly"]))

    def test_r3_a_child_must_start_and_end_on_word_boundaries_of_the_claim(self):
        parent = "Acme ships all 15 seats"
        msg = "a child is not a span of the claim"
        self.assertEqual(split.check_children(parent, ["Acme ships all 15 seats", "5 seats"]), msg)
        self.assertEqual(split.check_children(parent, ["Acme ship", "all 15 seats"]), msg)
        self.assertEqual(split.check_children(parent, ["cme ships", "all 15 seats"]), msg)
        self.assertEqual(split.check_children(parent, ["Acme ships all 1", "all 15 seats"]), msg)
        self.assertIsNone(split.check_children(parent, ["Acme ships", "all 15 seats"]))
        run = selected_run(self.root, [parent])
        self.assertEqual(self.split(run, C_001=["Acme ships all 15 seats", "5 seats"])[0], 0)
        self.assertEqual(rows_of(run)[0]["split"], f"not split: {msg}")

    def test_r4_a_child_may_not_end_on_a_word_that_limits_it(self):
        cases = {
            "negation": ("The agent does not store prompts", ["The agent does not", "store prompts"], "not"),
            "negation suffix": ("The agent doesn't store prompts", ["The agent doesn't", "store prompts"], "n't"),
            "qualifier": ("Sessions last up to eight hours", ["Sessions last up to", "up to eight hours"], "up to"),
            "comparison": ("Builds are faster than before", ["Builds are faster than", "faster than before"], "than"),
            "time bound": ("Support runs before 2030", ["Support runs before", "before 2030"], "before"),
            "fraction": ("Latency dropped by half", ["Latency dropped by half", "Latency dropped"], "half"),
            "hedge": ("The service may restart nightly", ["The service may", "restart nightly"], "may"),
        }
        for name, (parent, kids, word) in cases.items():
            with self.subTest(name):
                self.assertEqual(split.check_children(parent, kids), f"dangling {word}")

    def test_r4_the_refusal_text_is_dangling_and_the_claim_stays_whole(self):
        run = selected_run(self.root, ["The agent does not store prompts"])
        self.assertEqual(self.split(run, C_001=["The agent does not", "store prompts"])[0], 0)
        self.assertEqual(rows_of(run)[0]["split"], "not split: dangling not")
        self.assertNotIn("children", rows_of(run)[0])

    def test_r4_a_child_ending_on_a_word_in_its_middle_is_fine(self):
        self.assertIsNone(split.check_children("The agent does not store prompts and keeps logs",
                                               ["The agent does not store prompts", "keeps logs"]))
        self.assertIsNone(split.check_children("Sessions last up to eight hours", ["Sessions last up to eight hours",
                                                                                   "Sessions last"]))

    def test_r4_a_child_may_end_with_only_first_all_or_fully(self):
        cases = {
            "only": ("Exports are for admins only and run nightly", ["Exports are for admins only", "run nightly"]),
            "first": ("The team ranked first and shipped on time", ["The team ranked first", "shipped on time"]),
            "all": ("We tested them all and fixed the bugs", ["We tested them all", "fixed the bugs"]),
            "fully": ("Linux is supported fully and runs offline", ["Linux is supported fully", "runs offline"]),
        }
        for name, (parent, kids) in cases.items():
            with self.subTest(name):
                self.assertIsNone(split.check_children(parent, kids))

    def test_r4_a_child_may_end_with_a_comparison_word_but_not_than(self):
        cases = {
            "less": ("It runs faster and costs less", ["It runs faster", "costs less"]),
            "more": ("The new plan stores more and runs offline", ["The new plan stores more", "runs offline"]),
            "fewer": ("The fix crashes fewer and ships today", ["The fix crashes fewer", "ships today"]),
            "higher": ("Scores went higher and stayed there", ["Scores went higher", "stayed there"]),
            "lower": ("Prices went lower and stayed there", ["Prices went lower", "stayed there"]),
            "most": ("Rust helped most and Go helped too", ["Rust helped most", "Go helped too"]),
            "least": ("Python helped least and Go helped too", ["Python helped least", "Go helped too"]),
        }
        for name, (parent, kids) in cases.items():
            with self.subTest(name):
                self.assertIsNone(split.check_children(parent, kids))
        self.assertEqual(split.check_children("It uses more memory than Redis",
                                              ["It uses more memory than", "than Redis"]), "dangling than")

    def test_r4b_an_end_word_is_complete_only_when_the_claim_closes_the_phrase_after_it(self):
        # what follows the word in the claim decides: the end, punctuation or a joiner closes it; anything else does not
        refused = {
            "at most": ("A seat costs at most 40 credits", ["A seat costs at most", "40 credits"], "at most"),
            "the most": ("It is the most stable release", ["It is the most", "stable release"], "most"),
            "lower than": ("Errors are lower than 2 percent", ["Errors are lower", "than 2 percent"], None),
            "more nouns": ("We hired more engineers in June", ["We hired more", "engineers in June"], "more"),
            "less noun": ("It needs less disk and boots faster", ["It needs less", "disk and boots faster"], "less"),
            "all noun": ("The linter checks all modules in the tree", ["The linter checks all", "modules in the tree"],
                         "all"),
            "uses more memory": ("It uses more memory", ["It uses more", "memory"], "more"),
        }
        for name, (parent, kids, word) in refused.items():
            with self.subTest(name):
                got = split.check_children(parent, kids)
                self.assertIsNotNone(got)
                if word is not None:
                    self.assertEqual(got, f"dangling {word}")
        accepted = {
            "end of claim": ("The fix shipped and the image is smaller", ["The fix shipped", "the image is smaller"]),
            "costs less at the end": ("Version 4 ships in June and costs less", ["Version 4 ships in June", "costs less"]),
            "punctuation": ("It costs less, and it starts faster", ["It costs less", "it starts faster"]),
            "joiner": ("Day load is higher but night load is lower", ["Day load is higher", "night load is lower"]),
            "all at the end": ("We found the leaks and fixed them all", ["We found the leaks", "fixed them all"]),
        }
        for name, (parent, kids) in accepted.items():
            with self.subTest(name):
                self.assertIsNone(split.check_children(parent, kids))

    def test_r4b_the_place_is_found_by_the_span_not_by_the_word(self):
        # the same word twice: only the place of the child's own span counts
        self.assertIsNone(split.check_children("A uses less memory and B uses less",
                                               ["A uses less memory", "B uses less"]))
        self.assertEqual(split.check_children("It uses less memory than before and costs less",
                                              ["It uses less", "memory than before and costs less"]), "dangling less")

    def test_r4b_at_most_is_a_qualifier_beside_at_least(self):
        self.assertIn(("qualifiers", "at most"), coverage.required("Each run costs at most 25 credits"))

    def test_r4_more_than_split_apart_is_refused(self):
        refusal = split.check_children("It serves more than 5 users", ["It serves more", "than 5 users"])
        self.assertIsNotNone(refusal)
        self.assertTrue(refusal == "dangling than" or refusal.startswith("coverage") or "span" in refusal, refusal)
        self.assertEqual(split.check_children("It serves more than 5 users", ["It serves more than", "5 users"]),
                         "dangling more than")

    def test_r4_a_refused_word_from_each_class_says_dangling(self):
        cases = {
            "negation never": ("The agent will never store prompts", ["The agent will never", "store prompts"], "never"),
            "comparison than": ("It uses more memory than Redis", ["It uses more memory than", "than Redis"], "than"),
            "time bound within": ("Support replies within an hour", ["Support replies within", "within an hour"], "within"),
            "hedge expected": ("The release is expected in May", ["The release is expected", "expected in May"], "expected"),
            "fraction twice": ("It saves twice the time", ["It saves twice", "twice the time"], "twice"),
            "qualifier every": ("Backups run every night", ["Backups run every", "every night"], "every"),
            "qualifier since": ("The service is live since 2019", ["The service is live since", "since 2019"], "since"),
            "qualifier per": ("It costs 5 credits per call", ["It costs 5 credits per", "per call"], "per"),
        }
        for name, (parent, kids, word) in cases.items():
            with self.subTest(name):
                self.assertEqual(split.check_children(parent, kids), f"dangling {word}")

    def test_f7_may_is_the_month_after_a_preposition_or_before_a_day_or_year_else_the_hedge(self):
        self.assertIsNone(split.check_children("Version 2 ships in May with 11 languages",
                                               ["Version 2 ships in May", "with 11 languages"]))
        self.assertIsNone(split.check_children("May ship in March", ["It may ship.", "It may ship in March."],
                                               verbatim=False))
        self.assertEqual(split.check_children("The service may restart nightly", ["The service may", "restart nightly"]),
                         "dangling may")
        self.assertIn(("dates", "May"), coverage.required("It ships on May 5"))
        self.assertIn(("dates", "May"), coverage.required("It ships May 2027"))
        self.assertIn(("hedges", "may"), coverage.required("May ship in March"))
        self.assertNotIn(("dates", "May"), coverage.required("May ship in March"))
        self.assertNotIn(("hedges", "may"), coverage.required("It ships in May"))

    def test_f8_by_is_a_time_bound_only_before_a_date(self):
        self.assertIsNone(split.check_children("We cut cost by 10% and ship faster", ["We cut cost 10%.", "We ship faster."],
                                               verbatim=False))
        self.assertEqual(split.check_children("It ships by March and runs offline", ["It ships in March.", "It runs offline."],
                                              verbatim=False), "coverage by")
        self.assertNotIn(("time bounds", "by"), coverage.required("The record is signed by the witness"))
        for parent in ("Ships by the end of May", "Ships by 2027", "Ships by Friday", "Ships by 30 June"):
            with self.subTest(parent):
                self.assertIn(("time bounds", "by"), coverage.required(parent))

    def test_r5_an_ordinal_suffix_after_a_number_counts_as_that_number_held(self):
        parent = "Acme won the 1st prize and the 2nd prize"
        self.assertIn("1st", [w for _c, w in coverage.required(parent)])
        self.assertIsNone(split.check_children(parent, ["Acme won the 1st prize", "the 2nd prize"]))
        self.assertEqual(coverage.dropped(parent, ["Acme won the prize", "the 2nd prize"]), "1st")
        self.assertEqual(coverage.dropped("Acme ranks 1st today", ["Acme ranks 1", "today"]), "1st")
        self.assertIsNone(coverage.dropped("Acme ranks 1st today", ["Acme ranks 1st", "today"]))
        self.assertEqual(split.check_children("Acme ranks 3rd and 4th today", ["Acme ranks 3rd", "today"]), "coverage 4th")
        run = selected_run(self.root, [parent])
        self.assertEqual(self.split(run, C_001={"head": "Acme won", "children": ["Acme won the 1st prize", "the 2nd prize"]})[0], 0)
        self.assertEqual([r["id"] for r in rows_of(run)], ["C-001", "C-001.1", "C-001.2"])


class OrIsNeverDropped(Base):
    """#61: "or" makes a claim weaker than its parts, so a split may never drop it. The other joiners stay droppable."""

    def test_a_verbatim_split_that_drops_or_is_refused(self):
        self.assertEqual(split.check_children("Exports CSV or PDF", ["Exports CSV", "PDF"]), "coverage or")
        self.assertEqual(coverage.dropped("Exports CSV or PDF", ["Exports CSV", "PDF"], verbatim=True), "or")

    def test_a_reviser_split_that_drops_or_is_refused(self):
        self.assertEqual(split.check_children("Exports CSV or PDF", ["It exports CSV.", "It exports PDF."],
                                              verbatim=False), "coverage or")
        self.assertEqual(coverage.dropped("Exports CSV or PDF", ["It exports CSV.", "It exports PDF."]), "or")

    def test_a_split_that_keeps_or_inside_one_fact_passes(self):
        parent = "Exports CSV or PDF and runs on Linux"
        self.assertIsNone(split.check_children(parent, ["Exports CSV or PDF", "runs on Linux"]))
        self.assertIsNone(split.check_children(parent, ["It exports CSV or PDF.", "It runs on Linux."], verbatim=False))

    def test_or_is_counted_with_multiplicity(self):
        parent = "Runs on Linux or Windows and exports CSV or PDF"
        self.assertEqual(split.check_children(parent, ["Runs on Linux or Windows", "exports CSV", "PDF"]), "coverage or")
        self.assertEqual(split.check_children(parent, ["It runs on Linux or Windows.", "It exports CSV.", "It exports PDF."],
                                              verbatim=False), "coverage or")
        self.assertIsNone(split.check_children(parent, ["Runs on Linux or Windows", "exports CSV or PDF"]))

    def test_or_is_matched_as_a_whole_word_in_any_case(self):
        # "Or" at the start of a fact holds it; "for", "order" and "editor" never do
        self.assertIsNone(split.check_children("Exports CSV or PDF and runs on Linux",
                                               ["It exports CSV. Or PDF.", "It runs on Linux."], verbatim=False))
        self.assertEqual(split.check_children("Exports CSV or PDF", ["It exports CSV for orders.", "The editor exports PDF."],
                                              verbatim=False), "coverage or")

    def test_the_other_joiners_stay_droppable(self):
        for joiner in ("and", "but", "also", "while", "which", "that", "then"):
            with self.subTest(joiner):
                parent = f"the team builds houses {joiner} sells cars"
                self.assertIsNone(split.check_children(parent, ["the team builds houses", "sells cars"]))
                self.assertIsNone(split.check_children(parent, ["The team builds houses.", "The team sells cars."],
                                                       verbatim=False))
        self.assertNotIn("or", coverage.JOINERS)

    def test_a_verbatim_child_cut_at_or_is_refused(self):
        # review of #63: keeping the word is not enough; a child that ends where the claim goes on with "or", or starts
        # with "or", states one alternative alone (found by span, never by a word search)
        self.assertEqual(split.check_children("Exports CSV or PDF", ["Exports CSV", "or PDF"]), "cut at or")
        self.assertEqual(split.check_children("Exports CSV, or PDF", ["Exports CSV", "or PDF"]), "cut at or")
        self.assertEqual(split.check_children("It is free for admins only or for owners",
                                              ["It is free for admins only", "or for owners"]), "cut at or")
        self.assertIn("or", coverage.JOINERS + coverage.NEVER_DROPPED)
        self.assertNotIn("or", coverage._PHRASE_CLOSERS)

    def test_a_child_that_ends_on_or_or_starts_after_it_is_refused(self):
        # review 2 of #63: O18 ends ON the "or", O19 starts right after it; the neighbour rule runs on the verbatim path too
        self.assertEqual(split.check_children("Exports CSV or PDF", ["Exports CSV or", "PDF"]), "cut at or")
        self.assertEqual(split.check_children("Runs on Linux or Windows servers",
                                              ["Runs on Linux or Windows", "Windows servers"]), "cut at or")
        # both children hold an "or", but the first ends on it
        self.assertEqual(split.check_children("Exports CSV or PDF", ["Exports CSV or", "Exports CSV or PDF"]), "cut at or")
        self.assertEqual(split.check_children("Exports CSV or PDF and runs on Linux",
                                              ["It exports CSV or.", "It exports CSV or PDF and runs on Linux."],
                                              verbatim=False), "cut at or")
        # O20: an honest verbatim split stays accepted
        self.assertIsNone(split.check_children("Runs on Linux or Windows and logs every call",
                                               ["Runs on Linux or Windows", "logs every call"]))

    def test_a_reviser_fact_with_one_side_of_an_or_alone_is_refused(self):
        # every fact that holds the nearest content word before or after an "or" must hold an "or" too
        self.assertEqual(split.check_children("Exports CSV or PDF", ["It exports CSV.", "It exports PDF or CSV."],
                                              verbatim=False), "cut at or")
        self.assertIsNone(split.check_children("Exports CSV files to S3 or GCS",
                                               ["It exports CSV files.", "It exports them to S3 or GCS."], verbatim=False))
        self.assertIsNone(split.check_children("Exports CSV or PDF and runs on Linux",
                                               ["It exported CSV or PDF.", "It runs on Linux."], verbatim=False))

    def test_through_split_accept_the_claim_stays_whole(self):
        run = selected_run(self.root, ["Exports CSV or PDF"])
        self.assertEqual(self.split(run, C_001=["Exports CSV", "PDF"])[0], 0)
        self.assertEqual(rows_of(run)[0].get("split"), "not split: coverage or")


class Report(Base):
    """A1.4 and the Python half of "the Go and Python reports agree"."""
    PARENT_LINE = "ranking saw the parent claim, not its children"

    def merged(self):
        run = selected_run(self.root, [A11, "Acme is free"])
        self.assertEqual(self.split(run, C_001=A11_ANSWER)[0], 0)
        kids = ["C-001.1", "C-001.2", "C-001.3", "C-002"]
        ev = [{"ref": "sources/page.html#L1", "quote": "We build houses."}]
        (run / "prove.jsonl").write_text("".join(json.dumps({"id": k, "evidence": "artefact" if k != "C-001.2" else "none",
                                                            "uncovered": [], "refs": ev if k != "C-001.2" else [],
                                                            "note": "n"}) + "\n" for k in kids), encoding="utf-8")
        (run / "disprove.jsonl").write_text("".join(json.dumps({"id": k, "contradiction": "no", "refs": [], "note": "n"}) + "\n"
                                                    for k in kids), encoding="utf-8")
        return run, merge_run.report(run)

    def test_children_are_listed_under_their_parent_and_totals_count_parents(self):
        run, text = self.merged()
        self.assertIn("2 claims checked (4 parts and claims checked: a split claim counts as its parts, which are listed under it below)", text)
        self.assertNotIn("facts checked", text)
        self.assertNotIn("facts", text.lower())  # a statement a claim was split into is a "part"
        self.assertNotIn("| fact |", text)
        self.assertNotRegex(text.replace(merge_run.NOT_A_FACT, ""), r"(?i)\bfact\b")  # only the "Not a fact" heading keeps it
        self.assertIn("| id | claim or part | verdict |", text)
        self.assertIn("| total | 2 |", text)
        self.assertIn(self.PARENT_LINE, text.lower())
        lines = text.splitlines()
        at = [i for i, l in enumerate(lines) if l.startswith("| C-001 |") and "Version 2" in l and "NO EVIDENCE" in l]
        self.assertEqual(len(at), 1, text)
        self.assertEqual([l.split("|")[1].strip() for l in lines[at[0] + 1:at[0] + 4]], ["↳ C-001.1", "↳ C-001.2", "↳ C-001.3"])
        self.assertTrue(re.search(r"not every part is shown; the first not shown: C-001\.2", text))

    def test_the_register_and_verdicts_files_carry_the_parent(self):
        run, _text = self.merged()
        files, rows = merge_run.build_files(run, "acme-r1", "acme.example")
        verdict_rows = [json.loads(x) for x in files["verdicts.jsonl"].decode().splitlines()]
        self.assertEqual([r["id"] for r in verdict_rows], ["C-001", "C-001.1", "C-001.2", "C-001.3", "C-002"])
        self.assertEqual(verdict_rows[0]["to_judge"], False)
        self.assertEqual(verdict_rows[0]["children"], ["C-001.1", "C-001.2", "C-001.3"])
        reg = [json.loads(x) for x in files["register.jsonl"].decode().splitlines()]
        self.assertEqual([r["id"] for r in reg], [r["id"] for r in verdict_rows])
        self.assertEqual(len(rows), 5)

    def test_split_accept_prints_the_count_the_report_gives(self):
        """ claims-verification's run a-20261208T232011: split accept printed "facts": 16, the parts of the 5 split claims
        only, and the run was narrated as "16 checkable parts"; the report said "19 parts and claims checked" (16 parts and
        the 3 claims that stayed whole). "checked" is the report's number: every row that is graded. """
        run = selected_run(self.root, [A11, "Acme is free", "Exports CSV or PDF"])
        code, out, err = self.split(run, C_001=A11_ANSWER, C_003=["Exports CSV", "PDF"])
        self.assertEqual(code, 0, err)
        counts = json.loads(out)
        self.assertEqual(counts, {"claims": 3, "split": 1, "facts": 3, "not_split": 1, "checked": 5})
        graded = [r["id"] for r in rows_of(run) if "children" not in r]
        self.assertEqual(len(graded), counts["checked"])
        for name, row in (("prove.jsonl", {"evidence": "none", "uncovered": [], "refs": [], "note": "n"}),
                          ("disprove.jsonl", {"contradiction": "no", "refs": [], "note": "n"})):
            (run / name).write_text("".join(json.dumps({"id": k, **row}) + "\n" for k in graded), encoding="utf-8")
        self.assertIn(f"3 claims checked ({counts['checked']} parts and claims checked:", merge_run.report(run))
        skill = (TOOLKIT.parent / "skills" / "run" / "SKILL.md").read_text(encoding="utf-8")
        self.assertIn('Its line\'s "checked" is how many are graded', skill)  # step 4c narrates this key, not "facts"

    def test_the_go_report_says_the_same_sentence(self):
        cli = TOOLKIT.parent.parent.parent / "internal" / "cli"
        self.assertIn(merge_run.RANKING_SAW_PARENT, (cli / "auditselect.go").read_text(encoding="utf-8"))
        self.assertIn("claims checked (%d parts and claims checked: a split claim counts as its parts", (cli / "auditreport.go").read_text(encoding="utf-8"))

    def test_the_report_is_a_claims_check_and_certifies_nothing(self):
        _run, text = self.merged()
        self.assertTrue(text.startswith("# Claims check: "), text.splitlines()[0])
        low = text.lower()
        for word in ("claims audit", "certif", "notaris", "notariz", "second audit"):
            self.assertNotIn(word, low)


class HeadAndTail(Base):
    """A part is composed: the head (the claim's opening words) in front, the tail (its closing words) after, so no part
    reaches the prover or the witness without its subject. claims-verification's run a-20261209T151333 sent C-005.3
    "without an account" alone, and the witness could only answer NOT_SUPPORTED. The claims and the splitter's real answers
    below are from claims-verification's runs (named on each); then the same claims with a head or a tail."""
    C005 = "Public records can be read and searched on the Evidence site without an account."  # a-20261209T151333 C-005
    C005_REAL = ["Public records can be read", "searched on the Evidence site", "without an account"]
    C005_HEAD, C005_TAIL = "Public records can be", "without an account"
    C005_PARTS = ["Public records can be read without an account",
                  "Public records can be searched on the Evidence site without an account"]
    C006 = ("Download its bundle, run one Python file from the public verifier, and it re-checks the signature, the method "
            "and the seal, offline, printing PASS, FAIL or SKIP for each check.")  # a-20261209T151333 C-006
    C006_REAL = ["Download its bundle", "run one Python file from the public verifier",
                 "it re-checks the signature, the method and the seal", "offline, printing PASS, FAIL or SKIP for each check"]
    TOKENS = "Tokens can lose value, and on-chain transactions cannot be reversed."  # a-20261208T203221 C-006
    TOKENS_REAL = ["Tokens can lose value", "on-chain transactions cannot be reversed"]
    VAULT = "the vault contracts still run on Linea and Polygon"  # a-20261208T201139 C-002
    VAULT_REAL = ["the vault contracts still run on Linea", "and Polygon"]
    VAULT_HEAD = "the vault contracts still run on"
    TC = ("Chairside TC calculates the in-network write-off, what insurance pays, what the patient pays, payment options "
          "and discounts.")  # a-20261208T200233 C-022
    TC_REAL = ["Chairside TC calculates the in-network write-off", "what insurance pays", "what the patient pays",
               "payment options and discounts"]

    def test_the_real_answers_have_parts_without_the_subject_and_now_keep_the_claim_whole(self):
        for name, (claim, real) in {"C-005": (self.C005, self.C005_REAL), "C-006": (self.C006, self.C006_REAL),
                                    "vault": (self.VAULT, self.VAULT_REAL), "C-022": (self.TC, self.TC_REAL),
                                    "two subjects": (self.TOKENS, self.TOKENS_REAL)}.items():
            with self.subTest(name):
                self.assertIsNone(split.check_children(claim, real))  # every part a span, nothing dropped: accepted before
                self.assertEqual(split.check_split(claim, real), ("no head", None))

    def test_the_named_limit_a_claim_of_two_subjects_given_a_head_composes_nonsense(self):
        # its parts share no opening words, so it can only be answered whole (splitter.md says so). A splitter that gives a
        # head anyway gets a composed part made of the claim's words in the claim's order, which the word checks accept:
        # nothing here reads grammar. The holdout carries this.
        self.assertEqual(split.check_split(self.TOKENS, self.TOKENS_REAL, "Tokens"),
                         (None, ["Tokens can lose value", "Tokens on-chain transactions cannot be reversed"]))

    def test_c005_a_head_and_a_tail_compose_the_two_claims_the_author_meant(self):
        self.assertEqual(split.check_split(self.C005, ["read", "searched on the Evidence site"], self.C005_HEAD, self.C005_TAIL),
                         (None, self.C005_PARTS))
        # the commas and the "and" where the head or the tail is joined are taken off
        commas = "Public records can be read, and searched on the Evidence site, without an account."
        self.assertEqual(split.check_split(commas, ["read,", "and searched on the Evidence site,"], self.C005_HEAD,
                                           self.C005_TAIL), (None, self.C005_PARTS))

    def test_c005_the_old_three_parts_never_compose_can_be_without(self):
        # composing them would make a claim nobody made: the check, not compose, stops it
        self.assertEqual(split.compose(self.C005, "without an account", self.C005_HEAD), "Public records can be without an account")
        self.assertEqual(split.check_split(self.C005, self.C005_REAL, self.C005_HEAD), ("modifier part without", None))
        self.assertEqual(split.check_split(self.C005, self.C005_REAL), ("no head", None))
        # the modifier given as the tail, as splitter.md shows: accepted
        self.assertEqual(split.check_split(self.C005, ["Public records can be read", "searched on the Evidence site"],
                                           self.C005_HEAD, self.C005_TAIL), (None, self.C005_PARTS))

    def test_the_vault_claim_names_each_network_with_its_subject(self):
        want = (None, ["the vault contracts still run on Linea", "the vault contracts still run on Polygon"])
        self.assertEqual(split.check_split(self.VAULT, ["Linea", "and Polygon"], self.VAULT_HEAD), want)
        self.assertEqual(split.check_split(self.VAULT, self.VAULT_REAL, self.VAULT_HEAD), want)  # the real parts, with a head

    def test_c022_each_amount_with_what_calculates_it(self):
        self.assertEqual(split.check_split(self.TC, self.TC_REAL, "Chairside TC calculates"), (None, [
            "Chairside TC calculates the in-network write-off", "Chairside TC calculates what insurance pays",
            "Chairside TC calculates what the patient pays", "Chairside TC calculates payment options and discounts"]))

    def test_a_head_that_is_not_the_claims_opening_words_is_no_head(self):
        parts = ["read", "searched on the Evidence site"]
        for junk in ("can be", "records can be", "the Evidence site", "Public records could be"):
            with self.subTest(junk):
                self.assertEqual(split.check_split(self.C005, parts, junk, self.C005_TAIL), ("no head", None))

    def test_the_named_limit_a_prefix_head_that_cuts_the_verb_is_accepted(self):
        # the code checks words and places, not grammar: "Public records can" is the claim's opening words, so it is a
        # head, and the parts compose to "Public records can read ..." and "... can searched ...". Coverage holds ("be" is
        # in a part); nothing here can tell that the head stops inside the verb. splitter.md and the holdout carry this.
        self.assertEqual(split.check_split(self.C005, ["be read", "searched on the Evidence site"], "Public records can",
                                           self.C005_TAIL),
                         (None, ["Public records can be read without an account",
                                 "Public records can searched on the Evidence site without an account"]))

    def test_a_head_whose_last_words_start_the_part_keeps_the_claim_whole(self):
        # review of #145: "Indie runs on" + "and on macOS" composed "Indie runs on on macOS", a sentence nobody wrote;
        # the overlap is refused, never merged (a real repeated word would hide behind a merge)
        for claim in ("Indie runs on Linux and on macOS", "Indie runs on Linux and on Linux under WSL"):
            with self.subTest(claim):
                rest = claim.split(" and ", 1)[1]
                self.assertEqual(split.check_split(claim, ["Linux", "and " + rest], "Indie runs on"),
                                 ("head overlaps part on", None))
        self.assertEqual(split.check_split("Indie runs on Linux and on macOS", ["on Linux", "and on macOS"], "Indie runs"),
                         (None, ["Indie runs on Linux", "Indie runs on macOS"]))
        self.assertEqual(split.check_split("The tool runs on on-premise servers and on Linux",
                                           ["The tool runs on on-premise servers", "and on Linux"], "The tool runs on"),
                         ("head overlaps part on", None))  # case aside, the longest run: here one word

    def test_a_hyphenated_word_that_starts_with_the_heads_last_word_is_no_overlap(self):
        # review of #145 (a nit): the overlap compared CV.words, which cut "on-premise" into "on" and "premise", so this
        # good split stayed whole as "head overlaps part on"; tokens are what the claim writes between spaces
        claim = "The tool runs on on-premise servers and cloud machines"
        self.assertEqual(split.check_split(claim, ["on-premise servers", "cloud machines"], "The tool runs on"),
                         (None, ["The tool runs on on-premise servers", "The tool runs on cloud machines"]))
        self.assertEqual(split._overlap("The tool runs on", "on-premise servers"), "")
        # a part that really says the head's last word again is still refused ("The tool runs on on cloud machines")
        claim = "The tool runs on on-premise servers and on cloud machines"
        self.assertEqual(split.check_split(claim, ["on-premise servers", "and on cloud machines"], "The tool runs on"),
                         ("head overlaps part on", None))
        self.assertEqual(split._overlap("The tool runs On", "on, premise"), "on,")  # case and end punctuation aside

    def test_a_part_whose_last_words_start_the_tail_keeps_the_claim_whole(self):
        claim = "Records can be kept and shared with a link for 30 days"
        self.assertEqual(split.check_split(claim, ["kept", "shared with"], "Records can be", "with a link for 30 days"),
                         ("tail overlaps part with", None))
        self.assertEqual(split.check_split(claim, ["kept", "shared"], "Records can be", "with a link for 30 days"),
                         (None, ["Records can be kept with a link for 30 days", "Records can be shared with a link for 30 days"]))

    def test_a_tail_that_is_not_the_claims_closing_words_is_refused(self):
        self.assertEqual(split.check_split(self.C005, ["read", "searched on the Evidence site"], self.C005_HEAD, "on the Evidence site"),
                         ("tail not at the end", None))

    def test_a_part_inside_the_head_is_refused(self):
        self.assertEqual(split.check_split(self.C005, ["Public records", "read", "searched on the Evidence site"], self.C005_HEAD,
                                           self.C005_TAIL), ("part inside the head", None))

    def test_a_part_equal_to_another_or_to_the_whole_claim_keeps_it_whole(self):
        # both real: a-20261209T183245 C-005 and a-20261209T135609 C-005 ("parts" that are the whole claim)
        self.assertEqual(split.check_split("OneDroid Indie runs on Linux and macOS",
                                           ["OneDroid Indie runs on Linux", "OneDroid Indie runs on Linux and macOS"]),
                         ("duplicate part", None))
        self.assertEqual(split.check_split(self.C005, ["Public records can be read", "searched on the Evidence site", self.C005],
                                           self.C005_HEAD), ("duplicate part", None))
        self.assertEqual(split.check_split(self.VAULT, ["Linea", "Linea and Polygon", "and Polygon"], self.VAULT_HEAD),
                         ("duplicate part", None))

    def test_through_split_accept_the_rows_keep_claim_part_head_and_tail(self):
        run = selected_run(self.root, [self.C005, self.VAULT, self.C006])
        code, out, err = self.split(run, C_001={"head": self.C005_HEAD, "children": ["read", "searched on the Evidence site"],
                                                "tail": self.C005_TAIL},
                                    C_002={"head": self.VAULT_HEAD, "children": self.VAULT_REAL}, C_003=self.C006_REAL)
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out), {"claims": 3, "split": 2, "facts": 4, "not_split": 1, "checked": 5})
        rows = {r["id"]: r for r in rows_of(run)}
        self.assertEqual(rows["C-001.1"], {**{k: rows["C-001.1"][k] for k in ("kind", "checkability", "status", "sources")
                                               if k in rows["C-001.1"]},
                                           "id": "C-001.1", "claim": self.C005_PARTS[0], "part": "read",
                                           "head": self.C005_HEAD, "tail": self.C005_TAIL, "parent": "C-001"})
        self.assertEqual(rows["C-001.2"]["claim"], self.C005_PARTS[1])
        self.assertEqual((rows["C-002.2"]["claim"], rows["C-002.2"]["part"], "tail" in rows["C-002.2"]),
                         ("the vault contracts still run on Polygon", "and Polygon", False))
        self.assertEqual(rows["C-003"]["split"], "not split: no head")
        # the record composes again from part, head and tail
        for cid in ("C-001.1", "C-001.2", "C-002.1", "C-002.2"):
            r = rows[cid]
            self.assertEqual(split.compose(rows[r["parent"]]["claim"], r["part"], r.get("head", ""), r.get("tail", "")), r["claim"])
        # what the graders are given is the composed claim
        import grade_request
        given = [(cid, json.loads(line)["claim"]) for cid, line in grade_request.claims(run)]
        self.assertEqual(given[:2], [("C-001.1", self.C005_PARTS[0]), ("C-001.2", self.C005_PARTS[1])])
        self.assertEqual([cid for cid, _ in given], ["C-001.1", "C-001.2", "C-002.1", "C-002.2", "C-003"])

    def test_head_and_tail_must_be_texts(self):
        run = selected_run(self.root, [self.C005])
        run_cli(["split", "next", run, "--header-only"])
        for bad in ({"head": 1}, {"tail": ["x"]}, {"head": None}):
            with self.subTest(bad):
                TS.write_json(run / "split" / "answers.json", {"p001": {"splits": [{"id": "C-001", "children": [], **bad}]}})
                self.refused(["split", "accept", run, run / "split" / "answers.json"], "SPLIT_INVALID")

    def test_the_splitter_is_told_about_head_and_tail_with_c005_as_its_example(self):
        agent = (TOOLKIT.parent / "agents" / "splitter.md").read_text(encoding="utf-8")
        for text in ('"head"', '"tail"', self.C005, self.C005_HEAD, self.C005_TAIL):
            self.assertIn(text, agent)


class MixedCaseNames(unittest.TestCase):
    """#64: a name that starts lower-case and has a capital inside (macOS, iOS, eBay) was read from its first capital
    ("OS"), which the children never hold as a word, so every split of such a claim said "coverage OS"."""

    def names(self, text):
        return [w for _pos, cls, w, _how in coverage.items(text) if cls == "names"]

    def test_the_name_is_the_whole_word(self):
        self.assertEqual(self.names("Runs on macOS"), ["macOS"])
        self.assertEqual(self.names("Ships for iOS and iPadOS on eBay"), ["iOS", "iPadOS", "eBay"])

    def test_a_split_that_keeps_the_word_passes(self):
        parent = "Runs on macOS and exports CSV"
        self.assertIsNone(split.check_children(parent, ["Runs on macOS", "exports CSV"]))
        self.assertIsNone(split.check_children(parent, ["It runs on macOS.", "It exports CSV."], verbatim=False))
        self.assertIsNone(split.check_children("Ships for iOS and iPadOS", ["Ships for iOS", "iPadOS"]))

    def test_a_split_that_drops_the_word_is_still_refused(self):
        parent = "Runs on macOS and exports CSV"
        self.assertEqual(split.check_children(parent, ["It runs.", "It exports CSV."], verbatim=False), "coverage macOS")
        self.assertEqual(split.check_children(parent, ["Runs on", "exports CSV"]), "coverage macOS")

    def test_other_names_are_unchanged(self):
        self.assertEqual(self.names("It ships OneDroid on GitHub with SOC 2 for Acme"), ["OneDroid", "GitHub", "SOC", "Acme"])
        self.assertEqual(self.names("It covers non-English pages"), ["English"])
        self.assertEqual(self.names("Acme ships today"), [])  # a capital only at the start of the sentence


if __name__ == "__main__":
    unittest.main()
