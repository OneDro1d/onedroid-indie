# SPDX-License-Identifier: Apache-2.0
"""`onedroid audit resume RUN --regrade-ended`, the toolkit's half: the session door's `grade next` grades a unit that
ended (VR-04 twice, refused twice, over its turn limit) again, once for each token `onedroid audit resume` puts in
<runs folder>/<run id>.onedroid.json as "regrade_token". Each test names the gate it holds:

  gate 1  without a token a resume is as before: the ended unit stays ended, nothing is sent, the ledger is unchanged
  gate 2  with one, only the units that ended are graded again; every other unit's ledger is byte-identical
  gate 3  one regrade per token: a unit that ends again fails the run again; a token left behind never regrades twice
  gate 6  the old attempts stay in the ledger, marked superseded by the token; _ending ignores them; numbers go on

(Gates 4 and 5, the estimate, the consent and the exit-4 message, are the Go side's: internal/cli/auditregrade_test.go.)
The fixtures are invented; nothing here is copied from a real run."""
import hashlib
import json
import pathlib
import sys
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(TOOLKIT))
sys.path.insert(0, str(TOOLKIT / "tests"))
import grade_run  # noqa: E402
import test_session as TS  # noqa: E402

TOKEN = "rg-0123456789abcdef0123456789abcdef"
TOKEN2 = "rg-fedcba9876543210fedcba9876543210"
# the replay fixture: one unit a pass, six claims (a claim and the three parts it was split into), invented text
REPLAY_IDS = ["C-001", "C-002", "C-003", "C-004.1", "C-004.2", "C-004.3"]
REPLAY_TEXT = ["The demo kettle boils in under a minute.", "The kettle has a one litre jug.",
               "The kettle ships with a red lid.", "The lid is red.", "The lid is made of steel.",
               "The lid is sold in 2020."]
ENDED = {"attempt": 1, "outcome": "incomplete", "code": "PASS_INCOMPLETE"}


def raw(path):
    return pathlib.Path(path).read_bytes()


def sha(path):
    return hashlib.sha256(raw(path)).hexdigest()


