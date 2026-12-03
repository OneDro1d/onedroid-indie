# SPDX-License-Identifier: Apache-2.0
"""The model API's transport ("slice 3c"): plain urllib, no SDK.

    Transport(*, urlopen=None, sleep=time.sleep, clock=time.monotonic, jitter=random.random)
        .send(body, betas, on_event=None) -> dict one streamed POST /v1/messages, assembled
        .count_tokens(body) -> int POST /v1/messages/count_tokens

The key is read from ANTHROPIC_API_KEY when a request is made, must be one printable ASCII token, and goes nowhere but
the x-api-key header: no exception, log line, record or return value carries it, or any response body. Requests go
through urllib's urlopen with a verifying TLS context, and the key is an unredirected header, so a redirect never
carries it to another address. Errors are
3a's KeyMissing, KeyRejected and TransportError(code), raised outside every except block so nothing is chained to them.
Retries happen only before a stream's first event: 429 honours retry-after (capped at 60 s, at most 4), a 5xx or a
failed connection gets 2 more tries after 2 s and 8 s plus jitter. A stream is read as it arrives (read1) and assembled
exactly, because the loop sends the assistant's turn back as it came (preserved thinking): anything that would change a
block and isn't understood fails closed as BAD_STREAM. Stdlib only.
"""
import http.client
import json
import logging
import math
import os
import random
import re
import ssl
import sys
import time
import urllib.error
import urllib.request
import zipimport

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
from grade_loop import KeyMissing, KeyRejected, TransportError  # noqa: E402,F401 - 3a's contract, re-exported
from grade_loop import KEY_UNUSABLE  # noqa: E402 - the run reports this one sentence as it is (round 2 #03)

API = "https://api.anthropic.com"
API_VERSION = "2026-10-21"  # shared/api-version-migration.md: raw HTTP sends the version in the header
TIMEOUT = 600  # seconds per socket read; a stream idle that long is broken (pings keep a live one busy)
READ = 65536
ERROR_BODY_MAX = 64 * 1024
RATE_RETRIES, RETRY_AFTER_CAP = 4, 60
SERVER_RETRIES, SERVER_WAITS = 2, (2, 8)
STATUS_CODES = {400: "INVALID_REQUEST", 402: "BILLING", 404: "NOT_FOUND", 413: "REQUEST_TOO_LARGE",
                429: "RATE_LIMITED", 500: "API_ERROR", 529: "OVERLOADED"}
STREAM_CODES = {"overloaded_error": "OVERLOADED", "rate_limit_error": "RATE_LIMITED", "api_error": "API_ERROR"}
ALL_CODES = tuple(STATUS_CODES.values()) + ("STREAM_ERROR", "STREAM_BROKEN", "CONNECTION", "TLS", "BAD_STREAM",
                                            "BAD_RESPONSE", "REDIRECTED", "HTTP_418")
KEY_SHAPE = re.compile(r"[\x21-\x7e]+")  # what a header can carry: no space, no control, nothing outside ASCII
KEY_MISSING = "no model key: set ANTHROPIC_API_KEY"
KEY_REJECTED = "the API refused the model key (401 or 403)"
DELTAS = {"text_delta": ("text", "text", "text"), "thinking_delta": ("thinking", "thinking", "thinking"),
          "signature_delta": ("thinking", "signature", "signature")}  # delta type: (block type, delta field, field)
BOM = b"\xef\xbb\xbf"
LOG = logging.getLogger("argus_claims.transport")


class _Fail(Exception):
    """Internal: the outcome of a failed request, raised as 3a's error outside every except block."""

    def __init__(self, code=None, key=False):
        super().__init__(code)
        self.code, self.key = code, key


def _toolkit_version():
    loader = globals().get("__loader__")
    if isinstance(loader, zipimport.zipimporter):
        return loader.get_data(os.path.join(loader.archive, "VERSION")).decode("ascii").strip()
    return "source"


def _key():
    key = os.environ.get("ANTHROPIC_API_KEY", "").strip()
    if not key:
        raise KeyMissing(KEY_MISSING)
    if KEY_SHAPE.fullmatch(key):
        return key
    # http.client would refuse the header with a message that quotes it. An unusable key is nearly always the real
    # key plus junk, so it is dropped from this frame before the raise: the traceback keeps the frame (round 3 #01)
    del key
    raise KeyMissing(KEY_UNUSABLE)


