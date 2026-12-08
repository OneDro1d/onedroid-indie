# SPDX-License-Identifier: Apache-2.0
"""The grader's three read-only tools, running ("slice 2b, the tools running").

    Tools(run_dir, fetcher=None).run(name, tool_input) -> str the tool_result text, at most 8 KB

What a tool shows is what G3 checks: files are read through gates.Snapshot and rendered as the corpus renders them, so
a reference copied from a result passes G3. Nothing the model sends makes it raise: a wrong input is one line naming the
rule, never echoing the input, and any other failure is "<tool>: the tool failed". Safe across threads and processes
(file locks in <run>/.locks/). Stdlib only.
"""
import collections
import contextlib
import datetime
import fnmatch
import hashlib
import json
import logging
import os
import pathlib
import stat
import subprocess
import sys
import threading
import time
import unicodedata
import urllib.parse

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import corpus as C  # noqa: E402
import fetch as F  # noqa: E402
import gates as G  # noqa: E402

try:  # the stdlib's own regex parser: re._parser from 3.11, sre_parse before
    import re._parser as _parser  # noqa: E402
except ImportError:  # pragma: no cover
    import sre_parse as _parser  # noqa: E402
import re  # noqa: E402

try:
    import fcntl  # noqa: E402
except ImportError:  # pragma: no cover (Windows: threading locks, one process per run)
    fcntl = None

LIMIT, MAX_LINES, MAX_HITS, HIT_CHARS, HIT_BEFORE = 8 * 1024, 400, 50, 300, 100
GREP_SECONDS, GREP_SOFT = 10, 6  # the parent kills the child at GREP_SECONDS; the child stops itself at GREP_SOFT,
# early enough that one more 4 MB file (G3's reading: about 0.6-0.85 s per MB) still ends before the kill
LOG = logging.getLogger("argus_claims.grade_tools")
READ_MAX, RENDER_PREFIX, CACHED = 4 * 1024 * 1024, 256 * 1024, 32
NO_TOOL = "no such tool (the tools are repo_grep, repo_read, http_get, http_grep)"
NO_SESSION_TOOL = ("no such tool (the tools are repo_grep, repo_read, http_get, http_grep, source_grep, "
                   "source_read)")
NOT_PLAIN = "repo_read: not a plain path under repo/"
NOT_LISTED = "source_read: not a file sources.sha256 lists"
NOT_ALLOWED = "http_get: only https URLs on this run's hosts"
SHAPES = {  # name: ({field: type}, required fields, the rule a wrong input is told)
    "repo_read": ({"path": str, "from": int, "to": int}, {"path", "from", "to"},
                  "the input must be {path: text, from: whole number, to: whole number}"),
    "repo_grep": ({"pattern": str, "path_glob": str}, {"pattern"},
                  "the input must be {pattern: text, path_glob?: text}"),
    "http_get": ({"url": str}, {"url"}, "the input must be {url: text}"),
    "http_grep": ({"url": str, "pattern": str}, {"url", "pattern"}, "the input must be {url: text, pattern: text}"),
}
SOURCE_SHAPES = {  # the session door's two source tools : a session grader searches the corpus
    "source_read": ({"path": str, "from": int, "to": int}, {"path", "from", "to"},
                    "the input must be {path: text, from: whole number, to: whole number}"),
    "source_grep": ({"pattern": str, "path_glob": str}, {"pattern"},
                    "the input must be {pattern: text, path_glob?: text}"),
}


def _tool(name, description, properties, required):
    return {"name": name, "description": description, "strict": True,
            "input_schema": {"type": "object", "properties": properties, "required": required,
                             "additionalProperties": False}}


