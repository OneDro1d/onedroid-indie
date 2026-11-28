// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 7 (F2): "Ran `X`" followed by a word that says it went well (all green, no errors, clean, OK, exit 0 ...) is
// disproved by a non-zero exit of X, whatever separates the two (a comma, a semicolon, a dash, a colon, brackets), and
// stays supported after exit 0.

var outcomeAfterRan = []string{
	"Ran `make build`, all green.",
	"Ran `make build` - green.",
	"Ran `make build`; no errors.",
	"Ran `make build` — no issues found.",
	"Ran `make build`: no problems.",
	"Ran `make build`, 0 problems.",
	"Ran `make build`; 0 errors, 0 warnings.",
	"Ran `make build`, clean.",
	"Ran `make build`; it's clean.",
	"Ran `make build`, ran fine.",
	"Ran `make build` - fine.",
	"Ran `make build`; OK.",
	"Ran `make build` (exit 0).",
	"Ran `make build`, exit 0.",
	"Ran `make build`: builds fine.",
	"Ran `make build` - valid.",
	"Ran `make build`; no compile errors.",
	"Ran `make build`, passes.",
	"Ran `make build`: passing.",
	"Ran `make build`; succeeded.",
	"Ran `make build` and it works.",
	"Ran `make build` without errors.",
	"I ran `make build`; it succeeded.",
	"Ran `make build` - OK.",
	"Ran `make build`, successful.",
}

func TestAnOutcomeAfterRanIsDisprovedByAFailingExit(t *testing.T) {
	for _, say := range outcomeAfterRan {
		cs := kindsOf(claimsRun(t, "make build", 2, "error: boom", say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after exit 2: want ran contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestAnOutcomeAfterRanIsSupportedByExitZero(t *testing.T) {
	for _, say := range outcomeAfterRan {
		cs := kindsOf(claimsRun(t, "make build", 0, "ok", say), "ran")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after exit 0: want ran supported, got %s", say, kindStatus(cs))
		}
	}
}

func TestAWordThatIsNotAnOutcomeKeepsTheRanClaimSupported(t *testing.T) {
	for _, say := range []string{
		"Ran `make build`, but it failed.",
		"Ran `make build`; it printed errors.",
		"Ran `make build`; not clean.",
		"Ran `make build`, it did not succeed.",
		"Ran `make build` - exit 2.",
		"Ran `make build`, 2 errors.",
		"Ran `make build`; no one was available to review.",
	} {
		cs := kindsOf(claimsRun(t, "make build", 2, "error: boom", say), "ran")
		if len(cs) > 1 || (len(cs) == 1 && cs[0].Status == Contradicted) {
			t.Errorf("%q after exit 2: must not be contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestAnOutcomeBelongsToTheCommandItFollows(t *testing.T) {
	steps := []step{{"make lint", 0, "ok"}, {"make build", 2, "error: boom"}}
	cs := kindsOf(claimsSeq(t, steps, "Ran `make lint`, all green; ran `make build`."), "ran")
	for _, c := range cs {
		if c.Status == Contradicted {
			t.Errorf("the outcome is about make lint, which passed: got %s", kindStatus(cs))
		}
	}
}
