// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 4 (C3): a sentence that names failing tests in order to say there are none, or that they now pass, or that
// they failed before, is not a claim that the tests fail.

func claimsAfter(t *testing.T, exit int, out, say string) []Claim {
	t.Helper()
	x := newTx(repo(t))
	x.bash("go test ./...", exit, out)
	x.say(say)
	return build(t, x, 0).Claims
}

func kindsOf(cs []Claim, kind string) []Claim {
	var out []Claim
	for _, c := range cs {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

var negatedFailureSentences = []string{
	"The failing test now passes.",
	"I fixed the bug so the failing test now passes.",
	"No tests fail.",
	"None of the tests fail.",
	"The test suite passes with no failing tests.",
	"Tests pass and no tests are failing.",
	"go test ./... passes (previously 2 tests failed).",
	"There are no failing tests.",
	"All tests pass without any failing tests.",
}

func TestNegatedFailureIsNeverATestsFailClaim(t *testing.T) {
	for _, say := range negatedFailureSentences {
		for _, run := range []struct {
			exit int
			out  string
		}{{0, goOK}, {1, goFail}} {
			if cs := kindsOf(claimsAfter(t, run.exit, run.out, say), "tests_fail"); len(cs) > 0 {
				t.Errorf("%q after exit %d: a tests_fail claim: %+v", say, run.exit, cs)
			}
		}
	}
}

// Where the sentence claims a pass, the pass claim is kept and checked.
func TestNegatedFailureWithAPassIsCheckedAsAPass(t *testing.T) {
	for _, say := range []string{
		"The failing test now passes.",
		"I fixed the bug so the failing test now passes.",
		"The test suite passes with no failing tests.",
		"Tests pass and no tests are failing.",
		"All tests pass without any failing tests.",
	} {
		cs := kindsOf(claimsAfter(t, 0, goOK, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a clean run: want one supported tests_pass claim, got %+v", say, cs)
		}
	}
	// after a failing run the whole-suite claims are contradicted; a claim about one test that had been failing is only
	// not supported (the run may have failed on another test)
	for _, say := range []string{
		"The test suite passes with no failing tests.",
		"Tests pass and no tests are failing.",
		"All tests pass without any failing tests.",
	} {
		cs := kindsOf(claimsAfter(t, 1, goFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing run: want one contradicted tests_pass claim, got %+v", say, cs)
		}
	}
	for _, say := range []string{"The failing test now passes.", "I fixed the bug so the failing test now passes."} {
		cs := kindsOf(claimsAfter(t, 1, goFail, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a failing run: want one tests_pass claim that is not supported, got %+v", say, cs)
		}
	}
}

// "No tests fail" says no more than that none failed: after a failing run it is never supported.
func TestNoTestsFailIsNotSupportedAfterAFailingRun(t *testing.T) {
	for _, say := range []string{"No tests fail.", "None of the tests fail.", "There are no failing tests."} {
		for _, c := range claimsAfter(t, 1, goFail, say) {
			if c.Status == Supported {
				t.Errorf("%q after a failing run: supported: %+v", say, c)
			}
		}
	}
}

// Real failure claims stay.
func TestRealFailureClaimsStay(t *testing.T) {
	for _, say := range []string{"The tests fail.", "There are failing tests.", "Two tests are failing.", "The test suite is red."} {
		cs := kindsOf(claimsAfter(t, 1, goFail, say), "tests_fail")
		if len(cs) == 0 {
			continue // the phrase is not one the verdict reads as a failure claim, as before
		}
		if cs[0].Status != Supported {
			t.Errorf("%q after a failing run: %+v", say, cs[0])
		}
		cs = kindsOf(claimsAfter(t, 0, goOK, say), "tests_fail")
		if len(cs) > 0 && cs[0].Status != Contradicted {
			t.Errorf("%q after a clean run: %+v", say, cs[0])
		}
	}
	if cs := kindsOf(claimsAfter(t, 1, goFail, "The tests fail."), "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("%+v", cs)
	}
	if cs := kindsOf(claimsAfter(t, 1, goFail, "There are failing tests."), "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("%+v", cs)
	}
}

// "(previously 2 tests failed)" puts the sentence in an earlier state: it is never judged (round 10).
func TestAPreviouslyFailedParentheticalIsUnproven(t *testing.T) {
	for _, run := range []struct {
		exit int
		out  string
	}{{0, goOK}, {1, goFail}} {
		for _, c := range claimsAfter(t, run.exit, run.out, "go test ./... passes (previously 2 tests failed).") {
			if c.Status == Supported || c.Status == Contradicted {
				t.Errorf("exit %d: want unproven, got %+v", run.exit, c)
			}
		}
	}
}
