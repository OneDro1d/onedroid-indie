# SPDX-License-Identifier: Apache-2.0
"""The grader's request ("slice 2a, the request"): the prompts, the claims in batches, each batch's
text, the three read-only tools and the request bodies. Pure: it reads the repo's prompt and schema files and the run's
claims.jsonl, builds dicts, and sends nothing.

    rules(kind, publisher, domain) -> str the pass rules, sent as the mid-conversation system message
    preamble -> str the top-level system text, the same for both passes
    claims(run_dir) -> [(id, line), ...] claims.jsonl as gates.py reads it, each line as it is in the file (also
                                              what pass_rows.errors takes for a disprove answer)
    batches(ids, size=15) -> [[id, ...], ...]
    batch_text(claims, blocks) -> str the user turn's second block; blocks = check_blocks.blocks(rows)
    tools -> [tool, ...] repo_grep, repo_read, http_get, http_grep (definitions only; slice 2b runs them)
    answer_schema -> dict one schema for both passes: rows of either shape (pass_rows.py holds each
                                              pass to its own), so both passes share one cached prefix
    body(kind, corpus, batch, publisher, domain, model=, effort=, max_tokens=) -> dict

kind is "prove" or "disprove". Refusals: ValueError for a caller's mistake, corpus.Refused(code) for a run's claims.jsonl
(CLAIMS_MISSING, CLAIMS_BAD, CLAIMS_DUPLICATE, NO_CLAIMS); nothing is defaulted. Stdlib only.
"""
import copy
import os
import pathlib
import re
import sys
import unicodedata
import zipimport

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import claims_harness as H  # noqa: E402
import gates as G  # noqa: E402
from corpus import Refused  # noqa: E402

ROOT = pathlib.Path(os.path.dirname(os.path.abspath(__file__))).parent
PROMPTS, SCHEMAS = ROOT / "prompts", ROOT / "schemas"
AGENTS_DIR = ROOT / "agents"  # the plugin's agent files, in the session prompt hash
KINDS = ("prove", "disprove")
MODEL, EFFORT, MAX_TOKENS, BATCH = "claude-opus-5-5", "high", 32000, 15
BETAS = ["server-side-fallback-2026-07-01"]
CHECK_HEADING = H.format_check_block([]).split("\n")[0]  # "## Check results (claims-harness, mechanical, per claim)"
CLAIM_ID = re.compile(r"C-[0-9]{3,}(?:\.[0-9]+)*")  # <id>.N: a fact a claim was split into  # claim_id ~ '^C-[0-9]{3,}$'
HOST = re.compile(r"(?=.{1,253}\Z)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])\Z")
PUBLISHER_MAX = 120  # claims_audit publisher, 1-120 chars
INVISIBLE = {"Cc", "Cf", "Zl", "Zp", "Co", "Cn", "Cs"}  # control, format, separators, private use, unassigned, surrogates
IGNORABLE = ((0x00AD, 0x00AD), (0x034F, 0x034F), (0x061C, 0x061C), (0x115F, 0x1160), (0x17B4, 0x17B5),
             (0x180B, 0x180F), (0x200B, 0x200F), (0x202A, 0x202E), (0x2060, 0x206F), (0x2800, 0x2800),
             (0x3164, 0x3164), (0xFE00, 0xFE0F), (0xFEFF, 0xFEFF), (0xFFA0, 0xFFA0), (0xFFF0, 0xFFF8),
             (0x1BCA0, 0x1BCA3), (0x1D173, 0x1D17A), (0xE0000, 0xE0FFF),  # Default_Ignorable_Code_Point + U+2800
             (0x13441, 0x13442), (0x16FE4, 0x16FE4), (0x1D159, 0x1D159))  # blank glyphs (review 9 #12)
ZWNJ, ZWJ, EMOJI_STYLE, VIRAMA = "‌", "‍", "️", 9  # VIRAMA: the canonical combining class
JOINING = ((0x0600, 0x06FF), (0x0700, 0x074F), (0x0750, 0x077F), (0x0870, 0x08FF), (0xFB50, 0xFDFF),
           (0xFE70, 0xFEFF))  # Arabic-script and Syriac blocks: letters that join, where ZWNJ breaks the join


def _tool(name, description, properties, required):
    return {"name": name, "description": description, "strict": True,
            "input_schema": {"type": "object", "properties": properties, "required": required,
                             "additionalProperties": False}}


