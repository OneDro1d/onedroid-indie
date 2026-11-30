# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/check_blocks.py: each claim's `### C-nnn` check section, as the harness writes it
("the grader's inputs"). The golden is the prompt the harness wrote for an earlier run
(testdata, not bundled), not output of this code."""
import importlib.util
import json
import os
import pathlib
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"

spec = importlib.util.spec_from_file_location("check_blocks", os.path.join(TOOLKIT, "check_blocks.py"))
B = importlib.util.module_from_spec(spec)
spec.loader.exec_module(B)


def jsonl(path):
    return [json.loads(l) for l in pathlib.Path(path).read_text(encoding="utf-8").splitlines() if l.strip()]


def sections(prompt):
    """{id: section text} from a saved prompt: each `### C-nnn` line up to the next `### ` line or the end."""
    out, current, lines = {}, None, []
    for line in prompt.split("\n"):
        if line.startswith("### "):
            if current:
                out[current] = "\n".join(lines).rstrip("\n")
            current, lines = line.split()[1], [line]
        elif current:
            lines.append(line)
    if current:
        out[current] = "\n".join(lines).rstrip("\n")
    return out




class Shapes(unittest.TestCase):
    def test_negative_and_no_checks(self):
        got = B.blocks([{"id": "C-007", "types": ["policy", "other"], "negative": True, "checks": []},
                        {"id": "C-008", "types": [], "checks": []}])
        self.assertEqual(got, {"C-007": "### C-007  types: policy, other  negative: true",
                               "C-008": "### C-008  types: "})

    def test_each_check_kind(self):
        row = {"id": "C-001", "types": ["license"], "checks": [
            {"check": "repo-grep", "query": "MIT", "status": "found", "hits": ["LICENSE#L1"], "total": 3},
            {"check": "source-grep", "query": "free", "status": "not-found", "hits": [], "role": "opposite"},
            {"check": "http-get", "url": "https://x.example/a", "status": 200, "sha256": "ab" * 32, "role": "source",
             "changed_since_saved": True},
            {"check": "repo-metadata", "status": "found", "fields": {"b": 1, "a": 2}},
            {"check": "versions-seen", "per_source": {"z.md": ["1.0"], "a.md": ["2.0"]}},
            {"check": "repo-file", "query": "LICENSE", "status": "found", "hits": ["LICENSE", "COPYING"]}],
            "dated_lines": ["sources/a.md#L3 (2024)"],
            "numbers": [{"text": "40%", "operands_found": 2, "page": "a.md", "arith": "ok", "status": "found"}]}
        self.assertEqual(B.blocks([row])["C-001"], "\n".join([
            "### C-001  types: license",
            "- repo-grep `MIT`: found LICENSE#L1 (+2 more)",
            "- source-grep (opposite wording) `free`: not-found ",
            "- http-get (claim source) https://x.example/a: 200 sha256 " + "ab" * 8 + "… CHANGED since the saved copy",
            '- repo-metadata: found {"a": 2, "b": 1}',
            '- versions-seen: {"a.md": ["2.0"], "z.md": ["1.0"]}',
            "- repo-file LICENSE: found LICENSE | COPYING",
            "- dated: sources/a.md#L3 (2024)",
            "- numbers 40%: operands 2 on a.md arith ok → found"]))

    def test_two_rows_with_one_id_are_refused(self):  # review8 finding 12: the first row's checks were dropped
        with self.assertRaises(ValueError) as e:
            B.blocks([{"id": "C-001", "types": [], "checks": []}, {"id": "C-001", "types": ["x"], "checks": []}])
        self.assertIn("C-001", str(e.exception))

    def test_the_rows_are_not_changed(self):
        row = {"id": "C-001", "types": ["x"], "checks": [{"check": "repo-grep", "query": "q", "status": "found",
                                                          "hits": ["a#L1"]}]}
        before = json.dumps(row, sort_keys=True)
        B.blocks([row])
        self.assertEqual(json.dumps(row, sort_keys=True), before)


if __name__ == "__main__":
    unittest.main()
