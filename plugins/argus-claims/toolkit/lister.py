# SPDX-License-Identifier: Apache-2.0
"""Turn the lister model's proposals into claims.jsonl (steps 5-8). The model proposes; this decides.

    assemble(previous_claims, sources, proposals, id_high_water) -> {claims, rejects, absent, id_high_water}

proposals = {"new": [{text, kind, checkability}], "reworded": [{prev_id, text}]}.
- Previous claims still published word for word are kept (locate.carry), whatever the model said.
- A rewording must name a previous claim that is no longer published word for word, and must itself be word for word;
  two rewordings of one id keep the one closer to the old text, the other is treated as a new proposal.
- A new claim must be word for word, must not repeat a carried claim, and gets the next id above `id_high_water` (the
  highest id ever issued for the domain, so an absent id is never reused), in source order, then line.
- Anything else is rejected with a reason, never silently listed.
Stdlib only.
"""
import difflib
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import locate  # noqa: E402

FACT_KINDS = ("capability", "status", "number", "licence", "process", "conduct", "comparison")
# Not a fact: an opinion, a goal or a forecast says nothing the publisher's pages can show or contradict. They are listed
# (checkability N, never A, B or C) so a report can say so, and never ranked, graded or sent to the witness (rank.listed).
# A commitment of conduct ("we never sell your data") is NOT one of them: it stays a checkable claim, kind conduct.
NOT_A_FACT_KINDS = ("opinion", "goal", "forecast")
# Who the product is not for, as the publisher states it: a checkable statement (class A), shown in its own report section.
NOT_FOR = "not-for"
KINDS = FACT_KINDS + NOT_A_FACT_KINDS + (NOT_FOR,)
CHECKABILITY = ("A", "B", "C", "N")


# A pinned span: a question that ends with the exact words it asks about, in brackets and double quotes:
#   What does the README say you see for each claim ("You see one line per claim at the end of the turn")?
# list next refuses the run (PIN_NOT_ON_PAGE) when a pinned span is not word for word on a saved page; the quoted words
# are listed as a claim of their own whatever the lister proposes (assemble), and `select` keeps every listed pinned
# claim, first, whatever --max says (rank.select), so a run with --max set to the number of pins checks exactly them.
# Kind and checkability of a span this code adds: "process" and "A". A because the asker points at words on the
# publisher's own saved pages, so they are checked against those same sources, like any class-A claim; a fact kind,
# because only fact kinds are ranked, graded and sent to the witness (N and not-for never are, and the asker asked for
# a check). "process" is the most neutral fact kind: the graders read the claim's words, not its kind.
PIN_KIND, PIN_CHECKABILITY = "process", "A"
# straight double quotes or typographic ones (“…”, as an editor or a doc types them): either pins; the Go side
# (internal/cli/auditquestions.go, auditPinnedSpans) counts pins with the same pattern for the cost shown before a run.
# re.ASCII: \s is ASCII whitespace only, as Go RE2's \s is, so both sides count the same pins (a no-break space before
# the "?" is not a pin end on either side); [^"] and [^”] still take any character. Only the LAST bracketed quote of a
# question is its pin: in 'Q ("A") and ("B")?' only "B" is pinned (the question must END with the pin).
_PIN = re.compile(r'\((?:"(?P<straight>[^"]+)"|“(?P<curly>[^”]+)”)\)\s*\??\s*$', re.ASCII)


def pinned_questions(questions):
    """[(question number from 1, span)] for the questions that end with a quoted span, in the asker's order, each span
    once (the first question that pins it; two spans that differ only in whitespace are one)."""
    out, seen = [], set()
    for n, q in enumerate(questions or [], 1):
        m = _PIN.search(q) if isinstance(q, str) else None
        span = (m["straight"] or m["curly"]).strip() if m else ""
        key = locate.norm_claim(span)
        if key and key not in seen:
            seen.add(key)
            out.append((n, span))
    return out


def pinned_spans(questions):
    """The quoted spans of the questions that end with one, in the asker's order, each once."""
    return [span for _n, span in pinned_questions(questions)]


def pins_not_on_a_page(questions, sources):
    """[(question number, span)] of the pinned spans that are not word for word on any of the sources."""
    return [(n, s) for n, s in pinned_questions(questions) if not locate.locate_claim(s, sources)]


def _num(cid):
    return int(cid[2:])


def _first_position(text, sources):
    frags = locate.split_fragments(text)
    for i, (_url, s) in enumerate(sources):
        occ = s.locate(frags)
        if occ:
            return (i, occ[0][0])
    for i, (_url, s) in enumerate(sources):
        lines = [s.locate([f]) for f in frags]
        if all(lines):
            return (i, min(found[0][0] for found in lines))
    return (len(sources), 0)


def _text(proposal):
    value = proposal.get("text")
    return value if isinstance(value, str) else ""


def _rows(proposals, key):
    rows = proposals.get(key) if isinstance(proposals, dict) else None
    return rows if isinstance(rows, list) else []


def not_a_fact(row):
    """A claims.jsonl row that is an opinion, a goal or a forecast (checkability N)."""
    return isinstance(row, dict) and row.get("checkability") == "N"


def _kind_fits(kind, checkability):
    """Class N belongs to the not-a-fact kinds and to nothing else; not-for is class A; the rest are A, B or C."""
    if kind in NOT_A_FACT_KINDS:
        return checkability == "N"
    if kind == NOT_FOR:
        return checkability == "A"
    return checkability in ("A", "B", "C")


