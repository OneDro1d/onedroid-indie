// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ajRuledEvidenced = `"verdict":"EVIDENCED","low_confidence":false,"withdrawn":false,"ruled":true,"to_judge":true`

// evidencedC3 gives C-003 published evidence, so that it can be judged as EVIDENCED too.
func (e *awEnv) evidencedC3(t *testing.T) {
	t.Helper()
	p := filepath.Join(e.run, "prove.jsonl")
	rows := strings.Split(strings.TrimSpace(readFile(t, p)), "\n")
	rows[2] = `{"id":"C-003","evidence":"artefact","refs":[{"ref":"sources/example.com-index.html#L5","quote":"free of charge"}],"note":"x"}`
	if err := os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// step runs the witness step and returns how many judge.supports calls it made.
func (e *awEnv) step(t *testing.T) int {
	t.Helper()
	n := len(e.f.checksOf("judge.supports"))
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, e.stdout.String(), e.stderr.String())
	}
	return len(e.f.checksOf("judge.supports")) - n
}

// judge returns C-003's current judge line and its earlier answers.
func (e *awEnv) judge(t *testing.T) (*witnessLine, []witnessLine) {
	t.Helper()
	var now *witnessLine
	var earlier []witnessLine
	for _, l := range e.lines(t) {
		if l.ClaimID != "C-003" || l.Method != "judge.supports" {
			continue
		}
		l := l
		if l.Superseded != "" {
			earlier = append(earlier, l)
			continue
		}
		if now != nil {
			t.Fatalf("two current judge lines: %+v and %+v", *now, l)
		}
		now = &l
	}
	if now == nil {
		t.Fatal("C-003 has no current judge line")
	}
	return now, earlier
}

// report writes the report and returns C-003's section and the totals.
func (e *awEnv) report(t *testing.T) (string, string) {
	t.Helper()
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report: exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	_, c3, _ := strings.Cut(md, "### C-003")
	c3, _, _ = strings.Cut(c3, "### ")
	_, totals, _ := strings.Cut(md, "## Totals")
	totals, _, _ = strings.Cut(totals, "## ")
	return c3, totals
}

// A person rules EVIDENCED on a claim the witness judged as a contradiction. Up to v0.3.0 the rerun sent nothing, and the
// report printed EVIDENCED over SUPPORTED: "the evidence contradicts" the claim.
func TestAuditWitnessARulingAfterTheAnswerIsANewQuestion(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2}
	e := awStart(t, f, true, true)
	e.evidencedC3(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	e.step(t)
	first, _ := e.judge(t)
	if first.Assertion || !strings.Contains(first.Statement, "contradicts") {
		t.Fatalf("the first answer: %+v", first)
	}
	_, totals1 := e.report(t)

	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	if n := e.step(t); n != 1 {
		t.Fatalf("%d new judge calls after the ruling, want 1", n)
	}
	if !strings.Contains(e.stdout.String(), "estimate: 0 quote check(s) x 1 + 1 judged claim(s)") {
		t.Fatalf("the new question is not in the estimate:\n%s", e.stdout.String())
	}
	now, earlier := e.judge(t)
	if !now.Assertion || !strings.Contains(now.Statement, "supports") || now.RecordID == first.RecordID {
		t.Fatalf("the current answer: %+v", now)
	}
	if len(earlier) != 1 || earlier[0].RecordID != first.RecordID || earlier[0].Link != first.Link || earlier[0].spent() != first.spent() ||
		earlier[0].Superseded != "answered when the verdict was CONTRADICTED" {
		t.Fatalf("the earlier answer: %+v; it was %+v", earlier, first)
	}
	c3, totals := e.report(t)
	for _, l := range strings.Split(c3, "\n") {
		if strings.Contains(l, "contradicts") && !strings.HasPrefix(l, "| judge.supports | earlier answer | answered when the verdict was CONTRADICTED: SUPPORTED, ") {
			t.Fatalf("the old answer is shown as a current one: %s", l)
		}
	}
	if !strings.Contains(c3, first.Link) || strings.Count(c3, "| judge.supports | SUPPORTED |") != 1 {
		t.Fatalf("C-003 in the report:\n%s", c3)
	}
	for _, want := range []string{"witness, judge.supports: SUPPORTED 2\n", "earlier answers: 1 ("} {
		if !strings.Contains(totals, want) {
			t.Fatalf("the totals lack %q:\n%s", want, totals)
		}
	}
	if strings.Contains(totals1, "earlier answers") {
		t.Fatal("a run with no earlier answer speaks of them")
	}
	// the earlier answer's credits were spent: 2 judged claims before, 3 now
	if !strings.Contains(totals1, "judged claims 22,") || !strings.Contains(totals, "judged claims 33,") {
		t.Fatalf("credits:\n%s\n%s", totals1, totals)
	}

	// nothing changes on a plain rerun, and the same ruling is not asked twice
	before, calls := readFile(t, filepath.Join(e.run, "witness.jsonl")), len(f.tools())
	e.step(t)
	for _, tool := range f.tools()[calls:] {
		if strings.HasPrefix(tool, "claim_") {
			t.Fatalf("the rerun called %s", tool)
		}
	}
	if readFile(t, filepath.Join(e.run, "witness.jsonl")) != before {
		t.Fatal("the rerun changed witness.jsonl")
	}

	// the person takes the ruling back: the first answer is the current one again, and nothing is sent
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	calls = len(f.tools())
	e.step(t)
	for _, tool := range f.tools()[calls:] {
		if strings.HasPrefix(tool, "claim_") {
			t.Fatalf("taking the ruling back called %s", tool)
		}
	}
	back, earlier := e.judge(t)
	if back.RecordID != first.RecordID || back.Superseded != "" || len(earlier) != 1 || earlier[0].RecordID != now.RecordID ||
		earlier[0].Superseded != "answered when the verdict was EVIDENCED" {
		t.Fatalf("current %+v, earlier %+v", back, earlier)
	}
}

