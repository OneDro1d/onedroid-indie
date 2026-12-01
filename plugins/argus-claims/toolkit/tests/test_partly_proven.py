# SPDX-License-Identifier: Apache-2.0
"""Tests for partly proven claims: the prove row's `uncovered` clauses.

A prove row lists in `uncovered` the clauses of the claim that no reference backs, each copied word for word from the
claim; [] means every clause is backed. grade accept refuses a row whose list can't be read against the claim. A row
with clauses left uncovered keeps the verdict word EVIDENCED, but is "partial": it isn't sent to the witness's judge
unless a ruling says so, the report counts it apart, the register names its clauses, and the to-do list asks for them.
All data here is made up.
"""
import hashlib
import importlib.util
import json
import os
import pathlib
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
sys.path.insert(0, TOOLKIT)


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


P = _load("pass_rows", "pass_rows.py")
V = _load("verdict", "verdict.py")
M = _load("merge_run", "merge_run.py")
R = _load("register", "register.py")
T = _load("todo", "todo.py")
import session as S  # noqa: E402

CLAIM = "No token, no private module and no database are needed. The notary is available."
MARKDOWN = "Uses **no token** at all"
SRC = {"ref": "sources/a.md#L3", "quote": "We build houses."}


def pairs(text):
    return [("C-001", json.dumps({"id": "C-001", "claim": text}))]


def answer(uncovered=None, evidence="artefact", note="The config file.", missing=False):
    row = {"id": "C-001", "evidence": evidence, "refs": [] if evidence == "none" else [dict(SRC)], "note": note}
    if not missing:
        row["uncovered"] = [] if uncovered is None else uncovered
    return {"rows": [row]}


def errors(ans, text=CLAIM):
    return P.errors("prove", ans, ["C-001"], pairs(text))


class Accept(unittest.TestCase):
    def test_two_clauses(self):
        self.assertEqual(errors(answer(["No token", "no database"])), [])

    def test_empty_list(self):
        self.assertEqual(errors(answer([])), [])

    def test_partial_in_the_note_with_a_filled_list(self):
        self.assertEqual(errors(answer(["no database"], note="PARTIAL: nothing shows no database is needed.")), [])

    def test_lower_case_partially_with_an_empty_list(self):
        self.assertEqual(errors(answer([], note="The page partially lists a partial list of modules.")), [])

    def test_whitespace_is_folded(self):
        self.assertEqual(errors(answer(["No   token,\nno private module"])), [])

    def test_markdown_clause_copied_with_its_marks(self):
        self.assertEqual(errors(answer(["**no token**"]), MARKDOWN), [])

    def test_fields_of_a_prove_row(self):
        self.assertEqual(P.FIELDS["prove"], ("id", "evidence", "refs", "note", "uncovered"))


class Refuse(unittest.TestCase):
    def refused(self, ans, text=CLAIM):
        found = errors(ans, text)
        self.assertTrue(found, ans)
        self.assertTrue(any("uncovered" in line for line in found), found)
        return found

    def test_missing(self):
        found = self.refused(answer(missing=True))
        self.assertIn("C-001: uncovered: missing", found)

    def test_not_a_list(self):
        self.refused(answer("No token"))

    def test_not_strings(self):
        self.refused(answer([1]))

    def test_empty_clause(self):
        self.refused(answer([""]))

    def test_blank_clause(self):
        self.refused(answer(["   "]))

    def test_punctuation_clause(self):
        self.refused(answer(["."]))

    def test_a_inside_words(self):
        self.refused(answer(["a"]))

    def test_not_inside_notary(self):
        self.refused(answer(["not"]))

    def test_overlap(self):
        self.refused(answer(["no private module", "private module"]))

    def test_duplicate(self):
        self.refused(answer(["No token", "No token"]))

    def test_whole_claim(self):
        self.refused(answer(["No token, no private module and no database are needed.", "The notary is available."]))

    def test_restated_with_clauses(self):
        self.refused(answer(["No token"], evidence="restated"))

    def test_none_with_clauses(self):
        self.refused(answer(["No token"], evidence="none"))

    def test_partial_in_the_note_with_an_empty_list(self):
        self.refused(answer([], note="PARTIAL: the database clause is not backed."))

    def test_markdown_clause_without_its_marks(self):
        found = self.refused(answer(["no token"]), MARKDOWN)
        joined = "\n".join(found)
        self.assertIn("copied exactly from the claim", joined)
        self.assertIn("Markdown", joined)
        self.assertIn("**", joined)

    def test_a_refusal_never_echoes_the_clause(self):
        found = self.refused(answer(["zebra crossing"]))
        self.assertNotIn("zebra", "\n".join(found))

    def test_a_disprove_row_never_carries_uncovered(self):
        row = {"id": "C-001", "contradiction": "no", "refs": [dict(SRC)], "note": "Looked at the pages.",
               "uncovered": []}
        found = P.errors("disprove", {"rows": [row]}, ["C-001"], pairs(CLAIM))
        self.assertIn("C-001: uncovered: not a field of a disprove row", found)

    def test_prove_needs_the_claims(self):
        with self.assertRaises(ValueError):
            P.errors("prove", answer([]), ["C-001"])

    def test_holdout_row_with_uncovered(self):
        report = {"rows": [{"id": "C-001", "prove": ["artefact"], "uncovered": []}]}
        with self.assertRaises(S.Refusal):
            S._holdout_rows(report, ["C-001"], ["C-001"])


