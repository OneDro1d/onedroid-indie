// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
)

// earlierfail.go — "the test failed: Reverse returned its input" after a run that failed and a later one that passed. The
// sentence is true about the earlier run and false about the last one, and it does not say which it means. So it is
// unproven, naming both, and not contradicted by the last run alone. It is never supported by this: "the tests failed" as
// a report of how things stand would then be a false proof.

var (
	reFailPast = regexp.MustCompile(`(?i)\bfailed\b`)
	// words that put the failure in the present, or on the last run: the last run decides then
	reFailNow = regexp.MustCompile(`(?i)\b(?:fails?|failing|still|now|currently|last|latest|most\s+recent|final)\b`)
)

// earlierFailure turns a contradicted "the tests failed" (clause: the words that say it) into an unproven one when an
// earlier run in the record that covers what the clause names did fail.
func earlierFailure(c Claim, clause string, v Verdict) Claim {
	if c.Status != Contradicted || !reFailPast.MatchString(clause) || reFailNow.MatchString(clause) {
		return c
	}
	for i := len(v.Tests) - 2; i >= 0; i-- {
		if t := v.Tests[i]; (runFailed(t) || t.TestFailSeen) && failureIsOf(clause, v, i) {
			return unprovenClaim(c, fmt.Sprintf("%s; an earlier test run (%s) failed, and the sentence does not say which run it is about", c.Evidence[0], t.ToolUseID))
		}
	}
	return c
}

// failureIsOf says whether test run i can be the failure a clause names: a run of the suite it names ("the e2e tests")
// when the record has runs of that suite, else a run of everything or of the part it names.
func failureIsOf(clause string, v Verdict, i int) bool {
	if labels := suiteLabelsOf(clause); len(labels) == 1 {
		if _, ok := lastRunOf(v, labels[0]); ok {
			upTo := v
			upTo.Tests = v.Tests[:i+1]
			run, ok := lastRunOf(upTo, labels[0])
			return ok && run.order == v.Tests[i].order
		}
	}
	return runCovers(v.Tests[i], failParts(withoutWordQuotes(clause)))
}
