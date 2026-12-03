# SPDX-License-Identifier: Apache-2.0
"""The register a consumer reads: one JSONL row per claim, `argus-claims/register@1` (R-17).

    python3 -I register.py <run_dir> --run-id <id> --domain <domain> [--low-rule ...] [--out register.jsonl]

`source`/`locator`/`sha256` name the claim's first location (in source order); every other place it appears is in
`also_at`. `refs` are the pass behind the verdict: the disprove sides and refs for a contradiction, the prove refs
otherwise. `verdict` is evidenced, contradicted, no_evidence_published, evidence_private or unproven (an evidenced claim
the witness could not tell, that went back to its author and is still not shown after its round, with `missing`, the fact
named, and `why`: author, added-evidence, fact-not-shown or proposed-wording; askback/revised.jsonl, witness.jsonl and
askback/breaker.jsonl decide it, at merge, at `revise accept` and at `askback accept`); `confidence: low` appears
only on a low-confidence contradiction, `private` (holder, sha256, shown) only on evidence_private, and `uncovered`
(the clauses with no evidence) only on a partly proven evidenced row that no ruling set. Withdrawn claims
are left out. Within @1 fields may only be added, never renamed or removed. Stdlib only.
"""
import argparse
import hashlib
import json
import os
import pathlib

import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402
import verdict as V  # noqa: E402

SCHEMA = "argus-claims/register@1"
# id, text, source, sha256, verdict, refs, also_at and confidence are the fields frozen on 2026-10-30;
# schema, run_id, domain, locator and ruled are ours, added around them. evidence_private and private follow of
# 2026-11-01, after the freeze; both only add to @1, and the PR says so.
REQUIRED = ("schema", "run_id", "domain", "id", "text", "source", "locator", "sha256", "verdict", "ruled", "refs",
            "also_at")
OPTIONAL = ("confidence", "private", "uncovered", "missing", "why", "parent", "children", "not_shown")  # uncovered: only on a partly proven (unruled) evidenced row
VERDICT_WORDS = {"EVIDENCED": "evidenced", "CONTRADICTED": "contradicted",
                 "NO EVIDENCE PUBLISHED": "no_evidence_published", V.PRIVATE: "evidence_private"}
# D104 A, added within @1 on 2 Dec 2026 like evidence_private: an evidenced claim the witness could not tell, sent back
# to its author, who marked it unproven. It is the claim's state after the ask-back, never a grading verdict, so it is
# not in VERDICT_WORDS; `missing` is the fact the second agent named, when it named one.
UNPROVEN = "unproven"
VERDICT_ENUM = tuple(VERDICT_WORDS.values()) + (UNPROVEN,)  # schemas/register-1.schema.json lists these, in this order
VERDICTS = frozenset(VERDICT_ENUM)
# #40: why an unproven row is unproven (present exactly with verdict unproven): the author's answer, or the round ended
# with the claim not shown after evidence was added, a split (a fact not shown), or only other words proposed.
WHY_ENUM = ("author", "added-evidence", "fact-not-shown", "proposed-wording")
WHY_OF_ACTION = {"evidence": "added-evidence", "split": "fact-not-shown", "propose": "proposed-wording"}
REVISED = pathlib.PurePath("askback", "revised.jsonl")
PRIVATE_FIELDS = ("holder", "sha256", "shown")  # seen_by stays in the run record, as on the page
HEX64 = re.compile(r"^[0-9a-f]{64}$")
CLAIM_ID = re.compile(r"^C-[0-9]{3,}(?:\.[0-9]+)*$")  # <id>.N: a fact a claim was split into
DATE = re.compile(r"^[0-9]{4}-[0-9]{2}-[0-9]{2}$")


