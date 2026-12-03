// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A question that only claims the maximum cut would answer: the report names those claims as not checked, and says
// "not shown on these pages" only for a question no listed claim answers.

// cutRun is the fixture run asked three questions, with --max 3 recorded in selection.json: C-001 answers question 1 and
// was selected; C-004 answers question 2 and was cut by the maximum; no claim answers question 3.
func cutRun(t *testing.T) string {
	t.Helper()
	dir := qRun(t, []string{"Does it ship often?", "Who builds it?", "Is there a phone line?"}, qFixtureOrder,
		map[string][]int{"C-001": {1}, "C-004": {2}})
	sel := filepath.Join(dir, "selection.json")
	b := strings.Replace(readFile(t, sel), `"max": 25`, `"max": 3`, 1)
	if err := os.WriteFile(sel, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// qBlocks splits the questions section at "Question 2:" and "Question 3:".
func qBlocks(t *testing.T, sec string) (q1, q2, q3 string) {
	t.Helper()
	i2, i3 := strings.Index(sec, "Question 2:"), strings.Index(sec, "Question 3:")
	if !(i2 > 0 && i3 > i2) {
		t.Fatalf("the questions are not all there:\n%s", sec)
	}
	return sec[:i2], sec[i2:i3], sec[i3:]
}

func TestReportAQuestionAnsweredOnlyByCutClaimsNamesThemAsNotChecked(t *testing.T) {
	dir := cutRun(t)
	md, html := i2Report(t, dir)
	_, q2, q3 := qBlocks(t, mdSection(md, qHeading))
	const line = "1 listed claim(s) answer it but were not checked (cut by --max 3)"
	if !strings.Contains(q2, line) {
		t.Errorf("question 2 lacks %q:\n%s", line, q2)
	}
	for _, want := range []string{"C-004", "Example Co builds small tools.", "not checked"} {
		if !strings.Contains(q2, want) {
			t.Errorf("question 2 lacks %q:\n%s", want, q2)
		}
	}
	if strings.Contains(q2, qNotShown) {
		t.Errorf("question 2 is answered by a listed claim and says %q:\n%s", qNotShown, q2)
	}
	if !strings.Contains(q3, qNotShown) || strings.Contains(q3, "were not checked") {
		t.Errorf("question 3 (no listed claim answers it):\n%s", q3)
	}
	if n := strings.Count(md, qNotShown); n != 1 {
		t.Errorf("%q should appear once (question 3), it appears %d times", qNotShown, n)
	}
	if !strings.Contains(html, line) || !strings.Contains(html, "Example Co builds small tools.") || !strings.Contains(html, "not checked") {
		t.Error("report.html lacks the not-checked line or the claim")
	}
	if n := strings.Count(html, qNotShown); n != 1 {
		t.Errorf("report.html: %q appears %d times, want 1", qNotShown, n)
	}
}

func TestAuditCostTextSaysHowTheClaimsAreRankedOnlyWhenQuestionsWereGiven(t *testing.T) {
	const old = "Only the 3 most important claims are checked (importance and the maximum are your --importance and --max); "
	const asked = "Only the 3 claims are checked, ranked with the answers to your questions first, one per question in turn, then by importance (the maximum and the importance are your --max and --importance); "
	e := acStart(t, "3 12", "claude", 0)
	withTTY(t)
	f := writeQuestionsFile(t, e.project, "Does it work offline?\nWho can see my data?\n")
	_, out, _ := audit(t, "n\n", "https://example.com/", "--run", "q1", "--max", "3", "--questions", f)
	if !strings.Contains(out, asked) || strings.Contains(out, old) {
		t.Errorf("with questions:\n%s", out)
	}
	_, out, _ = audit(t, "n\n", "https://example.com/", "--run", "q2", "--max", "3")
	if !strings.Contains(out, old) || strings.Contains(out, "answers to your questions") {
		t.Errorf("without questions:\n%s", out)
	}
}

func TestReportAQuestionWithASelectedClaimKeepsItsTable(t *testing.T) {
	dir := cutRun(t)
	md, _ := i2Report(t, dir)
	q1, _, _ := qBlocks(t, mdSection(md, qHeading))
	if !strings.Contains(q1, "C-001") || strings.Contains(q1, "not checked") || strings.Contains(q1, qNotShown) {
		t.Errorf("question 1:\n%s", q1)
	}
}

func TestReportWithoutClaimsAllOrSelectionKeepsTheOldNotShownLine(t *testing.T) {
	for _, gone := range []string{"claims-all.jsonl", "selection.json"} {
		t.Run(gone, func(t *testing.T) {
			dir := cutRun(t)
			if err := os.Remove(filepath.Join(dir, gone)); err != nil {
				t.Fatal(err)
			}
			md, _ := i2Report(t, dir)
			_, q2, _ := qBlocks(t, mdSection(md, qHeading))
			if !strings.Contains(q2, qNotShown) || strings.Contains(q2, "not checked") {
				t.Errorf("question 2 without %s:\n%s", gone, q2)
			}
		})
	}
}
