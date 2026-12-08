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


class ScriptAndStyle(unittest.TestCase):
    """A page's <script> and <style> content is no reader's text: a site builder's inline JSON, CSS and code (over a
    megabyte on some pages) is never read as the page's words."""

    def test_script_and_style_content_is_not_text(self):
        s = L.Source("p.html", '<p>Visible words.</p>\n<script>var claim = "We are SOC 2 certified";</script>\n'
                               '<style>.a{color:red}</style>\n<p>After.</p>\n')
        self.assertIn("Visible words.", s.text)
        self.assertIn("After.", s.text)
        for hidden in ("SOC 2", "var claim", "color:red"):
            self.assertNotIn(hidden, s.text)
        self.assertFalse(s.locate(L.split_fragments("We are SOC 2 certified")))
        self.assertTrue(s.locate(L.split_fragments("Visible words. After.")))

    def test_any_case_and_attributes(self):
        s = L.Source("p.html", '<SCRIPT type="application/ld+json">{"rating": "5 stars"}</SCRIPT>'
                               '<Style media="all">p{x:y}</STYLE><p>Shown.</p>')
        self.assertEqual(s.text.strip(), "Shown.")

    def test_only_its_own_end_tag_ends_it(self):
        s = L.Source("p.html", '<script>document.write("</div><p>Not text</p>");</script><p>Text.</p>')
        self.assertNotIn("Not text", s.text)
        self.assertIn("Text.", s.text)

    def test_an_unclosed_script_hides_the_rest(self):
        s = L.Source("p.html", "<p>Before.</p><script>var a = 1;\n<p>never closed</p>\n")
        self.assertEqual(s.text.strip(), "Before.")

    def test_a_tag_that_only_starts_alike_is_not_a_script(self):
        s = L.Source("p.html", "<scripts>Kept one.</scripts><styles>Kept two.</styles>")
        self.assertIn("Kept one.", s.text)
        self.assertIn("Kept two.", s.text)

    def test_a_text_file_keeps_its_angle_brackets(self):
        s = L.Source("p.md", "Use <script>alert(1)</script> to test.\n")
        self.assertIn("<script>alert(1)</script>", s.text)

    def test_a_script_inside_a_comment_hides_nothing_after_the_comment(self):
        s = L.Source("p.html", "<!-- <script> never closed -->\n<p>Seen.</p>\n")
        self.assertEqual(s.text.strip(), "Seen.")

    def test_a_commented_script_then_a_real_one(self):
        s = L.Source("p.html", "<!-- <script> --><p>Kept.</p><script>hidden();</script><p>After.</p>")
        self.assertEqual(s.text.strip(), "Kept.After.")

    def test_a_script_named_in_an_attribute_is_not_a_script(self):
        s = L.Source("p.html", '<img alt="a > <script> b" src="x.png"><p>Shown.</p><p>Also shown.</p>')
        self.assertIn("Shown.", s.text)
        self.assertIn("Also shown.", s.text)

    def test_a_close_bracket_inside_a_script_attribute(self):
        s = L.Source("p.html", '<script data-x="a>b">code();</script><p>Text.</p>')
        self.assertEqual(s.text.strip(), "Text.")

    def test_a_quote_in_an_unquoted_script_attribute_hides_nothing_after_the_script(self):
        s = L.Source("p.html", "<script data-x=it's>c()</script><p>Visible claim.</p><p>Bob's end.</p>")
        self.assertEqual(s.text.strip(), "Visible claim.Bob's end.")

    def test_a_quote_in_an_unquoted_attribute_does_not_swallow_the_next_script(self):
        s = L.Source("p.html", "<img alt=don't src=a.png><script>code()</script><p>It's shown.</p>")
        self.assertEqual(s.text.strip(), "It's shown.")

    def test_a_quote_after_equals_and_spaces_is_still_a_quoted_value(self):
        s = L.Source("p.html", "<script data-x = 'a>b'>code();</script><p>Text.</p>")
        self.assertEqual(s.text.strip(), "Text.")

    def test_noscript_text_is_not_text(self):
        # The witness drops <noscript>: two optima.financial claims found only there came back quote-absent.
        s = L.Source("p.html", '<noscript><p>Rules-based investing, $10 minimum.</p></noscript><p>Shown.</p>'
                               '<NOSCRIPT><img src="t.gif"></NOSCRIPT><p>After.</p>')
        self.assertEqual(s.text.strip(), "Shown.After.")

    def test_head_text_is_not_text(self):
        # The witness drops <head>: a claim in the title came back quote-absent.
        s = L.Source("p.html", '<html><HEAD><title>Best clinic in town</title><meta name="d" content="x"></HEAD>\n'
                               '<body><header><p>Shown.</p></header></body></html>')
        self.assertEqual(s.text.strip(), "Shown.")

    def test_a_head_with_no_end_tag_ends_at_body(self):
        s = L.Source("p.html", "<head><title>Best clinic</title><body><p>Shown.</p>")
        self.assertEqual(s.text.strip(), "Shown.")

    def test_a_head_with_no_end_and_no_body_hides_nothing(self):
        s = L.Source("p.html", "<head><title>T</title><p>Shown.</p>")
        self.assertIn("Shown.", s.text)

    def test_a_long_tag_with_no_end_is_read_quickly(self):
        import time
        t = time.monotonic()
        L.Source("p.html", "<a " + "x=y=z " * 4000 + "<p>Text.</p>")
        L.Source("p.html", "<a " + "b= " * 4000 + "<p>Text.</p>")
        self.assertLess(time.monotonic() - t, 5)

    def test_a_hostile_page_costs_time_in_proportion_to_its_length(self):
        # each was quadratic or worse before the one-pass reading: over 20 s at these sizes (probes, 8 Dec)
        import time
        n = 50_000
        for page in ("<a" + "b" * n, "<a" * n, "<a b=x" * n, '<a b="' * n, "<!--x-->" * n, "<head>" * n,
                     "<head><title>" * n, "<script></script" * n):
            t = time.monotonic()
            L.Source("p.html", page)
            self.assertLess(time.monotonic() - t, 3, page[:20])

    def test_a_tag_that_cannot_stand_in_a_head_ends_it(self):
        s = L.Source("p.html", "<html><head><title>Old</title>\n<p>Stray claim.</p>\n<body><p>Main.</p>")
        self.assertIn("Stray claim.", s.text)
        self.assertIn("Main.", s.text)
        self.assertNotIn("Old", s.text)

    def test_a_body_tag_in_a_head_script_ends_nothing(self):
        s = L.Source("p.html", '<head><title>T</title><script>var s="<body>";</script></head><body><p>Claim.</p>')
        self.assertEqual(s.text.strip(), "Claim.")

    def test_a_word_ends_the_head(self):
        s = L.Source("p.html", "<head><meta charset=utf-8>\n  Loose words<p>x</p>")
        self.assertIn("Loose words", s.text)

    def test_a_tag_written_in_a_title_ends_nothing(self):
        s = L.Source("p.html", "<head><title>A <p> b</title></head><p>Shown.</p>")
        self.assertEqual(s.text.strip(), "Shown.")


