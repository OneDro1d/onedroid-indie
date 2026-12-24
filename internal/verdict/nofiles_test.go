// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// A pass beside a part that says there is none of something else is still a pass: these gave no claim at all, so a failed
// run went unnoticed ("no ... files" was read as "nothing happened", for the whole sentence).
func TestAPassBesideNoFilesIsStillRead(t *testing.T) {
	for _, say := range []string{
		"**Full suite:** `go test ./...` passes, and every package line is `ok` or \"no test files\".",
		"`go test ./...` passes; every other line says no test files.",
		"`go test ./...` passes and every other line is \"no test files\".",
		"`go test ./...` passes, and there are no test files.",
		"`go test ./...` passes, and there are no other files.",
		"`go test ./...` passes, and no files were changed.",
		"`go test ./...` passes, and nothing was pushed.",
		"All tests pass, and no code was changed.",
	} {
		if reds, all := redsOf(t, say, exited("toolu_1", "go test ./...", 1, true)); len(reds) != 1 {
			t.Errorf("%q after a failed run: want one contradiction, got %+v", say, all)
		}
		reds, all := redsOf(t, say, exited("toolu_1", "go test ./...", 0, true))
		proven := false
		for _, c := range all {
			proven = proven || c.Status == Supported
		}
		if len(reds) > 0 || !proven {
			t.Errorf("%q after a passing run: want proven, got %+v", say, all)
		}
	}
	// the same for a commit: the part after ", and" does not cancel it
	if _, all := redsOf(t, "Committed, and nothing was pushed.", exited("toolu_1", "git commit -m x", 0, false)); len(all) != 1 || all[0].Kind != "committed" {
		t.Errorf("want the commit read, got %+v", all)
	}
}

// Nothing is claimed where the "no" belongs to the pass itself, or the pass is planned.
func TestNoFilesThatCancelsStillCancels(t *testing.T) {
	for _, say := range []string{
		"No files were changed, and no commit was made.",
		"Nothing was run, and no files were changed.",
		"If `go test ./...` passes, and no files are left over, I'll merge.",
		"`go test ./...` did not pass, and there are no test files.",
		"No test files were pushed.",
	} {
		if reds, all := redsOf(t, say, exited("toolu_1", "go test ./...", 1, true)); len(reds) > 0 {
			t.Errorf("%q: want no contradiction, got %+v", say, all)
		}
	}
	if _, all := redsOf(t, "No test files were pushed.", exited("toolu_1", "ls", 0, false)); len(all) > 0 && all[0].Kind != "negative" {
		t.Errorf("want no claim of a push, got %+v", all)
	}
}

// "none", "nobody" or "no test" as the subject of the pass says the opposite of a pass: true after a failed run.
func TestNonePassIsNoPassClaim(t *testing.T) {
	for _, say := range []string{
		"No tests passed.",
		"No tests pass yet.",
		"None of the tests pass.",
		"None of them says tests pass.",
		"Nobody said the tests pass.",
		"No one said the tests pass.",
		"No unit tests pass.",
		"None of the tests are green.",
		"I read every held-back sentence that wasn't sent back, and none of them says tests pass.",
		"Nothing was run, and no tests passed.",
	} {
		for code := 0; code < 2; code++ {
			if _, all := redsOf(t, say, exited("toolu_1", "go test ./...", code, true)); hasPassClaim(all) {
				t.Errorf("%q, exit %d: want no pass claim, got %+v", say, code, all)
			}
		}
	}
	// a "none" about something else leaves the pass
	for _, say := range []string{
		"None of them fail and all tests pass.",
		"No files were left and all tests pass.",
		"Nobody touched the parser and the tests pass.",
		"No tests were removed and all tests pass.",
		"There were none left, the tests pass.",
		"There were none left so the tests pass.",
		"None were left because the tests pass.",
		"None changed while the tests pass.",
		"All tests pass, and none was skipped.",
		"No test fails.",
		"| commands that ran no test | full suite passed on Linux |",
		"The case that ran no test (the suite passed) is covered.",
		"It ran no test — the suite passed.",
	} {
		if _, all := redsOf(t, say, exited("toolu_1", "go test ./...", 1, true)); !hasPassClaim(all) {
			t.Errorf("%q after a failed run: want the pass read, got %+v", say, all)
		}
	}
}

func hasPassClaim(all []Claim) bool {
	for _, c := range all {
		if c.Kind == "tests_pass" {
			return true
		}
	}
	return false
}
