// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
)

// Which answer in witness.jsonl is an answer to what the run says now. A verdict can flip after the witness answered (a
// person rules on the claim), and "SUPPORTED" to "the evidence contradicts this" must never stand under EVIDENCED. Both the
// witness step (what to ask) and the report (what to show) decide it here, from the claims and verdicts as they are now:
// the report never trusts what an earlier witness step wrote, since a ruling can come after it. An answer to another
// question is kept and shown as an earlier one; it is a record the person has.

// auditQuestion is one thing the run asks the witness.
type auditQuestion struct {
	q      witnessLine // what is asked: claim, method, fragment, assertion, words
	answer bool        // an answer to it can be the current one (no verdict but EVIDENCED and CONTRADICTED has a judge's answer)
	why    string      // why it is not sent, "" when it is
}

// claimQuestions are the quote checks of the claim's words, in order, and the judgement.
func claimQuestions(c auditClaim, v auditVerdictRow) (quotes []auditQuestion, judge auditQuestion) {
	withdrawn := ""
	if v.Withdrawn {
		withdrawn = "the claim is withdrawn"
	}
	for i, frag := range splitFragments(c.Claim) {
		q := witnessLine{ClaimID: c.ID, Method: "quote.in-source", Fragment: i + 1, Assertion: true, Text: frag}
		quotes = append(quotes, auditQuestion{q, true, withdrawn})
	}
	return quotes, auditQuestion{
		q:      witnessLine{ClaimID: c.ID, Method: "judge.supports", Assertion: v.Verdict == "EVIDENCED", Text: c.Claim},
		answer: v.Verdict == "EVIDENCED" || v.Verdict == "CONTRADICTED",
		why:    v.whyNotSent(),
	}
}

// answers: l, an answered line, was asked what q asks. (A line with no words recorded is taken by its assertion.)
func (l witnessLine) answers(q witnessLine) bool {
	return l.Assertion == q.Assertion && (l.Text == "" || l.Text == q.Text)
}

// askedWhen says what an earlier answer was asked, as far as its line tells.
func (l witnessLine) askedWhen(q witnessLine) string {
	switch {
	case l.Method != "judge.supports" || l.Text != "" && l.Text != q.Text:
		return "answered for other words"
	case l.Assertion:
		return "answered when the verdict was EVIDENCED"
	}
	return "answered when the verdict was CONTRADICTED"
}

// settle splits the answered lines of one key: the answer to the question (nil when there is none), and the rest, each
// marked with what it was asked. An answer marked as an earlier one is current again when the verdict flipped back, unless
// another line is the answer.
func (q auditQuestion) settle(olds []witnessLine) (*witnessLine, []witnessLine) {
	at := -1
	for i, o := range olds {
		if q.answer && o.answers(q.q) && (at < 0 || olds[at].Superseded != "" && o.Superseded == "") {
			at = i
		}
	}
	var match *witnessLine
	var rest []witnessLine
	for i, o := range olds {
		if i == at {
			m := o
			m.Superseded = ""
			match = &m
			continue
		}
		if o.Superseded == "" {
			o.Superseded = o.askedWhen(q.q)
		}
		rest = append(rest, o)
	}
	return match, rest
}

// marked is settle in one list, the answer first. With the zero question (a fragment the claim does not have any more, a
// claim the run does not hold) every answer is an earlier one.
func (q auditQuestion) marked(olds []witnessLine) []witnessLine {
	m, rest := q.settle(olds)
	if m != nil {
		rest = append([]witnessLine{*m}, rest...)
	}
	return rest
}

// notSent is the line of a claim that is not judged.
func (q auditQuestion) notSent() *witnessLine {
	return &witnessLine{ClaimID: q.q.ClaimID, Method: q.q.Method, Note: "not sent: " + q.why}
}

// ---------- the witness step ----------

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

func (a *witnessSession) take(q auditQuestion) (*witnessLine, []witnessLine) {
	k := q.q.key()
	olds := a.earlier[k]
	delete(a.earlier, k)
	return q.settle(olds)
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
	old, rest := a.take(auditQuestion{l, true, ""})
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
func (a *witnessSession) notJudged(q auditQuestion) {
	old, rest := a.take(q)
	if old == nil {
		old = q.notSent()
	}
	a.plan(old, rest)
}

// carryRest keeps every other answered line of this run: the page.live check of a page no judged claim cites any more, the
// quote checks of a claim withdrawn since. They are records the person has. They are not offered as evidence to a judge
// (byKey), and a line of a claim the run does not hold is not kept.
func (a *witnessSession) carryRest() {
	questions, held := map[string]auditQuestion{}, map[string]bool{}
	for _, c := range a.r.claims {
		held[c.ID] = true
		quotes, _ := claimQuestions(c, a.r.verdicts[c.ID])
		for _, q := range quotes {
			questions[q.q.key()] = q
		}
	}
	for _, k := range a.order {
		olds := a.earlier[k]
		if len(olds) == 0 {
			continue
		}
		if id := olds[0].ClaimID; id != "" {
			if !held[id] {
				continue
			}
			olds = questions[k].marked(olds)
		}
		for _, o := range olds {
			o := o
			a.lines = append(a.lines, &o)
		}
	}
}

func (a *witnessSession) recordSaved(id string) bool {
	p := a.recordPath(id)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// ---------- the report ----------

const notAskedYet = "not sent: the witness step has not asked this (a verdict or the claim's words changed since, or it did not finish); run onedroid audit witness"

// settleLines is witness.jsonl as the report shows it: for each claim, what the run asks now, with the answer to it or the
// reason there is none, and every other answer marked as an earlier one. The file is not changed.
func settleLines(claims []auditClaim, verdicts map[string]auditVerdictRow, lines []witnessLine) []witnessLine {
	var out []witnessLine
	answered, open := map[string][]witnessLine{}, map[string]*witnessLine{}
	var order []string
	for _, l := range lines {
		l := l
		switch k := l.key(); {
		case l.ClaimID == "":
			out = append(out, l)
		case !l.answered():
			open[k] = &l
		default:
			if answered[k] == nil {
				order = append(order, k)
			}
			answered[k] = append(answered[k], l)
		}
	}
	for _, c := range claims {
		quotes, judge := claimQuestions(c, verdicts[c.ID])
		for _, q := range append(quotes, judge) {
			k := q.q.key()
			now, rest := q.settle(answered[k])
			delete(answered, k)
			if now == nil {
				now = q.unanswered(open[k])
			}
			if now != nil {
				out = append(out, *now)
			}
			out = append(out, rest...)
		}
	}
	for _, k := range order {
		out = append(out, auditQuestion{}.marked(answered[k])...)
	}
	return out
}

// unanswered is the line of a question with no answer, given the file's line for it, if any. Its reason is the one that
// holds now: "no evidence published" does not stay on a claim ruled EVIDENCED since.
func (q auditQuestion) unanswered(l *witnessLine) *witnessLine {
	if q.why != "" {
		if q.q.Method != "judge.supports" {
			return nil // a withdrawn claim's words are not asked for
		}
		return q.notSent()
	}
	if l != nil && l.Assertion == q.q.Assertion && l.Text == q.q.Text {
		return l
	}
	n := q.q
	n.Note = notAskedYet
	return &n
}
