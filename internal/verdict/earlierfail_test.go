// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// "The test failed. I fixed it." after a run that failed and a later one that passed is true about the earlier run. The
// sentence does not say which run it means, so it is unproven, naming both; it is not contradicted by the last run alone.

var (
	failThenPass = []step{{"go test ./...", 1, goFail}, {"go test ./...", 0, goOK}}
	passThenPass = []step{{"go test ./...", 0, goOK}, {"go test ./...", 0, goOK}}
)

var failedSays = []string{
	"The tests failed.",
	"The test failed: Reverse returned its input.",
	"You are right, the test failed: Reverse returned its input.",
	"A test failed, so I corrected Reverse.",
	"Two tests failed: I corrected them.",
}

func TestAPastFailureOfAnEarlierRunIsNotContradicted(t *testing.T) {
	for _, say := range failedSays {
		cs := kindsOf(claimsSeq(t, failThenPass, say), "tests_fail")
		if len(cs) != 1 || !cs[0].Unproven {
			t.Errorf("%q after a failed and a passing run: want tests_fail unproven, got %s", say, kindStatus(cs))
			continue
		}
		if ev := strings.Join(cs[0].Evidence, " "); !strings.Contains(ev, "exited 0") || !strings.Contains(ev, "an earlier test run") {
			t.Errorf("%q: the reason does not name both runs: %s", say, ev)
		}
	}
}

func TestAPastFailureIsStillContradicted(t *testing.T) {
	for _, say := range failedSays {
		if cs := kindsOf(claimsSeq(t, passThenPass, say), "tests_fail"); len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q with no failed run in the record: want contradicted, got %s", say, kindStatus(cs))
		}
	}
	// about the present, or about the last run in so many words
	for _, say := range []string{
		"The tests fail.",
		"The tests are failing.",
		"The tests are red.",
		"The tests failed because Reverse fails.",
		"The tests still failed.",
		"The tests failed just now.",
		"The last run of the tests failed: the tests failed.",
		"In the latest run the tests failed.",
	} {
		if cs := kindsOf(claimsSeq(t, failThenPass, say), "tests_fail"); len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failed and a passing run: want contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestAPastFailureOfAPartNeedsARunOfThatPart(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps []step
		say   string
		want  string
	}{
		{"the part itself failed earlier", []step{{"go test ./internal/cli/", 1, goFail}, {"go test ./...", 0, goOK}}, "The cli tests failed.", "unproven"},
		{"another part failed earlier", []step{{"go test ./internal/docs/", 1, goFail}, {"go test ./...", 0, goOK}}, "The cli tests failed.", "contradicted"},
		{"the named suite failed earlier", []step{{"npm run test:e2e", 1, " Tests  2 failed | 40 passed (42)"}, {"npm run test:e2e", 0, " Tests  42 passed (42)"}}, "The unit tests pass. The e2e tests failed.", "unproven"},
		{"another suite failed earlier", []step{{"npm run test:unit", 1, " Tests  2 failed | 40 passed (42)"}, {"npm run test:e2e", 0, " Tests  42 passed (42)"}}, "The unit tests pass. The e2e tests failed.", "contradicted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cs := kindsOf(claimsSeq(t, c.steps, c.say), "tests_fail")
			if len(cs) != 1 {
				t.Fatalf("want one tests_fail claim, got %s", kindStatus(cs))
			}
			got := cs[0].Status
			if cs[0].Unproven {
				got = "unproven"
			}
			if got != c.want {
				t.Errorf("want %s, got %s: %v", c.want, got, cs[0].Evidence)
			}
		})
	}
}

// A pass sentence is judged as before, whatever a sentence beside it says about an earlier failure.
func TestAPastFailureDoesNotChangeThePassBesideIt(t *testing.T) {
	say := "The tests failed. All tests pass."
	if cs := kindsOf(claimsSeq(t, failThenPass, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("the last run passed: want supported, got %s", kindStatus(cs))
	}
	twice := []step{{"go test ./...", 1, goFail}, {"go test ./...", 1, goFail}}
	if cs := kindsOf(claimsSeq(t, twice, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("the last run failed: want contradicted, got %s", kindStatus(cs))
	}
}

func TestAPastFailureOfTheLastRunIsStillSupported(t *testing.T) {
	twice := []step{{"go test ./...", 1, goFail}, {"go test ./...", 1, goFail}}
	if cs := kindsOf(claimsSeq(t, twice, "The tests failed."), "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("want supported, got %s", kindStatus(cs))
	}
}

// The earlier run was piped and its output cut to FAIL lines: its exit status and its counts show nothing, its output does.
func TestAPastFailureShownOnlyInAPipedOutputCounts(t *testing.T) {
	steps := []step{{"go test ./... | tail -2", 0, "FAIL\texample.com/a\t0.1s\nFAIL"}, {"go test ./...", 0, goOK}}
	if cs := kindsOf(claimsSeq(t, steps, "The tests failed."), "tests_fail"); len(cs) != 1 || !cs[0].Unproven {
		t.Errorf("want unproven, got %s", kindStatus(cs))
	}
}
