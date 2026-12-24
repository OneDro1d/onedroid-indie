// SPDX-License-Identifier: Apache-2.0

package verdict

import "regexp"

// passedafter.go: "`make build` passed." and "`make build` exits 0." say that the command went well, as "succeeded" does.
// "passed" alone is not such a word (clauseOutcome): a flag is passed to a command, a change passes review. Right after
// the command, and with nothing behind it that it could have passed on, it is.

var (
	// what may stand between the command and the word: "`x`: passed", "`x` (passed)", "`x` has now passed"
	afterCommand = `(?i)^[\s,:(*_]*(?:` + passAdverbs + `\s+)*(?:(?:has|have)\s+(?:` + passAdverbs + `\s+)*)?`
	// what may follow "passed". Anything else ("passed the flag", "passed 3 flags", "passed review", "passed on") leaves
	// the sentence as it was: no claim.
	rePassedAfter = regexp.MustCompile(afterCommand + `passed(?:[*_)]*\s*(?:$|[.,;:!)]|[–—-]\s)|\s+(?:and|but|so|with|without|after|before|once|when|again|now|too|also|as\s+well|locally|here|both\s+times|twice|this\s+time|cleanly|successfully|in\s+(?:\d|ci\b))|\s+\()`)
	reExitsZero   = regexp.MustCompile(afterCommand + `exit(?:s|ed)\s+(?:with\s+)?(?:(?:exit\s+)?(?:code|status)\s+)?(?:0|zero)\b`)
)

// passedRightAfter: after, the text that follows a command in its sentence, starts by saying that the command passed or
// exited 0. A denial in between ("never passed") does not match.
func passedRightAfter(after string) bool {
	return rePassedAfter.MatchString(after) || reExitsZero.MatchString(after)
}

// commandPassed: the clause says so of a command it cites in backticks.
func commandPassed(clause string) bool {
	for _, m := range reBacktick.FindAllStringSubmatchIndex(clause, -1) {
		if looksLikeCommand(cleanCited(clause[m[2]:m[3]])) && passedRightAfter(clause[m[1]:]) {
			return true
		}
	}
	return false
}