TOOLS = [
    _tool("repo_grep",
          "Search the files of the publisher's repository saved for this run (repo/) for a regular expression (no "
          "backreferences or lookaround). Returns at most 50 matching lines, each as repo/<path>#L<n>: <text>. "
          "path_glob, when given, limits the search to files whose path under repo/ matches it, for example "
          "docs/**/*.md. The saved web pages are in the corpus, not here.",
          {"pattern": {"type": "string", "description": "The regular expression."},
           "path_glob": {"type": "string", "description": "Only files whose path under repo/ matches this glob."}},
          ["pattern"]),
    _tool("repo_read",
          "Read lines from..to of one file in the repository saved for this run; path is the file's path under repo/, "
          "for example README.md. Returns at most 400 lines, each as L<n>| <text>, numbered as in the file, under the "
          "heading repo/<path>; cite them as repo/<path>#L<n> or repo/<path>#L<n>-L<m>.",
          {"path": {"type": "string", "description": "The file's path under repo/."},
           "from": {"type": "integer", "description": "The first line to read, counting from 1."},
           "to": {"type": "integer", "description": "The last line to read; at most 400 lines from the first."}},
          ["path", "from", "to"]),
    _tool("http_get",
          "Fetch a public https page on one of this run's hosts with a GET and no credentials. Returns the HTTP status, "
          "the sha256 of the body and the body's first 8 KB. Each URL is fetched at most once per run: asking again "
          "returns the same answer. Cite it as <URL>#<status>.",
          {"url": {"type": "string", "description": "An https URL on one of this run's hosts."}},
          ["url"]),
    _tool("http_grep",
          "Search the whole visible text of a public https page on one of this run's hosts for a regular expression (no "
          "backreferences or lookaround): the page http_get shows only the first 8 KB of. Fetches the page like "
          "http_get, once per run. Returns the HTTP status and the sha256 of the body, then at most 50 matching lines, "
          "each as L<n>: <text> (up to 300 characters around the match). Cite the page as <URL>#<status>.",
          {"url": {"type": "string", "description": "An https URL on one of this run's hosts."},
           "pattern": {"type": "string", "description": "The regular expression."}},
          ["url", "pattern"]),
]


def _kind(kind):
    if kind not in KINDS:
        raise ValueError(f"kind must be one of {KINDS}")


def _shown(ch):
    """A character a reader sees: no control, format, separator, private-use or unassigned one, no default-ignorable
    one, and no space but the plain space."""
    cp = ord(ch)
    return (unicodedata.category(ch) not in INVISIBLE and not any(lo <= cp <= hi for lo, hi in IGNORABLE)
            and (ch == " " or unicodedata.category(ch) != "Zs"))


def _joining_letter(ch):
    return unicodedata.category(ch).startswith("L") and any(lo <= ord(ch) <= hi for lo, hi in JOINING)


def _visible(value):
    """Every character shown; a joiner only where RFC 5892's ContextJ rule allows it (after a virama; ZWNJ also between
    two joining-script letters); VS16 only after a visible non-letter (review 9 #12, #14)."""
    for i, ch in enumerate(value):
        before, after = value[i - 1:i], value[i + 1:i + 2]
        if _shown(ch):
            continue
        if ch in (ZWNJ, ZWJ) and before and unicodedata.combining(before) == VIRAMA:
            continue
        if ch == ZWNJ and before and after and _joining_letter(before) and _joining_letter(after):
            continue
        if ch == EMOJI_STYLE and before and _shown(before) and unicodedata.category(before)[0] not in "LMZ":
            continue
        return False
    return True


def _publisher(value):
    """The publisher goes into a system message: plain, visible, one-line text of 1-120 characters."""
    if (not isinstance(value, str) or not 1 <= len(value) <= PUBLISHER_MAX or value != value.strip()
            or "{{" in value or "}}" in value or not _visible(value)):
        raise ValueError(f"publisher must be 1-{PUBLISHER_MAX} visible characters, no leading or trailing space, no "
                         "brace pairs")
    return value


def _domain(value):
    if not isinstance(value, str) or not HOST.fullmatch(value):
        raise ValueError("domain must be a lower-case host name (punycode for an IDN)")
    return value


def resource(rel):
    """A prompt, schema or agent file's text, through this module's loader: from inside argus-claims.pyz when this module
    came from there, else from the source tree ( 3c-12; agents/ from ). Files beside a zip are
    never read."""
    loader = globals().get("__loader__")
    if isinstance(loader, zipimport.zipimporter):
        return loader.get_data(os.path.join(loader.archive, rel)).decode("utf-8")
    folder, _, name = rel.partition("/")  # bytes decoded as they are, as from the zip: no newline translation
    return ({"prompts": PROMPTS, "schemas": SCHEMAS, "agents": AGENTS_DIR}[folder] / name).read_bytes().decode("utf-8")


def prompt_text(kind):
    """prompts/<kind>.md as written, placeholders unfilled."""
    _kind(kind)
    return resource(f"prompts/{kind}.md").rstrip("\n")


