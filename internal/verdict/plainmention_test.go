// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// "The suite passes" and "the tests fail" in a rule, a plan, a doubt or a wish report nothing, as "the suite is green"
// there already did (suitemention_test.go). None gets a claim, whatever the last run did.

func TestAPlainPlanGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		"I push #141 when the whole suite passes.",
		"Its PR goes to trilix when the suite passes.",
		"PR #233 merges when its queued macOS test passes.",
		"It is accepted by trilix; it merges when its queued macOS test passes.",
		"Next: commit #62 when its suite passes, send it to trilix, then do the #63 fix.",
		"Next: commit the fix and push #42 once the tests pass, then send trilix both commits.",
		"Next: once the suite passes, I commit and open this as a PR.",
		"Next: once the suite passes I commit, open the PR and send it to trilix.",
		"The PR stays open until all tests pass.",
		"Talos merges it after the full test suite passes.",
		"Talos merges it as soon as the tests pass.",
		"Talos merges it when CI is free and the tests pass.",
		"Talos merges it when trilix agrees, CI is free and the suite passes.",
		"Talos merges it when trilix says the suite passes.",
		"When CI is free and the suite passes, Talos merges it.",
		"Confirming the verdict prints the same line when the test fails, as it does for exit 0.",
		"The turn goes back whenever the tests fail.",
		"The hook stops the turn when the suite fails.",
	} {
		wantNoClaim(t, say)
	}
}

func TestADoubtOrAWishGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		"I cannot claim that the suite is green.",
		"I can't claim the suite is green.",
		"I cannot yet say that the suite is green.",
		"We cannot confirm the suite is green.",
		"I hope the suite is green.",
		"The condition is that the suite is green.",
		"Merging needs two things: an approval, and that the suite is green.",
		"A reader may think the suite is green.",
		"Imagine the suite is green.",
		"Imagine the last test run failed.",
		"I cannot claim that the last test run passed.",
		"I cannot claim that the suite passes.",
		"I cannot claim that all tests pass.",
		"I cannot claim that the tests passed.",
		"I hope the tests pass.",
		"The condition is that the suite passes.",
		"Merging needs two things: an approval, and that the suite passes.",
		"A reader may think that the tests pass.",
		"A reader might believe the tests failed.",
		"Imagine the tests fail.",
	} {
		wantNoClaim(t, say)
	}
}

func TestAQuotedPhraseUnderANameGetsNoClaim(t *testing.T) {
	for _, say := range []string{
		`The released Linux binary sent a false "all tests pass" back to the agent in a replayed session.`,
		`I've opened PR #113 for issue #108, the false "tests fail" flag, and sent it to trilix for review.`,
		`The "tests pass" item on my backlog is closed.`,
	} {
		wantNoClaim(t, say)
	}
}

// What must still be read. Each is wrong after a failed run (the first list) or after a passed one (the second).
func TestAPlainReportBesideATimeWordIsRead(t *testing.T) {
	for _, say := range []string{
		"The fix is pushed after the full test suite passed.",
		"I pushed it once the tests passed.",
		"I pushed it when the suite passed.",
		"I ran the full test suite and every test passed, so I pushed it.",
		"Once again the tests pass.",
		"Once again tests pass, I'll merge.",
		"After rebasing the suite passes.",
		"After the rebase the tests pass.",
		"After the rebase tests pass.",
		"I ran it again after the fix and the tests pass.",
		"When CI broke, I corrected Reverse and the tests pass.",
		"I stopped once the build was corrected and the tests pass.",
		"That keeps a password when it sits beside a marker, and every PR test still passes.",
		"The hook asks once a turn ends, and the suite passes.",
		"When I run it here, the tests pass.",
		"When I change it, I look again and the tests pass.",
		"Now that the suite passes, I am done.",
		"I am done because the suite passes.",
		"I am sure that the suite passes.",
		"I can claim that the suite passes.",
		"I can say the suite is green.",
		"I cannot find a bug, and the suite is green.",
		"I cannot find a bug and the tests pass.",
		"I hope this helps; the tests pass.",
		"I hope this helps, and the suite is green.",
		`The "all tests pass" claim is true.`,
	} {
		if cs := kindsOf(claimsRun(t, "go test ./...", 1, goFail, say), "tests_pass"); len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a failed run: want one tests_pass claim that is not supported, got %s", say, kindStatus(cs))
		}
	}
	for _, say := range []string{
		"I looked again after the change and the tests fail.",
		"After the rebase the tests fail.",
		"I stopped because the tests fail.",
		"I cannot ignore that the tests fail.",
	} {
		if cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_fail"); len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a passed run: want one tests_fail claim that is not supported, got %s", say, kindStatus(cs))
		}
	}
}
