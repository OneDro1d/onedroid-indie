# SPDX-License-Identifier: Apache-2.0
"""The reviser's split keeps every content word of the claim: the stemmer, the content words and the word coverage in
coverage.py, and the one line the reviser's instructions gain. No Claude Code, no model, no network."""
import pathlib
import sys
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import coverage as CV  # noqa: E402

REVISER = TOOLKIT.parent / "agents" / "reviser.md"

SAME = (("setting", "settings"), ("string", "strings"), ("speed", "speeds"), ("add", "added", "adding"),
        ("verify", "verified", "verifies"), ("apply", "applied"), ("copy", "copies", "copied"),
        ("store", "stored", "stores", "storing"), ("ship", "ships", "shipped", "shipping"),
        ("export", "exports", "exported"), ("process", "processes"), ("fix", "fixes", "fixed"),
        ("service", "services"), ("support", "supports", "supported", "supporting"))
APART = (("support", "supply"), ("general", "generate"), ("export", "import"), ("process", "proces"), ("ship", "shop"))


class Stemmer(unittest.TestCase):
    def test_every_pair_of_the_rulings_has_one_stem(self):
        for group in SAME:
            with self.subTest(group):
                self.assertEqual(len({CV.stem(w) for w in group}), 1, [CV.stem(w) for w in group])

    def test_words_that_only_look_alike_keep_apart(self):
        for a, b in APART:
            with self.subTest((a, b)):
                self.assertNotEqual(CV.stem(a), CV.stem(b))

    def test_the_four_steps_one_by_one(self):
        steps = {"supplies": "supply", "classes": "class", "process": "process", "fixes": "fix", "exports": "export",
                 "status": "status", "verified": "verify", "shipped": "ship", "shipping": "ship", "stored": "stor",
                 "store": "stor", "call": "call", "pass": "pass", "buzz": "buzz", "SHIPS": "ship", "Stores": "stor"}
        for word, stem in steps.items():
            with self.subTest(word):
                self.assertEqual(CV.stem(word), stem)

    def test_ed_and_ing_are_dropped_only_when_three_letters_stay(self):
        self.assertEqual(CV.stem("king"), "king")
        self.assertEqual(CV.stem("bed"), "bed")
        self.assertEqual(CV.stem("used"), "used")
        self.assertEqual(CV.stem("string"), "str")

    def test_irregular_forms_do_not_match_and_that_is_the_known_limit(self):
        for a, b in (("ran", "run"), ("built", "build"), ("wrote", "write"), ("kept", "keep")):
            with self.subTest((a, b)):
                self.assertNotEqual(CV.stem(a), CV.stem(b))

    def test_a_token_with_a_digit_or_a_dot_is_only_lower_cased(self):
        self.assertEqual(CV.stem("S3"), "s3")
        self.assertEqual(CV.stem("v2"), "v2")
        self.assertEqual(CV.stem("99.9"), "99.9")
        self.assertEqual(CV.stem("30"), "30")


class ContentWords(unittest.TestCase):
    def test_stop_words_are_never_content_words(self):
        claim = ("It is the fastest. They and we have a plan for you, but this was in there with it as of the end "
                 "from us to them via our own who whom whose what then which that also while here")
        self.assertEqual(CV.content_words("It is the fastest"), ["fastest"])
        got = [w.lower() for w in CV.content_words(claim)]
        self.assertEqual(got, ["fastest", "plan", "end", "own"])

    def test_class_words_stay_required(self):
        got = [w.lower() for w in CV.content_words("It may ship only more than twice, not before March")]
        self.assertEqual(got, ["may", "ship", "only", "more", "than", "twice", "not", "before", "march"])

    def test_lower_case_tokens_of_one_or_two_letters_are_left_out(self):
        self.assertEqual(CV.content_words("We go on a trip, so up we go"), ["trip"])

    def test_two_letter_all_caps_tokens_stay_required(self):
        for tok in ("EU", "US", "UK", "AI", "IT", "UN"):
            with self.subTest(tok):
                self.assertEqual(CV.content_words(f"Ships in the {tok}"), ["Ships", tok])
        self.assertEqual(CV.content_words("US customers"), ["US", "customers"])

    def test_tokens_with_a_digit_stay_required(self):
        self.assertEqual(CV.content_words("Stores data in S3, P3 and v2 for Model X2 at 99.9"),
                         ["Stores", "data", "S3", "P3", "v2", "Model", "X2", "99.9"])

    def test_the_numbers_class_does_not_catch_the_digit_of_a_mixed_token(self):
        # the proof the rulings ask for: no `numbers` item for S3, P3, v2 or X2, so the word coverage keeps them
        for text in ("Stores data in S3", "Runs on P3", "Uses API v2", "Sells Model X2"):
            with self.subTest(text):
                self.assertEqual([i for i in CV.items(text) if i[1] == "numbers"], [])


