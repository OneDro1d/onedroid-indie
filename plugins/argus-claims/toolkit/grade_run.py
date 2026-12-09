# SPDX-License-Identifier: Apache-2.0
"""A whole run's grading ("slice 3b, the run").

    grade_run(run_dir, *, transport, budget_usd, fetcher=None, in_flight=8, limit=None) -> RunOutcome

Grades every claim in both passes through slice 3a's grade_batch and writes prove.jsonl and disprove.jsonl. The model
is reached only through the transport it is handed (slice 3c adds the real one and the command line). The run folder is
the interface :
- grade/<pass>/<unit>.json, one ledger per unit, is how a later stage run resumes: a unit with rows is never sent again,
  a split unit is done through its halves, attempt numbers go on, and an ending that fails the run fails it again
  before anything is sent. An attempt is entered `started` before its first call.
- model-calls.jsonl gets every call's record (with run_id and created_at), appended when the attempt ends.
- private/<pass>/<unit>-a<attempt>.json holds the attempt's conversation; it is never published.
- The pass files are written only when every unit of both passes has rows, so a pass file is always complete.
The first unit still to grade goes alone, and the rest start on its first streamed event, so they read the cache entry
it writes. Spend is the sum of model-calls.jsonl's costs; no attempt starts at or past the budget. One stage run holds
a run folder at a time. Stdlib only.
"""
import collections
import dataclasses
import datetime
import json
import logging
import math
import os
import pathlib

import re
import sys
import threading

try:
    import fcntl
except ImportError:  # pragma: no cover - not on Linux
    fcntl = None

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402
import check_blocks as B  # noqa: E402
import corpus as C  # noqa: E402
import grade_loop as LOOP  # noqa: E402
import grade_request as R  # noqa: E402
import grade_tools as T  # noqa: E402

LOG = logging.getLogger("argus_claims.grade_run")
KINDS = R.KINDS
OUTCOMES = frozenset({"started", "ok", "incomplete", "refused", "split", "error", "key"})
LEDGER_KEYS = frozenset({"unit", "ids", "attempts", "rows", "g3", "into"})
MODEL_ERRORS = ("STOP_REASON", "EMPTY_ANSWER", "LEASE_EXPIRED")  # model behaviour, not the transport: one new
# attempt. LEASE_EXPIRED is the session door's : a grader that stopped calling tools; the API door never
# writes it, so its behaviour is unchanged
RANKS = ("key", "permanent", "incomplete", "budget", "retry")  # when several causes stop a run, the first wins
PERMANENT_CODES = ("INVALID_REQUEST", "NOT_FOUND", "REQUEST_TOO_LARGE", "BILLING")  # 3c-14: a retry can't fix them
CORPUS_LIMIT = 600000  # tokens (D-23, 3c-10)
WHY = {"PASS_INCOMPLETE": "VR-04 after the retry", "TURN_LIMIT": "over its turn limit",
       "CLAUDE_CODE_TOO_OLD": "a Claude Code older than 2.1.271 or of unknown version"}  # session.CLAUDE_CODE_MIN;
# every incomplete code the toolkit writes has words here and in the Go side's ledgerWhy (test_grade_run, auditcmd_test)
TOKEN = re.compile(r"[A-Za-z0-9._-]{8,128}")  # a regrade token, as `onedroid audit resume --regrade-ended` mints it
CODE = re.compile(r"[A-Z][A-Z0-9_]{0,63}")  # a transport code as text; anything else is TRANSPORT_ERROR


@dataclasses.dataclass
class RunOutcome:
    status: str  # done, failed, retry
    code: str = None
    detail: str = None  # one sentence; never the model's text or a secret
    spent_usd: float = 0.0
    counts: dict = dataclasses.field(default_factory=dict)


def _now():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _number(value):
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def _costs(records):
    """(the sum of the finite costs, whether any cost isn't finite). Not a number counts 0; a number that isn't finite
    (a NaN) makes spend unbounded, so it can never keep a run under its budget, while the sum stays a number the Go
    service can store."""
    total, unbounded = 0.0, False
    for rec in records:
        value = rec.get("cost_usd") if isinstance(rec, dict) else None
        if _number(value):
            if math.isfinite(value):
                total += value
            else:
                unbounded = True
    return total, unbounded


