# SPDX-License-Identifier: Apache-2.0
"""Rank, label and select the listed claims: the two steps between `list accept` and `check`.

    rank next RUN [--header-only]     the ranker's task line(s), one per shard, and rank/plan.json
    rank accept RUN ANSWERS.json      the rankers' answers, checked, into ranking.json
    select RUN --max N --importance high|medium|low | --from-settings
                                      the claims to check, into claims.jsonl and selection.json

Why. A page can list hundreds of claims, and checking, grading and publishing links for every one of them is more noise,
not more signal. The ranker reads ALL the listed claims and gives each an importance (high, medium, low) and a place in
one order. `select` keeps the claims at or above an importance floor, in that order, cut at a maximum: the smaller of the
two limits wins. From then on every later step (check, grade, holdout, gates, merge, and `onedroid audit witness`) reads
only the selection.

Not a fact: an opinion, a goal or a forecast (checkability N) is dropped in listed() below, the one place: the ranker never
sees it, ranking.json doesn't hold it, and claims.jsonl (the selection) can't. claims-all.jsonl keeps it for the reports.

Questions: the asker may have given up to MAX_QUESTIONS (`onedroid audit --questions FILE`). They are in RUN/questions.json
(rank next copies them there from the audit's settings file) and the ranker's task lists them, numbered from 1. The ranker
then also says, for each claim, which questions it answers ("answers", a list of numbers, in ranking.json: a field added to
each item, none renamed), judged from the claim and the page alone, before any check exists. A claim that answers a
question comes before every claim that answers none, taken in turns (the best claim of question 1, then of question 2, and
so on, then again), so that a small --max still keeps a claim for each question; `select` keeps it whatever its label. With no questions nothing changes: no "answers" key is asked for or written.
Pinned spans: a question that ends with ("<exact words>") pins those words (lister.pinned_spans). list next refuses a
run whose pinned span is on no saved page (PIN_NOT_ON_PAGE), list accept lists each pinned span as a claim of its own,
and `select` always selects every claim whose text is a pinned span, first, in rank order, whatever its label and
whatever --max says; --max cuts only the claims after them. With --max at the number of pins, exactly the pins are checked.

How the full list is kept, and why the gates still accept a selected run:
- `select` copies claims.jsonl, byte for byte, to claims-all.jsonl (once), then rewrites claims.jsonl with the selected
  claims only, in their original order and as the same lines, and writes selection.json last: it is the mark that a run
  is selected. Everything downstream reads claims.jsonl by that name, so prove.jsonl, disprove.jsonl and checks.jsonl
  are made for exactly the claims in it, and the gates' id checks (gate.py gate_claims, gate_same_ids) compare like with like.
- gates.py g5_lister reads claims-all.jsonl when it exists: its rate is rejects as a share of what the lister proposed,
  and the lister proposed the whole list, not the selection.
- A run is ranked and selected before it is checked. `rank next` and `select` refuse a run that has checks.jsonl.

Several shards: a list over SHARD_CLAIMS claims (or SHARD_CHARS characters of task) is cut, in claims.jsonl order, into
shards, and one ranker takes each. Each answer orders its own shard. `merge` gives one global order: first the label
(every high before every medium before every low, whatever order an answer listed them in), then, within a label, each
claim's relative position among its shard's claims of that label ((i + 0.5) / n), so the shards interleave in proportion
to their size; ties go to the earlier shard, then the earlier position. With one shard that is the ranker's own order.
Stdlib only.
"""
import json
import os
import pathlib
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import lister  # noqa: E402
import locate  # noqa: E402
import session as S  # noqa: E402
from lister import not_a_fact  # noqa: E402

LABELS = ("high", "medium", "low")
DEFAULT_MAX = 25
DEFAULT_IMPORTANCE = "high"
SHARD_CLAIMS = 300  # claims a ranker answers for: its answer is about 40 tokens a claim
SHARD_CHARS = 120000  # characters of task lines in a shard
WHY_MAX = 400
SHARD = re.compile(r"r[0-9]{3,}")  # a ranker's shard, as rank next names it
CLAIM_ID = re.compile(r"C-[0-9]{3,}")
RANKER_FORMAT = ("ARGUS-CLAIMS-RANKER run={run} shard={shard}\n\n"
                 "## Run\npublisher: {publisher}\ndomain: {domain}\n\n"
                 "{questions}## Claims\n{claims}")
ALL = "claims-all.jsonl"
MAX_QUESTIONS = 20
QUESTIONS_FILE = "questions.json"


# the list --------------------------------------------------------------------------------------------------

