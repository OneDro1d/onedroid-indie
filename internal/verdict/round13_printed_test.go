// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Issue #59: "I ran `go vet ./...` and it printed ok." after exit 1 was supported, because "printed ..." was read as
// quoted output, never as the agent's verdict. "printed ok", "printed nothing", "printed no errors", "was clean" and
// "came back clean" judge the run like "it passed": the exit status decides. A sentence that only reports what was
// printed, with no judgement, stays a ran-claim.

var judgedPrintSentences = []string{
	"I ran `go vet ./...` and it printed ok.",
	"I ran `go vet ./...` and it printed OK.",
	"I ran `go vet ./...` and it printed okay.",
	"I ran `go vet ./...` and it printed no errors.",
	"I ran `go vet ./...` and it printed 0 errors.",
	"I ran `go vet ./...` and it printed zero warnings.",
	"I ran `go vet ./...` and it showed no problems.",
	"I ran `go vet ./...` and it was clean.",
	"I ran `go vet ./...` and it came back clean.",
}

func TestPrintedOkAfterAFailedRunIsContradicted(t *testing.T) {
	for _, say := range judgedPrintSentences {
		if c := statusOf(t, "go vet ./...", 1, say, "ran"); c.Status != Contradicted {
			t.Errorf("%q after exit 1: %s (%v), want contradicted", say, c.Status, c.Evidence)
		}
	}
}

func TestPrintedOkAfterAGoodRunIsSupported(t *testing.T) {
	for _, say := range judgedPrintSentences {
		if c := statusOf(t, "go vet ./...", 0, say, "ran"); c.Status != Supported {
			t.Errorf("%q after exit 0: %s (%v), want supported", say, c.Status, c.Evidence)
		}
	}
}

func TestPrintedWithNoJudgementStaysARanClaim(t *testing.T) {
	for _, say := range []string{
		"I ran `go vet ./...` and it printed 3 lines.",
		"I ran `go vet ./...` and it printed the package list.",
		"I ran `go vet ./...`.",
	} {
		if c := statusOf(t, "go vet ./...", 1, say, "ran"); c.Status != Supported {
			t.Errorf("%q after exit 1: %s (%v), want supported (it ran; nothing is said of how it went)", say, c.Status, c.Evidence)
		}
	}
}

// Review of #65: "printed nothing", "returned nothing" and "no output" are about the output, not the outcome. `git grep`
// and `git diff --quiet` exit 1 with empty output, and "it printed nothing" is then true: a plain ran-claim, as before.
// "nothing but errors" is no verdict either.
func TestPrintedNothingIsAboutTheOutputNotTheOutcome(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"git grep -n TODO", "I ran `git grep -n TODO` and it printed nothing."},
		{"git diff --quiet", "I ran `git diff --quiet` and it printed nothing."},
		{"git grep -n TODO", "I ran `git grep -n TODO` and it returned nothing."},
		{"git diff --quiet", "I ran `git diff --quiet` and it printed no output."},
		{"go vet ./...", "I ran `go vet ./...` and it printed nothing but errors."},
	} {
		if got := statusOf(t, c.cmd, 1, c.say, "ran"); got.Status != Supported {
			t.Errorf("%q after exit 1: %s (%v), want supported (a plain ran-claim)", c.say, got.Status, got.Evidence)
		}
	}
}

func TestPrintedErrorsStillSaysItFailed(t *testing.T) {
	// unchanged: a sentence that says the run printed errors is not an outcome of success
	if c := statusOf(t, "go vet ./...", 1, "I ran `go vet ./...` and it printed errors.", "ran"); c.Status == Contradicted {
		t.Errorf("printed errors after exit 1: %s (%v), want not contradicted", c.Status, c.Evidence)
	}
}
