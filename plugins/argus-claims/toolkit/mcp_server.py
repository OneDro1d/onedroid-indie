# SPDX-License-Identifier: Apache-2.0
"""`tools serve`: the session graders' tools as a local MCP server .

    python3 -I argus-claims.pyz tools serve --runs-root DIR

JSON-RPC 2.0 on stdio, one message per line: initialize, tools/list and tools/call (and ping). It exits when stdin
closes. Seven tools: repo_grep, repo_read, http_get and http_grep through grade_tools.Tools.run, with the API door's texts,
source_grep and source_read over the files sources.sha256 lists, read as the corpus reads them, and (review 16 S2)
task, which returns an agent's whole task, so the main session only ever relays the task's first line. Every call names
its run, unit and lease; before a tool runs, the run must be a folder directly under the runs root that passes
preflight and is the session door's, and the lease must be the unit's and still live. A search call renews the lease
and counts one tool call; past SESSION_TOOL_CALLS the tool doesn't run. task renews without counting, and a lister's
shard needs no lease. There is no general file read: the tools reach only listed sources/ files, repo/, the bodies of
URLs http_get fetched, and the texts the task commands print, never pass rows, ledgers' rows, holdout.jsonl, private/ or
model-calls.jsonl. A tool's exception text never reaches the agent. Stdlib only.
"""
import copy
import json
import logging
import os
import pathlib
import re
import sys
import threading
from concurrent.futures import ThreadPoolExecutor

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import askback  # noqa: E402
import corpus as C  # noqa: E402
import grade_request as R  # noqa: E402
import grade_tools as T  # noqa: E402
import rank  # noqa: E402
import split  # noqa: E402
import session as S  # noqa: E402

LOG = logging.getLogger("argus_claims.mcp_server")
WORKERS = 16  # tools/call runs on this many threads at most (issue #8); SKILL step 6 starts up to 16 background agents
PROTOCOL = "2025-06-18"
PROTOCOLS = ("2024-11-05", "2025-03-26", "2025-06-18")
IDS = ("run", "unit", "lease")
SENTENCE = "Every call also gives run, unit and lease exactly as your task line gives them."
OUTSIDE = "run outside the runs root"
NEED_IDS = "the input must hold run, unit and lease as text"
UNIT = re.compile(r"b[0-9]{3,}(?:\.[12])*")  # a unit, or a half of one (b001.1, b001.2.1): split units are graded
SHARD = re.compile(r"s[0-9]{3,}")  # a lister's shard, as list next names it
SPLIT_SHARD = re.compile(r"p[0-9]{3,}")  # a splitter's shard, as split next names it
RANK_SHARD = re.compile(r"r[0-9]{3,}")  # a ranker's shard, as rank next names it
ID_FIELDS = {"run": {"type": "string", "description": "The run folder, as run= in your task line."},
             "unit": {"type": "string", "description": "Your unit, as unit= in your task line (for the holdout, your part, as part= gives it)."},
             "lease": {"type": "string", "description": "Your lease token, as lease= in your task line."}}
TASK_LIMIT = 500000  # anthropic/maxResultSizeChars' documented ceiling: past it a result reaches the agent as a path
TASK_TOO_LONG = f"task: the task is longer than {TASK_LIMIT} characters, more than a tool result can carry"
SHARD_GONE = "shard unknown, changed or already listed"
TASK_TOOL = {  # exactly
    "name": "task",
    "description": "Return your whole task: the task line, then everything else the task holds. Call it first, with run, "
                   "unit and lease exactly as your task line gives them: the holdout gives its part as unit, and a "
                   "lister gives its shard as unit and none as lease.",
    "inputSchema": {"type": "object",
                    "properties": {"run": {"type": "string", "description": "The run folder, as run= in your task line."},
                                   "unit": {"type": "string",
                                            "description": "Your unit, as unit= in your task line: your part, as "
                                                           "part= in your task line, for the holdout, and your shard, "
                                                           "as shard= in your task line, for a lister."},
                                   "lease": {"type": "string", "description": "Your lease token, as lease= in your task "
                                                                              "line: none for a lister."}},
                    "required": ["run", "unit", "lease"],
                    "additionalProperties": False},
    "_meta": {"anthropic/maxResultSizeChars": TASK_LIMIT}}


