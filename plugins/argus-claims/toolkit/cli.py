# SPDX-License-Identifier: Apache-2.0
"""The argus-claims command line (step 1): one front for the stages that exist.

Step 2 adds the session door's commands: list, grade next/accept/finish, holdout, tools serve. Step 3 adds
the plugin's: plugin check, plugin status, and grade launched --from-hook.

    python3 -I argus-claims.pyz init <run> --publisher P --domain D --sources FILE --front-door session|service
                                       (--exclusions FILE | --no-exclusions) [--previous-run DIR | --no-previous-run]
    python3 -I argus-claims.pyz fetch <run> [--extra-blocked CIDR ...]
    python3 -I argus-claims.pyz list next <run> [--header-only] | list accept <run> <proposals.json>
    python3 -I argus-claims.pyz rank next <run> [--header-only] | rank accept <run> <answers.json>
    python3 -I argus-claims.pyz split next <run> [--header-only] | split accept <run> <answers.json>
    python3 -I argus-claims.pyz select <run> (--max N --importance high|medium|low | --from-settings)
    python3 -I argus-claims.pyz check <run>
    python3 -I argus-claims.pyz corpus export <run> (corpus/<file>.txt per saved source, line n = the corpus's line n)
    python3 -I argus-claims.pyz grade next <run> --pass prove|disprove [--header-only] (session door)
    python3 -I argus-claims.pyz grade accept --from-hook (the SubagentStop hook's JSON on stdin; never exits 2)
    python3 -I argus-claims.pyz grade finish <run>
    python3 -I argus-claims.pyz holdout draw <run> [--header-only] | holdout accept <run> <report.json>
    python3 -I argus-claims.pyz askback ask <run> | askback draw <run> [--header-only] | askback accept <run> <report.json> (after the witness)
    python3 -I argus-claims.pyz revise draw <run> [--header-only] | revise accept <run> <report.json> (after askback)
    python3 -I argus-claims.pyz tools serve --runs-root DIR (an MCP server on stdio)
    python3 -I argus-claims.pyz gates <run> [--baseline DIR] [--previous DIR] [--flip-rate X]
    python3 -I argus-claims.pyz merge <run> [--baseline DIR]
    python3 -I argus-claims.pyz grade run <run> --budget-usd N [--in-flight K] [--limit M] (ANTHROPIC_API_KEY)
    python3 -I argus-claims.pyz plugin check --runs-root DIR (the Claude Code version: one ready line, no run)
    python3 -I argus-claims.pyz plugin status <run> (the step a run goes on from; a read)
    python3 -I argus-claims.pyz grade launched --from-hook (the PostToolUse hook's JSON on stdin; never exits 2)
    python3 -I argus-claims.pyz version

Each command that takes <run> but init reads run.json first . The wrapped stages get the
arguments their scripts would, so stdout, the files and the exit code are the script's ; the session door's
commands are session.py's, and tools serve is mcp_server.py's. Exit codes: 0 done, 1 the stage's own "not done", 2 a
usage error, 3 a refusal: one stderr line `<CODE>: <detail>` . From the source tree,
`python3 -I cli.py ...` runs the same commands with toolkit_version "source". Stdlib only.
"""
import argparse
import contextlib
import json
import logging
import math
import os
import pathlib
import re
import sys
import threading
import zipimport

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import askback  # noqa: E402
import claims_harness  # noqa: E402
import corpus  # noqa: E402
import fetch  # noqa: E402
import gates  # noqa: E402
import grade_request  # noqa: E402
import grade_run  # noqa: E402
import transport  # noqa: E402
import locate  # noqa: E402
import mcp_server  # noqa: E402
import merge_run  # noqa: E402
import movement  # noqa: E402
import rank  # noqa: E402
import session  # noqa: E402
import split  # noqa: E402

RUN_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}")
HEADER_HELP = ("print the task's first line as \"header\" in place of the task; the agent reads the task with the "
               "task tool")
DOORS = session.DOORS
SOURCES_MAX = 50
DETAIL_MAX = 300
OUTCOME_MAX = DETAIL_MAX + 40  # a hook-mode outcome line, as written (R2-7)
MAX_DEPTH = session.MAX_DEPTH  # nesting of the sources or exclusions init accepts (steps 5, 6)
Refusal = session.Refusal  # one class, so a refusal raised in session.py is this command line's refusal
preflight = session.preflight  # shared with the hook and tools serve
_read_json = session.read_json
_depth = session.depth