def _dump(obj):
    """One line of JSON as UTF-8, with no ASCII escaping, unless the text holds what UTF-8 can't (a lone surrogate the
    model wrote): then JSON's own escapes, which read back to the same text."""
    text = json.dumps(obj, ensure_ascii=False)
    try:
        return text.encode("utf-8")
    except UnicodeEncodeError:
        return json.dumps(obj).encode("utf-8")


def _drop_torn(path):
    """Truncate a last line that has no newline (a write cut short). Called with the model-calls lock held."""
    data = path.read_bytes()
    if data and not data.endswith(b"\n"):
        keep = data.rfind(b"\n") + 1
        LOG.warning("model-calls.jsonl: dropped a torn last line of %d bytes", len(data) - keep)
        with open(path, "r+b") as fh:
            fh.truncate(keep)


def _mend_calls(run):
    """A kill mid-append leaves a last line without its newline: drop that fragment, so the file reads and the next
    append starts a line of its own. Called with the stage lock held."""
    path = run / "model-calls.jsonl"
    if not path.is_file():
        return
    with T._held(run, "model-calls"):
        _drop_torn(path)


def _spent(run):
    """(spend, unbounded) over model-calls.jsonl: every attempt of every stage run so far. A torn last line (no
    newline yet) is skipped: it belongs to a write still going on, or to a kill that the next stage run mends."""
    path = run / "model-calls.jsonl"
    if not path.is_file():
        return 0.0, False
    text = path.read_text(encoding="utf-8")
    if text and not text.endswith("\n"):
        text = text[:text.rfind("\n") + 1]
    return _costs(JL.loads(line) for line in text.splitlines() if line.strip())


def _span(ids):
    return ids[0] if len(ids) == 1 else f"{ids[0]} to {ids[-1]}"


def _halves(ids):
    cut = (len(ids) + 1) // 2
    return ids[:cut], ids[cut:]


def _order(kind, unit):
    """Pass order, then unit order (b002 < b002.1 < b002.2 < b003), so a choice between causes is the same whichever
    thread got there first."""
    if kind is None:
        return (len(KINDS), ())
    return (KINDS.index(kind), tuple(int(p) for p in unit[1:].split(".")))


def _models(meta):
    models = meta.get("models", {})
    if not isinstance(models, dict):
        raise ValueError("run.json models must map a pass to {model, effort}")
    out = {}
    for kind in KINDS:
        given = models.get(kind) or {}
        if not isinstance(given, dict):
            raise ValueError(f"run.json models.{kind} must be {{model, effort}}")
        model, effort = given.get("model", R.MODEL), given.get("effort", R.EFFORT)
        if not isinstance(model, str) or not model or not isinstance(effort, str) or not effort:
            raise ValueError(f"run.json models.{kind} needs a model and an effort as text")
        out[kind] = (model, effort)
    return out


def _blocks(run, ids):
    try:
        text = (run / "checks.jsonl").read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        raise ValueError("checks.jsonl is missing or isn't UTF-8") from None
    blocks = B.blocks([JL.loads(line) for line in text.splitlines() if line.strip()])
    missing = [cid for cid in ids if cid not in blocks]
    if missing:
        raise ValueError(f"{missing[0]} has no checks.jsonl row (the check stage writes one per claim)")
    return blocks


def _attempt_ok(a):
    # "followed_up": true only on an `ok` ending after the session door's follow-up (amended 26 Nov)
    # "superseded": the regrade token (`onedroid audit resume --regrade-ended`) that set the attempt aside; never a
    # started attempt. The attempt stays in the ledger as history; _ending ignores it.
    return (isinstance(a, dict) and set(a) <= {"attempt", "outcome", "code", "followed_up", "superseded"}
            and ("superseded" not in a or (isinstance(a["superseded"], str) and TOKEN.fullmatch(a["superseded"])
                                           and a["outcome"] != "started"))
            and {"attempt", "outcome"} <= set(a)
            and _number(a["attempt"]) and isinstance(a["attempt"], int) and a["attempt"] >= 1
            and a["outcome"] in OUTCOMES and isinstance(a.get("code", ""), str)
            and ("followed_up" not in a or (a["followed_up"] is True and a["outcome"] == "ok")))


