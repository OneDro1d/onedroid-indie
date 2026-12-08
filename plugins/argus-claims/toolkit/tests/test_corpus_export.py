# SPDX-License-Identifier: Apache-2.0
"""corpus export: RUN/corpus/<name>.txt with line n holding corpus.py's text of line n of the saved file, and
RUN/corpus/index.json. Runs through cli.main in this process; no network."""
import contextlib
import hashlib
import io
import json
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import cli  # noqa: E402
import corpus  # noqa: E402

PAGE = (b"<html><body>\n<h1>Acme</h1>\n\n<p>We build &amp; ship houses.</p>\n<script>var x = 1;</script>\n"
        b"<p>Since 1990.</p>\n</body></html>\n")
NOTES = b"# Notes\r\n\r\nFirst line.\r\nSecond line.\r\n"
PAGE_URL = "https://example.com/about"
FILE_URL = "file:///work/notes.md"
HTML_NAME = "example.com-about.html"
MD_NAME = "local-notes-md.md"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def make_run(root, with_md=True):
    run = pathlib.Path(root) / "r1"
    (run / "sources").mkdir(parents=True)
    (run / "run.json").write_text(json.dumps({"run_id": "r1", "publisher": "Acme", "domain": "example.com",
                                              "front_door": "session", "exclusions": []}), encoding="utf-8")
    files = {HTML_NAME: PAGE}
    cache = {PAGE_URL: {"status": 200, "sha256": sha(PAGE), "bytes": len(PAGE)}}
    sources = [{"url": PAGE_URL}]
    if with_md:
        files[MD_NAME] = NOTES
        cache[FILE_URL] = {"status": 200, "sha256": sha(NOTES), "bytes": len(NOTES)}
        sources.append({"file": "/work/notes.md"})
    for name, data in files.items():
        (run / "sources" / name).write_bytes(data)
    (run / "sources.sha256").write_text("".join(f"{sha(files[n])}  sources/{n}\n" for n in sorted(files)),
                                        encoding="utf-8")
    (run / "http-cache.json").write_text(json.dumps(cache), encoding="utf-8")
    (run / "request-sources.json").write_text(json.dumps(sources), encoding="utf-8")
    return run


def run_cli(argv):
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        code = cli.main([str(a) for a in argv])
    return code, out.getvalue(), err.getvalue()


class Export(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.run_dir = make_run(self._tmp.name)

    def test_line_n_of_the_text_is_line_n_of_the_file(self):
        code, out, err = run_cli(["corpus", "export", self.run_dir])
        self.assertEqual((code, err), (0, ""))
        lines = (self.run_dir / "corpus" / f"{HTML_NAME}.txt").read_text(encoding="utf-8").split("\n")
        # line 5 is a <script>: no reader's text, so it is empty, and line 6 is still line 6
        self.assertEqual(lines[:7], ["", "Acme", "", "We build & ship houses.", "", "Since 1990.", ""])
        # the file has 7 lines (the last break ends line 7): one text line each, and no extra trailing line
        self.assertEqual(lines[7:], [""])

    def test_the_numbers_are_corpus_builds(self):
        # whatever corpus.py says line 5 holds, the export says: the numbers are corpus.build's, line for line
        run_cli(["corpus", "export", self.run_dir])
        text, _ = corpus.build(self.run_dir)
        for n, line in enumerate((self.run_dir / "corpus" / f"{HTML_NAME}.txt").read_text("utf-8").split("\n")[:-1], 1):
            if line:
                self.assertIn(f"L{n}| {line}", text)

    def test_crlf_lines_are_numbered_as_the_corpus_numbers_them(self):
        run_cli(["corpus", "export", self.run_dir])
        lines = (self.run_dir / "corpus" / f"{MD_NAME}.txt").read_text(encoding="utf-8").split("\n")
        self.assertEqual(lines, ["# Notes", "", "First line.", "Second line.", ""])

    def test_index_lists_file_url_and_the_hash_of_the_txt(self):
        run_cli(["corpus", "export", self.run_dir])
        index = json.loads((self.run_dir / "corpus" / "index.json").read_text(encoding="utf-8"))
        want = []
        for name, url in sorted([(HTML_NAME, PAGE_URL), (MD_NAME, FILE_URL)]):
            data = (self.run_dir / "corpus" / f"{name}.txt").read_bytes()
            want.append({"file": name, "url": url, "sha256": sha(data)})
        self.assertEqual(index, want)

    def test_a_file_fetch_did_not_save_for_a_url_has_a_null_url(self):
        (self.run_dir / "http-cache.json").write_text("{}", encoding="utf-8")
        run_cli(["corpus", "export", self.run_dir])
        index = json.loads((self.run_dir / "corpus" / "index.json").read_text(encoding="utf-8"))
        self.assertEqual([row["url"] for row in index], [None, None])

    def test_it_is_deterministic(self):
        run_cli(["corpus", "export", self.run_dir])
        first = {p.name: p.read_bytes() for p in (self.run_dir / "corpus").iterdir()}
        run_cli(["corpus", "export", self.run_dir])
        self.assertEqual({p.name: p.read_bytes() for p in (self.run_dir / "corpus").iterdir()}, first)

    def test_a_changed_source_is_refused_and_nothing_is_written(self):
        (self.run_dir / "sources" / HTML_NAME).write_bytes(PAGE + b"x")
        code, out, err = run_cli(["corpus", "export", self.run_dir])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("SOURCE_CHANGED: "), err)
        self.assertFalse((self.run_dir / "corpus").exists())

    def test_a_missing_run_is_refused(self):
        code, _, err = run_cli(["corpus", "export", self.run_dir / "nope"])
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("RUN_NOT_FOUND: "), err)

    def test_stdout_is_one_json_line(self):
        code, out, _ = run_cli(["corpus", "export", self.run_dir])
        self.assertEqual(json.loads(out), {"files": 2, "index": str(self.run_dir / "corpus" / "index.json")})


if __name__ == "__main__":
    unittest.main()
