// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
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
	cmp    bool        // what would be sent now was looked up (withEvidence)
	noCmp  bool        // ... and could not be read: no answer that names its evidence matches (the fingerprint is then "")
}

// evidencePrint is the fingerprint of an evidence list, "" for none: what each item is (an observation by its id, lines of a
// file by their place and the sha256 of their bytes before anything is redacted). The order is not part of it.
func evidencePrint(asked []string) string {
	if len(asked) == 0 {
		return ""
	}
	asked = slices.Clone(asked)
	slices.Sort(asked)
	sum := sha256.Sum256([]byte(strings.Join(asked, "\n")))
	return hex.EncodeToString(sum[:])
}

// evidenceNow is the fingerprint of the evidence a claim's judgement would be sent with now; ok false when it cannot be read.
type evidenceNow func(c auditClaim, assertion bool) (print string, ok bool)

// withEvidence adds what the judgement would be sent with now. A nil f compares no evidence.
func (q auditQuestion) withEvidence(c auditClaim, f evidenceNow) auditQuestion {
	if f == nil || !q.answer {
		return q
	}
	p, ok := f(c, q.q.Assertion)
	q.q.Evidence, q.cmp, q.noCmp = p, true, !ok
	return q
}

// claimQuestions are the quote checks of the claim's words, in order, and the judgement.
func claimQuestions(c auditClaim, v auditVerdictRow) (quotes []auditQuestion, judge auditQuestion) {
	withdrawn := ""
	if v.Withdrawn {
		withdrawn = "the claim is withdrawn"
	}
	for i, frag := range splitFragments(c.Claim) {
		if c.Parent != "" { // a fact a claim was split into is not the page's words: its quote is not looked for
			break
		}
		q := witnessLine{ClaimID: c.ID, Method: "quote.in-source", Fragment: i + 1, Assertion: true, Text: frag}
		quotes = append(quotes, auditQuestion{q: q, answer: true, why: withdrawn})
	}
	judge = auditQuestion{
		q:      witnessLine{ClaimID: c.ID, Method: "judge.supports", Assertion: v.Verdict == "EVIDENCED", Text: c.Claim},
		answer: v.Verdict == "EVIDENCED" || v.Verdict == "CONTRADICTED",
		why:    v.whyNotSent(),
	}
	if len(c.Children) > 0 && withdrawn == "" { // its verdict is computed from its facts, and each fact is judged
		judge.answer, judge.why = false, splitNotJudged
	}
	if judge.answer && judge.why == "" { // words that point outside themselves: no judge can settle them (auditstandalone.go)
		if why := claimStandsAlone(c.Claim); why != "" {
			judge.answer, judge.why = false, notStandingAlone(why)
		}
	}
	return quotes, judge
}

const splitNotJudged = "a claim split into parts is not judged itself: each of its parts is, below"

// answers: l, an answered line, was asked what q asks. (A line with no words or no evidence recorded, written by an earlier
// version, is taken by what it has.)
func (l witnessLine) answers(q witnessLine) bool {
	return l.sameWords(q) && (l.Evidence == "" || l.Evidence == q.Evidence)
}

func (l witnessLine) sameWords(q witnessLine) bool {
	return l.Assertion == q.Assertion && (l.Text == "" || l.Text == q.Text)
}

const (
	otherEvidenceAsked = "answered for other evidence"
	newRecordMade      = "answered before: the witness made a new record when this was sent again"
	claimNotHeld       = "its claim is not in this run"
	// resentPageNotLoaded marks the earlier answer of a judgement sent again with --resend page-not-loaded
	resentPageNotLoaded = "answered before: the witness could not load a page it cites, and this was sent again (--resend page-not-loaded)"
	// resentUnreachable marks the earlier answer of a page check sent again with --resend unreachable
	resentUnreachable = "answered before: the witness could not fetch this page, and it was sent again (--resend unreachable)"
)

