# SPDX-License-Identifier: Apache-2.0
"""Slice 3c: the transport ("slice 3c", rules 3c-1 to 3c-9 and 3c-13). Every test injects urlopen:
nothing here touches the network or spends anything."""
import email.message
import http.client
import io
import json
import logging
import os
import pathlib
import socket
import ssl
import sys
import unittest
import urllib.error
import urllib.request
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
import grade_loop as LOOP  # noqa: E402
import transport as TR  # noqa: E402

KEY = "sk-ant-api03-SENTINELKEY0123456789"
SECRET = "SENTINEL-BODY-TEXT-77"


def sse(*events):
    out = []
    for e in events:
        out.append(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n")
    return "".join(out).encode()


def message_start(model="claude-opus-5-5", usage=None):
    return {"type": "message_start", "message": {
        "id": "msg_1", "type": "message", "role": "assistant", "content": [], "model": model, "stop_reason": None,
        "stop_sequence": None, "usage": usage or {"input_tokens": 25, "output_tokens": 1,
                                                  "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}}}


def text_stream(text="Hello", stop="end_turn", out_tokens=15):
    return sse(message_start(),
               {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}},
               {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": text[:2]}},
               {"type": "ping"},
               {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": text[2:]}},
               {"type": "content_block_stop", "index": 0},
               {"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None},
                "usage": {"output_tokens": out_tokens}},
               {"type": "message_stop"})


class Resp:
    """A 200 response: read(n) hands the body out in pieces of `chunk` bytes."""

    def __init__(self, body, status=200, headers=None, chunk=7, error_at=None):
        self.status, self._body, self._chunk, self._pos, self._error_at = status, body, chunk, 0, error_at
        self.headers = email.message.Message()
        for k, v in (headers or {"request-id": "req_abc"}).items():
            self.headers[k] = v
        self.closed = False

    def read(self, n=-1):
        if self._error_at is not None and self._pos >= self._error_at:
            raise self._error_at_exc
        size = self._chunk if n is None or n < 0 else min(n, self._chunk)
        piece = self._body[self._pos:self._pos + size]
        self._pos += len(piece)
        return piece

    def readline(self):  # not used by the transport, but harmless
        return self.read()

    def close(self):
        self.closed = True

    def __enter__(self):
        return self

    def __exit__(self, *a):
        self.close()


def http_error(status, etype=None, headers=None, body=None):
    hdrs = email.message.Message()
    for k, v in (headers or {}).items():
        hdrs[k] = v
    if body is None:
        body = json.dumps({"type": "error", "error": {"type": etype or "x", "message": SECRET}}).encode()
    return urllib.error.HTTPError("https://api.anthropic.com/v1/messages", status, SECRET, hdrs, io.BytesIO(body))


class Script:
    """An injected urlopen: each call takes the next scripted item (a Resp to return, or an exception to raise)."""

    def __init__(self, *items):
        self.items, self.requests, self.kwargs = list(items), [], []

    def __call__(self, request, **kw):
        self.requests.append(request)
        self.kwargs.append(kw)
        item = self.items.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item


class Base(unittest.TestCase):
    def setUp(self):
        self.env = mock.patch.dict(os.environ, {"ANTHROPIC_API_KEY": KEY}, clear=False)
        self.env.start()
        self.addCleanup(self.env.stop)
        self.sleeps = []
        self.now = [100.0]
        self.no_socket = mock.patch.object(socket, "create_connection", side_effect=AssertionError("network!"))
        self.no_socket.start()
        self.addCleanup(self.no_socket.stop)

    def transport(self, script):
        def sleep(s):
            self.sleeps.append(s)
            self.now[0] += s

        def clock():
            self.now[0] += 0.001
            return self.now[0]
        return TR.Transport(urlopen=script, sleep=sleep, clock=clock, jitter=lambda: 0.25)

    def body(self):
        return {"model": "claude-opus-5-5", "max_tokens": 100, "messages": [{"role": "user", "content": "hi"}]}

    def assertClean(self, exc):
        """3c-8: neither the key nor a response body anywhere along the exception chain."""
        seen = exc
        while seen is not None:
            for text in (str(seen), repr(seen), repr(seen.args), repr(vars(seen))):
                self.assertNotIn(KEY, text)
                self.assertNotIn(SECRET, text)
            seen = seen.__cause__ or seen.__context__
        self.assertIsNone(exc.__cause__)
        self.assertTrue(exc.__suppress_context__ or exc.__context__ is None)


class Request(Base):
    def test_headers_body_and_url(self):  # 3c-2
        script = Script(Resp(text_stream()))
        body, betas = self.body(), ["server-side-fallback-2026-07-01", "x-beta"]
        frozen = json.dumps(body)
        self.transport(script).send(body, betas)
        req = script.requests[0]
        self.assertEqual((req.full_url, req.get_method()), ("https://api.anthropic.com/v1/messages", "POST"))
        h = {k.lower(): v for k, v in req.header_items()}
        self.assertEqual(h["x-api-key"], KEY)
        self.assertEqual(h["anthropic-version"], "2026-10-21")
        self.assertEqual(h["anthropic-beta"], "server-side-fallback-2026-07-01,x-beta")
        self.assertEqual(h["content-type"], "application/json")
        self.assertTrue(h["user-agent"].startswith("argus-claims/"))
        sent = json.loads(req.data)
        self.assertEqual(sent, {**body, "stream": True})
        self.assertEqual(json.dumps(body), frozen)  # 3c-1: the caller's body is never changed
        self.assertEqual(betas, ["server-side-fallback-2026-07-01", "x-beta"])
        self.assertEqual(script.kwargs[0].get("timeout"), 600)

    def test_no_beta_header_without_betas_and_ascii_body(self):  # 3c-2
        script = Script(Resp(text_stream()))
        body = self.body()
        body["messages"][0]["content"] = "a" + chr(0xD800) + " é"
        self.transport(script).send(body, [])
        req = script.requests[0]
        self.assertNotIn("anthropic-beta", {k.lower() for k, _ in req.header_items()})
        req.data.decode("ascii")  # ensure_ascii=True: the bytes always encode

    def test_the_real_urlopen_verifies_tls(self):  # 3c-1, 3c-2: urllib's urlopen, looked up at call time
        t = TR.Transport(sleep=lambda s: None, jitter=lambda: 0)
        with mock.patch.object(TR.urllib.request, "urlopen", side_effect=urllib.error.URLError("no")) as real:
            with self.assertRaises(LOOP.TransportError):
                t.count_tokens(self.body())
        self.assertEqual(real.call_count, 3)
        ctx = real.call_args.kwargs["context"]
        self.assertEqual((ctx.verify_mode, ctx.check_hostname), (ssl.CERT_REQUIRED, True))
        self.assertEqual(real.call_args.kwargs["timeout"], 600)


class Key(Base):
    def test_missing_empty_or_blank_is_key_missing_before_any_request(self):  # 3c-3
        for value in (None, "", "   "):
            with self.subTest(value=value):
                env = {k: v for k, v in os.environ.items() if k != "ANTHROPIC_API_KEY"}
                if value is not None:
                    env["ANTHROPIC_API_KEY"] = value
                env["ANTHROPIC_AUTH_TOKEN"] = KEY  # never read
                script = Script()
                with mock.patch.dict(os.environ, env, clear=True):
                    with self.assertRaises(LOOP.KeyMissing) as cm:
                        self.transport(script).send(self.body(), [])
                    with self.assertRaises(LOOP.KeyMissing):
                        self.transport(script).count_tokens(self.body())
                self.assertEqual(script.requests, [])
                self.assertClean(cm.exception)

    def test_read_at_call_time_and_stripped(self):  # 3c-3
        script = Script(Resp(text_stream()))
        t = self.transport(script)
        with mock.patch.dict(os.environ, {"ANTHROPIC_API_KEY": "  " + KEY + "\n"}):
            t.send(self.body(), [])
        self.assertEqual(dict(script.requests[0].header_items())["X-api-key"], KEY)


class Assembly(Base):
    def send(self, stream, chunk=7, on_event=None):
        return self.transport(Script(Resp(stream, chunk=chunk))).send(self.body(), [], on_event=on_event)

    def test_text_usage_request_id_latency(self):  # 3c-4, 3c-5
        for chunk in (1, 3, 7, 4096):
            with self.subTest(chunk=chunk):
                calls = []
                msg = self.send(text_stream("Hello world"), chunk, on_event=lambda: calls.append(1))
                self.assertEqual(msg["content"], [{"type": "text", "text": "Hello world"}])
                self.assertEqual((msg["stop_reason"], msg["model"], msg["id"]), ("end_turn", "claude-opus-5-5", "msg_1"))
                self.assertEqual(msg["usage"]["output_tokens"], 15)  # message_delta's totals replace the start's
                self.assertEqual(msg["usage"]["input_tokens"], 25)
                self.assertEqual(msg["request_id"], "req_abc")
                self.assertIsInstance(msg["latency_ms"], int)
                self.assertEqual(calls, [1])

    def test_thinking_signature_and_tool_use(self):  # 3c-4: exact, so the loop can send it back
        stream = sse(
            message_start(),
            {"type": "content_block_start", "index": 0,
             "content_block": {"type": "thinking", "thinking": "", "signature": ""}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "thinking_delta", "thinking": "Let me "}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "thinking_delta", "thinking": "think."}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "signature_delta", "signature": "EqQB"}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "signature_delta", "signature": "Cg=="}},
            {"type": "content_block_stop", "index": 0},
            {"type": "content_block_start", "index": 1,
             "content_block": {"type": "tool_use", "id": "toolu_1", "name": "repo_grep", "input": {}}},
            {"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta", "partial_json": ""}},
            {"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta",
                                                                  "partial_json": "{\"pattern\":"}},
            {"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta", "partial_json": " \"x\"}"}},
            {"type": "content_block_stop", "index": 1},
            {"type": "content_block_start", "index": 2,
             "content_block": {"type": "tool_use", "id": "toolu_2", "name": "ping_tool", "input": {}}},
            {"type": "content_block_delta", "index": 2, "delta": {"type": "input_json_delta", "partial_json": ""}},
            {"type": "content_block_stop", "index": 2},
            {"type": "message_delta", "delta": {"stop_reason": "tool_use"}, "usage": {"output_tokens": 40}},
            {"type": "message_stop"})
        msg = self.send(stream, 5)
        self.assertEqual(msg["content"], [
            {"type": "thinking", "thinking": "Let me think.", "signature": "EqQBCg=="},
            {"type": "tool_use", "id": "toolu_1", "name": "repo_grep", "input": {"pattern": "x"}},
            {"type": "tool_use", "id": "toolu_2", "name": "ping_tool", "input": {}}])
        self.assertEqual(msg["stop_reason"], "tool_use")

    def test_whole_blocks_unknown_events_and_comments(self):  # 3c-4
        stream = (b": a comment\n\n" + sse(
            message_start(),
            {"type": "content_block_start", "index": 0, "content_block": {"type": "redacted_thinking", "data": "QUJD"}},
            {"type": "content_block_stop", "index": 0},
            {"type": "content_block_start", "index": 1,
             "content_block": {"type": "fallback", "from": {"model": "a"}, "to": {"model": "b"}}},
            {"type": "content_block_stop", "index": 1},
            {"type": "something_new", "x": 1},
            {"type": "message_delta", "delta": {"stop_reason": "end_turn", "stop_details": {"x": 1}},
             "usage": {"output_tokens": 3, "iterations": [{"type": "message"}]}},
            {"type": "message_stop"}))
        msg = self.send(stream.replace(b"\n", b"\r\n"), 9)
        self.assertEqual(msg["content"], [{"type": "redacted_thinking", "data": "QUJD"},
                                          {"type": "fallback", "from": {"model": "a"}, "to": {"model": "b"}}])
        self.assertEqual(msg["stop_details"], {"x": 1})
        self.assertEqual(msg["usage"]["iterations"], [{"type": "message"}])

    def test_multi_line_data(self):  # 3c-4: data lines are joined by \n
        start = json.dumps(message_start(), indent=1).replace("\n", "\ndata: ")
        stream = (f"event: message_start\ndata: {start}\n\n").encode() + sse(
            {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 1}},
            {"type": "message_stop"})
        self.assertEqual(self.send(stream)["content"], [])

    def test_bad_streams_fail_closed(self):  # 3c-4
        start = message_start()
        txt = {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}
        tool = {"type": "content_block_start", "index": 0,
                "content_block": {"type": "tool_use", "id": "t", "name": "n", "input": {}}}
        cases = {
            "unknown delta": [start, txt, {"type": "content_block_delta", "index": 0,
                                           "delta": {"type": "citations_delta", "citation": {}}}],
            "delta for no block": [start, {"type": "content_block_delta", "index": 0,
                                           "delta": {"type": "text_delta", "text": "x"}}],
            "stop for no block": [start, {"type": "content_block_stop", "index": 0}],
            "start out of order": [start, {**txt, "index": 1}],
            "block before message_start": [txt],
            "tool input not JSON": [start, tool, {"type": "content_block_delta", "index": 0,
                                                  "delta": {"type": "input_json_delta", "partial_json": "{x"}},
                                    {"type": "content_block_stop", "index": 0}],
            "tool input not an object": [start, tool, {"type": "content_block_delta", "index": 0,
                                                       "delta": {"type": "input_json_delta", "partial_json": "[1]"}},
                                         {"type": "content_block_stop", "index": 0}],
            "delta of the wrong kind": [start, txt, {"type": "content_block_delta", "index": 0,
                                                     "delta": {"type": "thinking_delta", "thinking": "x"}}],
            "a block still open at message_stop": [start, txt, {"type": "message_stop"}],
        }
        for label, events in cases.items():
            with self.subTest(label=label):
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.send(sse(*events) + sse({"type": "message_stop"}))
                self.assertEqual(cm.exception.code, "BAD_STREAM")
        with self.assertRaises(LOOP.TransportError) as cm:
            self.send(b"event: message_start\ndata: {not json\n\n")
        self.assertEqual(cm.exception.code, "BAD_STREAM")

    def test_mid_stream_error_and_broken_streams(self):  # 3c-6, 3c-7: no retry once the stream started
        for etype, code in (("overloaded_error", "OVERLOADED"), ("rate_limit_error", "RATE_LIMITED"),
                            ("api_error", "API_ERROR"), ("weird_error", "STREAM_ERROR")):
            with self.subTest(etype=etype):
                script = Script(Resp(sse(message_start(), {"type": "error",
                                                           "error": {"type": etype, "message": SECRET}})))
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(script).send(self.body(), [])
                self.assertEqual(cm.exception.code, code)
                self.assertEqual(len(script.requests), 1)
                self.assertClean(cm.exception)
        cut = text_stream()[:-30]
        for label, resp in (("end of data", Resp(cut)), ("reset", self._reset_after(cut, 40)),
                            ("timeout", self._reset_after(cut, 40, socket.timeout("t"))),
                            ("incomplete read", self._reset_after(cut, 40, http.client.IncompleteRead(b"")))):
            with self.subTest(label=label):
                script = Script(resp)
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(script).send(self.body(), [])
                self.assertEqual(cm.exception.code, "STREAM_BROKEN")
                self.assertEqual(len(script.requests), 1)

    def _reset_after(self, body, at, exc=None):
        r = Resp(body, chunk=10, error_at=at)
        r._error_at_exc = exc or ConnectionResetError("reset")
        return r

    def test_on_event_errors_propagate(self):  # 3c-5
        class Boom(Exception):
            pass

        def on_event():
            raise Boom()
        with self.assertRaises(Boom):
            self.send(text_stream(), on_event=on_event)


