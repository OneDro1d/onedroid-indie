// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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

// rewrite keeps the lines f returns true for, as f leaves them.
func (e *awEnv) rewrite(t *testing.T, f func(*witnessLine) bool) {
	t.Helper()
	var rows []string
	for _, l := range e.lines(t) {
		if f(&l) {
			b, _ := json.Marshal(l)
			rows = append(rows, string(b))
		}
	}
	e.write(t, "witness.jsonl", strings.Join(rows, "\n")+"\n")
}

func refuseMethod(method string) func(int, awCall) (int, string) {
	return func(_ int, c awCall) (int, string) {
		if c.Method == method {
			return 500, "x"
		}
		return 0, ""
	}
}

// An answer that was not kept is sent again and the call is refused: it stays, with its note and its credits, whether the plan
// matched it or only the look right before sending did. The rerun after that keeps it, and what it cost is said once.
func TestAuditWitnessARefusedResendOfAnUnkeptAnswerKeepsIt(t *testing.T) {
	for _, pageGone := range []bool{false, true} {
		f := &awFake{byEvidence: true, keepCredits: 1, replayFree: map[string]bool{}}
		e := awStart(t, f, true, true)
		e.step(t)
		first, _ := e.judge(t)
		e.rewrite(t, func(l *witnessLine) bool {
			if l.ClaimID == "C-003" && l.Method == "judge.supports" {
				l.Note, l.Link, l.KeepCredits = "answered, not kept: x", "", 0
			}
			return !(pageGone && l.Method == "match.text")
		})
		f.refuse = refuseMethod("judge.supports")
		if code := e.witness(t); code != 1 {
			t.Fatalf("page gone %v: exit %d", pageGone, code)
		}
		l, earlier := e.judge(t)
		if l.RecordID != first.RecordID || l.Outcome != first.Outcome || l.Credits != 11 || l.Note != "answered, not kept: x" || l.Superseded != "" || len(earlier) != 0 {
			t.Fatalf("page gone %v: current %+v, earlier %+v", pageGone, l, earlier)
		}
		if c3, totals := e.reportOnly(t); !strings.Contains(c3, "[answered, not kept: x]") || !strings.Contains(totals, "judged claims 22,") {
			t.Fatalf("page gone %v:\n%s\n%s", pageGone, c3, totals)
		}
		f.refuse = nil
		if n := e.step(t); n != 1 {
			t.Fatalf("page gone %v: %d judge calls", pageGone, n)
		}
		l, earlier = e.judge(t)
		if l.RecordID != first.RecordID || l.Note != "" || l.Link == "" || l.Credits != 11 || l.KeepCredits != 1 || len(earlier) != 0 {
			t.Fatalf("page gone %v, kept: %+v, earlier %+v", pageGone, l, earlier)
		}
	}
}

