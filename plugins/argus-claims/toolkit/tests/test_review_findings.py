# SPDX-License-Identifier: Apache-2.0
"""One test per finding of the independent code reviews, each written failing before its fix.

R1 = the review of gates.py, todo.py and merge_run.py. R2 = the review of the first toolkit code. The numbers are the
reports'.
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import pathlib
import shutil
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RULE = {"kind": "markers", "files": "*", "start": "claims-register:start", "end": "claims-register:end"}


def _load(name, file):
    spec = importlib.util.spec_from_file_location(name, os.path.join(TOOLKIT, *file.split("/")))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


F = _load("test_gates_fixture", "tests/test_gates.py")
G = F.G
M = _load("merge_run_r", "merge_run.py")
T = M.T
L = _load("locate_r", "locate.py")
LI = _load("lister_r", "lister.py")
R = _load("register_r", "register.py")
V = _load("verdict_r", "verdict.py")
by_id = F.by_id


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def run_with(self, prove=None, disprove=None, claims=None):
        return F.make_run(self.root, claims or F.CLAIMS, prove or F.PROVE, disprove or F.DISPROVE)

    def contradicted(self, sides):
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = sides
        return by_id(G.run_gates(self.run_with(disprove=rows)))["G3-contradicted"]

    def evidenced(self, refs):
        rows = [dict(r) for r in F.PROVE]
        rows[0]["refs"] = refs
        return by_id(G.run_gates(self.run_with(prove=rows)))["G3-evidenced"]


class R1_1_OneSided(Base):
    def test_trivial_copies_of_one_side_are_one_sided(self):
        one = F.SIDES[0]
        for other in (dict(one, quote=one["quote"] + " "), dict(one, quote="Acme is free"), dict(one, note="x"),
                      dict(one, ref="sources/site.md#L3-3"), {"ref": "sources/site.md#L2-3", "quote": "Acme is free for everyone."}):
            gate = self.contradicted([one, other])
            self.assertEqual((gate["result"], gate["reasons"].get("C-002")), ("fail", "one-sided"), other)

    def test_the_same_sentence_on_two_pages_is_one_sided(self):
        a = {"ref": "sources/site.md#L2", "quote": "Acme answers in under a second."}
        b = {"ref": "sources/other.md#L1", "quote": "Acme answers in under a second."}
        self.assertEqual(self.contradicted([a, b])["reasons"].get("C-002"), "one-sided")

    def test_two_real_sides_still_pass(self):
        self.assertEqual(self.contradicted(F.SIDES)["result"], "pass")


class BlindTestFindings(Base):
    """What a blind test pass found that the reviews didn't."""

    def test_http_is_not_a_reference_form(self):
        self.assertEqual(G.Snapshot(self.run_with()).check_ref({"ref": "http://acme.example/up#200", "quote": ""}), "bad-form")

    def test_a_range_past_the_last_line_fails(self):
        run = self.run_with()
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "sources/site.md#L3-5", "quote": "Acme"}), "no-such-line")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "sources/site.md#L3-4", "quote": "Acme"}))

    def test_a_bad_reference_on_a_no_evidence_row_fails_softly(self):
        rows = [dict(r) for r in F.PROVE]
        rows[2]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        result = G.run_gates(self.run_with(prove=rows))
        self.assertEqual((by_id(result)["G3-other"]["failing_ids"], result["outcome"]), (["C-003"], "needs-acknowledgement"))

    def test_a_bad_disprove_reference_on_an_evidenced_row_fails_softly(self):
        rows = [dict(r) for r in F.DISPROVE]
        rows[0]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        self.assertEqual(by_id(G.run_gates(self.run_with(disprove=rows)))["G3-other"]["failing_ids"], ["C-001"])

    def test_a_bad_prove_reference_on_a_contradicted_row_is_soft(self):
        rows = [dict(r) for r in F.PROVE]
        rows[1]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        result = G.run_gates(self.run_with(prove=rows))
        self.assertEqual((by_id(result)["G3-other"]["failing_ids"], result["outcome"]), (["C-002"], "needs-acknowledgement"))

    def test_a_forged_body_fails_integrity(self):
        run = self.run_with()
        (run / "http-bodies" / F.BODY_SHA).write_text("forged words", encoding="utf-8")
        result = G.run_gates(run)
        self.assertEqual((by_id(result)["A2"]["result"], result["outcome"]), ("fail", "blocked"))

    def test_a_contradiction_needs_a_confidence(self):
        rows = [dict(r) for r in F.DISPROVE]
        del rows[1]["confidence"]
        self.assertEqual(by_id(G.run_gates(self.run_with(disprove=rows)))["G3-contradicted"]["reasons"]["C-002"], "no-confidence")

    def test_a_ruling_away_from_contradicted_settles_a_one_sided_row(self):
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = []
        run = self.run_with(disprove=rows)
        (run / "judge.json").write_text(json.dumps({"C-002": {"verdict": "NO EVIDENCE PUBLISHED", "note": "not a real conflict"}}), encoding="utf-8")
        self.assertEqual(G.run_gates(run)["outcome"], "pass")

    def test_a_ruling_to_contradicted_still_needs_its_sides(self):
        run = self.run_with()
        (run / "judge.json").write_text(json.dumps({"C-001": {"verdict": "CONTRADICTED", "note": "x"}}), encoding="utf-8")
        self.assertEqual(G.run_gates(run)["outcome"], "blocked")


class R1_2_CanonicalPaths(Base):
    def test_a_reference_must_be_written_the_plain_way(self):
        run = self.run_with()
        for ref in ("sources/./site.md#L2", "sources/page.html/.#L1", "sources/nope/../site.md#L2", "repo/./LICENSE#L1"):
            self.assertEqual(G.Snapshot(run).check_ref({"ref": ref, "quote": "Acme"}), "bad-form", ref)

    def test_an_excluded_line_cant_be_reached_with_dot_slash(self):
        run = self.run_with()
        (run / "sources" / "site.md").write_text("<!-- claims-register:start -->\nAcme is listed.\n<!-- claims-register:end -->\n", encoding="utf-8")
        self.assertEqual(G.Snapshot(run, [RULE]).check_ref({"ref": "sources/./site.md#L2", "quote": "Acme is listed."}), "bad-form")

    def test_the_rules_in_run_json_reach_the_gate(self):
        run = self.run_with()
        (run / "sources" / "other.md").write_text("<!-- claims-register:start -->\nMeasured latency was 0.4 seconds.\n<!-- claims-register:end -->\n", encoding="utf-8")
        text = (run / "sources" / "other.md").read_text(encoding="utf-8")
        lines = (run / "sources.sha256").read_text(encoding="utf-8").splitlines()
        lines = [l if "other.md" not in l else f"{hashlib.sha256(text.encode()).hexdigest()}  sources/other.md" for l in lines]
        (run / "sources.sha256").write_text("\n".join(lines) + "\n", encoding="utf-8")
        meta = json.loads((run / "run.json").read_text(encoding="utf-8"))
        (run / "run.json").write_text(json.dumps(dict(meta, exclusions=[RULE])), encoding="utf-8")
        gate = by_id(G.run_gates(run))["G3-evidenced"]
        self.assertEqual(gate["result"], "fail")
        self.assertIn("quote-not-at-lines", gate["reasons"]["C-001"])


class R1_3_G4ComparedNothing(Base):


    def test_the_order_of_checks_doesnt_matter(self):
        a = {"checks": [{"check": "x", "query": "1", "status": "found"}, {"check": "y", "query": "2", "status": "found"}]}
        b = {"checks": list(reversed(a["checks"]))}
        self.assertEqual(G._check_outcomes(a), G._check_outcomes(b))