class Errors(Base):
    def run_error(self, *items):
        script = Script(*items)
        with self.assertRaises((LOOP.TransportError, LOOP.KeyRejected)) as cm:
            self.transport(script).send(self.body(), [])
        self.assertClean(cm.exception)
        return cm.exception, script

    def test_status_table(self):  # 3c-6
        for status, etype, code in ((400, "invalid_request_error", "INVALID_REQUEST"), (402, "billing_error", "BILLING"),
                                    (404, "not_found_error", "NOT_FOUND"),
                                    (413, "request_too_large", "REQUEST_TOO_LARGE"), (418, "teapot", "HTTP_418")):
            with self.subTest(status=status):
                exc, script = self.run_error(http_error(status, etype))
                self.assertEqual(exc.code, code)
                self.assertEqual(len(script.requests), 1)  # not retried
                self.assertEqual(str(exc), code)
        for status in (401, 403):
            with self.subTest(status=status):
                exc, script = self.run_error(http_error(status, "authentication_error"))
                self.assertIsInstance(exc, LOOP.KeyRejected)
                self.assertEqual(len(script.requests), 1)
        exc, _ = self.run_error(http_error(400, body=b"x" * 200000 + SECRET.encode()))
        self.assertEqual(exc.code, "INVALID_REQUEST")
        exc, _ = self.run_error(Resp(b"", status=202))
        self.assertEqual(exc.code, "HTTP_202")

    def test_server_errors_retry_twice_with_backoff(self):  # 3c-7
        for status, code in ((500, "API_ERROR"), (529, "OVERLOADED"), (503, "HTTP_503")):
            with self.subTest(status=status):
                self.sleeps.clear()
                exc, script = self.run_error(*(http_error(status) for _ in range(3)))
                self.assertEqual(exc.code, code)
                self.assertEqual(len(script.requests), 3)
                self.assertEqual(self.sleeps, [2.25, 8.25])
        self.sleeps.clear()
        msg = self.transport(Script(http_error(529), Resp(text_stream()))).send(self.body(), [])
        self.assertEqual(msg["content"][0]["text"], "Hello")
        self.assertEqual(self.sleeps, [2.25])
        self.assertGreaterEqual(msg["latency_ms"], 2250)  # the retry wait counts

    def test_429_honours_retry_after_capped(self):  # 3c-7
        exc, script = self.run_error(*(http_error(429, headers={"retry-after": "3"}) for _ in range(5)))
        self.assertEqual((exc.code, len(script.requests)), ("RATE_LIMITED", 5))
        self.assertEqual(self.sleeps, [3, 3, 3, 3])
        self.sleeps.clear()
        self.run_error(*(http_error(429, headers={"retry-after": h}) for h in ("600", "x", "1.5", "")),
                       http_error(429))
        self.assertEqual(self.sleeps, [60, 10, 1.5, 20])

    def test_connection_and_tls(self):  # 3c-6, 3c-7
        for exc_in in (urllib.error.URLError(ConnectionRefusedError("refused")), ConnectionResetError("reset"),
                       socket.timeout("t"), urllib.error.URLError(socket.gaierror("dns"))):
            with self.subTest(exc=type(exc_in).__name__):
                self.sleeps.clear()
                exc, script = self.run_error(exc_in, exc_in, exc_in)
                self.assertEqual(exc.code, "CONNECTION")
                self.assertEqual(len(script.requests), 3)
        for exc_in in (urllib.error.URLError(ssl.SSLCertVerificationError("bad cert")), ssl.SSLError("tls")):
            with self.subTest(exc=type(exc_in).__name__):
                exc, script = self.run_error(exc_in)
                self.assertEqual(exc.code, "TLS")
                self.assertEqual(len(script.requests), 1)

    def test_every_code_fits_3b(self):  # 3c-6
        import grade_run
        for code in TR.ALL_CODES:
            self.assertRegex(code, grade_run.CODE)

    def test_logs_one_line_per_attempt_without_secrets(self):  # 3c-8
        with self.assertLogs("argus_claims.transport", level="DEBUG") as logs:
            self.run_error(http_error(529), http_error(529), http_error(529))
        self.assertEqual(len([r for r in logs.records if r.levelno == logging.INFO]), 3)
        for line in logs.output:
            self.assertNotIn(KEY, line)
            self.assertNotIn(SECRET, line)


