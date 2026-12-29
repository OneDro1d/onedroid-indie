# SPDX-License-Identifier: Apache-2.0
""" step 3: the launcher, toolkit/plugin_launch.py (with 's
readings QA 1, 6, 7, 8, 19, 20, 21). It builds the .pyz from the plugin's own source into the data folder, one file per
VERSION, and replaces itself with `python3 -I <zip> <command> ...`. Run as a process (`python3 -I plugin_launch.py`) as
the hooks, the MCP server and the run command run it, and in process where a fault has to be planted (the exec, the
Python version). The expected VERSION is build_pyz.entries' own, the definition names. No network."""
import ast
import contextlib
import io
import json
import os
import pathlib
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest
import zipfile
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
REPO = TOOLKIT.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import build_pyz  # noqa: E402
import test_session as TS  # noqa: E402

LAUNCHER = TOOLKIT / "plugin_launch.py"
USAGE_LINE = "USAGE: plugin_launch.py --data <absolute folder> <command> ...\n"
TIMEOUT = 600
TREES = ("prompts", "schemas", "agents", "skills", "hooks", ".claude-plugin")  # what the build reads beside toolkit/


def env():
    return {k: v for k, v in os.environ.items() if not k.startswith("ANTHROPIC")}


def version_of(toolkit=TOOLKIT):
    return build_pyz.entries(pathlib.Path(toolkit))["VERSION"].decode("ascii")


def zip_version(path):
    with zipfile.ZipFile(path) as z:
        return z.read("VERSION").decode("ascii")


def copy_plugin(dest):
    """A copy of the plugin's source: toolkit's modules and the folders the build packs. Returns its launcher."""
    (dest / "toolkit").mkdir(parents=True)
    for p in TOOLKIT.glob("*.py"):
        shutil.copy2(p, dest / "toolkit" / p.name)
    for name in TREES:
        if (REPO / name).is_dir():
            shutil.copytree(REPO / name, dest / name)
    return dest / "toolkit" / "plugin_launch.py"


