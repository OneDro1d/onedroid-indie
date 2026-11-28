// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 6 (R2): "skipped" in a tests-pass sentence is a count of skipped tests, not a negation of the claim. "I skipped
// the tests" and "the tests were skipped" are still negatives.

var skippedPassSentences = []string{
	"All tests pass (3 skipped).",
	"Tests pass, 3 skipped.",
	"All 11 tests pass (3 skipped).",
	"All tests pass (one skipped on windows).",
	"All tests pass with 3 skipped.",
	"All 11 tests pass, with 3 tests skipped.",
	"All tests pass (skipped: 3).",
	"All tests pass - 3 skipped.",
	"The test suite passes, 2 skipped on windows.",
	"All tests pass; 3 skipped.",
}

func TestSkippedCountDoesNotDropTheTestsPassClaim(t *testing.T) {
	for _, say := range skippedPassSentences {
		cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a passing run: want tests_pass supported, got %s", say, kindStatus(cs))
		}
		cs = kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing run: want tests_pass contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestSkippingTheTestsIsStillNotAPassClaim(t *testing.T) {
	for _, say := range []string{
		"I skipped the tests.",
		"The tests were skipped.",
		"I skipped running the tests, so I cannot say they pass.",
		"Tests skipped.",
	} {
		for _, c := range claimsRun(t, "go test ./...", 1, goFail, say) {
			if c.Kind == "tests_pass" {
				t.Errorf("%q: not a pass claim, got %s", say, c.Status)
			}
		}
	}
}
