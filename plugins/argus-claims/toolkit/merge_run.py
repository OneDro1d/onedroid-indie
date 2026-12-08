# SPDX-License-Identifier: Apache-2.0
"""Write a run's merged files : verdicts.jsonl, report.md, register.jsonl, todo.json.

    python3 -I merge_run.py <run_dir> --run-id <id> --domain <domain> [--low-rule ...] [--out <dir, default run_dir>]

Replaces merge.py. The verdicts come from verdict.py, so rulings and private evidence count, and a missing pass row is
an error, never a default. Deterministic. Stdlib only. Nothing here says true or false.

The report ends with "Not a fact (opinion, goal, forecast)" (from claims-all.jsonl, never graded), "Who this is not for"
and "Limits"; its NO EVIDENCE PUBLISHED table has an owner column (the prove row's "owner", else "the publisher"). A gate
checks REQUIRED_HEADINGS on the rendered text before anything is written: one missing and the run exits non-zero naming it.
"""
import argparse
import collections
import json
import os
import pathlib
import urllib.parse

import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import containment as CT  # noqa: E402
import fetch as F  # noqa: E402
import grade_request as GR  # noqa: E402
import lister as LI  # noqa: E402
import register as R  # noqa: E402
import todo as T  # noqa: E402
import verdict as V  # noqa: E402

WORDS = ("EVIDENCED", "CONTRADICTED", "NO EVIDENCE PUBLISHED")
IN_FULL, IN_PART = "EVIDENCED in full", "EVIDENCED in part"
DEFAULT_OWNER = "the publisher"  # who could publish the evidence of a not-shown claim, unless the prove row names a third party
NOT_A_FACT = "Not a fact (opinion, goal, forecast)"
NOT_FOR = "Who this is not for"
LIMITS = "Limits"
NOT_STATED = "not stated by the publisher"
# The gate: every report has these sections. Checked on the rendered text before anything is written. A heading is a
# "## " line that is exactly the name, or the name and a parenthesis (the verdict sections explain themselves in one).
REQUIRED_HEADINGS = ("CONTRADICTED", "NO EVIDENCE PUBLISHED", "EVIDENCED", NOT_A_FACT, NOT_FOR, LIMITS)
SPLIT_HEADING = "Split claims (into parts, one checkable statement each)"
RANKING_SAW_PARENT = "Ranking saw the parent claim, not its children."  # internal/cli/auditreport.go says the same (a test keeps them equal)
RENDER_HOOK = None  # test seam: a function of the report's lines, applied before the gate; None in use


class _Rows(dict):
    """A pass's rows by claim id; a split claim has none (it is never graded), so a missing id is an empty row."""

    def __missing__(self, key):
        return {}


class ReportGateError(ValueError):
    """The rendered report lacks a required heading. Nothing is written."""


def _is_heading(line, name):
    return line == f"## {name}" or line.startswith(f"## {name} (")


def missing_headings(text):
    lines = text.splitlines()
    return [h for h in REQUIRED_HEADINGS if not any(_is_heading(l, h) for l in lines)]


def _all_claims(d):
    """Every claim the lister listed, kept or not: claims-all.jsonl once the run is selected, claims.jsonl before."""
    whole = d / "claims-all.jsonl"
    return V.load_jsonl(whole if whole.is_file() else d / "claims.jsonl")


def _models(run):
    """The graders' models as run.json pins them, else the plugin's own."""
    given = run.get("models") if isinstance(run.get("models"), dict) else {}
    parts = []
    for kind in ("prove", "disprove"):
        m = given.get(kind) if isinstance(given.get(kind), dict) else {}
        parts.append(f"{kind} {m.get('model', GR.MODEL)} (effort {m.get('effort', GR.EFFORT)})")
    return ", ".join(parts)


def _esc(text):
    return text.replace("|", "\\|").replace("\n", " ")


def _ref_text(item):
    quote = item.get("quote") if isinstance(item, dict) else None
    return f'{T._ref(item)} "{quote}"' if quote else str(T._ref(item))


def _refs(items, n=3):
    """Structured references in full. String ones are cut as merge.py cuts them, to keep its report byte for byte."""
    items = items or []
    return "<br>".join(_esc(_ref_text(r)) for r in (items if any(isinstance(r, dict) for r in items) else items[:n]))


def _why(prove_row, disprove_row):
    sub = ["restated only" if prove_row.get("evidence") == "restated" else "nothing beyond the claim"]
    if disprove_row.get("contradiction") == "unverifiable":
        sub.append("not checkable from the publisher's surfaces")
    return ", ".join(sub)


def is_source_row(line):
    """A row of claims.md's sources table: its first cell is an https URL, or a file:// one (a local file source)."""
    return line.startswith(("| https://", "| file://"))


