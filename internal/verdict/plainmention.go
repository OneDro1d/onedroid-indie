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
//
// Silence about a false "all tests pass" is worse than a mark on a plan, so where the words do not decide it, the sentence
// is read as a report, as before.

const (
	mentionDet = `(?:all\s+(?:of\s+)?)?(?:the|our|my|its|his|her|their|your|every|each|both|these|those|this|that|[\w-]+['’]s)`
	// the subject up to the word "tests" or "suite". Without a determiner only a word that is no verb or adverb may stand
	// before it: "once again tests pass" and "once the build broke tests pass" are reports.
	mentionSubj = `(?:` + mentionDet + `\s+((?:[\w-]+\s+){0,3})|(?:(?:all|both|unit|integration|local|test)\s+){0,2})`
	// "after the rebase tests pass" reports, so after such a word only words about the suite itself may stand in between
	mentionSubjStrict = `(?:` + mentionDet + `\s+)?(?:(?:all|full|whole|entire|complete|unit|integration|test)\s+){0,2}`
)

var (
	reMentionTests = regexp.MustCompile(`(?i)\b(?:tests?|suite)\s+(?:(?:now|all|still|again)\s+)*(pass(?:es|ed)?|succeed(?:s|ed)?|fail(?:s|ed)?)\b`)
	rePlainWhen    = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+` + mentionSubj + `$`)
	rePlainAfter   = regexp.MustCompile(`(?i)\b(?:after|before|by\s+the\s+time)\s+` + mentionSubjStrict + `$`)
	// "when trilix says that the suite passes": someone's word is waited for. "When I rerun I see all tests pass" reports.
	rePlainTold = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+(?:the\s+)?[\w-]+\s+(?:says|confirms|reports|agrees|shows)\s+(?:that\s+)?` + mentionSubj + `$`)
	// "when CI is free and the tests pass": a second condition, only when the sentence is about shipping (rePlainShips) and
	// the first one about a review or CI. "The menu closes when you press Escape and all tests pass." reports.
	rePlainAlso   = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+([^;:.!?()—–]*[^,\s]\s+)and\s+` + mentionSubj + `$`)
	rePlainReview = regexp.MustCompile(`(?i)\b(?:CI|approves|agrees)\b`)
	rePlainShips  = regexp.MustCompile(`(?i)\b(?:merges?|push(?:es)?|tags?|releases?|sends?|opens?)\s+(?:it|the\s+(?:PR|pull\s+request|branch|release|fix|change|commit|tag)|(?:PR\s+)?#\d+)(?:\s|[.,;]|$)`)

	reDoubt      = regexp.MustCompile(`(?i)` + doubtSrc + `$`)
	rePlainDoubt = regexp.MustCompile(`(?i)` + doubtSrc + mentionSubj + `$`)

	// `a false "all tests pass"`, `the "tests pass" item`
	reNamedPhrase = regexp.MustCompile(`(?i)\b(?:a|an|the|this|that|its)\s+(?:(?:false|wrong|untrue)\s+(?:"[^"]*"|“[^”]*”)|(?:"[^"]*"|“[^”]*”)\s+(?:item|issue|flag|bug)\b)`)
	reDoubleQuote = regexp.MustCompile(`"[^"]*"|“[^”]*”`)
)

// doubtSrc: right before the tests, words that take the statement back or make it a wish, a thought of someone else, or a
// condition. After "needs" and "requires" the "that" must be what is needed: right after the verb, or a further item of the
// list, with no statement in between ("needs no change, and I verified that").
const doubtSrc = `(?:\b(?:cannot|can\s+not|can['’]t|could\s+not|couldn['’]t)\s+(?:yet\s+|honestly\s+)?(?:claim|say|state|confirm|promise|guarantee)\s+(?:yet\s+)?(?:that\s+)?` +
	`|\b(?:i|we)\s+(?:do\s+|really\s+|still\s+)?(?:hope|wish)\s+(?:that\s+)?` +
	`|\b(?:may|might|could)\s+(?:then\s+|still\s+)?(?:think|believe|conclude)\s+(?:that\s+)?` +
	`|(?:^|[.;:]\s)\s*(?:imagine|suppose|assume)\s+(?:that\s+)?` +
	`|\b(?:condition|requirement|rule|goal|aim)\s+is\s+that\s+` +
	`|\b(?:needs|requires)\s+(?:that\s+|(?:(?:one|two|three|four|\d+)\s+things:\s+)?(?:an?|the)\s+(?:[\w-]+\s+){0,2}[\w-]+,?\s+and\s+that\s+))`

