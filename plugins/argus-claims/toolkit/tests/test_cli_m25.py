# SPDX-License-Identifier: Apache-2.0
"""Mutation round 25: builder tests for cli.py's surviving mutants (step 2's commands).
Each test names the survivor ids (mut25/survivors-cli_py.json) it was written for. Everything runs through cli.main in
this process: no child process, no deadline. The fixtures are test_session.py's and test_cli.py's."""
import contextlib
import io
import json
import logging
import os
import pathlib
import re
import sys
import tempfile
import unittest
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import test_cli as TC  # noqa: E402
from test_session import (Transcript, g3_row, hook, make_run, report, rows_for, run_cli,  # noqa: E402
                          unit_ids)

HOOK_IGNORED = "IGNORED agent_type: not argus-claims:prover or argus-claims:disprover\n"


def norm(text):
    return " ".join(text.split())


def help_of(*argv):
    """The help text, whitespace collapsed, at a fixed width: argparse wraps at the terminal's width and breaks words
    at hyphens (follow-up, --from-hook), so at some widths a checked text would be split."""
    with mock.patch.dict(os.environ, {"COLUMNS": "1000"}):
        code, out, err = run_cli([*argv, "--help"])
    assert (code, err) == (0, ""), (argv, code, err)
    return norm(out)


def cli_with_stdin(argv, stdin):
    """cli.main with `stdin` as sys.stdin: (exit code, stdout, stderr)."""
    import cli
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err), mock.patch("sys.stdin", stdin):
        code = cli.main([str(a) for a in argv])
    return code, out.getvalue(), err.getvalue()


