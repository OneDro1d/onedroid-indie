# SPDX-License-Identifier: Apache-2.0
"""VR-04 on a grading answer ("the grader's inputs"; ; 00-overview VR-04).

    errors(kind, answer, batch_ids, claims=None) -> [message, ...] kind = "prove" | "disprove"; [] = valid
    claims = the batch's (id, claims.jsonl line) pairs, as grade_request.claims gives them; required for both passes
    answer: a side may quote "" only for a page the claim's own text names (gates._page_gone), read from its own row

Every problem it can see in one pass is reported, in a fixed order (the answer, the ids, then each row's fields in schema
order), each message starting with what it's about: "answer", a batch id, "<id> (row <n>)" when an id repeats, or
"row <n>"; never the model's own text. A reference is read with G3's own grammar (gates.py), less what G3 can never
resolve, and a quote must hold words as G3 counts them. The answer is never changed, nothing is defaulted, and nothing
raises. Stdlib only.
"""
import collections
import os
import re
import sys
import unicodedata
import urllib.parse

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import gates as G  # noqa: E402

EVIDENCE = ("artefact", "restated", "none")
CONTRADICTION = ("yes", "no", "unverifiable")
CONFIDENCE = ("high", "medium", "low")
FIELDS = {"prove": ("id", "evidence", "refs", "note", "uncovered"),
          "disprove": ("id", "contradiction", "confidence", "refs", "sides", "note")}
OPTIONAL = {"prove": ("owner",), "disprove": ()}  # owner: who could publish the evidence, on a row that finds none
OWNER_MAX = 80  # characters of a name
HIDDEN = {"Cc", "Cf", "Zl", "Zp"}  # control and invisible format characters, line and paragraph separators
FORMS = "sources/<file>#L<n>[-<m>], repo/<path>#L<n>[-<m>], <https URL>#<status>"
LABEL = re.compile(r"(?:^|\s)L[0-9]+\| ")  # a corpus or repo_read line label as a copy writes it (review 9 #15)
CLAIMS_NEEDED = ("an answer needs its batch's claims: (id, claims.jsonl line) for every batch id "
                 "(grade_request.claims)")
PARTIAL_WORD = re.compile(r"\bPARTIAL\b")  # capitals only: "partially" or "a partial list" is ordinary prose
COPY_EXACTLY = ("not found in the claim; each clause must be copied exactly from the claim, including any Markdown "
                "marks (**, backticks, links)")
APART = "list each part once; copying more words around a clause can keep them apart"
MAX_CLAUSES = 8  # uncovered clauses on one row
NODE_BUDGET = 10000  # places tried when choosing one place per clause


def _fold(text):
    return " ".join(text.split())


NO_SPACES = ("CJK UNIFIED", "CJK COMPATIBILITY IDEOGRAPH", "IDEOGRAPHIC", "HIRAGANA", "KATAKANA", "HALFWIDTH KATAKANA",
             "BOPOMOFO", "THAI", "LAO", "KHMER", "MYANMAR")  # scripts written without spaces between words
WORD_CHAR = re.compile(r"[^\W_]")
OPEN_MARKS, CLOSE_MARKS = "*_`~[", "*_`~]"


def _no_spaces(ch):
    return unicodedata.name(ch, "").startswith(NO_SPACES)


def _edge_ok(inner, outer, marks):
    """One edge of a place: `inner` is the clause's edge character, `outer` the claim's character beside it (or "")."""
    if outer and outer in marks:
        return False
    if not outer or not inner.isalnum() or _no_spaces(inner) or _no_spaces(outer):
        return True
    return not WORD_CHAR.match(outer)


def _places(clause, claim):
    """Every place (start, end) of the clause in the claim on word boundaries: a clause that starts or ends with a
    letter or digit can't start or end inside a word ("not" never matches in "notary"), except at an edge where the
    clause's or the claim's character is of a script written without spaces (NO_SPACES).
    No clause starts or ends inside a Markdown mark ("no token" is not in "**no token**": copy the marks)."""
    out, i = [], claim.find(clause)
    while clause and i != -1:
        j = i + len(clause)
        if _edge_ok(clause[0], claim[i - 1] if i else "", OPEN_MARKS) and \
                _edge_ok(clause[-1], claim[j] if j < len(claim) else "", CLOSE_MARKS):
            out.append((i, j))
        i = claim.find(clause, i + 1)
    return out