def definitions():
    """The seven tools: the six search tools, each the API door's definition and text plus one sentence naming run, unit
    and lease, then task, last."""
    out = []
    for tool in R.TOOLS + T.SOURCE_TOOLS:
        schema = copy.deepcopy(tool["input_schema"])
        schema["properties"].update(copy.deepcopy(ID_FIELDS))
        schema["required"] = list(schema["required"]) + list(IDS)
        out.append({"name": tool["name"], "description": f"{tool['description']} {SENTENCE}", "inputSchema": schema})
    out.append(copy.deepcopy(TASK_TOOL))
    return out


NAMES = tuple(tool["name"] for tool in definitions())


class Server:
    def __init__(self, runs_root, version, fetcher=None):
        self.root = pathlib.Path(os.path.realpath(runs_root))
        self.version, self.fetcher = version, fetcher
        # (run, hosts) -> that run's robots.txt cache and its locks, when no fetcher was given. Only the cache is shared:
        # each call still gets its own Fetcher, because a Fetcher keeps every body it fetched (Fetcher.bodies, up to
        # 10 MB each) and its log until someone drains them, and nothing on this path does.
        self._robots, self._robots_lock = {}, threading.Lock()

    # one message ------------------------------------------------------------------------------------------------

    def handle(self, message):
        """The response to one JSON-RPC message, or None for a notification."""
        if not isinstance(message, dict) or message.get("jsonrpc") != "2.0" or not isinstance(message.get("method"), str):
            mid = message.get("id") if isinstance(message, dict) else None
            return _error(mid, -32600, "Invalid Request")
        method, params = message["method"], message.get("params")
        if "id" not in message:
            return None  # a notification (notifications/initialized and the like) gets no answer
        mid = message["id"]
        params = params if isinstance(params, dict) else {}
        if method == "initialize":
            asked = params.get("protocolVersion")
            return _result(mid, {"protocolVersion": asked if asked in PROTOCOLS else PROTOCOL,
                                 "capabilities": {"tools": {"listChanged": False}},
                                 "serverInfo": {"name": "argus-claims", "version": self.version}})
        if method == "ping":
            return _result(mid, {})
        if method == "tools/list":
            return _result(mid, {"tools": definitions()})
        if method == "tools/call":
            text, is_error = self.call(params.get("name"), params.get("arguments"))
            return _result(mid, {"content": [{"type": "text", "text": text}], "isError": is_error})
        return _error(mid, -32601, "Method not found")

    # one tool call ----------------------------------------------------------------------------------------------

    def call(self, name, arguments):
        """(text, is_error): 's checks, then the tool. Nothing the agent sends makes it raise."""
        # spec: read as: "is_error text" is MCP's tool result with isError true; a tool's own answer (its
        # input rule, "no match") is a plain result, as the API door sends it
        # spec: read as: tools serve doesn't refuse a --runs-root that isn't a folder; each call answers
        # "run outside the runs root"
        if name not in NAMES:
            return T.NO_SESSION_TOOL, True
        try:
            return self._task(arguments) if name == "task" else self._call(name, arguments)
        except Exception:  # noqa: BLE001 - never the exception's text to the agent
            LOG.warning("%s failed", name, exc_info=True)
            return f"{name}: the tool failed", True

    def _run(self, name, arguments):
        """(run, None) when the call's run passes 's run checks, else (None, the answer)."""
        try:
            run = pathlib.Path(os.path.realpath(arguments["run"]))
        except (OSError, ValueError):
            return None, (OUTSIDE, True)
        if run.parent != self.root or not run.is_dir():
            return None, (OUTSIDE, True)
        try:
            meta = S.preflight(run)
            S.door(meta, name)
        except S.Refusal as refusal:
            return None, (f"{refusal.code}: {refusal.detail}", True)
        return run, None

    def _call(self, name, arguments):
        if not isinstance(arguments, dict) or not all(isinstance(arguments.get(k), str) for k in IDS):
            return NEED_IDS, True
        run, refused = self._run(name, arguments)
        if refused is not None:
            return refused
        with T._held(run, "session"):  # the lease is renewed and the call counted, never during the tool's work
            now = S._now()
            found = _lease(run, arguments["unit"], arguments["lease"], now)
            if found is None:
                return S.LEASE_GONE, True
            path, lease = found
            lease["tool_calls"] = (lease.get("tool_calls") if isinstance(lease.get("tool_calls"), int) else 0) + 1
            lease["renewed_at"], lease["expires_at"] = now, now + S.LEASE_SECONDS
            S.write_lease(run, path, lease)
            over = lease["tool_calls"] > S.SESSION_TOOL_CALLS
        if over:
            return S.TOOL_LIMIT, True
        rest = {k: v for k, v in arguments.items() if k not in IDS}
        tools = T.Tools(run, fetcher=self.fetcher, sources=True)
        if self.fetcher is None:  # one robots.txt cache per run (issue #8), a fresh Fetcher per call
            with self._robots_lock:
                shared = self._robots.setdefault((run, tools.hosts), ({}, threading.Lock(), {}))
            f = tools.fetcher
            f.robots, f._robots_guard, f._robots_locks = shared
        return tools.run(name, rest), False

    def _task(self, arguments):
        """: the agent's whole task, as the command that printed its header builds it. The shape
        check comes first, as for the other five ( R2-10); then the run checks; then a grader's or the holdout's
        lease, renewed but never counted, or a lister's shard, whose lease isn't read (R2-9)."""
        if (not isinstance(arguments, dict) or set(arguments) != set(IDS)
                or not all(isinstance(arguments[k], str) for k in IDS)):
            return NEED_IDS, True
        run, refused = self._run("task", arguments)
        if refused is not None:
            return refused
        unit, token = arguments["unit"], arguments["lease"]
        if SHARD.fullmatch(unit):
            return self._shard(run, unit)
        if RANK_SHARD.fullmatch(unit):
            return self._rank_shard(run, unit)
        if SPLIT_SHARD.fullmatch(unit):
            return self._split_shard(run, unit)
        with T._held(run, "session"):  # renewed, and tool_calls left as it is: reading one's task isn't a search
            now = S._now()
            found = _lease(run, unit, token, now)
            if found is None:
                return S.LEASE_GONE, True
            path, lease = found
            lease["renewed_at"], lease["expires_at"] = now, now + S.LEASE_SECONDS
            S.write_lease(run, path, lease)
        try:  # outside the lock: the same functions the commands use
            if S.HOLDOUT_PART_NAME.fullmatch(unit):
                text = S.holdout_task_text(run, unit, token)
            elif unit == "breaker":
                text = askback.task_text(run, token)
            elif unit == "revise":
                text = askback.revise_task_text(run, token)
            else:
                text = S.task_text(run, path.parent.name, unit, lease.get("attempt"), token)
        except C.Refused as refused_:
            return str(refused_), True
        except ValueError as e:
            return f"INPUT_INVALID: {e}", True
        return _sized(text)

    def _rank_shard(self, run, shard):
        """A ranker's task: rank next's task for the shard, while rank/plan.json still holds it as rank next planned
        it and the run is neither ranked nor selected. A read only, like a lister's; no lease."""
        if (run / "ranking.json").exists() or (run / "selection.json").exists() or not (run / "claims.jsonl").exists():
            return SHARD_GONE, True
        try:
            plan = JL.loads((run / "rank" / "plan.json").read_text(encoding="utf-8"))
        except (OSError, ValueError, RecursionError):
            return SHARD_GONE, True
        shards = plan.get("shards") if isinstance(plan, dict) else None
        if not isinstance(shards, list) or shard not in [s.get("shard") for s in shards if isinstance(s, dict)]:
            return SHARD_GONE, True
        try:
            data, lines = rank.rank_plan(run)
        except S.Refusal as refusal:
            return f"{refusal.code}: {refusal.detail}", True
        if data != plan:
            return SHARD_GONE, True
        return _sized(next(line["task"] for line in lines if line["shard"] == shard))

    def _split_shard(self, run, shard):
        """A splitter's task: split next's task for the shard, while split/plan.json still holds it as split next planned
        it and the run is neither split nor checked. A read only; no lease."""
        if (run / "split.json").exists() or (run / "checks.jsonl").exists() or not (run / "claims.jsonl").exists():
            return SHARD_GONE, True
        try:
            plan = JL.loads((run / "split" / "plan.json").read_text(encoding="utf-8"))
        except (OSError, ValueError, RecursionError):
            return SHARD_GONE, True
        shards = plan.get("shards") if isinstance(plan, dict) else None
        if not isinstance(shards, list) or shard not in [s.get("shard") for s in shards if isinstance(s, dict)]:
            return SHARD_GONE, True
        try:
            data, lines = split.split_plan(run)
        except S.Refusal as refusal:
            return f"{refusal.code}: {refusal.detail}", True
        if data != plan:
            return SHARD_GONE, True
        return _sized(next(line["task"] for line in lines if line["shard"] == shard))

    def _shard(self, run, shard):
        """: list next's task for the shard, while lister/plan.json still holds it as list next planned it. A
        read only: no lock, no lease, no file."""
        if (run / "claims.jsonl").exists():
            return SHARD_GONE, True
        try:
            plan = JL.loads((run / "lister" / "plan.json").read_text(encoding="utf-8"))
        except (OSError, ValueError, RecursionError):
            return SHARD_GONE, True
        shards = plan.get("shards") if isinstance(plan, dict) else None
        if not isinstance(shards, list) or shard not in [s.get("shard") for s in shards if isinstance(s, dict)]:
            return SHARD_GONE, True
        try:
            data, lines = S.lister_plan(run)
        except S.Refusal as refusal:
            return f"{refusal.code}: {refusal.detail}", True
        if data != plan:  # the pages, the previous run or the run's sources moved since list next
            return SHARD_GONE, True
        return _sized(next(line["task"] for line in lines if line["shard"] == shard))


