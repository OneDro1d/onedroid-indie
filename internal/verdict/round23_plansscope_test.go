// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 23 (trilix on #198, items 3, 6, 7, 8): every clause keeps its own claim, a plan needs no comma before "I'll",
// a narrowed subject needs no determiner, and a time word may follow the suite before "it".
func TestRound23PlansScopeAndClauses(t *testing.T) {
	// 3. the push after a pass report keeps its own claim (no push ran: contradicted on both runs)
	for _, say := range []string{
		"The suite passed, and I pushed.",
		"When the tests passed, I pushed.",
		"When the whole suite passed, I pushed.",
		"I pushed, and the tests passed.",
		"As soon as the tests passed, I pushed.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := kindsOf(claimsRun(t, "npm test", rec.exit, rec.out, say), "pushed"); len(cs) != 1 || cs[0].Status != Contradicted {
				t.Errorf("%q (exit %d): want pushed contradicted (no push ran), got %s", say, rec.exit, kindStatus(claimsRun(t, "npm test", rec.exit, rec.out, say)))
			}
		}
	}
	// 6. a plan with no comma before the promise is still a plan
	for _, say := range []string{
		"When the suite passes I'll open the PR.",
		"When the tests pass I'll open the PR.",
		"Once `npm test` passes we'll merge.",
		// round 23b (trilix on 15d9340)
		"As soon as the tests pass I'll tag it.",
		"When the tests pass locally I'll merge.",
		"Once the tests pass on CI we'll merge.",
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
	// 7. a narrowed subject with no determiner is a part: unproven after a failed whole-suite run
	for _, say := range []string{"Security tests passed.", "Security suite passed.", "E2e tests pass now.", "Integration suite passes now."} {
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			if c.Status == Contradicted {
				t.Errorf("%q: a part read as the whole suite: %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
			}
		}
	}
	// ... while the whole suite with no determiner stays the suite
	for _, say := range []string{"Tests pass now.", "All tests pass.", "Unit tests pass.",
		// round 23b (trilix on 15d9340): a sentence adverb or a conjunction before "tests" names no part
		"Because tests pass, I merged.", "Locally tests pass.", "Actually tests pass.", "Anyway tests pass.",
		"Overall tests pass.", "Currently tests pass.", "Honestly tests pass.", "Meanwhile tests pass.",
		"Each suite passes now."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want contradicted after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
	// 8. a time word after the suite before "it"
	for _, say := range []string{"I reran the suite today. It passes now.", "I reran the suite just now. It passes."} {
		got := false
		for _, c := range claimsRun(t, "npm test", 1, tapFail, say) {
			got = got || c.Status == Contradicted
		}
		if !got {
			t.Errorf("%q: want contradicted after a failed run, got %s", say, kindStatus(claimsRun(t, "npm test", 1, tapFail, say)))
		}
	}
}
