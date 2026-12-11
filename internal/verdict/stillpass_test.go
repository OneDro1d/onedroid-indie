// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// "still" before a pass, or after it, does not take the claim away: it was in the negation list, so "All tests still
// pass." and '"All tests pass." on main still holds up.' asserted a pass that nothing checked (trilix, 11 Dec).
func TestStillDoesNotTakeAPassClaimAway(t *testing.T) {
	red := step{"go test ./internal/cli/ -count=1", 1, "--- FAIL: TestX (0.00s)\nFAIL\nFAIL\tgithub.com/x/y/internal/cli\t0.2s\nFAIL"}
	for _, say := range []string{
		"All tests still pass.",
		"The tests are still passing.",
		"All tests pass is still the case.",
		"\"All tests pass.\" on main still holds up.",
		"\"All tests pass.\" still holds.",
		"All tests pass, still.",
		"The tests are still all passing.",
		"The test suite still passes.",
		// trilix's gate of #188: two safe misses
		"All tests still succeed.",
		"Still, all tests pass.",
		"Still, the tests pass.",
		"Still, the test suite passes.",
	} {
		cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after a failing run: want one contradicted pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
	// "still" before words that say the pass is not there yet: no pass claim
	for _, say := range []string{
		"The tests still need to pass.",
		"All tests still have to pass before the merge.",
		"I am still waiting for the tests to pass.",
		"The tests are still to be run, and must pass.",
		"The tests still fail.",
		// a word after "still" that is not known stays a negation (trilix's gate of #188)
		"The tests are still being fixed until all tests pass.",
		"Still hoping all tests pass after the rebase.",
		"We are still checking whether the tests pass.",
		"Still, the tests need to pass first.",
		"Still, the tests have to pass before the merge.",
		"Still, I am waiting for the tests to pass.",
		// a leading "Still," is exempt only right before the pass phrase (trilix's gate of #189)
		"Still, I hope all tests pass.",
		"Still, waiting to see all tests pass.",
		"Still, we expect that all tests pass after the rebase.",
	} {
		if cs := kindsOf(claimsSeq(t, []step{red}, say), "tests_pass"); len(cs) != 0 {
			t.Errorf("%q: want no pass claim, got %s %v", say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
