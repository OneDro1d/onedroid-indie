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

    def answer(self, text="{" * 1000 + "[]" * 100000 + ' {"rows": []}'):
        import tempfile
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        p = pathlib.Path(d.name) / "answer.txt"
        p.write_text(text, encoding="utf-8")
        return p

    def timed(self, fn, path):
        import time
        t = time.monotonic()
        value = fn(path)
        return value, time.monotonic() - t

    def check(self, text, limit=5):
        import askback
        import session
        for fn in (askback.report, session.holdout_report):
            with self.subTest(reader=fn.__module__):
                value, took = self.timed(fn, self.answer(text))
                self.assertEqual(value, {"rows": []})
                self.assertLess(took, limit, f"{fn.__module__} took {took:.1f}s on a {len(text) // 1000} KB answer")

    def test_balanced_pairs_after_many_open_braces(self):
        self.check("{" * 1000 + "[]" * 100000 + ' {"rows": []}')

    def test_an_unclosed_chain(self):
        self.check('{"a":' * 20000 + ' {"rows": []}', limit=1)

    def test_a_balanced_nest_that_is_invalid_at_its_core(self):
        self.check('{"a":[' * 20000 + "x" + "]}" * 20000 + ' {"rows": []}', limit=1)

    def test_a_nest_of_unclosed_objects_inside_one_string(self):
        self.check('"' + '{"a":[' * 20000 + '" ' + "]}" * 20000 + ' {"rows": []}', limit=1)

    def test_a_valid_nest_deeper_than_the_limit(self):
        self.check('{"a":' * 20000 + "1" + "}" * 20000 + ' {"rows": []}', limit=1)

    # Every "{" a read fails on, far along one long line: json's error for a failed scan counts lines and columns up to
    # where it failed, so asking json to fail at each of them costs the text's length each time.
    def test_many_failed_starts_far_along_one_line(self):
        self.check(']\\{"' * 100000 + ' {"rows": []}', limit=1)

    def test_many_failed_starts_after_a_long_prefix(self):
        self.check('"]' * 60000 + ']\\{"' * 100000 + ' {"rows": []}', limit=1)

    def test_many_bad_strings_and_numbers_far_along(self):
        self.check('{"a": "\\x"} {"a": 01} {"a": -} ' * 20000 + ' {"rows": []}', limit=1)

    # One integer past Python's integer digit limit, deep inside a chain of objects: json refuses it, and each object of
    # the chain must not be a start that reads down to it again (3600 objects times the text's length).
    def test_an_over_long_integer_inside_a_long_chain_of_objects(self):
        k = 3600
        self.check(('{"p": "' + "x" * 160 + '", "a": ') * k + "1" * 4400 + "}" * k + ' {"rows": []}', limit=1)


def old_scan(text):
    """The scan the report readers used to make: raw_decode at every "{" they reach, one try each."""
    found, i = [], text.find("{")
    while i != -1:
        try:
            value, end = JL.raw_decode(text, i)
        except (ValueError, RecursionError):
            i = text.find("{", i + 1)
            continue
        found.append(value)
        i = text.find("{", end)
    return found