def toolkit_version():
    """The zip's VERSION, or "source" outside a zip ."""
    loader = globals().get("__loader__")
    if isinstance(loader, zipimport.zipimporter):
        return loader.get_data(os.path.join(loader.archive, "VERSION")).decode("ascii").strip()
    return "source"


def as_written(text, limit):
    """ (review 16 p05): the text as stderr writes it, cut to `limit` characters. Every run of whitespace becomes
    one space; the text is encoded with stderr's encoding and backslashreplace, then decoded back, so the surrogate
    escape of a non-UTF-8 path byte counts as the six characters (\\udcff) stderr writes for it; then it is cut."""
    text = " ".join(str(text).split())
    encoding = getattr(sys.stderr, "encoding", None) or "utf-8"
    try:
        text = text.encode(encoding, "backslashreplace").decode(encoding)
    except LookupError:
        text = text.encode("utf-8", "backslashreplace").decode("utf-8")
    return text[:limit]


def _line(code, detail):
    sys.stderr.write(f"{code}: {as_written(detail, DETAIL_MAX)}\n")  # (amended): 300 characters as written


def _holdable(value):
    """Raises ValueError when run.json's writer couldn't write `value`: nesting deeper than MAX_DEPTH, a fixed limit
    rather than whatever the call stack allows at that moment, or text UTF-8 can't encode (steps 5, 6)."""
    if _depth(value) > MAX_DEPTH:
        raise ValueError(f"nested deeper than {MAX_DEPTH}")
    json.dumps(value, indent=1, ensure_ascii=False).encode("utf-8")


def _target(run_arg):
    """The folder init writes: the parent as the OS resolves it (symlinks and `..` followed), then the last part. So
    `link/../run` is the folder every other command reads, and `new/..` is the folder it ends in (review 13 rounds 2
    and 3), not one that only exists on paper. Under ARGUS_CLAIMS_RUNS_ROOT (onedroid audit sets it) the folder must be a
    direct child of that root: the same check preflight makes for every other command."""
    session.check_run_root(run_arg)
    path = pathlib.Path(run_arg)
    prefix = pathlib.Path(path.anchor or ".")
    for part in path.parts[1:] if path.anchor else path.parts:
        if part == ".." and not prefix.is_dir():  # realpath would read it as text: a folder only on paper (round 4)
            raise Refusal("BAD_RUN_ID", f"{run_arg}: '..' after {prefix}, which isn't a folder")
        prefix = prefix / part
    if path.name in ("", ".", ".."):
        return pathlib.Path(os.path.realpath(path))
    return pathlib.Path(os.path.realpath(path.parent)) / path.name


def _write_new(path, data):
    """A new file, never one that exists (another init's), created with the umask's mode. A failed write removes it."""
    f = open(path, "xb")
    try:
        with f:
            f.write(data)
    except BaseException:
        path.unlink()
        raise


def _write_run(a, run, sources_bytes, data):
    """The folder, then request-sources.json and run.json, each created new . A file that appeared since the
    RUN_EXISTS check is RUN_EXISTS; any other OSError is RUN_NOT_WRITABLE. Either way, what this wrote is removed, the
    folders it made included, and nothing else is touched (steps 1 and 7)."""
    made = []  # `run` is _target's: absolute, its parent real, so no `..` here
    for folder in (run, *run.parents):
        if os.path.lexists(folder):
            break
        made.append(folder)
    written = []
    try:
        run.mkdir(parents=True, exist_ok=True)
        for name, content in (("request-sources.json", sources_bytes), ("run.json", data)):
            _write_new(run / name, content)
            written.append(run / name)
    except OSError as e:
        for path in written:
            try:
                path.unlink()
            except OSError:
                pass
        for folder in made:
            try:
                folder.rmdir()
            except OSError:
                break
        if isinstance(e, FileExistsError):
            raise Refusal("RUN_EXISTS", f"{a.run}: a run appeared while init was writing") from None
        raise Refusal("RUN_NOT_WRITABLE", f"{a.run}: {e}") from None


