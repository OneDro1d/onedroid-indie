# SPDX-License-Identifier: Apache-2.0
"""Each claim's check section for the grader ("the grader's inputs"): the `### C-nnn` block the
harness's format_check_block writes, one claim at a time, so a batch carries only its own claims' checks.

    blocks(rows) -> {id: text} rows = checks.jsonl, in order

Stdlib only. The text comes from claims_harness.format_check_block itself, so it can't drift from the harness.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import claims_harness as H  # noqa: E402

HEAD = len(H.format_check_block([]).split("\n"))  # the heading, a blank line, the grade sentence, a blank line


def blocks(rows):
    out = {}
    for row in rows:
        if row["id"] in out:
            raise ValueError(f"checks.jsonl has {row['id']} twice")
        lines = H.format_check_block([row]).split("\n")
        out[row["id"]] = "\n".join(lines[HEAD:-1])  # without the shared heading and the trailing blank line
    return out
