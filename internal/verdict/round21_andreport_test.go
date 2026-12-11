// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 21 (trilix on 2d5c22d, a pre-existing bug): a report joined to a promise by ", and" disappeared: in "I won't
// merge, and the tests pass now." the promise clause took the rest of the sentence with it. A semicolon or a new
// sentence kept the report. The part after ", and" that reports (the tests, the suite, the build, CI, the checks, it,
// they, with a past form or "now" / "already") is read on its own; a part that only goes on with the plan is not.
func TestAReportAfterAPromiseAndIsRead(t *testing.T) {
	for _, say := range []string{
		"I won't merge, and the tests pass now.",
		"I'll open the PR, and `npm test` passed already.",
		"I'll open the PR, and the tests passed.",
		"We will tag it tomorrow, and the tests passed.",
		"I'll rebase later, and `npm test` passes now.",
		"We won't tag it yet, and the tests pass already.",
	} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want a contradicted claim after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	// the part after "and" goes on with the plan: no claim
	for _, say := range []string{
		"I'll rebase, and make sure the tests pass.",
		"I'll fix the parser, and the tests will pass.",
		"I'll merge once the tests pass, and then tag it.",
		"I'll rerun the suite and check that the tests pass.",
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
}
