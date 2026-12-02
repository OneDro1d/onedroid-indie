// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// #40: a claim still not shown after its ask-back round must not read EVIDENCED in the report. After its round an
// evidenced claim is shown only when its current judgement is SUPPORTED (a split: every fact's) and the second question
// broke none; otherwise its verdict says why it is unproven, and the totals count it as unproven.

const awEvidenceC1 = `{"id":"C-001","action":"evidence","facts":[],"refs":[` + awRefDay + `,{"ref":"repo/CHANGELOG.md#L1","quote":"# Changelog"}],"wording":null,"note":"Line 1.","missing":"x","at":"t"}` + "\n"

// secondQuestion writes a breaker answer, not red, to every current judgement of the run.
func (e *awEnv) secondQuestion(t *testing.T) {
	t.Helper()
	var b strings.Builder
	for _, l := range e.lines(t) {
		if l.Method != "judge.supports" || !l.answered() || l.Superseded != "" {
			continue
		}
		q := "yes"
		if l.Outcome != "SUPPORTED" {
			q = "missing"
		}
		fmt.Fprintf(&b, `{"id":%q,"question":%q,"record_id":%q,"facts":["a"],"not_shown":null,"note":"","at":"t"}`+"\n", l.ClaimID, q, l.RecordID)
	}
	writeAskback(t, e.run, "breaker.jsonl", b.String())
}

func (e *awEnv) finalReport(t *testing.T) string {
	t.Helper()
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d %s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	return md
}

func finalSection(md, id string) string {
	c, _, _ := strings.Cut(md[strings.Index(md, "### "+id):], "\n### ")
	return c
}

func TestAddedEvidenceStillNotShownIsUnprovenInTheReport(t *testing.T) {
	f := &awFake{byEvidence: true, silent: map[string]bool{"We ship every Friday.": true}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	writeAskback(t, e.run, "revised.jsonl", awEvidenceC1)
	if code := e.witness(t); code != 0 { // the second judgement, still CANNOT_WITNESS
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t)
	md := e.finalReport(t)
	if want := "- argus verdict: UNPROVEN (the added evidence did not show it)\n"; !strings.Contains(finalSection(md, "C-001"), want) {
		t.Errorf("C-001's section lacks %q:\n%s", want, finalSection(md, "C-001"))
	}
	if want := "UNPROVEN (the added evidence did not show it) 1"; !strings.Contains(md, want) {
		t.Errorf("totals lack %q:\n%s", want, md)
	}
	if strings.Contains(md, "EVIDENCED 1") {
		t.Errorf("a claim still not shown is counted EVIDENCED:\n%s", md)
	}
}

// The newest answer is the current one, in Go as in the register (trilix's parity S8 and S9 on #45): with two current
// judgements the later one counts, and with two second-question answers to one record (askback accept appends) the later
// one counts. Either way C-001 here is not shown.
func TestTheNewestJudgementAndSecondAnswerDecideAsInTheRegister(t *testing.T) {
	notShown := "the price"
	ev := map[string]auditVerdictRow{"C-001": {ID: "C-001", Verdict: "EVIDENCED"}}
	rev := map[string]revisedRow{"C-001": {ID: "C-001", Action: "evidence"}}
	judge := func(outcome, rec string) witnessLine {
		return witnessLine{ClaimID: "C-001", Method: "judge.supports", Outcome: outcome, RecordID: rec}
	}
	for name, d := range map[string]*reportData{
		"S8 two current judgements, the later can't tell": {verdicts: ev, revised: rev,
			lines:   []witnessLine{judge("SUPPORTED", "r1"), judge("CANNOT_WITNESS", "r2")},
			breaker: map[string][]breakerRow{"C-001": {{ID: "C-001", Question: "yes", RecordID: "r1"}}}},
		"S9 two answers to one record, the later red": {verdicts: ev, revised: rev,
			lines: []witnessLine{judge("SUPPORTED", "r1")},
			breaker: map[string][]breakerRow{"C-001": {{ID: "C-001", Question: "yes", RecordID: "r1"},
				{ID: "C-001", Question: "yes", RecordID: "r1", NotShown: &notShown}}}},
	} {
		if got, want := verdictOf(d, "C-001"), "UNPROVEN (the added evidence did not show it)"; got != want {
			t.Errorf("%s: verdict %q, want %q", name, got, want)
		}
	}
}

// A yes on the second judgement is not enough before the second question has answered it: until then the claim is not
// shown, as the register says (it is refreshed only when that answer is accepted).
func TestAddedEvidenceSupportedButNotYetAskedTheSecondQuestionIsUnproven(t *testing.T) {
	f := &awFake{byEvidence: true, silent: map[string]bool{"We ship every Friday.": true}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t) // the first round's question, to the can't-tell
	writeAskback(t, e.run, "revised.jsonl", awEvidenceC1)
	delete(f.silent, "We ship every Friday.") // the second judgement says yes
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	md := e.finalReport(t)
	if want := "- argus verdict: UNPROVEN (the added evidence did not show it)\n"; !strings.Contains(finalSection(md, "C-001"), want) {
		t.Errorf("C-001's section lacks %q:\n%s", want, finalSection(md, "C-001"))
	}
}

func TestAddedEvidenceNowShownAndUnbrokenStaysEvidenced(t *testing.T) {
	f := &awFake{byEvidence: true, silent: map[string]bool{"We ship every Friday.": true}}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	writeAskback(t, e.run, "revised.jsonl", awEvidenceC1)
	delete(f.silent, "We ship every Friday.") // the second judgement says yes
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t)
	md := e.finalReport(t)
	if want := "- argus verdict: EVIDENCED\n"; !strings.Contains(finalSection(md, "C-001"), want) {
		t.Errorf("C-001's section lacks %q:\n%s", want, finalSection(md, "C-001"))
	}
	if strings.Contains(md, "UNPROVEN") {
		t.Errorf("a claim now shown reads unproven:\n%s", md)
	}
}