def cmd_init(a):
    try:
        run = _target(a.run)
        taken = (run / "run.json").exists() or (run.exists() and not (run.is_dir() and not any(run.iterdir())))
        name = run.resolve().name
    except (OSError, RuntimeError) as e:
        raise Refusal("RUN_NOT_WRITABLE", f"{a.run}: {e}") from None
    if taken:
        raise Refusal("RUN_EXISTS", f"{a.run}: already holds a run or other files")
    if not RUN_ID.fullmatch(name):
        raise Refusal("BAD_RUN_ID", f"{name!r}: a run id is 1-64 letters, digits, '.', '_' or '-', starting with a "
                                    "letter or digit")
    for value, rule in ((a.publisher, grade_request._publisher), (a.domain, grade_request._domain)):
        try:
            rule(value)  # the rules the grader's prompt is built with
        except ValueError as e:
            raise Refusal("INPUT_INVALID", str(e)) from None
    previous = None  # after the domain, before the sources file
    if a.previous_run is not None:
        previous = session.check_previous(a.previous_run, a.domain)
    elif a.no_previous_run:
        previous = "none"
    session.check_init_sources(a.sources)  # under onedroid audit: only the sources file Go wrote
    sources_bytes, sources = _read_json(a.sources, "sources", "INPUT_INVALID")
    if not isinstance(sources, list) or not 1 <= len(sources) <= SOURCES_MAX:
        raise Refusal("INPUT_INVALID", f"sources: a JSON list of 1-{SOURCES_MAX} sources")
    try:
        _holdable(sources)  # fetch writes their hosts into run.json
    except ValueError:
        raise Refusal("INPUT_INVALID", "sources: text run.json can't hold (a lone surrogate) or nesting too deep") \
            from None
    rules = []
    if a.exclusions is not None:
        _, rules = _read_json(a.exclusions, "exclusions", "BAD_EXCLUSIONS")
        try:
            if not isinstance(rules, list):
                raise TypeError("not a list")
            locate.check_rules(rules)
            _holdable(rules)  # run.json holds them
        except (ValueError, AttributeError, TypeError):
            raise Refusal("BAD_EXCLUSIONS", f"an exclusion rule locate.py refuses: {rules!r}") from None
    meta = {"run_id": name, "publisher": a.publisher, "domain": a.domain, "front_door": a.front_door,
            "exclusions": rules}
    if previous is not None:  # with neither flag, run.json is 's byte for byte
        meta["previous_run"] = previous
    meta["toolkit_version"] = toolkit_version()
    data = (json.dumps(meta, indent=1, ensure_ascii=False) + "\n").encode("utf-8")
    _write_run(a, run, sources_bytes, data)
    print(json.dumps({"run_id": name, "run_dir": str(run.resolve())}))
    return 0


def cmd_fetch(a):
    preflight(a.run)
    sources = os.path.join(a.run, "request-sources.json")
    if not os.path.isfile(sources):
        raise Refusal("INPUT_INVALID", "request-sources.json missing")
    extra = [arg for cidr in a.extra_blocked for arg in ("--extra-blocked", cidr)]
    return _stage("fetch", fetch.main, [a.run, sources, *extra])


def cmd_check(a):
    preflight(a.run)
    if not os.path.isfile(os.path.join(a.run, "claims.jsonl")):
        raise Refusal("NO_CLAIMS", "no claims.jsonl in the run")
    if not os.path.isfile(os.path.join(a.run, "sources.sha256")):
        raise Refusal("NOT_FETCHED", "no sources.sha256 in the run; run fetch first")
    argv = ["claims_harness.py", "check", a.run, "--offline"]
    code = _stage("check", claims_harness.main, argv)
    if code != 0:
        return code
    # the URLs the first pass couldn't read, fetched through the guard into the cache; then the harness runs
    # offline again and its checks.jsonl is final. With none to fetch, check is 's, byte for byte .
    # spec: read as: each pass prints its own lines, so a check that pre-fetched prints both passes' lines
    if _stage("check", lambda _argv: session.prefetch(a.run), None):
        code = _stage("check", claims_harness.main, argv)
    return code


def cmd_corpus_export(a):
    """RUN/corpus/<file>.txt for each saved source, line n = the corpus's text of line n, and corpus/index.json."""
    preflight(a.run)
    def export(_argv):
        try:
            return corpus.export(a.run)
        except corpus.Refused as refused:
            raise session._from_corpus(refused) from None

    count = _stage("corpus export", export, None)
    print(json.dumps({"files": count, "index": os.path.join(a.run, "corpus", "index.json")}))
    return 0


def cmd_gates(a):
    preflight(a.run)
    args = [a.run, "--out", os.path.join(a.run, "gates.json")]
    for flag, value in (("--baseline", a.baseline), ("--previous", a.previous), ("--flip-rate", a.flip_rate)):
        if value is not None:
            args += [flag, value]
    return _stage("gates", gates.main, args)