def _is_empty(text):
    return not all(locate.split_fragments(text))


def _not_found_reason(text, sources):
    return "in-excluded-block" if locate.in_excluded_block(text, sources) else "not-verbatim"


def assemble(previous_claims, sources, proposals, id_high_water, pinned=()):
    """`pinned`: the asker's pinned spans (pinned_spans). Each one that is not already a kept or reworded claim is proposed
    as a new claim of its own (kind PIN_KIND, checkability PIN_CHECKABILITY), after the lister's proposals, through the
    same checks: a span that is not word for word on a page is rejected (not-verbatim), never listed (list next refuses
    such a run before this, PIN_NOT_ON_PAGE)."""
    pinned = list(pinned)
    prev_max = max((_num(c["id"]) for c in previous_claims), default=0)
    if id_high_water < prev_max:
        raise ValueError(f"id_high_water {id_high_water} is below C-{prev_max:03d}, an id already issued")

    carried = locate.carry(previous_claims, sources)
    kept = carried["kept"]
    missing = {c["id"]: c for c in carried["missing"]}
    rejects = []
    listed = {locate.norm_claim(c["claim"]) for c in kept}

    def reject(text, reason):
        rejects.append({"proposed_text": text, "reason": reason})

    candidates = {}
    for r in _rows(proposals, "reworded"):
        if not isinstance(r, dict):
            reject(str(r), "empty")
            continue
        pid, text = r.get("prev_id"), _text(r)
        if not isinstance(pid, str) or pid not in missing:
            reject(text, "not-a-candidate")
            continue
        if _is_empty(text):
            reject(text, "empty")
            continue
        locs = locate.locate_claim(text, sources)
        if not locs:
            reject(text, _not_found_reason(text, sources))
            continue
        ratio = difflib.SequenceMatcher(None, locate.norm_claim(missing[pid]["claim"]), locate.norm_claim(text)).ratio()
        candidates.setdefault(pid, []).append((ratio, text, locs))

    reworded, leftover = [], []
    for pid, cands in candidates.items():
        cands.sort(key=lambda c: -c[0])
        prev = missing[pid]
        for _r, t, _l in cands:
            if locate.norm_claim(t) in listed:
                reject(t, "duplicate")
        free = [c for c in cands if locate.norm_claim(c[1]) not in listed]
        if not free:
            continue
        _ratio, text, locs = free[0]
        leftover += [{"text": t, "kind": prev["kind"], "checkability": prev["checkability"]} for _r, t, _l in free[1:]]
        reworded.append({"id": pid, "claim": text, "sources": locs, "kind": prev["kind"],
                         "checkability": prev["checkability"], "status": "reworded"})
        listed.add(locate.norm_claim(text))

    # the asker's pins, after the lister's proposals; a pin already listed (kept or reworded) is not proposed again, so the
    # asker's words never show as a "duplicate" reject
    pin_rows = [{"text": s, "kind": PIN_KIND, "checkability": PIN_CHECKABILITY} for s in pinned
                if locate.norm_claim(s) not in listed]
    fresh, seen = [], set()
    for p in _rows(proposals, "new") + leftover + pin_rows:
        if not isinstance(p, dict):
            reject(str(p), "empty")
            continue
        text = _text(p)
        if p.get("kind") not in KINDS:
            reject(text, "bad-kind")
            continue
        if p.get("checkability") not in CHECKABILITY or not _kind_fits(p["kind"], p["checkability"]):
            reject(text, "bad-checkability")
            continue
        norm = locate.norm_claim(text)
        if _is_empty(text):
            reject(text, "empty")
            continue
        locs = locate.locate_claim(text, sources)
        if not locs:
            reject(text, _not_found_reason(text, sources))
            continue
        if norm in listed:
            reject(text, "duplicate")
            continue
        if norm in seen:
            continue
        seen.add(norm)
        fresh.append((_first_position(text, sources), text, locs, p["kind"], p["checkability"]))

    fresh.sort(key=lambda f: f[0])
    high = id_high_water
    new_rows = []
    for _pos, text, locs, kind, chk in fresh:
        high += 1
        new_rows.append({"id": "C-%03d" % high, "claim": text, "sources": locs, "kind": kind, "checkability": chk,
                         "status": "new"})

    rewritten = {c["id"] for c in reworded}
    absent = sorted((pid for pid in missing if pid not in rewritten), key=_num)
    claims = sorted(kept + reworded + new_rows, key=lambda c: _num(c["id"]))
    # a pinned span is always a checked fact: whatever row holds a pin's words (new, kept or reworded), a kind that is not
    # a fact kind, or checkability N, becomes PIN_KIND / PIN_CHECKABILITY, so rank never drops the asker's words as
    # not-a-fact. Only a fact kind proposed by the lister (or carried from the last run) is kept as it is.
    pin_norms = {locate.norm_claim(s) for s in pinned}
    if pin_norms:
        fixed = []
        for c in claims:
            if (locate.norm_claim(c["claim"]) in pin_norms
                    and (c.get("kind") not in FACT_KINDS or c.get("checkability") == "N")):
                c = dict(c, kind=PIN_KIND, checkability=PIN_CHECKABILITY)
            fixed.append(c)
        claims = fixed
    return {"claims": claims, "rejects": rejects, "absent": absent, "id_high_water": high}