class TopLevelObjects(unittest.TestCase):
    CASES = [
        "",
        "no braces at all",
        'before {"rows": []} after',
        '{"rows": []} and {"rows": [1]}',
        '{"rows": [], "x": 1}',
        '{"outer": {"rows": []}}',
        '{"outer": [{"rows": []}, {"rows": [2]}]}',
        'text "{" then {"rows": []}',
        '{"a": "}" , "rows": "{"} {"rows": []}',
        '{"a": "say \\"{\\" now"} {"rows": []}',
        '"{\\"rows\\": []}"',
        '"{"rows": []}"',
        '{"a": {"rows": []} x}',
        '{"a" {"rows": []}}',
        '{"a": ' * 50 + ' {"rows": []}',
        '{"a": ' * 50 + ' {"rows": []}' + "}" * 50,
        '} {"rows": []}',
        ']}{"rows": []}',
        '{"rows": []',
        '{"rows": [],}',
        '{"rows": [1,]}',
        '{"rows": [1 2]}',
        '{rows: []}',
        '{"rows": NaN} {"rows": [Infinity, -Infinity, null, true, false]}',
        '{"rows": [01]}',
        '{"rows": [1.]}',
        '{"rows": [-]} {"rows": [-0.5e+3]}',
        '{"rows": ["tab\there"]}',
        '{"rows": ["bad \\x escape"]}',
        '{"rows": ["\\ud800"]}',
        '{ \t\r\n"rows"\n:\n[\n]\n}',
        '{"rows": []}\ufeff{"rows": []}',
        '\ufeff{"rows": []}',
        '{"a":1,"a":2}',
        '{}',
        '{} {"rows": []}',
        '[{"rows": []}]',
        '[{"rows": []},]',
        '{"a":[{"rows": []} {"rows": [3]}]}',
        '{"a":{"b":{"c":{"rows":[]}}}}',
        '{"rows": [' + "1" * 5000 + "]}",
        '{"a": {"b": {"rows": [' + "1" * 4300 + ']}}} {"rows": []}',
        '{"a": {"b": {"rows": [' + "1" * 4301 + ']}}} {"rows": []}',
        '{"a": {"b": {"rows": [-' + "1" * 4301 + ']}}} {"rows": []}',
        '{"a": {"b": {"rows": [' + "1" * 5000 + 'e1]}}} {"rows": []}',
        '{"a": {"b": {"rows": [' + "1" * 5000 + '.5]}}} {"rows": []}',
        '{"a": {"b": {"rows": [1.' + "0" * 5000 + ']}}} {"rows": []}',
        '{"rows": [' + "[" * 3000 + "]" * 3000 + "]}",
        '{"rows": [' + "[" * 4001 + "]" * 4001 + "]} {\"rows\": []}",
        '{"a":' * 4001 + "1" + "}" * 4001 + ' {"rows": []}',
        "{" * 30 + "[]" * 30 + ' {"rows": []}',
        '{"a":[' * 30 + "x" + "]}" * 30 + ' {"rows": []}',
        '"' + '{"a":[' * 30 + '" ' + "]}" * 30 + ' {"rows": []}',
    ]

    def test_same_values_as_the_old_scan(self):
        for text in self.CASES:
            with self.subTest(text=text[:60]):
                self.assertEqual(list(JL.top_level_objects(text)), old_scan(text))

    def test_same_values_as_the_old_scan_on_random_texts(self):
        import random
        rng = random.Random(83)
        bits = ['{', '}', '[', ']', '"', ':', ',', ' ', '\\', '"rows"', '"a"', '1', 'x', 'null', '\n', '{"rows": []}',
                '"{"', '\\"', '-', 'true']
        for _ in range(3000):
            text = "".join(rng.choice(bits) for _ in range(rng.randint(0, 40)))
            self.assertEqual(list(JL.top_level_objects(text)), old_scan(text), text)

    def test_same_values_as_the_old_scan_on_mutated_valid_texts(self):
        import random
        rng = random.Random(84)
        base = '{"rows": [{"id": "a", "facts": ["x {y} \\"z\\""], "n": [1, 2.5e3, null]}], "k": {}}'
        for _ in range(3000):
            text = list("pre " + base + " mid " + base + " post")
            for _ in range(rng.randint(1, 4)):
                at = rng.randrange(len(text))
                op = rng.choice("dir")
                if op == "d":
                    del text[at]
                elif op == "i":
                    text.insert(at, rng.choice('{}[]",:\\ x'))
                else:
                    text[at] = rng.choice('{}[]",:\\ x')
            text = "".join(text)
            self.assertEqual(list(JL.top_level_objects(text)), old_scan(text), text)


if __name__ == "__main__":
    unittest.main()
