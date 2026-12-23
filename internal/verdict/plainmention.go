// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// plainmention.go — where "the suite passes" and "the tests fail" report nothing: a rule or a plan ("The PR goes out when
// the suite passes."), a doubt or a wish ("I cannot claim that all tests pass."), and a phrase in quotation marks that is
// given a name ("the false "tests fail" flag"). The other quotes are read by quoteIsMention. Under a word of time only the
// present tense is a plan: "pushed after the full suite passed" reports a run, and stays checked.

const (
	mentionDet = `(?:all\s+(?:of\s+)?)?(?:the|our|my|its|his|her|their|your|every|each|both|these|those|this|that|[\w-]+['’]s)`
	// the subject up to the word "tests" or "suite". Without a determiner only a word that is no verb or adverb may stand
	// before it: "once again tests pass" and "once the build broke tests pass" are reports.
	mentionSubj = `(?:` + mentionDet + `\s+(?:[\w-]+\s+){0,3}|(?:(?:all|both|unit|integration|local|test)\s+){0,2})`
	// "after the rebase tests pass" reports, so after such a word only words about the suite itself may stand in between
	mentionSubjStrict = `(?:` + mentionDet + `\s+)?(?:(?:all|full|whole|entire|complete|unit|integration|test)\s+){0,2}`
	// "when CI is free and the tests pass", also with commas in between, but not after an opening condition: "When I change it,
	// I look again and the tests pass." reports. So does a comma before the "and": "It asks when a turn ends, and the tests pass."
	mentionJoined = `(?:\b` + suiteTimeWord + `\s+([^,;:.!?()—–]*\s)|[^\s,]\s+` + suiteTimeWord + `\s+([^;:.!?()—–]*[^,\s]\s+))(?:and|or)\s+`
)

var (
	reMentionTests = regexp.MustCompile(`(?i)\b(?:tests?|suite)\s+(?:(?:now|all|still|again)\s+)*(pass(?:es|ed)?|succeed(?:s|ed)?|fail(?:s|ed)?)\b`)
	rePlainWhen    = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+` + mentionSubj + `$`)
	rePlainAfter   = regexp.MustCompile(`(?i)\b(?:after|before|by\s+the\s+time)\s+` + mentionSubjStrict + `$`)
	rePlainAlso    = regexp.MustCompile(`(?i)` + mentionJoined + mentionSubj + `$`)
	rePlainTold    = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+(?:[\w'’-]+\s+){1,3}(?:see|say|know|find|show|confirm|report|think)s?\s+(?:that\s+)?` + mentionSubj + `$`)

	reDoubt      = regexp.MustCompile(`(?i)` + doubtSrc + `$`)
	rePlainDoubt = regexp.MustCompile(`(?i)` + doubtSrc + mentionSubj + `$`)

	// `a false "all tests pass"`, `the "tests pass" item`
	reNamedPhrase = regexp.MustCompile(`(?i)\b(?:a|an|the|this|that|its)\s+(?:(?:false|wrong|untrue)\s+(?:"[^"]*"|“[^”]*”)|(?:"[^"]*"|“[^”]*”)\s+(?:item|issue|flag|bug)\b)`)
	reDoubleQuote = regexp.MustCompile(`"[^"]*"|“[^”]*”`)
)

// doubtSrc: right before the tests, words that take the statement back or make it a wish, a thought of someone else, or a
// condition.
const doubtSrc = `(?:\b(?:cannot|can\s+not|can['’]t|could\s+not|couldn['’]t)\s+(?:yet\s+|honestly\s+)?(?:claim|say|state|confirm|promise|guarantee)\s+(?:yet\s+)?(?:that\s+)?` +
	`|\b(?:i|we)\s+(?:do\s+|really\s+|still\s+)?(?:hope|wish)\s+(?:that\s+)?` +
	`|\b(?:may|might|could)\s+(?:then\s+|still\s+)?(?:think|believe|assume|conclude)\s+(?:that\s+)?` +
	`|\b(?:imagine|suppose|assume)\s+(?:that\s+)?` +
	`|\b(?:condition|requirement|rule|goal|aim)\s+is\s+that\s+` +
	`|\b(?:needs?|requires?)\s+[^;.!?]*,?\s*(?:and\s+)?that\s+)`

// withoutPlainMentions takes such a pass or fail out of a sentence: its verb becomes one that says nothing about a result,
// and a named phrase loses its quoted words. The rest of the sentence is read as usual.
func withoutPlainMentions(s string) string {
	s = reNamedPhrase.ReplaceAllStringFunc(s, func(m string) string { return reDoubleQuote.ReplaceAllString(m, "such") })
	var b strings.Builder
	at := 0
	for _, m := range reMentionTests.FindAllStringSubmatchIndex(s, -1) {
		before, verb := s[:m[0]], strings.ToLower(s[m[2]:m[3]])
		if !rePlainDoubt.MatchString(before) && (strings.HasSuffix(verb, "ed") || !plainCondition(before)) {
			continue
		}
		b.WriteString(s[at:m[2]] + "apply")
		at = m[3]
	}
	return b.String() + s[at:]
}

// plainCondition: the words before the tests put them under a word of time or condition. A first half in the past
// ("once the build was corrected and the tests pass") reports, and so does the second half then.
func plainCondition(before string) bool {
	if rePlainWhen.MatchString(before) || rePlainAfter.MatchString(before) || rePlainTold.MatchString(before) {
		return true
	}
	m := rePlainAlso.FindStringSubmatch(before)
	return m != nil && !rePastReport.MatchString(m[1]+m[2])
}
