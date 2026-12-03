# SPDX-License-Identifier: Apache-2.0
"""One chat completion through OpenRouter, for the breaker on another maker's model (D104 A). Plain urllib, no SDK.

    complete(model, system, user, *, urlopen=None, sleep=time.sleep) -> {"content", "model", "cost_usd", "usage"}

The key is read from OPENROUTER_API_KEY when the request is made, must be one printable ASCII token, and goes nowhere
but the Authorization header, added unredirected, so a redirect never carries it to another address; what a redirect
answers is refused. No error, return value or file carries the key or a response body: an error is its status only.
Retries: 429 honours retry-after (capped at 60 s, at most 3 more tries), a 5xx or a failed connection gets 2 more tries
after 2 s and 8 s. Stdlib only.
"""
import http.client
import json
import math
import os
import re
import ssl
import time
import urllib.error
import urllib.request
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402

URL = "https://openrouter.ai/api/v1/chat/completions"
KEY_ENV = "OPENROUTER_API_KEY"
TIMEOUT = 900  # seconds: one answer for every claim of a run, from a model that reasons first
MAX_TOKENS = 64000
MAX_BODY = 8 * 1024 * 1024
RATE_RETRIES, RETRY_AFTER_CAP = 3, 60
SERVER_WAITS = (2, 8)
KEY_SHAPE = re.compile(r"[\x21-\x7e]+")


class Failed(Exception):
    """code: NO_KEY, KEY_REJECTED or why the request got no answer (HTTP_<status>, CONNECTION, TLS, REDIRECTED,
    BAD_RESPONSE, EMPTY). It carries nothing else."""

    def __init__(self, code):
        super().__init__(code)
        self.code = code


def has_key():
    return bool(os.environ.get(KEY_ENV, "").strip())


def _key():
    key = os.environ.get(KEY_ENV, "").strip()
    if not key or not KEY_SHAPE.fullmatch(key):
        del key
        raise Failed("NO_KEY")
    return key


def _retry_after(headers, n):
    try:
        value = float((headers or {}).get("retry-after", ""))
    except (TypeError, ValueError):
        value = None
    if value is None or math.isnan(value) or value < 0:
        return 5 * n
    return min(value, RETRY_AFTER_CAP)


def _call(data, urlopen):
    """One attempt, every outcome as plain values: (redirected, body, status, headers, failure). Raises nothing but
    Failed("NO_KEY"), so no frame holding the keyed request outlives it in a traceback."""
    request = urllib.request.Request(URL, data=data, method="POST",
                                     headers={"content-type": "application/json", "user-agent": "argus-claims",
                                              "x-title": "Argus Claims breaker"})
    request.add_unredirected_header("authorization", "Bearer " + _key())
    body = status = headers = failure = None
    try:
        if urlopen is not None:
            response = urlopen(request, timeout=TIMEOUT)
        else:
            response = urllib.request.urlopen(request, timeout=TIMEOUT, context=ssl.create_default_context())
        with response:
            status = getattr(response, "status", 200)
            body = response.read(MAX_BODY + 1)
    except urllib.error.HTTPError as e:
        status, headers = e.code, e.headers
        try:
            e.read(64 * 1024)
        except Exception:  # noqa: BLE001 - the status decides
            pass
        finally:
            e.close()
    except (urllib.error.URLError, OSError, http.client.HTTPException) as e:
        tls = isinstance(e, ssl.SSLError) or isinstance(getattr(e, "reason", None), ssl.SSLError)
        failure = "TLS" if tls else "CONNECTION"
    except ValueError:
        failure = "BAD_RESPONSE"
    redirected = hasattr(request, "redirect_dict")
    del request
    return redirected, body, status, headers, failure


def complete(model, system, user, *, urlopen=None, sleep=time.sleep):
    """The model's answer to one system + user message, with the model that served it and what it cost."""
    _key()  # NO_KEY before anything touches the network
    data = json.dumps({"model": model, "messages": [{"role": "system", "content": system},
                                                    {"role": "user", "content": user}],
                       "response_format": {"type": "json_object"}, "usage": {"include": True},
                       "reasoning": {"effort": "high"}, "max_tokens": MAX_TOKENS}, ensure_ascii=True).encode("ascii")
    rate = server = 0
    while True:
        redirected, body, status, headers, failure = _call(data, urlopen)
        wait = None
        if redirected:
            raise Failed("REDIRECTED")
        if failure == "CONNECTION" and server < len(SERVER_WAITS):
            wait, server = SERVER_WAITS[server], server + 1
        elif failure:
            raise Failed(failure)
        elif status in (401, 403):
            raise Failed("KEY_REJECTED")
        elif status == 429 and rate < RATE_RETRIES:
            rate += 1
            wait = _retry_after(headers, rate)
        elif isinstance(status, int) and 500 <= status <= 599 and server < len(SERVER_WAITS):
            wait, server = SERVER_WAITS[server], server + 1
        elif status != 200 or body is None:
            raise Failed(f"HTTP_{status}")
        if wait is None:
            break
        sleep(wait)
    if len(body) > MAX_BODY:
        raise Failed("BAD_RESPONSE")
    try:
        answer = JL.loads(body)
        content = answer["choices"][0]["message"]["content"]
    except (ValueError, KeyError, IndexError, TypeError, RecursionError):
        raise Failed("BAD_RESPONSE") from None
    if not isinstance(content, str) or not content.strip():
        raise Failed("EMPTY")
    usage = answer.get("usage") if isinstance(answer.get("usage"), dict) else {}
    cost = usage.get("cost")
    return {"content": content, "model": answer.get("model") if isinstance(answer.get("model"), str) else model,
            "cost_usd": cost if isinstance(cost, (int, float)) and not isinstance(cost, bool) else None,
            "usage": {k: usage.get(k) for k in ("prompt_tokens", "completion_tokens") if isinstance(usage.get(k), int)}}
