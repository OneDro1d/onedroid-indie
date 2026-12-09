# SPDX-License-Identifier: Apache-2.0
""" step 1: the .pyz build . The expected module list is worked out
here, independently of build_pyz.py, by walking the imports from cli.py with ast."""
import ast
import hashlib
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
TIMEOUT = 300
SPEC_MODULES = {"claims_harness", "corpus", "fetch", "gate", "gates", "grade_request", "locate", "merge_run",
                "movement", "register", "todo", "verdict",  # "Today that is ..."
                "check_blocks", "grade_loop", "grade_run", "grade_tools", "pass_rows", "transport",  # + slice 3c
                "session", "mcp_server", "lister", "rank",  # + step 2
                "askback", "openrouter", "coverage", "split",  # + D104 A, the breaker, on another maker's model
                "containment",  # + the audit's run-root and sources checks and the symlink-safe writers
                "jsonlimit"}  # + the one JSON reader that refuses too-deep text by its own depth limit
COMMANDS = (("init",), ("fetch",), ("check",), ("gates",), ("merge",), ("version",),  # step 1
            ("list", "next"), ("list", "accept"), ("grade", "next"), ("grade", "accept"),
            ("grade", "finish"), ("holdout", "draw"), ("holdout", "accept"), ("holdout", "replace"), ("tools", "serve"),
            ("plugin", "check"), ("plugin", "status"), ("grade", "launched"), ("rank", "next"), ("rank", "accept"), ("split", "next"), ("split", "accept"), ("select",),  # for step 3's
            ("askback", "ask"), ("askback", "draw"), ("askback", "accept"), ("revise", "draw"),
            ("revise", "accept"))  # D104 A