// A claim that is not judged any more keeps an answer to what its verdict says, and only such an answer is the current one.
func TestAuditWitnessAnAnswerToAnotherVerdictIsNeverCurrentOnAClaimNotJudged(t *testing.T) {
	for _, tc := range []struct{ name, first, then, earlier string }{
		{"EVIDENCED, then a low contradiction", ajEvidenced, ajLow + `,"to_judge":false`, "answered when the verdict was EVIDENCED"},
		{"CONTRADICTED, then partly proven", ajContradicted, ajPartial + `,"to_judge":false`, "answered when the verdict was CONTRADICTED"},
		{"EVIDENCED, then no evidence", ajEvidenced, ajNoEvidence, "answered when the verdict was EVIDENCED"},
		{"CONTRADICTED, then no evidence", ajContradicted, ajNoEvidence, "answered when the verdict was CONTRADICTED"},
		{"EVIDENCED, then private evidence", ajEvidenced, `"verdict":"EVIDENCE PRIVATE","to_judge":false`, "answered when the verdict was EVIDENCED"},
		{"EVIDENCED, then CONTRADICTED and withdrawn", ajEvidenced, `"verdict":"CONTRADICTED","withdrawn":true,"to_judge":false`, "answered when the verdict was EVIDENCED"},
		{"EVIDENCED, then partly proven", ajEvidenced, ajPartial + `,"to_judge":false`, ""},
		{"CONTRADICTED, then low", ajContradicted, ajLow + `,"to_judge":false`, ""},
		{"EVIDENCED, then withdrawn", ajEvidenced, `"verdict":"EVIDENCED","withdrawn":true,"to_judge":false`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			e.evidencedC3(t)
			e.setVerdicts(t, ajEvidenced, ajNoEvidence, tc.first)
			e.step(t)
			first, _ := e.judge(t)
			if !first.answered() {
				t.Fatalf("not judged at first: %+v", first)
			}
			e.setVerdicts(t, ajEvidenced, ajNoEvidence, tc.then)
			if n := e.step(t); n != 0 {
				t.Fatalf("%d judge calls for a claim that is not judged", n)
			}
			now, earlier := e.judge(t)
			c3, _ := e.report(t)
			if !strings.Contains(c3, first.Link) {
				t.Fatalf("the report hides the record that exists:\n%s", c3)
			}
			if tc.earlier == "" {
				if now.RecordID != first.RecordID || len(earlier) != 0 {
					t.Fatalf("current %+v, earlier %+v", now, earlier)
				}
				return
			}
			if now.answered() || !strings.HasPrefix(now.Note, "not sent: ") || len(earlier) != 1 || earlier[0].RecordID != first.RecordID || earlier[0].Superseded != tc.earlier {
				t.Fatalf("current %+v, earlier %+v", now, earlier)
			}
			if strings.Contains(c3, "| judge.supports | SUPPORTED |") || !strings.Contains(c3, "| judge.supports | earlier answer | "+tc.earlier+": SUPPORTED, ") {
				t.Fatalf("C-003 in the report:\n%s", c3)
			}
		})
	}
}

