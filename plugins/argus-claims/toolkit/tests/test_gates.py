# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/gates.py . Each gate passes on a clean fixture and fails on its mutation (H-C)."""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import pathlib
import re
import shutil
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"
R5, R6 = RUNS / "onedroid-2026-10-28-r5", RUNS / "onedroid-2026-10-28-r6"

spec = importlib.util.spec_from_file_location("gates", os.path.join(TOOLKIT, "gates.py"))
G = importlib.util.module_from_spec(spec)
spec.loader.exec_module(G)

BODY = "uptime was 99.9 percent"
BODY_SHA = hashlib.sha256(BODY.encode()).hexdigest()
SITE = "# Acme\nAcme answers in under a second.\nAcme is free for everyone.\nPlans start at 10 dollars a month.\n"
OTHER = "Acme answers in under a second.\nMeasured latency was 0.4 seconds.\n"
PAGE = "<p>Acme &amp; co ship <b>weekly</b>.</p>\n<p>Second line.</p>\n"
CLAIMS = [{"id": "C-001", "claim": "Acme answers in under a second.", "kind": "number", "checkability": "A", "status": "new",
           "sources": [{"url": "https://acme.example/", "locator": "sources/site.md L2 (under \"Acme\")"}]},
          {"id": "C-002", "claim": "Acme is free for everyone.", "kind": "status", "checkability": "A", "status": "new",
           "sources": [{"url": "https://acme.example/", "locator": "sources/site.md L3"}]},
          {"id": "C-003", "claim": "Plans start at 10 dollars a month.", "kind": "number", "checkability": "B", "status": "new",
           "sources": [{"url": "https://acme.example/", "locator": "sources/site.md L4"}]}]
PROVE = [{"id": "C-001", "evidence": "artefact", "note": "measured",
          "refs": [{"ref": "sources/other.md#L2", "quote": "Measured latency was 0.4 seconds."}]},
         {"id": "C-002", "evidence": "none", "note": "n", "refs": [{"ref": "sources/site.md#L3", "quote": "free"}]},
         {"id": "C-003", "evidence": "restated", "note": "n", "refs": [{"ref": "sources/site.md#L4", "quote": "Plans"}]}]
SIDES = [{"ref": "sources/site.md#L3", "quote": "Acme is free for everyone."},
         {"ref": "sources/site.md#L4", "quote": "Plans start at 10 dollars a month."}]
DISPROVE = [{"id": "C-001", "contradiction": "no", "note": "n", "refs": [{"ref": "sources/site.md#L2", "quote": "Acme"}]},
            {"id": "C-002", "contradiction": "yes", "confidence": "high", "note": "n", "sides": SIDES,
             "refs": [{"ref": "sources/site.md#L4", "quote": "10 dollars"}]},
            {"id": "C-003", "contradiction": "no", "note": "n", "refs": [{"ref": "sources/site.md#L4", "quote": "Plans"}]}]


def _rows(rows):
    return "".join(json.dumps(r) + "\n" for r in rows)


def make_run(root, claims=CLAIMS, prove=PROVE, disprove=DISPROVE, imported=False):
    run = pathlib.Path(tempfile.mkdtemp(dir=root)) / "run"
    (run / "sources").mkdir(parents=True)
    (run / "repo").mkdir()
    (run / "http-bodies").mkdir()
    files = {"site.md": SITE, "other.md": OTHER, "page.html": PAGE,
             "github-repo.json": json.dumps({"license": {"spdx_id": "MIT"}, "stars": 3})}
    for name, text in files.items():
        (run / "sources" / name).write_text(text, encoding="utf-8")
    (run / "sources.sha256").write_text("".join(
        f"{hashlib.sha256(t.encode()).hexdigest()}  sources/{n}\n" for n, t in files.items()), encoding="utf-8")
    (run / "repo" / "LICENSE").write_text("MIT License\nCopyright\n", encoding="utf-8")
    (run / "http-bodies" / BODY_SHA).write_text(BODY, encoding="utf-8")
    (run / "http-cache.json").write_text(json.dumps({"https://acme.example/up": {"status": 200, "sha256": BODY_SHA},
                                                     "https://acme.example/gone": {"status": 404, "sha256": "0" * 64}}), encoding="utf-8")
    (run / "run.json").write_text(json.dumps({"publisher": "Acme", "domain": "acme.example", "hosts": ["acme.example"],
                                              "fetched_at": "2026-11-02", "imported": imported}), encoding="utf-8")
    (run / "claims.jsonl").write_text(_rows(claims), encoding="utf-8")
    (run / "claims.md").write_text("| https://acme.example/ | sources/site.md |\n", encoding="utf-8")
    (run / "prove.jsonl").write_text(_rows(prove), encoding="utf-8")
    (run / "disprove.jsonl").write_text(_rows(disprove), encoding="utf-8")
    return run


