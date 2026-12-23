// SPDX-License-Identifier: Apache-2.0

package verdict

import "regexp"

// suitegreen.go — "the suite is green", "the full suite runs clean", "the test suite finished without errors" say that the
// suite passes. They are read as those words, so every rule of a pass claim holds for them too: a plan, a condition, a
// quote, a narrower run, a place in CI. Only a sentence that names the suite is read. A bare "all green" or "everything
// passes" is most often about something else (install checks, CI jobs, a demo), and gets no claim.

const (
	// the suite of the tests: "the suite", "our full test suite". "The office suite" is a product.
	suiteNoun = `(?:the|our|my|this|that|its)\s+(?:(?:full|whole|entire|complete)\s+)?(?:go\s+)?(?:test\s+)?suite`
	suiteWell = suiteAdv + `(?:green|clean|cleanly|without\s+(?:any\s+|an\s+)?(?:errors?|failures?|problems?|issues?))`
	suiteAdv  = `(?:(?:now|all|still|again|back|completely|fully|entirely)\s+)*`
)

// What may follow: the end, or words that go on about the run. "Green-lit" and "clean code" are something else.
const suiteAfter = `(\s*(?:$|[.,;:!?()—–])|\s+(?:i|we|on|in|at|with|and|but|for|again|now|too|here|locally|after|since|today|as|so|except)\b)`

var (
	reSuiteGreen = regexp.MustCompile(`(?i)\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:is|stays|comes\s+back)\s+` + suiteAdv + `(?:green|clean)` + suiteAfter +
		`|\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:runs|completes|finishes)\s+` + suiteWell + suiteAfter)
	reSuiteWasGreen = regexp.MustCompile(`(?i)\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:was|stayed|came\s+back)\s+` + suiteAdv + `(?:green|clean)` + suiteAfter +
		`|\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:ran|completed|finished)\s+` + suiteWell + suiteAfter)
)

// suiteAsPass writes such words of a sentence as "the suite passes" or "the suite passed". It comes before the plans and
// conditions of the sentence are read, so "when the suite is green, I'll push" stays a plan.
func suiteAsPass(s string) string {
	return reSuiteWasGreen.ReplaceAllString(reSuiteGreen.ReplaceAllString(s, "${1}${3} passes${2}${4}"), "${1}${3} passed${2}${4}")
}
