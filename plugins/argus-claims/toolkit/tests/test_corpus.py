# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/corpus.py: every snapshot as `L<n>| text` lines in locate.py's normalisation, excluded blocks left
out, refused when a snapshot isn't the one hashed (the grader's inputs)."""
import hashlib
import importlib.util
import json
import os
import pathlib
import shutil
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)


def load(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, f"{name}.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


C, L = load("corpus"), load("locate")
HTML = b"<p>One <b>two</b>\n&amp; three</p>\n\n<p>four</p>"
MD = b"> quoted\nplain\n\n<!-- claims-register:start -->\nhidden\n<!-- claims-register:end -->\nafter\n"
RULES = [{"kind": "markers", "files": "b.md", "start": "claims-register:start", "end": "claims-register:end"}]


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Fixture(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.run = pathlib.Path(self.tmp.name)
        (self.run / "sources").mkdir()
        self.files = {"a.html": HTML, "b.md": MD}
        for name, data in self.files.items():
            (self.run / "sources" / name).write_bytes(data)
        self.write_hashes()
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1", "exclusions": RULES}), encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def write_hashes(self, order=("a.html", "b.md")):
        (self.run / "sources.sha256").write_text(
            "".join(f"{sha(self.files[n])}  sources/{n}\n" for n in order), encoding="utf-8")


class Text(Fixture):
    def test_the_exact_corpus(self):
        text, digest = C.build(self.run)
        self.assertEqual(text, "\n".join([
            f"=== sources/a.html (sha256 {sha(HTML)}) ===",
            "L1| One two",
            "L2| & three",
            "L4| four",
            "",
            f"=== sources/b.md (sha256 {sha(MD)}) ===",
            "L1| quoted",
            "L2| plain",
            "L7| after"]) + "\n")
        self.assertEqual(digest, sha(text.encode("utf-8")))

    def test_files_in_the_listed_order(self):
        self.write_hashes(order=("b.md", "a.html"))
        text, _ = C.build(self.run)
        self.assertLess(text.index("sources/b.md"), text.index("sources/a.html"))

    def test_a_tag_across_lines_and_rules_given_directly(self):
        self.files["c.html"] = b"<p><a\nhref=\"x\">link</a></p>\n<p>x</p>"
        (self.run / "sources" / "c.html").write_bytes(self.files["c.html"])
        self.write_hashes(order=("c.html", "b.md"))
        text, _ = C.build(self.run, rules=[])  # explicit rules win over run.json's: nothing excluded
        self.assertIn(f"=== sources/c.html (sha256 {sha(self.files['c.html'])}) ===\nL2| link\nL3| x\n", text)
        self.assertIn("L5| hidden", text)

    def test_odd_names_and_bytes(self):  # mutation round 11: two spaces in a name; a byte that isn't UTF-8
        self.files["a  b.txt"] = b"caf\xe9 ok\n"
        (self.run / "sources" / "a  b.txt").write_bytes(self.files["a  b.txt"])
        self.write_hashes(order=("a  b.txt",))
        self.assertEqual(C.build(self.run)[0],
                         f"=== sources/a  b.txt (sha256 {sha(self.files['a  b.txt'])}) ===\nL1| caf� ok\n")

    def test_no_exclusions_are_said_with_an_empty_list(self):
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1", "exclusions": []}), encoding="utf-8")
        self.assertIn("L5| hidden", C.build(self.run)[0])


class ReviewEight(Fixture):
    """An independent review: G3's way of reading files and sources.sha256; named refusals, never a silent default."""

    def refused(self, code, needle):
        with self.assertRaises(C.Refused) as e:
            C.build(self.run)
        self.assertEqual(e.exception.code, code)
        self.assertIn(needle, str(e.exception))

    def test_a_lone_cr_is_a_line_break_as_g3_reads_it(self):  # finding 2
        data = b"<p>We are ISO 9001\r certified.</p>\r<p>Founded 1998.</p>\r\n<p>End.</p>"
        self.files["cr.html"] = data
        (self.run / "sources" / "cr.html").write_bytes(data)
        self.write_hashes(order=("cr.html",))
        self.assertEqual(C.build(self.run)[0], f"=== sources/cr.html (sha256 {sha(data)}) ===\n"
                         "L1| We are ISO 9001\nL2| certified.\nL3| Founded 1998.\nL4| End.\n")
        g3_lines = (self.run / "sources" / "cr.html").read_text(encoding="utf-8", errors="replace").split("\n")
        self.assertEqual(len(g3_lines), 4)

    def test_sources_sha256_read_as_g3_reads_it(self):  # finding 5
        a = sha(HTML)
        for listing in (f"{a} *sources/a.html\n", f"{a} sources/a.html\n", f"{a}\tsources/a.html\n",
                        f"  {a}  sources/a.html\n", f"{a}  sources/a.html\n{a}  sources/a.html\n"):
            with self.subTest(listing=listing):
                (self.run / "sources.sha256").write_text(listing, encoding="utf-8")
                text, _ = C.build(self.run)
                self.assertEqual(text.count("=== sources/a.html"), 1)
                self.assertTrue(text.startswith(f"=== sources/a.html (sha256 {a}) ===\nL1| One two\n"), text[:80])

    def test_bad_rules_are_refused_never_raised(self):  # mutation round 13
        with self.assertRaises(C.Refused) as e:
            C.build(self.run, rules=5)
        self.assertEqual(str(e.exception), "BAD_EXCLUSIONS: an exclusion rule locate.py refuses: 5")
        (self.run / "run.json").write_text(json.dumps({"exclusions": [
            {"kind": "markers", "files": "*", "start": 5, "end": "x"}]}), encoding="utf-8")
        self.refused("BAD_EXCLUSIONS", "can't be applied to sources/a.html")
        (self.run / "run.json").write_text(json.dumps({"exclusions": [{"kind": "regex"}]}), encoding="utf-8")
        (self.run / "sources.sha256").write_text("\n", encoding="utf-8")  # the rules are checked before the listing
        self.refused("BAD_EXCLUSIONS", "locate.py refuses: [{'kind': 'regex'}]")
        with self.assertRaises(C.Refused) as e:
            C.build(self.run, rules=[{"kind": "regex", "n": "x" * 500}])
        self.assertEqual(len(str(e.exception)), len("BAD_EXCLUSIONS: ") + 300)  # a long rule list is cut

    def test_one_file_with_two_hashes(self):  # blind QA
        (self.run / "sources.sha256").write_text(f"{sha(HTML)}  sources/a.html\n{sha(MD)}  sources/a.html\n",
                                                 encoding="utf-8")
        self.refused("SOURCES_UNLISTED", "sources/a.html")

    def test_an_upper_case_hash_is_refused_now_not_after_grading(self):  # gate.py compares the listed hash exactly
        (self.run / "sources.sha256").write_text(f"{sha(HTML).upper()}  sources/a.html\n", encoding="utf-8")
        self.refused("SOURCE_CHANGED", "sources/a.html")

    def test_every_refusal_is_named(self):  # finding 5 and 11
        (self.run / "sources.sha256").unlink()
        self.refused("SOURCES_UNLISTED", "sources.sha256")
        (self.run / "sources.sha256").write_bytes(b"\xff\xfe nope\n")
        self.refused("SOURCES_UNLISTED", "sources.sha256")
        (self.run / "sources.sha256").write_text("justonepart\n", encoding="utf-8")
        self.refused("SOURCES_UNLISTED", "line 1")
        (self.run / "sources.sha256").write_text("\n\n", encoding="utf-8")
        self.refused("NO_SOURCES", "sources.sha256")
        self.write_hashes()
        for meta in ("not json", "[1, 2]", json.dumps({"run_id": "r-1"}), json.dumps({"exclusions": "markers"})):
            with self.subTest(meta=meta):
                (self.run / "run.json").write_text(meta, encoding="utf-8")
                self.refused("EXCLUSIONS_UNKNOWN", "run.json")
        (self.run / "run.json").unlink()
        self.refused("EXCLUSIONS_UNKNOWN", "run.json")
        for rules in ([{"kind": "regex"}], [{"kind": "markers", "files": "*"}], ["markers"]):
            with self.subTest(rules=rules):
                (self.run / "run.json").write_text(json.dumps({"exclusions": rules}), encoding="utf-8")
                self.refused("BAD_EXCLUSIONS", "exclusion")

    def test_only_plain_names_as_g3_accepts_them(self):  # finding 8
        a = sha(HTML)
        (self.run / "sources" / "sub").symlink_to(self.run / "sources")
        for name in ("sources/../sources/a.html", "sources/./a.html", "sources/sub/a.html"):
            with self.subTest(name=name):
                (self.run / "sources.sha256").write_text(f"{a}  {name}\n", encoding="utf-8")
                self.refused("SOURCE_MISSING", name.removeprefix("sources/"))