class R1_4_RestatedEvaded(Base):
    OWN = {"ref": "sources/other.md#L1", "quote": "Acme answers in under a second."}

    def test_an_empty_status_reference_doesnt_rescue_a_restatement(self):
        self.assertEqual(self.evidenced([self.OWN, {"ref": "https://acme.example/up#200", "quote": ""}])["reasons"].get("C-001"), "restated")

    def test_a_whitespace_quote_doesnt_rescue_a_restatement(self):
        gate = self.evidenced([self.OWN, {"ref": "sources/github-repo.json#stars", "quote": " "}])
        self.assertEqual(gate["result"], "fail")

    def test_a_status_alone_is_not_evidence_of_a_sentence(self):
        self.assertIn("no-quote", self.evidenced([{"ref": "https://acme.example/up#200", "quote": ""}])["reasons"].get("C-001", ""))

    def test_whitespace_is_no_quote_on_every_form(self):
        run = self.run_with()
        for ref in ("sources/site.md#L2", "sources/github-repo.json#stars"):
            self.assertEqual(G.Snapshot(run).check_ref({"ref": ref, "quote": "  "}), "no-quote", ref)


class R1_5_PreviousAndBaseline(Base):
    def test_carried_ids_follow_previous_run_when_it_is_given(self):
        claims = [dict(c, status="kept") for c in F.CLAIMS]
        run = self.run_with(claims=claims)
        published, previous = self.root / "published", self.root / "previous"
        for d, rows in ((published, claims[:1]), (previous, claims)):
            d.mkdir()
            (d / "claims.jsonl").write_text(F._rows(rows), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run, baseline=published))["carried-ids"]["result"], "fail")
        self.assertEqual(by_id(G.run_gates(run, baseline=published, previous=previous))["carried-ids"]["result"], "pass")

    def test_the_command_line_takes_previous(self):
        run = self.run_with()
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(G.main([str(run), "--previous", str(run)]), 1)  # every id is new, and already used


class R1_6_G4IsAboutTheGrader(Base):
    def pair(self):
        lines = [f"Claim number {i} holds." for i in range(1, 7)]
        claims = [{"id": f"C-{i:03d}", "claim": t, "kind": "number", "checkability": "A", "status": "kept",
                   "sources": [{"url": "https://acme.example/", "locator": f"sources/site.md L{i}"}]} for i, t in enumerate(lines, 1)]
        out = []
        for name in ("base", "new"):
            d = self.root / name
            (d / "sources").mkdir(parents=True)
            (d / "sources" / "site.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
            (d / "claims.jsonl").write_text(F._rows(claims), encoding="utf-8")
            (d / "prove.jsonl").write_text(F._rows([{"id": c["id"], "evidence": "none", "note": "n", "refs": []} for c in claims]), encoding="utf-8")
            (d / "disprove.jsonl").write_text(F._rows([{"id": c["id"], "contradiction": "no", "note": "n", "refs": []} for c in claims]), encoding="utf-8")
            (d / "checks.jsonl").write_text(F._rows([{"id": c["id"], "checks": [{"check": "x", "query": "q", "status": "found"}]} for c in claims]), encoding="utf-8")
            out.append(d)
        return out

    def test_rulings_in_the_baseline_are_not_flips(self):
        base, run = self.pair()
        (base / "judge.json").write_text(json.dumps({f"C-00{i}": {"verdict": "EVIDENCED", "note": "x"} for i in (1, 2, 3)}), encoding="utf-8")
        gate = G.g4_stability(run, base, 0.0, "note-text")
        self.assertEqual((gate["numbers"]["flipped"], gate["result"]), (0, "pass"))

    def test_private_records_are_not_flips(self):
        base, run = self.pair()
        record = {"holder": "A", "sha256": "b" * 64, "shown": "2026-11-01", "seen_by": "s"}
        (run / "private-evidence.json").write_text(json.dumps({f"C-00{i}": record for i in (1, 2, 3)}), encoding="utf-8")
        self.assertEqual(G.g4_stability(run, base, 0.0, "note-text")["numbers"]["flipped"], 0)

    def test_a_withdrawn_claim_is_left_out(self):
        base, run = self.pair()
        (base / "judge.json").write_text(json.dumps({"C-001": {"verdict": "WITHDRAWN", "note": "x"}}), encoding="utf-8")
        self.assertEqual(G.g4_stability(run, base, 0.0, "note-text")["numbers"]["carried"], 5)


class R1_7_BadReferencesAreNamed(Base):
    def test_no_reference_can_crash_the_gate(self):
        run = self.run_with()
        for item in ({"ref": "sources/site.md#L2", "quote": 5}, {"ref": "sources/site.md#L" + "9" * 5000, "quote": "x"},
                     {"ref": "sources/" + "a" * 300 + ".md#L1", "quote": "x"}, {"ref": "sources/a\x00b.md#L1", "quote": "x"},
                     {"ref": "sources/site.md#L2", "quote": ["x"]}, {"ref": 7, "quote": "x"}, {"ref": None}):
            self.assertIsInstance(G.Snapshot(run).check_ref(item), str, item)

    def test_a_json_reference_with_no_such_file_is_named(self):
        run = self.run_with()
        (run / "sources" / "github-repo.json").unlink()
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "sources/github-repo.json#license", "quote": "x"}), "no-such-file")

    def test_a_broken_json_file_is_named(self):
        run = self.run_with()
        (run / "sources" / "github-repo.json").write_text("not json", encoding="utf-8")
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "sources/github-repo.json#license", "quote": "x"}), "unreadable")

    def test_a_whitespace_side_writes_a_report(self):
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = [F.SIDES[0], {"ref": "sources/site.md#L4", "quote": "  "}]
        run = self.run_with(disprove=rows)
        out = self.root / "gates.json"
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(G.main([str(run), "--out", str(out)]), 1)
        self.assertEqual(json.loads(out.read_text(encoding="utf-8"))["outcome"], "blocked")


class R1_8_BrokenFilesBlockTheRun(Base):
    def assert_blocked(self, run):
        self.assertEqual(G.run_gates(run)["outcome"], "blocked")

    def test_each_broken_file_blocks_instead_of_crashing(self):
        for name, text in (("run.json", "not json"), ("run.json", "[]"), ("judge.json", "not json"), ("judge.json", '{"C-001": "EVIDENCED"}'),
                           ("judge.json", "[]"), ("private-evidence.json", "[]"), ("private-evidence.json", "not json")):
            run = self.run_with()
            (run / name).write_text(text, encoding="utf-8")
            with self.subTest(name=name, text=text):
                self.assert_blocked(run)

    def test_a_malformed_pass_row_blocks_instead_of_crashing(self):
        prove = F._rows(F.PROVE).splitlines()
        for bad in ('{"id": "C-001", "evidence": ["artefact"], "note": "n", "refs": []}', "[1, 2]"):
            run = self.run_with()
            (run / "prove.jsonl").write_text("\n".join([bad] + prove[1:]) + "\n", encoding="utf-8")
            with self.subTest(bad=bad):
                self.assert_blocked(run)


class R1_9_EmptyFragments(unittest.TestCase):
    def sources(self):
        return [("https://ex.com/a.md", L.Source("a.md", "We ship weekly.\nWe test every build.\n"))]

    def reasons(self, proposals, previous=()):
        return [r["reason"] for r in LI.assemble(list(previous), self.sources(), proposals, 9)["rejects"]]

    def test_an_empty_fragment_is_a_reject(self):
        new = {"kind": "process", "checkability": "A"}
        for text in (" [...] ", " [...] no such words", "We ship weekly. [...] ", " [...] We ship weekly."):
            self.assertEqual(self.reasons({"new": [dict(new, text=text)]}), ["empty"], text)

    def test_a_rewording_with_an_empty_fragment_is_a_reject(self):
        previous = [{"id": "C-001", "claim": "Gone.", "sources": [], "kind": "process", "checkability": "A", "status": "new"}]
        self.assertEqual(self.reasons({"reworded": [{"prev_id": "C-001", "text": " [...] "}]}, previous), ["empty"])

    def test_non_text_proposals_are_rejected(self):
        previous = [{"id": "C-001", "claim": "Gone.", "sources": [], "kind": "process", "checkability": "A", "status": "new"}]
        self.assertEqual(self.reasons({"new": [{"text": None, "kind": "process", "checkability": "A"}]}), ["empty"])
        self.assertEqual(self.reasons({"reworded": [{"prev_id": ["C-001"], "text": "We ship weekly."}]}, previous), ["not-a-candidate"])

    def test_locate_refuses_empty_text(self):
        srcs = self.sources()
        self.assertEqual(L.locate_claim(" [...] ", srcs), [])
        self.assertEqual(L.locate_claim("", srcs), [])
        self.assertEqual(L.carry([{"id": "C-001", "claim": "", "kind": "process", "checkability": "A"}], srcs)["kept"], [])

    def test_restated_ignores_empty_fragments(self):
        with tempfile.TemporaryDirectory() as tmp:
            snap = G.Snapshot(pathlib.Path(tmp))
            self.assertFalse(G.restated("We ship weekly. [...] ", [{"ref": "sources/a.md#L1", "quote": "an unrelated quote"}], snap))


