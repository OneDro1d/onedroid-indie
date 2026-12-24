// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// passedafter.go: "`make build` passed." and "`make build` exits 0." say that the command went well, as "succeeded" does.
//
// "exits 0" is read as "succeeds" and "exited 0" as "succeeded" before any rule sees the sentence, so that every rule that
// holds back "succeeded" ("... yesterday and fails today") holds them back too. "passed" alone is not such a word
// (clauseOutcome): a flag is passed to a command, a change passes review. Right after the command, and with nothing behind
// it that it could have passed on, it is.

var (
	// what may stand between the command and the word: "`x`: passed", "`x` (passed)", "`x` has now passed"
	afterCommand = `(?i)^([\s,:(*_]*(?:` + passAdverbs + `\s+)*(?:(?:has|have)\s+(?:` + passAdverbs + `\s+)*)?)`
	// what may follow "passed". Anything else ("passed the flag", "passed 3 flags", "passed review", "passed on") leaves
	// the sentence as it was: no claim.
	rePassedAfter = regexp.MustCompile(afterCommand + `passed(?:[*_)]*\s*(?:$|[.,;:!)]|[–—-]\s)|\s+(?:and|but|so|with|without|after|before|once|when|again|now|too|also|as\s+well|locally|here|both\s+times|twice|this\s+time|cleanly|successfully|in\s+(?:\d|ci\b))|\s+\()`)
	reExitZero    = regexp.MustCompile(afterCommand + `exit(s|ed)\s+(?:with\s+)?(?:(?:exit\s+)?(?:code|status)\s+)?(?:0|zero)\b`)
	reLaterExit   = regexp.MustCompile(`(?i)(\b(?:and|but|then)\s+(?:(?:it|now|then|also)\s+)*)exit(s|ed)\s+(?:with\s+)?(?:(?:exit\s+)?(?:code|status)\s+)?[1-9]\d{0,2}(\s|[,;:!?)]|\.(?:\D|$)|$)`)
)

// commandPassed: the clause says of a command it cites in backticks that it passed.
func commandPassed(clause string) bool {
	for _, m := range reBacktick.FindAllStringSubmatchIndex(clause, -1) {
		if looksLikeCommand(cleanCited(clause[m[2]:m[3]])) && rePassedAfter.MatchString(clause[m[1]:]) {
			return true
		}
	}
	return false
}

// laterExitAsFail writes "fails" for "exits 1" and "failed" for "exited 1" after "and", "but" or "then": "`make build`
// succeeded on main and exits 1 here." says itself that it fails here. For the reading only, as exitZeroAsSucceed.
func laterExitAsFail(s string) string {
	return reLaterExit.ReplaceAllStringFunc(s, func(m string) string {
		x := reLaterExit.FindStringSubmatch(m)
		word := "fails"
		if strings.EqualFold(x[2], "ed") {
			word = "failed"
		}
		return x[1] + word + x[3]
	})
}

// exitZeroAsSucceed writes "succeeds" for "exits 0" and "succeeded" for "exited 0" right after a command in backticks.
// For the reading only: a claim keeps the sentence as the agent wrote it.
func exitZeroAsSucceed(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range reBacktick.FindAllStringSubmatchIndex(s, -1) {
		x := reExitZero.FindStringSubmatchIndex(s[m[1]:])
		if x == nil || !looksLikeCommand(cleanCited(s[m[2]:m[3]])) {
			continue
		}
		b.WriteString(s[last : m[1]+x[3]]) // up to the word, with what stands before it
		b.WriteString("succeed" + strings.ToLower(s[m[1]+x[4]:m[1]+x[5]]))
		last = m[1] + x[1]
	}
	return b.String() + s[last:]
}