def _sized(text):
    """ step 6 ( R2-3): a task over TASK_LIMIT UTF-16 code units, as JavaScript counts a string, is
    refused; it would reach the agent as a file path it has no tool to read."""
    # spec: step 6 read as: a lone surrogate counts as one code unit, as JavaScript counts it
    if len(text.encode("utf-16-le", "surrogatepass")) // 2 > TASK_LIMIT:
        return TASK_TOO_LONG, True
    return text, False


def _lease(run, unit, token, now):
    """(path, lease) when the token is the unit's live lease: leases/<pass>/<unit>.json, or leases/holdout/<part>.json
    for a holdout part (h1, h2, ..., h3.1); None otherwise."""
    if S.HOLDOUT_PART_NAME.fullmatch(unit):
        paths = [S.holdout_lease_path(run, unit)]
    elif unit == "breaker":
        paths = [askback.lease_path(run)]
    elif unit == "revise":
        paths = [askback.revise_lease_path(run)]
    elif UNIT.fullmatch(unit):
        paths = [S._lease_path(run, kind, unit) for kind in R.KINDS]
    else:
        return None
    digest = S.token_sha256(token)
    for path in paths:
        lease = S.read_lease(path)
        if lease is not None and lease.get("token_sha256") == digest and S.live(lease, now):
            return path, lease
    return None