class R1_10_G4Threshold(unittest.TestCase):
    def test_a_share_above_the_limit_fails(self):
        self.assertEqual(G._flip_limit(0.02, 110), 3)   # 3.3 claims: 4 of 110 is above 3%
        self.assertEqual(G._flip_limit(0.02, 67), 2)    # 2.01
        self.assertEqual(G._flip_limit(0.02, 623), 18)  # 18.69

    def test_the_floor_stays(self):
        self.assertEqual(G._flip_limit(0.0, 100), 2)

    def test_an_exact_share_is_inside_the_limit(self):
        self.assertEqual(G._flip_limit(0.036, 500), 27)   # the float product is 26.999999999999996


class R1_11_UrlBodies(Base):
    def test_a_body_that_doesnt_match_its_hash_is_refused(self):
        run = self.run_with()
        (run / "http-bodies" / F.BODY_SHA).write_text("forged words", encoding="utf-8")
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "https://acme.example/up#200", "quote": "forged words"}), "body-hash-differs")

    def test_a_hash_that_isnt_a_hash_cant_reach_a_file(self):
        run = self.run_with()
        (run / "http-cache.json").write_text(json.dumps({"https://acme.example/x": {"status": 200, "sha256": "../run.json"}}), encoding="utf-8")
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "https://acme.example/x#200", "quote": "publisher"}), "body-not-stored")


class R1_14_CorrectReferencesPass(Base):
    def test_a_repo_path_with_a_space(self):
        run = self.run_with()
        (run / "repo" / "my file.md").write_text("Hello there\n", encoding="utf-8")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "repo/my file.md#L1", "quote": "Hello"}))

    def test_a_quote_copied_with_its_entity(self):
        run = self.run_with()
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "sources/page.html#L1", "quote": "Acme &amp; co ship"}))

    def test_a_quote_copied_with_blockquote_markers(self):
        run = self.run_with()
        (run / "sources" / "quoted.md").write_text("> First line here\n> second line here\n", encoding="utf-8")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "sources/quoted.md#L1-2", "quote": "First line here\n> second line here"}))


class R1_15_ImportedRunsHaveNoSnapshots(Base):

    def test_a_new_run_with_no_sources_is_still_blocked(self):
        run = self.run_with()
        shutil.rmtree(run / "sources")
        result = G.run_gates(run)
        self.assertEqual((by_id(result)["A2"]["result"], result["outcome"]), ("fail", "blocked"))

    def test_duplicate_claim_ids_block_the_run(self):
        one = F.CLAIMS[0]
        run = self.run_with(claims=[one, one], prove=[F.PROVE[0], F.PROVE[0]], disprove=[F.DISPROVE[0], F.DISPROVE[0]])
        self.assertEqual(by_id(G.run_gates(run))["A1"]["result"], "fail")


class R1_16_OneTextOneClaim(unittest.TestCase):
    def test_two_ids_cant_carry_one_text(self):
        srcs = [("https://ex.com/a.md", L.Source("a.md", "We ship weekly.\n"))]
        previous = [{"id": f"C-00{i}", "claim": f"Old {i}.", "sources": [], "kind": "process", "checkability": "A", "status": "new"} for i in (1, 2)]
        out = LI.assemble(previous, srcs, {"reworded": [{"prev_id": "C-001", "text": "We ship weekly."}, {"prev_id": "C-002", "text": "We ship weekly."}]}, 2)
        self.assertEqual([c["id"] for c in out["claims"]], ["C-001"])
        self.assertEqual((out["absent"], out["rejects"][0]["reason"]), (["C-002"], "duplicate"))

    def test_a_rewording_cant_repeat_a_kept_claim(self):
        srcs = [("https://ex.com/a.md", L.Source("a.md", "We ship weekly.\n"))]
        previous = [{"id": "C-001", "claim": "We ship weekly.", "sources": [], "kind": "process", "checkability": "A", "status": "new"},
                    {"id": "C-002", "claim": "Old.", "sources": [], "kind": "process", "checkability": "A", "status": "new"}]
        out = LI.assemble(previous, srcs, {"reworded": [{"prev_id": "C-002", "text": "We ship weekly."}]}, 2)
        self.assertEqual([c["id"] for c in out["claims"]], ["C-001"])


class SpecConflicts(Base):
    def test_a_licence_file_is_an_artefact_not_a_restatement(self):
        claims = [dict(F.CLAIMS[0], claim="Released under the MIT License."), *F.CLAIMS[1:]]
        run = self.run_with(claims=claims, prove=[dict(F.PROVE[0], refs=[{"ref": "repo/LICENSE#L1", "quote": "MIT License"}]), *F.PROVE[1:]])
        self.assertEqual(by_id(G.run_gates(run))["G3-evidenced"]["result"], "pass")

    def test_the_whole_sentence_in_a_repo_file_is_still_restated(self):
        run = self.run_with()
        (run / "repo" / "README.md").write_text("Acme answers in under a second.\n", encoding="utf-8")
        gate = self.evidenced_in(run, [{"ref": "repo/README.md#L1", "quote": "Acme answers in under a second."}])
        self.assertEqual(gate["reasons"].get("C-001"), "restated")

    def evidenced_in(self, run, refs):
        rows = [dict(r) for r in F.PROVE]
        rows[0]["refs"] = refs
        (run / "prove.jsonl").write_text(F._rows(rows), encoding="utf-8")
        return by_id(G.run_gates(run))["G3-evidenced"]