def cmd_merge(a):
    meta = preflight(a.run)
    _stage("merge", lambda _argv: session.gates_current(a.run, a.baseline), None)  # before merge_run
    code = _stage("merge", merge_run.main, [a.run, "--run-id", meta["run_id"], "--domain", meta["domain"]])
    if code == 0 and a.baseline is not None:
        code = _stage("merge", movement.main, [a.baseline, a.run, "--json", os.path.join(a.run, "movement.json"),
                                               "--md", os.path.join(a.run, "MOVEMENT.md")])
    return code


def cmd_grade_run(a):
    """The API door (3c-11): both passes through the Claude API, the key from ANTHROPIC_API_KEY only."""
    meta = preflight(a.run)
    if meta.get("front_door") != "service":
        raise Refusal("WRONG_DOOR", "grade run is the API door; this run is the session door's")
    limit = threading.BoundedSemaphore(a.limit) if a.limit is not None else None  # one semaphore both passes share
    out = _stage("grade run", lambda _argv: grade_run.grade_run(a.run, transport=transport.Transport(),
                                                                budget_usd=a.budget_usd, in_flight=a.in_flight,
                                                                limit=limit), None)
    print(json.dumps({"status": out.status, "code": out.code, "detail": out.detail, "spent_usd": out.spent_usd,
                      "counts": out.counts}))
    return 0 if out.status == "done" else 1


def _shown(line, header_only):
    """ (review 16 S2): with --header-only, the task's first line as "header" in place of the task."""
    return session.header_only(line) if header_only else line


def cmd_grade_next(a):
    """: the next unit of the pass on a lease, and its task (or,, its header)."""
    line = _stage("grade next", lambda _argv: session.grade_next(a.run, a.kind), None)
    print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_grade_finish(a):
    """: the pass files when every unit has rows; otherwise what's left, exit 1."""
    code, line = _stage("grade finish", lambda _argv: session.grade_finish(a.run), None)
    print(json.dumps(line))
    return code


def cmd_list_next(a):
    """: the lister's shards, one JSON line each (or,, each shard's header), and lister/plan.json."""
    for line in _stage("list next", lambda _argv: session.list_next(a.run), None):
        print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_list_accept(a):
    """: the proposals of every shard through lister.assemble, into claims.jsonl and the files beside it."""
    print(json.dumps(_stage("list accept", lambda _argv: session.list_accept(a.run, a.proposals), None)))
    return 0


def cmd_rank_next(a):
    """: the ranker's shards, one JSON line each (or, with --header-only, each shard's header), and rank/plan.json."""
    for line in _stage("rank next", lambda _argv: rank.rank_next(a.run), None):
        print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_rank_accept(a):
    """: the rankers' answers, checked and merged into ranking.json."""
    print(json.dumps(_stage("rank accept", lambda _argv: rank.rank_accept(a.run, a.answers), None)))
    return 0


def cmd_select(a):
    """: the claims to check, into claims.jsonl (claims-all.jsonl keeps the whole list) and selection.json."""
    if a.from_settings:
        if a.max is not None or a.importance is not None:
            raise Refusal("INPUT_INVALID", "select: --from-settings takes no --max or --importance")
        limit, floor = _stage("select", lambda _argv: rank.settings_for(a.run), None)
    else:
        limit = rank.DEFAULT_MAX if a.max is None else a.max
        floor = rank.DEFAULT_IMPORTANCE if a.importance is None else a.importance
    print(json.dumps(_stage("select", lambda _argv: rank.select(a.run, limit, floor), None)))
    return 0


def cmd_split_next(a):
    """: the splitter's shards, one JSON line each (or, with --header-only, each shard's header), and split/plan.json."""
    for line in _stage("split next", lambda _argv: split.split_next(a.run), None):
        print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_split_accept(a):
    """: the splitters' answers, checked; claims.jsonl gets each split claim's children."""
    print(json.dumps(_stage("split accept", lambda _argv: split.split_accept(a.run, a.answers), None)))
    return 0


def cmd_holdout_draw(a):
    """: the drawn ids in parts, each on a lease with its holdout agent's task (or,, its header)."""
    line = _stage("holdout draw", lambda _argv: session.holdout_draw(a.run), None)
    print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_holdout_replace(a):
    """A part with no valid answer, replaced once by one part per claim, each on a lease with its task (or header)."""
    line = _stage("holdout replace", lambda _argv: session.holdout_replace(a.run, a.part), None)
    print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_askback_ask(a):
    """The whole breaker step through OpenRouter (OPENROUTER_API_KEY); NO_BREAKER_KEY without one."""
    print(json.dumps(_stage("askback ask", lambda _argv: askback.ask(a.run), None)))
    return 0