def _rows_ok(rows, ids):
    """Stored rows are the unit's own: one object per id, in order. VR-04 isn't run again: it accepted them when they
    were stored, a newer toolkit may be stricter mid-run, and the gates judge every row (review 12, round 2)."""
    return (isinstance(rows, list) and all(isinstance(r, dict) for r in rows)
            and [r.get("id") for r in rows] == list(ids))


def _g3_ok(g3, ids):
    return isinstance(g3, dict) and all(k in ids and isinstance(v, list) and v and all(isinstance(x, str) for x in v)
                                        for k, v in g3.items())


def _read_ledger(path, kind, unit, ids):
    """The unit's ledger, or a new one. A broken ledger is a broken run folder: ValueError, before anything is sent."""
    if not path.exists():
        return {"unit": unit, "ids": list(ids), "attempts": []}
    data = JL.loads(path.read_text(encoding="utf-8"))
    ok = (isinstance(data, dict) and set(data) <= LEDGER_KEYS and {"unit", "ids", "attempts"} <= set(data)
          and data["unit"] == unit and data["ids"] == list(ids) and isinstance(data["attempts"], list)
          and all(_attempt_ok(a) for a in data["attempts"])
          and ("rows" not in data or _rows_ok(data["rows"], ids))
          and ("g3" not in data or ("rows" in data and _g3_ok(data["g3"], ids)))
          and not ("rows" in data and "into" in data)
          and ("into" not in data or (len(ids) > 1 and data["into"] == [f"{unit}.1", f"{unit}.2"])))
    if not ok:
        raise ValueError(f"grade/{kind}/{path.name} is broken: not a ledger for {unit}")
    return data


def _ledger_path(run, kind, unit):
    return pathlib.Path(run) / "grade" / kind / f"{unit}.json"


def _save_ledger(run, kind, unit, ledger):
    path = _ledger_path(run, kind, unit)
    path.parent.mkdir(parents=True, exist_ok=True)
    T._write(pathlib.Path(run), path, _dump(ledger) + b"\n")


def units(run, ids):
    """{(pass, unit): ledger} for every unit of both passes: pass order, then unit order, a split unit followed by its
    halves. A ledger that's broken, or a file under grade/ that's no unit's ledger, is ValueError. A split saved by an
    older stage without its halves gets them (and is saved). Each unit's ending is _ending(ledger, ledger["ids"]); a
    unit with rows, or one split into halves, has none to look at. Nothing is scheduled ."""
    run = pathlib.Path(run)
    ledgers = {}

    def walk(kind, unit, unit_ids):
        ledger = ledgers[(kind, unit)] = _read_ledger(_ledger_path(run, kind, unit), kind, unit, unit_ids)
        if "rows" in ledger:
            return
        if "into" not in ledger and len(unit_ids) > 1 and any(a["outcome"] == "split" for a in ledger["attempts"]):
            ledger["into"] = [f"{unit}.1", f"{unit}.2"]  # a split saved by an older stage without its halves
            _save_ledger(run, kind, unit, ledger)
        if "into" in ledger:
            for name, half in zip(ledger["into"], _halves(unit_ids)):
                walk(kind, name, half)

    for kind in KINDS:
        for k, batch in enumerate(R.batches(ids), 1):
            walk(kind, f"b{k:03d}", batch)
    grade = run / "grade"
    if grade.exists():
        for entry in grade.iterdir():
            if entry.name not in KINDS or not entry.is_dir():
                raise ValueError(f"grade/{entry.name} isn't a pass's folder of ledgers")
            for file in entry.iterdir():
                if file.name.startswith("."):  # a hidden file is no ledger (NFS leaves .nfsXXXX behind)
                    continue
                unit = file.name[:-5] if file.name.endswith(".json") else None
                if (entry.name, unit) not in ledgers or not file.is_file():
                    raise ValueError(f"grade/{entry.name}/{file.name} is no unit's ledger in this run")
    return ledgers


