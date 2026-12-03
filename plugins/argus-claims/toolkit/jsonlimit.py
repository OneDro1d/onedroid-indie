# SPDX-License-Identifier: Apache-2.0
"""json.loads / json.load / raw_decode that refuse too-deep JSON by an explicit limit of their own. Stdlib only.

The toolkit has always refused JSON nested too deep by catching the RecursionError the json module raises on it. Whether the
json module raises depends on the Python: 3.12 counts Python-level recursion, from 3.14 the C guard measures what is left of
the C stack, so the very same file is refused on one machine and parsed on another, and a toolkit answer must not depend on
that. So the depth is measured here, first, in one linear pass without recursion, and a text nested deeper than MAX_DEPTH
raises RecursionError before the json module is called: every `except (ValueError, RecursionError)` in the toolkit keeps its
meaning. A text within the limit is handed to the json module unchanged.
"""

import json
import re
import sys

# Why 4000: deep enough for any JSON a person or this toolkit writes (the toolkit's own caps are 100 levels, and 2000 levels
# must still parse), and below the point (somewhere between 5000 and 20000 levels) where Python 3.12's own parser gives up,
# so on every Python and every stack size it is this limit that decides, never the json module.
MAX_DEPTH = 4000

# One token: a whole JSON string (escapes honoured, so a bracket or a \" inside one is never counted), a bracket, or a lone
# quote, which is a string that never ends: what follows it is inside it, so the pass stops there.
_TOKEN = re.compile(r'"[^"\\]*(?:\\.[^"\\]*)*"|[\[\]{}]|"', re.DOTALL)
_OPEN = "[{"


def _check(text):
    """Raise RecursionError when text nests brackets deeper than MAX_DEPTH."""
    depth = 0
    for m in _TOKEN.finditer(text):
        tok = m.group()
        if tok in _OPEN:
            depth += 1
            if depth > MAX_DEPTH:
                raise RecursionError(f"maximum recursion depth exceeded: JSON nested deeper than {MAX_DEPTH} levels")
        elif tok in "]}":
            if depth:
                depth -= 1
        elif tok == '"' and len(tok) == 1:
            return  # an unterminated string: the rest of the text is inside it


def loads(s, **kwargs):
    """json.loads, refusing (RecursionError) text nested deeper than MAX_DEPTH. Accepts str, bytes and bytearray."""
    if isinstance(s, (bytes, bytearray)):
        s = bytes(s).decode(json.detect_encoding(s), "surrogatepass")  # as json.loads decodes them
    if isinstance(s, str):
        _check(s)
    return json.loads(s, **kwargs)


def load(fp, **kwargs):
    """json.load, refusing (RecursionError) text nested deeper than MAX_DEPTH."""
    return loads(fp.read(), **kwargs)


def raw_decode(text, idx=0):
    """json.JSONDecoder().raw_decode(text, idx), refusing (RecursionError) a value nested deeper than MAX_DEPTH.

    The json module reads first and only what it read is measured: callers try raw_decode at every "{" of a text an
    agent wrote, and json gives up on a bad start at once, where measuring from each start first could scan to the end
    of the text every time ("{" * K then balanced pairs: K times the whole text). A value json parses is measured in
    full, so the answer is the same as measuring first; one json itself finds too deep is a RecursionError either way."""
    value, end = json.JSONDecoder().raw_decode(text, idx)
    _check(text[idx:end])
    return value, end


_SPACE = re.compile(r"[ \t\n\r]*")
# One string, number or literal, as the json module reads them (strict strings: no control characters, only its escapes,
# a lone surrogate allowed). Matched here rather than by asking json to scan: a scan json fails on builds an error that
# counts lines and columns up to where it failed, so a failure late in a long text costs its whole position.
_STRING = re.compile(r'"(?:[^"\\\x00-\x1f]|\\["\\/bfnrt]|\\u[0-9a-fA-F]{4})*"')
_NUMBER = re.compile(r"-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][-+]?\d+)?")
_LITERALS = ("-Infinity", "Infinity", "NaN", "null", "true", "false")


