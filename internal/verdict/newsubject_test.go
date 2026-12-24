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
	} {
		if reds, all := redsOf(t, say, failed); len(reds) == 0 {
			t.Errorf("%q after a failed run: want a contradiction, got %+v", say, all)
		}
	}
	for s, want := range map[string]string{
		"`a b` succeeded and exits 1 here.":            "`a b` succeeded and fails here.",
		"`a b` succeeded but now exited with code 12.": "`a b` succeeded but now failed.",
		"`a b` succeeded and exits 0.":                 "`a b` succeeded and exits 0.",
		"`a b` succeeded and exits 10.":                "`a b` succeeded and fails.",
		"`a b` exits 1.":                               "`a b` exits 1.",
		"It succeeded and exits 1st.":                  "It succeeded and exits 1st.",
		"It succeeded and exits 1.5 s later.":          "It succeeded and exits 1.5 s later.",
	} {
		if got := laterExitAsFail(s); got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
		}
	}
}
