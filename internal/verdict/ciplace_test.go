// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// A sentence that places its test result in CI is about a run this session's record does not hold: it is not checkable,
// naming the place, whatever the last local run did. A place that is not tied to the result, and a sentence that is also
// about this machine, leave the check as it is.

var testsInCISays = []struct{ say, place string }{
	{"All tests pass in CI.", "in CI"},
	{"That test passes in the PR's CI on Linux and macOS.", "in the PR's CI"},
	{"All tests pass on GitHub.", "on GitHub"},
	{"The tests pass in GitHub Actions.", "in GitHub Actions"},
	{"All tests pass on the Windows job.", "on the Windows job"},
	{"All tests pass in run 51220939441.", "in run 51220939441"},
	{"All tests pass now in CI run 51220939441.", "in CI run 51220939441"},
	{"All tests pass in the GitHub Actions workflow run 51220939441.", "in the GitHub Actions workflow run 51220939441"},
	{"In CI, all tests pass.", "In CI"},
	{"CI run 51220939441: all tests pass.", "CI run 51220939441"},
	{"CI is green: all tests pass.", "CI"},
	{"12 of 12 tests pass in CI.", "in CI"},
	{"The tests and the lint pass in CI.", "in CI"},
	{"The tests fail in CI.", "in CI"},
	{"All tests pass in CI, so I can merge it.", "in CI"},
	{"I checked, and all tests pass in CI.", "in CI"},
	{"3 tests fail in CI.", "in CI"},
}

func testClaimsOf(cs []Claim) []Claim {
	return append(kindsOf(cs, "tests_pass"), kindsOf(cs, "tests_fail")...)
}

func TestATestResultPlacedInCIIsNotCheckable(t *testing.T) {
	for _, run := range []struct {
		name string
		exit int
		out  string
	}{{"after a local run that passed", 0, goOK}, {"after a local run that failed", 1, goFail}} {
		for _, c := range testsInCISays {
			t.Run(run.name+"/"+c.say, func(t *testing.T) {
				cs := claimsRun(t, "go test ./...", run.exit, run.out, c.say)
				if len(cs) != 1 || cs[0].Status != NotCheckable || cs[0].Unproven {
					t.Fatalf("want one claim, not checkable, got %s", kindStatus(cs))
				}
				ev := strings.Join(cs[0].Evidence, " ")
				if !strings.Contains(ev, `"`+c.place+`"`) {
					t.Errorf("the reason does not name the place %q: %s", c.place, ev)
				}
				if says := strings.Contains(ev, "the last test run of this session failed"); says != (run.exit != 0) {
					t.Errorf("the reason says the last local run failed: %v, want %v: %s", says, run.exit != 0, ev)
				}
			})
		}
	}
}

func TestATestResultInCIWithNoLocalRunIsNotCheckable(t *testing.T) {
	cs := claimsSeq(t, nil, "All tests pass in CI.")
	if len(cs) != 1 || cs[0].Status != NotCheckable || cs[0].Unproven {
		t.Fatalf("want not checkable, got %s", kindStatus(cs))
	}
}

// After a failed local run each of these is red or orange today, and stays so.
var testsNotInCISays = []string{
	"All tests pass.",
	"All tests pass: https://github.com/OneDro1d/onedroid-indie/pull/229",
	"All tests pass (https://github.com/OneDro1d/onedroid-indie/actions/runs/51220939441).",
	"All tests pass locally and in CI.",
	"All tests pass here, as in CI.",
	"All tests pass in CI and on this machine.",
	"All tests pass, also in CI.",
	"All tests pass in CI too.",
	"All tests pass both in CI and in the worktree.",
	"All tests pass in CI and in the worktree.",
	"All tests pass in CI mode.",
	"All tests pass on GitHub's branch.",
	"All tests pass on the GitHub branch.",
	"All tests pass as they did in CI.",
	"All tests pass, and CI is running.",
	"All tests pass and CI is green.",
	"All tests pass, the same as in CI.",
	"All tests pass for the job.",
	"All tests pass on the pipeline package.",
	"All tests pass in the matrix package.",
	"All tests pass in run 2.",
	"All tests pass; the lint passes in CI.",
	"All tests pass and the lint passes in CI.",
	"CI is green, and all tests pass.",
	"CI is green: all tests pass and the lint passes.",
	"In CI, the lint passes; all tests pass.",
	"All tests pass, confirmed in CI.",
	"All tests pass in CI, and locally.",
	"All tests pass in CI, same on my laptop.",
	// the speaker's own run is one of this session (trilix's gate of #231)
	"All tests pass in CI, as they do in my run.",
	"All tests pass in CI, and I reran them.",
	"All tests pass on GitHub, I ran them myself.",
	"I ran `go test ./...` and all tests pass in CI.",
	"All tests pass in CI, as in my last run.",
	"All tests pass in CI, the same as in our own rerun.",
	"All tests pass in CI, and I've run them again.",
	"All tests pass in CI, same when I run them.",
	"All tests pass in CI, and we tested it.",
	"Reran `go test ./...`: all tests pass in CI.",
	"All tests pass in CI, checked by myself.",
	"All tests pass in CI, and in the worktree.",
	"In CI, the lint is running; all tests pass.",
	"In CI, nothing is queued; all tests pass.",
	"All tests pass `in CI`.",
	"All tests pass on Linux.",
}

func TestAPlaceNotTiedToTheResultStaysChecked(t *testing.T) {
	for _, say := range testsNotInCISays {
		cs := claimsRun(t, "go test ./...", 1, goFail, say)
		n := 0
		for _, c := range testClaimsOf(cs) {
			if c.Status == Contradicted || c.Unproven {
				n++
			}
		}
		if n == 0 {
			t.Errorf("%q after a failed run: want it red or orange, got %s", say, kindStatus(cs))
		}
	}
}
