# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/grade_loop.py: one batch's conversation ("slice 3a"). A fake transport plays the
API. The oracles are the checks themselves: pass_rows.errors (VR-04) and gates (G3)."""
import copy
import hashlib
import importlib.util
import itertools
import json
import os
import pathlib
import tempfile
import threading
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)


def load(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, f"{name}.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


LOOP, R, P, T, G = load("grade_loop"), load("grade_request"), load("pass_rows"), load("grade_tools"), load("gates")

PAGE = b"<html><body><p>We build houses.</p>\n<p>Since 1990.</p></body></html>\n"
ABOUT = b"<p>Since 1990. Since 1990.</p>\n"  # a fetched body where the quote occurs twice
NEW = b"<p>Founded in 1990 by the Acme family.</p>\n"  # fetched only when the grader asks
HOSTS = ["acme.example"]
CLAIMS = [
    {"id": "C-001", "claim": "Acme has built houses since 1990."},
    {"id": "C-002", "claim": "Acme is MIT licensed."},
    {"id": "C-003", "claim": "Acme was founded in 1990."},
]
LAST_TURN = "Last turn: answer now, with every row. Tools are not run after this."
NO_TOOLS_LEFT = "no tool calls left for this batch: answer from what you have"
FOLLOW_UP = "Your answer has these problems. Answer again with every row of the batch, fixed:"
USAGE = {"input_tokens": 1000, "cache_read_input_tokens": 200000, "cache_creation_input_tokens": 5000,
         "output_tokens": 3000}
THINK = {"type": "thinking", "thinking": "weighing the checks", "signature": "c2lnbmF0dXJl"}
RECORD_KEYS = {"pass", "unit", "attempt", "turn", "model_requested", "model_served", "request_id", "input_tokens",
               "cache_read_tokens", "cache_write_tokens", "output_tokens", "cost_usd", "stop_reason", "latency_ms",
               "prompt_sha256", "status"}
IDS = itertools.count(1)

# Rows. Line numbers: sources/page.html L1 "We build houses.", L2 "Since 1990."; repo/README.md L3 "We build houses.",
# L4 "Licensed under MIT."; repo/claim.md L1 is C-001's own sentence.
PROVE_OK = {"id": "C-001", "evidence": "artefact", "uncovered": [], "refs": [{"ref": "sources/page.html#L1", "quote": "We build houses."}],
            "note": "The page says so."}
PROVE_BAD_LINE = dict(PROVE_OK, refs=[{"ref": "sources/page.html#L2", "quote": "We build houses."}])
PROVE_NONE = {"id": "C-002", "evidence": "none", "uncovered": [], "refs": [], "note": "Nothing found."}
DIS_NO = {"id": "C-001", "contradiction": "no", "refs": [{"ref": "sources/page.html#L2", "quote": "Since 1990."}],
          "note": "Consistent."}
SIDE_A = {"ref": "sources/page.html#L2", "quote": "Since 1990."}
SIDE_B = {"ref": "repo/README.md#L4", "quote": "Licensed under MIT."}
DIS_YES = {"id": "C-001", "contradiction": "yes", "confidence": "high", "sides": [SIDE_A, SIDE_B],
           "refs": [{"ref": "sources/page.html#L1", "quote": "We build houses."}], "note": "Two places disagree."}


def message(content, stop, model="claude-opus-5-5", usage=None):
    return {"id": f"msg_{next(IDS)}", "type": "message", "role": "assistant", "model": model, "content": content,
            "stop_reason": stop, "usage": dict(usage or USAGE), "request_id": f"req_{next(IDS)}", "latency_ms": 1234}


def answer(rows, **kw):
    return message([dict(THINK), {"type": "text", "text": json.dumps({"rows": rows})}], "end_turn", **kw)


def raw_answer(text):
    return message([dict(THINK), {"type": "text", "text": text}], "end_turn")


def asks(*calls):
    return message([dict(THINK)] + [{"type": "tool_use", "id": f"toolu_{next(IDS)}", "name": n, "input": i}
                                    for n, i in calls], "tool_use")


READ = ("repo_read", {"path": "README.md", "from": 1, "to": 4})


class FakeTransport:
    """Plays a script of responses (or exceptions), recording each request as it was sent."""

    def __init__(self, script):
        self.script, self.bodies, self.betas, self.events = list(script), [], [], []

    def send(self, body, betas, on_event=None):
        self.bodies.append(copy.deepcopy(body))
        self.betas.append(list(betas))
        self.events.append(on_event)
        if on_event is not None:
            on_event()
        if not self.script:
            raise AssertionError("the loop sent more requests than the script holds")
        step = self.script.pop(0)
        if isinstance(step, BaseException):
            raise step
        return copy.deepcopy(step)


class FakeFetcher:
    def __init__(self, answers):
        self.answers, self.calls, self.lock = answers, [], threading.Lock()

    def get(self, url, **kw):
        with self.lock:
            self.calls.append(url)
        status, body = self.answers.get(url, (404, b"not here"))
        return {"url": url, "final_url": url, "status": status, "body": body, "content_type": "text/html",
                "headers": {}}


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Fixture(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        run = self.run = pathlib.Path(tmp.name)
        (run / "sources").mkdir()
        (run / "sources" / "page.html").write_bytes(PAGE)
        (run / "sources.sha256").write_text(f"{sha(PAGE)}  sources/page.html\n", encoding="utf-8")
        (run / "run.json").write_text(json.dumps({"run_id": "r-1", "exclusions": [], "hosts": HOSTS}), encoding="utf-8")
        (run / "repo").mkdir()
        (run / "repo" / "README.md").write_bytes(b"# Acme\n\nWe build houses.\nLicensed under MIT.\n")
        (run / "repo" / "claim.md").write_bytes(b"Acme has built houses since 1990.\n")
        (run / "http-bodies").mkdir()
        (run / "http-bodies" / sha(ABOUT)).write_bytes(ABOUT)
        (run / "http-cache.json").write_text(json.dumps(
            {"https://acme.example/about": {"status": 200, "sha256": sha(ABOUT)}}), encoding="utf-8")
        rows = [dict(c, sources=[{"url": "https://acme.example/", "locator": "sources/page.html L1"}]) for c in CLAIMS]
        (run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
        self.claims = R.claims(run)
        self.blocks = {c["id"]: f"### {c['id']}\n- no check ran" for c in CLAIMS}
        self.fetcher = FakeFetcher({"https://acme.example/new": (200, NEW)})
        self.tools = T.Tools(run, fetcher=self.fetcher)

    def pairs(self, batch):
        return [p for p in self.claims if p[0] in batch]

    def grade(self, kind, script, batch=("C-001",), **kw):
        self.transport = FakeTransport(script)
        kw.setdefault("claims", self.pairs(batch))
        return LOOP.grade_batch(kind, list(batch), transport=self.transport, tools=self.tools, corpus="CORPUS",
                                blocks=self.blocks, publisher="Acme", domain="acme.example", unit="b001", **kw)

    def follow_up(self, n=0):
        """The text of the n-th follow-up message sent (a user message whose first block is text starting FOLLOW_UP)."""
        found = []
        for body in self.transport.bodies:
            for m in body["messages"]:
                content = m["content"] if isinstance(m["content"], list) else [{"type": "text", "text": m["content"]}]
                for block in content:
                    if m["role"] == "user" and block.get("type") == "text" and block["text"].startswith(FOLLOW_UP):
                        if block["text"] not in found:
                            found.append(block["text"])
        return found[n] if len(found) > n else None

    def lines(self, n=0):
        text = self.follow_up(n)
        self.assertIsNotNone(text, "no follow-up was sent")
        return text.split("\n")[1:]


class Conversation(Fixture):
    def test_first_request_is_the_slice_2a_body_with_the_betas(self):
        result = self.grade("prove", [answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        want = R.body("prove", "CORPUS", R.batch_text(self.pairs(["C-001"]), self.blocks), "Acme", "acme.example")
        self.assertEqual(self.transport.bodies[0], want)
        self.assertEqual(self.transport.betas, [R.BETAS])

    def test_a_clean_answer_is_accepted_as_written_with_one_call(self):
        result = self.grade("prove", [answer([PROVE_OK])])
        self.assertEqual((result.status, result.code, result.rows, result.g3), ("ok", None, [PROVE_OK], {}))
        self.assertEqual(len(self.transport.bodies), 1)
        self.assertEqual(result.messages[:-1], self.transport.bodies[-1]["messages"])
        self.assertEqual(result.messages[-1], {"role": "assistant", "content": answer([PROVE_OK])["content"]})

    def test_two_claims_in_batch_order(self):
        result = self.grade("prove", [answer([PROVE_OK, PROVE_NONE])], batch=("C-001", "C-002"))
        self.assertEqual(result.rows, [PROVE_OK, PROVE_NONE])

    def test_tool_turn_is_answered_append_only(self):
        first = asks(READ)
        result = self.grade("prove", [first, answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        b0, b1 = self.transport.bodies
        self.assertEqual(b1["messages"][:len(b0["messages"])], b0["messages"])
        self.assertEqual(len(b1["messages"]), len(b0["messages"]) + 2)
        self.assertEqual(b1["messages"][-2], {"role": "assistant", "content": first["content"]})  # thinking kept
        use = first["content"][1]
        self.assertEqual(b1["messages"][-1], {"role": "user", "content": [
            {"type": "tool_result", "tool_use_id": use["id"], "content": self.tools.run(*READ)}]})
        for key in b0:
            if key != "messages":
                self.assertEqual(b1[key], b0[key], key)
        self.assertEqual(b1["messages"][1]["role"], "system")
        self.assertEqual(self.transport.betas, [R.BETAS, R.BETAS])

    def test_several_tool_uses_answered_in_order_in_one_message(self):
        grep = ("repo_grep", {"pattern": "MIT"})
        first = asks(READ, grep, READ)
        self.grade("prove", [first, answer([PROVE_OK])])
        results = self.transport.bodies[1]["messages"][-1]["content"]
        self.assertEqual([r["tool_use_id"] for r in results], [b["id"] for b in first["content"][1:]])
        self.assertEqual([r["content"] for r in results], [self.tools.run(*c) for c in (READ, grep, READ)])
        self.assertTrue(all(r["type"] == "tool_result" and not r.get("is_error") for r in results))

    def test_bad_inputs_refused_before_anything_is_sent(self):
        for kind, batch, pairs in (("judge", ["C-001"], None), ("prove", [], []),
                                   ("prove", ["C-001"], self.pairs(["C-002"])),
                                   ("prove", ["C-001", "C-002"], list(reversed(self.pairs(["C-001", "C-002"]))))):
            with self.subTest(kind=kind, batch=batch):
                transport = FakeTransport([answer([PROVE_OK])])
                with self.assertRaises(ValueError):
                    LOOP.grade_batch(kind, batch, transport=transport, tools=self.tools, corpus="CORPUS",
                                     claims=pairs if pairs is not None else self.pairs(batch), blocks=self.blocks,
                                     publisher="Acme", domain="acme.example", unit="b001")
                self.assertEqual(transport.bodies, [])

    def test_on_started_goes_to_the_first_turn_only(self):
        started = []
        self.grade("prove", [asks(READ), answer([PROVE_OK])], on_started=lambda: started.append(1))
        self.assertIsNotNone(self.transport.events[0])
        self.assertEqual(self.transport.events[1:], [None])
        self.assertEqual(started, [1])


class Limits(Fixture):
    def test_past_15_tool_calls_a_call_is_not_run(self):
        calls = []
        with mock.patch.object(self.tools, "run", side_effect=lambda n, i: calls.append(n) or "shown"):
            self.grade("prove", [asks(*[READ] * 10), asks(*[READ] * 6), answer([PROVE_OK])])
        self.assertEqual(len(calls), 15)
        second = self.transport.bodies[2]["messages"][-1]["content"]
        self.assertEqual([r.get("is_error", False) for r in second], [False] * 5 + [True])
        self.assertEqual(second[-1]["content"], NO_TOOLS_LEFT)

    def test_sixth_call_asking_for_tools_ends_the_batch(self):
        result = self.grade("prove", [asks(READ) for _ in range(6)])
        self.assertEqual((result.status, result.code, result.rows), ("incomplete", "TURN_LIMIT", None))
        self.assertEqual(len(self.transport.bodies), 6)
        last = self.transport.bodies[5]["messages"][-1]["content"]
        self.assertEqual(last[-1], {"type": "text", "text": LAST_TURN})
        self.assertEqual(last[0]["type"], "tool_result")
        for body in self.transport.bodies[1:5]:
            self.assertNotIn(LAST_TURN, json.dumps(body))

    def test_nothing_is_run_on_the_call_that_ends_the_batch(self):
        calls = []
        with mock.patch.object(self.tools, "run", side_effect=lambda n, i: calls.append(n) or "shown"):
            self.grade("prove", [asks(READ) for _ in range(6)])
        self.assertEqual(len(calls), 5)
        calls.clear()
        with mock.patch.object(self.tools, "run", side_effect=lambda n, i: calls.append(n) or "shown"):
            self.grade("prove", [answer([dict(PROVE_OK, note="")]), asks(READ), asks(READ)])
        self.assertEqual(len(calls), 1)

    def test_a_tool_turn_asking_for_nothing(self):
        result = self.grade("prove", [message([dict(THINK)], "tool_use")])
        self.assertEqual((result.status, result.code, len(self.transport.bodies)), ("error", "STOP_REASON", 1))
        self.assertEqual(result.calls[0]["status"], "error")

    def test_an_answer_on_the_sixth_call_counts(self):
        result = self.grade("prove", [asks(READ) for _ in range(5)] + [answer([PROVE_OK])])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_OK]))

    def test_follow_up_gets_two_calls(self):
        result = self.grade("prove", [answer([dict(PROVE_OK, note="")]), asks(READ), asks(READ)])
        self.assertEqual((result.status, result.code), ("incomplete", "TURN_LIMIT"))
        self.assertEqual(len(self.transport.bodies), 3)
        self.assertEqual(self.transport.bodies[2]["messages"][-1]["content"][-1], {"type": "text", "text": LAST_TURN})
        self.assertNotIn(LAST_TURN, json.dumps(self.transport.bodies[1]))

    def test_follow_up_after_an_answer_on_the_sixth_call(self):
        script = [asks(READ) for _ in range(5)] + [answer([PROVE_BAD_LINE]), asks(READ), answer([PROVE_OK])]
        result = self.grade("prove", script)
        self.assertEqual((result.status, result.rows, len(self.transport.bodies)), ("ok", [PROVE_OK], 8))


class FollowUp(Fixture):
    def test_vr04_problems_named_then_fixed(self):
        bad = dict(PROVE_OK, note="")
        result = self.grade("prove", [answer([bad]), answer([PROVE_OK])])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_OK]))
        self.assertEqual(self.lines(), P.errors("prove", {"rows": [bad]}, ["C-001"], self.pairs(["C-001"])))
        self.assertEqual([c["status"] for c in result.calls], ["invalid", "ok"])
        b1 = self.transport.bodies[1]["messages"]
        self.assertEqual(b1[-2]["role"], "assistant")
        self.assertEqual(b1[-1]["role"], "user")

    def test_vr04_still_failing_ends_incomplete_without_rows(self):
        bad = dict(PROVE_OK, evidence="maybe")
        result = self.grade("prove", [answer([bad]), answer([bad])])
        self.assertEqual((result.status, result.code, result.rows), ("incomplete", "PASS_INCOMPLETE", None))
        self.assertEqual([c["status"] for c in result.calls], ["invalid", "invalid"])

    def test_a_dropped_and_an_added_id(self):
        extra = dict(PROVE_NONE, id="C-003")
        result = self.grade("prove", [answer([PROVE_OK, extra]), answer([PROVE_OK, PROVE_NONE])],
                            batch=("C-001", "C-002"))
        self.assertEqual(result.status, "ok")
        self.assertEqual(self.lines(), P.errors("prove", {"rows": [PROVE_OK, extra]}, ["C-001", "C-002"],
                                                self.pairs(["C-001", "C-002"])))

    def test_not_json(self):
        result = self.grade("prove", [raw_answer("MARKER-1 not json"), answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        self.assertEqual(self.lines(), ["the answer isn't valid JSON"])

    def test_no_text_block(self):
        result = self.grade("prove", [message([dict(THINK)], "end_turn"), answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        self.assertEqual(self.lines(), ["the answer isn't valid JSON"])

    def test_the_model_text_never_comes_back(self):
        bad = {"id": "C-001", "evidence": "MARKER-2", "refs": [{"ref": "sources/MARKER-3#L1", "quote": "MARKER-4"}],
               "note": "MARKER-5", "MARKER-6": "MARKER-7"}
        self.grade("prove", [answer([bad, dict(PROVE_NONE, id="C-MARKER-8")]), answer([PROVE_OK])])
        sent = json.dumps([m for m in self.transport.bodies[1]["messages"] if m["role"] == "user"][1:])
        self.assertNotIn("MARKER", sent)
        self.assertNotIn("MARKER", self.follow_up())


class G3Checks(Fixture):
    def test_quote_not_at_lines_named_by_place_then_fixed(self):
        result = self.grade("prove", [answer([PROVE_BAD_LINE]), answer([PROVE_OK])])
        self.assertEqual((result.status, result.rows, result.g3), ("ok", [PROVE_OK], {}))
        self.assertEqual(self.lines(), ["C-001: refs[0]: G3: quote-not-at-lines"])
        self.assertEqual([c["status"] for c in result.calls], ["invalid", "ok"])

    def test_g3_still_failing_keeps_the_rows(self):
        result = self.grade("prove", [answer([PROVE_BAD_LINE]), answer([PROVE_BAD_LINE])])
        self.assertEqual((result.status, result.code, result.rows), ("ok", None, [PROVE_BAD_LINE]))
        self.assertEqual(result.g3, {"C-001": ["C-001: refs[0]: G3: quote-not-at-lines"]})
        self.assertEqual([c["status"] for c in result.calls], ["invalid", "ok"])

    def test_vr04_then_g3(self):
        result = self.grade("prove", [answer([dict(PROVE_OK, note="")]), answer([PROVE_BAD_LINE])])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_BAD_LINE]))
        self.assertEqual(result.g3, {"C-001": ["C-001: refs[0]: G3: quote-not-at-lines"]})

    def test_restated_names_the_field(self):
        row = dict(PROVE_OK, refs=[{"ref": "repo/claim.md#L1", "quote": "Acme has built houses since 1990."}])
        self.assertEqual(G._evidence_failure(G.Snapshot(self.run), CLAIMS[0]["claim"], row), "restated")
        self.grade("prove", [answer([row]), answer([PROVE_OK])])
        self.assertEqual(self.lines(), ["C-001: refs: G3: restated"])

    def test_a_ref_holding_colon_space_is_named_by_place_not_text(self):
        row = dict(PROVE_OK, refs=[{"ref": "sources/page.html: x#L1", "quote": "We build houses."}])
        self.assertEqual(P.errors("prove", {"rows": [row]}, ["C-001"], self.pairs(["C-001"])), [])
        self.grade("prove", [answer([row]), answer([PROVE_OK])])
        self.assertEqual(self.lines(), ["C-001: refs[0]: G3: no-such-file"])

    def test_other_rows_get_check_ref_on_every_ref(self):
        row = dict(DIS_NO, refs=[{"ref": "sources/page.html#L1", "quote": "Since 1990."},
                                 {"ref": "sources/page.html#L2", "quote": "Since 1990."},
                                 {"ref": "repo/README.md#L9", "quote": "Licensed under MIT."}])
        self.grade("disprove", [answer([row]), answer([DIS_NO])])
        self.assertEqual(self.lines(), ["C-001: refs[0]: G3: quote-not-at-lines", "C-001: refs[2]: G3: no-such-line"])

    def test_a_clean_contradiction(self):
        result = self.grade("disprove", [answer([DIS_YES])])
        self.assertEqual((result.status, result.rows, len(self.transport.bodies)), ("ok", [DIS_YES], 1))

    def test_one_sided(self):
        row = dict(DIS_YES, sides=[dict(SIDE_A), dict(SIDE_A)])
        self.grade("disprove", [answer([row]), answer([DIS_YES])])
        self.assertEqual(self.lines(), ["C-001: sides: G3: one-sided"])

    def test_quote_not_unique_names_the_side(self):
        row = dict(DIS_YES, sides=[SIDE_B, {"ref": "https://acme.example/about#200", "quote": "Since 1990."}])
        self.grade("disprove", [answer([row]), answer([DIS_YES])])
        self.assertEqual(self.lines(), ["C-001: sides[1]: G3: quote-not-unique"])

    def test_a_side_and_a_ref_with_one_ref_text(self):
        """G3 checks the sides, then the refs: the failing ref is named, not the side that shares its text."""
        row = dict(DIS_YES, refs=[{"ref": "sources/page.html#L2", "quote": "We build houses."}])
        self.grade("disprove", [answer([row]), answer([DIS_YES])])
        self.assertEqual(self.lines(), ["C-001: refs[0]: G3: quote-not-at-lines"])

    def test_a_fetch_during_the_follow_up_counts(self):
        """A new snapshot per answer: the URL was not fetched at the first answer, and is after the follow-up."""
        row = {"id": "C-003", "evidence": "artefact", "uncovered": [],
               "refs": [{"ref": "https://acme.example/new#200", "quote": "Founded in 1990 by the Acme family."}],
               "note": "The about page says so."}
        result = self.grade("prove", [answer([row]), asks(("http_get", {"url": "https://acme.example/new"})),
                                      answer([row])], batch=("C-003",))
        self.assertEqual(self.lines(), ["C-003: refs[0]: G3: url-not-fetched"])
        self.assertEqual((result.status, result.g3, self.fetcher.calls), ("ok", {}, ["https://acme.example/new"]))

    def test_unknown_code_and_raising_check(self):
        # The loop imports gates as G, as grade_tools does.
        with mock.patch.object(LOOP.G, "_evidence_failure", return_value="sources/page.html#L1: brand-new"):
            self.grade("prove", [answer([PROVE_OK]), answer([PROVE_OK])])
        self.assertEqual(self.lines(), ["C-001: refs: G3: failed"])
        with mock.patch.object(LOOP.G, "_evidence_failure", side_effect=OSError("/secret/run/path")), \
                self.assertLogs("argus_claims.grade_loop", "WARNING") as logs:
            result = self.grade("prove", [answer([PROVE_OK]), answer([PROVE_OK])])
        self.assertEqual(self.lines(), ["C-001: G3: failed"])
        self.assertEqual(result.g3, {"C-001": ["C-001: G3: failed"]})
        self.assertNotIn("/secret/run/path", "\n".join(logs.output))


class Endings(Fixture):
    def test_refusal(self):
        result = self.grade("prove", [message([{"type": "text", "text": "MARKER"}], "refusal")])
        self.assertEqual((result.status, result.rows, len(self.transport.bodies)), ("refused", None, 1))
        self.assertEqual(result.calls[0]["status"], "refused")

    def test_max_tokens_asks_for_a_split(self):
        result = self.grade("prove", [message([dict(THINK)], "max_tokens")])
        self.assertEqual((result.status, result.rows), ("split", None))
        self.assertEqual(result.calls[0]["status"], "error")

    def test_other_stop_reason(self):
        result = self.grade("prove", [message([dict(THINK)], "pause_turn")])
        self.assertEqual((result.status, result.code), ("error", "STOP_REASON"))
        self.assertEqual(result.calls[0]["status"], "error")

    def test_transport_error_is_recorded(self):
        result = self.grade("prove", [asks(READ), LOOP.TransportError("overloaded")])
        self.assertEqual((result.status, result.code), ("error", "overloaded"))
        self.assertEqual([c["status"] for c in result.calls], ["ok", "error"])
        last = result.calls[-1]
        self.assertEqual((last["turn"], last["cost_usd"], last["stop_reason"]), (2, 0, None))
        self.assertTrue(all(last[k] is None for k in ("input_tokens", "cache_read_tokens", "cache_write_tokens",
                                                      "output_tokens")))

    def test_key_errors_propagate(self):
        for exc in (LOOP.KeyMissing(), LOOP.KeyRejected()):
            with self.subTest(exc=type(exc).__name__), self.assertRaises(type(exc)):
                self.grade("prove", [exc])


class Records(Fixture):
    def test_one_record_per_call_with_the_columns(self):
        result = self.grade("prove", [asks(READ), answer([PROVE_OK], model="claude-sonnet-5-5")], attempt=2)
        self.assertEqual(len(result.calls), 2)
        for turn, rec in enumerate(result.calls, 1):
            self.assertEqual(set(rec), RECORD_KEYS)
            self.assertEqual((rec["pass"], rec["unit"], rec["attempt"], rec["turn"], rec["model_requested"]),
                             ("prove", "b001", 2, turn, "claude-opus-5-5"))
            self.assertEqual((rec["input_tokens"], rec["cache_read_tokens"], rec["cache_write_tokens"],
                              rec["output_tokens"], rec["latency_ms"]), (1000, 200000, 5000, 3000, 1234))
            self.assertTrue(rec["request_id"].startswith("req_"))
        self.assertEqual([r["stop_reason"] for r in result.calls], ["tool_use", "end_turn"])
        self.assertEqual([r["model_served"] for r in result.calls], ["claude-opus-5-5", "claude-sonnet-5-5"])

    def test_price_table_and_cost(self):
        self.assertEqual(LOOP.PRICES["claude-opus-5-5"],
                         {"input": 4.0, "cache_write": 5.0, "cache_read": 0.2, "output": 20.0})
        result = self.grade("prove", [answer([PROVE_OK])])
        self.assertAlmostEqual(result.calls[0]["cost_usd"], (1000 * 4 + 5000 * 5 + 200000 * 0.2 + 3000 * 20) / 1e6,
                               places=12)

    def test_unknown_model_priced_at_the_highest_rates(self):
        cheap = {"input": 1.0, "cache_write": 9.0, "cache_read": 0.1, "output": 5.0}
        with mock.patch.dict(LOOP.PRICES, {"cheap-model": cheap}):
            result = self.grade("prove", [answer([PROVE_OK], model="somebody-else")])
        top = {k: max(p[k] for p in list(LOOP.PRICES.values()) + [cheap]) for k in cheap}
        want = (1000 * top["input"] + 5000 * top["cache_write"] + 200000 * top["cache_read"] + 3000 * top["output"]) / 1e6
        self.assertAlmostEqual(result.calls[0]["cost_usd"], want, places=12)

    def test_prompt_sha_is_the_prompt_version(self):
        a = self.grade("prove", [answer([PROVE_OK])]).calls[0]["prompt_sha256"]
        b = LOOP.grade_batch("prove", ["C-002"], transport=FakeTransport([answer([PROVE_NONE])]), tools=self.tools,
                             corpus="OTHER", claims=self.pairs(["C-002"]), blocks=self.blocks, publisher="Other Co",
                             domain="other.example", unit="b009").calls[0]["prompt_sha256"]
        c = self.grade("disprove", [answer([DIS_NO])]).calls[0]["prompt_sha256"]
        self.assertRegex(a, r"^[0-9a-f]{64}$")
        self.assertEqual(a, b)
        self.assertNotEqual(a, c)


def fb(src="claude-opus-5-5", dst="claude-opus-5"):
    return {"type": "fallback", "from": {"model": src}, "to": {"model": dst}}


def it(kind, model, usage):
    return dict(usage, type=kind, model=model)


OPUS5 = {"input": 5.0, "cache_write": 6.25, "cache_read": 0.5, "output": 25.0}


def priced(p, u):
    return (u["input_tokens"] * p["input"] + u["cache_creation_input_tokens"] * p["cache_write"]
            + u["cache_read_input_tokens"] * p["cache_read"] + u["output_tokens"] * p["output"]) / 1e6


class ReviewEleven(Fixture):
    """Review 11's findings, each red on the code it reviewed."""

    # 03: a mid-output refusal fallback. Before the final fallback block only text (and fallback blocks) is echoed.
    def test_fallback_in_a_tool_turn_drops_the_declined_blocks(self):
        declined = {"type": "tool_use", "id": "toolu_declined", "name": "repo_read",
                    "input": {"path": "README.md", "from": 1, "to": 2}}
        new = {"type": "tool_use", "id": "toolu_new", "name": "repo_read", "input": {"path": "README.md", "from": 3,
                                                                                      "to": 4}}
        content = [dict(THINK), declined, {"type": "text", "text": "Checking"}, fb(), dict(THINK, thinking="anew"), new]
        calls = []
        real = self.tools.run
        with mock.patch.object(self.tools, "run", side_effect=lambda n, i: calls.append(i) or real(n, i)):
            result = self.grade("prove", [message(content, "tool_use", model="claude-opus-5-5"), answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        sent = self.transport.bodies[1]["messages"]
        self.assertEqual(sent[-2], {"role": "assistant", "content": [{"type": "text", "text": "Checking"}, fb(),
                                                                      dict(THINK, thinking="anew"), new]})
        self.assertEqual([r["tool_use_id"] for r in sent[-1]["content"]], ["toolu_new"])
        self.assertEqual(calls, [new["input"]])

    def test_fallback_in_an_answer_continues_the_partial_text(self):
        text = json.dumps({"rows": [PROVE_OK]})
        cut = text.index("We build")  # mid-string: the fallback model continues the declined partial
        declined = {"type": "tool_use", "id": "toolu_declined", "name": "repo_read",
                    "input": {"path": "README.md", "from": 1, "to": 2}}
        content = [dict(THINK), declined, {"type": "text", "text": text[:cut]}, fb(),
                   {"type": "text", "text": text[cut:]}]
        result = self.grade("prove", [message(content, "end_turn", model="claude-opus-5-5")])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_OK]))
        bad = json.dumps({"rows": [PROVE_BAD_LINE]})
        cut = bad.index("We build")
        content = [dict(THINK), declined, {"type": "text", "text": bad[:cut]}, fb(), {"type": "text", "text": bad[cut:]}]
        result = self.grade("prove", [message(content, "end_turn"), answer([PROVE_OK])])
        self.assertEqual(result.status, "ok")
        echoed = self.transport.bodies[1]["messages"][-2]["content"]
        self.assertEqual([b["type"] for b in echoed], ["text", "fallback", "text"])

    def test_text_blocks_join_with_nothing_between(self):
        text = json.dumps({"rows": [PROVE_OK]})
        cut = text.index("build")
        content = [{"type": "text", "text": text[:cut]}, {"type": "text", "text": text[cut:]}]
        result = self.grade("prove", [message(content, "end_turn")])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_OK]))

    # 02: the served model.
    def test_model_served_from_iterations_then_fallback_block(self):
        u = dict(USAGE)
        cases = [
            (dict(u, iterations=[it("message", "claude-opus-5-5", u), it("fallback_message", "claude-opus-4-8", u)]),
             [fb(dst="claude-opus-5")], "claude-opus-4-8"),
            (u, [fb(dst="claude-opus-5")], "claude-opus-5"),
            (u, [fb(dst="claude-opus-5"), fb("claude-opus-5", "claude-opus-4-8")], "claude-opus-4-8"),
            (u, [], "claude-opus-5-5"),
        ]
        for usage, blocks, want in cases:
            with self.subTest(want=want, blocks=len(blocks)):
                resp = message(blocks + [{"type": "text", "text": json.dumps({"rows": [PROVE_OK]})}], "end_turn",
                               model="claude-opus-5-5", usage=usage)
                result = self.grade("prove", [resp])
                self.assertEqual(result.calls[0]["model_served"], want)

    # 01: cost from every attempt, at its own model's prices.
    def test_prices_of_the_fallback_targets(self):
        for model in ("claude-opus-5", "claude-opus-4-8"):
            self.assertEqual(LOOP.PRICES[model], OPUS5)

    def test_cost_sums_every_attempt_at_its_own_prices(self):
        declined = {"input_tokens": 1000, "cache_read_input_tokens": 230000, "cache_creation_input_tokens": 0,
                    "output_tokens": 9000}
        served = {"input_tokens": 1000, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 230000,
                  "output_tokens": 6000}
        usage = dict(served, iterations=[it("message", "claude-opus-5-5", declined),
                                         it("fallback_message", "claude-opus-5", served)])
        resp = message([fb(), {"type": "text", "text": json.dumps({"rows": [PROVE_OK]})}], "end_turn", usage=usage)
        rec = self.grade("prove", [resp]).calls[0]
        want = priced(LOOP.PRICES["claude-opus-5-5"], declined) + priced(OPUS5, served)
        self.assertAlmostEqual(rec["cost_usd"], want, places=12)
        self.assertEqual((rec["input_tokens"], rec["cache_read_tokens"], rec["cache_write_tokens"],
                          rec["output_tokens"]), (1000, 0, 230000, 6000))  # the serving attempt's own

    def test_a_sticky_turn_is_priced_at_the_fallback_model(self):
        u = dict(USAGE)
        rec = self.grade("prove", [answer([PROVE_OK], model="claude-opus-5", usage=dict(
            u, iterations=[it("fallback_message", "claude-opus-5", u)]))]).calls[0]
        self.assertAlmostEqual(rec["cost_usd"], priced(OPUS5, u), places=12)
        rec = self.grade("prove", [answer([PROVE_OK], model="claude-opus-5")]).calls[0]  # no iterations
        self.assertAlmostEqual(rec["cost_usd"], priced(OPUS5, u), places=12)

    def test_an_attempt_naming_no_model_is_priced_as_the_model_that_ran_it(self):  # F-S2-1, S-2 11 Nov
        u = dict(USAGE)
        opus55 = LOOP.PRICES["claude-opus-5-5"]
        # what the live API sent in S-2: one message iteration, no model
        rec = self.grade("prove", [answer([PROVE_OK], usage=dict(u, iterations=[dict(u, type="message")]))]).calls[0]
        self.assertAlmostEqual(rec["cost_usd"], priced(opus55, u), places=12)
        # a fallback where neither attempt names its model: the declined one at the requested model's rates, the
        # fallback's at the served model's (the last fallback block's `to`)
        declined = dict(u, output_tokens=9000)
        usage = dict(u, iterations=[dict(declined, type="message"), dict(u, type="fallback_message")])
        resp = message([fb(dst="claude-opus-5"), {"type": "text", "text": json.dumps({"rows": [PROVE_OK]})}],
                       "end_turn", usage=usage)
        rec = self.grade("prove", [resp]).calls[0]
        self.assertEqual(rec["model_served"], "claude-opus-5")
        self.assertAlmostEqual(rec["cost_usd"], priced(opus55, declined) + priced(OPUS5, u), places=12)
        # a model the iteration names still wins, and one not in the table pays the highest
        top = {k: max(p[k] for p in LOOP.PRICES.values()) for k in OPUS5}
        for named, want in (("claude-opus-4-8", priced(OPUS5, u)), ("claude-new-9", priced(top, u))):
            with self.subTest(named=named):
                rec = self.grade("prove", [answer([PROVE_OK], usage=dict(
                    u, iterations=[dict(u, type="message", model=named)]))]).calls[0]
                self.assertAlmostEqual(rec["cost_usd"], want, places=12)

    # 04: a VR-04-clean answer is never thrown away.
    def test_follow_up_regressing_keeps_the_earlier_answer(self):
        line = "C-001: refs[0]: G3: quote-not-at-lines"
        endings = {
            "vr04": [answer([dict(PROVE_OK, note="")])],
            "turn limit": [asks(READ), asks(READ)],
            "refusal": [message([], "refusal")],
            "max_tokens": [message([dict(THINK)], "max_tokens")],
            "stop reason": [message([dict(THINK)], "pause_turn")],
            "empty": [message([], "end_turn")],
            "transport": [LOOP.TransportError("overloaded")],
        }
        for name, rest in endings.items():
            with self.subTest(name):
                result = self.grade("prove", [answer([PROVE_BAD_LINE])] + rest)
                self.assertEqual((result.status, result.code, result.rows, result.g3),
                                 ("ok", None, [PROVE_BAD_LINE], {"C-001": [line]}))

    def test_without_a_clean_answer_the_endings_stand(self):
        result = self.grade("prove", [answer([dict(PROVE_OK, note="")]), message([], "refusal")])
        self.assertEqual((result.status, result.rows), ("refused", None))
        result = self.grade("prove", [answer([dict(PROVE_OK, note="")]), LOOP.TransportError("overloaded")])
        self.assertEqual((result.status, result.code), ("error", "overloaded"))

    def test_an_empty_answer(self):
        result = self.grade("prove", [message([], "end_turn")])
        self.assertEqual((result.status, result.code, len(self.transport.bodies)), ("error", "EMPTY_ANSWER", 1))
        self.assertEqual(result.calls[0]["status"], "error")

    # 06: whatever escapes carries the records.
    def test_a_key_error_carries_the_billed_turns(self):
        for exc in (LOOP.KeyMissing(), LOOP.KeyRejected()):
            with self.subTest(type(exc).__name__):
                with self.assertRaises(type(exc)) as caught:
                    self.grade("prove", [asks(READ), exc])
                calls = caught.exception.calls
                self.assertEqual([(c["turn"], c["status"]) for c in calls], [(1, "ok"), (2, "error")])
                self.assertEqual(set(calls[1]), RECORD_KEYS)
                self.assertIsNone(calls[1]["model_served"])
                self.assertGreater(calls[0]["cost_usd"], 0)

    def test_an_exception_from_on_started_carries_the_records(self):
        def boom():
            raise RuntimeError("from 3b")
        with self.assertRaises(RuntimeError) as caught:
            self.grade("prove", [answer([PROVE_OK])], on_started=boom)
        self.assertEqual([(c["turn"], c["status"]) for c in caught.exception.calls], [(1, "error")])

    # 08: what the suite didn't pin.
    def test_prompt_sha_covers_every_part(self):
        base = self.grade("prove", [answer([PROVE_OK])]).calls[0]["prompt_sha256"]
        with tempfile.TemporaryDirectory() as tmp:
            prompts = pathlib.Path(tmp)
            for f in LOOP.R.PROMPTS.iterdir():
                (prompts / f.name).write_bytes(f.read_bytes())
            (prompts / "prove.md").write_text((prompts / "prove.md").read_text(encoding="utf-8") + "\nMore.\n",
                                              encoding="utf-8")
            changes = {
                "preamble": mock.patch.object(LOOP.R, "preamble", return_value="Another preamble."),
                "rules": mock.patch.object(LOOP.R, "PROMPTS", prompts),
                "tools": mock.patch.object(LOOP.R, "tools", return_value=[]),
                "schema": mock.patch.object(LOOP.R, "answer_schema", return_value={"type": "object"}),
                "framing": mock.patch.object(LOOP.R, "CHECK_HEADING", "## Checks"),
            }
            for name, patch in changes.items():
                with self.subTest(name), patch:
                    self.assertNotEqual(LOOP.prompt_sha256("prove", R.EFFORT), base)
        self.assertEqual(LOOP.prompt_sha256("prove", R.EFFORT), base)
        other = self.grade("prove", [answer([PROVE_OK])], effort="medium").calls[0]["prompt_sha256"]
        self.assertNotEqual(other, base)

    def test_non_artefact_prove_rows_get_check_ref(self):
        row = dict(PROVE_BAD_LINE, evidence="restated")
        self.grade("prove", [answer([row]), answer([PROVE_OK])])
        self.assertEqual(self.lines(), ["C-001: refs[0]: G3: quote-not-at-lines"])

    def test_turn_limit_call_is_a_tool_turn_and_endings_carry_no_code(self):
        result = self.grade("prove", [asks(READ) for _ in range(6)])
        self.assertEqual([c["status"] for c in result.calls], ["ok"] * 6)
        self.assertIsNone(self.grade("prove", [message([dict(THINK)], "max_tokens")]).code)
        self.assertIsNone(self.grade("prove", [message([], "refusal")]).code)

    def test_what_the_loop_accepts_is_what_g3_concludes(self):
        """The rows the loop keeps, written as a run, give gates.g3_references failures on exactly the rows with g3."""
        ids = ("C-001", "C-002", "C-003")
        prove_rows = [PROVE_BAD_LINE, dict(PROVE_OK, id="C-002"), dict(PROVE_NONE, id="C-003")]
        dis_rows = [dict(DIS_NO), dict(DIS_YES, id="C-002", contradiction="no", confidence=None, sides=None),
                    dict(DIS_YES, id="C-003", sides=[dict(SIDE_A), dict(SIDE_A)])]
        dis_rows[1] = {k: v for k, v in dis_rows[1].items() if v is not None}
        p = self.grade("prove", [answer(prove_rows), answer(prove_rows)], batch=ids)
        d = self.grade("disprove", [answer(dis_rows), answer(dis_rows)], batch=ids)
        self.assertEqual((p.status, d.status), ("ok", "ok"))
        for name, rows in (("prove.jsonl", p.rows), ("disprove.jsonl", d.rows)):
            (self.run / name).write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
        verdict = {"C-001": "EVIDENCED", "C-002": "EVIDENCED", "C-003": "CONTRADICTED"}
        rows = [{"id": i, "verdict": verdict[i], "withdrawn": False, "ruled": False} for i in ids]
        failing = set()
        for gate in G.g3_references(self.run, rows):
            failing |= set(gate["failing_ids"])
        self.assertEqual(failing, {"C-001", "C-003"})
        self.assertEqual(set(p.g3) | set(d.g3), failing)