// withoutPlainMentions takes such a pass or fail out of a sentence: its verb becomes one that says nothing about a result,
// and a named phrase loses its quoted words. The rest of the sentence is read as usual.
func withoutPlainMentions(s string) string {
	s = reNamedPhrase.ReplaceAllStringFunc(s, func(m string) string { return reDoubleQuote.ReplaceAllString(m, "such") })
	var b strings.Builder
	at := 0
	for _, m := range reMentionTests.FindAllStringSubmatchIndex(s, -1) {
		before, verb := withDashes(s[:m[0]]), strings.ToLower(s[m[2]:m[3]])
		if !plainDoubt(before) && (strings.HasSuffix(verb, "ed") || !plainCondition(before, s[m[1]:])) {
			continue
		}
		b.WriteString(s[at:m[2]] + "apply")
		at = m[3]
	}
	return b.String() + s[at:]
}

var reSpacedHyphen = regexp.MustCompile(`(\S\s+)--?(\s)`)

// withDashes writes a hyphen between two spaces as the dash it stands for. The patterns stop at a dash, where another
// clause starts, but take a hyphen for a part of a word: "I can't confirm the timing - unit tests pass." reports.
func withDashes(s string) string { return reSpacedHyphen.ReplaceAllString(s, "${1}–${2}") }

// plainDoubt: the words before the tests take the statement back.
func plainDoubt(before string) bool {
	m := rePlainDoubt.FindStringSubmatchIndex(before)
	if m == nil || m[2] < 0 {
		return m != nil
	}
	words := before[m[2]:m[3]]
	return adjectives(words) && (!reAnd.MatchString(words) || reKindsAnd.MatchString(words))
}

// plainCondition: the words before the tests put them under a word of time or condition, in a sentence that has told
// nothing of the past yet: "I corrected things until all tests pass." reports. after is the rest of the sentence.
func plainCondition(before, after string) bool {
	before = before[strings.LastIndexAny(before, ";:(")+1:]
	at := -1
	if m := rePlainWhen.FindStringSubmatchIndex(before); m != nil && (m[2] < 0 || adjectives(before[m[2]:m[3]])) {
		at = m[0]
	} else if m := rePlainAfter.FindStringIndex(before); m != nil {
		at = m[0]
	} else if m := rePlainTold.FindStringIndex(before); m != nil {
		at = m[0]
	} else if m := rePlainAlso.FindStringSubmatchIndex(before); m != nil && rePlainReview.MatchString(before[m[2]:m[3]]) {
		main := before[:m[0]]
		if strings.TrimSpace(main) == "" {
			main = after
		}
		if rePlainShips.MatchString(main) {
			at = m[0]
		}
	}
	return at >= 0 && !rePastReport.MatchString(before[:at]) && !rePastDid.MatchString(before[:at]) && !reEachTime.MatchString(before[at:])
}

const testKind = `(?:unit|integration|e2e|end-to-end|smoke|regression|linux|ubuntu|macos|windows)`

var (
	// past forms that rePastReport does not know, right after the writer
	rePastDid = regexp.MustCompile(`(?i)\b(?:i|we)\s+(?:re)?(?:ran|wrote|built|sent|made|kept|went|took|put|set|got|found|saw|held|began|drove|hit|cut|did|stuck|let)\b`)
	// "it works, and every time the tests pass": a habit that is reported
	reEachTime = regexp.MustCompile(`(?i)^(?:every|each)\b`)
	// a word that ends a noun phrase before the tests begin: "when the cache clears all tests pass", "every time the tests pass"
	reNotAdjective = regexp.MustCompile(`\b(?:all|the|it|is|are|time|[a-z]+[^s\W]s)\s|\s[a-z]+ed\s+$|\b(?i:but|or|so|yet|while|though|although|because)\s`)
	// "and" can join two kinds of tests ("the unit and integration tests"). After a doubt any other "and" starts a new
	// clause, as the joining words above do everywhere: "I can't confirm the timing and unit tests pass." reports.
	reAnd      = regexp.MustCompile(`(?i)\band\s`)
	reKindsAnd = regexp.MustCompile(`(?i)\b` + testKind + `\s+and\s+` + testKind + `\s`)
)

// adjectives: the words between the determiner and the tests ("its queued macOS ") only describe them.
func adjectives(words string) bool { return !reNotAdjective.MatchString(words) }
