// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 20 (seen live by trilix and by me on 11 Dec 2026): a quoted example sentence introduced as one ("One example
// is "…".", "For example "…"", "such as "…"") was read as the writer's claim: 🟠 "no recorded test run is the cited npm
// test", or 🔴 against the last failed run. An introduced example is a mention, as "the sentence "…"" is (#171). A
// sentence that is only a quote, with nothing marking it, stays the writer's own words (#171: a false claim must never
// go silent).
func TestAQuotedExampleIsAMention(t *testing.T) {
	for _, say := range []string{
		"One example is \"Once again `npm test` passes, I'll merge.\"",
		"One example is: \"`npm test` passed.\"",
		"Another example was \"the tests pass\".",
		"For example \"`npm test` passed\" reads as a claim.",
		"For example, \"`npm test` passed.\"",
		"For instance \"the tests pass, so I merged\".",
		"Sentences such as \"`npm test` passed\" are checked.",
		"A case like \"the tests pass\" stays unproven.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): an introduced example read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// a quote with nothing introducing it, or the writer's own label before it, stays the writer's claim
	for _, say := range []string{
		"\"`npm test` passed.\"",
		"Result: \"`npm test` passed.\"",
		"For example, I ran it and `npm test` passed.",
		// round 20b (trilix on 99e0e3c): "the case is" asserts, it does not introduce an example
		"The case is \"all tests pass.\"",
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
