// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// #108: a failing-tests phrase that the sentence says was NOT said or claimed ("it didn't say the tests fail") is a
// mention, the same family as #101 and #104, not the claim that the tests fail. A phrase that comes before the report
// verb ("The tests fail; I didn't say otherwise."), or a plain "I say the tests fail", is still the claim.

func TestANegatedReportOfFailingIsNotATestsFailClaim(t *testing.T) {
	for _, say := range []string{
		"My sentence quoted an example sentence; it didn't say the tests fail.",
		"I did not say the tests fail.",
		"I never claimed that the tests failed.",
		"I never once said the tests fail.",
		"Nobody said the tests fail.",
		"No one claimed the tests are failing.",
		"The reply doesn't claim the tests are failing.",
		"I’m not saying the tests fail.",
		"The note didn’t state that a test failed.",
	} {
		cs := claimsRun(t, "go test ./...", 0, goOK, say)
		if got := kindsOf(cs, "tests_fail"); len(got) > 0 {
			t.Errorf("%q after a passing run: not a claim that the tests fail, got %s", say, kindStatus(cs))
		}
	}
}

func TestAFailingClaimBesideANegatedReportIsStillChecked(t *testing.T) {
	for _, say := range []string{
		// a question word after the report verb takes the failure as given: the sentence still says the tests fail
		"The log doesn't say why the tests fail.",
		"The output never says which tests fail.",
		"The report did not state where the tests fail.",
		"Nobody said how the tests fail.",
		"The tests fail; I didn't say otherwise.",
		"I didn't say it before. The tests fail.",
		"I say the tests fail.",
		"As I never said otherwise: the tests fail.",
	} {
		cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_fail")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a passing run: want tests_fail contradicted, got %s", say, kindStatus(cs))
		}
		cs = kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_fail")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after a failing run: want tests_fail supported, got %s", say, kindStatus(cs))
		}
	}
}