def source_table(run_dir):
    """The claims.md source table as [(url, local file, sha256)], read the way the page reads it: the first cell is the
    URL (or a row number, then the URL) and the fifth is a 64-character hash. One URL with two hashes is refused."""
    rows, seen = [], {}
    path = pathlib.Path(run_dir) / "claims.md"
    if not path.exists():
        return rows
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line.startswith("|"):
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if cells and cells[0].isdigit() and len(cells) >= 2 and cells[1].startswith(("http", "file://")):
            cells = cells[1:]
        if cells and cells[0].startswith(("http", "file://")) and len(cells) >= 5 and len(cells[4]) == 64:
            url, sha = cells[0], cells[4]
            if seen.setdefault(url, sha) != sha:
                raise ValueError(f"claims.md: {url} is listed with two hashes")
            rows.append((url, cells[1], sha))
    return rows


def snapshot_hashes(run_dir):
    """{local file name: sha256} from sources.sha256 (`sha256sum` lines); empty when the run has none (the 27 Oct
    third-party runs kept their hashes only in the claims.md source table)."""
    out = {}
    path = pathlib.Path(run_dir) / "sources.sha256"
    if not path.exists():
        return out
    for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if line.strip():
            parts = line.split(None, 1)
            if len(parts) != 2:
                raise ValueError(f"sources.sha256:{n}: not a hash and a path")
            name = parts[1].strip().lstrip("*")
            out[name.rsplit("/sources/", 1)[1] if "/sources/" in name else name.removeprefix("sources/")] = parts[0]
    return out


def _confirmed(run_dir, hashes, url, name, sha):
    """The claims.md table's hash for a URL, once the run's own record agrees: the saved bytes of the table's file when
    the run kept them, else its sources.sha256 line. Anything else raises."""
    path = pathlib.PurePosixPath(name)
    if path.parts[:1] == ("sources",) and ".." not in path.parts:
        saved = pathlib.Path(run_dir) / name
        seen = hashlib.sha256(saved.read_bytes()).hexdigest() if saved.is_file() else hashes.get(name.removeprefix("sources/"))
        if seen == sha:
            return sha
    raise ValueError(f"{url}: the claims.md hash for {name} is not confirmed by the saved bytes or sources.sha256")


def _file_of(locator):
    return locator.split(" ", 1)[0].removeprefix("sources/")


def _refs(pass_name, refs):
    out = []
    for r in refs:
        if isinstance(r, dict) and "ref" not in r:
            continue
        if isinstance(r, dict):
            item = {"pass": pass_name, "ref": r["ref"]}
            if r.get("quote") is not None:
                item["quote"] = r["quote"]
        else:
            item = {"pass": pass_name, "ref": r}
        out.append(item)
    return out


def build_register(run_dir, run_id, domain, low_rule="confidence-field"):
    d = pathlib.Path(run_dir)
    claims = V.load_jsonl(d / "claims.jsonl")  # a split claim's row too: its text and place
    prove, disprove = V.load_jsonl(d / "prove.jsonl"), V.load_jsonl(d / "disprove.jsonl")
    judge, private = V.load_json(d / "judge.json"), V.load_json(d / "private-evidence.json")
    hashes = snapshot_hashes(d)
    by_url = {url: (name, sha) for url, name, sha in source_table(d)}
    confirmed = {}

    def sha_of(s):  # a locator naming a saved file: sources.sha256 only; one naming a place: the table's hash, confirmed
        if s["locator"].startswith("sources/"):
            return hashes.get(_file_of(s["locator"]))
        if s["url"] not in by_url:
            return None
        if s["url"] not in confirmed:
            confirmed[s["url"]] = _confirmed(d, hashes, s["url"], *by_url[s["url"]])
        return confirmed[s["url"]]

    rows = []
    units = [cid for cid, c in claims.items() if not V.is_parent(c)]
    for v in V.with_parents(V.verdicts(units, prove, disprove, judge, low_rule, private), V.parents_of(d / "claims.jsonl"),
                            low_rule):
        if v["withdrawn"]:
            continue
        c = claims[v["id"]]
        first, rest = c["sources"][0], c["sources"][1:]
        if "children" in v:  # a split claim: computed from its children, never graded, no references of its own
            refs = []
        elif v["verdict"] == "CONTRADICTED":
            refs = _refs("disprove", V.contradiction_refs(disprove[v["id"]]))
        else:
            refs = _refs("prove", prove[v["id"]].get("refs") or [])
        row = {"schema": SCHEMA, "run_id": run_id, "domain": domain, "id": v["id"], "text": c["claim"],
               "source": public_source(first["url"]), "locator": first["locator"],
               "sha256": sha_of(first),
               "verdict": VERDICT_WORDS[v["verdict"]], "ruled": v["ruled"], "refs": refs,
               "also_at": [{"source": public_source(s["url"]), "locator": s["locator"], "sha256": sha_of(s)}
                           for s in rest]}
        if v["low_confidence"]:
            row["confidence"] = "low"
        if v["verdict"] == V.PRIVATE:
            row["private"] = {k: private[v["id"]][k] for k in PRIVATE_FIELDS}
        if "children" in v:
            row["children"] = list(v["children"])
            if v["not_shown"]:
                row["not_shown"] = v["not_shown"]
        elif c.get("parent"):
            row["parent"] = c["parent"]
        clauses = prove.get(v["id"], {}).get("uncovered") or []
        if v["partial"] and clauses:  # an older run's partial row names no clauses: it carries no uncovered
            row["uncovered"] = list(clauses)
        rows.append(row)
    return final_rows(rows, d)


