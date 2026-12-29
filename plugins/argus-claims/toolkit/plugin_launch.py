# SPDX-License-Identifier: Apache-2.0
"""The plugin's launcher : every hook, the MCP server and every step of
the run command call the tool through it.

    python3 -I <plugin root>/toolkit/plugin_launch.py --data <absolute data folder> <command> [args...]

It checks the Python version first (pyz_main.floor_problem), before it imports any other toolkit module. It works out
the tool's VERSION and the zip's bytes from the plugin's own source on every call (build_pyz.entries and pack), and
uses <data>/argus-claims-<VERSION>.pyz only when that file is those bytes and no other account but root can write to it;
otherwise it builds the zip into a temporary file of its own with build_pyz.build, compares that file's bytes too, and
only then renames it onto that name (review 16 p04). What a zip says about itself is not enough: a file with the right
VERSION entry could hold any program. A zip of another version, under another name, is never removed or replaced, so a
session still running an older plugin keeps reading its own. Then it replaces itself with
`python3 -I <zip> <command> [args...]`, so stdin, stdout, stderr and the exit code are the zip's.

It writes nothing to stdout and never exits 2 itself: it stands in front of `grade accept --from-hook` and of the MCP
server's stdout. Each of its own failures is one stderr line `<CODE>: <detail>`, exit 3: USAGE, PYTHON_TOO_OLD,
DATA_UNWRITABLE, BUILD_REFUSED or LAUNCH_FAILED. It parses with the Python 3.7 grammar and holds no f-strings, as
pyz_main.py does, so an old Python prints PYTHON_TOO_OLD rather than a SyntaxError. Stdlib only.
"""
import sys

# spec: read as: the launcher writes no bytecode beside its source, so nothing lands in ${CLAUDE_PLUGIN_ROOT}
# (: "don't write state there"), nor in the working tree under --plugin-dir; -I ignores PYTHONDONTWRITEBYTECODE
sys.dont_write_bytecode = True

import os  # noqa: E402

USAGE = "USAGE: plugin_launch.py --data <absolute folder> <command> ..."
LINE_MAX = 300
PREFIX, SUFFIX = "argus-claims-", ".pyz"


class Failure(Exception):
    """One of the launcher's own failures: `<CODE>: <detail>`, exit 3."""

    def __init__(self, code, detail):
        Exception.__init__(self, code, detail)
        self.code, self.detail = code, detail


def _line(code, detail):
    """ (restated, review 16 p05): the whole line, at most 300 characters as it is written. Every run of
    whitespace becomes one space; the line is encoded with stderr's encoding and backslashreplace and decoded back, so
    a non-UTF-8 path byte's surrogate escape counts as the six characters stderr writes for it; then it is cut."""
    text = code + ": " + " ".join(str(detail).split())
    encoding = getattr(sys.stderr, "encoding", None) or "utf-8"
    try:
        text = text.encode(encoding, "backslashreplace").decode(encoding)
    except LookupError:
        text = text.encode("utf-8", "backslashreplace").decode("utf-8")
    sys.stderr.write(text[:LINE_MAX] + "\n")


def _version_entry(path):
    """The VERSION entry of the zip at `path` as text, or None: no file, not a zip, no such entry (QA 8). It is only
    for the message of a refused build; _is_the_zip decides."""
    import zipfile
    try:
        with zipfile.ZipFile(path) as z:
            return z.read("VERSION").decode("ascii").strip()
    except Exception:  # noqa: BLE001 - whatever it is, it has no version to name
        return None


def _holds(path, packed):
    """Whether `path` is a plain file (no link) that holds exactly `packed`. What it can't read doesn't."""
    import stat
    try:
        info = os.lstat(path)
        if not stat.S_ISREG(info.st_mode) or info.st_size != len(packed):
            return False
        with open(path, "rb") as f:
            return f.read() == packed
    except OSError:
        return False


def _is_the_zip(path, packed):
    """Whether the file at the zip's name can be used: it holds `packed`, and only this account (or root) can write to
    it. Else it is rebuilt on that path. Windows has neither that owner nor those bits. A folder that others can write
    to stays a risk: they can swap the file after this check."""
    if not _holds(path, packed):
        return False
    if os.name != "posix":
        return True
    info = os.lstat(path)
    return not info.st_mode & 0o022 and info.st_uid in (0, os.geteuid())


def _make_folder(data):
    """Makes the data folder and its missing parents (QA 6); returns the folders it made, deepest first."""
    made, probe = [], data
    while not os.path.lexists(probe):
        made.append(probe)
        parent = os.path.dirname(probe)
        if parent == probe:
            break
        probe = parent
    try:
        os.makedirs(data, exist_ok=True)
    except OSError as e:
        _unmake(made)
        raise Failure("DATA_UNWRITABLE", "can't make the data folder %s: %s" % (data, e))
    return made