def _retry_after(headers, n):
    try:
        value = float(headers.get("retry-after", ""))
    except (TypeError, ValueError):
        value = None
    if value is None or math.isnan(value) or value < 0:
        return 5 * n
    return min(value, RETRY_AFTER_CAP)  # an infinite or huge value waits the cap


def _drain(error):
    """Reads at most 64 KB of an error body and drops it: the status decides (3c-6)."""
    try:
        error.read(ERROR_BODY_MAX)
    except Exception:  # noqa: BLE001 - an unreadable body changes nothing
        pass
    finally:
        try:
            error.close()
        except Exception:  # noqa: BLE001
            pass


def _is_tls(exc):
    """A certificate or TLS failure, raised as itself or wrapped in a URLError's reason."""
    if isinstance(exc, (ssl.SSLError, ssl.CertificateError)):
        return True
    return isinstance(exc, urllib.error.URLError) and isinstance(exc.reason, (ssl.SSLError, ssl.CertificateError))


def _index(value):
    if not isinstance(value, int) or isinstance(value, bool):
        raise _Fail("BAD_STREAM")
    return value


class _Stream:
    """The message an SSE stream assembles (3c-4). feed never calls out: the caller fires on_event."""

    def __init__(self):
        self.message, self.open, self.buffers, self.done = None, set(), {}, False

    def feed(self, event):
        """True when this event was message_start. Anything malformed is BAD_STREAM, never a raw error."""
        try:
            return self._feed(event)
        except (TypeError, KeyError, AttributeError, IndexError):
            raise _Fail("BAD_STREAM") from None

    def _feed(self, event):
        kind = event.get("type") if isinstance(event, dict) else None
        if kind == "ping":
            return False
        if kind == "error":
            err = event.get("error")
            etype = err.get("type") if isinstance(err, dict) else None
            raise _Fail(STREAM_CODES.get(etype, "STREAM_ERROR"))
        if kind == "message_start":
            msg = event.get("message")
            usage = msg.get("usage") if isinstance(msg, dict) else None
            if (self.message is not None or not isinstance(msg, dict) or msg.get("content") != []
                    or not isinstance(usage, (dict, type(None)))):
                raise _Fail("BAD_STREAM")
            self.message = dict(msg)
            self.message["content"] = []
            self.message["usage"] = dict(usage or {})
            return True
        if kind not in ("content_block_start", "content_block_delta", "content_block_stop", "message_delta",
                        "message_stop"):
            return False  # an informational event this door doesn't know: the docs say to handle it gracefully
        if self.message is None or self.done:
            raise _Fail("BAD_STREAM")
        content = self.message["content"]
        if kind == "content_block_start":
            block = event.get("content_block")
            if _index(event.get("index")) != len(content) or not isinstance(block, dict) \
                    or not isinstance(block.get("type"), str):
                raise _Fail("BAD_STREAM")
            content.append(json.loads(json.dumps(block)))  # a copy, exactly as given
            self.open.add(len(content) - 1)
            if block["type"] == "tool_use":
                self.buffers[len(content) - 1] = ""
        elif kind == "content_block_delta":
            index, delta = _index(event.get("index")), event.get("delta")
            if index not in self.open or not isinstance(delta, dict):
                raise _Fail("BAD_STREAM")
            block, dtype = content[index], delta.get("type")
            if dtype == "input_json_delta" and block["type"] == "tool_use" and isinstance(delta.get("partial_json"),
                                                                                         str):
                self.buffers[index] += delta["partial_json"]
            elif dtype in DELTAS and block["type"] == DELTAS[dtype][0] and isinstance(delta.get(DELTAS[dtype][1]), str):
                _btype, source, field = DELTAS[dtype]
                current = block.get(field, "")
                if not isinstance(current, str):
                    raise _Fail("BAD_STREAM")
                block[field] = current + delta[source]
            else:
                raise _Fail("BAD_STREAM")
        elif kind == "content_block_stop":
            index = _index(event.get("index"))
            if index not in self.open:
                raise _Fail("BAD_STREAM")
            self.open.discard(index)
            buffer = self.buffers.pop(index, None)
            if buffer:  # an empty buffer (no input, or only empty partial_json) keeps the start's input
                value = _parse(buffer)
                if not isinstance(value, dict):
                    raise _Fail("BAD_STREAM")
                content[index]["input"] = value
        elif kind == "message_delta":
            delta, usage = event.get("delta", {}), event.get("usage", {})
            if not isinstance(delta, dict) or not isinstance(usage, (dict, type(None))):
                raise _Fail("BAD_STREAM")
            for key in ("stop_reason", "stop_sequence", "stop_details"):
                if key in delta:
                    self.message[key] = delta[key]
            for key, value in (usage or {}).items():  # the counts are totals; a null never erases one
                if value is not None:
                    self.message["usage"][key] = value
        else:  # message_stop
            if self.open:
                raise _Fail("BAD_STREAM")
            self.done = True
        return False