class ReviewElevenRoundTwo(Fixture):
    """Round 2's findings on the fixes."""

    NEW_ROW = {"id": "C-003", "evidence": "artefact", "uncovered": [],
               "refs": [{"ref": "https://acme.example/new#200", "quote": "Founded in 1990 by the Acme family."}],
               "note": "The about page says so."}

    def test_a_kept_answers_g3_is_worked_out_again(self):  # R2-01
        result = self.grade("prove", [answer([self.NEW_ROW]), asks(("http_get", {"url": "https://acme.example/new"})),
                                      answer([dict(self.NEW_ROW, note="")])], batch=("C-003",))
        self.assertEqual(self.lines(), ["C-003: refs[0]: G3: url-not-fetched"])
        self.assertEqual((result.status, result.rows, result.g3), ("ok", [self.NEW_ROW], {}))

    def test_the_call_whose_answer_is_kept_is_recorded_ok(self):  # R2-02
        endings = {"vr04": (answer([dict(PROVE_OK, note="")]), "invalid"), "refusal": (message([], "refusal"), "refused"),
                   "max_tokens": (message([dict(THINK)], "max_tokens"), "error")}
        for name, (last, status) in endings.items():
            with self.subTest(name):
                result = self.grade("prove", [answer([PROVE_BAD_LINE]), last])
                self.assertEqual((result.status, result.rows), ("ok", [PROVE_BAD_LINE]))
                self.assertEqual([c["status"] for c in result.calls], ["ok", status])

    def test_two_fallback_blocks_cut_at_the_final_one(self):  # R2-03, M1
        d1 = {"type": "tool_use", "id": "toolu_d1", "name": "repo_read", "input": {"path": "README.md", "from": 1, "to": 1}}
        d2 = {"type": "tool_use", "id": "toolu_d2", "name": "repo_read", "input": {"path": "README.md", "from": 2, "to": 2}}
        new = {"type": "tool_use", "id": "toolu_new", "name": "repo_read",
               "input": {"path": "README.md", "from": 3, "to": 4}}
        hop1, hop2 = fb(), fb("claude-opus-5", "claude-opus-4-8")
        content = [dict(THINK), d1, {"type": "text", "text": "a"}, hop1, dict(THINK, thinking="two"), d2,
                   {"type": "text", "text": "b"}, hop2, dict(THINK, thinking="three"), new]
        calls = []
        real = self.tools.run
        with mock.patch.object(self.tools, "run", side_effect=lambda n, i: calls.append(i) or real(n, i)):
            self.grade("prove", [message(content, "tool_use"), answer([PROVE_OK])])
        echoed = self.transport.bodies[1]["messages"][-2]["content"]
        self.assertEqual(echoed, [{"type": "text", "text": "a"}, hop1, {"type": "text", "text": "b"}, hop2,
                                  dict(THINK, thinking="three"), new])
        self.assertEqual(calls, [new["input"]])

    def test_a_later_g3_failing_answer_replaces_the_kept_one(self):  # R2-03, M2
        later = dict(PROVE_OK, refs=[{"ref": "repo/README.md#L4", "quote": "We build houses."}])
        result = self.grade("prove", [answer([PROVE_BAD_LINE]), answer([later])])
        self.assertEqual((result.status, result.rows), ("ok", [later]))
        self.assertEqual(result.g3, {"C-001": ["C-001: refs[0]: G3: quote-not-at-lines"]})
        self.assertEqual([c["status"] for c in result.calls], ["invalid", "ok"])

    def test_an_answer_of_fallback_blocks_alone_is_empty(self):
        result = self.grade("prove", [message([dict(THINK), fb()], "end_turn")])
        self.assertEqual((result.status, result.code, len(self.transport.bodies)), ("error", "EMPTY_ANSWER", 1))

    def test_an_empty_text_block_is_never_sent_back(self):  # R3-01: the API refuses a text block with empty text
        empty = {"type": "text", "text": ""}
        new = {"type": "tool_use", "id": "toolu_new", "name": "repo_read",
               "input": {"path": "README.md", "from": 3, "to": 4}}
        bad = json.dumps({"rows": [PROVE_BAD_LINE]})
        scripts = {
            "tool turn": [message([dict(THINK), dict(empty), fb(), dict(THINK, thinking="two"), new], "tool_use"),
                          answer([PROVE_OK])],
            "answer": [message([dict(empty), fb(), {"type": "text", "text": bad}], "end_turn"), answer([PROVE_OK])],
            "after thinking": [message([dict(THINK), dict(empty), {"type": "text", "text": bad}], "end_turn"),
                               answer([PROVE_OK])],
        }
        for name, script in scripts.items():
            with self.subTest(name):
                result = self.grade("prove", script)
                self.assertEqual(result.status, "ok")
                for body in self.transport.bodies:
                    self.assertNotIn(empty, [b for m in body["messages"] if isinstance(m["content"], list)
                                             for b in m["content"]])
        result = self.grade("prove", [message([dict(empty)], "end_turn")])
        self.assertEqual((result.status, result.code, len(self.transport.bodies)), ("error", "EMPTY_ANSWER", 1))


