# SPDX-License-Identifier: Apache-2.0
"""The one verdict rule (00-overview, R-05.1). Every other tool calls this; nothing else decides a verdict.

    python3 -I verdict.py <run_dir> [--low-rule confidence-field|note-text] [--out verdicts.jsonl]

A reviewer's ruling in <run_dir>/judge.json comes first: one of the three verdict words replaces the passes' verdict
(shown with its note); WITHDRAWN keeps the passes' verdict but drops the claim from tables and counts; any other value
is ignored, as gen-evidence-page.py always did. Then: disprove "yes" -> CONTRADICTED; else prove "artefact" ->
EVIDENCED; else EVIDENCE PRIVATE if <run_dir>/private-evidence.json has a record for the claim (: never set by a
pass, never over a contradiction or an artefact); else NO EVIDENCE PUBLISHED. A missing pass row is an error, never a
default. Stdlib only. Nothing here says true or false.
"""
import argparse
import collections
import json
import os
import pathlib
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402

VERDICTS = ("EVIDENCED", "CONTRADICTED", "NO EVIDENCE PUBLISHED")
PRIVATE = "EVIDENCE PRIVATE"
WITHDRAWN = "WITHDRAWN"
PROVE_GRADES = ("artefact", "restated", "none")
DISPROVE_GRADES = ("yes", "no", "unverifiable")
LOW_RULES = ("confidence-field", "note-text")

PARTIAL_WORD = re.compile(r"\bPARTIAL\b")  # as pass_rows.PARTIAL_WORD: an older run said partly proven in the note
# The note-text rule of the imported runs, exactly as gen-evidence-page.py has it: the word "low" (word boundary, so
# not "below" or "allow") together with "confiden".
LOW_WORD = re.compile(r"\blow\b", re.I)
CONFIDENCE_WORD = re.compile(r"confiden", re.I)


class MissingPassRow(ValueError):
    """A claim has no row in a pass. Raised, never defaulted (R-05.4)."""


def verdict_row(cid, prove_row, disprove_row, ruling=None, low_rule="confidence-field", private=None):
    if low_rule not in LOW_RULES:
        raise ValueError(f"unknown low-confidence rule {low_rule!r}")
    evidence = prove_row.get("evidence")
    contradiction = disprove_row.get("contradiction")
    if evidence not in PROVE_GRADES:
        raise ValueError(f"{cid}: prove evidence {evidence!r} is not one of {PROVE_GRADES}")
    if contradiction not in DISPROVE_GRADES:
        raise ValueError(f"{cid}: disprove contradiction {contradiction!r} is not one of {DISPROVE_GRADES}")

    if contradiction == "yes":
        verdict = "CONTRADICTED"
    elif evidence == "artefact":
        verdict = "EVIDENCED"
    else:
        verdict = "NO EVIDENCE PUBLISHED" if private is None else PRIVATE

    ruled_verdict = (ruling or {}).get("verdict")
    ruled = ruled_verdict in VERDICTS
    if ruled:
        verdict = ruled_verdict
    withdrawn = ruled_verdict == WITHDRAWN

    if verdict != "CONTRADICTED":
        low = False
    elif low_rule == "confidence-field":
        low = disprove_row.get("confidence") == "low"
    else:
        note = str(disprove_row.get("note", ""))
        low = bool(LOW_WORD.search(note)) and bool(CONFIDENCE_WORD.search(note))

    # Partly proven: EVIDENCED with clauses the prove pass found no evidence for, and no ruling. The verdict word stays
    # EVIDENCED. A row from an older run, before the field existed, is partial only when its note says PARTIAL as a
    # whole capital word; an explicit [] never is.
    if "uncovered" in prove_row:
        uncovered = prove_row["uncovered"]
        some = isinstance(uncovered, list) and bool(uncovered)
    else:
        some = bool(PARTIAL_WORD.search(str(prove_row.get("note", ""))))
    partial = verdict == "EVIDENCED" and some and not ruled

    # Sent to the witness's judge: an EVIDENCED or CONTRADICTED row that isn't withdrawn, unless it is an unruled
    # low-confidence contradiction or partly proven. A ruling to EVIDENCED or CONTRADICTED sends it.
    # Verdict rows only; the register never carries it.
    to_judge = verdict in ("EVIDENCED", "CONTRADICTED") and not withdrawn and (ruled or not (low or partial))

    return {"id": cid, "verdict": verdict, "low_confidence": low, "withdrawn": withdrawn, "ruled": ruled,
            "rule": low_rule, "partial": partial, "to_judge": to_judge}


def verdicts(claim_ids, prove, disprove, judge=None, low_rule="confidence-field", private=None):
    """Rows in claim order. Raises MissingPassRow naming every id missing from either pass."""
    missing = [f"prove:{c}" for c in claim_ids if c not in prove] + [f"disprove:{c}" for c in claim_ids if c not in disprove]
    if missing:
        raise MissingPassRow("missing pass rows: " + ", ".join(missing))
    judge, private = judge or {}, private or {}
    return [verdict_row(c, prove[c], disprove[c], judge.get(c), low_rule, private.get(c)) for c in claim_ids]