def write_pass_files(run, ids, ledgers):
    """prove.jsonl and disprove.jsonl from the units' stored rows, in claims order, each written whole."""
    run = pathlib.Path(run)
    for kind in KINDS:
        by_id = {}
        for (k, _unit), ledger in ledgers.items():
            if k == kind and "rows" in ledger:
                for row in ledger["rows"]:
                    by_id[row["id"]] = row
        if sorted(by_id) != sorted(ids):  # pragma: no cover - the units partition the claims
            raise ValueError(f"{kind}: the stored rows don't cover the claims")
        T._write(run, run / f"{kind}.jsonl", b"".join(_dump(by_id[cid]) + b"\n" for cid in ids))


def _call_key(rec):
    """A record's (pass, unit, attempt, turn), or None when it can't be one (a hand-edited row)."""
    key = tuple(rec.get(k) for k in ("pass", "unit", "attempt", "turn")) if isinstance(rec, dict) else None
    try:
        hash(key)
    except TypeError:
        return None
    return key


def _call_keys(run):
    """Every (pass, unit, attempt, turn) model-calls.jsonl holds; a torn or unreadable line counts for nothing."""
    path = run / "model-calls.jsonl"
    keys = set()
    if path.is_file():
        for line in path.read_bytes().split(b"\n"):
            try:
                key = _call_key(JL.loads(line.decode("utf-8")))
            except (ValueError, RecursionError):
                continue
            if key is not None:
                keys.add(key)
    return keys


def append_calls(run, run_id, rows, once=False):
    """Append model-calls.jsonl records, run_id and created_at added, under the model-calls lock. With once=True (the
    session door), under that same lock, a torn last line is dropped first (as _mend_calls drops it before an API stage
    run; review 15 round 3 #01), and a row whose (pass, unit, attempt, turn) the file already holds isn't appended
    again: a fault after the append and before the ending leaves the attempt started, and the next accept or expiry
    must not count those tokens twice (review 15 round 2 #01)."""
    if not rows:
        return
    run = pathlib.Path(run)
    stamp = _now()
    with T._held(run, "model-calls"):
        if once:
            if (run / "model-calls.jsonl").is_file():  # the session door appends at any time: a torn last line is
                _drop_torn(run / "model-calls.jsonl")  # dropped first, or this row would join it (review 15 round 3)
            seen, fresh = _call_keys(run), []
            for rec in rows:
                key = _call_key(rec)
                if key is not None and key in seen:
                    continue
                seen.add(key)
                fresh.append(rec)
            rows = fresh
        data = b"".join(_dump(dict(rec, run_id=run_id, created_at=stamp)) + b"\n" for rec in rows)
        if data:
            with open(run / "model-calls.jsonl", "ab", opener=CT.nofollow_opener) as fh:  # never through a link
                fh.write(data)


def _ending(ledger, ids):
    """The cause a unit's own ledger already holds that fails the run (S-35: the retries are spent), else None."""
    attempts = [a for a in ledger["attempts"] if "superseded" not in a]  # a regraded attempt is history only
    for a in attempts:
        if a["outcome"] == "incomplete":
            return WHY.get(a.get("code"), a.get("code") or "incomplete")
    if sum(a["outcome"] == "refused" for a in attempts) >= 2:
        return "refused twice"
    model = [a for a in attempts if a["outcome"] == "error" and a.get("code") in MODEL_ERRORS]
    if len(model) >= 2:
        return f"{model[1]['code']} on a second attempt"
    if len(ids) == 1 and any(a["outcome"] == "split" for a in attempts):
        return "cut off at max_tokens with one claim"
    return None


def regrade_ended(run, ledgers, token):
    """Set aside, for the regrade token, every attempt of each unit that has no rows, isn't split and whose ledger holds an
    ending (_ending): the attempt gets "superseded": token and stays in the ledger, so _ending no longer sees it and the
    unit is graded again; attempt numbers go on. A unit with rows, a split unit, a unit without an ending and an attempt
    still `started` are not touched, and nothing is saved for them. Returns [(pass, unit)] of the units regraded. The
    caller records the token as used."""
    out = []
    for (kind, unit), ledger in ledgers.items():
        if "rows" in ledger or "into" in ledger or _ending(ledger, ledger["ids"]) is None:
            continue
        ledger["attempts"] = [a if "superseded" in a or a["outcome"] == "started" else dict(a, superseded=token)
                              for a in ledger["attempts"]]
        _save_ledger(run, kind, unit, ledger)
        out.append((kind, unit))
    return out


