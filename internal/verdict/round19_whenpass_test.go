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
