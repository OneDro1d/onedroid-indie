# SPDX-License-Identifier: Apache-2.0
""" step 2: `tools serve`, the agents' tools as a local MCP server (to
), and the two source tools it adds to grade_tools . The oracle for a source line is the corpus:
what source_read and source_grep show is what corpus.build shows, and so what G3 reads. No network: http_get goes to a
fake fetcher."""
import hashlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import corpus  # noqa: E402
import grade_request as R  # noqa: E402
import grade_tools  # noqa: E402
import test_session as TS  # noqa: E402

NOTES = (b"# Notes\n\nAcme ships weekly.\n<!-- claims-register:start -->\nAcme is the best.\n"
         b"<!-- claims-register:end -->\nSupport answers in a day.\n")
EXTRA = b"Not listed anywhere.\n"
RULES = [{"kind": "markers", "files": "*.md", "start": "claims-register:start", "end": "claims-register:end"}]
SECRET = "S3CRET-MARKER"
TIMEOUT = 600


def sha(data):
    return hashlib.sha256(data).hexdigest()


def setUpModule():
    TS.setUpModule()


def tearDownModule():
    TS.tearDownModule()


class FakeFetcher:
    def __init__(self):
        self.calls = []

    def get(self, url, **kw):
        self.calls.append(url)
        return {"url": url, "final_url": url, "status": 200, "body": b"<p>Uptime was 99.9 percent.</p>\n",
                "content_type": "text/html", "headers": {}}


def call(server, name, arguments, mid=1):
    out = server.handle({"jsonrpc": "2.0", "id": mid, "method": "tools/call",
                         "params": {"name": name, "arguments": arguments}})
    return out["result"]["content"][0]["text"], out["result"]["isError"]