class TestGaps(Base):
    """Rules the review could break with the suite still green."""

    def test_a_withdrawn_row_is_not_checked_by_g3(self):
        rows = [dict(r) for r in F.PROVE]
        rows[0]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        run = self.run_with(prove=rows)
        (run / "judge.json").write_text(json.dumps({"C-001": {"verdict": "WITHDRAWN", "note": "x"}}), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["G3-evidenced"]["result"], "pass")

    def test_check_rows_must_match_the_claim_ids(self):
        run = self.run_with()
        (run / "checks.jsonl").write_text(F._rows([{"id": "C-001", "checks": []}]), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["A1"]["result"], "fail")

    def test_a_run_json_with_a_field_missing_fails_a2(self):
        run = self.run_with()
        (run / "run.json").write_text(json.dumps({"publisher": "Acme"}), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["A2"]["result"], "fail")

    def test_the_imported_key_is_written(self):
        self.assertTrue(G.run_gates(F.make_run(self.root, imported=True))["imported"])
        self.assertNotIn("imported", G.run_gates(self.run_with()))

    def test_own_lines_ignore_order(self):
        a = {"sources": [{"locator": "sources/x.md L1"}, {"locator": "sources/x.md L2"}]}
        b = {"sources": [{"locator": "sources/x.md L2"}, {"locator": "sources/x.md L1"}]}
        files = {"x.md": ["one", "two"]}
        self.assertEqual(G._own_lines(a, files), G._own_lines(b, files))

    def test_an_unreadable_locator_is_not_unchanged(self):
        self.assertIsNone(G._own_lines({"sources": [{"locator": "somewhere on the page"}]}, {}))
        self.assertIsNone(G._own_lines({"sources": [{"locator": "sources/gone.md L1"}]}, {}))

    def test_a_url_quote_matches_raw_text_and_parsed_html(self):
        run = self.run_with()
        body = "<p>Fast &amp; <b>simple</b> tool</p>"
        sha = hashlib.sha256(body.encode()).hexdigest()
        (run / "http-bodies" / sha).write_text(body, encoding="utf-8")
        (run / "http-cache.json").write_text(json.dumps({"https://acme.example/h": {"status": 200, "sha256": sha}}), encoding="utf-8")
        for quote in ("Fast & simple tool", "<b>simple</b>"):
            self.assertIsNone(G.Snapshot(run).check_ref({"ref": "https://acme.example/h#200", "quote": quote}), quote)

    def test_each_check_field_counts(self):
        one = {"check": "a", "query": "b", "url": "c", "status": "d"}
        for key in one:
            self.assertNotEqual(G._check_outcomes({"checks": [one]}), G._check_outcomes({"checks": [dict(one, **{key: "other"})]}), key)

    def test_rules_reach_g3_through_run_gates(self):
        run = self.run_with()
        (run / "sources" / "other.md").write_text("<!-- claims-register:start -->\nMeasured latency was 0.4 seconds.\n<!-- claims-register:end -->\n", encoding="utf-8")
        text = (run / "sources" / "other.md").read_text(encoding="utf-8")
        lines = (run / "sources.sha256").read_text(encoding="utf-8").splitlines()
        lines = [l if "other.md" not in l else f"{hashlib.sha256(text.encode()).hexdigest()}  sources/other.md" for l in lines]
        (run / "sources.sha256").write_text("\n".join(lines) + "\n", encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run, rules=[RULE]))["G3-evidenced"]["result"], "fail")

    def test_each_action_is_the_spec_table_word_for_word(self):
        self.assertEqual(T.ACTIONS, {"owner_number": "publish the raw data behind this figure, or reword it",
                                     "publish_artefact": "point to the code, config or endpoint, or reword",
                                     "product_gap": "not visible on public surfaces: ship it publicly or reword",
                                     "copy": "reword as a commitment, or add a dated record"})



class R2_2_EveryExcludedBlock(unittest.TestCase):
    def test_both_blocks_are_excluded(self):
        text = "One.\n<!-- claims-register:start -->\nFirst block line.\n<!-- claims-register:end -->\nTwo.\n<!-- claims-register:start -->\nSecond block line.\n<!-- claims-register:end -->\n"
        src = L.Source("i.md", text, rules=[RULE])
        self.assertEqual(src.excluded, [(2, 4), (6, 8)])
        self.assertEqual(L.locate_claim("First block line.", [("u", src)]), [])
        self.assertEqual(L.locate_claim("Second block line.", [("u", src)]), [])
        self.assertTrue(L.locate_claim("Two.", [("u", src)]))

    def test_an_end_before_any_start_is_ignored(self):
        src = L.Source("i.md", "<!-- claims-register:end -->\nOutside.\n<!-- claims-register:start -->\nInside.\n<!-- claims-register:end -->\n", rules=[RULE])
        self.assertEqual(src.excluded, [(3, 5)])
        self.assertTrue(L.locate_claim("Outside.", [("u", src)]))

    def test_an_unclosed_block_runs_to_the_end_of_the_file(self):
        src = L.Source("i.md", "Outside.\n<!-- claims-register:start -->\nInside.\n", rules=[RULE])
        self.assertEqual(L.locate_claim("Inside.", [("u", src)]), [])
        self.assertTrue(L.locate_claim("Outside.", [("u", src)]))


class R2_3_ValidatorMatchesTheSchema(unittest.TestCase):
    def good(self):
        return {"schema": "argus-claims/register@1", "run_id": "r-1", "domain": "ex.com", "id": "C-001", "text": "t",
                "source": "https://ex.com/", "locator": "sources/a.md L1", "sha256": "a" * 64, "verdict": "evidenced", "ruled": False,
                "refs": [{"pass": "prove", "ref": "sources/a.md#L1", "quote": "t"}], "also_at": []}

    def assert_bad(self, **change):
        row = self.good()
        row.update(change)
        with self.assertRaises(ValueError):
            R.validate_row(row)

    def test_a_quote_must_be_text(self):
        self.assert_bad(refs=[{"pass": "prove", "ref": "x", "quote": 5}])

    def test_an_also_at_source_must_be_text(self):
        self.assert_bad(also_at=[{"source": 7, "locator": "l", "sha256": "a" * 64}])
        self.assert_bad(also_at=[{"source": "s", "locator": 7, "sha256": "a" * 64}])

    def test_the_private_record_is_checked_field_by_field(self):
        ok = {"holder": "Acme", "sha256": "b" * 64, "shown": "2026-11-01"}
        self.assert_bad(verdict="evidence_private", private=dict(ok, holder=""))
        self.assert_bad(verdict="evidence_private", private=dict(ok, shown="yesterday"))
        self.assert_bad(verdict="evidence_private", private=dict(ok, holder=5))


class R2_4_SourceTablePaths(unittest.TestCase):
    def test_a_table_row_cant_leave_the_sources_folder(self):
        with tempfile.TemporaryDirectory() as t:
            root = pathlib.Path(t)
            run = root / "run"
            (run / "sources").mkdir(parents=True)
            (root / "secret.txt").write_text("TOP SECRET LINE\n", encoding="utf-8")
            (run / "claims.md").write_text("| https://ex.com/a | sources/../../secret.txt |\n", encoding="utf-8")
            with self.assertRaises(ValueError):
                L.load_run_sources(run)

    def test_a_symlink_loop_fails_as_a_read_does(self):
    # a symlink loop: Python 3.12's Path.resolve() raised RuntimeError on it, which nothing caught
        with tempfile.TemporaryDirectory() as t:
            run = pathlib.Path(t) / "run"
            (run / "sources").mkdir(parents=True)
            (run / "sources" / "loop.md").symlink_to(run / "sources" / "loop.md")
            (run / "claims.md").write_text("| https://ex.com/a | sources/loop.md |\n", encoding="utf-8")
            with self.assertRaises(OSError):
                L.load_run_sources(run)
            shutil.rmtree((run / "sources"))
            (run / "sources").symlink_to((run / "sources"))  # a symlink loop where the folder was
            with self.assertRaises(OSError):
                L.load_run_sources(run)


class R2_5_RemainingRefs(unittest.TestCase):
    def test_a_side_also_in_refs_is_listed_once(self):
        a, b = {"ref": "sources/a.md#L1", "quote": "x"}, {"ref": "sources/b.md#L2", "quote": "y"}
        self.assertEqual(V.contradiction_refs({"sides": [a], "refs": [a, b]}), [a, b])

    def test_null_sides_and_refs_are_empty(self):
        self.assertEqual(V.contradiction_refs({"sides": None, "refs": None}), [])


class R2_6_NamedErrors(unittest.TestCase):
    def test_a_row_without_an_id_is_named(self):
        with tempfile.TemporaryDirectory() as t:
            path = pathlib.Path(t) / "prove.jsonl"
            path.write_text('{"evidence": "none"}\n', encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "prove.jsonl:1"):
                V.load_jsonl(path)

    def test_a_bad_hash_line_is_named(self):
        with tempfile.TemporaryDirectory() as t:
            (pathlib.Path(t) / "sources.sha256").write_text("abc\n", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "sources.sha256:1"):
                R.snapshot_hashes(t)


