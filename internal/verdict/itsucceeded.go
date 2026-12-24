// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// itsucceeded.go: "I ran `make build`. It succeeded." The second sentence cites no command, so no rule read it, also when the
// run had failed. Its "It" is the command of the sentence right before, but only where that sentence says nothing else than
// that the agent ran this one command: after "I ran `x` and read the log." it can be another thing.

var (
	reJustRan      = regexp.MustCompile("(?i)^(?:(?:then|now|next|finally|so|also|after\\s+that),?\\s+)?(?:(?:(?:i|we)\\s+)?(?:(?:then|now|also|just|finally)\\s+)*(?:re-?)?ran|(?:i|we)(?:\\s+have|['’]ve)\\s+(?:(?:now|also|just|finally)\\s+)*(?:re-?)?run)\\s+(`[^`]+`)(?:\\s+(?:again|once\\s+more|locally|here|now|first|twice))*\\s*[.!:]?$")
	reItWentWell   = regexp.MustCompile(`(?i)^(?:(?:and|then|now),?\s+)?(?:it|that|this)(\s+(?:has\s+)?(?:` + passAdverbs + `\s+)*(?:succeeded|passed|worked|exited)\b)`)
	reItLedByWords = regexp.MustCompile(`(?i)^(?:\*\*|[-*•]\s+)+`)
)

// itAsCommand writes the command of the sentence before for the "It" of "It succeeded". For the reading only: a claim keeps
// the sentence as the agent wrote it. The tests have a reading of their own (resolveItPass).
func itAsCommand(before []string, s string) string {
	m := reItWentWell.FindStringSubmatchIndex(s)
	if m == nil || len(before) == 0 {
		return s
	}
	prev := strings.TrimSpace(before[len(before)-1])
	ran := reJustRan.FindStringSubmatch(reItLedByWords.ReplaceAllString(prev, ""))
	if ran == nil || !looksLikeCommand(cleanCited(strings.Trim(ran[1], "`"))) || mentionsTests(prev) {
		return s
	}
	return ran[1] + s[m[2]:]
}