class CountTokens(Base):
    def test_count(self):  # 3c-9
        script = Script(Resp(json.dumps({"input_tokens": 1234}).encode(), chunk=4))
        self.assertEqual(self.transport(script).count_tokens(self.body()), 1234)
        req = script.requests[0]
        self.assertEqual(req.full_url, "https://api.anthropic.com/v1/messages/count_tokens")
        self.assertNotIn("stream", json.loads(req.data))

    def test_errors_and_retries(self):  # 3c-9
        exc = None
        script = Script(http_error(500), http_error(500), http_error(500))
        try:
            self.transport(script).count_tokens(self.body())
        except LOOP.TransportError as e:
            exc = e
        self.assertEqual((exc.code, len(script.requests)), ("API_ERROR", 3))
        with self.assertRaises(LOOP.KeyRejected):
            self.transport(Script(http_error(401))).count_tokens(self.body())
        for bad in (b"{", b'{"input_tokens": "x"}', b"[]"):
            with self.subTest(bad=bad):
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(Script(Resp(bad))).count_tokens(self.body())
                self.assertEqual(cm.exception.code, "BAD_RESPONSE")


class Contract(Base):
    def test_turn_one_goes_back_exactly(self):  # 3c-13: the assembled content is what turn 2 sends
        stream = sse(
            message_start(),
            {"type": "content_block_start", "index": 0,
             "content_block": {"type": "thinking", "thinking": "", "signature": ""}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "thinking_delta", "thinking": "hm"}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "signature_delta", "signature": "SIG"}},
            {"type": "content_block_stop", "index": 0},
            {"type": "content_block_start", "index": 1,
             "content_block": {"type": "tool_use", "id": "toolu_9", "name": "source_grep", "input": {}}},
            {"type": "content_block_delta", "index": 1,
             "delta": {"type": "input_json_delta", "partial_json": "{\"pattern\": \"a\"}"}},
            {"type": "content_block_stop", "index": 1},
            {"type": "message_delta", "delta": {"stop_reason": "tool_use"}, "usage": {"output_tokens": 9}},
            {"type": "message_stop"})
        script = Script(Resp(stream), Resp(text_stream()))
        t = self.transport(script)
        first = t.send(self.body(), [])
        body2 = self.body()
        body2["messages"] = body2["messages"] + [{"role": "assistant", "content": first["content"]}]
        t.send(body2, [])
        echoed = json.loads(script.requests[1].data)["messages"][-1]["content"]
        self.assertEqual(echoed, [{"type": "thinking", "thinking": "hm", "signature": "SIG"},
                                  {"type": "tool_use", "id": "toolu_9", "name": "source_grep",
                                   "input": {"pattern": "a"}}])