// askedWhen says what an earlier answer was asked, as far as its line tells.
func (l witnessLine) askedWhen(q auditQuestion) string {
	switch {
	case l.Method != "judge.supports" || l.Text != "" && l.Text != q.q.Text:
		return "answered for other words"
	case q.noCmp && l.Assertion == q.q.Assertion && l.Evidence != "":
		return "the run's saved pages cannot be read now, so what it was asked is not known to be what the run says"
	case q.cmp && l.Assertion == q.q.Assertion && l.Evidence != "" && l.Evidence != q.q.Evidence:
		return otherEvidenceAsked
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
			o.Superseded = o.askedWhen(q)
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
	a.earlier, a.lost = map[string][]witnessLine{}, map[string]int{}
	old, err := readJSONL[witnessLine](filepath.Join(runDir, "witness.jsonl"))
	for i, l := range old {
		if !l.answered() {
			continue
		}
		if n, serr := signedLine(runDir, l, a.known); serr == nil {
			old[i] = n
		} // else recordCounts says so again where the answer would be used, and it is asked anew
	}
	a.evidence = linesEvidence(a.r, old)
	if err != nil {
		return
	}
	for _, l := range old {
		if !l.answered() {
			a.lost[l.key()] += l.Lost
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
	l.Lost += a.lost[l.key()]
	delete(a.lost, l.key())
	a.lines = append(a.lines, l)
	a.byKey[l.key()] = l
	for _, o := range rest {
		o := o
		a.lines = append(a.lines, &o)
	}
	return l
}

// line returns the planned line for l: the answered one from an earlier run when there is one, else l itself. An answer
// that was not kept, or whose signed record the run has no good copy of (a run from before records/ existed), is planned again:
// the file does not hold the record a keep needs, and the resend carries the same idempotency key, so the witness answers
// the first record again (0 credits) rather than making a second, as long as it remembers the call (24 hours); after that it
// makes a new record, at its price. Until it answers, prev holds the answer.
func (a *witnessSession) line(l witnessLine) *witnessLine {
	old, rest := a.take(auditQuestion{q: l, answer: true, cmp: l.Method == "judge.supports"})
	if old != nil {
		again, why := a.resendable(*old)
		if why != "" {
			fmt.Fprintf(a.stdout, "%s %s: %s\n", lineWho(old), old.Method, why)
		}
		if again {
			// sent again as a new attempt: a new idempotency key, so the witness answers it anew rather than replaying the
			// earlier answer. Until the new answer comes, prev holds the earlier one (a refusal keeps it in the file).
			l.Attempt = old.Attempt
			for _, o := range rest {
				l.Attempt = max(l.Attempt, o.Attempt)
			}
			l.Attempt++
			a.prev[old.key()] = *old
			a.resent[l.key()] = old.Finding
			return a.plan(&l, rest)
		}
		if old.kept() && a.recordCounts(*old) {
			return a.plan(old, rest)
		}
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
	for _, c := range a.r.pageClaims() {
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

// kept: an answer whose record the witness was told to keep.
func (l witnessLine) kept() bool { return !strings.HasPrefix(l.Note, "answered, not kept") }

// keepEarlier lists p, an answer l had, right after l.
func (a *witnessSession) keepEarlier(l *witnessLine, p witnessLine, why string) {
	p.Superseded = why
	a.lines = slices.Insert(a.lines, slices.Index(a.lines, l)+1, &p)
}

// settleJudge decides a judgement's line once the pages are observed, with now the fingerprint of what would be sent: the
// plan was made from the observations the file held. It says whether the line changed.
func (a *witnessSession) settleJudge(l *witnessLine, q witnessLine, now string) bool {
	if a.resent[l.key()] != "" && !l.answered() {
		// sent again on purpose: the earlier answer is not reused, and stays in prev until the new one comes
		l.Evidence = now
		return false
	}
	if p, ok := a.prev[l.key()]; ok { // listed, and taken back by reuse if it is the answer to this
		a.keepEarlier(l, p, otherEvidenceAsked)
		delete(a.prev, l.key())
	}
	if l.answered() {
		if l.Evidence == "" || l.Evidence == now {
			return false
		}
		old := *l
		*l = q
		a.keepEarlier(l, old, otherEvidenceAsked)
	}
	l.Evidence = now
	a.reuse(l)
	return true
}

// reuse is asked right before a judgement is sent, when what is sent is known for certain: the plan was made before the pages
// were observed. An earlier answer to exactly this question is the answer, and nothing is sent; one that was not kept, or whose
// signed record the run has no copy of, is sent again, and the witness replays it or makes a new record (line).
func (a *witnessSession) reuse(l *witnessLine) {
	for i, o := range a.lines {
		if o == l || o.key() != l.key() || !o.answered() || !o.answers(*l) {
			continue
		}
		a.lines = append(a.lines[:i:i], a.lines[i+1:]...)
		o := *o
		o.Superseded, o.Lost = "", o.Lost+l.Lost
		if !o.kept() || !a.recordCounts(o) {
			a.prev[l.key()] = o
			return
		}
		*l = o
		return
	}
}

// recordCounts: the run has the signed record of the answer, and it is signed.
func (a *witnessSession) recordCounts(l witnessLine) bool {
	_, err := signedLine(a.r.dir, l, a.known)
	return err == nil
}

// ---------- the report ----------

const notAskedYet = "not sent: the witness step has not asked this (a verdict, the claim's words or its evidence changed since, or it did not finish); run onedroid audit witness"

// settleLines is witness.jsonl as the report shows it: for each claim, what the run asks now, with the answer to it or the
// reason there is none, and every other answer marked as an earlier one. The file is not changed.
func settleLines(claims []auditClaim, verdicts map[string]auditVerdictRow, lines []witnessLine, ev evidenceNow) []witnessLine {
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
		for _, q := range append(quotes, judge.withEvidence(c, ev)) {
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
	held := map[string]bool{}
	for _, c := range claims {
		held[c.ID] = true
	}
	for _, k := range order {
		for _, l := range answered[k] {
			if !held[l.ClaimID] && l.Superseded == "" {
				l.Superseded = claimNotHeld
			}
			out = append(out, auditQuestion{}.marked([]witnessLine{l})...)
		}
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
	if l != nil && l.Assertion == q.q.Assertion && l.Text == q.q.Text && l.Evidence == q.q.Evidence {
		return l
	}
	n := q.q
	if l != nil {
		n.Lost = l.Lost
	}
	n.Note = notAskedYet
	return &n
}
