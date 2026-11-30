# SPDX-License-Identifier: Apache-2.0
"""Tests for github_repo sources in toolkit/fetch.py ("github_repo sources (2b)"; D-08, D-17).
A stand-in fetcher answers GitHub's three URLs; tarballs are built here with tarfile. The two Fetcher seams the slice
needs (a per-call byte cap and Accept header, the response headers in every result) run against a local server."""
import errno
import hashlib
import http.server
import importlib.util
import io
import json
import os
import pathlib
import socket
import tarfile
import tempfile
import threading
import unittest
import zlib
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("fetch", os.path.join(os.path.dirname(HERE), "fetch.py"))
F = importlib.util.module_from_spec(spec)
spec.loader.exec_module(F)

SHA = "3f786850e387550fdab836ed7e6dc881de23001b"
TOP = "o-r-3f78685"
API, COMMITS = "https://api.github.com/repos/o/r", "https://api.github.com/repos/o/r/commits/main"
TAR = f"https://codeload.github.com/o/r/tar.gz/{SHA}"
NOW = 1_800_000_000.0


def meta(full_name="o/r", default_branch="main"):
    return json.dumps({"id": 1, "full_name": full_name, "private": False, "default_branch": default_branch},
                      separators=(",", ":")).encode()


def tarball(*entries, top=TOP, raw=()):
    """entries: (kind, name relative to top, data_or_target); raw: TarInfo-ready (kind, full name, data_or_target)."""
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz", format=tarfile.PAX_FORMAT, pax_headers={"comment": SHA}) as tf:
        top_info = tarfile.TarInfo(top)
        top_info.type, top_info.mode = tarfile.DIRTYPE, 0o755
        tf.addfile(top_info)
        for kind, name, data in [(k, f"{top}/{n}", d) for k, n, d in entries] + list(raw):
            info = tarfile.TarInfo(name)
            if kind == "file":
                info.size, info.mode = len(data), 0o755
                tf.addfile(info, io.BytesIO(data))
                continue
            info.type = {"dir": tarfile.DIRTYPE, "symlink": tarfile.SYMTYPE, "hardlink": tarfile.LNKTYPE,
                         "chr": tarfile.CHRTYPE, "blk": tarfile.BLKTYPE, "fifo": tarfile.FIFOTYPE}[kind]
            if kind in ("symlink", "hardlink"):
                info.linkname = data
            tf.addfile(info)
    return buf.getvalue()


def answer(status, body=b"", headers=None, final_url=None):
    return {"status": status, "body": body if isinstance(status, int) else None, "headers": headers or {},
            "content_type": "application/json", "final_url": final_url}


class FakeFetcher:
    """Answers by URL; a list of answers is served in turn. Records every call with its keyword arguments."""

    def __init__(self, routes):
        self.routes, self.calls, self.bodies, self.log = routes, [], [], []

    def get(self, url, robots=True, max_bytes=None, accept=None):
        self.calls.append((url, {"max_bytes": max_bytes, "accept": accept}))
        got = self.routes.get(url, answer(404, b"no route"))
        if isinstance(got, list):
            got = got.pop(0)
        got = dict(got, url=url, final_url=got["final_url"] or url)
        if got["body"] is not None:
            self.bodies.append(got["body"])
        return got


def happy(readme=("README.md", b"# Hello\n"), **extra):
    files = [("dir", "src", None), ("file", "src/a.py", b"print(1)\n")]
    if readme:
        files.append(("file", readme[0], readme[1]))
    routes = {API: answer(200, meta()), COMMITS: answer(200, SHA.encode()),
              TAR: answer(200, tarball(*files))}
    routes.update(extra)
    return routes


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.run = pathlib.Path(self.tmp.name) / "run"
        (self.run / "sources").mkdir(parents=True)
        self.slept = []

    def tearDown(self):
        self.tmp.cleanup()

    def repo(self, source, routes, taken=None):
        self.fetcher = FakeFetcher(routes)
        return F.fetch_repo(self.run, source, self.fetcher, set() if taken is None else taken,
                            sleep=self.slept.append, now=lambda: NOW)

    def urls(self):
        return [u for u, _ in self.fetcher.calls]


