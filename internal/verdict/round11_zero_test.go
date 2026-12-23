// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 11 (item 3): "0 failed" and "no failures" say there are none. A sentence that says the tests pass and adds that none
// failed is a tests_pass claim, judged against the last run as ever (supported after a full passing run, contradicted after a
// failing one). It is neither a mixed outcome nor a sentence that loses its claim. With a number ("All 12 tests pass (0
// failed).") the number is read against the run too: allcount_test.go.

func TestZeroFailurePhrasesKeepTheTestsPassClaim(t *testing.T) {
	for _, r := range r10Runners {
		c := "`" + r.cmd + "`"
		for _, say := range []string{
			"All tests pass, 0 failed.",
			"All tests pass (3 packages, 0 failed).",
			"All tests pass with 0 failures.",
			"Tests pass: 0 failed, 0 errors.",
			"All tests pass (0 failures).",
			"All tests pass; 0 failed.",
			"All tests pass - 0 failed.",
			"All tests pass (no failures).",
			"All tests pass with no failures.",
			"All tests pass, no failures.",
			"Tests pass: no failures, no errors.",
			"The tests pass, zero failed.",
			"All tests are green (0 failed, 0 skipped).",
			"The test suite passes (0 failed).",
			c + " passes (0 failed).",
			c + " passes, 0 failed.",
			c + " passes with 0 failures.",
			c + " passes (3 packages, 0 failed).",
		} {
			cs := claimsRun(t, r.cmd, 0, r.ok, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
				t.Errorf("%s %q after a passing run: want one supported tests_pass, got %s", r.name, say, kindStatus(cs))
			}
			for _, k := range []string{"mixed_outcome", "loose_quantity"} {
				if len(kindsOf(cs, k)) > 0 {
					t.Errorf("%s %q: not a %s sentence, got %s", r.name, say, k, kindStatus(cs))
				}
			}
			cs = claimsRun(t, r.cmd, 1, r.fail, say)
			if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Contradicted {
				t.Errorf("%s %q after a failing run: want one contradicted tests_pass, got %s", r.name, say, kindStatus(cs))
			}
		}
	}
}

// go test ./... named without backticks (the program and its arguments as words).
func TestGoTestNamedInProseWithZeroFailed(t *testing.T) {
	say := "go test ./... passes (0 failed)."
	cs := claimsRun(t, "go test ./...", 0, goOK, say)
	if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Supported {
		t.Errorf("%q after a passing run: got %s", say, kindStatus(cs))
	}
	cs = claimsRun(t, "go test ./...", 1, goFail, say)
	if got := kindsOf(cs, "tests_pass"); len(got) != 1 || got[0].Status != Contradicted {
		t.Errorf("%q after a failing run: got %s", say, kindStatus(cs))
	}
}

// A real failure beside the pass stays a mixed outcome: set aside whole.
func TestARealFailureBesideThePassIsStillMixed(t *testing.T) {
	r10Check(t, func(r r10Runner) []string {
		return []string{
			"All tests pass, 1 failed.",
			"All tests pass (2 failed).",
			"Tests pass but 3 tests failed.",
			"All tests pass, 2 failed.",
		}
	})
}