def _uncovered(label, row, grade, claim_text):
    """The uncovered clauses: a list of clauses copied from the claim, none overlapping, never the whole claim, and
    only on an artefact row. Messages never echo a clause."""
    if "uncovered" not in row:
        return [f"{label}: uncovered: missing"]
    value = row["uncovered"]
    if not isinstance(value, list) or not all(isinstance(c, str) for c in value):
        return [f"{label}: uncovered: must be a list of clauses copied from the claim ([] when every clause is backed)"]
    out = []
    note = row.get("note")
    if not value:
        if grade == "artefact" and isinstance(note, str) and PARTIAL_WORD.search(note):
            out.append(f"{label}: uncovered: the note says PARTIAL; list the clauses no reference backs in uncovered")
        return out
    if grade in ("restated", "none"):
        out.append(f"{label}: uncovered: only an artefact row lists clauses; a {grade} row has []")
    if not isinstance(claim_text, str):
        return out
    if len(value) > MAX_CLAUSES:
        out.append(f"{label}: uncovered: at most {MAX_CLAUSES} clauses; join neighbouring ones or grade it none")
        return out
    claim = _fold(claim_text)
    places = []
    for i, raw in enumerate(value):
        clause = _fold(raw)
        if not any(ch.isalnum() for ch in clause):
            out.append(f"{label}: uncovered[{i}]: must hold a letter or digit")
            continue
        found = _places(clause, claim)
        if not found:
            out.append(f"{label}: uncovered[{i}]: {COPY_EXACTLY}")
        places.append(found)
    if out:
        return out
    chosen = _disjoint(places)
    if chosen is None:
        for i in range(len(places)):
            for j in range(i + 1, len(places)):
                if _disjoint([places[i], places[j]]) is None:
                    return [f"{label}: uncovered[{j}]: overlaps uncovered[{i}]: {APART}"]
        return [f"{label}: uncovered: the clauses overlap in the claim: {APART}"]
    if chosen is False:
        return [f"{label}: uncovered: too many places to compare; list fewer or longer clauses"]
    rest, last = [], 0
    for start, end in sorted(chosen):
        rest.append(claim[last:start])
        last = end
    rest.append(claim[last:])
    if not any(ch.isalnum() for ch in " ".join(rest)):
        out.append(f"{label}: uncovered: the clauses cover the whole claim; grade it restated or none instead")
    return out


def _disjoint(places, budget=NODE_BUDGET):
    """One place per clause with no two places overlapping: the chosen spans, None when no such choice exists, or
    False when the search would pass the node budget. Clauses with the fewest places are tried first."""
    order = sorted(range(len(places)), key=lambda i: len(places[i]))
    chosen = [None] * len(places)
    nodes = [0]

    def walk(k):
        if k == len(order):
            return True
        for span in places[order[k]]:
            nodes[0] += 1
            if nodes[0] > budget:
                raise OverflowError
            if all(c is None or span[1] <= c[0] or c[1] <= span[0] for c in chosen):
                chosen[order[k]] = span
                if walk(k + 1):
                    return True
                chosen[order[k]] = None
        return False

    try:
        return list(chosen) if walk(0) else None
    except OverflowError:
        return False
STATUS_ONLY = 'only a side for a page the claim names that answers 4xx or 5xx may quote ""'
UNENCODABLE = "{} holds text UTF-8 can't encode (a lone surrogate)"  # review 15 #07: never the text itself


def _encodable(text):
    """False for text UTF-8 can't encode (a lone surrogate from a \\u escape): merge writes UTF-8 (review 15 #07)."""
    try:
        text.encode("utf-8")
    except UnicodeEncodeError:
        return False
    return True


def _ref_problem(ref):
    """None when G3 could resolve a reference written so, else what's wrong."""
    if not isinstance(ref, str):
        return "ref must be text"
    if not _encodable(ref):
        return UNENCODABLE.format("ref")
    if any(unicodedata.category(ch) in HIDDEN for ch in ref):
        return "ref has a control or invisible character"
    m = G.LINE_REF.match(ref)
    if m:
        if not (m["first"] + (m["last"] or "")).isascii():
            return "ref: line numbers must be ASCII digits"
        if any(part in ("", ".", "..") for part in m["path"].split("/")):
            return "ref has an empty, '.' or '..' part"
        first, last = int(m["first"]), int(m["last"] or m["first"])
        if first < 1:
            return "ref: lines start at 1"
        if last < first:
            return "ref ends before it starts"
        return None
    if G.JSON_REF.match(ref):  # G3 reads it, but its quote is the key's decoded value, not the corpus's words
        return "ref: cite sources/github-repo.json by its lines (sources/github-repo.json#L<n>), not by a key"
    m = G.URL_REF.match(ref)
    if m:
        try:
            host = urllib.parse.urlsplit(m["url"]).hostname
        except ValueError:
            host = None
        if not host:
            return "ref: its host can't be read"
        if not m["status"].isascii() or not 100 <= int(m["status"]) <= 599:
            return "ref: status must be 100-599"
        return None
    return f"ref is not one of {FORMS}"