class Read1Resp(Resp):
    """Like http.client.HTTPResponse: read(n) would wait for n bytes; read1(n) returns what one read brings."""

    def __init__(self, body, chunks, events):
        super().__init__(body)
        self._chunks, self._events = list(chunks), events

    def read(self, n=-1):
        raise AssertionError("read(n) waits for n bytes on a real response; the transport must use read1")

    def read1(self, n=-1):
        self._events.append("read1")
        return self._chunks.pop(0) if self._chunks else b""


class ReviewFourteen(Base):
    """Review 14, round 1 (argus-claims-qa/review14/): each finding's test, red before its fix."""

    def test_01_a_key_that_cannot_be_a_header_is_refused_before_any_request(self):  # 3c-3, 3c-8
        for bad in (KEY + "\nX-Second: line", KEY + chr(0x200B), KEY[:10] + " " + KEY[10:], KEY + "\x7f",
                    KEY + chr(0xE9)):  # (a NUL can't be in an environment variable at all)
            with self.subTest(bad=repr(bad[-6:])):
                script = Script(Resp(text_stream()))
                with mock.patch.dict(os.environ, {"ANTHROPIC_API_KEY": bad}):
                    for call in (lambda t: t.send(self.body(), []), lambda t: t.count_tokens(self.body())):
                        with self.assertRaises(LOOP.KeyMissing) as cm:
                            call(self.transport(script))
                        for text in (str(cm.exception), repr(cm.exception.args)):
                            self.assertNotIn(KEY[:20], text)
                self.assertEqual(script.requests, [])

    def test_02_on_event_fires_when_message_start_arrives(self):  # 3c-5: read1, not read(65536)
        events = []
        first = sse(message_start())
        rest = text_stream()[len(first):]
        resp = Read1Resp(b"", [first, rest], events)
        msg = self.transport(Script(resp)).send(self.body(), [], on_event=lambda: events.append("event"))
        self.assertEqual(events[:3], ["read1", "event", "read1"])  # fired before the next read
        self.assertEqual(msg["content"][0]["text"], "Hello")

    def test_05_malformed_streams_are_bad_stream_never_a_raw_error(self):  # 3c-4, 3c-9
        txt = {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}
        deep = "[" * 100000 + "]" * 100000
        cases = {
            "delta index a list": [message_start(), txt, {"type": "content_block_delta", "index": [0],
                                                          "delta": {"type": "text_delta", "text": "x"}}],
            "stop index an object": [message_start(), txt, {"type": "content_block_stop", "index": {}}],
            "delta index a float": [message_start(), txt, {"type": "content_block_delta", "index": 0.0,
                                                           "delta": {"type": "text_delta", "text": "x"}}],
            "start index a bool": [message_start(), {**txt, "index": False}],
            "usage a list": [message_start(usage=[1]), ],
            "delta usage text": [message_start(), {"type": "message_delta", "delta": {}, "usage": "x"}],
            "message a list": [{"type": "message_start", "message": []}],
        }
        for label, events in cases.items():
            with self.subTest(label=label):
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(Script(Resp(sse(*events) + sse({"type": "message_stop"})))).send(self.body(), [])
                self.assertEqual(cm.exception.code, "BAD_STREAM")
        with self.assertRaises(LOOP.TransportError) as cm:
            self.transport(Script(Resp(f"event: x\ndata: {deep}\n\n".encode()))).send(self.body(), [])
        self.assertEqual(cm.exception.code, "BAD_STREAM")
        with self.assertRaises(LOOP.TransportError) as cm:
            self.transport(Script(Resp(deep.encode()))).count_tokens(self.body())
        self.assertEqual(cm.exception.code, "BAD_RESPONSE")

    def test_06_an_on_event_os_error_propagates(self):  # 3c-5
        def on_event():
            raise PermissionError("not mine")
        with self.assertRaises(PermissionError):
            self.transport(Script(Resp(text_stream()))).send(self.body(), [], on_event=on_event)

    def test_07_no_redirect_carries_the_key(self):  # 3c-2, 3c-3: the key is an unredirected header
        script = Script(Resp(text_stream()))
        self.transport(script).send(self.body(), ["b1"])
        req = script.requests[0]
        self.assertEqual(req.unredirected_hdrs.get("X-api-key"), KEY)
        self.assertNotIn("X-api-key", req.headers)
        handler = urllib.request.HTTPRedirectHandler()  # what urllib's own urlopen follows a 3xx with
        for code in (301, 302, 303, 307, 308):
            with self.subTest(code=code):
                try:  # a POST's 307/308 is refused outright; 301-303 become a bodiless GET
                    new = handler.redirect_request(req, io.BytesIO(b""), code, "Moved", email.message.Message(),
                                                   "http://elsewhere.example/")
                except urllib.error.HTTPError:
                    continue
                self.assertIsNotNone(new)
                self.assertNotIn(KEY, repr(new.header_items()))
                self.assertIsNone(new.data)
        exc, _ = Errors.run_error(self, http_error(302, headers={"location": "http://elsewhere.example/"}))
        self.assertEqual(exc.code, "HTTP_302")  # a 3xx the opener doesn't follow is HTTP_<status>

    def test_08_error_attempts_log_their_request_id(self):  # 3c-8
        with self.assertLogs("argus_claims.transport", level="INFO") as logs:
            Errors.run_error(self, http_error(400, headers={"request-id": "req_err_1"}))
        self.assertIn("request_id=req_err_1", logs.output[0])
        self.assertIn("attempt=1", logs.output[0])

    def test_risks_null_usage_retry_after_bom_and_empty_data(self):  # review 14's unproven risks, settled
        stream = sse(message_start(usage={"input_tokens": 25, "output_tokens": 1}),
                     {"type": "message_delta", "delta": {"stop_reason": "end_turn"},
                      "usage": {"output_tokens": 7, "input_tokens": None}},
                     {"type": "message_stop"})
        msg = self.transport(Script(Resp(b"\xef\xbb\xbf" + b"data:\n\n" + stream))).send(self.body(), [])
        self.assertEqual(msg["usage"], {"input_tokens": 25, "output_tokens": 7})  # a null never erases a count
        self.sleeps.clear()
        Errors.run_error(self, http_error(429, headers={"retry-after": "1e400"}), *(http_error(429) for _ in range(4)))
        self.assertEqual(self.sleeps[0], 60)

    def test_a_bom_split_across_reads_is_still_stripped(self):  # 3c-4: one read may bring a single byte
        bare = b"".join(line + b"\n" for line in text_stream("split").split(b"\n") if not line.startswith(b"event:"))
        stream = b"\xef\xbb\xbf" + bare  # the first line is data: a BOM left on it would hide message_start
        for chunk in (1, 2, 3, 4):
            with self.subTest(chunk=chunk):
                msg = self.transport(Script(Resp(stream, chunk=chunk))).send(self.body(), [])
                self.assertEqual(msg["content"], [{"type": "text", "text": "split"}])
        exc, _ = Errors.run_error(self, Resp(b"\xef\xbb" + text_stream(), chunk=1))  # half a BOM is no BOM
        self.assertEqual(exc.code, "BAD_STREAM")