def cmd_askback_draw(a):
    """The claims the breaker is asked about, on a lease, and its task (or its header); unit null: none to ask."""
    line = _stage("askback draw", lambda _argv: askback.draw(a.run), None)
    print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_askback_accept(a):
    """The breaker's answer, checked, into askback/breaker.jsonl."""
    print(json.dumps(_stage("askback accept", lambda _argv: askback.accept(a.run, a.report), None)))
    return 0


def cmd_revise_draw(a):
    """The can't-tells sent back to their author, on a lease, and its task (or its header); unit null: none."""
    line = _stage("revise draw", lambda _argv: askback.revise_draw(a.run), None)
    print(json.dumps(_shown(line, a.header_only)))
    return 0


def cmd_revise_accept(a):
    """The author's answer, every quote checked, into askback/revised.jsonl."""
    print(json.dumps(_stage("revise accept", lambda _argv: askback.revise_accept(a.run, a.report), None)))
    return 0


def cmd_holdout_accept(a):
    """: a holdout part's report, checked and kept; the last part kept writes holdout.jsonl."""
    print(json.dumps(_stage("holdout accept", lambda _argv: session.holdout_accept(a.run, a.part, a.report), None)))
    return 0


def cmd_tools_serve(a):
    """: the agents' tools as an MCP server on stdio, until stdin closes. No run, so no preflight."""
    return mcp_server.serve(a.runs_root, toolkit_version())


def cmd_version(a):
    print(json.dumps({"toolkit_version": toolkit_version(), "python": "%d.%d.%d" % sys.version_info[:3]}))
    return 0


def cmd_plugin_check(a):
    """: ask Claude Code its version; one ready line, or a refusal. No run, so no preflight; writes nothing."""
    print(json.dumps(_stage("plugin check", lambda _argv: session.plugin_check(a.runs_root, toolkit_version()), None)))
    return 0


def cmd_plugin_status(a):
    """: the step the run command goes on from, and run.json's previous_run. A read only."""
    print(json.dumps(_stage("plugin status", lambda _argv: session.plugin_status(a.run), None)))
    return 0


class Usage(Exception):
    pass


class _HookParser(argparse.ArgumentParser):
    """grade accept's parser: a usage error is USAGE, exit 3, never argparse's exit 2, which would hand stderr to the
    grader as an error ."""

    def error(self, message):
        raise Usage(message)


def hook_parser():
    p = _HookParser(prog="argus-claims grade accept",
                    description="the SubagentStop hook: check a grader's answer and store its rows, or block with the "
                                "follow-up (reads the hook's JSON on stdin)")
    p.add_argument("--from-hook", action="store_true", required=True,
                   help="read the SubagentStop hook's input on stdin (the only mode)")
    return p


def launched_parser():
    p = _HookParser(prog="argus-claims grade launched",
                    description="the PostToolUse hook on Agent: record a grader's launch in private/launches.jsonl "
                                "(reads the hook's JSON on stdin)")
    p.add_argument("--from-hook", action="store_true", required=True,
                   help="read the PostToolUse hook's input on stdin (the only mode)")
    return p


def launched_main(argv):
    """: hook mode, as grade accept's . Stdout is always empty, one stderr line names the outcome
    (RECORDED or IGNORED <why>), exit 0; a usage error is USAGE and a crash STAGE_ERROR, exit 3, never 2. --help is
    argparse's own, exit 0 (QA 2)."""
    with _no_log_records():  # a dropped torn line logs a warning: it never reaches stderr
        try:
            launched_parser().parse_args(argv)
        except Usage as e:
            _line("USAGE", e)
            return 3
        try:
            line = session.launched_from_hook(_stdin_text())
        except Exception as e:  # noqa: BLE001 - one line, never a traceback, never exit 2 (QA 27: a failed write)
            _line("STAGE_ERROR", f"grade launched: {_exception_line(e)}")
            return 3
        sys.stderr.write(as_written(line, OUTCOME_MAX) + "\n")  # 340 characters as written
        return 0


def _stdin_text():
    buffer = getattr(sys.stdin, "buffer", None)
    data = buffer.read() if buffer is not None else sys.stdin.read()
    return data.decode("utf-8", "replace") if isinstance(data, bytes) else data