def by_id(result):
    return {g["id"]: g for g in result["gates"]}


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)

    def run_with(self, prove=None, disprove=None, claims=None, judge=None):
        run = make_run(self.root, claims or CLAIMS, prove or PROVE, disprove or DISPROVE)
        if judge:
            (run / "judge.json").write_text(json.dumps(judge), encoding="utf-8")
        return run


class Clean(Base):
    def test_a_clean_run_passes_every_gate_it_can_run(self):
        result = G.run_gates(self.run_with())
        self.assertEqual(result["outcome"], "pass")
        gates = by_id(result)
        self.assertEqual(gates["G3-contradicted"]["result"], "pass")
        self.assertEqual(gates["G3-evidenced"]["result"], "pass")
        self.assertEqual(gates["G3-contradicted"]["numbers"]["rows"], 1)
        self.assertEqual(gates["G3-evidenced"]["numbers"]["rows"], 1)
        self.assertEqual(gates["G4"]["result"], "n/a")
        self.assertEqual(gates["G5"]["result"], "n/a")

    def test_kinds_follow_the_design(self):
        gates = by_id(G.run_gates(self.run_with()))
        self.assertEqual((gates["A1"]["kind"], gates["A2"]["kind"]), ("assertion", "assertion"))
        self.assertEqual(gates["G3-contradicted"]["kind"], "hard")
        for gid in ("G3-evidenced", "G3-other", "G4", "G5"):
            self.assertEqual(gates[gid]["kind"], "soft", gid)


