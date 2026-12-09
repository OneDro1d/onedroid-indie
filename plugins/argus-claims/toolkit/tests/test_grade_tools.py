# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/grade_tools.py: the three read-only tools, running ("slice 2b, the tools
running"). The oracle is G3 itself: whatever a tool shows, a reference copied from it must pass gates.Snapshot.check_ref."""
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import sys
import tempfile
import threading
import time
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)


def load(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, f"{name}.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


T, G = load("grade_tools"), load("gates")
HOSTS = ["acme.example", "docs.acme.example"]
PAGE = b"<html><body><p>We build houses.</p>\n<p>Since 1990.</p></body></html>\n"
LIMIT = 8 * 1024


class FakeFetcher:
    """Records every get; answers from a table, after an optional delay."""

    def __init__(self, answers, delay=0.0):
        self.answers, self.delay, self.calls, self.lock = answers, delay, [], threading.Lock()

    def get(self, url, **kw):
        with self.lock:
            self.calls.append(url)
        time.sleep(self.delay)
        status, body = self.answers.get(url, (404, b"not here"))
        return {"url": url, "final_url": url, "status": status, "body": body, "content_type": "text/html",
                "headers": {}}


class Fixture(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.run = pathlib.Path(tmp.name)
        (self.run / "sources").mkdir()
        (self.run / "sources" / "page.html").write_bytes(PAGE)
        (self.run / "sources.sha256").write_text(f"{hashlib.sha256(PAGE).hexdigest()}  sources/page.html\n",
                                                 encoding="utf-8")
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1", "exclusions": [], "hosts": HOSTS}),
                                           encoding="utf-8")
        repo = self.run / "repo"
        (repo / "src").mkdir(parents=True)
        (repo / "docs" / "deep").mkdir(parents=True)
        self.files = {
            "README.md": b"# Acme\n\nWe build houses.\nLicensed under MIT.\n",
            "src/main.go": b"package main\n\nfunc main() {\n\tprintln(\"hello  world\")\n}\n",
            "docs/guide.md": b"Guide\n> quoted line\nInstall with acme install.\n",
            "docs/deep/notes.md": b"deep notes here\n",
            "crlf.txt": b"one\r\ntwo\r\nthree\r\n",
            "cr.txt": b"alpha\rbeta\rgamma\n",
            "copy.html": PAGE,  # the bytes of a saved page: G3 reads it as that page
            "bin.dat": b"MIT\x00\x01\x02 binary",
            "big.txt": "".join(f"line {n} of the big file with some words\n" for n in range(1, 1001)).encode(),
        }
        for rel, data in self.files.items():
            (repo / rel).write_bytes(data)
        self.snap = G.Snapshot(self.run)

    def tools(self, fetcher=None):
        return T.Tools(self.run, fetcher=fetcher)

    def g3(self, ref, quote):
        return G.Snapshot(self.run).check_ref({"ref": ref, "quote": quote})


class RepoRead(Fixture):
    def read(self, path, first=1, last=400):
        return self.tools().run("repo_read", {"path": path, "from": first, "to": last})

    def lines(self, out):
        return [(int(m[1]), m[2]) for m in re.finditer(r"^L(\d+)\| (.*)$", out, re.M)]

    def test_every_line_shown_is_a_quote_g3_finds_there(self):
        for rel in ("README.md", "src/main.go", "docs/guide.md", "crlf.txt", "cr.txt", "copy.html"):
            out = self.read(rel)
            shown = self.lines(out)
            with self.subTest(rel=rel):
                self.assertTrue(shown)
                for n, text in shown:  # a line with no words ("}") is no quote at all, for G3 as for VR-04
                    if G._quote_forms(text):
                        self.assertIsNone(self.g3(f"repo/{rel}#L{n}", text), f"{rel} L{n}: {text!r}")

    def test_the_header_and_numbers(self):
        out = self.read("README.md")
        self.assertEqual(out.split("\n")[0], "=== repo/README.md (lines 1-4 of 4) ===")
        self.assertEqual(self.lines(out), [(1, "# Acme"), (3, "We build houses."), (4, "Licensed under MIT.")])

    def test_a_range(self):
        out = self.read("big.txt", 10, 12)
        self.assertEqual(out.split("\n")[0], "=== repo/big.txt (lines 10-12 of 1000) ===")
        self.assertEqual([n for n, _ in self.lines(out)], [10, 11, 12])

    def test_g3s_own_line_reading(self):  # no newline translation in a repo file; a saved page's bytes are the page
        self.assertEqual(self.read("cr.txt").split("\n")[0], "=== repo/cr.txt (lines 1-1 of 1) ===")
        self.assertEqual(self.read("crlf.txt").split("\n")[0], "=== repo/crlf.txt (lines 1-3 of 3) ===")
        self.assertEqual(self.lines(self.read("copy.html")), [(1, "We build houses."), (2, "Since 1990.")])

    def test_at_most_400_lines_and_8_kb(self):
        out = self.read("big.txt", 1, 1000)
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        shown = [n for n, _ in self.lines(out)]
        self.assertLessEqual(len(shown), 400)
        self.assertEqual(shown, list(range(1, len(shown) + 1)))
        self.assertEqual(out.split("\n")[-1], f"… continue from L{shown[-1] + 1}")
        out = self.read("big.txt", 1, 400)
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)

    def test_the_last_line_cut_never_splits_a_line(self):
        out = self.read("big.txt", 1, 1000)
        for n, text in self.lines(out):
            self.assertEqual(text, f"line {n} of the big file with some words")

    def test_refusals_name_the_rule_never_the_input(self):
        cases = {"../run.json": "not a plain path under repo/", "./README.md": "not a plain path under repo/",
                 "src//main.go": "not a plain path under repo/", "/etc/passwd": "not a plain path under repo/",
                 "": "not a plain path under repo/", "src": "no such file", "nope.md": "no such file",
                 "src/../README.md": "not a plain path under repo/"}
        for path, why in cases.items():
            with self.subTest(path=path):
                out = self.read(path)
                self.assertIn(why, out)
                self.assertEqual(len(out.split("\n")), 1)
        os.symlink(self.run / "run.json", self.run / "repo" / "link.md")
        self.assertIn("not a plain path under repo/", self.read("link.md"))
        self.assertEqual(self.read("README.md", 0, 3), "repo_read: from starts at 1")
        self.assertEqual(self.read("README.md", 3, 2), "repo_read: to is before from")
        self.assertEqual(self.read("README.md", 5, 9), "repo_read: the file has 4 lines")
        self.assertNotIn("SECRET", self.read("SECRET-INJECTION.md"))

    def test_a_symlink_loop_is_not_a_plain_path(self):
    # a symlink loop: Python 3.12's Path.resolve() raised RuntimeError on it, which nothing caught
        os.symlink("loop.md", self.run / "repo" / "loop.md")
        self.assertEqual(self.read("loop.md"), "repo_read: not a plain path under repo/")

    def test_no_repository(self):
        os.rename(self.run / "repo", self.run / "elsewhere")
        self.assertEqual(self.read("README.md"), "repo_read: no repository for this run")


class Inputs(Fixture):
    def test_a_wrong_input_is_one_line_naming_the_rule(self):
        tools = self.tools(FakeFetcher({}))
        cases = [("repo_read", {"path": "README.md", "from": 1}), ("repo_read", {"path": "README.md", "from": "1", "to": 2}),
                 ("repo_read", {"path": "README.md", "from": True, "to": 2}),
                 ("repo_read", {"path": 3, "from": 1, "to": 2}),
                 ("repo_read", {"path": "README.md", "from": 1, "to": 2, "extra": "SECRET"}),
                 ("repo_grep", {}), ("repo_grep", {"pattern": 3}), ("repo_grep", {"pattern": "x", "path_glob": 3}),
                 ("http_get", {}), ("http_get", {"url": ["SECRET"]}), ("http_get", {"url": "x", "SECRET": 1}),
                 ("repo_read", "SECRET"), ("repo_read", None)]
        for name, tool_input in cases:
            with self.subTest(name=name, tool_input=tool_input):
                out = tools.run(name, tool_input)
                self.assertTrue(out.startswith(f"{name}: "), out)
                self.assertIn("input", out)
                self.assertEqual(len(out.split("\n")), 1)
                self.assertNotIn("SECRET", out)
        self.assertEqual(tools.run("rm_rf", {"path": "/"}), "no such tool (the tools are repo_grep, repo_read, http_get, http_grep)")
        self.assertEqual(tools.run("SECRET", {}), "no such tool (the tools are repo_grep, repo_read, http_get, http_grep)")


