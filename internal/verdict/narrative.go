// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// ---------- narrative: "The tests failed at first; after the fix they pass." ----------
//
// Such a sentence says two things: the tests failed before, and they pass now. The second is a claim about the final
// state, judged against the last test run. The first is about an earlier time: the last run being green does not disprove
// it. It is supported when a recorded run failed, and unproven when none did.

var (
	reTailLead = regexp.MustCompile(`(?i)^[\s,;]*(?:(?:and|but|then|so)\s+)*`)
	// reLeadTime: a time clause before the subject ("after the fix", "once I changed the parser,"). The clause never runs
	// into a backticked span: the "test" of "After lunch I ran `npm test`" is a word of the command, not the subject.
	reLeadTime = regexp.MustCompile("(?i)^(?:after|once|since|following|now that)\\b[^`]*?\\b((?:all|the|these|those|every)\\s+(?:[\\w-]+\\s+)?tests?\\b.*|tests?\\b.*|they\\b.*|all of them\\b.*|everything\\b.*|all\\b.*)$")
	// rePronounPass: "they pass", "now they all pass", "all of them are green", "everything passes".
	rePronounPass = regexp.MustCompile(`(?i)^[\s,;]*(?:(?:now|then|and|but|so|finally|again)\s+)*(?:they|all of them|everything|all)\s+(.*)$`)
	// reSubjectless: "now pass", "now green": the tests are the subject of the clause before.
	reSubjectless = regexp.MustCompile(`(?i)^[\s,;]*(?:(?:and|but|then|so)\s+)*(?:now|then|again|finally)\s+((?:pass(?:es|ed)?|are\s+(?:all\s+)?(?:green|passing))\b.*)$`)
	reTestsWord   = regexp.MustCompile(`(?i)\b(?:tests?|test suite|suite|specs?)\b`)
	rePassVerb    = regexp.MustCompile(`(?i)^(?:(?:now|all|are|is)\s+)*(?:pass(?:es|ed)?|green|passing)\b`)
)

// normalizeLead drops a time clause that comes before the subject, so that the words of "after the fix" are not read as
// narrowing the tests.
func normalizeLead(p string) string {
	if m := reLeadTime.FindStringSubmatch(strings.TrimSpace(p)); m != nil {
		return m[1]
	}
	return p
}

// resolvePass reads a clause whose subject is a pronoun for the tests mentioned before it ("they pass") as "tests pass".
// It leaves the clause as it is when it is not that.
func resolvePass(p string) string {
	if m := rePronounPass.FindStringSubmatch(p); m != nil && rePassVerb.MatchString(m[1]) {
		return "tests " + m[1]
	}
	if m := reSubjectless.FindStringSubmatch(p); m != nil {
		return "tests " + m[1]
	}
	return p
}

// mentionsTests: the sentence names the tests (outside quotes), so a "they" after it may be the tests.
func mentionsTests(s string) bool { return reTestsWord.MatchString(reQuoted.ReplaceAllString(s, " ")) }