class References(Base):
    def reason(self, item):
        run = self.run_with()
        return G.Snapshot(run).check_ref(item)

    def test_each_form_resolves(self):
        for item in ({"ref": "sources/site.md#L2", "quote": "Acme answers"}, {"ref": "sources/site.md#L2-3", "quote": "second. Acme is free"},
                     {"ref": "sources/site.md#L2-L3", "quote": "Acme is free"}, {"ref": "repo/LICENSE#L1", "quote": "MIT License"},
                     {"ref": "https://acme.example/up#200", "quote": "99.9 percent"}, {"ref": "https://acme.example/gone#404", "quote": ""},
                     {"ref": "sources/github-repo.json#license.spdx_id", "quote": "MIT"}, {"ref": "sources/github-repo.json#stars", "quote": "3"},
                     {"ref": "sources/github-repo.json#L1", "quote": "spdx_id"}):
            self.assertIsNone(self.reason(item), item)

    def test_each_failure_is_named(self):
        for item, why in (("sources/site.md#L2", "not-structured"),
                          ({"ref": "the about page", "quote": "x"}, "bad-form"),
                          ({"ref": "sources/nope.md#L1", "quote": "x"}, "no-such-file"),
                          ({"ref": "sources/../run.json#L1", "quote": "x"}, "bad-form"),
                          ({"ref": "repo/../run.json#L1", "quote": "x"}, "bad-form"),
                          ({"ref": "sources//etc/passwd#L1", "quote": "x"}, "bad-form"),
                          ({"ref": "repo//etc/passwd#L1", "quote": "x"}, "bad-form"),
                          ({"ref": "repo/nope#L1", "quote": "x"}, "no-such-file"),
                          ({"ref": "sources/site.md#L99", "quote": "x"}, "no-such-line"),
                          ({"ref": "sources/site.md#L0", "quote": "x"}, "no-such-line"),
                          ({"ref": "sources/site.md#L3-2", "quote": "x"}, "no-such-line"),
                          ({"ref": "sources/site.md#L2", "quote": "Plans start"}, "quote-not-at-lines"),
                          ({"ref": "sources/site.md#L2", "quote": "words nobody wrote"}, "quote-not-at-lines"),
                          ({"ref": "sources/site.md#L2", "quote": ""}, "no-quote"),
                          ({"ref": "sources/site.md#L2"}, "no-quote"),
                          ({"ref": "https://acme.example/never#200", "quote": ""}, "url-not-fetched"),
                          ({"ref": "https://acme.example/up#404", "quote": ""}, "status-differs"),
                          ({"ref": "https://acme.example/gone#404", "quote": "gone"}, "body-not-stored"),
                          ({"ref": "https://acme.example/up#200", "quote": "words nobody wrote"}, "quote-not-in-body"),
                          ({"ref": "sources/github-repo.json#nope", "quote": "x"}, "no-such-key"),
                          ({"ref": "sources/github-repo.json#stars", "quote": "4"}, "quote-not-in-value")):
            self.assertEqual(self.reason(item), why, item)

    def test_a_link_out_of_the_run_is_refused(self):
        run = self.run_with()
        secret = self.root / "outside.md"
        secret.write_text("secret words\n", encoding="utf-8")
        (run / "repo" / "link.md").symlink_to(secret)
        self.assertEqual(G.Snapshot(run).check_ref({"ref": "repo/link.md#L1", "quote": "secret words"}), "bad-form")

    def test_a_symlink_loop_is_no_such_file(self):
    # a symlink loop: Python 3.12's Path.resolve() raised RuntimeError on it, which nothing caught
        run = self.run_with()
        for root in ("repo", "sources"):
            with self.subTest(root=root):
                (run / root / "loop.md").symlink_to(run / root / "loop.md")
                self.assertEqual(G.Snapshot(run).check_ref({"ref": f"{root}/loop.md#L1", "quote": "x"}), "no-such-file")

    def test_a_symlink_loop_for_a_folder_is_no_such_file(self):
        run = self.run_with()
        for root in ("repo", "sources"):
            with self.subTest(root=root):
                shutil.rmtree((run / root))
                (run / root).symlink_to((run / root))  # a symlink loop where the folder was
                self.assertEqual(G.Snapshot(run).check_ref({"ref": f"{root}/a.md#L1", "quote": "x"}), "no-such-file")

    def test_a_quote_may_cross_lines_and_ignores_html_and_whitespace(self):
        self.assertIsNone(self.reason({"ref": "sources/page.html#L1", "quote": "Acme & co ship weekly."}))
        self.assertIsNone(self.reason({"ref": "sources/site.md#L2-3", "quote": "second.\n   Acme"}))

    def test_a_quote_must_lie_inside_the_cited_range(self):
        self.assertEqual(self.reason({"ref": "sources/site.md#L3", "quote": "second. Acme is free"}), "quote-not-at-lines")

    def test_a_tool_fetch_counts_like_the_cache(self):
        run = self.run_with()
        (run / "tool-fetches.json").write_text(json.dumps([{"url": "https://acme.example/t", "status": 200, "sha256": BODY_SHA}]), encoding="utf-8")
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "https://acme.example/t#200", "quote": "uptime"}))

    def test_a_line_in_an_excluded_block_is_not_a_reference(self):
        run = self.run_with()
        (run / "sources" / "site.md").write_text("<!-- claims-register:start -->\nAcme is listed here.\n<!-- claims-register:end -->\n", encoding="utf-8")
        rules = [{"kind": "markers", "files": "*", "start": "claims-register:start", "end": "claims-register:end"}]
        self.assertIsNone(G.Snapshot(run).check_ref({"ref": "sources/site.md#L2", "quote": "Acme is listed"}))
        self.assertEqual(G.Snapshot(run, rules).check_ref({"ref": "sources/site.md#L2", "quote": "Acme is listed"}), "quote-not-at-lines")




class Contradicted(Base):
    def failing(self, disprove=None, **kw):
        gate = by_id(G.run_gates(self.run_with(disprove=disprove, **kw)))["G3-contradicted"]
        return gate["result"], gate["failing_ids"], gate.get("reasons", {})

    def with_row(self, **change):
        rows = [dict(r) for r in DISPROVE]
        rows[1].update(change)
        return rows

    def test_a_one_sided_yes_fails(self):
        for sides in ([], SIDES[:1], [SIDES[0], SIDES[0]], SIDES + SIDES[:1]):
            result, ids, reasons = self.failing(self.with_row(sides=sides))
            self.assertEqual((result, ids), ("fail", ["C-002"]), sides)
            self.assertIn("one-sided", reasons["C-002"])

    def test_no_sides_field_fails(self):
        rows = self.with_row()
        del rows[1]["sides"]
        self.assertEqual(self.failing(rows)[:2], ("fail", ["C-002"]))

    def test_a_side_with_a_wrong_line_fails(self):
        result, ids, reasons = self.failing(self.with_row(sides=[SIDES[0], {"ref": "sources/site.md#L2", "quote": SIDES[1]["quote"]}]))
        self.assertEqual((result, ids), ("fail", ["C-002"]))
        self.assertIn("quote-not-at-lines", reasons["C-002"])

    def test_a_bad_reference_beside_good_sides_fails(self):
        self.assertEqual(self.failing(self.with_row(refs=[{"ref": "sources/site.md#L4", "quote": "invented"}]))[:2], ("fail", ["C-002"]))

    def test_hard_failure_blocks_publishing(self):
        result = G.run_gates(self.run_with(disprove=self.with_row(sides=[])))
        self.assertEqual(result["outcome"], "blocked")