def _full_path(run):
    """The whole list: claims-all.jsonl once a run is selected, claims.jsonl before."""
    return run / ALL if (run / ALL).is_file() else run / "claims.jsonl"


def listed(run):
    """[(id, line, row)] of the claims to rank and check, in file order. THE one place a not-a-fact row is dropped: the
    ranker's task, the ranking's check and `select` all read the list through here, so none of them sees one, and claims.jsonl
    (the selection) can never hold one. claims-all.jsonl keeps them, for the reports' "Not a fact" section."""
    path = _full_path(run)
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        raise S.Refusal("NOT_LISTED", f"{path.name} is missing or isn't UTF-8: list the run first") from None
    out, seen = [], set()
    for n, line in enumerate(text.splitlines(), 1):
        if not line.strip():
            continue
        try:
            row = JL.loads(line)
        except (ValueError, RecursionError):
            row = None
        if not isinstance(row, dict) or not isinstance(row.get("id"), str) or not CLAIM_ID.fullmatch(row["id"]) \
                or not isinstance(row.get("claim"), str) or row["id"] in seen:
            raise S.Refusal("CLAIMS_BAD", f"{path.name} line {n} isn't a claim with a new id")
        seen.add(row["id"])
        if not not_a_fact(row):
            out.append((row["id"], line, row))
    if not out:
        raise S.Refusal("NO_CLAIMS", f"{path.name} lists no claims to check"
                                     + (" (only opinions, goals and forecasts)" if seen else ""))
    return out


def _page(row):
    sources = row.get("sources")
    first = sources[0] if isinstance(sources, list) and sources else None
    url = first.get("url") if isinstance(first, dict) else None
    return url if isinstance(url, str) else ""


def _checked_questions(value, where):
    """The questions, checked: a list of 1 to MAX_QUESTIONS lines of text, none blank. QUESTIONS_INVALID otherwise."""
    def bad(detail):
        return S.Refusal("QUESTIONS_INVALID", f"{where}: {detail}")
    if not isinstance(value, list) or not 1 <= len(value) <= MAX_QUESTIONS:
        raise bad(f"the questions must be a list of 1 to {MAX_QUESTIONS}")
    out = []
    for n, q in enumerate(value, 1):
        if not isinstance(q, str) or not q.strip() or "\n" in q or "\r" in q:
            raise bad(f"question {n} must be one line of text")
        try:
            q.encode("utf-8")
        except UnicodeEncodeError:
            raise bad(f"question {n} holds text UTF-8 can't encode (a lone surrogate)") from None
        out.append(q.strip())
    return out