@contextlib.contextmanager
def _no_log_records():
    """Hook mode only: no argus_claims log record reaches stderr (a dropped torn line, a G3 check that raised), so
    stderr stays the one outcome line (review 15 round 4 #01). The logger is restored after, so every other
    command's logging is as it was."""
    logger = logging.getLogger("argus_claims")
    saved = (list(logger.handlers), logger.propagate)
    logger.handlers, logger.propagate = [logging.NullHandler()], False
    try:
        yield
    finally:
        logger.handlers, logger.propagate = saved


def hook_main(argv):
    """: every outcome it handles exits 0 with one stderr line; stdout holds only the block. A crash is
    STAGE_ERROR, exit 3: non-blocking, so the grader stops and its lease runs out."""
    with _no_log_records():
        return _hook_main(argv)


def _hook_main(argv):
    try:
        hook_parser().parse_args(argv)
    except Usage as e:
        _line("USAGE", e)
        return 3
    try:
        # spec: read as: a refusal of the task line's run (preflight, WRONG_DOOR, its inputs) is an outcome
        # it handles, "REFUSED <CODE>: <detail>" with exit 0, like REFUSED stale; only a crash is exit 3
        out = session.accept_from_hook(_stdin_text())
    except Exception as e:  # noqa: BLE001 - one line, never a traceback, never exit 2
        _line("STAGE_ERROR", f"grade accept: {_exception_line(e)}")
        return 3
    sys.stdout.write(out.stdout())
    sys.stderr.write(as_written(out.line, OUTCOME_MAX) + "\n")  # 340 characters as written
    return 0


class StageError(Exception):
    pass


def _exception_line(e):
    """The last line a traceback would print for `e`: its type, then its message when it has one."""
    kind = type(e)
    name = kind.__qualname__ if kind.__module__ in ("builtins", "__main__") else f"{kind.__module__}.{kind.__qualname__}"
    message = str(e)
    return f"{name}: {message}" if message else name


def _stage(command, main, argv):
    """The stage's own main; an exception it raises is STAGE_ERROR, one line, no traceback . A Refusal from
    the session's own checks stays a refusal."""
    try:
        return main(argv)
    except Refusal:
        raise
    except Exception as e:  # noqa: BLE001 - every stage failure becomes one line
        raise StageError(f"{command}: {_exception_line(e)}") from None


def budget(text):
    """A finite number above 0 (3c-11); anything else is this command's usage error."""
    value = float(text)
    if not math.isfinite(value) or value <= 0:
        raise ValueError(text)
    return value


def whole(text):
    """A whole number of at least 1 (3c-11)."""
    value = int(text)
    if value < 1:
        raise ValueError(text)
    return value


def number(text):
    """A usage error here, before preflight, for what gates.py's own float would refuse; the text goes on unchanged."""
    float(text)
    return text