def contradiction_refs(row):
    """A disprove row's two sides, then its remaining refs ."""
    sides = row.get("sides") or []
    return sides + [r for r in row.get("refs") or [] if r not in sides]


def counts(rows):
    """The register's counts: withdrawn rows are left out of every count and the total."""
    shown = [r for r in rows if not r["withdrawn"]]
    c = collections.Counter(r["verdict"] for r in shown)
    out = {v: c.get(v, 0) for v in VERDICTS}
    if c.get(PRIVATE):
        out[PRIVATE] = c[PRIVATE]
    out["low"] = sum(1 for r in shown if r["low_confidence"])
    out["partial"] = sum(1 for r in shown if r.get("partial"))
    out["total"] = len(shown)
    out["withdrawn"] = len(rows) - len(shown)
    return out


def load_jsonl(path):
    p, rows = pathlib.Path(path), {}
    for n, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
        if line.strip():
            row = JL.loads(line)
            if not isinstance(row, dict) or "id" not in row:
                raise ValueError(f"{p.name}:{n}: a row needs an id")
            rows[row["id"]] = row
    return rows


def is_parent(row):
    """A claims.jsonl row that was split into facts (one fact per claim): it has "children" and is never graded."""
    return isinstance(row, dict) and isinstance(row.get("children"), list) and bool(row["children"])


def load_claims(path):
    """claims.jsonl as the units that are checked and graded: a split claim's row is left out, its children stay."""
    return {cid: row for cid, row in load_jsonl(path).items() if not is_parent(row)}


def parent_row(parent, children, low_rule="confidence-field"):
    """The computed verdict row of a split claim (never graded): EVIDENCED only when every child is; CONTRADICTED when any
    child is; else NO EVIDENCE PUBLISHED, with "not_shown" naming the first child not shown. Withdrawn children are left
    out; when every child is withdrawn so is the parent."""
    shown = [r for r in children if not r["withdrawn"]]
    if any(r["verdict"] == "CONTRADICTED" for r in shown):
        verdict, not_shown = "CONTRADICTED", None
    elif shown and all(r["verdict"] == "EVIDENCED" for r in shown):
        verdict, not_shown = "EVIDENCED", None
    else:
        verdict = "NO EVIDENCE PUBLISHED"
        not_shown = next((r["id"] for r in shown if r["verdict"] != "EVIDENCED"), None)
    return {"id": parent, "verdict": verdict, "low_confidence": False, "withdrawn": not shown, "ruled": False,
            "rule": low_rule, "partial": False, "to_judge": False, "children": [r["id"] for r in children],
            "not_shown": not_shown}


def with_parents(rows, parents, low_rule="confidence-field"):
    """`rows` (the units' verdict rows, in claims.jsonl order) with each split claim's computed row before its first
    child. `parents` is {parent id: [child ids]}."""
    by_id = {r["id"]: r for r in rows}
    out, done = [], set()
    for r in rows:
        parent = next((p for p, kids in parents.items() if r["id"] in kids), None)
        if parent is not None and parent not in done:
            done.add(parent)
            out.append(parent_row(parent, [by_id[k] for k in parents[parent] if k in by_id], low_rule))
        out.append(r)
    return out


def parents_of(path):
    """{parent id: [child ids]} of claims.jsonl: the rows that were split."""
    if not pathlib.Path(path).is_file():
        return {}
    return {cid: list(row["children"]) for cid, row in load_jsonl(path).items() if is_parent(row)}


def load_json(path):
    """A run's optional JSON file (judge.json, private-evidence.json), {} when it isn't there."""
    p = pathlib.Path(path)
    return JL.loads(p.read_text(encoding="utf-8")) if p.exists() else {}


def load_run(run_dir, low_rule="confidence-field"):
    d = pathlib.Path(run_dir)
    claims = load_claims(d / "claims.jsonl")
    return verdicts(list(claims), load_jsonl(d / "prove.jsonl"), load_jsonl(d / "disprove.jsonl"), load_json(d / "judge.json"),
                    low_rule, load_json(d / "private-evidence.json"))


def load_run_all(run_dir, low_rule="confidence-field"):
    """load_run with each split claim's computed row before its first child: verdicts.jsonl's rows."""
    d = pathlib.Path(run_dir)
    return with_parents(load_run(d, low_rule), parents_of(d / "claims.jsonl"), low_rule)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("run_dir")
    ap.add_argument("--low-rule", default="confidence-field", choices=LOW_RULES)
    ap.add_argument("--out", help="write verdicts.jsonl here")
    a = ap.parse_args(argv)
    rows = load_run_all(a.run_dir, a.low_rule)
    if a.out:
        CT.write_text(a.out, "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows), "utf-8")
    print(json.dumps(counts(rows)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
