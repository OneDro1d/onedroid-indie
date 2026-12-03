# SPDX-License-Identifier: Apache-2.0
"""jsonlimit: too-deep JSON is refused by the toolkit's own limit, not by whatever the json module's recursion guard does."""
import io
import pathlib
import sys
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import jsonlimit as JL  # noqa: E402


def deep(n, inner=""):
    return "[" * n + inner + "]" * n


class JsonLimit(unittest.TestCase):
    def test_the_limit_itself_parses_and_one_more_is_refused(self):
        self.assertIsInstance(JL.loads(deep(JL.MAX_DEPTH)), list)
        with self.assertRaises(RecursionError):
            JL.loads(deep(JL.MAX_DEPTH + 1))

    def test_2000_deep_parses_and_100000_deep_is_refused(self):
        self.assertIsInstance(JL.loads(deep(2000)), list)
        with self.assertRaises(RecursionError):
            JL.loads(deep(100000))
        with self.assertRaises(RecursionError):
            JL.loads("{\"a\":" * 100000)  # never closed: refused for its depth, not parsed to its end

    def test_objects_count_like_arrays(self):
        with self.assertRaises(RecursionError):
            JL.loads('{"a":' * (JL.MAX_DEPTH + 1) + "1" + "}" * (JL.MAX_DEPTH + 1))
        self.assertEqual(JL.loads('{"a":' * 3 + "1" + "}" * 3), {"a": {"a": {"a": 1}}})

    def test_brackets_inside_strings_do_not_count(self):
        text = '["' + "[" * (JL.MAX_DEPTH * 3) + '", "' + "{" * (JL.MAX_DEPTH * 3) + '"]'
        self.assertEqual(len(JL.loads(text)), 2)
        inside = JL.loads(deep(JL.MAX_DEPTH - 1, '"' + "[" * 50 + '"'))  # strings do not add to real nesting either
        for _ in range(JL.MAX_DEPTH - 1):
            inside = inside[0]
        self.assertEqual(inside, "[" * 50)

    def test_an_escaped_quote_does_not_end_a_string(self):
        body = "[" * (JL.MAX_DEPTH * 2)
        text = '["a\\"' + body + '\\\\", 1]'  # the string runs through the escaped quote; \\\\ is one backslash, then the quote ends it
        self.assertEqual(JL.loads(text), ['a"' + body + "\\", 1])
        # and the quote after an escaped backslash does end it: what follows is structure again
        with self.assertRaises(RecursionError):
            JL.loads('["a\\\\"' + ", " + "[" * (JL.MAX_DEPTH + 1) + "]" * (JL.MAX_DEPTH + 1) + "]")

    def test_bytes_and_files_work_and_are_measured_too(self):
        self.assertEqual(JL.loads(b'{"a": [1]}'), {"a": [1]})
        self.assertEqual(JL.loads('["é"]'.encode("utf-16")), ["é"])
        self.assertEqual(JL.load(io.StringIO("[1, 2]")), [1, 2])
        with self.assertRaises(RecursionError):
            JL.loads(deep(100000).encode("utf-8"))
        with self.assertRaises(RecursionError):
            JL.load(io.StringIO(deep(100000)))

    def test_bad_json_is_still_a_value_error(self):
        for bad in ("[1,", "", "{", "nope", '"unterminated [[[['):
            with self.assertRaises(ValueError):
                JL.loads(bad)

    def test_raw_decode_measures_only_the_value_it_decodes(self):
        value, end = JL.raw_decode('x [1, 2] ' + deep(100000), 2)
        self.assertEqual((value, end), ([1, 2], 8))
        with self.assertRaises(RecursionError):
            JL.raw_decode("  " + deep(100000), 2)
        self.assertEqual(JL.raw_decode("1 " + deep(100000), 0), (1, 1))
        # deep and never closed: never a value. json may run out of stack (RecursionError) or reach the end (ValueError)
        # depending on the machine; every caller skips both alike, so either is the same answer
        with self.assertRaises((ValueError, RecursionError)):
            JL.raw_decode('{"a":' * 100000, 0)


class ReportScansStayLinear(unittest.TestCase):
    """The report readers try raw_decode at every "{" of a text an agent wrote. Many "{" followed by balanced pairs that
    never close them must not make each try scan to the end of the text (K tries times the whole text)."""

    def answer(self):
        import tempfile
        d = pathlib.Path(tempfile.mkdtemp())
        p = d / "answer.txt"
        p.write_text("{" * 1000 + "[]" * 100000 + ' {"rows": []}', encoding="utf-8")
        return p

    def timed(self, fn, path):
        import time
        t = time.monotonic()
        value = fn(path)
        return value, time.monotonic() - t

    def test_breaker_report(self):
        import askback
        value, took = self.timed(askback.report, self.answer())
        self.assertEqual(value, {"rows": []})
        self.assertLess(took, 5, f"askback.report took {took:.1f}s on a 200 KB answer")

    def test_holdout_report(self):
        import session
        value, took = self.timed(session.holdout_report, self.answer())
        self.assertEqual(value, {"rows": []})
        self.assertLess(took, 5, f"session.holdout_report took {took:.1f}s on a 200 KB answer")


if __name__ == "__main__":
    unittest.main()