def toolkit_imports(root, start="cli"):
    """Toolkit modules reachable from `start` by plain imports (an independent oracle for the entry list)."""
    seen, todo = set(), [start]
    while todo:
        name = todo.pop()
        if name in seen:
            continue
        seen.add(name)
        tree = ast.parse((root / f"{name}.py").read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            names = ([a.name for a in node.names] if isinstance(node, ast.Import)
                     else [node.module] if isinstance(node, ast.ImportFrom) and node.module and not node.level else [])
            for n in names:
                top = n.split(".")[0]
                if (root / f"{top}.py").is_file():
                    todo.append(top)
    return seen - {start}


def build(toolkit, out):
    return subprocess.run([sys.executable, "-I", "-B", str(toolkit / "build_pyz.py"), str(out)], capture_output=True,
                          text=True, timeout=TIMEOUT, cwd=tempfile.gettempdir())


RESOURCES = ("prompts/preamble.md", "prompts/prove.md", "prompts/disprove.md", "schemas/answer.schema.json")  # 3c-12
PLUGIN_FILES = (".claude-plugin/plugin.json", "hooks/hooks.json", "skills/run/SKILL.md", "agents/lister.md",
                "agents/ranker.md", "agents/splitter.md", "agents/prover.md", "agents/disprover.md", "agents/holdout.md", "agents/breaker.md", "agents/reviser.md")  # amends 's list


def copy_toolkit(dest):
    """The toolkit's modules in `dest`, and the resources the build packs beside it (dest's parent): the four of 3c-12
    and, from, the plugin files."""
    dest.mkdir(parents=True)
    for p in TOOLKIT.glob("*.py"):
        shutil.copy2(p, dest / p.name)
    for rel in RESOURCES + PLUGIN_FILES:
        target = dest.parent / rel
        if not target.exists():
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(TOOLKIT.parent / rel, target)
    return dest


class Build(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls._tmp = tempfile.TemporaryDirectory()
        cls.root = pathlib.Path(cls._tmp.name)
        cls.pyz = cls.root / "argus-claims.pyz"
        done = build(TOOLKIT, cls.pyz)
        if done.returncode != 0:
            raise RuntimeError(done.stdout + done.stderr)
        cls.line = json.loads(done.stdout)
        cls.stdout = done.stdout

    @classmethod
    def tearDownClass(cls):
        cls._tmp.cleanup()

    def entries(self, path=None):
        with zipfile.ZipFile(path or self.pyz) as z:
            return z.infolist(), {i.filename: z.read(i) for i in z.infolist()}

    def test_the_entries(self):
        infos, data = self.entries()
        modules = toolkit_imports(TOOLKIT)
        self.assertEqual(modules, SPEC_MODULES)
        want = ({"__main__.py", "cli.py", "VERSION"} | {f"{m}.py" for m in modules} | set(RESOURCES)
                | set(PLUGIN_FILES))
        self.assertEqual({i.filename for i in infos}, want)
        self.assertEqual(data["__main__.py"], (TOOLKIT / "pyz_main.py").read_bytes())
        for name in want - {"__main__.py", "VERSION"} - set(RESOURCES) - set(PLUGIN_FILES):
            self.assertEqual(data[name], (TOOLKIT / name).read_bytes(), name)
        for rel in RESOURCES + PLUGIN_FILES:  # 3c-12, : byte copies, at those paths
            self.assertEqual(data[rel], (TOOLKIT.parent / rel).read_bytes(), rel)

    def test_3_37_the_plugin_files_are_resources_at_the_same_path(self):
        _infos, data = self.entries()
        for rel in PLUGIN_FILES:
            with self.subTest(rel=rel):
                self.assertEqual(data[rel], (TOOLKIT.parent / rel).read_bytes())
        self.assertNotIn(".claude-plugin/marketplace.json", data)  # it doesn't run
        self.assertEqual(sorted(n for n in data if n.startswith("agents/")),
                         ["agents/breaker.md", "agents/disprover.md", "agents/holdout.md", "agents/lister.md",
                          "agents/prover.md", "agents/ranker.md", "agents/reviser.md", "agents/splitter.md"])

    def test_3_37_a_missing_plugin_file_refuses_the_build(self):  # as
        for rel in PLUGIN_FILES:
            with self.subTest(rel=rel):
                label = rel.replace("/", "-").lstrip(".")
                copy = copy_toolkit(self.root / f"plugin-{label}" / "toolkit")
                (copy.parent / rel).unlink()
                out = self.root / f"plugin-{label}.pyz"
                done = build(copy, out)
                self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
                self.assertEqual(done.stdout, "")
                self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
                self.assertIn(rel, done.stderr)
                self.assertFalse(out.exists())

    def test_3_37_version_names_the_agents_the_command_and_the_hooks(self):
        for rel in PLUGIN_FILES:
            with self.subTest(rel=rel):
                label = rel.replace("/", "-").lstrip(".")
                copy = copy_toolkit(self.root / f"version-{label}" / "toolkit")
                with open(copy.parent / rel, "ab") as f:
                    f.write(b" ")
                done = build(copy, self.root / f"version-{label}.pyz")
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertNotEqual(json.loads(done.stdout)["toolkit_version"], self.line["toolkit_version"])

    def test_a_missing_resource_refuses_the_build(self):  # 3c-12
        for rel in RESOURCES:
            with self.subTest(rel=rel):
                root = self.root / f"res-{rel.replace('/', '-')}"
                copy = copy_toolkit(root / "toolkit")
                (copy.parent / rel).unlink()
                out = self.root / f"res-{rel.replace('/', '-')}.pyz"
                done = build(copy, out)
                self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
                self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
                self.assertIn(rel, done.stderr)
                self.assertFalse(out.exists())

    def test_the_stdout_line(self):
        self.assertEqual(self.stdout.count("\n"), 1)
        infos, data = self.entries()
        self.assertEqual(self.line, {"pyz": str(self.pyz.resolve()),
                                     "sha256": hashlib.sha256(self.pyz.read_bytes()).hexdigest(),
                                     "toolkit_version": data["VERSION"].decode(), "files": len(infos)})

    def test_version_is_the_hash_of_the_other_entries(self):
        infos, data = self.entries()
        h = hashlib.sha256()
        for name in sorted(n for n in data if n != "VERSION"):
            h.update(name.encode() + b"\0" + data[name] + b"\0")
        self.assertEqual(data["VERSION"].decode(), h.hexdigest())

    def test_entry_metadata(self):
        infos, _ = self.entries()
        self.assertEqual([i.filename for i in infos], sorted(i.filename for i in infos))
        for i in infos:
            with self.subTest(name=i.filename):
                self.assertEqual(i.date_time, (1980, 1, 1, 0, 0, 0))
                self.assertEqual(i.external_attr >> 16, 0o100644)
                self.assertEqual(i.compress_type, zipfile.ZIP_STORED)
        with zipfile.ZipFile(self.pyz) as z:
            self.assertEqual(z.comment, b"")
        self.assertEqual(self.pyz.read_bytes()[:4], b"PK\x03\x04")  # no shebang line before the zip

    def test_the_same_sources_give_the_same_bytes(self):
        copy = copy_toolkit(self.root / "copy1")
        first = build(copy, self.root / "a.pyz")
        self.assertEqual(first.returncode, 0, first.stderr)
        for i, p in enumerate(sorted(copy.glob("*.py"))):
            os.utime(p, (1_700_000_000 + i, 1_800_000_000 + i))
            p.chmod(0o600 if i % 2 else 0o755)
        second = build(copy, self.root / "b.pyz")
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertEqual((self.root / "a.pyz").read_bytes(), (self.root / "b.pyz").read_bytes())
        self.assertEqual((self.root / "a.pyz").read_bytes(), self.pyz.read_bytes())

    def test_a_changed_source_changes_the_version(self):
        copy = copy_toolkit(self.root / "copy2")
        with open(copy / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n# changed\n")
        done = build(copy, self.root / "c.pyz")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertNotEqual(json.loads(done.stdout)["toolkit_version"], self.line["toolkit_version"])

    def refused(self, plant, name):
        copy = copy_toolkit(self.root / name)
        with open(copy / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n" + plant + "\n")
        out = self.root / f"{name}.pyz"
        done = build(copy, out)
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertEqual(done.stdout, "")
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
        self.assertEqual(done.stderr.count("\n"), 1)
        self.assertFalse(out.exists())

    def test_a_dynamic_import_refuses_the_build(self):
        self.refused("import importlib\nX = importlib.import_module('verdict')", "dyn1")
        self.refused("X = __import__('verdict')", "dyn2")

    def test_every_spelling_of_a_dynamic_import_refuses_the_build(self):  # review 13 #04
        plants = {"alias": "from importlib import import_module as load\nX = load('verdict')",
                  "util": "import importlib.util\nX = importlib.util.find_spec('verdict')",
                  "getattr": "import importlib\nX = getattr(importlib, 'import' + '_module')('verdict')",
                  "exec": "exec('import verdict')", "eval": "X = eval('1')", "runpy": "import runpy",
                  "pkgutil": "import pkgutil", "builtins": "import builtins\nX = builtins.__import__"}
        for label, plant in plants.items():
            with self.subTest(label=label):
                self.refused(plant, f"dyn-{label}")

    def test_the_module_list_follows_a_new_import(self):  # QA breakage B05: never a hand-kept list
        copy = copy_toolkit(self.root / "copy-new-import")
        (copy / "brand_new_module.py").write_text("VALUE = 1\n", encoding="utf-8")
        with open(copy / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\nimport brand_new_module  # noqa\n")
        out = self.root / "new-import.pyz"
        done = build(copy, out)
        self.assertEqual(done.returncode, 0, done.stderr)
        infos, data = self.entries(out)
        self.assertEqual(data["brand_new_module.py"], b"VALUE = 1\n")
        self.assertEqual(len(infos), len(self.entries()[0]) + 1)

    def test_dynamic_names_imported_under_an_alias(self):  # review 13 round 2 #05
        plants = {"import-as": "from builtins import __import__ as _load", "exec-as": "from builtins import exec as _run",
                  "builtins": "import builtins", "compile": "X = compile('1', 'x', 'eval')"}
        for label, plant in plants.items():
            with self.subTest(label=label):
                self.refused(plant, f"alias-{label}")

    def refused_detail(self, plant, name):
        copy = copy_toolkit(self.root / name)
        with open(copy / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\n" + plant + "\n")
        done = build(copy, self.root / f"{name}.pyz")
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
        return done.stderr[len("BUILD_REFUSED: "):].rstrip("\n")

    def test_mutation_23_dynamic_name_rules(self):  # each rule on its own, with no other rule to catch it
        for label, plant in {"attribute": "import json\nX = json.import_module",
                             "alias-from-an-allowed-module": "from os import exec as _run"}.items():
            with self.subTest(label=label):
                self.refused(plant, f"m23-{label}")
        self.assertTrue(self.refused_detail("from . import verdict", "m23-relative")
                        .startswith("verdict.py: a relative import at line "))

    def test_mutation_23_a_long_refusal_is_cut_at_300(self):
        self.assertEqual(len(self.refused_detail("import " + "a" * 400, "m23-long")), 300)

    def test_mutation_23_an_import_cycle_builds(self):  # the walk visits each module once
        copy = copy_toolkit(self.root / "m23-cycle")
        (copy / "cyc_a.py").write_text("import cyc_b  # noqa\n", encoding="utf-8")
        (copy / "cyc_b.py").write_text("import cyc_a  # noqa\n", encoding="utf-8")
        with open(copy / "verdict.py", "a", encoding="utf-8") as f:
            f.write("\nimport cyc_a  # noqa\n")
        done = subprocess.run([sys.executable, "-I", "-B", str(copy / "build_pyz.py"), str(self.root / "cyc.pyz")],
                              capture_output=True, text=True, timeout=60)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("cyc_b.py", self.entries(self.root / "cyc.pyz")[1])

    def test_mutation_23_output_in_a_missing_folder(self):
        done = build(TOOLKIT, self.root / "no-such-folder" / "x.pyz")
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
        self.assertEqual(done.stderr.count("\n"), 1)

    def test_mutation_23_usage(self):
        for args in ([], ["a.pyz", "b.pyz"]):
            with self.subTest(args=args):
                done = subprocess.run([sys.executable, "-I", "-B", str(TOOLKIT / "build_pyz.py"), *args],
                                      capture_output=True, text=True, timeout=TIMEOUT, cwd=self.root)
                self.assertEqual((done.returncode, done.stdout, done.stderr),
                                 (2, "", "python3 -I build_pyz.py <out.pyz>\n"))

    def test_mutation_23_main_returns_zero_and_the_file_mode(self):
        import contextlib
        import io
        sys.path.insert(0, str(TOOLKIT))
        try:
            import build_pyz
        finally:
            sys.path.remove(str(TOOLKIT))
        out = self.root / "inproc.pyz"
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(build_pyz.main([str(out)]), 0)
        self.assertEqual(out.stat().st_mode & 0o777, 0o644)
        self.assertEqual(self.pyz.stat().st_mode & 0o777, 0o644)
        infos, _ = self.entries()
        self.assertEqual({i.create_system for i in infos}, {3})  # Unix, so the 0644 in external_attr is read as mode

    def test_an_output_path_that_cannot_be_written(self):  # review 13: a folder as the output is a refusal
        folder = self.root / "out-folder"
        folder.mkdir()
        done = build(TOOLKIT, folder)
        self.assertEqual(done.returncode, 3, done.stdout + done.stderr)
        self.assertTrue(done.stderr.startswith("BUILD_REFUSED: "), done.stderr)
        self.assertEqual(done.stderr.count("\n"), 1)
        self.assertEqual(list(folder.iterdir()), [])
        self.assertEqual([p.name for p in self.root.iterdir() if p.name.startswith(".argus-claims.")], [])

    def test_an_unknown_module_refuses_the_build(self):
        self.refused("import yaml_not_here", "unknown1")
        self.refused("from not_a_module import thing", "unknown2")

    def test_the_zip_is_closed(self):
        alone = self.root / "alone"
        alone.mkdir()
        pyz = alone / "argus-claims.pyz"
        shutil.copy(self.pyz, pyz)
        empty = self.root / "empty"
        empty.mkdir()
        for command in COMMANDS:  # and for the new commands
            with self.subTest(command=command):
                done = subprocess.run([sys.executable, "-I", str(pyz), *command, "--help"], capture_output=True,
                                      text=True, cwd=empty, timeout=TIMEOUT)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertIn("usage", done.stdout.lower())
        code = ("import sys; sys.path.insert(0, %r)\n"
                "for name in %r:\n"
                "    m = __import__(name)\n"
                "    assert m.__file__.startswith(%r), (name, m.__file__)\n"
                "print('ok')") % (str(pyz), sorted(SPEC_MODULES | {"cli"}), str(pyz))
        done = subprocess.run([sys.executable, "-I", "-c", code], capture_output=True, text=True, cwd=empty,
                              timeout=TIMEOUT)
        self.assertEqual(done.stdout, "ok\n", done.stderr)

    def test_a_planted_json_module_is_never_imported(self):  # -I keeps the current and run folders out
        work = self.root / "planted"
        run = work / "run"
        run.mkdir(parents=True)
        marker = self.root / "imported.marker"
        plant = "open(%r, 'w').write('x')\nfrom json_real_never import *\n" % str(marker)
        (work / "json.py").write_text(plant, encoding="utf-8")
        (run / "json.py").write_text(plant, encoding="utf-8")
        sources = work / "s.json"
        sources.write_text('[{"url": "https://acme.example/"}]', encoding="utf-8")
        for args in (("version",), ("init", run / "inner", "--publisher", "Acme", "--domain", "acme.example",
                                    "--sources", sources, "--front-door", "session", "--no-exclusions"),
                     ("check", run / "inner")):
            with self.subTest(args=args[0]):
                subprocess.run([sys.executable, "-I", str(self.pyz), *map(str, args)], capture_output=True, text=True,
                               cwd=run, timeout=TIMEOUT)
                self.assertFalse(marker.exists())
        self.assertTrue((run / "inner" / "run.json").is_file())  # the commands did run


if __name__ == "__main__":
    unittest.main()