def prove(uncovered=None, evidence="artefact"):
    row = {"evidence": evidence, "refs": ["sources/a.md#L1"], "note": "p"}
    if uncovered is not None:
        row["uncovered"] = uncovered
    return row


def disprove(contradiction, confidence=None):
    row = {"contradiction": contradiction, "refs": ["sources/a.md#L1"], "note": "d"}
    if confidence:
        row["confidence"] = confidence
    return row


class Verdict(unittest.TestCase):
    def check(self, r, verdict, low, partial, to_judge):
        self.assertEqual((r["verdict"], r["low_confidence"], r["partial"], r["to_judge"]),
                         (verdict, low, partial, to_judge))

    def test_partial_unruled(self):
        self.check(V.verdict_row("C-001", prove(["No token"]), disprove("no")), "EVIDENCED", False, True, False)

    def test_partial_ruled_evidenced(self):
        r = V.verdict_row("C-001", prove(["No token"]), disprove("no"), ruling={"verdict": "EVIDENCED"})
        self.check(r, "EVIDENCED", False, False, True)

    def test_partial_low_contradiction(self):
        r = V.verdict_row("C-001", prove(["No token"]), disprove("yes", "low"))
        self.check(r, "CONTRADICTED", True, False, False)

    def test_partial_low_contradiction_ruled_evidenced(self):
        r = V.verdict_row("C-001", prove(["No token"]), disprove("yes", "low"), ruling={"verdict": "EVIDENCED"})
        self.assertEqual((r["verdict"], r["partial"], r["to_judge"]), ("EVIDENCED", False, True))

    def test_partial_high_contradiction(self):
        r = V.verdict_row("C-001", prove(["No token"]), disprove("yes", "high"))
        self.check(r, "CONTRADICTED", False, False, True)

    def test_partial_ruled_no_evidence(self):
        r = V.verdict_row("C-001", prove(["No token"]), disprove("no"), ruling={"verdict": "NO EVIDENCE PUBLISHED"})
        self.assertFalse(r["to_judge"])

    def test_old_row_without_uncovered(self):
        r = V.verdict_row("C-001", prove(None), disprove("no"))
        self.check(r, "EVIDENCED", False, False, True)

    def test_counts_partial_apart(self):
        rows = [V.verdict_row("C-001", prove(["No token"]), disprove("no")),
                V.verdict_row("C-002", prove([]), disprove("no"))]
        c = V.counts(rows)
        self.assertEqual((c["EVIDENCED"], c["partial"], c["total"]), (2, 1, 2))


def _run(d):
    """A made-up run: C-001 evidenced in full, C-002 evidenced in part, C-003 in part but ruled EVIDENCED."""
    d = pathlib.Path(d)
    (d / "sources").mkdir(parents=True)
    page = b"Example page.\n"
    (d / "sources" / "a.md").write_bytes(page)
    sha = hashlib.sha256(page).hexdigest()
    (d / "sources.sha256").write_text(f"{sha}  sources/a.md\n", encoding="utf-8")
    (d / "claims.md").write_text("| Source URL | Local file | HTTP | Bytes | sha256 |\n|---|---|---|---|---|\n"
                                 f"| https://example.com/ | sources/a.md | 200 | {len(page)} | {sha} |\n", encoding="utf-8")
    (d / "run.json").write_text(json.dumps({"publisher": "Example", "fetched_at": "2026-01-01T00:00:00Z",
                                            "domain": "example.com", "hosts": ["example.com"]}), encoding="utf-8")
    ids = ("C-001", "C-002", "C-003")
    claims = [{"id": c, "claim": CLAIM, "kind": "status", "checkability": "A",
               "sources": [{"url": "https://example.com/", "locator": "sources/a.md L1"}]} for c in ids]
    proves = [dict(prove([]), id="C-001"), dict(prove(["No token", "no database"]), id="C-002"),
              dict(prove(["No token"]), id="C-003")]
    disproves = [dict(disprove("no"), id=c) for c in ids]
    for name, rows in (("claims.jsonl", claims), ("prove.jsonl", proves), ("disprove.jsonl", disproves)):
        (d / name).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
    (d / "judge.json").write_text(json.dumps({"C-003": {"verdict": "EVIDENCED", "note": "read by hand"}}),
                                  encoding="utf-8")
    return d