class Helpers(Base):
    """Fixtures for the classes below; holds no tests of its own."""
    URL = "https://acme.example/up#200"
    GONE = {"ref": "https://acme.example/gone#404", "quote": ""}

    def kept_pair(self):
        claims = [dict(c, status="kept") for c in F.CLAIMS]
        run, base = self.run_with(claims=claims), self.run_with(claims=claims)
        for d in (run, base):
            (d / "checks.jsonl").write_text(F._rows([{"id": c["id"], "checks": [{"check": "x", "query": "q", "status": "found"}]} for c in claims]), encoding="utf-8")
        return run, base

    def page(self, run, name, text):
        (run / "sources" / name).write_text(text, encoding="utf-8")
        with (run / "sources.sha256").open("a", encoding="utf-8") as f:
            f.write(f"{hashlib.sha256(text.encode()).hexdigest()}  sources/{name}\n")

    def serve(self, run, url, text):
        digest = hashlib.sha256(text.encode()).hexdigest()
        (run / "http-bodies" / digest).write_text(text, encoding="utf-8")
        cache = json.loads((run / "http-cache.json").read_text(encoding="utf-8"))
        cache[url] = {"status": 200, "sha256": digest}
        (run / "http-cache.json").write_text(json.dumps(cache), encoding="utf-8")

    def sides(self, a, b):
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = [a, b]
        return rows

    def gate_for(self, run, a, b):
        (run / "disprove.jsonl").write_text(F._rows(self.sides(a, b)), encoding="utf-8")
        return by_id(G.run_gates(run))["G3-contradicted"]