def questions_of(run_arg):
    """The questions the asker gave this run, in the asker's order: RUN/questions.json when there is one (rank next wrote
    it, and a later step reads it from there), else "questions" in <runs folder>/<run id>.onedroid.json, which `onedroid
    audit --questions FILE` writes; [] when there are none. QUESTIONS_INVALID for a list that isn't one."""
    run = pathlib.Path(run_arg)
    path = run / QUESTIONS_FILE
    if path.is_file():
        try:
            value = JL.loads(path.read_text(encoding="utf-8"))["questions"]
        except (OSError, ValueError, KeyError, TypeError, RecursionError):
            raise S.Refusal("QUESTIONS_INVALID", f'{QUESTIONS_FILE} isn\'t {{"questions": [...]}}') from None
        return _checked_questions(value, QUESTIONS_FILE)
    run = run.resolve()
    settings = run.parent / f"{run.name}.onedroid.json"
    if not settings.is_file():
        return []
    try:
        data = JL.loads(settings.read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        raise S.Refusal("SETTINGS_INVALID", f"{settings.name} isn't JSON") from None
    if not isinstance(data, dict):
        raise S.Refusal("SETTINGS_INVALID", f"{settings.name} isn't a JSON object")
    if "questions" not in data:
        return []
    return _checked_questions(data["questions"], f"{settings.name} questions")


def _questions_block(questions):
    """What the ranker reads of the questions: numbered from 1, the numbers it names in "answers". Nothing without any."""
    if not questions:
        return ""
    return "## Questions\n" + "".join(f"{n}. {q}\n" for n, q in enumerate(questions, 1)) + "\n"


def _claim_line(row):
    """One claim as the ranker reads it: a JSON object, so no claim text can run into the next line."""
    return json.dumps({"id": row["id"], "kind": row.get("kind"), "checkability": row.get("checkability"),
                       "page": _page(row), "claim": row["claim"]}, ensure_ascii=False)


# rank next -------------------------------------------------------------------------------------------------

def _before(run, command, *, need_listed=True):
    """The refusals every rank and select command shares; returns run.json."""
    meta = S.preflight(run)
    S.door(meta, command)
    if need_listed and not (run / "claims.jsonl").is_file():
        raise S.Refusal("NOT_LISTED", "no claims.jsonl: list the run first")
    if (run / "selection.json").exists():
        raise S.Refusal("SELECTED", "selection.json exists: this run's claims are selected")
    if (run / "checks.jsonl").exists():
        raise S.Refusal("CHECKED", "checks.jsonl exists: claims are ranked and selected before they are checked")
    return meta


def rank_plan(run_arg):
    """(rank/plan.json's value, one {"shard", "task"} per shard). A read only: rank next writes plan.json from it, and
    the task tool answers a shard with it, so both give the same bytes."""
    run = pathlib.Path(run_arg)
    meta = S._meta(run)
    rows = listed(run)
    questions = questions_of(run)
    cut, current, size = [], [], 0
    for _cid, _line, row in rows:
        width = len(_claim_line(row)) + 1
        if current and (len(current) >= SHARD_CLAIMS or size + width > SHARD_CHARS):
            cut.append(current)
            current, size = [], 0
        current.append(row)
        size += width
    cut.append(current)
    plan, out = [], []
    for n, part in enumerate(cut, 1):
        shard = f"r{n:03d}"
        plan.append({"shard": shard, "ids": [r["id"] for r in part]})
        task = RANKER_FORMAT.format(run=run.resolve(), shard=shard, publisher=meta["publisher"],
                                    domain=meta["domain"], questions=_questions_block(questions),
                                    claims="\n".join(_claim_line(r) for r in part))
        out.append({"shard": shard, "task": task})
    # the questions are part of the plan: rank accept refuses answers made for other questions than rank next gave
    return ({"shards": plan, "questions": questions} if questions else {"shards": plan}), out


def rank_next(run_arg):
    """: one shard per SHARD_CLAIMS claims, rank/plan.json, and one line per shard."""
    run = pathlib.Path(run_arg)
    _before(run, "rank next")
    if (run / "ranking.json").exists():
        raise S.Refusal("RANKED", "ranking.json exists: this run is ranked")
    data, out = rank_plan(run)
    if data.get("questions") and not (run / QUESTIONS_FILE).exists():  # from here on the run folder holds them
        S._write(run, run / QUESTIONS_FILE,
                 (json.dumps({"questions": data["questions"]}, indent=1, ensure_ascii=False) + "\n").encode("utf-8"))
    S.remove_relay(run / "rank" / "answers.json")
    S._write(run, run / "rank" / "plan.json", (json.dumps(data, indent=1) + "\n").encode("utf-8"))
    return out


# rank accept -----------------------------------------------------------------------------------------------

def _answer_items(shard, answer, ids, asked=0):
    """The shard's ranking, checked: every id of the shard once, a label and a reason each, and, when `asked` questions
    were given, the numbers (1 to asked) of the questions each claim answers, as "answers". RANKING_INVALID otherwise.
    Returns (items, dropped). An item may carry a key the format has not ("kind_note": null, or "answers" when no
    question was asked): a ranker of a long shard sometimes adds one to a single item, and refusing the shard for it,
    on the first answer and on the retry, stopped a whole run (a-20261209T085355, 416 claims). Such a key is never read
    and never written to
    ranking.json; `dropped` counts them, so the run's line says it happened."""
    def bad(detail):
        return S.Refusal("RANKING_INVALID", f"{shard}: {detail}")
    if not isinstance(answer, dict) or set(answer) != {"ranking"} or not isinstance(answer["ranking"], list):
        raise bad('the answer must be {"ranking": [...]}, with no other key')
    keys = ["id", "importance", "why"] + (["answers"] if asked else [])
    items, seen, dropped = [], set(), 0
    for n, item in enumerate(answer["ranking"], 1):
        if not isinstance(item, dict):
            raise bad(f"item {n} must be an object with " + ", ".join(keys[:-1]) + " and " + keys[-1])
        lacking = [k for k in keys if k not in item]
        if lacking:
            raise bad(f"item {n} has no {', '.join(lacking)}: each item has " + ", ".join(keys[:-1]) + " and "
                      + keys[-1])
        dropped += len(set(item) - set(keys))
        cid, label, why = item["id"], item["importance"], item["why"]
        if not isinstance(cid, str):
            raise bad(f"item {n} has an id that isn't text")
        if cid not in ids:
            raise bad(f"{cid} isn't a claim of this shard")
        if cid in seen:
            raise bad(f"{cid} appears twice")
        if label not in LABELS:
            raise bad(f"{cid} has the importance {label!r}: it must be one of {', '.join(LABELS)}")
        if not isinstance(why, str) or not " ".join(why.split()):
            raise bad(f"{cid} has no reason")
        why = " ".join(why.split())
        if len(why) > WHY_MAX:
            raise bad(f"the reason of {cid} is over {WHY_MAX} characters: one sentence")
        row = {"id": cid, "importance": label, "why": why}
        if asked:
            nums = item["answers"]
            if not isinstance(nums, list) or any(isinstance(q, bool) or not isinstance(q, int) for q in nums):
                raise bad(f"{cid} has answers that isn't a list of question numbers")
            if len(set(nums)) != len(nums) or any(not 1 <= q <= asked for q in nums):
                raise bad(f"{cid} has answers {nums}: each is a different number from 1 to {asked}, "
                          f"the questions asked")
            row["answers"] = sorted(nums)
        seen.add(cid)
        items.append(row)
    missing = [cid for cid in ids if cid not in seen]
    if missing:
        raise bad(f"{missing[0]} is missing" + (f" (and {len(missing) - 1} more)" if len(missing) > 1 else ""))
    return items, dropped


def merge(shard_items):
    """One global order from each shard's own: see the module's text. shard_items = [[{id, importance, why[, answers]}, ...], ...].
    The base order is importance, then the shards interleaved. With questions the claims that answer one come first, taken
    in turns: the best not yet taken claim of question 1, then of question 2, and so on to the last question, then the
    same again, until none is left; a claim that answers several is taken once, at the first turn that picks it, and a
    question with nothing left is skipped. The claims that answer none follow, in the base order."""
    keyed = []
    for s, items in enumerate(shard_items):
        count = {label: sum(1 for i in items if i["importance"] == label) for label in LABELS}
        seen = dict.fromkeys(LABELS, 0)
        for item in items:
            label = item["importance"]
            keyed.append(((LABELS.index(label), (seen[label] + 0.5) / count[label], s, seen[label]), item))
            seen[label] += 1
    base = [item for _key, item in sorted(keyed, key=lambda k: k[0])]
    asked = max((q for item in base for q in (item.get("answers") or [])), default=0)
    if not asked:
        return base
    queues = [[n for n, item in enumerate(base) if q in (item.get("answers") or [])] for q in range(1, asked + 1)]
    taken = []
    done = set()
    while any(queues):
        for queue in queues:
            while queue and queue[0] in done:
                queue.pop(0)
            if queue:
                done.add(queue[0])
                taken.append(queue.pop(0))
    return [base[n] for n in taken] + [item for n, item in enumerate(base) if n not in done]


def rank_accept(run_arg, answers_path):
    """: the rankers' answers, checked and merged, into ranking.json. Returns the counts."""
    run = pathlib.Path(run_arg)
    _before(run, "rank accept")
    if (run / "ranking.json").exists():
        raise S.Refusal("RANKED", "ranking.json exists: this run is ranked")
    try:
        plan = JL.loads((run / "rank" / "plan.json").read_text(encoding="utf-8"))
        shards = [(s["shard"], s["ids"]) for s in plan["shards"]]
    except (OSError, ValueError, RecursionError, KeyError, TypeError):
        raise S.Refusal("NOT_PLANNED", "no rank/plan.json: run rank next first") from None
    if rank_plan(run)[0] != plan:
        raise S.Refusal("NOT_PLANNED", "the listed claims changed since rank next: run it again")
    value = S.read_file(answers_path, "ranking answers", "RANKING_INVALID")
    if not isinstance(value, dict):
        raise S.Refusal("RANKING_INVALID", "the answers: an object of each planned shard to its ranker's answer")
    missing = [s for s, _ids in shards if s not in value]
    if missing:
        raise S.Refusal("RANKING_INVALID", f"planned shard {missing[0]} has no answer")
    if set(value) - {s for s, _ids in shards}:
        raise S.Refusal("RANKING_INVALID", "an answer for a shard rank/plan.json doesn't plan")
    asked = len(plan.get("questions") or [])
    checked = [_answer_items(s, value[s], set(ids), asked) for s, ids in shards]
    merged = merge([items for items, _dropped in checked])
    dropped = sum(d for _items, d in checked)
    body = json.dumps({"ranking": merged}, indent=1, ensure_ascii=False) + "\n"
    try:
        data = body.encode("utf-8")
    except UnicodeEncodeError:
        raise S.Refusal("RANKING_INVALID", "an answer holds text UTF-8 can't encode (a lone surrogate)") from None
    S._write(run, run / "ranking.json", data)
    counts = {label: sum(1 for i in merged if i["importance"] == label) for label in LABELS}
    extra = {"answering": sum(1 for i in merged if i["answers"])} if asked else {}
    if dropped:
        extra["extra_keys_dropped"] = dropped
    return {"ranked": len(merged), "shards": len(shards), **counts, **extra}


# select ----------------------------------------------------------------------------------------------------

def settings_for(run_arg):
    """(max, importance) from <runs folder>/<run id>.onedroid.json, which `onedroid audit` writes; the defaults when the
    file or a key isn't there. SETTINGS_INVALID for a value that isn't a whole number of at least 1 or a label."""
    run = pathlib.Path(run_arg).resolve()
    path = run.parent / f"{run.name}.onedroid.json"
    if not path.is_file():
        return DEFAULT_MAX, DEFAULT_IMPORTANCE
    try:
        data = JL.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        raise S.Refusal("SETTINGS_INVALID", f"{path.name} isn't JSON") from None
    if not isinstance(data, dict):
        raise S.Refusal("SETTINGS_INVALID", f"{path.name} isn't a JSON object")
    return data.get("max", DEFAULT_MAX), data.get("importance", DEFAULT_IMPORTANCE)


def _read_ranking(run):
    try:
        value = JL.loads((run / "ranking.json").read_text(encoding="utf-8"))
        items = value["ranking"]
        if not all(isinstance(i, dict) and i.get("importance") in LABELS and isinstance(i.get("id"), str)
                   for i in items):
            raise ValueError
    except OSError:
        raise S.Refusal("NOT_RANKED", "no ranking.json: run rank next and rank accept first") from None
    except (ValueError, KeyError, TypeError, RecursionError):
        raise S.Refusal("RANKING_INVALID", "ranking.json isn't a ranking") from None
    return items


def select(run_arg, max_n, importance):
    """: the claims at or above the importance floor, in rank order, cut at max_n; the smaller limit wins. Writes
    claims-all.jsonl (once), claims.jsonl (the selection, in file order) and, last, selection.json. Returns selection.json's
    value."""
    run = pathlib.Path(run_arg)
    _before(run, "select")
    if isinstance(max_n, bool) or not isinstance(max_n, int) or max_n < 1:
        raise S.Refusal("SETTINGS_INVALID", f"max must be a whole number of at least 1, not {max_n!r}")
    if importance not in LABELS:
        raise S.Refusal("SETTINGS_INVALID", f"importance must be one of {', '.join(LABELS)}, not {importance!r}")
    ranking = _read_ranking(run)
    rows = listed(run)
    if sorted(r[0] for r in rows) != sorted(i["id"] for i in ranking) or len({i["id"] for i in ranking}) != len(ranking):
        raise S.Refusal("RANKING_INVALID", "ranking.json doesn't rank exactly the listed claims")
    floor = LABELS.index(importance)
    # a claim whose text is one of the asker's pinned spans is always selected, first, in rank order, whatever its label
    # and whatever --max says: they named those exact words (lister.pinned_spans; list accept lists each one). --max cuts
    # only the claims after them, so --max at the number of pins checks only the pins, and a smaller --max drops none.
    pins = {locate.norm_claim(s) for s in lister.pinned_spans(questions_of(run))}
    text_of = {cid: row["claim"] for cid, _line, row in rows}
    pinned = [i for i in ranking if pins and locate.norm_claim(text_of[i["id"]]) in pins]
    pinned_ids = {i["id"] for i in pinned}
    # a claim that answers one of the asker's questions is kept whatever its label: they asked for it
    eligible = [i for i in ranking if i["id"] not in pinned_ids and (i.get("answers")
                                                                     or LABELS.index(i["importance"]) <= floor)]
    chosen = pinned + eligible[:max(0, max_n - len(pinned))]
    if not chosen:
        counts = {label: sum(1 for i in ranking if i["importance"] == label) for label in LABELS}
        raise S.Refusal("NOTHING_SELECTED", f"no claim is labelled {importance} or higher (high {counts['high']}, "
                                            f"medium {counts['medium']}, low {counts['low']}); try a lower --importance")
    picked = {i["id"] for i in chosen}
    left = {label: sum(1 for i in ranking if i["importance"] == label and i["id"] not in picked) for label in LABELS}
    selection = {"max": max_n, "importance": importance, "listed": len(rows), "selected": [i["id"] for i in chosen],
                 "left_out": left}
    if not (run / ALL).is_file():
        S._write(run, run / ALL, (run / "claims.jsonl").read_bytes())
    S._write(run, run / "claims.jsonl", "".join(line + "\n" for cid, line, _row in rows if cid in picked).encode("utf-8"))
    S._write(run, run / "selection.json", (json.dumps(selection, indent=1) + "\n").encode("utf-8"))
    return selection
