# SPDX-License-Identifier: Apache-2.0
"""I2: "not a fact" rows, the owner of a not-shown claim, "Who this is not for", "Limits", and the render gate.

Lister, rank/select and merge_run, on made-up runs. No model, no network.
"""
import importlib.util
import io
import json
import os
import pathlib
import sys
import tempfile
import unittest
from contextlib import redirect_stderr

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
sys.path.insert(0, TOOLKIT)
sys.path.insert(0, HERE)
import pass_rows as P  # noqa: E402
import rank  # noqa: E402
import test_rank as TR  # noqa: E402
import test_session as TS  # noqa: E402
import test_to_judge as TJ  # noqa: E402


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


L = _load("locate_i2", "locate.py")
LI = _load("lister_i2", "lister.py")
M = _load("merge_run_i2", "merge_run.py")

PAGE = "# Home\nWe believe local-first is the future.\nWe never sell your data.\nNot for teams over 50 people.\nWe will ship a mobile app next year.\nIt is powerful.\n"
OPINION = "We believe local-first is the future."
GOAL = "Our goal is to be the default tool."
FORECAST = "We will ship a mobile app next year."
CONDUCT = "We never sell your data."
NOT_FOR = "Not for teams over 50 people."

REQUIRED = ("CONTRADICTED", "NO EVIDENCE PUBLISHED", "EVIDENCED", "Not a fact (opinion, goal, forecast)",
            "Who this is not for", "Limits")


def sources():
    return [("https://ex.com/a.md", L.Source("a.md", PAGE + GOAL + "\n"))]


def propose(*rows):
    return LI.assemble([], sources(), {"new": [{"text": t, "kind": k, "checkability": c} for t, k, c in rows]}, 0)


class ListerKeepsNotAFact(unittest.TestCase):
    def test_a21_opinion_goal_forecast_are_kept_with_checkability_n(self):
        out = propose((OPINION, "opinion", "N"), (GOAL, "goal", "N"), (FORECAST, "forecast", "N"))
        self.assertEqual(out["rejects"], [])
        self.assertEqual([(c["claim"], c["kind"], c["checkability"]) for c in out["claims"]],
                         [(OPINION, "opinion", "N"), (FORECAST, "forecast", "N"), (GOAL, "goal", "N")])

    def test_a_commitment_of_conduct_stays_a_checkable_claim(self):
        out = propose((CONDUCT, "conduct", "A"))
        self.assertEqual([(c["kind"], c["checkability"]) for c in out["claims"]], [("conduct", "A")])

    def test_a_not_a_fact_kind_must_be_class_n_and_class_n_must_be_a_not_a_fact_kind(self):
        for kind, chk in (("opinion", "A"), ("goal", "B"), ("forecast", "C"), ("conduct", "N"), ("capability", "N")):
            out = propose((OPINION, kind, chk))
            self.assertEqual(out["claims"], [], (kind, chk))
            self.assertEqual(out["rejects"][0]["reason"], "bad-checkability", (kind, chk))

    def test_not_for_is_a_kind_of_class_a(self):
        out = propose((NOT_FOR, "not-for", "A"))
        self.assertEqual([(c["kind"], c["checkability"]) for c in out["claims"]], [("not-for", "A")])
        self.assertEqual(propose((NOT_FOR, "not-for", "B"))["rejects"][0]["reason"], "bad-checkability")


def claim_row(cid, text, kind="status", chk="A", url="https://acme.example/", locator="sources/page.html L1"):
    return {"id": cid, "claim": text, "kind": kind, "checkability": chk, "status": "new",
            "sources": [{"url": url, "locator": locator}]}


def example_row(cid, text, kind="status", chk="A"):
    """A claim of TJ's tiny run, whose one saved page is sources/a.md."""
    return claim_row(cid, text, kind, chk, "https://example.com/", "sources/a.md L1")


