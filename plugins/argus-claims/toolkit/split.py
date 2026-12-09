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
{"id": "C-001", "children": ["span", "span", ...]}.

The check (check_children) is the code's, not the splitter's: 2 to 8 children; each a verbatim span of the parent
(whitespace-normalised) that starts and ends on word boundaries of it, or the parent's whole text; coverage.dropped finds no
number (counted with multiplicity), date, name, qualifier, negation, comparison, symbol, unit, time bound, fraction or
hedge of the parent that no child holds, and no word of the parent outside the joiners (and, but, or, ...) that the
children hold fewer times than the parent; and no child ends on a negation, qualifier, comparison, time bound, fraction or
hedge word ("dangling <word>"). A one-child answer is refused as "one fact". A split
that fails its check is not refused as an answer: the claim stays whole, checked as one, and the run records
"not split: <reason>" (claims.jsonl's row, split.json), for coverage exactly "not split: coverage <word>".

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
        if not isinstance(item, dict) or set(item) != {"id", "children"}:
            raise S.Refusal("SPLIT_INVALID", f"item {n} must be an object with exactly id and children")
        cid, kids = item["id"], item["children"]
        if not isinstance(cid, str) or cid not in wanted:
            raise S.Refusal("SPLIT_INVALID", f"item {n}: {cid!r} isn't a selected claim")
        if cid in answers:
            raise S.Refusal("SPLIT_INVALID", f"{cid} appears twice")
        if not isinstance(kids, list) or not all(isinstance(k, str) for k in kids):
            raise S.Refusal("SPLIT_INVALID", f"{cid}: children must be a list of texts ([] when the claim is one fact)")
        answers[cid] = kids
    missing = [cid for _s, ids in planned for cid in ids if cid not in answers]
    if missing:
        raise S.Refusal("SPLIT_INVALID", f"{missing[0]} is missing" + (f" (and {len(missing) - 1} more)" if len(missing) > 1 else ""))
    lines, split, kept = [], {}, {}
    for row in _rows(run):
        cid, kids = row["id"], answers[row["id"]]
        if not kids:
            lines.append(row)
            continue
        why = check_children(row["claim"], kids)
        if why is not None:
            kept[cid] = f"not split: {why}"
            lines.append({**row, "split": kept[cid]})
            continue
        ids = [f"{cid}.{n}" for n in range(1, len(kids) + 1)]
        split[cid] = ids
        lines.append({**row, "children": ids})
        for child_id, text in zip(ids, kids):
            child = {"id": child_id, "claim": CV.norm(text)}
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