def _result(mid, result):
    return {"jsonrpc": "2.0", "id": mid, "result": result}


def _error(mid, code, message):
    return {"jsonrpc": "2.0", "id": mid, "error": {"code": code, "message": message}}


def serve(runs_root, version, stdin=None, stdout=None, fetcher=None):
    """Answer one message per line until stdin closes, then wait for the calls in flight. Returns 0.

    A tools/call runs on a pool of WORKERS threads, so a slow http_get or grep stalls no other call (issue #8); every
    other method (initialize, ping, tools/list, bad input) is answered on the reading thread, so it never queues behind a
    tool. Each answer is one line, written and flushed under one lock; it carries its own request's id."""
    stdin = stdin if stdin is not None else sys.stdin
    stdout = stdout if stdout is not None else sys.stdout
    server = Server(runs_root, version, fetcher)
    source = getattr(stdin, "buffer", stdin)
    out_lock = threading.Lock()

    def send(response):
        if response is not None:
            with out_lock:
                stdout.write(json.dumps(response) + "\n")
                stdout.flush()

    def work(message):
        try:
            response = server.handle(message)
        except Exception:  # noqa: BLE001 - server.call never raises; this keeps a worker's failure from losing the id
            LOG.warning("tools/call failed", exc_info=True)
            response = _error(message.get("id"), -32603, "Internal error")
        try:
            send(response)
        except Exception:  # noqa: BLE001 - a closed stdout: nothing can be told, and the other calls go on
            LOG.warning("answer not written", exc_info=True)

    with ThreadPoolExecutor(max_workers=WORKERS, thread_name_prefix="argus-tool") as pool:  # exit waits for the calls
        for raw in source:
            if isinstance(raw, bytes):
                try:
                    raw = raw.decode("utf-8")
                except UnicodeDecodeError:
                    raw = None
            if raw is not None and not raw.strip():
                continue
            try:
                message = JL.loads(raw) if raw is not None else None
                if (isinstance(message, dict) and message.get("method") == "tools/call" and "id" in message
                        and message.get("jsonrpc") == "2.0"):
                    pool.submit(work, message)
                    continue
                response = server.handle(message) if raw is not None else _error(None, -32700, "Parse error")
            except (ValueError, RecursionError):
                response = _error(None, -32700, "Parse error")
            send(response)
    return 0