def write_claims(run, rows):
    (run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")


class NotAFactIsDroppedOnceBeforeRanking(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.run = TR.listed_run(pathlib.Path(self.tmp.name), 3)
        rows = [json.loads(l) for l in (self.run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
        rows.append(claim_row("C-004", OPINION, "opinion", "N"))
        write_claims(self.run, rows)

    def test_a21_the_ranker_never_sees_it_and_select_leaves_it_out_of_claims_jsonl(self):
        code, out, err = TS.run_cli(["rank", "next", self.run])
        self.assertEqual(code, 0, err)
        self.assertNotIn(OPINION, out)
        self.assertEqual(TS.read_json(self.run / "rank" / "plan.json")["shards"][0]["ids"], ["C-001", "C-002", "C-003"])
        items = [{"id": f"C-00{n}", "importance": "high", "why": "Matters."} for n in (1, 2, 3)]
        TS.write_json(self.run / "rank" / "answers.json", {"r001": {"ranking": items}})
        self.assertEqual(TS.run_cli(["rank", "accept", self.run, self.run / "rank" / "answers.json"])[0], 0)
        code, out, err = TS.run_cli(["select", self.run, "--max", "25", "--importance", "low"])
        self.assertEqual(code, 0, err)
        selection = json.loads(out)
        self.assertEqual((selection["listed"], selection["selected"]), (3, ["C-001", "C-002", "C-003"]))
        self.assertEqual(TR.ids_of(self.run), ["C-001", "C-002", "C-003"])  # what the graders and the witness read
        whole = (self.run / "claims-all.jsonl").read_text(encoding="utf-8")
        self.assertIn(OPINION, whole)  # kept, so the reports can list it

    def test_a_list_of_nothing_but_not_a_fact_has_nothing_to_rank(self):
        write_claims(self.run, [claim_row("C-001", OPINION, "opinion", "N")])
        code, out, err = TS.run_cli(["rank", "next", self.run])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("NO_CLAIMS: "), err)


class PassRowOwner(unittest.TestCase):
    CLAIM = "Acme is certified by Acme Labs."

    def errors(self, **fields):
        row = {"id": "C-001", "evidence": "none", "refs": [], "note": "Nothing is published.", "uncovered": []}
        row.update(fields)
        line = json.dumps({"id": "C-001", "claim": self.CLAIM})
        return P.errors("prove", {"rows": [row]}, ["C-001"], claims=[("C-001", line)])

    def test_a_row_that_finds_no_evidence_may_name_an_owner(self):
        self.assertEqual(self.errors(owner="Acme Labs"), [])
        self.assertEqual(self.errors(evidence="restated", owner="Acme Labs",
                                     refs=[{"ref": "sources/page.html#L1", "quote": "x"}]), [])

    def test_owner_is_optional(self):
        self.assertEqual(self.errors(), [])

    def test_owner_must_be_a_short_one_line_name(self):
        for bad in ("", "   ", 5, None, "x" * 81, "two\nlines", "!!!"):
            found = self.errors(owner=bad)
            self.assertTrue(any("owner" in e for e in found), (bad, found))

    def test_an_evidenced_row_has_no_owner(self):
        found = self.errors(evidence="artefact", owner="Acme Labs", refs=[{"ref": "sources/page.html#L1", "quote": "x"}])
        self.assertTrue(any("owner: only a row that finds no evidence" in e for e in found), found)

    def test_a_disprove_row_has_no_owner(self):
        row = {"id": "C-001", "contradiction": "no", "refs": [], "note": "Nothing.", "owner": "Acme Labs"}
        line = json.dumps({"id": "C-001", "claim": self.CLAIM})
        found = P.errors("disprove", {"rows": [row]}, ["C-001"], claims=[("C-001", line)])
        self.assertIn("C-001: owner: not a field of a disprove row", found)


def make_run(root, extra_claims=(), prove_extra=None, all_rows=None):
    """TJ's tiny run (three contradicted/evidenced rows), plus C-004 and C-005 with no evidence published."""
    d = TJ._tiny_run(pathlib.Path(root) / "run")
    claims = [json.loads(l) for l in (d / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
    prove = [json.loads(l) for l in (d / "prove.jsonl").read_text(encoding="utf-8").splitlines()]
    disprove = [json.loads(l) for l in (d / "disprove.jsonl").read_text(encoding="utf-8").splitlines()]
    for cid, text in (("C-004", "Acme is certified by Acme Labs."), ("C-005", "Support answers in one day.")):
        claims.append(example_row(cid, text, "status", "A"))
        prove.append({"id": cid, "evidence": "none", "refs": [], "note": "Nothing published.", "uncovered": [],
                      **((prove_extra or {}).get(cid) or {})})
        disprove.append({"id": cid, "contradiction": "no", "refs": [], "note": "Nothing against it."})
    for name, rows in (("claims.jsonl", claims), ("prove.jsonl", prove), ("disprove.jsonl", disprove)):
        (d / name).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
    if all_rows is not None:
        (d / "claims-all.jsonl").write_text("".join(json.dumps(r) + "\n" for r in claims + all_rows), encoding="utf-8")
    return d


def section(text, heading):
    """The lines of the '## heading...' section, up to the next '## '."""
    lines, out, on = text.splitlines(), [], False
    for line in lines:
        if line.startswith("## "):
            on = line == "## " + heading or line.startswith("## " + heading + " (")
            continue
        if on:
            out.append(line)
    return out


class Report(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def report(self, **kw):
        return M.report(make_run(self.root, **kw))

    def test_a21_not_a_fact_rows_are_listed_with_the_reason_and_are_not_verdict_rows(self):
        extra = [example_row("C-006", OPINION, "opinion", "N"), example_row("C-007", FORECAST, "forecast", "N")]
        text = self.report(all_rows=extra)
        got = "\n".join(section(text, "Not a fact (opinion, goal, forecast)"))
        self.assertIn("C-006", got)
        self.assertIn(OPINION, got)
        self.assertIn("opinion", got)
        self.assertIn("forecast", got)
        self.assertNotIn(OPINION, text.replace(got, ""))  # nowhere else in the report
        self.assertNotIn("C-006", (self.root / "run" / "claims.jsonl").read_text(encoding="utf-8"))

    def test_no_not_a_fact_row_says_so(self):
        got = "\n".join(section(self.report(), "Not a fact (opinion, goal, forecast)"))
        self.assertIn("none", got.lower())

    def test_a23_owner_column_names_the_third_party_and_defaults_to_the_publisher(self):
        text = self.report(prove_extra={"C-004": {"owner": "Acme Labs"}})
        table = section(text, "NO EVIDENCE PUBLISHED")
        header = [l for l in table if l.startswith("| id |")][0]
        self.assertIn("owner", header)
        c4 = [l for l in table if l.startswith("| C-004 |")][0]
        c5 = [l for l in table if l.startswith("| C-005 |")][0]
        self.assertIn("| Acme Labs |", c4)
        self.assertNotIn("the publisher", c4)
        self.assertIn("| the publisher |", c5)
        self.assertEqual(M.DEFAULT_OWNER, "the publisher")

    def test_a24_no_not_for_statement_says_not_stated_by_the_publisher(self):
        got = "\n".join(section(self.report(), "Who this is not for"))
        self.assertIn("not stated by the publisher", got)

    def test_a_not_for_statement_is_listed_in_its_section(self):
        text = self.report(all_rows=[example_row("C-008", NOT_FOR, "not-for", "A")])
        got = "\n".join(section(text, "Who this is not for"))
        self.assertIn(NOT_FOR, got)
        self.assertNotIn("not stated by the publisher", got)

    def test_limits_is_the_last_section_and_says_what_was_not_read_and_what_a_yes_means(self):
        text = self.report()
        headings = [l for l in text.splitlines() if l.startswith("## ")]
        self.assertEqual(headings[-1], "## Limits")
        got = " ".join(section(text, "Limits")).lower()
        for want in ("sign-in", "other languages", "outside the source list", "the evidence shows the claim, not that",
                     "claude-opus-5-5"):
            self.assertIn(want, got)

    def test_every_required_heading_is_there(self):
        text = self.report()
        for h in REQUIRED:
            self.assertEqual(M.missing_headings(text), [])
            self.assertTrue(any(l == "## " + h or l.startswith("## " + h + " (") for l in text.splitlines()), h)

    def test_removing_any_required_section_fails_the_render_and_writes_nothing(self):
        run = make_run(self.root)
        for h in REQUIRED:
            def drop(lines, h=h):
                out, skip = [], False
                for line in lines:
                    if line.startswith("## "):
                        skip = line == "## " + h or line.startswith("## " + h + " (")
                    if not skip:
                        out.append(line)
                return out
            out_dir = self.root / ("out-" + h.split()[0])
            out_dir.mkdir(exist_ok=True)
            M.RENDER_HOOK = drop
            try:
                with self.assertRaises(M.ReportGateError) as ctx:
                    M.report(run)
                self.assertIn(h, str(ctx.exception))
                err = io.StringIO()
                with redirect_stderr(err):
                    code = M.main([str(run), "--run-id", "r", "--domain", "example.com", "--out", str(out_dir)])
                self.assertNotEqual(code, 0, h)
                self.assertIn(h, err.getvalue())
                self.assertEqual(list(out_dir.iterdir()), [], h)
            finally:
                M.RENDER_HOOK = None


if __name__ == "__main__":
    unittest.main()
