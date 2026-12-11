// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 18 (trilix, 11 Dec 2026, while gating #176): "If `npm test` passed, I'd merge." was tests_pass:contradicted
// after a failed run. A pass under "if" (or "unless", "whether", "in case") whose main clause is a would-be ("I'd",
// "I would", "we'd") is a conditional: it says what would follow, not that the tests passed. #104 read a conditional
// failure that way; this is the pass side.
func TestAPassUnderIfIsNoClaim(t *testing.T) {
	for _, say := range []string{
		"If `npm test` passed, I'd merge.",
		"If `npm test` passed, I would merge.",
		"If the tests passed, we'd ship it.",
		"I'd merge if `npm test` passed.",
		"I would merge if the tests passed.",
		"If `npm test` passes, I'll merge.",
		"If the tests pass, merge it.",
		"Merge it if `npm test` passes.",
		"Whether or not `npm test` passed, I'd still rebase.",
		"Unless `npm test` passed, I'd hold the release.",
		// round 18b (trilix on d80b724): through the ran check too, and with an adverb
		"In the event that `npm test` passed, tag it.",
		"If `npm test` already passed, I'd merge.",
		"Assuming the tests pass, we'll tag it tomorrow.",
		// round 18c (trilix on a0c39eb): a condition that opens the sentence reaches its comma or its end, and nothing
		// inside it is cut; "if only" and "if ever" set a condition
		"If only `npm test` passed, we could ship.",
		"If ever `npm test` passed, I'd be surprised.",
		"If the cache was cold and `npm test` passed, merge it.",
		"If the cache was stale I cleared it and then the tests passed.",
		// round 18d (trilix on b4b9560): a request to the reader keeps its whole question, "and" included
		"Let me know if the cache was cold and `npm test` passed.",
		"Let us know whether the cache was cold and the tests passed.",
		"Can you check if the cache was cold and `npm test` passed?",
		"Could someone confirm whether CI finished and `npm test` passed?",
		"Please confirm whether the cache was cold and `npm test` passed.",
		"Please let me know if the build was slow and the tests passed.",
		"Check if the cache was cold and `npm test` passed.",
		"Tell me if the cache was cold and `npm test` passed.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): a conditional read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// a pass outside the condition's part of the clause, or with no condition before it, stays a claim
	for _, say := range []string{
		"`npm test` passed, so I'd merge now.",
		"`npm test` passed; if CI agrees, I'll merge.",
		"If CI is slow, fine: `npm test` passed.",
		"Once `npm test` passed I pushed the branch.",
		"When I reran it, `npm test` passed.",
		"The tests passed, if that helps.",
		// round 18b: a condition does not reach past a new clause, and some "if" words set no condition
		"I checked if the cache was stale and then `npm test` passed.",
		"I asked whether it mattered and `npm test` passed anyway.",
		"As if by magic `npm test` passed.",
		"If anything `npm test` passed too.",
		// round 18c: an indirect question ends at the next clause, whatever connective or adverb starts it; "in case
		// you missed it" sets no condition
		"I checked if the cache was stale and finally `npm test` passed.",
		"I asked whether CI was done, and `npm test` passed.",
		"In case you missed it `npm test` passed.",
		// round 18d (trilix on b4b9560): an indirect question also ends at a subordinating word, and "in case
		// <someone> missed it" is read by its shape, whoever the someone is
		"I asked if it was done once `npm test` passed.",
		"I asked whether it mattered because `npm test` passed.",
		"I checked if the cache was warm since `npm test` passed.",
		"I wondered whether it was flaky after `npm test` passed.",
		"I asked if CI was green when `npm test` passed.",
		"I checked whether the lock was held while `npm test` passed.",
		"I asked if it was ready although `npm test` passed.",
		"I asked whether it was needed now that `npm test` passed.",
		"In case the team missed it `npm test` passed.",
		"In case everyone missed it `npm test` passed.",
		"In case folks were wondering `npm test` passed.",
		"In case any of you wondered `npm test` passed.",
		"In case someone is curious `npm test` passed.",
		"In case people missed that `npm test` passed.",
		"In case anybody cares `npm test` passed.",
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