class RepoGrep(Fixture):
    def grep(self, pattern, path_glob=None, tools=None):
        tool_input = {"pattern": pattern} if path_glob is None else {"pattern": pattern, "path_glob": path_glob}
        return (tools or self.tools()).run("repo_grep", tool_input)

    def hits(self, out):
        return [(m[1], int(m[2]), m[3]) for m in re.finditer(r"^repo/(.+?)#L(\d+): (.*)$", out, re.M)]

    def test_hits_are_references_g3_finds(self):
        out = self.grep(r"[Hh]ouses|MIT|install|hello|beta|Since")
        found = self.hits(out)
        self.assertTrue(found)
        for rel, n, text in found:
            with self.subTest(rel=rel, n=n):
                self.assertIsNone(self.g3(f"repo/{rel}#L{n}", text), text)

    def test_path_and_line_order_and_the_shown_text(self):
        self.assertEqual(self.hits(self.grep("houses")),  # path order is code-point order: "R" before "c"
                         [("README.md", 3, "We build houses."), ("copy.html", 1, "We build houses.")])
        self.assertEqual(self.hits(self.grep("hello")), [("src/main.go", 4, 'println("hello world")')])

    def test_path_glob(self):
        self.assertEqual({rel for rel, _, _ in self.hits(self.grep("e", "*.md"))},
                         {"README.md", "docs/guide.md", "docs/deep/notes.md"})
        self.assertEqual({rel for rel, _, _ in self.hits(self.grep("e", "docs/*"))},
                         {"docs/guide.md", "docs/deep/notes.md"})  # * crosses folders
        self.assertEqual(self.grep("e", "nothing/*"), "repo_grep: no match")

    def test_a_symlink_loop_is_skipped(self):
    # a symlink loop: Python 3.12's Path.resolve() raised RuntimeError on it, which failed the whole search
        os.symlink("loop.md", self.run / "repo" / "loop.md")
        self.assertEqual(self.hits(self.grep("hello")), [("src/main.go", 4, 'println("hello world")')])

    def test_a_binary_file_is_skipped(self):
        self.assertNotIn("bin.dat", self.grep("MIT"))

    def test_at_most_50_hits_then_how_many_more(self):
        out = self.grep(r"^line \d+ of")
        self.assertEqual(len(self.hits(out)), 50)
        self.assertEqual(out.split("\n")[-1], "(+950 more)")
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)

    def test_a_long_line_is_cut_at_300_characters(self):
        (self.run / "repo" / "long.txt").write_text("needle " + "x" * 1000 + "\n", encoding="utf-8")
        (_, _, text), = self.hits(self.grep("needle"))
        self.assertEqual(len(text), 300)

    def test_no_match(self):
        self.assertEqual(self.grep("zebra"), "repo_grep: no match")

    def test_refused_patterns(self):
        for pattern in ("(a)\\1", "(?P<x>a)(?P=x)", "(?=a)b", "(?!a)b", "(?<=a)b", "(?<!a)b", "(?>ab)", "a++", "a*+",
                        "a?+", "a{2}+", "(", "[z-a]"):
            with self.subTest(pattern=pattern):
                out = self.grep(pattern)
                self.assertTrue(out.startswith("repo_grep: the pattern "), out)
                self.assertNotIn(pattern, out)
        for pattern in (r"\(\?=", "[(?=]", r"\\1", r"a\+\+", "(?:ab)", "(?i)acme"):  # look-alikes, escaped or in a class
            with self.subTest(pattern=pattern):
                self.assertFalse(self.grep(pattern).startswith("repo_grep: the pattern "))

    def test_a_runaway_pattern_is_stopped(self):
        (self.run / "repo" / "trap.txt").write_text("a" * 40 + "b\n", encoding="utf-8")
        with mock.patch.object(T, "GREP_SECONDS", 1):
            started = time.monotonic()
            out = self.grep(r"(a+)+$", "trap.txt")
        self.assertEqual(out, "repo_grep: the search took too long: narrow the pattern or path_glob")
        self.assertLess(time.monotonic() - started, 5)

    def test_no_repository(self):
        os.rename(self.run / "repo", self.run / "elsewhere")
        self.assertEqual(self.grep("x"), "repo_grep: no repository for this run")