class Evidenced(Base):
    def failing(self, refs, **kw):
        rows = [dict(r) for r in PROVE]
        rows[0]["refs"] = refs
        gate = by_id(G.run_gates(self.run_with(prove=rows, **kw)))["G3-evidenced"]
        return gate["result"], gate["failing_ids"], gate.get("reasons", {})

    def test_a_restated_claim_on_another_page_is_not_evidence(self):
        result, ids, reasons = self.failing([{"ref": "sources/other.md#L1", "quote": "Acme answers in under a second."}])
        self.assertEqual((result, ids), ("fail", ["C-001"]))
        self.assertEqual(reasons["C-001"], "restated")

    def test_a_quote_inside_the_claim_is_restated(self):
        self.assertEqual(self.failing([{"ref": "sources/other.md#L1", "quote": "under a second"}])[2]["C-001"], "restated")

    def test_the_claim_inside_a_longer_quote_is_restated(self):
        refs = [{"ref": "sources/site.md#L2-3", "quote": "Acme answers in under a second. Acme is free for everyone."}]
        self.assertEqual(self.failing(refs)[2]["C-001"], "restated")

    def test_one_independent_quote_is_enough(self):
        refs = [{"ref": "sources/other.md#L1", "quote": "Acme answers in under a second."}, {"ref": "sources/other.md#L2", "quote": "Measured latency"}]
        self.assertEqual(self.failing(refs)[0], "pass")

    def test_a_row_with_no_refs_never_reaches_this_gate(self):
        rows = [dict(r) for r in PROVE]
        rows[0]["refs"] = []
        gates = by_id(G.run_gates(self.run_with(prove=rows)))
        self.assertEqual((gates["A1"]["result"], gates["G3-evidenced"]["result"]), ("fail", "n/a"))

    def test_a_failure_is_soft(self):
        rows = [dict(r) for r in PROVE]
        rows[0]["refs"] = [{"ref": "sources/site.md#L4", "quote": "invented"}]
        self.assertEqual(G.run_gates(self.run_with(prove=rows))["outcome"], "needs-acknowledgement")

    def test_a_ruling_settles_the_row(self):
        judge = {"C-001": {"verdict": "EVIDENCED", "note": "read by hand"}}
        self.assertEqual(self.failing([{"ref": "sources/site.md#L4", "quote": "invented"}], judge=judge)[0], "pass")

    def test_a_row_ruled_out_of_evidenced_is_not_checked(self):
        judge = {"C-001": {"verdict": "NO EVIDENCE PUBLISHED", "note": "x"}}
        self.assertEqual(self.failing([{"ref": "sources/site.md#L4", "quote": "invented"}], judge=judge)[0], "pass")


class Imported(Base):
    def test_free_form_references_fail_on_a_new_run(self):
        run = self.run_with(prove=[dict(r, refs=["sources/other.md#L2"]) for r in PROVE],
                            disprove=[dict(r, refs=["sources/site.md#L4"]) for r in DISPROVE])
        gates = by_id(G.run_gates(run))
        self.assertEqual(gates["G3-evidenced"]["result"], "fail")
        self.assertIn("not-structured", gates["G3-evidenced"]["reasons"]["C-001"])

    def test_an_imported_run_is_not_applicable(self):
        run = make_run(self.root, imported=True)
        gates = by_id(G.run_gates(run))
        self.assertEqual((gates["G3-contradicted"]["result"], gates["G3-evidenced"]["result"]), ("n/a", "n/a"))




