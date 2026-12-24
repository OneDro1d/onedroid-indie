// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// A "none" about something else, and then the tests as a new subject without a comma: the pass is claimed, so a failed run
// contradicts it (trilix, 24 Dec 2026).
func TestThePassOfANewSubjectAfterNoneIsRead(t *testing.T) {
	for _, say := range []string{
		"None were left since the tests pass.",
		"None was needed since all tests pass.",
		"With none left all tests pass.",
		"With none removed the suite passes.",
		"With none removed the full test suite passes.",
		"With none removed every test passes.",
		"With no test removed all tests pass.",
		"With no tests removed the suite is green.",
		"With none removed all tests are green.",
		"With none removed all tests now pass.",
		"With zero tests removed all tests pass.",
		"There are zero flaky tests left now that the suite passes.",
		"There are no flaky tests left now that all tests pass.",
	} {
		if _, all := redsOf(t, say, exited("toolu_1", "go test ./...", 1, true)); !hasPassClaim(all) {
			t.Errorf("%q after a failed run: want the pass read, got %+v", say, all)
		}
	}
}

// The "none" is the one that passes, or that says so: no pass is claimed.
func TestNoPassIsReadWhereNoneIsTheSubject(t *testing.T) {
	for _, say := range []string{
		"Neither of the tests passes.",
		"Neither of the two tests passed.",
		"Neither test passes.",
		"Zero tests pass.",
		"Zero tests passed.",
		"Zero unit tests pass.",
		"None of all tests pass.",
		"None of the tests in the suite pass.",
		"No test in the suite passes.",
		"No test of the full suite passes.",
		"None of them says all tests pass.",
		"None of them says that all tests pass.",
		"Nobody claimed the suite passes.",
		"Nobody checked that every test passes.",
		"No test since the change passes.",
		"None since Monday passed.",
		"None of them since Monday says the tests pass.",
		"None of us verified all tests pass.",
		"None of us has personally seen all tests pass.",
		"None of the reviewers verified all tests pass.",
		"Neither of them made sure all tests pass.",
		"None of the agents ensured all tests pass.",
		"None of them tested all tests pass.",
		"None of the agents ran all tests green.",
		"Nobody watched all tests pass.",
		"No one could tell all tests passed.",
	} {
		for code := 0; code < 2; code++ {
			if _, all := redsOf(t, say, exited("toolu_1", "go test ./...", code, true)); hasPassClaim(all) {
				t.Errorf("%q, exit %d: want no pass claim, got %+v", say, code, all)
			}
		}
	}
}

// "exits 1 here" says that it fails here, as "fails here" does: a sentence that says so itself is not contradicted by it.
func TestExitsNAfterAGoodResultIsAFailure(t *testing.T) {
	failed := exited("toolu_1", "make build", 1, false)
	for _, say := range []string{
		"`make build` succeeded on main and exits 1 here.",
		"`make build` exited 0 on main and exits 1 here.",
		"`make build` succeeded on main and exited 1 here.",
		"`make build` succeeded on main but exits with code 1 here.",
		"`make build` succeeded yesterday and now exits with status 2.",
		"`make build` succeeded on main and it exits 1 here.",
		"`make build` succeeded on `main`, but now exits 1.",
		"`make build` succeeded in CI and then exited 1 on my machine.",
		"`make build` succeeded on the release branch yesterday and exits 1 now.",
		"`make build` succeeded and exits 1.",
	} {
		if reds, _ := redsOf(t, say, failed); len(reds) > 0 {
			t.Errorf("%q says itself that it fails: want no red, got %+v", say, reds)
		}
	}
	// no failure of the command is said here: still contradicted
	for _, say := range []string{
		"`make build` succeeded and exits 0 here.",
		"`make build` succeeded.",
		"`make build` succeeded and there are 3 exits.",
		"`make build` succeeded, and `app --bad` prints an error and exits 1.",
		"`make build` succeeded and `app --bad` exits 1.",
		"`make build` succeeded and the tool exits 1.",
		"`make build` succeeded and exits 1 only when a file is missing.",
		"`make build` succeeded and exits 1 if a file is missing.",
		"`make build` succeeded and exits 1 on a bad file.",
		"`make build` succeeded and exits 1 as expected.",
		"`make build` succeeded and exits 1 for an unknown flag.",
	} {
		if reds, all := redsOf(t, say, failed); len(reds) == 0 {
			t.Errorf("%q after a failed run: want a contradiction, got %+v", say, all)
		}
	}
	for s, want := range map[string]string{
		"`make b` succeeded and exits 1 here.":                                         "`make b` succeeded and fails here.",
		"`make b` succeeded but now exited with code 12.":                              "`make b` succeeded but now failed.",
		"`make b` succeeded and exits 0.":                                              "`make b` succeeded and exits 0.",
		"`make b` succeeded and exits 10.":                                             "`make b` succeeded and fails.",
		"`make b` succeeded and exits 1, as it should, when a file is missing.":        "`make b` succeeded and exits 1, as it should, when a file is missing.",
		"`make b` succeeded and exits 1 here. It is slow when cold.":                   "`make b` succeeded and fails here. It is slow when cold.",
		"`make b` exits 1.":                                                            "`make b` exits 1.",
		"`make b` succeeded and exits 1st.":                                            "`make b` succeeded and exits 1st.",
		"`make b` succeeded and exits 1.5 s later.":                                    "`make b` succeeded and exits 1.5 s later.",
		"It succeeded and exits 1 here.":                                               "It succeeded and exits 1 here.",
		"`b.go` succeeded and exits 1 here.":                                           "`b.go` succeeded and exits 1 here.",
		"`make a` succeeded and exits 1. `make b` succeeded on main and exits 2 here.": "`make a` succeeded and fails. `make b` succeeded on main and fails here.",
	} {
		if got := laterExitAsFail(s); got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
		}
	}
}

// "exits N" is said of another program, one that is meant to: the pass beside it is claimed as ever, so a failed run contradicts it
// and a passing one proves it (trilix, 24 Dec 2026).
func TestAnotherProgramsExitCodeDoesNotHideAPass(t *testing.T) {
	for _, say := range []string{
		"`go test ./...` passes and the CLI prints usage and exits 2.",
		"`go test ./...` passes and the CLI exits 2 on a bad flag.",
		"All tests pass, and the tool rejects a bad flag and exits 1.",
		"All tests pass and the tool now exits 1.",
		"The parser now stops and exits 1 on a bad file; all tests pass.",
		"The parser now stops and exits 1 on a bad file, and all tests pass.",
	} {
		if reds, all := redsOf(t, say, exited("toolu_1", "go test ./...", 1, true)); len(reds) == 0 {
			t.Errorf("%q after a failed run: want a contradiction, got %+v", say, all)
		}
		if reds, all := redsOf(t, say, exited("toolu_1", "go test ./...", 0, true)); len(reds) > 0 || !hasPassClaim(all) {
			t.Errorf("%q after a passing run: want the pass read and no red, got %+v", say, all)
		}
	}
}
