# SPDX-License-Identifier: Apache-2.0
"""What keeps a run started by `onedroid audit` inside its own folder, in one place.

`onedroid audit` starts Claude Code with two environment variables; the toolkit it launches reads them here:

  ARGUS_CLAIMS_RUNS_ROOT  the runs folder. A run folder must be a direct child of its real path, and not a symlink.
  ARGUS_CLAIMS_SOURCES    the sources file onedroid wrote. A {"file": ...} source must be one of its file entries.

With neither set (the toolkit run by hand, in CI, by the service) nothing here refuses anything. Also here: the writers
every fixed-name output of a run goes through, so a symlink planted at gates.json, report.md and the rest is replaced
and never written through. Stdlib only."""
import json
import os
import tempfile
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402

_replace = os.replace  # bound now: a test that patches os.replace to watch run.json's own rename isn't answered for these
RUNS_ROOT_ENV = "ARGUS_CLAIMS_RUNS_ROOT"
SOURCES_ENV = "ARGUS_CLAIMS_SOURCES"


class Refusal(Exception):
    """`<CODE>: <detail>`, exit 3, nothing changed . session.Refusal is this class."""

    def __init__(self, code, detail):
        super().__init__(code, detail)
        self.code, self.detail = code, detail


# the run folder ----------------------------------------------------------------------------------------------------

def check_run_root(run_arg):
    """Refuses a run folder that isn't a direct child of the runs folder (by real path), or that is itself a symlink,
    when ARGUS_CLAIMS_RUNS_ROOT is set. Every command that takes a run goes through session.preflight, and init through
    cli._target, and both call this."""
    root = os.environ.get(RUNS_ROOT_ENV)
    if not root:
        return
    text = os.fspath(run_arg)
    try:
        real_root = os.path.realpath(root)
        real = os.path.realpath(text)
        link = os.path.islink(text.rstrip("/") or "/")
    except (OSError, ValueError):
        real_root, real, link = None, None, False
    why = None
    if real is None or os.path.dirname(real) != real_root or real == real_root:
        why = f"{text}: not a folder directly inside {root}"
    elif link:
        why = f"{text}: a symbolic link, not a run folder inside {root}"
    if why:
        raise Refusal("RUN_OUTSIDE_ROOT", why)


# the sources ------------------------------------------------------------------------------------------------------

def check_init_sources(path):
    """Refuses init's --sources unless it is, by real path, the sources file ARGUS_CLAIMS_SOURCES names, when that is set.
    Otherwise the session could have init read any JSON file it can read into the run's request-sources.json."""
    listed = os.environ.get(SOURCES_ENV)
    if not listed:
        return
    try:
        same = os.path.realpath(os.fspath(path)) == os.path.realpath(listed)
    except (OSError, ValueError, TypeError):
        same = False
    if not same:
        raise Refusal("SOURCES_NOT_GOS_FILE", f"{path}: init reads only the sources file {listed}")


def check_source_file(path):
    """Refuses a file source that isn't a file entry of the sources file ARGUS_CLAIMS_SOURCES names (real paths
    compared), when it is set. An unreadable or malformed sources file allows no file at all."""
    listed = os.environ.get(SOURCES_ENV)
    if not listed:
        return
    allowed = set()
    try:
        with open(listed, "rb") as f:
            entries = JL.loads(f.read().decode("utf-8"))
        for entry in entries:
            if isinstance(entry, dict) and isinstance(entry.get("file"), str) and "url" not in entry:
                allowed.add(os.path.realpath(entry["file"]))
    except (OSError, ValueError, RecursionError, TypeError):
        allowed = set()
    if not isinstance(path, str) or os.path.realpath(path) not in allowed:
        raise Refusal("SOURCE_FILE_NOT_LISTED", f"{path}: not a file source in {listed}")


# writing a run's outputs --------------------------------------------------------------------------------------------

def write_bytes(path, data):
    """`data` whole to a temporary file beside `path`, then os.replace: a symlink at `path` is replaced, never written
    through, and a reader never sees half a file. The mode is what a plain write would give (the umask's)."""
    path = os.fspath(path)
    folder, name = os.path.split(path)
    fd, tmp = tempfile.mkstemp(dir=folder or ".", prefix="." + name + ".", suffix=".tmp")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
        mask = os.umask(0)
        os.umask(mask)
        os.chmod(tmp, 0o666 & ~mask)
        _replace(tmp, path)
    except BaseException:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def write_text(path, text, encoding="utf-8"):
    write_bytes(path, text.encode(encoding))


def append_bytes(path, data):
    """Appends to `path`, refusing OUTPUT_IS_SYMLINK when it is a link (an append can't be replaced atomically)."""
    path = os.fspath(path)
    flags = os.O_WRONLY | os.O_APPEND | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
    try:
        fd = os.open(path, flags, 0o666)
    except OSError:
        if os.path.islink(path):
            raise Refusal("OUTPUT_IS_SYMLINK", f"{path}: a symbolic link, so nothing is appended to it") from None
        raise
    try:
        _refuse_hard_link(fd, path)
    except Refusal:
        os.close(fd)
        raise
    with os.fdopen(fd, "ab") as f:
        f.write(data)


def _refuse_hard_link(fd, path):
    """O_NOFOLLOW stops only symlinks: a file with more than one link may be a pre-placed hard link to a file outside
    the run, and an append would write to it. A run's own outputs only ever have one."""
    if os.fstat(fd).st_nlink > 1:
        raise Refusal("OUTPUT_IS_LINKED", f"{path}: has other hard links, so nothing is appended to it")


def nofollow_opener(path, flags):
    """open()'s `opener` for a file that is appended to through the builtin open: a symlink at `path` is an OSError
    (ELOOP) and is never followed, and a file with other hard links is refused (OUTPUT_IS_LINKED, an OSError too)."""
    fd = os.open(path, flags | getattr(os, "O_NOFOLLOW", 0), 0o666)
    try:
        _refuse_hard_link(fd, path)
    except Refusal as e:
        os.close(fd)
        raise OSError(f"{e.code}: {e.detail}") from None
    return fd


def append_text(path, text, encoding="utf-8"):
    append_bytes(path, text.encode(encoding))
