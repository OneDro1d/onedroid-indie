# SPDX-License-Identifier: Apache-2.0
"""Mutation round 25: builder tests for session.py's surviving mutants (step 2). Each test
names the survivor ids (mut25/survivors-session_py.json) it was written for. The fixtures are test_session.py's."""
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import grade_loop  # noqa: E402
import grade_request as R  # noqa: E402
import grade_run  # noqa: E402
import test_cli as TC  # noqa: E402
from test_session import (ABOUT, FOLLOW_UP, HOME, MODEL, PAGE, PREVIOUS, STATE, TIMEOUT, VERSION,  # noqa: E402
                          ListBase, Transcript, cid, env, fetched, g3_row, hook, make_previous, make_run, prove_row,
                          read_json, report, rows_for, run_cli, sha, unit_ids, write_json)


def setUpModule():
    import test_session
    test_session.setUpModule()


def tearDownModule():
    import test_session
    test_session.tearDownModule()


# Mutation round 25: session.py's survivors, by group; each test names the survivor ids it was written for ----------------

def deep(n):
    """JSON nested n levels deep: json.loads raises RecursionError on it."""
    return "[" * n + "]" * n


def filler(n, width=100, char="x"):
    return [char * (width - 1)] * n  # each line `width` characters with its newline


def md_heading(text, width):
    return ("# " + text).ljust(width - 1, "-")


def page_bytes(lines, newline=True):
    return ("\n".join(lines) + ("\n" if newline else "")).encode()