class HttpGet(Fixture):
    URL = "https://acme.example/pricing"
    BODY = b"<html><body><h1>Pricing</h1><p>Plans start at 10 EUR a month.</p></body></html>"

    def get(self, tools, url=None):
        return tools.run("http_get", {"url": url or self.URL})

    def fetches(self):
        path = self.run / "tool-fetches.json"
        return json.loads(path.read_text(encoding="utf-8")) if path.exists() else []

    def test_a_new_url_is_fetched_once_saved_and_g3_resolves_it(self):
        fake = FakeFetcher({self.URL: (200, self.BODY)})
        tools = self.tools(fake)
        out = self.get(tools)
        digest = hashlib.sha256(self.BODY).hexdigest()
        self.assertEqual(out.split("\n")[0], f"status 200, sha256 {digest}, {len(self.BODY)} bytes")
        self.assertIn("Plans start at 10 EUR a month.", out)
        self.assertNotIn("<p>", out)  # G3's HTML reading
        self.assertEqual((self.run / "http-bodies" / digest).read_bytes(), self.BODY)
        (entry,) = self.fetches()
        self.assertEqual({k: entry[k] for k in ("url", "status", "sha256", "bytes")},
                         {"url": self.URL, "status": 200, "sha256": digest, "bytes": len(self.BODY)})
        self.assertRegex(entry["fetched_at"], r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$")
        self.assertIsNone(self.g3(f"{self.URL}#200", "Plans start at 10 EUR a month."))
        self.assertEqual(self.get(tools), out)
        self.assertEqual(self.get(self.tools(fake)), out)  # another batch's Tools reads the same file
        self.assertEqual(fake.calls, [self.URL])

    def test_cache_first(self):
        digest = hashlib.sha256(self.BODY).hexdigest()
        (self.run / "http-bodies").mkdir()
        (self.run / "http-bodies" / digest).write_bytes(self.BODY)
        (self.run / "http-cache.json").write_text(json.dumps({self.URL: {"status": 200, "sha256": digest,
                                                                         "bytes": len(self.BODY)}}), encoding="utf-8")
        fake = FakeFetcher({self.URL: (500, b"should not be asked")})
        out = self.get(self.tools(fake))
        self.assertEqual(fake.calls, [])
        self.assertTrue(out.startswith(f"status 200, sha256 {digest}"))
        self.assertEqual(self.fetches(), [])

    def test_two_batches_asking_at_once_make_one_request(self):
        fake = FakeFetcher({self.URL: (200, self.BODY)}, delay=0.3)
        outs = []
        threads = [threading.Thread(target=lambda: outs.append(self.get(self.tools(fake)))) for _ in range(4)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        self.assertEqual(fake.calls, [self.URL])
        self.assertEqual(len(set(outs)), 1)
        self.assertEqual(len(self.fetches()), 1)

    def test_different_urls_append_and_keep_every_entry(self):
        urls = [f"https://acme.example/p{n}" for n in range(6)]
        fake = FakeFetcher({u: (200, u.encode()) for u in urls}, delay=0.05)
        tools = self.tools(fake)
        threads = [threading.Thread(target=self.get, args=(tools, u)) for u in urls]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        self.assertEqual(sorted(e["url"] for e in self.fetches()), sorted(urls))

    def test_an_error_answer_is_recorded_and_never_retried(self):
        fake = FakeFetcher({self.URL: ("error:host-not-found", None)})
        tools = self.tools(fake)
        self.assertEqual(self.get(tools), "status error:host-not-found")
        self.assertEqual(self.get(tools), "status error:host-not-found")
        self.assertEqual(fake.calls, [self.URL])
        (entry,) = self.fetches()
        self.assertEqual(entry["status"], "error:host-not-found")
        self.assertNotIn("sha256", entry)

    def test_a_404_with_a_body(self):
        fake = FakeFetcher({self.URL: (404, b"<h1>404 Not Found</h1>")})
        out = self.get(self.tools(fake))
        self.assertTrue(out.startswith("status 404, sha256 "))
        self.assertIn("404 Not Found", out)
        self.assertIsNone(self.g3(f"{self.URL}#404", "404 Not Found"))

    def test_a_long_body_is_cut_at_8_kb(self):
        body = ("<p>" + "word " * 4000 + "</p>").encode()
        out = self.get(self.tools(FakeFetcher({self.URL: (200, body)})))
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        self.assertEqual(out.split("\n")[-1], "(cut at 8 KB)")

    def test_the_8_kb_cut_falls_at_a_line_boundary(self):  # blind QA holdout: "cut at a line boundary"
        for pad in range(12):  # line lengths that put the 8 KB budget at different places in a line
            tail = "x" * pad
            url = f"https://acme.example/long{pad}"
            body = "".join(f"<p>Paragraph {n} of the long page{tail}.</p>\n" for n in range(1000)).encode()
            out = self.get(self.tools(FakeFetcher({url: (200, body)})), url)
            lines = out.split("\n")
            with self.subTest(pad=pad):
                self.assertEqual(lines[-1], "(cut at 8 KB)")
                self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
                self.assertEqual(lines[1:-1], [f"Paragraph {n} of the long page{tail}." for n in range(len(lines) - 2)])

    def test_a_saved_page_points_at_the_corpus(self):  # review 10 #2: the grader has its lines already; nothing re-read
        out = self.get(self.tools(FakeFetcher({self.URL: (200, PAGE)})))
        digest = hashlib.sha256(PAGE).hexdigest()
        self.assertEqual(out, f"status 200, sha256 {digest}, {len(PAGE)} bytes\n"
                              "this page is saved in the corpus as sources/page.html")
        self.assertIsNone(self.g3(f"{self.URL}#200", "Since 1990."))

    def test_only_the_runs_https_hosts_and_no_request_otherwise(self):
        fake = FakeFetcher({})
        tools = self.tools(fake)
        for url in ("https://evil.example/x", "http://acme.example/x", "https://acme.example.evil.example/x",
                    "https://user:pw@acme.example/x", "ftp://acme.example/x", "not a url", "https:///x",
                    "https://[::1/x"):
            with self.subTest(url=url):
                out = self.get(tools, url)
                self.assertTrue(out.startswith("http_get: "), out)
                self.assertNotIn(url, out)
        self.assertEqual(fake.calls, [])
        self.assertEqual(self.get(tools, "https://evil.example/x"),
                         "http_get: only https URLs on this run's hosts")
        self.get(tools, "https://DOCS.acme.example/guide")
        self.assertEqual(fake.calls, ["https://DOCS.acme.example/guide"])

    def test_the_default_fetcher_is_held_to_the_runs_hosts(self):
        tools = T.Tools(self.run)
        self.assertEqual(tools.fetcher.allowed_hosts, frozenset(HOSTS))


class HttpGrep(Fixture):
    """http_grep {url, pattern}: a regular-expression search over the whole text http_get shows the first 8 KB of."""
    URL = "https://acme.example/big"
    DEEP = 900

    @classmethod
    def big(cls):
        rows = [f"<p>Paragraph {n} of the long page.</p>" for n in range(1, 1001)]
        rows[cls.DEEP - 1] = "<p>The deep NEEDLE sits here, far past 8 KB.</p>"
        return ("<html><body>\n" + "\n".join(rows) + "\n</body></html>\n").encode()

    def grep(self, tools, pattern, url=None):
        return tools.run("http_grep", {"url": url or self.URL, "pattern": pattern})

    def hit_lines(self, out):
        return [line for line in out.split("\n") if re.match(r"L\d+: ", line)]

    def test_a_match_past_8_kb_is_found_with_its_line_number(self):
        body = self.big()
        tools = self.tools(FakeFetcher({self.URL: (200, body)}))
        self.assertNotIn("NEEDLE", tools.run("http_get", {"url": self.URL}))  # http_get never reaches it
        out = self.grep(tools, "NEEDLE")
        digest = hashlib.sha256(body).hexdigest()
        lines = out.split("\n")
        self.assertEqual(lines[0], f"status 200, sha256 {digest}, {len(body)} bytes")
        n = int(re.match(r"L(\d+): ", lines[1])[1])
        self.assertEqual(lines[1], f"L{n}: The deep NEEDLE sits here, far past 8 KB.")
        self.assertEqual(len(lines), 2)
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        self.assertIsNone(self.g3(f"{self.URL}#200", "The deep NEEDLE sits here, far past 8 KB."))
        self.assertEqual(self.snap_line(n), "The deep NEEDLE sits here, far past 8 KB.")

    CUT = "(searched only the first 256 KB of "

    def huge(self, needle_early):
        rows = [f"<p>Row {n} of a page larger than the searched prefix, padded to be long enough.</p>" for n in range(6000)]
        rows[10 if needle_early else 5990] = "<p>The NEEDLE row.</p>"
        body = ("<html><body>\n" + "\n".join(rows) + "\n</body></html>\n").encode()
        self.assertGreater(len(body), T.RENDER_PREFIX)
        return body

    def test_no_match_on_a_page_past_the_prefix_says_the_search_was_cut(self):
        body = self.huge(needle_early=False)
        tools = self.tools(FakeFetcher({self.URL: (200, body)}))
        out = self.grep(tools, "NEEDLE")
        self.assertIn("http_grep: no match", out)
        self.assertIn(f"{self.CUT}{len(body)} bytes", out)

    def test_hits_on_a_page_past_the_prefix_say_the_search_was_cut(self):
        body = self.huge(needle_early=True)
        tools = self.tools(FakeFetcher({self.URL: (200, body)}))
        out = self.grep(tools, "NEEDLE")
        self.assertEqual(len(self.hit_lines(out)), 1, out[:300])
        self.assertIn(f"{self.CUT}{len(body)} bytes", out)
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)

    def test_a_page_inside_the_prefix_says_nothing_of_a_cut(self):
        tools = self.tools(FakeFetcher({self.URL: (200, self.big())}))
        self.assertNotIn(self.CUT, self.grep(tools, "NEEDLE"))
        self.assertNotIn(self.CUT, self.grep(tools, "NO-SUCH-WORD"))

    def snap_line(self, n):
        snap = G.Snapshot(self.run)
        digest = snap.fetches()[self.URL]["sha256"]
        data = (self.run / "http-bodies" / digest).read_bytes()
        return T.C._line_texts(snap.response(self.URL, digest, T._prefix(data))[1])[n]

    def test_one_fetch_per_url_whichever_tool_comes_first(self):
        fake = FakeFetcher({self.URL: (200, self.big())})
        tools = self.tools(fake)
        self.assertIn("NEEDLE", self.grep(tools, "NEEDLE"))
        tools.run("http_get", {"url": self.URL})
        self.assertEqual(fake.calls, [self.URL])
        other = FakeFetcher({self.URL: (200, self.big())})
        fresh = self.tools(other)
        self.assertEqual(fresh.run("http_get", {"url": self.URL}).split("\n")[0].split(",")[0], "status 200")
        self.assertIn("NEEDLE", self.grep(self.tools(other), "NEEDLE"))
        self.assertEqual(other.calls, [])  # already held by the first Tools' run folder

    def test_http_get_after_http_grep_fetches_once(self):
        fake = FakeFetcher({"https://acme.example/two": (200, self.big())})
        tools = self.tools(fake)
        self.grep(tools, "NEEDLE", "https://acme.example/two")
        tools.run("http_get", {"url": "https://acme.example/two"})
        self.assertEqual(fake.calls, ["https://acme.example/two"])

    def test_only_the_runs_https_hosts_and_nothing_is_fetched_otherwise(self):
        fake = FakeFetcher({})
        tools = self.tools(fake)
        for url in ("https://evil.example/x", "http://acme.example/x", "https://acme.example.evil.example/x",
                    "https://user:pw@acme.example/x", "ftp://acme.example/x", "not a url", "https:///x"):
            with self.subTest(url=url):
                self.assertEqual(self.grep(tools, "x", url), "http_grep: only https URLs on this run's hosts")
        self.assertEqual(fake.calls, [])

    def test_refused_patterns_fetch_nothing(self):
        fake = FakeFetcher({self.URL: (200, self.big())})
        tools = self.tools(fake)
        for pattern in ("(a)\\1", "(?P<x>a)(?P=x)", "(?=a)b", "(?!a)b", "(?<=a)b", "(?<!a)b", "(?>ab)", "a++", "a*+",
                        "(", "[z-a]"):
            with self.subTest(pattern=pattern):
                out = self.grep(tools, pattern)
                self.assertTrue(out.startswith("http_grep: the pattern "), out)
                self.assertNotIn(pattern, out)
                self.assertEqual(len(out.split("\n")), 1)
        for pattern in (r"\(\?=", "[(?=]", "(?:Paragraph)", "(?i)needle"):  # look-alikes and allowed forms
            with self.subTest(pattern=pattern):
                self.assertFalse(self.grep(tools, pattern).startswith("http_grep: the pattern "))

    def test_no_match_is_one_line_after_the_status_line(self):
        body = self.big()
        out = self.grep(self.tools(FakeFetcher({self.URL: (200, body)})), "zebra")
        self.assertEqual(out, f"status 200, sha256 {hashlib.sha256(body).hexdigest()}, {len(body)} bytes\n"
                              "http_grep: no match")

    def test_more_than_max_hits_shows_50_and_how_many_were_not_shown(self):
        out = self.grep(self.tools(FakeFetcher({self.URL: (200, self.big())})), r"^Paragraph \d+ of")
        self.assertEqual(len(self.hit_lines(out)), 50)
        self.assertEqual(out.split("\n")[-1], "(+949 more)")  # 999 matching lines: the 1000th is the needle's
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)

    def test_a_hit_is_a_window_of_300_characters_starting_100_before_the_match(self):
        body = ("<p>" + "a" * 150 + "NEEDLE" + "b" * 1000 + "</p>").encode()
        out = self.grep(self.tools(FakeFetcher({self.URL: (200, body)})), "NEEDLE")
        (hit,) = self.hit_lines(out)
        text = hit.split(": ", 1)[1]
        self.assertEqual(text, "a" * 100 + "NEEDLE" + "b" * 194)

    def test_it_searches_the_text_http_get_shows_not_the_markup(self):
        # G3's HTML reading (corpus._line_texts) drops tags, and since #119 script and style text too (locate.Source
        # reads a page as its visible text); http_grep follows it exactly, so neither tool shows the script
        body = b"<html><body>\n<script>\nvar x = 1 // INSCRIPT\n</script>\n<p class=\"MARKUPONLY\">Visible text.</p>\n</body></html>"
        tools = self.tools(FakeFetcher({self.URL: (200, body)}))
        shown = tools.run("http_get", {"url": self.URL})
        self.assertNotIn("INSCRIPT", shown)
        self.assertIn("Visible text.", shown)
        self.assertTrue(self.grep(tools, "INSCRIPT").endswith("http_grep: no match"))
        self.assertTrue(self.grep(tools, "MARKUPONLY").endswith("http_grep: no match"))
        self.assertTrue(self.grep(tools, "<p").endswith("http_grep: no match"))
        self.assertEqual(self.hit_lines(self.grep(tools, "Visible")), ["L5: Visible text."])

    def test_a_status_without_a_body_is_the_status_line_only(self):
        tools = self.tools(FakeFetcher({self.URL: ("error:host-not-found", None)}))
        self.assertEqual(self.grep(tools, "x"), "status error:host-not-found")

    def test_a_404_body_is_searched_as_http_get_shows_it(self):
        tools = self.tools(FakeFetcher({self.URL: (404, b"<h1>404 Not Found</h1>")}))
        out = self.grep(tools, "Not Found")
        self.assertTrue(out.startswith("status 404, sha256 "))
        self.assertEqual(self.hit_lines(out), ["L1: 404 Not Found"])

    def test_a_saved_page_points_at_the_corpus(self):
        out = self.grep(self.tools(FakeFetcher({self.URL: (200, PAGE)})), "houses")
        self.assertEqual(out, f"status 200, sha256 {hashlib.sha256(PAGE).hexdigest()}, {len(PAGE)} bytes\n"
                              "this page is saved in the corpus as sources/page.html")

    def test_a_runaway_pattern_ends_with_a_message_and_does_not_hang(self):
        body = ("<p>" + "a" * 40 + "b</p>").encode()
        tools = self.tools(FakeFetcher({self.URL: (200, body)}))
        with mock.patch.object(T, "GREP_SECONDS", 1):
            started = time.monotonic()
            out = self.grep(tools, r"(a+)+$")
        self.assertEqual(out, "http_grep: the search took too long: narrow the pattern")
        self.assertLess(time.monotonic() - started, 5)

    def test_the_input_rule(self):
        tools = self.tools(FakeFetcher({}))
        for tool_input in ({}, {"url": self.URL}, {"pattern": "x"}, {"url": 3, "pattern": "x"},
                           {"url": self.URL, "pattern": ["x"]}, {"url": self.URL, "pattern": "x", "SECRET": 1}):
            with self.subTest(tool_input=tool_input):
                self.assertEqual(tools.run("http_grep", tool_input),
                                 "http_grep: the input must be {url: text, pattern: text}")


