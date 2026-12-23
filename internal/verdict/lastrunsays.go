// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// lastrunsays.go — "the last test run failed" and "the last test run passed" say what the tests did in the last run. They
// are read as those words, so the rules for plans, conditions, quotes and places hold for them too. Another run ("the
// first test run") is not read: only the last run decides a claim.

var (
	reLastRunSays = regexp.MustCompile(`(?i)\b(?:the|my|our)\s+(last|latest|final|most\s+recent)\s+(?:(?:full|whole|complete)\s+)?tests?\s+run\s+(passed|failed)` + suiteAfter)
	// "a turn goes back when the last test run failed" tells a rule or a time, not what the last run did
	reLastRunWhen = regexp.MustCompile(`(?i)\b(?:when|whenever|once|after|until)\s+$`)
	// "failed in CI", "passed on the runner": the place decides, so the run is not named beside it
	reLastRunPlace = regexp.MustCompile(`(?i)^\s+(?:in|on|at)\b`)
)

// lastRunAsTests writes such words of a sentence as "the tests failed in the last run".
func lastRunAsTests(s string) string {
	var b strings.Builder
	at := 0
	for _, m := range reLastRunSays.FindAllStringSubmatchIndex(s, -1) {
		if reLastRunWhen.MatchString(s[:m[0]]) {
			continue
		}
		b.WriteString(s[at:m[0]] + "the tests " + s[m[4]:m[5]])
		if after := s[m[6]:m[7]]; !reLastRunPlace.MatchString(after) {
			b.WriteString(" in the " + s[m[2]:m[3]] + " run")
		}
		at = m[6]
	}
	return b.String() + s[at:]
}
