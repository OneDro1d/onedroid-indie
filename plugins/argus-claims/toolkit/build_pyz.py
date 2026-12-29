# SPDX-License-Identifier: Apache-2.0
"""Build argus-claims.pyz, the one-file tool .

    python3 -I build_pyz.py <out.pyz>

The zip holds __main__.py (this folder's pyz_main.py), cli.py, every toolkit module cli.py reaches through plain
imports, the resources grade_request reads (prompts, the answer schema, and from the plugin files), and
VERSION: the sha256 over the other entries, sorted by name, of name, NUL, bytes, NUL. The module list comes
from the imports, never a hand-kept list. A dynamic import (__import__, importlib.import_module), a relative import, or
an import that is neither the standard library nor a file here refuses the build. The build is deterministic: entries
sorted, every date 1980-01-01, mode 0644, stored (not deflated, so zlib's version can't change the bytes), no comment,
no shebang. It prints one JSON line: pyz, sha256, toolkit_version, files (every entry, VERSION included). A refusal is
one stderr line `BUILD_REFUSED: <detail>`, exit 3, and no output file. Stdlib only.
"""
import ast
import hashlib
import io
import json
import os
import pathlib
import sys
import tempfile
import zipfile

HERE = pathlib.Path(os.path.dirname(os.path.abspath(__file__)))
DATE = (1980, 1, 1, 0, 0, 0)
MODE = 0o100644 << 16
RESOURCES = ("prompts/preamble.md", "prompts/prove.md", "prompts/disprove.md", "schemas/answer.schema.json",
             # the plugin files, so VERSION names the agents, the run command and the hooks a session run
             # used; marketplace.json doesn't run, so it isn't one
             ".claude-plugin/plugin.json", "hooks/hooks.json", "skills/run/SKILL.md", "agents/lister.md",
             "agents/ranker.md", "agents/splitter.md", "agents/prover.md", "agents/disprover.md", "agents/holdout.md", "agents/breaker.md",
             "agents/reviser.md")
DYNAMIC_NAMES = ("__import__", "import_module", "exec", "eval")  # as a name, an attribute or an imported name
BARE_NAMES = ("compile",)  # as a bare name only: re.compile is an attribute
DYNAMIC_MODULES = ("importlib", "runpy", "pkgutil", "imp", "builtins")  # importing one is refused, whatever for


class Refused(Exception):
    pass


def _imported(node):
    if isinstance(node, ast.Import):
        return [a.name for a in node.names]
    if isinstance(node, ast.ImportFrom):
        if node.level:
            raise Refused(f"a relative import at line {node.lineno}")
        return [node.module]
    return []


def _dynamic(node, imported):
    """True for the usual spellings of code the import walk can't see (review 13 #04, round 2 #05). A list like this
    can't be complete; it catches the common ones, and a reviewer reads every new import."""
    if isinstance(node, ast.Name):
        return node.id in DYNAMIC_NAMES + BARE_NAMES
    if isinstance(node, ast.Attribute):
        return node.attr in DYNAMIC_NAMES
    if isinstance(node, ast.ImportFrom) and any(alias.name in DYNAMIC_NAMES for alias in node.names):
        return True
    return any(name.split(".")[0] in DYNAMIC_MODULES for name in imported)


def modules(root=HERE, start="cli"):
    """The toolkit modules `start` reaches through plain imports, `start` included."""
    seen, todo = set(), [start]
    while todo:
        name = todo.pop()
        if name in seen:
            continue
        seen.add(name)
        tree = ast.parse((root / f"{name}.py").read_bytes(), filename=f"{name}.py")
        for node in ast.walk(tree):
            try:
                imported = _imported(node)
            except Refused as e:
                raise Refused(f"{name}.py: {e}") from None
            if _dynamic(node, imported):
                raise Refused(f"{name}.py: a dynamic import at line {node.lineno}")
            for full in imported:
                top = full.split(".")[0]
                try:
                    local = (root / f"{top}.py").is_file()
                except OSError:  # a name the file system can't hold (too long): not a toolkit file (mutation 23)
                    local = False
                if local:
                    todo.append(top)
                elif top not in sys.stdlib_module_names:
                    raise Refused(f"{name}.py imports {full!r}, neither the standard library nor a toolkit file")
    return seen


def entries(root=HERE):
    """{zip name: bytes}, VERSION included."""
    files = {f"{m}.py": (root / f"{m}.py").read_bytes() for m in modules(root)}
    files["__main__.py"] = (root / "pyz_main.py").read_bytes()
    for rel in RESOURCES:  # 3c-12, : what grade_request reads through its loader, at the same paths
        try:
            files[rel] = (root.parent / rel).read_bytes()
        except OSError:
            raise Refused(f"{rel} is missing beside the toolkit") from None
    h = hashlib.sha256()
    for name in sorted(files):
        h.update(name.encode() + b"\0" + files[name] + b"\0")
    files["VERSION"] = h.hexdigest().encode("ascii")
    return files


def pack(files):
    """The zip's bytes for `files` (what entries gives). The launcher compares a zip it finds with them."""
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_STORED) as z:
        for name in sorted(files):
            info = zipfile.ZipInfo(name, DATE)
            info.compress_type = zipfile.ZIP_STORED
            info.external_attr = MODE
            info.create_system = 3
            z.writestr(info, files[name])
    return buf.getvalue()


def build(out, root=HERE):
    out = pathlib.Path(out)
    files = entries(root)
    tmp = None
    try:
        fd, tmp = tempfile.mkstemp(dir=out.parent, prefix=".argus-claims.", suffix=".tmp")
        with os.fdopen(fd, "wb") as f:
            f.write(pack(files))
        os.chmod(tmp, 0o644)
        os.replace(tmp, out)
    except OSError as e:
        raise Refused(f"can't write {out}: {e}") from None
    finally:
        if tmp is not None and os.path.exists(tmp):
            os.unlink(tmp)
    data = out.read_bytes()
    return {"pyz": str(out.resolve()), "sha256": hashlib.sha256(data).hexdigest(),
            "toolkit_version": files["VERSION"].decode("ascii"), "files": len(files)}


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    if len(argv) != 1:
        sys.stderr.write(__doc__.split("\n\n")[1].strip() + "\n")
        return 2
    try:
        print(json.dumps(build(argv[0])))
    except Refused as e:
        sys.stderr.write(f"BUILD_REFUSED: {' '.join(str(e).split())[:300]}\n")
        return 3
    return 0


if __name__ == "__main__":
    sys.exit(main())
