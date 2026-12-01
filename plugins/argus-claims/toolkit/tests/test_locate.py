# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/locate.py: the verbatim rule, exclusion rules and normalisation, on small inline pages."""
import importlib.util
import os
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
MARKER_RULE = {"kind": "markers", "files": "*", "start": "claims-register:start", "end": "claims-register:end"}

spec = importlib.util.spec_from_file_location("locate", os.path.join(TOOLKIT, "locate.py"))
L = importlib.util.module_from_spec(spec)
spec.loader.exec_module(L)


class Normalisation(unittest.TestCase):
    def test_html_tags_dropped_entities_decoded_whitespace_collapsed(self):
        s = L.Source("p.html", "<p>The runner is <b>MIT</b>&nbsp;licensed\n  and   open.</p>\n")
        self.assertTrue(s.locate(L.split_fragments("The runner is MIT licensed and open.")))

    def test_markdown_blockquote_marker_ignored(self):
        s = L.Source("p.md", "> Every run is sealed\n> before it starts.\n")
        self.assertTrue(s.locate(L.split_fragments("Every run is sealed before it starts.")))

    def test_fragments_in_order(self):
        s = L.Source("p.md", "Alpha one.\nBeta two.\nGamma three.\n")
        self.assertTrue(s.locate(L.split_fragments("Alpha one. [...] Gamma three.")))
        self.assertFalse(s.locate(L.split_fragments("Gamma three. [...] Alpha one.")))

    def test_paraphrase_is_not_found(self):
        s = L.Source("p.md", "The runner is MIT licensed.\n")
        self.assertFalse(s.locate(L.split_fragments("The runner is licensed under MIT.")))


class Exclusions(unittest.TestCase):
    TEXT = ("# PAGE: https://example.com/\n"
            "Intro sentence stays.\n"
            "## Every checkable claim this site makes, and what backs it\n"
            "The register quotes: We never sell data.\n"
            "\n"
            "=====\n"
            "# PAGE: https://example.com/privacy\n"
            "We share logs with partners.\n")

    def test_heading_rule_blanks_the_register_block(self):
        rules = [{"kind": "heading", "files": "llms-full.txt", "start_prefix": "## Every checkable claim this site makes",
                  "end_before_prefix": "# PAGE:", "separator_prefix": "====="}]
        s = L.Source("llms-full.txt", self.TEXT, domain="example.com", rules=rules)
        self.assertFalse(s.locate(L.split_fragments("We never sell data.")))
        self.assertTrue(s.locate(L.split_fragments("Intro sentence stays.")))
        self.assertTrue(s.locate(L.split_fragments("We share logs with partners.")))

    def test_without_the_rule_the_register_text_is_found(self):
        s = L.Source("llms-full.txt", self.TEXT, domain="example.com")
        self.assertTrue(s.locate(L.split_fragments("We never sell data.")))

    def test_marker_rule(self):
        text = "a line\n<!-- claims-register:start -->\nWe never sell data.\n<!-- claims-register:end -->\nb line\n"
        s = L.Source("index.md", text, rules=[MARKER_RULE])
        self.assertFalse(s.locate(L.split_fragments("We never sell data.")))
        self.assertTrue(s.locate(L.split_fragments("b line")))

    def test_rule_only_applies_to_its_files(self):
        rules = [{"kind": "heading", "files": "llms-full.txt", "start_prefix": "## Every checkable claim this site makes",
                  "end_before_prefix": "# PAGE:", "separator_prefix": "====="}]
        s = L.Source("other.md", self.TEXT, domain="example.com", rules=rules)
        self.assertTrue(s.locate(L.split_fragments("We never sell data.")))

    def test_unknown_rule_kind_is_rejected(self):
        with self.assertRaises(ValueError):
            L.Source("x.md", "x\n", rules=[{"kind": "regex", "files": "*"}])


if __name__ == "__main__":
    unittest.main()
