# SPDX-License-Identifier: Apache-2.0
""" step 1: the command line . The .pyz is built once
with build_pyz.py and run as `python3 -I <pyz> <command>` from an empty folder; the wrapped scripts are the oracles."""
import ast
import contextlib
import hashlib
import io
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
RUNS = TOOLKIT.parent / "testdata" / "runs"
R5, R6 = RUNS / "onedroid-2026-10-28-r5", RUNS / "onedroid-2026-10-28-r6"
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import jsonlimit as JL  # noqa: E402
import test_gates as TG  # noqa: E402

LINE = re.compile(r"\A([A-Z][A-Z_]+): (.+)\n?\Z")
TIMEOUT = 600
STATE = {}


def setUpModule():
    STATE["tmp"] = tempfile.TemporaryDirectory()
    root = pathlib.Path(STATE["tmp"].name)
    STATE["pyz"] = root / "argus-claims.pyz"
    STATE["empty"] = root / "empty"
    STATE["empty"].mkdir()
    done = subprocess.run([sys.executable, "-I", "-B", str(TOOLKIT / "build_pyz.py"), str(STATE["pyz"])],
                          capture_output=True, text=True, timeout=TIMEOUT)
    if done.returncode != 0:
        raise RuntimeError(f"build failed: {done.stdout}{done.stderr}")
    STATE["build"] = json.loads(done.stdout)


def tearDownModule():
    STATE["tmp"].cleanup()


def pyz(*args, cwd=None, env=None):
    return subprocess.run([sys.executable, "-I", str(STATE["pyz"]), *map(str, args)], capture_output=True, text=True,
                          cwd=cwd or STATE["empty"], timeout=TIMEOUT, env=env)


def source(*args, cwd=None):
    return subprocess.run([sys.executable, "-I", "-B", str(TOOLKIT / "cli.py"), *map(str, args)], capture_output=True,
                          text=True, cwd=cwd or STATE["empty"], timeout=TIMEOUT)


def script(name, *args):
    return subprocess.run([sys.executable, "-I", "-B", str(TOOLKIT / name), *map(str, args)], capture_output=True,
                          text=True, cwd=STATE["empty"], timeout=TIMEOUT)


def tree(path):
    """sha256 over every path under `path` and every file's bytes; fetch-log.jsonl without each row's elapsed ms."""
    path = pathlib.Path(path)
    if not path.exists():
        return None
    h = hashlib.sha256()
    for p in sorted(path.rglob("*")):
        rel = p.relative_to(path).as_posix()
        h.update(rel.encode() + b"\0")
        if p.is_file():
            data = p.read_bytes()
            if p.name == "fetch-log.jsonl":
                rows = [json.loads(line) for line in data.decode().splitlines()]
                data = "\n".join(json.dumps({k: v for k, v in r.items() if k != "ms"}, sort_keys=True)
                                 for r in rows).encode()
            h.update(data + b"\0")
    return h.hexdigest()