def _worded(item):
    return isinstance(item, dict) and isinstance(item.get("quote"), str) and bool(G._quote_forms(item["quote"]))


def _reference(label, where, item, claim_text=None):
    """claim_text is given for a contradiction side only: G3 lets a side quote "" for a page the claim names that's gone."""
    if not isinstance(item, dict) or set(item) != {"ref", "quote"}:
        return [f"{label}: {where}: must be an object with exactly ref and quote"]
    out = []
    problem = _ref_problem(item["ref"])
    if problem:
        out.append(f"{label}: {where}: {problem}")
    quote = item["quote"]
    if not isinstance(quote, str):
        out.append(f"{label}: {where}: quote must be text")
    elif not _encodable(quote):
        out.append(f"{label}: {where}: {UNENCODABLE.format('quote')}")
    elif not G._quote_forms(quote) and not (quote == "" and isinstance(claim_text, str) and problem is None
                                           and G._page_gone(item, claim_text)):
        out.append(f"{label}: {where}: quote holds no words ({STATUS_ONLY})")
    elif LABEL.search(quote):
        out.append(f"{label}: {where}: quote holds a line label (L<n>|); quote the words only")
    return out


def _references(label, field, value, minimum=0, exactly=None, claim_text=None):
    if not isinstance(value, list):
        return [f"{label}: {field}: must be a list of {{ref, quote}}"]
    out = []
    if exactly is not None and len(value) != exactly:
        out.append(f"{label}: {field}: must hold exactly {exactly}, not {len(value)}")
    elif len(value) < minimum:
        out.append(f"{label}: {field}: needs at least {minimum} reference")
    for i, item in enumerate(value):
        out += _reference(label, f"{field}[{i}]", item, claim_text)
    return out


def _owner(label, owner, grade):
    """The optional owner of a claim the prove pass finds no evidence for: a short one-line name (of the third party the
    claim cites), never on an artefact row. The report says "the publisher" when a row names none."""
    if grade == "artefact":
        return [f"{label}: owner: only a row that finds no evidence names an owner"]
    if not isinstance(owner, str) or not any(ch.isalnum() for ch in owner):
        return [f"{label}: owner: must be a name with a letter or digit, or left out"]
    if len(owner) > OWNER_MAX or owner != _fold(owner) or any(unicodedata.category(ch) in HIDDEN for ch in owner):
        return [f"{label}: owner: a name of at most {OWNER_MAX} characters on one line, with no control characters"]
    if not _encodable(owner):
        return [f"{label}: owner: {UNENCODABLE.format('').strip()}"]
    return []