def rules(kind, publisher, domain):
    _kind(kind)
    publisher, domain = _publisher(publisher), _domain(domain)
    text = prompt_text(kind)
    text = (text.replace("{{GRADE_SENTENCE}}", H.GRADE_SENTENCE)
            .replace("{{PUBLISHER}}", publisher).replace("{{DOMAIN}}", domain))
    if "{{" in text:
        raise RuntimeError(f"prompts/{kind}.md has a placeholder rules() doesn't fill")
    return text


def preamble():
    return resource("prompts/preamble.md").rstrip("\n")


def claims(run_dir):
    """[(id, line)] in file order; line numbers in refusals are the file's, blank lines counted."""
    try:
        text = (pathlib.Path(run_dir) / "claims.jsonl").read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        raise Refused("CLAIMS_MISSING", "claims.jsonl is missing or isn't UTF-8") from None
    out, seen = [], {}
    for n, line in enumerate(text.splitlines(), 1):
        if not line.strip():
            continue
        try:
            row = JL.loads(line)
        except (ValueError, RecursionError):
            row = None
        if (not isinstance(row, dict) or not isinstance(row.get("id"), str) or not CLAIM_ID.fullmatch(row["id"])
                or G._bad_claim(row)):
            raise Refused("CLAIMS_BAD", f"claims.jsonl line {n} isn't a claim (a JSON object with an id C-nnn, a "
                                        f"claim and sources)")
        if row["id"] in seen:
            raise Refused("CLAIMS_DUPLICATE", f"claims.jsonl line {n} repeats the id of line {seen[row['id']]}")
        seen[row["id"]] = n
        if row.get("children"):  # a split claim: never checked or graded, its children are
            continue
        out.append((row["id"], line))
    if not out:
        raise Refused("NO_CLAIMS", "claims.jsonl lists no claims")
    return out


def batches(ids, size=BATCH):
    if not isinstance(size, int) or isinstance(size, bool) or size < 1:
        raise ValueError("size must be a whole number of at least 1")
    if not isinstance(ids, (list, tuple)) or not all(isinstance(cid, str) and cid for cid in ids):
        raise ValueError("ids must be a list of claim ids")
    seen = set()
    for cid in ids:
        if cid in seen:
            raise ValueError(f"{cid} appears twice")
        seen.add(cid)
    return [list(ids[i:i + size]) for i in range(0, len(ids), size)]


def batch_text(claims, blocks):
    """The claims as their claims.jsonl lines, then their check blocks under the harness's heading."""
    if not isinstance(claims, (list, tuple)) or not claims:
        raise ValueError("a batch holds at least one claim")
    if not all(isinstance(c, (list, tuple)) and len(c) == 2 and isinstance(c[0], str) and isinstance(c[1], str)
               for c in claims) or not isinstance(blocks, dict):
        raise ValueError("claims must be (id, line) pairs of text and blocks a dict of id to check block")
    ids, seen = [cid for cid, _ in claims], set()
    for cid in ids:
        if cid in seen:
            raise ValueError(f"{cid} appears twice in the batch")
        seen.add(cid)
        if not isinstance(blocks.get(cid), str):
            raise ValueError(f"{cid} has no check block")
    return "\n\n".join([f"## Claims ({len(ids)}), in this order: {', '.join(ids)}",
                        "\n".join(line for _, line in claims), CHECK_HEADING] + [blocks[cid] for cid in ids])


def tools():
    return copy.deepcopy(TOOLS)


def answer_schema():
    schema = JL.loads(resource("schemas/answer.schema.json"))
    return {key: value for key, value in schema.items() if key not in ("$schema", "$id", "title")}


def corpus_block(corpus):
    """The corpus as the request's document block; also what 3c-10 counts."""
    return {"type": "document", "source": {"type": "text", "media_type": "text/plain", "data": corpus},
            "title": "corpus", "cache_control": {"type": "ephemeral"}}


def body(kind, corpus, batch, publisher, domain, model=MODEL, effort=EFFORT, max_tokens=MAX_TOKENS):
    _kind(kind)
    for name, value in (("corpus", corpus), ("batch", batch)):
        if not isinstance(value, str) or not value:
            raise ValueError(f"{name} must be non-empty text")
    if not isinstance(max_tokens, int) or isinstance(max_tokens, bool) or max_tokens < 1:
        raise ValueError("max_tokens must be a whole number of at least 1")
    return {
        "model": model,
        "max_tokens": max_tokens,
        "system": [{"type": "text", "text": preamble()}],
        "tools": tools(),
        "messages": [
            {"role": "user", "content": [corpus_block(corpus), {"type": "text", "text": batch}]},
            {"role": "system", "content": rules(kind, publisher, domain)}],
        "output_config": {"format": {"type": "json_schema", "schema": answer_schema()}, "effort": effort},
        "fallbacks": "default",
        "cache_control": {"type": "ephemeral"},  # automatic: the batch and its tool turns, read on each next turn
    }
