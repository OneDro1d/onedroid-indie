# SPDX-License-Identifier: Apache-2.0
"""One fact per claim: step 4c, between `select` and `check`.

    split next RUN [--header-only]    the splitter's task line(s), one per shard, and split/plan.json
    split accept RUN ANSWERS.json     the splitters' answers, checked, into claims.jsonl and split.json

Why. A claim such as "Version 2 ships in March with 11 languages" says three things, and a prover that finds two of them
grades the whole sentence. So the selected claims are split, before they are checked, into one fact per row: each child is a
row `<id>.1`, `<id>.2`, ... with "parent": "<id>", its words a verbatim span of the parent's. The parent row stays in
claims.jsonl with "children": [...]; it is never checked, graded or sent to the witness (the readers of claims.jsonl take
the children instead: verdict.load_claims), and its verdict is computed from its children (verdict.parent_row).

Only selected claims are split (ranking saw the claim, not its children), so the cost is one splitter launch per shard of
selected claims. The splitter answers, for each claim: {"id": "C-001", "children": []} when the claim is one fact, else
{"id": "C-001", "head": "span", "children": ["span", "span", ...], "tail": "span"}, head and tail optional.

Head and tail. A verbatim span alone often loses the claim's subject: "Public records can be read and searched on the
Evidence site without an account" cut into "Public records can be read" / "searched on the Evidence site" / "without an
account" sent the witness "without an account", which it could only answer NOT_SUPPORTED (claims-verification, run
a-20261209T151333). Over 55 runs, 558 of 864 parts started after the claim's first words. So a part is composed: the head
(the claim's opening words: subject, verb) in front of a part that does not start where the claim starts, and the tail (the
claim's closing words: a modifier every part shares) after a part that does not end where the claim ends. The claim above is
head "Public records can be", parts "read" and "searched on the Evidence site", tail "without an account": "Public records
can be read without an account" and "Public records can be searched on the Evidence site without an account". A part row
keeps "claim" (composed: what is graded and witnessed), "part" (the span), and "head" / "tail" as given.

The check (check_split) is the code's, not the splitter's: 2 to 8 parts; each a verbatim span of the parent
(whitespace-normalised) that starts and ends on word boundaries of it, never the parent's whole text; the head the parent's
opening words, the tail its closing words; coverage.dropped over head + parts + tail finds no number (counted with
multiplicity), date, name, qualifier, negation, comparison, symbol, unit, time bound, fraction or hedge of the parent that
none holds, and no word of the parent outside the joiners (and, but, or, ...) that they hold fewer times than the parent;
no "or" cut; no composed part ends on a negation, qualifier, comparison, time bound, fraction or hedge word ("dangling
<word>"); a head whenever a part starts after the claim's first word ("no head"); no part that takes the head opens with a
modifier ("modifier part <word>": coverage.MODIFIERS, the tail's job); no two composed parts, or one and the claim, with
the same words ("duplicate part"). A one-part answer is refused as "one part". A split that fails its check is not refused
as an answer: the claim stays whole, checked as one, and the run records "not split: <reason>" (claims.jsonl's row,
split.json), for coverage exactly "not split: coverage <word>".

The limit: the code checks words and their places, not grammar. It proves the head is the claim's own opening words and
that every part is composed from the claim's words in the claim's order; it cannot prove the head is the subject, that a
shared modifier was given as the tail, or that a composed part reads as a sentence. A modifier that opens with another word
("for free", "in 11 languages") and is given as a part, not as the tail, composes after the head unchecked.

split.json is written last: it is the mark that a run is split. Stdlib only.
"""
import json
import os
import pathlib
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import coverage as CV  # noqa: E402
import session as S  # noqa: E402

SHARD_CLAIMS = 100  # claims a splitter answers for
SHARD_CHARS = 120000
SHARD = re.compile(r"p[0-9]{3,}")  # a splitter's shard, as split next names it
MIN_CHILDREN, MAX_CHILDREN = 2, CV.MAX_CHILDREN
SPLITTER_FORMAT = ("ARGUS-CLAIMS-SPLITTER run={run} shard={shard}\n\n"
                   "## Run\npublisher: {publisher}\ndomain: {domain}\n\n"
                   "## Claims\n{claims}")
MARK = "split.json"


