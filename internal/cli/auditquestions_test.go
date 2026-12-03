// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `onedroid audit <source> --questions FILE`: the asker's questions travel with the run (the settings file beside the run
// folder, then RUN/questions.json), the report opens with them, and a report made without them says so. No network, no
// model: the audit command runs against the fake tools, the report against the fixture run.

const (
	qNoQuestions = "no questions given: ranked by importance to a reader"
	qNotShown    = "not shown on these pages"
	qChoice      = "the publisher's choice"
	qOffline     = "Does it work offline?"
	qHeading     = "Your questions"
)

func writeQuestionsFile(t *testing.T, dir, text string) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "questions-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	p := f.Name()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func settingsQuestions(t *testing.T, e *acEnv, id string) []any {
	t.Helper()
	q, _ := readSettings(t, e, id)["questions"].([]any)
	return q
}

func TestAuditQuestionsFlagSavesTheQuestionsWithTheRun(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	// blank lines, a line of spaces, Windows line ends and padding are not questions or part of one
	f := writeQuestionsFile(t, e.project, "\n  What does it cost?  \r\n\r\n   \nDoes it work offline?\r\nWho can see my data?\n\n")
	code, _, errs := audit(t, "", "https://example.com/", "--run", "q1", "--questions", f)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if !e.claudeRan() {
		t.Fatal("claude did not start")
	}
	got := settingsQuestions(t, e, "q1")
	want := []string{"What does it cost?", "Does it work offline?", "Who can see my data?"}
	if len(got) != len(want) {
		t.Fatalf("questions %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("question %d = %v, want %q", i+1, got[i], want[i])
		}
	}
	// the other settings are what they were
	set := readSettings(t, e, "q1")
	if set["max"] != float64(25) || set["importance"] != "high" {
		t.Errorf("settings %v", set)
	}
}

func TestAuditWithoutQuestionsSavesNoQuestions(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "n1"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if _, has := readSettings(t, e, "n1")["questions"]; has {
		t.Errorf("settings hold questions: %v", readSettings(t, e, "n1"))
	}
}

func TestAuditQuestionsTwentyAreAllowed(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "Question number %d?\n", i)
	}
	f := writeQuestionsFile(t, e.project, b.String())
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "t20", "--questions", f); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if n := len(settingsQuestions(t, e, "t20")); n != 20 {
		t.Fatalf("%d questions saved, want 20", n)
	}
}

func TestAuditQuestionsABadFileIsAUsageErrorAndNothingStarts(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	var twentyOne strings.Builder
	for i := 1; i <= 21; i++ {
		fmt.Fprintf(&twentyOne, "Question number %d?\n", i)
	}
	cases := map[string]string{
		"missing":      filepath.Join(e.project, "nope.txt"),
		"empty":        writeQuestionsFile(t, e.project, ""),
		"only blanks":  writeQuestionsFile(t, e.project, "\n   \n\r\n"),
		"twenty-one":   writeQuestionsFile(t, e.project, twentyOne.String()),
		"not UTF-8":    writeQuestionsFile(t, e.project, "What does it cost?\n\xff\xfe broken\n"),
		"a folder":     e.project,
		"empty name":   "",
		"spaces only ": "   ",
	}
	for name, path := range cases {
		os.Remove(e.args)
		code, out, errs := audit(t, "", "https://example.com/", "--run", "bad", "--questions", path)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2 (stderr %q)", name, code, errs)
		}
		if e.claudeRan() {
			t.Errorf("%s: claude ran", name)
		}
		if !strings.Contains(errs, "--questions") {
			t.Errorf("%s: the message does not name the flag: %q", name, errs)
		}
		if strings.Contains(out, "credits") {
			t.Errorf("%s: the cost was shown before the flag was refused: %q", name, out)
		}
		if _, err := os.Stat(filepath.Join(e.project, auditRunsFolder, "bad.onedroid.json")); err == nil {
			t.Errorf("%s: a settings file was written", name)
		}
	}
	// the twenty-one message says why
	_, _, errs := audit(t, "", "https://example.com/", "--run", "bad", "--questions", cases["twenty-one"])
	if !strings.Contains(errs, "20") {
		t.Errorf("the message does not give the limit: %q", errs)
	}
}

func TestAuditUsageNamesTheQuestionsFlag(t *testing.T) {
	var o, er strings.Builder
	if code := run([]string{"help"}, strings.NewReader(""), &o, &er); code != 0 {
		t.Fatal(code)
	}
	if !strings.Contains(o.String(), "[--questions FILE]") {
		t.Errorf("help lacks the flag:\n%s", o.String())
	}
	acStart(t, "3 12", "claude", 0)
	code, _, errs := audit(t, "")
	if code != 2 || !strings.Contains(errs, "[--questions FILE]") {
		t.Errorf("usage: %d %q", code, errs)
	}
}