class Stability(Base):
    """A small baseline and a run on the same lines, moved or changed one case at a time."""

    def pair(self, n=6, flips=0, site_new=None, check_new=None):
        lines = [f"Claim number {i} holds." for i in range(1, n + 1)]
        claims = [{"id": f"C-{i:03d}", "claim": t, "kind": "number", "checkability": "A", "status": "kept",
                   "sources": [{"url": "https://acme.example/", "locator": f"sources/site.md L{i}"}]} for i, t in enumerate(lines, 1)]
        grade = lambda flip: [{"id": c["id"], "evidence": "artefact" if flip else "none", "note": "n", "refs": []} for c in claims]
        disprove = [{"id": c["id"], "contradiction": "no", "note": "n", "refs": []} for c in claims]
        base, run = self.root / "base", self.root / "new"
        for d, prove in ((base, grade(False)), (run, grade(False))):
            (d / "sources").mkdir(parents=True)
            (d / "sources" / "site.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
            (d / "claims.jsonl").write_text(_rows(claims), encoding="utf-8")
            (d / "prove.jsonl").write_text(_rows(prove), encoding="utf-8")
            (d / "disprove.jsonl").write_text(_rows(disprove), encoding="utf-8")
        moved = grade(False)
        for row in moved[:flips]:
            row["evidence"] = "artefact"
        (run / "prove.jsonl").write_text(_rows(moved), encoding="utf-8")
        if site_new:
            (run / "sources" / "site.md").write_text(site_new(lines), encoding="utf-8")
        for d, status in ((base, "found"), (run, check_new or "found")):
            (d / "checks.jsonl").write_text(_rows([{"id": c["id"], "checks": [{"check": "repo-grep", "query": "q", "status": status if c["id"] == "C-001" else "found", "hits": [str(d)]}]}
                                                   for c in claims]), encoding="utf-8")
        return run, base

    def g4(self, run, base, rate):
        return G.g4_stability(run, base, rate, "note-text")

    def test_the_floor_is_two_claims(self):
        run, base = self.pair(flips=2)
        self.assertEqual(self.g4(run, base, 0.0)["result"], "pass")

    def test_a_third_flip_fails(self):
        run, base = self.pair(flips=3)
        gate = self.g4(run, base, 0.0)
        self.assertEqual((gate["result"], gate["failing_ids"]), ("fail", ["C-001", "C-002", "C-003"]))

    def test_a_flip_on_a_changed_line_does_not_count(self):
        run, base = self.pair(flips=3, site_new=lambda ls: "\n".join(["Claim number 1 changed."] + ls[1:]) + "\n")
        gate = self.g4(run, base, 0.0)
        self.assertEqual((gate["numbers"]["same_lines"], gate["numbers"]["flipped"], gate["result"]), (5, 2, "pass"))

    def test_lines_that_only_moved_are_unchanged(self):
        run, base = self.pair(flips=3)
        (run / "sources" / "site.md").write_text("A new first line.\n" + (base / "sources" / "site.md").read_text(encoding="utf-8"), encoding="utf-8")
        rows = [json.loads(l) for l in (run / "claims.jsonl").read_text(encoding="utf-8").splitlines()]
        for i, row in enumerate(rows, 2):
            row["sources"][0]["locator"] = f"sources/site.md L{i}"
        (run / "claims.jsonl").write_text(_rows(rows), encoding="utf-8")
        self.assertEqual(self.g4(run, base, 0.0)["numbers"]["same_lines"], 6)

    def test_a_flip_with_a_changed_check_outcome_does_not_count(self):
        run, base = self.pair(flips=3, check_new="not-found")
        gate = self.g4(run, base, 0.0)
        self.assertEqual((gate["numbers"]["stable"], gate["numbers"]["flipped"], gate["result"]), (5, 2, "pass"))

    def test_changed_hits_alone_do_not_make_a_row_unstable(self):
        run, base = self.pair(flips=0, check_new="found")
        self.assertEqual(self.g4(run, base, 0.0)["numbers"]["stable"], 6)

    def test_no_baseline_is_not_applicable(self):
        run, _base = self.pair()
        self.assertEqual(G.g4_stability(run, None, 0.1, "note-text")["result"], "n/a")

    def test_a_baseline_without_snapshots_is_not_applicable(self):
        run, base = self.pair()
        shutil.rmtree(base / "sources")
        gate = self.g4(run, base, 0.1)
        self.assertEqual(gate["result"], "n/a")
        self.assertIn("no snapshots", gate["detail"])


class Lister(Base):
    def rejects(self, rows, new=98):
        claims = [dict(CLAIMS[0], id=f"C-{i:03d}", status="new") for i in range(1, new + 1)]
        run = self.root / "lister"
        run.mkdir()
        (run / "claims.jsonl").write_text(_rows(claims), encoding="utf-8")
        (run / "lister-rejects.jsonl").write_text(_rows(rows), encoding="utf-8")
        return G.g5_lister(run)

    def test_no_file_is_not_applicable(self):
        run = self.root / "none"
        run.mkdir()
        (run / "claims.jsonl").write_text("", encoding="utf-8")
        self.assertEqual(G.g5_lister(run)["result"], "n/a")

    def test_two_percent_passes(self):
        gate = self.rejects([{"proposed_text": "a", "reason": "not-verbatim"}, {"proposed_text": "b", "reason": "not-verbatim"}])
        self.assertEqual((gate["result"], gate["numbers"]["proposals"], gate["numbers"]["rejects"]), ("pass", 100, 2))

    def test_above_two_percent_fails(self):
        rows = [{"proposed_text": str(i), "reason": "not-verbatim"} for i in range(3)]
        self.assertEqual(self.rejects(rows, new=97)["result"], "fail")

    def test_carried_claims_are_not_proposals(self):
        claims = [dict(CLAIMS[0], id=f"C-{i:03d}", status="kept") for i in range(1, 200)] + [dict(CLAIMS[0], id="C-200", status="reworded")]
        run = self.root / "carried"
        run.mkdir()
        (run / "claims.jsonl").write_text(_rows(claims), encoding="utf-8")
        (run / "lister-rejects.jsonl").write_text(_rows([{"proposed_text": "a", "reason": "not-verbatim"}]), encoding="utf-8")
        gate = G.g5_lister(run)
        self.assertEqual((gate["numbers"]["proposals"], gate["result"]), (2, "fail"))

    def test_rejects_from_the_excluded_block_are_listed(self):
        gate = self.rejects([{"proposed_text": "from the register", "reason": "in-excluded-block"}, {"proposed_text": "x", "reason": "not-verbatim"}])
        self.assertEqual(gate["numbers"]["by_reason"], {"in-excluded-block": 1, "not-verbatim": 1})
        self.assertEqual(gate["in_excluded_block"], ["from the register"])


class Assertions(Base):
    def test_a_tampered_source_blocks_the_run(self):
        run = self.run_with()
        (run / "sources" / "other.md").write_text(OTHER + "changed\n", encoding="utf-8")
        result = G.run_gates(run)
        self.assertEqual((by_id(result)["A2"]["result"], result["outcome"]), ("fail", "blocked"))

    def test_a_missing_pass_row_blocks_the_run(self):
        result = G.run_gates(self.run_with(prove=PROVE[:2]))
        self.assertEqual((by_id(result)["A1"]["result"], result["outcome"]), ("fail", "blocked"))

    def test_a_bad_baseline_id_blocks_the_run(self):
        run = self.run_with()
        base = self.root / "base"
        base.mkdir()
        (base / "claims.jsonl").write_text(_rows([CLAIMS[0]]), encoding="utf-8")  # the run calls C-001 new
        result = G.run_gates(run, baseline=base)
        self.assertEqual((by_id(result)["carried-ids"]["result"], result["outcome"]), ("fail", "blocked"))

    def test_private_evidence_runs_only_with_a_file(self):
        run = self.run_with()
        self.assertNotIn("private-evidence", by_id(G.run_gates(run)))
        record = {"holder": "Acme", "sha256": "b" * 64, "shown": "2026-11-01", "seen_by": "s"}
        (run / "private-evidence.json").write_text(json.dumps({"C-001": record}), encoding="utf-8")
        result = G.run_gates(run)
        self.assertEqual((by_id(result)["private-evidence"]["result"], result["outcome"]), ("fail", "blocked"))


class Cli(Base):
    def test_writes_gates_json_and_exits_by_outcome(self):
        run = self.run_with()
        out = self.root / "gates.json"
        with contextlib.redirect_stdout(io.StringIO()):
            code = G.main([str(run), "--out", str(out)])
        written = json.loads(out.read_text(encoding="utf-8"))
        self.assertEqual((code, written["version"], written["outcome"]), (0, 2, "pass"))  # version 2:

    def test_a_blocked_run_exits_non_zero(self):
        run = self.run_with(prove=PROVE[:2])
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(G.main([str(run)]), 1)


if __name__ == "__main__":
    unittest.main()