class Form(unittest.TestCase):
    def test_good_forms(self):
        for text, want in (("o/r@main", ("o", "r", "main")), ("o/r", ("o", "r", None)),
                           ("OneDro1d/argus-runner@feature/x", ("OneDro1d", "argus-runner", "feature/x")),
                           ("a-b/c.d_e@v1.2.3", ("a-b", "c.d_e", "v1.2.3")), (f"o/r@{SHA}", ("o", "r", SHA)),
                           ("o/r@Xmas-X", ("o", "r", "Xmas-X")),
                           ("o" * 39 + "/" + "r" * 100 + "@" + "x" * 200, ("o" * 39, "r" * 100, "x" * 200))):
            with self.subTest(text=text):
                self.assertEqual(F.parse_repo(text), want)

    def test_bad_forms(self):
        for text in ("", "o", "o/r/x", "-o/r", "o/..", "o/.", "o/r@", "o/r@../x", "o/r@a..b", "o/r@a//b", "o/r@/a",
                     "o/r@a/", "o/r@a b", "o/r@a\n", "o/r\n", "o" * 40 + "/r", "o/" + "r" * 101, "o/r@" + "x" * 201,
                     "https://github.com/o/r", "o_x/r", "o/r@a@b", "o/r@a?b", "o/r@a%2Fb", None, 7):
            with self.subTest(text=text):
                with self.assertRaises(F.Refused) as e:
                    F.parse_repo(text)
                self.assertEqual(e.exception.code, "bad-source")