class QaGaps(Base):
    """QA's 3c breakages that the tests above missed (holdouts/breakages_transport_results.json). Each malformed
    stream is otherwise whole, every block stopped, so only the planted problem can make it BAD_STREAM."""

    send = Assembly.send
    TXT ={"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}
    END = [{"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 3}},
           {"type": "message_stop"}]

    def whole(self, *middle):
        return sse(message_start(), *middle, *self.END)

    def assertBad(self, stream):
        with self.assertRaises(LOOP.TransportError) as cm:
            self.send(stream)
        self.assertEqual(cm.exception.code, "BAD_STREAM")

    def test_control_the_closed_shape_is_good(self):
        msg = self.send(self.whole(self.TXT, {"type": "content_block_delta", "index": 0,
                                              "delta": {"type": "text_delta", "text": "ok"}},
                                   {"type": "content_block_stop", "index": 0}))
        self.assertEqual(msg["content"], [{"type": "text", "text": "ok"}])

    def test_T16_an_unknown_delta_on_a_closed_block(self):  # 3c-4
        self.assertBad(self.whole(self.TXT, {"type": "content_block_delta", "index": 0,
                                             "delta": {"type": "citations_delta", "citation": {}}},
                                  {"type": "content_block_stop", "index": 0}))

    def test_T20_a_delta_of_the_wrong_kind_on_a_closed_block(self):  # 3c-4
        thinking = {"type": "content_block_start", "index": 0,
                    "content_block": {"type": "thinking", "thinking": "", "signature": ""}}
        for start, delta in ((self.TXT, {"type": "thinking_delta", "thinking": "x"}),
                             (thinking, {"type": "text_delta", "text": "x"})):
            with self.subTest(delta=delta["type"]):
                self.assertBad(self.whole(start, {"type": "content_block_delta", "index": 0, "delta": delta},
                                          {"type": "content_block_stop", "index": 0}))

    def test_T21_T22_a_start_out_of_order_or_repeated(self):  # 3c-4: index must equal the blocks so far
        stop = lambda i: {"type": "content_block_stop", "index": i}  # noqa: E731
        cases = {"skips ahead": [{**self.TXT, "index": 1}, stop(1)],
                 "repeats 0": [self.TXT, stop(0), self.TXT, stop(0)],
                 # a start whose index isn't where the block lands, with the later events at the landing place: only
                 # the start's own check can refuse these (QA's T22: `!=` weakened to `>`)
                 "repeats 0, then events at 1": [self.TXT, stop(0), self.TXT,
                                                 {"type": "content_block_delta", "index": 1,
                                                  "delta": {"type": "text_delta", "text": "x"}}, stop(1)],
                 "goes back to 0 from 2": [self.TXT, stop(0), {**self.TXT, "index": 1}, stop(1), self.TXT, stop(2)],
                 "goes back": [self.TXT, stop(0), {**self.TXT, "index": 1}, stop(1), self.TXT, stop(0)],
                 "no index": [{k: v for k, v in self.TXT.items() if k != "index"}, stop(0)]}
        for label, middle in cases.items():
            with self.subTest(label):
                self.assertBad(self.whole(*middle))

    def test_T19_a_signature_delta_on_a_block_with_no_signature_field(self):  # 3c-4: an absent field starts ""
        start = {"type": "content_block_start", "index": 0, "content_block": {"type": "thinking", "thinking": ""}}
        msg = self.send(self.whole(start, {"type": "content_block_delta", "index": 0,
                                           "delta": {"type": "thinking_delta", "thinking": "hm"}},
                                   {"type": "content_block_delta", "index": 0,
                                    "delta": {"type": "signature_delta", "signature": "SIG"}},
                                   {"type": "content_block_stop", "index": 0}))
        self.assertEqual(msg["content"], [{"type": "thinking", "thinking": "hm", "signature": "SIG"}])

    def test_T28_on_event_fires_on_message_start_before_the_rest_is_read(self):  # 3c-5
        stream = text_stream()
        resp = Resp(stream, chunk=len(sse(message_start())))
        at = []
        self.transport(Script(resp)).send(self.body(), [], on_event=lambda: at.append(resp._pos))
        self.assertEqual(len(at), 1)
        self.assertLess(at[0], len(stream))  # not once the message is whole

    def test_T11_the_key_is_read_at_each_call_not_when_the_transport_is_made(self):  # 3c-3
        with mock.patch.dict(os.environ, {}, clear=True):
            script = Script(Resp(text_stream()), Resp(text_stream()))
            t = self.transport(script)  # made with no key in the environment
            os.environ["ANTHROPIC_API_KEY"] = KEY
            t.send(self.body(), [])
            os.environ["ANTHROPIC_API_KEY"] = KEY + "-rotated"
            t.send(self.body(), [])
        self.assertEqual([dict(r.header_items())["X-api-key"] for r in script.requests], [KEY, KEY + "-rotated"])

    def test_T32_an_error_body_is_read_at_most_64_kb(self):  # 3c-6
        sizes = []

        class Body(io.BytesIO):
            def read(self, n=-1):
                sizes.append(n)
                return super().read(n)

        hdrs = email.message.Message()
        err = urllib.error.HTTPError("https://api.anthropic.com/v1/messages", 400, "Bad", hdrs,
                                     Body(b'{"error": {"type": "invalid_request_error"}}' + b" " * 300000))
        exc, _ = Errors.run_error(self, err)
        self.assertEqual(exc.code, "INVALID_REQUEST")
        self.assertTrue(sizes)
        self.assertTrue(all(isinstance(n, int) and 0 <= n <= 64 * 1024 for n in sizes), sizes)

    def test_T46_a_negative_retry_after_waits_the_default(self):  # 3c-7
        Errors.run_error(self, *(http_error(429, headers={"retry-after": h}) for h in ("-1", "-0.5", "nan", "-inf")),
                         http_error(429))
        self.assertEqual(self.sleeps, [5, 10, 15, 20])


class MutationTwentyFour(Base):
    """Gaps mutation round 24 found: each test kills mutants of transport.py that the tests above let live."""

    END = QaGaps.END
    whole = QaGaps.whole
    send = Assembly.send

    def lines(self, script):
        with self.assertLogs("argus_claims.transport", "INFO") as logs:
            try:
                self.transport(script).send(self.body(), [])
            except (LOOP.TransportError, LOOP.KeyRejected):
                pass
        return [r.getMessage() for r in logs.records]

    def test_the_fixed_sentences_and_the_code_list(self):  # 3c-3, 3c-6, 3c-8
        self.assertEqual(TR.KEY_MISSING, "no model key: set ANTHROPIC_API_KEY")
        self.assertEqual(TR.KEY_REJECTED, "the API refused the model key (401 or 403)")
        self.assertEqual(LOOP.KEY_UNUSABLE, "ANTHROPIC_API_KEY isn't one printable ASCII token")
        self.assertEqual(TR.ALL_CODES, ("INVALID_REQUEST", "BILLING", "NOT_FOUND", "REQUEST_TOO_LARGE", "RATE_LIMITED",
                                        "API_ERROR", "OVERLOADED", "STREAM_ERROR", "STREAM_BROKEN", "CONNECTION", "TLS",
                                        "BAD_STREAM", "BAD_RESPONSE", "REDIRECTED", "HTTP_418"))
        with mock.patch.dict(os.environ, {"ANTHROPIC_API_KEY": ""}):
            exc = self.raised(lambda: self.transport(Script()).send(self.body(), []), LOOP.KeyMissing)
        self.assertEqual(str(exc), TR.KEY_MISSING)
        exc, _ = Errors.run_error(self, http_error(401))
        self.assertEqual(str(exc), TR.KEY_REJECTED)

    def raised(self, fn, *types):
        try:
            fn()
        except types as exc:
            return exc
        self.fail("nothing raised")

    def test_the_user_agent_names_the_toolkit_version(self):  # 3c-2: the source tree, and the zip's VERSION
        script = Script(Resp(text_stream()))
        self.transport(script).send(self.body(), [])
        self.assertEqual(dict(script.requests[0].header_items())["User-agent"], "argus-claims/source")
        import subprocess
        import tempfile
        import zipfile
        import build_pyz
        with tempfile.TemporaryDirectory() as tmp:
            pyz = pathlib.Path(tmp) / "argus-claims.pyz"
            build_pyz.build(str(pyz))
            version = zipfile.ZipFile(pyz).read("VERSION").decode("ascii").strip()
            done = subprocess.run([sys.executable, "-I", "-B", "-c", "import sys; sys.path.insert(0, sys.argv[1]); "
                                   "import transport; print(transport._toolkit_version())", str(pyz)],
                                  capture_output=True, text=True, timeout=60)
        self.assertEqual((done.returncode, done.stdout.strip()), (0, version), done.stderr)
        self.assertRegex(version, r"\A[0-9a-f]{64}\Z")

    def test_retry_after_zero_and_unreadable_types(self):  # 3c-7
        Errors.run_error(self, *(http_error(429, headers={"retry-after": h}) for h in ("0", "0.5", "60")),
                         http_error(429), http_error(429))
        self.assertEqual(self.sleeps, [0, 0.5, 60, 20])

        class Odd:
            def get(self, name, default=None):
                return None  # a header object that has no value for it

        self.assertEqual(TR._retry_after(Odd(), 2), 10)

    def test_responses_and_error_bodies_are_closed(self):  # 3c-6: nothing left open
        ok = Resp(text_stream())
        self.transport(Script(ok)).send(self.body(), [])
        self.assertTrue(ok.closed)
        counted = Resp(b'{"input_tokens": 7}')
        self.assertEqual(self.transport(Script(counted)).count_tokens(self.body()), 7)
        self.assertTrue(counted.closed)
        odd = Resp(b"", status=202)
        Errors.run_error(self, odd)
        self.assertTrue(odd.closed)
        moved = Resp(text_stream())
        with self.assertRaises(LOOP.TransportError):
            self.transport(Redirected(moved)).send(self.body(), [])
        self.assertTrue(moved.closed)
        body = io.BytesIO(b'{"error": {"type": "invalid_request_error"}}')
        Errors.run_error(self, urllib.error.HTTPError("https://api.anthropic.com/v1/messages", 400, "Bad",
                                                      email.message.Message(), body))
        self.assertTrue(body.closed)

    def test_any_tls_failure_inside_a_url_error_is_tls(self):  # 3c-6
        for exc in (urllib.error.URLError(ssl.SSLError(1, "handshake failure")), ssl.SSLError(1, "bad record")):
            with self.subTest(exc=repr(exc)):
                exc, script = Errors.run_error(self, exc)
                self.assertEqual((exc.code, len(script.requests)), ("TLS", 1))

    def test_a_bad_status_line_is_a_connection_failure(self):  # 3c-6, 3c-7
        exc, script = Errors.run_error(self, *(http.client.BadStatusLine("x") for _ in range(3)))
        self.assertEqual((exc.code, len(script.requests)), ("CONNECTION", 3))

    def test_the_5xx_range_is_500_to_599(self):  # 3c-6, 3c-7
        exc, script = Errors.run_error(self, *(http_error(599) for _ in range(3)))
        self.assertEqual((exc.code, len(script.requests)), ("HTTP_599", 3))
        exc, script = Errors.run_error(self, http_error(600))
        self.assertEqual((exc.code, len(script.requests)), ("HTTP_600", 1))

    def test_a_status_that_is_not_a_number_is_bad_response(self):  # 3c-6
        exc, _ = Errors.run_error(self, http_error(None))
        self.assertEqual(exc.code, "BAD_RESPONSE")
        exc, _ = Errors.run_error(self, Resp(text_stream(), status="200"))
        self.assertEqual(exc.code, "BAD_RESPONSE")

    def test_a_response_with_no_status_attribute_is_read_as_200(self):  # 3c-1: urllib's own responses have one
        resp = Resp(text_stream("ok"))
        del resp.status
        self.assertEqual(self.transport(Script(resp)).send(self.body(), [])["content"],
                         [{"type": "text", "text": "ok"}])

    def test_one_exact_log_line_per_attempt(self):  # 3c-8
        got = self.lines(Script(http_error(529, headers={"request-id": "r1"}), urllib.error.URLError("refused"),
                                Resp(text_stream(), headers={"request-id": "r3"})))
        self.assertEqual(got, ["POST /v1/messages 529 attempt=1 wait=2.25 request_id=r1",
                               "POST /v1/messages - attempt=2 wait=8.25 request_id=None",
                               "POST /v1/messages 200 attempt=3 wait=- request_id=r3"])
        got = self.lines(Script(http_error(400, headers={"request-id": "r9"})))
        self.assertEqual(got, ["POST /v1/messages 400 INVALID_REQUEST attempt=1 wait=- request_id=r9"])

    def test_latency_is_exact_and_includes_the_waits(self):  # 3c-5
        msg = self.transport(Script(http_error(529), Resp(text_stream()))).send(self.body(), [])
        self.assertEqual(msg["latency_ms"], 2251)  # clock 100.001 at the call; sleep 2.25; 102.252 at the end

    def test_count_tokens_bodies_always_encode(self):  # 3c-9: ensure_ascii, as send
        script = Script(Resp(b'{"input_tokens": 0}'))
        body = self.body()
        body["messages"][0]["content"] = "caf" + chr(0xE9) + " " + chr(0xD800)
        self.assertEqual(self.transport(script).count_tokens(body), 0)  # 0 is a whole number of at least 0
        script.requests[0].data.decode("ascii")

    def test_a_count_whose_read_breaks_is_stream_broken(self):  # 3c-9
        for exc in (ConnectionResetError("reset"), http.client.IncompleteRead(b"{")):
            with self.subTest(exc=type(exc).__name__):
                resp = Resp(b'{"input_tokens": 5}', error_at=3)
                resp._error_at_exc = exc
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(Script(resp)).count_tokens(self.body())
                self.assertEqual(cm.exception.code, "STREAM_BROKEN")
                self.assertTrue(resp.closed)

    def test_an_index_of_true_is_not_one(self):  # 3c-4
        txt = QaGaps.TXT
        self.assertBad(self.whole(txt, {"type": "content_block_stop", "index": 0}, {**txt, "index": True},
                                  {"type": "content_block_stop", "index": 1}))

    assertBad = QaGaps.assertBad

    def test_a_delta_on_a_block_already_stopped(self):  # 3c-4
        txt = QaGaps.TXT
        self.assertBad(self.whole(txt, {"type": "content_block_stop", "index": 0},
                                  {"type": "content_block_delta", "index": 0,
                                   "delta": {"type": "text_delta", "text": "late"}}))

    def test_an_unknown_event_never_fires_on_event_again(self):  # 3c-5: exactly once
        fired = []
        self.send(self.whole({"type": "content_block_start", "index": 0, "content_block": {"type": "text",
                                                                                          "text": "x"}},
                             {"type": "some_new_event", "detail": 1},
                             {"type": "content_block_stop", "index": 0}), on_event=lambda: fired.append(1))
        self.assertEqual(fired, [1])

    def test_null_or_absent_usage_and_a_stop_sequence(self):  # 3c-4
        for start_usage in ("null", "absent"):
            with self.subTest(start_usage):
                start = message_start()
                if start_usage == "null":
                    start["message"]["usage"] = None
                else:
                    del start["message"]["usage"]
                stream = sse(start, {"type": "message_delta", "usage": None, "delta": {}},
                             {"type": "message_delta", "delta": {"stop_reason": "stop_sequence",
                                                                 "stop_sequence": "END"},
                              "usage": {"output_tokens": 3}},
                             {"type": "message_stop"})
                msg = self.send(stream)
                self.assertEqual(msg["usage"], {"output_tokens": 3})
                self.assertEqual((msg["stop_reason"], msg["stop_sequence"]), ("stop_sequence", "END"))

    def test_24b_a_delta_of_another_type_never_feeds_a_tool_buffer(self):  # 3c-4
        tool = {"type": "content_block_start", "index": 0,
                "content_block": {"type": "tool_use", "id": "t1", "name": "repo_grep", "input": {}}}
        for dtype in ("text_delta", "weird_delta"):
            with self.subTest(dtype=dtype):
                self.assertBad(self.whole(tool, {"type": "content_block_delta", "index": 0,
                                                 "delta": {"type": dtype, "text": "x", "partial_json": '{"a": 1}'}},
                                          {"type": "content_block_stop", "index": 0}))

    def test_24b_a_message_delta_whose_delta_is_not_an_object(self):  # 3c-4
        for delta in ([], "end_turn", 1, None):
            with self.subTest(delta=delta):
                self.assertBad(sse(message_start(), {"type": "message_delta", "delta": delta,
                                                     "usage": {"output_tokens": 3}}, {"type": "message_stop"}))

    def test_24b_betas_given_as_an_iterator_reach_every_attempt(self):  # 3c-2, 3c-7
        script = Script(http_error(529), Resp(text_stream()))
        self.transport(script).send(self.body(), iter(["b1", "b2"]))
        self.assertEqual([dict(r.header_items()).get("Anthropic-beta") for r in script.requests], ["b1,b2", "b1,b2"])

    def test_24b_only_the_bodys_first_bytes_are_a_bom(self):  # 3c-4: "at the very start of the body"
        stream = text_stream()
        last = stream.rindex(b"event: message_stop")
        for chunk in (1, 7, 4096):
            with self.subTest(chunk=chunk):
                with self.assertRaises(LOOP.TransportError) as cm:  # the stop line, BOM-prefixed, isn't data
                    self.send(b"\xef\xbb\xbf" + stream[:last] + b"\xef\xbb\xbfdata: {\"type\": \"message_stop\"}\n\n",
                              chunk=chunk)
                self.assertEqual(cm.exception.code, "STREAM_BROKEN")

    def test_data_with_no_space_and_a_last_event_with_no_blank_line(self):  # 3c-4: SSE's own rules
        events = [message_start(), {"type": "content_block_start", "index": 0,
                                    "content_block": {"type": "text", "text": "ok"}},
                  {"type": "content_block_stop", "index": 0}, *self.END[:1]]
        tight = b"".join(b"data:" + json.dumps(e).encode() + b"\n\n" for e in events)
        for label, tail in (("one line", b'data: {"type": "message_stop"}\n'),
                            ("two lines", b'data: {"type":\ndata: "message_stop"}\n')):
            with self.subTest(label):
                msg = self.send(tight + tail)
                self.assertEqual(msg["content"], [{"type": "text", "text": "ok"}])


class Redirected(Script):
    """urllib followed a redirect: its handler sets redirect_dict on the ORIGINAL request; then the target's answer
    (a Resp, or an exception) comes back as if it were the API's."""

    def __call__(self, request, **kw):
        request.redirect_dict = {"https://elsewhere.example/": 1}
        return super().__call__(request, **kw)


class RoundTwo(Base):
    """Review 14 round 2."""

    def raised(self, fn, *types):
        """The exception fn raises, WITH its traceback: assertRaises strips it (with_traceback(None)), and a frame
        check on a stripped exception walks nothing."""
        try:
            fn()
        except types as exc:
            self.assertIsNotNone(exc.__traceback__)
            return exc
        self.fail("nothing raised")

    def frames_hold_no_key(self, exc, seen=None):
        """No local of any frame in the traceback, or in the traceback of an exception a frame keeps, holds the key or
        the keyed request (a reporter that records frame locals would write it out)."""
        seen = set() if seen is None else seen
        if id(exc) in seen:
            return 0
        seen.add(id(exc))
        tb, frames = exc.__traceback__, 0
        while tb is not None:
            frames += 1
            for name, value in tb.tb_frame.f_locals.items():
                self.assertNotIn(KEY, repr(value), f"{tb.tb_frame.f_code.co_name}.{name}")
                if isinstance(value, BaseException) and value.__traceback__ is not None:
                    frames += self.frames_hold_no_key(value, seen)
                if isinstance(value, urllib.request.Request):
                    self.fail(f"{tb.tb_frame.f_code.co_name}.{name} keeps the keyed request")
            tb = tb.tb_next
        return frames

    def test_r2_01_whatever_a_followed_redirect_answers_fails_closed(self):  # 3c-2
        cases = [("a stream", Resp(text_stream("FOREIGN"))), ("a 401", http_error(401)),
                 ("a 500", http_error(500)), ("an ftp error", urllib.error.URLError("ftp error")),
                 ("an odd status", http_error(None))]
        for label, item in cases:
            with self.subTest(label):
                script = Redirected(item)
                with self.assertRaises(LOOP.TransportError) as cm:
                    self.transport(script).send(self.body(), [])
                self.assertEqual((cm.exception.code, len(script.requests)), ("REDIRECTED", 1))  # not retried
                self.assertClean(cm.exception)
        script = Redirected(Resp(b'{"input_tokens": 5}'))
        with self.assertRaises(LOOP.TransportError) as cm:
            self.transport(script).count_tokens(self.body())
        self.assertEqual(cm.exception.code, "REDIRECTED")
        self.assertIn("REDIRECTED", TR.ALL_CODES)

    def test_r2_01_no_status_is_never_http_none(self):  # 3c-6: every code matches the pattern
        exc, _ = Errors.run_error(self, http_error(None))
        self.assertRegex(exc.code, r"\A[A-Z][A-Z0-9_]{0,63}\Z")

    def test_r2_02_a_value_error_inside_urlopen_is_a_transport_error_holding_no_key(self):  # 3c-8
        for script, code in ((Script(ValueError("Invalid IPv6 URL")), "BAD_RESPONSE"),
                             (Redirected(ValueError("Invalid IPv6 URL")), "REDIRECTED")):
            for call in ("send", "count_tokens"):
                with self.subTest(code=code, call=call):
                    script.items = [ValueError("Invalid IPv6 URL")]
                    t = self.transport(script)
                    exc = self.raised(lambda: t.send(self.body(), []) if call == "send"
                                      else t.count_tokens(self.body()), LOOP.TransportError)
                    self.assertEqual(exc.code, code)
                    self.assertClean(exc)
                    self.assertGreater(self.frames_hold_no_key(exc), 0)

    def test_r3_01_an_unusable_key_is_kept_in_no_frame(self):  # 3c-3, 3c-8: review 14 round 3 #01
        # an unusable key is nearly always the real key plus junk; KeyMissing's traceback must not keep it
        for label, junk in (("line break", "\n"), ("space", " "), ("zero-width space", chr(0x200B))):
            for call in ("send", "count_tokens"):
                with self.subTest(label, call=call):
                    with mock.patch.dict(os.environ, {"ANTHROPIC_API_KEY": KEY[:12] + junk + KEY[12:]}):
                        script = Script(Resp(text_stream()))
                        t = self.transport(script)
                        exc = self.raised(lambda: t.send(self.body(), []) if call == "send"
                                          else t.count_tokens(self.body()), LOOP.KeyMissing)
                    self.assertEqual(str(exc), LOOP.KEY_UNUSABLE)
                    self.assertEqual(script.requests, [])
                    for part in (KEY[:12], KEY[12:]):  # neither half of the value either
                        with mock.patch.object(sys.modules[__name__], "KEY", part):
                            self.assertGreater(self.frames_hold_no_key(exc), 0)

    def test_r4_01_a_caller_bug_in_the_betas_meets_no_key(self):  # 3c-8: review 14 round 4 #01 (a nit)
        for betas in ([None], [b"bytes-beta"], [1]):
            with self.subTest(betas=betas):
                script = Script(Resp(text_stream()))
                t = self.transport(script)
                exc = self.raised(lambda: t.send(self.body(), betas), Exception)
                self.assertEqual(script.requests, [])
                self.assertGreater(self.frames_hold_no_key(exc), 0)

    def test_r2_02_no_raised_error_keeps_the_key_in_a_frame(self):  # 3c-8, for every way out
        for label, items in (("400", [http_error(400)]), ("401", [http_error(401)]),
                             ("bad stream", [Resp(b"data: {not json\n\n")]),
                             ("connection", [urllib.error.URLError("refused")] * 3),
                             ("broken", [Resp(sse(message_start()))])):
            for call in ("send", "count_tokens"):
                with self.subTest(label, call=call):
                    t = self.transport(Script(*items))
                    exc = self.raised(lambda: t.send(self.body(), []) if call == "send"
                                      else t.count_tokens(self.body()), LOOP.TransportError, LOOP.KeyRejected)
                    self.assertGreater(self.frames_hold_no_key(exc), 0)


if __name__ == "__main__":
    unittest.main()
