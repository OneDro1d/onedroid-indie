# SPDX-License-Identifier: Apache-2.0
"""One batch's conversation with the grader ("slice 3a, one batch's conversation").

    grade_batch(kind, batch, *, transport, tools, corpus, claims, blocks, publisher, domain, unit, attempt=1,
                model=, effort=, max_tokens=, on_started=None) -> BatchResult

The model is reached only through `transport.send(body, betas, on_event=None) -> final message` (slice 3c chooses the
transport; tests use a fake). Turn 1 is grade_request.body; every later request appends the model's message as returned
(after a refusal fallback, the declining model's non-text blocks before the final fallback block are dropped, as the API
requires) and one user message, so the cached prefix never changes. Tool calls run through grade_tools.Tools. An answer
is checked by VR-04 (pass_rows.errors) and then by G3's own code (gates) on a new snapshot; a failing answer gets one
follow-up naming the problems by claim id, field and index and G3's code, never the model's text. A VR-04-clean answer
is never thrown away: G3-only failures keep the rows for the gates to report (S-36), and a follow-up that fails keeps the
earlier clean answer. Only when no VR-04-clean answer exists does VR-04 failing after the follow-up end the batch
PASS_INCOMPLETE. No row is ever defaulted or edited. Records follow usage.iterations, so a fallback's attempts are all
priced and the serving model is named. Whatever escapes carries the records as `exc.calls`. Nothing here writes files.
Stdlib only.
"""
import dataclasses
import hashlib
import json
import logging
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import gates as G  # noqa: E402
import grade_request as R  # noqa: E402
import pass_rows as P  # noqa: E402

LOG = logging.getLogger("argus_claims.grade_loop")
TURNS, FOLLOW_UP_TURNS, TOOL_CALLS = 6, 2, 15
LAST_TURN = "Last turn: answer now, with every row. Tools are not run after this."
NO_TOOLS_LEFT = "no tool calls left for this batch: answer from what you have"
FOLLOW_UP = "Your answer has these problems. Answer again with every row of the batch, fixed:"
NOT_JSON = "the answer isn't valid JSON"
REF_CODES = frozenset({"not-structured", "bad-form", "unreadable", "no-such-file", "no-such-line", "no-quote",
                       "quote-not-at-lines", "no-such-key", "quote-not-in-value", "url-not-fetched", "status-differs",
                       "body-not-stored", "body-hash-differs", "quote-not-in-body"})  # gates.Snapshot.check_ref's
ROW_CODES = frozenset({"no-confidence", "one-sided", "quote-not-unique", "restated"})  # its row rules'
SIDE_CODES = ("no-quote", "quote-not-unique")  # reported after a side's ref
PRICES = {  # US$ per million tokens; cache writes are 5-minute (1.25x input). Checked 5 Nov 2026.
    "claude-opus-5-5": {"input": 4.0, "cache_write": 5.0, "cache_read": 0.2, "output": 20.0},
    "claude-opus-5": {"input": 5.0, "cache_write": 6.25, "cache_read": 0.5, "output": 25.0},  # Opus 5.5's fallback
    "claude-opus-4-8": {"input": 5.0, "cache_write": 6.25, "cache_read": 0.5, "output": 25.0},  # targets
}
USAGE = (("input_tokens", "input_tokens", "input"), ("cache_read_tokens", "cache_read_input_tokens", "cache_read"),
         ("cache_write_tokens", "cache_creation_input_tokens", "cache_write"), ("output_tokens", "output_tokens", "output"))
SAMPLE = ([("C-000", '{"id": "C-000", "claim": "A sample claim."}')], {"C-000": "### C-000"})  # the batch framing


class KeyMissing(Exception):
    """No model key: the run fails MODEL_KEY_MISSING."""


KEY_UNUSABLE = "ANTHROPIC_API_KEY isn't one printable ASCII token"  # KeyMissing's sentence for a key that's set but
# can't go in a header (3c-3); the run reports it as such, and no other KeyMissing text is ever passed on


class KeyRejected(Exception):
    """The API refused the key (401, 403): the run fails MODEL_KEY_REJECTED."""


class TransportError(Exception):
    """A request that failed after the transport's own retries; `code` names it, never a body or the key."""

    def __init__(self, code):
        super().__init__(code)
        self.code = code


@dataclasses.dataclass
class BatchResult:
    status: str  # ok, incomplete, refused, split, error
    code: str = None  # on incomplete and error
    rows: list = None  # on ok only, as the model wrote them
    g3: dict = dataclasses.field(default_factory=dict)  # {id: [line]} for kept rows G3 still fails
    calls: list = dataclasses.field(default_factory=list)  # one record per model call
    messages: list = dataclasses.field(default_factory=list)  # the conversation, for the private record