class Recheck(Helpers):
    """The reviewer's re-check of the first round of fixes. N numbers are its report's, Q numbers the blind test pass's."""


    def test_n1_the_same_url_twice_is_one_sided(self):
        for quote in ("", None):
            side = {"ref": self.URL, "quote": quote}
            self.assertEqual(self.contradicted([side, dict(side)])["reasons"].get("C-002"), "one-sided")

    def test_n2_a_quote_needs_words(self):
        run = self.run_with()
        for quote in (">", "&nbsp;", "&#32;", "...", "  "):
            self.assertEqual(G.Snapshot(run).check_ref({"ref": "sources/site.md#L2", "quote": quote}), "no-quote", quote)
            self.assertIn("no-quote", self.evidenced([{"ref": self.URL, "quote": quote}])["reasons"].get("C-001", ""), quote)

    def test_n2_a_wordless_quote_doesnt_rescue_a_restatement(self):
        own = {"ref": "sources/other.md#L1", "quote": "Acme answers in under a second."}
        self.assertEqual(self.evidenced([own, {"ref": self.URL, "quote": ">"}])["reasons"].get("C-001"), "restated")



    def test_n3_an_excluded_block_cant_be_reached_by_url(self):
        run = self.run_with()
        text = "<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\n"
        self.page(run, "reg.md", text)
        self.serve(run, "https://acme.example/reg.md", text)
        self.assertEqual(G.Snapshot(run, [RULE]).check_ref({"ref": "https://acme.example/reg.md#200", "quote": "Acme is listed"}), "quote-not-in-body")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "https://acme.example/reg.md#200", "quote": "Acme is listed"}))

    def test_n3_an_excluded_block_cant_be_reached_through_repo(self):
        run = self.run_with()
        (run / "repo" / "reg.md").write_text("<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\n", encoding="utf-8")
        self.assertEqual(G.Snapshot(run, [RULE]).check_ref({"ref": "repo/reg.md#L2", "quote": "Acme is listed"}), "quote-not-at-lines")

    def test_n4_a_page_cited_by_url_is_a_page(self):
        run = self.run_with()
        self.serve(run, "https://acme.example/other.md", F.OTHER)
        snap = G.Snapshot(run)
        self.assertTrue(G.restated("Acme answers in under a second.", [{"ref": "https://acme.example/other.md#200", "quote": "under a second"}], snap))

    def test_n4_a_repo_file_that_is_a_saved_page_is_a_page(self):
        run = self.run_with()
        (run / "repo" / "README.md").write_text(F.OTHER, encoding="utf-8")
        self.assertTrue(G.restated("Acme answers in under a second.", [{"ref": "repo/README.md#L1", "quote": "under a second"}], G.Snapshot(run)))

    def test_a_response_that_isnt_a_saved_page_is_an_artefact(self):
        run = self.run_with()
        self.serve(run, "https://raw.example/LICENSE", "MIT License\n")
        refs = [{"ref": "https://raw.example/LICENSE#200", "quote": "MIT License"}]
        self.assertFalse(G.restated("Released under the MIT License.", refs, G.Snapshot(run)))

    def test_repo_metadata_is_an_artefact(self):
        refs = [{"ref": "sources/github-repo.json#license.spdx_id", "quote": "MIT"}]
        self.assertFalse(G.restated("Released under the MIT License.", refs, G.Snapshot(self.run_with())))

    def test_n5_no_row_or_file_can_stop_the_gate(self):
        def prove(run, change):
            rows = [dict(r) for r in F.PROVE]
            rows[change[0]]["refs"] = change[1]
            (run / "prove.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def disprove(run, **change):
            rows = [dict(r) for r in F.DISPROVE]
            rows[1].update(change)
            (run / "disprove.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def claims(run, **change):
            rows = [dict(r) for r in F.CLAIMS]
            rows[0].update(change)
            (run / "claims.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def drop_claim(run):
            rows = [dict(r) for r in F.CLAIMS]
            del rows[0]["claim"]
            (run / "claims.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def write(name, text):
            return lambda run: (run / name).write_text(text, encoding="utf-8")

        breaks = {"prove refs a number": lambda r: prove(r, (0, 5)), "none refs a string": lambda r: prove(r, (2, "x")),
                  "disprove refs an object": lambda r: disprove(r, refs={"a": 1}), "sides a number": lambda r: disprove(r, sides=5),
                  "claim a number": lambda r: claims(r, claim=5), "claim missing": drop_claim, "sources a string": lambda r: claims(r, sources="x"),
                  "ref a number": lambda r: prove(r, (0, [{"ref": 5, "quote": "x"}])), "quote a number": lambda r: prove(r, (0, [{"ref": "sources/site.md#L1", "quote": 5}])),
                  "text not encodable": lambda r: claims(r, claim="\ud800"),
                  "rejects not json": write("lister-rejects.jsonl", "{"), "rejects a list": write("lister-rejects.jsonl", "[1]\n"),
                  "rejects without a reason": write("lister-rejects.jsonl", '{"proposed_text": "a"}\n'),
                  "checks row without checks": write("checks.jsonl", '{"id": "C-001", "checks": null}\n{"id": "C-002", "checks": []}\n{"id": "C-003", "checks": []}\n'),
                  "cache not json": write("http-cache.json", "{"), "cache a list": write("http-cache.json", "[]"),
                  "tool fetches not json": write("tool-fetches.json", "["), "tool fetches an object": write("tool-fetches.json", "{}")}
        for name, broke in breaks.items():
            run = self.run_with()
            self.assertEqual(G.run_gates(run)["outcome"], "pass", name)
            broke(run)
            with self.subTest(name):
                self.assertEqual(G.run_gates(run)["outcome"], "blocked")

    def test_n5_a_broken_baseline_blocks(self):
        def write(name, text):
            return lambda base: (base / name).write_text(text, encoding="utf-8")

        breaks = {"checks not json": write("checks.jsonl", "{"), "checks row bad": write("checks.jsonl", '{"id": "C-001", "checks": [1]}\n'),
                  "prove not json": write("prove.jsonl", "{"), "no prove": lambda b: (b / "prove.jsonl").unlink(),
                  "judge a string": write("judge.json", '{"C-001": "EVIDENCED"}'),
                  "claim without sources": write("claims.jsonl", '{"id": "C-001", "claim": "x", "status": "new"}\n')}
        for name, broke in breaks.items():
            run, base = self.kept_pair()
            broke(base)
            with self.subTest(name):
                self.assertEqual(G.run_gates(run, baseline=base, flip_rate=0.1)["outcome"], "blocked")

    def test_n6_a_null_quote_merges(self):
        self.assertEqual(R._refs("prove", [{"ref": "x", "quote": None}]), [{"pass": "prove", "ref": "x"}])

    def test_n7_two_sentences_on_one_line_are_two_sides(self):
        run = self.run_with()
        self.page(run, "one.md", "Acme is free for everyone. Plans start at 10 dollars a month.\n")
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = [{"ref": "sources/one.md#L1", "quote": "Acme is free for everyone."}, {"ref": "sources/one.md#L1", "quote": "Plans start at 10 dollars a month."}]
        (run / "disprove.jsonl").write_text(F._rows(rows), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["G3-contradicted"]["result"], "pass")

    def test_n8_a_shortened_copy_of_a_side_is_one_sided(self):
        one = F.SIDES[0]
        for quote in ("Acme is free for everyone", "is free for everyone."):
            self.assertEqual(self.contradicted([one, dict(one, quote=quote)])["reasons"].get("C-002"), "one-sided", quote)

    def test_n9_a_new_id_cant_reuse_a_published_one(self):
        claims = [dict(F.CLAIMS[0], status="kept"), dict(F.CLAIMS[1], status="new"), dict(F.CLAIMS[2], status="kept")]
        run = self.run_with(claims=claims)
        published, previous = self.root / "published", self.root / "previous"
        published.mkdir()
        previous.mkdir()
        (published / "claims.jsonl").write_text(F._rows(F.CLAIMS[:2]), encoding="utf-8")
        (previous / "claims.jsonl").write_text(F._rows([F.CLAIMS[0], F.CLAIMS[2]]), encoding="utf-8")
        gate = by_id(G.run_gates(run, baseline=published, previous=previous))["carried-ids"]
        self.assertEqual(gate["result"], "fail")
        self.assertIn("C-002", gate["detail"])

    def test_n13_two_stable_claims_cant_fail_so_it_isnt_a_pass(self):
        lines = [f"Claim number {i} holds." for i in range(1, 3)]
        claims = [{"id": f"C-{i:03d}", "claim": t, "kind": "number", "checkability": "A", "status": "kept",
                   "sources": [{"url": "https://acme.example/", "locator": f"sources/site.md L{i}"}]} for i, t in enumerate(lines, 1)]
        dirs = []
        for name, evidence in (("base", "none"), ("new", "artefact")):
            d = self.root / name
            (d / "sources").mkdir(parents=True)
            (d / "sources" / "site.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
            (d / "claims.jsonl").write_text(F._rows(claims), encoding="utf-8")
            (d / "prove.jsonl").write_text(F._rows([{"id": c["id"], "evidence": evidence, "note": "n", "refs": []} for c in claims]), encoding="utf-8")
            (d / "disprove.jsonl").write_text(F._rows([{"id": c["id"], "contradiction": "no", "note": "n", "refs": []} for c in claims]), encoding="utf-8")
            (d / "checks.jsonl").write_text(F._rows([{"id": c["id"], "checks": []} for c in claims]), encoding="utf-8")
            dirs.append(d)
        gate = G.g4_stability(dirs[1], dirs[0], 0.0, "note-text")
        self.assertEqual((gate["numbers"]["flipped"], gate["result"]), (2, "n/a"))


    def test_n15_a_repo_folder_with_a_hash_in_its_name(self):
        run = self.run_with()
        (run / "repo" / "c#").mkdir()
        (run / "repo" / "c#" / "guide.md").write_text("Hello there\n", encoding="utf-8")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "repo/c#/guide.md#L1", "quote": "Hello"}))

    def test_n17_a_ruling_to_contradicted_needs_a_confidence(self):
        rows = [dict(r) for r in F.DISPROVE]
        rows[0]["sides"] = F.SIDES
        run = self.run_with(disprove=rows)
        (run / "judge.json").write_text(json.dumps({"C-001": {"verdict": "CONTRADICTED", "note": "x"}}), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["G3-contradicted"]["reasons"].get("C-001"), "no-confidence")

    def test_ruled_rows_are_not_read_by_g3_other(self):
        rows = [dict(r) for r in F.PROVE]
        rows[2]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        run = self.run_with(prove=rows)
        (run / "judge.json").write_text(json.dumps({"C-003": {"verdict": "NO EVIDENCE PUBLISHED", "note": "x"}}), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["G3-other"]["result"], "pass")

    def test_g3_other_doesnt_count_a_row_twice(self):
        rows = [dict(r) for r in F.PROVE]
        rows[0]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        gates = by_id(G.run_gates(self.run_with(prove=rows)))
        self.assertEqual((gates["G3-evidenced"]["failing_ids"], gates["G3-other"]["failing_ids"]), (["C-001"], []))

    def test_an_imported_run_with_snapshots_has_them_hashed(self):
        run = F.make_run(self.root, imported=True)
        (run / "sources" / "other.md").write_text("changed\n", encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["A2"]["result"], "fail")


class RecheckLister(unittest.TestCase):
    def sources(self):
        return [("https://ex.com/a.md", L.Source("a.md", "We test every build.\nWe ship weekly on Fridays now.\n"))]

    def test_n12_a_duplicate_top_rewording_doesnt_cost_the_id(self):
        previous = [{"id": "C-001", "claim": "We test every build.", "sources": [], "kind": "process", "checkability": "A", "status": "new"},
                    {"id": "C-002", "claim": "We ship every week.", "sources": [], "kind": "process", "checkability": "A", "status": "new"}]
        out = LI.assemble(previous, self.sources(), {"reworded": [{"prev_id": "C-002", "text": "We test every build."}, {"prev_id": "C-002", "text": "We ship weekly on Fridays now."}]}, 2)
        self.assertEqual([(c["id"], c["status"]) for c in out["claims"]], [("C-001", "kept"), ("C-002", "reworded")])
        self.assertEqual(out["absent"], [])

    def test_n16_proposals_of_the_wrong_shape_are_rejected(self):
        for proposals in ({"new": ["text"]}, {"reworded": ["text"]}, {"new": None}, {"reworded": None}):
            out = LI.assemble([], self.sources(), proposals, 0)
            self.assertEqual(out["claims"], [], proposals)


class ThirdPass(Helpers):
    """The reviewer's third pass (H numbers) and QA's (F numbers)."""



    def test_h1_a_side_needs_words_unless_the_page_is_gone(self):
        run = self.run_with()
        self.assertIn("no-quote", self.gate_for(run, F.SIDES[0], self.GONE)["reasons"].get("C-002", ""))  # the claim names no URL
        for side in ({"ref": self.URL, "quote": ""}, {"ref": self.URL, "quote": None}, {"ref": self.URL, "quote": ">"}):
            self.assertIn("no-quote", self.gate_for(run, F.SIDES[0], side)["reasons"].get("C-002", ""), side)

    def test_h1_no_words_on_either_side_is_one_sided(self):
        run = self.run_with()
        self.serve(run, "https://acme.example/also-gone", "x")
        cache = json.loads((run / "http-cache.json").read_text(encoding="utf-8"))
        cache["https://acme.example/also-gone"]["status"] = 404
        (run / "http-cache.json").write_text(json.dumps(cache), encoding="utf-8")
        self.assertEqual(self.gate_for(run, self.GONE, {"ref": "https://acme.example/also-gone#404", "quote": ""})["reasons"].get("C-002"), "one-sided")

    def test_n3_rules_reach_bytes_that_arent_a_saved_page(self):
        run = self.run_with()
        rule = dict(RULE, files="reg.md")
        text = "<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\nOutside.\n"
        self.serve(run, "https://acme.example/sub/reg.md", text)
        (run / "repo" / "sub").mkdir()
        (run / "repo" / "sub" / "reg.md").write_text(text, encoding="utf-8")
        snap = G.Snapshot(run, [rule])
        self.assertEqual(snap.check_ref({"ref": "https://acme.example/sub/reg.md#200", "quote": "Acme is listed"}), "quote-not-in-body")
        self.assertEqual(snap.check_ref({"ref": "repo/sub/reg.md#L2", "quote": "Acme is listed"}), "quote-not-at-lines")
        self.assertIsNone(snap.check_ref({"ref": "https://acme.example/sub/reg.md#200", "quote": "Outside."}))

    def test_f1_a_trimmed_copy_on_another_page_is_one_sided(self):
        run = self.run_with()
        self.page(run, "a.md", "Acme runs in 12 regions.\n")
        self.page(run, "b.md", "Intro.\nAcme runs in 12 regions.\n")
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "Acme runs in 12 regions"}, {"ref": "sources/b.md#L2", "quote": "runs in 12 regions"})
        self.assertEqual(gate["reasons"].get("C-002"), "one-sided")

    def test_f1_a_real_difference_between_pages_passes(self):
        run = self.run_with()
        self.page(run, "a.md", "Acme runs in 12 regions.\n")
        self.page(run, "b.md", "Acme does not run in 12 regions.\n")
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "in 12 regions"}, {"ref": "sources/b.md#L1", "quote": "run in 12 regions"})
        self.assertEqual(gate["result"], "pass")

    def test_two_sentences_on_a_line_copied_to_two_pages_pass(self):
        run = self.run_with()
        line = "It is free for everyone. It costs 10 dollars.\n"
        self.page(run, "a.md", line)
        self.page(run, "b.md", "Intro.\n" + line)
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "It is free for everyone."}, {"ref": "sources/b.md#L2", "quote": "It costs 10 dollars."})
        self.assertEqual(gate["result"], "pass")

    def test_the_same_offset_in_two_different_files_is_not_the_same_place(self):
        run = self.run_with()
        self.page(run, "a.md", "Plans are free.\n")
        self.page(run, "b.md", "Plans are paid.\n")
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "Plans are free."}, {"ref": "sources/b.md#L1", "quote": "Plans are paid."})
        self.assertEqual(gate["result"], "pass")

    def test_f2_a_saved_page_cited_two_ways_is_one_side(self):
        run = self.run_with()
        text = "Acme runs in 9 regions today.\n"
        self.page(run, "press.md", text)
        self.serve(run, "https://acme.example/press.md", text)
        (run / "repo" / "press.md").write_text(text, encoding="utf-8")
        a = {"ref": "sources/press.md#L1", "quote": "Acme runs in 9 regions"}
        self.assertEqual(self.gate_for(run, a, {"ref": "https://acme.example/press.md#200", "quote": "9 regions today"})["reasons"].get("C-002"), "one-sided")
        self.assertEqual(self.gate_for(run, a, {"ref": "repo/press.md#L1", "quote": "9 regions today"})["reasons"].get("C-002"), "one-sided")

    def test_a_word_elsewhere_in_the_file_doesnt_make_the_sides_overlap(self):
        run = self.run_with()
        self.page(run, "p.md", "The free plan is here.\nOne more line.\nOther words.\nA paid plan too.\n")
        gate = self.gate_for(run, {"ref": "sources/p.md#L1", "quote": "free plan"}, {"ref": "sources/p.md#L4", "quote": "plan"})
        self.assertEqual(gate["result"], "pass")

    def test_metadata_cited_by_line_is_not_a_page(self):
        self.assertFalse(G.restated("Released under the MIT License.", [{"ref": "sources/github-repo.json#L1", "quote": "MIT"}], G.Snapshot(self.run_with())))

    def test_h2_what_the_gates_pass_merges(self):
        def claims(run, **change):
            rows = [dict(r) for r in F.CLAIMS]
            rows[0].update(change)
            (run / "claims.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def drop(run, key):
            rows = [dict(r) for r in F.CLAIMS]
            del rows[0][key]
            (run / "claims.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def note(run):
            rows = [dict(r) for r in F.PROVE]
            rows[0]["note"] = 5
            (run / "prove.jsonl").write_text(F._rows(rows), encoding="utf-8")

        def ruling(run):
            (run / "judge.json").write_text(json.dumps({"C-001": {"verdict": "EVIDENCED", "note": "\ud800"}}), encoding="utf-8")

        breaks = {"a note a number": note, "no checkability": lambda r: drop(r, "checkability"), "no sources": lambda r: claims(r, sources=[]),
                  "an unknown file": lambda r: claims(r, sources=[{"url": "https://acme.example/", "locator": "sources/gone.md L1"}]),
                  "empty text": lambda r: claims(r, claim=""), "not http": lambda r: claims(r, sources=[{"url": "ftp://x", "locator": "sources/site.md L2"}]),
                  "ruling not encodable": ruling, "no claims.md": lambda r: (r / "claims.md").unlink()}
        for name, broke in breaks.items():
            run = self.run_with()
            broke(run)
            with self.subTest(name):
                gates = by_id(G.run_gates(run))
                self.assertEqual(gates["A1"]["result"], "fail")

    def test_h3_deep_nesting_blocks(self):
        deep = "[" * 100000 + "]" * 100000
        for name in ("prove.jsonl", "claims.jsonl", "run.json", "judge.json"):
            run = self.run_with()
            (run / name).write_text(deep + "\n", encoding="utf-8")
            with self.subTest(name):
                self.assertEqual(G.run_gates(run)["outcome"], "blocked")

    def test_h3_an_infinite_rate_blocks(self):
        run, base = self.kept_pair()
        self.assertEqual(G.run_gates(run, baseline=base, flip_rate=float("inf"))["outcome"], "blocked")

    def test_h3_proposals_of_the_wrong_shape(self):
        srcs = [("https://ex.com/a.md", L.Source("a.md", "We ship weekly.\n"))]
        for proposals in ([], None, "x", 5):
            self.assertEqual(LI.assemble([], srcs, proposals, 0)["claims"], [], proposals)

    def test_a_locator_past_the_end_is_not_unchanged(self):
        self.assertIsNone(G._own_lines({"sources": [{"locator": "sources/x.md L9"}]}, {"x.md": ["one"]}))
        self.assertIsNone(G._own_lines({"sources": [{"locator": "sources/x.md L1-9"}]}, {"x.md": ["one"]}))

    def test_a_bad_baseline_row_is_named_by_the_baseline_assertion(self):
        run, base = self.kept_pair()
        (base / "checks.jsonl").write_text('{"id": "C-001", "checks": [1]}\n', encoding="utf-8")
        gate = by_id(G.run_gates(run, baseline=base, flip_rate=0.1))["baseline"]
        self.assertEqual(gate["result"], "fail")
        self.assertIn("checks.jsonl:1", gate["detail"])

    def test_a_bad_baseline_ruling_is_named_by_the_baseline_assertion(self):
        run, base = self.kept_pair()
        (base / "judge.json").write_text('{"C-001": "EVIDENCED"}', encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run, baseline=base))["baseline"]["result"], "fail")

    def test_refs_and_sides_of_the_wrong_type_are_named_by_a1(self):
        for name, change in (("prove.jsonl", {"refs": {"a": 1}}), ("disprove.jsonl", {"sides": {"a": 1}})):
            source = F.PROVE if name.startswith("prove") else F.DISPROVE
            rows = [dict(r) for r in source]
            rows[0].update(change)
            run = self.run_with()
            (run / name).write_text(F._rows(rows), encoding="utf-8")
            self.assertIn(f"{name}:1", by_id(G.run_gates(run))["A1"]["detail"], change)