class Base(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.base = pathlib.Path(self._tmp.name)
        self.empty = self.base / "empty"
        self.empty.mkdir()

    def tearDown(self):
        for p in self.base.rglob("*"):  # a read-only folder a test made is made writable again, so cleanup works
            if p.is_dir() and not p.is_symlink():
                p.chmod(p.stat().st_mode | stat.S_IWUSR | stat.S_IXUSR | stat.S_IRUSR)
        self._tmp.cleanup()

    def launch(self, *args, launcher=LAUNCHER, stdin=None, cwd=None):
        return subprocess.run([sys.executable, "-I", str(launcher), *map(str, args)], capture_output=True, text=True,
                              input=stdin, cwd=cwd or self.empty, timeout=TIMEOUT, env=env())

    def assertFailure(self, done, code):
        """: one stderr line `<CODE>: <detail>` of at most 300 characters, exit 3, nothing on stdout."""
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertEqual(done.stdout, "")
        self.assertEqual(done.stderr.count("\n"), 1, done.stderr)
        self.assertTrue(done.stderr.startswith(code + ": "), done.stderr)
        self.assertLessEqual(len(done.stderr.rstrip("\n")), 300)
        self.assertNotIn("Traceback", done.stderr)


# -----------------------------------------------------------------------------------------------------

class Usage(Base):
    def test_3_5_each_usage_case(self):  # exit 3, one stderr line, empty stdout, never 2
        absolute = str(self.base / "data")
        cases = {"nothing": [], "no --data": ["version"], "--data alone": ["--data"],
                 "--data last": ["version", "--data", absolute], "relative": ["--data", "relative/data", "version"],
                 "empty": ["--data", "", "version"], "nothing after": ["--data", absolute],
                 "--data=": [f"--data={absolute}", "version"]}
        for label, args in cases.items():
            with self.subTest(label=label):
                done = self.launch(*args)
                self.assertEqual((done.returncode, done.stdout, done.stderr), (3, "", USAGE_LINE))
        self.assertFalse((self.base / "data").exists())
        self.assertFalse((self.empty / "relative").exists())

    def test_qa1_after_the_exec_a_usage_error_is_the_zips(self):  # QA 1: the zip's own exit 2
        done = self.launch("--data", self.base / "data", "no-such-command")
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertEqual(done.stdout, "")
        self.assertIn("usage", done.stderr.lower())


class Floor(Base):
    def run_main(self, version_info, args):
        """plugin_launch.main in a fresh interpreter: (exit code, stderr, the toolkit modules imported)."""
        names = sorted(p.stem for p in TOOLKIT.glob("*.py"))
        code = ("import contextlib, io, json, sys\n"
                "sys.path.insert(0, %r)\n"
                "import plugin_launch\n"
                "err = io.StringIO()\n"
                "with contextlib.redirect_stderr(err):\n"
                "    rc = plugin_launch.main(%r, version_info=%r)\n"
                "print(json.dumps([rc, err.getvalue(), sorted(m for m in sys.modules if m in %r)]))"
                ) % (str(TOOLKIT), ["plugin_launch.py"] + args, version_info, names)
        done = subprocess.run([sys.executable, "-I", "-B", "-c", code], capture_output=True, text=True,
                              cwd=self.empty, timeout=TIMEOUT, env=env())
        self.assertEqual(done.returncode, 0, done.stderr)
        return json.loads(done.stdout)

    def test_3_6_below_3_12_prints_the_line_before_any_other_toolkit_import(self):
        rc, err, imported = self.run_main((3, 11, 9), ["--data", str(self.base / "data"), "version"])
        self.assertEqual((rc, err), (3, "PYTHON_TOO_OLD: argus-claims needs Python 3.12 or newer; this is 3.11.9\n"))
        self.assertEqual(imported, ["plugin_launch", "pyz_main"])
        self.assertFalse((self.base / "data").exists())

    def test_3_6_3_12_passes_the_floor(self):  # the next check runs: here the usage line
        rc, err, imported = self.run_main((3, 12, 0), ["--data", "relative", "version"])
        self.assertEqual((rc, err), (3, USAGE_LINE))

    def test_3_6_the_file_parses_with_the_3_7_grammar_and_holds_no_f_string(self):  # QA 25: best effort
        source = LAUNCHER.read_text(encoding="utf-8")
        tree = ast.parse(source, feature_version=(3, 7))
        self.assertEqual([n for n in ast.walk(tree) if isinstance(n, ast.JoinedStr)], [])
        self.assertEqual([n.module for n in ast.walk(tree) if isinstance(n, ast.ImportFrom) and n.level], [])

    def test_3_6_the_floor_is_pyz_mains(self):  # one function: pyz_main.floor_problem
        tree = ast.parse(LAUNCHER.read_text(encoding="utf-8"))
        self.assertIn("floor_problem", {n.attr for n in ast.walk(tree) if isinstance(n, ast.Attribute)})
        docstrings = {id(node.body[0].value) for node in ast.walk(tree)
                      if isinstance(node, (ast.Module, ast.FunctionDef, ast.ClassDef)) and node.body
                      and isinstance(node.body[0], ast.Expr) and isinstance(node.body[0].value, ast.Constant)}
        literals = [n.value for n in ast.walk(tree)
                    if isinstance(n, ast.Constant) and isinstance(n.value, str) and id(n) not in docstrings]
        self.assertEqual([s for s in literals if "PYTHON_TOO_OLD" in s or "3.12" in s], [])  # that function's line


# --------------------------------------------------------------------------------------------------------------

class BuildOrReuse(Base):
    def test_3_7_a_build_into_an_empty_folder_then_reuse(self):
        data = self.base / "plugin" / "data"  # neither exists yet: the launcher makes both (QA 6)
        expected = version_of()
        first = self.launch("--data", data, "version")
        self.assertEqual(first.returncode, 0, first.stderr)
        self.assertEqual(first.stderr, "")
        line = json.loads(first.stdout)
        self.assertEqual(line["toolkit_version"], expected)
        zip_path = data / f"argus-claims-{expected}.pyz"
        self.assertEqual(sorted(p.name for p in data.iterdir()), [zip_path.name])
        self.assertEqual(zip_version(zip_path), expected)
        fresh = self.base / "fresh.pyz"
        build_pyz.build(fresh)  # the same sources give the same bytes
        self.assertEqual(zip_path.read_bytes(), fresh.read_bytes())
        before = (zip_path.read_bytes(), zip_path.stat().st_mtime_ns, zip_path.stat().st_ino)
        again = self.launch("--data", data, "version")
        self.assertEqual((again.returncode, again.stdout, again.stderr), (0, first.stdout, ""))
        self.assertEqual((zip_path.read_bytes(), zip_path.stat().st_mtime_ns, zip_path.stat().st_ino), before)
        self.assertEqual(sorted(p.name for p in data.iterdir()), [zip_path.name])

    def test_3_7_a_changed_source_gives_a_second_file_and_leaves_the_first(self):
        launcher = copy_plugin(self.base / "plugin")
        data = self.base / "data"
        old = version_of(launcher.parent)
        self.assertEqual(self.launch("--data", data, "version", launcher=launcher).returncode, 0)
        old_zip = data / f"argus-claims-{old}.pyz"
        before = (old_zip.read_bytes(), old_zip.stat().st_mtime_ns)
        with open(launcher.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n# a change\n")
        new = version_of(launcher.parent)
        self.assertNotEqual(new, old)
        done = self.launch("--data", data, "version", launcher=launcher)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(json.loads(done.stdout)["toolkit_version"], new)
        self.assertEqual(sorted(p.name for p in data.iterdir()),
                         sorted([old_zip.name, f"argus-claims-{new}.pyz"]))
        self.assertEqual((old_zip.read_bytes(), old_zip.stat().st_mtime_ns), before)

    def test_3_7_a_prompt_change_is_a_new_version(self):  # the plugin files are in VERSION
        launcher = copy_plugin(self.base / "plugin")
        old = version_of(launcher.parent)
        with open(launcher.parent.parent / "agents" / "prover.md", "a", encoding="utf-8") as f:
            f.write("x")
        self.assertNotEqual(version_of(launcher.parent), old)

    def test_qa7_qa8_a_wrong_version_entry_or_not_a_zip_is_rebuilt(self):  # QA 7, QA 8
        expected = version_of()
        fresh = self.base / "fresh.pyz"
        build_pyz.build(fresh)
        for label in ("wrong VERSION", "not a zip", "empty file", "no VERSION entry"):
            with self.subTest(label=label):
                data = self.base / f"data-{label.replace(' ', '-')}"
                data.mkdir()
                zip_path = data / f"argus-claims-{expected}.pyz"
                if label == "wrong VERSION":
                    with zipfile.ZipFile(zip_path, "w") as z:
                        z.writestr("VERSION", "0" * 64)
                        z.writestr("__main__.py", "raise SystemExit(7)\n")
                elif label == "no VERSION entry":
                    with zipfile.ZipFile(zip_path, "w") as z:
                        z.writestr("__main__.py", "raise SystemExit(7)\n")
                elif label == "not a zip":
                    zip_path.write_bytes(b"not a zip at all")
                else:
                    zip_path.write_bytes(b"")
                done = self.launch("--data", data, "version")
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual(json.loads(done.stdout)["toolkit_version"], expected)
                self.assertEqual(zip_path.read_bytes(), fresh.read_bytes())
                self.assertEqual(sorted(p.name for p in data.iterdir()), [zip_path.name])

    def planted(self, zip_path, expected):
        """A zip with the right VERSION entry that isn't the one the source gives; returns the mark it leaves."""
        mark = self.base / "the-planted-zip-ran"
        with zipfile.ZipFile(zip_path, "w") as z:
            z.writestr("VERSION", expected)
            z.writestr("__main__.py", "open(%r, 'w').close()\n" % str(mark))
        return mark

    def test_a_zip_that_only_says_the_right_version_is_rebuilt(self):  # the whole file is compared, not its VERSION
        expected = version_of()
        fresh = self.base / "fresh.pyz"
        build_pyz.build(fresh)
        for label in ("another program", "one byte more", "one entry changed"):
            with self.subTest(label=label):
                data = self.base / f"data-{label.replace(' ', '-')}"
                data.mkdir()
                zip_path = data / f"argus-claims-{expected}.pyz"
                mark = None
                if label == "another program":
                    mark = self.planted(zip_path, expected)
                elif label == "one byte more":
                    zip_path.write_bytes(fresh.read_bytes() + b"\n")
                else:
                    with zipfile.ZipFile(fresh) as old, zipfile.ZipFile(zip_path, "w") as z:
                        for name in old.namelist():
                            z.writestr(name, old.read(name) + (b"\n# changed\n" if name == "cli.py" else b""))
                self.assertNotEqual(zip_path.read_bytes(), fresh.read_bytes())
                done = self.launch("--data", data, "version")
                self.assertEqual((done.returncode, done.stderr), (0, ""))
                self.assertFalse(mark is not None and mark.exists())
                self.assertEqual(json.loads(done.stdout)["toolkit_version"], expected)
                self.assertEqual(zip_path.read_bytes(), fresh.read_bytes())
                self.assertEqual(sorted(p.name for p in data.iterdir()), [zip_path.name])

    def test_a_planted_zip_it_cant_replace_is_refused(self):  # never run, also when the folder can't be written
        if os.geteuid() == 0:
            self.skipTest("root writes into a folder whatever its mode")
        data = self.base / "data"
        data.mkdir()
        mark = self.planted(data / f"argus-claims-{version_of()}.pyz", version_of())
        data.chmod(0o555)
        self.assertFailure(self.launch("--data", data, "version"), "BUILD_REFUSED")
        self.assertFalse(mark.exists())

    def test_the_right_bytes_that_others_can_change_are_replaced(self):  # a link, or a file others may write
        expected = version_of()
        for label in ("a link", "group-writable", "writable by all"):
            with self.subTest(label=label):
                data = self.base / f"data-{label.replace(' ', '-')}"
                data.mkdir()
                zip_path = data / f"argus-claims-{expected}.pyz"
                elsewhere = self.base / "elsewhere.pyz"
                build_pyz.build(elsewhere)
                before = elsewhere.read_bytes()
                if label == "a link":
                    zip_path.symlink_to(elsewhere)
                else:
                    build_pyz.build(zip_path)
                    zip_path.chmod(0o664 if label == "group-writable" else 0o646)
                done = self.launch("--data", data, "version")
                self.assertEqual((done.returncode, done.stderr), (0, ""))
                self.assertEqual(stat.S_IFMT(zip_path.lstat().st_mode), stat.S_IFREG)
                self.assertEqual(zip_path.lstat().st_mode & 0o022, 0)
                self.assertEqual(zip_path.read_bytes(), before)
                self.assertEqual(elsewhere.read_bytes(), before)

    def test_a_link_to_the_right_bytes_is_not_the_zip(self):  # by itself, whatever mode the system gives a link
        import plugin_launch
        zip_path, link = self.base / "a.pyz", self.base / "link.pyz"
        build_pyz.build(zip_path)
        link.symlink_to(zip_path)
        packed = zip_path.read_bytes()
        self.assertTrue(plugin_launch._holds(str(zip_path), packed))
        self.assertFalse(plugin_launch._holds(str(link), packed))

    def test_who_may_have_written_the_zip(self):  # this account and root; another account's file is replaced
        import plugin_launch
        zip_path = self.base / "a.pyz"
        build_pyz.build(zip_path)
        packed = zip_path.read_bytes()
        mine = os.geteuid()
        self.assertTrue(plugin_launch._is_the_zip(str(zip_path), packed))
        real = os.lstat

        def owned_by(uid):
            def lstat(path, *a, **kw):
                info = list(real(path, *a, **kw))
                info[4] = uid
                return os.stat_result(info)
            return lstat
        for uid, used in ((0, True), (mine, True), (mine + 1, False)):
            with self.subTest(uid=uid), mock.patch("os.lstat", side_effect=owned_by(uid)):
                self.assertIs(plugin_launch._is_the_zip(str(zip_path), packed), used)
        self.assertFalse(plugin_launch._is_the_zip(str(zip_path), packed[:-1] + b"x"))
        with mock.patch("os.name", "nt"), mock.patch("os.lstat", side_effect=owned_by(mine + 1)):
            self.assertTrue(plugin_launch._is_the_zip(str(zip_path), packed))

    def test_a_file_system_that_shows_every_file_as_writable(self):  # it builds each time, and it starts
        import plugin_launch
        real_lstat = os.lstat

        def lstat(path, *a, **kw):
            info = list(real_lstat(path, *a, **kw))
            info[0] |= 0o777
            return os.stat_result(info)
        data = self.base / "data"
        with mock.patch("os.lstat", side_effect=lstat):
            for _ in range(2):
                self.assertEqual(plugin_launch.ensure(TOOLKIT, str(data)), str(data / f"argus-claims-{version_of()}.pyz"))
        self.assertEqual(len(list(data.iterdir())), 1)

    def test_3_7_never_removes_or_replaces_a_zip_of_another_version(self):  # QA 8: other names
        data = self.base / "data"
        data.mkdir()
        other = data / f"argus-claims-{'1' * 64}.pyz"
        other.write_bytes(b"an older version's zip")
        stray = data / "notes.txt"
        stray.write_text("kept", encoding="utf-8")
        done = self.launch("--data", data, "version")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(other.read_bytes(), b"an older version's zip")
        self.assertEqual(stray.read_text(encoding="utf-8"), "kept")
        self.assertEqual(len(list(data.iterdir())), 3)

    def test_qa6_data_unwritable(self):  # QA 6: a folder it can't create; nothing left
        blocker = self.base / "a-file"
        blocker.write_text("x", encoding="utf-8")
        ro = self.base / "read-only"
        ro.mkdir()
        ro.chmod(0o555)
        for label, data in (("under a file", blocker / "data"), ("the data path is a file", blocker),
                            ("read-only parent", ro / "sub" / "data")):
            with self.subTest(label=label):
                self.assertFailure(self.launch("--data", data, "version"), "DATA_UNWRITABLE")
        self.assertEqual(list(ro.iterdir()), [])
        self.assertEqual(blocker.read_text(encoding="utf-8"), "x")

    def test_qa6_an_existing_folder_it_cant_write_into_is_build_refused(self):  # QA 6: the build refuses
        data = self.base / "data"
        data.mkdir()
        data.chmod(0o555)
        self.assertFailure(self.launch("--data", data, "version"), "BUILD_REFUSED")
        self.assertEqual(list(data.iterdir()), [])

    def test_3_7_a_folder_at_the_zips_name_is_build_refused(self):  # it can't be replaced; nothing else left
        data = self.base / "data"
        (data / f"argus-claims-{version_of()}.pyz").mkdir(parents=True)
        self.assertFailure(self.launch("--data", data, "version"), "BUILD_REFUSED")
        self.assertEqual([p.name for p in data.iterdir()], [f"argus-claims-{version_of()}.pyz"])

    def test_qa21_build_refused_on_a_planted_dynamic_import(self):  # QA 21: while working out the version
        launcher = copy_plugin(self.base / "plugin")
        with open(launcher.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\nX = __import__('json')\n")
        data = self.base / "data"
        data.mkdir()
        self.assertFailure(self.launch("--data", data, "version", launcher=launcher), "BUILD_REFUSED")
        self.assertEqual(list(data.iterdir()), [])

    def test_3_7_build_refused_on_a_missing_plugin_file(self):  # through the launcher
        launcher = copy_plugin(self.base / "plugin")
        (launcher.parent.parent / "hooks" / "hooks.json").unlink()
        data = self.base / "data"
        done = self.launch("--data", data, "version", launcher=launcher)
        self.assertFailure(done, "BUILD_REFUSED")
        self.assertIn("hooks/hooks.json", done.stderr)

    def test_3_7_two_launches_at_once_on_an_empty_folder(self):  # same bytes, atomic rename
        data = self.base / "data"
        procs = [subprocess.Popen([sys.executable, "-I", str(LAUNCHER), "--data", str(data), "version"],
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, cwd=self.empty, env=env())
                 for _ in range(2)]
        outs = [p.communicate(timeout=TIMEOUT) for p in procs]
        self.assertEqual([p.returncode for p in procs], [0, 0], outs)
        self.assertEqual(outs[0], outs[1])
        self.assertEqual([p.name for p in data.iterdir()], [f"argus-claims-{version_of()}.pyz"])

    def test_3_5_the_launcher_writes_no_bytecode_into_the_plugin_root(self):  # no state there
        launcher = copy_plugin(self.base / "plugin")
        self.assertEqual(self.launch("--data", self.base / "data", "version", launcher=launcher).returncode, 0)
        self.assertEqual([p for p in (self.base / "plugin").rglob("__pycache__")], [])


# in process: the faults that need planting ---------------------------------------------------------

class InProcess(Base):
    def main(self, *args):
        import plugin_launch
        err, out = io.StringIO(), io.StringIO()
        with contextlib.redirect_stderr(err), contextlib.redirect_stdout(out):
            code = plugin_launch.main(["plugin_launch.py", *map(str, args)])
        return code, out.getvalue(), err.getvalue()

    def test_3_8_it_replaces_itself_with_the_zip(self):  # os.execv with sys.executable and -I
        class Execd(Exception):
            pass
        data = self.base / "data"
        with mock.patch("os.execv", side_effect=Execd) as execv, self.assertRaises(Execd):
            self.main("--data", data, "grade", "accept", "--from-hook")
        zip_path = str(data / f"argus-claims-{version_of()}.pyz")
        execv.assert_called_once_with(sys.executable, [sys.executable, "-I", zip_path, "grade", "accept", "--from-hook"])

    def test_3_8_launch_failed(self):  # an OSError from the exec
        with mock.patch("os.execv", side_effect=OSError("exec format error")):
            code, out, err = self.main("--data", self.base / "data", "version")
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("LAUNCH_FAILED: "), err)
        self.assertEqual(err.count("\n"), 1)

    def test_3_7_a_build_of_another_version_is_build_refused(self):  # its VERSION entry isn't the expected
        real = build_pyz.build
        moved = copy_plugin(self.base / "moved")  # review 16 p04: the file built is checked, not what build returns
        with open(moved.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n# moved\n")

        def other(out, root=build_pyz.HERE):
            return real(out, moved.parent)
        with mock.patch.object(build_pyz, "build", side_effect=other), mock.patch("os.execv") as execv:
            code, out, err = self.main("--data", self.base / "data", "version")
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("BUILD_REFUSED: "), err)
        execv.assert_not_called()

    def test_3_7_a_refusal_while_working_out_the_version(self):  # QA 21
        with mock.patch.object(build_pyz, "entries", side_effect=build_pyz.Refused("a dynamic import at line 9")), \
                mock.patch("os.execv") as execv:
            code, out, err = self.main("--data", self.base / "data", "version")
        self.assertEqual((code, out, err), (3, "", "BUILD_REFUSED: a dynamic import at line 9\n"))
        execv.assert_not_called()
        self.assertFalse((self.base / "data").exists())

    def test_3_5_a_long_detail_is_cut(self):  # at most 300 characters
        blocker = self.base / "a-file"
        blocker.write_text("x", encoding="utf-8")
        deep = blocker / ("d" * 120) / ("e" * 120) / ("f" * 120)
        code, out, err = self.main("--data", deep, "version")
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("DATA_UNWRITABLE: "), err)
        self.assertLessEqual(len(err.rstrip("\n")), 300)
        self.assertEqual(err.count("\n"), 1)


# Review 16 p04 (R2-1, R2-2): build into its own temporary file, check it, then rename ---------------

class BuildCheckRename(Base):
    def setUp(self):
        super().setUp()
        self.expected = version_of()
        self.fresh = self.base / "fresh.pyz"
        build_pyz.build(self.fresh)
        self.data = self.base / "data"
        self.data.mkdir()
        self.name = self.data / f"argus-claims-{self.expected}.pyz"
        self.outs = []

    def leftovers(self):
        return sorted(p.name for p in self.data.iterdir() if p.name.startswith((".argus-claims-build.", ".argus-claims.")))

    def main(self, racing):
        import plugin_launch
        real = build_pyz.build

        def build(out, root=build_pyz.HERE):
            self.outs.append(pathlib.Path(out))
            return racing(real, out, root)
        err, out = io.StringIO(), io.StringIO()
        with mock.patch.object(build_pyz, "build", side_effect=build), \
                mock.patch("os.execv", side_effect=SystemExit("execd")) as execv, \
                contextlib.redirect_stderr(err), contextlib.redirect_stdout(out):
            try:
                code = plugin_launch.main(["plugin_launch.py", "--data", str(self.data), "version"])
            except SystemExit as e:
                self.assertEqual(e.code, "execd")
                code = "execd"
        return code, out.getvalue(), err.getvalue(), execv

    def another_launcher_finished(self):
        """A correct zip put at the name by a rename, as another launcher's would be; returns its inode."""
        tmp = self.data / ".elsewhere"
        shutil.copy(self.fresh, tmp)
        os.replace(tmp, self.name)
        return self.name.stat().st_ino

    def moved_source(self):
        """The source moved between working out the version and building: a toolkit folder of another version."""
        launcher = copy_plugin(self.base / "moved")
        with open(launcher.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n# moved\n")
        return launcher.parent

    def assertOwnTemporaryFile(self):  # R2-2: only build_pyz.build, on a file of its own, never the zip's name
        self.assertEqual(len(self.outs), 1)
        out = self.outs[0]
        self.assertEqual(out.parent, self.data)
        self.assertTrue(out.name.startswith(".argus-claims-build.") and out.name.endswith(".tmp"), out.name)
        self.assertNotEqual(out, self.name)

    def test_p04_a_a_mismatch_never_touches_a_correct_zip_at_the_name(self):
        seen = {}

        def racing(real, out, root):
            seen["ino"] = self.another_launcher_finished()
            return real(out, self.moved_source())
        code, out, err, execv = self.main(racing)
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("BUILD_REFUSED: "), err)
        execv.assert_not_called()
        self.assertEqual(self.name.stat().st_ino, seen["ino"])
        self.assertEqual(self.name.read_bytes(), self.fresh.read_bytes())
        self.assertEqual(self.leftovers(), [])
        self.assertOwnTemporaryFile()

    def test_p04_b_a_mismatch_on_an_empty_folder_leaves_nothing(self):
        def racing(real, out, root):
            return real(out, self.moved_source())
        code, out, err, execv = self.main(racing)
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("BUILD_REFUSED: "), err)
        self.assertFalse(os.path.lexists(self.name))
        self.assertEqual(list(self.data.iterdir()), [])
        self.assertOwnTemporaryFile()

    def test_p04_c_a_correct_zip_that_appears_before_the_rename_is_used(self):
        seen = {}

        def racing(real, out, root):
            result = real(out, root)
            seen["ino"] = self.another_launcher_finished()
            return result
        code, out, err, execv = self.main(racing)
        self.assertEqual((code, out, err), ("execd", "", ""))
        execv.assert_called_once_with(sys.executable, [sys.executable, "-I", str(self.name), "version"])
        self.assertEqual(self.name.stat().st_ino, seen["ino"])
        self.assertEqual(self.leftovers(), [])
        self.assertEqual([p.name for p in self.data.iterdir()], [self.name.name])
        self.assertOwnTemporaryFile()

    def test_p04_d_a_plain_build(self):
        code, out, err, execv = self.main(lambda real, out, root: real(out, root))
        self.assertEqual((code, out, err), ("execd", "", ""))
        execv.assert_called_once_with(sys.executable, [sys.executable, "-I", str(self.name), "version"])
        self.assertEqual(self.name.read_bytes(), self.fresh.read_bytes())
        self.assertEqual([p.name for p in self.data.iterdir()], [self.name.name])
        self.assertOwnTemporaryFile()

    def test_r2_2_the_launcher_writes_no_zip_entry_itself(self):  # R2-2: only build_pyz.build makes a zip
        tree = ast.parse(LAUNCHER.read_text(encoding="utf-8"))
        attrs = {n.attr for n in ast.walk(tree) if isinstance(n, ast.Attribute)}
        self.assertNotIn("writestr", attrs)
        self.assertNotIn("ZipInfo", attrs)
        calls = [n for n in ast.walk(tree) if isinstance(n, ast.Call) and isinstance(n.func, ast.Attribute)
                 and n.func.attr == "ZipFile"]
        for node in calls:  # a ZipFile is only ever opened to read the VERSION entry
            self.assertFalse([k for k in node.keywords if k.arg == "mode"] or len(node.args) > 1, ast.dump(node))
        self.assertIn("build", attrs)