class Extract(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.base = pathlib.Path(self.tmp.name) / "a" / "b"  # deep enough that an escape by ../../ stays in tmp
        self.base.mkdir(parents=True)
        self.dest = self.base / "repo"

    def tearDown(self):
        self.tmp.cleanup()

    def extract(self, data, **caps):
        return F.extract_tarball(data, self.dest, **caps)

    def refused(self, data, code, **caps):
        with self.assertRaises(F.Refused) as e:
            self.extract(data, **caps)
        self.assertEqual(e.exception.code, code)
        self.assertFalse(self.dest.exists() or self.dest.is_symlink(), "no repo/ is left after a refusal")
        self.assertFalse((self.base / "repo.partial").exists(), "no half tree is left")

    def test_caps_are_the_specs(self):
        self.assertEqual((F.REPO_MAX_COMPRESSED, F.REPO_MAX_STREAM, F.REPO_MAX_BYTES, F.REPO_MAX_FILES, F.REPO_MAX_DIRS),
                         (50 * 1024 * 1024, 256 * 1024 * 1024, 200 * 1024 * 1024, 20_000, 20_000))

    def test_directory_cap_counts_listed_directories(self):  # review 7 G2
        twenty = tarball(*[("dir", f"d{i}", None) for i in range(20)])
        self.refused(twenty, "repo-too-many-files", dirs_cap=19)
        self.extract(twenty, dirs_cap=20)

    def test_directory_cap_counts_the_ones_a_file_makes(self):  # review 7 G2: a deep path per file is no way around it
        deep = tarball(("file", "a/b/c/d/e/f.txt", b"x"))
        self.refused(deep, "repo-too-many-files", dirs_cap=4)
        self.assertEqual(self.extract(deep, dirs_cap=5)["files"], 1)
        shared = tarball(("file", "a/b/1", b"x"), ("file", "a/b/2", b"y"), ("dir", "a", None), ("dir", "a/b", None))
        self.assertEqual(self.extract(shared, dirs_cap=2)["files"], 2)

    def test_a_name_too_long_is_skipped_and_listed(self):  # review 7 G1
        long_part, past_max = "n" * 300, "/".join(["p" * 200] * 25)
        got = self.extract(tarball(("file", long_part, b"x"), ("file", f"{past_max}/f", b"y"), ("file", "ok", b"z")))
        self.assertEqual(got["skipped"], [{"path": f"{TOP}/{long_part}", "why": "name-too-long"},
                                          {"path": f"{TOP}/{past_max}/f", "why": "name-too-long"}])
        self.assertEqual((self.dest / "ok").read_bytes(), b"z")
        self.assertFalse((self.base / "repo.partial").exists())

    def test_another_write_error_refuses_and_cleans_up(self):  # review 7 G1: a crash leaves a half tree
        with mock.patch.object(F.shutil, "copyfileobj", side_effect=OSError(errno.ENOSPC, "No space left on device")):
            self.refused(tarball(("file", "a", b"x")), "repo-unwritable")

    def test_a_corrupt_stream_inside_a_file_is_bad_archive(self):  # mutation round 10: zlib raises while a file is read
        with mock.patch.object(F.shutil, "copyfileobj", side_effect=zlib.error("invalid distance too far back")):
            self.refused(tarball(("file", "a", b"x")), "bad-archive")

    def test_the_stream_cap_boundary(self):  # mutation round 10
        self.assertEqual(F._Capped(io.BytesIO(b"x" * 10), 10).read(), b"x" * 10)
        with self.assertRaises(F.Refused) as e:
            F._Capped(io.BytesIO(b"x" * 11), 10).read()
        self.assertEqual(e.exception.code, "repo-too-large")

    def test_a_destination_given_as_text(self):
        F.extract_tarball(tarball(("file", "a", b"x")), str(self.dest))
        self.assertEqual((self.dest / "a").read_bytes(), b"x")

    def test_files_and_dirs_written_top_dropped(self):
        got = self.extract(tarball(("dir", "src", None), ("file", "src/a.py", b"print(1)\n"), ("dir", "empty", None),
                                   ("file", "README.md", b"# Hi\n")))
        self.assertEqual((self.dest / "src" / "a.py").read_bytes(), b"print(1)\n")
        self.assertEqual((self.dest / "README.md").read_bytes(), b"# Hi\n")
        self.assertTrue((self.dest / "empty").is_dir())
        self.assertFalse((self.dest / TOP).exists())
        self.assertEqual(got, {"files": 2, "bytes": 14, "skipped": []})
        self.assertFalse((self.base / "repo.partial").exists())

    def test_files_are_never_executable(self):
        self.extract(tarball(("file", "run.sh", b"#!/bin/sh\n")))  # the archive says 0755
        self.assertEqual((self.dest / "run.sh").stat().st_mode & 0o777, 0o644)

    def test_links_devices_and_fifos_skipped_and_listed(self):
        got = self.extract(tarball(("file", "ok.txt", b"ok"), ("symlink", "link", "/etc/passwd"),
                                   ("hardlink", "hard", f"{TOP}/ok.txt"), ("chr", "dev", None), ("blk", "disk", None),
                                   ("fifo", "pipe", None)))
        for name in ("link", "hard", "dev", "disk", "pipe"):
            self.assertFalse(os.path.lexists(self.dest / name), name)
        self.assertEqual(got["skipped"], [{"path": f"{TOP}/link", "why": "symlink"},
                                          {"path": f"{TOP}/hard", "why": "hardlink"},
                                          {"path": f"{TOP}/dev", "why": "device"},
                                          {"path": f"{TOP}/disk", "why": "device"},
                                          {"path": f"{TOP}/pipe", "why": "fifo"}])
        self.assertEqual(got["files"], 1)

    def test_escaping_names_skipped_and_listed(self):
        got = self.extract(tarball(("file", "ok.txt", b"ok"),
                                   raw=[("file", "/abs.txt", b"x"), ("file", f"{TOP}/../../up.txt", b"x"),
                                        ("file", f"{TOP}/a/../../side.txt", b"x"), ("file", "loose.txt", b"x")]))
        self.assertEqual([s["path"] for s in got["skipped"]],
                         ["/abs.txt", f"{TOP}/../../up.txt", f"{TOP}/a/../../side.txt", "loose.txt"])
        self.assertEqual({s["why"] for s in got["skipped"]}, {"escapes"})
        for name in ("abs.txt", "up.txt", "side.txt", "loose.txt"):
            self.assertEqual(list(self.base.rglob(name)), [], name)
        for landing in (self.base.parent / "up.txt", self.base / "side.txt", self.base / "up.txt"):
            self.assertFalse(landing.exists(), landing)  # where repo/ or repo.partial/ + the name would land

    def test_path_conflicts_skipped_not_fatal(self):
        got = self.extract(tarball(("file", "a", b"1"), ("file", "a/b", b"2"), ("dir", "c", None), ("file", "c", b"3"),
                                   ("file", "z.txt", b"4")))
        self.assertEqual((self.dest / "a").read_bytes(), b"1")
        self.assertTrue((self.dest / "c").is_dir())
        self.assertEqual((self.dest / "z.txt").read_bytes(), b"4")
        self.assertEqual(got["skipped"], [{"path": f"{TOP}/a/b", "why": "path-conflict"},
                                          {"path": f"{TOP}/c", "why": "path-conflict"}])

    def test_a_deeper_path_through_a_file_is_a_conflict(self):  # mutation round 12: NotADirectoryError
        got = self.extract(tarball(("file", "a", b"1"), ("file", "a/b/c", b"2"), ("file", "z", b"3")))
        self.assertEqual(got["skipped"], [{"path": f"{TOP}/a/b/c", "why": "path-conflict"}])
        self.assertEqual((self.dest / "z").read_bytes(), b"3")

    def test_empty_and_dot_parts_make_no_directory(self):  # mutation round 12
        self.assertEqual(self.extract(tarball(("file", "a//b.txt", b"x")), dirs_cap=1)["files"], 1)
        self.assertEqual((self.dest / "a" / "b.txt").read_bytes(), b"x")
        self.assertEqual(self.extract(tarball(("file", "./a.txt", b"y")), dirs_cap=0)["files"], 1)
        self.assertEqual((self.dest / "a.txt").read_bytes(), b"y")

    def test_file_cap(self):
        three = tarball(("file", "1", b"a"), ("file", "2", b"b"), ("file", "3", b"c"))
        self.refused(three, "repo-too-many-files", files_cap=2)
        self.assertEqual(self.extract(three, files_cap=3)["files"], 3)

    def test_byte_cap(self):
        self.refused(tarball(("file", "1", b"a" * 600), ("file", "2", b"b" * 600)), "repo-too-large", bytes_cap=1000)
        self.assertEqual(self.extract(tarball(("file", "1", b"a" * 500), ("file", "2", b"b" * 500)),
                                      bytes_cap=1000)["bytes"], 1000)

    def test_decompressed_archive_cap_bounds_a_bomb(self):
        bomb = tarball(("file", "zeros", b"\0" * 1_000_000))
        self.assertLess(len(bomb), 5000)
        self.refused(bomb, "repo-too-large", stream_cap=100_000, bytes_cap=10_000_000)
        many_dirs = tarball(*[("dir", f"d{i}", None) for i in range(60)])
        self.refused(many_dirs, "repo-too-large", stream_cap=20_000)

    def test_unreadable_archive(self):
        good = tarball(("file", "a", b"x" * 5000))
        for data in (b"not a gzip at all", good[: len(good) // 2], b""):
            with self.subTest(size=len(data)):
                self.refused(data, "bad-archive")

    def test_half_tree_from_a_crash_is_replaced(self):
        (self.base / "repo.partial").mkdir()
        (self.base / "repo.partial" / "junk").write_text("old")
        self.extract(tarball(("file", "new", b"n")))
        self.assertEqual(sorted(p.name for p in self.dest.iterdir()), ["new"])
        self.assertFalse((self.base / "repo.partial").exists())

    def test_an_old_tree_is_replaced(self):
        self.dest.mkdir()
        (self.dest / "junk").write_text("old")
        self.extract(tarball(("file", "new", b"n")))
        self.assertEqual(sorted(p.name for p in self.dest.iterdir()), ["new"])

    def test_a_linked_repo_is_unlinked_never_followed(self):
        elsewhere = self.base / "elsewhere"
        elsewhere.mkdir()
        (elsewhere / "keep").write_text("mine")
        self.dest.symlink_to(elsewhere)
        self.extract(tarball(("file", "new", b"n")))
        self.assertEqual((elsewhere / "keep").read_text(), "mine")
        self.assertFalse(self.dest.is_symlink())
        self.assertEqual(sorted(p.name for p in self.dest.iterdir()), ["new"])


class Repo(Base):
    def test_three_requests_in_order(self):
        entries, repo = self.repo("o/r@main", happy())
        self.assertEqual(self.fetcher.calls, [
            (API, {"max_bytes": None, "accept": None}),
            (COMMITS, {"max_bytes": None, "accept": "application/vnd.github.sha"}),
            (TAR, {"max_bytes": 50 * 1024 * 1024, "accept": None})])
        self.assertEqual(repo["commit"], SHA)

    def test_files_written(self):
        routes = happy()
        entries, repo = self.repo("o/r@main", routes)
        self.assertEqual((self.run / "sources" / "github-repo.json").read_bytes(), meta())
        self.assertEqual((self.run / "repo" / "src" / "a.py").read_bytes(), b"print(1)\n")
        self.assertEqual((self.run / "sources" / "r-README.md").read_bytes(), b"# Hello\n")
        self.assertEqual(repo, {"source": "o/r@main", "full_name": "o/r", "commit": SHA, "files": 2,
                                "bytes": len(b"print(1)\n# Hello\n"), "skipped": [], "skipped_count": 0})

    def test_a_cache_entry_per_url(self):
        routes = happy()
        tar = routes[TAR]["body"]
        entries, _ = self.repo("o/r@main", routes)
        self.assertEqual(entries, {
            API: {"status": 200, "sha256": hashlib.sha256(meta()).hexdigest(), "bytes": len(meta())},
            COMMITS: {"status": 200, "sha256": hashlib.sha256(SHA.encode()).hexdigest(), "bytes": 40},
            TAR: {"status": 200, "sha256": hashlib.sha256(tar).hexdigest(), "bytes": len(tar)}})

    def test_default_branch_without_ref(self):
        routes = happy()
        routes[API] = answer(200, meta(default_branch="trunk"))
        routes["https://api.github.com/repos/o/r/commits/trunk"] = routes.pop(COMMITS)
        entries, repo = self.repo("o/r", routes)
        self.assertEqual(repo["commit"], SHA)
        self.assertIn("https://api.github.com/repos/o/r/commits/trunk", self.urls())

    def test_ref_with_a_slash(self):
        routes = happy()
        routes["https://api.github.com/repos/o/r/commits/feature/x"] = routes.pop(COMMITS)
        _, repo = self.repo("o/r@feature/x", routes)
        self.assertEqual(repo["commit"], SHA)

    def test_a_renamed_repository_is_named_by_full_name(self):
        routes = happy()
        routes[API] = answer(200, meta(full_name="new-o/new-r"), final_url="https://api.github.com/repositories/1")
        routes["https://api.github.com/repos/new-o/new-r/commits/main"] = routes.pop(COMMITS)
        routes[f"https://codeload.github.com/new-o/new-r/tar.gz/{SHA}"] = routes.pop(TAR)
        entries, repo = self.repo("o/r@main", routes)
        self.assertEqual(repo["full_name"], "new-o/new-r")
        self.assertEqual(entries[API]["final_url"], "https://api.github.com/repositories/1")
        self.assertTrue((self.run / "sources" / "new-r-README.md").is_file())

    def refusal(self, routes, code, source="o/r@main"):
        entries, repo = self.repo(source, routes)
        self.assertIsNone(repo)
        self.assertEqual(entries[f"github:{source}"], {"status": f"error:{code}"})
        self.assertFalse((self.run / "repo").exists())
        return entries

    def test_repository_not_found(self):
        entries = self.refusal(happy(**{API: answer(404, b'{"message":"Not Found"}')}), "repo-not-found")
        self.assertEqual(entries[API]["status"], 404)
        self.assertEqual(self.urls(), [API])
        self.assertFalse((self.run / "sources" / "github-repo.json").exists())

    def test_ref_not_found_keeps_the_metadata(self):
        for status in (404, 422):
            with self.subTest(status=status):
                self.refusal(happy(**{COMMITS: answer(status, b"{}")}), "ref-not-found")
                self.assertEqual(self.urls(), [API, COMMITS])
                self.assertEqual((self.run / "sources" / "github-repo.json").read_bytes(), meta())

    def test_other_statuses(self):
        for url in (API, COMMITS, TAR):
            for status in (500, 302, 429):
                with self.subTest(url=url, status=status):
                    self.refusal(happy(**{url: answer(status, b"x")}), "repo-unavailable")

    def test_guard_refusals_keep_their_code(self):
        for url in (API, COMMITS, TAR):
            for code in ("timeout", "too-large", "host-not-public", "not-public"):
                with self.subTest(url=url, code=code):
                    entries = self.refusal(happy(**{url: answer(f"error:{code}")}), code)
                    self.assertEqual(entries[url]["status"], f"error:{code}")

    def test_answers_that_are_not_what_was_asked(self):
        for url, body in ((API, b"not json"), (API, b"[1]"), (API, meta(full_name="../x")),
                          (API, meta(full_name="o/.")), (API, meta(full_name="o/..")),  # mutation round 12
                          (API, meta().decode().encode("utf-16")), (API, b"\xef\xbb\xbf" + meta()),  # review 7: UTF-8 only
                          (API, meta()[:-1] + b',"x":"\xff"}'),
                          (API, meta(full_name="o/r/x")), (API, json.dumps({"default_branch": "main"}).encode()),
                          (COMMITS, b"nope"), (COMMITS, SHA[:39].encode()), (COMMITS, (SHA + "\n").encode()),
                          (COMMITS, b"\xff" * 40),
                          (COMMITS, SHA.upper().encode())):
            with self.subTest(url=url, body=body[:20]):
                self.refusal(happy(**{url: answer(200, body)}), "bad-response")
                if url == API:
                    self.assertFalse((self.run / "sources" / "github-repo.json").exists())

    def test_a_default_branch_that_is_not_a_ref(self):
        self.refusal(happy(**{API: answer(200, meta(default_branch="../x"))}), "bad-response", source="o/r")

    def test_a_sha256_commit_is_accepted(self):
        long_sha = "ab" * 32
        routes = happy(**{COMMITS: answer(200, long_sha.encode())})
        routes[f"https://codeload.github.com/o/r/tar.gz/{long_sha}"] = routes.pop(TAR)
        _, repo = self.repo("o/r@main", routes)
        self.assertEqual(repo["commit"], long_sha)

    def test_an_unreadable_archive(self):
        self.refusal(happy(**{TAR: answer(200, b"not a tarball")}), "bad-archive")

    def test_a_skipped_list_is_cut_at_100(self):
        routes = happy(**{TAR: answer(200, tarball(*[("symlink", f"l{i}", "x") for i in range(150)]))})
        _, repo = self.repo("o/r@main", routes)
        self.assertEqual(len(repo["skipped"]), 100)
        self.assertEqual(repo["skipped_count"], 150)
        self.assertEqual(repo["skipped"][0], {"path": f"{TOP}/l0", "why": "symlink"})


class RateLimit(Base):
    def limited(self, status="error:not-public", **headers):
        return answer(status, b"rate limited", headers={k.replace("_", "-"): v for k, v in headers.items()})

    def test_a_short_wait_then_one_more_try(self):
        for status in ("error:not-public", 429):
            with self.subTest(status=status):
                self.slept.clear()
                limited = self.limited(status, x_ratelimit_remaining="0", x_ratelimit_reset=str(int(NOW) + 60))
                _, repo = self.repo("o/r@main", happy(**{API: [limited, answer(200, meta())]}))
                self.assertEqual(repo["commit"], SHA)
                self.assertEqual(len(self.slept), 1)
                self.assertTrue(60 <= self.slept[0] <= 62, self.slept)
                self.assertEqual(self.urls().count(API), 2)

    def test_retry_after(self):
        limited = self.limited(429, retry_after="30")
        _, repo = self.repo("o/r@main", happy(**{COMMITS: [limited, answer(200, SHA.encode())]}))
        self.assertEqual(repo["commit"], SHA)
        self.assertTrue(30 <= self.slept[0] <= 32, self.slept)

    def test_the_limit_applies_to_the_archive_too(self):
        limited = self.limited(429, retry_after="5")
        routes = happy()
        routes[TAR] = [limited, routes[TAR]]
        _, repo = self.repo("o/r@main", routes)
        self.assertEqual(repo["commit"], SHA)

    def test_a_long_wait_is_refused_without_waiting(self):
        limited = self.limited(x_ratelimit_remaining="0", x_ratelimit_reset=str(int(NOW) + 301))
        entries, repo = self.repo("o/r@main", happy(**{API: [limited, answer(200, meta())]}))
        self.assertIsNone(repo)
        self.assertEqual(entries["github:o/r@main"], {"status": "error:github-rate-limited"})
        self.assertEqual(self.slept, [])
        self.assertEqual(self.urls(), [API])

    def test_a_long_retry_after_is_refused(self):
        entries, _ = self.repo("o/r@main", happy(**{API: [self.limited(429, retry_after="301")]}))
        self.assertEqual(entries["github:o/r@main"], {"status": "error:github-rate-limited"})
        self.assertEqual(self.slept, [])

    def test_only_one_more_try(self):
        limited = dict(x_ratelimit_remaining="0", x_ratelimit_reset=str(int(NOW) + 10))
        entries, _ = self.repo("o/r@main", happy(**{API: [self.limited(**limited), self.limited(**limited),
                                                          answer(200, meta())]}))
        self.assertEqual(entries["github:o/r@main"], {"status": "error:github-rate-limited"})
        self.assertEqual(len(self.slept), 1)
        self.assertEqual(self.urls(), [API, API])

    def test_an_unreadable_wait_is_too_long(self):  # mutation round 10: GitHub sends seconds; anything else is refused
        for headers in ({"retry_after": "Wed, 04 Nov 2026 07:28:00 GMT"},
                        {"x_ratelimit_remaining": "0", "x_ratelimit_reset": "soon"}):
            with self.subTest(headers=headers):
                self.slept.clear()
                entries, _ = self.repo("o/r@main", happy(**{API: [self.limited(429, **headers), answer(200, meta())]}))
                self.assertEqual(entries["github:o/r@main"], {"status": "error:github-rate-limited"})
                self.assertEqual(self.slept, [])

    def test_a_200_with_limit_headers_is_an_answer(self):  # mutation round 10: only a 403 or 429 is a limit
        ok = answer(200, meta(), headers={"retry-after": "30", "x-ratelimit-remaining": "0",
                                          "x-ratelimit-reset": str(int(NOW) + 60)})
        _, repo = self.repo("o/r@main", happy(**{API: ok}))
        self.assertEqual(repo["commit"], SHA)
        self.assertEqual(self.slept, [])

    def test_a_403_that_is_not_a_limit_stays_not_public(self):
        entries, _ = self.repo("o/r@main", happy(**{API: self.limited(x_ratelimit_remaining="12")}))
        self.assertEqual(entries["github:o/r@main"], {"status": "error:not-public"})
        self.assertEqual(self.slept, [])


class Readme(Base):
    def readme_files(self):
        return sorted(p.name for p in (self.run / "sources").iterdir() if p.name != "github-repo.json")

    def with_tree(self, *files, taken=None):
        routes = happy(**{TAR: answer(200, tarball(*files))})
        return self.repo("o/r@main", routes, taken=taken)

    def test_the_root_readme_by_its_own_name(self):
        for name in ("README.md", "readme.md", "README.rst", "README.markdown", "Readme.txt", "README.adoc", "README"):
            with self.subTest(name=name):
                for p in (self.run / "sources").iterdir():
                    p.unlink()
                self.with_tree(("file", name, b"text"))
                self.assertEqual(self.readme_files(), [f"r-{name}"])
                self.assertEqual((self.run / "sources" / f"r-{name}").read_bytes(), b"text")

    def test_readme_md_first(self):
        self.with_tree(("file", "README.rst", b"rst"), ("file", "README.md", b"md"), ("file", "readme.txt", b"txt"))
        self.assertEqual(self.readme_files(), ["r-README.md"])

    def test_readme_md_first_even_when_another_name_sorts_before_it(self):  # mutation round 12
        self.with_tree(("file", "README.adoc", b"adoc"), ("file", "README.md", b"md"))
        self.assertEqual(self.readme_files(), ["r-README.md"])

    def test_without_readme_md_the_first_by_name(self):  # mutation round 12
        for p in (self.run / "sources").iterdir():
            p.unlink()
        self.with_tree(("file", "README.adoc", b"adoc"), ("file", "README", b"plain"))
        self.assertEqual(self.readme_files(), ["r-README"])

    def test_no_readme_is_copied_from_elsewhere(self):
        self.with_tree(("dir", "docs", None), ("file", "docs/README.md", b"deep"), ("dir", "README", None),
                       ("file", "README.html", b"<p>"), ("file", "READMEFIRST.md", b"no"))
        self.assertEqual(self.readme_files(), [])

    def test_a_linked_readme_is_not_followed(self):
        self.with_tree(("symlink", "README.md", "/etc/passwd"))
        self.assertEqual(self.readme_files(), [])

    def test_a_taken_name_gets_a_number(self):
        taken = {"r-README.md"}
        (self.run / "sources" / "r-README.md").write_text("a page's snapshot")
        self.with_tree(("file", "README.md", b"md"), taken=taken)
        self.assertEqual((self.run / "sources" / "r-README-2.md").read_bytes(), b"md")
        self.assertEqual((self.run / "sources" / "r-README.md").read_text(), "a page's snapshot")
        self.assertIn("r-README-2.md", taken)


class Stage(unittest.TestCase):
    """fetch_sources with github_repo sources."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.run = pathlib.Path(self.tmp.name)
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1"}))

    def tearDown(self):
        self.tmp.cleanup()

    def stage(self, sources, routes):
        self.fetcher = FakeFetcher(routes)
        return F.fetch_sources(self.run, sources, self.fetcher)

    def meta(self):
        return json.loads((self.run / "run.json").read_text())

    def test_a_repository_in_the_stage(self):
        routes = happy(**{"https://a.example/page": answer(200, b"<p>hi</p>")})
        routes["https://a.example/page"]["content_type"] = "text/html"
        cache = self.stage([{"github_repo": "o/r@main"}, {"url": "https://a.example/page"}], routes)
        for url in (API, COMMITS, TAR, "https://a.example/page"):
            self.assertEqual(cache[url]["status"], 200, url)
        m = self.meta()
        self.assertEqual(m["repo_commit"], SHA)
        self.assertEqual(m["repo"]["source"], "o/r@main")
        self.assertEqual(m["hosts"], ["a.example", "api.github.com", "codeload.github.com"])
        listed = (self.run / "sources.sha256").read_text()
        self.assertIn("  sources/github-repo.json\n", listed)
        self.assertIn("  sources/r-README.md\n", listed)
        self.assertTrue((self.run / "http-bodies" / hashlib.sha256(routes[TAR]["body"]).hexdigest()).is_file())
        self.assertFalse(F.all_refused(cache))

    def test_one_repository_per_run(self):
        cache = self.stage([{"github_repo": "o/r@main"}, {"github_repo": "x/y"}], happy())
        self.assertEqual(cache["github:x/y"], {"status": "error:one-repo-per-run"})
        self.assertFalse(any("x/y" in u for u, _ in self.fetcher.calls))
        self.assertEqual(self.meta()["repo"]["source"], "o/r@main")

    def test_a_bad_form_is_not_the_runs_repository(self):
        cache = self.stage([{"github_repo": "not a repo"}, {"github_repo": "o/r@main"}], happy())
        self.assertEqual(cache["github:not a repo"], {"status": "error:bad-source"})
        self.assertEqual(self.meta()["repo_commit"], SHA)

    def test_a_refused_repository_still_takes_the_place(self):
        cache = self.stage([{"github_repo": "o/r@main"}, {"github_repo": "x/y"}],
                           happy(**{API: answer(404, b"{}")}))
        self.assertEqual(cache["github:o/r@main"], {"status": "error:repo-not-found"})
        self.assertEqual(cache["github:x/y"], {"status": "error:one-repo-per-run"})
        self.assertNotIn("repo_commit", self.meta())

    def test_a_stored_repository_is_never_fetched_again(self):
        self.stage([{"github_repo": "o/r@main"}], happy())
        before = (self.run / "repo" / "src" / "a.py").stat().st_mtime_ns
        self.stage([{"github_repo": "o/r@main"}], happy())
        self.assertEqual(self.fetcher.calls, [])
        self.assertEqual((self.run / "repo" / "src" / "a.py").stat().st_mtime_ns, before)
        self.assertEqual(self.meta()["repo_commit"], SHA)

    def test_a_refused_repository_is_never_fetched_again(self):
        cache = self.stage([{"github_repo": "o/r@main"}], happy(**{API: answer("error:timeout")}))
        self.assertEqual([u for u, _ in self.fetcher.calls], [API])
        self.assertEqual(cache["github:o/r@main"], {"status": "error:timeout"})
        self.stage([{"github_repo": "o/r@main"}], happy())
        self.assertEqual(self.fetcher.calls, [])

    def test_only_a_refused_repository_is_no_sources(self):
        cache = self.stage([{"github_repo": "o/r@main"}], happy(**{API: answer("error:host-not-public")}))
        self.assertEqual(cache["github:o/r@main"], {"status": "error:host-not-public"})
        self.assertTrue(F.all_refused(cache))

    def test_a_malformed_source_is_refused_not_a_crash(self):  # review 7 G3
        odd = ["github_repo o/r", 7, None, {"url": 5}, {"url": ["x"]}, {"github_repo": ["o/r"]}, {"social_profile": 5}]
        cache = self.stage(odd + [{"github_repo": "o/r@main"}], happy())
        for source in odd:
            self.assertEqual(cache[json.dumps(source, sort_keys=True)], {"status": "error:bad-source"}, source)
        self.assertEqual(self.meta()["repo_commit"], SHA)

    def test_a_page_never_takes_the_metadata_name(self):  # mutation round 10: https://github/repo snapshots as github-repo.json
        routes = happy(**{"https://github/repo": answer(200, b'{"page": true}')})
        cache = self.stage([{"url": "https://github/repo"}, {"github_repo": "o/r@main"}], routes)
        self.assertEqual(cache["https://github/repo"]["status"], 200)
        self.assertEqual((self.run / "sources" / "github-repo.json").read_bytes(), meta())
        self.assertEqual((self.run / "sources" / "github-repo-2.json").read_bytes(), b'{"page": true}')

    def test_github_sources_are_supported_now(self):
        cache = self.stage([{"github_repo": "o/r@main"}], happy())
        self.assertNotIn("error:kind-not-supported-yet", json.dumps(cache))


class Seams(unittest.TestCase):
    """The Fetcher's own two seams, against a local server: a per-call byte cap and Accept header, and headers."""
    SEEN = []

    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_GET(self):
            Seams.SEEN.append(self.headers.get("Accept"))
            if self.path == "/robots.txt":
                body, status, extra = b"none", 404, []
            elif self.path == "/limited":
                body, status, extra = b"slow down", 403, [("X-RateLimit-Remaining", "0"), ("X-RateLimit-Reset", "99")]
            elif self.path == "/big":
                body, status, extra = b"x" * 5000, 200, []
            else:
                body, status, extra = b"ok", 200, [("X-Thing", "1")]
            self.send_response(status)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", str(len(body)))
            for k, v in extra:
                self.send_header(k, v)
            self.end_headers()
            self.wfile.write(body)

    @classmethod
    def setUpClass(cls):
        cls.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), cls.Handler)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()

    def setUp(self):
        Seams.SEEN.clear()
        port = self.server.server_address[1]
        names = {"a.example": ["93.184.216.34"], "in.example": ["10.0.0.1"]}
        self.fetcher = F.Fetcher(resolver=lambda h: names[h],
                                 connector=lambda ip, p, h, t: socket.create_connection(("127.0.0.1", port), timeout=t),
                                 timeout=2.0, max_bytes=1000)

    def test_headers_in_every_answer(self):
        got = self.fetcher.get("https://a.example/page")
        self.assertEqual(got["headers"]["x-thing"], "1")

    def test_headers_of_a_refused_answer(self):
        got = self.fetcher.get("https://a.example/limited")
        self.assertEqual(got["status"], "error:not-public")
        self.assertEqual(got["headers"]["x-ratelimit-remaining"], "0")

    def test_no_headers_without_an_answer(self):
        got = self.fetcher.get("https://in.example/page")
        self.assertEqual((got["status"], got["headers"]), ("error:host-not-public", {}))

    def test_accept_per_call(self):
        self.fetcher.get("https://a.example/page", accept="application/vnd.github.sha")
        self.assertEqual(Seams.SEEN[-1], "application/vnd.github.sha")
        self.fetcher.get("https://a.example/other")
        self.assertIn("text/html", Seams.SEEN[-1])

    def test_byte_cap_per_call(self):
        self.assertEqual(self.fetcher.get("https://a.example/big")["status"], "error:too-large")
        got = self.fetcher.get("https://a.example/big", max_bytes=6000)
        self.assertEqual((got["status"], len(got["body"])), (200, 5000))
        self.assertEqual(self.fetcher.get("https://a.example/big")["status"], "error:too-large")


if __name__ == "__main__":
    unittest.main()
