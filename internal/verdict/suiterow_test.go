// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

func TestSaysSuitePasses(t *testing.T) {
	for _, s := range []string{
		"The full Go suite passes on the release head ca548fb",
		"The Exec app suite at PR 16 head passes 373 of 373",
		"At PR 44's head ad9442b the app's full test suite passes",
		"The full suite on v0.6.37 passes", "the whole pytest suite passed", "The entire suite is green at c2d0828b",
		"The complete test suite now passes (41 of 41)", "The full suite passes: 41/41", "The parser suite passes 12 of 12",
		"The full parser suite passes", "The landing suite passes: 97 files, 927 passed and 1 skipped",
		"The full landing test suite passes on the PR 3 head 7af7be2: 90 files, 886 passed, 1 skipped.",
		"The full test suite at PR #111 head 5b1290f, run by me in my own worktree, passed: 931 passed",
		"The swap test suite passes on the fonts branch: 53 test files, 1042 tests", "After the fix the full Go suite passes",
		"The full bus test suite passes on the fix branch: 14 packages ok, none failing", "The whole core suite passed with 0 failures",
	} {
		if !saysSuitePasses(s) {
			t.Errorf("not read: %q", s)
		}
	}
	for _, s := range []string{
		"The parser suite passes", "The parser suite passes at ca548fb", // may be a part of the run
		"The full suite passes 371 of 373", "The app suite at PR 16 head passes 371 of 373", "The full suite fails at ca548fb",
		"The full suite passes except TestX", "The full suite passed before the change", "The full suite does not pass",
		"I merge when the full suite passes", `The page says "the full suite passes"`, "I merge when the app suite passes 12 of 12", "Merged once our full suite passes", "CI checks whether the full suite passes",
		"The full suite with the new flag and the lint passes", "The full suite on the branch where the parser passes",
		"The full suite ran, and the lint passes", "The full suite ran. The lint passes", "The office suite is installed",
		"The full suite of checks passes",
		"When the rerun of the full suite is green I push the branch", "I ask for the gate after the full suite is green",
		"NOTES.md records a PASS on the condition that their full suite is green",
		"The Exec suite passes 283 of 283 (the exit code 1 comes from the worker shutdown)",
		"The full suite passes: 40 passed, 2 failed", "My own full run of the swap test suite passed 1042 of 1042 (the 1-failure run was the mutation check)",
	} {
		if saysSuitePasses(s) {
			t.Errorf("read as a whole suite passing: %q", s)
		}
	}
}

// Such a row is held back on a failed run, never disproven; words that say it plainly, or expect "pass", still disprove it.
func TestASuiteRowOnAFailedRunIsHeldBack(t *testing.T) {
	zero, one := 0, 1
	bad, ok := Command{ToolUseID: "bad", ExitCode: &one, Test: true}, Command{ToolUseID: "ok", ExitCode: &zero, Test: true}
	const row = "The full Go suite passes on the release head ca548fb"
	for _, c := range []struct {
		name, text string
		tests      []Command
		ids        []string
		expect     bool
		why, red   bool
	}{
		{"failed", row, []Command{bad}, []string{"bad"}, false, true, false},
		{"failed, expect pass", row, []Command{bad}, []string{"bad"}, true, true, true},
		{"failed, plain words too", "All tests pass. " + row, []Command{bad}, []string{"bad"}, false, true, true},
		{"passed", row, []Command{ok}, []string{"ok"}, false, false, false},
		{"red then green, both cited", row, []Command{bad, ok}, []string{"bad", "ok"}, false, false, false},
		{"the failed run is not cited", row, []Command{bad, ok}, []string{"ok"}, false, false, false},
	} {
		why, red := Verdict{Tests: c.tests}.FailedRun(c.ids, c.text, c.expect)
		if (why != "") != c.why || red != c.red {
			t.Errorf("%s: %q, disproven %v", c.name, why, red)
		}
		if held := strings.HasSuffix(why, "so it does not show that the suite passes"); held != (c.why && !c.red) {
			t.Errorf("%s: the reason: %q", c.name, why)
		}
	}
}