class G3Agreement(unittest.TestCase):
    """Whatever bytes a snapshot holds, the corpus reads it as G3 does: the same text, so the same line numbers."""

    def test_decoding_is_g3s(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = pathlib.Path(tmp)
            (run / "sources").mkdir()
            samples = [b"a\rb\r\nc\n\rd", b"\xef\xbb\xbfbom\r", b"caf\xe9\r\r\nx", b"\r", b"x\x00y\x0cz\xe2\x80\xa8w"]
            for i, data in enumerate(samples):
                (run / "sources" / f"s{i}.md").write_bytes(data)
            (run / "sources.sha256").write_text("".join(f"{sha(d)}  sources/s{i}.md\n" for i, d in enumerate(samples)),
                                                encoding="utf-8")
            text, _ = C.build(run, rules=[])
            for i in range(len(samples)):
                g3 = L.Source(f"s{i}.md", (run / "sources" / f"s{i}.md").read_text(encoding="utf-8", errors="replace"))
                block = text.split(f"=== sources/s{i}.md")[1].split("\n\n")[0].split("\n")[1:]
                for line in filter(None, block):  # the last file's block ends with the corpus's closing newline
                    n, body = line.split("| ", 1)
                    want = "".join(ch for ch, l in zip(g3.text, g3.lmap) if l == int(n[1:])).strip()
                    self.assertEqual(body, want, (i, line))


class Refusals(Fixture):
    def assert_refused(self, code, name):
        with self.assertRaises(C.Refused) as e:
            C.build(self.run)
        self.assertEqual(e.exception.code, code)
        self.assertIn(name, str(e.exception))

    def test_a_changed_snapshot(self):
        (self.run / "sources" / "b.md").write_bytes(MD + b"edited\n")
        self.assert_refused("SOURCE_CHANGED", "b.md")

    def test_a_missing_snapshot(self):
        (self.run / "sources" / "a.html").unlink()
        self.assert_refused("SOURCE_MISSING", "a.html")

    def test_a_listed_path_outside_sources(self):
        (self.run / "secret.txt").write_bytes(b"x")
        (self.run / "sources.sha256").write_text(f"{sha(b'x')}  sources/../secret.txt\n", encoding="utf-8")
        self.assert_refused("SOURCE_MISSING", "secret.txt")

    def test_a_listed_path_not_under_sources(self):  # mutation rounds 11 and 13
        for name in ("xxxxxxx/a.html", "Xsources/a.html"):
            with self.subTest(name=name):
                (self.run / "sources.sha256").write_text(f"{sha(HTML)}  {name}\n", encoding="utf-8")
                self.assert_refused("SOURCE_MISSING", name)

    def test_a_linked_snapshot(self):
        (self.run / "sources" / "a.html").unlink()
        (self.run / "elsewhere.html").write_bytes(HTML)
        (self.run / "sources" / "a.html").symlink_to(self.run / "elsewhere.html")
        self.assert_refused("SOURCE_MISSING", "a.html")


    def test_a_symlink_loop(self):
        # a symlink loop: Python 3.12's Path.resolve() raised RuntimeError on it, which nothing caught
        (self.run / "sources" / "a.html").unlink()
        (self.run / "sources" / "a.html").symlink_to(self.run / "sources" / "a.html")
        self.assert_refused("SOURCE_MISSING", "a.html")


    def test_a_symlink_loop_for_the_folder(self):
        shutil.rmtree((self.run / "sources"))
        (self.run / "sources").symlink_to((self.run / "sources"))  # a symlink loop where the folder was
        with self.assertRaises(C.Refused) as e:
            C.build(self.run)
        self.assertEqual(e.exception.code, "SOURCE_MISSING")


if __name__ == "__main__":
    unittest.main()