class LastPass(Helpers):
    """The reviewer's last pass, and the mutants that survived round four."""

    def test_high1_a_gone_page_is_a_side_only_if_the_claim_names_it(self):
        run = self.run_with()
        self.assertIn("no-quote", self.gate_for(run, F.SIDES[0], self.GONE)["reasons"].get("C-002", ""))
        claims = [dict(c) for c in F.CLAIMS]
        claims[1]["claim"] = "Acme is free for everyone at acme.example/gone."
        claims[1]["sources"] = [{"url": "https://acme.example/", "locator": "sources/site.md L3"}]
        run = self.run_with(claims=claims)
        (run / "sources" / "site.md").write_text(F.SITE.replace("Acme is free for everyone.", "Acme is free for everyone at acme.example/gone."), encoding="utf-8")
        lines = (run / "sources.sha256").read_text(encoding="utf-8").splitlines()
        text = (run / "sources" / "site.md").read_text(encoding="utf-8")
        lines = [l if "site.md" not in l else f"{hashlib.sha256(text.encode()).hexdigest()}  sources/site.md" for l in lines]
        (run / "sources.sha256").write_text("\n".join(lines) + "\n", encoding="utf-8")
        side = {"ref": "sources/site.md#L3", "quote": "Acme is free for everyone at acme.example/gone."}
        self.assertEqual(self.gate_for(run, side, self.GONE)["result"], "pass")

    def test_high2_one_sentence_on_an_unsaved_page_is_one_side(self):
        run = self.run_with()
        self.page(run, "a.md", "Acme runs in 12 regions.\n")
        self.serve(run, "https://other.example/copy", "Intro.\nAcme runs in 12 regions.\n")
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "Acme runs in 12 regions."}, {"ref": "https://other.example/copy#200", "quote": "Acme runs in 12 regions"})
        self.assertEqual(gate["reasons"].get("C-002"), "one-sided")

    def test_a_quote_found_twice_on_a_page_cited_by_url_must_quote_more(self):
        run = self.run_with()
        text = "Plans are free. Plans are free for students.\n"
        self.page(run, "p.md", text)
        self.serve(run, "https://acme.example/p.md", text)
        self.page(run, "q.md", "Plans are paid.\n")
        gate = self.gate_for(run, {"ref": "https://acme.example/p.md#200", "quote": "Plans are free"}, {"ref": "sources/q.md#L1", "quote": "Plans are paid."})
        self.assertIn("quote-not-unique", gate["reasons"].get("C-002", ""))


    def test_the_same_sentence_inside_different_lines_is_one_side(self):
        run = self.run_with()
        self.page(run, "a.md", "First. Acme is free for everyone.\n")
        self.page(run, "b.md", "Acme is free for everyone. Then more.\n")
        gate = self.gate_for(run, {"ref": "sources/a.md#L1", "quote": "Acme is free for everyone."}, {"ref": "sources/b.md#L1", "quote": "Acme is free for everyone."})
        self.assertEqual(gate["reasons"].get("C-002"), "one-sided")

    def test_a_saved_page_cited_by_a_url_with_another_name_keeps_its_exclusions(self):
        run = self.run_with()
        text = "<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\n"
        self.page(run, "home.md", text)
        self.serve(run, "https://acme.example/", text)
        rule = dict(RULE, files="home.md")
        self.assertEqual(G.Snapshot(run, [rule]).check_ref({"ref": "https://acme.example/#200", "quote": "Acme is listed"}), "quote-not-in-body")

    def test_a_repo_copy_under_another_name_keeps_the_pages_exclusions(self):
        run = self.run_with()
        text = "<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\n"
        self.page(run, "home.md", text)
        (run / "repo" / "copy.md").write_text(text, encoding="utf-8")
        rule = dict(RULE, files="home.md")
        self.assertEqual(G.Snapshot(run, [rule]).check_ref({"ref": "repo/copy.md#L2", "quote": "Acme is listed"}), "quote-not-at-lines")

    def test_overlap_across_a_line_break_in_one_file(self):
        run = self.run_with()
        self.page(run, "p.md", "Acme is free\nfor everyone today.\nOther.\n")
        gate = self.gate_for(run, {"ref": "sources/p.md#L1-2", "quote": "Acme is free for everyone"}, {"ref": "sources/p.md#L2", "quote": "for everyone today."})
        self.assertEqual(gate["reasons"].get("C-002"), "one-sided")

    def test_rows_the_merge_doesnt_read_are_still_shape_checked(self):
        for change in ([{"ref": 5, "quote": "x"}], [{"ref": "sources/site.md#L2", "quote": 5}]):
            rows = [dict(r) for r in F.DISPROVE]
            rows[0]["refs"] = change  # an evidenced row's disprove refs: not in the register
            run = self.run_with(disprove=rows)
            gates = by_id(G.run_gates(run))
            self.assertIn("disprove.jsonl:1", gates["A1"]["detail"], change)