def write_json(path, value):
    pathlib.Path(path).write_text(json.dumps(value, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")


def stamp(run, **extra):
    """Give a fixture run what step 1's preflight needs: run_id (its folder name), exclusions and front_door."""
    meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
    meta.update({"run_id": run.name, "exclusions": [], "front_door": "session"}, **extra)
    write_json(run / "run.json", meta)
    return run


def make_synth(dest):
    scratch = pathlib.Path(tempfile.mkdtemp())
    shutil.move(str(TG.make_run(scratch)), str(dest))
    shutil.rmtree(scratch)
    return stamp(dest)


def make_r6(dest):
    shutil.copytree(R6, dest)
    return stamp(dest)


def make_synth_service(dest):
    """The synthetic run on the service door: gates adds no holdout gate to it (Q-2), so it passes."""
    run = make_synth(dest)
    meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
    write_json(run / "run.json", {**meta, "front_door": "service"})
    return run


def make_synth_offline(dest):
    """The synthetic run with its claims' sources on http://: the harness records them error:offline, and check's
    pre-fetch never fetches http://, so check stays the script's byte for byte."""
    run = make_synth(dest)
    text = (run / "claims.jsonl").read_text(encoding="utf-8").replace('"https://acme.example/"',
                                                                      '"http://acme.example/"')
    (run / "claims.jsonl").write_text(text, encoding="utf-8")
    return run


def gated(make, *args):
    """: merge refuses a gates.json that isn't current, so a merge fixture gets one first (: "'s
    merge fixtures get a current gates.json first")."""
    def maker(dest):
        run = make(dest)
        done = subprocess.run([sys.executable, "-I", "-B", str(TOOLKIT / "gates.py"), str(run), *map(str, args),
                               "--out", str(run / "gates.json")], capture_output=True, text=True, timeout=TIMEOUT)
        if not (run / "gates.json").is_file():
            raise RuntimeError(done.stdout + done.stderr)
        return run
    return maker


CACHED = {"https://acme.example/": b"# Acme\nAcme answers in under a second.\n",
          "https://acme.example/pricing": b"# Pricing\nPlans start at 10 dollars.\n"}
FETCH_SOURCES = [{"url": "https://acme.example/"}, {"url": "https://acme.example/pricing"},
                 {"social_profile": "https://x.com/acme"}, {"bogus": 1}, 7]


def make_fetch_cached(dest, sources=FETCH_SOURCES, cached=CACHED):
    """Every url source is already in http-cache.json, so fetch never dials ."""
    (dest / "sources").mkdir(parents=True)
    (dest / "http-bodies").mkdir()
    cache = {}
    for i, (url, body) in enumerate(cached.items()):
        digest = hashlib.sha256(body).hexdigest()
        (dest / "http-bodies" / digest).write_bytes(body)
        (dest / "sources" / f"acme.example-{i}.md").write_bytes(body)
        cache[url] = {"status": 200, "sha256": digest, "content_type": "text/markdown"}
    (dest / "http-cache.json").write_text(json.dumps(cache, indent=1, sort_keys=True) + "\n", encoding="utf-8")
    write_json(dest / "run.json", {"run_id": dest.name, "publisher": "Acme", "domain": "acme.example",
                                   "front_door": "session", "exclusions": [], "toolkit_version": "source",
                                   "fetched_at": "2026-11-06T10:00:00Z"})
    (dest / "request-sources.json").write_text(json.dumps(sources), encoding="utf-8")
    return dest


def make_fetch_refused(dest):
    """Every source refused before any connection: NO_SOURCES, exit 1."""
    return make_fetch_cached(dest, [{"url": "http://localhost/"}, {"url": "https://127.0.0.1/"}], cached={})


class Base(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)

    def tearDown(self):
        self._tmp.cleanup()

    def assertRefused(self, done, code, run=None, before=None):
        """: exit 3, one stderr line `<CODE>: <detail>` of at most 300 detail characters, no traceback,
        nothing on stdout, nothing changed in the run folder."""
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertEqual(done.stdout, "")
        m = LINE.match(done.stderr)
        self.assertIsNotNone(m, repr(done.stderr))
        self.assertEqual(m.group(1), code, done.stderr)
        self.assertLessEqual(len(m.group(2)), 300)
        self.assertNotIn("Traceback", done.stderr)
        if run is not None:
            self.assertEqual(tree(run), before)
        return m.group(2)


class Preflight(Base):
    """ on each of fetch, check, gates and merge, and their order."""
    COMMANDS = ("fetch", "check", "gates", "merge")

    def synth(self):
        return make_synth(self.root / "run")

    def refuse_all(self, run, code, detail_has=None):
        before = tree(run)
        for command in self.COMMANDS:
            with self.subTest(command=command):
                detail = self.assertRefused(pyz(command, run), code, run, before)
                if detail_has is not None:
                    self.assertIn(detail_has, detail)

    def test_no_run_json_is_run_not_found(self):
        empty = self.root / "nothing-here"
        empty.mkdir()
        self.refuse_all(empty, "RUN_NOT_FOUND")
        self.refuse_all(self.root / "missing", "RUN_NOT_FOUND")

    def test_run_json_not_an_object(self):
        run = self.synth()
        for text in ("[]", "{", "", '"run"', "null"):
            with self.subTest(text=text):
                (run / "run.json").write_text(text, encoding="utf-8")
                self.refuse_all(run, "RUN_JSON_INVALID")

    def test_each_field_and_the_first_bad_one_is_named(self):
        run = self.synth()
        good = json.loads((run / "run.json").read_text(encoding="utf-8"))
        cases = [({"run_id": None}, "run_id"), ({"run_id": ""}, "run_id"), ({"run_id": "other"}, "run_id"),
                 ({"run_id": 7}, "run_id"), ({"publisher": ""}, "publisher"), ({"publisher": 5}, "publisher"),
                 ({"publisher": None}, "publisher"), ({"domain": ""}, "domain"), ({"domain": None}, "domain"),
                 ({"front_door": "web"}, "front_door"), ({"front_door": None}, "front_door"),
                 ({"publisher": "", "domain": "", "front_door": "x"}, "publisher"),
                 ({"domain": "", "front_door": "x"}, "domain"),
                 ({"run_id": "x", "publisher": "", "exclusions": None}, "run_id")]
        for change, field in cases:
            with self.subTest(change=change):
                meta = {k: v for k, v in {**good, **change}.items() if v is not None}
                write_json(run / "run.json", meta)
                self.refuse_all(run, "RUN_JSON_INVALID", field)

    def test_exclusions_must_be_a_list(self):
        run = self.synth()
        good = json.loads((run / "run.json").read_text(encoding="utf-8"))
        for value in (None, "x", {}, 0):
            with self.subTest(value=value):
                meta = {k: v for k, v in good.items() if k != "exclusions"}
                if value is not None:
                    meta["exclusions"] = value
                write_json(run / "run.json", meta)
                self.refuse_all(run, "EXCLUSIONS_UNKNOWN", "run.json has no exclusions list ([] says there are none)")

    def test_an_empty_exclusions_list_passes(self):  # a service run: no holdout gate to fail
        run = make_synth_service(self.root / "run")
        self.assertEqual(pyz("gates", run).returncode, 0)

    def test_the_folder_name_is_the_run_id(self):  # gate.py's draw seeds with the folder name
        run = self.synth()
        renamed = run.rename(self.root / "renamed")
        self.refuse_all(renamed, "RUN_JSON_INVALID", "run_id")


class Commands(Base):
    def test_fetch_without_request_sources(self):
        run = make_fetch_cached(self.root / "f")
        (run / "request-sources.json").unlink()
        before = tree(run)
        detail = self.assertRefused(pyz("fetch", run), "INPUT_INVALID", run, before)
        self.assertIn("request-sources.json", detail)

    def test_check_without_claims_or_sources(self):  # and NO_CLAIMS first when both are missing
        run = make_synth(self.root / "run")
        (run / "sources.sha256").unlink()
        before = tree(run)
        self.assertRefused(pyz("check", run), "NOT_FETCHED", run, before)
        (run / "claims.jsonl").unlink()
        before = tree(run)
        self.assertRefused(pyz("check", run), "NO_CLAIMS", run, before)
        run2 = make_synth(self.root / "run2")
        (run2 / "claims.jsonl").unlink()
        before = tree(run2)
        self.assertRefused(pyz("check", run2), "NO_CLAIMS", run2, before)

    def test_preflight_comes_before_the_commands_own_refusals(self):
        run = make_synth(self.root / "run")
        (run / "claims.jsonl").unlink()
        meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
        del meta["exclusions"]
        write_json(run / "run.json", meta)
        before = tree(run)
        self.assertRefused(pyz("check", run), "EXCLUSIONS_UNKNOWN", run, before)

    def test_unknown_and_later_steps_are_usage_errors(self):  # no stub commands
        for command in ("list", "grade", "holdout", "tools", "publish", "nonsense"):
            with self.subTest(command=command):
                done = pyz(command, self.root)
                self.assertEqual(done.returncode, 2, done.stdout + done.stderr)
        self.assertEqual(pyz().returncode, 2)

    def test_options_the_step_does_not_offer(self):  # no --rules or --low-rule
        run = make_synth(self.root / "run")
        for args in (("gates", run, "--rules", "x.json"), ("gates", run, "--low-rule", "note-text"),
                     ("merge", run, "--run-id", "x"), ("init", self.root / "n", "--previous-run", run)):
            with self.subTest(args=args):
                self.assertEqual(pyz(*args).returncode, 2)

    def test_version(self):
        done = pyz("version")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads(done.stdout), {"toolkit_version": STATE["build"]["toolkit_version"],
                                                   "python": "%d.%d.%d" % sys.version_info[:3]})
        self.assertEqual(done.stdout.count("\n"), 1)
        self.assertEqual(json.loads(source("version").stdout)["toolkit_version"], "source")

    def test_every_command_has_help(self):
        for command in ("init", "fetch", "check", "gates", "merge", "version"):
            with self.subTest(command=command):
                done = pyz(command, "--help")
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertIn("usage", done.stdout.lower())


class Init(Base):
    """"""

    def setUp(self):
        super().setUp()
        self.sources = self.root / "sources.json"
        self.sources_bytes = b'[ {"url": "https://acme.example/"},\n  {"social_profile": "https://x.com/acme"} ]\n'
        self.sources.write_bytes(self.sources_bytes)
        self.rules = self.root / "rules.json"
        self.rule_list = [{"kind": "markers", "files": "*.md", "start": "claims-register:start",
                           "end": "claims-register:end"}]
        write_json(self.rules, self.rule_list)

    def init(self, run, *extra, publisher="Acmé Ltd", domain="acme.example", door="session", runner=None,
             exclusions=True):
        args = ["init", run, "--publisher", publisher, "--domain", domain, "--sources", self.sources,
                "--front-door", door]
        args += ["--exclusions", self.rules] if exclusions else ["--no-exclusions"]
        return (runner or pyz)(*args, *extra)

    def expected(self, run, exclusions, version, door="session", publisher="Acmé Ltd"):
        return (json.dumps({"run_id": run.name, "publisher": publisher, "domain": "acme.example", "front_door": door,
                            "exclusions": exclusions, "toolkit_version": version}, indent=1, ensure_ascii=False)
                + "\n").encode()

    def test_the_run_json_bytes_and_the_sources_copy(self):
        run = self.root / "runs" / "acme-2026-11-06"
        done = self.init(run)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual((run / "run.json").read_bytes(),
                         self.expected(run, self.rule_list, STATE["build"]["toolkit_version"]))
        self.assertEqual((run / "request-sources.json").read_bytes(), self.sources_bytes)
        self.assertEqual(sorted(p.name for p in run.iterdir()), ["request-sources.json", "run.json"])
        self.assertEqual(done.stdout.count("\n"), 1)
        self.assertEqual(json.loads(done.stdout), {"run_id": run.name, "run_dir": str(run.resolve())})
        self.assertEqual(done.stderr, "")

    def test_no_exclusions_and_the_service_door(self):
        run = self.root / "svc"
        done = self.init(run, door="service", exclusions=False)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual((run / "run.json").read_bytes(), self.expected(run, [], STATE["build"]["toolkit_version"],
                                                                         door="service"))

    def test_from_the_source_tree_the_version_is_source(self):
        run = self.root / "src"
        done = self.init(run, runner=source)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual((run / "run.json").read_bytes(), self.expected(run, self.rule_list, "source"))

    def test_an_existing_empty_folder_is_fine(self):
        run = self.root / "empty-run"
        run.mkdir()
        self.assertEqual(self.init(run).returncode, 0)

    def test_what_init_writes_passes_preflight(self):  # init's run.json is one the other commands accept
        run = self.root / "fresh"
        self.assertEqual(self.init(run).returncode, 0)
        done = pyz("check", run)
        self.assertRefused(done, "NO_CLAIMS")

    def refuse(self, run, code, *extra, detail_has=None, **kw):
        existed = run.exists()
        before = tree(run)
        detail = self.assertRefused(self.init(run, *extra, **kw), code)
        self.assertEqual(run.exists(), existed)
        self.assertEqual(tree(run), before)
        if detail_has:
            self.assertIn(detail_has, detail)

    def test_run_exists(self):
        run = self.root / "taken"
        run.mkdir()
        (run / "run.json").write_text("{}", encoding="utf-8")
        self.refuse(run, "RUN_EXISTS")
        other = self.root / "not-empty"
        other.mkdir()
        (other / "notes.txt").write_text("x", encoding="utf-8")
        self.refuse(other, "RUN_EXISTS")

    def test_bad_run_id(self):
        for name in ("-lead", ".lead", "a" * 65, "with space", "é", "a/b".replace("/", "\\")):
            with self.subTest(name=name):
                self.refuse(self.root / name, "BAD_RUN_ID")
        for name in ("a", "A1", "a" * 64, "r6.b_c-d"):
            with self.subTest(name=name):
                self.assertEqual(self.init(self.root / name).returncode, 0)

    def test_publisher_domain_and_sources(self):
        for publisher in ("", " Acme", "Acme ", "x" * 121, "a{{b", "a}}b", "Ac\nme"):
            with self.subTest(publisher=publisher):
                self.refuse(self.root / "p", "INPUT_INVALID", publisher=publisher, detail_has="publisher")
        for domain in ("Acme.example", "acme", "acme.example.", "https://acme.example", ""):
            with self.subTest(domain=domain):
                self.refuse(self.root / "d", "INPUT_INVALID", domain=domain, detail_has="domain")
        for content in (b"", b"{", b"{}", b"[]", json.dumps([{"url": "https://a.example/"}] * 51).encode(), b'"x"'):
            with self.subTest(content=content[:20]):
                self.sources.write_bytes(content)
                self.refuse(self.root / "s", "INPUT_INVALID", detail_has="sources")
        self.sources.write_bytes(json.dumps([{"url": "https://a.example/"}] * 50).encode())
        self.assertEqual(self.init(self.root / "fifty").returncode, 0)
        self.sources.unlink()
        self.refuse(self.root / "s2", "INPUT_INVALID", detail_has="sources")

    def test_bad_exclusions(self):
        for content in (b"", b"{", b"{}", b'[{"kind": "nope"}]', b'"x"'):
            with self.subTest(content=content):
                self.rules.write_bytes(content)
                self.refuse(self.root / "e", "BAD_EXCLUSIONS")

    def test_the_order_of_refusals(self):
        self.rules.write_bytes(b"{")
        taken = self.root / "-taken"
        taken.mkdir()
        (taken / "run.json").write_text("{}", encoding="utf-8")
        self.refuse(taken, "RUN_EXISTS", publisher="")
        self.refuse(self.root / "-bad", "BAD_RUN_ID", publisher="")
        self.refuse(self.root / "ok1", "INPUT_INVALID", publisher="", domain="X", detail_has="publisher")
        self.sources.write_bytes(b"{")
        self.refuse(self.root / "ok2", "INPUT_INVALID", domain="X", detail_has="domain")
        self.refuse(self.root / "ok3", "INPUT_INVALID", detail_has="sources")

    def test_usage_errors(self):  # exactly one of the exclusions flags; the door is required
        run = self.root / "u"
        base = ["init", run, "--publisher", "Acme", "--domain", "acme.example", "--sources", self.sources]
        for extra in ([], ["--front-door", "session"], ["--front-door", "web", "--no-exclusions"],
                      ["--front-door", "session", "--no-exclusions", "--exclusions", self.rules],
                      ["--no-exclusions"]):
            with self.subTest(extra=extra):
                done = pyz(*base, *extra)
                self.assertEqual(done.returncode, 2, done.stdout + done.stderr)
                self.assertFalse(run.exists())


class Floor(unittest.TestCase):
    """: the floor check, readable by an old Python."""

    def test_the_check(self):
        import pyz_main
        self.assertEqual(pyz_main.floor_problem((3, 11, 9, "final", 0)),
                         "PYTHON_TOO_OLD: argus-claims needs Python 3.12 or newer; this is 3.11.9")
        self.assertEqual(pyz_main.floor_problem((2, 7, 18, "final", 0)),
                         "PYTHON_TOO_OLD: argus-claims needs Python 3.12 or newer; this is 2.7.18")
        self.assertIsNone(pyz_main.floor_problem((3, 12, 0, "final", 0)))
        self.assertIsNone(pyz_main.floor_problem((3, 13, 1, "final", 0)))

    def test_it_parses_as_python_3_7_without_f_strings(self):
        text = (TOOLKIT / "pyz_main.py").read_text(encoding="utf-8")
        tree_ = ast.parse(text, feature_version=(3, 7))
        self.assertFalse([n for n in ast.walk(tree_) if isinstance(n, ast.JoinedStr)])

    def test_an_old_python_gets_the_line_and_exit_3_before_any_toolkit_import(self):  # QA breakage P03
        toolkit = sorted(p.stem for p in TOOLKIT.glob("*.py"))
        code = "\n".join([
            "import runpy, sys",
            "sys.version_info = (3, 11, 9, 'final', 0)",
            "sys.argv = ['argus-claims.pyz', 'version']",
            "try:",
            "    runpy.run_path(%r, run_name='__main__')" % str(STATE["pyz"]),
            "except SystemExit as e:",
            "    code = e.code",
            "sys.stdout.write(repr(sorted(set(sys.modules) & set(%r))))" % toolkit,
            "sys.exit(code)"])
        done = subprocess.run([sys.executable, "-I", "-c", code], capture_output=True, text=True,
                              cwd=STATE["empty"], timeout=TIMEOUT)
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertEqual(done.stderr, "PYTHON_TOO_OLD: argus-claims needs Python 3.12 or newer; this is 3.11.9\n")
        self.assertEqual(done.stdout, "[]")  # no toolkit module was imported before the check


class StageError(unittest.TestCase):
    """, in-process: a stage that raises gives one line and exit 3."""

    def run_cli(self, argv):
        import cli
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = cli.main(argv)
        return code, out.getvalue(), err.getvalue()

    def test_a_stage_that_raises(self):
        import cli
        with tempfile.TemporaryDirectory() as tmp:
            run = make_synth(pathlib.Path(tmp) / "run")
            with mock.patch.object(cli.gates, "main", side_effect=RuntimeError("boom\nsecond line " + "x" * 400)):
                code, out, err = self.run_cli(["gates", str(run)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        m = LINE.match(err)
        self.assertIsNotNone(m, repr(err))
        self.assertEqual(m.group(1), "STAGE_ERROR")
        self.assertTrue(m.group(2).startswith("gates: RuntimeError: boom"), err)
        self.assertLessEqual(len(m.group(2)), 300)
        self.assertNotIn("Traceback", err)

    def test_a_merge_that_raises_runs_no_movement(self):
        import cli
        with tempfile.TemporaryDirectory() as tmp:
            run = make_synth(pathlib.Path(tmp) / "run")
            with mock.patch.object(cli.merge_run, "main", side_effect=KeyError("fetched_at")), \
                    mock.patch.object(cli.session, "gates_current", return_value=None), \
                    mock.patch.object(cli.movement, "main") as moved:  # gates_current:, tested in test_session
                code, out, err = self.run_cli(["merge", str(run), "--baseline", str(R5)])
            self.assertFalse((run / "movement.json").exists())
        self.assertEqual(code, 3)
        self.assertTrue(err.startswith("STAGE_ERROR: merge: KeyError: "), err)
        moved.assert_not_called()


class SameAsScripts(Base):
    """: on copies of one fixture, run at the same path one after the other, the .pyz command and the script it
    wraps give the same exit code, stdout and run-folder bytes."""

    def compare(self, make, name, script_runs, pyz_args, want_code):
        run = self.root / name
        make(run)
        outs = [script(*args(run)) for args in script_runs]
        s_code = next((o.returncode for o in outs if o.returncode), 0)
        s_out, s_tree = "".join(o.stdout for o in outs), tree(run)
        self.assertEqual(s_code, want_code, "".join(o.stdout + o.stderr for o in outs))  # the fixture does what we think
        shutil.rmtree(run)
        make(run)
        done = pyz(*pyz_args(run))
        self.assertEqual(done.returncode, s_code, done.stdout + done.stderr)
        self.assertEqual(done.stdout, s_out)
        self.assertEqual(tree(run), s_tree)
        return run

    def test_fetch_from_the_cache(self):
        run = self.compare(make_fetch_cached, "fetch-run",
                           [lambda r: ("fetch.py", r, r / "request-sources.json")], lambda r: ("fetch", r), 0)
        cache = json.loads((run / "http-cache.json").read_text(encoding="utf-8"))
        self.assertEqual(cache["social:https://x.com/acme"]["status"], "error:platform-not-supported")
        self.assertEqual(sum(v["status"] == "error:bad-source" for v in cache.values()), 2)

    def test_fetch_with_every_source_refused(self):  # the stage's own exit 1 passes through
        run = self.compare(make_fetch_refused, "refused-run",
                           [lambda r: ("fetch.py", r, r / "request-sources.json")], lambda r: ("fetch", r), 1)
        self.assertTrue((run / "fetch-log.jsonl").read_text(encoding="utf-8"))

    def test_check(self):  # with no https URL to pre-fetch, check is the script's
        run = self.compare(make_synth_offline, "run", [lambda r: ("claims_harness.py", "check", r, "--offline")],
                           lambda r: ("check", r), 0)
        statuses = [c["status"] for line in (run / "checks.jsonl").read_text(encoding="utf-8").splitlines()
                    for c in json.loads(line)["checks"] if c["check"] == "http-get"]
        self.assertTrue(statuses)
        self.assertEqual(set(statuses), {"error:offline"})


    def test_gates_pass(self):  # a service run, so no holdout gate
        run = self.compare(make_synth_service, "run", [lambda r: ("gates.py", r, "--out", r / "gates.json")],
                           lambda r: ("gates", r), 0)
        self.assertEqual(json.loads((run / "gates.json").read_text(encoding="utf-8"))["outcome"], "pass")



    def test_merge(self):  # run_id and domain from run.json; a current gates.json first
        run = self.compare(gated(make_synth_service), "run", [lambda r: ("merge_run.py", r, "--run-id", "run",
                                                                         "--domain", "acme.example")],
                           lambda r: ("merge", r), 0)
        self.assertFalse((run / "movement.json").exists())



class BreakageGaps(Base):
    """QA's breakages our tests missed (argus-claims-qa/holdouts/breakages_cli_results.json), one test each."""

    def synth(self):
        return make_synth(self.root / "run")

    def test_c03_front_door_is_compared_exactly(self):
        run = self.synth()
        meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
        write_json(run / "run.json", {**meta, "front_door": "Session"})
        self.assertEqual(self.assertRefused(pyz("gates", run), "RUN_JSON_INVALID"), "front_door")

    def test_c04_run_not_found_names_the_run(self):
        missing = self.root / "missing"
        self.assertEqual(self.assertRefused(pyz("check", missing), "RUN_NOT_FOUND"),
                         f"{missing}: no run.json; run init first")

    def test_c18_a_trailing_newline_is_a_bad_run_id(self):  # step 2: the whole name must match
        sources = self.root / "s.json"
        sources.write_text('[{"url": "https://acme.example/"}]', encoding="utf-8")
        run = self.root / "trail\n"
        done = pyz("init", run, "--publisher", "Acme", "--domain", "acme.example", "--sources", sources,
                   "--front-door", "session", "--no-exclusions")
        self.assertRefused(done, "BAD_RUN_ID")
        self.assertFalse(run.exists())

    def test_c30_run_dir_is_absolute_for_a_relative_argument(self):
        (self.root / "s.json").write_text('[{"url": "https://acme.example/"}]', encoding="utf-8")
        done = pyz("init", "rel", "--publisher", "Acme", "--domain", "acme.example", "--sources", "s.json",
                   "--front-door", "session", "--no-exclusions", cwd=self.root)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads(done.stdout)["run_dir"], str((self.root / "rel").resolve()))

    def test_c32_the_missing_request_sources_detail(self):
        run = make_fetch_cached(self.root / "f")
        (run / "request-sources.json").unlink()
        self.assertEqual(self.assertRefused(pyz("fetch", run), "INPUT_INVALID"), "request-sources.json missing")

    def test_c31_c37_every_flag_reaches_the_stage_as_given(self):
        import cli
        run = self.synth()
        (run / "request-sources.json").write_text("[]", encoding="utf-8")
        r = str(run)
        cases = [
            (cli.fetch, ["fetch", r, "--extra-blocked", "10.0.0.0/8", "--extra-blocked", "192.168.0.0/16"],
             [r, os.path.join(r, "request-sources.json"), "--extra-blocked", "10.0.0.0/8", "--extra-blocked",
              "192.168.0.0/16"]),
            (cli.claims_harness, ["check", r], ["claims_harness.py", "check", r, "--offline"]),
            (cli.gates, ["gates", r, "--baseline", "B", "--previous", "P", "--flip-rate", "0.050"],
             [r, "--out", os.path.join(r, "gates.json"), "--baseline", "B", "--previous", "P", "--flip-rate",
              "0.050"]),
            (cli.merge_run, ["merge", r], [r, "--run-id", "run", "--domain", "acme.example"]),
        ]
        current = mock.patch.object(cli.session, "gates_current", return_value=None)  # tested in test_session
        current.start()
        self.addCleanup(current.stop)
        for module, argv, want in cases:
            with self.subTest(command=argv[0]):
                with mock.patch.object(module, "main", return_value=0) as main:
                    self.assertEqual(run_cli(argv)[0], 0)
                main.assert_called_once_with(want)
        with mock.patch.object(cli.merge_run, "main", return_value=0), \
                mock.patch.object(cli.movement, "main", return_value=0) as moved:
            self.assertEqual(run_cli(["merge", r, "--baseline", "B"])[0], 0)
        moved.assert_called_once_with(["B", r, "--json", os.path.join(r, "movement.json"), "--md",
                                       os.path.join(r, "MOVEMENT.md")])

    def test_p02_the_floor_compares_whole_versions(self):
        import pyz_main
        self.assertIsNone(pyz_main.floor_problem((4, 0, 0, "final", 0)))
        self.assertIsNotNone(pyz_main.floor_problem((2, 13, 0, "final", 0)))


class MutationTwentyThree(Base):
    """Mutation round 23's gaps (argus-claims-qa/mutation-build/results-23.json), one test each."""

    def setUp(self):
        super().setUp()
        self.sources = self.root / "s.json"
        self.sources.write_text('[{"url": "https://acme.example/"}]', encoding="utf-8")

    def init_args(self, run):
        return ["init", run, "--publisher", "Acme", "--domain", "acme.example", "--sources", self.sources,
                "--front-door", "session", "--no-exclusions"]

    def test_init_dot_is_the_current_folder(self):  # _target's '' / '.' branch
        here = self.root / "here"
        here.mkdir()
        done = pyz(*self.init_args("."), cwd=here)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads((here / "run.json").read_text(encoding="utf-8"))["run_id"], "here")

    def test_init_into_a_link_to_nowhere_makes_nothing(self):  # _target keeps the last part as given
        link = self.root / "dangling"
        link.symlink_to(self.root / "nowhere", target_is_directory=True)
        self.assertRefused(pyz(*self.init_args(link)), "RUN_EXISTS")
        self.assertFalse((self.root / "nowhere").exists())

    @unittest.skipIf(os.geteuid() == 0, "root ignores file modes")
    def test_an_unreadable_run_json_is_invalid(self):  # preflight catches OSError too
        run = make_synth(self.root / "run")
        (run / "run.json").chmod(0o000)
        try:
            self.assertRefused(pyz("gates", run), "RUN_JSON_INVALID")
        finally:
            (run / "run.json").chmod(0o644)

    def test_depth_counts_a_scalar_as_zero(self):
        import cli
        self.assertEqual([cli._depth(v) for v in (5, "x", None, [], {}, [[]], {"a": [1]}, [1, [2, [3]]])],
                         [0, 0, 0, 1, 1, 2, 2, 3])

    def test_init_and_version_return_zero(self):  # the int a caller of cli.main gets, not just the exit status
        self.assertEqual(run_cli(self.init_args(self.root / "r"))[0], 0)
        self.assertEqual(run_cli(["version"])[0], 0)

    def test_an_absolute_path_with_dot_dot(self):  # _target's walk starts at the anchor
        (self.root / "real").mkdir()
        done = pyz(*self.init_args(f"{self.root}/real/../absrun"))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertTrue((self.root / "absrun" / "run.json").is_file())

    def test_a_symlink_loop_is_refused(self):
        loop = self.root / "loop"
        loop.symlink_to(loop)
        done = pyz(*self.init_args(loop))
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertRegex(done.stderr, r"\A(RUN_NOT_WRITABLE|RUN_EXISTS|BAD_RUN_ID): ")

    def test_read_json_details(self):  # what each file is called in the refusal
        cases = [(["--sources", self.root / "missing.json"], "INPUT_INVALID", "sources: the file can't be read"),
                 (["--sources", self.root / "bad.json"], "INPUT_INVALID",
                  "sources: the file isn't UTF-8 JSON without a BOM"),
                 (["--exclusions", self.root / "bad.json"], "BAD_EXCLUSIONS",
                  "exclusions: the file isn't UTF-8 JSON without a BOM")]
        (self.root / "bad.json").write_text("{", encoding="utf-8")
        for extra, code, detail in cases:
            with self.subTest(detail=detail):
                args = self.init_args(self.root / "d")
                if extra[0] == "--sources":
                    args[args.index("--sources") + 1] = extra[1]
                else:
                    args[args.index("--no-exclusions")] = "--exclusions"
                    args.insert(args.index("--exclusions") + 1, extra[1])
                self.assertEqual(self.assertRefused(pyz(*args), code), detail)

    def test_rules_that_are_not_objects(self):  # locate.check_rules raises AttributeError on them
        for content in ("[1]", '["x"]', "[null]"):
            with self.subTest(content=content):
                (self.root / "r.json").write_text(content, encoding="utf-8")
                args = self.init_args(self.root / "x")
                args[args.index("--no-exclusions"):] = ["--exclusions", self.root / "r.json"]
                self.assertRefused(pyz(*args), "BAD_EXCLUSIONS")

    def test_stage_error_names_each_command(self):
        import cli
        run = make_synth(self.root / "run")
        (run / "request-sources.json").write_text("[]", encoding="utf-8")
        r = str(run)
        for module, argv, command in ((cli.fetch, ["fetch", r], "fetch"), (cli.claims_harness, ["check", r], "check")):
            with self.subTest(command=command):
                with mock.patch.object(module, "main", side_effect=ValueError("boom")):
                    self.assertEqual(run_cli(argv), (3, "", f"STAGE_ERROR: {command}: ValueError: boom\n"))
        with mock.patch.object(cli.merge_run, "main", return_value=0), \
                mock.patch.object(cli.session, "gates_current", return_value=None), \
                mock.patch.object(cli.movement, "main", side_effect=ValueError("boom")):  # gates_current:
            self.assertEqual(run_cli(["merge", r, "--baseline", "B"]), (3, "", "STAGE_ERROR: merge: ValueError: boom\n"))

    def test_the_exception_line_names_types_as_a_traceback_does(self):
        import cli
        here = type("Boom", (Exception,), {"__module__": "__main__"})
        there = type("Boom", (Exception,), {"__module__": "pkg.mod"})
        self.assertEqual([cli._exception_line(e) for e in (here("x"), there("x"), ValueError(), KeyError("k"))],
                         ["Boom: x", "pkg.mod.Boom: x", "ValueError", "KeyError: 'k'"])

    def test_required_options_are_usage_errors(self):
        base = self.init_args(self.root / "u")
        for flag in ("--publisher", "--domain", "--sources"):
            with self.subTest(flag=flag):
                args = list(base)
                i = args.index(flag)
                del args[i:i + 2]
                done = pyz(*args)
                self.assertEqual(done.returncode, 2, done.stdout + done.stderr)
                self.assertIn(flag, done.stderr)
        self.assertFalse((self.root / "u").exists())

    def test_no_command_names_the_missing_argument(self):
        done = pyz()
        self.assertEqual(done.returncode, 2)
        self.assertTrue(done.stderr.endswith("error: the following arguments are required: command\n"), done.stderr)

    def test_help_texts(self):  # the command line documents itself, and options are spelled as the spec spells them
        def norm(text):
            return " ".join(text.split())

        def has(haystack, text):  # the whole text, not a prefix of a longer word (mutation 23b)
            self.assertRegex(haystack, re.escape(text) + r"(?![\w-])")

        def help_of(*args):  # one width: argparse wraps at COLUMNS and breaks words at hyphens (request- sources.json
            return norm(pyz(*args, "--help", env={**os.environ, "COLUMNS": "1000"}).stdout)  # at 53-64 columns)
        top = help_of()
        has(top, "The argus-claims command line (step 1): one front for the stages that "
                 "exist.")
        for text in ("write run.json and request-sources.json", "fetch the sources through the egress guard (fetch.py)",
                     "the mechanical checks, offline (claims_harness.py check --offline)",
                     "the gates, into <run>/gates.json (gates.py)",
                     "verdicts, register, report (merge_run.py), then movement with --baseline",
                     "the toolkit version and the Python version"):
            has(top, text)
        init = help_of("init")
        for text in ("--sources SOURCES a JSON file: the request's source list",
                     "--exclusions EXCLUSIONS a JSON file: the domain's exclusion rules",
                     "--no-exclusions the domain has no exclusion rules"):
            has(init, text)
        has(init, "--no-exclusions")
        has(help_of("fetch"), "--extra-blocked CIDR")
        has(help_of("gates"), "--flip-rate FLIP_RATE passed to gates.py as written")


class GradeRun(Base):
    """Slice 3c: `grade run`, the API door's command ( 3c-11, 3c-12)."""

    def service_run(self, n=3):
        import types
        import test_grade_run as TGR
        run = self.root / "r-1"  # test_grade_run's run.json says run_id r-1
        run.mkdir()
        TGR.Fixture.make(types.SimpleNamespace(dir=run), n)
        meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
        write_json(run / "run.json", {**meta, "front_door": "service"})
        return run, TGR

    def test_usage_errors_come_before_preflight(self):
        missing = self.root / "missing"
        for extra in ([], ["--budget-usd", "0"], ["--budget-usd", "-1"], ["--budget-usd", "nan"],
                      ["--budget-usd", "inf"], ["--budget-usd", "x"], ["--budget-usd", "1", "--in-flight", "0"],
                      ["--budget-usd", "1", "--in-flight", "1.5"], ["--budget-usd", "1", "--limit", "0"],
                      ["--budget-usd", "1", "--api-key", "k"]):
            with self.subTest(extra=extra):
                done = pyz("grade", "run", missing, *extra)
                self.assertEqual(done.returncode, 2, done.stdout + done.stderr)
        self.assertEqual(pyz("grade", missing).returncode, 2)

    def test_preflight_and_the_door(self):
        self.assertRefused(pyz("grade", "run", self.root / "missing", "--budget-usd", "1"), "RUN_NOT_FOUND")
        run = make_synth(self.root / "run")  # front_door session
        before = tree(run)
        detail = self.assertRefused(pyz("grade", "run", run, "--budget-usd", "1"), "WRONG_DOOR", run, before)
        self.assertEqual(detail, "grade run is the API door; this run is the session door's")

    def test_preflight_refuses_before_the_door_is_looked_at(self):  # 3c-11, QA's C02
        base = json.loads((make_synth(self.root / "base") / "run.json").read_text(encoding="utf-8"))
        cases = {"bad-id": ({**base, "run_id": "someone-else"}, "RUN_JSON_INVALID", "run_id"),
                 "no-exclusions": ({k: v for k, v in base.items() if k != "exclusions"}, "EXCLUSIONS_UNKNOWN", None),
                 "bad-door": ({**base, "front_door": "x"}, "RUN_JSON_INVALID", "front_door"),
                 "no-door": ({k: v for k, v in base.items() if k != "front_door"}, "RUN_JSON_INVALID", "front_door")}
        self.assertEqual(base["front_door"], "session")
        for name, (meta, code, detail) in cases.items():
            with self.subTest(name):
                run = make_synth(self.root / name)
                write_json(run / "run.json", {**meta, "run_id": name} if name != "bad-id" else meta)
                before = tree(run)
                got = self.assertRefused(pyz("grade", "run", run, "--budget-usd", "1"), code, run, before)
                if detail is not None:
                    self.assertEqual(got, detail)

    def test_a_run_through_a_fake_api(self):
        import cli
        run, TGR = self.service_run()
        fake = TGR.RunTransport()
        with mock.patch.object(cli.transport, "Transport", return_value=fake) as made:
            code, out, err = run_cli(["grade", "run", run, "--budget-usd", "5", "--in-flight", "2", "--limit", "3"])
        self.assertEqual((code, err), (0, ""))
        made.assert_called_once_with()
        self.assertEqual(out.count("\n"), 1)
        line = json.loads(out)
        self.assertEqual(sorted(line), ["code", "counts", "detail", "spent_usd", "status"])
        self.assertEqual((line["status"], line["code"], line["detail"]), ("done", None, None))
        self.assertTrue((run / "prove.jsonl").is_file())
        self.assertEqual(len(fake.counted), 1)

    def test_mutation24_one_is_a_whole_number_and_grade_needs_run(self):  # 3c-11
        import cli
        run, TGR = self.service_run()
        fake = TGR.RunTransport()
        with mock.patch.object(cli.transport, "Transport", return_value=fake):
            code, out, err = run_cli(["grade", "run", run, "--budget-usd", "5", "--in-flight", "1", "--limit", "1"])
        self.assertEqual((code, json.loads(out)["status"]), (0, "done"), err)
        self.assertEqual(pyz("grade").returncode, 2)  # the subcommand is required

    def test_mutation24_grade_help_texts(self):  # 3c-11: the API door documents itself
        def norm(text):
            return " ".join(text.split())

        def has(haystack, text):
            self.assertRegex(haystack, re.escape(text) + r"(?![\w-])")
        has(norm(pyz("--help").stdout), "grading through the Claude API (the API door)")
        has(norm(pyz("grade", "--help").stdout),
            "both passes through the Claude API; the key comes from ANTHROPIC_API_KEY only")
        run = norm(pyz("grade", "run", "--help").stdout)
        for text in ("--budget-usd BUDGET_USD stop starting attempts at this spend",
                     "--in-flight IN_FLIGHT batches in flight per pass (default 8)",
                     "--limit LIMIT batches in flight across both passes"):
            has(run, text)

    def test_not_done_is_exit_1(self):
        import cli
        run, TGR = self.service_run()
        fake = TGR.RunTransport()
        fake.count = 600001
        with mock.patch.object(cli.transport, "Transport", return_value=fake):
            code, out, err = run_cli(["grade", "run", run, "--budget-usd", "5"])
        self.assertEqual(code, 1)
        self.assertEqual(json.loads(out)["status"], "failed")
        self.assertEqual(json.loads(out)["code"], "CORPUS_TOO_LARGE")

    def test_arguments_reach_grade_run(self):
        import cli
        run, _ = self.service_run()
        outcome = cli.grade_run.RunOutcome("retry", "OVERLOADED", "d", 0.5, {})
        with mock.patch.object(cli.grade_run, "grade_run", return_value=outcome) as gr, \
                mock.patch.object(cli.transport, "Transport", return_value="T"):
            code, out, _ = run_cli(["grade", "run", run, "--budget-usd", "2.5", "--in-flight", "3", "--limit", "4"])
        self.assertEqual(code, 1)
        args, kwargs = gr.call_args
        limit = kwargs.pop("limit")
        self.assertEqual((args, kwargs), ((str(run),), {"transport": "T", "budget_usd": 2.5, "in_flight": 3}))
        self.assertIsInstance(limit, type(threading.BoundedSemaphore(1)))  # grade_run's limit is a shared semaphore
        self.assertEqual(limit._value, 4)
        self.assertEqual(json.loads(out), {"status": "retry", "code": "OVERLOADED", "detail": "d", "spent_usd": 0.5,
                                           "counts": {}})
        with mock.patch.object(cli.grade_run, "grade_run", return_value=outcome) as gr, \
                mock.patch.object(cli.transport, "Transport", return_value="T"):
            run_cli(["grade", "run", run, "--budget-usd", "1"])
        gr.assert_called_once_with(str(run), transport="T", budget_usd=1.0, in_flight=8, limit=None)

    def test_an_exception_is_stage_error(self):
        import cli
        run, _ = self.service_run()
        with mock.patch.object(cli.grade_run, "grade_run", side_effect=RuntimeError("boom")):
            self.assertEqual(run_cli(["grade", "run", run, "--budget-usd", "1"]),
                             (3, "", "STAGE_ERROR: grade run: RuntimeError: boom\n"))

    def test_the_prompts_come_from_inside_the_zip(self):  # 3c-12: decoys beside the zip are never read
        import zipfile
        alone = self.root / "alone"
        (alone / "prompts").mkdir(parents=True)
        (alone / "schemas").mkdir()
        for name in ("preamble.md", "prove.md", "disprove.md"):
            (alone / "prompts" / name).write_text("DECOY {{", encoding="utf-8")
        (alone / "schemas" / "answer.schema.json").write_text("{", encoding="utf-8")
        shutil.copy(STATE["pyz"], alone / "argus-claims.pyz")
        with zipfile.ZipFile(alone / "argus-claims.pyz") as z:
            inside = {n for n in z.namelist() if "/" in n}
        self.assertEqual(inside, {"prompts/preamble.md", "prompts/prove.md", "prompts/disprove.md",
                                  "schemas/answer.schema.json",
                                  # amends 's "it gains no resources": the plugin files, as resources
                                  ".claude-plugin/plugin.json", "hooks/hooks.json", "skills/run/SKILL.md",
                                  "agents/lister.md", "agents/ranker.md", "agents/splitter.md", "agents/prover.md", "agents/disprover.md", "agents/holdout.md",
                                  "agents/breaker.md", "agents/reviser.md"})
        code = ("import json, sys; sys.path.insert(0, %r); import grade_request as R, grade_loop as L; "
                "print(json.dumps([R.preamble(), R.rules('prove', 'Acme', 'acme.example'), R.answer_schema(), "
                "L.prompt_sha256('prove', 'high'), R.__file__]))") % str(alone / "argus-claims.pyz")
        done = subprocess.run([sys.executable, "-I", "-c", code], capture_output=True, text=True, cwd=alone,
                              timeout=TIMEOUT)
        self.assertEqual(done.returncode, 0, done.stderr)
        import grade_loop
        import grade_request
        preamble, rules, schema, version, where = json.loads(done.stdout)
        self.assertTrue(where.startswith(str(alone / "argus-claims.pyz")))  # the zip's own module ran
        self.assertEqual([preamble, rules, schema, version],
                         [grade_request.preamble(), grade_request.rules("prove", "Acme", "acme.example"),
                          grade_request.answer_schema(), grade_loop.prompt_sha256("prove", "high")])


def run_cli(argv):
    """cli.main in this process: (exit code, stdout, stderr)."""
    import cli
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        code = cli.main([str(a) for a in argv])
    return code, out.getvalue(), err.getvalue()


class ReviewThirteen(Base):
    """Review 13, round 1: each finding's test, red before its fix (argus-claims-qa/review13/)."""

    def setUp(self):
        super().setUp()
        self.good = self.root / "good.json"
        self.good.write_text('[{"url": "https://acme.example/"}]', encoding="utf-8")

    def init_args(self, run, sources=None, exclusions=None, publisher="Acme"):
        args = ["init", run, "--publisher", publisher, "--domain", "acme.example", "--sources", sources or self.good,
                "--front-door", "session"]
        return args + (["--exclusions", exclusions] if exclusions else ["--no-exclusions"])

    def test_01_sources_fetch_cannot_read_are_refused(self):  # rule 5: read as fetch.py reads it
        good = self.good.read_bytes()
        cases = {"bom": b"\xef\xbb\xbf" + good, "utf16": good.decode().encode("utf-16"),
                 "surrogate": b'[{"url": "https://acme.example/\xed\xa0\x80"}]'}
        for label, data in cases.items():
            with self.subTest(label=label):
                src = self.root / f"{label}.json"
                src.write_bytes(data)
                with self.assertRaises(ValueError):  # the oracle: fetch.py's main reads it this way and fails
                    json.loads(src.read_text(encoding="utf-8"))
                run = self.root / f"r-{label}"
                self.assertIn("sources", self.assertRefused(pyz(*self.init_args(run, src)), "INPUT_INVALID"))
                self.assertFalse(run.exists())

    def test_02_deep_json_is_a_refusal_not_a_traceback(self):
        deep = "[" * 100000 + "]" * 100000
        with self.assertRaises(RecursionError):
            JL.loads(deep)  # the toolkit's own limit refuses it, on every Python and every stack size
        run = make_synth(self.root / "run")
        (run / "run.json").write_text(deep, encoding="utf-8")
        before = tree(run)
        self.assertRefused(pyz("gates", run), "RUN_JSON_INVALID", run, before)
        src = self.root / "deep.json"
        src.write_text(deep, encoding="utf-8")
        self.assertRefused(pyz(*self.init_args(self.root / "d1", src)), "INPUT_INVALID")
        self.assertRefused(pyz(*self.init_args(self.root / "d2", exclusions=src)), "BAD_EXCLUSIONS")
        self.assertFalse((self.root / "d1").exists() or (self.root / "d2").exists())

    def test_03_a_rule_run_json_cannot_hold_is_refused_before_writing(self):  # rule 6
        rules = self.root / "rules.json"
        rules.write_text('[{"kind": "markers", "files": "*.md", "start": "\\ud800", "end": "x"}]', encoding="utf-8")
        run = self.root / "s1"
        self.assertRefused(pyz(*self.init_args(run, exclusions=rules)), "BAD_EXCLUSIONS")
        self.assertFalse(run.exists())
        empty = self.root / "s2"
        empty.mkdir()
        self.assertRefused(pyz(*self.init_args(empty, exclusions=rules)), "BAD_EXCLUSIONS")
        self.assertEqual(list(empty.iterdir()), [])

    def test_03_a_publisher_from_undecodable_bytes(self):  # argv decodes bad bytes to lone surrogates
        args = [os.fsencode(str(a)) for a in self.init_args(self.root / "p")]
        args[args.index(b"--publisher") + 1] = b"Ac\xffme"
        done = subprocess.run([sys.executable, "-I", os.fsencode(str(STATE["pyz"])), *args], capture_output=True,
                              text=True, cwd=STATE["empty"], timeout=TIMEOUT)
        self.assertIn("publisher", self.assertRefused(done, "INPUT_INVALID"))
        self.assertFalse((self.root / "p").exists())

    def test_03_a_write_that_fails_leaves_nothing_behind(self):  # step 7
        import cli
        real = cli._write_new

        def write(path, data):  # request-sources.json is written, then the disk is full
            if path.name == "run.json":
                raise OSError(28, "No space left on device")
            return real(path, data)
        for label in ("new", "existing"):
            with self.subTest(label=label):
                top = self.root / f"w-{label}"
                run = top / "inner"
                if label == "existing":
                    run.mkdir(parents=True)
                with mock.patch.object(cli, "_write_new", side_effect=write):
                    code, out, err = run_cli(self.init_args(run))
                self.assertEqual((code, out), (3, ""))
                self.assertTrue(err.startswith("RUN_NOT_WRITABLE: "), err)
                self.assertEqual(err.count("\n"), 1)
                if label == "existing":
                    self.assertEqual(list(run.iterdir()), [])
                else:
                    self.assertFalse(top.exists())  # the folders init made are removed too

    def test_03_a_file_whose_write_fails_is_removed(self):
        import cli
        path = self.root / "half.json"
        with self.assertRaises(TypeError):
            cli._write_new(path, "not bytes")
        self.assertFalse(path.exists())
        path.write_text("theirs", encoding="utf-8")
        with self.assertRaises(FileExistsError):
            cli._write_new(path, b"ours")
        self.assertEqual(path.read_text(encoding="utf-8"), "theirs")

    def test_05_a_symlinked_run_folder_uses_the_real_name(self):  # gate.py's seed resolves the path
        real, link = self.root / "e-real", self.root / "e-link"
        real.mkdir()
        link.symlink_to(real, target_is_directory=True)
        done = pyz(*self.init_args(link))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads((real / "run.json").read_text(encoding="utf-8"))["run_id"], "e-real")
        self.assertEqual(json.loads(done.stdout), {"run_id": "e-real", "run_dir": str(real.resolve())})
        run = make_synth_service(self.root / "r-real")  # a service run: no holdout gate to fail
        latest = self.root / "latest"
        latest.symlink_to(run, target_is_directory=True)
        self.assertEqual(pyz("gates", latest).returncode, 0)
        meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
        write_json(run / "run.json", {**meta, "run_id": "latest"})
        self.assertIn("run_id", self.assertRefused(pyz("gates", latest), "RUN_JSON_INVALID"))

    def test_06_run_json_follows_the_umask(self):
        for mask, mode in ((0o022, 0o644), (0o077, 0o600), (0o002, 0o664)):
            with self.subTest(mask=oct(mask)):
                run = self.root / f"m{mask:o}"
                done = subprocess.run([sys.executable, "-I", str(STATE["pyz"]), *map(str, self.init_args(run))],
                                      capture_output=True, text=True, cwd=STATE["empty"], timeout=TIMEOUT, umask=mask)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual((run / "run.json").stat().st_mode & 0o777, mode)
                self.assertEqual((run / "request-sources.json").stat().st_mode & 0o777, mode)

    @unittest.skipIf(os.geteuid() == 0, "root ignores file modes")
    def test_07_init_os_errors_are_one_line(self):  # step 7
        afile = self.root / "afile"
        afile.write_text("x", encoding="utf-8")
        self.assertRefused(pyz(*self.init_args(afile / "run")), "RUN_NOT_WRITABLE")
        ro = self.root / "ro"
        ro.mkdir()
        ro.chmod(0o555)
        locked = self.root / "locked"
        locked.mkdir()
        (locked / "x").write_text("x", encoding="utf-8")
        locked.chmod(0o000)
        try:
            self.assertRefused(pyz(*self.init_args(ro / "run")), "RUN_NOT_WRITABLE")
            self.assertFalse((ro / "run").exists())
            self.assertRefused(pyz(*self.init_args(locked)), "RUN_NOT_WRITABLE")
        finally:
            ro.chmod(0o755)
            locked.chmod(0o755)

    def test_r2_01_sources_run_json_cannot_hold_are_refused(self):  # step 5
        src = self.root / "s.json"
        src.write_text('[{"url": "http://\\ud800.example/"}]', encoding="utf-8")
        run = self.root / "r1"
        self.assertIn("sources", self.assertRefused(pyz(*self.init_args(run, src)), "INPUT_INVALID"))
        self.assertFalse(run.exists())

    def test_r2_02_a_run_that_appears_meanwhile_is_never_touched(self):  # step 1,
        import cli
        real_domain = cli.grade_request._domain
        for other in ("request-sources.json", "run.json"):
            with self.subTest(other=other):
                run = self.root / f"race-{other.split('.')[0]}"

                def domain(value, run=run, other=other):  # runs after the RUN_EXISTS check, before any write
                    run.mkdir(exist_ok=True)
                    (run / other).write_text("theirs", encoding="utf-8")
                    return real_domain(value)
                with mock.patch.object(cli.grade_request, "_domain", side_effect=domain):
                    code, out, err = run_cli(self.init_args(run))
                self.assertEqual((code, out), (3, ""))
                self.assertTrue(err.startswith("RUN_EXISTS: "), err)
                self.assertEqual(sorted(p.name for p in run.iterdir()), [other])
                self.assertEqual((run / other).read_text(encoding="utf-8"), "theirs")

    def test_r2_03_dot_dot_after_a_symlink_names_what_the_os_names(self):
        (self.root / "A" / "B").mkdir(parents=True)
        (self.root / "L").symlink_to(self.root / "A" / "B", target_is_directory=True)
        done = pyz(*self.init_args("L/../newrun"), cwd=self.root)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertTrue((self.root / "A" / "newrun" / "run.json").is_file())
        self.assertFalse((self.root / "newrun").exists())
        self.assertEqual(json.loads(done.stdout)["run_dir"], str((self.root / "A" / "newrun").resolve()))
        self.assertRefused(pyz("check", "L/../newrun", cwd=self.root), "NO_CLAIMS")  # preflight found the run

    def test_r2_04_nesting_run_json_cannot_be_written_with(self):  # steps 5 and 6
        deep = "[" * 2000 + "]" * 2000
        json.loads(deep)  # the parser accepts it; whether json.dumps can write it back depends on the Python version
        rules = self.root / "rules.json"
        rules.write_text('[{"kind": "markers", "files": "*", "start": "a", "end": "b", "x": %s}]' % deep,
                         encoding="utf-8")
        self.assertRefused(pyz(*self.init_args(self.root / "e1", exclusions=rules)), "BAD_EXCLUSIONS")
        src = self.root / "s.json"
        src.write_text('[{"url": "https://acme.example/", "x": %s}]' % deep, encoding="utf-8")
        self.assertRefused(pyz(*self.init_args(self.root / "e2", src)), "INPUT_INVALID")
        self.assertFalse((self.root / "e1").exists() or (self.root / "e2").exists())

    def test_r3_02_nesting_is_capped_at_a_fixed_depth(self):  # steps 5, 6: not the call stack's depth
        def deep(n):
            return "[" * n + "]" * n
        ok = self.root / "ok.json"
        ok.write_text('[{"url": "https://acme.example/", "x": %s}]' % deep(98), encoding="utf-8")  # depth 100
        self.assertEqual(pyz(*self.init_args(self.root / "d100", ok)).returncode, 0)
        over = self.root / "over.json"
        over.write_text('[{"url": "https://acme.example/", "x": %s}]' % deep(99), encoding="utf-8")  # depth 101
        self.assertRefused(pyz(*self.init_args(self.root / "d101", over)), "INPUT_INVALID")
        rules = self.root / "rules.json"
        rules.write_text('[{"kind": "markers", "files": "*", "start": "a", "end": "b", "x": %s}]' % deep(99),
                         encoding="utf-8")
        self.assertRefused(pyz(*self.init_args(self.root / "e101", exclusions=rules)), "BAD_EXCLUSIONS")
        self.assertFalse((self.root / "d101").exists() or (self.root / "e101").exists())

    def test_r3_03_dot_dot_out_of_a_new_folder_is_refused(self):  # step 1; BAD_RUN_ID since round 4
        project = self.root / "project"
        project.mkdir()
        (project / "notes.txt").write_text("x", encoding="utf-8")
        self.assertRefused(pyz(*self.init_args("newrun/.."), cwd=project), "BAD_RUN_ID")
        self.assertEqual(sorted(p.name for p in project.iterdir()), ["notes.txt"])

    def test_r4_02_dot_dot_after_a_folder_that_does_not_exist(self):  # step 2: no folder only on paper
        project = self.root / "project"
        project.mkdir()
        self.assertIn("..", self.assertRefused(pyz(*self.init_args("missing/../run"), cwd=project), "BAD_RUN_ID"))
        self.assertEqual(list(project.iterdir()), [])
        (project / "real").mkdir()
        done = pyz(*self.init_args("real/../run"), cwd=project)  # a `..` after a folder that exists is fine
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertRefused(pyz("check", "real/../run", cwd=project), "NO_CLAIMS")

    def test_r4_01_check_writes_text_utf8_cannot_hold_as_escapes(self):
        for label in ("claim", "repo"):
            with self.subTest(label=label):
                run = make_synth(self.root / f"run-{label}")
                rows = [json.loads(line) for line in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
                rows[0]["claim"] = "The `frobTOKENnicate_widget` helper ships in the repository."
                token = "\\ud800" if label == "claim" else ""  # a lone surrogate from a JSON escape in the claim
                text = "".join(json.dumps(r) + "\n" for r in rows).replace("TOKEN", token)
                (run / "claims.jsonl").write_text(text, encoding="utf-8")
                if label == "repo":  # a repo file whose name isn't UTF-8 (os.walk gives a lone surrogate)
                    name = os.fsdecode(b"notes-\xff.md")
                    (run / "repo" / name).write_text("frobnicate_widget lives here\n", encoding="utf-8")
                done = pyz("check", run)
                self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
                data = (run / "checks.jsonl").read_bytes()
                lines = data.decode("utf-8").splitlines()  # strict UTF-8: no raw surrogate was written
                self.assertEqual(len(lines), 3)
                first = json.dumps(json.loads(lines[0]), ensure_ascii=True)
                self.assertIn("\\ud800" if label == "claim" else "\\udcff", first)  # it reads back as the same text
                self.assertEqual([p.name for p in run.iterdir() if p.name.startswith(".checks.jsonl")], [])

    def test_r4_01_plain_rows_are_unchanged(self):  # the escape touches lone surrogates only
        import claims_harness as H
        row = {"q": "café — \U0001F600", "n": 1}
        self.assertEqual(H.jsonl_line(row), json.dumps(row, ensure_ascii=False) + "\n")
        bad = {"q": "a" + chr(0xD800) + "b" + chr(0xDCFF)}
        self.assertEqual(H.jsonl_line(bad), '{"q": "a\\ud800b\\udcff"}\n')
        self.assertEqual(json.loads(H.jsonl_line(bad)), bad)
        edge = {"q": chr(0xD7FF) + chr(0xE000)}  # just outside the surrogate range on both sides: left as they are
        self.assertEqual(H.jsonl_line(edge), json.dumps(edge, ensure_ascii=False) + "\n")

    def test_r4_01_a_failed_write_keeps_the_old_checks_jsonl(self):  # written whole, then renamed into place
        import claims_harness as H
        run = make_synth(self.root / "run")
        (run / "checks.jsonl").write_bytes(b"previous\n")
        with mock.patch.object(H.os, "replace", side_effect=OSError(28, "No space left on device")):
            with self.assertRaises(OSError):
                H.run_check(str(run), offline=True)
        self.assertEqual((run / "checks.jsonl").read_bytes(), b"previous\n")
        self.assertEqual([p.name for p in run.iterdir() if p.name.startswith(".checks.jsonl")], [])

    def test_08_a_bad_flip_rate_is_this_commands_usage_error(self):
        run = make_synth_service(self.root / "run")  # a service run: no holdout gate to fail
        for target in (run, self.root / "missing"):
            with self.subTest(target=target.name):
                done = pyz("gates", target, "--flip-rate", "abc")
                self.assertEqual(done.returncode, 2, done.stdout + done.stderr)
                self.assertIn("argus-claims gates", done.stderr)
                self.assertNotIn("--rules", done.stderr)
        self.assertEqual(pyz("gates", run, "--flip-rate", "0.05").returncode, 0)


class PluginCheck(Base):
    """ step 3: `plugin check --runs-root DIR`, the version check (with its
    13 Nov amendment,, and 's readings QA 3, 4, 5, 24). The binary asked is a fake script: the one in
    CLAUDE_CODE_EXECPATH when that is an absolute path to an executable file, else the `claude` first on PATH. PATH holds
    only the test's folders, so the machine's own claude is never found."""

    def setUp(self):
        super().setUp()
        self.work = self.root / "work"
        self.work.mkdir()
        self.runs = self.work / "argus-claims-runs"  # doesn't exist: ready, and not created (QA 4)
        self.nothing = self.root / "no-bin"
        self.nothing.mkdir()
        self.n = 0

    def fake(self, body, folder=None, name="claude"):
        """An executable script; returns its absolute path."""
        self.n += 1
        folder = folder or self.root / f"bin-{self.n}"
        folder.mkdir(parents=True, exist_ok=True)
        path = folder / name
        path.write_text("#!/bin/sh\n" + body + "\n", encoding="utf-8")
        path.chmod(0o755)
        return path

    def env(self, path_dirs, execpath=None):
        env = {k: v for k, v in os.environ.items()
               if not k.startswith("ANTHROPIC") and k not in ("CLAUDE_CODE_EXECPATH", "PATH")}
        env["PATH"] = os.pathsep.join(str(d) for d in path_dirs)
        if execpath is not None:
            env["CLAUDE_CODE_EXECPATH"] = str(execpath)
        return env

    def check(self, path_dirs, execpath=None, runs_root=None):
        return pyz("plugin", "check", "--runs-root", runs_root or self.runs, cwd=self.work,
                   env=self.env(path_dirs, execpath))

    def ready(self, done, version, source):
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertEqual(done.stderr, "")
        self.assertEqual(done.stdout.count("\n"), 1)
        line = json.loads(done.stdout)
        self.assertEqual(list(line), ["status", "claude_code", "claude_code_from", "python", "toolkit_version",
                                      "runs_root"])
        self.assertEqual(line, {"status": "ready", "claude_code": version, "claude_code_from": source,
                                "python": "%d.%d.%d" % sys.version_info[:3],
                                "toolkit_version": STATE["build"]["toolkit_version"],
                                "runs_root": os.path.realpath(self.runs)})
        return line

    def test_3_31_ready_from_path(self):
        claude = self.fake("echo '2.1.322 (Claude Code)'")
        self.ready(self.check([claude.parent]), "2.1.322", "path")
        self.assertFalse(self.runs.exists())

    def test_3_31_the_floor_itself_is_ready(self):
        self.ready(self.check([self.fake("echo 2.1.271").parent]), "2.1.271", "path")

    def test_3_31_too_old(self):  # the line names the binary asked and its answer
        claude = self.fake("echo 2.1.270")
        done = self.check([claude.parent])
        self.assertRefused(done, "CLAUDE_CODE_TOO_OLD")
        self.assertEqual(done.stderr, "CLAUDE_CODE_TOO_OLD: argus-claims needs Claude Code 2.1.271 or newer; "
                                      f"{claude} --version says 2.1.270\n")

    def test_3_31_unknown(self):  # not found, an exit other than 0, no version in the text
        cases = {"prints nothing": [self.fake("exit 0").parent], "exit 1": [self.fake("echo 2.1.322\nexit 1").parent],
                 "no version": [self.fake("echo 'Claude Code'").parent], "two parts": [self.fake("echo 2.1").parent],
                 "no claude on PATH": [self.nothing]}
        for label, dirs in cases.items():
            with self.subTest(label=label):
                self.assertRefused(self.check(dirs), "CLAUDE_CODE_UNKNOWN")
        self.assertFalse(self.runs.exists())

    def test_3_31_the_first_version_in_the_text(self):
        claude = self.fake("echo 'Claude Code, version 2.1.300 (built from 1.2.3)'")
        self.ready(self.check([claude.parent]), "2.1.300", "path")

    def test_3_31_a_timeout_is_unknown(self):  # the constant patched
        import time
        import session
        claude = self.fake("exec /bin/sleep 20")
        start = time.monotonic()
        with mock.patch.dict(os.environ, self.env([claude.parent]), clear=True), \
                mock.patch.object(session, "CLAUDE_CODE_TIMEOUT", 1):
            code, out, err = run_cli(["plugin", "check", "--runs-root", self.runs])
        self.assertLess(time.monotonic() - start, 15)
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("CLAUDE_CODE_UNKNOWN: "), err)
        self.assertEqual(session.CLAUDE_CODE_TIMEOUT, 30)

    def test_3_31_one_constant_serves_this_check_and_the_hooks(self):  # session.CLAUDE_CODE_MIN
        import session
        self.assertEqual(session.CLAUDE_CODE_MIN, (2, 1, 271))
        claude = self.fake("echo 2.1.299")
        with mock.patch.dict(os.environ, self.env([claude.parent]), clear=True), \
                mock.patch.object(session, "CLAUDE_CODE_MIN", (2, 1, 300)):
            code, out, err = run_cli(["plugin", "check", "--runs-root", self.runs])
        self.assertEqual((code, out), (3, ""))
        self.assertEqual(err, f"CLAUDE_CODE_TOO_OLD: argus-claims needs Claude Code 2.1.300 or newer; {claude} "
                              "--version says 2.1.299\n")

    def test_3_31_an_argument_list_stdin_closed_and_nothing_written(self):
        log = self.root / "asked.txt"
        claude = self.fake(f'printf "%s|" "$@" > "{log}"\nreadlink /proc/self/fd/0 >> "{log}"\necho 2.1.322')
        before = tree(self.work)
        self.ready(self.check([claude.parent, "/usr/bin", "/bin"]), "2.1.322", "path")
        # spec: read as: "stdin closed" is /dev/null, so the binary reads end of file at once
        self.assertEqual(log.read_text(encoding="utf-8"), "--version|/dev/null\n")
        self.assertEqual(tree(self.work), before)

    def test_3_31_no_shell_a_path_with_a_space_and_a_dollar(self):
        claude = self.fake("echo 2.1.322", folder=self.root / "dir with space $HOME")
        self.ready(self.check([self.nothing], execpath=claude), "2.1.322", "execpath")

    def test_3_31_execpath_first(self):  # the 13 Nov amendment: the running binary over PATH's
        running = self.fake("echo '2.1.322 (Claude Code)'")
        on_path = self.fake("echo '2.1.197 (Claude Code)'")
        self.ready(self.check([on_path.parent], execpath=running), "2.1.322", "execpath")

    def test_3_31_execpath_not_usable_asks_path(self):  # the 13 Nov amendment
        on_path = self.fake("echo '2.1.197 (Claude Code)'")
        good_path = self.fake("echo '2.1.322 (Claude Code)'")
        relative = self.fake("echo 2.1.400", folder=self.work / "rel")
        folder = self.root / "a-folder"
        folder.mkdir()
        not_exec = self.fake("echo 2.1.400")
        not_exec.chmod(0o644)
        cases = {"relative": "rel/claude", "missing": self.root / "missing" / "claude", "a folder": folder,
                 "not executable": not_exec, "empty": ""}
        self.assertTrue(relative.is_file())
        for label, value in cases.items():
            with self.subTest(label=label):
                done = self.check([on_path.parent], execpath=value)
                self.assertRefused(done, "CLAUDE_CODE_TOO_OLD")
                self.assertIn(f"; {on_path} --version says 2.1.197", done.stderr)  # QA 3: the path PATH found
                self.ready(self.check([good_path.parent], execpath=value), "2.1.322", "path")

    def test_3_31_execpath_unset_asks_path(self):
        claude = self.fake("echo 2.1.322")
        self.ready(self.check([claude.parent]), "2.1.322", "path")

    def test_3_31_execpath_too_old_is_refused(self):  # the binary asked is the running one: its answer decides
        running = self.fake("echo 2.1.270")
        on_path = self.fake("echo 2.1.322")
        done = self.check([on_path.parent], execpath=running)
        self.assertEqual(done.stderr, "CLAUDE_CODE_TOO_OLD: argus-claims needs Claude Code 2.1.271 or newer; "
                                      f"{running} --version says 2.1.270\n")

    def test_qa4_runs_root_is_required(self):  # QA 4: the usage error, exit 2
        done = pyz("plugin", "check", cwd=self.work, env=self.env([self.fake("echo 2.1.322").parent]))
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertEqual(done.stdout, "")
        self.assertIn("the following arguments are required: --runs-root", done.stderr)

    def test_qa5_a_runs_root_that_isnt_a_folder(self):  # QA 5: RUNS_ROOT_INVALID, exit 3
        claude = self.fake("echo 2.1.322")
        a_file = self.work / "argus-claims-runs"
        a_file.write_text("x", encoding="utf-8")
        done = self.check([claude.parent], runs_root=a_file)
        self.assertRefused(done, "RUNS_ROOT_INVALID")
        self.assertEqual(done.stderr, f"RUNS_ROOT_INVALID: {a_file} is not a folder\n")
        # spec: (QA 5) read as: the runs root is checked before the binary is asked
        self.assertRefused(self.check([self.nothing], runs_root=a_file), "RUNS_ROOT_INVALID")

    def test_qa4_an_existing_runs_root_and_a_link_to_one(self):  # runs_root is DIR's real absolute path
        claude = self.fake("echo 2.1.322")
        real = self.root / "real-runs"
        real.mkdir()
        self.runs.symlink_to(real)
        line = json.loads(self.check([claude.parent]).stdout)
        self.assertEqual(line["runs_root"], str(real.resolve()))

    def test_3_31_help(self):  # QA 2
        done = pyz("plugin", "check", "--help")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("--runs-root", done.stdout)

    def test_s07_the_binary_reads_dev_null(self):  # (QA breakage S07): it fails if it can read a byte
        claude = self.fake('if [ -n "$(/usr/bin/head -c 1)" ]; then exit 1; fi\necho 2.1.322')
        done = subprocess.run([sys.executable, "-I", str(STATE["pyz"]), "plugin", "check", "--runs-root",
                               str(self.runs)], input="bytes the binary must never read\n", capture_output=True,
                              text=True, cwd=self.work, env=self.env([claude.parent]), timeout=TIMEOUT)
        self.ready(done, "2.1.322", "path")

    def test_s12_versions_compare_as_numbers(self):  # (QA breakage S12): tuples, never text
        self.assertRefused(self.check([self.fake("echo 2.1.29").parent]), "CLAUDE_CODE_TOO_OLD")
        self.ready(self.check([self.fake("echo 2.1.1000").parent]), "2.1.1000", "path")


