# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/grade_run.py: a whole run's grading ("slice 3b, the run"). A fake transport plays
the API, answering each request by the pass and the claim ids it carries, since units run in parallel. The oracles are
the run folder's files and slice 3a's own checks."""
import collections
import copy
import hashlib
import importlib.util
import itertools
import json
import os
import pathlib
import re
import tempfile
import threading
import time
import unittest
from unittest import mock

try:
    import fcntl
except ImportError:  # pragma: no cover
    fcntl = None

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)


def load(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, f"{name}.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


RUN = load("grade_run")
LOOP, R = RUN.LOOP, RUN.R  # the modules grade_run itself uses, so exceptions and rules are the same objects

PAGE = b"<html><body><p>We build houses.</p>\n<p>Since 1990.</p></body></html>\n"
HOSTS = ["acme.example"]
USAGE = {"input_tokens": 1000, "cache_read_input_tokens": 200000, "cache_creation_input_tokens": 5000,
         "output_tokens": 3000}
CALL_COST = (1000 * 4.0 + 200000 * 0.2 + 5000 * 5.0 + 3000 * 20.0) / 1e6  # one call at claude-opus-5-5's prices
RECORD_KEYS = {"pass", "unit", "attempt", "turn", "model_requested", "model_served", "request_id", "input_tokens",
               "cache_read_tokens", "cache_write_tokens", "output_tokens", "cost_usd", "stop_reason", "latency_ms",
               "prompt_sha256", "status", "run_id", "created_at"}
IDS = itertools.count(1)
ORDER = re.compile(r"in this order: ((?:C-\d+)(?:, C-\d+)*)")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def cid(n):
    return f"C-{n:03d}"


def prove_row(i, note="Nothing found."):
    return {"id": i, "evidence": "none", "uncovered": [], "refs": [], "note": note}


def disprove_row(i):
    return {"id": i, "contradiction": "unverifiable", "refs": [], "note": "Can't tell."}


def g3_row(i):  # VR-04-clean, but G3 fails it: the quote isn't at that line
    return {"id": i, "evidence": "artefact", "uncovered": [], "refs": [{"ref": "sources/page.html#L2", "quote": "We build houses."}],
            "note": "The page says so."}


def message(content, stop, model="claude-opus-5-5"):
    return {"id": f"msg_{next(IDS)}", "type": "message", "role": "assistant", "model": model, "content": content,
            "stop_reason": stop, "usage": dict(USAGE), "request_id": f"req_{next(IDS)}", "latency_ms": 10}


def answer(rows, model="claude-opus-5-5"):
    return message([{"type": "text", "text": json.dumps({"rows": rows}, ensure_ascii=False)}], "end_turn", model)


def good(kind, ids, model="claude-opus-5-5"):
    return answer([prove_row(i) if kind == "prove" else disprove_row(i) for i in ids], model)


def parse(body):
    kind = "prove" if body["messages"][1]["content"] == R.rules("prove", "Acme", "acme.example") else "disprove"
    text = body["messages"][0]["content"][1]["text"]
    return kind, tuple(ORDER.search(text).group(1).split(", "))


class NoEvent:
    """A step that raises before the first streamed event."""

    def __init__(self, exc):
        self.exc = exc


class Late:
    """A step whose first event the test watches. With `flag`, the flag is set just before on_event. Without it, the
    call stays open after on_event until another send begins (2 s at most), and the transport records whether one did
    (`others_during_first`): the fan-out starts on the event, not when the first unit ends."""

    def __init__(self, response, flag=None):
        self.response, self.flag = response, flag


class Hold:
    """A step that calls on_event, then stays open until `until` is set (5 s at most)."""

    def __init__(self, response, until):
        self.response, self.until = response, until


class RunTransport:
    """Answers each request through behave(kind, ids, n, body), n counting earlier sends of that (kind, ids). Calls
    on_event before answering, unless the step is NoEvent. Records what was sent and how many calls were in flight."""

    def __init__(self, behave=None, hold=0.0, on_enter=None):
        self.behave = behave or (lambda kind, ids, n, body: good(kind, ids))
        self.hold, self.on_enter = hold, on_enter
        self.lock = threading.Lock()
        self.sent, self.n = [], collections.Counter()
        self.active, self.max_active, self.max_total = collections.Counter(), collections.Counter(), 0
        self.others_during_first = False
        self.counted, self.count = [], 1000  # 3c-10: count_tokens is a required method of every transport

    def count_tokens(self, body):
        with self.lock:
            self.counted.append((copy.deepcopy(body), len(self.sent)))
        if isinstance(self.count, BaseException):
            raise self.count
        return self.count

    def send(self, body, betas, on_event=None):
        kind, ids = parse(body)
        with self.lock:
            n = self.n[(kind, ids)]
            self.n[(kind, ids)] += 1
            self.sent.append((kind, ids, body["model"], body["output_config"].get("effort")))
            self.active[kind] += 1
            self.max_active[kind] = max(self.max_active[kind], self.active[kind])
            self.max_total = max(self.max_total, sum(self.active.values()))
            index = len(self.sent) - 1
        try:
            if self.on_enter:
                self.on_enter(self, index, kind, ids)
            step = self.behave(kind, ids, n, copy.deepcopy(body))
            if isinstance(step, NoEvent):
                raise step.exc
            if isinstance(step, Late) and step.flag is not None:
                step.flag.set()
            if on_event is not None:
                on_event()
            if isinstance(step, Late):
                if step.flag is None:
                    deadline = time.time() + 0.5  # the fan-out starts on the event's notify, not the loop's 1 s wait
                    while time.time() < deadline and len(self.sent) <= index + 1:
                        time.sleep(0.01)
                    self.others_during_first = len(self.sent) > index + 1
                step = step.response
            if isinstance(step, Hold):
                step.until.wait(5)
                step = step.response
            if self.hold:
                time.sleep(self.hold)
            if isinstance(step, BaseException):
                raise step
            return copy.deepcopy(step)
        finally:
            with self.lock:
                self.active[kind] -= 1

    def units(self, kind):
        return [ids for k, ids, _m, _e in self.sent if k == kind]


class FakeFetcher:
    def __init__(self):
        self.calls = []

    def get(self, url, **kw):
        self.calls.append(url)
        return {"url": url, "final_url": url, "status": 404, "body": b"not here", "content_type": "text/html",
                "headers": {}}


class Fixture(unittest.TestCase):
    N = 31  # b001 (C-001..C-015), b002 (C-016..C-030), b003 (C-031)

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = pathlib.Path(tmp.name)
        self.make(self.N)

    def make(self, n, models=None):
        run = self.dir
        (run / "sources").mkdir(exist_ok=True)
        (run / "sources" / "page.html").write_bytes(PAGE)
        (run / "sources.sha256").write_text(f"{sha(PAGE)}  sources/page.html\n", encoding="utf-8")
        meta = {"run_id": "r-1", "publisher": "Acme", "domain": "acme.example", "hosts": HOSTS, "exclusions": []}
        if models is not None:
            meta["models"] = models
        (run / "run.json").write_text(json.dumps(meta), encoding="utf-8")
        (run / "repo").mkdir(exist_ok=True)
        (run / "repo" / "README.md").write_bytes(b"# Acme\n\nWe build houses.\n")
        rows = [{"id": cid(i), "claim": f"Acme claim number {i}.",
                 "sources": [{"url": "https://acme.example/", "locator": "sources/page.html L1"}]}
                for i in range(1, n + 1)]
        (run / "claims.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
        (run / "checks.jsonl").write_text("".join(json.dumps({"id": r["id"], "types": [], "checks": []}) + "\n"
                                                  for r in rows), encoding="utf-8")
        self.ids = [r["id"] for r in rows]

    def go(self, transport=None, budget=100.0, **kw):
        self.transport = transport or RunTransport()
        kw.setdefault("fetcher", FakeFetcher())
        return RUN.grade_run(self.dir, transport=self.transport, budget_usd=budget, **kw)

    def ledger(self, kind, unit):
        return json.loads((self.dir / "grade" / kind / f"{unit}.json").read_text(encoding="utf-8"))

    def put_ledger(self, kind, unit, data):
        folder = self.dir / "grade" / kind
        folder.mkdir(parents=True, exist_ok=True)
        (folder / f"{unit}.json").write_text(json.dumps(data), encoding="utf-8")

    def calls(self):
        path = self.dir / "model-calls.jsonl"
        if not path.exists():
            return []
        return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()]

    def jsonl(self, name):
        return [json.loads(line) for line in (self.dir / name).read_text(encoding="utf-8").splitlines()]

    def assertNoPassFiles(self):
        self.assertFalse((self.dir / "prove.jsonl").exists())
        self.assertFalse((self.dir / "disprove.jsonl").exists())


def ids_of(first, last):
    return tuple(cid(i) for i in range(first, last + 1))


B1, B2, B3 = ids_of(1, 15), ids_of(16, 30), ids_of(31, 31)


class Done(Fixture):
    def test_a_clean_run_writes_both_pass_files_in_claims_order(self):
        out = self.go()
        self.assertEqual((out.status, out.code), ("done", None))
        self.assertEqual(self.jsonl("prove.jsonl"), [prove_row(i) for i in self.ids])
        self.assertEqual(self.jsonl("disprove.jsonl"), [disprove_row(i) for i in self.ids])

    def test_units_are_batches_of_15_named_b001_on(self):
        self.go()
        for kind in ("prove", "disprove"):
            self.assertEqual(sorted(self.transport.units(kind)), sorted([B1, B2, B3]))
            for unit, ids in (("b001", B1), ("b002", B2), ("b003", B3)):
                self.assertEqual(self.ledger(kind, unit)["ids"], list(ids))

    def test_rows_are_written_exactly_as_the_model_wrote_them(self):
        note = "Rien trouvé — nothing."

        def behave(kind, ids, n, body):
            return answer([prove_row(i, note) for i in ids]) if kind == "prove" else good(kind, ids)
        self.go(RunTransport(behave))
        text = (self.dir / "prove.jsonl").read_text(encoding="utf-8")
        self.assertIn(note, text)  # UTF-8, no ASCII escaping
        self.assertEqual(len(text.splitlines()), self.N)

    def test_a_finished_run_sends_nothing_and_writes_the_same_files(self):
        self.go()
        before = {n: (self.dir / n).read_bytes() for n in ("prove.jsonl", "disprove.jsonl", "model-calls.jsonl")}
        out = self.go()
        self.assertEqual(out.status, "done")
        self.assertEqual(self.transport.sent, [])
        for n, data in before.items():
            self.assertEqual((self.dir / n).read_bytes(), data, n)

    def test_the_outcome_counts(self):
        def behave(kind, ids, n, body):
            if kind == "prove" and ids == B3:
                return answer([g3_row(i) for i in ids])
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual(out.counts["prove"], {"units_done": 3, "g3_rows": 1, "attempts": 3})
        self.assertEqual(out.counts["disprove"], {"units_done": 3, "g3_rows": 0, "attempts": 3})
        self.assertEqual(self.ledger("prove", "b003")["g3"], {"C-031": ["C-031: refs[0]: G3: quote-not-at-lines"]})

    def test_models_come_from_run_json_with_3a_defaults(self):
        self.make(self.N, models={"disprove": {"model": "claude-sonnet-5-5", "effort": "medium"}})
        self.go()
        got = {(k, m, e) for k, _ids, m, e in self.transport.sent}
        self.assertEqual(got, {("prove", "claude-opus-5-5", "high"), ("disprove", "claude-sonnet-5-5", "medium")})

    def test_spent_is_the_sum_of_the_call_costs(self):
        out = self.go()
        self.assertAlmostEqual(out.spent_usd, 6 * CALL_COST, places=9)
        self.assertAlmostEqual(sum(c["cost_usd"] for c in self.calls()), 6 * CALL_COST, places=9)


class Ledger(Fixture):
    def test_shape_after_an_accepted_attempt(self):
        self.go()
        got = self.ledger("prove", "b001")
        self.assertEqual(got["unit"], "b001")
        self.assertEqual(got["attempts"], [{"attempt": 1, "outcome": "ok"}])
        self.assertEqual(got["rows"], [prove_row(i) for i in B1])
        self.assertEqual(set(got) - {"g3"}, {"unit", "ids", "attempts", "rows"})

    def test_an_attempt_is_entered_started_before_its_first_call(self):
        seen = {}

        def on_enter(t, index, kind, ids):
            if kind == "disprove" and ids == B2:
                seen["ledger"] = self.ledger("disprove", "b002")
        self.go(RunTransport(on_enter=on_enter))
        self.assertEqual(seen["ledger"]["attempts"], [{"attempt": 1, "outcome": "started"}])
        self.assertNotIn("rows", seen["ledger"])

    def test_a_unit_with_rows_is_never_sent_again(self):
        stored = [prove_row(i, "stored earlier") for i in B1]
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1),
                                          "attempts": [{"attempt": 1, "outcome": "ok"}], "rows": stored})
        out = self.go()
        self.assertEqual(out.status, "done")
        self.assertNotIn(B1, self.transport.units("prove"))
        self.assertEqual(self.jsonl("prove.jsonl")[:15], stored)

    def test_attempt_numbers_continue_from_the_ledger(self):
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(B2), "attempts": [
            {"attempt": 1, "outcome": "error", "code": "MODEL_UNAVAILABLE"}, {"attempt": 2, "outcome": "started"}]})
        self.go()
        self.assertEqual({c["attempt"] for c in self.calls() if c["pass"] == "prove" and c["unit"] == "b002"}, {3})
        self.assertEqual(self.ledger("prove", "b002")["attempts"][-1], {"attempt": 3, "outcome": "ok"})

    def test_a_started_attempt_counts_toward_no_limit(self):
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1), "attempts": [
            {"attempt": 1, "outcome": "refused"}, {"attempt": 2, "outcome": "started"}]})

        def behave(kind, ids, n, body):  # refused once more: that is the second refusal, so the run fails
            return message([{"type": "text", "text": "no"}], "refusal") if (kind, ids) == ("prove", B1) else \
                good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))

    def test_a_started_attempt_alone_is_not_a_refusal(self):
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1),
                                          "attempts": [{"attempt": 1, "outcome": "started"}]})

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1) and n == 0:
                return message([{"type": "text", "text": "no"}], "refusal")
            return good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave)).status, "done")

    def test_a_ledger_holding_the_ending_that_fails_the_run_fails_it_before_sending(self):  # review 12 #02
        cases = (
            ("b002", B2, [{"attempt": 1, "outcome": "refused"}, {"attempt": 2, "outcome": "refused"}],
             "prove b002 (C-016 to C-030): refused twice"),
            ("b002", B2, [{"attempt": 1, "outcome": "incomplete", "code": "PASS_INCOMPLETE"}],
             "prove b002 (C-016 to C-030): VR-04 after the retry"),
            ("b002", B2, [{"attempt": 1, "outcome": "incomplete", "code": "TURN_LIMIT"}],
             "prove b002 (C-016 to C-030): over its turn limit"),
            ("b002", B2, [{"attempt": 1, "outcome": "error", "code": "STOP_REASON"},
                          {"attempt": 2, "outcome": "error", "code": "EMPTY_ANSWER"}],
             "prove b002 (C-016 to C-030): EMPTY_ANSWER on a second attempt"),
            ("b003", B3, [{"attempt": 1, "outcome": "split"}], "prove b003 (C-031): cut off at max_tokens with one claim"),
        )
        for unit, ids, attempts, detail in cases:
            with self.subTest(detail=detail):
                self.setUp()
                self.put_ledger("prove", unit, {"unit": unit, "ids": list(ids), "attempts": attempts})
                out = self.go()
                self.assertEqual((out.status, out.code, out.detail), ("failed", "PASS_INCOMPLETE", detail))
                self.assertEqual(self.transport.sent, [])
                self.assertNoPassFiles()

    def test_a_split_saved_without_its_halves_is_split_on_resume(self):  # concern C1, a ledger an older stage left
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1),
                                          "attempts": [{"attempt": 1, "outcome": "split"}]})
        self.assertEqual(self.go().status, "done")
        self.assertNotIn(B1, self.transport.units("prove"))
        self.assertEqual(self.ledger("prove", "b001")["into"], ["b001.1", "b001.2"])

    def test_stored_rows_must_be_the_units_rows(self):  # review 12 #03
        bad_rows = ([], [prove_row(i) for i in B2], [prove_row(i) for i in reversed(B1)], ["not a row"])
        for rows in bad_rows:
            with self.subTest(rows=str(rows)[:60]):
                self.setUp()
                self.put_ledger("disprove" if rows == [] else "prove", "b001",
                                {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "ok"}],
                                 "rows": rows})
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])
                self.assertNoPassFiles()

    def test_stored_rows_are_not_put_through_vr04_again(self):  # review 12 round 2: a stricter VR-04 in a newer
        stored = [dict(prove_row(i), evidence="maybe") for i in B1]  # toolkit mustn't poison a folder mid-run; the
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1),  # gates judge every row
                                          "attempts": [{"attempt": 1, "outcome": "ok"}], "rows": stored})
        self.assertEqual(self.go().status, "done")
        self.assertEqual(self.jsonl("prove.jsonl")[:15], stored)

    def test_hidden_files_under_grade_are_left_alone(self):  # review 12 round 2: NFS's .nfsXXXX silly-renames
        folder = self.dir / "grade" / "prove"
        folder.mkdir(parents=True)
        (folder / ".nfs000000012345").write_text("x", encoding="utf-8")
        self.assertEqual(self.go().status, "done")

    def test_every_file_under_grade_must_be_a_reachable_ledger(self):  # review 12 #08
        for name in ("b001.1.json", "b009.json", "notes.txt"):
            with self.subTest(name=name):
                self.setUp()
                folder = self.dir / "grade" / "prove"
                folder.mkdir(parents=True)
                (folder / name).write_text(json.dumps({"unit": "b001.1", "ids": list(ids_of(1, 8)),
                                                       "attempts": []}), encoding="utf-8")
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])

    def test_a_broken_ledger_raises_before_anything_is_sent(self):
        ok_rows = [prove_row(i) for i in B1]
        broken = [
            "not json", [1], {"unit": "b001", "ids": list(B2), "attempts": []},
            {"unit": "b001", "ids": list(B1), "attempts": "x"},
            {"ids": list(B1), "attempts": []}, {"unit": "b001", "attempts": []}, {"unit": "b001", "ids": list(B1)},
            {"unit": "b001", "ids": list(B1), "attempts": [], "extra": 1},
            {"unit": "b001", "ids": list(B1), "attempts": ["x"]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"outcome": "ok"}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 0, "outcome": "ok"}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "ok", "code": 5}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "ok", "why": "x"}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "done"}]},
            # (amended 26 Nov): followed_up only as true, only on an ok ending (a review of #16)
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "ok", "followed_up": False}]},
            {"unit": "b001", "ids": list(B1), "attempts": [{"attempt": 1, "outcome": "ok", "followed_up": 1}]},
            {"unit": "b001", "ids": list(B1),
             "attempts": [{"attempt": 1, "outcome": "error", "code": "LEASE_EXPIRED", "followed_up": True}]},
            {"unit": "b001", "ids": list(B1),
             "attempts": [{"attempt": 1, "outcome": "incomplete", "code": "PASS_INCOMPLETE", "followed_up": True}]},
            {"unit": "b001", "ids": list(B1), "attempts": [], "rows": ok_rows, "g3": {"C-016": ["x"]}},
            {"unit": "b001", "ids": list(B1), "attempts": [], "rows": ok_rows, "g3": {"C-001": []}},
            {"unit": "b001", "ids": list(B1), "attempts": [], "rows": ok_rows, "g3": {"C-001": [5]}},
            {"unit": "b001", "ids": list(B1), "attempts": [], "rows": ok_rows, "g3": ["C-001"]},
            {"unit": "b001", "ids": list(B1), "attempts": [], "g3": {"C-001": ["x"]}},
            {"unit": "b001", "ids": list(B1), "attempts": [], "rows": ok_rows, "into": ["b001.1", "b001.2"]},
            {"unit": "b001", "ids": list(B1), "attempts": [], "into": ["b001.x", "b001.y"]},
        ]
        for bad in broken:
            with self.subTest(bad=str(bad)[:80]):
                self.setUp()
                (self.dir / "grade" / "prove").mkdir(parents=True, exist_ok=True)
                text = bad if isinstance(bad, str) else json.dumps(bad)
                (self.dir / "grade" / "prove" / "b001.json").write_text(text, encoding="utf-8")
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])

    def test_into_on_a_one_claim_unit_is_broken(self):  # round 22
        self.put_ledger("prove", "b003", {"unit": "b003", "ids": list(B3), "attempts": [],
                                          "into": ["b003.1", "b003.2"]})
        transport = RunTransport()
        with self.assertRaises(ValueError):
            RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
        self.assertEqual(transport.sent, [])

    def test_a_key_ending_in_a_ledger_reads_back(self):  # round 22: a key error doesn't spend the unit
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(B2), "attempts": [{"attempt": 1, "outcome": "key"}]})
        self.assertEqual(self.go().status, "done")
        self.assertEqual(self.ledger("prove", "b002")["attempts"][-1], {"attempt": 2, "outcome": "ok"})

    def test_an_incomplete_ending_without_a_code_says_incomplete(self):  # round 22
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(B2),
                                          "attempts": [{"attempt": 1, "outcome": "incomplete"}]})
        out = self.go()
        self.assertEqual(out.detail, "prove b002 (C-016 to C-030): incomplete")

    def test_only_pass_folders_live_under_grade(self):  # round 22
        for make in (lambda g: (g / "notes.txt").write_text("x", encoding="utf-8"), lambda g: (g / "foo").mkdir()):
            with self.subTest():
                self.setUp()
                grade = self.dir / "grade"
                grade.mkdir()
                make(grade)
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])


class Splits(Fixture):
    def test_max_tokens_splits_a_unit_into_halves(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1):
                return message([{"type": "text", "text": "{\"rows\": ["}], "max_tokens")
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual(out.status, "done")
        units = self.transport.units("prove")
        self.assertIn(ids_of(1, 8), units)
        self.assertIn(ids_of(9, 15), units)
        self.assertEqual(self.ledger("prove", "b001")["into"], ["b001.1", "b001.2"])
        self.assertEqual(self.ledger("prove", "b001.1")["ids"], list(ids_of(1, 8)))
        self.assertEqual(self.ledger("prove", "b001.2")["attempts"], [{"attempt": 1, "outcome": "ok"}])
        self.assertEqual(self.jsonl("prove.jsonl"), [prove_row(i) for i in self.ids])
        self.assertEqual(self.go().status, "done")  # the split's ledgers read back (round 22)
        self.assertEqual(self.transport.sent, [])

    def test_a_split_leaves_the_other_passs_queued_unit_whole(self):  # QA breakage 06: "Splits are per pass."
        halves_started = threading.Event()

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("prove", ids_of(16, 23)):
                halves_started.set()  # prove b002's split is in its ledger and its first half has started

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            if (kind, ids) == ("disprove", B1):  # holds disprove's only slot, so its b002 is still queued
                return Hold(good(kind, ids), halves_started)
            return good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter), in_flight=1)
        self.assertEqual(out.status, "done")
        self.assertTrue(halves_started.is_set())
        self.assertIn(B2, self.transport.units("disprove"))
        self.assertNotIn(ids_of(16, 23), self.transport.units("disprove"))
        self.assertEqual(sorted(p.name for p in (self.dir / "grade" / "disprove").iterdir()),
                         ["b001.json", "b002.json", "b003.json"])

    def test_a_split_of_a_split(self):
        def behave(kind, ids, n, body):
            if kind == "prove" and ids in (B1, ids_of(1, 8)):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            return good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave)).status, "done")
        self.assertEqual(self.ledger("prove", "b001.1")["into"], ["b001.1.1", "b001.1.2"])
        self.assertEqual(self.ledger("prove", "b001.1.2")["ids"], list(ids_of(5, 8)))

    def test_a_unit_over_its_turn_limit_is_split_until_its_halves_fit(self):
        # A grader with too much to check runs out of turns before it answers. The unit is halved, as a max_tokens
        # cut-off halves it, down to units its grader can finish: here any unit over 4 claims never answers.
        ask = message([{"type": "tool_use", "id": "t", "name": "repo_read",
                        "input": {"path": "README.md", "from": 1, "to": 2}}], "tool_use")

        def behave(kind, ids, n, body):
            return ask if len(ids) > 4 else good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual(out.status, "done")
        self.assertEqual(self.ledger("prove", "b001")["attempts"],
                         [{"attempt": 1, "outcome": "split", "code": "TURN_LIMIT"}])
        self.assertEqual(self.ledger("prove", "b001")["into"], ["b001.1", "b001.2"])
        self.assertEqual(self.ledger("prove", "b001.1")["into"], ["b001.1.1", "b001.1.2"])  # 8 claims: halved again
        self.assertEqual(self.ledger("prove", "b001.1.1")["ids"], list(ids_of(1, 4)))
        self.assertEqual(self.ledger("prove", "b001.1.1")["attempts"], [{"attempt": 1, "outcome": "ok"}])
        self.assertEqual(self.ledger("prove", "b003")["attempts"], [{"attempt": 1, "outcome": "ok"}])  # 1 claim fits
        # every claim graded once, in claim order, and no answer came from a unit over 4 claims
        self.assertEqual(self.jsonl("prove.jsonl"), [prove_row(i) for i in self.ids])
        self.assertEqual(self.jsonl("disprove.jsonl"), [disprove_row(i) for i in self.ids])
        for path in (self.dir / "grade").rglob("*.json"):
            ledger = json.loads(path.read_text(encoding="utf-8"))
            if "rows" in ledger:
                self.assertLessEqual(len(ledger["ids"]), 4, path.name)

    def test_a_one_claim_unit_cut_off_fails_the_run(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B3):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertTrue(out.detail.startswith("prove b003 (C-031)"), out.detail)
        self.assertNoPassFiles()

    def test_resume_works_through_the_halves(self):
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(B1),
                                          "attempts": [{"attempt": 1, "outcome": "split"}],
                                          "into": ["b001.1", "b001.2"]})
        self.put_ledger("prove", "b001.1", {"unit": "b001.1", "ids": list(ids_of(1, 8)),
                                            "attempts": [{"attempt": 1, "outcome": "ok"}],
                                            "rows": [prove_row(i) for i in ids_of(1, 8)]})
        self.assertEqual(self.go().status, "done")
        units = self.transport.units("prove")
        self.assertNotIn(B1, units)
        self.assertNotIn(ids_of(1, 8), units)
        self.assertIn(ids_of(9, 15), units)


def refusal():
    return message([{"type": "text", "text": "I can't help with that."}], "refusal")


class Endings(Fixture):
    def run_with(self, target, steps, **kw):
        """The unit `target` (kind, ids) gets steps[n] on its n-th send (good once they run out)."""
        def behave(kind, ids, n, body):
            if (kind, ids) == target and n < len(steps):
                return steps[n]
            return good(kind, ids)
        return self.go(RunTransport(behave), **kw)

    def test_refused_once_then_answered(self):
        out = self.run_with(("prove", B2), [refusal()])
        self.assertEqual(out.status, "done")
        self.assertEqual([a["outcome"] for a in self.ledger("prove", "b002")["attempts"]], ["refused", "ok"])
        recs = [(c["attempt"], c["status"]) for c in self.calls() if c["pass"] == "prove" and c["unit"] == "b002"]
        self.assertEqual(sorted(recs), [(1, "refused"), (2, "ok")])

    def test_refused_twice_fails_the_run(self):
        out = self.run_with(("prove", B2), [refusal(), refusal()])
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertEqual(out.detail, "prove b002 (C-016 to C-030): refused twice")
        self.assertNoPassFiles()

    def test_vr04_after_the_retry_fails_with_no_new_attempt(self):
        bad = answer([{"id": "C-016", "evidence": "maybe", "refs": [], "note": "x"}])
        out = self.run_with(("disprove", B2), [bad, bad])
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertEqual(self.transport.n[("disprove", B2)], 2)  # the follow-up was the one retry
        self.assertEqual(self.ledger("disprove", "b002")["attempts"],
                         [{"attempt": 1, "outcome": "incomplete", "code": "PASS_INCOMPLETE"}])
        self.assertTrue(out.detail.startswith("disprove b002 (C-016 to C-030): "), out.detail)

    def test_turn_limit_fails_the_run(self):
        ask = message([{"type": "tool_use", "id": "t", "name": "repo_read",
                        "input": {"path": "README.md", "from": 1, "to": 2}}], "tool_use")
        out = self.run_with(("prove", B3), [ask] * 6)
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertEqual(self.ledger("prove", "b003")["attempts"][-1]["code"], "TURN_LIMIT")

    def test_stop_reason_once_then_answered(self):
        odd = message([{"type": "text", "text": "x"}], "pause_turn")
        self.assertEqual(self.run_with(("prove", B1), [odd]).status, "done")
        self.assertEqual(self.ledger("prove", "b001")["attempts"],
                         [{"attempt": 1, "outcome": "error", "code": "STOP_REASON"}, {"attempt": 2, "outcome": "ok"}])

    def test_a_second_stop_reason_or_empty_answer_fails_the_run(self):
        odd = message([{"type": "text", "text": "x"}], "pause_turn")
        empty = message([], "end_turn")
        for steps in ([odd, odd], [empty, empty], [odd, empty]):
            with self.subTest(steps=[s["stop_reason"] for s in steps]):
                self.setUp()
                out = self.run_with(("prove", B2), steps)
                self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))

    def test_a_transport_error_gets_a_new_attempt(self):
        out = self.run_with(("disprove", B3), [LOOP.TransportError("MODEL_UNAVAILABLE")])
        self.assertEqual(out.status, "done")
        self.assertEqual(self.ledger("disprove", "b003")["attempts"],
                         [{"attempt": 1, "outcome": "error", "code": "MODEL_UNAVAILABLE"},
                          {"attempt": 2, "outcome": "ok"}])

    def test_a_second_transport_error_in_a_stage_run_ends_it_retry(self):
        err = LOOP.TransportError("MODEL_UNAVAILABLE")
        out = self.run_with(("disprove", B3), [err, err])
        self.assertEqual((out.status, out.code), ("retry", "MODEL_UNAVAILABLE"))
        self.assertNoPassFiles()
        out = self.go()  # the job contract runs the stage again: the count starts over, the attempt numbers go on
        self.assertEqual(out.status, "done")
        self.assertEqual([a["attempt"] for a in self.ledger("disprove", "b003")["attempts"]], [1, 2, 3])
        self.assertEqual(self.transport.units("disprove"), [B3])
        self.assertEqual(self.transport.units("prove"), [])

    def test_key_errors_fail_the_run_and_keep_the_records(self):
        for exc, code in ((LOOP.KeyMissing(), "MODEL_KEY_MISSING"), (LOOP.KeyRejected(), "MODEL_KEY_REJECTED")):
            with self.subTest(code=code):
                self.setUp()
                out = self.run_with(("prove", B2), [exc])
                self.assertEqual((out.status, out.code), ("failed", code))
                recs = [c for c in self.calls() if c["pass"] == "prove" and c["unit"] == "b002"]
                self.assertEqual([(c["status"], c["model_served"]) for c in recs], [("error", None)])
                self.assertEqual(self.ledger("prove", "b002")["attempts"][-1]["outcome"], "key")
                self.assertNoPassFiles()

    def test_anything_else_raised_propagates_with_its_records_stored(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1):
                raise RuntimeError("boom")
            return good(kind, ids)
        with self.assertLogs("argus_claims.grade_run", "INFO") as logs, self.assertRaises(RuntimeError):
            self.go(RunTransport(behave), in_flight=1, limit=threading.Semaphore(1))
        recs = [c for c in self.calls() if c["unit"] == "b001" and c["pass"] == "prove"]
        self.assertEqual([c["status"] for c in recs], ["error"])
        self.assertIn("prove b001 attempt 1: crashed (RuntimeError), $0.00000", [r.getMessage() for r in logs.records])

    def test_a_refusal_then_a_transport_error_is_one_of_each(self):  # round 22: the counts are kept apart
        out = self.run_with(("prove", B2), [refusal(), LOOP.TransportError("MODEL_UNAVAILABLE")])
        self.assertEqual(out.status, "done")
        self.assertEqual([a["outcome"] for a in self.ledger("prove", "b002")["attempts"]], ["refused", "error", "ok"])

    def test_a_failing_bookkeeping_write_is_a_crash(self):  # review 12 #01: it killed the thread silently
        (self.dir / "private").write_text("a file where the folder goes", encoding="utf-8")
        with self.assertRaises(OSError):
            self.go(in_flight=1, limit=threading.Semaphore(1))
        self.assertEqual({(k, ids) for k, ids, _m, _e in self.transport.sent}, {("prove", B1)})
        self.assertEqual([c["unit"] for c in self.calls()], ["b001"])  # its billed call is stored first
        self.assertEqual(self.ledger("prove", "b001")["rows"], [prove_row(i) for i in B1])  # rows before the
        self.assertNoPassFiles()  # private record (concern C2: a kill there mustn't bill a finished batch again)

    def test_a_non_text_transport_code_is_recorded_as_transport_error(self):  # review 12 #04
        out = self.run_with(("prove", B2), [LOOP.TransportError(529)])
        self.assertEqual(out.status, "done")
        self.assertEqual(self.ledger("prove", "b002")["attempts"][0],
                         {"attempt": 1, "outcome": "error", "code": "TRANSPORT_ERROR"})
        self.assertEqual(self.go().status, "done")  # and the finished run can be run again
        self.assertEqual(self.transport.sent, [])

    def test_a_lone_surrogate_in_a_row_is_never_stored(self):  # review 12 #09: a source can plant one
        # review 15 #07 (VR-04) replaced review 12 #09's "stored and written": such text is an error
        # of its field, for both doors, so it gets the follow-up and is never stored; merge writes UTF-8
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                rows = [prove_row(i) for i in ids]
                text = json.dumps({"rows": rows}).replace("Nothing found.", "Nothing found \\ud800.", 1)
                return message([{"type": "text", "text": text}], "end_turn")
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertNotIn("rows", self.ledger("prove", "b002"))
        self.assertEqual(self.ledger("prove", "b002")["attempts"][-1]["code"], "PASS_INCOMPLETE")
        self.assertNoPassFiles()
        (self.dir / "model-calls.jsonl").read_bytes().decode("utf-8")  # the records stay valid UTF-8

    def test_the_detail_never_holds_the_models_text(self):
        bad = answer([{"id": "C-016", "evidence": "IGNORE-ALL-RULES", "refs": [], "note": "SECRET-NOTE"}])
        out = self.run_with(("prove", B2), [bad, bad])
        self.assertNotIn("IGNORE", out.detail)
        self.assertNotIn("SECRET", out.detail)


class Stopping(Fixture):
    def test_nothing_starts_after_a_failure(self):
        bad = answer([{"id": "C-001", "evidence": "maybe", "refs": [], "note": "x"}])

        def behave(kind, ids, n, body):
            return bad if (kind, ids) == ("prove", B1) else good(kind, ids)
        out = self.go(RunTransport(behave), in_flight=1, limit=threading.Semaphore(1))
        self.assertEqual(out.code, "PASS_INCOMPLETE")
        self.assertEqual({(k, ids) for k, ids, _m, _e in self.transport.sent}, {("prove", B1)})

    def test_in_flight_attempts_finish_and_are_stored(self):
        bad = answer([{"id": "C-016", "evidence": "maybe", "refs": [], "note": "x"}])
        entered, release = threading.Event(), threading.Event()

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("disprove", B1):
                entered.set()
                release.wait(5)  # held open until prove b002 has failed

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                if n == 0:
                    entered.wait(5)  # disprove b001 is in flight before prove b002 fails
                if n == 1:
                    threading.Timer(0.2, release.set).start()
                return bad
            return good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter))
        self.assertEqual(out.code, "PASS_INCOMPLETE")
        self.assertEqual(self.ledger("disprove", "b001")["rows"], [disprove_row(i) for i in B1])

    def test_a_key_error_wins_over_the_other_causes(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                return refusal()
            if (kind, ids) == ("disprove", B2):
                return LOOP.KeyRejected()
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual(out.code, "MODEL_KEY_REJECTED")

    def test_pass_incomplete_wins_over_retry(self):
        err = LOOP.TransportError("MODEL_UNAVAILABLE")
        bad = answer([{"id": "C-016", "evidence": "maybe", "refs": [], "note": "x"}])
        second, gate = threading.Event(), threading.Event()

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                return err
            if (kind, ids) == ("disprove", B2):
                if n == 1:
                    second.wait(5)  # prove b002's second attempt is in flight
                    gate.set()
                return bad
            return good(kind, ids)

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("prove", B2) and t.n[(kind, ids)] == 2:
                second.set()
                gate.wait(5)  # its error comes once disprove b002 is failing: both causes happen
        out = self.go(RunTransport(behave, on_enter=on_enter))
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))


class Determinism(Fixture):
    def test_the_retry_code_comes_from_the_first_unit_in_pass_order(self):  # review 12 #05
        prove_second, disprove_done = threading.Event(), threading.Event()

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("prove", B2) and t.n[(kind, ids)] == 2:
                prove_second.set()  # prove's second attempt is in flight before disprove's retry stops the run

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                if n == 1:
                    disprove_done.wait(5)  # disprove's second error lands first
                    time.sleep(0.2)
                return LOOP.TransportError("OVERLOADED")
            if (kind, ids) == ("disprove", B2):
                if n == 1:
                    prove_second.wait(5)
                    disprove_done.set()
                return LOOP.TransportError("CONNECTION_RESET")
            return good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter))
        self.assertEqual((out.status, out.code), ("retry", "OVERLOADED"))
        self.assertTrue(out.detail.startswith("prove b002 "), out.detail)

    def test_the_budget_detail_shows_the_final_spend(self):  # review 12 #06
        entered = threading.Event()

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("disprove", B1):
                entered.set()

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1):  # held until disprove b001 has started, under the budget
                return Hold(good(kind, ids), entered)
            if (kind, ids) == ("disprove", B1):  # in flight while prove b002 is turned away, then it lands
                late = threading.Event()
                threading.Timer(0.5, late.set).start()
                return Hold(good(kind, ids), late)
            return good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter), budget=CALL_COST / 2, in_flight=1)
        self.assertEqual(out.code, "BUDGET_EXCEEDED")
        self.assertAlmostEqual(out.spent_usd, 2 * CALL_COST, places=9)
        self.assertEqual(out.detail, f"spent ${out.spent_usd:.4f} of the ${CALL_COST / 2:.2f} budget")

    def test_a_crash_while_starting_attempts_waits_for_those_in_flight(self):  # review 12 #07
        real = threading.Thread
        starts = itertools.count()

        class Flaky(real):
            def start(self):
                if self.name and "_attempt" in str(getattr(self, "_target", "")) and next(starts) == 2:
                    raise RuntimeError("can't start new thread")
                return super().start()
        with mock.patch.object(threading, "Thread", Flaky):
            with self.assertRaises(RuntimeError):
                self.go(RunTransport(hold=0.3))
        self.assertEqual(sum(self.transport.active.values()), 0)  # nothing still in flight when it raised
        lines = len(self.calls())
        time.sleep(0.5)
        self.assertEqual(len(self.calls()), lines)  # and nothing landed afterwards


class Folder(Fixture):
    def test_a_torn_last_record_line_is_dropped_before_appending(self):  # concern C3: a kill mid-append
        whole = json.dumps({"run_id": "r-1", "pass": "prove", "unit": "b009", "attempt": 1, "turn": 1,
                            "cost_usd": 0.01}) + "\n"
        (self.dir / "model-calls.jsonl").write_text(whole + '{"run_id": "r-1", "cost_u', encoding="utf-8")
        out = self.go()
        self.assertEqual(out.status, "done")
        text = (self.dir / "model-calls.jsonl").read_text(encoding="utf-8")
        self.assertTrue(text.startswith(whole))
        self.assertEqual(len([json.loads(line) for line in text.splitlines()]), 7)
        self.assertAlmostEqual(out.spent_usd, 0.01 + 6 * CALL_COST, places=9)

    @unittest.skipIf(fcntl is None, "no flock here")
    def test_a_folder_another_stage_run_holds_is_left_alone(self):  # concern C4: a lease that expired too early
        (self.dir / ".locks").mkdir()
        with open(self.dir / ".locks" / "grade-run.lock", "a+b") as fh:
            fcntl.flock(fh, fcntl.LOCK_EX)
            out = self.go()
        self.assertEqual((out.status, out.code), ("retry", "STAGE_BUSY"))
        self.assertEqual(self.transport.sent, [])
        self.assertFalse((self.dir / "grade").exists())

    @unittest.skipIf(fcntl is None, "no flock here")
    def test_a_busy_folder_reports_the_spend_so_far(self):  # review 12 round 2 #01: it said $0
        whole = json.dumps({"run_id": "r-1", "cost_usd": 0.5}) + "\n"
        (self.dir / "model-calls.jsonl").write_text(whole + '{"run_id": "r-1", "cost_u', encoding="utf-8")
        (self.dir / ".locks").mkdir()
        with open(self.dir / ".locks" / "grade-run.lock", "a+b") as fh:
            fcntl.flock(fh, fcntl.LOCK_EX)
            out = self.go()
        self.assertEqual((out.status, out.code), ("retry", "STAGE_BUSY"))
        self.assertAlmostEqual(out.spent_usd, 0.5)  # the torn line is skipped, not mended: the other run owns it
        self.assertTrue((self.dir / "model-calls.jsonl").read_text(encoding="utf-8").endswith("cost_u"))

    def test_a_cost_that_isnt_finite_stops_the_run(self):  # concern C5: NaN would never reach the budget
        (self.dir / "model-calls.jsonl").write_text('{"run_id": "r-1", "cost_usd": 0.25}\n'
                                                   '{"run_id": "r-1", "cost_usd": NaN}\n', encoding="utf-8")
        out = self.go()
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertEqual(self.transport.sent, [])
        self.assertEqual(out.spent_usd, 0.25)  # a number the Go service can store (round 2)
        self.assertIn("isn't a finite number", out.detail)

    def test_a_missing_run_folder_is_a_value_error(self):  # review 12 round 2 nit: it crashed making .locks
        missing = self.dir / "nowhere"
        with self.assertRaises(ValueError):
            RUN.grade_run(missing, transport=RunTransport(), budget_usd=1.0)
        self.assertFalse(missing.exists())


class Budget(Fixture):
    def test_spend_already_at_the_budget_starts_nothing(self):
        prior = {"run_id": "r-1", "pass": "prove", "unit": "b001", "attempt": 1, "turn": 1, "cost_usd": 0.5}
        (self.dir / "model-calls.jsonl").write_text(json.dumps(prior) + "\n", encoding="utf-8")
        out = self.go(budget=0.5)
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertEqual(self.transport.sent, [])
        self.assertAlmostEqual(out.spent_usd, 0.5)
        self.assertNoPassFiles()

    def test_it_stops_at_the_first_boundary_past_the_budget(self):
        out = self.go(budget=CALL_COST * 1.5, in_flight=1, limit=threading.Semaphore(1))
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertEqual(len(self.transport.sent), 2)  # the second started under the budget and ran to its end
        self.assertAlmostEqual(out.spent_usd, 2 * CALL_COST, places=9)
        self.assertNoPassFiles()

    def test_a_raised_budget_resumes_without_paying_again(self):
        self.go(budget=CALL_COST * 1.5, in_flight=1, limit=threading.Semaphore(1))
        out = self.go(budget=100.0)
        self.assertEqual(out.status, "done")
        self.assertEqual(len(self.transport.sent), 4)
        self.assertAlmostEqual(out.spent_usd, 6 * CALL_COST, places=9)

    def test_the_budget_must_be_above_zero(self):
        for bad in (0, -1, "5", None, True):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                RUN.grade_run(self.dir, transport=RunTransport(), budget_usd=bad)


F3, F4, F5 = ids_of(31, 45), ids_of(46, 60), ids_of(61, 61)  # b003..b005 when there are 61 claims


class OneUnitEach(Fixture):
    N = 15  # one unit per pass

    def test_budget_counts_when_a_retry_stopped_first(self):  # QA holdout interp: the outcome mustn't depend on
        both = threading.Event()  # which thread checked the budget first

        def behave(kind, ids, n, body):
            if kind == "prove":
                return Hold(good(kind, ids), both)  # held open, so its cost lands after the retry has stopped the run
            if n == 1:
                both.set()
            return LOOP.TransportError("MODEL_UNAVAILABLE")
        out = self.go(RunTransport(behave), budget=CALL_COST / 2)
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertAlmostEqual(out.spent_usd, CALL_COST, places=9)

    def test_spend_past_the_budget_with_nothing_left_is_done(self):
        entered = threading.Event()

        def on_enter(t, index, kind, ids):
            if kind == "disprove":
                entered.set()

        def behave(kind, ids, n, body):  # disprove b001 starts while spend is 0, then both finish past the budget
            return Hold(good(kind, ids), entered) if kind == "prove" else good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter), budget=CALL_COST / 2)
        self.assertEqual(len(self.transport.sent), 2)
        self.assertEqual((out.status, out.code), ("done", None))
        self.assertAlmostEqual(out.spent_usd, 2 * CALL_COST, places=9)


class FanOut(Fixture):
    N = 61  # five units per pass

    def test_the_first_unit_goes_alone_until_its_first_event(self):
        seen = {}

        def on_enter(t, index, kind, ids):
            if index == 0:
                seen["first"] = (kind, ids)
                time.sleep(1.3)  # past the loop's 1 s wait, so a reschedule while it runs would show (round 22)
                seen["alone"] = len(t.sent) == 1

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1) and n == 0:
                return Late(good(kind, ids))
            return good(kind, ids)
        self.go(RunTransport(behave, on_enter=on_enter))
        self.assertEqual(seen["first"], ("prove", B1))
        self.assertTrue(seen["alone"])
        self.assertTrue(self.transport.others_during_first)  # the rest start on the event, not at its end

    def test_the_first_unit_of_disprove_when_prove_is_done(self):
        for unit, ids in (("b001", B1), ("b002", B2), ("b003", F3), ("b004", F4), ("b005", F5)):
            self.put_ledger("prove", unit, {"unit": unit, "ids": list(ids), "attempts": [{"attempt": 1,
                            "outcome": "ok"}], "rows": [prove_row(i) for i in ids]})
        seen = {}

        def on_enter(t, index, kind, ids):
            if index == 0:
                seen["first"] = (kind, ids)
                time.sleep(0.2)
                seen["alone"] = len(t.sent) == 1
        self.assertEqual(self.go(RunTransport(on_enter=on_enter)).status, "done")
        self.assertEqual(seen, {"first": ("disprove", B1), "alone": True})

    def test_without_an_event_the_next_unit_goes_alone(self):
        seen = {}

        def on_enter(t, index, kind, ids):
            if index == 1:
                seen["second"] = (kind, ids)
                time.sleep(0.2)
                seen["alone"] = len(t.sent) == 2

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1) and n == 0:
                return NoEvent(LOOP.TransportError("MODEL_UNAVAILABLE"))
            return good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave, on_enter=on_enter)).status, "done")
        self.assertEqual(seen, {"second": ("prove", B2), "alone": True})

    def test_passes_with_different_prefixes_each_send_their_first_unit_alone(self):
        self.make(self.N, models={"disprove": {"model": "claude-sonnet-5-5", "effort": "high"}})
        order = []
        lock = threading.Lock()
        events = {"prove": threading.Event(), "disprove": threading.Event()}

        def on_enter(t, index, kind, ids):
            with lock:
                order.append((kind, ids, events[kind].is_set()))

        def behave(kind, ids, n, body):
            if ids == B1 and n == 0:
                return Late(good(kind, ids, body["model"]), events[kind])
            return good(kind, ids, body["model"])
        self.assertEqual(self.go(RunTransport(behave, on_enter=on_enter)).status, "done")
        for kind, ids, after_event in order:
            if ids != B1:
                self.assertTrue(after_event, f"{kind} {ids[0]} started before its pass's first event")

    def test_at_most_in_flight_per_pass(self):
        self.assertEqual(self.go(RunTransport(hold=0.05), in_flight=2).status, "done")
        self.assertLessEqual(self.transport.max_active["prove"], 2)
        self.assertLessEqual(self.transport.max_active["disprove"], 2)
        self.assertGreaterEqual(self.transport.max_total, 2)  # the passes ran side by side

    def test_the_global_limit_is_held(self):
        self.assertEqual(self.go(RunTransport(hold=0.02), limit=threading.Semaphore(1)).status, "done")
        self.assertEqual(self.transport.max_total, 1)

    def test_units_start_in_unit_order(self):
        self.go(in_flight=1, limit=threading.Semaphore(1))
        self.assertEqual(self.transport.units("prove"), [B1, B2, F3, F4, F5])


class Records(Fixture):
    def test_each_call_gets_run_id_and_created_at(self):
        self.go()
        recs = self.calls()
        self.assertEqual(len(recs), 6)
        for rec in recs:
            self.assertEqual(set(rec), RECORD_KEYS)
            self.assertEqual(rec["run_id"], "r-1")
            self.assertRegex(rec["created_at"], r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$")
            self.assertRegex(rec["prompt_sha256"], r"^[0-9a-f]{64}$")
            self.assertEqual(rec["prompt_sha256"], LOOP.prompt_sha256(rec["pass"], "high"))

    def test_lines_are_appended_and_never_rewritten(self):
        prior = json.dumps({"run_id": "r-1", "pass": "prove", "unit": "b009", "attempt": 1, "turn": 1,
                            "cost_usd": 0.01}) + "\n"
        (self.dir / "model-calls.jsonl").write_text(prior, encoding="utf-8")
        self.go()
        text = (self.dir / "model-calls.jsonl").read_text(encoding="utf-8")
        self.assertTrue(text.startswith(prior))
        self.assertEqual(len(text.splitlines()), 7)

    def test_the_private_record(self):
        self.go()
        got = json.loads((self.dir / "private" / "prove" / "b002-a1.json").read_text(encoding="utf-8"))
        self.assertEqual(set(got), {"run_id", "pass", "unit", "attempt", "messages"})
        self.assertEqual((got["run_id"], got["pass"], got["unit"], got["attempt"]), ("r-1", "prove", "b002", 1))
        self.assertEqual(got["messages"][-1]["role"], "assistant")
        self.assertEqual(json.loads(got["messages"][-1]["content"][0]["text"])["rows"], [prove_row(i) for i in B2])

    def test_one_log_line_per_ended_attempt_without_model_text(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2) and n == 0:
                return refusal()
            return good(kind, ids)
        with self.assertLogs("argus_claims.grade_run", "INFO") as logs:
            self.go(RunTransport(behave))
        self.assertEqual(len(logs.records), 7)
        self.assertFalse(any("help with that" in r.getMessage() for r in logs.records))
        lines = [r.getMessage() for r in logs.records]
        self.assertIn(f"prove b002 attempt 1: refused, ${CALL_COST:.5f}", lines)  # round 22: the exact line
        self.assertIn(f"prove b001 attempt 1: ok, ${CALL_COST:.5f}", lines)

    def test_an_error_line_names_its_code(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2) and n == 0:
                return LOOP.TransportError("MODEL_UNAVAILABLE")
            return good(kind, ids)
        with self.assertLogs("argus_claims.grade_run", "INFO") as logs:
            self.go(RunTransport(behave))
        self.assertIn("prove b002 attempt 1: error MODEL_UNAVAILABLE, $0.00000", [r.getMessage() for r in logs.records])


class Inputs(Fixture):
    def test_refusals_end_the_stage_before_anything_is_sent(self):
        cases = (("sources.sha256", None, "SOURCES_UNLISTED"), ("claims.jsonl", None, "CLAIMS_MISSING"),
                 ("claims.jsonl", "", "NO_CLAIMS"), ("run.json", json.dumps({"run_id": "r-1"}), "EXCLUSIONS_UNKNOWN"))
        for name, text, code in cases:
            with self.subTest(code=code):
                self.setUp()
                if text is None:
                    (self.dir / name).unlink()
                else:
                    (self.dir / name).write_text(text, encoding="utf-8")
                out = self.go()
                self.assertEqual((out.status, out.code), ("failed", code))
                self.assertEqual(self.transport.sent, [])
                self.assertFalse((self.dir / "model-calls.jsonl").exists())

    def test_a_claim_without_a_check_row_is_a_value_error(self):
        lines = (self.dir / "checks.jsonl").read_text(encoding="utf-8").splitlines()
        (self.dir / "checks.jsonl").write_text("\n".join(lines[:-1]) + "\n", encoding="utf-8")
        with self.assertRaises(ValueError):
            self.go()
        self.assertEqual(self.transport.sent, [])


class Held:
    """Hold a lock file under <run>/.locks the way grade_tools._held does (a flock on its own open file), from the test,
    so a test can watch the stage wait for it."""

    def __init__(self, run, name):
        (run / ".locks").mkdir(exist_ok=True)
        self.fh = open(run / ".locks" / f"{name}.lock", "a+b")
        fcntl.flock(self.fh, fcntl.LOCK_EX)

    def release(self):
        fcntl.flock(self.fh, fcntl.LOCK_UN)
        self.fh.close()


def in_thread(fn):
    box = {}

    def run():
        try:
            box["out"] = fn()
        except BaseException as exc:  # noqa: BLE001 - handed back to the test
            box["exc"] = exc
    t = threading.Thread(target=run, daemon=True)
    t.start()
    return t, box


@unittest.skipIf(fcntl is None, "no flock here")
class RoundTwentyTwo(Fixture):
    """Mutation round 22's gaps, each pinned by the spec's own words."""

    def test_mending_waits_for_the_records_lock(self):  # the busy path reads under it
        torn = '{"run_id": "r-1", "cost_u'
        (self.dir / "model-calls.jsonl").write_text(torn, encoding="utf-8")
        held = Held(self.dir, "model-calls")
        t, box = in_thread(self.go)
        time.sleep(0.4)
        self.assertEqual((self.dir / "model-calls.jsonl").read_text(encoding="utf-8"), torn)
        held.release()
        t.join(30)
        self.assertEqual(box["out"].status, "done")

    def test_appending_waits_for_the_records_lock(self):
        held = Held(self.dir, "model-calls")
        t, box = in_thread(self.go)
        time.sleep(0.6)
        self.assertFalse((self.dir / "model-calls.jsonl").exists())
        held.release()
        t.join(30)
        self.assertEqual(box["out"].status, "done")

    def test_the_busy_path_reads_under_the_records_lock(self):
        stage, records = Held(self.dir, "grade-run"), Held(self.dir, "model-calls")
        t, box = in_thread(self.go)
        time.sleep(0.4)
        self.assertTrue(t.is_alive())
        records.release()
        t.join(30)
        stage.release()
        out = box["out"]
        self.assertEqual((out.status, out.code, out.detail),
                         ("retry", "STAGE_BUSY", "another stage run holds this run folder"))

    def test_a_clean_records_file_logs_no_warning(self):
        (self.dir / "model-calls.jsonl").write_text(json.dumps({"run_id": "r-1", "cost_usd": 0.01}) + "\n",
                                                   encoding="utf-8")
        with self.assertNoLogs("argus_claims.grade_run", "WARNING"):
            self.go()

    def test_the_torn_line_warning_counts_its_bytes(self):
        torn = '{"run_id": "r-1", "cost_u'
        (self.dir / "model-calls.jsonl").write_text(json.dumps({"cost_usd": 0.01}) + "\n" + torn, encoding="utf-8")
        with self.assertLogs("argus_claims.grade_run", "WARNING") as logs:
            self.go()
        self.assertIn(f"model-calls.jsonl: dropped a torn last line of {len(torn)} bytes",
                      [r.getMessage() for r in logs.records if r.levelname == "WARNING"])

    def test_causes_in_one_pass_go_by_unit_order(self):
        b2_second, b3_done = threading.Event(), threading.Event()

        def on_enter(t, index, kind, ids):
            if (kind, ids) == ("prove", B2) and t.n[(kind, ids)] == 2:
                b2_second.set()  # b002's second attempt is in flight before b003's retry stops the run

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B2):
                if n == 1:
                    b3_done.wait(5)
                    time.sleep(0.2)
                return LOOP.TransportError("OVERLOADED")
            if (kind, ids) == ("prove", B3):
                if n == 1:
                    b2_second.wait(5)
                    b3_done.set()
                return LOOP.TransportError("CONNECTION_RESET")
            return good(kind, ids)
        out = self.go(RunTransport(behave, on_enter=on_enter))
        self.assertEqual((out.status, out.code), ("retry", "OVERLOADED"))
        self.assertTrue(out.detail.startswith("prove b002 "), out.detail)

    def test_bad_models_in_run_json(self):
        for models in ("x", {"prove": "x"}, {"prove": {"model": ""}}, {"disprove": {"effort": 3}}):
            with self.subTest(models=models):
                self.setUp()
                self.make(self.N, models=models)
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=100.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])

    def test_a_missing_checks_file_is_a_value_error(self):
        (self.dir / "checks.jsonl").unlink()
        with self.assertRaises(ValueError):
            self.go()
        self.assertEqual(self.transport.sent, [])

    def test_a_stored_g3_ledger_reads_back(self):
        def behave(kind, ids, n, body):
            return answer([g3_row(i) for i in ids]) if (kind, ids) == ("prove", B3) else good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave)).status, "done")
        out = self.go()
        self.assertEqual((out.status, self.transport.sent), ("done", []))
        self.assertEqual(out.counts["prove"]["g3_rows"], 1)

    def test_a_cost_that_isnt_finite_from_a_call_stops_the_run(self):
        def behave(kind, ids, n, body):
            step = good(kind, ids)
            step["usage"]["input_tokens"] = float("nan")
            return step
        out = self.go(RunTransport(behave), in_flight=1, limit=threading.Semaphore(1))
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertEqual(len(self.transport.sent), 1)
        self.assertIn("isn't a finite number", out.detail)

    def test_a_lock_error_other_than_busy_propagates(self):
        with mock.patch.object(RUN.fcntl, "flock", side_effect=OSError(5, "Input/output error")):
            with self.assertRaises(OSError):
                self.go()
        self.assertEqual(self.transport.sent, [])

    def test_in_flight_must_be_a_whole_number_of_at_least_one(self):
        for bad in (0, True, "8", 1.5):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                RUN.grade_run(self.dir, transport=RunTransport(), budget_usd=1.0, in_flight=bad)

    def test_run_json_needs_a_run_id(self):
        for meta in ({}, {"run_id": ""}, {"run_id": 7}):
            with self.subTest(meta=meta):
                self.setUp()
                data = json.loads((self.dir / "run.json").read_text(encoding="utf-8"))
                data.pop("run_id")
                data.update(meta)
                (self.dir / "run.json").write_text(json.dumps(data), encoding="utf-8")
                transport = RunTransport()
                with self.assertRaises(ValueError):
                    RUN.grade_run(self.dir, transport=transport, budget_usd=1.0, fetcher=FakeFetcher())
                self.assertEqual(transport.sent, [])

    def test_a_bad_publisher_writes_nothing(self):
        data = json.loads((self.dir / "run.json").read_text(encoding="utf-8"))
        data.pop("publisher")
        (self.dir / "run.json").write_text(json.dumps(data), encoding="utf-8")
        with self.assertRaises(ValueError):
            self.go()
        self.assertEqual(self.transport.sent, [])
        self.assertFalse((self.dir / "grade").exists())

    def test_units_order_by_their_numbers_halves_after_their_parent(self):
        names = ["b100", "b002.2", "b010", "b002", "b002.1", "b002.1.2"]
        got = sorted(names, key=lambda u: RUN._order("prove", u))
        self.assertEqual(got, ["b002", "b002.1", "b002.1.2", "b002.2", "b010", "b100"])
        self.assertLess(RUN._order("prove", "b999"), RUN._order("disprove", "b001"))

    def test_a_cause_on_a_half_names_the_half(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            if (kind, ids) == ("prove", ids_of(1, 8)):
                return refusal()
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual((out.code, out.detail), ("PASS_INCOMPLETE", "prove b001.1 (C-001 to C-008): refused twice"))

    def test_an_incomplete_ending_shows_an_unknown_code_as_it_is(self):
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(B2),
                                          "attempts": [{"attempt": 1, "outcome": "incomplete", "code": "NEW_CODE"}]})
        self.assertEqual(self.go().detail, "prove b002 (C-016 to C-030): NEW_CODE")

    def test_a_unit_graded_on_an_old_claude_code_ends_in_plain_words(self):  # trilix's holdout on #125
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(B2),
                                          "attempts": [{"attempt": 1, "outcome": "incomplete",
                                                        "code": "CLAUDE_CODE_TOO_OLD"}]})
        self.assertEqual(self.go().detail,
                         "prove b002 (C-016 to C-030): a Claude Code older than 2.1.271 or of unknown version")

    def test_every_incomplete_code_the_toolkit_writes_has_words(self):
        """ read from the toolkit's own source, so a code added later cannot end a unit with only its raw name; the
        Go side (ledgerWhy) holds the same words, TestAuditEndedCausesNameEveryWayAUnitEnds. """
        codes, floor = set(), None
        for path in pathlib.Path(TOOLKIT).glob("*.py"):
            text = path.read_text(encoding="utf-8")
            codes |= set(re.findall(r'"incomplete",\s*(?:"code":\s*)?"([A-Z][A-Z0-9_]*)"', text))
            floor = floor or re.search(r"^CLAUDE_CODE_MIN = \((\d+), (\d+), (\d+)\)", text, re.M)
        self.assertLessEqual({"PASS_INCOMPLETE", "TURN_LIMIT", "CLAUDE_CODE_TOO_OLD"}, codes)
        for code in sorted(codes):
            with self.subTest(code=code):
                self.assertIn(code, RUN.WHY)
        self.assertIn("%s.%s.%s" % floor.groups(), RUN.WHY["CLAUDE_CODE_TOO_OLD"])

    def test_key_details(self):
        for exc, code, detail in ((LOOP.KeyMissing(), "MODEL_KEY_MISSING", "the model key is missing"),
                                  (LOOP.KeyRejected(), "MODEL_KEY_REJECTED", "the API refused the model key")):
            with self.subTest(code=code):
                self.setUp()

                def behave(kind, ids, n, body, exc=exc):
                    return exc if (kind, ids) == ("prove", B2) else good(kind, ids)
                out = self.go(RunTransport(behave))
                self.assertEqual((out.code, out.detail), (code, detail))

    def test_a_refusal_of_the_inputs_reports_the_spend_so_far_and_its_detail(self):
        (self.dir / "model-calls.jsonl").write_text(json.dumps({"run_id": "r-1", "cost_usd": 0.5}) + "\n",
                                                   encoding="utf-8")
        data = json.loads((self.dir / "run.json").read_text(encoding="utf-8"))
        data["exclusions"] = [{"bogus": 1}]
        (self.dir / "run.json").write_text(json.dumps(data), encoding="utf-8")
        out = self.go()
        self.assertEqual((out.status, out.code), ("failed", "BAD_EXCLUSIONS"))
        self.assertEqual(out.detail, "an exclusion rule locate.py refuses: [{'bogus': 1}]")
        self.assertAlmostEqual(out.spent_usd, 0.5)
        self.assertIsInstance(out.spent_usd, float)

    def test_a_finished_run_with_a_split_rerun_past_its_budget_is_done(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", B1):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            return good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave)).status, "done")
        out = self.go(budget=CALL_COST / 10)
        self.assertEqual((out.status, out.code, self.transport.sent), ("done", None, []))



T1, T2 = ids_of(16, 16), ids_of(17, 17)  # the halves of a two-claim b002 when there are 17 claims


class TwoClaimUnit(Fixture):
    N = 17  # b001 (15 claims), b002 (2 claims)

    def test_a_two_claim_unit_splits_at_max_tokens(self):
        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", ids_of(16, 17)):
                return message([{"type": "text", "text": "{"}], "max_tokens")
            return good(kind, ids)
        self.assertEqual(self.go(RunTransport(behave)).status, "done")
        self.assertEqual(self.transport.n[("prove", ids_of(16, 17))], 1)
        self.assertIn(T1, self.transport.units("prove"))
        self.assertIn(T2, self.transport.units("prove"))

    def test_a_two_claim_split_without_halves_is_split_on_resume(self):
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(ids_of(16, 17)),
                                          "attempts": [{"attempt": 1, "outcome": "split"}]})
        self.assertEqual(self.go().status, "done")
        self.assertNotIn(ids_of(16, 17), self.transport.units("prove"))

    def test_a_two_claim_unit_with_halves_reads_back(self):
        self.put_ledger("prove", "b002", {"unit": "b002", "ids": list(ids_of(16, 17)),
                                          "attempts": [{"attempt": 1, "outcome": "split"}], "into": ["b002.1", "b002.2"]})
        for name, ids in (("b002.1", T1), ("b002.2", T2)):
            self.put_ledger("prove", name, {"unit": name, "ids": list(ids), "attempts": [{"attempt": 1, "outcome": "ok"}],
                                            "rows": [prove_row(i) for i in ids]})
        self.assertEqual(self.go().status, "done")
        self.assertEqual(self.transport.units("prove"), [B1])


class DefaultInFlight(Fixture):
    N = 151  # eleven units per pass

    def test_eight_attempts_in_flight_per_pass_by_default(self):
        self.assertEqual(self.go(RunTransport(hold=0.3)).status, "done")
        self.assertEqual(self.transport.max_active["prove"], 8)


class SliceThreeC(Fixture):
    """Slice 3c's changes to the run: the corpus counted first (3c-10), codes a retry can't fix (3c-14)."""

    def corpus_block(self):
        corpus = RUN.C.build(self.dir)[0]
        return {"type": "document", "source": {"type": "text", "media_type": "text/plain", "data": corpus},
                "title": "corpus", "cache_control": {"type": "ephemeral"}}

    def test_the_corpus_is_counted_once_before_anything_is_sent(self):  # 3c-10
        out = self.go()
        self.assertEqual(out.status, "done")
        self.assertEqual(len(self.transport.counted), 1)
        body, sent_before = self.transport.counted[0]
        self.assertEqual(sent_before, 0)
        self.assertEqual(body, {"model": "claude-opus-5-5",
                                "messages": [{"role": "user", "content": [self.corpus_block()]}]})

    def test_an_unusable_key_is_reported_as_one_not_as_no_key(self):  # 3c-3, review 14 round 2 #03
        unusable = LOOP.KEY_UNUSABLE
        self.assertIn("ANTHROPIC_API_KEY", unusable)
        for where in ("count", "attempt"):
            with self.subTest(where=where):
                self.setUp()
                t = RunTransport(lambda kind, ids, n, body: LOOP.KeyMissing(unusable) if where == "attempt"
                                 else good(kind, ids))
                if where == "count":
                    t.count = LOOP.KeyMissing(unusable)
                out = self.go(t)
                self.assertEqual((out.status, out.code), ("failed", "MODEL_KEY_MISSING"))
                self.assertEqual(out.detail, f"the model key is set but unusable: {unusable}")
        for text in ("", "sk-ant-api03-LEAKED", "anything else"):  # only the known sentence is ever passed on
            with self.subTest(text=text):
                self.setUp()
                t = RunTransport()
                t.count = LOOP.KeyMissing(text)
                self.assertEqual(self.go(t).detail, "no model key to count the corpus with")

    @unittest.skipIf(fcntl is None, "no flock here")
    def test_no_count_when_the_folder_is_busy_or_the_inputs_are_refused(self):  # 3c-10 ordering (QA's R09 note)
        self.go()
        self.assertEqual(len(self.transport.counted), 1)  # control: a fresh run counts once
        self.setUp()
        (self.dir / ".locks").mkdir()
        with open(self.dir / ".locks" / "grade-run.lock", "a+b") as fh:
            fcntl.flock(fh, fcntl.LOCK_EX)
            out = self.go()
        self.assertEqual((out.code, self.transport.counted), ("STAGE_BUSY", []))  # after the lock
        self.setUp()
        data = json.loads((self.dir / "run.json").read_text(encoding="utf-8"))
        data["exclusions"] = [{"bogus": 1}]
        (self.dir / "run.json").write_text(json.dumps(data), encoding="utf-8")
        out = self.go()
        self.assertEqual((out.code, self.transport.counted), ("BAD_EXCLUSIONS", []))  # after the input checks

    def test_mutation24_the_counts_exact_endings(self):  # 3c-10: detail texts, and a code 3b can't hold
        for exc, status, code, detail in (
                (LOOP.KeyRejected("x"), "failed", "MODEL_KEY_REJECTED", "the API refused the model key"),
                (LOOP.TransportError("OVERLOADED"), "retry", "OVERLOADED", "counting the corpus failed"),
                (LOOP.TransportError("not a code!"), "retry", "TRANSPORT_ERROR", "counting the corpus failed"),
                (LOOP.TransportError(None), "retry", "TRANSPORT_ERROR", "counting the corpus failed")):
            with self.subTest(code=code, exc=repr(exc)):
                self.setUp()
                t = RunTransport()
                t.count = exc
                out = self.go(t)
                self.assertEqual((out.status, out.code, out.detail), (status, code, detail))
                self.assertEqual(t.sent, [])

    def test_the_count_uses_the_prove_passs_model(self):
        self.make(self.N, models={"prove": {"model": "claude-opus-4-8", "effort": "high"},
                                  "disprove": {"model": "claude-opus-5-5", "effort": "high"}})
        self.go()
        self.assertEqual(self.transport.counted[0][0]["model"], "claude-opus-4-8")

    def test_over_the_limit_sends_nothing(self):
        for count, status in ((600000, "done"), (600001, "failed")):
            with self.subTest(count=count):
                for p in ("grade", "model-calls.jsonl", "prove.jsonl", "disprove.jsonl", "private"):
                    target = self.dir / p
                    if target.is_dir():
                        import shutil
                        shutil.rmtree(target)
                    elif target.exists():
                        target.unlink()
                t = RunTransport()
                t.count = count
                out = self.go(t)
                self.assertEqual(out.status, status)
                if status == "failed":
                    self.assertEqual((out.code, out.detail),
                                     ("CORPUS_TOO_LARGE", "the corpus is 600001 tokens, over the 600000 limit"))
                    self.assertEqual(t.sent, [])
                    self.assertEqual(out.spent_usd, 0)

    def test_count_errors(self):
        for exc, status, code in ((LOOP.KeyMissing("x"), "failed", "MODEL_KEY_MISSING"),
                                  (LOOP.KeyRejected("x"), "failed", "MODEL_KEY_REJECTED"),
                                  (LOOP.TransportError("OVERLOADED"), "retry", "OVERLOADED")):
            with self.subTest(code=code):
                t = RunTransport()
                t.count = exc
                out = self.go(t)
                self.assertEqual((out.status, out.code), (status, code))
                self.assertEqual(t.sent, [])

    def test_a_finished_run_is_not_counted(self):
        self.assertEqual(self.go().status, "done")
        out = self.go()
        self.assertEqual(out.status, "done")
        self.assertEqual(self.transport.counted, [])

    def test_a_transport_without_count_tokens_is_an_error(self):
        class SendOnly:
            def send(self, body, betas, on_event=None):  # pragma: no cover - never reached
                raise AssertionError("sent")
        with self.assertRaises(AttributeError):
            RUN.grade_run(self.dir, transport=SendOnly(), budget_usd=10.0, fetcher=FakeFetcher())

    def test_codes_a_retry_cannot_fix_fail_at_once(self):  # 3c-14
        self.assertEqual(set(RUN.PERMANENT_CODES), {"INVALID_REQUEST", "NOT_FOUND", "REQUEST_TOO_LARGE", "BILLING"})
        first = ids_of(1, 15)
        for code in sorted(RUN.PERMANENT_CODES):
            with self.subTest(code=code):
                for p in ("grade", "model-calls.jsonl", "private"):
                    target = self.dir / p
                    if target.is_dir():
                        import shutil
                        shutil.rmtree(target)
                    elif target.exists():
                        target.unlink()
                t = RunTransport(lambda kind, ids, n, body, code=code: LOOP.TransportError(code)
                                 if (kind, ids) == ("prove", first) else good(kind, ids))
                out = self.go(t)
                self.assertEqual((out.status, out.code), ("failed", code))
                self.assertEqual(t.n[("prove", first)], 1)  # no new attempt
                self.assertEqual(self.ledger("prove", "b001")["attempts"],
                                 [{"attempt": 1, "outcome": "error", "code": code}])
                self.assertNoPassFiles()

    def test_a_retryable_code_still_ends_retry(self):
        # QA's R14: an unknown HTTP_<status> (a 4xx among them), REDIRECTED and BAD_RESPONSE stay retryable too
        first = ids_of(1, 15)
        for code in ("OVERLOADED", "HTTP_418", "HTTP_499", "HTTP_301", "REDIRECTED", "BAD_RESPONSE", "TLS"):
            with self.subTest(code=code):
                self.setUp()
                t = RunTransport(lambda kind, ids, n, body, code=code: LOOP.TransportError(code)
                                 if (kind, ids) == ("prove", first) else good(kind, ids))
                out = self.go(t)
                self.assertEqual((out.status, out.code), ("retry", code))
                self.assertEqual(t.n[("prove", first)], 2)

    def test_review14_03_no_count_once_the_plan_has_settled_the_run(self):  # 3c-10 against 3b's endings
        self.put_ledger("prove", "b001", {"unit": "b001", "ids": list(ids_of(1, 15)),
                                          "attempts": [{"attempt": 1, "outcome": "incomplete",
                                                        "code": "PASS_INCOMPLETE"}]})
        t = RunTransport()
        t.count = LOOP.TransportError("OVERLOADED")
        out = self.go(t)
        self.assertEqual((out.status, out.code), ("failed", "PASS_INCOMPLETE"))
        self.assertEqual((t.counted, t.sent), ([], []))

    def test_review14_03_no_count_at_or_past_the_budget(self):
        (self.dir / "model-calls.jsonl").write_text(json.dumps({"run_id": "r-1", "cost_usd": 1.0}) + "\n",
                                                    encoding="utf-8")
        t = RunTransport()
        t.count = LOOP.TransportError("OVERLOADED")
        out = self.go(t, budget=1.0)
        self.assertEqual((out.status, out.code), ("failed", "BUDGET_EXCEEDED"))
        self.assertEqual((t.counted, t.sent), ([], []))

    def test_review14_04_a_permanent_code_from_the_count_fails_at_once(self):  # 3c-14 over 3c-10
        for code in sorted(RUN.PERMANENT_CODES):
            with self.subTest(code=code):
                t = RunTransport()
                t.count = LOOP.TransportError(code)
                out = self.go(t)
                self.assertEqual((out.status, out.code), ("failed", code))
                self.assertEqual(t.sent, [])

    def test_a_permanent_code_outranks_a_retry(self):  # RANKS: key, permanent, incomplete, budget, retry
        first, second = ids_of(1, 15), ids_of(16, 30)

        def behave(kind, ids, n, body):
            if (kind, ids) == ("prove", first):
                return LOOP.TransportError("OVERLOADED")
            if (kind, ids) == ("prove", second):
                return LOOP.TransportError("BILLING")
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual((out.status, out.code), ("failed", "BILLING"))
        self.assertEqual(RUN.RANKS, ("key", "permanent", "incomplete", "budget", "retry"))


class ReviewFifteen(Fixture):
    """Review 15 #07: a row holding text UTF-8 can't encode is never stored, so every later merge can write the run."""
    N = 3

    def test_r15_07_a_note_utf8_cannot_encode_is_never_stored(self):
        def behave(kind, ids, n, body):
            if kind == "prove" and n == 0:
                return answer([prove_row(i, note="Nothing found." + chr(0xD800)) for i in ids])
            return good(kind, ids)
        out = self.go(RunTransport(behave))
        self.assertEqual(out.status, "done")
        self.assertEqual(self.ledger("prove", "b001")["rows"], [prove_row(i) for i in ids_of(1, 3)])
        for kind in ("prove", "disprove"):
            for line in (self.dir / f"{kind}.jsonl").read_text(encoding="utf-8").splitlines():
                json.dumps(json.loads(line), ensure_ascii=False).encode("utf-8")  # what merge writes


if __name__ == "__main__":
    unittest.main()