def check_children(parent, children, verbatim=True):
    """None when `children` is a good split of the claim text `parent`, else the reason it is not (no "not split: "
    in front). verbatim=False is the reviser's check: its facts are its own sentences, so only the count and coverage."""
    if len(children) == 1:
        return "one part"
    if not MIN_CHILDREN <= len(children) <= MAX_CHILDREN:
        return f"{len(children)} children (a split has {MIN_CHILDREN} to {MAX_CHILDREN})"
    if verbatim and not all(CV.is_span(parent, child) for child in children):
        return "a child is not a span of the claim"
    word = CV.dropped(parent, children, verbatim)
    if word is not None:
        return f"coverage {word}"
    if CV.cut_at_or(parent, children, verbatim) is not None:
        return "cut at or"
    word = CV.dangling(children, parent if verbatim else None)
    if word is not None:
        return f"dangling {word}"
    return None


_EDGE = re.compile(r"[\s,;:]+|(?<![^\W_])(?:%s)(?![^\W_])" % "|".join(CV.EDGE_JOINERS), re.I)


def _trim(text, lead):
    """`text` without the joiners (and, but) and the , ; : at its start (lead=True) or its end, where a head or a tail is
    joined to it."""
    text = CV.norm(text)
    while True:
        m = _EDGE.match(text) if lead else next((m for m in _EDGE.finditer(text) if m.end() == len(text)), None)
        if not m or not m.group(0):
            return text.strip()
        text = text[m.end():] if lead else text[:m.start()]


def _overlap(before, after):
    """The longest run of whitespace tokens that ends the text `before` and starts the text `after`, case and the
    punctuation at a token's ends aside, joined by spaces, else "". A token is what the claim writes between spaces, so
    "on-premise" never holds "on" (CV.words would cut it in two)."""
    low_b, low_a = ([t.strip(".,;:!?\"'()").lower() for t in x.split()] for x in (before, after))
    for k in range(min(len(low_b), len(low_a)), 0, -1):
        if low_b[-k:] == low_a[:k]:
            return " ".join(after.split()[:k])
    return ""


def compose(parent, part, head="", tail=""):
    """The claim a part states: the head in front of it unless it starts where the claim starts, the tail after it unless
    it ends where the claim ends, whitespace normalised."""
    text = CV.norm(part)
    if head and not CV.at_start(parent, part):
        text = _trim(head, False) + " " + _trim(text, True)
    if tail and not CV.at_end(parent, part):
        text = _trim(text, False) + " " + _trim(tail, True)
    return CV.norm(text)


def check_split(parent, parts, head="", tail=""):
    """(None, the composed parts) when `parts` with `head` and `tail` is a good split of the claim text `parent`, else
    (the reason it is not, None), with no "not split: " in front. In order:
    the count (2 to 8, "one part"); each part a span of the claim; the head the claim's opening words (else "no head")
    and the tail its closing words ("tail not at the end"); coverage over head + parts + tail; "cut at or" over them and
    over the composed parts; "dangling" on where each composed part ends (the tail, or the part when no tail follows
    it); "no head" when a part does not start where the claim starts and there is no head; "part inside the head";
    "modifier part <word>" when a part that takes the head opens with a MODIFIERS word; "head overlaps part <words>"
    when the words that end the head also start the part, and "tail overlaps part <words>" when the words that end the
    part also start the tail (composed, they would be said twice); "a part says nothing" when only joiners are left of
    it; "duplicate part" when two composed parts, or one and the whole claim, say the same words."""
    head, tail = CV.norm(head), CV.norm(tail)
    if len(parts) == 1:
        return "one part", None
    if not MIN_CHILDREN <= len(parts) <= MAX_CHILDREN:
        return f"{len(parts)} children (a split has {MIN_CHILDREN} to {MAX_CHILDREN})", None
    if not all(CV.is_span(parent, p) for p in parts):
        return "a child is not a span of the claim", None
    if head and not (CV.is_span(parent, head) and CV.at_start(parent, head)):
        return "no head", None  # a head that is not the claim's opening words is no head ("can be" mid-claim)
    if tail and not (CV.is_span(parent, tail) and CV.at_end(parent, tail)):
        return "tail not at the end", None
    given = ([head] if head else []) + list(parts) + ([tail] if tail else [])
    word = CV.dropped(parent, given, True)
    if word is not None:
        return f"coverage {word}", None
    if CV.cut_at_or(parent, given, True) is not None:
        return "cut at or", None
    word = CV.dangling([tail if tail and not CV.at_end(parent, p) else p for p in parts], parent)
    if word is not None:
        return f"dangling {word}", None
    takes_head = [not CV.at_start(parent, p) for p in parts]
    if any(takes_head) and not head:
        return "no head", None
    for p, takes in zip(parts, takes_head):
        if not takes and head and len(CV.words(p)) < len(CV.words(head)):
            return "part inside the head", None
        if takes:
            word = CV.opens_with_modifier(_trim(p, True))
            if word is not None:
                return f"modifier part {word}", None
            same = _overlap(_trim(head, False), _trim(p, True))
            if same:  # "Indie runs on" + "and on macOS" would say "on" twice; never merged, a real repeat would hide
                return f"head overlaps part {same}", None
        if tail and not CV.at_end(parent, p):
            same = _overlap(_trim(p, False), _trim(tail, True))
            if same:
                return f"tail overlaps part {same}", None
        if not CV.words(_trim(p, True)):
            return "a part says nothing", None
    composed = [compose(parent, p, head, tail) for p in parts]
    if CV.cut_at_or(parent, composed, True) is not None:
        return "cut at or", None
    keys = [tuple(w.lower() for w in CV.words(c)) for c in composed]
    if len(set(keys)) < len(keys) or tuple(w.lower() for w in CV.words(parent)) in keys:
        return "duplicate part", None
    return None, composed