class Regrade(TS.Base):
    N = 6

    def setUp(self):
        super().setUp()
        self.settings = self.run.parent / f"{self.run.name}.onedroid.json"

    # fixtures ---------------------------------------------------------------------------------------------------------

    def replay(self):
        """The real case, invented: prove b001 done with six rows, disprove b001 ended incomplete PASS_INCOMPLETE."""
        claims = [{"id": i, "claim": t, "kind": "capability", "checkability": "A", "status": "new",
                   "sources": [{"url": "https://acme.example/", "locator": "sources/page.html L1"}]}
                  for i, t in zip(REPLAY_IDS, REPLAY_TEXT)]
        (self.run / "claims.jsonl").write_text("".join(json.dumps(c) + "\n" for c in claims), encoding="utf-8")
        (self.run / "checks.jsonl").write_text("".join(json.dumps({"id": i, "types": [], "checks": []}) + "\n"
                                                       for i in REPLAY_IDS), encoding="utf-8")
        rows = [TS.prove_row(i) for i in REPLAY_IDS]
        self.put("prove", "b001", {"unit": "b001", "ids": REPLAY_IDS, "attempts": [{"attempt": 1, "outcome": "ok"}],
                                   "rows": rows})
        self.put("disprove", "b001", {"unit": "b001", "ids": REPLAY_IDS, "attempts": [dict(ENDED)]})
        return rows

    def put(self, kind, unit, ledger):
        path = self.run / "grade" / kind / f"{unit}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(ledger, ensure_ascii=False) + "\n", encoding="utf-8")
        return path

    def token(self, value=TOKEN, **extra):
        self.settings.write_text(json.dumps({"max": 25, "importance": "low", **extra,
                                             **({"regrade_token": value} if value else {})}, indent=2) + "\n",
                                 encoding="utf-8")

    def path(self, kind, unit):
        return self.run / "grade" / kind / f"{unit}.json"

    def finish(self):
        code, out, err = TS.run_cli(["grade", "finish", self.run])
        return code, json.loads(out), err

    def fail_twice(self, kind="disprove"):
        """The real way a unit ends incomplete: VR-04 fails twice in one attempt."""
        task = self.next(kind)
        t = TS.Transcript(task["task"])
        agent = "argus-claims:disprover" if kind == "disprove" else "argus-claims:prover"
        t.handback(TS.report(task["unit"], [{"id": "C-001"}]))
        reason = self.assertOutcome(self.accept(t, agent), "FOLLOW_UP")
        t.follow_up(reason)
        t.handback(TS.report(task["unit"], [{"id": "C-001"}]))
        self.assertOutcome(self.accept(t, agent), "INCOMPLETE PASS_INCOMPLETE")
        return task

    # gate 1 -----------------------------------------------------------------------------------------------------------

    def test_gate1_without_a_token_an_ended_unit_stays_ended_and_nothing_changes(self):
        self.replay()
        self.settings.write_text(json.dumps({"max": 25, "importance": "low"}) + "\n", encoding="utf-8")
        before = TS.TC.tree(self.run / "grade")
        for kind in ("prove", "disprove"):
            line = self.next(kind)
            self.assertIsNone(line["unit"])
        self.assertEqual((self.next("disprove")["ended"], self.next("disprove")["leased"]), (1, 0))
        code, line, err = self.finish()
        self.assertEqual((code, line["code"], line["ended"]), (1, "PASS_INCOMPLETE",
                                                              [{"pass": "disprove", "unit": "b001",
                                                                "why": "VR-04 after the retry"}]))
        self.assertEqual(TS.TC.tree(self.run / "grade"), before)  # no attempt, no lease, no file: nothing was sent
        self.assertFalse((self.run / "leases").exists())

    # gate 2 -----------------------------------------------------------------------------------------------------------

    def test_gate2_only_units_that_ended_are_graded_again_and_the_others_stay_byte_identical(self):
        self.N = 61  # five units a pass
        self.run = TS.make_run(self.root, name="acme-r2", n=61)
        self.settings = self.run.parent / "acme-r2.onedroid.json"
        ids = {k: TS.unit_ids(f"b00{k}", 61) for k in range(1, 6)}
        done = {"unit": "b001", "ids": ids[1], "attempts": [{"attempt": 1, "outcome": "ok"}],
                "rows": TS.rows_for("prove", ids[1])}
        refused2 = {"unit": "b002", "ids": ids[2], "attempts": [{"attempt": 1, "outcome": "refused"},
                                                                  {"attempt": 2, "outcome": "refused"}]}
        refused1 = {"unit": "b003", "ids": ids[3], "attempts": [{"attempt": 1, "outcome": "refused"}]}
        self.put("prove", "b001", done)
        self.put("prove", "b002", refused2)
        self.put("prove", "b003", refused1)
        self.put("disprove", "b001", {"unit": "b001", "ids": ids[1], "attempts": [dict(ENDED)]})
        self.put("disprove", "b002", {"unit": "b002", "ids": ids[2],
                                      "attempts": [{"attempt": 1, "outcome": "incomplete", "code": "TURN_LIMIT"}]})
        self.token()
        keep = {p: raw(self.path(*p)) for p in (("prove", "b001"), ("prove", "b003"))}
        first = self.next("prove")  # the regrade happens here, before a unit is picked
        self.assertEqual((first["unit"], first["attempt"]), ("b002", 3))  # attempts 1 and 2 are history
        for p, data in keep.items():
            self.assertEqual(raw(self.path(*p)), data, p)  # a unit with rows, and one refused only once: untouched
        self.assertFalse(self.path("disprove", "b003").exists())  # a unit nothing was sent to: no ledger made
        self.assertEqual(self.next("disprove")["unit"], "b001")
        self.assertEqual([a["attempt"] for a in self.ledger("disprove", "b002")["attempts"]], [1])  # not taken yet
        self.assertEqual(self.ledger("disprove", "b002")["attempts"][0]["superseded"], TOKEN)
        self.assertNotIn("superseded", json.dumps(self.ledger("prove", "b003")))
        self.assertNotIn("superseded", json.dumps(self.ledger("prove", "b001")))

    # the replay of the real case ---------------------------------------------------------------------------------------

    def test_replay_a_flagged_resume_regrades_disprove_b001_only_and_keeps_the_six_prove_rows(self):
        rows = self.replay()
        prove_ledger = raw(self.path("prove", "b001"))
        self.token()
        self.assertIsNone(self.next("prove")["unit"])  # nothing of prove is sent again
        self.assertEqual(raw(self.path("prove", "b001")), prove_ledger)
        task = self.next("disprove")
        self.assertEqual((task["unit"], task["attempt"]), ("b001", 2))
        for i in REPLAY_IDS:
            self.assertIn(i, task["task"])
        t = TS.Transcript(task["task"])
        t.handback(TS.report("b001", [TS.disprove_row(i) for i in REPLAY_IDS]))
        self.assertOutcome(self.accept(t, "argus-claims:disprover"), "ACCEPTED")
        code, line, err = self.finish()
        self.assertEqual((code, line), (0, {"status": "done"}), err)
        self.assertEqual((self.run / "prove.jsonl").read_bytes(),
                         b"".join(json.dumps(r).encode() + b"\n" for r in rows))  # the six rows, byte for byte
        self.assertEqual(raw(self.path("prove", "b001")), prove_ledger)
        self.assertEqual(self.ledger("disprove", "b001")["attempts"],
                         [dict(ENDED, superseded=TOKEN), {"attempt": 2, "outcome": "ok"}])

    # gate 3 -----------------------------------------------------------------------------------------------------------

    def test_gate3_a_regraded_unit_that_ends_again_fails_the_run_again_and_nothing_is_re_sent(self):
        self.replay()
        self.token()
        task = self.fail_twice()  # attempt 2 ends incomplete, as attempt 1 did
        self.assertEqual(task["attempt"], 2)
        attempts_before = self.ledger("disprove", "b001")["attempts"]
        before = TS.TC.tree(self.run / "grade")
        for _ in range(3):  # the token is still in the settings file: no new attempt, however often it is asked
            line = self.next("disprove")
            self.assertEqual((line["unit"], line["ended"]), (None, 1))
        code, line, _err = self.finish()
        self.assertEqual((code, line["code"], [e["unit"] for e in line["ended"]]), (1, "PASS_INCOMPLETE", ["b001"]))
        self.assertEqual(self.ledger("disprove", "b001")["attempts"], attempts_before)
        self.assertEqual(TS.TC.tree(self.run / "grade"), before)

    def test_gate3_an_unreadable_regrade_record_fails_closed_and_nothing_is_re_sent(self):
        # trilix's holdout on edaf33b: the token regrades b001 once (attempt 2), attempt 2 ends again, then regrade.json
        # is spoiled; a record that cannot be read must count every token as used, never as none
        for spoiled in ("{not json", '["used"]', '{"other": []}', '{"used": "rg-0123456789abcdef0123456789abcdef"}'):
            with self.subTest(spoiled=spoiled):
                self.tearDown()  # a fresh run folder for each spoiled record
                self.setUp()
                self.replay()
                self.token()
                self.assertEqual(self.fail_twice()["attempt"], 2)
                (self.run / "regrade.json").write_text(spoiled, encoding="utf-8")
                before = TS.TC.tree(self.run / "grade")
                line = self.next("disprove")
                self.assertEqual((line["unit"], line["ended"]), (None, 1))
                self.assertEqual(TS.TC.tree(self.run / "grade"), before)
                self.assertEqual(raw(self.run / "regrade.json"), spoiled.encode())  # left as it was found

    def test_gate3_a_token_left_in_the_settings_never_regrades_a_later_resume(self):
        self.replay()
        self.token()
        self.assertEqual(self.next("disprove")["attempt"], 2)  # the token is used here
        used = json.loads(raw(self.run / "regrade.json"))["used"]
        self.assertEqual([u["token"] for u in used], [TOKEN])
        # a second unit ends later; the same token is still in the file, as if the flag had been left behind
        self.put("prove", "b001", {"unit": "b001", "ids": REPLAY_IDS,
                                   "attempts": [{"attempt": 1, "outcome": "refused"}, {"attempt": 2, "outcome": "refused"}]})
        before = raw(self.path("prove", "b001"))
        line = self.next("prove")
        self.assertEqual((line["unit"], line["ended"]), (None, 1))
        self.assertEqual(raw(self.path("prove", "b001")), before)

    def test_gate3_a_new_token_regrades_again_and_attempt_numbers_go_on(self):
        self.replay()
        self.token()
        self.fail_twice()  # attempt 2 ends
        self.token(TOKEN2)  # a NEW resume with the flag
        task = self.next("disprove")
        self.assertEqual(task["attempt"], 3)
        att = self.ledger("disprove", "b001")["attempts"]
        self.assertEqual([(a["attempt"], a.get("superseded")) for a in att], [(1, TOKEN), (2, TOKEN2), (3, None)])

    # gate 6 -----------------------------------------------------------------------------------------------------------

    def test_gate6_the_old_attempt_stays_in_the_ledger_marked_superseded_and_ending_ignores_it(self):
        self.replay()
        ledger = json.loads(raw(self.path("disprove", "b001")))
        self.assertEqual(grade_run._ending(ledger, ledger["ids"]), "VR-04 after the retry")
        self.token()
        task = self.next("disprove")
        after = self.ledger("disprove", "b001")
        self.assertEqual(after["attempts"][0], dict(ENDED, superseded=TOKEN))  # kept whole, plus the mark
        self.assertEqual(after["attempts"][1], {"attempt": task["attempt"], "outcome": "started"})
        self.assertEqual(task["attempt"], 2)  # numbers keep counting up
        superseded_only = {"unit": "b001", "ids": REPLAY_IDS, "attempts": [dict(ENDED, superseded=TOKEN)]}
        self.assertIsNone(grade_run._ending(superseded_only, REPLAY_IDS))
        both = {"unit": "b001", "ids": REPLAY_IDS, "attempts": [dict(ENDED, superseded=TOKEN),
                                                                 {"attempt": 2, "outcome": "incomplete", "code": "TURN_LIMIT"}]}
        self.assertEqual(grade_run._ending(both, REPLAY_IDS), "over its turn limit")
        # the mark must be a token; a started attempt is never superseded
        for bad in ({"attempt": 1, "outcome": "started", "superseded": TOKEN}, dict(ENDED, superseded=True),
                    dict(ENDED, superseded="")):
            self.put("disprove", "b001", {"unit": "b001", "ids": REPLAY_IDS, "attempts": [bad]})
            with self.assertRaises(ValueError):
                grade_run.units(self.run, REPLAY_IDS)


if __name__ == "__main__":
    unittest.main()