SOURCE_TOOLS = [  # in grade_request.TOOLS' form; served only by `tools serve`
    _tool("source_grep",
          "Search the publisher's pages saved for this run (sources/, the files sources.sha256 lists) for a regular "
          "expression (no backreferences or lookaround). Returns at most 50 matching lines, each as "
          "sources/<file>#L<n>: <text>, read as the corpus reads them. path_glob, when given, limits the search to "
          "files whose name under sources/ matches it, for example *.md.",
          {"pattern": {"type": "string", "description": "The regular expression."},
           "path_glob": {"type": "string", "description": "Only files whose name under sources/ matches this glob."}},
          ["pattern"]),
    _tool("source_read",
          "Read lines from..to of one saved page; path is the file's name under sources/, for example llms.txt. "
          "Returns at most 400 lines, each as L<n>| <text>, numbered as in the file, under the heading "
          "sources/<file>; cite them as sources/<file>#L<n> or sources/<file>#L<n>-L<m>.",
          {"path": {"type": "string", "description": "The file's name under sources/."},
           "from": {"type": "integer", "description": "The first line to read, counting from 1."},
           "to": {"type": "integer", "description": "The last line to read; at most 400 lines from the first."}},
          ["path", "from", "to"]),
]
FORBIDDEN = {"GROUPREF", "GROUPREF_EXISTS", "ASSERT", "ASSERT_NOT", "ATOMIC_GROUP", "POSSESSIVE_REPEAT"}
UNSEEN = {"Cc", "Cf", "Zl", "Zp", "Zs"}  # a URL holding one can't be cited (VR-04, G3's \S+)
CHILD = ("import json, sys\n"
         "args = json.loads(sys.stdin.read())\n"
         "sys.path.insert(0, args['toolkit'])\n"
         "import grade_tools\n"
         "print(json.dumps(grade_tools._grep(args['run'], args['rules'], args['pattern'], args['glob'],\n"
         "                                   args['read_max'], args['soft'])))\n")
SOURCE_CHILD = CHILD.replace("grade_tools._grep(", "grade_tools._grep_sources(")
PAGE_CHILD = CHILD.replace("grade_tools._grep(", "grade_tools._grep_page(")  # its `glob` is the page's URL
_LOCKS, _GUARD = {}, threading.Lock()
_READINGS, _READINGS_GUARD = collections.OrderedDict(), threading.Lock()


def _lock(key):
    with _GUARD:
        return _LOCKS.setdefault(key, threading.Lock())


