# SPDX-License-Identifier: Apache-2.0
"""A run of several sources (`onedroid audit <source> [<source> ...]`): the run's hosts hold every URL source's host, and the
report says where a claim was found in every source it was found in, not only the first."""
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
import fetch as F  # noqa: E402


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


M = _load("merge_run", "merge_run.py")


class Got:
    bodies, log = [], []

    def get(self, url, **kw):
        return {"url": url, "final_url": url, "status": 200, "body": b"<p>Hello</p>\n",
                "content_type": "text/html", "headers": {}}


class Hosts(unittest.TestCase):
    def test_every_url_sources_host_is_a_host_of_the_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = pathlib.Path(tmp)
            (run / "run.json").write_text(json.dumps({"run_id": "r"}), encoding="utf-8")
            doc = run / "notes.md"
            doc.write_bytes(b"We ship every Friday.\n")
            sources = [{"url": "https://One.example/a"}, {"file": str(doc)}, {"url": "https://two.example/b"},
                       {"url": "https://one.example/c"}]
            F.fetch_sources(run, sources, Got())
            hosts = json.loads((run / "run.json").read_text(encoding="utf-8"))["hosts"]
            self.assertEqual(hosts, ["local", "one.example", "two.example"])


class Where(unittest.TestCase):
    def test_one_source_reads_as_before(self):
        c = {"sources": [{"url": "https://a.example/", "locator": "sources/a.html L2"}]}
        self.assertEqual(M._where(c), "https://a.example/ sources/a.html L2")

    def test_every_source_is_named_in_order(self):
        c = {"sources": [{"url": "https://a.example/", "locator": "sources/a.html L2"},
                         {"url": "https://b.example/p", "locator": "sources/b.html L7"}]}
        self.assertEqual(M._where(c), "https://a.example/ sources/a.html L2; https://b.example/p sources/b.html L7")

    def test_a_source_listed_twice_is_named_once(self):
        s = {"url": "https://a.example/", "locator": "sources/a.html L2"}
        self.assertEqual(M._where({"sources": [s, dict(s)]}), "https://a.example/ sources/a.html L2")

    def test_no_source_is_empty(self):
        self.assertEqual(M._where({}), "")
        self.assertEqual(M._where({"sources": []}), "")

    def test_a_local_file_is_named_by_its_base_name_never_its_folder(self):
        c = {"sources": [{"url": "file:///home/u/my%20notes/plan.md", "locator": "sources/local-plan-md.md L3"}]}
        self.assertEqual(M._where(c), "plan.md sources/local-plan-md.md L3")

    def test_two_files_of_one_name_are_numbered_in_the_runs_order(self):
        # the Go report's rule (auditreport.go loadReportSources): base name only, a repeat numbered "#2"
        with tempfile.TemporaryDirectory() as tmp:
            run = pathlib.Path(tmp)
            sources = [{"file": "/w/a/notes.md"}, {"url": "https://a.example/"}, {"file": "/w/b/notes.md"}]
            (run / "request-sources.json").write_text(json.dumps(sources), encoding="utf-8")
            names = M._source_names(run)
            c = {"sources": [{"url": "file:///w/b/notes.md", "locator": "sources/local-notes-md-2.md L1"},
                             {"url": "file:///w/a/notes.md", "locator": "sources/local-notes-md.md L4"}]}
            self.assertEqual(M._where(c, names),
                             "notes.md #2 sources/local-notes-md-2.md L1; notes.md sources/local-notes-md.md L4")
            self.assertNotIn("/w/", M._where(c, names))

    def test_no_sources_file_still_hides_the_folder(self):
        with tempfile.TemporaryDirectory() as tmp:
            self.assertEqual(M._source_names(pathlib.Path(tmp)), {})


if __name__ == "__main__":
    unittest.main()
