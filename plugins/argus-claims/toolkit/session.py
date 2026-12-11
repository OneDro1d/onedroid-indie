# SPDX-License-Identifier: Apache-2.0
"""The session door's side of grading (step 2): leases, transcripts, and the logic behind
`list`, `grade`, `holdout` and `check`'s pre-fetch. cli.py parses the arguments and calls in here. Step 3 adds
the plugin's three commands: `plugin check` (the Claude Code version), `plugin status` (where a run stands) and
`grade launched --from-hook` (the launch record), and the agent file in the session prompt hash.

The model passes run as a Claude Code session's own sub-agents (step 3); this module is only the tool's side. Where a
session command does what the API door does, it calls the API door's function (grade_run.inputs, grade_run.units,
grade_run.write_pass_files, grade_run.append_calls, grade_loop.check_answer, grade_loop.follow_up_text), so the doors
can't drift. A unit is taken on a lease (leases/<pass>/<unit>.json) that its grader's tool calls keep alive; every change
to a session unit's ledger or lease happens under grade_tools._held(run, "session"), and each file is written whole.
Nothing here calls a model. Stdlib only.
"""
import hashlib
import json
import os
import pathlib
import re
import secrets
import shutil
import stat
import subprocess
import sys
import time
import urllib.parse

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402
import corpus as C  # noqa: E402
import fetch as F  # noqa: E402
import gate as K  # noqa: E402
import gates as G  # noqa: E402
import grade_loop as LOOP  # noqa: E402
import grade_request as R  # noqa: E402
import grade_run as RUN  # noqa: E402
import grade_tools as T  # noqa: E402
import lister  # noqa: E402
import locate as L  # noqa: E402
import pass_rows as P  # noqa: E402

LEASE_SECONDS = 900  # since the last activity ; provisional until step 4 measures it
SESSION_TURNS = 30
SESSION_TOOL_CALLS = 60
SHARD_CHARS = 160000  # stands in for data-flow 's ~40k tokens: this door has no token counter
MAX_DEPTH = 100  # nesting a JSON file read "as init reads the sources file" may have (step 5)
ANSWERS = ("lister", "answers")  # one raw file per shard, <shard>.txt: each lister's answer as given (trilix a331a494)
ANSWER_REFUSALS = ("lister", "answer-refusals.jsonl")  # one line per refused list accept: {time, refused, files_not_planned}
ANSWER_MAX_BYTES = 16 * 1024 * 1024  # a 196-claim answer is about 40 KB
CLAUDE_CODE_MIN = (2, 1, 271)  # SubagentHandback ; one constant for the hook and plugin check
CLAUDE_CODE_TIMEOUT = 30  # seconds `<claude> --version` may take in plugin check
DOORS = ("session", "service")
AGENTS = {"argus-claims:prover": "prove", "argus-claims:disprover": "disprove"}
KIND_AGENTS = {kind: agent for agent, kind in AGENTS.items()}
# A sub-agent's id as Claude Code 2.1.336 gives it in the Agent tool's response, and names its transcript with
# (agent-<id>.jsonl): "a" and 16 hex digits, as in claims-verification run a-20261209T121036
AGENT_ID = re.compile(r"a[0-9a-f]{16}")
AGENT_FILES = {"prove": "agents/prover.md", "disprove": "agents/disprover.md"}  # in the prompt hash
# spec: read as: "## Run with the publisher, domain and pass" is one "name: value" line each, in that order
TASK_FORMAT = ("ARGUS-CLAIMS-TASK run={run} pass={kind} unit={unit} attempt={attempt} lease={lease}\n\n"
               "## Run\npublisher: {publisher}\ndomain: {domain}\npass: {kind}\n\n{batch}")
TASK_LINE = re.compile(r"ARGUS-CLAIMS-TASK run=(?P<run>/.*) pass=(?P<kind>prove|disprove) unit=(?P<unit>b[0-9]{3,}(?:\.[12])*) "
                       r"attempt=(?P<attempt>[1-9][0-9]*) lease=(?P<lease>[0-9a-f]{32})")
HOLDOUT_FORMAT = ("ARGUS-CLAIMS-HOLDOUT run={run} part={part} lease={lease}\n\n"
                  "## Run\npublisher: {publisher}\ndomain: {domain}\n\n{batch}")
# The holdout's drawn claims go to its agents in parts of at most HOLDOUT_PART claims (trilix f86063d7). A holdout claim
# is both passes. In round B (claims project d7c77110) one-pass graders of 3, 4, 8 and 7 claims ended in 21, 17, 23 and
# 28 turns, another of 7 and one of 15 stopped at the 30-turn limit, and both holdouts of 21 claims stopped at 30. A
# part of 2 is 4 claim-passes, the load of the 3- and 4-claim graders that ended with about 10 turns to spare.
HOLDOUT_PART = 2
HOLDOUT_PART_NAME = re.compile(r"h[1-9][0-9]*(?:\.[12])?")  # h1, h2, ...; a replaced part's singles are h3.1 and h3.2
VERSION = re.compile(r"([0-9]+)\.([0-9]+)\.([0-9]+)(?![0-9])")
FENCE = re.compile(r"```[A-Za-z0-9_+-]*\n(?P<body>.*?)\n?```", re.S)
LEASE_GONE = "lease expired or unknown: stop and answer with what you have"
TOOL_LIMIT = "tool limit reached, answer now"


Refusal = CT.Refusal  # `<CODE>: <detail>`, exit 3, nothing changed ; defined in containment.py so fetch.py can raise it
check_run_root = CT.check_run_root
check_init_sources = CT.check_init_sources


def _now():
    """Seconds since the epoch: lease times . One function, so a test can move the clock."""
    return time.time()


# reading a run ----------------------------------------------------------------------------------------------------

def _name(run_arg):
    """The real folder's name, symlinks resolved, as gate.py's seed takes it ."""
    return pathlib.Path(run_arg).resolve().name


def preflight(run_arg):
    """run.json's checks, in order . Returns it. Before them all: with ARGUS_CLAIMS_RUNS_ROOT set (onedroid audit sets
    it) the run must be a direct child of that folder, so no command that takes a run can work in another one."""
    check_run_root(run_arg)
    run = pathlib.Path(run_arg)
    path = run / "run.json"
    try:
        found = path.is_file()
    except OSError:  # Path.is_file raises on ENAMETOOLONG, a name the OS can't hold (review 16 p05's 300-byte names)
        # spec: read as: a run path the OS can't stat holds no run.json: RUN_NOT_FOUND, never STAGE_ERROR
        found = False
    if not found:
        raise Refusal("RUN_NOT_FOUND", f"{run_arg}: no run.json; run init first")
    try:
        meta = JL.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        meta = None
    if not isinstance(meta, dict):
        raise Refusal("RUN_JSON_INVALID", "run.json isn't a JSON object")
    for field in ("run_id", "publisher", "domain"):
        value = meta.get(field)
        if not isinstance(value, str) or not value or (field == "run_id" and value != _name(run_arg)):
            raise Refusal("RUN_JSON_INVALID", field)
    if meta.get("front_door") not in DOORS:
        raise Refusal("RUN_JSON_INVALID", "front_door")
    try:
        C._rules(run)  # corpus.py's own EXCLUSIONS_UNKNOWN, word for word
    except C.Refused as refused:  # its message is "<code>: <detail>"
        raise Refusal(refused.code, str(refused).split(": ", 1)[1]) from None
    return meta


def door(meta, command):
    """: the session door's commands refuse a service run."""
    if meta.get("front_door") != "session":
        raise Refusal("WRONG_DOOR", f"{command} is the session door; this run is the service door's")


def read_json(path, what, code):
    """(bytes, value), read the way fetch.py's main reads its sources: strict UTF-8 text, so no BOM ."""
    try:
        data = pathlib.Path(path).read_bytes()
    except OSError:
        raise Refusal(code, f"{what}: the file can't be read") from None
    try:
        return data, JL.loads(data.decode("utf-8"))
    except (ValueError, RecursionError):
        raise Refusal(code, f"{what}: the file isn't UTF-8 JSON without a BOM") from None


def depth(value):
    """How deep lists and objects nest in `value` (a scalar is 0), counted without recursion."""
    deepest, todo = 0, [(value, 0)]
    while todo:
        item, level = todo.pop()
        if isinstance(item, (list, dict)):
            level += 1
            deepest = max(deepest, level)
            todo.extend((child, level) for child in (item.values() if isinstance(item, dict) else item))
    return deepest


def read_file(path, what, code):
    """A JSON file read as init reads the sources file: strict UTF-8 JSON, nested at most MAX_DEPTH levels."""
    _data, value = read_json(path, what, code)
    if depth(value) > MAX_DEPTH:
        raise Refusal(code, f"{what}: nested deeper than {MAX_DEPTH} levels")
    return value


def _encodable(text):
    try:
        text.encode("utf-8")
    except UnicodeEncodeError:
        return False
    return True


def grading_inputs(run):
    """: grade_run.inputs, its refusals as one line each."""
    try:
        return RUN.inputs(run)
    except C.Refused as refused:
        raise Refusal(refused.code, str(refused).split(": ", 1)[1]) from None
    except ValueError as e:
        raise Refusal("INPUT_INVALID", str(e)) from None


def _units(run, ids):
    """grade_run.units, a broken ledger as INPUT_INVALID."""
    try:
        return RUN.units(run, ids)
    except ValueError as e:
        raise Refusal("INPUT_INVALID", str(e)) from None


def _write_run_json(run, meta):
    """run.json as fetch.py writes it: encoded first, then a temporary file renamed over it."""
    data = (json.dumps(meta, indent=1, ensure_ascii=False) + "\n").encode("utf-8")
    tmp = run / f".run.json.{os.getpid()}.tmp"
    try:
        if os.path.lexists(tmp):
            os.unlink(tmp)  # a name planted at the temporary file's place, a link included, is removed, never written
        with open(tmp, "xb") as out:  # created new: never through a link
            out.write(data)
        os.replace(tmp, run / "run.json")
    except BaseException:
        if tmp.exists():
            tmp.unlink()
        raise