def _row(kind, label, row, claim_text=None):
    out = []
    grade_field, grades = ("evidence", EVIDENCE) if kind == "prove" else ("contradiction", CONTRADICTION)
    grade = row.get(grade_field)
    valid = isinstance(grade, str) and grade in grades
    if grade_field not in row:
        out.append(f"{label}: {grade_field}: missing")
    elif not valid:
        out.append(f"{label}: {grade_field}: must be one of {', '.join(grades)}")
    yes = kind == "disprove" and valid and grade == "yes"
    if kind == "disprove":
        if yes and "confidence" not in row:
            out.append(f"{label}: confidence: required when contradiction is yes")
        elif valid and not yes and "confidence" in row:
            out.append(f"{label}: confidence: only a yes row has confidence")
        if "confidence" in row and row["confidence"] not in CONFIDENCE:
            out.append(f"{label}: confidence: must be one of {', '.join(CONFIDENCE)}")
    if "refs" not in row:
        out.append(f"{label}: refs: missing")
    else:
        bare = grade in ("none", "unverifiable")
        out += _references(label, "refs", row["refs"], minimum=0 if bare or not valid else 1)
    if kind == "disprove":
        if yes and "sides" not in row:
            out.append(f"{label}: sides: required when contradiction is yes")
        elif valid and not yes and "sides" in row:
            out.append(f"{label}: sides: only a yes row has sides")
        elif "sides" in row:
            sides = row["sides"]
            out += _references(label, "sides", sides, exactly=2, claim_text=claim_text)
            if isinstance(sides, list) and len(sides) == 2 and not any(_worded(side) for side in sides):
                out.append(f"{label}: sides: at least one side must quote words")
    note = row.get("note")
    if "note" not in row:
        out.append(f"{label}: note: missing")
    elif not isinstance(note, str) or not any(ch.isalnum() for ch in note):
        out.append(f"{label}: note: must hold a letter or digit")
    elif not _encodable(note):
        out.append(f"{label}: note: {UNENCODABLE.format('').strip()}")  # "C-001: note: holds text UTF-8 can't ..."
    if kind == "prove":
        out += _uncovered(label, row, grade, claim_text)
        if "owner" in row:
            out += _owner(label, row["owner"], grade)
    extra = set(row) - set(FIELDS[kind]) - set(OPTIONAL[kind])
    schema = set(FIELDS["prove"]) | set(FIELDS["disprove"]) | set(OPTIONAL["prove"])
    for field in sorted(extra & schema):  # our own field names may be named
        out.append(f"{label}: {field}: not a field of a {kind} row")
    if extra - schema:  # any other name is the model's text: say which are allowed, not which were sent
        out.append(f"{label}: only the fields {', '.join(FIELDS[kind])} are allowed")
    return out


def _claim_texts(claims):
    """{id: the claim's text} read from each pair's own claims.jsonl row, or None when the pairs aren't (id, row) pairs
    (review 9 #16: the text comes from the row, so no free text can stand in for it)."""
    if not isinstance(claims, (list, tuple)):
        return None
    out = {}
    for pair in claims:
        if not isinstance(pair, (list, tuple)) or len(pair) != 2 or not all(isinstance(x, str) for x in pair):
            return None
        try:
            row = JL.loads(pair[1])
        except (ValueError, RecursionError):
            return None
        if not isinstance(row, dict) or row.get("id") != pair[0] or not isinstance(row.get("claim"), str):
            return None
        out[pair[0]] = row["claim"]
    return out


def errors(kind, answer, batch_ids, claims=None):
    if kind not in FIELDS:
        raise ValueError(f"kind must be prove or disprove, not {kind!r}")
    batch_ids = list(batch_ids)
    texts = None if claims is None else _claim_texts(claims)
    if texts is None or any(cid not in texts for cid in batch_ids):
        raise ValueError(CLAIMS_NEEDED)
    if not isinstance(answer, dict) or not isinstance(answer.get("rows"), list):
        return ["answer: must be an object with only rows, a list of rows"]
    rows, batch, out = answer["rows"], list(batch_ids), []
    if set(answer) != {"rows"}:
        out.append("answer: must hold only rows")
    ids = [r.get("id") if isinstance(r, dict) else None for r in rows]
    known = [cid if isinstance(cid, str) and cid in batch else None for cid in ids]
    counts = collections.Counter(cid for cid in known if cid)
    if len(rows) != len(batch):
        out.append(f"answer: {len(rows)} row{'' if len(rows) == 1 else 's'} for {len(batch)} batch ids")
    for cid in batch:
        if counts[cid] == 0:
            out.append(f"{cid}: missing (the batch has it)")
        elif counts[cid] > 1:
            out.append(f"{cid}: appears {counts[cid]} times")
    for i, cid in enumerate(ids, 1):
        if cid is not None and known[i - 1] is None:
            out.append(f"row {i}: id is not a batch id")
    present = list(dict.fromkeys(cid for cid in known if cid))
    if present != [cid for cid in batch if cid in counts]:
        out.append(f"answer: rows not in the batch's order ({', '.join(batch)})")
    for i, row in enumerate(rows, 1):
        if not isinstance(row, dict):
            out.append(f"row {i}: must be an object")
            continue
        cid = known[i - 1]
        label = f"row {i}" if cid is None else cid if counts[cid] == 1 else f"{cid} (row {i})"
        if not isinstance(row.get("id"), str):
            out.append(f"{label}: id: must be text")
        out += _row(kind, label, row, (texts or {}).get(cid) if cid is not None else None)
    return out