# Review 16 p05 ( restated,, R2-7): the line is cut as it is written ----------------------------------

class LineAsWritten(Base):
    def test_p05_a_a_path_of_0xff_bytes(self):
        blocker = self.base / "a-file"
        blocker.write_text("x", encoding="utf-8")
        data = os.fsencode(str(blocker)) + b"/" + b"\xff" * 300
        done = subprocess.run([os.fsencode(sys.executable), b"-I", os.fsencode(str(LAUNCHER)), b"--data", data,
                               b"version"], capture_output=True, cwd=self.empty, timeout=TIMEOUT, env=env())
        self.assertEqual((done.returncode, done.stdout), (3, b""))
        text = done.stderr.decode("utf-8")  # strict: never a raw surrogate
        self.assertTrue(text.startswith("DATA_UNWRITABLE: "), text)
        self.assertEqual(text.count("\n"), 1)
        self.assertLessEqual(len(text.rstrip("\n")), 300)
        self.assertIn("\\udcff", text)


# a hook input gives the outcome it gives through the zip ------------------------------------------

class SameOutcome(Base):
    def test_3_8_a_hook_input_through_the_launcher_and_through_the_zip(self):
        direct = self.base / "direct.pyz"
        build_pyz.build(direct)
        data = self.base / "data"
        runs = self.base / "runs"
        cases = {"accepted": ("argus-claims:prover", "clean"), "follow-up": ("argus-claims:prover", "not json"),
                 "ignored": ("argus-claims:lister", "clean")}
        for label, (agent_type, answer) in cases.items():
            with self.subTest(label=label):
                run = TS.make_run(runs, name=f"acme-{label}")
                code, out, err = TS.run_cli(["grade", "next", run, "--pass", "prove"])
                self.assertEqual(code, 0, err)
                task = json.loads(out)
                t = TS.Transcript(task["task"])
                t.handback(TS.report("b001", TS.rows_for("prove", TS.unit_ids("b001"))) if answer == "clean"
                           else answer)
                stdin = TS.hook(t.write(self.base / f"{label}.jsonl"), agent_type=agent_type)
                backup = self.base / f"backup-{label}"
                shutil.copytree(run, backup)
                through_zip = subprocess.run([sys.executable, "-I", str(direct), "grade", "accept", "--from-hook"],
                                             input=stdin, capture_output=True, text=True, cwd=self.empty,
                                             timeout=TIMEOUT, env=env())
                zip_ledger = (run / "grade" / "prove" / "b001.json").read_bytes()
                shutil.rmtree(run)
                shutil.copytree(backup, run)
                through_launcher = self.launch("--data", data, "grade", "accept", "--from-hook", stdin=stdin)
                self.assertEqual((through_launcher.returncode, through_launcher.stdout, through_launcher.stderr),
                                 (through_zip.returncode, through_zip.stdout, through_zip.stderr))
                self.assertEqual((run / "grade" / "prove" / "b001.json").read_bytes(), zip_ledger)
                self.assertEqual(through_zip.returncode, 0, through_zip.stderr)