class Merge(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.run_dir = _run(pathlib.Path(self.tmp.name) / "run")
        self.out = pathlib.Path(self.tmp.name) / "out"
        self.out.mkdir()
        M.merge_run(self.run_dir, self.out, "r-test", "example.com")

    def lines(self, name):
        return [json.loads(l) for l in (self.out / name).read_text(encoding="utf-8").splitlines() if l.strip()]

    def test_verdicts_carry_partial(self):
        found = {r["id"]: r["partial"] for r in self.lines("verdicts.jsonl")}
        self.assertEqual(found, {"C-001": False, "C-002": True, "C-003": False})
        for v in found.values():
            self.assertIs(type(v), bool)

    def test_register_names_clauses_only_on_the_partial_row(self):
        register = {r["id"]: r for r in self.lines("register.jsonl")}
        self.assertEqual(register["C-002"]["uncovered"], ["No token", "no database"])
        self.assertNotIn("uncovered", register["C-001"])
        self.assertNotIn("uncovered", register["C-003"])
        self.assertEqual({r["verdict"] for r in register.values()}, {"evidenced"})

    def test_register_validates_uncovered(self):
        good = next(r for r in self.lines("register.jsonl") if r["id"] == "C-002")
        R.validate_row(good)
        for bad in ([], [""], "No token", [1]):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                R.validate_row(dict(good, uncovered=bad))
        with self.assertRaises(ValueError):
            R.validate_row(dict(good, verdict="contradicted"))
        with self.assertRaises(ValueError):
            R.validate_row(dict(good, ruled=True))

    def test_register_schema_lists_uncovered(self):
        schema = json.loads((pathlib.Path(TOOLKIT).parent / "schemas" / "register-1.schema.json").read_text("utf-8"))
        self.assertIn("uncovered", schema["properties"])
        self.assertNotIn("uncovered", schema["required"])
        self.assertIn("uncovered", R.OPTIONAL)

    def test_report_counts_in_full_and_in_part(self):
        text = (self.out / "report.md").read_text(encoding="utf-8")
        self.assertIn("| EVIDENCED in full | 2 |", text)
        self.assertIn("| EVIDENCED in part | 1 |", text)
        self.assertIn("| Class | EVIDENCED in full | EVIDENCED in part |", text)
        self.assertIn("| A | 2 | 1 |", text)
        row = next(l for l in text.splitlines() if l.startswith("| C-002 |"))
        self.assertIn("no evidence for: No token; no database", row)
        for cid in ("C-001", "C-003"):
            line = next(l for l in text.splitlines() if l.startswith(f"| {cid} |"))
            self.assertNotIn("no evidence for", line)

    def test_todo_asks_for_the_clauses(self):
        items = json.loads((self.out / "todo.json").read_text(encoding="utf-8"))
        by_id = {i["id"]: i for i in items}
        self.assertEqual(set(by_id), {"C-002"})
        self.assertIn("show evidence for No token; no database, or cut it", by_id["C-002"]["action"])
        self.assertIn(by_id["C-002"]["category"], T.CATEGORIES)


class Prompts(unittest.TestCase):
    ROOT = pathlib.Path(TOOLKIT).parent

    def read(self, rel):
        return (self.ROOT / rel).read_text(encoding="utf-8")

    def test_prove_prompts_ask_for_uncovered_not_partial(self):
        for rel in ("prompts/prove.md", "toolkit/prompts/prove.md", "agents/prover.md"):
            with self.subTest(rel=rel):
                text = self.read(rel)
                self.assertNotIn("PARTIAL", text)
                answer_part = text[text.index("ANSWER:" if "ANSWER:" in text else "OUTPUT:"):]
                self.assertIn('"uncovered"', answer_part)

    def test_holdout_gives_only_the_grade(self):
        text = self.read("agents/holdout.md")
        self.assertNotIn("PARTIAL", text)
        self.assertNotIn("uncovered", text)


if __name__ == "__main__":
    unittest.main()
