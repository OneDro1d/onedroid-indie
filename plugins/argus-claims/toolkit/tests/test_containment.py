# SPDX-License-Identifier: Apache-2.0
"""Containment for runs started by `onedroid audit` (ARGUS_CLAIMS_RUNS_ROOT, ARGUS_CLAIMS_SOURCES) and symlink-safe
writes of a run's fixed-name outputs. Without the two variables the toolkit behaves as it always has."""
import contextlib
import io
import json
import os
import pathlib
import re
import sys
import tempfile
import unittest
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import cli  # noqa: E402
import fetch as F  # noqa: E402
import gates  # noqa: E402
import merge_run  # noqa: E402
import movement  # noqa: E402
import register  # noqa: E402
import session  # noqa: E402
import todo  # noqa: E402
import verdict  # noqa: E402

ROOT_VAR, SOURCES_VAR = "ARGUS_CLAIMS_RUNS_ROOT", "ARGUS_CLAIMS_SOURCES"


def run_cli(argv):
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err), mock.patch("sys.stdin", io.StringIO("")):
        try:
            code = cli.main([str(a) for a in argv])
        except SystemExit as e:
            code = e.code
    return code, out.getvalue(), err.getvalue()


def make_run(folder):
    folder = pathlib.Path(folder)
    folder.mkdir(parents=True)
    meta = {"run_id": folder.name, "publisher": "Acme", "domain": "acme.example", "front_door": "session",
            "exclusions": [], "toolkit_version": "source"}
    (folder / "run.json").write_text(json.dumps(meta), encoding="utf-8")
    (folder / "request-sources.json").write_text("[]\n", encoding="utf-8")
    return folder


