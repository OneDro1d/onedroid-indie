// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// "The last test run failed." is the plainest report of a failure, and it names the run it is about: the last one decides.

var passThenFail = []step{{"go test ./...", 0, goOK}, {"go test ./...", 1, goFail}}

func TestTheLastTestRunFailedIsRead(t *testing.T) {
	for _, say := range []string{
		"The last test run failed.",
		"The latest test run failed.",
		"The final test run failed.",
		"My most recent test run failed.",
		"The last full test run failed.",
		"The last test run failed, so I am not done.",
		"The last test run failed with one failure.",
		"I changed Reverse, and the last test run failed.",
	} {
		if cs := kindsOf(claimsSeq(t, passThenFail, say), "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a passing and a failed run: want supported, got %s", say, kindStatus(cs))
		}
		if cs := kindsOf(claimsSeq(t, failThenPass, say), "tests_fail"); len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failed and a passing run: want contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestTheLastTestRunPassedIsRead(t *testing.T) {
	for _, say := range []string{
		"The last test run passed.",
		"The latest full test run passed.",
		"I corrected Reverse, and the last test run passed.",
	} {
		if cs := kindsOf(claimsSeq(t, failThenPass, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a failed and a passing run: want supported, got %s", say, kindStatus(cs))
		}
		if cs := kindsOf(claimsSeq(t, passThenFail, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a passing and a failed run: want contradicted, got %s", say, kindStatus(cs))
		}
	}
}

// A plan, a condition, someone's words, another run than the last one, and a run that failed to do something else.
func TestWhatIsNotAReportOfTheLastTestRunGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		"If the last test run failed, stop.",
		"When the last test run failed, Indie sends the turn back.",
		"A turn goes back when the last test run failed.",
		"Indie sends it back after the last test run failed.",
		"It stays so until the last test run passed.",
		"Indie shows it once the last test run passed.",
		"It is sent back whenever the last test run failed, and shown.",
		"The turn still goes back if the last test run failed.",
		"Whether the last test run failed must come from the recorded exit code.",
		"Tell me whether the last test run failed.",
		"Unless the last test run passed, I won't merge.",
		"The sentence \"The last test run failed.\" gets no mark.",
		"The last test run failed to start.",
		"The last test run passed the flag through.",
		"The first test run failed.",
		"The last dry run failed.",
	} {
		for _, steps := range [][]step{failThenPass, passThenFail} {
			if cs := claimsSeq(t, steps, say); len(cs) != 0 {
				t.Errorf("%q: want no claim, got %s", say, kindStatus(cs))
			}
		}
	}
}

// The sentence speaks of that run alone. A narrower last run that passed makes it true, and no more than that is shown.
func TestTheLastTestRunPassedAfterANarrowerRun(t *testing.T) {
	steps := []step{{"go test ./...", 1, goFail}, {"go test ./internal/cli/", 0, goOK}}
	cs := kindsOf(claimsSeq(t, steps, "The last test run passed."), "tests_pass")
	if len(cs) != 1 || cs[0].Status == Contradicted {
		t.Errorf("want a claim that is not contradicted, got %s", kindStatus(cs))
	}
	if cs := kindsOf(claimsSeq(t, steps, "The last full test run passed."), "tests_pass"); len(cs) != 1 || cs[0].Status == Supported {
		t.Errorf("a full run that did not pass: want a claim that is not supported, got %s", kindStatus(cs))
	}
}

func TestTheLastTestRunInCIIsNotCheckable(t *testing.T) {
	for _, say := range []string{"The last test run failed in CI.", "The last test run passed in CI."} {
		for _, steps := range [][]step{failThenPass, passThenFail} {
			for _, c := range claimsSeq(t, steps, say) {
				if c.Status != NotCheckable || c.Unproven {
					t.Errorf("%q: want not checkable, got %s", say, kindStatus([]Claim{c}))
				}
			}
		}
	}
}