class LinesAsWritten(Base):
    """p05-b ( amended): a refusal's detail is cut at 300 characters as it is written."""

    def test_p05_b_a_detail_of_surrogate_escapes(self):
        bad = os.fsencode(str(self.root)) + b"/" + b"\xff" * 300
        done = subprocess.run([os.fsencode(sys.executable), b"-I", os.fsencode(str(STATE["pyz"])), b"plugin",
                               b"status", bad], capture_output=True, cwd=STATE["empty"], timeout=TIMEOUT)
        self.assertEqual((done.returncode, done.stdout), (3, b""))
        text = done.stderr.decode("utf-8")  # strict: never a raw surrogate
        self.assertTrue(text.startswith("RUN_NOT_FOUND: "), text)
        self.assertEqual(text.count("\n"), 1)
        detail = text[len("RUN_NOT_FOUND: "):].rstrip("\n")
        self.assertLessEqual(len(detail), 300)
        self.assertIn("\\udcff", detail)


class _OddStream:
    """A stderr whose `encoding` Python doesn't know: as_written's LookupError fallback is its only way through."""
    encoding = "x-no-such-codec"

    def __init__(self):
        self.parts = []

    def write(self, text):
        self.parts.append(text)

    def flush(self):
        pass


class MutationTwentySix(Base):
    """Mutation round 26: cli.py's survivors (argus-claims-mutation/r26/survivors-cli_py.json). Each test names the
    survivor ids it was written for."""
    HEADER_HELP = ('print the task\'s first line as "header" in place of the task; the agent reads the task with the '
                   'task tool')

    def help_of(self, *argv):
        """`argus-claims <argv> --help`, in process, its runs of whitespace made one space. COLUMNS is wide, so argparse
        wraps no line (it would break --from-hook at its hyphen)."""
        import cli
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(io.StringIO()), \
                mock.patch.dict(os.environ, {"COLUMNS": "1000"}), self.assertRaises(SystemExit) as e:
            cli.main([*argv, "--help"])
        self.assertEqual(e.exception.code, 0)
        return " ".join(out.getvalue().split())

    def has(self, haystack, text):  # the whole text, not a prefix of a longer word (as test_cli_m25 does)
        self.assertRegex(haystack, re.escape(text) + r"(?![\w-])")

    def test_m26_help_texts_of_step_3s_commands(self):  # ids 1, 6, 9, 10, 11, 12, 14, 17, 18, 19
        for argv in (("grade", "next"), ("holdout", "draw"), ("list", "next")):
            with self.subTest(argv=argv):
                self.has(self.help_of(*argv), "--header-only " + self.HEADER_HELP)
        self.has(self.help_of(), "plugin the Claude Code plugin's commands: the version check and where a run stands")
        self.has(self.help_of("grade"), "launched the session door's PostToolUse hook on Agent: --from-hook, the "
                                        "hook's JSON on stdin; records a grader's launch")
        plugin = self.help_of("plugin")
        self.has(plugin, "check ask Claude Code its version (CLAUDE_CODE_EXECPATH, else claude on PATH): one ready "
                         "line, or a refusal; takes no run and writes nothing")
        self.has(plugin, "status print the step the run command goes on from, and run.json's previous_run")
        self.has(self.help_of("plugin", "check"),
                 "--runs-root RUNS_ROOT the folder the session's runs live in; it may not exist yet")
        launched = self.help_of("grade", "launched")  # the hook's own parser (cli.launched_parser)
        self.assertTrue(launched.startswith("usage: argus-claims grade launched [-h] --from-hook "), launched)
        self.has(launched, "the PostToolUse hook on Agent: record a grader's launch in private/launches.jsonl (reads "
                           "the hook's JSON on stdin)")
        self.has(launched, "--from-hook read the PostToolUse hook's input on stdin (the only mode)")

    def test_m26_plugin_without_a_command_is_a_usage_error(self):  # ids 15, 16
        import cli
        err = io.StringIO()
        with contextlib.redirect_stderr(err), contextlib.redirect_stdout(io.StringIO()), \
                self.assertRaises(SystemExit) as e:
            cli.main(["plugin"])
        self.assertEqual(e.exception.code, 2)
        self.assertRegex(" ".join(err.getvalue().split()), r"the following arguments are required: plugin_command(?!\w)")

    def test_m26_stage_error_names_the_command(self):  # ids 21, 22:, `<command>` in the line
        import session
        for name, argv in (("plugin_check", ["plugin", "check", "--runs-root", self.root / "runs"]),
                           ("plugin_status", ["plugin", "status", self.root / "run"])):
            with self.subTest(name=name), mock.patch.object(session, name, side_effect=RuntimeError("boom")):
                self.assertEqual(run_cli(argv), (3, "", f"STAGE_ERROR: {argv[0]} {argv[1]}: RuntimeError: boom\n"))

    def test_m26_plugin_check_returns_zero(self):  # id 2: cli.main's return is the exit code
        folder = self.root / "bin"
        folder.mkdir()
        (folder / "claude").write_text("#!/bin/sh\necho 2.1.322\n", encoding="utf-8")
        (folder / "claude").chmod(0o755)
        environ = {k: v for k, v in os.environ.items() if k not in ("CLAUDE_CODE_EXECPATH", "PATH")}
        with mock.patch.dict(os.environ, {**environ, "PATH": str(folder)}, clear=True):
            code, out, err = run_cli(["plugin", "check", "--runs-root", self.root / "runs"])
        self.assertEqual((code, err), (0, ""))
        self.assertEqual(json.loads(out)["status"], "ready")

    def test_m26_the_line_on_an_ascii_stderr(self):  # ids 8, 23: stderr's own encoding counts
        import cli
        raw = io.BytesIO()
        stream = io.TextIOWrapper(raw, encoding="ascii", errors="backslashreplace")
        with contextlib.redirect_stderr(stream):
            cli._line("RUN_NOT_FOUND", "café " * 100)
        stream.flush()
        written = raw.getvalue().decode("ascii")
        self.assertEqual(written.count("\n"), 1)
        detail = written[len("RUN_NOT_FOUND: "):].rstrip("\n")
        self.assertLessEqual(len(detail), 300)  # \xe9 counts as the four characters written
        self.assertTrue(detail.startswith("caf\\xe9 caf\\xe9 "), detail[:40])

    def test_m26_the_line_on_a_stderr_whose_encoding_python_doesnt_know(self):  # ids 5, 20, 24, 25
        import cli
        stream = _OddStream()
        with contextlib.redirect_stderr(stream):
            cli._line("RUN_NOT_FOUND", "/x/" + "\udcff" * 100)
        self.assertEqual("".join(stream.parts), "RUN_NOT_FOUND: " + ("/x/" + "\\udcff" * 100)[:300] + "\n")


if __name__ == "__main__":
    unittest.main()
