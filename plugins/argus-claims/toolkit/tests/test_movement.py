# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/movement.py . Goldens: the live onedroid.ai/evidence/onedroid.ai change log
(fetched 2026-10-29), which states for each run how many ids were carried, re-quoted, new and gone, and where the
previous run's contradictions went. Those sentences were written by the orchestrator, not by this code.
"""
import importlib.util
import os
import pathlib
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
TOOLKIT = os.path.dirname(HERE)
RUNS = pathlib.Path(TOOLKIT).parent / "testdata" / "runs"

spec = importlib.util.spec_from_file_location("movement", os.path.join(TOOLKIT, "movement.py"))
M = importlib.util.module_from_spec(spec)
spec.loader.exec_module(M)

E, C, N = "EVIDENCED", "CONTRADICTED", "NO EVIDENCE PUBLISHED"

# (baseline, new, total, carried, re-quoted, new ids, gone, {from CONTRADICTED -> to: n} incl. "absent", remain)
PUBLISHED = [
    ("onedroid-2026-10-27-rerun", "onedroid-2026-10-28", 510, 230, 23, 280, None, None),
    ("onedroid-2026-10-28", "onedroid-2026-10-28-r3", 596, 493, 30, 103, 17, {N: 23, E: 4, "absent": 2, C: 5}),
    ("onedroid-2026-10-28-r3", "onedroid-2026-10-28-r4", 602, 596, 12, 6, None, {N: 12, E: 8, C: 1}),
    ("onedroid-2026-10-28-r4", "onedroid-2026-10-28-r5", 629, 593, 14, 36, 9, {E: 7, N: 4, "absent": 1}),
    ("onedroid-2026-10-28-r5", "onedroid-2026-10-28-r6", 629, 629, 3, 0, 0, {E: 3, N: 1}),
]




class Shape(unittest.TestCase):
    def test_moves_are_counted_and_listed(self):
        base_claims = [{"id": "C-001"}, {"id": "C-002"}, {"id": "C-003"}]
        base_verdicts = {"C-001": C, "C-002": E, "C-003": N}
        new_claims = [{"id": "C-001", "status": "kept"}, {"id": "C-002", "status": "reworded"},
                      {"id": "C-004", "status": "new"}]
        new_verdicts = {"C-001": E, "C-002": E, "C-004": N}
        m = M.movement(base_claims, base_verdicts, new_claims, new_verdicts, baseline_run="r-1")
        self.assertEqual((m["kept"], m["reworded"], m["new"], m["absent"]), (["C-001"], ["C-002"], ["C-004"], ["C-003"]))
        self.assertEqual(m["moves"], {"CONTRADICTED->EVIDENCED": 1})
        self.assertEqual(m["moved"], [{"id": "C-001", "from": C, "to": E}])
        self.assertEqual(m["from_contradicted"], {E: 1})
        self.assertEqual(m["baseline_run"], "r-1")

    def test_an_id_with_a_status_but_unknown_to_the_baseline_is_new(self):
        m = M.movement([], {}, [{"id": "C-009", "status": "kept"}], {"C-009": N})
        self.assertEqual(m["new"], ["C-009"])

    def test_markdown_lists_the_counts(self):
        m = M.movement([{"id": "C-001"}], {"C-001": C}, [{"id": "C-001", "status": "kept"}], {"C-001": N})
        md = M.to_markdown(m)
        self.assertIn("CONTRADICTED -> NO EVIDENCE PUBLISHED | 1", md)


if __name__ == "__main__":
    unittest.main()