def revisions(run_dir):
    """{claim id: its author's answer} from askback/revised.jsonl, the first row a claim (a claim goes back once); {}
    without the file."""
    p = pathlib.Path(run_dir) / REVISED
    out = {}
    if p.is_file():
        for line in p.read_text(encoding="utf-8").splitlines():
            if line.strip():
                row = JL.loads(line)
                out.setdefault(row.get("id"), row)
    return out


def _jsonl(path):
    out = []
    try:
        text = pathlib.Path(path).read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return out
    for line in text.splitlines():
        try:
            value = JL.loads(line)
        except (ValueError, RecursionError):
            continue
        if isinstance(value, dict):
            out.append(value)
    return out


def shown_ids(run_dir):
    """The ids (a claim's, or a split fact's `<id>.N`) whose current judgement is shown: the latest judge.supports line
    (answered, not superseded, with a record id: as askback.questions finds it) is SUPPORTED, the breaker has answered that
    record, and its answer is not red (question "yes" with a fact not shown)."""
    run = pathlib.Path(run_dir)
    latest = {}
    for line in _jsonl(run / "witness.jsonl"):
        cid = line.get("claim_id")
        if (line.get("method") == "judge.supports" and isinstance(cid, str) and line.get("outcome")
                and not line.get("superseded") and line.get("record_id")):
            latest[cid] = line
    answers = {}
    for row in _jsonl(run / "askback" / "breaker.jsonl"):
        answers[(row.get("id"), row.get("record_id"))] = row
    out = set()
    for cid, line in latest.items():
        answer = answers.get((cid, line["record_id"]))
        if line["outcome"] == "SUPPORTED" and answer is not None \
                and not (answer.get("question") == "yes" and answer.get("not_shown") is not None):
            out.add(cid)
    return out


def _stays_evidenced(rev, shown):
    """Whether a claim that went back for any answer but "unproven" is shown after its round: its own current judgement
    is (a split: every fact's, and there must be facts)."""
    if rev.get("action") == "split":
        facts = rev.get("facts") or []
        return bool(facts) and all(f"{rev['id']}.{n}" in shown for n in range(1, len(facts) + 1))
    return rev["id"] in shown


def uncovered_clauses(run_dir):
    """{claim id: its uncovered clauses} of each partly proven EVIDENCED claim, as build_register gives its row: the
    verdicts.jsonl row is partial and prove.jsonl names the clauses. A row made unproven and then shown gets them back."""
    run = pathlib.Path(run_dir)
    prove = {r.get("id"): r for r in _jsonl(run / "prove.jsonl")}
    out = {}
    for v in _jsonl(run / "verdicts.jsonl"):
        clauses = (prove.get(v.get("id")) or {}).get("uncovered") or []
        if v.get("partial") and v.get("verdict") == "EVIDENCED" and clauses:
            out[v["id"]] = list(clauses)
    return out


