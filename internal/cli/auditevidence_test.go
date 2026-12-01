// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const otherEvidence = "| judge.supports | earlier answer | answered for other evidence: SUPPORTED, "

func (e *awEnv) write(t *testing.T, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.run, filepath.FromSlash(name)), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// disproveC3 replaces what the disprove pass cites for C-003.
func (e *awEnv) disproveC3(t *testing.T, refs string) {
	t.Helper()
	rows := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(e.run, "disprove.jsonl"))), "\n")
	rows[2] = `{"id":"C-003","contradiction":"yes","confidence":"high","refs":[` + refs + `],"sides":[],"note":"x"}`
	e.write(t, "disprove.jsonl", strings.Join(rows, "\n")+"\n")
}

const (
	refIndex   = `{"ref":"sources/example.com-index.html#L5","quote":"free of charge"}`
	refPricing = `{"ref":"sources/example.com-pricing.html#L3","quote":"There is a free trial for 14 days."}`
)

// The evidence list changes under the same verdict: the claim is asked again, and the first answer stays listed. The report
// alone says so before the witness step runs.
func TestAuditWitnessAnAnswerToOtherEvidenceIsAnEarlierAnswer(t *testing.T) {
	f := &awFake{keepCredits: 1, shareCred: 2, byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	if len(first.Evidence) != 64 {
		t.Fatalf("no fingerprint on the line: %+v", first)
	}
	both := readFile(t, filepath.Join(e.run, "disprove.jsonl"))
	e.disproveC3(t, refIndex)
	c3, totals := e.reportOnly(t)
	if !strings.Contains(c3, otherEvidence) || !strings.Contains(c3, first.Link) || !strings.Contains(c3, notAskedYet) ||
		!strings.Contains(totals, "earlier answers: 1 (") || !strings.Contains(totals, "judge.supports: SUPPORTED 1\n") {
		t.Fatalf("the report alone:\n%s\n%s", c3, totals)
	}
	if n := e.step(t); n != 1 {
		t.Fatalf("%d new judge calls, want 1", n)
	}
	if !strings.Contains(e.stdout.String(), "1 judged claim(s)") {
		t.Fatalf("not in the estimate:\n%s", e.stdout.String())
	}
	now, earlier := e.judge(t)
	if now.RecordID == first.RecordID || now.Evidence == first.Evidence || len(earlier) != 1 || earlier[0].RecordID != first.RecordID ||
		earlier[0].Superseded != "answered for other evidence" || earlier[0].spent() != first.spent() {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	c3, totals = e.reportOnly(t)
	if strings.Count(c3, otherEvidence) != 1 || strings.Contains(c3, notAskedYet) || !strings.Contains(totals, "judge.supports: SUPPORTED 2\n") {
		t.Fatalf("the report after the step:\n%s\n%s", c3, totals)
	}
	if n := e.step(t); n != 0 {
		t.Fatalf("a rerun asked %d", n)
	}
	// the evidence is put back: the first answer is the current one again, with nothing sent
	e.write(t, "disprove.jsonl", both)
	if c3, _ := e.reportOnly(t); !strings.Contains(c3, first.Link) || strings.Contains(c3, notAskedYet) || strings.Count(c3, otherEvidence) != 1 {
		t.Fatalf("the report after the evidence is put back:\n%s", c3)
	}
	if n := e.step(t); n != 0 {
		t.Fatalf("the evidence put back asked %d", n)
	}
	if back, earlier := e.judge(t); back.RecordID != first.RecordID || len(earlier) != 1 || earlier[0].RecordID != now.RecordID {
		t.Fatalf("current %+v, earlier %+v", back, earlier)
	}
}

// The refs are the same, the words at the place they cite are not.
func TestAuditWitnessChangedCitedLinesAreOtherEvidence(t *testing.T) {
	e := awStart(t, &awFake{byEvidence: true}, true, true)
	e.disproveC3(t, refPricing)
	e.step(t)
	first, _ := e.judge(t)
	p := "corpus/example.com-pricing.html.txt"
	s := readFile(t, filepath.Join(e.run, filepath.FromSlash(p)))
	lines := strings.Split(s, "\n")
	lines[0] += " (a line nothing cites)"
	e.write(t, p, strings.Join(lines, "\n"))
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "earlier answer") {
		t.Fatalf("a line nothing cites changed the judgement:\n%s", c3)
	}
	lines[2] += " Changed."
	e.write(t, p, strings.Join(lines, "\n"))
	if c3, _ := e.reportOnly(t); !strings.Contains(c3, otherEvidence) || !strings.Contains(c3, first.Link) {
		t.Fatalf("the changed line:\n%s", c3)
	}
}

// Lines of an earlier version hold no fingerprint: they are taken by assertion and words, and nothing is sent again.
func TestAuditWitnessALineWithNoFingerprintIsStillTheAnswer(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	s := readFile(t, filepath.Join(e.run, "witness.jsonl"))
	bare := regexp.MustCompile(`,"evidence":"[0-9a-f]+"`).ReplaceAllString(s, "")
	if bare == s {
		t.Fatal("no fingerprint to take out")
	}
	e.write(t, "witness.jsonl", bare)
	e.disproveC3(t, refIndex)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "earlier answer") || strings.Contains(c3, notAskedYet) {
		t.Fatalf("the report:\n%s", c3)
	}
	if n := e.step(t); n != 0 {
		t.Fatalf("%d sent", n)
	}
}

