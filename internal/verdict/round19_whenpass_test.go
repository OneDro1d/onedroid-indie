// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 19 (seen live twice in v0.6.28's Stop check, 11 Dec 2026): "When `npm test` passes, I'll open the PR." was
// read as a pass claim. A pass in the present tense ("passes", "pass") under a word of time ("when", "once", "as soon
// as", "after", "until", "before") whose main clause is a plan ("I'll", "we will", "I'd") says what will follow, as
// "if" does (round 18). In the past tense it reports: "When I reran it, `npm test` passed." and "Once `npm test` passed
// I pushed the branch." stay claims.
func TestAPresentPassUnderWhenWithAPlanIsNoClaim(t *testing.T) {
	for _, say := range []string{
		"When `npm test` passes, I'll open the PR.",
		"When the tests pass, I'll open the PR.",
		"When the suite passes, I will open the PR.",
		"Once `npm test` passes, we'll merge.",
		"As soon as the tests pass, I'll tag it.",
		"After `npm test` passes, I'll push.",
		"I'll open the PR when `npm test` passes.",
		"I will merge once the tests pass.",
		"We'll tag it as soon as `npm test` passes.",
		"I'll wait until `npm test` passes.",
		"When `npm test` passes, I'd merge.",
		// round 19b (trilix's holdouts): the subject may carry one adjective, the verb an adverb after it
		"When `npm test` passes, I'm going to merge.",
		"As soon as `npm test` passes, I'll tag v1.",
		"Once `npm test` passes again, I'll open the PR.",
		"When the updated suite passes, I'll open the PR.",
		// round 19c: a bare noun, or a determiner and one word before it
		"When tests pass, I'll merge.",
		"Once CI passes, I'll merge.",
		"When the integration tests pass, I'll merge.",
		"When all the unit tests pass, I'll merge.",
		// round 19d (trilix on 5dea975): the plan may be a refusal, a suggestion or what can follow
		"Until `npm test` passes, I won't merge.",
		"Until the tests pass, we will not merge.",
		"Once the tests pass, let's merge.",
		"When `npm test` passes, we can merge.",
		"When `npm test` passes, I should tag it.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): a plan read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// a past pass under a word of time reports, and so does a present pass with no plan in the sentence
	for _, say := range []string{
		"When I reran it, `npm test` passed.",
		"Once `npm test` passed I pushed the branch.",
		"When `npm test` passed, I opened the PR.",
		"After `npm test` passed, I'll push.",
		"`npm test` passes now, so I'll open the PR.",
		"`npm test` passes; when CI agrees, I'll merge.",
		"I'll open the PR: `npm test` passes.",
		// round 19b (trilix on 88c9d0a): the word of time must govern the pass: it opens a phrase ("once again",
		// "after rebasing") or another clause ("When I reran it"), and the pass after it reports
		"Once again `npm test` passes, I'll merge.",
		"Once more the tests pass, I'll merge.",
		"After rebasing `npm test` passes, I'll merge.",
		"When I reran it the tests pass, I'll merge.",
		"When I reran it, the tests pass, I'll merge.",
		// round 19c (trilix on 2428db4): the one free word before the noun comes only after a determiner
		"Once again tests pass, I'll merge.",
		"After rebasing tests pass, I'll merge.",
		// round 19d: the same main clauses after a past pass report
		"When `npm test` passed, we can merge.",
		"Once the tests passed, let's merge.",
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