def _claim_line(row):
    return json.dumps({"id": row["id"], "kind": row.get("kind"), "claim": row["claim"]}, ensure_ascii=False)


def _rows(run):
    path = run / "claims.jsonl"
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeDecodeError):
        raise S.Refusal("NOT_LISTED", "claims.jsonl is missing or isn't UTF-8: list the run first") from None
    out = []
    for n, line in enumerate(lines, 1):
        if not line.strip():
            continue
        try:
            row = JL.loads(line)
        except (ValueError, RecursionError):
            row = None
        if not isinstance(row, dict) or not isinstance(row.get("id"), str) or not isinstance(row.get("claim"), str):
            raise S.Refusal("CLAIMS_BAD", f"claims.jsonl line {n} isn't a claim")
        out.append(row)
    if not out:
        raise S.Refusal("NO_CLAIMS", "claims.jsonl lists no claims")
    return out


def _before(run, command):
    meta = S.preflight(run)
    S.door(meta, command)
    if not (run / "claims.jsonl").is_file():
        raise S.Refusal("NOT_LISTED", "no claims.jsonl: list the run first")
    if not (run / "selection.json").is_file():
        raise S.Refusal("NOT_SELECTED", "no selection.json: claims are split after select")
    if (run / "checks.jsonl").exists():
        raise S.Refusal("CHECKED", "checks.jsonl exists: claims are split before they are checked")
    if (run / MARK).exists():
        raise S.Refusal("SPLIT", f"{MARK} exists: this run's claims are split")
    return meta


def split_plan(run_arg):
    """(split/plan.json's value, one {"shard", "task"} per shard). A read only: split next writes plan.json from it and the
    task tool answers a shard with it, so both give the same bytes."""
    run = pathlib.Path(run_arg)
    meta = S._meta(run)
    cut, current, size = [], [], 0
    for row in _rows(run):
        width = len(_claim_line(row)) + 1
        if current and (len(current) >= SHARD_CLAIMS or size + width > SHARD_CHARS):
            cut.append(current)
            current, size = [], 0
        current.append(row)
        size += width
    cut.append(current)
    plan, out = [], []
    for n, part in enumerate(cut, 1):
        shard = f"p{n:03d}"
        plan.append({"shard": shard, "ids": [r["id"] for r in part]})
        task = SPLITTER_FORMAT.format(run=run.resolve(), shard=shard, publisher=meta["publisher"], domain=meta["domain"],
                                      claims="\n".join(_claim_line(r) for r in part))
        out.append({"shard": shard, "task": task})
    return {"shards": plan}, out


def split_next(run_arg):
    """: one shard per SHARD_CLAIMS claims, split/plan.json, and one line per shard."""
    run = pathlib.Path(run_arg)
    _before(run, "split next")
    data, out = split_plan(run)
    S.remove_relay(run / "split" / "answers.json")
    S._write(run, run / "split" / "plan.json", (json.dumps(data, indent=1) + "\n").encode("utf-8"))
    return out


def _items(value, planned):
    """The answers as one list of {"id", "children"}: {shard: {"splits": [...]}} for every planned shard, or one {"splits":
    [...]} or one bare list for the whole run. SPLIT_INVALID otherwise."""
    def bad(detail):
        return S.Refusal("SPLIT_INVALID", detail)
    if isinstance(value, list):
        items = value
    elif isinstance(value, dict) and set(value) == {"splits"}:
        items = value["splits"]
    elif isinstance(value, dict):
        missing = [s for s, _ids in planned if s not in value]
        if missing:
            raise bad(f"planned shard {missing[0]} has no answer")
        if set(value) - {s for s, _ids in planned}:
            raise bad("an answer for a shard split/plan.json doesn't plan")
        items = []
        for s, _ids in planned:
            given = value[s]
            if isinstance(given, list):
                items += given
            elif isinstance(given, dict) and set(given) == {"splits"} and isinstance(given["splits"], list):
                items += given["splits"]
            else:
                raise bad(f'{s}: the answer must be {{"splits": [...]}}, with no other key')
    else:
        raise bad("the answers: an object of each planned shard to its splitter's answer")
    if not isinstance(items, list):
        raise bad('the answer must be {"splits": [...]}')
    return items