// Another answer to the same claim, about other evidence, is not swallowed by the one that has none recorded, and stays listed.
func TestAuditWitnessTheEvidenceOfAClaimWithNoVerdictIsNotCompared(t *testing.T) {
	e := awStart(t, &awFake{byEvidence: true}, true, true)
	e.step(t)
	e.disproveC3(t, refIndex)
	e.setVerdicts(t, ajEvidenced, ajNoEvidence, ajNoEvidence)
	c3, _ := e.reportOnly(t)
	if !strings.Contains(c3, "| judge.supports | earlier answer | answered when the verdict was CONTRADICTED: ") {
		t.Fatalf("%s", c3)
	}
}

// The run's saved pages are gone: what was sent cannot be compared, so the answer is not shown as the current one.
func TestAuditReportAloneOfARunItCannotReadPairsNothing(t *testing.T) {
	e := awStart(t, &awFake{byEvidence: true}, true, true)
	e.step(t)
	first, _ := e.judge(t)
	if err := os.RemoveAll(filepath.Join(e.run, "corpus")); err != nil {
		t.Fatal(err)
	}
	c3, _ := e.reportOnly(t)
	if strings.Contains(c3, "| judge.supports | SUPPORTED |") || !strings.Contains(c3, first.Link) ||
		!strings.Contains(c3, "| judge.supports | earlier answer | the run's saved pages cannot be read now") || !strings.Contains(c3, notAskedYet) {
		t.Fatalf("%s", c3)
	}
}

