# SPDX-License-Identifier: Apache-2.0
"""The breaker: the second question the witness's answers get (step 11a), on the session door.

After `onedroid audit witness`, every claim the witness's judge answered for is asked once more, by another agent on
another model (agents/breaker.md):
- a yes (SUPPORTED): "list the facts in this claim and find one the evidence does not show";
- a can't tell (judged-silent, or CANNOT_WITNESS): the same, to name what is missing.
The agent sees the claim and the exact references the claim was graded with, nothing else, and has no tool but task.

    askback draw <run> [--header-only]   the claims to ask, on a new lease (leases/breaker.json); unit null: none to ask
    askback accept <run> <report.json>   the agent's answer, checked, into askback/breaker.jsonl and askback/history.jsonl

A claim is asked once per witness record: a new answer from the witness (the claim was asked again) is asked again.
Only EVIDENCED claims are asked: a yes on a contradiction says the contradiction holds, which is not this question.
"""
import json
import pathlib
import time

import session as S
import grade_tools as T

BREAKER_FORMAT = ("ARGUS-CLAIMS-BREAKER run={run} lease={lease}\n\n"
                  "## Run\npublisher: {publisher}\ndomain: {domain}\n\n{items}")
QUESTIONS = ("yes", "missing")
FOLDER = "askback"
RELAY = ("private", "breaker-report.json")
MAX_FACTS = 20
MAX_TEXT = 2000


def lease_path(run):
    return pathlib.Path(run) / "leases" / "breaker.json"


def _jsonl(path):
    """The objects of a JSONL file, in order; a line that isn't one is skipped. A missing file is none."""
    out = []
    try:
        text = pathlib.Path(path).read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return out
    for line in text.splitlines():
        try:
            value = json.loads(line)
        except (ValueError, RecursionError):
            continue
        if isinstance(value, dict):
            out.append(value)
    return out


def _by_id(path):
    return {row["id"]: row for row in _jsonl(path) if isinstance(row.get("id"), str)}


def asked_records(run):
    """The witness records the breaker has answered for."""
    return {row.get("record_id") for row in _jsonl(pathlib.Path(run) / FOLDER / "breaker.jsonl")}


def question(line):
    """ "yes", "missing", or None: what a judge.supports line of witness.jsonl is asked."""
    if line.get("outcome") == "SUPPORTED":
        return "yes"
    if line.get("outcome") == "CANNOT_WITNESS" or line.get("finding") == "judged-silent":
        return "missing"
    return None


def questions(run):
    """The claims to ask, in claims.jsonl's order: the latest answered judge.supports line of each claim (an earlier
    answer, marked superseded, is not the current one), when the claim is EVIDENCED and the record is not asked yet."""
    run = pathlib.Path(run)
    latest = {}
    for line in _jsonl(run / "witness.jsonl"):
        cid = line.get("claim_id")
        if (line.get("method") == "judge.supports" and isinstance(cid, str) and line.get("outcome")
                and not line.get("superseded") and line.get("record_id")):
            latest[cid] = line
    verdicts, prove, asked = _by_id(run / "verdicts.jsonl"), _by_id(run / "prove.jsonl"), asked_records(run)
    out = []
    for claim in _jsonl(run / "claims.jsonl"):
        cid = claim.get("id")
        line = latest.get(cid)
        q = question(line) if line else None
        if q is None or line["record_id"] in asked or verdicts.get(cid, {}).get("verdict") != "EVIDENCED":
            continue
        refs = [{"ref": r.get("ref"), "quote": r.get("quote")} for r in (prove.get(cid, {}).get("refs") or [])
                if isinstance(r, dict)]
        out.append({"id": cid, "claim": claim.get("claim"), "question": q, "record_id": line["record_id"],
                    "evidence": refs})
    return out


def task_text(run, token, items=None):
    """The breaker's whole task. draw prints it, and the task tool returns it, so both give the same bytes while the
    run's files are unchanged."""
    run = pathlib.Path(run)
    meta = S._meta(run)
    items = questions(run) if items is None else items
    body = "".join(json.dumps({k: item[k] for k in ("id", "claim", "question", "evidence")}, ensure_ascii=False) + "\n"
                   for item in items)
    return BREAKER_FORMAT.format(run=run.resolve(), lease=token, publisher=meta["publisher"], domain=meta["domain"],
                                 items=body)


def _witnessed(run):
    if not (pathlib.Path(run) / "witness.jsonl").is_file():
        raise S.Refusal("NOT_WITNESSED", "witness.jsonl is missing: run onedroid audit witness first")