def _unmake(made):
    """Removes the folders the launcher made, deepest first, while they are empty: a failure leaves nothing behind."""
    for folder in made:
        if not os.path.lexists(folder):  # never made: makedirs stopped above it (ENOENT, or ENAMETOOLONG)
            continue
        try:
            os.rmdir(folder)
        except OSError:
            break


def _discard(path):
    """Removes this launcher's own temporary file, if it is there."""
    if path is not None:
        try:
            os.unlink(path)
        except OSError:
            pass


def ensure(toolkit, data):
    """ (restated, review 16 p04): the path of the zip for the source's VERSION in `data`. When it isn't there,
    or is not byte for byte what the source gives, the zip is built into a temporary file of this launcher's own,
    through build_pyz.build alone ( R2-2); that file is compared too; and only then is it renamed onto the zip's name,
    unless another launcher put the right zip there first. So the name never holds another zip after this, and a
    mismatch or a refusal removes only this launcher's temporary file."""
    import pathlib
    import tempfile
    import build_pyz
    root = pathlib.Path(toolkit)
    try:
        files = build_pyz.entries(root)
        expected, packed = files["VERSION"].decode("ascii"), build_pyz.pack(files)
    except build_pyz.Refused as e:  # QA 21: a refusal while working out the version, too
        raise Failure("BUILD_REFUSED", str(e))
    except (OSError, SyntaxError, ValueError) as e:
        # spec: read as: a source the build can't read or parse is the build refusing, one line, no traceback
        raise Failure("BUILD_REFUSED", "%s: %s" % (type(e).__name__, e))
    path = os.path.join(data, PREFIX + expected + SUFFIX)
    if _is_the_zip(path, packed):
        return path
    made = _make_folder(data)  # step 1
    tmp = None
    try:
        fd, tmp = tempfile.mkstemp(dir=data, prefix=".argus-claims-build.", suffix=".tmp")  # step 2: one per launcher
        os.close(fd)
        build_pyz.build(tmp, root)  # it writes its own temporary file and renames it onto `tmp`
    except build_pyz.Refused as e:  # an existing folder it can't write into refuses here (QA 6)
        _discard(tmp)
        _unmake(made)
        raise Failure("BUILD_REFUSED", str(e))
    except (OSError, SyntaxError, ValueError) as e:
        _discard(tmp)
        _unmake(made)
        raise Failure("BUILD_REFUSED", "%s: %s" % (type(e).__name__, e))
    if not _holds(tmp, packed):  # step 3: the file itself, not what the build said: the source moved meanwhile. Its
        # mode isn't asked: some file systems show every file as writable by all, and the zip must still start there
        built = _version_entry(tmp)
        _discard(tmp)
        _unmake(made)
        raise Failure("BUILD_REFUSED", "the build gave version %s, not the zip of the source's %s" % (built, expected))
    if _is_the_zip(path, packed):  # step 4: another launcher finished first; its zip is used
        _discard(tmp)
        return path
    try:
        os.replace(tmp, path)  # step 5: the only write to the zip's name, after the check
    except OSError as e:  # a folder at the zip's name, for one
        _discard(tmp)
        _unmake(made)
        raise Failure("BUILD_REFUSED", "can't put the zip at %s: %s" % (path, e))
    return path


def main(argv=None, version_info=None):
    argv = sys.argv if argv is None else list(argv)
    here = os.path.dirname(os.path.abspath(__file__))
    if here not in sys.path:  # -I leaves the script's folder off sys.path
        sys.path.insert(0, here)
    import pyz_main  # before any other toolkit module
    problem = pyz_main.floor_problem(sys.version_info if version_info is None else version_info)
    if problem is not None:
        sys.stderr.write(problem + "\n")
        return 3
    # spec: read as: "first" is before everything else, the usage check included
    if len(argv) < 4 or argv[1] != "--data" or not os.path.isabs(argv[2]):
        sys.stderr.write(USAGE + "\n")
        return 3
    data = argv[2].rstrip("/") or "/"
    try:
        zip_path = ensure(here, data)
    except Failure as f:
        _line(f.code, f.detail)
        return 3
    try:  # the zip's stdin, stdout, stderr and exit code from here on
        os.execv(sys.executable, [sys.executable, "-I", zip_path] + list(argv[3:]))
    except (OSError, ValueError) as e:
        _line("LAUNCH_FAILED", "%s -I %s: %s" % (sys.executable, zip_path, e))
        return 3
    return 3  # not reached: execv returns only by raising


if __name__ == "__main__":
    sys.exit(main())