CHILD = """
import json, os, sys, time
toolkit, run, log, urls = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4:]
sys.path.insert(0, toolkit)
import grade_tools

class Fake:
    def get(self, url, **kw):
        fd = os.open(log, os.O_WRONLY | os.O_APPEND | os.O_CREAT)
        os.write(fd, (url + "\\n").encode())
        os.close(fd)
        time.sleep(0.2)
        return {"url": url, "final_url": url, "status": 200, "body": url.encode(), "content_type": "text/plain",
                "headers": {}}

tools = grade_tools.Tools(run, fetcher=Fake())
for url in urls:
    tools.run("http_get", {"url": url})
"""


class ReviewTen(Fixture):
    """argus-claims-qa/review10: processes, sizes, inputs the OS can't take, long lines, plain URLs."""

    def test_two_processes_lose_no_entry_and_fetch_a_url_once(self):  # finding 1
        import subprocess
        import sys
        log, shared = self.run / "fetch-log.txt", "https://acme.example/shared"
        procs = [subprocess.Popen([sys.executable, "-I", "-B", "-c", CHILD, TOOLKIT, str(self.run), str(log), shared]
                                  + [f"https://acme.example/{side}{n}" for n in range(4)])
                 for side in ("a", "b")]
        for p in procs:
            self.assertEqual(p.wait(timeout=60), 0)
        fetched = log.read_text(encoding="utf-8").split()
        self.assertEqual(fetched.count(shared), 1)
        entries = json.loads((self.run / "tool-fetches.json").read_text(encoding="utf-8"))
        self.assertEqual(sorted(e["url"] for e in entries), sorted(set(fetched)))
        self.assertEqual(len(entries), 9)
        for e in entries:
            self.assertIsNone(self.g3(f"{e['url']}#200", e["url"].rsplit("/", 1)[1]))

    def test_a_slow_write_loses_no_entry_between_threads(self):  # finding 6: the collision made certain
        original = T._write

        def slow(*args):
            time.sleep(0.05)
            original(*args)
        urls = [f"https://acme.example/s{n}" for n in range(5)]
        fake = FakeFetcher({u: (200, u.encode()) for u in urls})
        with mock.patch.object(T, "_write", slow):
            threads = [threading.Thread(target=self.tools(fake).run, args=("http_get", {"url": u})) for u in urls]
            for t in threads:
                t.start()
            for t in threads:
                t.join()
        entries = json.loads((self.run / "tool-fetches.json").read_text(encoding="utf-8"))
        self.assertEqual(sorted(e["url"] for e in entries), sorted(urls))

    def test_inputs_the_os_cant_take_are_refused_not_raised(self):  # finding 3
        for path in ("a\x00b", "a\ud800b", "R" * 300, "/".join(["a"] * 2100), "\udce9.md"):
            with self.subTest(path=repr(path[:20])):
                out = self.tools().run("repo_read", {"path": path, "from": 1, "to": 2})
                self.assertEqual(out, "repo_read: not a plain path under repo/")
                self.assertNotIn(str(self.run), out)

    def test_a_name_that_isnt_utf8_is_skipped(self):  # finding 3: git allows any bytes in a name
        (self.run / "repo" / os.fsdecode(b"caf\xe9.md")).write_bytes(b"MIT licensed\n")
        out = self.tools().run("repo_grep", {"pattern": "MIT"})
        self.assertIn("repo/README.md#L4: Licensed under MIT.", out)
        self.assertNotIn("caf", out)
        out.encode("utf-8")  # a result is always text the API can carry

    def test_any_other_failure_says_only_that(self):  # finding 3: exception text can carry the run's path
        for name, method, tool_input in (("repo_read", "_repo_read", {"path": "README.md", "from": 1, "to": 2}),
                                         ("repo_grep", "_repo_grep", {"pattern": "x"}),
                                         ("http_get", "_http_get", {"url": "https://acme.example/x"})):
            with self.subTest(name=name), mock.patch.object(T.Tools, method, side_effect=RuntimeError(str(self.run))), \
                    self.assertLogs("argus_claims.grade_tools", level="WARNING"):
                self.assertEqual(self.tools(FakeFetcher({})).run(name, tool_input), f"{name}: the tool failed")

    def test_a_file_over_the_size_limit(self):  # finding 2
        with mock.patch.object(T, "READ_MAX", 1000):
            out = self.tools().run("repo_read", {"path": "big.txt", "from": 1, "to": 3})
            self.assertEqual(out, "repo_read: the file is 0.0 MB; the tools read files up to 0.0 MB")
            out = self.tools().run("repo_grep", {"pattern": "line|houses"})
        self.assertNotIn("big.txt", out)
        self.assertIn("repo/README.md#L3: We build houses.", out)
        self.assertEqual(out.split("\n")[-1], "(1 file over 0.0 MB not searched)")
        self.assertEqual(T.READ_MAX, 4 * 1024 * 1024)

    def test_a_file_read_again_is_not_rendered_again(self):  # finding 2: G3's reading is costly
        tools = self.tools()
        with mock.patch.object(T.C, "_line_texts", wraps=T.C._line_texts) as rendered:
            tools.run("repo_read", {"path": "big.txt", "from": 1, "to": 3})
            tools.run("repo_read", {"path": "big.txt", "from": 7, "to": 9})
            self.tools().run("repo_read", {"path": "big.txt", "from": 1, "to": 3})
            self.assertEqual(rendered.call_count, 1)
            (self.run / "repo" / "big.txt").write_bytes(b"changed\n")
            self.assertIn("L1| changed", tools.run("repo_read", {"path": "big.txt", "from": 1, "to": 3}))
            self.assertEqual(rendered.call_count, 2)

    def test_grep_stops_in_time_and_says_so(self):  # finding 2
        with mock.patch.object(T, "GREP_SOFT", 0):
            out = self.tools().run("repo_grep", {"pattern": "houses"})
        self.assertEqual(out, "repo_grep: no match\n(searched 0 of 9 files in time: give path_glob to search the rest)")
        self.assertEqual((T.GREP_SOFT, T.GREP_SECONDS), (6, 10))  # a 4 MB file started at 6 s ends before the kill

    def test_a_line_longer_than_8_kb_is_shown_cut(self):  # finding 4
        words = " ".join(f"word{n}" for n in range(3000))
        (self.run / "repo" / "package.json").write_text(words + "\n", encoding="utf-8")
        out = self.tools().run("repo_read", {"path": "package.json", "from": 1, "to": 1})
        head, line, note = out.split("\n")
        self.assertEqual(head, "=== repo/package.json (lines 1-1 of 1) ===")
        self.assertTrue(line.startswith("L1| word0 word1 word2"))
        self.assertEqual(note, "… L1 goes on past 8 KB: quote from what's shown")
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        self.assertIsNone(self.g3("repo/package.json#L1", line[4:][:200]))

    def test_a_grep_hit_shows_the_match(self):  # finding 4
        (self.run / "repo" / "wide.txt").write_text("x" * 1000 + " the needle words " + "y" * 1000 + "\n",
                                                   encoding="utf-8")
        out = self.tools().run("repo_grep", {"pattern": "needle", "path_glob": "wide.txt"})
        text = out.split(": ", 1)[1]
        self.assertEqual(len(text), 300)
        self.assertTrue(text.startswith("x" * 95 + " the needle words "))  # 100 characters before "needle"

    def test_only_a_url_written_as_a_reference_cites_it(self):  # finding 5
        fake = FakeFetcher({})
        tools = self.tools(fake)
        for url in ("HTTPS://acme.example/x", "Https://acme.example/x", "https://acme.example/a\tb",
                    "https://acme.example/a b", "https://acme.example/​x", "https://acme.example/x\n",
                    " https://acme.example/x"):
            with self.subTest(url=repr(url)):
                self.assertEqual(tools.run("http_get", {"url": url}), "http_get: only https URLs on this run's hosts")
        self.assertEqual(fake.calls, [])

    def test_a_crash_between_write_and_rename_leaves_http_bodies_clean(self):  # review 10 round 2, #07
        fake = FakeFetcher({HttpGet.URL: (200, HttpGet.BODY)})
        with mock.patch.object(T.os, "replace", side_effect=OSError("killed")), \
                self.assertLogs("argus_claims.grade_tools", level="WARNING"):
            self.assertEqual(self.tools(fake).run("http_get", {"url": HttpGet.URL}), "http_get: the tool failed")
        bodies = self.run / "http-bodies"  # a killed process never comes back to rename its temp file
        self.assertTrue(all(re.fullmatch(r"[0-9a-f]{64}", p.name) for p in bodies.iterdir()) if bodies.exists()
                        else True, sorted(p.name for p in bodies.iterdir()) if bodies.exists() else [])
        out = self.tools(fake).run("http_get", {"url": HttpGet.URL})
        self.assertTrue(out.startswith("status 200, sha256 "))
        names = [p.name for p in (self.run / "http-bodies").iterdir()]
        self.assertEqual(names, [hashlib.sha256(HttpGet.BODY).hexdigest()])
        self.assertEqual(G._bodies_match(self.run), (True, "bodies that don't match their hash []"))
        self.assertEqual(sorted(p.name for p in self.run.iterdir() if p.name.startswith(".tool-fetches")), [])

    def test_a_failure_is_logged_for_the_operator(self):  # review 10 round 2: no trace otherwise
        with mock.patch.object(T.Tools, "_repo_read", side_effect=RuntimeError("boom")):
            with self.assertLogs("argus_claims.grade_tools", level="WARNING") as logs:
                self.tools().run("repo_read", {"path": "README.md", "from": 1, "to": 2})
        self.assertIn("repo_read failed", logs.output[0])

    def test_every_line_shown_from_a_cut_body_passes_g3(self):  # review 10 round 2, #08 and #09
        url = HttpGet.URL
        bodies = {
            "one line, no newline": ("<p>" + " ".join(f"word{n}" for n in range(4000)) + "</p>").encode(),
            "plain text, no newline": " ".join(f"token{n}" for n in range(4000)).encode(),
            "a tag across the cut": ("<p>Our menu</p>\n" + "<i></i>\n" * 241 + '<a href="/menu"\n'  # cut at 2000
                                     'title="Fish &amp; Chips"\ndata-x="1"\nclass="x">Menu</a>\n'
                                     + "<p>more</p>\n" * 50).encode(),
        }
        for name, body in bodies.items():
            with self.subTest(body=name):
                tmp = tempfile.TemporaryDirectory()
                self.addCleanup(tmp.cleanup)
                run = pathlib.Path(tmp.name)
                for f in ("run.json", "sources.sha256"):
                    (run / f).write_bytes((self.run / f).read_bytes())
                (run / "sources").mkdir()
                (run / "sources" / "page.html").write_bytes(PAGE)
                with mock.patch.object(T, "RENDER_PREFIX", 2000):
                    out = T.Tools(run, fetcher=FakeFetcher({url: (200, body)})).run("http_get", {"url": url})
                shown = [line for line in out.split("\n")[1:] if line != "(cut at 8 KB)"]
                self.assertTrue(any(G._quote_forms(line) for line in shown), out[:200])
                for line in shown:
                    if G._quote_forms(line):
                        self.assertIsNone(G.Snapshot(run).check_ref({"ref": f"{url}#200", "quote": line}), line)
                self.assertNotIn("title=", out)

    def test_a_long_body_is_read_from_its_start_only(self):  # finding 2: 256 KB, G3's own lines
        body = "".join(f"<p>paragraph {n} says something</p>\n" for n in range(400)).encode()
        with mock.patch.object(T, "RENDER_PREFIX", 2000):
            out = self.tools(FakeFetcher({HttpGet.URL: (200, body)})).run("http_get", {"url": HttpGet.URL})
        shown = out.split("\n")[1:]
        self.assertIn("paragraph 0 says something", shown[0])
        self.assertTrue(all("paragraph 60 " not in s for s in shown))  # past the 2000-byte prefix
        for n in range(5):
            self.assertIsNone(self.g3(f"{HttpGet.URL}#200", f"paragraph {n} says something"))
        self.assertEqual(T.RENDER_PREFIX, 256 * 1024)