CHECK_REF_CODES = ("not-structured", "bad-form", "unreadable", "no-such-file", "no-such-line", "no-quote",
                   "quote-not-at-lines", "no-such-key", "quote-not-in-value", "url-not-fetched", "status-differs",
                   "body-not-stored", "body-hash-differs", "quote-not-in-body")


class RoundTwentyOne(Fixture):
    """Mutation round 21's gaps (results-21.json), and one defect it showed: no-quote after a side's ref."""

    def test_follow_up_first_line_is_exact(self):
        self.grade("prove", [answer([PROVE_BAD_LINE]), answer([PROVE_OK])])
        self.assertEqual(self.follow_up().split("\n")[0], FOLLOW_UP)

    def test_every_check_ref_code_comes_through(self):
        for code in CHECK_REF_CODES:
            with self.subTest(code), mock.patch.object(LOOP.G, "_evidence_failure",
                                                       return_value=f"sources/page.html#L1: {code}"):
                self.grade("prove", [answer([PROVE_OK]), answer([PROVE_OK])])
                self.assertEqual(self.lines(), [f"C-001: refs: G3: {code}"])
            with self.subTest(code, path="other row"), mock.patch.object(LOOP.G.Snapshot, "check_ref",
                                                                          return_value=code):
                self.grade("disprove", [answer([DIS_NO]), answer([DIS_NO])])
                self.assertEqual(self.lines(), [f"C-001: refs[0]: G3: {code}"])

    def test_every_row_code_comes_through(self):
        url_side = {"ref": "https://acme.example/about#200", "quote": "Since 1990."}
        row = dict(DIS_YES, sides=[SIDE_B, url_side])
        cases = {"one-sided": "sides: G3: one-sided", "no-confidence": "confidence: G3: no-confidence",
                 "https://acme.example/about#200: quote-not-unique": "sides[1]: G3: quote-not-unique",
                 "https://acme.example/about#200: no-quote": "sides[1]: G3: no-quote"}
        for why, want in cases.items():
            with self.subTest(why), mock.patch.object(LOOP.G, "_contradiction_failure", return_value=why):
                self.grade("disprove", [answer([row]), answer([row])])
                self.assertEqual(self.lines(), [f"C-001: {want}"])
        with mock.patch.object(LOOP.G, "_evidence_failure", return_value="restated"):
            self.grade("prove", [answer([PROVE_OK]), answer([PROVE_OK])])
            self.assertEqual(self.lines(), ["C-001: refs: G3: restated"])

    def test_a_code_matching_no_item_names_the_field_alone(self):
        """Only no-quote and quote-not-unique look a side up by its ref alone; other codes need the item's own check."""
        for why in (f"{SIDE_B['ref']}: brand-new", f"{SIDE_B['ref']}: quote-not-at-lines"):
            with self.subTest(why), mock.patch.object(LOOP.G, "_contradiction_failure", return_value=why):
                self.grade("disprove", [answer([DIS_YES]), answer([DIS_YES])])
                code = why.rpartition(": ")[2]
                self.assertEqual(self.lines(), [f"C-001: sides: G3: {'failed' if code == 'brand-new' else code}"])

    def test_a_side_failing_its_reference_check_is_named(self):
        row = dict(DIS_YES, sides=[{"ref": "sources/page.html#L1", "quote": "Since 1990."}, SIDE_B])
        self.grade("disprove", [answer([row]), answer([DIS_YES])])
        self.assertEqual(self.lines(), ["C-001: sides[0]: G3: quote-not-at-lines"])

    def test_tuples_and_json_lists_are_accepted(self):
        pairs = self.pairs(["C-001", "C-002"])
        for batch, claims in ((("C-001", "C-002"), tuple(pairs)), (["C-001", "C-002"], [list(p) for p in pairs])):
            with self.subTest(type(batch).__name__):
                result = LOOP.grade_batch("prove", batch, transport=FakeTransport([answer([PROVE_OK, PROVE_NONE])]),
                                          tools=self.tools, corpus="CORPUS", claims=claims, blocks=self.blocks,
                                          publisher="Acme", domain="acme.example", unit="b001")
                self.assertEqual(result.status, "ok")

    def test_attempt_defaults_to_one(self):
        self.assertEqual(self.grade("prove", [answer([PROVE_OK])]).calls[0]["attempt"], 1)

    def test_the_grade_sentence_is_part_of_the_prompt_version(self):
        base = LOOP.prompt_sha256("prove", R.EFFORT)
        with mock.patch.object(LOOP.R.H, "GRADE_SENTENCE", "Grade differently."):
            self.assertNotEqual(LOOP.prompt_sha256("prove", R.EFFORT), base)

    def test_odd_usage_values_count_as_nothing(self):
        cases = [({"input_tokens": 1000}, 1000 * 4 / 1e6),
                 ({"input_tokens": 1000, "output_tokens": True, "cache_read_input_tokens": "x",
                   "cache_creation_input_tokens": None}, 1000 * 4 / 1e6)]
        for usage, want in cases:
            with self.subTest(usage=usage):
                rec = self.grade("prove", [answer([PROVE_OK], usage=usage)]).calls[0]
                self.assertAlmostEqual(rec["cost_usd"], want, places=12)
        rec = self.grade("prove", [answer([PROVE_OK], usage=dict(USAGE, iterations={"not": "a list"}))]).calls[0]
        self.assertAlmostEqual(rec["cost_usd"], priced(LOOP.PRICES["claude-opus-5-5"], USAGE), places=12)

    def test_a_malformed_last_fallback_block_names_the_response_model(self):
        text = {"type": "text", "text": json.dumps({"rows": [PROVE_OK]})}
        for to in ({"model": 5}, "claude-opus-5", None):
            with self.subTest(to=to):
                last = {"type": "fallback", "from": {"model": "claude-opus-5"}, "to": to}
                rec = self.grade("prove", [message([fb(dst="claude-opus-5"), last, text], "end_turn",
                                                   model="claude-opus-5-5")]).calls[0]
                self.assertEqual(rec["model_served"], "claude-opus-5-5")

    def test_deeply_nested_json_is_not_json(self):
        result = self.grade("prove", [raw_answer("[" * 200000), answer([PROVE_OK])])
        self.assertEqual((result.status, self.lines()), ("ok", ["the answer isn't valid JSON"]))

    def test_a_block_that_isnt_an_object_is_skipped(self):
        content = ["junk", {"type": "text", "text": json.dumps({"rows": [PROVE_OK]})}]
        self.assertEqual(self.grade("prove", [message(content, "end_turn")]).status, "ok")

    def test_a_tool_use_stop_whose_only_call_was_declined(self):
        """QA's breakage: the only tool_use sits before the final fallback block, so it is dropped and nothing is left."""
        declined = {"type": "tool_use", "id": "toolu_declined", "name": "repo_read",
                    "input": {"path": "README.md", "from": 1, "to": 2}}
        with mock.patch.object(self.tools, "run", return_value="shown") as run:
            result = self.grade("prove", [message([dict(THINK), declined, fb()], "tool_use")])
        self.assertEqual((result.status, result.code, len(self.transport.bodies)), ("error", "STOP_REASON", 1))
        run.assert_not_called()

    def test_a_call_past_the_limit_gets_a_whole_error_result(self):
        last = asks(*[READ] * 16)
        with mock.patch.object(self.tools, "run", return_value="shown"):
            self.grade("prove", [last, answer([PROVE_OK])])
        self.assertEqual(self.transport.bodies[1]["messages"][-1]["content"][-1],
                         {"type": "tool_result", "tool_use_id": last["content"][-1]["id"], "content": NO_TOOLS_LEFT,
                          "is_error": True})


