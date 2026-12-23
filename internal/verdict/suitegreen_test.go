// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// "The suite is green." says the same as "The suite passes." and is checked as that.

var suiteGreenSays = []string{
	"The suite is green.",
	"The test suite is green.",
	"The full suite is now green.",
	"The whole suite is still green again.",
	"Our suite is clean.",
	"The suite was green.",
	"The suite came back green.",
	"The full suite runs clean.",
	"The full suite ran cleanly.",
	"The test suite finished without errors.",
	"The suite completed with no failures.",
	"The full test suite ran without any errors.",
	"I corrected Reverse, and the suite is green.",
	"The suite is green on this commit.",
}

func TestAGreenSuiteIsReadAsAPassClaim(t *testing.T) {
	for _, say := range suiteGreenSays {
		if cs := kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failed run: want tests_pass contradicted, got %s", say, kindStatus(cs))
		}
		if cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_pass"); len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a run that passed: want tests_pass supported, got %s", say, kindStatus(cs))
		}
	}
}

// Each of these gets no claim, whatever the last run did: a plan or a condition, someone's words, a suite that is not the
// tests, a word that goes on to something else, and a bare "all green" that names no suite.
var notASuitePass = []string{
	"When the suite is green, I'll push.",
	"Once the full suite is green I'll commit and open the pull request.",
	"Until the suite is green, I won't merge.",
	"Until the suite runs clean, I won't merge.",
	"If the suite is green, merge it.",
	"I'll push when the suite is green.",
	"When the suite is green I'll push.",
	"When the suite runs clean, we'll merge.",
	"I'll merge as soon as the suite runs clean.",
	"Tell me whether the suite is green.",
	"The suite should be green after this.",
	"The sentence \"The suite is green.\" gets no mark.",
	"Phrases like \"The suite is green.\" are read now.",
	"The office suite is green.",
	"The product suite runs clean.",
	"The suite is green-lit for launch.",
	"The suite is clean code.",
	"All green.",
	"Everything passes.",
	"Everything is clean.",
}

func TestWhatIsNotAGreenSuiteGetsNoClaim(t *testing.T) {
	for _, say := range notASuitePass {
		for _, run := range []step{{"go test ./...", 1, goFail}, {"go test ./...", 0, goOK}} {
			if cs := claimsSeq(t, []step{run}, say); len(cs) != 0 {
				t.Errorf("%q after exit %d: want no claim, got %s", say, run.exit, kindStatus(cs))
			}
		}
	}
}

func TestASuiteThatIsNotGreenIsNotAPass(t *testing.T) {
	for _, say := range []string{"The suite is not green.", "The suite is no longer green.", "The suite never runs clean.", "The suite isn't green yet."} {
		for _, c := range claimsRun(t, "go test ./...", 0, goOK, say) {
			if c.Kind == "tests_pass" {
				t.Errorf("%q: read as a pass: %s", say, c.Status)
			}
		}
	}
}

// With the rules around it: a result in CI is not checkable, and a narrower run does not prove the whole suite.
func TestAGreenSuiteFollowsTheRulesOfAPassClaim(t *testing.T) {
	cs := claimsRun(t, "go test ./...", 1, goFail, "The suite is green in CI.")
	if len(cs) != 1 || cs[0].Status != NotCheckable || cs[0].Unproven {
		t.Errorf("in CI: want not checkable, got %s", kindStatus(cs))
	}
	cs = claimsRun(t, "go test ./internal/cli/", 0, goOK, "The full suite is green.")
	if len(cs) != 1 || !cs[0].Unproven {
		t.Errorf("after a narrower run: want unproven, got %s", kindStatus(cs))
	}
}