class _Run:
    def __init__(self, run, transport, budget, in_flight, limit, meta, models, corpus, claims, blocks, tools):
        self.run, self.transport, self.budget, self.in_flight, self.limit = run, transport, budget, in_flight, limit
        self.run_id, self.publisher, self.domain = meta["run_id"], meta.get("publisher"), meta.get("domain")
        self.models, self.corpus, self.blocks, self.tools = models, corpus, blocks, tools
        self.pairs = dict(claims)
        self.ids = [cid for cid, _ in claims]
        self.cond = threading.Condition()
        self.ledgers, self.done = {}, {k: [] for k in KINDS}  # (kind, unit) -> ledger; done units in unit order
        self.queues = {k: collections.deque() for k in KINDS}
        self.running = collections.Counter()
        self.started = collections.Counter()  # attempts started in this stage run, per pass
        self.transport_errors = collections.Counter()  # per (kind, unit), this stage run only
        self.groups = list(dict.fromkeys(models[k] for k in KINDS))  # passes sharing (model, effort) share a prefix
        self.opened, self.alone = set(), set()
        self.causes = []  # (rank, kind, unit, code, detail); budget's detail is written at the end
        self.crash = None
        self.spend, self.unbounded = _spent(run)

    # ledgers ----------------------------------------------------------------------------------------------------------

    def _save(self, kind, unit):
        _save_ledger(self.run, kind, unit, self.ledgers[(kind, unit)])

    def plan(self):
        """Read every ledger (raising on a broken or stray one) and queue the units still to grade, in unit order. A
        unit whose ledger already holds an ending that fails the run fails it here, before anything is sent."""
        self.ledgers.update(units(self.run, self.ids))
        for (kind, unit), ledger in self.ledgers.items():
            ids = ledger["ids"]
            if "rows" in ledger:
                self.done[kind].append(unit)
            elif "into" not in ledger:
                why = _ending(ledger, ids)
                if why is not None:
                    self._fail(kind, unit, ids, why)
                else:
                    self.queues[kind].append((unit, ids))

    # records ----------------------------------------------------------------------------------------------------------

    def _append(self, calls):
        """Append the records (run_id and created_at added). Not under self.cond."""
        append_calls(self.run, self.run_id, calls)

    def _store(self, calls):
        """Append the records and add their cost to the spend; returns the cost (finite part)."""
        self._append(calls)
        cost, unbounded = _costs(calls)
        with self.cond:
            self.spend += cost
            self.unbounded = self.unbounded or unbounded
        return cost

    def _private(self, kind, unit, attempt, messages):
        path = self.run / "private" / kind / f"{unit}-a{attempt}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        data = {"run_id": self.run_id, "pass": kind, "unit": unit, "attempt": attempt, "messages": messages}
        T._write(self.run, path, _dump(data) + b"\n")

    # scheduling -------------------------------------------------------------------------------------------------------

    def _stopped(self):
        return bool(self.causes) or self.crash is not None

    def _over_budget(self):
        if self.unbounded or self.spend >= self.budget:
            if not any(c[0] == "budget" for c in self.causes):
                self.causes.append(("budget", None, None, "BUDGET_EXCEEDED", None))
            return True
        return False

    def _schedule(self):
        """Start what may start now. Holds self.cond."""
        for group in self.groups:
            kinds = [k for k in KINDS if self.models[k] == group]
            if group not in self.opened:
                if group in self.alone:
                    continue
                kind = next((k for k in kinds if self.queues[k]), None)
                if kind is None:
                    continue
                if self._over_budget():
                    return
                self._start(kind, self.queues[kind].popleft(), group)
                continue
            for kind in kinds:
                while self.queues[kind] and self.running[kind] < self.in_flight:
                    if self._over_budget():
                        return
                    self._start(kind, self.queues[kind].popleft(), None)

    def _start(self, kind, item, alone):
        self.running[kind] += 1
        if alone is not None:
            self.alone.add(alone)
        try:
            threading.Thread(target=self._attempt, args=(kind, item[0], item[1], alone), daemon=True).start()
        except BaseException:
            self.running[kind] -= 1
            self.alone.discard(alone)
            raise

    def loop(self):
        """Schedule until nothing runs and nothing more may start. A crash, here or in an attempt, still waits for the
        attempts in flight, so nothing lands in the folder after the stage returns."""
        with self.cond:
            while True:
                if not self._stopped():
                    try:
                        self._schedule()
                    except BaseException as exc:  # e.g. "can't start new thread"
                        self.crash = self.crash or exc
                idle = not any(self.running.values())
                if idle and (self._stopped() or not any(self.queues.values())):
                    return
                self.cond.wait(1.0)

    # one attempt ------------------------------------------------------------------------------------------------------

    def _attempt(self, kind, unit, ids, alone):
        acquired = False
        try:
            try:
                if self.limit is not None:
                    self.limit.acquire()
                    acquired = True
                with self.cond:
                    if self._stopped() or self._over_budget():
                        return
                    ledger = self.ledgers[(kind, unit)]
                    n = max([a["attempt"] for a in ledger["attempts"]], default=0) + 1
                    ledger["attempts"].append({"attempt": n, "outcome": "started"})
                    self._save(kind, unit)
                    self.started[kind] += 1
                self._converse(kind, unit, ids, n, alone)
            except BaseException as exc:  # bookkeeping included: a crash stops the run, never a silent thread
                with self.cond:
                    self.crash = self.crash or exc
        finally:
            if acquired:
                self.limit.release()
            with self.cond:
                self.running[kind] -= 1
                self.alone.discard(alone)
                self.cond.notify_all()

    def _opened(self, group):
        with self.cond:
            self.opened.add(group)
            self.cond.notify_all()

    def _converse(self, kind, unit, ids, n, alone):
        model, effort = self.models[kind]
        on_started = (lambda: self._opened(alone)) if alone is not None else None
        try:
            result = LOOP.grade_batch(kind, list(ids), transport=self.transport, tools=self.tools,
                                      corpus=self.corpus, claims=[(i, self.pairs[i]) for i in ids],
                                      blocks=self.blocks, publisher=self.publisher, domain=self.domain, unit=unit,
                                      attempt=n, model=model, effort=effort, on_started=on_started)
        except (LOOP.KeyMissing, LOOP.KeyRejected) as exc:
            missing = isinstance(exc, LOOP.KeyMissing)
            cost = self._store(getattr(exc, "calls", []))
            with self.cond:
                self._end(kind, unit, n, "key", None, cost)
                self.causes.append(("key", kind, unit, "MODEL_KEY_MISSING" if missing else "MODEL_KEY_REJECTED",
                                    _key_detail(exc, "the model key is missing") if missing
                                    else "the API refused the model key"))
            return
        except BaseException as exc:
            cost = self._store(getattr(exc, "calls", []))
            LOG.info("%s %s attempt %d: crashed (%s), $%.5f", kind, unit, n, type(exc).__name__, cost)
            raise
        cost = self._store(result.calls)  # what was billed is stored first,
        with self.cond:
            self._result(kind, unit, ids, n, result, cost)  # then the ending and the rows,
        self._private(kind, unit, n, result.messages)  # then the conversation (S-42: rows before anything slow)

    def _end(self, kind, unit, n, outcome, code, cost, **extra):
        """Write the attempt's ending, with any other ledger change, in one save."""
        ledger = self.ledgers[(kind, unit)]
        ledger.update(extra)
        entry = {"attempt": n, "outcome": outcome}
        if code is not None:
            entry["code"] = code
        ledger["attempts"] = [a for a in ledger["attempts"] if a["attempt"] != n] + [entry]
        self._save(kind, unit)
        LOG.info("%s %s attempt %d: %s%s, $%.5f", kind, unit, n, outcome, f" {code}" if code else "", cost)
        return ledger

    def _fail(self, kind, unit, ids, why):
        self.causes.append(("incomplete", kind, unit, "PASS_INCOMPLETE", f"{kind} {unit} ({_span(ids)}): {why}"))

    def _result(self, kind, unit, ids, n, result, cost):
        status, code = result.status, result.code
        if status == "ok":
            extra = {"rows": result.rows}
            if result.g3:
                extra["g3"] = result.g3
            self._end(kind, unit, n, "ok", None, cost, **extra)
            self.done[kind].append(unit)
            return
        over_turns = status == "incomplete" and code == "TURN_LIMIT"  # too much work for one grader: halve it too
        if (status == "split" or over_turns) and len(ids) > 1:
            into = [f"{unit}.1", f"{unit}.2"]
            self._end(kind, unit, n, "split", "TURN_LIMIT" if over_turns else None, cost, into=into)
            for name, half in zip(into, _halves(ids)):
                self.ledgers[(kind, name)] = {"unit": name, "ids": list(half), "attempts": []}
                self.queues[kind].append((name, half))
            return
        if status == "error" and code not in MODEL_ERRORS and not (isinstance(code, str) and CODE.fullmatch(code)):
            code = "TRANSPORT_ERROR"  # 3c's codes are text; anything else would break the ledger it lands in
        ledger = self._end(kind, unit, n, status, code, cost)
        why = _ending(ledger, ids)
        if why is not None:
            self._fail(kind, unit, ids, why)
        elif status == "error" and code in PERMANENT_CODES:  # 3c-14: the same request gets the same answer
            self.causes.append(("permanent", kind, unit, code,
                                f"{kind} {unit} ({_span(ids)}): {code}, which a retry can't fix"))
        elif status == "error" and code not in MODEL_ERRORS:  # a transport error: a new attempt, then the job
            self.transport_errors[(kind, unit)] += 1  # contract runs the stage again
            if self.transport_errors[(kind, unit)] >= 2:
                self.causes.append(("retry", kind, unit, code,
                                    f"{kind} {unit} ({_span(ids)}): {code} twice in this stage run"))
            else:
                self.queues[kind].append((unit, ids))
        else:  # refused once, or STOP_REASON / EMPTY_ANSWER once
            self.queues[kind].append((unit, ids))

    # the end ----------------------------------------------------------------------------------------------------------

    def counts(self):
        out = {}
        for kind in KINDS:
            g3 = sum(len(self.ledgers[(kind, u)].get("g3", {})) for u in self.done[kind])
            out[kind] = {"units_done": len(self.done[kind]), "g3_rows": g3, "attempts": self.started[kind]}
        return out

    def write_pass_files(self):
        write_pass_files(self.run, self.ids, self.ledgers)

    def outcome(self):
        if self.crash is not None:
            raise self.crash
        left = any(self.queues.values())  # units still to grade (a stop leaves them queued or taken but not started)
        left = left or any("rows" not in led and "into" not in led for led in self.ledgers.values())
        if left:
            self._over_budget()  # past the budget with work left: a cause whichever thread stopped the run first
        for rank in RANKS:
            mine = sorted((c for c in self.causes if c[0] == rank), key=lambda c: _order(c[1], c[2]))
            if mine:
                _rank, _kind, _unit, code, detail = mine[0]
                if rank == "budget" and self.unbounded:
                    detail = (f"a recorded call's cost isn't a finite number (the other calls spent "
                              f"${self.spend:.4f} of the ${self.budget:.2f} budget)")
                elif rank == "budget":
                    detail = f"spent ${self.spend:.4f} of the ${self.budget:.2f} budget"
                status = "retry" if rank == "retry" else "failed"
                return RunOutcome(status, code, detail, self.spend, self.counts())
        self.write_pass_files()
        return RunOutcome("done", None, None, self.spend, self.counts())


