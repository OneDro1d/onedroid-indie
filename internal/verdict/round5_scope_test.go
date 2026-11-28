// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 5 (F2): a sentence whose subject narrows the scope ("the auth tests", "my new test") is not a claim about the
// whole suite. When the last run failed, the record does not disprove it: unproven, never contradicted. When the run
// passed it is supported as before. An unscoped claim keeps its behaviour.

var scopedPassSentences = []string{
	"The auth tests pass.",
	"The new tests pass.",
	"My new test passes.",
	"The regression test passes.",
	"The frontend tests pass.",
	"Tests for the auth package pass.",
	"All tests pass (except the flaky network ones).",
	"Every test passes apart from the two slow ones.",
	"The added tests are green.",
}

func TestScopedTestsPassIsUnprovenWhenTheLastRunFailed(t *testing.T) {
	for _, say := range scopedPassSentences {
		cs := kindsOf(claimsAfter(t, 1, goFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q after a failing run: want unproven, got %+v", say, cs)
		}
	}
}

func TestScopedTestsPassIsSupportedAsBeforeWhenTheRunPassed(t *testing.T) {
	for _, say := range scopedPassSentences {
		cs := kindsOf(claimsAfter(t, 0, goOK, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a passing run: want supported, got %+v", say, cs)
		}
	}
}

func TestUnscopedTestsPassStillContradictedByAFailingRun(t *testing.T) {
	for _, say := range []string{
		"All tests pass.",
		"Tests pass.",
		"The test suite passes.",
		"All the tests pass.",
		"All the unit tests pass.",
		"The tests pass.",
	} {
		cs := kindsOf(claimsAfter(t, 1, goFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing run: want contradicted, got %+v", say, cs)
		}
	}
}