def _events(response):
    """The events of an SSE body, read as they arrive: read1 returns what one read brings, where read(n) would wait
    for n bytes (review 14 #02). A data line that isn't JSON is BAD_STREAM; an event with empty data is skipped."""
    reader = getattr(response, "read1", None) or response.read
    pending, data, first = b"", [], True
    while True:
        chunk = reader(READ)
        if not chunk:
            break
        pending += chunk
        if first and (len(pending) >= len(BOM) or b"\n" in pending):  # a read may bring a single byte
            pending, first = (pending[len(BOM):] if pending.startswith(BOM) else pending), False
        while b"\n" in pending:
            raw, pending = pending.split(b"\n", 1)
            try:
                line = raw.rstrip(b"\r").decode("utf-8")
            except UnicodeDecodeError:
                raise _Fail("BAD_STREAM") from None
            if line == "":
                text, data = "\n".join(data), []
                if text:
                    yield _parse(text)
            elif not line.startswith(":"):
                field, _, value = line.partition(":")
                if field == "data":
                    data.append(value[1:] if value.startswith(" ") else value)
    text = "\n".join(data)
    if text:
        yield _parse(text)


def _parse(text):
    try:
        return JL.loads(text)
    except (ValueError, RecursionError):
        raise _Fail("BAD_STREAM") from None


