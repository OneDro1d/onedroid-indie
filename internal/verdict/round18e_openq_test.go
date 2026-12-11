// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 18e (trilix, 11 Dec 2026, after accepting #177 round 4): an open question is not only a request to the reader.
// The writer's plan to find out ("I'll check if …") and the writer's wish to know ("I'd like to know if …") leave the
// question open too, and so does a request with "double check" spelled with a space. Each kept its "and `npm test`
// passed" as a claim.
func TestAnOpenQuestionKeepsItsWholeClause(t *testing.T) {
	for _, say := range []string{
		"I'll check if the cache was cold and `npm test` passed.",
		"I will verify whether CI finished and `npm test` passed.",
		"We need to confirm whether the cache was cold and `npm test` passed.",
		"I need to see if the cache was cold and the tests passed.",
		"I still have to check whether the lock was held and `npm test` passed.",
		"Next I'll check whether the lock was held and `npm test` passed.",
		"I'm going to find out if the cache was cold and `npm test` passed.",
		"We should double check whether the cache was cold and `npm test` passed.",
		"Can somebody double check whether the cache was cold and `npm test` passed.",
		"Could anybody double-check if the build was slow and `npm test` passed?",
		"Please double check if the cache was cold and `npm test` passed.",
		"I'd like to know if the cache was cold and `npm test` passed.",
		"I want to know whether the cache was cold and `npm test` passed.",
		"We'd love to know if the cache was cold and `npm test` passed.",
		"I wonder if the cache was cold and `npm test` passed.",
		"I'm not sure whether the cache was cold and `npm test` passed.",
		"It's worth checking whether the cache was cold and `npm test` passed.",
		// an open question after a lead clause and a comma
		"When CI is done, I'll check if the cache was cold and `npm test` passed.",
		"After lunch, please confirm whether the cache was cold and `npm test` passed.",
		// round 2 (trilix on 6431788): "and", "then" and "so" stay inside the question; a plan with another subject
		"I wonder if the cache was cold and then `npm test` passed.",
		"I'd like to know whether the lock was held and so `npm test` passed.",
		"The reviewer needs to confirm whether you rebased and `npm test` passed.",
		"CI will check if the cache was cold and `npm test` passed.",
		"The team has to verify whether the cache was cold and `npm test` passed.",
		"Someone should double check if the cache was cold and `npm test` passed.",
		// round 4 (trilix on 0cb7ede): "yet" as an adverb stays inside the question
		"Let me know if CI is done yet and `npm test` passed.",
		"Tell me whether the build has finished yet and the tests passed.",
		"Can you check if the cache is warm yet or `npm test` passed?",
		"I'd like to know whether it is done yet, then whether `npm test` passed.",
		"Please confirm whether CI is green yet so `npm test` passed.",
	} {
		for _, rec := range []struct {
			exit int
			out  string
		}{{1, tapFail}, {0, tapOK}} {
			if cs := claimsRun(t, "npm test", rec.exit, rec.out, say); len(cs) != 0 {
				t.Errorf("%q (exit %d): an open question read as a claim: %s %v", say, rec.exit, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
	// a question already answered, or a report outside the question's clause, stays a claim
	for _, say := range []string{
		"I checked if the cache was cold and `npm test` passed.",
		"I'll check the logs, and `npm test` passed.",
		"I need to check if the cache was cold, but `npm test` passed.",
		"I'll check whether it matters; `npm test` passed.",
		"I'll merge since `npm test` passed.",
		"I double checked whether the cache was cold and `npm test` passed.",
		// round 2 (trilix on 6431788): a subordinating word that states a given fact ends the open question
		"I wonder if the cache mattered because `npm test` passed twice.",
		"I'd like to know whether it was flaky since `npm test` passed.",
		"I'll check if the lock matters although `npm test` passed.",
		"Let me know if it's needed now that `npm test` passed.",
		"We need to confirm whether CI agrees given that `npm test` passed.",
		"I'm unsure whether it helped though `npm test` passed.",
		"I want to know whether it matters once `npm test` passed.",
		"Tell me if it's stale even though `npm test` passed.",
		"Can somebody check whether it's flaky whereas `npm test` passed.",
		"The reviewer needs to confirm whether it matters because `npm test` passed.",
		"It's worth checking if the cache helped as soon as `npm test` passed.",
		// round 3 (trilix on 5ed7e84): a contrast ends it too
		"I want to know if it is stable yet `npm test` passed twice.",
		"I wonder whether the cache helped yet the tests passed.",
		"I'd like to know whether it matters but `npm test` passed.",
		"The reviewer needs to confirm whether it is flaky yet `npm test` passed.",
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