def apply_revisions(rows, revised, shown=frozenset(), uncovered=None):
    """The register rows with the ask-back's outcome (#40). A claim graded evidenced that went back to its author (it has a
    revision) is:
    - unproven, why "author", when the author's answer was unproven;
    - for any other answer (evidence, split, propose) evidenced only when `shown` holds its id (a split: every fact's id),
      else unproven, why "added-evidence", "fact-not-shown" or "proposed-wording".
    `missing` is the revision's, when it names one. `uncovered` goes from an unproven row: the claim as a whole is not shown.
    A row this function made unproven for a reason that no longer holds (the second judgement came) is evidenced again; an
    author's unproven never is. Every other row is returned as it is. Idempotent: the same rows and run give the same."""
    out = []
    for row in rows:
        rev = revised.get(row["id"])
        if not rev or row["verdict"] not in ("evidenced", UNPROVEN):
            out.append(row)
            continue
        rev = dict(rev, id=row["id"])
        action = rev.get("action")
        base = row
        if row["verdict"] == UNPROVEN:  # back to the graded state: what the rule decides next is decided afresh
            base = {k: v for k, v in row.items() if k not in ("why", "missing")}
            base["verdict"] = "evidenced"
            if uncovered and row["id"] in uncovered and not base["ruled"]:  # a partly proven claim's clauses, as graded
                base["uncovered"] = list(uncovered[row["id"]])
        if action == "unproven":
            why = "author"
        elif action in WHY_OF_ACTION and not _stays_evidenced(rev, shown):
            why = WHY_OF_ACTION[action]
        elif row["verdict"] == UNPROVEN and row.get("why", "author") == "author":
            out.append(row)  # an author's unproven stays, whatever a later judgement says
            continue
        else:
            out.append(base)
            continue
        new = {k: v for k, v in base.items() if k != "uncovered"}
        new["verdict"], new["why"] = UNPROVEN, why
        missing = rev.get("missing")
        if isinstance(missing, str) and missing.strip():
            new["missing"] = missing
        out.append(new)
    return out


def parent_states(rows):
    """The rows with each split claim's state computed from its children's (their states after the ask-back): evidenced
    only when every child is, contradicted when any is, else no_evidence_published with `not_shown` the first child
    that is not evidenced. A parent is never graded, so nothing else sets it."""
    by_id = {r["id"]: r for r in rows}
    out = []
    for row in rows:
        kids = [by_id[k] for k in row.get("children") or [] if k in by_id]
        if not kids:
            out.append(row)
            continue
        new = {k: v for k, v in row.items() if k not in ("not_shown", "confidence", "uncovered", "missing", "why", "private")}
        if any(k["verdict"] == "contradicted" for k in kids):
            new["verdict"] = "contradicted"
        elif all(k["verdict"] == "evidenced" for k in kids):
            new["verdict"] = "evidenced"
        else:
            new["verdict"] = "no_evidence_published"
            new["not_shown"] = next(k["id"] for k in kids if k["verdict"] != "evidenced")
        out.append(new)
    return out


def final_rows(rows, run_dir):
    """`rows` with every claim's state after its ask-back round, from the run folder alone (witness.jsonl,
    askback/breaker.jsonl, askback/revised.jsonl): merge, `revise accept` and `askback accept` all use this one function."""
    return parent_states(apply_revisions(rows, revisions(run_dir), shown_ids(run_dir), uncovered_clauses(run_dir)))


def public_source(url):
    """A row's source as a published report may show it: a URL as it is, a local file as file:// and its base name only,
    since the absolute path names the owner's home folder and user name."""
    if url.startswith("file://"):
        return "file://" + url.rstrip("/").rsplit("/", 1)[-1]
    return url


def _fail(row, msg):
    raise ValueError(f"{row.get('id', '?')}: {msg}")