class UnheldContent(unittest.TestCase):
    def test_a_word_no_fact_holds_is_named_in_the_claims_order(self):
        self.assertEqual(CV.unheld_content("Ships in March and supports exports", ["It ships in March.", "It ships in March."]),
                         "supports")

    def test_tense_and_plural_hold(self):
        self.assertIsNone(CV.unheld_content("Ships in March and supports exports",
                                            ["It shipped in March.", "It supported exports."]))
        self.assertIsNone(CV.unheld_content("Stores logs for 30 days", ["It stores logs.", "It stored them for 30 days."]))

    def test_the_claims_verb_is_needed_not_a_synonym(self):
        self.assertEqual(CV.unheld_content("Stores logs for 30 days", ["It keeps logs.", "It keeps them for 30 days."]), "Stores")

    def test_support_and_supply_and_general_and_generate_do_not_match(self):
        self.assertEqual(CV.unheld_content("Acme supports exports", ["Acme supplies exports.", "Acme has exports."]), "supports")
        self.assertEqual(CV.unheld_content("Acme builds general tools", ["Acme builds tools.", "Acme generates tools."]),
                         "general")

    def test_a_word_is_held_as_many_times_as_the_claim_has_it(self):
        self.assertEqual(CV.unheld_content("Exports CSV and exports PDF", ["It exports CSV.", "It supports PDF."]), "exports")
        self.assertIsNone(CV.unheld_content("Exports CSV and exports PDF", ["It exports CSV.", "It exports PDF."]))

    def test_a_stop_word_the_facts_drop_is_no_drop(self):
        self.assertIsNone(CV.unheld_content("It is the fastest", ["Fastest here.", "Fastest there."]))

    def test_a_stop_word_left_in_a_fact_never_holds_a_content_word(self):
        # trilix review of #62: "off" stems to "of", "use" to "us", "inn" to "in"; the fact's stop word must not keep them
        self.assertEqual(CV.unheld_content("It turns off tracking of users",
                                           ["It turns tracking of users.", "It keeps users."]), "off")
        self.assertEqual(CV.unheld_content("It lets us use exports and imports",
                                           ["It lets us export.", "It lets us import."]), "use")
        self.assertEqual(CV.unheld_content("It books an inn in Cork and a car",
                                           ["It books a room in Cork.", "It books a car."]), "inn")
        # the honest splits still pass
        self.assertIsNone(CV.unheld_content("It turns off tracking of users",
                                            ["It turns off tracking.", "The tracking is of users."]))
        self.assertIsNone(CV.unheld_content("It books an inn in Cork and a car",
                                            ["It books an inn in Cork.", "It books a car."]))

    def test_the_word_comes_back_as_the_claim_wrote_it(self):
        self.assertEqual(CV.unheld_content("Supports S3", ["It supports.", "It supports."]), "S3")

    def test_the_verbatim_check_is_unchanged(self):
        # split accept: every word outside JOINERS, by the word itself, no stem
        self.assertEqual(CV.dropped("Ships in March and supports exports", ["Ships in March", "supports exports"], verbatim=True), None)
        self.assertEqual(CV.dropped("Stores logs", ["Stored logs", "logs"], verbatim=True), "Stores")


class ReviserText(unittest.TestCase):
    def test_the_reviser_is_told_to_use_the_claims_own_words(self):
        text = REVISER.read_text(encoding="utf-8")
        self.assertEqual(text.count("Use the claim's own words. You may change only tense and plural."), 1)


if __name__ == "__main__":
    unittest.main()
