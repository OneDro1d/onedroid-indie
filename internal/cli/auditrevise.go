// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// The loop (D104 A): a claim the witness can't tell goes back to its author with the fact that is missing (the toolkit's
// revise draw / accept, agents/reviser.md), once. RUN/askback/revised.jsonl holds what the author did, one row a claim:
//   - evidence: references added; the claim is judged again with them (its evidence changed, so it is asked again);
//   - split: the claim's facts, each its own claim <id>.1, <id>.2 ... with its own references, judged one by one. A fact is
//     not the page's words, so it gets no quote check; the claim as written stays, and counts as shown only when every
//     fact is;
//   - unproven, propose: the report says so; a proposed wording is never judged in place of the claim.

// revisedRow is one row of RUN/askback/revised.jsonl.
type revisedRow struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Facts  []struct {
		Fact string     `json:"fact"`
		Refs []auditRef `json:"refs"`
	} `json:"facts"`
	Refs    []auditRef `json:"refs"`
	Wording *string    `json:"wording"`
	Note    string     `json:"note"`
	Missing string     `json:"missing"`
	At      string     `json:"at"`
}

// loadRevisions is RUN/askback/revised.jsonl by claim: a claim's first row (it goes back once); none without the file.
func loadRevisions(runDir string) (map[string]revisedRow, error) {
	rows, err := readJSONL[revisedRow](filepath.Join(runDir, "askback", "revised.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]revisedRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]revisedRow{}
	for _, r := range rows {
		if _, seen := out[r.ID]; !seen {
			out[r.ID] = r
		}
	}
	return out, nil
}

// factID is the id of a claim's n-th fact, from 1.
func factID(parent string, n int) string { return fmt.Sprintf("%s.%d", parent, n) }

// applyRevisions adds what the claims' authors did to the run as the witness step reads it: the references an evidence row
// adds, and the facts of a split, as claims of their own with the claim's verdict and sources.
func (r *auditRunData) applyRevisions() error {
	revs, err := loadRevisions(r.dir)
	if err != nil {
		return fmt.Errorf("askback/revised.jsonl: %v", err)
	}
	for _, c := range append([]auditClaim(nil), r.claims...) {
		rev, ok := revs[c.ID]
		if !ok || r.verdicts[c.ID].Verdict != "EVIDENCED" {
			continue
		}
		switch rev.Action {
		case "evidence":
			// the added references go first: a judgement is sent with at most auditMaxItems items, in the order of the refs,
			// and added at the end they were the ones cut, so a claim whose refs already filled the items was never shown
			// what its author added (trilix, 10 Dec 2026)
			p := r.prove[c.ID]
			p.ID = c.ID
			var added []auditRef
			for _, ref := range rev.Refs {
				if !containsRef(added, ref) {
					added = append(added, ref)
				}
			}
			// and of them, those on a place the judge was not sent before come first, then those that cite one again: an author
			// who re-cites the pages already sent and adds a new one must not have the new one cut by the ones re-cited. The
			// places sent before are taken as the first auditMaxItems places the earlier refs cite. A ref the judge cannot be
			// sent takes no item but is counted here, so a place sent after it may be taken as new and put first, which costs
			// nothing; a place the limit cut is never taken as sent.
			earlier := map[string]bool{}
			for _, ref := range p.Refs {
				if len(earlier) == auditMaxItems {
					break
				}
				earlier[r.refPlace(c, ref)] = true
			}
			var refs, again []auditRef
			for _, ref := range added {
				if earlier[r.refPlace(c, ref)] {
					again = append(again, ref)
				} else {
					refs = append(refs, ref)
				}
			}
			refs = append(refs, again...)
			for _, ref := range p.Refs {
				if !containsRef(added, ref) {
					refs = append(refs, ref)
				}
			}
			if r.added == nil {
				r.added, r.unrevised = map[string][]auditRef{}, map[string][]auditRef{}
			}
			r.added[c.ID], r.unrevised[c.ID] = added, p.Refs
			p.Refs = refs
			r.prove[c.ID] = p
		case "split":
			for n, f := range rev.Facts {
				id := factID(c.ID, n+1)
				r.claims = append(r.claims, auditClaim{ID: id, Claim: f.Fact, Sources: c.Sources, Parent: c.ID})
				v := r.verdicts[c.ID]
				v.ID = id
				r.verdicts[id] = v
				r.prove[id] = auditPass{ID: id, Refs: f.Refs}
			}
		}
	}
	return nil
}

// refPlace is what a reference goes to the judge as: a web page (saved or not) by its address, since the judge gets it whole
// as one observation however many of its lines are cited; anything else (lines of the claim's own page, of a local file, of
// the repository) by the reference itself, since each goes as its own lines.
func (r *auditRunData) refPlace(c auditClaim, ref auditRef) string {
	if m := reAuditSrcRef.FindStringSubmatch(ref.Ref); m != nil && m[1] != claimFile(c) {
		if u := r.pageURL(m[1]); u != "" {
			return u
		}
	}
	if m := reAuditURLRef.FindStringSubmatch(ref.Ref); m != nil {
		return m[1]
	}
	return ref.Ref
}

func containsRef(refs []auditRef, x auditRef) bool {
	for _, r := range refs {
		if r == x {
			return true
		}
	}
	return false
}

// historyRow is one line of RUN/askback/history.jsonl, as the report shows it.
type historyRow struct {
	ClaimID  string   `json:"claim_id"`
	At       string   `json:"at"`
	Kind     string   `json:"kind"` // breaker | revision | proposal
	Question string   `json:"question"`
	NotShown *string  `json:"not_shown"`
	Action   string   `json:"action"`
	Missing  string   `json:"missing"`
	Facts    []string `json:"facts"`
	Wording  string   `json:"wording"`
	Note     string   `json:"note"`
}

func loadHistory(runDir string) (map[string][]historyRow, error) {
	rows, err := readJSONL[historyRow](filepath.Join(runDir, "askback", "history.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string][]historyRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]historyRow{}
	for _, h := range rows {
		parent := h.ClaimID
		if i := strings.Index(parent, "."); i > 0 {
			parent = parent[:i] // a fact's history is its claim's
		}
		out[parent] = append(out[parent], h)
	}
	return out, nil
}

// line is how the report shows one step of a claim's history.
func (h historyRow) line() string {
	who := ""
	if h.ClaimID != "" && strings.Contains(h.ClaimID, ".") {
		who = "part " + h.ClaimID + ": "
	}
	switch h.Kind {
	case "breaker":
		q := map[string]string{"yes": "after a yes", "missing": "after a can't-tell"}[h.Question]
		if h.NotShown != nil {
			return fmt.Sprintf("%s %s%s, the second agent named a part not shown: %q", h.At, who, q, *h.NotShown)
		}
		return fmt.Sprintf("%s %s%s, the second agent found every part shown", h.At, who, q)
	case "proposal":
		return fmt.Sprintf("%s the author proposed other words, NOT used in place of the claim: %q (%s)", h.At, h.Wording, h.Note)
	case "revision":
		sent := fmt.Sprintf("sent back with %q missing", h.Missing)
		if h.Missing == "" {
			sent = "sent back with no missing part named (the second agent found every part shown)"
		}
		switch h.Action {
		case "split":
			return fmt.Sprintf("%s %s; the author split it into %d parts: %s (%s)", h.At, sent, len(h.Facts), strings.Join(h.Facts, " | "), h.Note)
		case "evidence":
			return fmt.Sprintf("%s %s; the author added evidence (%s)", h.At, sent, h.Note)
		case "unproven":
			return fmt.Sprintf("%s %s; the author marked it unproven (%s)", h.At, sent, h.Note)
		}
	}
	return h.At + " " + h.Kind
}

// addFacts adds the facts of each split claim to the report's claims, after them, so that their witness lines are the
// report's (settleLines keeps only the lines of claims it holds). They are shown under their claim, never on their own.
func (d *reportData) addFacts() {
	for _, c := range append([]auditClaim(nil), d.claims...) {
		rev, ok := d.revised[c.ID]
		if !ok || rev.Action != "split" || d.verdicts[c.ID].Verdict != "EVIDENCED" {
			continue
		}
		for n, f := range rev.Facts {
			id := factID(c.ID, n+1)
			d.claims = append(d.claims, auditClaim{ID: id, Claim: f.Fact, Sources: c.Sources, Parent: c.ID})
			v := d.verdicts[c.ID]
			v.ID = id
			d.verdicts[id] = v
		}
	}
}

// splitResult is the result line of a split claim: shown only when the witness said yes to every fact and the second agent
// broke none; "" for a claim that was not split.
func (d *reportData) splitResult(id string) string {
	rev, ok := d.revised[id]
	if !ok || rev.Action != "split" {
		return ""
	}
	open := d.factsOpen(id, rev)
	if len(open) == 0 {
		return fmt.Sprintf("result: shown, part by part (split into %d parts; the witness said yes to each and the second agent broke none)", len(rev.Facts))
	}
	return fmt.Sprintf("result: NOT shown (split into %d parts; not shown: %s)", len(rev.Facts), strings.Join(open, ", "))
}

// factsOpen lists the facts of a split claim that are not shown, each with why: no witness answer, not SUPPORTED, red, or
// the second question not asked yet. The claim's final state (verdictOf) and its result line both read it.
func (d *reportData) factsOpen(id string, rev revisedRow) []string {
	var open []string
	for n := range rev.Facts {
		fid := factID(id, n+1)
		l, answered := currentJudge(d.lines, fid)
		b, asked := d.breakerNow(fid)
		switch {
		case !answered:
			open = append(open, fid+" (no witness answer)")
		case l.Outcome != "SUPPORTED":
			open = append(open, fid+" ("+outcomeName(l.Outcome)+")")
		case asked && b.red():
			open = append(open, fid+" (RED: the second agent found a part not shown)")
		case !asked:
			open = append(open, fid+" (the second question is not asked yet)")
		}
	}
	return open
}

// revisionNodes is what came after the witness for the claim: its facts with their answers, the author's proposal, and the
// whole history, oldest first.
func (d *reportData) revisionNodes(id string) []reportNode {
	var n []reportNode
	if rev, ok := d.revised[id]; ok {
		switch rev.Action {
		case "split":
			rows := [][]string{{"part", "words", "witness", "second question"}}
			for i, f := range rev.Facts {
				fid := factID(id, i+1)
				witness, second := "no answer", "not asked"
				if l, ok := currentJudge(d.lines, fid); ok {
					witness = outcomeName(l.Outcome) + ": " + l.Finding
				}
				if b, ok := d.breakerNow(fid); ok {
					second = b.line()
				}
				rows = append(rows, []string{fid, f.Fact, witness, second})
			}
			n = append(n, reportNode{kind: "p", text: "The claim came back split into parts, one checkable statement each. The claim as written stands, and counts as shown only when every part is:"},
				reportNode{kind: "table", rows: rows})
		case "evidence":
			// the witness step's reason, when what the author added changed nothing the judge is sent (witnessLine.Stands)
			if l, ok := currentJudge(d.lines, id); ok && l.Stands != "" {
				n = append(n, reportNode{kind: "p", text: "Its author added evidence, but it changes nothing the judge is sent, so the earlier answer stands: " + l.Stands})
			}
		case "unproven":
			n = append(n, reportNode{kind: "p", text: "Its author marked it unproven: " + rev.Note})
		case "propose":
			if rev.Wording != nil {
				n = append(n, reportNode{kind: "p", text: "Its author proposed other words, for the person running the check to take or leave; they are not judged in place of the claim: " + *rev.Wording})
			}
		}
	}
	if hs := d.history[id]; len(hs) > 0 {
		var items []string
		for _, h := range hs {
			items = append(items, h.line())
		}
		n = append(n, reportNode{kind: "p", text: "Every attempt, oldest first:"}, reportNode{kind: "ul", rows: cells(items)})
	}
	return n
}
