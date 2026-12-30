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

// An answer about other words is no answer to these, whatever the line says they were: the signed record says it. A
// fragment the claim does not have any more stays as an earlier answer.
func TestAuditWitnessAnAnswerAboutOtherWordsIsAnEarlierOne(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	judge, _ := e.judge(t)
	claims := readFile(t, filepath.Join(e.run, "claims.jsonl"))
	if !strings.Contains(claims, "There is no free trial.") {
		t.Fatal(claims)
	}
	e.write(t, "claims.jsonl", strings.ReplaceAll(claims, "There is no free trial.", "There was no free trial."))
	e.edit(t, func(l *witnessLine) {
		switch {
		case l.ClaimID == "C-003": // as if it had been asked with the new words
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
	if now.Text != "There was no free trial." || len(earlier) != 1 || earlier[0].RecordID != judge.RecordID || earlier[0].Superseded != "answered for other words" {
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
	q := auditQuestion{q: witnessLine{ClaimID: "C-003", Method: "judge.supports", Assertion: true, Text: "new words"}, answer: true}
	a := &witnessSession{earlier: map[string][]witnessLine{q.q.key(): {
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "1", Text: "old words", Superseded: "answered when the verdict was CONTRADICTED"},
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "2", Assertion: true, Text: "new words"},
		{ClaimID: "C-003", Method: "judge.supports", Outcome: "SUPPORTED", RecordID: "3", Assertion: true, Text: "new words"},
	}}}
	m, rest := a.take(q)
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

// An answer marked as an earlier one is current again when it matches, but never over a line that is the answer already.
func TestAuditWitnessSettlePrefersTheLineThatIsNotMarked(t *testing.T) {
	q := auditQuestion{q: witnessLine{ClaimID: "C-003", Method: "judge.supports", Assertion: true, Text: "w"}, answer: true}
	l := func(id, superseded string) witnessLine {
		return witnessLine{ClaimID: "C-003", Method: "judge.supports", Assertion: true, Text: "w", Outcome: "SUPPORTED", RecordID: id, Superseded: superseded}
	}
	for _, tc := range []struct {
		olds []witnessLine
		want string
	}{
		{[]witnessLine{l("1", "x"), l("2", "")}, "2"},
		{[]witnessLine{l("1", ""), l("2", "x")}, "1"},
		{[]witnessLine{l("1", "x"), l("2", "x")}, "1"},
		{[]witnessLine{l("1", ""), l("2", "")}, "1"},
	} {
		m, rest := q.settle(tc.olds)
		if m == nil || m.RecordID != tc.want || m.Superseded != "" || len(rest) != 1 || rest[0].Superseded == "" {
			t.Errorf("%+v: current %+v, rest %+v; want %s", tc.olds, m, rest, tc.want)
		}
	}
}

// reportOnly makes the report with no new witness step, and checks that it changed nothing in witness.jsonl.
func (e *awEnv) reportOnly(t *testing.T) (string, string) {
	t.Helper()
	p := filepath.Join(e.run, "witness.jsonl")
	before := readFile(t, p)
	c3, totals := e.report(t)
	if readFile(t, p) != before {
		t.Fatal("the report changed witness.jsonl")
	}
	return c3, totals
}

// A ruling comes after the witness step and only the report is made again: the case of every run folder v0.3.0 made. The
// report decides from the verdicts it prints, whatever witness.jsonl says.
func TestAuditReportAloneNeverPairsAnAnswerWithAnotherVerdict(t *testing.T) {
	const ruledContradicted = `"verdict":"CONTRADICTED","low_confidence":false,"withdrawn":false,"ruled":true,"to_judge":true`
	for _, tc := range []struct{ name, first, then, earlier, now string }{
		{"CONTRADICTED judged, ruled EVIDENCED", ajContradicted, ajRuledEvidenced, "CONTRADICTED", notAskedYet},
		{"EVIDENCED judged, ruled CONTRADICTED", ajEvidenced, ruledContradicted, "EVIDENCED", notAskedYet},
		{"EVIDENCED judged, now a low contradiction", ajEvidenced, ajLow + `,"to_judge":false`, "EVIDENCED", "not sent: a low-confidence contradiction"},
		{"EVIDENCED judged, now no evidence", ajEvidenced, ajNoEvidence, "EVIDENCED", "not sent: no evidence published"},
		{"CONTRADICTED judged, now no evidence", ajContradicted, ajNoEvidence, "CONTRADICTED", "not sent: no evidence published"},
		{"CONTRADICTED judged, now partly proven", ajContradicted, ajPartial + `,"to_judge":false`, "CONTRADICTED", "not sent: a partly proven claim"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			e.evidencedC3(t)
			e.setVerdicts(t, ajEvidenced, ajNoEvidence, tc.first)
			e.step(t)
			first, _ := e.judge(t)
			e.setVerdicts(t, ajEvidenced, ajNoEvidence, tc.then)
			c3, totals := e.reportOnly(t)
			if strings.Contains(c3, "| judge.supports | SUPPORTED |") {
				t.Fatalf("the old answer stands under the new verdict:\n%s", c3)
			}
			if !strings.Contains(c3, "| judge.supports | earlier answer | answered when the verdict was "+tc.earlier+": SUPPORTED, ") || !strings.Contains(c3, first.Link) {
				t.Fatalf("the old answer is not shown as an earlier one:\n%s", c3)
			}
			if !strings.Contains(c3, "| judge.supports | not sent | "+tc.now) {
				t.Fatalf("the report does not say %q:\n%s", tc.now, c3)
			}
			if !strings.Contains(totals, "witness, judge.supports: SUPPORTED 1\n") || !strings.Contains(totals, "earlier answers: 1 (") || !strings.Contains(totals, "judged claims 22,") {
				t.Fatalf("the totals:\n%s", totals)
			}
		})
	}
}

// changeWords gives C-003 other words, as a new listing under the same id does.
func (e *awEnv) changeWords(t *testing.T) {
	t.Helper()
	p := filepath.Join(e.run, "claims.jsonl")
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(readFile(t, p), "There is no free trial.", "There is a paid trial.")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAuditReportAloneNeverPairsAnAnswerWithOtherWords(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	e.changeWords(t)
	c3, totals := e.reportOnly(t)
	if strings.Contains(c3, "SUPPORTED |") || strings.Count(c3, "| earlier answer | answered for other words: ") != 2 ||
		strings.Count(c3, "| not sent | "+notAskedYet) != 2 {
		t.Fatalf("C-003 in the report:\n%s", c3)
	}
	for _, want := range []string{"witness, judge.supports: SUPPORTED 1\n", "witness, quote.in-source: SUPPORTED 3\n", "earlier answers: 2 ("} {
		if !strings.Contains(totals, want) {
			t.Fatalf("the totals lack %q:\n%s", want, totals)
		}
	}
	// withdrawn as well: the old words' records stay earlier ones, nothing is owed, and a witness step says the same
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, `"verdict":"CONTRADICTED","withdrawn":true,"to_judge":false`)
	for _, step := range []bool{false, true} {
		if step {
			checks := len(f.checksOf(""))
			e.step(t)
			if len(f.checksOf("")) != checks {
				t.Fatal("a withdrawn claim was sent")
			}
		}
		c3, _ = e.reportOnly(t)
		if strings.Contains(c3, "SUPPORTED |") || strings.Count(c3, "| earlier answer | answered for other words: ") != 2 ||
			strings.Contains(c3, notAskedYet) || !strings.Contains(c3, "not sent: the claim is withdrawn") {
			t.Fatalf("withdrawn (witness step %v):\n%s", step, c3)
		}
	}
	for _, l := range e.lines(t) {
		if l.ClaimID == "C-003" && l.answered() && l.Superseded != "answered for other words" {
			t.Fatalf("the witness step left it current: %+v", l)
		}
	}
}

// The verdict flips back after a new witness step, and only the report is made: the first answer is the current one.
func TestAuditReportAloneFollowsAVerdictThatFlipsBack(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.evidencedC3(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	e.step(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	e.step(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	c3, totals := e.reportOnly(t)
	if !strings.Contains(c3, "| judge.supports | SUPPORTED | judged-contradicted: ") ||
		!strings.Contains(c3, "| judge.supports | earlier answer | answered when the verdict was EVIDENCED: SUPPORTED, judged-supports: ") ||
		!strings.Contains(totals, "witness, judge.supports: SUPPORTED 2\n") || strings.Contains(c3, notAskedYet) {
		t.Fatalf("%s\n%s", c3, totals)
	}
}

// What the witness step could not get answered keeps its own reason, while the question is the same; a reason that holds no
// more is not shown.
func TestAuditReportAloneShowsTheReasonThatHoldsNow(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.evidencedC3(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	e.step(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	f.refuse = func(n int, c awCall) (int, string) { return 402, "insufficient_credits" }
	e.witness(t)
	if c3, _ := e.reportOnly(t); !strings.Contains(c3, "| judge.supports | not answered | not answered: ") || strings.Contains(c3, notAskedYet) {
		t.Fatalf("the refusal is not shown:\n%s", c3)
	}
	// the ruling is taken back: the refused question is nobody's any more
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajContradicted)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "not answered") || !strings.Contains(c3, "| judge.supports | SUPPORTED | judged-contradicted: ") {
		t.Fatalf("after the ruling is taken back:\n%s", c3)
	}
	// refused under EVIDENCED, then the words change: that refusal was about other words
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	e.changeWords(t)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "| not answered | ") || !strings.Contains(c3, "| judge.supports | not sent | "+notAskedYet) {
		t.Fatalf("after the words changed:\n%s", c3)
	}

	// never judged for want of evidence, then ruled EVIDENCED: the old reason would be false
	f = &awFake{}
	e = awStart(t, f, true, true)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajNoEvidence)
	e.step(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajRuledEvidenced)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "no evidence published") || !strings.Contains(c3, "| judge.supports | not sent | "+notAskedYet) {
		t.Fatalf("after the ruling:\n%s", c3)
	}
	// and the other way: refused once, now not for the judge
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajLow+`,"to_judge":false`)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "no evidence published") || !strings.Contains(c3, "| judge.supports | not sent | not sent: a low-confidence contradiction") {
		t.Fatalf("a low contradiction:\n%s", c3)
	}
}