class Comments(unittest.TestCase):
    """An HTML comment is no reader's text either, as for the witness."""

    def test_comment_text_is_not_text(self):
        s = L.Source("p.html", "<p>A.</p><!-- an internal note: we are SOC 2 certified --><p>B.</p>")
        self.assertEqual(s.text.strip(), "A.B.")

    def test_a_close_bracket_inside_a_comment_ends_nothing(self):
        s = L.Source("p.html", "<!-- a > b -->bar <p>baz</p>")
        self.assertEqual(s.text.strip(), "bar baz")

    def test_empty_comments(self):
        s = L.Source("p.html", "<!-->one <!--->two <!---->three")
        self.assertEqual(s.text.strip(), "one two three")

    def test_an_unclosed_comment_hides_the_rest(self):
        s = L.Source("p.html", "<p>Before.</p><!-- never closed\n<p>After.</p>\n")
        self.assertEqual(s.text.strip(), "Before.")

    def test_lines_after_a_comment_keep_their_numbers(self):
        s = L.Source("p.html", "<!--\nnote\n-->\n<p>Line four.</p>\n")
        (start, end), = s.locate(L.split_fragments("Line four."))
        self.assertEqual((s.lmap[start], s.lmap[end - 1]), (4, 4))

    def test_line_numbers_still_point_at_the_page(self):
        s = L.Source("p.html", "<script>\nvar a = 1;\nvar b = 2;\n</script>\n<p>On line five.</p>\n")
        (start, end), = s.locate(L.split_fragments("On line five."))
        self.assertEqual((s.lmap[start], s.lmap[end - 1]), (5, 5))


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