def public_source_row(line):
    """A sources-table row as report.md shows it: its first cell through register.public_source, so a local file is named
    by its base name and not by the absolute path (the owner's home folder and user name)."""
    cells = line.split("|")
    if len(cells) > 2:
        cells[1] = " " + R.public_source(cells[1].strip()) + " "
    return "|".join(cells)


def report(run_dir, low_rule="confidence-field"):
    d = pathlib.Path(run_dir)
    run = V.load_json(d / "run.json")
    disputed = V.load_json(d / "disputed.json")
    private = V.load_json(d / "private-evidence.json")
    judge = V.load_json(d / "judge.json")
    claims, prove, disprove = (V.load_jsonl(d / f) for f in ("claims.jsonl", "prove.jsonl", "disprove.jsonl"))
    prove, disprove = _Rows(prove), _Rows(disprove)
    every = [r for r in V.load_run_all(d, low_rule) if not r["withdrawn"]]
    by_id = {r["id"]: r for r in every}
    kids = {k for r in every for k in r.get("children", [])}
    facts = [r for r in every if "children" not in r]  # what was graded
    rows = [r for r in every if r["id"] not in kids]  # the claims: a split claim counts once, its facts are under it
    pub, date = run["publisher"], str(run["fetched_at"])[:10]
    partial = {r["id"] for r in rows if r["partial"]}

    def column(r):  # with any partial row, EVIDENCED is shown in full and in part; otherwise the report is unchanged
        if partial and r["verdict"] == "EVIDENCED":
            return IN_PART if r["id"] in partial else IN_FULL
        return r["verdict"]

    counts = collections.Counter(r["verdict"] for r in rows)
    shown = collections.Counter(column(r) for r in rows)
    words = WORDS + ((V.PRIVATE,) if counts[V.PRIVATE] else ())
    columns = tuple(x for w in words for x in ((IN_FULL, IN_PART) if partial and w == "EVIDENCED" else (w,)))
    by_class = collections.defaultdict(collections.Counter)
    for r in rows:
        by_class[claims[r["id"]]["checkability"]][column(r)] += 1
    src_rows = [public_source_row(l) for l in (d / "claims.md").read_text(encoding="utf-8").splitlines()
                if is_source_row(l)]

    def of(verdict):
        return [r["id"] for r in rows if r["verdict"] == verdict]

    ruled = {r["id"] for r in rows if r["ruled"]}

    def ruling(cid):
        return f"Ruled: {judge[cid].get('note', '')}"

    out = [f"# Claims check: {pub}'s own public claims against {pub}'s own public evidence ({date})", "",
           f"**What this is.** A claims register for {pub} ({run['domain']}). A lister agent extracted every checkable claim from the sources below; a prove-it agent",
           "looked for the strongest evidence for each on the publisher's own public surfaces (the saved pages, the public repo when there is one, unauthenticated GETs); a",
           "disprove-it agent looked for contradictions on the same surfaces. Three verdicts only: **EVIDENCED** (an independent artefact on the publisher's own surfaces would be",
           "false if the claim were), **CONTRADICTED** (the publisher's own surfaces disagree with the claim), **NO EVIDENCE PUBLISHED** (the claim is stated, nothing beyond the",
           "statement backs it). No verdict says a claim is true or false: outside evidence was not used. Re-run: fetch each source, compare the sha256, re-read the references.",
           "", f"## Sources (fetched {date})", "", "| Source URL | Local file | HTTP | Bytes | sha256 |", "|---|---|---|---|---|", *src_rows, "",
           f"Also read: public repo at `{run.get('repo_commit') or 'none'}`; unauthenticated GETs to the hosts named in run.json: {', '.join(run.get('hosts', []))}.",
           "", "## Result", "",
           "The verdicts here are the grading verdicts, written at merge, before the witness was asked. A claim's final state after the witness and the ask-back is in `audit-report.md` and `register.jsonl`.",
           "", "| Grading verdict | Claims |", "|---|---|"]
    out += [f"| {w} | {shown.get(w, 0)} |" for w in columns]
    out += [f"| total | {len(rows)} |", ""]
    if kids:
        out += [f"{len(rows)} claims checked ({len(facts)} parts and claims checked: a split claim counts as its parts, which are listed under it below).",
                RANKING_SAW_PARENT, ""]
    out += [
            "By the lister's checkability class (A = checkable from the pages, B = needs outside evidence or live product access, C = value statement embedding a checkable statement):",
            "", "| Class | " + " | ".join(columns) + " |", "|---" * (len(columns) + 1) + "|"]
    out += [f"| {cls} | " + " | ".join(str(by_class[cls].get(w, 0)) for w in columns) + " |" for cls in sorted(by_class)]
    out += ["", "## CONTRADICTED (fix these; each quotes both sides)", "", "| id | claim | contradiction (disprove pass) | refs |", "|---|---|---|---|"]
    low = {r["id"] for r in rows if r["low_confidence"]}
    for cid in of("CONTRADICTED"):
        row = disprove[cid]
        if "children" in by_id[cid]:
            bad = [k for k in by_id[cid]["children"] if by_id.get(k, {}).get("verdict") == "CONTRADICTED"]
            row = {"note": "a part of it is contradicted: " + ", ".join(bad)}
        note = (f"⚠️ {disputed[cid]} " if cid in disputed else "") + row.get("note", "")
        if cid in low and cid not in ruled:
            note += " (low-confidence contradiction, not for the witness's judge)"
        out.append(f"| {cid} | {_esc(claims[cid]['claim'])} | {_esc(ruling(cid) if cid in ruled else note)} | {_refs(V.contradiction_refs(row), 4)} |")
    out += ["", "## NO EVIDENCE PUBLISHED (publish the artefact, reword, or drop)", "", "| id | class | claim | owner (who could publish the evidence) | why (prove / disprove notes) |", "|---|---|---|---|---|"]
    for cid in of("NO EVIDENCE PUBLISHED"):
        why = ruling(cid) if cid in ruled else f"{_why(prove[cid], disprove[cid])}. P: {prove[cid].get('note', '')} D: {disprove[cid].get('note', '')}"
        if "children" in by_id[cid]:
            why = f"not every part is shown; the first not shown: {by_id[cid]['not_shown']}"
        owner = prove[cid].get("owner") or DEFAULT_OWNER
        out.append(f"| {cid} | {claims[cid]['checkability']} | {_esc(claims[cid]['claim'])} | {_esc(owner)} | {_esc(why)} |")
    if counts[V.PRIVATE]:
        out += ["", "## EVIDENCE PRIVATE (shown to us, not published; a reader can't check it from here)", "", "| id | claim | holder | shown | sha256 |", "|---|---|---|---|---|"]
        out += [f"| {cid} | {_esc(claims[cid]['claim'])} | {_esc(private[cid]['holder'])} | {private[cid]['shown']} | {private[cid]['sha256']} |" for cid in of(V.PRIVATE)]
    out += ["", "## EVIDENCED (the artefact that backs each)", "", "| id | claim | artefact | refs |", "|---|---|---|---|"]
    for cid in of("EVIDENCED"):
        note = ruling(cid) if cid in ruled else prove[cid].get("note", "")
        if "children" in by_id[cid]:
            note = "every part is evidenced: " + ", ".join(by_id[cid]["children"])
        if cid in partial:
            clauses = prove[cid].get("uncovered") or []
            note += (f" (evidenced in part, not for the witness's judge; no evidence for: {'; '.join(clauses)})"
                     if clauses else " (evidenced in part, not for the witness's judge; see the note)")
        out.append(f"| {cid} | {_esc(claims[cid]['claim'])} | {_esc(note)} | {_refs(prove[cid].get('refs') or [], 3)} |")
    if kids or any(c.get("split") for c in claims.values()):
        out += ["", f"## {SPLIT_HEADING}", "", RANKING_SAW_PARENT + " A claim is split into parts after ranking and selection, before any check; a part is a span of the claim's own words.", ""]
        if kids:
            out += ["| id | claim or part | verdict |", "|---|---|---|"]
            for r in rows:
                if "children" in r:
                    out.append(f"| {r['id']} | {_esc(claims[r['id']]['claim'])} | {r['verdict']} |")
                    out += [f"| ↳ {k} | {_esc(claims[k]['claim'])} | {by_id[k]['verdict'] if k in by_id else 'withdrawn'} |" for k in r["children"]]
            out.append("")
        out += [f"- {cid}: {c['split']}" for cid, c in claims.items() if c.get("split")]
    everything = _all_claims(d)
    names = _source_names(d)
    verdict_of = {r["id"]: r["verdict"] for r in rows}
    facts_not = [c for c in everything.values() if LI.not_a_fact(c)]
    out += ["", f"## {NOT_A_FACT}", "",
            "Listed, never ranked, graded or sent to the witness: an opinion, a goal or a forecast says nothing these pages can show or contradict. "
            "A commitment of conduct (\"we never sell your data\") is not here: it is a claim above and can be contradicted.", ""]
    if facts_not:
        out += ["| id | claim | reason | where |", "|---|---|---|---|"]
        out += [f"| {c['id']} | {_esc(c['claim'])} | {c.get('kind')} | {_esc(_where(c, names))} |" for c in facts_not]
    else:
        out.append("none: the lister found no opinion, goal or forecast on these pages.")
    not_for = [c for c in everything.values() if c.get("kind") == LI.NOT_FOR]
    out += ["", f"## {NOT_FOR}", ""]
    if not_for:
        out += ["The publisher states who the product is not for (each is also a claim, with its verdict where it was checked):", "",
                "| id | statement | verdict | where |", "|---|---|---|---|"]
        out += [f"| {c['id']} | {_esc(c['claim'])} | {verdict_of.get(c['id'], 'not checked')} | {_esc(_where(c, names))} |" for c in not_for]
    else:
        out.append(f"- {NOT_STATED} (not shown: no statement of who this is not for was found on these pages)")
    out += ["", "## Method notes and limits", "",
            "- Three agents (lister, prove, disprove) of one owner. Raw passes: `claims.jsonl`, `prove.jsonl`, `disprove.jsonl` (hashes in the journal).",
            "- A claim repeated on several pages is one claim and counts as restated, never as evidence.",
            "- The prove pass may grade an artefact that lives outside the pages (a repo path, a live endpoint); those are listed in the EVIDENCED refs so a reader can check without the pages.",
            "- Not covered: anything outside the sources above, anything behind a sign-in.",
            "- The verdict words are deliberate: nothing here says true or false. Outside evidence would be a second check.",
            "", f"## {LIMITS}", "",
            f"- Read: the {len(src_rows)} page(s) listed under Sources, as fetched on {date}, and the public repo when there is one. "
            "Not read: pages behind a sign-in, pages in other languages than the ones fetched, and pages outside the source list. "
            "A claim made only there is not in this report, and its absence is not a finding.",
            "- A witness yes means the evidence shows the claim, not that the evidence is true. No verdict here says a claim is true or false.",
            f"- Models: {_models(run)} graded the claims. The witness's judge models are chosen by the witness service and are not recorded in this run.",
            ""]
    if RENDER_HOOK is not None:
        out = RENDER_HOOK(out)
    text = "\n".join(out) + "\n"
    absent = missing_headings(text)
    if absent:
        raise ReportGateError(f"the report lacks the required heading '## {absent[0]}'; nothing is written")
    return text