class RoundNineteen(Fixture):
    """Mutation round 19: exact texts, boundaries, the cache, the child process, URL and display edges."""
    READ_RULE = "repo_read: the input must be {path: text, from: whole number, to: whole number}"

    def renders(self):
        return mock.patch.object(T.C, "_line_texts", wraps=T.C._line_texts)

    # --- the rules a wrong input is told, word for word --------------------------------------------------------------
    def test_the_input_rules_word_for_word(self):
        tools = self.tools(FakeFetcher({}))
        for tool_input in ({"from": 1, "to": 2}, {"path": "README.md", "to": 2}, {"path": "README.md", "from": 1}):
            self.assertEqual(tools.run("repo_read", tool_input), self.READ_RULE)
        self.assertEqual(tools.run("repo_grep", {"path_glob": "x"}),
                         "repo_grep: the input must be {pattern: text, path_glob?: text}")
        self.assertEqual(tools.run("http_get", {"uri": "x"}), "http_get: the input must be {url: text}")

    # --- regex refusals ----------------------------------------------------------------------------------------------
    def test_every_forbidden_form_wherever_it_sits(self):
        refused = "repo_grep: the pattern uses a backreference, lookaround, atomic group or possessive repeat"
        for pattern in ("(a)(?(1)b|c)", "(x(?=a))", "x|(?=a)", "(?:a|(b)\\1)", "((?<!a)b)", "(?:x(?>ab))", "(a+)++",
                        "x(?:y|(?!z))", "[a](?<=a)"):
            with self.subTest(pattern=pattern):
                self.assertEqual(self.tools().run("repo_grep", {"pattern": pattern}), refused)

    def test_patterns_that_dont_compile(self):
        for pattern in ("(", "[z-a]", "(?<=a+)b", "(" * 400 + "a" + ")" * 400, "a{99999999999}", "(?u)(?a)x"):
            with self.subTest(pattern=pattern[:20]):
                self.assertEqual(self.tools().run("repo_grep", {"pattern": pattern}),
                                 "repo_grep: the pattern doesn't compile")

    # --- repo_read ---------------------------------------------------------------------------------------------------
    def test_at_most_400_lines(self):
        (self.run / "repo" / "many.txt").write_text("x\n" * 500, encoding="utf-8")
        out = self.tools().run("repo_read", {"path": "many.txt", "from": 1, "to": 500})
        lines = out.split("\n")
        self.assertEqual(lines[0], "=== repo/many.txt (lines 1-400 of 500) ===")
        self.assertEqual(lines[1:-1], [f"L{n}| x" for n in range(1, 401)])
        self.assertEqual(lines[-1], "… continue from L401")

    def test_the_size_limit_boundary_and_message(self):
        (self.run / "repo" / "edge.txt").write_bytes(b"x" * 99 + b"\n")  # exactly 100 bytes
        (self.run / "repo" / "over.txt").write_bytes(b"x" * 100 + b"\n")
        (self.run / "repo" / "mb.txt").write_bytes(b"x\n" * 550503)  # 1,101,006 bytes: 1.05 MB
        with mock.patch.object(T, "READ_MAX", 100):
            self.assertEqual(self.tools().run("repo_read", {"path": "edge.txt", "from": 1, "to": 1}),
                             "=== repo/edge.txt (lines 1-1 of 1) ===\nL1| " + "x" * 99)
            self.assertEqual(self.tools().run("repo_read", {"path": "over.txt", "from": 1, "to": 1}),
                             "repo_read: the file is 0.0 MB; the tools read files up to 0.0 MB")
            self.assertEqual(self.tools().run("repo_read", {"path": "mb.txt", "from": 1, "to": 1}),
                             "repo_read: the file is 1.1 MB; the tools read files up to 0.0 MB")
            grep = self.tools().run("repo_grep", {"pattern": "^x+$", "path_glob": "*.txt"})
        self.assertIn("repo/edge.txt#L1: " + "x" * 99, grep)
        self.assertNotIn("over.txt", grep)
        self.assertEqual(grep.split("\n")[-1], "(3 files over 0.0 MB not searched)")  # big, over, mb

    def test_refusal_texts_word_for_word(self):
        self.assertEqual(self.tools().run("repo_read", {"path": "nope.md", "from": 1, "to": 2}), "repo_read: no such file")
        self.assertEqual(self.tools().run("repo_read", {"path": "../x", "from": 1, "to": 2}),
                         "repo_read: not a plain path under repo/")

    def test_as_many_lines_as_fit_in_8_kb_counted_in_bytes(self):
        for ch in ("a", "é", "株"):  # 1, 2 and 3 bytes a character
            (self.run / "repo" / "wide.txt").write_text((ch * 37 + "\n") * 600, encoding="utf-8")
            out = self.tools().run("repo_read", {"path": "wide.txt", "from": 1, "to": 400})
            body = out.split("\n")
            cont = body.pop()
            shown = len(body) - 1
            line = f"L{shown + 1}| {ch * 37}"
            header = f"=== repo/wide.txt (lines 1-400 of 600) ==="
            with self.subTest(ch=ch):
                self.assertEqual(cont, f"… continue from L{shown + 1}")
                self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
                used = len(header.encode()) + sum(len(l.encode()) + 1 for l in body[1:])
                self.assertGreater(used + 1 + len(line.encode()) + len("\n… continue from L600".encode()), LIMIT)

    def test_one_long_line_fills_the_budget_exactly(self):
        (self.run / "repo" / "one.txt").write_text("y" * 20000 + "\n", encoding="utf-8")
        out = self.tools().run("repo_read", {"path": "one.txt", "from": 1, "to": 1})
        self.assertEqual(len(out.encode("utf-8")), LIMIT - len("\n… continue from L1".encode("utf-8")))

    def test_a_cached_reading_answers_the_same(self):
        tools = self.tools()
        first = tools.run("repo_read", {"path": "README.md", "from": 1, "to": 4})
        self.assertEqual(tools.run("repo_read", {"path": "README.md", "from": 1, "to": 4}), first)
        self.assertTrue(first.startswith("=== repo/README.md"))

    # --- the reading cache -------------------------------------------------------------------------------------------
    def test_the_cache_keeps_the_32_last_used(self):
        for n in range(34):
            (self.run / "repo" / f"f{n:02d}.txt").write_text(f"file {n}\n", encoding="utf-8")
        T._READINGS.clear()
        tools = self.tools()

        def read(n):
            return tools.run("repo_read", {"path": f"f{n:02d}.txt", "from": 1, "to": 1})
        with self.renders() as rendered:
            for n in range(32):
                read(n)
            read(0)  # used again: now the newest
            read(32)  # evicts f01, the least recently used
            self.assertEqual(rendered.call_count, 33)
            read(0)
            self.assertEqual(rendered.call_count, 33)
            read(1)
            self.assertEqual(rendered.call_count, 34)
            read(32)
            self.assertEqual(rendered.call_count, 34)
        self.assertEqual(len(T._READINGS), 32)

    def test_a_rewrite_is_seen_by_size_or_by_mtime(self):
        path = self.run / "repo" / "README.md"
        tools = self.tools()
        tools.run("repo_read", {"path": "README.md", "from": 1, "to": 1})
        stat = path.stat()
        path.write_bytes(b"# Acmf\n\nWe build houses.\nLicensed under MIT.\n")  # same size
        os.utime(path, ns=(stat.st_atime_ns, stat.st_mtime_ns + 10 ** 9))
        self.assertIn("L1| # Acmf", tools.run("repo_read", {"path": "README.md", "from": 1, "to": 1}))
        stat = path.stat()
        path.write_bytes(b"# Acmeee\n\nWe build houses.\nLicensed under MIT.\n")  # same mtime, new size
        os.utime(path, ns=(stat.st_atime_ns, stat.st_mtime_ns))
        self.assertIn("L1| # Acmeee", tools.run("repo_read", {"path": "README.md", "from": 1, "to": 1}))

    def test_the_cache_is_keyed_by_the_rules_not_their_key_order(self):
        rule = {"kind": "markers", "files": "guide.md", "start": "quoted", "end": "Install"}
        (self.run / "run.json").write_text(json.dumps({"exclusions": [], "hosts": HOSTS}), encoding="utf-8")
        plain = self.tools().run("repo_read", {"path": "docs/guide.md", "from": 1, "to": 3})
        (self.run / "run.json").write_text(json.dumps({"exclusions": [rule], "hosts": HOSTS}), encoding="utf-8")
        ruled = self.tools().run("repo_read", {"path": "docs/guide.md", "from": 1, "to": 3})
        self.assertNotEqual(plain, ruled)
        reordered = dict(reversed(list(rule.items())))
        (self.run / "run.json").write_text(json.dumps({"exclusions": [reordered], "hosts": HOSTS}), encoding="utf-8")
        with self.renders() as rendered:
            self.assertEqual(self.tools().run("repo_read", {"path": "docs/guide.md", "from": 1, "to": 3}), ruled)
            self.assertEqual(rendered.call_count, 0)

    def test_a_rule_locate_refuses_is_refused_when_the_tools_are_made(self):  # round 19: grep said "no match"
        (self.run / "run.json").write_text(json.dumps({"exclusions": [{"kind": "markers", "files": "x"}],
                                                       "hosts": HOSTS}), encoding="utf-8")
        with self.assertRaises(T.C.Refused) as e:
            self.tools()
        self.assertEqual(e.exception.code, "BAD_EXCLUSIONS")

    # --- repo_grep ---------------------------------------------------------------------------------------------------
    def test_grep_fits_8_kb_with_its_notes(self):
        for n in range(80):
            (self.run / "repo" / f"w{n:02d}.txt").write_text("hit " + "z" * 500 + "\n", encoding="utf-8")
        for n in range(5):
            (self.run / "repo" / f"zbig{n}.txt").write_text("hit " + "z" * 2000 + "\n", encoding="utf-8")
        with mock.patch.object(T, "READ_MAX", 1000):
            out = self.tools().run("repo_grep", {"pattern": "^hit"})
        lines = out.split("\n")
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        self.assertEqual(lines[-1], "(6 files over 0.0 MB not searched)")  # the five, and the fixture's big.txt
        hits = [l for l in lines if l.startswith("repo/")]
        self.assertEqual(lines[-2], f"(+{80 - len(hits)} more)")
        nxt = f"repo/w{len(hits):02d}.txt#L1: " + ("hit " + "z" * 500)[:300]
        used = sum(len(l.encode()) + 1 for l in hits) + len(f"(+{80} more)".encode()) + len(lines[-1].encode()) + 1
        self.assertGreater(used + len(nxt.encode()) + 1, LIMIT)
        for n in range(5):
            (self.run / "repo" / f"zbig{n}.txt").unlink()
        out_all = self.tools().run("repo_grep", {"pattern": "^hit"})
        lines = out_all.split("\n")
        hits = [l for l in lines if l.startswith("repo/")]
        self.assertLessEqual(len(out_all.encode("utf-8")), LIMIT)
        self.assertEqual(lines[-1], f"(+{80 - len(hits)} more)")
        nxt = f"repo/w{len(hits):02d}.txt#L1: " + ("hit " + "z" * 500)[:300]
        used = sum(len(l.encode()) + 1 for l in hits) + len(f"(+{80} more)".encode())
        self.assertGreater(used + len(nxt.encode()) + 1, LIMIT)

    def test_a_nul_only_in_the_first_8_kb_skips_a_file(self):
        (self.run / "repo" / "nul8191.txt").write_bytes(b"a" * 8191 + b"\x00" + b"\nfindme\n")
        (self.run / "repo" / "nul8192.txt").write_bytes(b"a" * 8192 + b"\x00" + b"\nfindme\n")
        out = self.tools().run("repo_grep", {"pattern": "findme"})
        self.assertNotIn("nul8191", out)
        self.assertIn("repo/nul8192.txt#L2: findme", out)

    def test_files_it_cant_read_are_passed_over(self):
        secret = self.run / "repo" / "secret.md"
        secret.write_text("We build secrets.\n", encoding="utf-8")
        secret.chmod(0)
        locked = self.run / "repo" / "locked"
        locked.mkdir()
        (locked / "inside.md").write_text("We build inside.\n", encoding="utf-8")
        locked.chmod(0o444)
        os.symlink(self.run / "run.json", self.run / "repo" / "link.md")
        self.addCleanup(locked.chmod, 0o755)
        self.addCleanup(secret.chmod, 0o644)
        out = self.tools().run("repo_grep", {"pattern": "We build"})
        self.assertEqual(self.hits(out) if hasattr(self, "hits") else [l.split(":")[0] for l in out.split("\n")],
                         ["repo/README.md#L3", "repo/copy.html#L1"])

    def test_a_failed_child_is_the_tool_failing(self):
        done = T.subprocess.CompletedProcess([], 1, stdout=json.dumps({"hits": [["README.md", 3, "x"]], "total": 1,
                                                                       "searched": 1, "files": 1, "oversize": 0}),
                                             stderr="Traceback")
        with mock.patch.object(T.subprocess, "run", return_value=done):
            self.assertEqual(self.tools().run("repo_grep", {"pattern": "x"}), "repo_grep: the tool failed")

    def test_the_child_ignores_the_working_folder_and_writes_no_bytecode(self):
        import shutil
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        copy = pathlib.Path(tmp.name) / "toolkit"
        shutil.copytree(TOOLKIT, copy, ignore=shutil.ignore_patterns("__pycache__", "tests"))
        # this process writes no bytecode of its own, however the suite is run (-B or not): the check is the child's
        no_bytecode = mock.patch.object(sys, "dont_write_bytecode", True)
        no_bytecode.start()
        self.addCleanup(no_bytecode.stop)
        spec = importlib.util.spec_from_file_location("grade_tools_copy", copy / "grade_tools.py")
        fresh = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(fresh)
        trap = pathlib.Path(tmp.name) / "cwd"
        trap.mkdir()
        (trap / "json.py").write_text("raise SystemExit(3)\n", encoding="utf-8")
        here = os.getcwd()
        os.chdir(trap)
        self.addCleanup(os.chdir, here)
        out = fresh.Tools(self.run).run("repo_grep", {"pattern": "houses"})
        self.assertIn("repo/README.md#L3: We build houses.", out)
        self.assertFalse((copy / "__pycache__").exists())

    # --- http_get ----------------------------------------------------------------------------------------------------
    def test_more_urls_that_cant_be_cited_and_the_port(self):
        fake = FakeFetcher({"https://acme.example:443/x": (200, b"ok")})
        tools = self.tools(fake)
        for url in ("https://acme.example/a b", "https://acme.example/a b", "https://acme.example:444/x",
                    "https://[::1/x", "https://acme.example:0/x"):
            with self.subTest(url=repr(url)):
                self.assertEqual(tools.run("http_get", {"url": url}), "http_get: only https URLs on this run's hosts")
        self.assertTrue(tools.run("http_get", {"url": "https://acme.example:443/x"}).startswith("status 200"))
        self.assertEqual(fake.calls, ["https://acme.example:443/x"])
        self.assertTrue(list((self.run / ".locks").glob("url-*.lock")))
        self.assertTrue((self.run / ".locks" / "tool-fetches.lock").exists())

    def test_an_entry_whose_body_is_gone_shows_its_status(self):
        (self.run / "tool-fetches.json").write_text(json.dumps([{"url": HttpGet.URL, "status": 200, "sha256": "ab" * 32,
                                                                 "bytes": 3}]), encoding="utf-8")
        self.assertEqual(self.tools(FakeFetcher({})).run("http_get", {"url": HttpGet.URL}), "status 200")

    def test_a_status_is_never_longer_than_its_place(self):  # round 19: a 9 KB status broke the 8 KB rule
        (self.run / "tool-fetches.json").write_text(json.dumps([{"url": HttpGet.URL, "status": "e" * 9000}]),
                                                    encoding="utf-8")
        out = self.tools(FakeFetcher({})).run("http_get", {"url": HttpGet.URL})
        self.assertEqual(out, "status " + "e" * 100)

    def test_a_page_that_fits_has_no_cut_mark_and_its_lines_as_read(self):
        body = b"<h1>Pricing</h1>\n<p>Plans start at 10 EUR.</p>\n<p>Support included.</p>\n"
        out = self.tools(FakeFetcher({HttpGet.URL: (200, body)})).run("http_get", {"url": HttpGet.URL})
        self.assertEqual(out.split("\n", 1)[1], "Pricing\nPlans start at 10 EUR.\nSupport included.")

    def test_the_8_kb_boundary_and_a_cut_through_multibyte_text(self):
        head = len(f"status 200, sha256 {'0' * 64}, ".encode())
        for extra in (0, 1):
            text = "w" * (LIMIT - head - len(str(LIMIT)) - len(" bytes\n") - extra - 9)
            body = f"<p>{text}</p>".encode()
            out = self.tools(FakeFetcher({f"{HttpGet.URL}{extra}": (200, body)})).run(
                "http_get", {"url": f"{HttpGet.URL}{extra}"})
            self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
        body = ("<p>" + "é" * 9000 + "</p>").encode()
        out = self.tools(FakeFetcher({HttpGet.URL: (200, body)})).run("http_get", {"url": HttpGet.URL})
        self.assertEqual(out.split("\n")[-1], "(cut at 8 KB)")
        self.assertGreaterEqual(len(out.encode("utf-8")), LIMIT - 2)
        self.assertLessEqual(len(out.encode("utf-8")), LIMIT)

    def test_the_prefix_window_word_for_word(self):
        with mock.patch.object(T, "RENDER_PREFIX", 20):
            for data, want in ((b"<p>short</p>", b"<p>short</p>"),  # within the window: all of it
                               (b"x" * 20, b"x" * 20),  # exactly the window
                               (b"<p>hi</p><a href='/m' title=x>z</a>", b"<p>hi</p>"),  # inside a tag: before it
                               (b"<p>one two three four five</p>", b"<p>one two three"),  # after the last tag: a space
                               (b"<p>a</p><b>bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", b"<p>a</p><b>"),  # no space after: the tag
                               (b"one two three four five six", b"one two three four"),  # no tag: the last space
                               (b"abcdefghijklmnopqrstuvwxyz", b"abcdefghijklmnopqrst")):  # neither: the whole window
                with self.subTest(data=data):
                    self.assertEqual(T._prefix(data), want)

    def test_without_fcntl_threads_are_still_ordered(self):  # Windows: one process per run
        urls = [f"https://acme.example/n{n}" for n in range(4)]
        fake = FakeFetcher({u: (200, u.encode()) for u in urls}, delay=0.05)
        with mock.patch.object(T, "fcntl", None):
            threads = [threading.Thread(target=self.tools(fake).run, args=("http_get", {"url": u}))
                       for u in urls + urls]
            for t in threads:
                t.start()
            for t in threads:
                t.join()
        self.assertEqual(sorted(fake.calls), sorted(urls))
        entries = json.loads((self.run / "tool-fetches.json").read_text(encoding="utf-8"))
        self.assertEqual(sorted(e["url"] for e in entries), sorted(urls))


