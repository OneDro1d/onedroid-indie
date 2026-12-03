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