def validate_row(row):
    """Raise ValueError unless `row` is a valid register@1 row (the same rules as schemas/register-1.schema.json)."""
    missing, extra = set(REQUIRED) - set(row), set(row) - set(REQUIRED) - set(OPTIONAL)
    if missing or extra:
        _fail(row, f"fields missing {sorted(missing)}, unexpected {sorted(extra)}")
    if row["schema"] != SCHEMA:
        _fail(row, "schema")
    if not isinstance(row["id"], str) or not CLAIM_ID.match(row["id"]):
        _fail(row, "id")
    for key in ("run_id", "domain", "text", "locator"):
        if not isinstance(row[key], str) or not row[key]:
            _fail(row, key)
    if not isinstance(row["source"], str) or not row["source"].startswith(("http", "file://")):  # file://: a local file
        _fail(row, "source")
    if not isinstance(row["sha256"], str) or not HEX64.match(row["sha256"]):
        _fail(row, "sha256")
    if row["verdict"] not in VERDICTS:
        _fail(row, "verdict")
    if "missing" in row and (row["verdict"] != UNPROVEN or not isinstance(row["missing"], str)
                             or not any(ch.isalnum() for ch in row["missing"])):
        _fail(row, "missing")
    if ("why" in row) != (row["verdict"] == UNPROVEN) or ("why" in row and row["why"] not in WHY_ENUM):
        _fail(row, "why")
    if "confidence" in row and row["confidence"] != "low":
        _fail(row, "confidence")
    if ("private" in row) != (row["verdict"] == "evidence_private"):
        _fail(row, "private")
    if "private" in row:
        record = row["private"]
        if not isinstance(record, dict) or set(record) != set(PRIVATE_FIELDS) or not HEX64.match(str(record["sha256"])) \
                or not isinstance(record["holder"], str) or not record["holder"] or not DATE.match(str(record["shown"])):
            _fail(row, "private")
    if not isinstance(row["ruled"], bool):
        _fail(row, "ruled")
    if "uncovered" in row:
        clauses = row["uncovered"]
        if row["verdict"] != "evidenced" or row["ruled"] or not isinstance(clauses, list) or not clauses \
                or not all(isinstance(c, str) and any(ch.isalnum() for ch in c) for c in clauses):
            _fail(row, "uncovered")
    if not isinstance(row["refs"], list):
        _fail(row, "refs")
    for ref in row["refs"]:
        if not isinstance(ref, dict) or ref.get("pass") not in ("prove", "disprove") or not isinstance(ref.get("ref"), str) \
                or set(ref) - {"pass", "ref", "quote"} or not isinstance(ref.get("quote", ""), str):
            _fail(row, "refs")
    if not isinstance(row["also_at"], list):
        _fail(row, "also_at")
    if "parent" in row and (not isinstance(row["parent"], str) or not CLAIM_ID.match(row["parent"]) or "children" in row):
        _fail(row, "parent")
    if "children" in row and (not isinstance(row["children"], list) or not row["children"]
                              or not all(isinstance(k, str) and CLAIM_ID.match(k) for k in row["children"])):
        _fail(row, "children")
    if "not_shown" in row and ("children" not in row or row["verdict"] != "no_evidence_published"
                               or row["not_shown"] not in row["children"]):
        _fail(row, "not_shown")
    for loc in row["also_at"]:
        if not isinstance(loc, dict) or set(loc) != {"source", "locator", "sha256"} or not HEX64.match(str(loc["sha256"])) \
                or not isinstance(loc["source"], str) or not isinstance(loc["locator"], str):
            _fail(row, "also_at")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("run_dir")
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--domain", required=True)
    ap.add_argument("--low-rule", default="confidence-field", choices=V.LOW_RULES)
    ap.add_argument("--out")
    a = ap.parse_args(argv)
    rows = build_register(a.run_dir, a.run_id, a.domain, a.low_rule)
    for r in rows:
        validate_row(r)
    text = "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows)
    if a.out:
        CT.write_text(a.out, text, "utf-8")
    else:
        sys.stdout.write(text)
    return 0


if __name__ == "__main__":
    sys.exit(main())