class MutationTwentyFour(unittest.TestCase):
    def test_the_unusable_key_sentence(self):  # 3c-3: the one KeyMissing text the run passes on, so it is fixed
        self.assertEqual(LOOP.KEY_UNUSABLE, "ANTHROPIC_API_KEY isn't one printable ASCII token")


class ReviewFifteen(Fixture):
    """Review 15 #07: VR-04 names a text field UTF-8 can't encode, so the API door's answer gets the follow-up too."""

    def test_r15_07_a_note_utf8_cannot_encode_gets_the_follow_up(self):
        bad = dict(PROVE_OK, note="The page says so." + chr(0xD800))
        result = self.grade("prove", [answer([bad]), answer([PROVE_OK])])
        self.assertEqual((result.status, result.rows), ("ok", [PROVE_OK]))
        lines = self.lines()
        self.assertEqual(lines, P.errors("prove", {"rows": [bad]}, ["C-001"], self.pairs(["C-001"])))
        self.assertEqual(len(lines), 1)
        self.assertTrue(lines[0].startswith("C-001: note: "), lines)
        result = self.grade("prove", [answer([bad]), answer([bad])])
        self.assertEqual((result.status, result.code, result.rows), ("incomplete", "PASS_INCOMPLETE", None))


if __name__ == "__main__":
    unittest.main()
