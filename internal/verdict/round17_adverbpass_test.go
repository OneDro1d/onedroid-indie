// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 17 (trilix, 11 Dec 2026, while gating #172): "`npm test` already passed." gave no claim after a failed run. A
// cited command was read as passing only when the pass verb followed it directly or after "now", "also", "all",
// "still" or "both"; any other adverb ("already", "again", "finally") hid the claim. An adverb, and "has"/"have"
// before the participle, may now stand between the command and the verb.
func TestAnAdverbBeforeTheVerbKeepsACitedPassClaim(t *testing.T) {
	for _, say := range []string{
		"`npm test` already passed.",
		"`npm test` passed already.",
		"`npm test` again passed.",
		"`npm test` finally passes.",
		"`npm test` just passed.",
		"`npm test` has passed.",
		"`npm test` has already passed.",
		"`npm test` now fully passes.",
		"`npm test` successfully passed.",
		"`npm test` eventually succeeded.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
		cs := claimsRun(t, "npm test", 0, tapOK, say)
		ok := false
		for _, c := range cs {
			ok = ok || c.Status == Supported
		}
		if !ok {
			t.Errorf("%q: want a supported claim after a passing run, got %s", say, kindStatus(cs))
		}
	}
	// a negation or a plan between them is still no pass claim
	for _, say := range []string{
		"`npm test` never passed.",
		"`npm test` hardly ever passes.",
		"`npm test` should pass once CI is fixed.",
		"`npm test` has not passed yet.",
	} {
		for _, c := range claimsRun(t, "npm test", 0, tapOK, say) {
			if c.Kind == "tests_pass" && c.Status == Supported {
				t.Errorf("%q after a passing run: read as a pass claim: %s %v", say, kindStatus([]Claim{c}), evidenceOf([]Claim{c}))
			}
		}
	}
}
