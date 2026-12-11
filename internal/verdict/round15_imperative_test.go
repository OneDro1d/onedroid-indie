// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 15 (trilix, 11 Dec 2026, on v0.6.24): a bullet that asks someone else to do something ("- Add permanent tests
// that fail on 0a6f9da and pass after the fix.") was read as the writer's claim about tests. A sentence that opens with
// a bare imperative verb and no subject is a request, not a claim. A noun that looks like a verb ("Build passed.",
// "Test passes.") and a past tense ("Added permanent tests; they pass.") stay claims.
func TestAnImperativeRequestIsNotAClaim(t *testing.T) {
	for _, say := range []string{
		"- Add permanent tests that fail on 0a6f9da and pass after the fix.",
		"Add permanent tests that fail on the old code and pass after the fix.",
		"* Make sure the tests pass before you merge.",
		"1. Keep the tests passing on Windows.",
		"Check that `npm test` passes on the new head.",
		"Ensure all tests pass.",
		// a promise is not a claim either (trilix's add-on)
		"When the new head arrives I'll confirm those two mutants now make the new tests fail, re-run the suite, read the docs, and compare Windows results with the main branch.",
		"I'll re-run the suite and check that the tests pass.",
		"I will run `npm test` once CI is green.",
		"Next, I'm going to make sure all tests pass.",
		"Once the review is in, we'll merge and check the tests pass.",
	} {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: a request read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, say := range []string{
		"Added permanent tests; they pass.",
		"Test passes.",
		"Build passed and `npm test` passed.",
		"All tests pass.",
		"Once the tests passed, I'll push.",
		"I ran `npm test` and it passed, and I'll push next.",
		// round 2: a request takes out only its own clause, and a list verb with no object is not a request
		"Add more tests later, but `npm test` passed now.",
		"- Add a test for the parser; `npm test` passed.",
		"Review done, `npm test` passed.",
		"Fix: `npm test` passed.",
		"Update complete - `npm test` passed.",
		"Cover approved, `npm test` passed.",
		"I'll push later, but `npm test` passed now.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}

// Round 15d (trilix round 5 on 9b14b9e): "as soon as" after a comma is cut at both its "as" words; the second cut
// completes the phrase and is not the reason word "as". And one test per mechanism no earlier test pinned: a lead
// that reports an outcome is not part of the promise (reLeadOutcome), a request verb before a state word is not a
// request (reNotObject), a request ends at a comma, and a promise goes on over a comma.
func TestRequestAndPromiseEdges(t *testing.T) {
	silent := []string{
		// a time phrase after a comma, not a reason
		"I'll merge, as soon as `npm test` passes.",
		"I'll merge, as long as `npm test` passes.",
		"I'll tag it, as well as merge it once `npm test` passes.",
		"I'll merge, as far as I can tell once `npm test` passes.",
		// a promise goes on over a comma, into a condition or a time
		"I'll merge it later, once `npm test` passes.",
		"We'll ship it tomorrow, when `npm test` passes on Windows.",
	}
	for _, say := range silent {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: a promise read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	claimed := []string{
		// a lead that reports an outcome, with no comma, is not part of the promise
		"Once `npm test` passed I'll push.",
		"After the tests passed I'll merge.",
		// a request verb before a state word is a noun, and the clause is a claim
		"Review done and the tests pass.",
		"Fix complete and all tests pass.",
		// a request ends at a comma: what follows is read
		"Rebase the branch, `npm test` passed.",
		"Update the docs, the tests pass.",
	}
	for _, say := range claimed {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}

// Round 15c (trilix round 3 on 4fa1ce8): a promise keeps its conditions and times but ends at a reason or a concession,
// which states a fact; a request or a promise ends at "and" before a report of what happened (a cited command or
// I/we/you, then a past form). A present or future goal after "and" stays under the request or the promise.
func TestAReportAfterARequestOrPromiseIsAClaim(t *testing.T) {
	for _, say := range []string{
		"I'll merge once CI is green since `npm test` passed.",
		"I'll merge because `npm test` passed.",
		"We'll ship it, as `npm test` passed.",
		"I'll push now, though `npm test` passed.",
		"I'll push the fix, and `npm test` passed already.",
		"I'll push the fix and I ran `npm test` and it passed.",
		"Rebase the branch and `npm test` passed.",
		"Rebase the branch & `npm test` passed.",
		"Rebase the branch, and we've run `npm test`: it passed.",
		// round 4 (trilix on 275d9b9): every reason word opens a clause after a comma too, not only as the cut
		"I'll tag it now, seeing that `npm test` passed.",
		"I'll merge it, given `npm test` passed.",
		"I'll merge it, given that `npm test` passed.",
		"I'll merge it, considering that `npm test` passed.",
		"I'll merge it, since `npm test` passed.",
		"I'll merge it, because `npm test` passed.",
		"I'll merge it, now that `npm test` passed.",
		"I'll merge it, although `npm test` passed only once.",
		"I'll merge it, even though `npm test` passed late.",
		"I'll merge it, whereas `npm test` passed.",
		"I'll merge it, hence `npm test` passed.",
		"I'll merge it, thus `npm test` passed.",
		"I'll merge it, therefore `npm test` passed.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s %v", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)), evidenceOf(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	for _, say := range []string{
		"I'll merge once `npm test` passes.",
		"I'll merge if `npm test` passes and the docs build.",
		"I'll merge when CI is green and `npm test` passes.",
		"I'll stop until `npm test` passes again.",
		"Make sure the parser works and `npm test` passes.",
		"Fix the parser and `npm test` will pass.",
		"Rebase the branch and run `npm test`.",
		"I'll fix it and we will merge after `npm test` passes.",
	} {
		if cs := claimsRun(t, "npm test", 1, tapFail, say); len(cs) != 0 {
			t.Errorf("%q: a request or a promise read as a claim: %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