def split_accept(run_arg, answers_path):
    """: the splitters' answers, checked, into claims.jsonl and, last, split.json. Returns the counts."""
    run = pathlib.Path(run_arg)
    _before(run, "split accept")
    try:
        plan = JL.loads((run / "split" / "plan.json").read_text(encoding="utf-8"))
        planned = [(s["shard"], s["ids"]) for s in plan["shards"]]
    except (OSError, ValueError, RecursionError, KeyError, TypeError):
        raise S.Refusal("NOT_PLANNED", "no split/plan.json: run split next first") from None
    if split_plan(run)[0] != plan:
        raise S.Refusal("NOT_PLANNED", "the selected claims changed since split next: run it again")
    value = S.read_file(answers_path, "split answers", "SPLIT_INVALID")
    wanted = {cid for _s, ids in planned for cid in ids}
    answers = {}
    for n, item in enumerate(_items(value, planned), 1):
        if not isinstance(item, dict) or not {"id", "children"} <= set(item) <= {"id", "children", "head", "tail"}:
            raise S.Refusal("SPLIT_INVALID", f"item {n} must be an object with id and children, and head and tail if given")
        cid, kids = item["id"], item["children"]
        if not isinstance(cid, str) or cid not in wanted:
            raise S.Refusal("SPLIT_INVALID", f"item {n}: {cid!r} isn't a selected claim")
        if cid in answers:
            raise S.Refusal("SPLIT_INVALID", f"{cid} appears twice")
        if not isinstance(kids, list) or not all(isinstance(k, str) for k in kids):
            raise S.Refusal("SPLIT_INVALID", f"{cid}: children must be a list of texts ([] when the claim is one part)")
        if not all(isinstance(item.get(k, ""), str) for k in ("head", "tail")):
            raise S.Refusal("SPLIT_INVALID", f"{cid}: head and tail must be texts")
        answers[cid] = (kids, CV.norm(item.get("head", "")), CV.norm(item.get("tail", "")))
    missing = [cid for _s, ids in planned for cid in ids if cid not in answers]
    if missing:
        raise S.Refusal("SPLIT_INVALID", f"{missing[0]} is missing" + (f" (and {len(missing) - 1} more)" if len(missing) > 1 else ""))
    lines, split, kept = [], {}, {}
    for row in _rows(run):
        cid, (kids, head, tail) = row["id"], answers[row["id"]]
        if not kids:
            lines.append(row)
            continue
        why, composed = check_split(row["claim"], kids, head, tail)
        if why is not None:
            kept[cid] = f"not split: {why}"
            lines.append({**row, "split": kept[cid]})
            continue
        ids = [f"{cid}.{n}" for n in range(1, len(kids) + 1)]
        split[cid] = ids
        lines.append({**row, "children": ids})
        for child_id, text, claim in zip(ids, kids, composed):
            # "claim" is what the part states, and what is graded and sent to the witness; "part" is the splitter's
            # verbatim span, and "head" / "tail" as given, so the claim can be composed again from the record
            child = {"id": child_id, "claim": claim, "part": CV.norm(text)}
            if head:
                child["head"] = head
            if tail:
                child["tail"] = tail
            for key in ("kind", "checkability", "status", "sources"):
                if key in row:
                    child[key] = row[key]
            child["parent"] = cid
            lines.append(child)
    body = "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in lines)
    try:
        data = body.encode("utf-8")
    except UnicodeEncodeError:
        raise S.Refusal("SPLIT_INVALID", "an answer holds text UTF-8 can't encode (a lone surrogate)") from None
    S._write(run, run / "claims.jsonl", data)
    S._write(run, run / MARK, (json.dumps({"split": split, "not_split": kept}, indent=1, ensure_ascii=False) + "\n").encode("utf-8"))
    # "facts" is the parts of the split claims only; "checked" is every row that is graded, the parts and the claims that
    # stayed whole: the report's "N parts and claims checked" (merge_run.report). A run narrated from "facts" told the
    # person 16 checkable parts where the report said 19 (claims-verification, run a-20261208T232011).
    return {"claims": len(wanted), "split": len(split), "facts": sum(len(v) for v in split.values()),
            "not_split": len(kept), "checked": sum(1 for r in lines if "children" not in r)}
