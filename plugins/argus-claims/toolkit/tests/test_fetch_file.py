# SPDX-License-Identifier: Apache-2.0
"""A {"file": "<absolute path>"} source in fetch.py: one local text file, saved as sources/local-<name>.<ext>, cached under
file:///<path>, and carried through the run's later stages (the lister's pages, fetch_complete, the claims table,
merge's source rows). The url path is not touched here: its own tests pass unchanged."""
import hashlib
import json
import pathlib
import sys
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import claims_harness  # noqa: E402
import corpus  # noqa: E402
import fetch as F  # noqa: E402
import locate  # noqa: E402
import register  # noqa: E402
import session  # noqa: E402


class NoNetwork:
    """A fetcher that must never be asked: a file source is read from disk."""
    bodies, log = [], []

    def get(self, url, **kw):
        raise AssertionError(f"the network was asked for {url}")


def sha(data):
    return hashlib.sha256(data).hexdigest()


class FileSource(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.root = pathlib.Path(self._tmp.name)
        self.doc = self.root / "My Draft.md"
        self.doc.write_bytes(b"# Draft\n\nWe ship every Friday.\n")
        self.run_dir = self.root / "run"
        self.run_dir.mkdir()
        (self.run_dir / "run.json").write_text(json.dumps({"run_id": "run", "publisher": "p", "domain": "local"}),
                                               encoding="utf-8")

    def fetch(self, *sources):
        return F.fetch_sources(self.run_dir, list(sources), NoNetwork())

    def test_the_file_is_saved_and_cached_under_its_file_url(self):
        key = "file://" + str(self.doc).replace(" ", "%20")  # a space would break claims.md's table
        cache = self.fetch({"file": str(self.doc)})
        data = self.doc.read_bytes()
        self.assertEqual(cache, {key: {"status": 200, "sha256": sha(data), "bytes": len(data)}})
        self.assertEqual((self.run_dir / "sources" / "local-my-draft-md.md").read_bytes(), data)
        listed = (self.run_dir / "sources.sha256").read_text(encoding="utf-8")
        self.assertEqual(listed, f"{sha(data)}  sources/local-my-draft-md.md\n")
        self.assertTrue((self.run_dir / "http-bodies" / sha(data)).is_file())
        meta = json.loads((self.run_dir / "run.json").read_text(encoding="utf-8"))
        self.assertEqual(meta["hosts"], ["local"])
        self.assertTrue(meta["fetched_at"])

    def test_a_second_fetch_does_not_read_it_again(self):
        self.fetch({"file": str(self.doc)})
        self.doc.write_bytes(b"changed\n")
        self.fetch({"file": str(self.doc)})
        self.assertIn(b"Friday", (self.run_dir / "sources" / "local-my-draft-md.md").read_bytes())

    def test_html_keeps_its_extension_so_locate_reads_it_as_html(self):
        page = self.root / "p.html"
        page.write_bytes(b"<p>Hi &amp; bye</p>\n")
        self.fetch({"file": str(page)})
        self.assertTrue((self.run_dir / "sources" / "local-p-html.html").is_file())

    def test_refusals_are_cache_entries_not_crashes(self):
        big = self.root / "big.txt"
        big.write_bytes(b"x" * (F.FILE_MAX_BYTES + 1))
        binary = self.root / "b.bin"
        binary.write_bytes(b"ab\x00cd")
        bad = self.root / "bad.txt"
        bad.write_bytes(b"\xff\xfe\xfa")
        cache = self.fetch({"file": str(big)}, {"file": str(binary)}, {"file": str(bad)},
                           {"file": str(self.root / "missing.md")}, {"file": str(self.root)}, {"file": "rel/x.md"})
        self.assertEqual(sorted(e["status"] for e in cache.values()),
                         ["error:bad-source", "error:file-not-found", "error:file-not-found", "error:file-too-large",
                          "error:not-text", "error:not-text"])
        self.assertEqual(list((self.run_dir / "sources").iterdir()), [])

    def test_a_file_at_the_cap_is_taken(self):
        edge = self.root / "edge.txt"
        edge.write_bytes(b"y" * F.FILE_MAX_BYTES)
        cache = self.fetch({"file": str(edge)})
        self.assertEqual(list(cache.values())[0]["status"], 200)

    def test_two_files_with_one_name_get_two_snapshots(self):
        other = self.root / "sub"
        other.mkdir()
        twin = other / "My Draft.md"
        twin.write_bytes(b"other\n")
        self.fetch({"file": str(self.doc)}, {"file": str(twin)})
        names = sorted(p.name for p in (self.run_dir / "sources").iterdir())
        self.assertEqual(names, ["local-my-draft-md-2.md", "local-my-draft-md.md"])

    def test_url_and_file_sources_mix(self):
        class Got(NoNetwork):
            bodies, log = [], []

            def get(self, url, **kw):
                return {"url": url, "final_url": url, "status": 200, "body": b"<p>Hello</p>\n",
                        "content_type": "text/html", "headers": {}}

        cache = F.fetch_sources(self.run_dir, [{"url": "https://example.com/a"}, {"file": str(self.doc)}], Got())
        self.assertEqual(sorted(cache), ["file://" + str(self.doc).replace(" ", "%20"), "https://example.com/a"])
        meta = json.loads((self.run_dir / "run.json").read_text(encoding="utf-8"))
        self.assertEqual(meta["hosts"], ["example.com", "local"])


class LaterStages(unittest.TestCase):
    """A run on one local file goes on: init, fetch, the lister's page, claims.md, the harness's map, merge's rows."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        root = pathlib.Path(self._tmp.name)
        self.doc = root / "draft.md"
        self.doc.write_bytes(b"# Draft\n\nWe ship every Friday.\nSupport answers within a day.\n")
        self.run = root / "r1"
        (self.run).mkdir()
        meta = {"run_id": "r1", "publisher": "draft", "domain": "local", "front_door": "session", "exclusions": [],
                "previous_run": "none"}
        (self.run / "run.json").write_text(json.dumps(meta), encoding="utf-8")
        sources = [{"file": str(self.doc)}]
        (self.run / "request-sources.json").write_text(json.dumps(sources), encoding="utf-8")
        F.fetch_sources(self.run, sources, NoNetwork())
        self.url = f"file://{self.doc}"

    def test_the_lister_reads_the_file_as_a_page(self):
        found = session.pages(self.run)
        self.assertEqual([(url, s.fname) for url, s in found], [(self.url, "local-draft-md.md")])

    def test_fetch_is_complete_once_fetched(self):
        meta = json.loads((self.run / "run.json").read_text(encoding="utf-8"))
        self.assertTrue(session.fetch_complete(self.run, meta))

    def test_fetch_is_not_complete_before_it(self):
        (self.run / "http-cache.json").write_text("{}", encoding="utf-8")
        meta = json.loads((self.run / "run.json").read_text(encoding="utf-8"))
        self.assertFalse(session.fetch_complete(self.run, meta))

    def test_list_accept_writes_a_claims_md_every_later_stage_reads(self):
        plan, tasks = session.lister_plan(self.run)
        self.assertEqual(len(tasks), 1)
        self.assertIn(self.url, tasks[0]["task"])
        table = f"| {self.url} | sources/local-draft-md.md | 200 | 60 | {'a' * 64} |\n"
        (self.run / "claims.md").write_text("| url | file | status | bytes | sha256 |\n|---|---|---|---|---|\n" + table,
                                            encoding="utf-8")
        self.assertEqual(claims_harness.source_map(str(self.run)), {self.url: "local-draft-md.md"})
        self.assertEqual(locate.source_table(self.run / "claims.md"), [(self.url, "local-draft-md.md")])
        self.assertEqual(register.source_table(self.run), [(self.url, "sources/local-draft-md.md", "a" * 64)])

    def test_list_accept_then_check_run_on_the_file(self):
        import cli
        import io
        import contextlib
        _, tasks = session.lister_plan(self.run)  # list next's plan
        session._write(self.run, self.run / "lister" / "plan.json", (json.dumps(
            session.lister_plan(self.run)[0]) + "\n").encode("utf-8"))
        shard = tasks[0]["shard"]
        proposals = self.run.parent / "proposals.json"
        proposals.write_text(json.dumps({shard: {"new": [{"text": "We ship every Friday.", "kind": "process",
                                                          "checkability": "A"}], "reworded": []}}), encoding="utf-8")
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(cli.main(["list", "accept", str(self.run), str(proposals)]), 0)
            self.assertEqual(cli.main(["check", str(self.run)]), 0)
        claim = json.loads((self.run / "claims.jsonl").read_text(encoding="utf-8").splitlines()[0])
        self.assertEqual(claim["sources"],
                         [{"url": self.url, "locator": 'sources/local-draft-md.md L3 (under "Draft")'}])
        self.assertIn(f"| {self.url} | sources/local-draft-md.md |", (self.run / "claims.md").read_text("utf-8"))
        self.assertTrue((self.run / "checks.jsonl").is_file())

    def test_merge_run_lists_a_file_source_row(self):
        import merge_run
        self.assertTrue(merge_run.is_source_row(f"| {self.url} | sources/x | 200 | 1 | {'a' * 64} |"))
        self.assertTrue(merge_run.is_source_row("| https://example.com/ | sources/x | 200 | 1 | " + "a" * 64 + " |"))
        self.assertFalse(merge_run.is_source_row("| ftp://example.com/ | sources/x |"))

    def test_the_corpus_is_built_from_the_saved_file(self):
        text, _ = corpus.build(self.run)
        self.assertIn("L3| We ship every Friday.", text)


if __name__ == "__main__":
    unittest.main()