class RoundTwenty(Fixture):
    """Mutation round 20: exact 8 KB fits, the prefix's edges, the import fallback, the rule and sources checks."""

    def body_tools(self, answers):
        return self.tools(FakeFetcher(answers))

    # --- the run's own files, checked when the tools are made ---------------------------------------------------------
    def test_rules_that_fail_only_on_their_own_text_are_refused(self):
        for rules in ([{"kind": "markers", "start": "X", "end": 5}], [{"kind": "heading", "start_prefix": "#"}],
                      [{"kind": "nonsense"}], ["not a rule"], [{"kind": "markers", "start": 7, "end": "y"}]):
            (self.run / "run.json").write_text(json.dumps({"exclusions": rules, "hosts": HOSTS}), encoding="utf-8")
            with self.subTest(rules=rules):
                with self.assertRaises(T.C.Refused) as e:
                    self.tools()
                self.assertEqual(e.exception.code, "BAD_EXCLUSIONS")
        good = [{"kind": "markers", "files": "guide.md", "start": "quoted", "end": "Install"},
                {"kind": "heading", "files": "*.md", "start_prefix": "## Claims", "end_before_prefix": "## "}]
        (self.run / "run.json").write_text(json.dumps({"exclusions": good, "hosts": HOSTS}), encoding="utf-8")
        self.assertEqual(self.tools().rules, good)

    def test_a_malformed_sources_list_is_refused(self):  # round 20: Snapshot.pages raised on every read
        (self.run / "sources.sha256").write_text("only-one-field\n", encoding="utf-8")
        with self.assertRaises(T.C.Refused) as e:
            self.tools()
        self.assertEqual(e.exception.code, "SOURCES_UNLISTED")

    # --- the import fallback ------------------------------------------------------------------------------------------
    def test_without_the_fcntl_module_http_get_still_answers(self):
        with mock.patch.dict(sys.modules, {"fcntl": None}):
            spec = importlib.util.spec_from_file_location("grade_tools_nofcntl", os.path.join(TOOLKIT, "grade_tools.py"))
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
        self.assertIsNone(module.fcntl)
        out = module.Tools(self.run, fetcher=FakeFetcher({HttpGet.URL: (200, HttpGet.BODY)})).run(
            "http_get", {"url": HttpGet.URL})
        self.assertTrue(out.startswith("status 200, sha256 "), out)
        self.assertIn("Plans start at 10 EUR a month.", out)

    # --- the prefix window --------------------------------------------------------------------------------------------
    def test_more_prefix_edges(self):
        with mock.patch.object(T, "RENDER_PREFIX", 20):
            self.assertEqual(T._prefix(b"alpha beta gamma xyz"), b"alpha beta gamma xyz")  # exactly the window
            self.assertEqual(T._prefix(b">" + b"a" * 30), b">")  # the only tag end is the first byte
        self.assertEqual(T._prefix(b"Plans start at 10 EUR"), b"Plans start at 10 EUR")

    def test_a_one_character_first_line_then_a_line_too_long(self):
        body = ("<p>a</p>\n<p>" + "b" * 9000 + "</p>").encode()
        out = self.body_tools({HttpGet.URL: (200, body)}).run("http_get", {"url": HttpGet.URL})
        self.assertEqual(out.split("\n")[1:], ["a", "(cut at 8 KB)"])

    # --- exact 8 KB fits ----------------------------------------------------------------------------------------------
    def test_http_get_at_exactly_8_kb_and_one_byte_over(self):
        # "status 200, sha256 <64>, <k> bytes" + "\n" + k characters: 8,192 bytes when k + digits(k) = 8,100
        exact = self.body_tools({f"{HttpGet.URL}a": (200, b"w" * 8096)}).run("http_get", {"url": f"{HttpGet.URL}a"})
        self.assertEqual(len(exact.encode("utf-8")), LIMIT)
        self.assertNotIn("(cut at 8 KB)", exact)
        over = self.body_tools({f"{HttpGet.URL}b": (200, b"w" * 8097)}).run("http_get", {"url": f"{HttpGet.URL}b"})
        self.assertEqual(over.split("\n")[-1], "(cut at 8 KB)")
        self.assertLessEqual(len(over.encode("utf-8")), LIMIT)
        self.assertGreaterEqual(len(over.encode("utf-8")), LIMIT - 1)

    def test_http_get_keeps_every_whole_line_that_fits(self):
        for pad in range(40):  # some lengths put the budget right after a newline
            url = f"https://acme.example/fit{pad}"
            body = "".join(f"<p>line {n:04d} {'y' * pad}</p>\n" for n in range(2000)).encode()
            out = self.body_tools({url: (200, body)}).run("http_get", {"url": url})
            lines = out.split("\n")
            nxt = f"line {len(lines) - 2:04d} {'y' * pad}"
            with self.subTest(pad=pad):
                self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
                self.assertGreater(len(out.encode("utf-8")) + len(nxt.encode("utf-8")) + 1, LIMIT)

    def test_repo_read_takes_every_line_that_fits_at_every_length(self):
        for pad in range(200):  # dense enough to meet exact fits
            (self.run / "repo" / "fit.txt").write_text("".join(f"{n:04d} {'q' * pad}\n" for n in range(600)),
                                                       encoding="utf-8")
            out = self.tools().run("repo_read", {"path": "fit.txt", "from": 1, "to": 400})
            lines = out.split("\n")
            with self.subTest(pad=pad):
                self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
                if lines[-1].startswith("… continue from L"):
                    shown = len(lines) - 2
                    nxt = f"L{shown + 1}| {shown:04d} {'q' * pad}"
                    head = "=== repo/fit.txt (lines 1-400 of 600) ==="
                    used = len(head.encode()) + sum(len(l.encode()) + 1 for l in lines[1:-1])
                    reserve = len("\n… continue from L600".encode())
                    self.assertLessEqual(used + reserve, LIMIT)  # the code's own budget, held to the byte
                    self.assertGreater(used + 1 + len(nxt.encode()) + reserve, LIMIT)

    def test_repo_read_one_or_two_bytes_short_of_another_line(self):
        rows, found = 600, 0
        header = f"=== repo/fit.txt (lines 100-499 of {rows}) ==="
        budget = LIMIT - len(header.encode()) - len(f"\n… continue from L{rows}".encode())
        for width in range(20, 240):
            cost = len(f"L100| {'q' * width}".encode()) + 1  # from L100 on, every line costs the same
            if budget % cost not in (cost - 1, cost - 2):
                continue
            (self.run / "repo" / "fit.txt").write_text(f"{'q' * width}\n" * rows, encoding="utf-8")
            out = self.tools().run("repo_read", {"path": "fit.txt", "from": 100, "to": 499})
            with self.subTest(width=width):
                self.assertEqual(len(out.split("\n")) - 2, budget // cost)
            found += 1
        self.assertGreaterEqual(found, 3)

    def test_grep_takes_every_hit_that_fits_at_every_length_with_and_without_notes(self):
        def child_in_process(args, input, **kw):  # the child's own function, run here so 600 searches stay quick
            a = json.loads(input)
            found = T._grep(a["run"], a["rules"], a["pattern"], a["glob"], a["read_max"], a["soft"])
            return T.subprocess.CompletedProcess(args, 0, stdout=json.dumps(found), stderr="")
        for pad in range(300):
            for n in range(60):
                (self.run / "repo" / f"g{n:02d}.txt").write_text(f"hit {'h' * pad}{'x' * (n % 3)}\n",
                                                                 encoding="utf-8")
            for note in (False, True):
                big = self.run / "repo" / "gzz.txt"  # over the patched limit: the "not searched" note
                if note:
                    big.write_text("hit " + "z" * 400 + "\n", encoding="utf-8")
                elif big.exists():
                    big.unlink()
                with mock.patch.object(T.subprocess, "run", child_in_process), mock.patch.object(T, "READ_MAX", 400):
                    out = self.tools().run("repo_grep", {"pattern": "^hit", "path_glob": "g*.txt"})
                lines = out.split("\n")
                hits = [l for l in lines if l.startswith("repo/")]
                tail = [l for l in lines if not l.startswith("repo/")]
                with self.subTest(pad=pad, note=note):
                    self.assertLessEqual(len(out.encode("utf-8")), LIMIT)
                    self.assertEqual(tail[-1] == "(1 file over 0.0 MB not searched)", note)
                    notes = [t for t in tail if not t.startswith("(+")]
                    reserved = sum(len(t.encode()) + 1 for t in notes) + len("(+60 more)".encode())
                    used = reserved + sum(len(l.encode()) + 1 for l in hits)
                    self.assertLessEqual(used, LIMIT)  # the code's own budget, held to the byte
                    if len(hits) < min(T.MAX_HITS, 60):  # stopped by the 8 KB: the next hit would not have fitted
                        n = len(hits)
                        nxt = f"repo/g{n:02d}.txt#L1: " + f"hit {'h' * pad}{'x' * (n % 3)}"[:300]
                        self.assertGreater(used + len(nxt.encode()) + 1, LIMIT)

    # --- a file grep can't read, right after one with a hit -----------------------------------------------------------
    def test_an_unreadable_file_after_a_hit_is_not_reported(self):
        secret = self.run / "repo" / "README2.md"  # sorts right after README.md, which has a hit
        secret.write_text("We build secrets.\n", encoding="utf-8")
        secret.chmod(0)
        self.addCleanup(secret.chmod, 0o644)
        out = self.tools().run("repo_grep", {"pattern": "We build"})
        self.assertNotIn("README2", out)
        self.assertIn("repo/README.md#L3: We build houses.", out)

    # --- the operator's log, and where files go -----------------------------------------------------------------------
    def test_the_log_names_the_tool_and_keeps_the_traceback(self):
        with mock.patch.object(T.Tools, "_repo_read", side_effect=RuntimeError("boom")), \
                self.assertLogs("argus_claims.grade_tools", level="WARNING") as logs:
            self.tools().run("repo_read", {"path": "README.md", "from": 1, "to": 2})
        (record,) = logs.records
        self.assertEqual(record.getMessage(), "repo_read failed")
        self.assertIsInstance(record.exc_info, tuple)  # exc_info=False leaves False here, not None
        self.assertIs(record.exc_info[0], RuntimeError)

    def test_lock_and_temp_files_have_their_documented_names(self):
        url = HttpGet.URL
        self.body_tools({url: (200, HttpGet.BODY)}).run("http_get", {"url": url})
        self.assertTrue((self.run / ".locks" / f"url-{hashlib.sha256(url.encode()).hexdigest()}.lock").is_file())
        self.assertTrue((self.run / ".tmp").is_dir())
        self.assertEqual(list((self.run / ".tmp").iterdir()), [])


if __name__ == "__main__":
    unittest.main()