// edit rewrites each line of witness.jsonl.
func (e *awEnv) edit(t *testing.T, f func(l *witnessLine)) {
	t.Helper()
	s := ""
	for _, l := range e.lines(t) {
		f(&l)
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		s += string(b) + "\n"
	}
	if err := os.WriteFile(filepath.Join(e.run, "witness.jsonl"), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An answer about other words is no answer to these; a line that records no words is taken by its assertion, and a fragment
// the claim does not have any more stays as an earlier answer.
func TestAuditWitnessAnAnswerAboutOtherWordsIsAnEarlierOne(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	judge, _ := e.judge(t)
	e.edit(t, func(l *witnessLine) {
		switch {
		case l.ClaimID == "C-003" && l.Text != "":
			l.Text = "There was no free trial."
		case l.ClaimID == "C-001":
			l.Text = ""
		case l.ClaimID == "C-002" && l.Fragment == 2:
			l.Fragment = 3
		}
	})
	checks := len(f.checksOf(""))
	e.step(t)
	if n := len(f.checksOf("")) - checks; n != 3 {
		t.Fatalf("%d checks sent again, want 3: C-003's quote and judge, C-002's second fragment", n)
	}
	now, earlier := e.judge(t)
	if now.Text != "There is no free trial." || len(earlier) != 1 || earlier[0].RecordID != judge.RecordID || earlier[0].Superseded != "answered for other words" {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	if l := lineFor(e.lines(t), "C-002", "quote.in-source", 3); l == nil || l.Superseded != "answered for other words" {
		t.Fatalf("the fragment the claim does not have any more: %+v", l)
	}
}

// A claim withdrawn after the witness answered keeps the records of its words, as they were.
func TestAuditWitnessAWithdrawnClaimKeepsItsQuoteRecords(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	before := lineFor(e.lines(t), "C-003", "quote.in-source", 1)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, `"verdict":"CONTRADICTED","withdrawn":true,"to_judge":false`)
	checks := len(f.checksOf(""))
	e.step(t)
	if len(f.checksOf("")) != checks {
		t.Fatal("a withdrawn claim was sent")
	}
	after := lineFor(e.lines(t), "C-003", "quote.in-source", 1)
	if before == nil || after == nil || after.RecordID != before.RecordID || after.Link != before.Link || after.Superseded != "" {
		t.Fatalf("before %+v, after %+v", before, after)
	}
}

// The new question is refused by the witness: the line says so, and the old answer does not take its place.
func TestAuditWitnessARefusedNewQuestionDoesNotBringTheOldAnswerBack(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.evidencedC3(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	e.step(t)
	first, _ := e.judge(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	f.refuse = func(n int, c awCall) (int, string) { return 402, "insufficient_credits" }
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d, want 1: the new question has no answer", code)
	}
	now, earlier := e.judge(t)
	if now.answered() || len(earlier) != 1 || earlier[0].RecordID != first.RecordID {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	f.refuse = nil
	if n := e.step(t); n != 1 {
		t.Fatalf("%d judge calls once the witness answers, want 1", n)
	}
	if now, earlier = e.judge(t); !now.Assertion || len(earlier) != 1 || earlier[0].RecordID != first.RecordID {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
}

// A page the run does not cite any more keeps its record, and a judge is not offered it as evidence.
func TestAuditWitnessACarriedPageIsNotEvidence(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	e.edit(t, func(l *witnessLine) {
		if l.Method == "match.text" && l.Page == "https://example.com/" {
			l.Page = "https://example.com/gone"
		}
	})
	e.step(t)
	found := 0
	for _, l := range e.lines(t) {
		if l.Page == "https://example.com/gone" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("%d lines of the page that is gone, want its 1 record", found)
	}
	a := &witnessSession{r: &auditRunData{claims: []auditClaim{{ID: "C-001"}}}, byKey: map[string]*witnessLine{}}
	a.loadEarlier(e.run)
	a.carryRest()
	if len(a.byKey) != 0 || len(a.lines) == 0 {
		t.Fatalf("%d carried lines can be cited as evidence", len(a.byKey))
	}
}

// The first answer to the question is the current one, any other stays listed, and what an earlier answer was asked is said
// once: a later change of the words does not rewrite it.
func TestAuditWitnessTakeKeepsOneAnswerAndTheFirstReason(t *testing.T) {
	q := witnessLine{ClaimID: "C-003", Method: "judge.supports", Assertion: true, Text: "new words"}
	a := &witnessSession{earlier: map[string][]witnessLine{q.key(): {
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "1", Text: "old words", Superseded: "answered when the verdict was CONTRADICTED"},
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "2", Assertion: true, Text: "new words"},
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "3", Assertion: true, Text: "new words"},
	}}}
	m, rest := a.take(q, true)
	if m == nil || m.RecordID != "2" || len(rest) != 2 {
		t.Fatalf("current %+v, rest %+v", m, rest)
	}
	if rest[0].RecordID != "1" || rest[0].Superseded != "answered when the verdict was CONTRADICTED" {
		t.Fatalf("the first reason was rewritten: %+v", rest[0])
	}
	if rest[1].RecordID != "3" || rest[1].Superseded == "" {
		t.Fatalf("a second answer is current too: %+v", rest[1])
	}
}