class Base(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.tmp = pathlib.Path(os.path.realpath(self._tmp.name))
        self.root = self.tmp / "runs"
        self.root.mkdir()
        self.elsewhere = self.tmp / "elsewhere"
        self.elsewhere.mkdir()
        patch = mock.patch.dict(os.environ)
        patch.start()
        self.addCleanup(patch.stop)
        os.environ.pop(ROOT_VAR, None)
        os.environ.pop(SOURCES_VAR, None)

    def contain(self):
        os.environ[ROOT_VAR] = str(self.root)


class RunRoot(Base):
    def init_args(self, run):
        sources = self.tmp / "s.json"
        sources.write_text('[{"url": "https://example.com/"}]', encoding="utf-8")
        return ["init", run, "--publisher", "Acme", "--domain", "acme.example", "--sources", sources, "--front-door",
                "session", "--no-exclusions", "--no-previous-run"]

    def assertOutside(self, result):
        code, out, err = result
        self.assertEqual(code, 3, (out, err))
        self.assertTrue(err.startswith("RUN_OUTSIDE_ROOT: "), err)

    def test_init_outside_the_root_is_refused_and_writes_nothing(self):
        self.contain()
        self.assertOutside(run_cli(self.init_args(self.elsewhere / "r1")))
        self.assertFalse((self.elsewhere / "r1").exists())

    def test_the_refusal_names_the_path_and_the_root(self):
        self.contain()
        _code, _out, err = run_cli(self.init_args(self.elsewhere / "r1"))
        self.assertIn(str(self.elsewhere / "r1"), err)
        self.assertIn(str(self.root), err)

    def test_init_a_direct_child_of_the_root_works(self):
        self.contain()
        code, out, err = run_cli(self.init_args(self.root / "r1"))
        self.assertEqual(code, 0, err)
        self.assertTrue((self.root / "r1" / "run.json").is_file())

    def test_init_a_grandchild_of_the_root_is_refused(self):
        self.contain()
        self.assertOutside(run_cli(self.init_args(self.root / "sub" / "r1")))
        self.assertFalse((self.root / "sub").exists())

    def test_init_the_root_itself_is_refused(self):
        self.contain()
        self.assertOutside(run_cli(self.init_args(self.root)))

    def test_init_a_dotdot_way_out_is_refused(self):
        self.contain()
        self.assertOutside(run_cli(self.init_args(self.root / ".." / "elsewhere" / "r1")))

    def test_init_through_a_symlinked_parent_is_judged_by_the_real_path(self):
        self.contain()
        (self.root / "hop").symlink_to(self.elsewhere)
        self.assertOutside(run_cli(self.init_args(self.root / "hop" / "r1")))
        self.assertFalse((self.elsewhere / "r1").exists())

    def test_init_on_a_symlink_that_is_the_run_folder_is_refused(self):
        self.contain()
        (self.root / "real").mkdir()
        (self.root / "ln").symlink_to(self.root / "real")
        self.assertOutside(run_cli(self.init_args(self.root / "ln")))
        self.assertEqual(list((self.root / "real").iterdir()), [])

    def test_without_the_variable_init_works_anywhere(self):
        code, _out, err = run_cli(self.init_args(self.elsewhere / "r1"))
        self.assertEqual(code, 0, err)

    def test_every_subcommand_that_takes_a_run_refuses_one_outside_the_root(self):
        run = make_run(self.elsewhere / "r1")
        junk = self.tmp / "x.json"
        junk.write_text("{}", encoding="utf-8")
        argvs = [
            ["list", "next", run], ["list", "accept", run, junk],
            ["rank", "next", run], ["rank", "accept", run, junk],
            ["select", run], ["holdout", "draw", run], ["holdout", "accept", run, "h1", junk],
            ["holdout", "replace", run, "h1"],
            ["askback", "ask", run], ["askback", "draw", run], ["askback", "accept", run, junk],
            ["revise", "draw", run], ["revise", "accept", run, junk],
            ["fetch", run], ["check", run], ["corpus", "export", run], ["gates", run], ["merge", run],
            ["grade", "run", run, "--budget-usd", "1"], ["grade", "next", run, "--pass", "prove"],
            ["grade", "finish", run], ["plugin", "status", run],
        ]
        self.contain()
        for argv in argvs:
            with self.subTest(argv=argv[:3]):
                self.assertOutside(run_cli(argv))
        # the same run, inside the root, is not refused for its place
        inside = make_run(self.root / "r2")
        code, out, err = run_cli(["plugin", "status", inside])
        self.assertNotIn("RUN_OUTSIDE_ROOT", err)

    def test_a_run_folder_that_is_a_symlink_is_refused_even_inside_the_root(self):
        make_run(self.root / "real")
        (self.root / "ln").symlink_to(self.root / "real")
        self.contain()
        self.assertOutside(run_cli(["plugin", "status", self.root / "ln"]))
        self.assertOutside(run_cli(["plugin", "status", str(self.root / "ln") + "/"]))

    def test_a_symlink_in_the_root_to_a_run_outside_is_refused(self):
        make_run(self.elsewhere / "r1")
        (self.root / "ln").symlink_to(self.elsewhere / "r1")
        self.contain()
        self.assertOutside(run_cli(["plugin", "status", self.root / "ln"]))

    def test_a_run_directly_in_the_root_passes_the_shared_check(self):
        run = make_run(self.root / "r1")
        self.contain()
        session.preflight(str(run))  # no refusal
        session.preflight(str(self.root / "." / "r1"))

    def test_without_the_variable_preflight_accepts_a_run_anywhere(self):
        session.preflight(str(make_run(self.elsewhere / "r1")))

    def test_the_hook_paths_go_through_preflight_too(self):
        run = make_run(self.elsewhere / "r1")
        self.contain()
        with self.assertRaises(session.Refusal) as ctx:
            session.preflight(str(run))
        self.assertEqual(ctx.exception.code, "RUN_OUTSIDE_ROOT")


class NoFetcher:
    bodies, log = [], []

    def get(self, url, **kw):
        raise AssertionError("the network was asked for " + url)


class SourcesFile(Base):
    def setUp(self):
        super().setUp()
        self.allowed = self.tmp / "allowed.md"
        self.allowed.write_text("hello\n", encoding="utf-8")
        self.secret = self.tmp / "secret.txt"
        self.secret.write_text("TOP SECRET\n", encoding="utf-8")
        self.listed = self.tmp / "audit.sources.json"
        self.listed.write_text(json.dumps([{"file": str(self.allowed)}]), encoding="utf-8")
        self.run = make_run(self.root / "r1")

    def fetch(self, *sources):
        return F.fetch_sources(self.run, list(sources), NoFetcher())

    def copies(self):
        return [p.read_bytes() for p in (self.run / "sources").iterdir()]

    def test_a_file_source_not_in_the_sources_file_is_refused_and_not_copied(self):
        os.environ[SOURCES_VAR] = str(self.listed)
        with self.assertRaises(session.Refusal) as ctx:
            self.fetch({"file": str(self.secret)})
        self.assertEqual(ctx.exception.code, "SOURCE_FILE_NOT_LISTED")
        self.assertIn(str(self.secret), ctx.exception.detail)
        self.assertNotIn(b"TOP SECRET\n", self.copies())
        self.assertFalse(any(p.read_bytes() == b"TOP SECRET\n" for p in (self.run / "http-bodies").iterdir()))

    def test_the_listed_file_is_fetched(self):
        os.environ[SOURCES_VAR] = str(self.listed)
        cache = self.fetch({"file": str(self.allowed)})
        self.assertEqual([v["status"] for v in cache.values()], [200])
        self.assertEqual(self.copies(), [b"hello\n"])

    def test_the_comparison_is_by_real_path(self):
        alias = self.tmp / "alias.md"
        alias.symlink_to(self.allowed)
        os.environ[SOURCES_VAR] = str(self.listed)
        self.assertEqual([v["status"] for v in self.fetch({"file": str(alias)}).values()], [200])
        # and a link that points at the secret is not the listed file
        trick = self.tmp / "trick.md"
        trick.symlink_to(self.secret)
        self.listed.write_text(json.dumps([{"file": str(trick)}, {"url": "https://example.com/"}]), encoding="utf-8")
        with self.assertRaises(session.Refusal):
            self.fetch({"file": str(self.allowed)})

    def test_a_url_source_is_not_affected(self):
        os.environ[SOURCES_VAR] = str(self.listed)

        class Fetcher:
            bodies, log = [], []

            def get(self, url, **kw):
                return {"status": 404, "content_type": "", "body": b"", "final_url": url, "redirects": 0}
        try:
            F.fetch_sources(self.run, [{"url": "https://example.com/"}], Fetcher())
        except session.Refusal as e:
            self.fail(f"a url source was refused: {e}")
        except Exception:
            pass  # whatever the stub's shape does, it is not this check

    def test_an_unreadable_sources_file_refuses_every_file_source(self):
        os.environ[SOURCES_VAR] = str(self.tmp / "missing.json")
        with self.assertRaises(session.Refusal) as ctx:
            self.fetch({"file": str(self.allowed)})
        self.assertEqual(ctx.exception.code, "SOURCE_FILE_NOT_LISTED")

    def test_without_the_variable_any_file_is_read(self):
        cache = self.fetch({"file": str(self.secret)})
        self.assertEqual([v["status"] for v in cache.values()], [200])

    def test_the_fetch_command_refuses_too(self):
        (self.run / "request-sources.json").write_text(json.dumps([{"file": str(self.secret)}]), encoding="utf-8")
        os.environ[SOURCES_VAR] = str(self.listed)
        os.environ[ROOT_VAR] = str(self.root)
        code, _out, err = run_cli(["fetch", self.run])
        self.assertEqual(code, 3, err)
        self.assertTrue(err.startswith("SOURCE_FILE_NOT_LISTED: "), err)
        self.assertNotIn(b"TOP SECRET\n", self.copies())


class InitSourcesIsGosFile(Base):
    """init --sources reads a JSON file into the run's request-sources.json: under `onedroid audit` it must be the file
    Go wrote (ARGUS_CLAIMS_SOURCES), or the session could copy any JSON file it can read into a run (found by talos's
    attack on the containment commit, 2 Dec 2026)."""

    def setUp(self):
        super().setUp()
        self.go_file = self.root / "r1.sources.json"
        self.go_file.write_text('[{"url": "https://example.com/"}]', encoding="utf-8")
        self.other = self.elsewhere / "private.json"
        self.other.write_text('[{"url": "https://private.example/"}]', encoding="utf-8")
        os.environ[ROOT_VAR] = str(self.root)
        os.environ[SOURCES_VAR] = str(self.go_file)

    def init(self, sources):
        return run_cli(["init", self.root / "r1", "--publisher", "Acme", "--domain", "acme.example", "--sources",
                        sources, "--front-door", "session", "--no-exclusions", "--no-previous-run"])

    def test_gos_sources_file_is_read(self):
        code, _out, err = self.init(self.go_file)
        self.assertEqual(code, 0, err)
        self.assertIn("example.com", (self.root / "r1" / "request-sources.json").read_text(encoding="utf-8"))

    def test_another_json_file_is_refused_and_nothing_is_written(self):
        code, out, err = self.init(self.other)
        self.assertEqual(code, 3, (out, err))
        self.assertTrue(err.startswith("SOURCES_NOT_GOS_FILE: "), err)
        self.assertFalse((self.root / "r1").exists())

    def test_the_comparison_is_by_real_path(self):
        (self.elsewhere / "hop").symlink_to(self.go_file)
        code, _out, err = self.init(self.elsewhere / "hop")
        self.assertEqual(code, 0, err)

    def test_without_the_variable_any_sources_file_is_read(self):
        os.environ.pop(SOURCES_VAR)
        code, _out, err = self.init(self.other)
        self.assertEqual(code, 0, err)


class SymlinkSafeWrites(Base):
    def setUp(self):
        super().setUp()
        self.run = make_run(self.root / "r1")
        self.victim = self.tmp / "victim.txt"
        self.victim.write_text("KEEP\n", encoding="utf-8")

    def link(self, name):
        path = self.run / name
        path.symlink_to(self.victim)
        return path

    def assertSafe(self, path):
        self.assertEqual(self.victim.read_text(encoding="utf-8"), "KEEP\n", "wrote through the link")
        self.assertFalse(path.is_symlink(), f"{path.name} is still a link")
        self.assertTrue(path.is_file())

    def test_gates_json(self):
        path = self.link("gates.json")
        with mock.patch.object(gates, "run_gates", return_value={"gates": [], "outcome": "PASS"}), \
                contextlib.redirect_stdout(io.StringIO()):
            gates.main([str(self.run), "--out", str(path)])
        self.assertSafe(path)
        self.assertIn("PASS", path.read_text(encoding="ascii"))

    def test_verdicts_jsonl(self):
        path = self.link("verdicts.jsonl")
        with mock.patch.object(verdict, "load_run", return_value=[]), contextlib.redirect_stdout(io.StringIO()):
            verdict.main([str(self.run), "--out", str(path)])
        self.assertSafe(path)

    def test_register_jsonl(self):
        path = self.link("register.jsonl")
        with mock.patch.object(register, "build_register", return_value=[]):
            register.main([str(self.run), "--run-id", "r1", "--domain", "d", "--out", str(path)])
        self.assertSafe(path)

    def test_todo_json(self):
        path = self.link("todo.json")
        with mock.patch.object(todo, "todo", return_value=[]):
            todo.main([str(self.run), "--out", str(path)])
        self.assertSafe(path)

    def test_movement_json_and_md(self):
        j, m = self.link("movement.json"), self.link("MOVEMENT.md")
        with mock.patch.object(movement, "movement_between", return_value={"moved": []}), \
                mock.patch.object(movement, "to_markdown", return_value="# m\n"), contextlib.redirect_stdout(io.StringIO()):
            movement.main(["a", "b", "--json", str(j), "--md", str(m)])
        self.assertSafe(j)
        self.assertSafe(m)

    def test_merge_writes_verdicts_register_todo_and_report(self):
        names = ["verdicts.jsonl", "register.jsonl", "todo.json", "report.md"]
        paths = [self.link(n) for n in names]
        files = {n: b"new\n" for n in names}
        with mock.patch.object(merge_run, "build_files", return_value=(files, [])):
            merge_run.merge_run(self.run, self.run, "r1", "d")
        for path in paths:
            self.assertSafe(path)
            self.assertEqual(path.read_bytes(), b"new\n")

    def test_fetch_outputs_and_the_log(self):
        class Fetcher:
            bodies, log = [], [{"url": "https://example.com/"}]
        self.link("sources.sha256")
        log = self.link("fetch-log.jsonl")
        try:
            F.fetch_sources(self.run, [], Fetcher())
        except session.Refusal:
            pass  # refusing the append is allowed; writing through is not
        self.assertEqual(self.victim.read_text(encoding="utf-8"), "KEEP\n")
        self.assertTrue(log.is_symlink() or log.read_text(encoding="utf-8"))

    def test_the_shared_writer_replaces_a_link_and_never_follows_it(self):
        import containment as K
        path = self.link("out.txt")
        K.write_text(path, "new\n", "utf-8")
        self.assertSafe(path)
        self.assertEqual(path.read_text(encoding="utf-8"), "new\n")
        blob = self.link("blob.bin")
        K.write_bytes(blob, b"\x00\x01")
        self.assertSafe(blob)

    def test_the_shared_writer_keeps_the_umask_mode_and_leaves_no_temp(self):
        import containment as K
        path = self.run / "plain.txt"
        old = os.umask(0o022)
        try:
            K.write_text(path, "x", "utf-8")
        finally:
            os.umask(old)
        self.assertEqual(path.stat().st_mode & 0o777, 0o644)
        self.assertEqual(sorted(p.name for p in self.run.iterdir() if p.name.endswith(".tmp")), [])

    def test_the_shared_append_refuses_a_link(self):
        import containment as K
        path = self.link("fetch-log.jsonl")
        with self.assertRaises(session.Refusal) as ctx:
            K.append_text(path, "row\n", "utf-8")
        self.assertEqual(ctx.exception.code, "OUTPUT_IS_SYMLINK")
        self.assertEqual(self.victim.read_text(encoding="utf-8"), "KEEP\n")
        plain = self.run / "log.jsonl"
        K.append_text(plain, "a\n", "utf-8")
        K.append_text(plain, "b\n", "utf-8")
        self.assertEqual(plain.read_text(encoding="utf-8"), "a\nb\n")

    def test_an_append_refuses_a_hard_link_too(self):
        """O_NOFOLLOW stops only symlinks: a pre-placed hard link to a file outside would be appended to (trilix's
        probe C10, 2 Dec 2026). Both append paths refuse a file with more than one link."""
        import containment as K
        hard = self.run / "fetch-log.jsonl"
        os.link(self.victim, hard)
        with self.assertRaises(session.Refusal) as ctx:
            K.append_text(hard, "row\n", "utf-8")
        self.assertEqual(ctx.exception.code, "OUTPUT_IS_LINKED")
        hard2 = self.run / "model-calls.jsonl"
        os.link(self.victim, hard2)
        with self.assertRaises(OSError):
            with open(hard2, "ab", opener=K.nofollow_opener) as fh:
                fh.write(b"row\n")
        self.assertEqual(self.victim.read_text(encoding="utf-8"), "KEEP\n")

    def test_no_run_output_is_written_any_other_way(self):
        """The writers above are the only way these modules write: a new direct write would skip the check."""
        direct = re.compile(r"(?<!CT)\.write_text\(|(?<!CT)\.write_bytes\(|\bopen\([^)]*[\"'](?:wb?|ab?)[\"']")
        found = []
        for name in ("gates", "verdict", "register", "todo", "movement", "merge_run", "corpus", "fetch", "session",
                     "claims_harness"):
            for n, line in enumerate((TOOLKIT / f"{name}.py").read_text(encoding="utf-8").splitlines(), 1):
                if direct.search(line) and not line.lstrip().startswith("#"):
                    found.append(f"{name}.py:{n}: {line.strip()}")
        self.assertEqual(found, [])


if __name__ == "__main__":
    unittest.main()
