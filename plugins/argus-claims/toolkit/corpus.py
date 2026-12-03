# SPDX-License-Identifier: Apache-2.0
"""The grader's corpus ("the grader's inputs"): every snapshot sources.sha256 lists, as numbered lines
in locate.py's normalisation, read as G3 reads them, so a quote copied from a line is found on that line by G3.

    text, sha256 = build(run_dir, rules=None) rules: the exclusion rules; None = run.json's "exclusions" (required)

    === sources/<file> (sha256 <hex>) ===
    L<n>| <locate.py's normalised text on line n>

Lines with no text (blank, all markup, or in an excluded block) are left out; the numbers stay the file's. Every refusal
is a Refused with a code (SOURCES_UNLISTED, NO_SOURCES, SOURCE_MISSING, SOURCE_CHANGED, EXCLUSIONS_UNKNOWN,
BAD_EXCLUSIONS) and names what it's about; nothing is defaulted. Stdlib only.
"""
import hashlib
import json
import os
import pathlib

import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402
import fetch  # noqa: E402
import locate as L  # noqa: E402


class Refused(Exception):
    def __init__(self, code, detail):
        super().__init__(f"{code}: {detail}")
        self.code = code


def _listed(run):
    """[(sha256, name under sources/)] read as gates.Snapshot.pages reads sources.sha256; a repeated name once."""
    try:
        text = (run / "sources.sha256").read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        raise Refused("SOURCES_UNLISTED", "sources.sha256 is missing or isn't UTF-8") from None
    out, seen = [], {}
    for n, line in enumerate(text.splitlines(), 1):
        if not line.strip():
            continue
        parts = line.split(None, 1)
        if len(parts) != 2:
            raise Refused("SOURCES_UNLISTED", f"sources.sha256 line {n} has no file name")
        digest, path = parts[0], parts[1].strip().lstrip("*")  # as listed: gate.py's sources check compares it exactly
        if not path.startswith("sources/"):
            raise Refused("SOURCE_MISSING", path)
        name = path[len("sources/"):]
        if name in seen and seen[name] != digest:
            raise Refused("SOURCES_UNLISTED", f"sources.sha256 lists sources/{name} with two hashes")
        if name not in seen:
            seen[name] = digest
            out.append((digest, name))
    if not out:
        raise Refused("NO_SOURCES", "sources.sha256 lists nothing")
    return out


def _rules(run):
    try:
        meta = JL.loads((run / "run.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        raise Refused("EXCLUSIONS_UNKNOWN", "run.json is missing or isn't JSON") from None
    if not isinstance(meta, dict) or not isinstance(meta.get("exclusions"), list):
        raise Refused("EXCLUSIONS_UNKNOWN", "run.json has no exclusions list ([] says there are none)")
    return meta["exclusions"]


def _text(data):
    """The bytes decoded as G3's read_text decodes them: UTF-8 with replacement, every \\r\\n and lone \\r a line break."""
    return data.decode("utf-8", errors="replace").replace("\r\n", "\n").replace("\r", "\n")


def _line_texts(source):
    """{line: its normalised text}, from locate.py's own character-to-line map."""
    chars = {}
    for ch, ln in zip(source.text, source.lmap):
        chars.setdefault(ln, []).append(ch)
    return {ln: "".join(cs).strip() for ln, cs in chars.items()}


def build(run_dir, rules=None):
    run = pathlib.Path(run_dir)
    rules = _rules(run) if rules is None else rules
    try:
        L.check_rules(rules)
    except (ValueError, AttributeError, TypeError):
        raise Refused("BAD_EXCLUSIONS", f"an exclusion rule locate.py refuses: {rules!r}"[:300]) from None
    folder = (run / "sources").resolve()
    parts = []
    for digest, name in _listed(run):
        path = (folder / name).resolve()
        if str(path) != f"{folder}/{name}" or not path.is_file():  # plain names only, as G3 accepts them
            raise Refused("SOURCE_MISSING", f"sources/{name}")
        data = path.read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise Refused("SOURCE_CHANGED", f"sources/{name}")
        try:
            source = L.Source(name, _text(data), None, rules)
        except (KeyError, TypeError, AttributeError, ValueError):
            raise Refused("BAD_EXCLUSIONS", f"an exclusion rule can't be applied to sources/{name}") from None
        lines = [f"L{ln}| {text}" for ln, text in sorted(_line_texts(source).items()) if text]
        parts.append("\n".join([f"=== sources/{name} (sha256 {digest}) ==="] + lines))
    text = "\n\n".join(parts) + "\n"
    return text, hashlib.sha256(text.encode("utf-8")).hexdigest()


def _urls(run, digests):
    """{sha256: the url fetch saved a file with that hash for}: request-sources.json's order first, then the rest of
    http-cache.json's keys sorted. A hash no cache entry names has no url."""
    try:
        cache = JL.loads((run / "http-cache.json").read_text(encoding="utf-8"))
        sources = JL.loads((run / "request-sources.json").read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        return {}
    if not isinstance(cache, dict):
        return {}
    order = []
    for source in sources if isinstance(sources, list) else []:
        if isinstance(source, dict):
            key = fetch.source_key(source)
            if isinstance(key, str) and key in cache and key not in order:
                order.append(key)
    order += sorted(k for k in cache if k not in order)
    out = {}
    for key in order:
        entry = cache[key]
        digest = entry.get("sha256") if isinstance(entry, dict) else None
        if digest in digests and digest not in out:
            out[digest] = key
    return out


def export(run_dir, rules=None):
    """Writes <run>/corpus/<name>.txt for each file sources.sha256 lists, and corpus/index.json. Line n of a .txt is the
    normalised text of line n of the saved file ("" where it has none), so the numbers are those of sources/<file>#L<n>.
    Every refusal of build() comes first: nothing is written then. Returns the number of files."""
    run = pathlib.Path(run_dir)
    build(run, rules)  # the same checks, before anything is written
    rules = _rules(run) if rules is None else rules
    folder = (run / "sources").resolve()
    listed = _listed(run)
    urls = _urls(run, {digest for digest, _ in listed})
    out = run / "corpus"
    out.mkdir(exist_ok=True)
    index = []
    for digest, name in sorted(listed, key=lambda row: row[1]):
        source = L.Source(name, _text((folder / name).read_bytes()), None, rules)
        lines = source.lines
        count = len(lines) - (lines[-1] == "")
        texts = _line_texts(source)
        data = ("\n".join(texts.get(n, "") for n in range(1, count + 1)) + "\n").encode("utf-8")
        CT.write_bytes(out / f"{name}.txt", data)
        index.append({"file": name, "url": urls.get(digest), "sha256": hashlib.sha256(data).hexdigest()})
    CT.write_text(out / "index.json", json.dumps(index, indent=1, ensure_ascii=False) + "\n", "utf-8")
    return len(index)