// qRun is the fixture run with the expected witness.jsonl, the questions saved in RUN/questions.json, and ranking.json
// rewritten with the question numbers each claim answers (answers[id]); the order is the one given.
func qRun(t *testing.T, questions []string, order []string, answers map[string][]int) string {
	t.Helper()
	dir := i2Run(t)
	if questions != nil {
		b, _ := json.Marshal(map[string][]string{"questions": questions})
		if err := os.WriteFile(filepath.Join(dir, "questions.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	labels := map[string]string{"C-001": "high", "C-002": "high", "C-003": "high", "C-004": "medium", "C-005": "low"}
	var items []map[string]any
	for _, id := range order {
		it := map[string]any{"id": id, "importance": labels[id], "why": "Why " + id + "."}
		if questions != nil {
			a := answers[id]
			if a == nil {
				a = []int{}
			}
			it["answers"] = a
		}
		items = append(items, it)
	}
	b, _ := json.Marshal(map[string]any{"ranking": items})
	if err := os.WriteFile(filepath.Join(dir, "ranking.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

var qFixtureOrder = []string{"C-003", "C-002", "C-001", "C-004", "C-005"}

func TestReportOpensWithTheQuestionNoPageAnswers(t *testing.T) {
	dir := qRun(t, []string{qOffline}, qFixtureOrder, nil)
	md, html := i2Report(t, dir)
	sec := mdSection(md, qHeading)
	if !strings.Contains(sec, qOffline) || !strings.Contains(sec, qNotShown) {
		t.Fatalf("the section does not show the question as not shown:\n%s", sec)
	}
	if !strings.Contains(html, "<h2>"+qHeading+"</h2>") || !strings.Contains(html, qOffline) || !strings.Contains(html, qNotShown) {
		t.Error("report.html lacks the question or its not-shown line")
	}
	if strings.Contains(md, qNoQuestions) {
		t.Error("a report with questions says none were given")
	}
	// no claim answers it, so every claim is the publisher's choice
	if n := strings.Count(md, qChoice); n < 3 {
		t.Errorf("%q appears %d times, want a label for each of the 3 claims", qChoice, n)
	}
}

func TestReportPutsEachClaimUnderTheQuestionItAnswersWithItsVerdict(t *testing.T) {
	qs := []string{"How often does it change?", "What does support promise?"}
	// the ranking puts the claims that answer a question first: C-001 answers 1, C-002 answers 2, C-003 answers none
	dir := qRun(t, qs, []string{"C-001", "C-002", "C-003", "C-004", "C-005"}, map[string][]int{"C-001": {1}, "C-002": {2}})
	md, html := i2Report(t, dir)
	sec := mdSection(md, qHeading)
	q1 := strings.Index(sec, qs[0])
	q2 := strings.Index(sec, qs[1])
	if !(q1 >= 0 && q1 < q2) {
		t.Fatalf("the questions are not in the asker's order:\n%s", sec)
	}
	first, second := sec[q1:q2], sec[q2:]
	if !strings.Contains(first, "C-001") || !strings.Contains(first, "EVIDENCED") || strings.Contains(first, "C-002") || strings.Contains(first, "C-003") {
		t.Errorf("question 1 block:\n%s", first)
	}
	if !strings.Contains(second, "C-002") || !strings.Contains(second, "NO EVIDENCE PUBLISHED") || strings.Contains(second, "C-001") || strings.Contains(second, "C-003") {
		t.Errorf("question 2 block:\n%s", second)
	}
	if strings.Contains(sec, qNotShown) {
		t.Errorf("both questions are answered, the section says one is not shown:\n%s", sec)
	}
	// the section is the first of the report, before the pages
	if i, j := strings.Index(md, "## "+qHeading), strings.Index(md, "## Pages"); !(i > 0 && i < j) {
		t.Errorf("%q is not before Pages: %d %d", qHeading, i, j)
	}
	if i, j := strings.Index(html, "<h2>"+qHeading+"</h2>"), strings.Index(html, "<h2>Pages</h2>"); !(i > 0 && i < j) {
		t.Errorf("html: %q is not before Pages: %d %d", qHeading, i, j)
	}
	// the claims follow in the ranking's order; the one that answers nothing is labelled
	at1, at2, at3 := strings.Index(md, "### C-001"), strings.Index(md, "### C-002"), strings.Index(md, "### C-003")
	if !(at1 > 0 && at1 < at2 && at2 < at3) {
		t.Errorf("claims are not in the ranking's order: %d %d %d", at1, at2, at3)
	}
	if !strings.Contains(claimBlock(md, "C-003"), qChoice) {
		t.Errorf("a claim that answers no question is not labelled %q:\n%s", qChoice, claimBlock(md, "C-003"))
	}
	for _, id := range []string{"C-001", "C-002"} {
		if strings.Contains(claimBlock(md, id), qChoice) {
			t.Errorf("%s answers a question and is labelled %q", id, qChoice)
		}
	}
	if !strings.Contains(html, "the publisher&#39;s choice") { // the apostrophe, as HTML writes it
		t.Error("report.html does not label the publisher's choice")
	}
}

func TestReportAClaimThatAnswersTwoQuestionsIsUnderBoth(t *testing.T) {
	qs := []string{"Is it free?", "Is there a trial?"}
	dir := qRun(t, qs, qFixtureOrder, map[string][]int{"C-003": {1, 2}})
	md, _ := i2Report(t, dir)
	sec := mdSection(md, qHeading)
	q2 := strings.Index(sec, qs[1])
	if q2 < 0 || strings.Count(sec, "C-003") != 2 || !strings.Contains(sec[:q2], "C-003") || !strings.Contains(sec[q2:], "C-003") {
		t.Errorf("C-003 is not under both questions:\n%s", sec)
	}
	if !strings.Contains(sec, "CONTRADICTED") {
		t.Errorf("the verdict is not beside the claim:\n%s", sec)
	}
}

func TestReportStatesThatTheQuestionsWereUsed(t *testing.T) {
	dir := qRun(t, []string{qOffline}, qFixtureOrder, nil)
	md, _ := i2Report(t, dir)
	want := "The claims are ranked first by whether they answer your questions, then by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one."
	if !strings.Contains(md, want) {
		t.Errorf("the ranking sentence is not the questions one:\n%s", md[:min(len(md), 1500)])
	}
	if strings.Contains(md, "The claims are ranked by how much each matters to a reader of the page, never") {
		t.Error("the report also carries the sentence for a run with no questions")
	}
}

func TestReportWithoutQuestionsSaysSoAndKeepsTheOldRanking(t *testing.T) {
	dir := i2Run(t)
	md, html := i2Report(t, dir)
	if !strings.Contains(md, qNoQuestions) || !strings.Contains(html, qNoQuestions) {
		t.Errorf("the report does not say %q", qNoQuestions)
	}
	if strings.Contains(md, qHeading) || strings.Contains(md, qNotShown) || strings.Contains(md, qChoice) {
		t.Error("a report with no questions has a questions section or label")
	}
	if !strings.Contains(md, "The claims are ranked by how much each matters to a reader of the page, never by how easy") {
		t.Error("the ranking sentence changed")
	}
}

func TestReportRebuildsFromTheRunFolderAloneAndFromTheSettings(t *testing.T) {
	// questions.json in the run folder: no flag, no settings entry
	dir := qRun(t, []string{qOffline}, qFixtureOrder, nil)
	if err := os.Remove(filepath.Join(dir, "questions.json")); err != nil {
		t.Fatal(err)
	}
	// only the settings beside the run folder name the questions (a run stopped before its rank step wrote questions.json)
	set := filepath.Join(filepath.Dir(dir), "a-fixture.onedroid.json")
	b := readFile(t, set)
	b = strings.Replace(b, "\"max\": 25,", "\"max\": 25,\n  \"questions\": [\""+qOffline+"\"],", 1)
	if err := os.WriteFile(set, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	md, _ := i2Report(t, dir)
	if sec := mdSection(md, qHeading); !strings.Contains(sec, qOffline) || !strings.Contains(sec, qNotShown) {
		t.Errorf("the questions in the settings were not used:\n%s", sec)
	}
}

func TestReportRefusesAnAnswerToAQuestionThatWasNotAsked(t *testing.T) {
	dir := qRun(t, []string{qOffline}, qFixtureOrder, map[string][]int{"C-001": {2}})
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 3 {
		t.Fatalf("exit %d, want 3 (%s)", code, errb.String())
	}
	if !strings.Contains(errb.String(), "ranking.json") {
		t.Errorf("stderr does not name ranking.json: %s", errb.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "audit-report.md")); err == nil {
		t.Error("a report was written")
	}
}

func TestReportGateRequiresTheQuestionsSectionWhenThereAreQuestions(t *testing.T) {
	defer func() { reportNodesHook = nil }()
	reportNodesHook = func(ns []reportNode) []reportNode {
		var out []reportNode
		skip := false
		for _, n := range ns {
			if n.kind == "h2" {
				skip = n.text == qHeading
			}
			if !skip {
				out = append(out, n)
			}
		}
		return out
	}
	dir := qRun(t, []string{qOffline}, qFixtureOrder, nil)
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if !strings.Contains(errb.String(), qHeading) {
		t.Errorf("stderr does not name the heading: %s", errb.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "audit-report.md")); err == nil {
		t.Error("a report was written")
	}
}