def draw(run_arg):
    """The claims to ask, on a new lease, and the breaker's task; {"unit": null} when there is none to ask."""
    meta = S.preflight(run_arg)
    S.door(meta, "askback draw")
    run = pathlib.Path(run_arg)
    _witnessed(run)
    items = questions(run)
    if not items:
        return {"unit": None}
    with T._held(run, "session"):
        now = S._now()
        path = lease_path(run)
        old = S.read_lease(path)
        attempt = old["attempt"] + 1 if old is not None and isinstance(old.get("attempt"), int) else 1
        token, lease = S._new_lease("breaker", attempt, now)
        S.remove_relay(run.joinpath(*RELAY))
        S.write_lease(run, path, lease)  # a new draw replaces a live one: one breaker agent is ever current
    return {"unit": "breaker", "ids": [i["id"] for i in items], "lease": token, "task": task_text(run, token, items)}


def report(path):
    """The agent's answer as relayed: exactly one top-level JSON object whose only key is "rows"."""
    try:
        text = pathlib.Path(path).read_bytes().decode("utf-8")
    except (OSError, UnicodeDecodeError):
        raise S.Refusal("BREAKER_INVALID", "report: the file can't be read as UTF-8") from None
    found, decoder, i = [], json.JSONDecoder(), text.find("{")
    while i != -1:
        try:
            value, end = decoder.raw_decode(text, i)
        except (ValueError, RecursionError):
            i = text.find("{", i + 1)
            continue
        if isinstance(value, dict) and list(value) == ["rows"]:
            found.append(value)
        i = text.find("{", end)
    if len(found) != 1:
        raise S.Refusal("BREAKER_INVALID", 'report: the answer must hold exactly one JSON object whose only key is "rows"; '
                                           f"it holds {len(found)}")
    return found[0]


def _text(value, limit=MAX_TEXT):
    return isinstance(value, str) and value.strip() != "" and len(value) <= limit


def rows(value, items):
    """The answer's rows, checked against the drawn items, in their order. BREAKER_INVALID otherwise."""
    def bad(detail):
        return S.Refusal("BREAKER_INVALID", detail)
    if not isinstance(value.get("rows"), list):
        raise bad('the report must be {"rows": [{id, facts, not_shown, note}, ...]}')
    wanted, got = {i["id"]: i for i in items}, {}
    for n, row in enumerate(value["rows"], 1):
        if not isinstance(row, dict) or set(row) != {"id", "facts", "not_shown", "note"}:
            raise bad(f"row {n} must have exactly the keys id, facts, not_shown and note")
        cid = row["id"]
        if cid not in wanted:
            raise bad(f"row {n}: {cid!r} is not a claim of this task")
        if cid in got:
            raise bad(f"row {n}: {cid} is repeated")
        facts = row["facts"]
        if not isinstance(facts, list) or not facts or len(facts) > MAX_FACTS or not all(_text(f) for f in facts):
            raise bad(f"row {n}: facts must be a list of 1 to {MAX_FACTS} non-empty sentences")
        if row["not_shown"] is not None and row["not_shown"] not in facts:
            raise bad(f"row {n}: not_shown must be null or one of its facts, copied exactly")
        if not isinstance(row["note"], str) or len(row["note"]) > MAX_TEXT:
            raise bad(f"row {n}: note must be a sentence")
        got[cid] = row
    missing = [cid for cid in wanted if cid not in got]
    if missing:
        raise bad(f"{len(missing)} of {len(wanted)} claims have no row, the first {missing[0]}")
    return [got[i["id"]] for i in items]


def accept(run_arg, report_path):
    """The relayed answer, checked, appended to askback/breaker.jsonl and askback/history.jsonl; the lease removed."""
    meta = S.preflight(run_arg)
    S.door(meta, "askback accept")
    run = pathlib.Path(run_arg)
    _witnessed(run)
    value = report(report_path)
    path = lease_path(run)
    with T._held(run, "session"):
        if not S.live(S.read_lease(path), S._now()):
            raise S.Refusal("NOT_DRAWN", "no live breaker lease: run askback draw first")
        items = questions(run)
        checked = rows(value, items)
        at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(S._now()))
        answers, history = [], []
        for item, row in zip(items, checked):
            answers.append({"id": item["id"], "question": item["question"], "record_id": item["record_id"],
                            "facts": row["facts"], "not_shown": row["not_shown"], "note": row["note"], "at": at})
            history.append({"claim_id": item["id"], "at": at, "kind": "breaker", "question": item["question"],
                            "record_id": item["record_id"], "not_shown": row["not_shown"], "note": row["note"]})
        folder = run / FOLDER
        for name, lines in (("breaker.jsonl", answers), ("history.jsonl", history)):
            old = (folder / name).read_bytes() if (folder / name).is_file() else b""
            S._write(run, folder / name, old + "".join(json.dumps(x, ensure_ascii=False) + "\n" for x in lines).encode())
        if path.exists():
            path.unlink()
    return {"rows": len(answers), "red": sum(1 for a in answers if a["question"] == "yes" and a["not_shown"]),
            "missing": sum(1 for a in answers if a["question"] == "missing" and a["not_shown"])}