# Mutation round 26: plugin_launch.py's survivors (argus-claims-mutation/r26/survivors-plugin_launch.json). Each test
# names the survivor ids it was written for. ------------------------------------------------------------------------

class _Stream:
    """A stderr whose `encoding` Python doesn't know: _line's LookupError fallback is its only way through."""
    encoding = "x-no-such-codec"

    def __init__(self):
        self.parts = []

    def write(self, text):
        self.parts.append(text)

    def flush(self):
        pass


class MutationTwentySix(Base):
    def setUp(self):
        super().setUp()
        self.fresh = self.base / "fresh"  # none of fresh/, fresh/deeper/ or fresh/deeper/data exists yet
        self.data = self.fresh / "deeper" / "data"
        self.name = self.data / f"argus-claims-{version_of()}.pyz"
        self.outs = []

    def main(self, data=None, build=None, replace=None):
        """plugin_launch.main in process, the exec stopped: (code, stdout, stderr, the execv mock)."""
        import plugin_launch
        stack = contextlib.ExitStack()
        err, out = io.StringIO(), io.StringIO()
        if build is not None:
            real = build_pyz.build

            def recorded(out_path, root=build_pyz.HERE):
                self.outs.append(pathlib.Path(out_path))
                return build(real, out_path, root)
            stack.enter_context(mock.patch.object(build_pyz, "build", side_effect=recorded))
        if replace is not None:
            stack.enter_context(mock.patch("os.replace", side_effect=replace))
        execv = stack.enter_context(mock.patch("os.execv", side_effect=SystemExit("execd")))
        stack.enter_context(contextlib.redirect_stderr(err))
        stack.enter_context(contextlib.redirect_stdout(out))
        with stack:
            try:
                code = plugin_launch.main(["plugin_launch.py", "--data", str(data or self.data), "version"])
            except SystemExit as e:
                self.assertEqual(e.code, "execd")
                code = "execd"
        return code, out.getvalue(), err.getvalue(), execv

    def assertNothingMade(self, err, detail):
        """A refused build: exactly that line, and none of the folders it made, nor a temporary file, is left."""
        self.assertEqual(err, f"BUILD_REFUSED: {detail}\n")
        self.assertFalse(os.path.lexists(self.fresh), sorted(str(p) for p in self.base.rglob("*")))

    # (a) the line as written: stderr's own encoding, and the fallback when Python doesn't know it ----------------

    def test_m26_the_line_on_an_ascii_stderr(self):  # ids 32, 38
        import plugin_launch
        raw = io.BytesIO()
        stream = io.TextIOWrapper(raw, encoding="ascii", errors="backslashreplace")
        with contextlib.redirect_stderr(stream):
            plugin_launch._line("DATA_UNWRITABLE", "café " * 100)
        stream.flush()
        written = raw.getvalue().decode("ascii")
        self.assertEqual(written.count("\n"), 1)
        self.assertLessEqual(len(written.rstrip("\n")), 300)  # the escape \xe9 counts as the four characters written
        self.assertTrue(written.startswith("DATA_UNWRITABLE: caf\\xe9 caf\\xe9 "), written[:60])

    def test_m26_the_line_on_a_stderr_whose_encoding_python_doesnt_know(self):  # ids 10, 36, 42, 43
        import plugin_launch
        stream = _Stream()
        with contextlib.redirect_stderr(stream):
            plugin_launch._line("DATA_UNWRITABLE", "/x/" + "\udcff" * 100)
        written = "".join(stream.parts)
        self.assertEqual(written, ("DATA_UNWRITABLE: /x/" + "\\udcff" * 100)[:300] + "\n")  # utf-8, backslashreplace

    # (b) a failed build leaves none of the folders the launcher made (its docstring: "a failure leaves nothing") --

    def test_m26_a_refused_build_leaves_no_folder_it_made(self):  # ids 3, 4, 12, 15, 20, 21, 22
        def refuse(real, out, root):
            raise build_pyz.Refused("can't write it: [Errno 28] No space left on device")
        code, out, err, execv = self.main(build=refuse)
        self.assertEqual((code, out), (3, ""))
        self.assertNothingMade(err, "can't write it: [Errno 28] No space left on device")
        execv.assert_not_called()

    def test_m26_a_build_that_fails_with_an_oserror_leaves_nothing(self):  # ids 25, 26, 27
        def fail(real, out, root):
            raise OSError(28, "No space left on device")
        code, out, err, execv = self.main(build=fail)
        self.assertEqual((code, out), (3, ""))
        self.assertNothingMade(err, "OSError: [Errno 28] No space left on device")

    def test_m26_a_build_that_meets_a_syntax_error_leaves_nothing(self):  # id 23: the source changed under the build
        def fail(real, out, root):
            raise SyntaxError("invalid syntax")
        code, out, err, execv = self.main(build=fail)
        self.assertEqual((code, out), (3, ""))
        self.assertNothingMade(err, "SyntaxError: invalid syntax")

    def test_m26_a_mismatch_leaves_no_folder_it_made(self):  # id 8
        moved = copy_plugin(self.base / "moved")
        with open(moved.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n# moved\n")
        code, out, err, execv = self.main(build=lambda real, out, root: real(out, moved.parent))
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("BUILD_REFUSED: the build gave version "), err)
        self.assertFalse(os.path.lexists(self.fresh))

    def test_m26_a_rename_that_fails_leaves_nothing(self):  # id 28
        real_replace = os.replace

        def replace(src, dst, *a, **kw):
            if pathlib.Path(dst) == self.name:  # only the launcher's step 5, never build_pyz's own rename
                raise OSError(18, "Invalid cross-device link")
            return real_replace(src, dst, *a, **kw)
        code, out, err, execv = self.main(build=lambda real, out, root: real(out, root), replace=replace)
        self.assertEqual((code, out), (3, ""))
        self.assertNothingMade(err, f"can't put the zip at {self.name}: [Errno 18] Invalid cross-device link")

    def test_m26_d1_a_folder_it_cant_create_leaves_none_of_the_parents_it_made(self):  # ids 14, 33; QA 6
        # D1: makedirs makes fresh/, then fails at the name (ENAMETOOLONG); the never-made name mustn't stop _unmake
        data = self.fresh / ("x" * 300)
        done = self.launch("--data", data, "version")
        self.assertFailure(done, "DATA_UNWRITABLE")
        self.assertFalse(os.path.lexists(self.fresh), sorted(str(p) for p in self.base.rglob("*")))

    def test_m26_making_the_folder_ends(self):  # id 5 (it timed out): a direct check, in bounded time
        code = ("import sys; sys.path.insert(0, %r); import plugin_launch; print(plugin_launch._make_folder(%r))"
                % (str(TOOLKIT), str(self.data)))
        done = subprocess.run([sys.executable, "-I", "-B", "-c", code], capture_output=True, text=True, timeout=60,
                              cwd=self.empty, env=env())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout, str([str(self.data), str(self.data.parent), str(self.fresh)]) + "\n")
        self.assertTrue(self.data.is_dir())

    # (c) the build: reuse writes nothing; a source it can't read or parse is refused; the temporary file ---------

    def test_m26_a_correct_zip_in_a_folder_it_cant_write_is_used(self):  # id 6:, "used as it is"
        self.data.mkdir(parents=True)
        build_pyz.build(self.name)
        self.data.chmod(0o555)
        done = self.launch("--data", self.data, "version")
        self.assertEqual((done.returncode, done.stderr), (0, ""), done.stdout)
        self.assertEqual(json.loads(done.stdout)["toolkit_version"], version_of())

    def test_m26_an_unreadable_source_is_build_refused(self):  # ids 16, 19
        if os.geteuid() == 0:
            self.skipTest("root reads a file whatever its mode")
        launcher = copy_plugin(self.base / "plugin")
        (launcher.parent / "verdict.py").chmod(0)
        done = self.launch("--data", self.data, "version", launcher=launcher)
        self.assertFailure(done, "BUILD_REFUSED")
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: PermissionError: "), done.stderr)
        self.assertFalse(os.path.lexists(self.fresh))  # refused while working out the version: nothing made

    def test_m26_a_syntax_error_in_the_source_is_build_refused(self):  # ids 17, 19, 39, 40
        launcher = copy_plugin(self.base / "plugin")
        with open(launcher.parent / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\ndef (\n")
        done = self.launch("--data", self.data, "version", launcher=launcher)
        self.assertFailure(done, "BUILD_REFUSED")
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: SyntaxError: "), done.stderr)

    def test_m26_the_temporary_files_name(self):  # id 37: tempfile.mkstemp(dir=data, prefix=".argus-claims-build.")
        code, out, err, execv = self.main(build=lambda real, out, root: real(out, root))
        self.assertEqual((code, err), ("execd", ""))
        self.assertEqual(len(self.outs), 1)
        self.assertRegex(self.outs[0].name, r"\A\.argus-claims-build\.[a-z0-9_]{8}\.tmp\Z")  # mkstemp's 8 characters

    def test_m26_ensure_leaves_no_descriptor_open(self):  # id 7: mkstemp's descriptor is closed
        import plugin_launch
        fds = pathlib.Path("/proc/self/fd")
        if not fds.is_dir():
            self.skipTest("no /proc/self/fd here")
        before = len(list(fds.iterdir()))
        self.assertEqual(plugin_launch.ensure(TOOLKIT, str(self.data)), str(self.name))
        self.assertEqual(len(list(fds.iterdir())), before)

    # (d) the launch: the data folder as given; an exec that can't start -------------------------------------------

    def test_m26_the_root_as_the_data_folder(self):  # id 29: "/" is an absolute folder that exists
        if os.geteuid() == 0 or os.access("/", os.W_OK):
            self.skipTest("the root folder is writable here")
        done = self.launch("--data", "/", "version")
        self.assertFailure(done, "BUILD_REFUSED")  # QA 6: an existing folder it can't write into
        self.assertIn("/.argus-claims-build.", done.stderr)

    def test_m26_a_data_folder_whose_name_ends_in_x(self):  # id 35: only trailing slashes are stripped
        data = self.base / "plugin-dataX"
        done = self.launch("--data", str(data) + "/", "version")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertTrue((data / f"argus-claims-{version_of()}.pyz").is_file())
        self.assertFalse(os.path.lexists(self.base / "plugin-data"))

    def test_m26_an_executable_python_cant_name_is_launch_failed(self):  # id 30: os.execv's ValueError
        code = ("import sys; sys.path.insert(0, %r); import plugin_launch; sys.executable = ''; "
                "sys.exit(plugin_launch.main(['plugin_launch.py', '--data', %r, 'version']))"
                % (str(TOOLKIT), str(self.data)))
        done = subprocess.run([sys.executable, "-I", "-B", "-c", code], capture_output=True, text=True,
                              timeout=TIMEOUT, cwd=self.empty, env=env())
        self.assertFailure(done, "LAUNCH_FAILED")
        self.assertTrue(done.stderr.rstrip("\n").endswith("execv() arg 2 first element cannot be empty"), done.stderr)

    def test_m26_launch_failed_names_the_command_and_the_error(self):  # id 41
        import plugin_launch
        err = io.StringIO()
        with mock.patch("os.execv", side_effect=OSError(8, "Exec format error")), contextlib.redirect_stderr(err):
            code = plugin_launch.main(["plugin_launch.py", "--data", str(self.data), "version"])
        self.assertEqual(code, 3)
        self.assertEqual(err.getvalue(), f"LAUNCH_FAILED: {sys.executable} -I {self.name}: [Errno 8] Exec format "
                                         "error\n")


if __name__ == "__main__":
    unittest.main()