def _write(run, path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    T._write(run, path, data)


# leases -----------------------------------------------------------------------------------------------------------

def _lease_path(run, kind, unit):
    return run / "leases" / kind / f"{unit}.json"


def holdout_lease_path(run, part):
    """A holdout part's lease: leases/holdout/<part>.json. The caller has checked the name (HOLDOUT_PART_NAME)."""
    return pathlib.Path(run) / "leases" / "holdout" / f"{part}.json"


def token_sha256(token):
    return hashlib.sha256(token.encode("utf-8", "surrogatepass")).hexdigest()


def read_lease(path):
    """The lease, or None when there is none or it can't be read (a lost lease counts as run out)."""
    try:
        lease = JL.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        return None
    return lease if isinstance(lease, dict) else None


def write_lease(run, path, lease):
    _write(run, path, RUN._dump(lease) + b"\n")


def live(lease, now):
    value = lease.get("expires_at") if isinstance(lease, dict) else None
    return isinstance(value, (int, float)) and not isinstance(value, bool) and now < value


def _new_lease(unit, attempt, now):
    # spec: read as: a holdout part's lease (leases/holdout/<part>.json) has a unit lease's keys, its unit the part,
    # its attempt counting the draws
    token = secrets.token_hex(16)
    lease = {"unit": unit, "attempt": attempt, "token_sha256": token_sha256(token), "started_at": now,
             "renewed_at": now, "expires_at": now + LEASE_SECONDS, "tool_calls": 0, "followed_up": False,
             "recorded": []}
    return token, lease


def _started(ledger):
    return next((a["attempt"] for a in ledger["attempts"] if a["outcome"] == "started"), None)


def _end_attempt(run, kind, unit, ledger, n, outcome, code=None, followed_up=False, **extra):
    """The attempt's ending, with any other ledger change, in one whole write (grade_run's _end). An `ok` ending after
    the follow-up round carries "followed_up": true (amended 26 Nov); absent otherwise."""
    entry = {"attempt": n, "outcome": outcome}
    if code is not None:
        entry["code"] = code
    if followed_up and outcome == "ok":
        entry["followed_up"] = True
    ledger.update(extra)
    ledger["attempts"] = [a for a in ledger["attempts"] if a["attempt"] != n] + [entry]
    RUN._save_ledger(run, kind, unit, ledger)


def _leaves(ledgers):
    """(pass, unit, ledger) of every unit that is graded itself (a split unit is graded through its halves)."""
    return [(kind, unit, ledger) for (kind, unit), ledger in ledgers.items() if "into" not in ledger]


def _expired_lease(run, kind, unit, n, now):
    """The lease of a started attempt n that has run out: (lease or None, True), or (lease, False) while it's live."""
    lease = read_lease(_lease_path(run, kind, unit))
    if lease is not None and lease.get("attempt") == n:
        return lease, not live(lease, now)
    return None, True  # no lease file, or one for another attempt: run out (QA, 11 Nov, #7)


def settle_kept(run, ids, claims, tools, now):
    """Outside the session lock : {(pass, unit, attempt): (kept rows, their G3 lines)} for every expired
    attempt whose lease holds `kept`, so expire can store them as the API door stores a kept answer (review 15 #01)."""
    out = {}
    for kind, unit, ledger in _leaves(_units(run, ids)):
        n = _started(ledger)
        lease, expired = _expired_lease(run, kind, unit, n, now) if n is not None else (None, False)
        kept = lease.get("kept") if expired and lease is not None else None
        if isinstance(kept, list):
            texts = P._claim_texts(_pairs(claims, ledger["ids"]))
            out[(kind, unit, n)] = (kept, LOOP._g3_lines(kind, kept, texts, tools))
    return out


def expire(run, run_id, ledgers, now, settled):
    """: every attempt still `started` whose lease has run out, or has no lease, ends `error` LEASE_EXPIRED and
    its lease file is removed; one whose lease holds `kept` ends `ok` with the kept rows and their G3 lines from
    settle_kept (review 15 #01), and the kept answer's held row is appended `ok` . Called with the session
    lock held, only once the command is going ahead; the ledgers are read under it, so a store is made only while the
    attempt is still `started`."""
    for kind, unit, ledger in _leaves(ledgers):
        n = _started(ledger)
        if n is None:
            continue
        path = _lease_path(run, kind, unit)
        lease, expired = _expired_lease(run, kind, unit, n, now)
        if not expired:
            continue
        kept = lease.get("kept") if lease is not None else None
        if isinstance(kept, list):
            ready = settled.get((kind, unit, n))
            if ready is None or ready[0] != kept:
                # spec: (review 15 #01) read as: a kept answer whose G3 lines weren't computed before the lock
                # (its lease changed meanwhile) is left started this time, never stored with lines computed under the
                # lock, never lost; the next grade next, grade finish or holdout draw stores it
                continue
            rows, g3 = ready
            held = lease.get("kept_call")
            if isinstance(held, dict):  # kept in the lease until the ending is stored: a fault never loses it
                row = dict(held, status="ok")
                RUN.append_calls(run, run_id, [row], once=True)  # and never appends it twice (review 15 round 2 #01)
                if row.get("model_served") not in (R.MODEL, "unknown"):
                    _mark_model_differs(run)
            _end_attempt(run, kind, unit, ledger, n, "ok", None, followed_up=bool(lease.get("followed_up")),
                         rows=rows, **({"g3": g3} if g3 else {}))  # a kept answer always followed the follow-up
        else:
            _end_attempt(run, kind, unit, ledger, n, "error", "LEASE_EXPIRED")
        if path.exists():
            path.unlink()


def go_ahead(run, ids, claims, tools, run_id):
    """What grade next, grade finish and holdout draw do once they're going ahead: the kept answers' G3 lines outside
    the lock, then, under it (the caller's `with`), the units read again with expired attempts ended. Returns a
    function to call under the lock: -> (ledgers, now)."""
    now = _now()
    settled = settle_kept(run, ids, claims, tools, now)

    def under_lock():
        ledgers = _units(run, ids)
        expire(run, run_id, ledgers, now, settled)
        return ledgers, now
    return under_lock


# grade next ---------------------------------------------------------------------------------------------------------

def _pairs(claims, ids):
    by_id = dict(claims)
    return [(cid, by_id[cid]) for cid in ids]


def _meta(run):
    """run.json, read again: the task builders take no line from the command that called them."""
    return JL.loads((pathlib.Path(run) / "run.json").read_text(encoding="utf-8"))


def header_only(line):
    """ (review 16 S2): the line with "header", its task's first line, in place of "task"; a line with no task
    (grade next's with nothing to take) is the same with or without the flag. A line with "parts" (holdout draw and
    holdout replace) has each part's task so."""
    if "parts" in line:
        return {**line, "parts": [header_only(part) for part in line["parts"]]}
    if "task" not in line:
        return line
    return {("header" if key == "task" else key): (value.split("\n", 1)[0] if key == "task" else value)
            for key, value in line.items()}


def task_text(run, kind, unit, attempt, token):
    """ (amended, review 16 S2): a grader's whole task, built from run.json's publisher and domain,
    grade_request.claims, grade_run._blocks and the unit's ledger ids. grade next prints it, and the task tool returns it
, so both give the same bytes while those files are unchanged. Raises corpus.Refused or ValueError."""
    run = pathlib.Path(run)
    meta = _meta(run)
    claims = R.claims(run)
    ledger = RUN.units(run, [cid for cid, _ in claims]).get((kind, unit))
    if ledger is None:
        raise ValueError(f"{unit} isn't a {kind} unit of this run")
    ids = list(ledger["ids"])
    return TASK_FORMAT.format(run=run.resolve(), kind=kind, unit=unit, attempt=attempt, lease=token,
                              publisher=meta["publisher"], domain=meta["domain"],
                              batch=R.batch_text(_pairs(claims, ids), RUN._blocks(run, ids)))


def regrade_token(run):
    """The "regrade_token" of <runs folder>/<run id>.onedroid.json, which `onedroid audit resume --regrade-ended` writes
    for one resume (and removes when it ends), or None: no file, not JSON, no token or one that isn't a token."""
    path = pathlib.Path(run).resolve()
    path = path.parent / f"{path.name}.onedroid.json"
    try:
        value = JL.loads(path.read_text(encoding="utf-8")).get("regrade_token")
    except (OSError, ValueError, RecursionError, AttributeError):
        return None
    return value if isinstance(value, str) and RUN.TOKEN.fullmatch(value) else None


def _regrade_record(run):
    """RUN/regrade.json: {"used": [{"token", "at", "units"}]}, every token that has been used, [] when there is no file
    yet, or None when the file is there but cannot be read as that (not JSON, another shape, "used" not a list): then
    every token counts as used, so a spoiled record never lets a token regrade again (fails closed; trilix, #122)."""
    try:
        data = JL.loads((pathlib.Path(run) / "regrade.json").read_text(encoding="utf-8"))
    except FileNotFoundError:
        return []
    except (OSError, ValueError, RecursionError):
        return None
    used = data.get("used") if isinstance(data, dict) else None
    return used if isinstance(used, list) else None


def apply_regrade(run, ledgers, now):
    """Under the session lock, before grade next picks a unit: a token in the settings that no resume has used yet sets
    the ended units' attempts aside (grade_run.regrade_ended) and is recorded as used, whether or not a unit qualified, so
    the same token never regrades twice. The ledgers are changed in place."""
    token = regrade_token(run)
    record = _regrade_record(run)
    if token is None or record is None or any(isinstance(u, dict) and u.get("token") == token for u in record):
        return  # no token, a record that cannot be read (every token counts as used), or this token already used
    units = RUN.regrade_ended(run, ledgers, token)
    used = record + [{"token": token, "at": now, "units": [f"{k} {u}" for k, u in units]}]
    _write(pathlib.Path(run), pathlib.Path(run) / "regrade.json", RUN._dump({"used": used}) + b"\n")


def grade_next(run_arg, kind):
    """: the first unit of `kind`, in unit order, with no rows, no ending and no live lease, taken on a new lease.
    Returns the line to print."""
    meta = preflight(run_arg)
    door(meta, "grade next")
    run = pathlib.Path(run_arg)
    _corpus, claims, _tools, meta, models, _blocks = grading_inputs(run)  # checked here; task_text reads them again
    # spec: read as: MODELS_UNSUPPORTED is checked after 's inputs, which read the models
    for k in RUN.KINDS:
        if models[k] != (R.MODEL, R.EFFORT):
            raise Refusal("MODELS_UNSUPPORTED", f"a session run grades with {R.MODEL} at effort {R.EFFORT}, as its agents "
                                                f"pin them; run.json models names {models[k][0]} at {models[k][1]} for "
                                                f"{k}")
    ids = [cid for cid, _ in claims]
    _units(run, ids)  # a broken ledger is refused before anything is written
    end_stopped(run, ids)  # a grader stopped at its maxTurns, which no hook reports
    settle = go_ahead(run, ids, claims, _tools, meta["run_id"])
    with T._held(run, "session"):
        ledgers, now = settle()
        apply_regrade(run, ledgers, now)  # `onedroid audit resume --regrade-ended`: once for each token
        mine = [(unit, ledger) for k, unit, ledger in _leaves(ledgers) if k == kind]
        pick = next(((unit, ledger) for unit, ledger in mine if "rows" not in ledger
                     and RUN._ending(ledger, ledger["ids"]) is None and _started(ledger) is None), None)
        if pick is None:
            return {"pass": kind, "unit": None, "leased": sum(_started(led) is not None for _u, led in mine),
                    "done": sum("rows" in led for _u, led in mine),
                    "ended": sum("rows" not in led and RUN._ending(led, led["ids"]) is not None for _u, led in mine)}
        unit, ledger = pick
        n = max([a["attempt"] for a in ledger["attempts"]], default=0) + 1
        ledger["attempts"].append({"attempt": n, "outcome": "started"})
        RUN._save_ledger(run, kind, unit, ledger)
        token, lease = _new_lease(unit, n, now)
        write_lease(run, _lease_path(run, kind, unit), lease)
    task = task_text(run, kind, unit, n, token)  # one function builds it for the command and for the task tool
    return {"pass": kind, "unit": unit, "attempt": n, "lease": token, "task": task}


# grade accept --from-hook -------------------------------------------------------------------------------------------

class Outcome:
    """What the hook prints: stdout (the block, or nothing) and its one stderr line. Exit 0."""

    def __init__(self, line, reason=None):
        self.line, self.reason = line, reason

    def stdout(self):
        return "" if self.reason is None else json.dumps({"decision": "block", "reason": self.reason}) + "\n"


def prompt_sha256(kind):
    """: the session's own prompt version, never the API door's, so G4 never mixes the two methods' flip rates.
    : it holds the agent file's sha256 too, read through grade_request.resource (from the zip inside the .pyz),
    the whole file with its frontmatter, whose model, effort, turn limit and tools change what grades."""
    agent = hashlib.sha256(R.resource(AGENT_FILES[kind]).encode("utf-8")).hexdigest()
    version = {"api": LOOP.prompt_sha256(kind, R.EFFORT), "door": "session", "task": TASK_FORMAT, "agent": agent}
    data = json.dumps(version, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    return hashlib.sha256(data.encode("utf-8")).hexdigest()


def read_transcript(path):
    """(bytes, entries): every line that parses as a JSON object, read line by line, best effort: a line that doesn't
    parse (a torn last line, from a hook reading while Claude Code writes) costs only itself (review 15 #03). None when
    the file can't be read."""
    try:
        data = pathlib.Path(path).read_bytes()
    except (OSError, ValueError):
        return None
    entries = []
    for raw in data.split(b"\n"):
        if not raw.strip():
            continue
        try:
            entry = JL.loads(raw.decode("utf-8"))
        except (ValueError, RecursionError):
            continue
        if isinstance(entry, dict):
            entries.append(entry)
    return data, entries


def _content(entry):
    message = entry.get("message")
    return message.get("content") if isinstance(message, dict) else None


def task_line(entries):
    """ step 2: the first line of the first user entry's content (a string, or its first text block), matched
    against the task line's grammar exactly; None otherwise."""
    for entry in entries:
        if entry.get("type") != "user":
            continue
        content = _content(entry)
        if isinstance(content, list):
            content = next((b.get("text") for b in content if isinstance(b, dict) and b.get("type") == "text"), None)
        if not isinstance(content, str):
            return None
        return TASK_LINE.fullmatch(content.split("\n", 1)[0])
    return None


def claude_code_version(entries):
    """The highest `version` among the entries, as a tuple, or None when none reads."""
    found = []
    for entry in entries:
        value = entry.get("version")
        m = VERSION.match(value) if isinstance(value, str) else None
        if m:
            found.append(tuple(int(x) for x in m.groups()))
    return max(found, default=None)


SYNTHETIC = "<synthetic>"  # Claude Code's own messages (an API error, an interruption), not a model request


def messages(entries):
    """([(message id, its last entry)] in the order the ids first appear, any): assistant entries grouped by message.id;
    the transcript writes one entry per content block with the message's usage on each, and a message-level field
    is only complete on the last (QA, 11 Nov, #6). An assistant entry with no text message.id is skipped (review 15
    #03); one whose model is <synthetic> gives no row and is no turn (review 15). `any` says whether any assistant entry
    with an id parsed at all: when none did, the records are one `unknown` row ."""
    order, last, seen = [], {}, False
    for entry in entries:
        if entry.get("type") != "assistant":
            continue
        message = entry.get("message")
        if not isinstance(message, dict) or not isinstance(message.get("id"), str):
            continue
        seen = True
        if message.get("model") == SYNTHETIC:
            continue
        mid = message["id"]
        if mid not in last:
            order.append(mid)
        last[mid] = entry
    return [(mid, last[mid]) for mid in order], seen


def _holds_follow_up(content):
    """True when a user entry's content holds grade_loop.FOLLOW_UP as a string or in one of its own text blocks; a
    tool_result block, and anything inside one, never counts (step 7, review 16 S3)."""
    if isinstance(content, str):
        return LOOP.FOLLOW_UP in content
    return isinstance(content, list) and any(
        isinstance(b, dict) and b.get("type") == "text" and isinstance(b.get("text"), str) and LOOP.FOLLOW_UP in b["text"]
        for b in content)


def follow_up_entry(entries):
    """The index of the follow-up's own entry: the first user entry, after the first user entry, whose content holds
    the follow-up; None when the transcript holds none (step 7). "Holds", not "starts with": the observed form
    puts "Stop hook feedback:" before the reason ."""
    first = True
    for i, entry in enumerate(entries):
        if entry.get("type") != "user":
            continue
        if first:  # the task line's entry: third-party text there can never pose as the follow-up
            first = False
            continue
        if entry.get("isCompactSummary") is True:
            # (review 16 round 2, R2-N1): an auto-compaction summary may repeat page text holding the
            # follow-up heading; it is never the follow-up's own entry, whatever it holds
            continue
        if _holds_follow_up(_content(entry)):
            return i
    return None


def report_text(entries, hook_input, found, followed_up=False):
    """(text, id of the message holding it), step 7 (amended, review 16 S3). Before a follow-up: the message of
    the last SubagentHandback tool_use, else the hook input's last_assistant_message, held by the last assistant message.
    After it: only a handback in an assistant entry after the follow-up's own entry counts; with no such entry, or no
    handback after it, last_assistant_message, which the double delivery makes the corrected answer. So a transcript
    that lags can never make round 1's answer stand in for round 2's."""
    start = 0
    if followed_up:
        mark = follow_up_entry(entries)
        start = len(entries) if mark is None else mark + 1
    handback = None
    for entry in entries[start:]:
        if entry.get("type") != "assistant":
            continue
        content = _content(entry)
        mid = entry["message"].get("id") if isinstance(entry.get("message"), dict) else None
        for block in content if isinstance(content, list) else []:
            if isinstance(block, dict) and block.get("type") == "tool_use" and block.get("name") == "SubagentHandback":
                given = block.get("input")
                text = given.get("message") if isinstance(given, dict) else None
                handback = (text if isinstance(text, str) else "", mid)
    if handback is not None:
        return handback
    text = hook_input.get("last_assistant_message")
    return (text if isinstance(text, str) else ""), (found[-1][0] if found else None)


def parse_report(text):
    """(value, parsed): the whole text, stripped, as JSON; or, when that fails and the text is exactly one fenced code
    block, the block's inside ."""
    text = text.strip()
    try:
        return JL.loads(text), True
    except (ValueError, RecursionError):
        pass
    m = FENCE.fullmatch(text)
    if m and "```" not in m.group("body"):
        try:
            return JL.loads(m.group("body")), True
        except (ValueError, RecursionError):
            pass
    return None, False


def _shown(value):
    return value if isinstance(value, str) else json.dumps(value)


def check_report(kind, text, unit, batch, claims, texts, tools):
    """(lines, rows, g3, clean): the report's shape, then grade_loop.check_answer on its rows (VR-04, then G3 on a new
    snapshot): the API door's code, so one answer gives the same lines through both doors. `clean` is VR-04-clean."""
    value, parsed = parse_report(text)
    if not parsed:
        return [LOOP.NOT_JSON], None, None, False
    shape, rows = [], None
    if isinstance(value, dict):
        if "unit" not in value:
            # spec: step 7 read as: a report with no unit isn't this agent's unit either; its line says so
            shape.append(f"answer: no unit; this agent's unit is {unit}")
        elif value["unit"] != unit:
            shape.append(f"answer: unit {_shown(value['unit'])} isn't this agent's unit {unit}")
        if set(value) - {"unit", "rows"}:
            shape.append("answer: must hold only unit and rows")
        rows = value.get("rows")
    lines, g3, checked = LOOP.check_answer(kind, {"rows": rows}, batch, claims, texts, tools)  # unit checked, removed
    clean = g3 is not None and not shape
    return shape + lines, checked, g3, clean


def decide(kind, entries, text, unit, batch, pairs, texts, tools, lease, turns):
    """ steps 4, 6 to 9: (line, reason, store, g3, outcome, kept, answer_stored), decided before anything is
    written (QA, 11 Nov, #3). It follows grade_loop._converse: a VR-04-clean answer is never thrown away."""
    kept = lease.get("kept")
    version = claude_code_version(entries)
    if version is None or version < CLAUDE_CODE_MIN:  # step 4, after step 3's checks (QA, 11 Nov, #2)
        return "INCOMPLETE CLAUDE_CODE_TOO_OLD", None, None, None, ("incomplete", "CLAUDE_CODE_TOO_OLD"), None, False
    if turns > SESSION_TURNS:  # step 6, as 3a's turn limit, unless an answer is kept (QA, 11 Nov, #5)
        if kept is None:
            return "INCOMPLETE TURN_LIMIT", None, None, None, ("incomplete", "TURN_LIMIT"), None, False
        return "ACCEPTED", None, kept, LOOP._g3_lines(kind, kept, texts, tools), ("ok", None), None, False
    lines, rows, g3, clean = check_report(kind, text, unit, batch, pairs, texts, tools)  # steps 7, 8
    if not lines:
        return "ACCEPTED", None, rows, None, ("ok", None), None, True
    if turns >= SESSION_TURNS and not lease.get("followed_up"):
        # The agents' maxTurns is SESSION_TURNS, so Claude Code has stopped this grader: it can't take a follow-up, and
        # asking for one left the attempt open until its lease ran out (LEASE_EXPIRED, retried whole with the same
        # claims). A VR-04-clean answer is stored as a follow-up's would be; anything else is the turn limit.
        if clean:
            return "ACCEPTED", None, rows, g3, ("ok", None), None, True
        return "INCOMPLETE TURN_LIMIT", None, None, None, ("incomplete", "TURN_LIMIT"), None, False
    if not lease.get("followed_up"):  # the one follow-up; a VR-04-clean answer becomes the lease's kept
        # spec: step 9 read as: an answer with a wrong unit or another key isn't VR-04-clean, so never kept
        return "FOLLOW_UP", LOOP.follow_up_text(lines), None, None, None, (rows if clean else kept), False
    if clean:  # S-36: stored with its G3 lines, the gates' to report
        return "ACCEPTED", None, rows, g3, ("ok", None), None, True
    if kept is not None:  # the kept answer, its G3 lines as they stand now
        return "ACCEPTED", None, kept, LOOP._g3_lines(kind, kept, texts, tools), ("ok", None), None, False
    return "INCOMPLETE PASS_INCOMPLETE", None, None, None, ("incomplete", "PASS_INCOMPLETE"), None, False


def _record(kind, unit, attempt, turn, entry, status, sha):
    message = entry["message"]
    usage = message.get("usage") if isinstance(message.get("usage"), dict) else {}
    model = message.get("model")
    rec = {"pass": kind, "unit": unit, "attempt": attempt, "turn": turn, "model_requested": R.MODEL,
           "model_served": model if isinstance(model, str) else "unknown",
           "request_id": entry.get("requestId") if isinstance(entry.get("requestId"), str) else None}
    for column, field, _price in LOOP.USAGE:
        rec[column] = usage.get(field)
    rec.update(cost_usd=None, stop_reason=message.get("stop_reason"), latency_ms=None, prompt_sha256=sha, status=status)
    return rec


def _unknown(kind, unit, attempt, status, sha):
    """: a transcript whose task line reads but whose other lines don't parse: one row, best effort."""
    # spec: read as: the unknown row has no turn (null) and carries the answer's status, ok when stored
    rec = {"pass": kind, "unit": unit, "attempt": attempt, "turn": None, "model_requested": R.MODEL,
           "model_served": "unknown", "request_id": None}
    for column, _field, _price in LOOP.USAGE:
        rec[column] = None
    rec.update(cost_usd=None, stop_reason=None, latency_ms=None, prompt_sha256=sha, status=status)
    return rec


def _current(ledger, lease, attempt, token):
    """ step 3: the lease holds this attempt and the token's hash, and the ledger's attempt is still started."""
    return (ledger is not None and "rows" not in ledger and _started(ledger) == attempt and isinstance(lease, dict)
            and lease.get("attempt") == attempt and lease.get("token_sha256") == token_sha256(token))


def _mark_model_differs(run):
    """: run.json gets "model_differs": true, once, as fetch.py writes run.json; never removed."""
    meta = JL.loads((run / "run.json").read_text(encoding="utf-8"))
    if meta.get("model_differs") is True:
        return
    meta["model_differs"] = True
    _write_run_json(run, meta)


def accept_from_hook(stdin_text):
    """: the SubagentStop hook's input in, an Outcome out. Rows are stored only as the last write of a
    clean accept; a fault before it stores nothing, and the lease runs out."""
    try:
        hook_input = JL.loads(stdin_text)
    except (ValueError, RecursionError):
        return Outcome("IGNORED input: not the SubagentStop hook's JSON")
    if not isinstance(hook_input, dict):
        return Outcome("IGNORED input: not the SubagentStop hook's JSON")
    kind_of_agent = AGENTS.get(hook_input.get("agent_type")) if isinstance(hook_input.get("agent_type"), str) else None
    if kind_of_agent is None:  # step 1: a backstop to the hook's matcher
        return Outcome("IGNORED agent_type: not argus-claims:prover or argus-claims:disprover")
    path = hook_input.get("agent_transcript_path")
    read = read_transcript(path) if isinstance(path, str) and path else None
    if read is None:
        return Outcome("IGNORED transcript: agent_transcript_path can't be read")
    data, entries = read
    m = task_line(entries)  # step 2
    if m is None:
        return Outcome("IGNORED task line: the transcript holds no argus-claims task line")
    run, kind, unit = pathlib.Path(m["run"]), m["kind"], m["unit"]
    attempt, token = int(m["attempt"]), m["lease"]
    if kind != kind_of_agent:  # step 2: each pass is argued by its own agent, so never stored as the other pass
        return Outcome(f"REFUSED agent: {hook_input['agent_type']} can't answer a {kind} task")
    try:  # step 3
        meta = preflight(run)
        door(meta, "grade accept")
        claims = R.claims(run)
        tools = T.Tools(run)
    except Refusal as refusal:
        return Outcome(f"REFUSED {refusal.code}: {refusal.detail}")
    except C.Refused as refused:
        return Outcome(f"REFUSED {refused}")
    ids = [cid for cid, _ in claims]
    try:
        ledgers = RUN.units(run, ids)
    except ValueError as e:
        return Outcome(f"REFUSED INPUT_INVALID: {e}")
    ledger, lease = ledgers.get((kind, unit)), read_lease(_lease_path(run, kind, unit))
    if not _current(ledger, lease, attempt, token):  # a read only: a stale answer writes nothing, not even a lock
        return Outcome("REFUSED stale")
    batch = list(ledger["ids"])
    pairs = _pairs(claims, batch)
    texts = P._claim_texts(pairs)
    found, any_parsed = messages(entries)
    # step 7 (review 16 S3): the follow-up's own entry marks round 2; `recorded` decides only the records
    decided_followed_up = bool(lease.get("followed_up"))  # issue #7: what the decision below is made on
    text, answer_id = report_text(entries, hook_input, found, followed_up=decided_followed_up)
    line, reason, store, g3, outcome, new_kept, answer_stored = decide(kind, entries, text, unit, batch, pairs, texts,
                                                                       tools, lease, len(found))
    sha = prompt_sha256(kind)
    with T._held(run, "session"):
        ledgers = RUN.units(run, ids)
        ledger, lease = ledgers.get((kind, unit)), read_lease(_lease_path(run, kind, unit))
        if not _current(ledger, lease, attempt, token):
            return Outcome("REFUSED stale")
        if reason is not None and lease.get("followed_up") and not decided_followed_up:
            # issue #7, : another delivery of this stop blocked while this one decided outside the lock, so
            # the follow-up is spent: the hook blocks at most once per attempt, and this delivery writes nothing
            return Outcome("IGNORED duplicate: this stop's follow-up was already sent")
        recorded = list(lease.get("recorded") or [])
        status = "ok" if answer_stored else "invalid"
        # the answer becoming the lease's kept: its row waits for the attempt's ending (review 15)
        hold = reason is not None and new_kept is not None and lease.get("kept") is None
        held = None
        if not any_parsed:  # no assistant entry parsed at all: one best-effort row (review 15 #03)
            rows_out = [_unknown(kind, unit, attempt, status, sha)]
        else:
            rows_out = []
            for turn, (mid, entry) in enumerate(found, 1):
                if mid in recorded:
                    continue
                row = _record(kind, unit, attempt, turn, entry, status if mid == answer_id else "ok", sha)
                if hold and mid == answer_id:
                    held = row
                else:
                    rows_out.append(row)
        kept_call = lease.get("kept_call")
        if reason is None and isinstance(kept_call, dict):  # the ending: the kept answer's row, ok only if stored
            rows_out.append(dict(kept_call, status="ok" if store is not None and not answer_stored else "invalid"))
        # step 5: the records first, with their final status; idempotent, so a fault before the ending stored never
        # gets a row counted twice when the attempt is accepted or expires later (review 15 round 2 #01)
        RUN.append_calls(run, meta["run_id"], rows_out, once=True)
        if any(r["model_served"] not in (R.MODEL, "unknown") for r in rows_out):
            _mark_model_differs(run)
        recorded += [mid for mid, _entry in found if mid not in recorded]
        if reason is not None:  # the follow-up: the lease holds its state, renewed
            now = _now()
            lease.update(followed_up=True, renewed_at=now, expires_at=now + LEASE_SECONDS, recorded=recorded)
            if new_kept is not None:
                lease["kept"] = new_kept
            if held is not None:
                # spec: (review 15) read as: the lease records the held row's message id in `recorded` (so
                # no later accept writes it) and the row itself as `kept_call`, so expiry can append it with no
                # transcript to hand
                lease["kept_call"] = held
            write_lease(run, _lease_path(run, kind, unit), lease)
            return Outcome(line, reason)
        extra = {}
        if store is not None:
            extra["rows"] = store
            if g3:
                extra["g3"] = g3
        if outcome == ("incomplete", "TURN_LIMIT") and len(batch) > 1:
            # A unit too big for one grader's turns is halved, as a max_tokens cut-off halves it (grade_run): the
            # halves are graded in its place (RUN.units), each claim once. One claim can't be halved: it ends here.
            outcome, line = ("split", "TURN_LIMIT"), "SPLIT TURN_LIMIT"
            extra["into"] = [f"{unit}.1", f"{unit}.2"]
        _end_attempt(run, kind, unit, ledger, attempt, outcome[0], outcome[1],
                     followed_up=bool(lease.get("followed_up")), **extra)  # the last write of the call
        lease_file = _lease_path(run, kind, unit)
        if lease_file.exists():
            lease_file.unlink()
    # spec: read as: the transcript is kept privately for every final ending, as the API door keeps every
    # attempt's conversation, not only after a store
    _write(run, run / "private" / kind / f"{unit}-a{attempt}.jsonl", data)
    return Outcome(line)


# a grader Claude Code stopped at its maxTurns ------------------------------------------------------------------------
# Claude Code runs no SubagentStop hook for a sub-agent it stops at its maxTurns (claims-verification run
# a-20261209T121036: prove b001 and b002.2 had 30 assistant messages, the last a tool call followed by its result, and
# no hook entry, so their leases waited out LEASE_SECONDS). The launch record and the grader's own transcript show such
# a stop; grade next and grade finish accept it as the hook would have (trilix, cb249d8a).

def _launch_rows(run):
    """The rows of private/launches.jsonl whose lines are whole JSON objects, in order; any other line counts for
    nothing."""
    path = pathlib.Path(run) / "private" / "launches.jsonl"
    if not path.is_file():
        return []
    rows = []
    for raw in path.read_bytes().split(b"\n")[:-1]:  # the last piece is "" or a torn line
        try:
            row = JL.loads(raw.decode("utf-8"))
        except (ValueError, RecursionError):
            continue
        if isinstance(row, dict):
            rows.append(row)
    return rows


def grader_path(row):
    """A launch row's grader transcript, derived when it is read, never taken as given: <the launching session's
    transcript without .jsonl>/subagents/agent-<agent_id>.jsonl. None when agent_id isn't an agent id, the session's
    transcript isn't an absolute .jsonl path, or the file is a symlink, isn't a regular file, or resolves outside that
    folder."""
    agent_id, parent = row.get("agent_id"), row.get("transcript_path")
    if not isinstance(agent_id, str) or not AGENT_ID.fullmatch(agent_id):
        return None
    if not isinstance(parent, str) or not parent.endswith(".jsonl") or not os.path.isabs(parent):
        return None
    folder = pathlib.Path(parent[:-len(".jsonl")]) / "subagents"
    path = folder / f"agent-{agent_id}.jsonl"
    try:
        mode = os.lstat(path).st_mode
        inside = os.path.realpath(path) == os.path.join(os.path.realpath(folder), path.name)
    except (OSError, ValueError):
        return None
    if stat.S_ISLNK(mode) or not stat.S_ISREG(mode) or not inside:
        return None
    return path


def stopped_at_turn_limit(entries):
    """(stopped, turns, why): whether the transcript is one Claude Code left when it stopped the grader at its maxTurns
    (SESSION_TURNS, test_plugin pins the agents' to it): SESSION_TURNS or more distinct assistant messages, the last
    entry of the conversation a user entry, and a result there for every tool call of the last assistant message.
    Claude Code allows no further turn, so nothing more comes. Anything short of that is a grader still working."""
    found, _any = messages(entries)
    turns = len(found)
    talk = [i for i, e in enumerate(entries) if e.get("type") in ("user", "assistant")]
    if turns < SESSION_TURNS:
        return False, turns, "still working"
    if not talk or entries[talk[-1]].get("type") != "user":
        return False, turns, "last entry assistant"
    last_assistant = max(i for i in talk if entries[i].get("type") == "assistant")
    last_mid = found[-1][0]
    calls = {b.get("id") for e in entries if e.get("type") == "assistant" and isinstance(e.get("message"), dict)
             and e["message"].get("id") == last_mid
             for b in (_content(e) if isinstance(_content(e), list) else []) if isinstance(b, dict)
             and b.get("type") == "tool_use"}
    results = {b.get("tool_use_id") for e in entries[last_assistant + 1:] if e.get("type") == "user"
               for b in (_content(e) if isinstance(_content(e), list) else []) if isinstance(b, dict)
               and b.get("type") == "tool_result"}
    if not calls or None in calls or not calls <= results:
        return False, turns, "a tool result not yet written"
    return True, turns, "stopped at its turn limit: the next grade next or grade finish ends it"


def _same_run(named, run):
    """Whether a task line's run names this run: both sides resolved, so a run reached through a symlink still matches
    (trilix, #134). A path that can't be resolved is never this run."""
    try:
        return pathlib.Path(named).resolve() == pathlib.Path(run).resolve()
    except (OSError, RuntimeError, ValueError):
        return False


def grader_state(run, kind, unit, n, rows, lease):
    """(transcript path or None, why) for unit's started attempt n: the path only when its latest launch record names a
    transcript that is this lease's (its task line gives this run, pass, unit and attempt, and its token is the lease's)
    and shows the grader stopped at its turn limit. A read only."""
    row = next((r for r in reversed(rows) if r.get("pass") == kind and r.get("unit") == unit
                and r.get("attempt") == n), None)
    if row is None:
        return None, "no launch record"
    path = grader_path(row)
    read = read_transcript(path) if path is not None else None
    if read is None:
        return None, "no grader transcript to read"
    _data, entries = read
    m = task_line(entries)
    if (m is None or not _same_run(m["run"], run) or m["kind"] != kind or m["unit"] != unit
            or int(m["attempt"]) != n or not isinstance(lease, dict)
            or lease.get("token_sha256") != token_sha256(m["lease"])):
        return None, "its transcript isn't this lease's"
    stopped, turns, why = stopped_at_turn_limit(entries)
    return (path if stopped else None), f"{turns} turns, {why}"


def end_stopped(run, ids):
    """Before grade next and grade finish settle the units, outside the session lock as the hook is: each started
    attempt whose grader Claude Code stopped at its maxTurns is accepted as the SubagentStop hook would have accepted
    it, so its unit splits (or, one claim, ends TURN_LIMIT) at once instead of waiting out its lease. accept_from_hook
    checks the lease again under the lock, so a stop already accepted writes nothing more. A fault leaves the lease to
    run out, as before, and says so on stderr, one line for the unit (trilix, #134: a refusal was silent while plugin
    status kept saying the next grade next or grade finish ends it). "REFUSED stale" is not said: the attempt has
    already ended, as the hook or the lease's expiry ended it."""
    run = pathlib.Path(run)
    rows = _launch_rows(run)
    if not rows:
        return
    for kind, unit, ledger in _leaves(_units(run, ids)):
        n = _started(ledger)
        lease = read_lease(_lease_path(run, kind, unit)) if n is not None else None
        if lease is None or lease.get("attempt") != n:
            continue
        path, _why = grader_state(run, kind, unit, n, rows, lease)
        if path is None:
            continue
        try:
            line = accept_from_hook(json.dumps({"agent_type": KIND_AGENTS[kind],
                                                "agent_transcript_path": str(path)})).line
        except (OSError, ValueError) as e:
            line = str(e)
        else:
            if line == "REFUSED stale" or not line.startswith(("REFUSED", "IGNORED")):
                continue
        print(f"{kind} {unit}: stopped at its turn limit, not ended: {line}", file=sys.stderr)


def open_leases(run):
    """plugin status's "leases": one line for each lease whose unit's ledger has that attempt started, saying why it
    is still open. A read only: it reads the lease and ledger files as they are (grade_run.units may save a ledger)."""
    run = pathlib.Path(run)
    rows = _launch_rows(run)
    lines = []
    for kind in RUN.KINDS:
        folder = run / "leases" / kind
        for path in sorted(folder.glob("*.json")) if folder.is_dir() else []:
            unit, lease = path.stem, read_lease(path)
            try:
                ledger = JL.loads((run / "grade" / kind / f"{unit}.json").read_text(encoding="utf-8"))
            except (OSError, ValueError, RecursionError):
                continue
            attempts = ledger.get("attempts") if isinstance(ledger, dict) else None
            n = lease.get("attempt") if isinstance(lease, dict) else None
            if not isinstance(attempts, list) or {"attempt": n, "outcome": "started"} not in attempts:
                continue
            _path, why = grader_state(run, kind, unit, n, rows, lease)
            lines.append(f"{kind} {unit}: lease open, {why}")
    return lines


# grade finish -------------------------------------------------------------------------------------------------------

def grade_finish(run_arg):
    """: (exit code, line). The pass files only when every unit of both passes has rows."""
    meta = preflight(run_arg)
    door(meta, "grade finish")
    run = pathlib.Path(run_arg)
    _corpus, claims, _tools, _meta, _models, _blocks = grading_inputs(run)
    ids = [cid for cid, _ in claims]
    _units(run, ids)
    end_stopped(run, ids)  # a grader stopped at its maxTurns, which no hook reports
    settle = go_ahead(run, ids, claims, _tools, meta["run_id"])
    with T._held(run, "session"):
        ledgers, _now_ = settle()
        leaves = _leaves(ledgers)
        if all("rows" in ledger for _k, _u, ledger in leaves):
            RUN.write_pass_files(run, ids, ledgers)
            return 0, {"status": "done"}
    lists = {"unclaimed": [], "leased": [], "free": [], "ended": []}
    for kind, unit, ledger in leaves:
        if "rows" in ledger:
            continue
        why = RUN._ending(ledger, ledger["ids"])
        if why is not None:
            lists["ended"].append({"pass": kind, "unit": unit, "why": why})
        elif not ledger["attempts"]:
            lists["unclaimed"].append({"pass": kind, "unit": unit})
        elif _started(ledger) is not None:
            lists["leased"].append({"pass": kind, "unit": unit})
        else:
            lists["free"].append({"pass": kind, "unit": unit})
    return 1, {"status": "incomplete", "code": "PASS_INCOMPLETE", **lists}


# init --previous-run, list next, list accept -------------------------------------------------

# spec: read as: the task's layout is the tool's own (step 3's lister prompt adds the rules); its lines are the
# corpus's form, so a line with no text (blank, all markup, or excluded) is left out, as corpus.build leaves it out
LISTER_FORMAT = ("ARGUS-CLAIMS-LISTER run={run} shard={shard}\n\n"
                 "## Page\n{url}: sources/{name}, lines {first}-{last}\n\n"
                 "## Already listed, do not repeat\n{kept}\n\n"
                 "## Candidates for reworded\n{candidates}\n\n"
                 "## Lines\n{lines}")
MD_HEADING = re.compile(r"#{1,6}\s")  # a Markdown heading starts the line; `# PAGE:` lines are among them
HTML_HEADING = re.compile(r"<h[1-3][\s>/]", re.I)


def _from_corpus(refused):
    return Refusal(refused.code, str(refused).split(": ", 1)[1])


def check_previous(dir_arg, domain):
    """: DIR holds a run.json whose domain is `domain` and a claims.jsonl that grade_request.claims reads.
    Returns DIR's real absolute path. Under ARGUS_CLAIMS_RUNS_ROOT it too must be a run folder of that root."""
    check_run_root(dir_arg)
    prev = pathlib.Path(dir_arg)
    try:
        meta = JL.loads((prev / "run.json").read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        meta = None
    if not isinstance(meta, dict) or meta.get("domain") != domain:
        raise Refusal("PREVIOUS_RUN_INVALID", f"{dir_arg}: no run.json for the domain {domain}")
    try:
        R.claims(prev)
    except C.Refused as refused:
        raise Refusal("PREVIOUS_RUN_INVALID", f"{dir_arg}: {refused}") from None
    real = os.path.realpath(prev)
    if not _encodable(real):  # run.json is UTF-8: a path it can't hold is refused, never a traceback (review 15 #04)
        raise Refusal("PREVIOUS_RUN_INVALID", "the folder's real path isn't UTF-8, so run.json can't hold it")
    return real


def _claim_number(cid):
    return int(cid[2:].split(".")[0]) if isinstance(cid, str) and R.CLAIM_ID.fullmatch(cid) else None


def previous_claims(value):
    """(claims, id_high_water) of run.json's previous_run: [] and 0 for "none"; otherwise its claims.jsonl, and the
    highest of its run.json's id_high_water, its claims' ids and its judge.json's ids ."""
    if value == "none":
        return [], 0
    if not isinstance(value, str) or not value:
        raise Refusal("PREVIOUS_RUN_INVALID", "run.json's previous_run is neither a folder nor \"none\"")
    prev = pathlib.Path(value)
    try:
        claims = [JL.loads(line) for _cid, line in R.claims(prev)]
    except C.Refused as refused:
        raise Refusal("PREVIOUS_RUN_INVALID", f"{value}: {refused}") from None
    numbers = [_claim_number(c["id"]) for c in claims]
    for name in ("run.json", "judge.json"):
        try:
            data = JL.loads((prev / name).read_text(encoding="utf-8"))
        except (OSError, ValueError, RecursionError):
            continue
        if not isinstance(data, dict):
            continue
        if name == "run.json":
            high = data.get("id_high_water")
            if isinstance(high, int) and not isinstance(high, bool):
                numbers.append(high)
        else:
            numbers += [_claim_number(cid) for cid in data]
    return claims, max((n for n in numbers if n is not None), default=0)


def pages(run):
    """: the lister's pages as (url, locate.Source), in request-sources.json's order: each `url` source whose
    http-cache.json entry has status 200 and a sha256 that sources.sha256 lists, read as corpus.build reads it. A
    github_repo source isn't lister input; locate.load_run_sources can't serve here (it reads claims.md)."""
    run = pathlib.Path(run)
    try:
        rules = C._rules(run)
        listed = C._listed(run)
    except C.Refused as refused:
        raise _from_corpus(refused) from None
    try:
        sources = JL.loads((run / "request-sources.json").read_bytes().decode("utf-8"))
    except (OSError, ValueError, RecursionError):
        raise Refusal("INPUT_INVALID", "request-sources.json missing or unreadable") from None
    try:
        path = run / "http-cache.json"
        cache = JL.loads(path.read_text(encoding="utf-8")) if path.exists() else {}
    except (OSError, ValueError, RecursionError):
        raise Refusal("INPUT_INVALID", "http-cache.json isn't JSON") from None
    names = {}
    for digest, name in listed:
        # spec: read as: two listed files with one sha256 (two URLs, the same bytes) give the first listed name
        names.setdefault(digest, name)
    folder = L.real(run / "sources")
    out, seen = [], set()
    for source in sources if isinstance(sources, list) else []:
        url = F.source_key(source)  # a file source's key is file:// and its path
        entry = cache.get(url) if isinstance(url, str) and isinstance(cache, dict) else None
        if not isinstance(entry, dict) or url in seen:
            continue
        status, digest = entry.get("status"), entry.get("sha256")
        if status != 200 or isinstance(status, bool) or not isinstance(digest, str) or digest not in names:
            continue
        seen.add(url)
        name = names[digest]
        path = L.real(folder / name)
        if str(path) != f"{folder}/{name}" or not path.is_file():
            raise Refusal("SOURCE_MISSING", f"sources/{name}")
        data = path.read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise Refusal("SOURCE_CHANGED", f"sources/{name}")
        try:
            out.append((url, L.Source(name, C._text(data), None, rules)))
        except (KeyError, TypeError, AttributeError, ValueError):
            raise Refusal("BAD_EXCLUSIONS", f"an exclusion rule can't be applied to sources/{name}") from None
    return out


def _heading(source, line):
    if line.startswith("# PAGE:"):
        return True
    return bool(HTML_HEADING.search(line)) if source.is_html else bool(MD_HEADING.match(line))


def spans(source):
    """[(first, last)] line ranges of a page's shards. A page over SHARD_CHARS characters is cut before its headings:
    each shard takes whole sections while they fit."""
    # spec: read as: a page's size is its text's characters as the corpus reads it (corpus._text), each line
    # counted with its line break; a section longer than SHARD_CHARS, with no heading inside, stays one shard
    lines = source.lines
    count = len(lines) - (lines[-1] == "")
    if len(source.raw) <= SHARD_CHARS:
        return [(1, count)]
    starts = [1] + [n for n in range(2, count + 1) if _heading(source, lines[n - 1])]
    out, first, size = [], 1, 0
    for a, b in zip(starts, starts[1:] + [count + 1]):
        part = sum(len(lines[n - 1]) + 1 for n in range(a, b))
        if size and size + part > SHARD_CHARS:
            out.append((first, a - 1))
            first, size = a, 0
        size += part
    out.append((first, count))
    return out


def _starts(claim, url, name):
    """The first lines of a claim's locators on this page."""
    out = []
    for s in claim.get("sources") or []:
        m = G.LOCATOR.match(s.get("locator", "")) if isinstance(s, dict) and s.get("url") == url else None
        if m and m.group(1) == name:
            out += [int(a) for a, _b in G.LINE_RANGE.findall(m.group(2))]
    return out


def _pointed(claim, url):
    return any(isinstance(s, dict) and isinstance(s.get("url"), str) and s["url"].rstrip("/") == url.rstrip("/")
               for s in claim.get("sources") or [])


def _listing(claims):
    return "\n".join(f"{c['id']}: {c['claim']}" for c in claims) or "(none)"


def remove_relay(path):
    """ (review 16 S4): a stale relay file is removed, a file or a link (the link itself, never its target); a
    folder there is left as it is."""
    # spec: read as: anything there that isn't a folder (a fifo too) is "a file", and a link to a folder is a
    # link, so it goes too
    if os.path.islink(path) or (os.path.lexists(path) and not os.path.isdir(path)):
        os.unlink(path)


def list_next(run_arg):
    """: one shard per page (cut before headings past SHARD_CHARS), lister/plan.json, and one line per shard."""
    meta = preflight(run_arg)
    run = pathlib.Path(run_arg)
    if "previous_run" not in meta:
        raise Refusal("PREVIOUS_RUN_UNKNOWN", "run.json has no previous_run: init with --previous-run DIR or "
                                              "--no-previous-run")
    if (run / "claims.jsonl").exists():
        raise Refusal("LISTED", "claims.jsonl exists: this run is listed")
    import rank  # here, not at the top: rank imports this module
    missing = lister.pins_not_on_a_page(rank.questions_of(run), pages(run))
    if missing:  # the asker named these words: never lose one quietly (D52); nothing is written, the run stays unlisted
        n, span = missing[0]
        raise Refusal("PIN_NOT_ON_PAGE", f"question {n} pins words that are not word for word on any saved page: "
                                         f"{span!r}" + (f" (and {len(missing) - 1} more)" if len(missing) > 1 else ""))
    data, out = lister_plan(run)
    # (review 16 S4): once it goes ahead, after all its refusals, before plan.json is written
    remove_relay(run / "lister" / "proposals.json")
    answers = run.joinpath(*ANSWERS)  # the answers of another plan's shards: each file goes, a folder is left
    if os.path.isdir(answers) and not os.path.islink(answers):
        for name in sorted(os.listdir(answers)):
            remove_relay(answers / name)
    _write(run, run / "lister" / "plan.json", (json.dumps(data, indent=1, ensure_ascii=False) + "\n").encode("utf-8"))
    return out


def lister_plan(run_arg):
    """ (amended, review 16 S2): (lister/plan.json's value, one {"shard", "task"} per shard). It reads and never
    writes: list next writes plan.json from it, and the task tool answers a shard with it, so both give the
    same bytes. A run with no previous_run is PREVIOUS_RUN_INVALID here; list next refuses it before it gets here."""
    run = pathlib.Path(run_arg)
    meta = _meta(run)
    previous, high = previous_claims(meta.get("previous_run") if isinstance(meta, dict) else None)
    found = pages(run)
    carried = L.carry(previous, found)
    plan, out = [], []
    for url, source in found:
        texts = C._line_texts(source)
        # spec: read as: a page's candidates for reworded go to every shard of that page, and plan.json's
        # "page" is the page's URL (its file is in the task)
        candidates = [c for c in carried["missing"] if _pointed(c, url)]
        for first, last in spans(source):
            shard = f"s{len(plan) + 1:03d}"
            plan.append({"shard": shard, "page": url, "first": first, "last": last})
            kept = [c for c in carried["kept"] if any(first <= n <= last for n in _starts(c, url, source.fname))]
            lines = "\n".join(f"L{n}| {texts[n]}" for n in range(first, last + 1) if texts.get(n))
            task = LISTER_FORMAT.format(run=run.resolve(), shard=shard, url=url, name=source.fname, first=first,
                                        last=last, kept=_listing(kept), candidates=_listing(candidates), lines=lines)
            out.append({"shard": shard, "task": task})
    return {"previous_run": meta["previous_run"], "id_high_water": high, "shards": plan}, out


def _proposals(value, shards):
    """: {"<shard>": {"new": [...], "reworded": [...]}} for every planned shard and no other, holding no text
    UTF-8 can't encode (: merge writes claims with ensure_ascii=False). PROPOSALS_INVALID otherwise."""
    if not isinstance(value, dict):
        raise Refusal("PROPOSALS_INVALID", "proposals: an object of each planned shard to {new: [...], reworded: [...]}")
    missing = [s for s in shards if s not in value]
    if missing:
        raise Refusal("PROPOSALS_INVALID", f"proposals: planned shard {missing[0]} is missing")
    if set(value) - set(shards):
        raise Refusal("PROPOSALS_INVALID", "proposals: a shard lister/plan.json doesn't plan")
    for shard in shards:
        given = value[shard]
        if (not isinstance(given, dict) or set(given) != {"new", "reworded"}
                or not all(isinstance(given[k], list) for k in ("new", "reworded"))):
            raise Refusal("PROPOSALS_INVALID", f"proposals: {shard} must be {{new: [...], reworded: [...]}}")
        for item in given["new"] + given["reworded"]:
            texts = [item] if isinstance(item, str) else [item.get(k) for k in ("text", "prev_id")] \
                if isinstance(item, dict) else []
            # spec: read as: a bare string proposal counts as a text too (lister rejects it with that text)
            if any(isinstance(t, str) and not _encodable(t) for t in texts):
                raise Refusal("PROPOSALS_INVALID", f"proposals: {shard} holds a text or prev_id UTF-8 can't encode "
                                                   "(a lone surrogate)")


def _held_texts(items):
    out = set()
    for item in items:
        out.add(lister._text(item) if isinstance(item, dict) else str(item))
    return out


class _BadAnswer(Exception):
    """A lister answer list accept can't take; its message is one of the fixed reasons, never the answer's text."""


FENCE_LINE = re.compile(r"```[A-Za-z0-9_+-]*")


def parse_lister_answer(data):
    """(value, shape) for one lister's answer as given: its whole text as JSON ("whole"), or the inside of exactly one
    fenced code block that is the whole text ("fenced"); a leading BOM and CRLF line ends are read as nothing and LF.
    Unlike parse_report, the block's inside may hold ``` (a claim can quote a fence): it runs from the fence's first
    line to the ``` that ends the text, and two blocks are not JSON. Prose before or after the JSON is refused (trilix
    a331a494 (c)). Raises _BadAnswer with the reason."""
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError:
        raise _BadAnswer("not UTF-8") from None
    text = text.removeprefix("\ufeff").replace("\r\n", "\n").strip()
    candidates = [(text, "whole")]
    if text.endswith("```") and "\n" in text:
        first, rest = text.split("\n", 1)
        if FENCE_LINE.fullmatch(first) and rest.endswith("```"):
            candidates.append((rest[:-3], "fenced"))
    for candidate, shape in candidates:
        try:
            value = JL.loads(candidate)
        except (ValueError, RecursionError):
            continue
        if depth(value) > MAX_DEPTH:
            raise _BadAnswer("nested too deep")
        return value, shape
    raise _BadAnswer("text outside the JSON" if "{" in text and "}" in text else "not JSON")


def _answer_problem(value):
    """The reason a parsed answer isn't {"new": [...], "reworded": [...]}, as _proposals checks one shard, or None."""
    if not isinstance(value, dict):
        return "not a JSON object"
    for key in ("new", "reworded"):
        if key not in value:
            return f'no "{key}" key'
    if set(value) != {"new", "reworded"}:
        return 'a key other than "new" and "reworded"'
    if not all(isinstance(value[k], list) for k in ("new", "reworded")):
        return '"new" or "reworded" not a list'
    for item in value["new"] + value["reworded"]:
        texts = [item] if isinstance(item, str) else [item.get(k) for k in ("text", "prev_id")] \
            if isinstance(item, dict) else []
        if any(isinstance(t, str) and not _encodable(t) for t in texts):
            return "a text UTF-8 can't encode"
    return None


def _no_candidates(run, plan):
    """The planned shards whose task listed no candidates for reworded, as lister_plan gives them (a page's candidates
    go to every shard of that page). Empty when the candidates can't be worked out: every shard is then read strictly,
    and list accept refuses later, where it always did."""
    try:
        previous, _high = previous_claims(plan.get("previous_run"))
        missing = L.carry(previous, pages(run))["missing"]
        return {s["shard"] for s in plan["shards"] if not any(_pointed(c, s["page"]) for c in missing)}
    except (Refusal, OSError, ValueError, KeyError, TypeError):
        return set()


def read_answers(run, shards, no_candidates=frozenset()):
    """({shard: answer}, {"whole": n, "fenced": n}, [names]): every planned shard's answer from
    lister/answers/<shard>.txt, and the names of the files there that aren't a planned shard's (never read, never a
    refusal: trilix a6465e6a). Every shard's file is checked before anything is written: a refusal names each bad shard
    with a fixed reason, never the answer's text (it is untrusted and goes to the orchestrator), and appends one line to
    lister/answer-refusals.jsonl, the only file a refusal writes (trilix a331a494 (b), (c)).

    A shard in no_candidates had no candidates for reworded, so it has nothing to put under "reworded": an answer that
    leaves the key out is read as "reworded": []. Listers given raw JSON pages left it out, twice in a row, and the run
    stopped at listing (claims-verification, 9 Dec: a-20261209T224329, a-20261209T230152). A shard that had candidates
    still needs the key: leaving it out could be a reworded claim dropped, which would then count as absent."""
    folder = run.joinpath(*ANSWERS)
    names = {f"{s}.txt": s for s in shards}
    problems, value, shapes = {}, {}, {"whole": 0, "fenced": 0}
    try:
        entries = sorted(os.listdir(folder)) if stat.S_ISDIR(os.lstat(folder).st_mode) else []
    except OSError:
        entries = []
    for shard in shards:
        path = folder / f"{shard}.txt"
        try:
            st = os.lstat(path)
        except OSError:
            # the file it looked for, by name, so a relaunch can correct a misnamed one (trilix a6465e6a (b))
            problems[shard] = f"no answer in lister/answers/{shard}.txt"
            continue
        if not stat.S_ISREG(st.st_mode):
            problems[shard] = "not a regular file"
            continue
        if st.st_size > ANSWER_MAX_BYTES:
            problems[shard] = f"larger than {ANSWER_MAX_BYTES // (1024 * 1024)} MiB"
            continue
        try:
            answer, shape = parse_lister_answer(path.read_bytes())
            if shard in no_candidates and isinstance(answer, dict) and "reworded" not in answer:
                answer["reworded"] = []
            problem = _answer_problem(answer)
        except _BadAnswer as bad:
            problem = str(bad)
        except OSError:
            problem = "can't be read"
        if problem is None:
            value[shard] = answer
            shapes[shape] += 1
        else:
            problems[shard] = problem
    # a file that isn't a planned shard's is never read and refuses nothing: the orchestrator may not delete one, so a
    # refusal over it would stop the run at listing (trilix a6465e6a (a)). The caller counts and names them.
    stray = [name for name in entries if name not in names]
    if problems:
        # trilix 88a01187: one line per refusal, the shards' fixed reasons, how many files aren't a shard's (never their
        # names: the orchestrator chose them) and the time; appended in place, never through .tmp/, so the run folder
        # is otherwise byte for byte as it was
        line = {"time": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(_now())), "refused": problems,
                "files_not_planned": len(stray)}
        _append(run.joinpath(*ANSWER_REFUSALS), (json.dumps(line, ensure_ascii=False) + "\n").encode("utf-8"))
        raise Refusal("ANSWERS_INVALID", "lister/answers: " + "; ".join(f"{k}: {v}" for k, v in problems.items()))
    return value, shapes, stray


NOT_PLANNED = "not a planned shard"


def _append(path, data):
    """data at the end of path, created 0600 if it isn't there; a link is never followed (O_NOFOLLOW where the OS has it)."""
    fd = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_BINARY", 0),
                 0o600)
    try:
        os.write(fd, data)
    finally:
        os.close(fd)


def _refused_so_far(run):
    """{reason: count} over lister/answer-refusals.jsonl: how often each reason refused a list accept of this run."""
    counts = {}
    log = run.joinpath(*ANSWER_REFUSALS)
    lines = log.read_text(encoding="utf-8").splitlines() if log.is_file() else []
    for line in lines:
        try:
            row = json.loads(line)
        except ValueError:
            continue
        refused = row.get("refused") if isinstance(row, dict) else None
        for reason in (refused.values() if isinstance(refused, dict) else []):
            if isinstance(reason, str):
                counts[reason] = counts.get(reason, 0) + 1
        n = row.get("files_not_planned") if isinstance(row, dict) else None
        if isinstance(n, int) and not isinstance(n, bool) and n > 0:
            counts[NOT_PLANNED] = counts.get(NOT_PLANNED, 0) + n
    return counts


def list_accept(run_arg, proposals_path=None):
    """: lister.assemble once, across every shard's proposals; then lister-rejects.jsonl, claims.jsonl,
    claims.md and run.json's id_high_water, each written whole. Returns the counts. With no proposals file, each
    shard's proposals are its lister's answer as given, in lister/answers/ (read_answers), and the counts add how the
    answers were shaped and what refused this run's earlier tries."""
    meta = preflight(run_arg)
    run = pathlib.Path(run_arg)
    # spec: read as: LISTED, then NOT_PLANNED, then PROPOSALS_INVALID (the shards are the plan's)
    if (run / "claims.jsonl").exists():
        raise Refusal("LISTED", "claims.jsonl exists: this run is listed")
    try:
        plan = JL.loads((run / "lister" / "plan.json").read_text(encoding="utf-8"))
        shards = [s["shard"] for s in plan["shards"]]
        high = plan["id_high_water"]
    except (OSError, ValueError, RecursionError, KeyError, TypeError):
        raise Refusal("NOT_PLANNED", "no lister/plan.json: run list next first") from None
    stray = []
    if proposals_path is None:
        value, shapes, stray = read_answers(run, shards, _no_candidates(run, plan))
    else:
        value, shapes = read_file(proposals_path, "proposals", "PROPOSALS_INVALID"), None
    _proposals(value, shards)
    previous, _high = previous_claims(plan.get("previous_run"))
    found = pages(run)
    merged = {key: [p for s in shards for p in value[s][key]] for key in ("new", "reworded")}
    import rank  # here, not at the top: rank imports this module
    result = lister.assemble(previous, found, merged, high, pinned=lister.pinned_spans(rank.questions_of(run)))
    held =[(s, _held_texts(value[s]["new"] + value[s]["reworded"])) for s in shards]
    rejects = [{"shard": next((s for s, texts in held if r["proposed_text"] in texts), None),
                "proposed_text": r["proposed_text"], "reason": r["reason"]} for r in result["rejects"]]
    _write(run, run / "lister-rejects.jsonl",
           "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rejects).encode("utf-8"))
    claims = result["claims"]
    # issue #6: id_high_water is durable BEFORE claims.jsonl, the file that marks the run listed: a crash between the
    # two leaves a run that isn't listed (a retry finishes it), never a listed run whose mark forgets its retired ids
    now = JL.loads((run / "run.json").read_text(encoding="utf-8"))
    now["id_high_water"] = result["id_high_water"]
    _write_run_json(run, now)
    _write(run, run / "claims.jsonl","".join(json.dumps(c, ensure_ascii=False) + "\n" for c in claims).encode("utf-8"))
    table = ["| url | file | status | bytes | sha256 |", "|---|---|---|---|---|"]
    for url, source in found:
        data = (run / "sources" / source.fname).read_bytes()
        table.append(f"| {url} | sources/{source.fname} | 200 | {len(data)} | {hashlib.sha256(data).hexdigest()} |")
    text = "\n".join([f"# Claims: {meta['publisher']} ({meta['domain']})", "",
                      f"Listed for run {meta['run_id']}: {len(claims)} claims, in claims.jsonl. The pages the lister "
                      "read:", ""] + table) + "\n"
    _write(run, run / "claims.md", text.encode("utf-8"))
    status = [c.get("status") for c in claims]
    counts = {"claims": len(claims), "kept": status.count("kept"), "reworded": status.count("reworded"),
              "new": status.count("new"), "absent": len(result["absent"]), "rejects": len(rejects)}
    if shapes is not None:
        counts.update(answers=shapes, refused=_refused_so_far(run), files_not_planned=len(stray))
        if stray:
            print("list accept: lister/answers: not a planned shard's, not read: " + ", ".join(stray), file=sys.stderr)
    return counts


# check's pre-fetch ---------------------------------------------------------------------------

def _fetchable(url, hosts):
    try:
        parts = urllib.parse.urlsplit(url)
        host = parts.hostname
    except ValueError:
        return False
    return parts.scheme == "https" and host in hosts


def offline_urls(run):
    """Every distinct URL checks.jsonl records as error:offline, in the order first met."""
    path = pathlib.Path(run) / "checks.jsonl"
    if not path.is_file():
        return []
    urls = []
    for line in path.read_text(encoding="utf-8").splitlines():
        try:
            row = JL.loads(line)
        except (ValueError, RecursionError):
            continue
        checks = row.get("checks") if isinstance(row, dict) else None
        for c in checks if isinstance(checks, list) else []:
            if (isinstance(c, dict) and c.get("check") == "http-get" and c.get("status") == "error:offline"
                    and isinstance(c.get("url"), str) and c["url"] not in urls):
                urls.append(c["url"])
    return urls


def run_hosts(meta):
    """run.json's hosts, as the pre-fetch reads them, lower-cased and sorted."""
    return sorted({h.lower() for h in meta.get("hosts", []) if isinstance(h, str)})


def prefetch_plan(run_arg):
    """(run.json, hosts, http-cache.json's path, the cache, the URLs to fetch): what prefetch would fetch, read only.
    plugin status asks it too, so a check cut off between its two passes runs again ."""
    run = pathlib.Path(run_arg)
    meta = JL.loads((run / "run.json").read_text(encoding="utf-8"))
    hosts = run_hosts(meta)
    cache_path = run / "http-cache.json"
    cache = JL.loads(cache_path.read_text(encoding="utf-8")) if cache_path.is_file() else {}
    todo = [u for u in offline_urls(run) if _fetchable(u, hosts) and u not in cache]
    return meta, hosts, cache_path, cache, todo


def prefetch(run_arg, fetcher=None):
    """: fetch, once each, the https URLs on the run's hosts that the harness recorded as error:offline and
    http-cache.json doesn't hold, through the fetch stage's guard; record each as fetch.fetch_sources records an answer.
    Cache only: a body never becomes a snapshot under sources/ (choice 1). Returns how many were fetched."""
    run = pathlib.Path(run_arg)
    meta, hosts, cache_path, cache, todo = prefetch_plan(run)
    if not todo:
        return 0  # then check is step 1's, byte for byte
    fetcher = fetcher if fetcher is not None else F.Fetcher(allowed_hosts=hosts)
    logged, bodies, extra = hasattr(fetcher, "log"), [], []
    try:
        for url in todo:
            got = fetcher.get(url)
            got = {"status": got.get("status"), "body": got.get("body"), "final_url": got.get("final_url", url),
                   **({"redirect": got["redirect"]} if got.get("redirect") else {})}
            cache[url] = F.cache_entry(url, got)
            if got["body"] is not None:
                bodies.append(got["body"])
            if not logged:
                # spec: read as: a fetcher that keeps no log of its own still leaves fetch-log.jsonl a row
                extra.append({"url": url, "host": urllib.parse.urlsplit(url).hostname, "ip": None,
                              "status": got["status"], "bytes": len(got["body"] or b""), "ms": 0})
    finally:
        folder = run / "http-bodies"
        folder.mkdir(exist_ok=True)
        for body in list(getattr(fetcher, "bodies", None) or []) + bodies:
            path = folder / hashlib.sha256(body).hexdigest()
            if not path.exists():
                T._write(run, path, body)
        if isinstance(getattr(fetcher, "bodies", None), list):
            fetcher.bodies.clear()
        CT.write_text(cache_path, json.dumps(cache, indent=1, sort_keys=True) + "\n", "utf-8")
        rows = list(fetcher.log) if logged else extra
        CT.append_text(run / "fetch-log.jsonl", "".join(json.dumps({"run_id": meta.get("run_id"), **row}, sort_keys=True) + "\n"
                                                         for row in rows), "utf-8")
        if logged and isinstance(fetcher.log, list):
            fetcher.log.clear()
    return len(todo)


# holdout draw, holdout accept, holdout replace ----------------------------------------------------------------------
#
# The holdout in parts (trilix f86063d7): gate.py's 21 drawn ids, in drawn order, cut into parts of at most HOLDOUT_PART
# claims. Each part is one holdout agent with its own lease and its own accept; the accept keeps the part's rows in
# private/holdout-kept/<part>.json, and the accept that keeps the last part writes holdout.jsonl, once, whole. A part
# with no valid answer is replaced once by one part per claim (holdout replace); a part of one claim is never replaced.
# private/holdout-plan.json is the draw: its number, the run, the drawn ids, the parts, the replaced parts and the
# sha256 of both pass files when it was made. A new draw voids every part lease and every kept part.

def _holdout_plan_path(run):
    return pathlib.Path(run) / "private" / "holdout-plan.json"


def _kept_path(run, part):
    return pathlib.Path(run) / "private" / "holdout-kept" / f"{part}.json"


def _relay_name(part):
    return f"holdout-report-{part}.json"


def _pass_sha256(run):
    """(prove.jsonl's sha256, disprove.jsonl's): what a draw is bound to."""
    return tuple(hashlib.sha256((pathlib.Path(run) / f"{kind}.jsonl").read_bytes()).hexdigest()
                 for kind in ("prove", "disprove"))


def _cut(ids):
    """The drawn ids in parts h1, h2, ... of at most HOLDOUT_PART, in drawn order."""
    return [{"part": f"h{n + 1}", "ids": ids[i:i + HOLDOUT_PART]}
            for n, i in enumerate(range(0, len(ids), HOLDOUT_PART))]


def _read_plan(run):
    """The draw, or None when there is none or it can't be read."""
    plan = read_lease(_holdout_plan_path(run))  # a JSON object read as a lease is: None when it can't be
    if (plan is None or not isinstance(plan.get("parts"), list) or not isinstance(plan.get("replaced"), dict)
            or not isinstance(plan.get("ids"), list) or not isinstance(plan.get("draw"), int)):
        return None
    return plan


def _live_parts(plan):
    """[(part, its ids)] of the draw, in drawn order: a replaced part's place is held by its singles."""
    out = []
    for p in plan["parts"]:
        if not isinstance(p, dict) or not isinstance(p.get("part"), str) or not isinstance(p.get("ids"), list):
            continue
        if p["part"] in plan["replaced"]:
            out += [(f"{p['part']}.{n + 1}", [cid]) for n, cid in enumerate(p["ids"])]
        else:
            out.append((p["part"], p["ids"]))
    return out


def _part_ids(run, part, drawn):
    """The ids of the part in the live draw, or None: a name that isn't a part's, no draw, a draw of other ids, a part
    replaced or no part of it."""
    if not isinstance(part, str) or not HOLDOUT_PART_NAME.fullmatch(part):
        return None
    plan = _read_plan(run)
    if plan is None or plan["ids"] != drawn:
        return None
    return dict(_live_parts(plan)).get(part)


def _void_holdout(run):
    """Every part lease, every kept part and every relayed answer of an earlier draw, gone (a file or a link, the link
    itself; a folder is left)."""
    run = pathlib.Path(run)
    for folder in (run / "leases" / "holdout", run / "private" / "holdout-kept"):
        if folder.is_dir() and not folder.is_symlink():
            for name in os.listdir(folder):
                remove_relay(folder / name)
    remove_relay(run / "leases" / "holdout.json")  # the one lease of a holdout drawn before parts
    private = run / "private"
    if private.is_dir() and not private.is_symlink():
        for name in os.listdir(private):
            if name == "holdout-report.json" or (name.startswith("holdout-report-") and name.endswith(".json")):
                remove_relay(private / name)


def _part_line(run, part, ids, attempt, now):
    """A new lease for the part, and its line: part, ids, lease. Under the session lock."""
    token, lease = _new_lease(part, attempt, now)
    write_lease(run, holdout_lease_path(run, part), lease)
    return {"part": part, "ids": ids, "lease": token}


def _holdout_inputs(run_arg, command, inputs=None):
    """What draw, accept and replace check first, in this order: the run, the door, (draw's grading inputs,)
    NOT_GRADED, HOLDOUT_DONE."""
    meta = preflight(run_arg)
    door(meta, command)
    run = pathlib.Path(run_arg)
    if inputs is not None:
        # spec: read as: 's input refusals come before NOT_GRADED and HOLDOUT_DONE
        inputs(run)
    missing = [f for f in ("prove.jsonl", "disprove.jsonl") if not (run / f).is_file()]
    if missing:
        verb = "drawn" if command == "holdout draw" else "accepted" if command == "holdout accept" else "replaced"
        raise Refusal("NOT_GRADED", f"the holdout is {verb} only after both passes are written (grade finish); "
                                    f"missing {', '.join(missing)}")
    if (run / "holdout.jsonl").exists():
        # spec: read as: accept and replace refuse HOLDOUT_DONE too, as draw does, so holdout.jsonl is never replaced
        # (: "editing the holdout to agree defeats it"); accept checks it again under the lock
        raise Refusal("HOLDOUT_DONE", "holdout.jsonl exists: this run's holdout is done")
    return meta, run


def _drawn(run, meta):
    try:
        return K.drawn_ids(run, K.DRAW_N, meta["run_id"])
    except (OSError, ValueError, KeyError, TypeError):
        raise Refusal("INPUT_INVALID", "checks.jsonl can't be read for the draw") from None


def holdout_draw(run_arg):
    """: gate.py's 21 ids, seeded with the run id, cut into parts, each on a new lease with its agent's task."""
    got = {}
    meta, run = _holdout_inputs(run_arg, "holdout draw", lambda r: got.update(inputs=grading_inputs(r)))  # checked here
    _corpus, claims, _tools, meta, _models, _blocks = got["inputs"]
    by_id = dict(claims)
    drawn = _drawn(run, meta)
    stray = [cid for cid in drawn if cid not in by_id]
    if stray:
        raise Refusal("INPUT_INVALID", f"checks.jsonl lists {stray[0]}, which isn't a claim")
    ids = [cid for cid, _ in claims]
    _units(run, ids)
    settle = go_ahead(run, ids, claims, _tools, meta["run_id"])
    with T._held(run, "session"):
        _ledgers, now = settle()  # expired attempts end first (a kept answer is stored, review 15 #01)
        old = read_lease(_holdout_plan_path(run))
        attempt = old["draw"] + 1 if old is not None and isinstance(old.get("draw"), int) else 1
        # (review 16 S4): the relayed answers of an earlier draw go, under the lock, before the new leases; so do its
        # leases and its kept parts: a new draw replaces the whole holdout
        _void_holdout(run)
        prove_sha, disprove_sha = _pass_sha256(run)
        parts = _cut(drawn)
        plan = {"draw": attempt, "run_id": meta["run_id"], "ids": drawn, "parts": parts, "replaced": {},
                "prove_sha256": prove_sha, "disprove_sha256": disprove_sha}
        _write(run, _holdout_plan_path(run), RUN._dump(plan) + b"\n")
        lines = [_part_line(run, p["part"], p["ids"], attempt, now) for p in parts]
    return {"ids": drawn, "parts": [{**line, "task": holdout_task_text(run, line["part"], line["lease"])}
                                    for line in lines]}


def holdout_task_text(run, part, token):
    """ (amended, review 16 S2): a holdout part's whole task, from run.json's publisher, domain and run_id,
    grade_request.claims, grade_run._blocks, gate.drawn_ids and the draw's part. holdout draw and holdout replace print
    it, and the task tool returns it. Raises corpus.Refused or ValueError."""
    run = pathlib.Path(run)
    meta = _meta(run)
    by_id = dict(R.claims(run))
    try:
        drawn = K.drawn_ids(run, K.DRAW_N, meta["run_id"])
    except (OSError, ValueError, KeyError, TypeError):
        raise ValueError("checks.jsonl can't be read for the draw") from None
    stray = [cid for cid in drawn if cid not in by_id]
    if stray:
        raise ValueError(f"checks.jsonl lists {stray[0]}, which isn't a claim")
    ids = _part_ids(run, part, drawn)
    if ids is None:
        raise ValueError(f"{str(part)[:20]} isn't a part of this run's holdout draw: run holdout draw again")
    return HOLDOUT_FORMAT.format(run=run.resolve(), part=part, lease=token, publisher=meta["publisher"],
                                 domain=meta["domain"],
                                 batch=R.batch_text([(cid, by_id[cid]) for cid in ids], RUN._blocks(run, ids)))


def _holdout_rows(report, part_ids):
    """: gate.py's holdout rows, checked; one row for each of the part's ids, in its order, and no other.
    HOLDOUT_INVALID otherwise. No message names an id (issue #5)."""
    def bad(detail):
        return Refusal("HOLDOUT_INVALID", detail)
    if not isinstance(report, dict) or set(report) != {"rows"} or not isinstance(report["rows"], list):
        raise bad('the report must be {"rows": [{id, prove, disprove}, ...]}')
    rows, seen = {}, set()
    for n, row in enumerate(report["rows"], 1):
        if not isinstance(row, dict):
            raise bad(f"row {n} isn't an object")
        if set(row) - {"id", "prove", "disprove"}:
            raise bad(f"row {n} has a key other than id, prove and disprove")
        if "prove" not in row and "disprove" not in row:  # it would compare nothing, and pass (review 15 #06)
            raise bad(f"row {n} holds neither prove nor disprove")
        cid = row.get("id")
        # trilix f86063d7 (1): a part's rows are its own ids; another part's drawn id, or a claim not drawn, is refused
        if not isinstance(cid, str) or cid not in part_ids:
            raise bad(f"row {n}: its id isn't one of this part's claims")
        if cid in seen:
            raise bad(f"row {n}: an id is repeated")
        seen.add(cid)
        for which, (_field, allowed) in K.PASSES.items():
            # spec: read as: a row may leave out prove or disprove, as gate.py's format says ("a missing key
            # is not checked"); a list given must be non-empty
            if which in row:
                given = row[which]
                if (not isinstance(given, list) or not given
                        or not all(isinstance(g, str) and g in allowed for g in given)):
                    raise bad(f"row {n}: {which} must be a non-empty list of {', '.join(sorted(allowed))}")
        rows[cid] = {k: row[k] for k in ("id", "prove", "disprove") if k in row}
    missing = [cid for cid in part_ids if cid not in rows]
    if missing:
        # issue #5: never the id itself: the ids stay unknown to the grader until the holdout agent has them
        raise bad(f"a claim of this part is missing ({len(rows)} of {len(part_ids)} answered)")
    return [rows[cid] for cid in part_ids]


def holdout_report(path):
    """ (amended 25 Nov, a review): the holdout agent's answer as relayed, strict UTF-8, no BOM. The report
    is taken only when the text holds EXACTLY ONE top-level JSON object whose only key is "rows"; text around it is
    ignored. None, or two or more: HOLDOUT_INVALID. An object found is skipped whole, so one nested in it is never
    counted. No message here names an id."""
    try:
        data = pathlib.Path(path).read_bytes()
    except OSError:
        raise Refusal("HOLDOUT_INVALID", "report: the file can't be read") from None
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError:
        raise Refusal("HOLDOUT_INVALID", "report: the file isn't UTF-8") from None
    if text.startswith("\ufeff"):
        raise Refusal("HOLDOUT_INVALID", "report: the file isn't UTF-8 JSON without a BOM")
    # an object found is skipped whole: one nested in it is never counted
    reports = [v for v in JL.top_level_objects(text) if isinstance(v, dict) and list(v) == ["rows"]]
    if len(reports) != 1:
        raise Refusal("HOLDOUT_INVALID", 'report: the answer must hold exactly one JSON object whose only key is "rows"; '
                                         f"it holds {len(reports)}")
    value = reports[0]
    if depth(value) > MAX_DEPTH:
        raise Refusal("HOLDOUT_INVALID", f"report: nested deeper than {MAX_DEPTH} levels")
    return value


STALE = ("prove.jsonl or disprove.jsonl changed since the holdout draw, or a kept part isn't this draw's: run holdout "
         "draw again")


def _bound(kept, plan, part, ids):
    """Whether a kept part is this draw's: its run, draw, part and ids, and the pass files' sha256 at the draw."""
    return (isinstance(kept, dict) and kept.get("run_id") == plan.get("run_id") and kept.get("draw") == plan["draw"]
            and kept.get("part") == part and kept.get("ids") == ids
            and kept.get("prove_sha256") == plan.get("prove_sha256")
            and kept.get("disprove_sha256") == plan.get("disprove_sha256") and isinstance(kept.get("rows"), list))


def holdout_accept(run_arg, part, report_path):
    """: one part's relayed report, checked, kept; the accept that keeps the last part writes holdout.jsonl. Issue #5:
    it refuses what holdout draw refuses (NOT_GRADED, HOLDOUT_DONE), needs the part's live lease (NOT_DRAWN), and makes
    its checks and its writes under the session lock."""
    meta, run = _holdout_inputs(run_arg, "holdout accept")
    report = holdout_report(report_path)
    try:
        R.claims(run)
    except C.Refused as refused:
        raise _from_corpus(refused) from None
    drawn = _drawn(run, meta)

    def kept_already(ids):
        if ids is not None and os.path.lexists(_kept_path(run, part)):
            raise Refusal("PART_KEPT", f"{part}'s answer is kept: a kept part is never answered again")

    def drawn_for_this(ids):
        # issue #5: a draw's lease is what makes the ids the part's agent's: no live lease, no accept, and so no
        # refusal from here on that says anything about the ids (_holdout_rows is the first that could)
        if ids is None or not live(read_lease(holdout_lease_path(run, part)), _now()):
            raise Refusal("NOT_DRAWN", "no live lease for this holdout part: run holdout draw first")
    ids = _part_ids(run, part, drawn)
    kept_already(ids)
    drawn_for_this(ids)
    rows = _holdout_rows(report, ids)
    with T._held(run, "session"):
        # issue #5: the checks and the writes are one step: two accepts can't both write holdout.jsonl
        if (run / "holdout.jsonl").exists():
            raise Refusal("HOLDOUT_DONE", "holdout.jsonl exists: this run's holdout is done")
        if _part_ids(run, part, drawn) != ids:
            raise Refusal("NOT_DRAWN", "no live lease for this holdout part: run holdout draw first")
        kept_already(ids)
        drawn_for_this(ids)
        plan = _read_plan(run)
        # trilix f86063d7 (2): the answers are of the passes as they were drawn
        if _pass_sha256(run) != (plan.get("prove_sha256"), plan.get("disprove_sha256")):
            raise Refusal("HOLDOUT_STALE", STALE)
        parts = _live_parts(plan)
        others = [(p, pids) for p, pids in parts if p != part]
        kept = {p: read_lease(_kept_path(run, p)) for p, _ in others if os.path.lexists(_kept_path(run, p))}
        whole = None
        if len(kept) == len(others):  # this is the last part: every other one's rows, as kept, bound to this draw
            if not all(_bound(kept[p], plan, p, pids) for p, pids in others):
                raise Refusal("HOLDOUT_STALE", STALE)
            by_id = {r["id"]: r for p, _ in others for r in kept[p]["rows"] if isinstance(r, dict)}
            by_id.update({r["id"]: r for r in rows})
            whole = [by_id[cid] for cid in plan["ids"]]
        _write(run, _kept_path(run, part), RUN._dump({"run_id": plan.get("run_id"), "draw": plan["draw"], "part": part,
                                                       "ids": ids, "prove_sha256": plan.get("prove_sha256"),
                                                       "disprove_sha256": plan.get("disprove_sha256"),
                                                       "rows": rows}) + b"\n")
        lease = holdout_lease_path(run, part)
        if lease.exists():
            lease.unlink()
        if whole is None:
            return {"kept": part, "parts_left": len(others) - len(kept)}
        _write(run, run / "holdout.jsonl", "".join(json.dumps(r) + "\n" for r in whole).encode("utf-8"))
    return {"rows": len(whole)}


def holdout_replace(run_arg, part):
    """A part that gave no valid answer, replaced once by one part per claim (h3 -> h3.1, h3.2), each on a new lease
    with its agent's task; the part's own lease is void (trilix f86063d7 (c)). A part of one claim is never replaced:
    PART_SINGLE, and the holdout step stops there."""
    meta, run = _holdout_inputs(run_arg, "holdout replace")
    drawn = _drawn(run, meta)
    with T._held(run, "session"):
        ids = _part_ids(run, part, drawn)
        if ids is None:
            raise Refusal("NOT_DRAWN", "no such part in this run's holdout draw: run holdout draw first")
        if os.path.lexists(_kept_path(run, part)):
            raise Refusal("PART_KEPT", f"{part}'s answer is kept: a kept part is never replaced")
        if len(ids) < 2:
            raise Refusal("PART_SINGLE", f"{part} holds one claim: a part of one claim is never replaced")
        plan = _read_plan(run)
        plan["replaced"][part] = True
        _write(run, _holdout_plan_path(run), RUN._dump(plan) + b"\n")
        lease = holdout_lease_path(run, part)
        if lease.exists():
            lease.unlink()
        remove_relay(run / "private" / _relay_name(part))
        now = _now()
        lines = [_part_line(run, single, sids, plan["draw"], now) for single, sids in _live_parts(plan)
                 if single.startswith(f"{part}.")]
    return {"parts": [{**line, "task": holdout_task_text(run, line["part"], line["lease"])} for line in lines]}


# the plugin's commands (step 3) -------------------------------------------------------------------

def claude_binary():
    """(path, where from): the binary plugin check asks (amended 13 Nov). CLAUDE_CODE_EXECPATH when it is an
    absolute path to a regular, executable file (the running Claude Code sets it to itself); otherwise `claude` found on
    PATH, as an absolute path (QA 3), or None."""
    execpath = os.environ.get("CLAUDE_CODE_EXECPATH", "")
    if os.path.isabs(execpath) and os.path.isfile(execpath) and os.access(execpath, os.X_OK):
        return execpath, "execpath"
    found = shutil.which("claude")
    return (os.path.abspath(found) if found else None), "path"


def plugin_check(runs_root, toolkit_version):
    """: the Claude Code version, asked of the binary itself, against CLAUDE_CODE_MIN (the hook's own floor).
    It takes no run and writes nothing; a runs root that doesn't exist yet is ready and isn't created (QA 4)."""
    # spec: (QA 5) read as: the runs root is checked before the binary is asked; a link to a folder is one
    if os.path.lexists(runs_root) and not os.path.isdir(runs_root):
        raise Refusal("RUNS_ROOT_INVALID", f"{runs_root} is not a folder")
    binary, source = claude_binary()
    if binary is None:
        raise Refusal("CLAUDE_CODE_UNKNOWN", "no claude to ask: CLAUDE_CODE_EXECPATH isn't an executable file and "
                                             "PATH has no claude")
    try:  # an argument list, no shell; stdin is /dev/null, so it reads end of file at once
        done = subprocess.run([binary, "--version"], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL, timeout=CLAUDE_CODE_TIMEOUT)
    except subprocess.TimeoutExpired:
        raise Refusal("CLAUDE_CODE_UNKNOWN", f"{binary} --version gave no answer in {CLAUDE_CODE_TIMEOUT} seconds") \
            from None
    except (OSError, ValueError) as e:
        raise Refusal("CLAUDE_CODE_UNKNOWN", f"{binary} --version can't run: {e}") from None
    if done.returncode != 0:
        raise Refusal("CLAUDE_CODE_UNKNOWN", f"{binary} --version exited {done.returncode}")
    m = VERSION.search(done.stdout.decode("utf-8", "replace"))
    if m is None:
        raise Refusal("CLAUDE_CODE_UNKNOWN", f"{binary} --version printed no x.y.z version")
    version, said = tuple(int(x) for x in m.groups()), m.group(0)
    if version < CLAUDE_CODE_MIN:
        raise Refusal("CLAUDE_CODE_TOO_OLD", "argus-claims needs Claude Code %d.%d.%d or newer; " % CLAUDE_CODE_MIN
                      + f"{binary} --version says {said}")
    return {"status": "ready", "claude_code": said, "claude_code_from": source,
            "python": "%d.%d.%d" % sys.version_info[:3], "toolkit_version": toolkit_version,
            "runs_root": os.path.realpath(runs_root)}


def plugin_status(run_arg):
    """: {"next": the step the run command goes on from, "previous_run": run.json's, or None}. A read only: no
    lock, no file, not even under .locks/ (QA 10)."""
    meta = preflight(run_arg)
    door(meta, "plugin status")
    run = pathlib.Path(run_arg)

    def missing(name):
        return not (run / name).is_file()
    if not fetch_complete(run, meta):  # (review 16 S1b)
        step = "fetch"
    elif missing("claims.jsonl"):
        step = "list"
    elif missing("checks.jsonl") and missing("ranking.json"):  # ranked and selected before checked
        step = "rank"
    elif missing("checks.jsonl") and missing("selection.json"):
        step = "select"
    elif missing("checks.jsonl") and missing("split.json"):  # one fact per claim, after select and before check
        step = "split"
    elif missing("checks.jsonl") or check_left(run, meta):  # (review 16 S1)
        step = "check"
    elif missing("prove.jsonl") or missing("disprove.jsonl"):
        step = "grade"
    elif missing("holdout.jsonl"):
        step = "holdout"
    else:
        step = "gates"
    status = {"next": step, "previous_run": meta.get("previous_run")}
    if step == "grade":
        try:  # why each open lease is still open, read off its launch record and its grader's transcript
            leases = open_leases(run)
        except (OSError, ValueError):
            leases = []
        if leases:
            status["leases"] = leases
    return status


def check_left(run, meta):
    """ (review 16 S1): checks.jsonl records an http-get check as error:offline whose URL is fetchable (https,
    on a host in run.json's hosts), whatever http-cache.json holds. After a whole check there is none: the pre-fetch
    caches each such URL, and the second pass answers a cached URL from the cache. So one is left only when a check
    was cut between its two passes, before or after the pre-fetch's cache write."""
    hosts = run_hosts(meta)
    return any(_fetchable(url, hosts) for url in offline_urls(run))


def fetch_hosts(loopable, has_repo):
    """The hosts fetch.py writes into run.json for these sources : each url source's host, as urlsplit gives
    it (a url it can't split, or one with no host, adds none), and api.github.com and codeload.github.com when the run
    has a repository."""
    hosts = set()
    for source in loopable:
        if "url" not in source:
            if "file" in source:
                hosts.add(F.FILE_HOST)
            continue
        try:
            host = urllib.parse.urlsplit(source["url"]).hostname
        except ValueError:
            host = None
        if host:
            hosts.add(host.lower())
    if has_repo:
        hosts.update(("api.github.com", "codeload.github.com"))
    return hosts


def fetch_complete(run, meta):
    """ (review 16 S1b): fetch.py's own skip rule, read off the run's files; False while a second fetch would
    still fetch something, or would print NO_SOURCES. sources.sha256 alone can't say it: fetch.py writes it in its
    finally, also when its loop stopped part-way."""
    run = pathlib.Path(run)
    if not (run / "sources.sha256").is_file():  # 1
        return False
    # spec: rule 2 read as: strict UTF-8 JSON (no BOM), a list nested at most MAX_DEPTH levels; init's 1-50
    # count isn't asked again
    try:  # 2
        sources = JL.loads((run / "request-sources.json").read_bytes().decode("utf-8"))
    except (OSError, ValueError, RecursionError):
        return False
    if not isinstance(sources, list) or depth(sources) > MAX_DEPTH:
        return False
    try:  # 3
        cache = JL.loads((run / "http-cache.json").read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        return False
    if not isinstance(cache, dict):
        return False
    # the sources the loop would fetch: an object whose url, github_repo and social_profile, where present, are text
    # UTF-8 can hold (fetch.py:602-603)
    loopable = [s for s in sources if isinstance(s, dict)
                and all(isinstance(s[k], str) for k in F.SOURCE_KINDS if k in s) and F._utf8(s)]
    # 4: a page left (fetch.py:632-633); a file source is left the same way, under its file:// key
    if any(F.source_key(s) is not None and F.source_key(s) not in cache for s in loopable):
        return False
    the_repo = next((s["github_repo"] for s in sources if isinstance(s, dict) and "url" not in s
                     and "github_repo" in s and F._is_repo(s["github_repo"])), None)  # fetch.py:598-599
    has_repo = the_repo is not None and any("url" not in s and s.get("github_repo") == the_repo for s in loopable)
    if has_repo:  # 5
        repo = meta.get("repo")
        stored = isinstance(repo, dict) and repo.get("source") == the_repo and (run / "repo").is_dir()
        if f"github:{the_repo}" not in cache and not stored:  # fetch.py:613-615
            return False
    # (review 16 round 2, R2-N2): run.json's hosts hold every host fetch.py adds, read off its own writes: each
    # url source's host (fetch.py:626-631, for a cached URL too) and, with a repository, GitHub's two (:612). Its
    # finally writes run.json last, so a fetch stopped after sources.sha256 leaves them out
    # spec: read as: hosts are compared lower-cased, as run_hosts reads them for the pre-fetch and the tools
    if not fetch_hosts(loopable, has_repo) <= set(run_hosts(meta)):
        return False
    # 6: fetch.all_refused, with an entry that isn't an object counted as a refusal too
    # spec: rule 6 read as: an http-cache.json entry that isn't an object answered nothing, so it is a refusal
    if cache and all(not isinstance(e, dict) or not isinstance(e.get("status"), int) for e in cache.values()):
        return False
    return True


def _text(value):
    """: a value that isn't text is null."""
    return value if isinstance(value, str) else None


def _launch_ids(path):
    """The tool_use_ids of the launch rows whose lines are whole; a torn last line counts for nothing."""
    if not path.is_file():
        return set()
    ids = set()
    for raw in path.read_bytes().split(b"\n")[:-1]:  # the last piece is "" or a torn line
        try:
            row = JL.loads(raw.decode("utf-8"))
        except (ValueError, RecursionError):
            continue
        if isinstance(row, dict) and isinstance(row.get("tool_use_id"), str):
            ids.add(row["tool_use_id"])
    return ids


def launched_from_hook(stdin_text):
    """: the PostToolUse hook's input on Agent in, the one stderr line out (RECORDED or IGNORED
    <why>). One row per launch of a grader on its current lease goes to private/launches.jsonl, out of the fingerprint
    and of tools serve's reach; it never holds the lease token or the prompt, and it doesn't set model_differs."""
    try:
        hook_input = JL.loads(stdin_text)
    except (ValueError, RecursionError):
        hook_input = None
    if not isinstance(hook_input, dict):  # QA 13, as grade accept answers its own
        return "IGNORED input: not the PostToolUse hook's JSON"
    tool_input = hook_input.get("tool_input")
    agent_type = tool_input.get("subagent_type") if isinstance(tool_input, dict) else None
    kind = AGENTS.get(agent_type) if isinstance(agent_type, str) else None
    if hook_input.get("tool_name") != "Agent" or kind is None:  # step 1
        return "IGNORED launch: not an Agent launch of argus-claims:prover or argus-claims:disprover"
    prompt = tool_input.get("prompt")
    m = TASK_LINE.fullmatch(prompt.split("\n", 1)[0]) if isinstance(prompt, str) else None
    if m is None:  # step 2
        return "IGNORED task line: the prompt's first line isn't an argus-claims task line"
    if m["kind"] != kind:
        return f"IGNORED agent: {agent_type} can't take a {m['kind']} task"
    run, unit, attempt, token = pathlib.Path(m["run"]), m["unit"], int(m["attempt"]), m["lease"]
    try:  # step 3, as grade accept checks it; every failure is "stale", and nothing is written (QA 12)
        meta = preflight(run)
        door(meta, "grade launched")
        ids = [cid for cid, _ in R.claims(run)]
        ledger = RUN.units(run, ids).get((kind, unit))
    except (Refusal, C.Refused, ValueError, OSError):
        return "IGNORED stale"
    if not _current(ledger, read_lease(_lease_path(run, kind, unit)), attempt, token):
        return "IGNORED stale"
    response = hook_input.get("tool_response")
    response = response if isinstance(response, dict) else {}
    resolved = response.get("resolvedModel")
    row = {"tool_use_id": _text(hook_input.get("tool_use_id")), "pass": kind, "unit": unit, "attempt": attempt,
           "agent_type": agent_type, "agent_id": _text(response.get("agentId")), "status": _text(response.get("status")),
           "model_requested": R.MODEL, "model_resolved": resolved if isinstance(resolved, str) else "unknown",
           "model_param": _text(tool_input.get("model")), "effort_param": _text(tool_input.get("effort")),
           "launched_at": RUN._now(),
           # the launching session's transcript: with agent_id it names the grader's own (grader_path), the one record
           # of a grader Claude Code stops at its maxTurns, since it runs no SubagentStop hook for that stop
           "transcript_path": _text(hook_input.get("transcript_path"))}
    path = run / "private" / "launches.jsonl"
    with T._held(run, "launches"):
        # spec: step 4 read as: only a text tool_use_id can repeat one; a row whose id is null is never a
        # duplicate, and the check reads only whole lines, under the same lock as the append
        if row["tool_use_id"] is not None and row["tool_use_id"] in _launch_ids(path):
            return "IGNORED duplicate"
        path.parent.mkdir(exist_ok=True)
        if path.is_file():
            RUN._drop_torn(path)  # step 5: a write cut short leaves a line with no newline (as )
        CT.append_bytes(path, RUN._dump(row) + b"\n")
    return "RECORDED"


# merge's gates.json check --------------------------------------------------------------------------------

def gates_current(run_arg, baseline):
    """GATES_MISSING without gates.json; GATES_STALE when it's below version 2, its inputs_sha256 isn't the run's now,
    or its baseline isn't this merge's --baseline. A run is merged only as the gates last judged it."""
    run = pathlib.Path(run_arg)
    path = run / "gates.json"
    if not path.is_file():
        raise Refusal("GATES_MISSING", "no gates.json: run gates first")
    try:
        result = JL.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError):
        result = None
    version = result.get("version") if isinstance(result, dict) else None
    want = os.path.realpath(baseline) if baseline is not None else None
    if (not isinstance(version, int) or isinstance(version, bool) or version < 2
            or result.get("inputs_sha256") != G.inputs_sha256(run) or result.get("baseline") != want):
        raise Refusal("GATES_STALE", "gates.json was computed from other files: run gates again")