class MutationTwentyFive(unittest.TestCase):
    """Mutation round 25: cli.py's survivors; each test names the survivor ids it was written for."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)

    def tearDown(self):
        self._tmp.cleanup()

    def has(self, haystack, text):  # the whole text, not a prefix of a longer word (as test_cli.test_help_texts)
        self.assertRegex(haystack, re.escape(text) + r"(?![\w-])")

    def take(self, run, kind="prove"):
        code, out, err = run_cli(["grade", "next", run, "--pass", kind])
        self.assertEqual(code, 0, err)
        return json.loads(out)

    # help texts, usage errors -----------------------------------------------------------------------------------------

    def test_m25_help_texts_of_the_session_doors_commands(self):
        # 17 18 20 21 22 24 25 26 28 29 30 31 34 35 36 37 40 41 42 43 44 46 48 49 52 54
        top = help_of()
        self.has(top, "{init,list,rank,split,select,holdout,askback,revise,fetch,check,corpus,gates,merge,grade,tools,plugin,version}")  # + plugin, corpus, rank, select, askback
        for text in ("list the lister's shards, then its proposals into claims.jsonl",
                     "holdout the session door's holdout, drawn after both passes",
                     "grade grading through the Claude API (the API door), or a session's units (the session door)",
                     "tools the session graders' tools"):
            self.has(top, text)
        init = help_of("init")
        self.has(init, "[--previous-run DIR | --no-previous-run]")
        self.has(init, "--previous-run DIR the run the claim ids are carried from (for list)")
        self.has(init, "--no-previous-run a fresh list: no ids are carried")
        lists = help_of("list")
        self.has(lists, "{next,accept}")
        self.has(lists, "next print one task per shard and write lister/plan.json")
        self.has(lists, "accept assemble the shards' proposals into claims.jsonl, claims.md and the rejects")
        self.has(help_of("list", "accept"), 'proposals a JSON file: {"<shard>": {"new": [...], "reworded": [...]}}')
        holdout = help_of("holdout")
        self.has(holdout, "{draw,accept,replace}")
        self.has(holdout, "draw draw the holdout's ids in parts, each on a lease, and print each part's task")
        self.has(holdout, "accept check a holdout part's report and keep it; the last part kept writes holdout.jsonl")
        self.has(holdout, "replace replace a part with no valid answer, once, by one part per claim")
        self.has(help_of("holdout", "accept"),
                 'report a JSON file: {"rows": [{"id", "prove": [...], "disprove": [...]}]}')
        self.has(help_of("holdout", "accept"), "part the part, as part= in its task line (h1, h2, ...)")
        grade = help_of("grade")
        self.has(grade, "{run,next,accept,launched,finish}")  # + launched
        self.has(grade, "next the session door: take the next unit of a pass on a lease and print its task")
        self.has(grade, "accept the session door's SubagentStop hook: --from-hook, the hook's JSON on stdin")
        self.has(grade, "finish the session door: write prove.jsonl and disprove.jsonl once every unit has rows")
        self.has(help_of("grade", "next"), "--pass {prove,disprove}")
        accept = help_of("grade", "accept")  # the hook's own parser (cli.hook_parser)
        self.assertTrue(accept.startswith("usage: argus-claims grade accept [-h] --from-hook "), accept)
        self.has(accept, "the SubagentStop hook: check a grader's answer and store its rows, or block with the "
                         "follow-up (reads the hook's JSON on stdin)")
        self.has(accept, "--from-hook read the SubagentStop hook's input on stdin (the only mode)")
        tools = help_of("tools")
        self.has(tools, "{serve}")
        self.has(tools, "serve the five read tools as an MCP server on stdio, for the runs under --runs-root")
        self.has(help_of("tools", "serve"), "--runs-root RUNS_ROOT the folder whose run folders the tools may read")

    def test_m25_a_missing_subcommand_or_option_is_a_usage_error(self):  # 32 33 38 39 50 51 17 45 53
        for argv, missing in ((["list"], "list_command"), (["holdout"], "holdout_command"),
                              (["tools"], "tools_command"), (["grade", "next", self.root / "r"], "--pass"),
                              (["tools", "serve"], "--runs-root")):
            with self.subTest(argv=argv[:2]):
                code, out, err = run_cli(argv)
                self.assertEqual((code, out), (2, ""))
                self.assertTrue(err.endswith(f"error: the following arguments are required: {missing}\n"), err)

    # tools serve through the command line -----------------------------------------------------------------------------

    def test_m25_tools_serve_answers_through_the_command_line(self):  # 2 3 5 6 7 20 21 22
        requests = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}},
                    {"jsonrpc": "2.0", "id": 2, "method": "ping"}]
        code, out, err = run_cli(["tools", "serve", "--runs-root", self.root],
                                 stdin="".join(json.dumps(r) + "\n" for r in requests))
        self.assertEqual((code, err), (0, ""))
        self.assertEqual([json.loads(x) for x in out.splitlines()], [
            {"jsonrpc": "2.0", "id": 1, "result": {"protocolVersion": "2025-06-18",
                                                   "capabilities": {"tools": {"listChanged": False}},
                                                   "serverInfo": {"name": "argus-claims", "version": "source"}}},
            {"jsonrpc": "2.0", "id": 2, "result": {}}])

    # check's exit code, the stage named in STAGE_ERROR -----------------------------------------------------------------

    def test_m25_check_passes_its_first_pass_exit_through(self):  # 8 9
        import cli
        run = TC.make_synth(self.root / "run")
        with mock.patch.object(cli.claims_harness, "main", return_value=1) as harness, \
                mock.patch.object(cli.session, "prefetch", return_value=1) as prefetch:
            self.assertEqual(TC.run_cli(["check", run]), (1, "", ""))
        self.assertEqual(harness.call_count, 1)
        prefetch.assert_not_called()  # a first pass that isn't done is check's answer: no pre-fetch, no second pass

    def test_m25_stage_error_names_each_session_doors_command(self):  # 10 23 11 12 13 55 56 57
        import cli
        run = TC.make_synth(self.root / "run")
        boom = ValueError("boom")
        cases = [("check", ["check", run], {"claims_harness.main": 0, "session.prefetch": boom}),
                 ("check", ["check", run], {"claims_harness.main": [0, boom], "session.prefetch": 1}),
                 ("merge", ["merge", run], {"session.gates_current": boom}),
                 ("grade next", ["grade", "next", run, "--pass", "prove"], {"session.grade_next": boom}),
                 ("grade finish", ["grade", "finish", run], {"session.grade_finish": boom}),
                 ("list next", ["list", "next", run], {"session.list_next": boom}),
                 ("list accept", ["list", "accept", run, self.root / "p.json"], {"session.list_accept": boom}),
                 ("holdout draw", ["holdout", "draw", run], {"session.holdout_draw": boom}),
                 ("holdout accept", ["holdout", "accept", run, "h1", self.root / "r.json"],
                  {"session.holdout_accept": boom}),
                 ("holdout replace", ["holdout", "replace", run, "h1"], {"session.holdout_replace": boom})]
        for name, argv, patches in cases:
            with self.subTest(argv=argv[:2], patches=sorted(patches)):
                with contextlib.ExitStack() as stack:
                    for target, value in patches.items():
                        module, attr = target.split(".")
                        how = ({"side_effect": value} if isinstance(value, (Exception, list))
                               else {"return_value": value})
                        stack.enter_context(mock.patch.object(getattr(cli, module), attr, **how))
                    self.assertEqual(TC.run_cli(argv), (3, "", f"STAGE_ERROR: {name}: ValueError: boom\n"))

    # hook mode: stdin, logging, the stderr line --------------------------------------------------------------------------

    def test_m25_hook_stdin_is_read_as_bytes_and_bad_utf8_replaced(self):  # 15 27 14
        data = b'{"agent_type": "general-purpose", "last_assistant_message": "\xff\xfe"}'
        got = cli_with_stdin(["grade", "accept", "--from-hook"], io.TextIOWrapper(io.BytesIO(data), encoding="utf-8"))
        self.assertEqual(got, (0, "", HOOK_IGNORED))  # read as bytes, the bad ones replaced: the JSON still reads

    def test_m25_hook_mode_keeps_its_records_from_a_root_handler(self):  # 16
        # a process whose root logger has a handler (logging.basicConfig, a test runner's capture) still gets only the
        # one outcome line: in hook mode no argus_claims record propagates past the argus_claims logger
        import session
        run = make_run(self.root)
        task = self.take(run)
        t = Transcript(task["task"])
        t.handback(report("b001", [g3_row(i) for i in unit_ids("b001")]))
        path = t.write(self.root / "agent.jsonl")
        seen = []

        class Collect(logging.Handler):
            def emit(self, record):
                seen.append(record.getMessage())
        root = logging.getLogger()
        handler = Collect(logging.DEBUG)
        root.addHandler(handler)
        try:
            with mock.patch.object(session.LOOP.G, "_evidence_failure", side_effect=RuntimeError("/secret/path")):
                code, out, err = run_cli(["grade", "accept", "--from-hook"], stdin=hook(path))
        finally:
            root.removeHandler(handler)
        self.assertEqual((code, err), (0, "FOLLOW_UP\n"))
        self.assertEqual(seen, [])

    def test_m25_the_hook_line_is_cut_at_340_characters(self):  # 58 59
        import session
        far = "/" + "/".join(["a" * 60] * 8)  # a run path the task line's grammar takes, far longer than the cut
        t = Transcript(f"ARGUS-CLAIMS-TASK run={far} pass=prove unit=b001 attempt=1 lease={'0' * 32}\n\nGrade.")
        t.handback(report("b001", rows_for("prove", unit_ids("b001"))))
        stdin = hook(t.write(self.root / "agent.jsonl"))
        full = session.accept_from_hook(stdin).line  # the session's own outcome line, uncut
        self.assertTrue(full.startswith("REFUSED RUN_NOT_FOUND: "), full)
        self.assertGreater(len(full), 341)
        code, out, err = run_cli(["grade", "accept", "--from-hook"], stdin=stdin)
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(err, " ".join(full.split())[:340] + "\n")


if __name__ == "__main__":
    unittest.main()