// A withdrawn claim keeps the answers to what it said: they are not earlier answers, and nothing is asked for it.
func TestAuditReportAloneKeepsAWithdrawnClaimsAnswers(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, `"verdict":"CONTRADICTED","withdrawn":true,"to_judge":false`)
	c3, totals := e.reportOnly(t)
	if strings.Count(c3, "SUPPORTED |") != 2 || strings.Contains(c3, "earlier answer") || strings.Contains(c3, "not sent") || strings.Contains(totals, "earlier answers") ||
		!strings.Contains(c3, "- argus verdict: CONTRADICTED (withdrawn)\n") {
		t.Fatalf("%s\n%s", c3, totals)
	}
}

// An answer for a claim the run does not hold, or a fragment its words do not have, is never counted as one of this run's.
func TestAuditReportAloneCountsNoAnswerThatIsNobodys(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	e.step(t)
	_, before := e.report(t)
	s := readFile(t, filepath.Join(e.run, "witness.jsonl"))
	s += `{"claim_id":"C-099","method":"judge.supports","assertion":true,"outcome":"SUPPORTED","record_id":"` + awID("a") + `","credits":0}` + "\n"
	s += `{"claim_id":"C-003","method":"quote.in-source","fragment":2,"assertion":true,"outcome":"SUPPORTED","record_id":"` + awID("b") + `","credits":0}` + "\n"
	if err := os.WriteFile(filepath.Join(e.run, "witness.jsonl"), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	c3, totals := e.reportOnly(t)
	if !strings.Contains(totals, "earlier answers: 2 (") || !strings.Contains(c3, "| quote.in-source | earlier answer | answered for other words: NOT COUNTED, the run has no copy of its signed record") {
		t.Fatalf("%s\n%s", c3, totals)
	}
	for _, l := range strings.Split(before, "\n") {
		if strings.HasPrefix(l, "- witness, ") && !strings.Contains(totals, l+"\n") {
			t.Fatalf("%q is not in the totals any more:\n%s", l, totals)
		}
	}
}

// What the report says of a question that has no answer on file.
func TestAuditReportSettleLinesWithoutAnAnswer(t *testing.T) {
	c := auditClaim{ID: "C-003", Claim: "There is no free trial."}
	const refused = "not answered: HTTP 402"
	for _, tc := range []struct {
		name  string
		v     auditVerdictRow
		lines []witnessLine
		judge string
		quote string // "": no line
	}{
		{"no verdict", auditVerdictRow{}, nil, "not sent: the claim has no verdict", notAskedYet},
		{"nothing was asked", auditVerdictRow{Verdict: "EVIDENCED"}, nil, notAskedYet, notAskedYet},
		{"withdrawn before anything was asked", auditVerdictRow{Verdict: "EVIDENCED", Withdrawn: true}, nil, "not sent: the claim is withdrawn", ""},
		{"withdrawn after a refusal", auditVerdictRow{Verdict: "EVIDENCED", Withdrawn: true},
			[]witnessLine{{ClaimID: "C-003", Method: "quote.in-source", Fragment: 1, Assertion: true, Text: c.Claim, Note: refused}}, "not sent: the claim is withdrawn", ""},
		{"refused under this verdict", auditVerdictRow{Verdict: "CONTRADICTED"},
			[]witnessLine{{ClaimID: "C-003", Method: "judge.supports", Text: c.Claim, Note: refused}}, refused, notAskedYet},
		{"refused under the other verdict", auditVerdictRow{Verdict: "CONTRADICTED"},
			[]witnessLine{{ClaimID: "C-003", Method: "judge.supports", Assertion: true, Text: c.Claim, Note: refused}}, notAskedYet, notAskedYet},
		{"refused for other words", auditVerdictRow{Verdict: "CONTRADICTED"},
			[]witnessLine{{ClaimID: "C-003", Method: "judge.supports", Text: "x", Note: refused}}, notAskedYet, notAskedYet},
	} {
		var judge, quote string
		for _, l := range settleLines([]auditClaim{c}, map[string]auditVerdictRow{"C-003": tc.v}, tc.lines, nil) {
			if l.Method == "judge.supports" {
				judge += l.Note
			} else {
				quote += l.Note
			}
		}
		if judge != tc.judge || quote != tc.quote {
			t.Errorf("%s: judge %q, quote %q; want %q, %q", tc.name, judge, quote, tc.judge, tc.quote)
		}
	}
}
