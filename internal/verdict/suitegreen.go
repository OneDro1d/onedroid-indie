// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// suitegreen.go — "the suite is green", "the full suite runs clean", "the test suite finished without errors" say that the
// suite passes. They are read as those words, so every rule of a pass claim holds for them too: a
// narrower run, a place in CI. In a condition or a quote they are not read (suitemention.go). Only a sentence that names the suite is read. A bare "all green" or "everything
// passes" is most often about something else (install checks, CI jobs, a demo), and gets no claim.

const (
	// the suite of the tests: "the suite", "our full test suite". "The office suite" is a product.
	suiteNoun = `(?:the|our|my|this|that|its)\s+(?:(?:full|whole|entire|complete)\s+)?(?:go\s+)?(?:test\s+)?suite`
	suiteWell = suiteAdv + `(?:green|clean|cleanly|without\s+(?:any\s+|an\s+)?(?:errors?|failures?|problems?|issues?))`
	suiteAdv  = `(?:(?:now|all|still|again|back|completely|fully|entirely)\s+)*`
)

// What may follow: the end, or words that go on about the run. "Green-lit" and "clean code" are something else.
const suiteAfter = `(\s*(?:$|[.,;:!?()—–"”»])|\s+(?:i|we|on|in|at|with|and|but|for|again|now|too|here|locally|after|since|today|as|so|except)\b)`

var (
	reSuiteGreen = regexp.MustCompile(`(?i)\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:is|stays|comes\s+back)\s+` + suiteAdv + `(?:green|clean)` + suiteAfter +
		`|\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:runs|completes|finishes)\s+` + suiteWell + suiteAfter)
	reSuiteWasGreen = regexp.MustCompile(`(?i)\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:was|stayed|came\s+back)\s+` + suiteAdv + `(?:green|clean)` + suiteAfter +
		`|\b(` + suiteNoun + `)\s+` + suiteAdv + `(?:ran|completed|finished)\s+` + suiteWell + suiteAfter)
)

// suiteAsPass writes such words of a sentence as "the suite passes" or "the suite passed", but not in a condition or a
// quote (suitemention.go). It reads the sentence with its quotation marks, before unwrapOwnQuote takes them off.
func suiteAsPass(s string) string {
	return suiteSays(suiteSays(s, reSuiteGreen, " passes"), reSuiteWasGreen, " passed")
}

func suiteSays(s string, re *regexp.Regexp, says string) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		noun, after := m[2:4], m[4:6]
		if noun[0] < 0 {
			noun, after = m[6:8], m[8:10]
		}
		if notAReport(s, noun[0]) {
			continue
		}
		b.WriteString(s[at:noun[1]] + says)
		at = after[0]
	}
	return b.String() + s[at:]
}