def prompt_sha256(kind, effort):
    """The pass's prompt version: the preamble, its rules before the publisher and domain are filled, the tools, the
    answer schema, the effort and a sample batch's framing. The same across batches and runs: G4's flip rate is stored
    under it."""
    template = R.prompt_text(kind)  # through the loader, so it reads the same from inside the .pyz (3c-12)
    version = {"preamble": R.preamble(), "rules": template.replace("{{GRADE_SENTENCE}}", R.H.GRADE_SENTENCE),
               "tools": R.tools(), "schema": R.answer_schema(), "effort": effort, "batch": R.batch_text(*SAMPLE)}
    data = json.dumps(version, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    return hashlib.sha256(data.encode("utf-8")).hexdigest()


def _price(model):
    """The model's prices; one not in the table (or none named) pays the table's highest, so spend is never
    under-counted."""
    if isinstance(model, str) and model in PRICES:
        return PRICES[model]
    return {key: max(p[key] for p in PRICES.values()) for key in ("input", "cache_write", "cache_read", "output")}


def _count(value):
    return value if isinstance(value, (int, float)) and not isinstance(value, bool) else 0


def _attempt_cost(model, usage):
    price = _price(model)
    return sum(_count(usage.get(field)) * price[key] for _column, field, key in USAGE) / 1e6


def _served(response, usage):
    """The model that produced the message: the last attempt in usage.iterations, else the last fallback block's
    `to`, else `model` (on a stream, message_start names the requested model even when a fallback served)."""
    attempts = usage.get("iterations")
    if isinstance(attempts, list) and attempts and isinstance(attempts[-1], dict) \
            and isinstance(attempts[-1].get("model"), str):
        return attempts[-1]["model"]
    content = response.get("content") if isinstance(response.get("content"), list) else []
    for block in reversed(content):
        if isinstance(block, dict) and block.get("type") == "fallback":
            to = block.get("to")
            if isinstance(to, dict) and isinstance(to.get("model"), str):
                return to["model"]
            break
    return response.get("model")


def _ran(attempt, requested, served):
    """The model one usage.iterations entry was billed at: the one it names, else the request's own model for a
    `message` attempt and the served model for any other (a fallback's). The live API names none (S-2, F-S2-1)."""
    model = attempt.get("model")
    if isinstance(model, str):
        return model
    return requested if attempt.get("type") == "message" else served


class _Calls:
    def __init__(self, kind, unit, attempt, model, sha):
        self.base = {"pass": kind, "unit": unit, "attempt": attempt, "model_requested": model, "prompt_sha256": sha}
        self.rows = []

    def add(self, turn, response, status):
        rec = dict(self.base, turn=turn, status=status, model_served=None, request_id=None, stop_reason=None,
                   latency_ms=None, cost_usd=0)
        for column, _field, _price_key in USAGE:
            rec[column] = None
        if response is not None:
            usage = response.get("usage") if isinstance(response.get("usage"), dict) else {}
            served = _served(response, usage)
            rec.update(model_served=served, request_id=response.get("request_id"),
                       stop_reason=response.get("stop_reason"), latency_ms=response.get("latency_ms"))
            for column, field, _price_key in USAGE:
                rec[column] = usage.get(field)  # the serving attempt's own counts
            attempts = usage.get("iterations")
            if isinstance(attempts, list) and attempts:  # every attempt is billed, at its own model's prices
                rec["cost_usd"] = sum(_attempt_cost(_ran(a, self.base["model_requested"], served), a)
                                      for a in attempts if isinstance(a, dict))
            else:
                rec["cost_usd"] = _attempt_cost(served, usage)
        self.rows.append(rec)


def _echo(content):
    """The model's message as it goes back: after a refusal fallback, only text and fallback blocks stay before the
    final fallback block (the declining model's thinking and tool calls are dropped); the rest is kept as returned."""
    content = [b for b in content if not _empty_text(b)]  # the API refuses a text block with no text (minLength 1)
    marks = [i for i, b in enumerate(content) if isinstance(b, dict) and b.get("type") == "fallback"]
    if not marks:
        return content
    return [b for i, b in enumerate(content)
            if i >= marks[-1] or (isinstance(b, dict) and b.get("type") in ("text", "fallback"))]


def _empty_text(block):
    """A text block with no text: a declining model's just-opened block can close empty."""
    return isinstance(block, dict) and block.get("type") == "text" and not (
        isinstance(block.get("text"), str) and block["text"])


def _inputs(kind, batch, claims):
    if kind not in R.KINDS:
        raise ValueError("kind must be prove or disprove")
    if not isinstance(batch, (list, tuple)) or not batch:
        raise ValueError("a batch holds at least one claim")
    if not isinstance(claims, (list, tuple)) or not all(isinstance(c, (list, tuple)) and len(c) == 2 for c in claims):
        raise ValueError("claims must be the batch's (id, claims.jsonl line) pairs")
    if [c[0] for c in claims] != list(batch):
        raise ValueError("claims must be the batch's (id, claims.jsonl line) pairs, in batch order")
    texts = P._claim_texts(claims)  # VR-04's own reading of each claim's text
    if texts is None:
        raise ValueError("claims must be the batch's (id, claims.jsonl line) pairs")
    return texts


def _answer(content):
    text = "".join(b.get("text") or "" for b in content if isinstance(b, dict) and b.get("type") == "text")
    try:
        return JL.loads(text), True
    except (ValueError, RecursionError):
        return None, False


def _check_quietly(snap, item):
    try:
        return snap.check_ref(item)
    except Exception:  # check_ref doesn't raise; a reference is model output, so never let it stop the loop
        return None


def _line(snap, rid, why, row, contradiction):
    """One G3 reason as `<id>: <place>: G3: <code>`, without the model's text: the ref it starts with becomes its place."""
    label, sep, code = why.rpartition(": ")
    if not sep:
        label, code = None, why
    place = None
    if label is not None and code in REF_CODES:
        items = [("sides", i, s) for i, s in enumerate(row.get("sides") or [])]
        items += [("refs", i, r) for i, r in enumerate(row.get("refs") or [])]
        place = next((f"{field}[{i}]" for field, i, item in items
                      if item.get("ref") == label and _check_quietly(snap, item) == code), None)
    if place is None and label is not None and code in SIDE_CODES:  # no-quote is in both sets: a side whose own
        # check_ref passes (a status-only URL) still fails G3's side rule
        place = next((f"sides[{i}]" for i, s in enumerate(row.get("sides") or []) if s.get("ref") == label), None)
    if place is None:
        place = "confidence" if code == "no-confidence" else ("sides" if contradiction else "refs")
    return f"{rid}: {place}: G3: {code if code in REF_CODES or code in ROW_CODES else 'failed'}"


def _g3(kind, snap, row, claim_text):
    rid = row["id"]
    try:
        if kind == "prove" and row["evidence"] == "artefact":
            why = G._evidence_failure(snap, claim_text, row)
            return [_line(snap, rid, why, row, False)] if why else []
        if kind == "disprove" and row["contradiction"] == "yes":
            why = G._contradiction_failure(snap, row, claim_text)
            return [_line(snap, rid, why, row, True)] if why else []
        out = []
        for i, ref in enumerate(row["refs"]):
            why = snap.check_ref(ref)
            if why:
                out.append(f"{rid}: refs[{i}]: G3: {why if why in REF_CODES else 'failed'}")
        return out
    except Exception as exc:  # never the exception text: it can carry the run's path
        LOG.warning("a G3 check raised %s on %s; reported as failed", type(exc).__name__, rid)
        return [f"{rid}: G3: failed"]


def check_answer(kind, answer, batch, claims, texts, tools):
    """(lines, g3, rows) for a parsed answer: VR-04's lines (g3 None), or G3's lines grouped by id with the rows, or
    ([], {}, rows). Both doors call it, so one answer gives the same lines through either (step 8)."""
    errors = P.errors(kind, answer, list(batch), list(claims))
    if errors:
        return errors, None, None
    g3 = _g3_lines(kind, answer["rows"], texts, tools)
    return [line for lines in g3.values() for line in lines], g3, answer["rows"]


def follow_up_text(lines):
    """The follow-up a failing answer gets: FOLLOW_UP, then one problem per line (both doors)."""
    return "\n".join([FOLLOW_UP] + lines)


def _problems(kind, content, batch, claims, texts, tools):
    """(lines, g3, rows): VR-04's lines (g3 None), or G3's lines grouped by id with the rows, or ([], {}, rows)."""
    answer, parsed = _answer(content)
    if not parsed:
        return [NOT_JSON], None, None
    return check_answer(kind, answer, batch, claims, texts, tools)


def _g3_lines(kind, rows, texts, tools):
    """{id: [line]} for VR-04-clean rows, on a new snapshot: this batch's fetches so far count."""
    snap = G.Snapshot(tools.root, tools.rules)
    g3 = {}
    for row in rows:
        lines = _g3(kind, snap, row, texts[row["id"]])
        if lines:
            g3[row["id"]] = lines
    return g3


def _tool_results(content, tools, used):
    results = []
    for block in content:
        if not isinstance(block, dict) or block.get("type") != "tool_use":
            continue
        if used >= TOOL_CALLS:
            results.append({"type": "tool_result", "tool_use_id": block.get("id"), "content": NO_TOOLS_LEFT,
                            "is_error": True})
            continue
        used += 1
        results.append({"type": "tool_result", "tool_use_id": block.get("id"),
                        "content": tools.run(block.get("name"), block.get("input"))})
    return results, used


def grade_batch(kind, batch, *, transport, tools, corpus, claims, blocks, publisher, domain, unit, attempt=1,
                model=R.MODEL, effort=R.EFFORT, max_tokens=R.MAX_TOKENS, on_started=None):
    texts = _inputs(kind, batch, claims)
    body = R.body(kind, corpus, R.batch_text(claims, blocks), publisher, domain, model, effort, max_tokens)
    calls = _Calls(kind, unit, attempt, model, prompt_sha256(kind, effort))
    try:
        return _converse(kind, batch, claims, texts, tools, transport, body, calls, on_started)
    except BaseException as exc:  # whatever escapes carries what was billed, so 3b can store it
        try:
            exc.calls = calls.rows
        except Exception:  # an exception type that takes no attributes
            pass
        raise


def _converse(kind, batch, claims, texts, tools, transport, body, calls, on_started):
    turn, limit, used, followed_up = 0, TURNS, 0, False
    kept = None  # (rows, record index) of a VR-04-clean answer that got the follow-up: never thrown away

    def result(status, code=None, rows=None, g3=None, last=None):
        messages = body["messages"] + ([last] if last else [])
        if status != "ok" and kept is not None:  # the kept answer is the batch's: its G3 lines as they stand now,
            rows, index = kept  # and its call is the one whose answer was accepted
            status, code, g3 = "ok", None, _g3_lines(kind, rows, texts, tools)
            calls.rows[index]["status"] = "ok"
        return BatchResult(status, code, rows, g3 or {}, calls.rows, messages)

    while True:
        turn += 1
        try:
            response = transport.send(body, list(R.BETAS), on_event=on_started if turn == 1 else None)
        except TransportError as exc:
            calls.add(turn, None, "error")
            return result("error", exc.code)
        except BaseException:
            calls.add(turn, None, "error")
            raise
        stop = response.get("stop_reason")
        content = response.get("content") if isinstance(response.get("content"), list) else []
        echoed = _echo(content)
        assistant = {"role": "assistant", "content": echoed}
        if stop == "tool_use":
            if not any(isinstance(b, dict) and b.get("type") == "tool_use" for b in echoed):
                calls.add(turn, response, "error")  # a tool turn that asks for nothing can't be answered
                return result("error", "STOP_REASON", last=assistant)
            calls.add(turn, response, "ok")
            if turn >= limit:  # nothing is run for a call whose results would never be sent
                return result("incomplete", "TURN_LIMIT", last=assistant)
            results, used = _tool_results(echoed, tools, used)
            if turn + 1 == limit:
                results.append({"type": "text", "text": LAST_TURN})
            body = dict(body, messages=body["messages"] + [assistant, {"role": "user", "content": results}])
            continue
        if stop == "end_turn":
            if not any(isinstance(b, dict) and b.get("type") != "fallback" for b in echoed):
                calls.add(turn, response, "error")  # nothing but audit markers: an empty message can't be sent back
                return result("error", "EMPTY_ANSWER")
            lines, g3, rows = _problems(kind, echoed, batch, claims, texts, tools)
            if not lines:
                calls.add(turn, response, "ok")
                return result("ok", rows=rows, last=assistant)
            if g3 is not None and not followed_up:
                kept = (rows, len(calls.rows))  # the index its record is about to take
            elif g3 is not None:  # VR-04 clean after the follow-up: G3's failures are the gates' to report (S-36)
                calls.add(turn, response, "ok")
                kept = None
                return result("ok", rows=rows, g3=g3, last=assistant)
            if not followed_up:
                calls.add(turn, response, "invalid")
                followed_up, limit = True, turn + FOLLOW_UP_TURNS
                ask = {"role": "user", "content": [{"type": "text", "text": follow_up_text(lines)}]}
                body = dict(body, messages=body["messages"] + [assistant, ask])
                continue
            calls.add(turn, response, "invalid")
            return result("incomplete", "PASS_INCOMPLETE", last=assistant)
        if stop == "refusal":
            calls.add(turn, response, "refused")
            return result("refused", last=assistant)
        calls.add(turn, response, "error")
        if stop == "max_tokens":
            return result("split", last=assistant)
        return result("error", "STOP_REASON", last=assistant)
