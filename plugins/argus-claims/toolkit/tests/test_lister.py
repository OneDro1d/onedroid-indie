# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/lister.py: turning the model's proposals into claims.jsonl.

The model only proposes; this code decides.
"""
import importlib.util
import os
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
MARKER_RULE = {"kind": "markers", "files": "*", "start": "claims-register:start", "end": "claims-register:end"}


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


L = _load("locate", "locate.py")
LI = _load("lister", "lister.py")


PAGE_A = "# Home\nWe test every build.\nRuns are sealed before they start.\nOur runner is MIT licensed.\n"
PAGE_B = "# Pricing\nThe free tier has 100 runs.\nRuns are sealed before they start.\n"


def sources():
    return [("https://ex.com/a.md", L.Source("a.md", PAGE_A)), ("https://ex.com/b.md", L.Source("b.md", PAGE_B))]


PREVIOUS = [
    {"id": "C-001", "claim": "We test every build.", "sources": [], "kind": "process", "checkability": "B", "status": "new"},
    {"id": "C-003", "claim": "Our runner is Apache licensed.", "sources": [], "kind": "licence", "checkability": "A", "status": "new"},
    {"id": "C-007", "claim": "The free tier has 50 runs.", "sources": [], "kind": "number", "checkability": "A", "status": "new"},
]


class Assemble(unittest.TestCase):
    def test_kept_reworded_new_absent(self):
        out = LI.assemble(PREVIOUS, sources(), {
            "reworded": [{"prev_id": "C-003", "text": "Our runner is MIT licensed."}],
            "new": [{"text": "Runs are sealed before they start.", "kind": "process", "checkability": "A"}],
        }, id_high_water=9)
        by_id = {c["id"]: c for c in out["claims"]}
        self.assertEqual(by_id["C-001"]["status"], "kept")
        self.assertEqual((by_id["C-003"]["status"], by_id["C-003"]["claim"], by_id["C-003"]["kind"]),
                         ("reworded", "Our runner is MIT licensed.", "licence"))
        self.assertEqual(by_id["C-010"]["status"], "new")
        self.assertEqual(len(by_id["C-010"]["sources"]), 2)          # one claim, every place it occurs
        self.assertEqual(out["absent"], ["C-007"])
        self.assertEqual(out["id_high_water"], 10)
        self.assertEqual([c["id"] for c in out["claims"]], ["C-001", "C-003", "C-010"])

    def test_new_ids_start_above_the_high_water_not_above_the_previous_max(self):
        out = LI.assemble(PREVIOUS, sources(), {"new": [
            {"text": "Runs are sealed before they start.", "kind": "process", "checkability": "A"}]}, id_high_water=40)
        self.assertIn("C-041", {c["id"] for c in out["claims"]})
        with self.assertRaises(ValueError):
            LI.assemble(PREVIOUS, sources(), {}, id_high_water=5)    # below an id in the previous run: never reuse

    def test_new_ids_in_source_order_then_line(self):
        out = LI.assemble([], sources(), {"new": [
            {"text": "The free tier has 100 runs.", "kind": "number", "checkability": "A"},
            {"text": "Our runner is MIT licensed.", "kind": "licence", "checkability": "A"},
            {"text": "We test every build.", "kind": "process", "checkability": "B"},
        ]}, id_high_water=0)
        self.assertEqual([c["claim"] for c in out["claims"]],
                         ["We test every build.", "Our runner is MIT licensed.", "The free tier has 100 runs."])

    def test_paraphrase_is_rejected_not_listed(self):
        out = LI.assemble([], sources(), {"new": [
            {"text": "Every build is tested by us.", "kind": "process", "checkability": "B"}]}, id_high_water=0)
        self.assertEqual(out["claims"], [])
        self.assertEqual(out["rejects"], [{"proposed_text": "Every build is tested by us.", "reason": "not-verbatim"}])

    def test_new_text_equal_to_a_carried_claim_is_a_duplicate(self):
        out = LI.assemble(PREVIOUS, sources(), {"new": [
            {"text": "We  test every\nbuild.", "kind": "process", "checkability": "B"}]}, id_high_water=9)
        self.assertEqual([r["reason"] for r in out["rejects"]], ["duplicate"])

    def test_two_new_proposals_with_the_same_text_are_one_claim(self):
        out = LI.assemble([], sources(), {"new": [
            {"text": "Runs are sealed before they start.", "kind": "process", "checkability": "A"},
            {"text": "Runs are sealed  before they start.", "kind": "process", "checkability": "A"}]}, id_high_water=0)
        self.assertEqual(len(out["claims"]), 1)

    def test_reworded_must_name_a_missing_previous_claim(self):
        out = LI.assemble(PREVIOUS, sources(), {"reworded": [
            {"prev_id": "C-001", "text": "Runs are sealed before they start."},     # C-001 is still kept
            {"prev_id": "C-999", "text": "Runs are sealed before they start."}]}, id_high_water=9)
        self.assertEqual([r["reason"] for r in out["rejects"]], ["not-a-candidate", "not-a-candidate"])

    def test_two_rewordings_of_one_id_keep_the_closer_one(self):
        out = LI.assemble(PREVIOUS, sources(), {"reworded": [
            {"prev_id": "C-007", "text": "Runs are sealed before they start."},
            {"prev_id": "C-007", "text": "The free tier has 100 runs."}]}, id_high_water=9)
        by_id = {c["id"]: c for c in out["claims"]}
        self.assertEqual(by_id["C-007"]["claim"], "The free tier has 100 runs.")
        self.assertEqual(by_id["C-010"]["claim"], "Runs are sealed before they start.")   # the other becomes new
        self.assertEqual(by_id["C-010"]["status"], "new")

    def test_proposal_inside_an_excluded_block_is_rejected(self):
        text = "Line one.\n<!-- claims-register:start -->\nWe never sell data.\n<!-- claims-register:end -->\n"
        srcs = [("https://ex.com/i.md", L.Source("i.md", text, rules=[MARKER_RULE]))]
        out = LI.assemble([], srcs, {"new": [{"text": "We never sell data.", "kind": "conduct", "checkability": "B"}]},
                          id_high_water=0)
        self.assertEqual(out["rejects"][0]["reason"], "in-excluded-block")

    def test_a_paraphrase_of_an_excluded_line_is_only_not_verbatim(self):
        text = "Line one.\n<!-- claims-register:start -->\nWe never sell data.\n<!-- claims-register:end -->\n"
        srcs = [("https://ex.com/i.md", L.Source("i.md", text, rules=[MARKER_RULE]))]
        out = LI.assemble([], srcs, {"new": [{"text": "We do not sell data.", "kind": "conduct", "checkability": "B"}]},
                          id_high_water=0)
        self.assertEqual(out["rejects"][0]["reason"], "not-verbatim")

    def test_a_rewording_from_an_excluded_block_is_named_too(self):
        text = "Line one.\n<!-- claims-register:start -->\nWe never sell data.\n<!-- claims-register:end -->\n"
        srcs = [("https://ex.com/i.md", L.Source("i.md", text, rules=[MARKER_RULE]))]
        previous = [{"id": "C-001", "claim": "We don't sell data.", "sources": [], "kind": "conduct", "checkability": "B", "status": "new"}]
        out = LI.assemble(previous, srcs, {"reworded": [{"prev_id": "C-001", "text": "We never sell data."}]}, id_high_water=1)
        self.assertEqual(out["rejects"][0]["reason"], "in-excluded-block")

    def test_an_empty_rewording_is_rejected_not_a_crash(self):
        out = LI.assemble(PREVIOUS, sources(), {"reworded": [{"prev_id": "C-003", "text": "  "}]}, id_high_water=7)
        self.assertEqual(out["rejects"][0]["reason"], "empty")

    def test_bad_kind_or_checkability_is_rejected(self):
        out = LI.assemble([], sources(), {"new": [
            {"text": "We test every build.", "kind": "feeling", "checkability": "A"},  # was "opinion": now a real kind (I2)
            {"text": "Our runner is MIT licensed.", "kind": "licence", "checkability": "D"}]}, id_high_water=0)
        self.assertEqual([r["reason"] for r in out["rejects"]], ["bad-kind", "bad-checkability"])


class PinnedSpans(unittest.TestCase):
    def test_the_quoted_words_at_the_end_of_a_question(self):
        self.assertEqual(LI.pinned_spans([
            'What does it say ("We test every build.")?', 'No pin here?', 'Spaces ( "x" )?', 'Twice ("A")?',
            'Again ("A")', 'Mid ("not at the end") of it?', 7, None, 'Backticks ("run `x --y`.") ?']),
            ["We test every build.", "A", "run `x --y`."])
        self.assertEqual(LI.pinned_spans(None), [])

    def test_numbered_pins_and_the_ones_on_no_page(self):
        qs = ['No pin?', 'One ("We test every build.")?', 'Gone ("We test no build.")?', 'Dup ("We test every build.")?']
        self.assertEqual(LI.pinned_questions(qs), [(2, "We test every build."), (3, "We test no build.")])
        self.assertEqual(LI.pins_not_on_a_page(qs, sources()), [(3, "We test no build.")])
        self.assertEqual(LI.pins_not_on_a_page(['No pin?'], sources()), [])

    def test_typographic_quotes_pin_too_and_whitespace_variants_are_one_pin(self):  # talos, PR #162 R2 and nit
        qs = ['Curly (“We test every build.”)?', 'Spaced ("We  test   every build.") ?', 'Open (“no close")?']
        self.assertEqual(LI.pinned_questions(qs), [(1, "We test every build.")])
        self.assertEqual(LI.pins_not_on_a_page(['Curly (“We test no build.”)?'], sources()),
                         [(1, "We test no build.")])

    def test_a_pin_equal_to_a_carried_claim_is_kept_once_with_no_reject(self):  # talos, PR #162 R3
        out = LI.assemble(PREVIOUS, sources(), {}, 9, pinned=["We test every build.", "Runs are sealed before they start."])
        by_text = {c["claim"]: c for c in out["claims"]}
        self.assertEqual(by_text["We test every build."]["id"], "C-001")
        self.assertEqual(by_text["We test every build."]["status"], "kept")
        self.assertEqual(by_text["Runs are sealed before they start."]["status"], "new")
        self.assertEqual(out["rejects"], [])

    def test_a_pin_equal_to_a_reworded_claim_writes_no_reject(self):  # talos, PR #162 R3
        out = LI.assemble(PREVIOUS, sources(), {"reworded": [{"prev_id": "C-003", "text": "Our runner is MIT licensed."}]},
                          9, pinned=["Our runner is MIT licensed."])
        self.assertEqual([(c["id"], c["status"]) for c in out["claims"] if c["claim"] == "Our runner is MIT licensed."],
                         [("C-003", "reworded")])
        self.assertEqual(out["rejects"], [])

    def test_a_pin_the_lister_proposes_as_not_a_fact_is_listed_as_a_checked_fact(self):  # talos, PR #162 B1
        out = LI.assemble([], sources(), {"new": [{"text": "We test every build.", "kind": "opinion",
                                                   "checkability": "N"}]}, 0, pinned=["We test every build."])
        self.assertEqual([(c["id"], c["kind"], c["checkability"], LI.not_a_fact(c)) for c in out["claims"]],
                         [("C-001", LI.PIN_KIND, LI.PIN_CHECKABILITY, False)])
        self.assertEqual(out["rejects"], [])

    def test_a_carried_not_a_fact_claim_holding_a_pin_becomes_a_checked_fact(self):  # talos, PR #162 B2
        prev = [{"id": "C-001", "claim": "We test every build.", "sources": [], "kind": "goal", "checkability": "N",
                 "status": "new"}]
        out = LI.assemble(prev, sources(), {}, 1, pinned=["We test every build."])
        self.assertEqual([(c["id"], c["status"], c["kind"], c["checkability"], LI.not_a_fact(c)) for c in out["claims"]],
                         [("C-001", "kept", LI.PIN_KIND, LI.PIN_CHECKABILITY, False)])
        self.assertEqual(out["rejects"], [])

    def test_a_pin_held_by_a_fact_kind_keeps_that_kind(self):  # talos, PR #162 B1: only a fact kind wins
        out = LI.assemble(PREVIOUS, sources(), {}, 9, pinned=["We test every build."])
        c = next(c for c in out["claims"] if c["claim"] == "We test every build.")
        self.assertEqual((c["kind"], c["checkability"]), ("process", "B"))

    def test_a_no_break_space_before_the_question_mark_is_not_a_pin_end(self):  # talos, PR #162 B3 (Go agrees)
        self.assertEqual(LI.pinned_questions(['Q ("We test every build.") ?']), [])
        self.assertEqual(LI.pinned_questions(['Q ("We test every build.") ?']), [(1, "We test every build.")])

    def test_only_the_last_bracketed_quote_of_a_question_is_its_pin(self):  # talos, PR #162 doc
        self.assertEqual(LI.pinned_spans(['Q ("We test every build.") and ("Runs are sealed before they start.")?']),
                         ["Runs are sealed before they start."])

    def test_the_added_kind_is_a_graded_fact_kind(self):
        self.assertIn(LI.PIN_KIND, LI.FACT_KINDS)
        self.assertTrue(LI._kind_fits(LI.PIN_KIND, LI.PIN_CHECKABILITY))
        self.assertNotEqual(LI.PIN_CHECKABILITY, "N")

    def test_a_pin_is_listed_as_its_own_claim_beside_a_longer_one_that_holds_it(self):
        out = LI.assemble([], sources(), {"new": [
            {"text": "Runs are sealed before they start.", "kind": "process", "checkability": "A"}]}, 0,
            pinned=["sealed before they start", "We test every build.", "Runs are sealed before they start."])
        texts = [c["claim"] for c in out["claims"]]
        self.assertEqual(sorted(texts), sorted(["Runs are sealed before they start.", "sealed before they start",
                                                "We test every build."]))
        self.assertEqual(out["rejects"], [])

    def test_a_pin_not_on_any_page_is_rejected_never_listed(self):
        out = LI.assemble([], sources(), {}, 0, pinned=["We test no build."])
        self.assertEqual(out["claims"], [])
        self.assertEqual(out["rejects"], [{"proposed_text": "We test no build.", "reason": "not-verbatim"}])


if __name__ == "__main__":
    unittest.main()