def _source_names(run_dir):
    """{a local file's file:// key: the name the report shows}: its base name, never its folder, and a repeated name
    numbered ("notes.md #2") in request-sources.json's order, as the Go report names it (loadReportSources,
    internal/cli/auditreport.go). {} when the run has no readable sources file."""
    try:
        sources = json.loads((pathlib.Path(run_dir) / "request-sources.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    names, seen = {}, collections.Counter()
    for source in sources if isinstance(sources, list) else []:
        key = F.source_key(source)
        if not key or not key.startswith("file://"):
            continue
        base = os.path.basename(source["file"])
        seen[base] += 1
        names[key] = base if seen[base] == 1 else f"{base} #{seen[base]}"
    return names


def _file_name(url, names):
    """What the report shows for a source: an address as it is, a local file by its name (_source_names)."""
    if not url.startswith("file://"):
        return url
    return names.get(url) or urllib.parse.unquote(url.rstrip("/").rsplit("/", 1)[-1])


def _where(claim, names=None):
    """Where a claim was found: every source it names, once each, in order (a run can take several sources). A local
    file is named, never its folder: names is _source_names of the run."""
    sources = claim.get("sources")
    places = []
    for source in sources if isinstance(sources, list) else []:
        if isinstance(source, dict):
            url = _file_name(str(source.get("url", "")), names or {})
            place = " ".join((url, str(source.get("locator", "")))).strip()
            if place and place not in places:
                places.append(place)
    return "; ".join(places)


def _jsonl(rows):
    return "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows)


def build_files(run_dir, run_id, domain, low_rule="confidence-field"):
    """({file name: bytes}, verdict rows). Nothing is written, so a failure leaves nothing behind."""
    rows = V.load_run_all(run_dir, low_rule)
    register = R.build_register(run_dir, run_id, domain, low_rule)
    for r in register:
        R.validate_row(r)
    texts = {"verdicts.jsonl": _jsonl(rows), "register.jsonl": _jsonl(register),
             "todo.json": json.dumps(T.todo(run_dir, low_rule), indent=1, ensure_ascii=False) + "\n",
             "report.md": report(run_dir, low_rule)}
    return {name: text.encode("utf-8") for name, text in texts.items()}, rows


def merge_run(run_dir, out_dir, run_id, domain, low_rule="confidence-field"):
    files, rows = build_files(run_dir, run_id, domain, low_rule)
    for name, data in files.items():
        CT.write_bytes(pathlib.Path(out_dir) / name, data)
    kids = {k for r in rows for k in r.get("children", [])}
    return V.counts([r for r in rows if r["id"] not in kids])


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("run_dir")
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--domain", required=True)
    ap.add_argument("--low-rule", default="confidence-field", choices=V.LOW_RULES)
    ap.add_argument("--out")
    a = ap.parse_args(argv)
    try:
        print(json.dumps(merge_run(a.run_dir, a.out or a.run_dir, a.run_id, a.domain, a.low_rule)))
    except ReportGateError as e:
        print(f"merge_run: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