@contextlib.contextmanager
def _held(root, name):
    """An exclusive lock across threads and processes: a flock belongs to the open file, so separate opens exclude
    each other in one process too (review 10 #1)."""
    folder = root / ".locks"
    if fcntl is None:  # pragma: no cover
        with _lock(str(folder / name)):
            yield
        return
    folder.mkdir(exist_ok=True)
    with open(folder / f"{name}.lock", "a+b") as fh:
        fcntl.flock(fh, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(fh, fcntl.LOCK_UN)


def _size(text):
    return len(text.encode("utf-8", errors="replace"))


def _cut(text, budget):
    """The longest prefix of text within budget bytes of UTF-8."""
    return text.encode("utf-8")[:max(budget, 0)].decode("utf-8", errors="ignore")


def _mb(n):
    return f"{n / (1024 * 1024):.1f} MB"


def _now():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _write(root, path, data):
    """Whole-file write through a temp file in <run>/.tmp/ and os.replace, so a reader never sees half a file and a
    process killed between the two leaves nothing in http-bodies/, where G3's assertion A2 reads every name as a sha256
    (review 10 #07)."""
    folder = root / ".tmp"
    folder.mkdir(exist_ok=True)
    tmp = folder / f"{path.name}.{os.getpid()}.{threading.get_ident()}"
    tmp.write_bytes(data)
    os.replace(tmp, path)


def _prefix(data):
    """The body's first RENDER_PREFIX bytes, never ending inside a tag (review 10 #09) or a word (#08): a window that
    ends inside a tag stops before it; otherwise it stops at the last whitespace after the last tag, or after that
    tag when no whitespace follows it."""
    if len(data) <= RENDER_PREFIX:
        return data
    window = data[:RENDER_PREFIX]
    lt, gt = window.rfind(b"<"), window.rfind(b">")
    if lt > gt:
        return window[:lt]
    space = max(window.rfind(b" "), window.rfind(b"\n"), window.rfind(b"\t"))
    if space > gt:
        return window[:space]
    return window[:gt + 1] if gt >= 0 else window


def _forbidden(pattern):
    """Whether the parsed pattern holds a backreference, lookaround, atomic group or possessive repeat."""
    def walk(node):
        if isinstance(node, _parser.SubPattern):
            for op, av in node:
                if getattr(op, "name", str(op)) in FORBIDDEN or walk(av):
                    return True
        elif isinstance(node, (tuple, list)):
            return any(walk(item) for item in node)
        return False
    return walk(_parser.parse(pattern))


def _citable(rel):
    try:
        rel.encode("utf-8")
    except UnicodeError:
        return False
    return True


def _reading(snap, rel, path, rules):
    """(line count as G3 counts, {line: text}) of a repo file, kept per process by path, size and mtime (review 10 #2)."""
    st = path.stat()
    key = (str(path), st.st_size, st.st_mtime_ns, json.dumps(rules, sort_keys=True))
    with _READINGS_GUARD:
        if key in _READINGS:
            _READINGS.move_to_end(key)
            return _READINGS[key]
    src = snap._repo_source(rel, path)
    value = (len(src.lines) - (src.lines[-1] == ""), C._line_texts(src))  # a closing newline starts no line
    with _READINGS_GUARD:
        _READINGS[key] = value
        while len(_READINGS) > CACHED:
            _READINGS.popitem(last=False)
    return value


def _files(run):
    """[(path under repo/, file)] of every plain regular file under repo/ whose name can be cited, in path order."""
    snap, base = G.Snapshot(run), pathlib.Path(run) / "repo"
    out = []
    for dirpath, _dirs, names in os.walk(base):
        for name in names:
            rel = (pathlib.Path(dirpath) / name).relative_to(base).as_posix()
            if not _citable(rel):
                continue
            try:
                path = snap._path("repo", rel)
                if path is not None and path.is_file():
                    out.append((rel, path))
            except (OSError, ValueError):
                continue
    return sorted(out)


def _grep(run, rules, pattern, glob, read_max, soft):
    """In the child process: {hits: [(path, line, text)] (the first MAX_HITS), total, searched, files, oversize}."""
    started, rx, snap = time.monotonic(), re.compile(pattern), G.Snapshot(run, rules)
    files = [(rel, path) for rel, path in _files(run) if glob is None or fnmatch.fnmatchcase(rel, glob)]
    hits, total, oversize, searched = [], 0, 0, len(files)
    for i, (rel, path) in enumerate(files):
        if time.monotonic() - started >= soft:
            searched = i
            break
        try:
            if path.stat().st_size > read_max:
                oversize += 1
                continue
            with open(path, "rb") as fh:
                if b"\x00" in fh.read(8192):
                    continue
            _count, texts = _reading(snap, rel, path, rules)
        except (OSError, ValueError):
            continue
        for n, text in sorted(texts.items()):
            m = rx.search(text) if text else None
            if m:
                total += 1
                if len(hits) < MAX_HITS:
                    start = max(0, m.start() - HIT_BEFORE)
                    hits.append((rel, n, text[start:start + HIT_CHARS]))
    return {"hits": hits, "total": total, "searched": searched, "files": len(files), "oversize": oversize}


def _listed_sources(run):
    """[(name, file)] of the files sources.sha256 lists, in its order, each a plain name inside sources/, as
    corpus.build reads them . Nothing else under the run is ever a source tool's."""
    run = pathlib.Path(run)
    folder = C.L.real(run / "sources")
    out = []
    for _digest, name in C._listed(run):
        try:
            path = C.L.real(folder / name)
            if str(path) == f"{folder}/{name}" and path.is_file():
                out.append((name, path))
        except (OSError, ValueError):
            continue
    return out


def _source_reading(name, path, rules):
    """(line count as G3 counts, {line: text}) of a saved page, read as corpus.build reads it: corpus._text, a
    locate.Source with the run's exclusions, corpus._line_texts. Kept per process by path, size and mtime."""
    st = path.stat()
    key = ("sources", str(path), st.st_size, st.st_mtime_ns, json.dumps(rules, sort_keys=True))
    with _READINGS_GUARD:
        if key in _READINGS:
            _READINGS.move_to_end(key)
            return _READINGS[key]
    src = C.L.Source(name, C._text(path.read_bytes()), None, rules)
    value = (len(src.lines) - (src.lines[-1] == ""), C._line_texts(src))
    with _READINGS_GUARD:
        _READINGS[key] = value
        while len(_READINGS) > CACHED:
            _READINGS.popitem(last=False)
    return value


def _grep_sources(run, rules, pattern, glob, read_max, soft):
    """_grep over the listed sources: in the child process, the same output limits and the same answer's shape. Not the
    repo's file rules: every listed page the corpus holds is searched, whatever its size or bytes (review 15 #05), so
    `read_max` is unused and `oversize` stays 0."""
    started, rx = time.monotonic(), re.compile(pattern)
    files = [(name, path) for name, path in _listed_sources(run) if glob is None or fnmatch.fnmatchcase(name, glob)]
    hits, total, oversize, searched = [], 0, 0, len(files)
    for i, (name, path) in enumerate(files):
        if time.monotonic() - started >= soft:
            searched = i
            break
        try:
            _count, texts = _source_reading(name, path, rules)
        except (OSError, ValueError):
            continue
        for n, text in sorted(texts.items()):
            m = rx.search(text) if text else None
            if m:
                total += 1
                if len(hits) < MAX_HITS:
                    start = max(0, m.start() - HIT_BEFORE)
                    hits.append((name, n, text[start:start + HIT_CHARS]))
    return {"hits": hits, "total": total, "searched": searched, "files": len(files), "oversize": oversize}


def _page_texts(snap, url, digest, data):
    """{line: text} of a fetched page as http_get shows it: G3's HTML reading of the body's first RENDER_PREFIX bytes."""
    return C._line_texts(snap.response(url, digest, _prefix(data))[1])


def _grep_page(run, rules, pattern, url, read_max, soft):
    """_grep over one fetched page (the whole of the text http_get cuts at 8 KB), in the child process:
    {hits: [(line, text)] (the first MAX_HITS), total, searched, lines}; `read_max` is unused."""
    started, rx, snap = time.monotonic(), re.compile(pattern), G.Snapshot(run, rules)
    digest = snap.fetches()[url]["sha256"]
    texts = _page_texts(snap, url, digest, (pathlib.Path(run) / "http-bodies" / digest).read_bytes())
    hits, total, searched = [], 0, 0
    for n, text in sorted(texts.items()):
        if time.monotonic() - started >= soft:
            break
        searched += 1
        m = rx.search(text) if text else None
        if m:
            total += 1
            if len(hits) < MAX_HITS:
                start = max(0, m.start() - HIT_BEFORE)
                hits.append((n, text[start:start + HIT_CHARS]))
    return {"hits": hits, "total": total, "searched": searched, "lines": len(texts)}


def _shown_lines(tool, where, count, texts, first, last):
    """repo_read's form, for any file read line by line: the heading, L<n>| lines within 8 KB and 400 lines, and where
    to continue."""
    if first > count:
        return f"{tool}: the file has {count} lines"
    end = min(last, count, first + MAX_LINES - 1)
    reserve = _size(f"=== {where} (lines {first}-{end} of {count}) ===") + _size(f"\n… continue from L{count}")
    body, size, shown, note = [], reserve, first - 1, None
    for n in range(first, end + 1):
        text = texts.get(n)
        line = f"L{n}| {text}" if text else None
        if line is not None and size + 1 + _size(line) > LIMIT:
            if not body:  # one line alone doesn't fit: show its start (review 10 #4)
                note = f"… L{n} goes on past 8 KB: quote from what's shown"
                body.append(_cut(line, LIMIT - size - _size(note) - 2))
                shown = n
            break
        if line is not None:
            body.append(line)
            size += 1 + _size(line)
        shown = n
    out = [f"=== {where} (lines {first}-{shown} of {count}) ==="] + body + ([note] if note else [])
    if shown < min(last, count):
        out.append(f"… continue from L{shown + 1}")
    return "\n".join(out)


def _found_shown(tool, root, found):
    """repo_grep's form for the child's answer: <root>/<path>#L<n>: <text> lines within 8 KB, then what was left."""
    tail = []
    if found["oversize"]:
        n = found["oversize"]
        tail.append(f"({n} file{'' if n == 1 else 's'} over {_mb(READ_MAX)} not searched)")
    if found["searched"] < found["files"]:
        tail.append(f"(searched {found['searched']} of {found['files']} files in time: give path_glob to search "
                    "the rest)")
    if not found["hits"]:
        return "\n".join([f"{tool}: no match"] + tail)
    out, size = [], sum(_size(t) + 1 for t in tail) + _size(f"(+{found['total']} more)")
    for rel, n, text in found["hits"]:
        line = f"{root}/{rel}#L{n}: {text}"
        if size + _size(line) + 1 > LIMIT:
            break
        out.append(line)
        size += _size(line) + 1
    if found["total"] > len(out):
        out.append(f"(+{found['total'] - len(out)} more)")
    return "\n".join(out + tail)


class Tools:
    def __init__(self, run_dir, fetcher=None, sources=False):
        self.root = pathlib.Path(run_dir).resolve()
        self.rules = C._rules(self.root)
        try:  # a rule locate.py can't apply would fail every reading quietly (mutation rounds 19, 20): refuse it here.
            for rule in C.L.check_rules(self.rules):  # Each rule meets its own values as lines, in a file its own
                name = rule.get("files", "*")  # `files` pattern matches, so every path it can take runs once.
                probe = "\n".join(str(v) for v in rule.values()) + "\nprobe\nprobe\n"
                C.L.Source(name if isinstance(name, str) else "probe", probe, None, [rule])
        except (ValueError, AttributeError, TypeError, KeyError):
            raise C.Refused("BAD_EXCLUSIONS", "an exclusion rule locate.py refuses") from None
        C._listed(self.root)  # sources.sha256 as G3 reads it; a bad one made every read fail quietly (round 20)
        meta = JL.loads((self.root / "run.json").read_text(encoding="utf-8"))
        self.hosts = frozenset(h.lower() for h in meta.get("hosts", []) if isinstance(h, str))
        self.fetcher = fetcher if fetcher is not None else F.Fetcher(allowed_hosts=self.hosts)
        # the session door's grader also has source_grep and source_read ; the API door's holds the corpus
        self.shapes, self.no_tool = ({**SHAPES, **SOURCE_SHAPES}, NO_SESSION_TOOL) if sources else (SHAPES, NO_TOOL)

    def run(self, name, tool_input):
        if not isinstance(name, str) or name not in self.shapes:
            return self.no_tool
        types, required, rule = self.shapes[name]
        if (not isinstance(tool_input, dict) or not required <= set(tool_input) or not set(tool_input) <= set(types)
                or any(not isinstance(v, types[k]) or isinstance(v, bool) for k, v in tool_input.items())):
            return f"{name}: {rule}"
        try:
            return getattr(self, f"_{name}")(tool_input)
        except Exception:  # never the exception's text to the model: it can carry the run's path (review 10 #3)
            LOG.warning("%s failed", name, exc_info=True)  # the operator's trace
            return f"{name}: the tool failed"

    # repo_read ------------------------------------------------------------------------------------------------------

    def _repo_read(self, inp):
        if not (self.root / "repo").is_dir():
            return "repo_read: no repository for this run"
        snap, rel = G.Snapshot(self.root, self.rules), inp["path"]
        if not _citable(rel):
            return NOT_PLAIN
        try:
            path = snap._path("repo", rel)
            if path is None:
                return NOT_PLAIN
            # stat, not is_file: from Python 3.14 is_file() answers False for a name too long or a path too deep
            # instead of raising, which would read as "no such file"
            st = path.stat()
        except (FileNotFoundError, NotADirectoryError):
            return "repo_read: no such file"
        except (OSError, ValueError):  # NUL, a name too long, a path too deep (review 10 #3)
            return NOT_PLAIN
        if not stat.S_ISREG(st.st_mode):
            return "repo_read: no such file"
        size = st.st_size
        first, last = inp["from"], inp["to"]
        if first < 1:
            return "repo_read: from starts at 1"
        if last < first:
            return "repo_read: to is before from"
        if size > READ_MAX:
            return f"repo_read: the file is {_mb(size)}; the tools read files up to {_mb(READ_MAX)}"
        count, texts = _reading(snap, rel, path, self.rules)
        return _shown_lines("repo_read", f"repo/{rel}", count, texts, first, last)

    # repo_grep ------------------------------------------------------------------------------------------------------

    def _repo_grep(self, inp):
        if not (self.root / "repo").is_dir():
            return "repo_grep: no repository for this run"
        return self._grep_in("repo_grep", "repo", CHILD, inp)

    @staticmethod
    def _refused(tool, pattern):
        """The tool's one-line refusal of a pattern that doesn't compile or uses a FORBIDDEN construct, else None."""
        try:
            re.compile(pattern)
            forbidden = _forbidden(pattern)
        except (re.error, RecursionError, OverflowError, ValueError):
            return f"{tool}: the pattern doesn't compile"
        if forbidden:
            return f"{tool}: the pattern uses a backreference, lookaround, atomic group or possessive repeat"
        return None

    def _child(self, tool, child, pattern, glob, slow):
        """The search in a child process killed at GREP_SECONDS: (its answer, None), or (None, the tool's line)."""
        args = json.dumps({"toolkit": HERE, "run": str(self.root), "rules": self.rules, "pattern": pattern,
                           "glob": glob, "read_max": READ_MAX, "soft": GREP_SOFT})
        try:
            done = subprocess.run([sys.executable, "-I", "-B", "-c", child], input=args, capture_output=True,
                                  text=True, timeout=GREP_SECONDS)
        except subprocess.TimeoutExpired:
            return None, f"{tool}: the search took too long: {slow}"
        if done.returncode:
            return None, f"{tool}: the tool failed"
        return JL.loads(done.stdout), None

    def _grep_in(self, tool, root, child, inp):
        """The pattern checked here, the search in a child process killed at GREP_SECONDS, the answer in one form."""
        pattern, glob = inp["pattern"], inp.get("path_glob")
        refused = self._refused(tool, pattern)
        if refused:
            return refused
        found, line = self._child(tool, child, pattern, glob, "narrow the pattern or path_glob")
        return line if found is None else _found_shown(tool, root, found)

    # source_read, source_grep (the session door's) --------------------------------------------------------

    def _source_read(self, inp):
        # spec: read as: source_read's path is the file's name under sources/ (as repo_read's is under repo/),
        # and the source tools are Tools(sources=True)'s only, so the API door's three tools are unchanged
        name, first, last = inp["path"], inp["from"], inp["to"]
        path = dict(_listed_sources(self.root)).get(name)
        if path is None:  # only a file sources.sha256 lists, by its plain name: never a ledger, lease or pass file
            return NOT_LISTED
        if first < 1:
            return "source_read: from starts at 1"
        if last < first:
            return "source_read: to is before from"
        count, texts = _source_reading(name, path, self.rules)  # no 4 MB cap: the corpus holds it (review 15 #05)
        return _shown_lines("source_read", f"sources/{name}", count, texts, first, last)

    def _source_grep(self, inp):
        return self._grep_in("source_grep", "sources", SOURCE_CHILD, inp)

    # http_get -------------------------------------------------------------------------------------------------------

    def _allowed(self, url):
        if not url.startswith("https://") or any(unicodedata.category(ch) in UNSEEN for ch in url):
            return False  # a URL written so can't be cited (review 10 #5)
        try:
            parts = urllib.parse.urlsplit(url)
            port = parts.port
        except ValueError:
            return False
        return (bool(parts.hostname) and parts.username is None and parts.password is None and port in (None, 443)
                and parts.hostname in self.hosts)

    def _http_get(self, inp):
        url = inp["url"]
        if not self._allowed(url):
            return NOT_ALLOWED
        with _held(self.root, "url-" + hashlib.sha256(url.encode("utf-8")).hexdigest()):  # one fetch per URL per run
            entry = G.Snapshot(self.root, self.rules).fetches().get(url)
            if entry is None:
                entry = self._fetch(url)
        return self._show(url, entry)

    def _http_grep(self, inp):
        """http_get's page, searched whole: the same URL rule, the same one fetch per URL, the same reading."""
        url, pattern = inp["url"], inp["pattern"]
        if not self._allowed(url):
            return "http_grep: only https URLs on this run's hosts"
        refused = self._refused("http_grep", pattern)
        if refused:  # before any fetch
            return refused
        with _held(self.root, "url-" + hashlib.sha256(url.encode("utf-8")).hexdigest()):
            entry = G.Snapshot(self.root, self.rules).fetches().get(url)
            if entry is None:
                entry = self._fetch(url)
        status, digest = str(entry.get("status"))[:100], entry.get("sha256")
        body = self.root / "http-bodies" / str(digest)
        if not digest or not body.is_file():
            return f"status {status}"
        head = f"status {status}, sha256 {digest}, {body.stat().st_size} bytes"
        page = G.Snapshot(self.root, self.rules).pages().get(digest)
        if page:  # as http_get: the grader has its lines in the corpus already
            return f"{head}\nthis page is saved in the corpus as sources/{page}"
        found, line = self._child("http_grep", PAGE_CHILD, pattern, url, "narrow the pattern")
        if found is None:
            return line
        tail = []
        if found["searched"] < found["lines"]:
            tail.append(f"(searched {found['searched']} of {found['lines']} lines in time: narrow the pattern)")
        size_all = body.stat().st_size
        if size_all > RENDER_PREFIX:  # a "no match" must never read as "the page does not say it" (trilix, #121)
            tail.append(f"(searched only the first {RENDER_PREFIX // 1024} KB of {size_all} bytes, as http_get reads the "
                        f"page: a passage past it is not seen, so no match is not evidence the page lacks it)")
        if not found["hits"]:
            return "\n".join([head, "http_grep: no match"] + tail)
        out, size = [], _size(head) + 1 + sum(_size(t) + 1 for t in tail) + _size(f"(+{found['total']} more)") + 1
        for n, text in found["hits"]:
            hit = f"L{n}: {text}"
            if size + _size(hit) + 1 > LIMIT:
                break
            out.append(hit)
            size += _size(hit) + 1
        if found["total"] > len(out):
            out.append(f"(+{found['total'] - len(out)} more)")
        return "\n".join([head] + out + tail)

    def _fetch(self, url):
        got = self.fetcher.get(url)
        entry = {"url": url, "status": got["status"], "fetched_at": _now()}
        if got.get("body") is not None:
            data = got["body"]
            digest = hashlib.sha256(data).hexdigest()
            folder = self.root / "http-bodies"
            folder.mkdir(exist_ok=True)
            if not (folder / digest).is_file():
                _write(self.root, folder / digest, data)
            entry.update(sha256=digest, bytes=len(data))
        with _held(self.root, "tool-fetches"):
            path = self.root / "tool-fetches.json"
            entries = JL.loads(path.read_text(encoding="utf-8")) if path.exists() else []
            entries.append(entry)
            _write(self.root, path, (json.dumps(entries, indent=1) + "\n").encode("utf-8"))
        return entry

    def _show(self, url, entry):
        status, digest = str(entry.get("status"))[:100], entry.get("sha256")  # a status never outgrows 8 KB
        body = self.root / "http-bodies" / str(digest)
        if not digest or not body.is_file():
            return f"status {status}"
        data = body.read_bytes()
        head = f"status {status}, sha256 {digest}, {len(data)} bytes"
        snap = G.Snapshot(self.root, self.rules)
        page = snap.pages().get(digest)
        if page:  # the grader has its lines in the corpus already (review 10 #2)
            return f"{head}\nthis page is saved in the corpus as sources/{page}"
        lines = _page_texts(snap, url, digest, data)  # G3's HTML reading, line by line
        text = "\n".join(t for _, t in sorted(lines.items()) if t)
        mark = "(cut at 8 KB)"
        if _size(head) + 1 + _size(text) <= LIMIT:
            return f"{head}\n{text}"
        shown = _cut(text, LIMIT - _size(head) - _size(mark) - 2)
        if text[len(shown):len(shown) + 1] != "\n":  # the cut is inside a line: back to its start (blind QA holdout);
            whole = shown.rfind("\n")  # a cut that lands at a line's end keeps that line (mutation round 20)
            shown = shown[:whole] if whole > 0 else shown  # one line longer than 8 KB is shown cut
        return f"{head}\n{shown}\n{mark}"
