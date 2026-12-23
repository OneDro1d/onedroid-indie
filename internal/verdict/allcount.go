// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// allcount.go — "All 99 tests pass." is the claim that all the tests pass, and it says how many they are. A passed run
// proves the first part only; when its output counts another number, the claim as it is written is not proven.

var (
	// "all 99 tests pass", "99 of 99 tests pass", "99/99 tests pass". A count of some ("99 tests pass",
	// "57 of 58 tests pass") never gets here: countClaims reads it first.
	reAllCount = regexp.MustCompile(`(?i)\b(\d+)\s+tests?\s+(?:(?:are|now|all)\s+)*pass`)
	// "all tests pass (99/99)", "(99 tests)", "(99 passed, 0 failed)"
	reParenCount = regexp.MustCompile(`(?i)\(\s*(?:\d+\s*/\s*)?(\d+)\s*(?:\)|tests?\s*\)|(?:tests?\s+)?pass)`)
	reShownPass  = regexp.MustCompile(`\b(\d+) passed\b`)
)

// allCount takes the proof from a claim that all the tests pass when the clause gives their number and the last run's
// output shows another. A run whose output holds no count, or may not hold all of them, is left as it was judged.
func allCount(c Claim, clause string, v Verdict) Claim {
	if c.Status != Supported || len(v.Tests) == 0 {
		return c
	}
	last := v.Tests[len(v.Tests)-1]
	m := reAllCount.FindStringSubmatch(clause)
	if m == nil {
		m = reParenCount.FindStringSubmatch(clause)
	}
	if m == nil || !last.Counted || cutOutput(last) {
		return c
	}
	n, err := strconv.Atoi(m[1])
	if err == nil && showsPasses(last, n) {
		return c
	}
	return unprovenClaim(c, fmt.Sprintf("the last test run (%s) shows %d passing, not %s: the record does not prove the count", last.ToolUseID, last.Pass, m[1]))
}

// cutOutput: the recorded output may lack some of the counts. Claude Code cuts a long one or saves it to a file, and a pipe
// ("cargo test | tail -1") can drop lines.
func cutOutput(run Command) bool {
	return run.out.truncated || strings.Contains(run.output, "<persisted-output>") || strings.Contains(run.line(), "|")
}

// showsPasses: n is the run's count of passes, the count of one of its summary lines, or their sum (cargo prints one for
// each crate).
func showsPasses(run Command, n int) bool {
	if n == run.Pass {
		return true
	}
	sum := 0
	for _, m := range reShownPass.FindAllStringSubmatch(run.output, -1) {
		k, _ := strconv.Atoi(m[1])
		if k == n {
			return true
		}
		sum += k
	}
	return sum == n
}