func TestASplitWithAFactNotShownIsUnprovenInTheReport(t *testing.T) {
	f := &awFake{silent: map[string]bool{"We ship on Fridays.": true}}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", awSplitC1+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t)
	md := e.finalReport(t)
	c1 := finalSection(md, "C-001")
	for _, want := range []string{
		"- argus verdict: UNPROVEN (a fact not shown)\n",
		"result: NOT shown (split into 2 facts; not shown: C-001.2 (CANNOT WITNESS))",
	} {
		if !strings.Contains(c1, want) {
			t.Errorf("C-001's section lacks %q:\n%s", want, c1)
		}
	}
	if want := "UNPROVEN (a fact not shown) 1"; !strings.Contains(md, want) {
		t.Errorf("totals lack %q:\n%s", want, md)
	}
	if strings.Contains(md, "EVIDENCED 1") {
		t.Errorf("a split claim with a fact not shown is counted EVIDENCED:\n%s", md)
	}
}

func TestASplitWithEveryFactShownAndUnbrokenStaysEvidenced(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", awSplitC1+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t)
	md := e.finalReport(t)
	c1 := finalSection(md, "C-001")
	for _, want := range []string{"- argus verdict: EVIDENCED\n", "result: shown, fact by fact"} {
		if !strings.Contains(c1, want) {
			t.Errorf("C-001's section lacks %q:\n%s", want, c1)
		}
	}
}

func TestAProposalOnlyIsUnprovenInTheReport(t *testing.T) {
	f := &awFake{silent: map[string]bool{"We ship every Friday.": true}}
	e := awStart(t, f, true, true)
	writeAskback(t, e.run, "revised.jsonl", `{"id":"C-001","action":"propose","facts":[],"refs":[],"wording":"We ship most Fridays.","note":"Weaker.","missing":"x","at":"t"}`+"\n")
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	e.secondQuestion(t)
	md := e.finalReport(t)
	if want := "- argus verdict: UNPROVEN (only other words proposed)\n"; !strings.Contains(finalSection(md, "C-001"), want) {
		t.Errorf("C-001's section lacks %q:\n%s", want, finalSection(md, "C-001"))
	}
}