class Transport:
    def __init__(self, *, urlopen=None, sleep=time.sleep, clock=time.monotonic, jitter=random.random):
        self._urlopen, self.sleep, self.clock, self.jitter = urlopen, sleep, clock, jitter
        self._context = ssl.create_default_context()

    def _open_url(self, request):
        if self._urlopen is not None:
            return self._urlopen(request, timeout=TIMEOUT)
        return urllib.request.urlopen(request, timeout=TIMEOUT, context=self._context)  # looked up at call time

    def _request(self, path, data, betas):
        headers = {"content-type": "application/json", "anthropic-version": API_VERSION,
                   "user-agent": f"argus-claims/{_toolkit_version()}"}
        if betas:
            headers["anthropic-beta"] = ",".join(betas)
        # the key is read after anything a caller's input can break (round 4 #01) and before the Request exists, so
        # a KeyMissing leaves no request in this frame (round 3 #01); on return the frame is gone
        key = _key()
        request = urllib.request.Request(API + path, data=data, headers=headers, method="POST")
        # an unredirected header: urllib copies only the others onto a redirect, so the key never follows one to
        # another address (review 14 #07); what a redirect then answers is refused as REDIRECTED (round 2 #01)
        request.add_unredirected_header("x-api-key", key)
        return request

    def _call(self, path, data, betas):
        """One HTTP attempt, every outcome turned into plain values: (redirected, response, status, request_id,
        headers, failure), failure None, "TLS", "CONNECTION" or "VALUE". It raises nothing but KeyMissing, so no
        frame holding the keyed request outlives it in a traceback (review 14 round 2 #02)."""
        request = self._request(path, data, betas)
        response = status = rid = headers = failure = None
        try:
            response = self._open_url(request)
            status = getattr(response, "status", 200)
            rid = response.headers.get("request-id")
        except urllib.error.HTTPError as e:
            status, headers = e.code, e.headers
            rid = e.headers.get("request-id") if e.headers is not None else None
            _drain(e)
        except (urllib.error.URLError, OSError, http.client.HTTPException) as e:
            failure = "TLS" if _is_tls(e) else "CONNECTION"
        except ValueError:  # urllib's redirect handler parsing a Location it can't read (round 2 #02)
            failure = "VALUE"
        # urllib's redirect handler sets redirect_dict on the original request when it follows a 301/302/303: what
        # came back is another address's answer, never the API's (round 2 #01)
        return hasattr(request, "redirect_dict"), response, status, rid, headers, failure

    def _open(self, path, data, betas):
        """The response of the first attempt that answers 200, after the retries of 3c-7."""
        _key()  # KeyMissing before anything touches the network (3c-3); each request reads it again
        rate = server = 0
        while True:
            attempt = rate + server + 1
            outcome = wait = None
            redirected, response, status, rid, headers, failure = self._call(path, data, betas)
            if redirected:
                outcome = _Fail("REDIRECTED")
            elif failure == "VALUE":
                outcome = _Fail("BAD_RESPONSE")
            elif failure == "TLS":
                outcome = _Fail("TLS")
            elif failure == "CONNECTION":
                if server < SERVER_RETRIES:
                    wait = SERVER_WAITS[server] + self.jitter()
                    server += 1
                else:
                    outcome = _Fail("CONNECTION")
            elif response is None:  # an HTTP error status
                if status in (401, 403):
                    outcome = _Fail(key=True)
                elif status == 429 and rate < RATE_RETRIES:
                    rate += 1
                    wait = _retry_after(headers if headers is not None else {}, rate)
                elif isinstance(status, int) and 500 <= status <= 599 and server < SERVER_RETRIES:
                    wait = SERVER_WAITS[server] + self.jitter()
                    server += 1
                else:
                    outcome = _Fail(STATUS_CODES.get(status, f"HTTP_{status}" if isinstance(status, int)
                                                     else "BAD_RESPONSE"))
            elif status != 200:
                outcome = _Fail(f"HTTP_{status}" if isinstance(status, int) else "BAD_RESPONSE")
            if outcome is not None and response is not None:
                response.close()
                response = None
            LOG.info("POST %s %s%s attempt=%d wait=%s request_id=%s", path,
                     status if status is not None else "-",
                     f" {outcome.code}" if outcome is not None and outcome.code else "", attempt,
                     wait if wait is not None else "-", rid)
            if outcome is not None:
                raise outcome
            if response is not None:
                return response, rid
            self.sleep(wait)

    def _guarded(self, fn):
        """Runs fn, turning the internal failure into 3a's errors with nothing chained. Only the failure's code is
        kept, not the failure: its traceback holds the frames it passed through."""
        try:
            return fn()
        except _Fail as f:
            code, rejected = f.code, f.key
        if rejected:
            raise KeyRejected(KEY_REJECTED) from None
        raise TransportError(code) from None

    def send(self, body, betas, on_event=None):
        payload = dict(body)
        payload["stream"] = True
        data = json.dumps(payload, ensure_ascii=True).encode("ascii")
        betas = list(betas or ())
        start = self.clock()

        def run():
            response, rid = self._open("/v1/messages", data, betas)
            stream = _Stream()
            try:
                events = _events(response)
                while not stream.done:
                    try:
                        event = next(events)
                    except StopIteration:
                        break
                    except (OSError, http.client.HTTPException):  # a reset, a read timeout, an incomplete read
                        raise _Fail("STREAM_BROKEN") from None
                    if stream.feed(event) and on_event is not None:
                        on_event()  # outside the read's error handling: what it raises is its own (3c-5)
            finally:
                response.close()
            if not stream.done:
                raise _Fail("STREAM_BROKEN")
            message = stream.message
            message["request_id"] = rid
            message["latency_ms"] = int(round((self.clock() - start) * 1000))
            return message
        return self._guarded(run)

    def count_tokens(self, body):
        data = json.dumps(body, ensure_ascii=True).encode("ascii")

        def run():
            response, _rid = self._open("/v1/messages/count_tokens", data, [])
            try:
                chunks = []
                while True:
                    chunk = response.read(READ)
                    if not chunk:
                        break
                    chunks.append(chunk)
            except (OSError, http.client.HTTPException):
                raise _Fail("STREAM_BROKEN") from None
            finally:
                response.close()
            try:
                value = JL.loads(b"".join(chunks)).get("input_tokens")
            except (ValueError, AttributeError, RecursionError):
                value = None
            if not isinstance(value, int) or isinstance(value, bool) or value < 0:
                raise _Fail("BAD_RESPONSE")
            return value
        return self._guarded(run)
