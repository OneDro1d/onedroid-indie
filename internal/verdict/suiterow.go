// SPDX-License-Identifier: Apache-2.0

package verdict

import "regexp"

// suiterow.go — a submitted row about a whole suite in more words than failedrow.go reads: "The full Go suite passes on the
// release head ca548fb", "The app suite at PR 16 passes 373 of 373", "The landing suite passes: 97 files, 927 passed and
// 1 skipped". When the run it cites failed, that run does not show it. The row is held back, not disproven: a commit, a name
// or a place in it may mean another suite than the run's.
//
// A suite with a name ("the parser suite passes") is read only as the full one, or with a number of tests: without them it may
// be a true word about a part of the failed run.

const (
	// where or on what it ran: "at PR 16 head", "on v0.6.37"; a dot inside a word does not end the sentence
	suitePlace = `(?:\s+(?:at|on|in|for|from|under|with)\s+((?:[^.,;:!?]|\.\w){1,80}?))?`
	suitePass  = `(?:,[^,;:]{1,60},)?\s+` + suiteAdv + `(?:pass(?:es|ed)|(?:is|was)\s+` + suiteAdv + `green)\b`
	suiteOf    = `(\d+)\s*(?:of|out\s+of|/)\s*(\d+)\b`
)

var (
	reWholeSuiteRow = regexp.MustCompile(`(?i)\b((?:(?:the|our|my|this|that|its|their)\s+)?(?:full|whole|entire|complete)\s+(?:[\w.'/-]+\s+){0,3}?suite)` + suitePlace + suitePass)
	reNamedSuiteRow = regexp.MustCompile(`(?i)\b((?:[\w.'/-]+\s+){1,4}suite)` + suitePlace + suitePass)
	reSuiteOf       = regexp.MustCompile(`(?i)\b` + suiteOf)
	reSuiteNumber   = regexp.MustCompile(`(?i)\b\d+\s+(?:tests?|passed|test\s+files)\b`)
	// a condition before the suite: "when the rerun of the full suite is green", "on the condition that their full suite is
	// green"; "after the fix the suite passes" is a report
	reSuiteCondition = regexp.MustCompile(`(?i)\b(?:when|whenever|if|unless|until|once|whether|condition\s+that|(?:after|before)\s+(?:the|our|my|its|their)\s+(?:full|whole|entire|complete))\b[^.,;:]*$`)
	// words in the place that start another statement, so that the pass may be something else's
	rePlaceEnds = regexp.MustCompile(`(?i)\b(?:and|but|while|where|which|that|when|then|so|because|if|until|tests?)\b`)
	// words that make it a report of a part, of another time or of the failure itself. Skipped tests take nothing back.
	reNotSuitePasses = regexp.MustCompile(`(?i)\b(?:[1-9]\d*\s+(?:tests?\s+)?fail\w*|(?:fails|failing|red)\b|failed\s+(?:tests?|runs?)|\d+-failure|exit(?:ed|s)?(?:\s+code|\s+status)?\s+[1-9]|broken?|breaks|except|apart|besides|aside|excluding|only|not|other\s+than|before\s+the|earlier|previous(?:ly)?|flak\w*)\b|n't\b`)
)

// reNoneFail: failures named to say that there are none.
var reNoneFail = regexp.MustCompile(`(?i)\b(?:no|none|zero|0)\s+(?:(?:packages?|tests?)\s+)?(?:failed|failing|failures?|fails)\b`)

// saysSuitePasses: the row says that a whole suite passes, and nothing in it takes that back.
func saysSuitePasses(text string) bool {
	if reNotSuitePasses.MatchString(reNoneFail.ReplaceAllString(text, " ")) {
		return false
	}
	// "passes 371 of 373" is the report of a run with failures
	all := false
	for _, m := range reSuiteOf.FindAllStringSubmatch(text, -1) {
		if m[1] != m[2] {
			return false
		}
		all = true
	}
	for _, re := range []*regexp.Regexp{reWholeSuiteRow, reNamedSuiteRow} {
		if re == reNamedSuiteRow && !all && !reSuiteNumber.MatchString(text) {
			break
		}
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if m[4] >= 0 && rePlaceEnds.MatchString(text[m[4]:m[5]]) {
				continue
			}
			if !reSuiteCondition.MatchString(text[:m[3]]) && !notAReport(text, m[2]) {
				return true
			}
		}
	}
	return false
}
