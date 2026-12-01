// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
)

// The answers a rerun of the witness step finds in witness.jsonl. An answer is used for a line only when it was asked the
// same thing: a verdict can flip after the witness answered (a person rules on the claim), and "SUPPORTED" to "the evidence
// contradicts this" must never stand under EVIDENCED. An answer to another question stays in the file and in the report,
// marked as an earlier one; it is a record the person has. If the verdict flips back it is used again, and nothing is sent.

// answers: l, an answered line, was asked what q asks. (A page line has no words; a line with none recorded is taken by its assertion.)
func (l witnessLine) answers(q witnessLine) bool {
	return l.Assertion == q.Assertion && (l.Text == "" || l.Text == q.Text)
}

// supersededWhy says what the earlier answer was asked, as far as its line tells.
func (l witnessLine) supersededWhy(q witnessLine) string {
	if l.Text != "" && l.Text != q.Text {
		return "answered for other words"
	}
	if l.Assertion {
		return "answered when the verdict was EVIDENCED"
	}
	return "answered when the verdict was CONTRADICTED"
}

func (a *witnessSession) loadEarlier(runDir string) {
	a.earlier = map[string][]witnessLine{}
	old, err := readJSONL[witnessLine](filepath.Join(runDir, "witness.jsonl"))
	if err != nil {
		return
	}
	for _, l := range old {
		if !l.answered() {
			continue
		}
		k := l.key()
		if a.earlier[k] == nil {
			a.order = append(a.order, k)
		}
		a.earlier[k] = append(a.earlier[k], l)
	}
}

// take splits the earlier answers of q's line: the one that was asked what q asks (nil when there is none, or when nothing
// is to be asked), and the rest, each marked with what it was asked.
func (a *witnessSession) take(q witnessLine, asks bool) (*witnessLine, []witnessLine) {
	var match *witnessLine
	var rest []witnessLine
	for _, o := range a.earlier[q.key()] {
		if asks && match == nil && o.answers(q) {
			m := o
			m.Superseded = ""
			match = &m
			continue
		}
		if o.Superseded == "" {
			o.Superseded = o.supersededWhy(q)
		}
		rest = append(rest, o)
	}
	delete(a.earlier, q.key())
	return match, rest
}

// plan adds the line and, after it, the earlier answers that are not its own.
func (a *witnessSession) plan(l *witnessLine, rest []witnessLine) *witnessLine {
	a.lines = append(a.lines, l)
	a.byKey[l.key()] = l
	for _, o := range rest {
		o := o
		a.lines = append(a.lines, &o)
	}
	return l
}

// line returns the planned line for l: the answered one from an earlier run when there is one, else l itself. An answer
// that was not kept is planned again: the file does not hold the signed record a keep needs, and the resend carries the
// same idempotency key, so the witness answers the first record again rather than making a second.
func (a *witnessSession) line(l witnessLine) *witnessLine {
	old, rest := a.take(l, true)
	if old != nil && !strings.HasPrefix(old.Note, "answered, not kept") {
		if a.recordSaved(old.RecordID) {
			return a.plan(old, rest)
		}
		// answered and kept, but the run holds no copy of its signed record (a run from before records/ existed): sent
		// again, the witness replays the same record for 0 credits, and its keep and link stand
		a.prev[old.key()] = *old
	}
	return a.plan(&l, rest)
}

// notJudged plans the judge.supports line of a claim that is not sent. An answer to what the verdict says stays as it is,
// whether or not its record was kept or copied here: the record exists, and nothing is sent to make it again.
func (a *witnessSession) notJudged(c auditClaim, v auditVerdictRow, why string) {
	l := witnessLine{ClaimID: c.ID, Method: "judge.supports", Assertion: v.Verdict == "EVIDENCED", Text: c.Claim}
	old, rest := a.take(l, v.Verdict == "EVIDENCED" || v.Verdict == "CONTRADICTED")
	if old == nil {
		old = &witnessLine{ClaimID: c.ID, Method: "judge.supports", Note: "not sent: " + why}
	}
	a.plan(old, rest)
}

// carryRest keeps every other answered line of this run: the page.live check of a page no judged claim cites any more, the
// quote checks of a claim withdrawn since. They are records the person has. They are not offered as evidence to a judge
// (byKey), and a line of a claim the run does not hold is not kept.
func (a *witnessSession) carryRest() {
	for _, k := range a.order {
		for _, o := range a.earlier[k] {
			o := o
			if o.ClaimID != "" {
				if !a.r.hasClaim(o.ClaimID) {
					continue
				}
				if o.Superseded == "" && !a.r.verdicts[o.ClaimID].Withdrawn {
					o.Superseded = "answered for other words" // a fragment the claim does not have any more
				}
			}
			a.lines = append(a.lines, &o)
		}
	}
}

func (r *auditRunData) hasClaim(id string) bool {
	for _, c := range r.claims {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (a *witnessSession) recordSaved(id string) bool {
	p := a.recordPath(id)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
