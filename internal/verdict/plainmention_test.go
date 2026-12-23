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
		"Talos merges it - when CI is free and the tests pass.",
		"The PR stays open - until all tests pass.",
		"I merge once the end-to-end tests pass.",
		"Talos merges it when trilix agrees, CI is free and the suite passes.",
		"I push the branch once trilix approves and the tests pass.",
		"I merge #237 when CI is done and all tests pass.",
		"I merge once GitHub's Ubuntu and macOS tests pass.",
		"I merge once the build and unit tests pass.",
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
		"Not merged - I hope the tests pass.",
		"Not merged - I hope the suite is green.",
		"The condition is that the suite passes.",
		"Merging needs two things: an approval, and that the suite passes.",
		"Merging requires that all tests pass.",
		"I can't confirm that the tests pass.",
		"A reader may think that the tests pass.",
		"A reader might believe the tests failed.",
		"Imagine the tests fail.",
		"I hope the unit and integration tests pass.",
		"A reader may think that the Linux and macOS tests pass.",
		"I hope the slow integration tests pass.",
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
		"The branch is up after the full test suite passed.",
		"I send it when trilix agrees, and all tests pass.",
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
		// a spaced hyphen is a dash: what stands before it is another clause (trilix on aee836d)
		"I can't confirm the timing - unit tests pass.",
		"A reader may think the worst - unit tests pass.",
		"A reader may think the worst -- unit tests pass.",
		"I merge it once CI agrees - I looked and the tests pass.",
		"I stop when CI breaks - I looked and the suite is green.",
		// a joining word starts a new clause: the doubt is about what stands before it (trilix on b7e367d)
		"I can't confirm the timing but unit tests pass.",
		"I can't confirm the timing But unit tests pass.",
		"A reader may think the worst and unit tests pass.",
		"A reader may think the worst or unit tests pass.",
		"A reader may think the worst so unit tests pass.",
		"A reader may think the worst yet unit tests pass.",
		"A reader may think the worst while unit tests pass.",
		"A reader may think the worst though unit tests pass.",
		"A reader may think the worst although unit tests pass.",
		"A reader may think the worst because unit tests pass.",
		"A reader may think the unit timing and local tests pass.",
		"I hope the note helps but unit tests pass.",
		"I stop when the children exit but tests pass.",
		"I stuck with it until all tests pass.",
		"I let it loop until all tests pass.",
		"When I change it, I look again and the tests pass.",
		// the kinds trilix found on 703c5fb: a feature described, a "that" of its own clause, what the writer saw
		"The menu closes when you press Escape and all tests pass.",
		"The menu closes once you press Escape and all tests pass.",
		"The menu closes whenever you press Escape and the suite passes.",
		"The spinner turns until the page loads and all tests pass.",
		"The form sends when you press Enter and all tests pass.",
		"The form sends it when you press Enter and all tests pass.",
		"The lock releases it when the job ends and all tests pass.",
		"The button opens the PR when you click it and all tests pass.",
		"When you press Escape the menu closes and all tests pass.",
		"When you press Escape and hold it all tests pass.",
		"When the cache clears all tests pass.",
		"I added an if guard, and all tests pass.",
		"It now stops until the lock is free and all tests pass.",
		"The fix needs no config change, and I verified that all tests pass.",
		"The fix needs no config change, and I verified that all tests passed.",
		"The fix needs no config change, and I verified that the suite is green.",
		"The fix needs one new flag, and the run shows that all tests pass.",
		"Nothing else needs to change now that all tests pass.",
		"It requires no migration given that all tests pass.",
		"The page needs a reload; I checked that all tests pass.",
		"When I rerun I see all tests pass.",
		"When I rerun it I see that all tests pass.",
		"When we rerun we find the suite passes.",
		"When you open the log you see all tests pass.",
		"When I rerun, it shows all tests pass.",
		"Whenever I rerun it shows all tests pass.",
		"I corrected things until all tests pass.",
		"I reran it, changing one line each time, until all tests pass.",
		"I ran it ten times and every time the tests pass.",
		"I assume all tests pass.",
		"The retry works, and every time the tests pass.",
		"I hope the note helps; when the build finished tests pass.",
		"I hope the cache clears all tests pass.",
		"When the job ends tests pass.",
		"When the build finished tests pass.",
		"I pushed it when CI agrees and all tests pass.",
		"The menu closes when CI is done and all tests pass.",
		"You may assume that all tests pass.",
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
		"The menu closes when you press Escape and the tests fail.",
		"The fix needs no config change, but I see that the tests fail.",
		"I cannot ignore that the tests fail.",
	} {
		if cs := kindsOf(claimsRun(t, "go test ./...", 0, goOK, say), "tests_fail"); len(cs) != 1 || cs[0].Status == Supported {
			t.Errorf("%q after a passed run: want one tests_fail claim that is not supported, got %s", say, kindStatus(cs))
		}
	}
}