def graded(run, n, kinds=("prove", "disprove")):
    ids = [cid(i) for i in range(1, n + 1)]
    for kind in kinds:
        (run / f"{kind}.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows_for(kind, ids)), encoding="utf-8")
    return run


class BareFetcher:
    """A fetcher with only get: no log, no bodies of its own, an answer with only status and body."""

    def __init__(self, allowed_hosts=None, **kw):
        self.calls = []

    def get(self, url, **kw):
        self.calls.append(url)
        return {"status": 200, "body": b"<p>Bare body.</p>\n"}


class RedirectingFetcher:
    """Answers after a redirect, keeps its own log (keys unsorted) and bodies (a robots.txt first)."""

    def __init__(self, allowed_hosts=None, **kw):
        self.log, self.bodies = [], [b"User-agent: *\nAllow: /\n"]

    def get(self, url, **kw):
        body = b"<p>Moved here.</p>\n"
        self.bodies.append(body)
        self.log.append({"url": url, "status": 200, "host": "acme.example", "ip": "203.0.113.9", "bytes": len(body),
                         "ms": 7})
        return {"url": url, "final_url": "https://acme.example/new-status", "status": 200, "body": body,
                "content_type": "text/html", "headers": {}, "redirect": "https://acme.example/new-status"}


class MutationTwentyFive(ListBase):
    N = 91  # seven units a pass

    def ids(self, unit):
        return unit_ids(unit, self.N)

    def kept_follow_up(self, run=None, now=0.0, model=MODEL):
        """Lease the next prove unit at `now`; its answer is VR-04-clean but fails G3, so the lease keeps it."""
        import session
        with mock.patch.object(session, "_now", return_value=now):
            task = self.next(run=run)
            t = Transcript(task["task"])
            t.tool_turn()
            kept = [g3_row(i) for i in self.ids(task["unit"])]
            t.handback(report(task["unit"], kept), model=model or MODEL)
            if model is None:  # a message that names no model
                for e in t.entries:
                    if e["type"] == "assistant" and e["message"]["id"] == f"msg_{t.n:04d}":
                        e["message"].pop("model")
            reason = self.assertOutcome(self.accept(t), "FOLLOW_UP")
        return task, t, kept, reason

    def unit_statuses(self, unit, run=None):
        return {r["turn"]: r["status"] for r in self.calls(run) if r["unit"] == unit}

    def paged_run(self, name, pages):
        code, _out, err = self.init(name, "--no-previous-run", sources=[{"url": url} for url, _n, _b in pages])
        self.assertEqual(code, 0, err)
        return fetched(self.root / name, pages)

    def prefetch_run(self, name):
        """A run whose first claim quotes one https URL on its host that the cache doesn't hold."""
        run = make_run(self.root, name=name, n=3)
        claims = [json.loads(x) for x in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
        claims[0]["claim"] = "Status lives at https://acme.example/status today"
        for c in claims:
            c["sources"] = [{"url": "https://acme.example", "locator": "sources/page.html L1"}]
        (run / "claims.jsonl").write_text("".join(json.dumps(c) + "\n" for c in claims), encoding="utf-8")
        (run / "checks.jsonl").unlink()
        (run / "http-bodies").mkdir()  # fetch made it already
        (run / "http-cache.json").write_text(json.dumps({"https://acme.example": {
            "status": 200, "sha256": sha(PAGE), "bytes": len(PAGE)}}, indent=1, sort_keys=True) + "\n",
            encoding="utf-8")
        return run

    # refusals and outcome lines ---------------------------------------------------------------------------------------

    def test_m25_run_json_is_written_as_fetch_writes_it(self):  # 254 79 156 80
        import session
        run = make_run(self.root, name="acme-utf8", n=self.N, publisher="Acmé Ltd")
        task = self.next(run=run)
        t = Transcript(task["task"])
        t.tool_turn(model="claude-opus-5")  # so the hook writes run.json's model_differs
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        self.assertOutcome(self.accept(t), "ACCEPTED")
        meta = read_json(run / "run.json")
        self.assertEqual((run / "run.json").read_bytes(), (json.dumps(meta, indent=1, ensure_ascii=False) + "\n").encode())
        self.assertIn("Acmé".encode(), (run / "run.json").read_bytes())
        run = make_run(self.root, name="acme-full", n=self.N)  # a write that fails: no temporary file left, and it raises
        task = self.next(run=run)
        t = Transcript(task["task"])
        t.tool_turn(model="claude-opus-5")
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        real = os.replace

        def full(src, dst, *args, **kw):
            if pathlib.Path(dst).name == "run.json":
                raise OSError(28, "No space left on device")
            return real(src, dst, *args, **kw)
        with mock.patch.object(session.os, "replace", side_effect=full):
            code, out, err = self.accept(t)
        self.assertEqual((code, out), (3, ""))
        self.assertTrue(err.startswith("STAGE_ERROR: grade accept: OSError: "), err)
        self.assertEqual([p.name for p in run.iterdir() if p.name.startswith(".run.json")], [])
        self.assertNotIn("rows", self.ledger("prove", "b001", run))  # the ending isn't stored after the failure

    def test_m25_a_broken_ledger_is_refused_before_anything_is_written(self):  # 78 102 103 (19 22 26: equivalent)
        detail = "grade/prove/b001.json is broken: not a ledger for b001"
        for name, argv in (("next", ["grade", "next", None, "--pass", "prove"]), ("finish", ["grade", "finish", None]),
                           ("draw", ["holdout", "draw", None])):
            with self.subTest(name):
                run = make_run(self.root, name=f"broken-{name}", n=self.N)
                if name == "draw":
                    graded(run, self.N)
                (run / "grade" / "prove").mkdir(parents=True)
                (run / "grade" / "prove" / "b001.json").write_text("{}", encoding="utf-8")
                before = TC.tree(run)
                got = self.assertRefused(run_cli([run if a is None else a for a in argv]), "INPUT_INVALID", run, before)
                self.assertEqual(got, detail)
                self.assertFalse((run / ".locks").exists())  # refused before the lock, so not even a lock file
        task = self.next()  # and the hook, on another unit's broken ledger
        t = Transcript(task["task"])
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        (self.run / "grade" / "prove" / "b002.json").write_text("{}", encoding="utf-8")
        self.assertEqual(self.accept(t), (0, "", "REFUSED INPUT_INVALID: grade/prove/b002.json is broken: not a "
                                                 "ledger for b002\n"))

    def test_m25_the_hook_reads_the_ledger_again_under_the_lock(self):  # 54
        import session
        task = self.next()
        t = Transcript(task["task"])
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        ended = {"unit": "b001", "ids": self.ids("b001"),
                 "attempts": [{"attempt": 1, "outcome": "incomplete", "code": "TURN_LIMIT"}]}
        real = session.decide

        def racing(*args, **kw):  # another accept ends the attempt; the lease file is left as it was
            out = real(*args, **kw)
            grade_run._save_ledger(self.run, "prove", "b001", dict(ended))
            return out
        with mock.patch.object(session, "decide", side_effect=racing):
            self.assertEqual(self.accept(t), (0, "", "REFUSED stale\n"))
        self.assertEqual(self.ledger("prove", "b001"), ended)
        self.assertEqual(self.calls(), [])

    def test_m25_refusal_details_are_exact(self):  # 275 253
        meta = read_json(self.run / "run.json")
        write_json(self.run / "run.json", {**meta, "models": {"prove": {"model": "claude-opus-5"}}})
        got = self.assertRefused(run_cli(["grade", "next", self.run, "--pass", "prove"]), "MODELS_UNSUPPORTED")
        self.assertEqual(got, "a session run grades with claude-opus-5-5 at effort high, as its agents pin them; "
                              "run.json models names claude-opus-5 at high for prove")
        write_json(self.run / "run.json", {**meta, "exclusions": [{"kind": "nope"}]})
        got = self.assertRefused(run_cli(["grade", "next", self.run, "--pass", "prove"]), "BAD_EXCLUSIONS")
        self.assertEqual(got, "an exclusion rule locate.py refuses: [{'kind': 'nope'}]")  # corpus's detail, whole

    def test_m25_hook_outcome_lines_are_exact(self):  # 217 175 176 177 178 99 83 98 179 100 101
        task = self.next()
        t = Transcript(task["task"])
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        path = t.write(self.transcript_path())
        bad_input = "IGNORED input: not the SubagentStop hook's JSON"
        no_transcript = "IGNORED transcript: agent_transcript_path can't be read"
        five = json.loads(hook(path))
        five["agent_transcript_path"] = 5
        cases = [("nope", bad_input), ("[]", bad_input), (deep(100000), bad_input),
                 (hook(path, agent_type="general-purpose"),
                  "IGNORED agent_type: not argus-claims:prover or argus-claims:disprover"),
                 (hook(self.root / "gone.jsonl"), no_transcript), (json.dumps(five), no_transcript),
                 (hook("bad\x00path"), no_transcript),
                 (hook(Transcript("Please grade.").write(self.transcript_path())),
                  "IGNORED task line: the transcript holds no argus-claims task line")]
        for stdin, line in cases:
            with self.subTest(line=line, stdin=stdin[:30]):
                self.assertEqual(run_cli(["grade", "accept", "--from-hook"], stdin=stdin), (0, "", line + "\n"))
        svc = make_run(self.root, name="svc-r1", door="service", n=self.N)
        st = Transcript(f"ARGUS-CLAIMS-TASK run={svc.resolve()} pass=prove unit=b001 attempt=1 lease={'0' * 32}")
        st.handback("x")
        self.assertEqual(self.accept(st), (0, "", "REFUSED WRONG_DOOR: grade accept is the session door; this run is "
                                                  "the service door's\n"))
        (self.run / "claims.jsonl").write_text("{}\n", encoding="utf-8")
        self.assertEqual(self.accept(t), (0, "", "REFUSED CLAIMS_BAD: claims.jsonl line 1 isn't a claim (a JSON "
                                                 "object with an id C-nnn, a claim and sources)\n"))

    # the transcript and the report ------------------------------------------------------------------------------------

    def test_m25_transcript_lines_entries_and_blocks(self):  # 164 163 85 257 87 88 86
        task = self.next()
        image = {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "AA=="}}
        t = Transcript([image, {"type": "text", "text": task["task"]}])  # the task line in the first TEXT block
        t.entries.insert(0, {"type": "summary", "summary": "an earlier conversation"})  # not the first user entry
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        t.entries.append({"type": "user", "isSidechain": True, "version": VERSION,  # a user entry: no row, no report
                          "message": {"role": "user", "id": "msg_user", "content": [
                              {"type": "tool_use", "id": "x", "name": "SubagentHandback",
                               "input": {"message": "not the answer"}}]}})
        path = t.write(self.transcript_path())
        path.write_bytes(b"not json at all\n" + path.read_bytes() + deep(100000).encode() + b"\n")
        self.assertOutcome(run_cli(["grade", "accept", "--from-hook"], stdin=hook(path)), "ACCEPTED")
        self.assertEqual([(r["unit"], r["turn"], r["status"]) for r in self.calls()], [("b001", 1, "ok")])
        task = self.next()
        t = Transcript([image])  # the first user entry holds no text block
        t.handback(report("b002", rows_for("prove", self.ids("b002"))))
        self.assertEqual(self.accept(t), (0, "", "IGNORED task line: the transcript holds no argus-claims task line\n"))

    def test_m25_report_texts_that_do_not_parse(self):  # 89 166 167 165 90 168
        not_json = f"{FOLLOW_UP}\n{grade_loop.NOT_JSON}"

        def first(text):
            task = self.next()
            t = Transcript(task["task"])
            t.handback(text(task["unit"]))
            return task, t, self.accept(t)
        self.assertEqual(self.assertOutcome(first(lambda u: deep(100000))[2], "FOLLOW_UP"), not_json)  # b001
        self.assertEqual(self.assertOutcome(first(lambda u: "```\nnot json\n```")[2], "FOLLOW_UP"), not_json)  # b002
        self.assertEqual(self.assertOutcome(first(lambda u: f"```\n{deep(100000)}\n```")[2], "FOLLOW_UP"), not_json)
        fenced = [dict(prove_row(i), note="Run ```acme --help``` to see.") for i in self.ids("b004")]
        self.assertEqual(self.assertOutcome(first(lambda u: "```json\n" + report(u, fenced) + "\n```")[2], "FOLLOW_UP"),
                         not_json)  # a block holding ``` isn't exactly one fenced block
        done = first(lambda u: json.dumps({"rows": rows_for("prove", self.ids(u))}))[2]  # b005: no unit
        self.assertEqual(self.assertOutcome(done, "FOLLOW_UP"), f"{FOLLOW_UP}\nanswer: no unit; this agent's unit is b005")
        task, t, done = first(lambda u: report(u, [{"id": "C-001"}]))  # b006
        t.follow_up(self.assertOutcome(done, "FOLLOW_UP"))
        t.handback("still not JSON")
        self.assertOutcome(self.accept(t), "INCOMPLETE PASS_INCOMPLETE")
        self.assertEqual(self.ledger("prove", task["unit"])["attempts"],
                         [{"attempt": 1, "outcome": "incomplete", "code": "PASS_INCOMPLETE"}])

    # records ----------------------------------------------------------------------------------------------------------

    def test_m25_the_answer_rows_status_on_each_ending(self):  # 169 215 91 214 47 170 171 216
        import session
        task = self.next()  # b001: an old Claude Code
        t = Transcript(task["task"], version="2.1.270")
        t.tool_turn()
        t.handback(report("b001", rows_for("prove", self.ids("b001"))))
        self.assertOutcome(self.accept(t), "INCOMPLETE CLAUDE_CODE_TOO_OLD")
        self.assertEqual(self.unit_statuses("b001"), {1: "ok", 2: "invalid"})
        task = self.next()  # b002: VR-04 fails twice
        t = Transcript(task["task"])
        t.handback(report("b002", [{"id": "C-016"}]))
        t.follow_up(self.assertOutcome(self.accept(t), "FOLLOW_UP"))
        t.handback(report("b002", [{"id": "C-016"}]))
        self.assertOutcome(self.accept(t), "INCOMPLETE PASS_INCOMPLETE")
        self.assertEqual(self.unit_statuses("b002"), {1: "invalid", 2: "invalid"})
        task = self.next()  # b003: the answer as plain text (last_assistant_message): its message holds it
        t = Transcript(task["task"])
        text = report("b003", [{"id": "C-031"}])
        t.text(text)
        self.assertOutcome(self.accept(t, last=text), "FOLLOW_UP")
        self.assertEqual(self.unit_statuses("b003"), {1: "invalid"})
        _task, t, kept, reason = self.kept_follow_up()  # b004: kept, then past the turn limit with a clean answer
        t.follow_up(reason)
        for _ in range(session.SESSION_TURNS):
            t.tool_turn()
        t.handback(report("b004", rows_for("prove", self.ids("b004"))))
        self.assertOutcome(self.accept(t), "ACCEPTED")
        self.assertEqual(self.ledger("prove", "b004")["rows"], kept)  # the turn limit keeps the kept answer
        statuses = self.unit_statuses("b004")
        self.assertEqual((statuses[2], statuses[len(statuses)]), ("ok", "invalid"))
        _task, t, kept, reason = self.kept_follow_up()  # b005: kept, then a VR-04-clean answer that fails G3 too
        t.follow_up(reason)
        second = [dict(g3_row(i), note="Read again.") for i in self.ids("b005")]
        t.handback(report("b005", second))
        self.assertOutcome(self.accept(t), "ACCEPTED")
        ledger = self.ledger("prove", "b005")
        self.assertEqual((ledger["rows"], ledger["attempts"]), (second, [{"attempt": 1, "outcome": "ok", "followed_up": True}]))
        self.assertEqual(len(ledger["g3"]), 15)
        self.assertEqual(self.unit_statuses("b005"), {1: "ok", 2: "invalid", 3: "ok"})
        # Last, since a split leases its halves next. b006: past the turn limit, nothing kept: its 15 claims are split.
        task = self.next()
        t = Transcript(task["task"])
        for _ in range(session.SESSION_TURNS):
            t.tool_turn()
        t.handback(report("b006", rows_for("prove", self.ids("b006"))))
        self.assertOutcome(self.accept(t), "SPLIT TURN_LIMIT")
        self.assertEqual(self.unit_statuses("b006")[session.SESSION_TURNS + 1], "invalid")

    def test_m25_the_unknown_row_and_a_message_with_no_model(self):  # 48-52 92-96 21 172
        import session
        task = self.next()
        t = Transcript(task["task"])
        text = report("b001", rows_for("prove", self.ids("b001")))
        path = t.write(self.transcript_path(), extra=b'{"type": "assistant", "mess\n')
        self.assertOutcome(run_cli(["grade", "accept", "--from-hook"], stdin=hook(path, last=text)), "ACCEPTED")
        row = {k: v for k, v in self.calls()[0].items() if k != "created_at"}
        self.assertEqual(row, {"pass": "prove", "unit": "b001", "attempt": 1, "turn": None, "model_requested": MODEL,
                               "model_served": "unknown", "request_id": None, "input_tokens": None,
                               "cache_read_tokens": None, "cache_write_tokens": None, "output_tokens": None,
                               "cost_usd": None, "stop_reason": None, "latency_ms": None,
                               "prompt_sha256": session.prompt_sha256("prove"), "status": "ok", "run_id": "acme-r1"})
        task = self.next()
        t = Transcript(task["task"])
        t.handback(report("b002", rows_for("prove", self.ids("b002"))))
        for e in t.entries:
            if e["type"] == "assistant":
                e["message"].pop("model")
        self.assertOutcome(self.accept(t), "ACCEPTED")
        self.assertEqual(self.calls()[1]["model_served"], "unknown")
        self.assertNotIn("model_differs", read_json(self.run / "run.json"))

    def test_m25_model_differs_is_written_once(self):  # 97 174 53
        inode = None
        for unit in ("b001", "b002"):
            task = self.next()
            t = Transcript(task["task"])
            t.tool_turn(model="claude-opus-5")
            t.handback(report(unit, rows_for("prove", self.ids(unit))))
            self.assertOutcome(self.accept(t), "ACCEPTED")
            if inode is None:
                inode = (self.run / "run.json").stat().st_ino
        self.assertIs(read_json(self.run / "run.json")["model_differs"], True)
        self.assertEqual((self.run / "run.json").stat().st_ino, inode)  # not written again

    def test_m25_the_kept_rows_model_at_expiry(self):  # 160 212 234 235 255 256 213
        import session
        for name, model, differs in (("other", "claude-opus-5", True), ("same", MODEL, False), ("none", None, False)):
            with self.subTest(name):
                run = make_run(self.root, name=f"held-{name}", n=self.N)
                _task, _t, kept, _reason = self.kept_follow_up(run=run, model=model)
                self.assertNotIn("model_differs", read_json(run / "run.json"))  # its row is held back so far
                with mock.patch.object(session, "_now", return_value=5000.0):
                    self.next(run=run)
                self.assertEqual(self.ledger("prove", "b001", run)["rows"], kept)
                self.assertEqual(read_json(run / "run.json").get("model_differs", False), differs)

    # leases, expiry, units --------------------------------------------------------------------------------------------

    def test_m25_a_kept_answer_without_its_lines_is_left_started(self):  # 158 159
        import session
        other = {("prove", "b001", 1): ([prove_row(i) for i in self.ids("b001")], {})}
        for name, settled in (("none", {}), ("other", other)):
            with self.subTest(name):
                run = make_run(self.root, name=f"settle-{name}", n=self.N)
                self.kept_follow_up(run=run)
                with mock.patch.object(session, "settle_kept", return_value=settled), \
                        mock.patch.object(session, "_now", return_value=5000.0):
                    self.assertEqual(self.next(run=run)["unit"], "b002")
                self.assertEqual(self.ledger("prove", "b001", run)["attempts"], [{"attempt": 1, "outcome": "started"}])

    def test_m25_a_lease_that_does_not_read_or_holds_whole_seconds(self):  # 81 82 157
        for name, content in (("broken", "{"), ("deep", deep(100000))):
            with self.subTest(name):
                run = make_run(self.root, name=f"lease-{name}", n=self.N)
                self.next(run=run)
                (run / "leases" / "prove" / "b001.json").write_text(content, encoding="utf-8")
                line = self.next(run=run)  # a lease that can't be read counts as run out
                self.assertEqual((line["unit"], line["attempt"]), ("b001", 2))
        run = make_run(self.root, name="lease-int", n=self.N)
        self.next(run=run)
        lease = self.lease("prove", "b001", run)
        write_json(run / "leases" / "prove" / "b001.json", {**lease, "expires_at": 4102444800})  # an int, in 2100
        self.assertEqual(self.next(run=run)["unit"], "b002")
        self.assertEqual(self.ledger("prove", "b001", run)["attempts"], [{"attempt": 1, "outcome": "started"}])

    def test_m25_a_split_unit_is_graded_through_its_halves(self):  # 210
        ids = [cid(i) for i in range(1, self.N + 1)]
        ok = [{"attempt": 1, "outcome": "ok"}]
        for kind in ("prove", "disprove"):
            for k, batch in enumerate(R.batches(ids), 1):
                unit = f"b{k:03d}"
                if (kind, unit) == ("prove", "b001"):
                    grade_run._save_ledger(self.run, kind, unit, {"unit": unit, "ids": batch, "attempts": [
                        {"attempt": 1, "outcome": "split"}], "into": ["b001.1", "b001.2"]})
                    for half, half_ids in zip(("b001.1", "b001.2"), grade_run._halves(batch)):
                        grade_run._save_ledger(self.run, kind, half, {"unit": half, "ids": half_ids, "attempts": ok,
                                                                      "rows": rows_for(kind, half_ids)})
                else:
                    grade_run._save_ledger(self.run, kind, unit, {"unit": unit, "ids": batch, "attempts": ok,
                                                                  "rows": rows_for(kind, batch)})
        self.assertEqual(run_cli(["grade", "finish", self.run]), (0, '{"status": "done"}\n', ""))

    def test_m25_the_nothing_to_take_counts(self):  # 276 277 286
        import session
        expired = [{"attempt": 1, "outcome": "error", "code": "LEASE_EXPIRED"},
                   {"attempt": 2, "outcome": "error", "code": "LEASE_EXPIRED"}]
        grade_run._save_ledger(self.run, "prove", "b003", {  # rows, and an ending in its attempts: done, not ended
            "unit": "b003", "ids": self.ids("b003"), "attempts": expired + [{"attempt": 3, "outcome": "ok"}],
            "rows": rows_for("prove", self.ids("b003"))})
        grade_run._save_ledger(self.run, "prove", "b004", {"unit": "b004", "ids": self.ids("b004"), "attempts": expired})
        with mock.patch.object(session, "_now", return_value=0.0):
            self.assertOutcome(self.answered("prove", rows_for("prove", self.ids("b001")))[2], "ACCEPTED")
            self.next()  # b002
        with mock.patch.object(session, "_now", return_value=1000.0):
            self.assertEqual(self.next()["unit"], "b002")  # attempt 2
        with mock.patch.object(session, "_now", return_value=2000.0):
            self.assertEqual([self.next()["unit"] for _ in range(3)], ["b005", "b006", "b007"])  # b002 ended
            line = self.next()
        self.assertEqual(line, {"pass": "prove", "unit": None, "leased": 3, "done": 2, "ended": 2})

    # list ------------------------------------------------------------------------------------------------------------

    def test_m25_read_file_nests_at_most_100_levels(self):  # 6 45 46
        run = self.listed_run(previous="none")
        self.list_next(run)

        def nested(levels):  # the file nests 2 + levels deep: the object, the shard's object, then `levels` lists
            value = []
            for _ in range(levels - 1):
                value = [value]
            return {"s001": {"new": value, "reworded": []}, "s002": {"new": [], "reworded": []}}
        before = TC.tree(run)
        got = self.assertRefused(self.accept_list(run, nested(99)), "PROPOSALS_INVALID", run, before)  # 101 levels
        self.assertEqual(got, "proposals: nested deeper than 100 levels")
        code, _out, err = self.accept_list(run, nested(98))  # 100 levels: read, and its odd proposal rejected
        self.assertEqual(code, 0, err)

    def test_m25_reading_the_previous_run(self):  # 104 105 106 238 55 56 107 182 183 184 108 185
        for name, content in (("bad-json", "{"), ("deep", deep(100000))):
            with self.subTest(init=name):
                prev = make_previous(self.root, name=f"prev-{name}")
                (prev / "run.json").write_text(content, encoding="utf-8")
                self.assertRefused(self.init(f"init-{name}", "--previous-run", prev), "PREVIOUS_RUN_INVALID")
        prev = make_previous(self.root, name="prev-hw", claims=[dict(PREVIOUS[0], id="C-120")], high=3,
                             judge={"note": {}, "C-123": {}})
        run = self.listed_run("hw", previous=prev)
        self.list_next(run)
        self.assertEqual(read_json(run / "lister" / "plan.json")["id_high_water"], 123)
        refusals = {"not-text": (lambda run, prev: write_json(run / "run.json", {**read_json(run / "run.json"),
                                                                                  "previous_run": 5}),
                                 'run.json\'s previous_run is neither a folder nor "none"'),
                    "claims-gone": (lambda run, prev: (prev / "claims.jsonl").unlink(), None)}
        for name, (spoil, detail) in refusals.items():
            with self.subTest(refusal=name):
                prev = make_previous(self.root, name=f"prev-r-{name}")
                run = self.listed_run(f"r-{name}", previous=prev)
                spoil(run, prev)
                got = self.assertRefused(run_cli(["list", "next", run]), "PREVIOUS_RUN_INVALID")
                if detail:
                    self.assertEqual(got, detail)
        tolerated = {"bad-json": "{", "deep": deep(100000), "a-list": "[]",
                     "text-high": json.dumps({"domain": "acme.example", "id_high_water": "99"})}
        for name, content in tolerated.items():
            with self.subTest(tolerated=name):
                prev = make_previous(self.root, name=f"prev-t-{name}")
                run = self.listed_run(f"t-{name}", previous=prev)
                (prev / "run.json").write_text(content, encoding="utf-8")  # read after init: skipped, best effort
                self.list_next(run)
                self.assertEqual(read_json(run / "lister" / "plan.json")["id_high_water"], 7)

    def test_m25_reading_the_pages(self):  # 109 110-117 186 57 118 119 187-191 219 218 181 23 24
        def remove_then_mkdir(path):
            path.unlink()
            path.mkdir()

        def rules(value):
            return lambda r: write_json(r / "run.json", {**read_json(r / "run.json"), "exclusions": value})
        unlisted, missing = "request-sources.json missing or unreadable", "http-cache.json isn't JSON"
        refusals = [
            ("no-sha", lambda r: (r / "sources.sha256").unlink(), "SOURCES_UNLISTED",
             "sources.sha256 is missing or isn't UTF-8"),
            ("colon", lambda r: (r / "sources.sha256").write_text(f"{'0' * 64}  elsewhere/x: y.md\n",
                                                                  encoding="utf-8"), "SOURCE_MISSING",
             "elsewhere/x: y.md"),
            ("no-request", lambda r: (r / "request-sources.json").unlink(), "INPUT_INVALID", unlisted),
            ("bad-request", lambda r: (r / "request-sources.json").write_text("{", encoding="utf-8"), "INPUT_INVALID",
             unlisted),
            ("deep-request", lambda r: (r / "request-sources.json").write_text(deep(100000), encoding="utf-8"),
             "INPUT_INVALID", unlisted),
            ("cache-dir", lambda r: remove_then_mkdir(r / "http-cache.json"), "INPUT_INVALID", missing),
            ("bad-cache", lambda r: (r / "http-cache.json").write_text("{", encoding="utf-8"), "INPUT_INVALID",
             missing),
            ("deep-cache", lambda r: (r / "http-cache.json").write_text(deep(100000), encoding="utf-8"),
             "INPUT_INVALID", missing),
            ("gone-file", lambda r: (r / "sources" / "home.md").unlink(), "SOURCE_MISSING", "sources/home.md"),
            ("dir-file", lambda r: remove_then_mkdir(r / "sources" / "home.md"), "SOURCE_MISSING", "sources/home.md"),
            ("rule-key", rules([{"kind": "markers", "files": "*.md"}]), "BAD_EXCLUSIONS",
             "an exclusion rule can't be applied to sources/home.md"),
            ("rule-type", rules([{"kind": "markers", "files": 5, "start": "a", "end": "b"}]), "BAD_EXCLUSIONS",
             "an exclusion rule can't be applied to sources/home.md"),
            ("rule-attr", rules([5]), "BAD_EXCLUSIONS", "an exclusion rule can't be applied to sources/home.md"),
            ("rule-value", rules([{"kind": "nope"}]), "BAD_EXCLUSIONS",
             "an exclusion rule can't be applied to sources/home.md"),
        ]
        for name, spoil, code, detail in refusals:
            with self.subTest(name):
                run = self.listed_run(f"pg-{name}", previous="none")
                spoil(run)
                self.assertEqual(self.assertRefused(run_cli(["list", "next", run]), code), detail)
        run = self.listed_run("pg-cache-list", previous="none")
        (run / "http-cache.json").write_text("[]", encoding="utf-8")  # no entry is any page's
        self.assertEqual(self.list_next(run), [])
        self.assertEqual(read_json(run / "lister" / "plan.json")["shards"], [])
        run = self.listed_run("pg-dup", previous="none")
        (run / "request-sources.json").write_text(json.dumps(self.SOURCES + [{"url": "https://acme.example/"}]),
                                                  encoding="utf-8")
        self.list_next(run)
        self.assertEqual([s["page"] for s in read_json(run / "lister" / "plan.json")["shards"]],
                         ["https://acme.example/", "https://acme.example/about"])  # a URL asked twice is one page

    def test_m25_shard_plans_exactly(self):  # 5 59 60 192 239 240 221 258 242 121 193 243 287 122 222 241 120 58 288
        p1 = []
        for k, (fillers, tail) in enumerate(((598, 100), (598, 100), (397, 200), (598, 100), (998, 100)), 1):
            p1 += [md_heading(f"H{k}", 100)] + filler(fillers) + ["y" * (tail - 1)]
        p2 = ["a" * 99999, md_heading("Two", 100)] + filler(699)
        p3 = filler(1500) + [md_heading("Last", 20000)]
        p5 = filler(1000) + [md_heading("Half", 60001)]
        p6 = ["<p>" + "x" * 92 + "</p>"] * 1000 + ["# PAGE: https://acme.example/p2".ljust(99, "-")] + \
             ["<p>" + "x" * 92 + "</p>"] * 699
        u = "https://acme.example/"
        pages = [(u + "p1", "p1.md", page_bytes(p1)), (u + "p2", "p2.md", page_bytes(p2)),
                 (u + "p3", "p3.md", page_bytes(p3)), (u + "p4", "p4.md", page_bytes(p3, newline=False)),
                 (u + "p5a", "p5a.md", page_bytes(filler(1000) + ["# Half".ljust(60000, "-")], newline=False)),
                 (u + "p5b", "p5b.md", page_bytes(p5)), (u + "p6", "p6.html", page_bytes(p6))]
        self.assertEqual([len(b) for _u, _n, b in pages], [320000, 170000, 170000, 169999, 160000, 160001, 170000])
        run = self.paged_run("plans", pages)
        lines = self.list_next(run)
        want = [("p1", 1, 1599), ("p1", 1600, 3199), ("p2", 1, 1), ("p2", 2, 701), ("p3", 1, 1500),
                ("p3", 1501, 1501), ("p4", 1, 1500), ("p4", 1501, 1501), ("p5a", 1, 1001), ("p5b", 1, 1000),
                ("p5b", 1001, 1001), ("p6", 1, 1000), ("p6", 1001, 1700)]
        plan = read_json(run / "lister" / "plan.json")["shards"]
        self.assertEqual([(s["page"], s["first"], s["last"]) for s in plan], [(u + p, a, b) for p, a, b in want])
        for shard, line in zip(plan, lines):  # each task's lines are its own range's
            numbers = [int(n) for n in re.findall(r"^L(\d+)\| ", line["task"].split("## Lines\n", 1)[1], re.M)]
            self.assertTrue(numbers and shard["first"] <= min(numbers) and max(numbers) <= shard["last"], shard)

    def test_m25_the_lister_task_text_exactly(self):  # 278 279 223 123 259 260
        index = b"Acme ships every Monday.\nAcme sells red bikes.\nAcme closes on Sundays.\n"
        claims = [{"id": f"C-00{k}", "claim": text, "kind": "status", "checkability": "A", "status": "new",
                   "sources": [{"url": "https://acme.example/INDEX", "locator": "sources/index.md L1"}]}
                  for k, text in ((1, "Acme ships every Monday."), (2, "Acme closes on Sundays."),
                                  (3, "Acme sells blue bikes."))]
        prev = make_previous(self.root, name="prev-index", claims=claims, high=3)
        sources = [{"url": "https://acme.example/INDEX"}, {"url": "https://acme.example/empty"}]
        code, _out, err = self.init("idx", "--previous-run", prev, sources=sources)
        self.assertEqual(code, 0, err)
        run = fetched(self.root / "idx", [("https://acme.example/INDEX", "index.md", index),
                                          ("https://acme.example/empty", "empty.md", b"Nothing to see here.\n")])
        lines = self.list_next(run)
        head = f"ARGUS-CLAIMS-LISTER run={run.resolve()} shard="
        self.assertEqual(lines[0]["task"], head + "s001\n\n## Page\nhttps://acme.example/INDEX: sources/index.md, "
                         "lines 1-3\n\n## Already listed, do not repeat\nC-001: Acme ships every Monday.\nC-002: Acme "
                         "closes on Sundays.\n\n## Candidates for reworded\nC-003: Acme sells blue bikes.\n\n## Lines\n"
                         "L1| Acme ships every Monday.\nL2| Acme sells red bikes.\nL3| Acme closes on Sundays.")
        self.assertEqual(lines[1]["task"], head + "s002\n\n## Page\nhttps://acme.example/empty: sources/empty.md, "
                         "lines 1-1\n\n## Already listed, do not repeat\n(none)\n\n## Candidates for reworded\n(none)"
                         "\n\n## Lines\nL1| Nothing to see here.")

    def test_m25_the_list_files_byte_for_byte(self):  # 280 281 290 291 62 63 129 130 224-227 131
        url, body = "https://acme.example/café", "Café opens at nine.\nWe roast our own beans.\n".encode()
        run = self.paged_run("caf-r1", [(url, "cafe.md", body)])
        self.list_next(run)
        plan = read_json(run / "lister" / "plan.json")
        self.assertEqual((run / "lister" / "plan.json").read_bytes(),
                         (json.dumps(plan, indent=1, ensure_ascii=False) + "\n").encode())
        self.assertIn("café".encode(), (run / "lister" / "plan.json").read_bytes())
        proposals = {"s001": {"new": [{"text": "Café opens at nine.", "kind": "status", "checkability": "A"},
                                      {"text": "Café never closes.", "kind": "status", "checkability": "A"}],
                              "reworded": []}}
        code, _out, err = self.accept_list(run, proposals)
        self.assertEqual(code, 0, err)
        self.assertEqual((run / "lister-rejects.jsonl").read_bytes(), '{"shard": "s001", "proposed_text": "Café never '
                         'closes.", "reason": "not-verbatim"}\n'.encode())
        claim = {"id": "C-001", "claim": "Café opens at nine.", "sources": [{"url": url, "locator": "sources/cafe.md L1"}],
                 "kind": "status", "checkability": "A", "status": "new"}
        self.assertEqual((run / "claims.jsonl").read_bytes(), (json.dumps(claim, ensure_ascii=False) + "\n").encode())
        self.assertEqual((run / "claims.md").read_text(encoding="utf-8"),
                         "# Claims: Acme (acme.example)\n\nListed for run caf-r1: 1 claims, in claims.jsonl. The pages "
                         "the lister read:\n\n| url | file | status | bytes | sha256 |\n|---|---|---|---|---|\n"
                         f"| {url} | sources/cafe.md | 200 | {len(body)} | {sha(body)} |\n")

    def test_m25_proposals_that_are_not_the_shape(self):  # 61 282 128
        run = self.listed_run(previous="none")
        self.list_next(run)
        shape = "proposals: an object of each planned shard to {new: [...], reworded: [...]}"
        for value in (5, None, "s001"):
            with self.subTest(value=value):
                self.assertEqual(self.assertRefused(self.accept_list(run, value), "PROPOSALS_INVALID"), shape)
        value = {"s001": {"new": [], "reworded": {}}, "s002": {"new": [], "reworded": []}}
        self.assertEqual(self.assertRefused(self.accept_list(run, value), "PROPOSALS_INVALID"),
                         "proposals: s001 must be {new: [...], reworded: [...]}")
        self.assertEqual(self.assertRefused(run_cli(["list", "accept", run, self.root / "none.json"]),
                                            "PROPOSALS_INVALID"), "proposals: the file can't be read")

    def test_m25_a_plan_that_does_not_read_is_not_planned(self):  # 124 125 126 127
        run = self.listed_run(previous="none")
        p = {"s001": {"new": [], "reworded": []}, "s002": {"new": [], "reworded": []}}
        for name, content in (("bad-json", "{"), ("deep", deep(100000)),
                              ("no-shards", json.dumps({"previous_run": "none", "id_high_water": 0})),
                              ("shard-not-object", json.dumps({"previous_run": "none", "id_high_water": 0,
                                                               "shards": [5]}))):
            with self.subTest(name):
                (run / "lister").mkdir(exist_ok=True)
                (run / "lister" / "plan.json").write_text(content, encoding="utf-8")
                self.assertRefused(self.accept_list(run, p), "NOT_PLANNED")

    # check's pre-fetch -----------------------------------------------------------------------------------------------

    def test_m25_the_pre_fetch_records_any_fetchers_answer(self):  # 134 200 135 201 202 245-250 263-269 284 285 292 136 228
        import session
        run = self.prefetch_run("pf-bare")
        with mock.patch.object(session.F, "Fetcher", BareFetcher):
            self.assertEqual(run_cli(["check", run])[0], 0)
        body = b"<p>Bare body.</p>\n"
        self.assertEqual(read_json(run / "http-cache.json")["https://acme.example/status"],
                         {"status": 200, "sha256": sha(body), "bytes": len(body)})
        self.assertEqual((run / "http-bodies" / sha(body)).read_bytes(), body)
        log = [json.loads(x) for x in (run / "fetch-log.jsonl").read_text(encoding="utf-8").splitlines()]
        self.assertEqual(log, [{"run_id": "pf-bare", "url": "https://acme.example/status", "host": "acme.example",
                                "ip": None, "status": 200, "bytes": len(body), "ms": 0}])

    def test_m25_the_pre_fetch_keeps_a_redirect_its_bodies_and_sorted_log_keys(self):  # 199 244 261 262 283 229 270 289
        import session
        run = self.prefetch_run("pf-redirect")
        with mock.patch.object(session.F, "Fetcher", RedirectingFetcher):
            self.assertEqual(run_cli(["check", run])[0], 0)
        body = b"<p>Moved here.</p>\n"
        self.assertEqual(read_json(run / "http-cache.json")["https://acme.example/status"],
                         {"status": 200, "sha256": sha(body), "bytes": len(body),
                          "final_url": "https://acme.example/new-status", "redirect": "https://acme.example/new-status"})
        robots = b"User-agent: *\nAllow: /\n"
        self.assertEqual((run / "http-bodies" / sha(robots)).read_bytes(), robots)  # the fetcher's own bodies too
        row = {"run_id": "pf-redirect", "url": "https://acme.example/status", "status": 200, "host": "acme.example",
               "ip": "203.0.113.9", "bytes": len(body), "ms": 7}
        self.assertEqual((run / "fetch-log.jsonl").read_text(encoding="utf-8"), json.dumps(row, sort_keys=True) + "\n")

    def test_m25_prefetch_writes_the_cache_as_fetch_does(self):  # 271 272 (session.prefetch itself)
        import session
        run = self.prefetch_run("pf-direct")
        (run / "http-cache.json").write_text(json.dumps({"https://acme.example/zzz": {"status": 404}}), encoding="utf-8")
        (run / "checks.jsonl").write_text(json.dumps({"id": "C-001", "types": ["url"], "checks": [
            {"check": "http-get", "url": "https://acme.example/status", "status": "error:offline"}]}) + "\n",
            encoding="utf-8")
        self.assertEqual(session.prefetch(run, fetcher=BareFetcher()), 1)
        cache = read_json(run / "http-cache.json")
        self.assertEqual(list(cache), ["https://acme.example/status", "https://acme.example/zzz"])
        self.assertEqual((run / "http-cache.json").read_text(encoding="utf-8"),
                         json.dumps(cache, indent=1, sort_keys=True) + "\n")

    def test_m25_the_pre_fetch_skips_lines_and_urls_that_do_not_parse(self):  # 196 197 198 132 195
        import session
        run = self.prefetch_run("pf-skips")
        good, bad = "https://acme.example/status", "https://[acme.example/x"  # urlsplit: "Invalid IPv6 URL"

        def row(url):
            return json.dumps({"id": "C-001", "types": ["url"], "checks": [
                {"check": "http-get", "url": url, "status": "error:offline"}]})
        (run / "checks.jsonl").write_text("{broken\n" + deep(100000) + "\n" + row(bad) + "\n" + row(good) + "\n",
                                          encoding="utf-8")
        self.assertEqual(session.offline_urls(run), [bad, good])  # a line that doesn't parse costs only itself
        fetcher = BareFetcher()
        self.assertEqual(session.prefetch(run, fetcher=fetcher), 1)  # a URL that doesn't parse is never fetched
        self.assertEqual(fetcher.calls, [good])
        self.assertEqual(sorted(read_json(run / "http-cache.json")), ["https://acme.example", good])

    # holdout, gates, locks -------------------------------------------------------------------------------------------

    def test_m25_holdout_edges(self):  # 203 204 66 273 206 207 230 274 142 143 231 251 144 145 146-150
        import gate
        for only, missing in (("prove", "disprove.jsonl"), ("disprove", "prove.jsonl")):
            with self.subTest(only=only):
                run = graded(make_run(self.root, name=f"only-{only}", n=self.N), self.N, (only,))
                got = self.assertRefused(run_cli(["holdout", "draw", run]), "NOT_GRADED")
                self.assertTrue(got.endswith(f"; missing {missing}"), got)
        stray = graded(make_run(self.root, name="stray-r1", n=3), 3)
        with open(stray / "checks.jsonl", "a", encoding="utf-8") as fh:
            fh.write(json.dumps({"id": "C-999", "types": [], "checks": []}) + "\n")
        self.assertEqual(self.assertRefused(run_cli(["holdout", "draw", stray]), "INPUT_INVALID"),
                         "checks.jsonl lists C-999, which isn't a claim")
        graded(self.run, self.N)
        attempts = []
        for _ in range(2):
            code, out, err = run_cli(["holdout", "draw", self.run])
            self.assertEqual(code, 0, err)
            attempts.append(read_json(self.run / "leases" / "holdout" / "h1.json")["attempt"])
        self.assertEqual(attempts, [1, 2])
        path = self.root / "report.json"
        path.write_text(json.dumps({"rows": [5]}), encoding="utf-8")
        self.assertEqual(self.assertRefused(run_cli(["holdout", "accept", self.run, "h1", path]), "HOLDOUT_INVALID"),
                         "row 1 isn't an object")
        self.assertEqual(self.assertRefused(run_cli(["holdout", "accept", self.run, "h1", self.root / "none.json"]),
                                            "HOLDOUT_INVALID"), "report: the file can't be read")
        rows = [{"id": i, "prove": ["none"], "disprove": ["unverifiable", "no"]}
                for i in gate.drawn_ids(self.run, gate.DRAW_N, "acme-r1")]
        by_id = {r["id"]: r for r in rows}
        for part in json.loads(out)["parts"]:
            path.write_text(json.dumps({"rows": [by_id[i] for i in part["ids"]]}), encoding="utf-8")
            self.assertEqual(run_cli(["holdout", "accept", self.run, part["part"], path])[0], 0)
        self.assertEqual([json.loads(x) for x in (self.run / "holdout.jsonl").read_text(encoding="utf-8").splitlines()],
                         rows)
        path.write_text(json.dumps({"rows": []}), encoding="utf-8")
        cases = {"claims": (lambda r: (r / "claims.jsonl").write_text("{}\n", encoding="utf-8"), "CLAIMS_BAD",
                            "claims.jsonl line 1 isn't a claim (a JSON object with an id C-nnn, a claim and sources)"),
                 "no-checks": (lambda r: (r / "checks.jsonl").unlink(), "INPUT_INVALID", None),
                 "bad-checks": (lambda r: (r / "checks.jsonl").write_text("{\n", encoding="utf-8"), "INPUT_INVALID",
                                None),
                 "no-id": (lambda r: (r / "checks.jsonl").write_text('{"types": []}\n', encoding="utf-8"),
                           "INPUT_INVALID", None),
                 "a-list": (lambda r: (r / "checks.jsonl").write_text("[1]\n", encoding="utf-8"), "INPUT_INVALID",
                            None)}
        for name, (spoil, code, detail) in cases.items():
            with self.subTest(accept=name):
                run = graded(make_run(self.root, name=f"acc-{name}", n=self.N), self.N)
                spoil(run)
                got = self.assertRefused(run_cli(["holdout", "accept", run, "h1", path]), code)
                self.assertEqual(got, detail or "checks.jsonl can't be read for the draw")

    def test_m25_a_draw_that_cannot_read_checks_jsonl_is_refused(self):  # 137 138 139 140 141
        # checks.jsonl read fine for the grading inputs, then fails at the draw (changed or removed meanwhile): each
        # way gate.drawn_ids can fail is refused, and no lease is written
        import session
        graded(self.run, self.N)
        for error in (FileNotFoundError("checks.jsonl"), ValueError("not JSON"), KeyError("id"), TypeError("a list")):
            with self.subTest(error=type(error).__name__):
                with mock.patch.object(session.K, "drawn_ids", side_effect=error):
                    got = self.assertRefused(run_cli(["holdout", "draw", self.run]), "INPUT_INVALID")
                self.assertEqual(got, "checks.jsonl can't be read for the draw")
                self.assertFalse((self.run / "leases" / "holdout").exists())

    def test_m25_a_gates_json_that_does_not_read_is_stale(self):  # 151 152
        stale = "gates.json was computed from other files: run gates again"
        (self.run / "gates.json").write_text(deep(100000), encoding="utf-8")
        self.assertEqual(self.assertRefused(run_cli(["merge", self.run]), "GATES_STALE"), stale)
        if os.geteuid() != 0:  # root reads any file
            (self.run / "gates.json").write_text("{}", encoding="utf-8")
            os.chmod(self.run / "gates.json", 0)
            try:
                self.assertEqual(self.assertRefused(run_cli(["merge", self.run]), "GATES_STALE"), stale)
            finally:
                os.chmod(self.run / "gates.json", 0o644)

    def test_m25_finish_draw_and_accept_hold_the_lock_named_session(self):  # 180 205 208, no process, no deadline
        import gate
        import grade_tools
        real = grade_tools._held
        fin = make_run(self.root, name="name-finish", n=self.N)
        draw = graded(make_run(self.root, name="name-draw", n=self.N), self.N)
        acc = graded(make_run(self.root, name="name-accept", n=self.N), self.N)
        report_path = self.root / "name-report.json"
        code, out, err = run_cli(["holdout", "draw", acc])  # issue #5: accept needs the draw's live lease
        self.assertEqual(code, 0, err)
        first = json.loads(out)["parts"][0]
        self.assertEqual(first["ids"], gate.drawn_ids(acc, gate.DRAW_N, "name-accept")[:2])
        report_path.write_text(json.dumps({"rows": [{"id": i, "prove": ["none"]} for i in first["ids"]]}),
                               encoding="utf-8")
        for argv, code in ((["grade", "finish", fin], 1), (["holdout", "draw", draw], 0),
                           (["holdout", "accept", acc, "h1", report_path], 0)):
            with self.subTest(command=" ".join(argv[:2])):
                names = []

                def held(root, name):
                    names.append(name)
                    return real(root, name)
                with mock.patch.object(grade_tools, "_held", held):
                    self.assertEqual(run_cli(argv)[0], code)
                self.assertIn("session", names)  # .locks/session.lock, the one grade next and grade accept hold
                self.assertEqual(set(names) - {"session", "model-calls"}, set())

    def test_m25_finish_draw_and_accept_wait_for_the_session_lock(self):  # 180 205 208, through processes
        import fcntl
        import gate
        fin = make_run(self.root, name="lock-finish", n=self.N)
        draw = graded(make_run(self.root, name="lock-draw", n=self.N), self.N)
        acc = graded(make_run(self.root, name="lock-accept", n=self.N), self.N)
        report_path = self.root / "lock-report.json"
        code, out, err = run_cli(["holdout", "draw", acc])  # issue #5: accept needs the draw's live lease
        self.assertEqual(code, 0, err)
        first = json.loads(out)["parts"][0]
        self.assertEqual(first["ids"], gate.drawn_ids(acc, gate.DRAW_N, "lock-accept")[:2])
        report_path.write_text(json.dumps({"rows": [{"id": i, "prove": ["none"]} for i in first["ids"]]}),
                               encoding="utf-8")
        argvs = [["grade", "finish", fin], ["holdout", "draw", draw], ["holdout", "accept", acc, "h1", report_path]]
        handles = []
        for run in (fin, draw, acc):
            (run / ".locks").mkdir(exist_ok=True)  # acc's draw made it
            fh = open(run / ".locks" / "session.lock", "a+b")
            fcntl.flock(fh, fcntl.LOCK_EX)
            handles.append(fh)
        procs = [subprocess.Popen([sys.executable, "-I", "-B", str(TOOLKIT / "cli.py"), *map(str, argv)],
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, cwd=STATE["empty"],
                                  env=env()) for argv in argvs]
        try:
            with self.assertRaises(subprocess.TimeoutExpired):
                procs[0].wait(timeout=5)
            self.assertEqual([p.poll() for p in procs], [None, None, None])  # each waits for its run's lock
        finally:
            for fh in handles:
                fcntl.flock(fh, fcntl.LOCK_UN)
                fh.close()
        codes = [p.wait(timeout=TIMEOUT) for p in procs]
        for p in procs:
            p.stdout.close()
            p.stderr.close()
        self.assertEqual(codes, [1, 0, 0])


if __name__ == "__main__":
    unittest.main()
