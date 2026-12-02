// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureReport is the fixture run with the expected witness.jsonl and, when breaker is not "", askback/breaker.jsonl.
func fixtureReport(t *testing.T, breaker string) (md, html string) {
	t.Helper()
	runs := t.TempDir()
	dir := filepath.Join(runs, "a-fixture")
	if err := os.MkdirAll(filepath.Join(dir, "askback"), 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awFixture, "a-fixture"), dir)
	copyFile(t, filepath.Join(awFixture, "a-fixture.onedroid.json"), filepath.Join(runs, "a-fixture.onedroid.json"))
	copyFile(t, filepath.Join(awExpected, "witness.jsonl"), filepath.Join(dir, "witness.jsonl"))
	if breaker != "" {
		if err := os.WriteFile(filepath.Join(dir, "askback", "breaker.jsonl"), []byte(breaker), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d %s", code, errb.String())
	}
	return readFile(t, filepath.Join(dir, "audit-report.md")), readFile(t, filepath.Join(dir, "audit-report.html"))
}

const c001Record = "fc6f54bf4c9f3a76a267718448167ebde956eeac82b0651300557dc832e0879c"

// D104 A: a yes of the witness that the breaker breaks is red, in the claim and in the totals, in both files.
func TestAReportShowsAYesTheBreakerBrokeAsRed(t *testing.T) {
	md, html := fixtureReport(t, `{"id":"C-001","question":"yes","record_id":"`+c001Record+`","facts":["We ship.","We ship every Friday."],"not_shown":"We ship every Friday.","note":"No quote names a day.","at":"2026-12-02T11:00:00Z"}`+"\n")
	for name, text := range map[string]string{"md": md, "html": html} {
		for _, want := range []string{
			"result: RED (the witness and the second agent disagree)",
			`RED: the witness said yes, and a second agent on another model found a fact the evidence does not show: &#34;We ship every Friday.&#34;`,
			"1 yes answer(s) asked, 1 red",
		} {
			if name == "md" {
				want = strings.ReplaceAll(want, "&#34;", `"`)
			}
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}

// A yes the breaker agrees with is not red, and says so.
func TestAReportShowsAYesTheBreakerAgreedWith(t *testing.T) {
	md, _ := fixtureReport(t, `{"id":"C-001","question":"yes","record_id":"`+c001Record+`","facts":["We ship every Friday."],"not_shown":null,"note":"","at":"x"}`+"\n")
	if strings.Contains(md, "RED") {
		t.Errorf("a yes the breaker agreed with is red:\n%s", md)
	}
	for _, want := range []string{"found every fact of the claim shown by the evidence (We ship every Friday.)", "1 yes answer(s) asked, 0 red"} {
		if !strings.Contains(md, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
}

// An answer to an earlier witness record is shown as such, and never makes the claim red.
func TestABreakerAnswerToAnEarlierRecordIsNotTheCurrentOne(t *testing.T) {
	md, _ := fixtureReport(t, `{"id":"C-001","question":"yes","record_id":"an-older-record","facts":["a"],"not_shown":"a","note":"","at":"x"}`+"\n")
	if strings.Contains(md, "result: RED") {
		t.Errorf("an answer to an earlier record made the claim red:\n%s", md)
	}
	if !strings.Contains(md, "second question, to an earlier witness answer: RED") {
		t.Errorf("the earlier answer is not shown:\n%s", md)
	}
}

// A can't-tell with what is missing is never red: there was no yes to break.
func TestACantTellIsNeverRed(t *testing.T) {
	md, _ := fixtureReport(t, `{"id":"C-001","question":"missing","record_id":"`+c001Record+`","facts":["a"],"not_shown":"a","note":"n","at":"x"}`+"\n")
	if strings.Contains(md, "RED") {
		t.Errorf("a can't-tell is red:\n%s", md)
	}
	if !strings.Contains(md, `what is missing, as a second agent on another model names it: "a"`) {
		t.Errorf("the missing fact is not shown:\n%s", md)
	}
}

// The report names the model that asked the second question, when the row records it: through OpenRouter another
// maker's model, without a key the breaker agent's.
func TestAReportNamesTheBreakersModel(t *testing.T) {
	md, html := fixtureReport(t, `{"id":"C-001","question":"yes","record_id":"`+c001Record+`","facts":["We ship every Friday."],"not_shown":"We ship every Friday.","note":"n","at":"x","model":"openai/gpt-6.2-sol"}`+"\n")
	want := "RED: the witness said yes, and a second agent on another model (openai/gpt-6.2-sol) found a fact"
	for name, text := range map[string]string{"md": md, "html": html} {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q", name, want)
		}
	}
}

// Without askback/breaker.jsonl the report is as before.
func TestAReportWithoutTheSecondQuestionIsUnchanged(t *testing.T) {
	md, _ := fixtureReport(t, "")
	if strings.Contains(md, "second question") {
		t.Errorf("a report with no breaker answers names it:\n%s", md)
	}
}