// The file lost the page's line (or its check was refused), so the plan cannot tell what a judgement would send. Once the page
// is observed again it can: the answer is the answer, and nothing is sent or listed twice.
func TestAuditWitnessAnAnswerThePlanCouldNotMatchIsUsedWhenItCan(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	var kept []string
	for _, row := range strings.Split(strings.TrimSpace(readFile(t, filepath.Join(e.run, "witness.jsonl"))), "\n") {
		var l witnessLine
		if err := json.Unmarshal([]byte(row), &l); err != nil {
			t.Fatal(err)
		}
		if l.Method != "match.text" {
			kept = append(kept, row)
		}
	}
	e.write(t, "witness.jsonl", strings.Join(kept, "\n")+"\n")
	if n := e.step(t); n != 0 {
		t.Fatalf("%d judge calls", n)
	}
	now, earlier := e.judge(t)
	if now.RecordID != first.RecordID || now.Link != first.Link || now.Superseded != "" || len(earlier) != 0 {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	keeps, shares := f.count("claim_keep"), f.count("claim_share_create")
	// the same, and the run's copy of the signed record is gone: sent again, the witness replays the record, and it is one line
	e.write(t, "witness.jsonl", strings.Join(kept, "\n")+"\n")
	if err := os.Remove(filepath.Join(e.run, "records", first.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	if n := e.step(t); n != 1 {
		t.Fatalf("%d judge calls, want the replay", n)
	}
	if k, s := f.count("claim_keep")-keeps, f.count("claim_share_create")-shares; k != 2 || s != 2 {
		t.Fatalf("%d keeps and %d shares, want only the two pages'", k, s)
	}
	now, earlier = e.judge(t)
	if now.RecordID != first.RecordID || now.Link != first.Link || now.spent() != first.spent() || len(earlier) != 0 ||
		!fileExists(filepath.Join(e.run, "records", first.RecordID+".json")) {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
}

// A page is sent again only for the run's missing copy of its record, and the call is refused: the answer stays in the file,
// the judgement that cites its observation stays the current one, and the rerun after that finishes.
func TestAuditWitnessARefusedReplayTakesNoAnswerOut(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	page := lineFor(e.lines(t), "", "match.text", 0)
	rec := filepath.Join(e.run, "records", page.RecordID+".json")
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{500, 402} {
		f.refuse = func(int, awCall) (int, string) { return status, "x" }
		if code := e.witness(t); code != 1 {
			t.Fatalf("%d: exit %d", status, code)
		}
		l := lineFor(e.lines(t), "", "match.text", 0)
		if l.RecordID != page.RecordID || l.Link != page.Link || l.ObservationIDs[0] != page.ObservationIDs[0] ||
			!strings.HasPrefix(l.Note, "answered, no copy of the record kept here: not answered: ") {
			t.Fatalf("%d: the page line: %+v", status, l)
		}
		if c3, _ := e.reportOnly(t); strings.Contains(c3, "earlier answer") || strings.Contains(c3, notAskedYet) || !strings.Contains(c3, first.Link) {
			t.Fatalf("%d: the report:\n%s", status, c3)
		}
	}
	f.refuse = nil
	if n := e.step(t); n != 0 || !fileExists(rec) {
		t.Fatalf("%d judge calls; the copy is there: %v", n, fileExists(rec))
	}
	if l := lineFor(e.lines(t), "", "match.text", 0); l.Note != "" || l.Link != page.Link {
		t.Fatalf("%+v", l)
	}
}

// The answer was not kept and the plan could not match it: it is sent again, kept, and is one line.
func TestAuditWitnessAnUnkeptAnswerThePlanCouldNotMatchIsOneLine(t *testing.T) {
	f := &awFake{byEvidence: true, keepCredits: 1}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	var rows []string
	for _, l := range e.lines(t) {
		if l.Method == "match.text" {
			continue
		}
		if l.ClaimID == "C-003" && l.Method == "judge.supports" {
			l.Note, l.Link, l.KeepCredits = "answered, not kept: x", "", 0
		}
		b, _ := json.Marshal(l)
		rows = append(rows, string(b))
	}
	e.write(t, "witness.jsonl", strings.Join(rows, "\n")+"\n")
	if n := e.step(t); n != 1 {
		t.Fatalf("%d judge calls, want the resend", n)
	}
	now, earlier := e.judge(t)
	if now.RecordID != first.RecordID || now.Note != "" || now.KeepCredits != 1 || now.Link == "" || len(earlier) != 0 {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
}

// A judgement that was refused keeps its reason only while it would be sent with the same evidence.
func TestAuditReportAloneDropsARefusalOfOtherEvidence(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	f.refuse = func(n int, c awCall) (int, string) {
		if c.Method == "judge.supports" && c.Assertion == false {
			return 500, "x"
		}
		return 0, ""
	}
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if c3, _ := e.reportOnly(t); !strings.Contains(c3, "| judge.supports | not answered | not answered: ") {
		t.Fatalf("the refusal:\n%s", c3)
	}
	e.disproveC3(t, refIndex)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "| not answered | ") || !strings.Contains(c3, notAskedYet) {
		t.Fatalf("other evidence:\n%s", c3)
	}
}

// An answer found right before sending is this claim's own, for this evidence, never another claim's with the same words.
func TestAuditWitnessReuseTakesOnlyThisClaimsAnswer(t *testing.T) {
	dir := t.TempDir()
	line := func(claim, evidence string) *witnessLine {
		return &witnessLine{ClaimID: claim, Method: "judge.supports", Assertion: true, Text: "w", Outcome: "SUPPORTED", RecordID: claim + evidence, Evidence: evidence}
	}
	for _, tc := range []struct {
		name string
		old  *witnessLine
		want bool
	}{
		{"its own", line("C-001", "e1"), true},
		{"another claim's", line("C-002", "e1"), false},
		{"its own, other evidence", line("C-001", "e2"), false},
	} {
		l := &witnessLine{ClaimID: "C-001", Method: "judge.supports", Assertion: true, Text: "w", Evidence: "e1"}
		a := &witnessSession{r: &auditRunData{dir: dir}, lines: []*witnessLine{l, tc.old}, prev: map[string]witnessLine{}}
		a.reuse(l)
		_, found := a.prev[l.key()]
		if found != tc.want || len(a.lines) == 1 != tc.want {
			t.Errorf("%s: found %v, %d lines", tc.name, found, len(a.lines))
		}
	}
}