// The page is observed on the second step: the judgement sent with the saved lines is an earlier answer in that step, not one
// later, and the estimate and the ceiling count the call it may cost.
func TestAuditWitnessAJudgementIsDecidedAfterThePagesAreObserved(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	f.refuse = refuseMethod("match.text")
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	first, _ := e.judge(t)
	if !first.answered() {
		t.Fatalf("%+v", first)
	}
	f.refuse = nil
	set := readFile(t, filepath.Join(e.runs, "a-fixture.onedroid.json"))
	var s auditSettings
	if err := json.Unmarshal([]byte(set), &s); err != nil {
		t.Fatal(err)
	}
	low := s
	low.MaxCredits = 10
	e.setSettings(t, low)
	before := len(f.checksOf(""))
	if code := e.witness(t); code != 2 || len(f.checksOf("")) != before {
		t.Fatalf("over the ceiling: exit %d, %d calls", code, len(f.checksOf(""))-before)
	}
	e.setSettings(t, s)
	if n := e.step(t); n != 1 {
		t.Fatalf("%d judge calls, want the 1 whose evidence changed", n)
	}
	for _, want := range []string{"estimate: at most 0 quote check(s) x 1 + 1 judged claim(s)", "1 of these judged claim(s) have an answer"} {
		if !strings.Contains(e.stdout.String(), want) {
			t.Fatalf("no %q in:\n%s", want, e.stdout.String())
		}
	}
	now, earlier := e.judge(t)
	if now.RecordID == first.RecordID || len(earlier) != 1 || earlier[0].RecordID != first.RecordID || earlier[0].Superseded != otherEvidenceAsked {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	if c3, _ := e.reportOnly(t); strings.Contains(c3, notAskedYet) || strings.Count(c3, otherEvidence) != 1 {
		t.Fatalf("the report right after the step:\n%s", c3)
	}
	if n := e.step(t); n != 0 || strings.Contains(e.stdout.String(), "at most 0 quote") {
		t.Fatalf("the step after that: %d calls\n%s", n, e.stdout.String())
	}
	// only the run's copy of a page's record is missing: the page is sent again, so the judgement that cites it is counted, and
	// the witness's replay gives the same observation, so it is not asked
	page := lineFor(e.lines(t), "", "match.text", 0)
	if err := os.Remove(filepath.Join(e.run, "records", page.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	if n := e.step(t); n != 0 || !strings.Contains(e.stdout.String(), "estimate: at most 0 quote check(s) x 1 + 1 judged claim(s)") {
		t.Fatalf("%d calls\n%s", n, e.stdout.String())
	}
}

// A page is sent again (the run has no copy of its record, or it was not kept) and the witness makes a new record with another
// observation: a judgement that cites it is asked again, so the estimate and the ceiling count it before anything is sent.
func TestAuditWitnessTheCeilingHoldsWhenAResentPageIsANewRecord(t *testing.T) {
	for _, method := range []string{"match.text", "page.live"} {
		for _, how := range []string{"no copy", "not kept"} {
			t.Run(method+" "+how, func(t *testing.T) {
				f := &awFake{byEvidence: true}
				e := awStart(t, f, true, true)
				if method == "page.live" {
					e.disproveC3(t, `{"ref":"https://example.com/changelog#200","quote":"x"}`)
				}
				e.step(t)
				var s auditSettings
				if err := json.Unmarshal([]byte(readFile(t, filepath.Join(e.runs, "a-fixture.onedroid.json"))), &s); err != nil {
					t.Fatal(err)
				}
				high := s
				s.MaxCredits = 10
				e.setSettings(t, s)
				e.rewrite(t, func(l *witnessLine) bool {
					if l.Method == method && how == "not kept" {
						l.Note = "answered, not kept: x"
					}
					if l.Method == method && how == "no copy" {
						if err := os.Remove(filepath.Join(e.run, "records", l.RecordID+".json")); err != nil {
							t.Fatal(err)
						}
					}
					return true
				})
				f.salt, f.newObs = "again", "again"
				before := len(f.checksOf(""))
				if code := e.witness(t); code != 2 || len(f.checksOf("")) != before {
					t.Fatalf("over the ceiling: exit %d, %d calls\n%s", code, len(f.checksOf(""))-before, e.stdout.String())
				}
				// with room for it the judgement is asked again, and no more of them than the estimate said
				e.setSettings(t, high)
				n := e.step(t)
				m := regexp.MustCompile(`estimate: at most 0 quote check\(s\) x 1 \+ (\d+) judged claim\(s\) x 12`).FindStringSubmatch(e.stdout.String())
				if n == 0 || m == nil {
					t.Fatalf("%d judge calls\n%s", n, e.stdout.String())
				}
				if most, _ := strconv.Atoi(m[1]); n > most {
					t.Fatalf("%d judge calls, the estimate said at most %d", n, most)
				}
				if _, earlier := e.judge(t); len(earlier) != 1 || earlier[0].Superseded != otherEvidenceAsked {
					t.Fatalf("earlier %+v", earlier)
				}
			})
		}
	}
}

// The order the places are cited in is not evidence.
func TestAuditWitnessTheSamePlacesInAnotherOrderAreTheSameEvidence(t *testing.T) {
	e := awStart(t, &awFake{byEvidence: true}, true, true)
	e.disproveC3(t, refIndex+","+refPricing)
	e.step(t)
	first, _ := e.judge(t)
	e.disproveC3(t, refPricing+","+refIndex)
	if c3, _ := e.reportOnly(t); strings.Contains(c3, "earlier answer") || strings.Contains(c3, notAskedYet) {
		t.Fatalf("%s", c3)
	}
	if n := e.step(t); n != 0 {
		t.Fatalf("%d calls", n)
	}
	if l, earlier := e.judge(t); l.RecordID != first.RecordID || len(earlier) != 0 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
}

// A step that is stopped between its first save and the resend of an answer leaves that answer in the file.
func TestAuditWitnessASaveBeforeTheResendKeepsTheAnswer(t *testing.T) {
	old := witnessLine{ClaimID: "C-001", Method: "judge.supports", Assertion: true, Text: "w", Outcome: "NOT_SUPPORTED", RecordID: "r", Credits: 11}
	l := &witnessLine{ClaimID: "C-001", Method: "judge.supports", Assertion: true, Text: "w"}
	earlier := old
	earlier.RecordID, earlier.Superseded = "e", otherEvidenceAsked
	a := &witnessSession{r: &auditRunData{dir: t.TempDir()}, lines: []*witnessLine{l, &earlier}, prev: map[string]witnessLine{l.key(): old}}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	ls, err := readJSONL[witnessLine](filepath.Join(a.r.dir, "witness.jsonl"))
	if err != nil || len(ls) != 2 || ls[0].RecordID != "r" || ls[0].Credits != 11 || ls[1].RecordID != "e" {
		t.Fatalf("%v %+v", err, ls)
	}
	if l.answered() {
		t.Fatal("the planned line was changed")
	}
	l.Outcome, l.RecordID = "SUPPORTED", "new"
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if ls, _ = readJSONL[witnessLine](filepath.Join(a.r.dir, "witness.jsonl")); ls[0].RecordID != "new" {
		t.Fatalf("%+v", ls)
	}
}

// The witness makes a new record where a replay was expected: both answers are listed, the new one is the current one, and a
// page's earlier answer is no observation a judgement can cite.
func TestAuditWitnessAResendThatMakesANewRecordListsBoth(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	page := lineFor(e.lines(t), "", "match.text", 0)
	for _, id := range []string{first.RecordID, page.RecordID} {
		if err := os.Remove(filepath.Join(e.run, "records", id+".json")); err != nil {
			t.Fatal(err)
		}
	}
	f.salt, f.byEvidence = "again", true
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.stdout.String())
	}
	now, earlier := e.judge(t)
	if now.RecordID == first.RecordID || len(earlier) != 1 || earlier[0].RecordID != first.RecordID || earlier[0].Superseded != newRecordMade ||
		earlier[0].spent() != first.spent() || now.Superseded != "" || now.Link == "" || now.Link == first.Link {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
	var pages []witnessLine
	for _, l := range e.lines(t) {
		if l.Method == "match.text" && l.Page == page.Page {
			pages = append(pages, l)
		}
	}
	if len(pages) != 2 || pages[0].Superseded != "" || pages[1].RecordID != page.RecordID || pages[1].Superseded != newRecordMade {
		t.Fatalf("%+v", pages)
	}
	e.reportOnly(t)
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	if strings.Count(md, "| earlier answer | "+newRecordMade+": NOT COUNTED, the run has no copy of its signed record") != 2 {
		t.Fatalf("%s", md)
	}
	if n := e.step(t); n != 0 {
		t.Fatalf("a rerun asked %d", n)
	}
	if l, earlier := e.judge(t); l.RecordID != now.RecordID || len(earlier) != 1 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
	// an earlier answer of a page, with another observation, is not what a judgement would cite
	e.rewrite(t, func(l *witnessLine) bool {
		if l.Method == "match.text" && l.Superseded != "" {
			l.ObservationIDs = []string{"obs-other"}
		}
		return true
	})
	if c3, _ := e.reportOnly(t); strings.Contains(c3, notAskedYet) || !strings.Contains(c3, now.Link) {
		t.Fatalf("%s", c3)
	}
}

// settleJudge, case by case.
func TestAuditWitnessSettleJudge(t *testing.T) {
	q := witnessLine{ClaimID: "C-001", Method: "judge.supports", Assertion: true, Text: "w"}
	ans := func(id, evidence, note string) witnessLine {
		l := q
		l.Outcome, l.RecordID, l.Evidence, l.Note = "SUPPORTED", id, evidence, note
		return l
	}
	for _, tc := range []struct {
		name    string
		line    witnessLine
		prev    *witnessLine
		changed bool
		answer  string // the record id of the line, "" for one that is to be sent
		earlier string // the record id of the one earlier answer, "" for none
		again   bool   // prev still holds an answer
	}{
		{"answered for this", ans("a", "now", ""), nil, false, "a", "", false},
		{"answered by an earlier version", ans("a", "", ""), nil, false, "a", "", false},
		{"answered for other evidence", ans("a", "old", ""), nil, true, "", "a", false},
		{"to be sent", q, nil, true, "", "", false},
		{"sent again, for this", q, ptr(ans("a", "now", "answered, not kept: x")), true, "", "", true},
		{"sent again, an earlier version's", q, ptr(ans("a", "", "answered, not kept: x")), true, "", "", true},
		{"sent again, for other evidence", q, ptr(ans("a", "old", "answered, not kept: x")), true, "", "a", false},
	} {
		l := tc.line
		a := &witnessSession{r: &auditRunData{dir: t.TempDir()}, lines: []*witnessLine{&l}, prev: map[string]witnessLine{}}
		if tc.prev != nil {
			a.prev[l.key()] = *tc.prev
		}
		changed := a.settleJudge(&l, q, "now")
		earlier := ""
		for _, o := range a.lines[1:] {
			earlier += o.RecordID
			if o.Superseded != otherEvidenceAsked {
				t.Errorf("%s: %+v", tc.name, o)
			}
		}
		_, again := a.prev[l.key()]
		if changed != tc.changed || l.RecordID != tc.answer || earlier != tc.earlier || again != tc.again || a.lines[0] != &l {
			t.Errorf("%s: changed %v, line %+v, earlier %q, again %v", tc.name, changed, l, earlier, again)
		}
		if !l.answered() && l.Evidence != "now" {
			t.Errorf("%s: the line to be sent has no fingerprint: %+v", tc.name, l)
		}
	}
}

func ptr(l witnessLine) *witnessLine { return &l }

// An answer of a claim the run does not hold says so.
func TestAuditReportSaysAClaimIsNotInTheRun(t *testing.T) {
	c := auditClaim{ID: "C-001", Claim: "w"}
	for id, want := range map[string]string{"C-099": claimNotHeld, "C-001": "answered for other words"} {
		l := witnessLine{ClaimID: id, Method: "quote.in-source", Fragment: 9, Assertion: true, Outcome: "SUPPORTED", RecordID: "r"}
		got := ""
		for _, o := range settleLines([]auditClaim{c}, map[string]auditVerdictRow{"C-001": {Verdict: "EVIDENCED"}}, []witnessLine{l}, nil) {
			if o.RecordID == "r" {
				got = o.Superseded
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

// A record that was kept and not shared is sent again for the run's copy: the keep costs nothing the second time, and what it
// cost the first time stays.
func TestAuditWitnessAResendKeepsWhatTheKeepCost(t *testing.T) {
	f := &awFake{byEvidence: true, keepCredits: 3}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	e.rewrite(t, func(l *witnessLine) bool {
		if l.RecordID == first.RecordID {
			l.Note, l.Link, l.ShareCredits = "kept, no share link: x", "", 0
		}
		return true
	})
	if err := os.Remove(filepath.Join(e.run, "records", first.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	f.keepCredits = 0
	if n := e.step(t); n != 1 {
		t.Fatalf("%d judge calls", n)
	}
	if l, earlier := e.judge(t); l.KeepCredits != 3 || l.Credits != first.Credits || l.Link == "" || l.Note != "" || len(earlier) != 0 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
}

// Sent again because the run has no copy of its record, and this time the keep is refused: what the first keep cost stays.
func TestAuditWitnessARefusedSecondKeepKeepsWhatTheFirstCost(t *testing.T) {
	f := &awFake{byEvidence: true, keepCredits: 3}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	e.rewrite(t, func(l *witnessLine) bool {
		if l.RecordID == first.RecordID {
			l.Note, l.Link, l.ShareCredits = "kept, no share link: x", "", 0
		}
		return true
	})
	if err := os.Remove(filepath.Join(e.run, "records", first.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	f.refuseKeep = func(int) bool { return true }
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if l, _ := e.judge(t); l.KeepCredits != 3 || l.kept() || l.RecordID != first.RecordID {
		t.Fatalf("refused: %+v", l)
	}
	f.refuseKeep, f.keepCredits = nil, 0
	e.step(t)
	if l, earlier := e.judge(t); l.KeepCredits != 3 || l.Note != "" || len(earlier) != 0 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
	// a new record that is not kept has cost nothing to keep: the first one's line says what that cost
	if err := os.Remove(filepath.Join(e.run, "records", first.RecordID+".json")); err != nil {
		t.Fatal(err)
	}
	e.rewrite(t, func(l *witnessLine) bool {
		if l.RecordID == first.RecordID {
			l.Note, l.Link = "kept, no share link: x", ""
		}
		return true
	})
	f.salt, f.refuseKeep = "again", func(int) bool { return true }
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if l, earlier := e.judge(t); l.RecordID == first.RecordID || l.KeepCredits != 0 || len(earlier) != 1 || earlier[0].KeepCredits != 3 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
}

// A judgement with no fingerprint is never asked again, so the estimate does not count it.
func TestAuditWitnessTheEstimateCountsNoJudgementOfAnEarlierVersion(t *testing.T) {
	e := awStart(t, &awFake{byEvidence: true}, true, true)
	e.step(t)
	e.rewrite(t, func(l *witnessLine) bool {
		l.Evidence = ""
		return l.Method != "match.text"
	})
	if n := e.step(t); n != 0 || !strings.Contains(e.stdout.String(), "estimate: 0 quote check(s) x 1 + 0 judged claim(s)") {
		t.Fatalf("%d calls\n%s", n, e.stdout.String())
	}
}

// A web page the run did not save is observed for the first time on the second step: the estimate counts the judgement too.
func TestAuditWitnessTheEstimateCountsAWebPageObservedNow(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.disproveC3(t, refIndex+`,{"ref":"https://example.com/changelog#200","quote":"x"}`)
	f.refuse = refuseMethod("page.live")
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	first, _ := e.judge(t)
	if !first.answered() {
		t.Fatalf("%+v", first)
	}
	f.refuse = nil
	e.step(t)
	if !strings.Contains(e.stdout.String(), "2 of these judged claim(s) have an answer") { // C-001 cites it too
		t.Fatalf("%s", e.stdout.String())
	}
	if now, earlier := e.judge(t); now.Evidence == first.Evidence || len(earlier) != 1 || earlier[0].RecordID != first.RecordID {
		t.Fatalf("current %+v, earlier %+v", now, earlier)
	}
}

// An unkept answer of an earlier version, and now no cited place can be sent: nothing is sent, and the answer stays and is said.
func TestAuditWitnessNothingToSendKeepsTheAnswer(t *testing.T) {
	f := &awFake{byEvidence: true}
	e := awStart(t, f, true, true)
	e.step(t)
	first, _ := e.judge(t)
	e.rewrite(t, func(l *witnessLine) bool {
		if l.RecordID == first.RecordID {
			l.Evidence, l.Note = "", "answered, not kept: x"
		}
		return true
	})
	e.disproveC3(t, `{"ref":"elsewhere/a#L1","quote":"x"}`)
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(e.stdout.String(), "C-003 judge.supports: SUPPORTED judged-contradicted") {
		t.Fatalf("%s", e.stdout.String())
	}
	if l, earlier := e.judge(t); l.RecordID != first.RecordID || l.Note != "answered, not kept: x" || len(earlier) != 0 {
		t.Fatalf("%+v, earlier %+v", l, earlier)
	}
}

// trilix, 2 Dec 2026: a web page cited through sources/ whose saved copy match.text did not confirm must not reach the judge as
// the saved lines (an edited copy would). A local file has no live page, so its saved lines still go.
func TestAuditWitnessASavedWebPageNotConfirmedIsNotSentAsLines(t *testing.T) {
	const indexLine = "free of charge"
	sentIndex := func(c awCall) bool {
		for _, ev := range c.Evidence {
			if strings.Contains(string(ev.Bytes), indexLine) || strings.Contains(ev.Name, "example.com-index") {
				return true
			}
		}
		return false
	}
	judgeOf := func(f *awFake, statement string) *awCall {
		for _, c := range f.checksOf("judge.supports") {
			if c.Statement == statement {
				c := c
				return &c
			}
		}
		return nil
	}
	const c3 = "There is no free trial."

	// web page, match.text refused: C-003 cites the index page and its own pricing page. Only the pricing lines go.
	f := &awFake{}
	e := awStart(t, f, true, true)
	f.refuse = refuseMethod("match.text")
	e.witness(t)
	j := judgeOf(f, c3)
	if j == nil || len(j.Evidence) != 1 || j.Evidence[0].Kind != "object" || !strings.HasPrefix(j.Evidence[0].Name, "example.com-pricing.html.txt#L3-L3") || sentIndex(*j) {
		t.Fatalf("C-003 with an unconfirmed web page: %+v", j)
	}

	// web page, match.text refused, and it is the only cited place: nothing is sent and the line and report say why
	f = &awFake{}
	e = awStart(t, f, true, true)
	e.disproveC3(t, refIndex)
	f.refuse = refuseMethod("match.text")
	e.witness(t)
	if j := judgeOf(f, c3); j != nil {
		t.Fatalf("the unconfirmed saved copy was sent: %+v", j)
	}
	const why = "was not confirmed against the live page"
	if l := lineFor(e.lines(t), "C-003", "judge.supports", 0); l == nil || l.Outcome != "" || !strings.Contains(l.Note, why) || !strings.Contains(l.Note, "https://example.com/") {
		t.Fatalf("C-003's line: %+v", l)
	}
	if rep, _ := e.reportOnly(t); !strings.Contains(rep, why) {
		t.Fatalf("the report does not say why:\n%s", rep)
	}

	// a local file: no live page, so the saved window is still sent
	f = &awFake{}
	e = awStart(t, f, true, true)
	e.setSettings(t, auditSettings{Kind: "file"})
	idx := `[{"file":"example.com-index.html","url":"file:///work/draft.md","sha256":"00"},{"file":"example.com-pricing.html","url":null,"sha256":"00"}]`
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
	e.witness(t)
	j = judgeOf(f, c3)
	if j == nil || len(j.Evidence) != 2 || !sentIndex(*j) {
		t.Fatalf("C-003 with a local file: the saved window must still go: %+v", j)
	}
}