def _stage_lock(run):
    """An exclusive, non-blocking lock on the run folder for the whole stage run, or None when another holds it (a job
    lease that expired while its worker still runs)."""
    folder = run / ".locks"
    folder.mkdir(exist_ok=True)
    fh = open(folder / "grade-run.lock", "a+b")
    if fcntl is None:  # pragma: no cover - not on Linux
        return fh
    try:
        fcntl.flock(fh, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        fh.close()
        return None
    except BaseException:
        fh.close()
        raise
    return fh


def _key_detail(exc, missing):
    """A key that's set but unusable says so (review 14 round 2 #03). Only that fixed sentence is passed on: any other
    KeyMissing text could carry a value."""
    return f"the model key is set but unusable: {LOOP.KEY_UNUSABLE}" if str(exc) == LOOP.KEY_UNUSABLE else missing


def _count(transport, models, corpus, spent):
    """3c-10: the corpus alone, counted once before anything is sent. A RunOutcome that ends the stage, or None."""
    body = {"model": models["prove"][0], "messages": [{"role": "user", "content": [R.corpus_block(corpus)]}]}
    try:
        tokens = transport.count_tokens(body)
    except LOOP.KeyMissing as exc:
        return RunOutcome("failed", "MODEL_KEY_MISSING", _key_detail(exc, "no model key to count the corpus with"),
                          spent, {})
    except LOOP.KeyRejected:
        return RunOutcome("failed", "MODEL_KEY_REJECTED", "the API refused the model key", spent, {})
    except LOOP.TransportError as exc:
        code = exc.code if isinstance(exc.code, str) and CODE.fullmatch(exc.code) else "TRANSPORT_ERROR"
        status = "failed" if code in PERMANENT_CODES else "retry"  # 3c-14 holds for the count too (review 14 #04)
        return RunOutcome(status, code, "counting the corpus failed", spent, {})
    if tokens > CORPUS_LIMIT:
        return RunOutcome("failed", "CORPUS_TOO_LARGE", f"the corpus is {tokens} tokens, over the {CORPUS_LIMIT} limit",
                          spent, {})
    return None


def inputs(run, fetcher=None):
    """(corpus, claims, tools, meta, models, blocks): the grading inputs, checked in this order. The corpus builds,
    claims.jsonl reads and the tools can read the run (corpus.Refused otherwise); then run_id is set, the models read,
    the publisher and domain pass the rules, and every claim has a checks.jsonl row (ValueError otherwise). Both doors
    check them here ."""
    run = pathlib.Path(run)
    corpus, _digest = C.build(run)
    claims = R.claims(run)
    tools = T.Tools(run, fetcher=fetcher)
    meta = JL.loads((run / "run.json").read_text(encoding="utf-8"))
    if not isinstance(meta.get("run_id"), str) or not meta["run_id"]:
        raise ValueError("run.json has no run_id")
    models = _models(meta)
    for kind in KINDS:
        R.rules(kind, meta.get("publisher"), meta.get("domain"))  # ValueError for a bad publisher or domain
    blocks = _blocks(run, [cid for cid, _ in claims])
    return corpus, claims, tools, meta, models, blocks


def grade_run(run_dir, *, transport, budget_usd, fetcher=None, in_flight=8, limit=None):
    if not _number(budget_usd) or not budget_usd > 0:
        raise ValueError("budget_usd must be a number above 0")
    if not isinstance(in_flight, int) or isinstance(in_flight, bool) or in_flight < 1:
        raise ValueError("in_flight must be a whole number of at least 1")
    run = pathlib.Path(run_dir)
    if not run.is_dir():
        raise ValueError("the run folder doesn't exist")
    lock = _stage_lock(run)
    if lock is None:  # the other stage run owns the folder: read its spend so far, mend nothing
        with T._held(run, "model-calls"):
            spent = _spent(run)[0]
        return RunOutcome("retry", "STAGE_BUSY", "another stage run holds this run folder", spent, {})
    try:
        _mend_calls(run)
        try:
            corpus, claims, tools, meta, models, blocks = inputs(run, fetcher=fetcher)
        except C.Refused as exc:
            return RunOutcome("failed", exc.code, str(exc).split(": ", 1)[-1], _spent(run)[0], {})
        state = _Run(run, transport, budget_usd, in_flight, limit, meta, models, corpus, claims, blocks, tools)
        state.plan()
        settled = state.causes or state.unbounded or state.spend >= state.budget  # the plan or the spend decides it
        if any(state.queues.values()) and not settled:  # review 14 #03: no count, and no count error, after that
            refused = _count(transport, models, corpus, state.spend)
            if refused is not None:
                return refused
        state.loop()
        return state.outcome()
    finally:
        if fcntl is not None:
            fcntl.flock(lock, fcntl.LOCK_UN)
        lock.close()