def _scalar_end(text, i):
    """The index after the string, number or literal at text[i], or -1 when none starts there.

    An integer longer than Python's integer digit limit is no value either: json reads an integer with int(), which
    refuses it, so the read fails here as raw_decode would. Without this, every object enclosing such an integer would be
    a valid read, and raw_decode would fail at each of them after reading down to the same number. A number with a
    fraction or an exponent is read with float(), which has no such limit."""
    if text.startswith('"', i):
        m = _STRING.match(text, i)
        return m.end() if m else -1
    for lit in _LITERALS:
        if text.startswith(lit, i):
            return i + len(lit)
    m = _NUMBER.match(text, i)
    if not m:
        return -1
    num = m.group()
    limit = sys.get_int_max_str_digits()
    if limit and len(num.lstrip("-")) > limit and not any(c in num for c in ".eE"):
        return -1
    return m.end()


def _spans(text, start, spans):
    """Read the JSON object that starts at text[start] == "{" with one explicit stack (no recursion).

    The json module's grammar; strings, numbers and literals matched by _scalar_end, so a failed read raises nothing and
    costs only what it read. Every "{" this read reaches,
    the first one and every one nested in it, gets a verdict in `spans`: (end, height) when the object closes validly
    (end is the index after its "}", height its nesting depth: 1 for an object holding no object or array), None when the
    read fails inside it or before it closes. A nested "{" has the same verdict whoever reads it, so each is read once."""
    stack = []  # open containers: [bracket, start, height of the deepest container closed in it so far]
    n, i = len(text), start
    want = "value"  # value | first (after "[" or "{") | key (after a "," in an object) | colon | after (a value ended)
    while True:
        if want in ("value", "first", "key"):
            i = _SPACE.match(text, i).end()
            c = text[i] if i < n else ""
            if want == "first" and c == ("}" if stack[-1][0] == "{" else "]"):
                want = "close"
                continue
            if want == "value" or (want == "first" and stack[-1][0] == "["):
                if c == "{" or c == "[":
                    stack.append([c, i, 0])
                    i += 1
                    want = "first"
                    continue
                i = _scalar_end(text, i)
                if i < 0:
                    break
                want = "after"
                continue
            if c != '"':  # an object's key
                break
            i = _scalar_end(text, i)
            if i < 0:
                break
            want = "colon"
        elif want == "colon":
            i = _SPACE.match(text, i).end()
            if text[i:i + 1] != ":":
                break
            i += 1
            want = "value"
        else:  # a value ended, or a container's closing bracket is next
            if want == "after":
                i = _SPACE.match(text, i).end()
                c = text[i:i + 1]
                if c == ",":
                    i += 1
                    want = "key" if stack[-1][0] == "{" else "value"
                    continue
                if c != ("}" if stack[-1][0] == "{" else "]"):
                    break
            bracket, begun, below = stack.pop()
            i += 1
            if bracket == "{":
                spans[begun] = (i, below + 1)
            if not stack:
                return
            stack[-1][2] = max(stack[-1][2], below + 1)
            want = "after"
    for bracket, begun, _ in stack:
        if bracket == "{":
            spans[begun] = None


def top_level_objects(text):
    """The values json decodes at the "{" of text that a scan finds, in order.

    The scan tries raw_decode at the first "{"; after a value it continues at the first "{" past that value's end (a value
    found is skipped whole, so an object inside it is never found); after a failure it continues at the next "{" (so an
    object inside a failed span is still found). The answer is that of calling raw_decode at each of those "{" in turn, in
    time linear in len(text): raw_decode is called only where one read of the text (_spans) has found a valid object, so a
    start json would fail on costs nothing, and a read that fails deep inside a chain of unclosed objects is not repeated
    at each "{" of the chain. _spans raises nothing, so no failed json scan builds its line-and-column error, and it
    fails on an integer past Python's integer digit limit just as raw_decode does (_scalar_end), so no raw_decode is
    started that will fail. A value nested deeper than MAX_DEPTH is not found (RecursionError in raw_decode, as ever)."""
    spans = {}
    i = text.find("{")
    while i != -1:
        if i not in spans:
            _spans(text, i, spans)
        verdict = spans.get(i)
        if verdict is not None and verdict[1] <= MAX_DEPTH:
            try:
                value, end = raw_decode(text, i)
            except (ValueError, RecursionError):
                pass
            else:
                yield value
                i = text.find("{", end)
                continue
        i = text.find("{", i + 1)
