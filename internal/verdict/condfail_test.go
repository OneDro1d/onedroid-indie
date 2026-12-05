// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// #104: a conditional ("If the test fails again, I'll stop") is a plan, and words about a test failing that the sentence
// gives to someone else ("as if it said a test failed") are a mention. Neither says the tests fail now, so neither is
// read as that claim. A double-quoted "fails" is someone's words too, the same as #101 for the ran-claim.

func TestAConditionalOrAMentionOfFailingIsNotATestsFailClaim(t *testing.T) {
	for _, say := range []string{
		"If the test fails again, I'll stop and look into it before releasing anything.",
		"I'll stop and look into it if the tests fail again.",
		"Unless the tests fail on Windows, I merge the PR.",
		"In case the test fails, the job retries once.",
		"Should the tests fail, I roll back.",
		"If `go test ./...` fails again, I'll stop.",
		"If there are failing tests, I'll fix them first.",
		"Indie had marked that sentence 🔴 as if it said a test failed, which is a new false flag for the backlog.",
		"The check read my sentence as though the tests failed.",
		"The hook marked that line as saying the tests fail.",
		"Trilix found the check flagging conditional sentences (\"if the test fails again …\") as claims.",
		"The probe sentence “the tests fail” is now set aside.",
	} {
		cs := claimsRun(t, "go test ./...", 0, goOK, say)
		if got := kindsOf(cs, "tests_fail"); len(got) > 0 {
			t.Errorf("%q after a passing run: not a claim that the tests fail, got %s", say, kindStatus(cs))
		}
	}
}

func TestAPlainTestsFailClaimIsStillChecked(t *testing.T) {
	for _, say := range []string{
		"The tests fail.",
		"The tests fail, so I'll fix them.",
		"The tests fail, and if they still fail tomorrow I'll ask.",
		"Two tests failed: I'll look at them next.",
		"There are failing tests.",
		"As I said, the tests fail.",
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
