# SPDX-License-Identifier: Apache-2.0
"""RED list for claims_harness.py, one test per validation rule in the harness spec plus the acceptance shapes.

    python3 -I -m unittest discover -s toolkit/tests -v

Self-contained: every test builds its own run directory under a temp dir; no network (a fake fetch records calls).
"""
import hashlib
import json
import os
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import claims_harness as H  # noqa: E402

CLAIMS = [
    {"id": "C-001", "claim": "The coding agent cost 49% less with the tester ($1.01 vs $1.97).",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /case-study: result table"}],
     "kind": "comparison", "checkability": "A"},
    {"id": "C-002", "claim": "With the tester, the coding agent used 69% fewer tokens (2.37 million vs 0.72 million).",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /case-study: result table"}],
     "kind": "number", "checkability": "A"},
    {"id": "C-003", "claim": "A builder token reaches the same six-tool surface (validate-config, run, get-sagas, tail-logs), never the authoring commands.",
     "sources": [{"url": "https://example.ai/docs.md", "locator": "Section 2"}], "kind": "capability", "checkability": "B"},
    {"id": "C-004", "claim": "argus doctor --tester prints one line per phase and exits 4 on any FAIL (v0.3.47 or later).",
     "sources": [{"url": "https://example.ai/docs.md", "locator": "Section 4"}], "kind": "capability", "checkability": "B"},
    {"id": "C-005", "claim": "Walkthrough videos exist (youtu.be/WJvsBV4sXFU) and the image is at ghcr.io/example/runner.",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /quickstart"}], "kind": "process", "checkability": "B"},
    {"id": "C-006", "claim": "The Privacy Policy was last updated 14 October 2026 and the Terms on 7 October 2026.",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /privacy: header"}], "kind": "status", "checkability": "A"},
    {"id": "C-007", "claim": "Anyone can sign up for the evaluation control plane with an account.",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /quickstart"}], "kind": "status", "checkability": "B"},
    {"id": "C-008", "claim": "The runner's AMQP sampler under jmeter-plugins/amqp keeps its own Apache-2.0 licence file.",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /changelog"}], "kind": "licence", "checkability": "A"},
    {"id": "C-009", "claim": "The runner was open sourced on 2026-10-09; the repository has been public since 7 October.",
     "sources": [{"url": "https://api.github.com/repos/example/runner", "locator": "created_at"}], "kind": "status", "checkability": "A"},
    {"id": "C-010", "claim": "Half of the checks failed (50%, 2 of 3); the token endpoint is /agent/mcp.",
     "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /quickstart"}], "kind": "number", "checkability": "A"},
    {"id": "C-011", "claim": "Argus checks read the customer's database in read-only transactions.",
     "sources": [{"url": "https://example.ai/docs.md", "locator": "Security"}], "kind": "capability", "checkability": "B"},
]

LLMS_FULL = """# OneDroid
# PAGE: https://example.ai/
Hero: proper testing now costs what the coding costs.
# PAGE: https://example.ai/case-study
Result table
| Cost | $1.97 | $1.01 (-49%) |
| Tokens | 2.37 million | 0.72 million (-69%) |
# PAGE: https://example.ai/quickstart
Create a token and call /agent/mcp.
Watch it done: youtu.be/WJvsBV4sXFU
Half of the checks: 2 of 3 failed.
# PAGE: https://example.ai/changelog
2026-10-09

### The runner is open source
MIT (its AMQP sampler keeps its own Apache-2.0 licence); public since 7 October.
Not in it: the hosted control plane. A run
still needs an account there, available by request.

2026-09-10

Older entry with nothing relevant.
# PAGE: https://example.ai/privacy
Effective date: 19 July 2026 · Last updated: 14 October 2026
# PAGE: https://example.ai/terms
Effective date: 19 July 2026 · Last updated: 7 October 2026
"""

DOCS = """# Docs
Section 2: a builder token reaches validate-config, run, get-sagas and tail-logs.
Section 4: argus doctor --tester exits 4 on any FAIL. Since v0.3.47.
Security: database reads happen in read-only transactions.
"""

REPO = {
    "internal/mcpserver/tools.go": 'package mcpserver\n{Name: "runner__get_sagas"},\n{Name: "runner__get_tail_logs"},\n',
    "cmd/argus/doctor.go": 'package main\n// exit 4 on any FAIL\nreturn exitFailed\n',
    "internal/scenario/verifysql.go": 'package scenario\n// VF4 — READ-ONLY, matched on word boundaries\n',
    "jmeter-plugins/amqp/LICENSE": "Apache License\nVersion 2.0, January 2004\n",
    "LICENSE": "MIT License\n",
    "bin/blob.bin": "\x00\x01binary",
}

GITHUB = {"full_name": "example/runner", "private": False, "created_at": "2026-10-07T22:26:48Z",
          "pushed_at": "2026-10-27T10:00:00Z", "open_issues_count": 3, "license": {"spdx_id": "MIT"}}

RUN = {"publisher": "Example", "domain": "example.ai",
       "hosts": ["example.ai", "api.github.com", "ghcr.io"], "repo_commit": "abc1234", "fetched_at": "2026-10-27T15:35:00Z"}


FAKE_SHA_LLMS = hashlib.sha256(b"body of https://example.ai/llms-full.txt").hexdigest()


class FakeFetch:
    def __init__(self, status=200):
        self.calls = []
        self.status = status

    def __call__(self, url):
        self.calls.append(url)
        if "youtu" in url:
            raise AssertionError("a refused host was fetched: " + url)
        body = ("body of " + url).encode()
        return {"status": self.status, "sha256": hashlib.sha256(body).hexdigest(), "bytes": len(body), "final_url": url}


def make_run(tmp, with_repo=True, claims=None):
    run_dir = os.path.join(tempfile.mkdtemp(dir=tmp), "run")
    os.makedirs(os.path.join(run_dir, "sources"))
    with open(os.path.join(run_dir, "claims.jsonl"), "w") as f:
        for c in (claims or CLAIMS):
            f.write(json.dumps(c) + "\n")
    with open(os.path.join(run_dir, "claims.md"), "w") as f:
        f.write("| source URL | local file | HTTP | bytes | sha256 |\n|---|---|---|---|---|\n")
        f.write(f"| https://example.ai/llms-full.txt | sources/llms-full.txt | 200 | 1 | {FAKE_SHA_LLMS} |\n")
        f.write("| https://example.ai/docs.md | sources/docs.md | 200 | 1 | " + "0" * 64 + " |\n")
        f.write("| https://api.github.com/repos/example/runner | sources/github-repo.json | 200 | 1 | x |\n")
    with open(os.path.join(run_dir, "sources", "llms-full.txt"), "w") as f:
        f.write(LLMS_FULL)
    with open(os.path.join(run_dir, "sources", "docs.md"), "w") as f:
        f.write(DOCS)
    with open(os.path.join(run_dir, "sources", "github-repo.json"), "w") as f:
        json.dump(GITHUB, f)
    with open(os.path.join(run_dir, "run.json"), "w") as f:
        json.dump(RUN, f)
    if with_repo:
        for path, body in REPO.items():
            full = os.path.join(run_dir, "repo", path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w") as f:
                f.write(body)
    return run_dir


def rows_by_id(path):
    return {r["id"]: r for r in H.read_jsonl(path)}


def checks(row, kind, query=None):
    return [c for c in row["checks"] if c["check"] == kind and (query is None or c.get("query") == query)]


class HarnessTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="claims-harness-test-")
        self.addCleanup(shutil.rmtree, self.tmp, True)

    def run_check(self, with_repo=True, offline=False, fetch=None, claims=None):
        run_dir = make_run(self.tmp, with_repo=with_repo, claims=claims)
        fetch = fetch or FakeFetch()
        out, rows, summary = H.run_check(run_dir, offline=offline, fetch=fetch)
        return run_dir, out, rows_by_id(out), fetch, summary

    # VR-1
    def test_vr1_one_row_per_claim_same_order_no_invented_ids(self):
        run_dir, out, rows, _, _ = self.run_check()
        ids = [r["id"] for r in H.read_jsonl(out)]
        self.assertEqual(ids, [c["id"] for c in CLAIMS])
        self.assertEqual(len(ids), len(set(ids)))

    # VR-2 / S2
    def test_vr2_no_repo_reports_no_repo_never_not_found(self):
        run_dir, out, rows, _, summary = self.run_check(with_repo=False)
        repo_rows = [c for r in rows.values() for c in r["checks"] if c["check"] in ("repo-grep", "repo-file")]
        self.assertTrue(repo_rows)
        self.assertEqual({c["status"] for c in repo_rows}, {"no-repo"})
        with open(summary) as f:
            self.assertIn("ABSENT", f.read())

    # VR-3 / S3
    def test_vr3_host_outside_run_json_is_refused_without_a_request(self):
        run_dir, out, rows, fetch, _ = self.run_check()
        gets = {c["url"]: c["status"] for c in checks(rows["C-005"], "http-get")}
        self.assertEqual(gets["https://youtu.be/WJvsBV4sXFU"], "error:host-not-allowed")
        self.assertEqual(gets["https://ghcr.io/example/runner"], 200)
        self.assertNotIn("https://youtu.be/WJvsBV4sXFU", fetch.calls)
        self.assertIn("https://ghcr.io/example/runner", fetch.calls)

    def test_vr3_one_request_per_distinct_url_and_cache_survives_a_second_run(self):
        run_dir, out, rows, fetch, _ = self.run_check()
        self.assertEqual(len(fetch.calls), len(set(fetch.calls)))
        first = len(fetch.calls)
        self.assertGreater(first, 0)
        fetch2 = FakeFetch()
        H.run_check(run_dir, fetch=fetch2)
        self.assertEqual(fetch2.calls, [], "second run must answer every GET from http-cache.json")
        row = next(c for c in checks(rows["C-005"], "http-get") if "ghcr" in c["url"])
        self.assertEqual(len(row["sha256"]), 64)

    def test_vr3_server_error_is_retried_once_then_recorded(self):
        fetch = FakeFetch(status=503)
        run_dir, out, rows, fetch, _ = self.run_check(fetch=fetch)
        self.assertEqual(fetch.calls.count("https://ghcr.io/example/runner"), 2)
        self.assertEqual([c["status"] for c in checks(rows["C-005"], "http-get") if "ghcr" in c["url"]], [503])

    def test_vr3_bare_path_without_a_named_host_is_no_host(self):
        run_dir, out, rows, fetch, _ = self.run_check()
        gets = [c for c in checks(rows["C-010"], "http-get") if c.get("role") != "source"]
        self.assertEqual([(c["url"], c["status"]) for c in gets], [("/agent/mcp", "error:no-host")])
        self.assertFalse(any("/agent/mcp" in u for u in fetch.calls))

    def test_vr3_offline_mode_makes_no_request(self):
        run_dir, out, rows, fetch, _ = self.run_check(offline=True)
        self.assertEqual(fetch.calls, [])
        self.assertIn("error:offline", [c["status"] for c in checks(rows["C-005"], "http-get")])

    def test_vr3_every_claim_source_is_fetched_and_compared_with_the_saved_copy(self):
        _, _, rows, fetch, _ = self.run_check()
        src = {c["url"]: c for c in checks(rows["C-001"], "http-get") if c.get("role") == "source"}
        self.assertEqual(list(src), ["https://example.ai/llms-full.txt"])
        self.assertIs(src["https://example.ai/llms-full.txt"]["changed_since_saved"], False)
        src = {c["url"]: c for c in checks(rows["C-003"], "http-get") if c.get("role") == "source"}
        self.assertIs(src["https://example.ai/docs.md"]["changed_since_saved"], True)
        self.assertEqual(src["https://example.ai/docs.md"]["saved_sha256"], "0" * 64)
        self.assertEqual(fetch.calls.count("https://example.ai/docs.md"), 1)

    def test_vr3_redirect_only_to_an_allowed_host(self):
        h = H._OneRedirect({"example.ai"})
        req = H.urllib.request.Request("https://example.ai/a", headers={"User-Agent": H.USER_AGENT})
        with self.assertRaises(H.RedirectRefused):
            h.redirect_request(req, None, 302, "Found", {}, "https://elsewhere.test/b")
        new = h.redirect_request(req, None, 302, "Found", {}, "https://example.ai/b")
        self.assertEqual(new.full_url, "https://example.ai/b")
        self.assertEqual(new.get_method(), "GET")

    def test_policy_claims_get_opposite_wording_rows(self):
        _, _, rows, _, _ = self.run_check()
        opp = {c["query"]: c for c in rows["C-007"]["checks"] if c.get("role") == "opposite"}
        self.assertIn("by request", opp)
        self.assertEqual(opp["by request"]["status"], "found")
        self.assertTrue(any(h.startswith("sources/llms-full.txt#L") for h in opp["by request"]["hits"]))
        self.assertEqual(opp["needs an account"]["status"], "found")
        self.assertFalse(any(c.get("role") == "opposite" for c in rows["C-001"]["checks"]))

    # VR-4
    def test_vr4_arithmetic_consistent_within_displayed_precision(self):
        _, _, rows, _, _ = self.run_check()
        n49 = rows["C-001"]["numbers"][0]
        self.assertEqual(n49["status"], "consistent", n49)
        self.assertEqual(sorted(n49["operands_found"]), ["$1.01", "$1.97"])
        self.assertTrue(n49["arith"].startswith("1-1.01/1.97=0.487"))
        n69 = rows["C-002"]["numbers"][0]
        self.assertEqual(n69["status"], "consistent", n69)   # 69.6% stated as 69%: within one unit
        self.assertIn("0.696", n69["arith"])

    def test_vr4_inconsistent_and_not_evaluable(self):
        _, _, rows, _, _ = self.run_check()
        n = rows["C-010"]["numbers"][0]
        self.assertEqual(n["status"], "inconsistent", n)      # 2 of 3 is 67%, not 50%
        self.assertTrue(n["arith"].startswith("2/3="), n)
        claims = [{"id": "C-902", "claim": "Runs doubled by 100% (3 against 2) in a week.",
                   "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /quickstart"}], "kind": "number", "checkability": "A"}]
        _, _, rows2, _, _ = self.run_check(claims=claims)
        n2 = rows2["C-902"]["numbers"][0]
        self.assertEqual(n2["status"], "not-evaluable", n2)   # no wording cue: no operator is guessed
        self.assertIn("1-2/3", n2["arith"])
        claims = [{"id": "C-903", "claim": "3.1% of developers highly trust AI output (Developer Survey 2025, n = 33,244).",
                   "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /"}], "kind": "number", "checkability": "B"}]
        _, _, rows3, _, _ = self.run_check(claims=claims)
        n3 = rows3["C-903"]["numbers"][0]
        self.assertEqual(n3["status"], "not-evaluable", n3)   # a year and a sample size are not operands
        self.assertNotIn("2025", n3["operands_found"])
        claims = [{"id": "C-900", "claim": "Costs fell 40% ($9.99 vs $5.55).",
                   "sources": [{"url": "https://example.ai/docs.md", "locator": "x"}], "kind": "number", "checkability": "A"}]
        _, _, rows, _, _ = self.run_check(claims=claims)
        self.assertEqual(rows["C-900"]["numbers"][0]["status"], "not-evaluable")

    # VR-5
    def test_vr5_dated_lines_quote_whole_lines_with_file_and_line(self):
        _, _, rows, _, _ = self.run_check()
        dl = rows["C-006"]["dated_lines"]
        lines = LLMS_FULL.split("\n")
        l14 = lines.index("Effective date: 19 July 2026 · Last updated: 14 October 2026") + 1
        l7 = lines.index("Effective date: 19 July 2026 · Last updated: 7 October 2026") + 1
        self.assertIn(f"sources/llms-full.txt#L{l14}: Effective date: 19 July 2026 · Last updated: 14 October 2026", dl)
        self.assertIn(f"sources/llms-full.txt#L{l7}: Effective date: 19 July 2026 · Last updated: 7 October 2026", dl)
        self.assertTrue(any(d.startswith("sources/github-repo.json#L1:") and "2026-10-07" in d for d in dl), dl)

    def test_vr5_status_claim_gets_lines_inside_dated_blocks_the_c097_class(self):
        _, _, rows, _, _ = self.run_check()
        dl = rows["C-007"]["dated_lines"]
        lines = LLMS_FULL.split("\n")
        hit = lines.index("still needs an account there, available by request.") + 1
        date = lines.index("2026-10-09") + 1
        self.assertIn(f"sources/llms-full.txt#L{hit} [dated 2026-10-09 at L{date}]: still needs an account there, available by request.", dl)
        # a line a check already hit ranks first inside its dated block, so the cap never drops it
        old = H.MAX_DATED
        H.MAX_DATED = 1
        try:
            _, _, rows, _, _ = self.run_check()
        finally:
            H.MAX_DATED = old
        self.assertEqual(len(rows["C-007"]["dated_lines"]), 1)
        self.assertIn(f"#L{hit} [dated", rows["C-007"]["dated_lines"][0])
        self.assertFalse(any("Older entry" in d for d in dl))

    # VR-6 / S4
    def test_vr6_two_runs_give_byte_identical_checks_jsonl(self):
        run_dir, out, _, _, _ = self.run_check()
        with open(out, "rb") as f:
            h1 = hashlib.sha256(f.read()).hexdigest()
        H.run_check(run_dir, fetch=FakeFetch())
        with open(out, "rb") as f:
            h2 = hashlib.sha256(f.read()).hexdigest()
        self.assertEqual(h1, h2)

    # VR-7 / VR-8
    def test_vr7_vr8_stdlib_only_and_nothing_executed(self):
        self.assertFalse(hasattr(H, "subprocess"))
        with open(H.__file__) as f:
            src = f.read()
        for word in ("subprocess", "os.system", "exec(", "eval(", "importlib"):
            self.assertNotIn(word, src.replace("no subprocess at all", ""), word)

    # detectors and the repo checks (S1 shapes)
    def test_command_tokens_reach_the_repo_including_the_underscore_variant(self):
        _, _, rows, _, _ = self.run_check()
        row = rows["C-003"]
        self.assertIn("command", row["types"])
        hits = {c["query"]: c for c in checks(row, "repo-grep")}
        self.assertEqual(hits["get_sagas"]["status"], "found")
        self.assertIn("internal/mcpserver/tools.go#L2", hits["get_sagas"]["hits"])
        self.assertEqual(hits["tail_logs"]["status"], "found")
        self.assertTrue(row.get("negative"))

    def test_exit_code_and_version_and_argus_command(self):
        _, _, rows, _, _ = self.run_check()
        row = rows["C-004"]
        q = {c["query"]: c["status"] for c in checks(row, "repo-grep")}
        self.assertEqual(q.get("exit 4"), "found")
        self.assertEqual(q.get("argus doctor"), "not-found")
        self.assertEqual(q.get("--tester"), "not-found")
        self.assertIn("version", row["types"])
        vs = checks(row, "versions-seen")[0]
        self.assertEqual(vs["per_source"]["docs.md"], ["0.3.47"])

    def test_phrase_then_token_the_read_only_case(self):
        _, _, rows, _, _ = self.run_check()
        q = {c["query"]: c for c in checks(rows["C-011"], "repo-grep")}
        self.assertEqual(q["read-only transactions"]["status"], "not-found")
        self.assertEqual(q["read-only"]["status"], "found")
        self.assertEqual(q["read-only"]["match"], "case-insensitive")
        self.assertIn("internal/scenario/verifysql.go#L2", q["read-only"]["hits"])

    def test_licence_file_check_lists_the_plugin_licence(self):
        _, _, rows, _, _ = self.run_check()
        rf = checks(rows["C-008"], "repo-file")[0]
        self.assertEqual(rf["status"], "found")
        self.assertTrue(any(h.startswith("jmeter-plugins/amqp/LICENSE: Apache License") for h in rf["hits"]), rf)
        self.assertIn("licence", rows["C-008"]["types"])
        pg = {c["query"]: c["status"] for c in checks(rows["C-008"], "repo-grep")}
        self.assertEqual(pg.get("jmeter-plugins/amqp"), "found")

    def test_repo_metadata_fields(self):
        _, _, rows, _, _ = self.run_check()
        md = checks(rows["C-009"], "repo-metadata")[0]
        self.assertEqual(md["status"], "found")
        self.assertEqual(md["fields"]["created_at"], "2026-10-07T22:26:48Z")
        self.assertEqual(md["fields"]["license.spdx_id"], "MIT")
        self.assertIn("date", rows["C-009"]["types"])
        self.assertTrue(any("2026-10-09" in d for d in rows["C-009"]["dated_lines"]))

    def test_binary_files_are_skipped_and_claim_with_no_tokens_gets_three_nouns(self):
        _, _, rows, _, _ = self.run_check()
        self.assertFalse(any("blob.bin" in h for r in rows.values() for c in r["checks"] for h in c.get("hits", [])))
        rg = {c["query"]: c for c in checks(rows["C-003"], "repo-grep")}
        self.assertIn("internal/mcpserver/tools.go#L2", rg["get_sagas"]["hits"])
        claims = [{"id": "C-901", "claim": "Independent testing now costs the same order as the AI coding.",
                   "sources": [{"url": "https://example.ai/llms-full.txt", "locator": "PAGE /"}], "kind": "process", "checkability": "A"}]
        _, _, rows, _, _ = self.run_check(claims=claims)
        self.assertEqual(rows["C-901"]["types"], ["other"])
        self.assertEqual(len(checks(rows["C-901"], "source-grep")), 3)

    # VR-9 / S5
    def test_vr9_prompt_contains_prompt_text_sentence_and_check_block(self):
        run_dir, out, rows, _, _ = self.run_check()
        p = H.run_prompt("prove", run_dir)
        with open(p) as f:
            text = f.read()
        with open(os.path.join(os.path.dirname(H.__file__), "prompts", "prove.md")) as f:
            base = f.read()
        self.assertIn(base.split("\n")[0].replace("{{PUBLISHER}}", "Example"), text)
        self.assertIn("Example (example.ai)", text)
        self.assertIn(run_dir + "/claims.jsonl", text)
        self.assertIn(H.GRADE_SENTENCE, text)
        self.assertIn("### C-003  types:", text)
        self.assertIn("repo-grep `get_sagas`: found internal/mcpserver/tools.go#L2", text)
        self.assertIn("read-only clone", text)
        self.assertLess(len(text), H.PROMPT_LIMIT)

    def test_vr9_large_block_goes_to_a_side_file(self):
        run_dir, out, rows, _, _ = self.run_check()
        old = H.PROMPT_LIMIT
        H.PROMPT_LIMIT = 100
        try:
            p = H.run_prompt("disprove", run_dir)
        finally:
            H.PROMPT_LIMIT = old
        with open(p) as f:
            text = f.read()
        self.assertIn("checks-for-prompt.md", text)
        self.assertTrue(os.path.exists(os.path.join(run_dir, "checks-for-prompt.md")))
        self.assertNotIn("### C-003", text)

    def test_cli_check_prints_rows_and_sha(self):
        run_dir = make_run(self.tmp)
        H.default_fetch, saved = (lambda url: {"status": 200, "sha256": "0" * 64, "bytes": 0, "final_url": url}), H.default_fetch
        try:
            import io, contextlib
            buf = io.StringIO()
            with contextlib.redirect_stdout(buf):
                rc = H.main(["claims_harness.py", "check", run_dir, "--offline"])
        finally:
            H.default_fetch = saved
        self.assertEqual(rc, 0)
        self.assertIn(f"{len(CLAIMS)} rows, sha256 ", buf.getvalue())


if __name__ == "__main__":
    unittest.main()