class Final(Helpers):
    """QA's last two cases, and the mutants that survived round five."""

    def named_run(self, claim):
        claims = [dict(c) for c in F.CLAIMS]
        claims[1]["claim"] = claim
        run = self.run_with(claims=claims)
        text = F.SITE.replace("Acme is free for everyone.", claim)
        (run / "sources" / "site.md").write_text(text, encoding="utf-8")
        lines = (run / "sources.sha256").read_text(encoding="utf-8").splitlines()
        lines = [l if "site.md" not in l else f"{hashlib.sha256(text.encode()).hexdigest()}  sources/site.md" for l in lines]
        (run / "sources.sha256").write_text("\n".join(lines) + "\n", encoding="utf-8")
        return run

    def side_gate(self, run, other):
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = [{"ref": "sources/site.md#L3", "quote": "Acme docs live at"}, other]
        (run / "disprove.jsonl").write_text(F._rows(rows), encoding="utf-8")
        return by_id(G.run_gates(run))["G3-contradicted"]

    def cache(self, run, url, status):
        data = json.loads((run / "http-cache.json").read_text(encoding="utf-8"))
        data[url] = {"status": status, "sha256": "0" * 64}
        (run / "http-cache.json").write_text(json.dumps(data), encoding="utf-8")

    def test_f1_a_prefix_of_the_named_url_is_not_it(self):
        run = self.named_run("Acme docs live at https://acme.example/docs.")
        for url in ("https://acme.example/docs", "https://acme.example/doc", "https://acme.example"):
            self.cache(run, url, 404)
        self.assertEqual(self.side_gate(run, {"ref": "https://acme.example/docs#404", "quote": ""})["result"], "pass")
        self.assertIn("no-quote", self.side_gate(run, {"ref": "https://acme.example/doc#404", "quote": ""})["reasons"].get("C-002", ""))
        self.assertIn("no-quote", self.side_gate(run, {"ref": "https://acme.example#404", "quote": ""})["reasons"].get("C-002", ""))

    def test_a_url_inside_a_longer_host_is_not_named(self):
        run = self.named_run("Acme docs live at https://beta.acme.example/docs.")
        self.cache(run, "https://acme.example/docs", 404)
        self.assertIn("no-quote", self.side_gate(run, {"ref": "https://acme.example/docs#404", "quote": ""})["reasons"].get("C-002", ""))

    def test_a_named_url_that_answers_is_not_gone(self):
        run = self.named_run("Acme docs live at https://acme.example/docs.")
        self.cache(run, "https://acme.example/docs", 200)
        self.assertIn("no-quote", self.side_gate(run, {"ref": "https://acme.example/docs#200", "quote": ""})["reasons"].get("C-002", ""))

    def test_f2_a_side_quoting_words_found_twice_on_a_url_must_quote_more(self):
        run = self.run_with()
        text = "Acme runs in 9 regions today.\nIt has 9 regions today and more.\n"
        self.page(run, "press.md", text)
        self.serve(run, "https://acme.example/press.md", text)
        rows = [dict(r) for r in F.DISPROVE]
        rows[1]["sides"] = [{"ref": "sources/press.md#L1", "quote": "Acme runs in 9 regions"}, {"ref": "https://acme.example/press.md#200", "quote": "9 regions today"}]
        (run / "disprove.jsonl").write_text(F._rows(rows), encoding="utf-8")
        reason = by_id(G.run_gates(run))["G3-contradicted"]["reasons"].get("C-002", "")
        self.assertIn("quote-not-unique", reason)
        rows[1]["sides"][1]["quote"] = "It has 9 regions today and more."
        (run / "disprove.jsonl").write_text(F._rows(rows), encoding="utf-8")
        self.assertEqual(by_id(G.run_gates(run))["G3-contradicted"]["result"], "pass")

    def test_overlap_is_half_open_and_keeps_its_reach(self):
        self.assertFalse(G._overlap([(0, 4)], [(4, 8)]))
        self.assertTrue(G._overlap([(0, 5)], [(4, 8)]))
        self.assertTrue(G._overlap([(0, 10), (2, 4)], [(5, 6)]))
        self.assertTrue(G._overlap([(5, 6)], [(0, 10), (2, 4)]))
        self.assertFalse(G._overlap([(0, 2), (3, 4)], [(2, 3), (4, 9)]))
        self.assertFalse(G._overlap([], [(0, 9)]))


if __name__ == "__main__":
    unittest.main()