def parser():
    ap = argparse.ArgumentParser(prog="argus-claims", description=__doc__.splitlines()[0])
    sub = ap.add_subparsers(dest="command", required=True)
    p = sub.add_parser("init", help="write run.json and request-sources.json")
    p.add_argument("run")
    p.add_argument("--publisher", required=True)
    p.add_argument("--domain", required=True)
    p.add_argument("--sources", required=True, help="a JSON file: the request's source list")
    p.add_argument("--front-door", required=True, choices=DOORS)
    ex = p.add_mutually_exclusive_group(required=True)
    ex.add_argument("--exclusions", help="a JSON file: the domain's exclusion rules")
    ex.add_argument("--no-exclusions", action="store_true", help="the domain has no exclusion rules")
    prev = p.add_mutually_exclusive_group()
    prev.add_argument("--previous-run", metavar="DIR", help="the run the claim ids are carried from (for list)")
    prev.add_argument("--no-previous-run", action="store_true", help="a fresh list: no ids are carried")
    p.set_defaults(func=cmd_init)
    p = sub.add_parser("list", help="the lister's shards, then its proposals into claims.jsonl")
    lists = p.add_subparsers(dest="list_command", required=True)
    p = lists.add_parser("next", help="print one task per shard and write lister/plan.json")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_list_next)
    p = lists.add_parser("accept", help="assemble the shards' proposals into claims.jsonl, claims.md and the rejects")
    p.add_argument("run")
    p.add_argument("proposals", nargs="?", default=None,
                   help='a JSON file: {"<shard>": {"new": [...], "reworded": [...]}}; without it, each shard\'s '
                        "lister answer as given, from RUN/lister/answers/<shard>.txt")
    p.set_defaults(func=cmd_list_accept)
    p = sub.add_parser("rank", help="the ranker's shards, then its answers into ranking.json")
    ranks = p.add_subparsers(dest="rank_command", required=True)
    p = ranks.add_parser("next", help="print one task per shard and write rank/plan.json")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_rank_next)
    p = ranks.add_parser("accept", help="check the rankers' answers and write ranking.json")
    p.add_argument("run")
    p.add_argument("answers", help='a JSON file: {"<shard>": {"ranking": [{"id", "importance", "why"}, ...]}}; when the run has '
                   'questions each item also has "answers", the numbers of the questions the claim answers')
    p.set_defaults(func=cmd_rank_accept)
    p = sub.add_parser("split", help="split each claim into parts, one checkable statement each: the splitter's shards, then its answers into claims.jsonl")
    splits = p.add_subparsers(dest="split_command", required=True)
    p = splits.add_parser("next", help="print one task per shard and write split/plan.json")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_split_next)
    p = splits.add_parser("accept", help="check the splitters' answers and split the claims")
    p.add_argument("run")
    p.add_argument("answers", help='a JSON file: {"<shard>": {"splits": [{"id", "children": [] | ["span", ...], '
                                   '"head"?: "opening words", "tail"?: "closing words"}, ...]}}')
    p.set_defaults(func=cmd_split_accept)
    p = sub.add_parser("select", help="keep the claims at or above an importance, in rank order, cut at a maximum: the "
                                      "smaller limit wins; claims.jsonl holds them and claims-all.jsonl the whole list")
    p.add_argument("run")
    p.add_argument("--max", type=int, help=f"at most this many claims (default {rank.DEFAULT_MAX})")
    p.add_argument("--importance", choices=rank.LABELS, help=f"this importance or higher (default {rank.DEFAULT_IMPORTANCE})")
    p.add_argument("--from-settings", action="store_true",
                   help="max and importance from <runs folder>/<run id>.onedroid.json, which onedroid audit writes")
    p.set_defaults(func=cmd_select)
    p = sub.add_parser("holdout", help="the session door's holdout, drawn after both passes")
    holdout = p.add_subparsers(dest="holdout_command", required=True)
    p = holdout.add_parser("draw", help="draw the holdout's ids in parts, each on a lease, and print each part's task")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_holdout_draw)
    p = holdout.add_parser("accept", help="check a holdout part's report and keep it; the last part kept writes "
                                          "holdout.jsonl")
    p.add_argument("run")
    p.add_argument("part", help="the part, as part= in its task line (h1, h2, ...)")
    p.add_argument("report", help='a JSON file: {"rows": [{"id", "prove": [...], "disprove": [...]}]}')
    p.set_defaults(func=cmd_holdout_accept)
    p = holdout.add_parser("replace", help="replace a part with no valid answer, once, by one part per claim")
    p.add_argument("run")
    p.add_argument("part", help="the part, as part= in its task line")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_holdout_replace)
    p = sub.add_parser("askback", help="the breaker: the second question each witness answer gets")
    asks = p.add_subparsers(dest="askback_command", required=True)
    p = asks.add_parser("ask", help="draw, ask a model of another maker through OpenRouter (OPENROUTER_API_KEY), "
                                    "accept; NO_BREAKER_KEY without a key")
    p.add_argument("run")
    p.set_defaults(func=cmd_askback_ask)
    p = asks.add_parser("draw", help="the claims to ask, on a lease, and the breaker's task")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_askback_draw)
    p = asks.add_parser("accept", help="check the breaker's answer and add it to askback/breaker.jsonl")
    p.add_argument("run")
    p.add_argument("report", help='a JSON file: {"rows": [{"id", "facts": [...], "not_shown", "note"}]}')
    p.set_defaults(func=cmd_askback_accept)
    p = sub.add_parser("revise", help="the loop: a can't-tell goes back to its author with what is missing")
    revs = p.add_subparsers(dest="revise_command", required=True)
    p = revs.add_parser("draw", help="the claims to send back, on a lease, and the reviser's task")
    p.add_argument("run")
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_revise_draw)
    p = revs.add_parser("accept", help="check the reviser's answer and add it to askback/revised.jsonl")
    p.add_argument("run")
    p.add_argument("report", help='a JSON file: {"rows": [{"id", "action", "facts", "refs", "wording", "note"}]}')
    p.set_defaults(func=cmd_revise_accept)
    p = sub.add_parser("fetch", help="fetch the sources through the egress guard (fetch.py)")
    p.add_argument("run")
    p.add_argument("--extra-blocked", action="append", default=[], metavar="CIDR")
    p.set_defaults(func=cmd_fetch)
    p = sub.add_parser("check", help="the mechanical checks, offline (claims_harness.py check --offline)")
    p.add_argument("run")
    p.set_defaults(func=cmd_check)
    p = sub.add_parser("corpus", help="the corpus of the saved sources, as one text file per source")
    corpora = p.add_subparsers(dest="corpus_command", required=True)
    p = corpora.add_parser("export", help="write corpus/<file>.txt (line n = the corpus's text of line n of the saved "
                                          "file) and corpus/index.json")
    p.add_argument("run")
    p.set_defaults(func=cmd_corpus_export)
    p = sub.add_parser("gates", help="the gates, into <run>/gates.json (gates.py)")
    p.add_argument("run")
    p.add_argument("--baseline")
    p.add_argument("--previous")
    p.add_argument("--flip-rate", type=number, help="passed to gates.py as written")
    p.set_defaults(func=cmd_gates)
    p = sub.add_parser("merge", help="verdicts, register, report (merge_run.py), then movement with --baseline")
    p.add_argument("run")
    p.add_argument("--baseline")
    p.set_defaults(func=cmd_merge)
    p = sub.add_parser("grade", help="grading through the Claude API (the API door), or a session's units (the "
                                     "session door)")
    grade = p.add_subparsers(dest="grade_command", required=True)
    p = grade.add_parser("run", help="both passes through the Claude API; the key comes from ANTHROPIC_API_KEY only")
    p.add_argument("run")
    p.add_argument("--budget-usd", required=True, type=budget, help="stop starting attempts at this spend")
    p.add_argument("--in-flight", type=whole, default=8, help="batches in flight per pass (default 8)")
    p.add_argument("--limit", type=whole, help="batches in flight across both passes")
    p.set_defaults(func=cmd_grade_run)
    p = grade.add_parser("next", help="the session door: take the next unit of a pass on a lease and print its task")
    p.add_argument("run")
    p.add_argument("--pass", dest="kind", required=True, choices=session.RUN.KINDS)
    p.add_argument("--header-only", action="store_true", help=HEADER_HELP)
    p.set_defaults(func=cmd_grade_next)
    p = grade.add_parser("accept", help="the session door's SubagentStop hook: --from-hook, the hook's JSON on stdin")
    p.add_argument("--from-hook", action="store_true", required=True)
    p = grade.add_parser("launched", help="the session door's PostToolUse hook on Agent: --from-hook, the hook's JSON "
                                          "on stdin; records a grader's launch")
    p.add_argument("--from-hook", action="store_true", required=True)
    p = grade.add_parser("finish", help="the session door: write prove.jsonl and disprove.jsonl once every unit has rows")
    p.add_argument("run")
    p.set_defaults(func=cmd_grade_finish)
    p = sub.add_parser("tools", help="the session graders' tools")
    tools = p.add_subparsers(dest="tools_command", required=True)
    p = tools.add_parser("serve", help="the five read tools as an MCP server on stdio, for the runs under --runs-root")
    p.add_argument("--runs-root", required=True, help="the folder whose run folders the tools may read")
    p.set_defaults(func=cmd_tools_serve)
    p = sub.add_parser("plugin", help="the Claude Code plugin's commands: the version check and where a run stands")
    plugin = p.add_subparsers(dest="plugin_command", required=True)
    p = plugin.add_parser("check", help="ask Claude Code its version (CLAUDE_CODE_EXECPATH, else claude on PATH): one "
                                        "ready line, or a refusal; takes no run and writes nothing")
    p.add_argument("--runs-root", required=True, help="the folder the session's runs live in; it may not exist yet")
    p.set_defaults(func=cmd_plugin_check)
    p = plugin.add_parser("status", help="print the step the run command goes on from, and run.json's previous_run")
    p.add_argument("run")
    p.set_defaults(func=cmd_plugin_status)
    p = sub.add_parser("version", help="the toolkit version and the Python version")
    p.set_defaults(func=cmd_version)
    return ap


def main(argv=None):
    argv = sys.argv[1:] if argv is None else list(argv)
    if argv[:2] == ["grade", "accept"]:  # hook mode never exits 2
        return hook_main(argv[2:])
    if argv[:2] == ["grade", "launched"]:  # nor does the launch record's
        return launched_main(argv[2:])
    a = parser().parse_args(argv)
    try:
        return a.func(a)
    except Refusal as refusal:
        _line(refusal.code, refusal.detail)
        return 3
    except StageError as e:
        _line("STAGE_ERROR", str(e))
        return 3


if __name__ == "__main__":
    sys.exit(main())