class Base(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.base = pathlib.Path(self._tmp.name)
        self.root = self.base / "runs"
        self.root.mkdir()
        self.run = TS.make_run(self.root, exclusions=RULES)
        (self.run / "sources" / "notes.md").write_bytes(NOTES)
        (self.run / "sources" / "extra.md").write_bytes(EXTRA)
        (self.run / "sources.sha256").write_text(f"{sha(NOTES)}  sources/notes.md\n{sha(TS.PAGE)}  sources/page.html\n",
                                                 encoding="utf-8")
        self.fetcher = FakeFetcher()
        import mcp_server
        self.server = mcp_server.Server(self.root, "source", fetcher=self.fetcher)

    def tearDown(self):
        self._tmp.cleanup()

    def take(self, kind="prove", run=None):
        code, out, err = TS.run_cli(["grade", "next", run or self.run, "--pass", kind])
        self.assertEqual(code, 0, err)
        return json.loads(out)

    def ids(self, task, run=None):
        return {"run": str(run or self.run), "unit": task["unit"], "lease": task["lease"]}

    def lease(self, kind="prove", unit="b001"):
        return json.loads((self.run / "leases" / kind / f"{unit}.json").read_text(encoding="utf-8"))


# the protocol ---------------------------------------------------------------------------------------------

class Protocol(Base):
    def test_2_25_initialize_and_the_notification(self):
        out = self.server.handle({"jsonrpc": "2.0", "id": 0, "method": "initialize",
                                  "params": {"protocolVersion": "2025-06-18", "capabilities": {},
                                             "clientInfo": {"name": "claude-code", "version": "2.1.318"}}})
        self.assertEqual(out["id"], 0)
        self.assertEqual(out["jsonrpc"], "2.0")
        self.assertEqual(out["result"]["protocolVersion"], "2025-06-18")
        self.assertIn("tools", out["result"]["capabilities"])
        self.assertEqual(out["result"]["serverInfo"]["name"], "argus-claims")
        self.assertIsNone(self.server.handle({"jsonrpc": "2.0", "method": "notifications/initialized"}))
        self.assertEqual(self.server.handle({"jsonrpc": "2.0", "id": 5, "method": "ping"}),
                         {"jsonrpc": "2.0", "id": 5, "result": {}})

    def test_2_25_unknown_methods_and_bad_messages(self):  # JSON-RPC 2.0's own errors
        out = self.server.handle({"jsonrpc": "2.0", "id": 7, "method": "resources/list"})
        self.assertEqual((out["id"], out["error"]["code"]), (7, -32601))
        out = self.server.handle(["not", "an", "object"])
        self.assertEqual(out["error"]["code"], -32600)

    def test_2_26_tools_list(self):  # six tools (review 16 S2); the API door's text plus one sentence
        out = self.server.handle({"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
        tools = out["result"]["tools"]
        self.assertEqual([t["name"] for t in tools], ["repo_grep", "repo_read", "http_get", "http_grep", "source_grep", "source_read",
                                                      "task"])
        api = {t["name"]: t for t in R.TOOLS}
        for tool in tools:
            with self.subTest(tool=tool["name"]):
                schema = tool["inputSchema"]
                self.assertEqual(schema["type"], "object")
                for field in ("run", "unit", "lease"):
                    self.assertEqual(schema["properties"][field]["type"], "string")
                    self.assertIn(field, schema["required"])
                if tool["name"] in api:
                    self.assertTrue(tool["description"].startswith(api[tool["name"]]["description"] + " "))
                    rest = tool["description"][len(api[tool["name"]]["description"]) + 1:]
                    self.assertEqual(rest.count(". "), 0)  # one sentence
                    for field in ("run", "unit", "lease"):
                        self.assertIn(field, rest)
                    want = dict(api[tool["name"]]["input_schema"]["properties"])
                    self.assertEqual({k: v for k, v in schema["properties"].items()
                                      if k not in ("run", "unit", "lease")}, want)
                    self.assertEqual(set(schema["required"]) - {"run", "unit", "lease"},
                                     set(api[tool["name"]]["input_schema"]["required"]))

    def test_2_25_through_the_pyz_until_stdin_closes(self):
        task = self.take()
        msgs = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}},
                {"jsonrpc": "2.0", "method": "notifications/initialized"},
                {"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
                {"jsonrpc": "2.0", "id": 3, "method": "tools/call",
                 "params": {"name": "source_read", "arguments": {**self.ids(task), "path": "page.html", "from": 1,
                                                                 "to": 5}}}]
        stdin = "".join(json.dumps(m) + "\n" for m in msgs) + "{broken\n"
        done = TS.pyz("tools", "serve", "--runs-root", self.root, stdin=stdin)
        self.assertEqual(done.returncode, 0, done.stderr)
        got = [json.loads(x) for x in done.stdout.splitlines()]
        # a tools/call is answered from the pool (issue #8), so its answer may come after a later message's: JSON-RPC
        # matches by id, not by order
        by_id = {x.get("id"): x for x in got}
        self.assertEqual(len(got), 4)
        lines = [by_id[1], by_id[2], by_id[3], by_id[None]]
        self.assertEqual(len(lines[1]["result"]["tools"]), 7)  # review 16 S2: task is last (seven with http_grep)
        self.assertEqual(lines[2]["result"]["content"][0]["text"],
                         "=== sources/page.html (lines 1-2 of 2) ===\nL1| We build houses.\nL2| Since 1990.")
        self.assertEqual(lines[3]["error"]["code"], -32700)

    def test_2_25_tools_serve_takes_no_run(self):
        self.assertEqual(TS.pyz("tools", "serve").returncode, 2)  # --runs-root is required
        self.assertEqual(TS.pyz("tools", "serve", self.run, "--runs-root", self.root).returncode, 2)
        done = TS.pyz("tools", "serve", "--help")
        self.assertEqual(done.returncode, 0)
        self.assertIn("--runs-root", done.stdout)


# the checks before a tool runs ----------------------------------------------------------------------------

class Checks(Base):
    def setUp(self):
        super().setUp()
        self.task = self.take()
        self.ran = []
        real = grade_tools.Tools.run
        test = self

        def spy(tools, name, tool_input):
            test.ran.append(name)
            return real(tools, name, tool_input)
        patcher = mock.patch.object(grade_tools.Tools, "run", spy)
        patcher.start()
        self.addCleanup(patcher.stop)

    def refused(self, arguments, text, name="source_read"):
        before = self.lease()["tool_calls"]
        got, is_error = call(self.server, name, {"path": "page.html", "from": 1, "to": 2, **arguments})
        self.assertTrue(is_error)
        self.assertEqual(got, text)
        self.assertEqual(self.ran, [])
        self.assertEqual(self.lease()["tool_calls"], before)
        return got

    def test_2_27_the_run_must_be_directly_under_the_root(self):
        elsewhere = TS.make_run(self.base / "other", name="acme-r1")
        nested = TS.make_run(self.root / "deeper", name="acme-r1")
        os.symlink(elsewhere, self.root / "link-out")
        for run in (elsewhere, nested, self.root / "link-out", self.root, self.root / "missing",
                    str(self.run) + "/../acme-r1/sources"):
            with self.subTest(run=run):
                self.refused({**self.ids(self.task), "run": str(run)}, "run outside the runs root")
        os.symlink(self.run, self.base / "link-in")  # a link from outside to a run under the root is that run
        got, is_error = call(self.server, "source_read", {**self.ids(self.task), "run": str(self.base / "link-in"),
                                                          "path": "page.html", "from": 1, "to": 2})
        self.assertFalse(is_error, got)

    def test_2_27_preflight_and_the_door(self):
        meta = TS.read_json(self.run / "run.json")
        TS.write_json(self.run / "run.json", {**meta, "front_door": "service"})
        self.refused(self.ids(self.task), "WRONG_DOOR: source_read is the session door; this run is the service door's")
        TS.write_json(self.run / "run.json", {k: v for k, v in meta.items() if k != "exclusions"})
        self.refused(self.ids(self.task), "EXCLUSIONS_UNKNOWN: run.json has no exclusions list ([] says there are none)")
        TS.write_json(self.run / "run.json", {**meta, "run_id": "x"})
        self.refused(self.ids(self.task), "RUN_JSON_INVALID: run_id")

    def test_2_27_the_lease(self):
        import session
        gone = "lease expired or unknown: stop and answer with what you have"
        self.refused({**self.ids(self.task), "lease": "0" * 32}, gone)
        self.refused({**self.ids(self.task), "unit": "b002"}, gone)
        self.refused({**self.ids(self.task), "unit": "../prove/b001"}, gone)
        self.refused({**self.ids(self.task), "unit": "holdout"}, gone)
        self.refused({**self.ids(self.task), "unit": "h1"}, gone)  # a holdout part's name with a grader's lease
        expires = self.lease()["expires_at"]
        with mock.patch.object(session, "_now", return_value=expires):
            self.refused(self.ids(self.task), gone)

    def test_m25_a_lease_token_utf8_cannot_encode_is_no_lease(self):  # mutation 25: session.py #233
        self.refused({**self.ids(self.task), "lease": chr(0xD800) * 32},  # hashed as given, matching nothing
                     "lease expired or unknown: stop and answer with what you have")

    def test_2_27_run_unit_and_lease_are_required_text(self):
        for arguments in ({"unit": "b001", "lease": "x"}, {**self.ids(self.task), "unit": 1}, {}):
            with self.subTest(arguments=arguments):
                got, is_error = call(self.server, "source_read", arguments)
                self.assertTrue(is_error)
                self.assertEqual(got, "the input must hold run, unit and lease as text")
        self.assertEqual(self.ran, [])

    def test_2_27_a_call_renews_and_counts(self):
        import session
        with mock.patch.object(session, "_now", return_value=self.lease()["expires_at"] - 1):
            got, is_error = call(self.server, "source_read", {**self.ids(self.task), "path": "page.html", "from": 1,
                                                              "to": 1})
            now = session._now()
        self.assertFalse(is_error, got)
        lease = self.lease()
        self.assertEqual((lease["tool_calls"], lease["renewed_at"], lease["expires_at"]), (1, now, now + 900))
        self.assertEqual(self.ran, ["source_read"])

    def test_2_27_the_tool_call_limit(self):
        path = self.run / "leases" / "prove" / "b001.json"
        lease = self.lease()
        path.write_text(json.dumps({**lease, "tool_calls": 59}), encoding="utf-8")
        got, is_error = call(self.server, "source_read", {**self.ids(self.task), "path": "page.html", "from": 1,
                                                          "to": 1})
        self.assertFalse(is_error, got)  # the 60th call runs
        self.assertEqual(self.ran, ["source_read"])
        got, is_error = call(self.server, "source_read", {**self.ids(self.task), "path": "page.html", "from": 1,
                                                          "to": 1})
        self.assertEqual((got, is_error), ("tool limit reached, answer now", True))
        self.assertEqual(self.ran, ["source_read"])  # the 61st doesn't
        self.assertEqual(self.lease()["tool_calls"], 61)

    def test_2_27_the_holdout_lease_reaches_the_five_tools(self):
        import session
        token = "ab" * 16
        now = time.time()
        for part in ("h1", "h3.2"):  # a part, and a single a replaced part was split into
            session.write_lease(self.run, session.holdout_lease_path(self.run, part),
                                {"unit": part, "attempt": 1, "token_sha256": session.token_sha256(token),
                                 "started_at": now, "renewed_at": now, "expires_at": now + 900, "tool_calls": 0,
                                 "followed_up": False, "recorded": []})
        ids = {"run": str(self.run), "unit": "h3.2", "lease": token}
        for name, arguments in (("source_read", {"path": "page.html", "from": 1, "to": 1}),
                                ("source_grep", {"pattern": "houses"}), ("repo_read", {"path": "README.md", "from": 1,
                                                                                       "to": 1}),
                                ("repo_grep", {"pattern": "houses"}), ("http_get", {"url": "https://acme.example/up"})):
            with self.subTest(name=name):
                got, is_error = call(self.server, name, {**ids, **arguments})
                self.assertFalse(is_error, got)
        self.assertEqual(self.ran, ["source_read", "source_grep", "repo_read", "repo_grep", "http_get"])

    def test_2_28_an_exception_never_reaches_the_agent(self):
        with mock.patch.object(grade_tools, "Tools", side_effect=RuntimeError(f"/secret/{SECRET}")):
            got, is_error = call(self.server, "source_read", {**self.ids(self.task), "path": "page.html", "from": 1,
                                                              "to": 1})
        self.assertTrue(is_error)
        self.assertEqual(got, "source_read: the tool failed")


# what the tools show --------------------------------------------------------------------------------------

class Shown(Base):
    def setUp(self):
        super().setUp()
        self.task = self.take()

    def tool(self, name, **arguments):
        got, is_error = call(self.server, name, {**self.ids(self.task), **arguments})
        self.assertFalse(is_error, got)
        return got

    def test_2_26_source_lines_equal_the_corpus_lines(self):
        text, _digest = corpus.build(self.run)
        for name in ("notes.md", "page.html"):
            with self.subTest(name=name):
                section = text.split(f"=== sources/{name} (sha256 ")[1].split("\n\n")[0]
                want = [x for x in section.split("\n")[1:] if x]
                got = self.tool("source_read", path=name, **{"from": 1, "to": 400}).split("\n")
                self.assertTrue(got[0].startswith(f"=== sources/{name} (lines 1-"), got[0])
                self.assertEqual(got[1:], want)
        self.assertNotIn("Acme is the best.", self.tool("source_read", path="notes.md", **{"from": 1, "to": 400}))

    def test_2_26_source_grep_hits(self):
        self.assertEqual(self.tool("source_grep", pattern="Acme ships|Since"),
                         "sources/notes.md#L3: Acme ships weekly.\nsources/page.html#L2: Since 1990.")
        self.assertEqual(self.tool("source_grep", pattern="Acme", path_glob="*.html"), "source_grep: no match")
        self.assertEqual(self.tool("source_grep", pattern="houses", path_glob="*.html"),
                         "sources/page.html#L1: We build houses.")
        self.assertEqual(self.tool("source_grep", pattern="best"), "source_grep: no match")  # the excluded block
        self.assertEqual(self.tool("source_grep", pattern="(?=x)"),
                         "source_grep: the pattern uses a backreference, lookaround, atomic group or possessive repeat")
        self.assertEqual(self.tool("source_grep", pattern="("), "source_grep: the pattern doesn't compile")

    def test_2_26_source_read_forms_and_limits(self):  # repo_read's forms
        self.assertEqual(self.tool("source_read", path="notes.md", **{"from": 3, "to": 3}),
                         "=== sources/notes.md (lines 3-3 of 7) ===\nL3| Acme ships weekly.")
        self.assertEqual(self.tool("source_read", path="notes.md", **{"from": 0, "to": 3}),
                         "source_read: from starts at 1")
        self.assertEqual(self.tool("source_read", path="notes.md", **{"from": 3, "to": 2}),
                         "source_read: to is before from")
        self.assertEqual(self.tool("source_read", path="notes.md", **{"from": 9, "to": 9}),
                         "source_read: the file has 7 lines")
        big = "".join(f"line {n} of a long saved page with words\n" for n in range(1, 1001)).encode()
        (self.run / "sources" / "big.md").write_bytes(big)
        with open(self.run / "sources.sha256", "a", encoding="utf-8") as fh:
            fh.write(f"{sha(big)}  sources/big.md\n")
        out = self.tool("source_read", path="big.md", **{"from": 1, "to": 1000})
        self.assertLessEqual(len(out.encode("utf-8")), 8 * 1024)
        shown = [int(m) for m in re.findall(r"^L(\d+)\| ", out, re.M)]
        self.assertLessEqual(len(shown), 400)
        self.assertEqual(out.split("\n")[-1], f"… continue from L{shown[-1] + 1}")
        out = self.tool("source_grep", pattern="line")
        self.assertEqual(out.split("\n")[-1], "(+950 more)")
        self.assertEqual(len(out.split("\n")), 51)

    def test_2_26_a_path_sources_sha256_does_not_list_is_refused(self):
        refusal = "source_read: not a file sources.sha256 lists"
        for path in ("extra.md", "../run.json", "sources/page.html", "/etc/passwd", "", "page.html/"):
            with self.subTest(path=path):
                self.assertEqual(self.tool("source_read", path=path, **{"from": 1, "to": 2}), refusal)
        self.assertEqual(self.tool("source_grep", pattern="Not listed"), "source_grep: no match")
        self.assertEqual(self.tool("source_grep", pattern="Not", path_glob="extra.md"), "source_grep: no match")

    def test_2_26_the_repo_and_http_tools_are_the_api_doors(self):  # through grade_tools.Tools.run
        api = grade_tools.Tools(self.run, fetcher=self.fetcher)
        for name, arguments in (("repo_read", {"path": "README.md", "from": 1, "to": 3}),
                                ("repo_grep", {"pattern": "houses"}), ("repo_read", {"path": "../run.json", "from": 1,
                                                                                     "to": 3}),
                                ("http_get", {"url": "https://acme.example/up"}),
                                ("http_get", {"url": "http://acme.example/"})):
            with self.subTest(name=name, arguments=arguments):
                self.assertEqual(self.tool(name, **arguments), api.run(name, arguments))
        self.assertEqual(self.fetcher.calls, ["https://acme.example/up"])  # one fetch per URL per run

    def test_2_26_the_api_door_keeps_its_three_tools(self):  # the source tools are the session's only
        api = grade_tools.Tools(self.run)
        self.assertEqual(api.run("source_read", {"path": "page.html", "from": 1, "to": 1}),
                         "no such tool (the tools are repo_grep, repo_read, http_get, http_grep)")

    def test_2_28_no_tool_returns_a_ledger_lease_pass_file_or_holdout(self):
        for rel in ("prove.jsonl", "disprove.jsonl", "holdout.jsonl", "model-calls.jsonl", "private/prove/b001-a1.jsonl",
                    "grade/prove/b009.json", "leases/prove/b009.json", "lister/plan.json"):
            path = self.run / rel
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(f'{{"secret": "{SECRET}"}}\n{SECRET}\n', encoding="utf-8")
        attempts = [("source_read", {"path": p, "from": 1, "to": 9}) for p in
                    ("../prove.jsonl", "../grade/prove/b001.json", "../leases/prove/b001.json", "../holdout.jsonl")]
        attempts += [("repo_read", {"path": p, "from": 1, "to": 9}) for p in
                     ("../prove.jsonl", "../grade/prove/b001.json", "../leases/prove/b009.json", "../model-calls.jsonl")]
        attempts += [("source_grep", {"pattern": SECRET}), ("source_grep", {"pattern": SECRET, "path_glob": "../*"}),
                     ("repo_grep", {"pattern": SECRET}), ("repo_grep", {"pattern": SECRET, "path_glob": "../**"}),
                     ("http_get", {"url": f"file://{self.run}/prove.jsonl"})]
        for name, arguments in attempts:
            with self.subTest(name=name, arguments=arguments):
                got, _is_error = call(self.server, name, {**self.ids(self.task), **arguments})
                self.assertNotIn(SECRET, got)
                self.assertNotIn('"evidence"', got)
                self.assertNotIn("token_sha256", got)


class ReviewFifteen(Base):
    """Review 15 #05 : the source tools reach every listed page the corpus holds: no 4 MB cap, no NUL skip.
    The output limits stay."""

    def setUp(self):
        super().setUp()
        self.task = self.take()

    tool = Shown.tool

    def add_page(self, name, data):
        (self.run / "sources" / name).write_bytes(data)
        with open(self.run / "sources.sha256", "a", encoding="utf-8") as fh:
            fh.write(f"{sha(data)}  sources/{name}\n")

    def test_r15_05_a_page_over_4_mb(self):
        lines = [f"line{n:06d} " + "y" * 60 for n in range(1, 70001)]
        data = ("\n".join(lines) + "\n").encode()
        self.assertGreater(len(data), 4 * 1024 * 1024)
        self.add_page("huge.md", data)
        text, _digest = corpus.build(self.run)  # the corpus holds it
        self.assertIn(f"L69999| {lines[69998]}", text)
        self.assertEqual(self.tool("source_read", path="huge.md", **{"from": 69999, "to": 70000}),
                         f"=== sources/huge.md (lines 69999-70000 of 70000) ===\nL69999| {lines[69998]}\n"
                         f"L70000| {lines[69999]}")
        got = self.tool("source_grep", pattern="line069999", path_glob="huge.md")
        self.assertEqual(got, f"sources/huge.md#L69999: {lines[69998][:300]}")

    def test_r15_05_a_page_with_a_nul_byte(self):
        self.add_page("nul.md", b"# Binary-ish\nAcme logs \x00 rotate daily.\nAcme keeps backups.\n")
        text, _digest = corpus.build(self.run)
        self.assertIn("L3| Acme keeps backups.", text)
        self.assertEqual(self.tool("source_grep", pattern="backups"), "sources/nul.md#L3: Acme keeps backups.")
        self.assertEqual(self.tool("source_read", path="nul.md", **{"from": 3, "to": 3}),
                         "=== sources/nul.md (lines 3-3 of 3) ===\nL3| Acme keeps backups.")


class MutationTwentyFive(Base):
    """Mutation round 25: mcp_server.py's survivors; each test names the survivor ids it was written for."""

    def rpc(self, method, params=None, mid=1):
        message = {"jsonrpc": "2.0", "id": mid, "method": method}
        if params is not None:
            message["params"] = params
        return self.server.handle(message)

    def serve(self, stdin):
        import io
        import mcp_server
        out = io.StringIO()
        self.assertEqual(mcp_server.serve(self.root, "source", stdin=stdin, stdout=out), 0)
        return [json.loads(x) for x in out.getvalue().splitlines()]

    def test_m25_initialize_exactly(self):  # 2 3 4 5 12 13 49 56 63 68 69 57 64 18
        for asked, answered in (("2024-11-05", "2024-11-05"), ("2025-03-26", "2025-03-26"), ("2025-06-18", "2025-06-18"),
                                ("1999-01-01", "2025-06-18"), (None, "2025-06-18")):
            with self.subTest(asked=asked):
                out = self.rpc("initialize", {} if asked is None else {"protocolVersion": asked})
                self.assertEqual(out, {"jsonrpc": "2.0", "id": 1, "result": {
                    "protocolVersion": answered, "capabilities": {"tools": {"listChanged": False}},
                    "serverInfo": {"name": "argus-claims", "version": "source"}}})
        out = self.server.handle({"jsonrpc": "2.0", "id": 2, "method": "initialize"})  # no params at all
        self.assertEqual(out["result"]["protocolVersion"], "2025-06-18")

    def test_m25_a_version_near_a_known_one_is_unknown(self):  # 14
        for asked in ("2025-06-18X", "2025-06-1", " 2025-06-18", "2025-06-18\n", "2024-11-05 "):
            with self.subTest(asked=asked):
                out = self.rpc("initialize", {"protocolVersion": asked})
                self.assertEqual(out["result"]["protocolVersion"], "2025-06-18")  # only an exact match is answered

    def test_m25_tools_list_exactly(self):  # 7 15 16 17 22 23 24 25 26 27
        api = {t["name"]: t for t in R.TOOLS + grade_tools.SOURCE_TOOLS}
        ids = {"run": {"type": "string", "description": "The run folder, as run= in your task line."},
               "unit": {"type": "string", "description": "Your unit, as unit= in your task line (for the holdout, "
                                                         "your part, as part= gives it)."},
               "lease": {"type": "string", "description": "Your lease token, as lease= in your task line."}}
        listed = self.rpc("tools/list")["result"]["tools"]
        self.assertEqual({t["name"] for t in listed}, set(api) | {"task"})  # review 16 S2: task has its own entry
        for tool in [t for t in listed if t["name"] in api]:  # the five search tools, unchanged
            with self.subTest(tool=tool["name"]):
                self.assertEqual(tool["description"], api[tool["name"]]["description"] + " Every call also gives run, "
                                 "unit and lease exactly as your task line gives them.")
                self.assertEqual({k: v for k, v in tool["inputSchema"]["properties"].items() if k in ids}, ids)

    def test_m25_errors_and_results_exactly(self):  # 55 48 36 19 30 31 32 44 65 70 71
        self.assertEqual(self.server.handle({"jsonrpc": "1.0", "id": 9, "method": "ping"}),
                         {"jsonrpc": "2.0", "id": 9, "error": {"code": -32600, "message": "Invalid Request"}})
        self.assertEqual(self.rpc("resources/list", mid=4),
                         {"jsonrpc": "2.0", "id": 4, "error": {"code": -32601, "message": "Method not found"}})
        task = self.take()
        out = self.rpc("tools/call", {"name": "source_read", "arguments": {**self.ids(task), "path": "page.html",
                                                                           "from": 1, "to": 1}})
        self.assertEqual(out, {"jsonrpc": "2.0", "id": 1, "result": {"content": [
            {"type": "text", "text": "=== sources/page.html (lines 1-1 of 2) ===\nL1| We build houses."}],
            "isError": False}})

    def test_m25_an_unknown_tool(self):  # 28 29 37 38 50
        task = self.take()
        for arguments in ({}, {**self.ids(task), "path": "page.html", "from": 1, "to": 1}):
            with self.subTest(arguments=sorted(arguments)):
                self.assertEqual(self.server.call("rm_rf", arguments), (grade_tools.NO_SESSION_TOOL, True))

    def test_m25_a_run_path_that_cannot_be_resolved(self):  # 40 41 42 43 51 52 59
        task = self.take()
        outside = ("run outside the runs root", True)
        self.assertEqual(self.server.call("source_read", {**self.ids(task), "run": "bad\x00path", "path": "page.html",
                                                          "from": 1, "to": 1}), outside)  # realpath: ValueError
        here = os.getcwd()
        gone = pathlib.Path(tempfile.mkdtemp())
        os.chdir(gone)
        try:
            gone.rmdir()  # a relative run in a folder that no longer exists: realpath can't get the cwd (OSError)
            self.assertEqual(self.server.call("source_read", {**self.ids(task), "run": "acme-r1", "path": "page.html",
                                                              "from": 1, "to": 1}), outside)
        finally:
            os.chdir(here)

    def test_m25_a_call_counts_from_zero_when_the_lease_holds_no_count(self):  # 60
        task = self.take()
        path = self.run / "leases" / "prove" / "b001.json"
        path.write_text(json.dumps({**self.lease(), "tool_calls": "x"}), encoding="utf-8")
        call(self.server, "source_read", {**self.ids(task), "path": "page.html", "from": 1, "to": 1})
        self.assertEqual(self.lease()["tool_calls"], 1)

    def test_m25_a_call_holds_the_lock_named_session(self):  # 53, no thread, no deadline
        real, names = grade_tools._held, []

        def held(root, name):
            names.append(name)
            return real(root, name)
        task = self.take()
        with mock.patch.object(grade_tools, "_held", held):
            got = call(self.server, "source_read", {**self.ids(task), "path": "page.html", "from": 1, "to": 1})
        self.assertFalse(got[1], got)
        self.assertEqual(names, ["session"])  # .locks/session.lock, the one grade next and grade accept hold

    def test_m25_a_call_waits_for_the_session_lock(self):  # 53, through a thread
        import fcntl
        import threading
        task = self.take()
        result = []
        worker = threading.Thread(target=lambda: result.append(call(self.server, "source_read", {
            **self.ids(task), "path": "page.html", "from": 1, "to": 1})))
        with open(self.run / ".locks" / "session.lock", "a+b") as fh:
            fcntl.flock(fh, fcntl.LOCK_EX)
            worker.start()
            worker.join(timeout=3)
            try:
                self.assertTrue(worker.is_alive())  # the lease is renewed only under the lock
                self.assertEqual(self.lease()["tool_calls"], 0)
            finally:
                fcntl.flock(fh, fcntl.LOCK_UN)
        worker.join(timeout=60)
        self.assertEqual(result[0][1], False)
        self.assertEqual(self.lease()["tool_calls"], 1)

    def test_m25_serve_reads_lines_as_utf8_and_answers_each(self):  # 33 20 45 54 21 46 34 61 67 47 62 9
        import io
        parse = {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "Parse error"}}
        ping = json.dumps({"jsonrpc": "2.0", "id": 7, "method": "ping"}).encode()
        data = (b"\n   \n" + b"\xff\xfe not utf-8\n" + b'{"jsonrpc": "2.0", "id": "\xed\xa0\x80", "method": "ping"}\n'
                + b"{broken\n" + deep_json(100000).encode() + b"\n" + ping + b"\n")
        want = [parse, parse, parse, parse, {"jsonrpc": "2.0", "id": 7, "result": {}}]
        self.assertEqual(self.serve(io.TextIOWrapper(io.BytesIO(data), encoding="utf-8")), want)  # its .buffer
        self.assertEqual(self.serve(io.BytesIO(data)), want)  # bytes lines
        self.assertEqual(self.serve(io.StringIO("\n{broken\n" + ping.decode() + "\n")), want[3:])  # text lines

    def test_m25_the_operator_log_names_the_tool_and_keeps_the_traceback(self):  # 11 39 58 66
        # as grade_tools.Tools.run logs its own (test_grade_tools: test_the_log_names_the_tool_and_keeps_the_traceback)
        task = self.take()
        with mock.patch.object(grade_tools, "Tools", side_effect=RuntimeError("boom")), \
                self.assertLogs("argus_claims.mcp_server", level="WARNING") as logs:
            got = call(self.server, "source_read", {**self.ids(task), "path": "page.html", "from": 1, "to": 1})
        self.assertEqual(got, ("source_read: the tool failed", True))
        (record,) = logs.records
        self.assertEqual(record.name, "argus_claims.mcp_server")
        self.assertEqual(record.getMessage(), "source_read failed")
        self.assertIsInstance(record.exc_info, tuple)  # exc_info=False leaves False here, not None
        self.assertIs(record.exc_info[0], RuntimeError)

    def test_m25_serve_flushes_an_answer_before_it_reads_on(self):  # 35, in process: no child process, no deadline
        import mcp_server
        events = []

        class Out:
            def write(self, text):
                events.append(("write", json.loads(text)["id"]))

            def flush(self):
                events.append(("flush",))

        def lines():  # the client sends the next message only once it has the answer to this one
            for mid in (1, 2):
                yield json.dumps({"jsonrpc": "2.0", "id": mid, "method": "ping"}) + "\n"
                events.append(("read on",))
        self.assertEqual(mcp_server.serve(self.root, "source", stdin=lines(), stdout=Out()), 0)
        self.assertEqual(events, [("write", 1), ("flush",), ("read on",), ("write", 2), ("flush",), ("read on",)])

    def test_m25_serve_flushes_each_answer(self):  # 35, through the .pyz's real stdout
        import select
        proc = subprocess.Popen([sys.executable, "-I", str(TS.STATE["pyz"]), "tools", "serve", "--runs-root",
                                 str(self.root)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                env=TS.env())
        try:
            proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": 1, "method": "ping"}).encode() + b"\n")
            proc.stdin.flush()  # stdin stays open: the client waits for this answer before it sends more
            ready, _w, _x = select.select([proc.stdout], [], [], 120)  # the .pyz starting on a loaded machine
            self.assertTrue(ready, "no answer while stdin is open: not flushed")
            self.assertEqual(json.loads(proc.stdout.readline()), {"jsonrpc": "2.0", "id": 1, "result": {}})
        finally:
            proc.stdin.close()
            proc.wait(timeout=60)
            proc.stdout.close()
            proc.stderr.close()


class SourceToolsTwentyFive(Base):
    """Mutation round 25r: grade_tools.py's survivors, the session door's source tools . Each test names the
    survivor ids (argus-claims-mutation/r25/survivors-T.json) it was written for. In process: no child process."""
    SENTENCE = " Every call also gives run, unit and lease exactly as your task line gives them."
    IDS = {"run": {"type": "string", "description": "The run folder, as run= in your task line."},
           "unit": {"type": "string",
                    "description": "Your unit, as unit= in your task line (for the holdout, your part, as part= gives it)."},
           "lease": {"type": "string", "description": "Your lease token, as lease= in your task line."}}
    READ_RULE = "source_read: the input must be {path: text, from: whole number, to: whole number}"
    NOT_LISTED = "source_read: not a file sources.sha256 lists"

    def tools(self):
        return grade_tools.Tools(self.run, fetcher=self.fetcher, sources=True)

    def list_source(self, name, data, digest=None):
        (self.run / "sources" / name).write_bytes(data)
        self.list_name(name, digest or sha(data))

    def list_name(self, name, digest=None):
        with open(self.run / "sources.sha256", "a", encoding="utf-8") as fh:
            fh.write(f"{digest or sha(b'x')}  sources/{name}\n")

    def read(self, tools, name, first=1, last=400):
        return tools.run("source_read", {"path": name, "from": first, "to": last})

    def renders(self):  # one per reading the cache doesn't hold
        return mock.patch.object(grade_tools.C, "_line_texts", wraps=grade_tools.C._line_texts)

    def set_rules(self, rules):
        meta = json.loads((self.run / "run.json").read_text(encoding="utf-8"))
        (self.run / "run.json").write_text(json.dumps({**meta, "exclusions": rules}), encoding="utf-8")

    # what a client is told: tools/list, the input rules, an unknown tool ---------------------------------------------

    def test_m25r_tools_list_shows_the_source_tools_exactly(self):
        # 16 17 18 19 20 21 22 23 24 25 26 36 37 38 39 40-56 65-84; and 9 10 11 through SOURCE_SHAPES
        listed = {t["name"]: t for t in self.server.handle({"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
                  ["result"]["tools"]}
        grep = ("Search the publisher's pages saved for this run (sources/, the files sources.sha256 lists) for a "
                "regular expression (no backreferences or lookaround). Returns at most 50 matching lines, each as "
                "sources/<file>#L<n>: <text>, read as the corpus reads them. path_glob, when given, limits the search "
                "to files whose name under sources/ matches it, for example *.md.")
        read = ("Read lines from..to of one saved page; path is the file's name under sources/, for example llms.txt. "
                "Returns at most 400 lines, each as L<n>| <text>, numbered as in the file, under the heading "
                "sources/<file>; cite them as sources/<file>#L<n> or sources/<file>#L<n>-L<m>.")
        self.assertEqual(listed["source_grep"], {"name": "source_grep", "description": grep + self.SENTENCE,
                                                 "inputSchema": {"type": "object", "properties": {
                                                     "pattern": {"type": "string",
                                                                 "description": "The regular expression."},
                                                     "path_glob": {"type": "string", "description": "Only files whose "
                                                                   "name under sources/ matches this glob."},
                                                     **self.IDS},
                                                     "required": ["pattern", "run", "unit", "lease"],
                                                     "additionalProperties": False}})
        self.assertEqual(listed["source_read"], {"name": "source_read", "description": read + self.SENTENCE,
                                                 "inputSchema": {"type": "object", "properties": {
                                                     "path": {"type": "string",
                                                              "description": "The file's name under sources/."},
                                                     "from": {"type": "integer", "description":
                                                              "The first line to read, counting from 1."},
                                                     "to": {"type": "integer", "description": "The last line to read; "
                                                            "at most 400 lines from the first."},
                                                     **self.IDS},
                                                     "required": ["path", "from", "to", "run", "unit", "lease"],
                                                     "additionalProperties": False}})
        for name in ("source_grep", "source_read"):  # what the client is told is what the tool enforces
            with self.subTest(name=name):
                types, required, _rule = grade_tools.SOURCE_SHAPES[name]
                schema = listed[name]["inputSchema"]
                self.assertEqual({k: {"string": str, "integer": int}[v["type"]] for k, v in schema["properties"].items()
                                  if k not in self.IDS}, types)
                self.assertEqual(set(schema["required"]) - set(self.IDS), required)

    def test_m25r_each_required_field_is_required(self):  # 9 10 11 12 13
        task = self.take()
        full = {"path": "page.html", "from": 1, "to": 1}
        for field in full:
            with self.subTest(missing=field):
                rest = {k: v for k, v in full.items() if k != field}
                self.assertEqual(call(self.server, "source_read", {**self.ids(task), **rest}), (self.READ_RULE, False))
        self.assertEqual(call(self.server, "source_read", {**self.ids(task), **full, "from": "1"}),
                         (self.READ_RULE, False))
        self.assertEqual(call(self.server, "source_grep", {**self.ids(task), "path_glob": "*.md"}),
                         ("source_grep: the input must be {pattern: text, path_glob?: text}", False))

    def test_m25r_an_unknown_tool_is_named_word_for_word(self):  # 1
        text = "no such tool (the tools are repo_grep, repo_read, http_get, http_grep, source_grep, source_read)"
        self.assertEqual(self.tools().run("rm_rf", {}), text)
        self.assertEqual(self.server.call("rm_rf", {}), (text, True))

    # the reading cache -----------------------------------------------------------------------------------------------

    def test_m25r_a_reading_is_kept_by_path_size_mtime_and_rules(self):  # 4 5 6 7
        tools = self.tools()
        self.list_source("a.md", b"First page, in words.\n")
        self.list_source("b.md", b"Other page, in words.\n")  # the same size
        a, b = self.run / "sources" / "a.md", self.run / "sources" / "b.md"
        st = a.stat()
        os.utime(b, ns=(st.st_atime_ns, st.st_mtime_ns))  # and the same mtime
        self.assertIn("L1| First page, in words.", self.read(tools, "a.md"))
        self.assertIn("L1| Other page, in words.", self.read(tools, "b.md"))  # another path: another reading
        a.write_bytes(b"Fresh page, in words.\n")  # same size, a new mtime
        os.utime(a, ns=(st.st_atime_ns, st.st_mtime_ns + 10 ** 9))
        self.assertIn("L1| Fresh page, in words.", self.read(tools, "a.md"))
        st = a.stat()
        a.write_bytes(b"Fresher page, in words.\n")  # a new size, the same mtime
        os.utime(a, ns=(st.st_atime_ns, st.st_mtime_ns))
        self.assertIn("L1| Fresher page, in words.", self.read(tools, "a.md"))
        self.assertNotIn("Acme is the best.", self.read(tools, "notes.md"))  # RULES leave the register block out
        self.set_rules([])
        self.assertIn("Acme is the best.", self.read(self.tools(), "notes.md"))  # the same file under other rules

    def test_m25r_the_cache_keeps_the_32_last_used(self):  # 8 28 29 30 31 86 (as RoundNineteen's for repo_read)
        for n in range(34):
            self.list_source(f"f{n:02d}.md", f"file {n}\n".encode())
        grade_tools._READINGS.clear()
        tools = self.tools()

        def read(n):
            return self.read(tools, f"f{n:02d}.md", 1, 1)
        with self.renders() as rendered:
            for n in range(32):
                read(n)
            read(0)  # used again: now the newest
            read(32)  # evicts f01, the least recently used
            self.assertEqual(rendered.call_count, 33)
            read(0)
            self.assertEqual(rendered.call_count, 33)
            read(1)
            self.assertEqual(rendered.call_count, 34)
            read(32)
            self.assertEqual(rendered.call_count, 34)
        self.assertEqual(len(grade_tools._READINGS), 32)

    def test_m25r_the_cache_is_keyed_by_the_rules_not_their_key_order(self):  # 85
        ruled = self.read(self.tools(), "notes.md")
        self.set_rules([dict(reversed(list(rule.items()))) for rule in RULES])
        with self.renders() as rendered:
            self.assertEqual(self.read(self.tools(), "notes.md"), ruled)
            self.assertEqual(rendered.call_count, 0)

    def test_m25r_a_file_read_through_repo_and_through_sources_is_read_each_way(self):  # 3
        # a run whose repo/ is a link to sources/: one file, read by repo_read as a repo file (a lone \r stays in its
        # line; its bytes aren't the listed page's) and by source_read as the corpus reads it (\r is a line break)
        import shutil
        shutil.rmtree(self.run / "repo")
        (self.run / "repo").symlink_to(self.run / "sources", target_is_directory=True)
        self.list_source("cr.txt", b"first\rsecond\n", digest=sha(b"an older copy"))
        tools = self.tools()
        repo = tools.run("repo_read", {"path": "cr.txt", "from": 1, "to": 2})
        self.assertTrue(repo.startswith("=== repo/cr.txt (lines 1-1 of 1) ==="), repo)
        self.assertEqual(self.read(tools, "cr.txt", 1, 2),
                         "=== sources/cr.txt (lines 1-2 of 2) ===\nL1| first\nL2| second")

    # the listing and the search: what is skipped ---------------------------------------------------------------------

    def test_m25r_a_listed_name_that_is_no_plain_file_is_not_listed(self):  # 57
        os.symlink(self.run / "run.json", self.run / "sources" / "link.md")  # a file, but outside sources/
        (self.run / "sources" / "dir.md").mkdir()
        for name in ("link.md", "dir.md", "gone.md"):
            self.list_name(name)
        tools = self.tools()
        for name in ("link.md", "dir.md", "gone.md"):
            with self.subTest(name=name):
                self.assertEqual(self.read(tools, name, 1, 2), self.NOT_LISTED)

    def test_m25r_a_listed_name_that_cannot_be_resolved_costs_only_itself(self):  # 58 59
        self.list_name("n" * 300 + ".md")  # stat: ENAMETOOLONG (OSError)
        self.list_name("nul\x00.md")  # resolve: embedded null byte (ValueError)
        tools = self.tools()
        self.assertEqual(self.read(tools, "page.html", 1, 1),
                         "=== sources/page.html (lines 1-1 of 2) ===\nL1| We build houses.")
        self.assertEqual(self.read(tools, "n" * 300 + ".md", 1, 1), self.NOT_LISTED)

    def test_m25r_a_listed_symlink_loop_costs_only_itself(self):  # the loop fix, 12 Nov
        # Python 3.12's Path.resolve raises RuntimeError on a symlink loop (3.13: OSError); either way it's a listed
        # name that can't be resolved, skipped like any other, never every source tool's failure
        (self.run / "sources" / "loop.md").symlink_to(self.run / "sources" / "loop.md")
        self.list_name("loop.md")
        tools = self.tools()
        self.assertEqual(self.read(tools, "page.html", 1, 1),
                         "=== sources/page.html (lines 1-1 of 2) ===\nL1| We build houses.")
        self.assertEqual(self.read(tools, "loop.md", 1, 1), self.NOT_LISTED)
        self.assertEqual(grade_tools._grep_sources(self.run, RULES, "houses", None, grade_tools.READ_MAX,
                                                   grade_tools.GREP_SOFT),
                         {"hits": [("page.html", 1, "We build houses.")], "total": 1, "searched": 2, "files": 2,
                          "oversize": 0})
        self.assertEqual(tools.run("source_grep", {"pattern": "houses"}), "sources/page.html#L1: We build houses.")

    def test_a_symlink_loop_for_the_sources_folder_lists_nothing(self):
        tools = self.tools()
        shutil.rmtree((self.run / "sources"))
        (self.run / "sources").symlink_to((self.run / "sources"))  # a symlink loop where the folder was
        self.assertEqual(self.read(tools, "page.html", 1, 1), self.NOT_LISTED)

    def test_m25r_the_search_skips_a_page_it_cannot_read(self):  # 61 62 63
        self.list_source("locked.md", b"We build houses here too.\n")
        self.list_source("odd.md", b"We build houses there.\n")
        real = grade_tools._source_reading

        def reading(name, path, rules):
            if name == "locked.md":
                raise PermissionError(13, "Permission denied")
            if name == "odd.md":
                raise ValueError("a page that can't be read")
            return real(name, path, rules)
        with mock.patch.object(grade_tools, "_source_reading", side_effect=reading):
            found = grade_tools._grep_sources(self.run, RULES, "houses", None, grade_tools.READ_MAX,
                                              grade_tools.GREP_SOFT)
        self.assertEqual(found, {"hits": [("page.html", 1, "We build houses.")], "total": 1, "searched": 4, "files": 4,
                                 "oversize": 0})

    def test_m25r_the_soft_limit_stops_the_search_where_it_says(self):  # 32 33 34
        with mock.patch.object(grade_tools.time, "monotonic", return_value=100.0):  # no time passes
            stopped = grade_tools._grep_sources(self.run, RULES, "houses", None, grade_tools.READ_MAX, 0)
            full = grade_tools._grep_sources(self.run, RULES, "houses", None, grade_tools.READ_MAX, 1)
        self.assertEqual(stopped, {"hits": [], "total": 0, "searched": 0, "files": 2, "oversize": 0})  # 0 >= 0
        self.assertEqual(full, {"hits": [("page.html", 1, "We build houses.")], "total": 1, "searched": 2, "files": 2,
                                "oversize": 0})


def deep_json(n):
    return "[" * n + "]" * n


# Review 16 S2: the task tool (R2-3, R2-4, R2-9, R2-10) ---

TASK_ENTRY = {  # exactly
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
                                   "lease": {"type": "string", "description": "Your lease token, as lease= in your "
                                                                              "task line: none for a lister."}},
                    "required": ["run", "unit", "lease"],
                    "additionalProperties": False},
    "_meta": {"anthropic/maxResultSizeChars": 500000}}
TOKEN = "f" * 32
FIXED_NOW = 1_800_000_000.0
LEASE_GONE = "lease expired or unknown: stop and answer with what you have"
SHARD_GONE = "shard unknown, changed or already listed"
TOO_LONG = "task: the task is longer than 500000 characters, more than a tool result can carry"
NEED_IDS = "the input must hold run, unit and lease as text"


def fixed():
    """secrets.token_hex and the session clock patched, so two runs of a command give the same lease and files."""
    import contextlib
    import session
    stack = contextlib.ExitStack()
    stack.enter_context(mock.patch.object(session.secrets, "token_hex", return_value=TOKEN))
    stack.enter_context(mock.patch.object(session, "_now", return_value=FIXED_NOW))
    return stack


def files(path):
    path = pathlib.Path(path)
    return {p.relative_to(path).as_posix(): p.read_bytes() for p in sorted(path.rglob("*")) if p.is_file()}


class TaskTool(Base):
    """S2-e to S2-k, S2-n, S2-o: task for a grader's unit and for the holdout."""

    def twice(self, argv, run=None):
        """'s way: the command without --header-only, then, on the same path restored, with it. Returns both
        lines (the default first) and both trees."""
        run = run or self.run
        backup = self.base / f"backup-{len(list(self.base.iterdir()))}"
        shutil.copytree(run, backup)
        with fixed():
            code, out, err = TS.run_cli(argv)
        self.assertEqual(code, 0, err)
        default, default_tree = out, TS.TC.tree(run)
        shutil.rmtree(run)
        shutil.copytree(backup, run)
        flagged = list(argv)
        flagged.insert(3, "--header-only")
        with fixed():
            code, out, err = TS.run_cli(flagged)
        self.assertEqual(code, 0, err)
        return default, out, default_tree, TS.TC.tree(run)

    def graded(self):
        ids = [TS.cid(i) for i in range(1, 32)]
        for kind in ("prove", "disprove"):
            (self.run / f"{kind}.jsonl").write_text("".join(json.dumps(r) + "\n" for r in TS.rows_for(kind, ids)),
                                                    encoding="utf-8")

    def task_call(self, unit, lease, run=None):
        return call(self.server, "task", {"run": str(run or self.run), "unit": unit, "lease": lease})

    def test_s2_e_tools_list(self):  # task last, exactly its entry; the five unchanged
        tools = self.server.handle({"jsonrpc": "2.0", "id": 1, "method": "tools/list"})["result"]["tools"]
        self.assertEqual([t["name"] for t in tools][-1], "task")
        self.assertEqual(json.dumps(tools[-1], sort_keys=True), json.dumps(TASK_ENTRY, sort_keys=True))
        ids = {"run": {"type": "string", "description": "The run folder, as run= in your task line."},
               "unit": {"type": "string", "description": "Your unit, as unit= in your task line (for the holdout, "
                                                         "your part, as part= gives it)."},
               "lease": {"type": "string", "description": "Your lease token, as lease= in your task line."}}
        for tool, api in zip(tools[:5], R.TOOLS + grade_tools.SOURCE_TOOLS):  # step 2's entries, built here again
            with self.subTest(tool=api["name"]):
                want = {"name": api["name"],
                        "description": api["description"] + " Every call also gives run, unit and lease exactly as "
                                                            "your task line gives them.",
                        "inputSchema": {**api["input_schema"],
                                        "properties": {**api["input_schema"]["properties"], **ids},
                                        "required": api["input_schema"]["required"] + ["run", "unit", "lease"]}}
                self.assertEqual(json.dumps(tool, sort_keys=True), json.dumps(want, sort_keys=True))
        self.assertEqual(self.server.call("nope", {}), (grade_tools.NO_SESSION_TOOL, True))
        import mcp_server
        self.assertEqual(mcp_server.NAMES[-1], "task")

    def test_s2_f_a_graders_task_is_grade_nexts(self):  # step 4, step 7
        default, flagged, _a, _b = self.twice(["grade", "next", self.run, "--pass", "prove"])
        default, flagged = json.loads(default), json.loads(flagged)
        got = self.task_call(flagged["unit"], flagged["lease"])
        self.assertEqual(got, (default["task"], False))

    def test_a_half_of_a_split_unit_gets_its_task(self):
        # A unit over its turn limit is split (session.py), and its halves are graded in the session door too: the task
        # tool, like every tool, finds a half's lease (b001.1) as it finds a unit's.
        ids = [TS.cid(i) for i in range(1, 16)]
        TS.grade_run._save_ledger(self.run, "prove", "b001", {"unit": "b001", "ids": ids, "attempts": [
            {"attempt": 1, "outcome": "split", "code": "TURN_LIMIT"}], "into": ["b001.1", "b001.2"]})
        code, out, err = TS.run_cli(["grade", "next", self.run, "--pass", "prove"])
        self.assertEqual(code, 0, err)
        line = json.loads(out)
        self.assertEqual(line["unit"], "b001.1")
        text, is_error = self.task_call("b001.1", line["lease"])
        self.assertFalse(is_error, text)
        self.assertIn("unit=b001.1 ", text.split("\n", 1)[0])

    def test_s2_g_the_holdouts_task_is_holdout_draws(self):
        self.graded()
        default, flagged, _a, _b = self.twice(["holdout", "draw", self.run])
        default, flagged = json.loads(default), json.loads(flagged)
        tasks = {p["part"]: p["task"] for p in default["parts"]}
        for part in flagged["parts"]:  # each part's task is its own, under its own lease
            with self.subTest(part=part["part"]):
                self.assertEqual(self.task_call(part["part"], part["lease"]), (tasks[part["part"]], False))
        h1 = flagged["parts"][0]  # (under fixed() every part's token is the same)
        self.assertEqual(self.task_call("holdout", h1["lease"]), (LEASE_GONE, True))  # the unit before parts
        code, out, err = TS.run_cli(["holdout", "replace", self.run, "h1", "--header-only"])
        self.assertEqual(code, 0, err)
        self.assertEqual(self.task_call("h1", h1["lease"]), (LEASE_GONE, True))  # a replaced part's lease is void
        singles = json.loads(out)["parts"]
        for single in singles:
            text, is_error = self.task_call(single["part"], single["lease"])
            self.assertFalse(is_error, text)
            self.assertEqual(text.split("\n", 1)[0], single["header"])
        self.assertNotEqual(singles[0]["lease"], singles[1]["lease"])
        for unit in ("h2", singles[1]["part"]):  # another part's lease is no lease
            self.assertEqual(self.task_call(unit, singles[0]["lease"]), (LEASE_GONE, True))

    def test_s2_h_renews_without_counting_and_answers_past_the_limit(self):  # step 3
        import session
        task = self.take()
        later = self.lease()["expires_at"] - 1
        with mock.patch.object(session, "_now", return_value=later):
            text, is_error = self.task_call(task["unit"], task["lease"])
        self.assertFalse(is_error, text)
        lease = self.lease()
        self.assertEqual((lease["renewed_at"], lease["expires_at"], lease["tool_calls"]),
                         (later, later + session.LEASE_SECONDS, 0))
        path = self.run / "leases" / "prove" / "b001.json"
        path.write_text(json.dumps({**lease, "tool_calls": session.SESSION_TOOL_CALLS}), encoding="utf-8")
        again, is_error = self.task_call(task["unit"], task["lease"])
        self.assertEqual((again, is_error), (text, False))
        self.assertEqual(self.lease()["tool_calls"], session.SESSION_TOOL_CALLS)
        got = call(self.server, "source_read", {**self.ids(task), "path": "page.html", "from": 1, "to": 1})
        self.assertEqual(got, (session.TOOL_LIMIT, True))

    def test_s2_i_each_refusal(self):  # R2-10
        import session
        task = self.take()
        ids = self.ids(task)
        for label, arguments in (("missing", {"run": ids["run"], "unit": ids["unit"]}),
                                 ("extra", {**ids, "path": "page.html"}), ("not text", {**ids, "unit": 1}),
                                 ("extra and outside", {**ids, "run": "/elsewhere", "x": 1})):
            with self.subTest(label=label):
                self.assertEqual(call(self.server, "task", arguments), (NEED_IDS, True))
        elsewhere = TS.make_run(self.base / "other", name="acme-r1")
        self.assertEqual(call(self.server, "task", {**ids, "run": str(elsewhere)}), ("run outside the runs root", True))
        holdout_token = "ab" * 16
        now = time.time()
        session.write_lease(self.run, session.holdout_lease_path(self.run, "h1"),
                            {"unit": "h1", "attempt": 1, "token_sha256": session.token_sha256(holdout_token),
                             "started_at": now, "renewed_at": now, "expires_at": now + 900, "tool_calls": 0,
                             "followed_up": False, "recorded": []})
        for label, unit, lease in (("a wrong token", "b001", "0" * 32), ("a b unit with the holdout's", "b001",
                                                                          holdout_token),
                                   ("holdout with a grader's", "h1", task["lease"]), ("x", "x", task["lease"]),
                                   ("the unit before parts", "holdout", holdout_token),
                                   ("s01", "s01", "none")):
            with self.subTest(label=label):
                self.assertEqual(self.task_call(unit, lease), (LEASE_GONE, True))
        with mock.patch.object(session, "_now", return_value=self.lease()["expires_at"]):
            self.assertEqual(self.task_call("b001", task["lease"]), (LEASE_GONE, True))
        meta = TS.read_json(self.run / "run.json")
        TS.write_json(self.run / "run.json", {**meta, "front_door": "service"})
        self.assertEqual(self.task_call("b001", task["lease"]),
                         ("WRONG_DOOR: task is the session door; this run is the service door's", True))

    def test_s2_j_task_too_long(self):  # step 6, R2-3: UTF-16 code units
        import session
        task = self.take()
        astral = chr(0x1F600)
        for text, answered in (("x" * 500001, False), ("x" * 500000, True), (astral * 250000 + "x", False),
                               (astral * 250000, True)):
            with self.subTest(length=len(text), answered=answered), \
                    mock.patch.object(session, "task_text", return_value=text):
                got = self.task_call("b001", task["lease"])
                self.assertEqual(got, (text, False) if answered else (TOO_LONG, True))

    def test_s2_k_checks_jsonl_gone_after_the_lease(self):  # step 5
        task = self.take()
        (self.run / "checks.jsonl").unlink()
        self.assertEqual(self.task_call("b001", task["lease"]),
                         ("INPUT_INVALID: checks.jsonl is missing or isn't UTF-8", True))
        (self.run / "claims.jsonl").unlink()
        text, is_error = self.task_call("b001", task["lease"])
        self.assertTrue(is_error)
        self.assertTrue(text.startswith("CLAIMS_MISSING: "), text)

    def test_s2_n_a_graders_call_changes_only_its_lease(self):
        task = self.take()
        before = files(self.run)
        self.assertFalse(self.task_call("b001", task["lease"])[1])
        after = files(self.run)
        self.assertEqual({k for k in set(before) | set(after) if before.get(k) != after.get(k)},
                         {"leases/prove/b001.json"})

    def test_s2_o_no_answer_holds_a_pass_row(self):  # R2-4
        task = self.take()
        self.graded()
        plants = {f"PLANT-{n}-{os.getpid()}" for n in range(7)}
        p = sorted(plants)
        rows = TS.rows_for("prove", TS.unit_ids("b002"))
        rows[0]["note"] = p[0]
        ledger = TS.read_json(self.run / "grade" / "prove" / "b001.json")
        TS.write_json(self.run / "grade" / "prove" / "b002.json",
                      {**ledger, "unit": "b002", "ids": TS.unit_ids("b002"), "rows": rows,
                       "attempts": [{"attempt": 1, "outcome": "ok"}]})
        (self.run / "prove.jsonl").write_text(json.dumps({"id": "C-001", "note": p[1]}) + "\n", encoding="utf-8")
        (self.run / "disprove.jsonl").write_text(json.dumps({"id": "C-001", "note": p[2]}) + "\n", encoding="utf-8")
        (self.run / "holdout.jsonl").write_text(json.dumps({"id": "C-001", "note": p[3]}) + "\n", encoding="utf-8")
        (self.run / "private").mkdir(exist_ok=True)
        (self.run / "private" / "x.jsonl").write_text(p[4], encoding="utf-8")
        lease = self.lease()
        lease.update(kept=[{"id": "C-001", "note": p[5]}], kept_call={"note": p[6]})
        (self.run / "leases" / "prove" / "b001.json").write_text(json.dumps(lease), encoding="utf-8")
        text, is_error = self.task_call("b001", task["lease"])
        self.assertFalse(is_error, text)
        self.assertTrue(text.startswith("ARGUS-CLAIMS-TASK "))
        for plant in plants:
            self.assertNotIn(plant, text)


class TaskShard(Base):
    """S2-l to S2-n: task for a lister's shard ."""

    def setUp(self):
        super().setUp()
        prev = TS.make_previous(self.base, judge={"C-009": {"verdict": "WITHDRAWN"}})
        sources = self.base / "sources.json"
        sources.write_text(json.dumps(TS.ListBase.SOURCES), encoding="utf-8")
        code, _out, err = TS.run_cli(["init", self.root / "acme-r2", "--publisher", "Acme", "--domain", "acme.example",
                                      "--sources", sources, "--front-door", "session", "--no-exclusions",
                                      "--previous-run", prev])
        self.assertEqual(code, 0, err)
        self.lrun = TS.fetched(self.root / "acme-r2", TS.ListBase.PAGES,
                               cache_extra={"https://acme.example/gone": {"status": 404, "sha256": "0" * 64},
                                            "https://acme.example/odd": {"status": 200, "sha256": "1" * 64}})

    def list_next(self, *flags):
        code, out, err = TS.run_cli(["list", "next", self.lrun, *flags])
        self.assertEqual(code, 0, err)
        return [json.loads(x) for x in out.splitlines()]

    def shard_call(self, shard, lease="none"):
        return call(self.server, "task", {"run": str(self.lrun), "unit": shard, "lease": lease})

    def test_s2_l_each_shards_task_is_list_nexts(self):  # R2-9
        backup = self.base / "backup"
        shutil.copytree(self.lrun, backup)
        default = self.list_next()
        shutil.rmtree(self.lrun)
        shutil.copytree(backup, self.lrun)
        headers = self.list_next("--header-only")
        self.assertEqual([h["shard"] for h in headers], [d["shard"] for d in default])
        for d in default:
            for lease in ("none", "anything"):
                with self.subTest(shard=d["shard"], lease=lease):
                    self.assertEqual(self.shard_call(d["shard"], lease), (d["task"], False))
        self.assertEqual(call(self.server, "task", {"run": str(self.lrun), "unit": "s001", "lease": 7}),
                         (NEED_IDS, True))  # R2-9: still text, though its value isn't read

    def test_s2_m_shard_gone(self):
        self.list_next("--header-only")
        plan = self.lrun / "lister" / "plan.json"
        saved = plan.read_bytes()
        self.assertEqual(self.shard_call("s999"), (SHARD_GONE, True))
        changed = json.loads(saved)
        changed["shards"][0]["last"] += 1
        plan.write_text(json.dumps(changed), encoding="utf-8")
        self.assertEqual(self.shard_call("s001"), (SHARD_GONE, True))
        plan.write_text("{", encoding="utf-8")
        self.assertEqual(self.shard_call("s001"), (SHARD_GONE, True))
        plan.unlink()
        self.assertEqual(self.shard_call("s001"), (SHARD_GONE, True))
        plan.write_bytes(saved)
        self.assertFalse(self.shard_call("s001")[1])
        page = self.lrun / "sources" / "home.md"
        original = page.read_bytes()
        page.write_bytes(original + b"changed\n")
        text, is_error = self.shard_call("s001")
        self.assertTrue(is_error)
        self.assertTrue(text.startswith("SOURCE_CHANGED: "), text)
        page.write_bytes(original)
        proposals = self.base / "proposals.json"
        proposals.write_text(json.dumps({s["shard"]: {"new": [], "reworded": []}
                                         for s in json.loads(saved)["shards"]}), encoding="utf-8")
        code, _out, err = TS.run_cli(["list", "accept", self.lrun, proposals])
        self.assertEqual(code, 0, err)
        self.assertEqual(self.shard_call("s001"), (SHARD_GONE, True))

    def test_s2_n_a_shards_call_writes_nothing(self):  # no lock, no lease, no file
        self.list_next("--header-only")
        before = TS.TC.tree(self.lrun)
        self.assertFalse(self.shard_call("s001")[1])
        self.assertEqual(TS.TC.tree(self.lrun), before)


class MutationTwentySix(Base):
    """Mutation round 26: mcp_server.py's survivors (argus-claims-mutation/r26/survivors-mcp_server.json)."""

    def test_m26_a_plan_nested_too_deep_is_shard_gone(self):  # id 1: RecursionError reads as an unknown plan
        prev = TS.make_previous(self.base)
        sources = self.base / "sources.json"
        sources.write_text(json.dumps(TS.ListBase.SOURCES), encoding="utf-8")
        code, _out, err = TS.run_cli(["init", self.root / "acme-r2", "--publisher", "Acme", "--domain", "acme.example",
                                      "--sources", sources, "--front-door", "session", "--no-exclusions",
                                      "--previous-run", prev])
        self.assertEqual(code, 0, err)
        run = TS.fetched(self.root / "acme-r2", TS.ListBase.PAGES)
        self.assertEqual(TS.run_cli(["list", "next", run, "--header-only"])[0], 0)
        (run / "lister" / "plan.json").write_text("[" * 100000 + "]" * 100000, encoding="utf-8")
        self.assertEqual(call(self.server, "task", {"run": str(run), "unit": "s001", "lease": "none"}),
                         (SHARD_GONE, True))

    def test_m26_a_task_holding_a_lone_surrogate_is_answered(self):  # id 2: "surrogatepass" in the length count
        import session
        task = self.take()  # a run path with a non-UTF-8 byte gives the task text such a character
        text = "ARGUS-CLAIMS-TASK run=/runs/acme-\udcff pass=prove"
        with mock.patch.object(session, "task_text", return_value=text):
            self.assertEqual(call(self.server, "task", {**self.ids(task)}), (text, False))


class SlowFetcher(FakeFetcher):
    """A fetcher that sleeps `delay` seconds per get, and counts how many gets are in flight at once."""

    def __init__(self, delay):
        super().__init__()
        self.delay, self.now, self.peak = delay, 0, 0
        self.lock = threading.Lock()

    def get(self, url, **kw):
        with self.lock:
            self.now += 1
            self.peak = max(self.peak, self.now)
        try:
            time.sleep(self.delay)
            return super().get(url, **kw)
        finally:
            with self.lock:
                self.now -= 1


class SlicedOut:
    """A stdout that takes a line one character at a time, yielding between characters, so a writer that is not
    serialised interleaves; it stamps the time each line's last write returned."""

    def __init__(self):
        self.t0, self.raw, self.stamps = time.monotonic(), [], []

    def write(self, text):
        for ch in text:
            self.raw.append(ch)
            time.sleep(0)
        if text.endswith("\n"):
            self.stamps.append(time.monotonic() - self.t0)
        return len(text)

    def flush(self):
        pass

    def lines(self):
        return "".join(self.raw).split("\n")[:-1]


class Concurrent(Base):
    """Issue #8: `tools serve` handles calls on a small bounded thread pool, writes to stdout are serialised, and one
    Fetcher with its robots.txt cache serves a run."""
    SLOW = 1.5

    def setUp(self):
        super().setUp()
        self.slow = SlowFetcher(self.SLOW)
        self.prove, self.disprove = self.take("prove"), self.take("disprove")

    def msg(self, mid, name, arguments):
        return json.dumps({"jsonrpc": "2.0", "id": mid, "method": "tools/call",
                           "params": {"name": name, "arguments": arguments}}) + "\n"

    def ping(self, mid):
        return json.dumps({"jsonrpc": "2.0", "id": mid, "method": "ping"}) + "\n"

    def get(self, mid, url):
        return self.msg(mid, "http_get", {**self.ids(self.prove), "url": url})

    def read(self, mid):
        return self.msg(mid, "source_read", {**self.ids(self.disprove), "path": "page.html", "from": 1, "to": 1})

    def serve(self, lines, fetcher="slow"):
        import mcp_server
        out = SlicedOut()
        t0 = time.monotonic()
        fetcher = self.slow if fetcher == "slow" else fetcher
        self.assertEqual(mcp_server.serve(self.root, "source", stdin=iter(lines), stdout=out, fetcher=fetcher), 0)
        return out, time.monotonic() - t0

    def test_8_a_slow_call_does_not_delay_a_fast_one(self):
        out, _total = self.serve([self.get(1, "https://acme.example/up"), self.read(2), self.ping(3)])
        at = {json.loads(x)["id"]: t for x, t in zip(out.lines(), out.stamps)}
        self.assertEqual(sorted(at), [1, 2, 3])
        print(f"\n  timing: http_get id=1 t={at[1]:.2f}s  source_read id=2 t={at[2]:.2f}s  ping id=3 t={at[3]:.2f}s")
        self.assertLess(at[3], self.SLOW / 2)
        self.assertLess(at[2], self.SLOW / 2)
        self.assertGreaterEqual(at[1], self.SLOW)

    def test_8_each_response_carries_its_own_id_and_lines_never_interleave(self):
        lines = [self.ping(mid) if mid % 3 == 0 else self.read(mid) for mid in range(1, 41)]
        out, _total = self.serve(lines)
        parsed = [json.loads(x) for x in out.lines()]  # a partial or interleaved line would not parse
        self.assertEqual(sorted(m["id"] for m in parsed), list(range(1, 41)))
        for m in parsed:
            if m["id"] % 3 == 0:
                self.assertEqual(m["result"], {})
            else:
                self.assertFalse(m["result"]["isError"], m)
                self.assertIn("We build houses", m["result"]["content"][0]["text"])

    def test_8_the_pool_is_bounded_and_concurrent(self):
        import mcp_server
        self.slow.delay = 0.2
        n = mcp_server.WORKERS + 8
        out, _total = self.serve([self.get(mid, f"https://acme.example/u{mid}") for mid in range(1, n + 1)])
        self.assertEqual(sorted(json.loads(x)["id"] for x in out.lines()), list(range(1, n + 1)))
        self.assertGreater(self.slow.peak, 1)
        self.assertLessEqual(self.slow.peak, mcp_server.WORKERS)

    def test_8_robots_txt_is_fetched_once_per_host_across_calls(self):
        import fetch
        seen, lock = [], threading.Lock()

        def request(_self, ips, port, host, target, max_bytes=None, accept=None):
            time.sleep(0.2)
            with lock:
                seen.append((host, target))
            body = b"User-agent: *\nAllow: /\n" if target == "/robots.txt" else b"<p>Uptime was 99.9 percent.</p>\n"
            return 200, {"content-type": "text/html"}, body

        with mock.patch.object(fetch.Fetcher, "_request", request), \
                mock.patch.object(fetch.Fetcher, "_resolve", staticmethod(lambda host: ["93.184.216.34"])):
            out, _total = self.serve([self.get(mid, f"https://acme.example/p{mid}") for mid in range(1, 10)],
                                     fetcher=None)
        self.assertEqual(len(out.lines()), 9)
        self.assertEqual(seen.count(("acme.example", "/robots.txt")), 1)
        self.assertEqual(len([x for x in seen if x[1] != "/robots.txt"]), 9)

    def test_8_no_fetched_body_outlives_its_call_and_the_robots_cache_is_shared(self):
        # A Fetcher keeps every body it fetched (Fetcher.bodies) and its log; nothing on the serve path drains them, so
        # a Fetcher shared across calls would hold every body of the run for the server's life. Only the robots.txt
        # cache may be shared. The stand-in keeps bodies exactly as the real _request does.
        import fetch
        held, caches, lock = [], set(), threading.Lock()

        def request(_self, ips, port, host, target, max_bytes=None, accept=None):
            body = b"User-agent: *\nAllow: /\n" if target == "/robots.txt" else b"<p>Uptime was 99.9 percent.</p>\n"
            with lock:
                held.append(len(_self.bodies))
                caches.add(id(_self.robots))
            _self.bodies.append(body)
            return 200, {"content-type": "text/html"}, body

        with mock.patch.object(fetch.Fetcher, "_request", request), \
                mock.patch.object(fetch.Fetcher, "_resolve", staticmethod(lambda host: ["93.184.216.34"])):
            out, _total = self.serve([self.get(mid, f"https://acme.example/b{mid}") for mid in range(1, 13)],
                                     fetcher=None)
        self.assertEqual(len(out.lines()), 12)
        self.assertEqual(len(held), 13)  # 12 pages + one robots.txt
        self.assertLessEqual(max(held), 1, held)  # a call's Fetcher holds at most its own robots.txt body
        self.assertEqual(len(caches), 1)  # every call read the run's one robots.txt cache

    def test_8_eof_waits_for_the_calls_in_flight(self):
        out, total = self.serve([self.get(1, "https://acme.example/up")])  # stdin ends at once
        self.assertEqual([json.loads(x)["id"] for x in out.lines()], [1])
        self.assertGreaterEqual(total, self.SLOW)


if __name__ == "__main__":
    unittest.main()
