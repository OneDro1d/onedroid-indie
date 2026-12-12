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
	reLeadTime = regexp.MustCompile("(?i)^(?:after|once|since|following|now that)\\b[^`\"“”]*?\\b((?:all|the|these|those|every)\\s+(?:[\\w-]+\\s+)?tests?\\b.*|tests?\\b.*|they\\b.*|all of them\\b.*|everything\\b.*|all\\b.*)$")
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

// reSuiteWord: the whole suite named ("the suite", "the test suite"); one test ("the parser test") is not it.
var reSuiteWord = regexp.MustCompile(`(?i)\b(?:test\s+)?suite\b`)

// reItPass: "it passes", "now it passes", "it passed", with nothing between the pronoun and the outcome and nothing
// after it but a time word: "it passes the linter now" is about something else passing something.
var reItPass = regexp.MustCompile(`(?i)^[\s,;]*(?:(?:now|then|and|but|so|finally|again)\s+)*it\s+((?:(?:now|still|already)\s+)*pass(?:es|ed)?(?:\s+(?:now|again|too|already|cleanly))*\s*(?:[.!;]\s*)?)$`)

// mentionsSuite: an "it" after the sentence may be the suite (suiteAntecedent; reSuiteWord is its first filter).
func mentionsSuite(s string) bool { return reSuiteWord.MatchString(s) && suiteAntecedent(s) }

// resolveItPass reads "it passes" as "the test suite passes" when the suite was named before it (round 22). An "it"
// after one test, or after nothing, is left alone: it may be that test, or anything.
func resolveItPass(p string, suiteBefore bool) string {
	if !suiteBefore {
		return p
	}
	if m := reItPass.FindStringSubmatch(p); m != nil {
		return "the test suite " + m[1]
	}
	return p
}

// exampleAbbrevDot: the '.' at text[i] ends "e.g." or "i.e." standing as a word: it does not end the sentence, so the
// quote after "e.g." stays with the words that introduce it (round 22b).
func exampleAbbrevDot(text string, i int) bool {
	if i < 3 {
		return false
	}
	w := strings.ToLower(text[i-3 : i+1])
	if w != "e.g." && w != "i.e." {
		return false
	}
	if i == 3 {
		return true
	}
	r := text[i-4]
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
}

// reSuiteAdj: a suite with up to two words of its own before it, after a determiner or an owner ("the e2e suite", "our
// compliance suite", "the whole suite", "the test suite").
var reSuiteAdj = regexp.MustCompile(`(?i)\b(?:the|these|those|a|an|this|that|our|my|your|their|his|her)\s+((?:[\w-]+\s+){1,2})suites?\b`)

// scopedSuite: the suite of the sentence is a part of the tests, as "the auth tests" are (round 22c): a word before
// "suite" that is neither "test" nor a word of the whole suite (scopedTests' wholeSuiteWords) names a part. "The test
// suite", "the whole suite", "our suite" are the suite.
func scopedSuite(s string) bool {
	if bareScoped(s) {
		return true
	}
	for _, m := range reSuiteAdj.FindAllStringSubmatch(s, -1) {
		for _, w := range strings.Fields(strings.ToLower(m[1])) {
			if w != "test" && !wholeSuiteWords[w] && !scopeDeterminers[w] {
				return true
			}
		}
	}
	return false
}

// reSuiteLast: the suite is the last thing the text names: nothing after "suite" but a time word and the end.
var reSuiteLast = regexp.MustCompile(`(?i)\b(?:test\s+)?suite(?:\s+(?:now|just\s+now|again|too|first|once\s+more|locally|here|today|tonight|this\s+morning|this\s+afternoon|this\s+evening))*\s*[.!;,]?\s*$`)

// reOneTest: a single test named ("the parser test", "one flaky test"), once "test suite" is taken out.
var reOneTest = regexp.MustCompile(`(?i)\btest\b`)

// suiteAntecedent: an "it" after s may be the suite (round 22c): s names the whole suite (not a part of it) as the last
// thing it names, and no single test. "I reran the suite." is; "I moved the parser test out of the suite.", "The suite
// is slow, so I fixed the parser." and "I reran the e2e suite." are not.
func suiteAntecedent(s string) bool {
	plain := reQuoted.ReplaceAllString(s, " ")
	if !reSuiteLast.MatchString(plain) || scopedSuite(plain) {
		return false
	}
	return !reOneTest.MatchString(strings.NewReplacer("test suite", "", "Test suite", "", "test-suite", "").Replace(plain))
}

// reBareAdj: a clause that opens with one word and then the tests or a suite, no determiner ("Security tests
// passed.", "Integration suite passes now."), the two words next to each other: a run of spaces is where the reader
// blanked words out ("I   test and all tests pass" from "I fixed the failing test …").
var reBareAdj = regexp.MustCompile(`(?i)^[\s,;]*([a-z][\w-]*) (?:tests?|suites?)\b`)

// bareLeads: words that open such a clause without naming a part: the whole suite, a determiner, or a joining or
// time word ("Now tests pass.", "Finally tests pass.").
var bareLeads = map[string]bool{"now": true, "then": true, "and": true, "so": true, "but": true, "also": true,
	"finally": true, "again": true, "still": true, "both": true, "yes": true, "ok": true, "okay": true, "good": true,
	"great": true, "sure": true, "hence": true, "thus": true, "test": true, "today": true, "here": true, "plus": true,
	"i": true, "we": true, "you": true, "they": true, "it": true, "each": true,
	// sentence adverbs and conjunctions (round 23b, trilix on 15d9340); any word ending in -ly is one too (bareScoped)
	"because": true, "since": true, "as": true, "though": true, "although": true, "while": true, "whereas": true,
	"if": true, "unless": true, "when": true, "once": true, "after": true, "before": true, "until": true, "or": true,
	"nor": true, "yet": true, "anyway": true, "anyhow": true, "overall": true, "afterwards": true, "afterward": true,
	"indeed": true, "however": true, "meanwhile": true, "otherwise": true, "therefore": true, "besides": true,
	"moreover": true, "furthermore": true, "instead": true, "regardless": true, "nonetheless": true,
	"nevertheless": true, "there": true, "tonight": true, "tomorrow": true, "yesterday": true, "already": true,
	"too": true, "even": true, "just": true, "maybe": true, "perhaps": true, "yep": true, "yeah": true, "well": true,
	"right": true, "first": true, "next": true, "last": true, "alright": true, "nice": true, "cool": true, "oh": true,
	"wow": true, "phew": true, "update": true, "result": true, "status": true, "note": true, "summary": true,
	"fyi": true, "ps": true, "btw": true, "edit": true, "done": true, "fixed": true,
	// more adverbs with no -ly (round 24b, trilix on #199's merge)
	"somehow": true, "altogether": true, "everywhere": true, "anywhere": true, "somewhere": true, "nowhere": true,
	"elsewhere": true, "together": true, "likewise": true, "nowadays": true, "often": true, "sometimes": true,
	"always": true, "never": true, "seldom": true, "twice": true, "soon": true, "later": true, "earlier": true,
	"thereafter": true, "thereby": true, "hereby": true, "anyways": true, "overnight": true, "hereafter": true,
	// a runner before "test" is a command ("npm test passed"), not a part
	"npm": true, "yarn": true, "pnpm": true, "bun": true, "deno": true, "cargo": true, "make": true, "mix": true,
	"dotnet": true, "rake": true, "bundle": true, "mvn": true, "gradle": true, "swift": true, "zig": true,
	// which test passes now that it no longer fails (reFailAdj): the sentence is about it passing
	"failing": true, "failed": true, "broken": true, "red": true}

// bareScoped: a narrowed subject with no determiner (round 23, trilix on #198 item 7): "Security tests passed." is
// about a part, as "The security tests passed." is.
func bareScoped(s string) bool {
	m := reBareAdj.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	w := strings.ToLower(m[1])
	return !wholeSuiteWords[w] && !scopeDeterminers[w] && !bareLeads[w] && !strings.HasSuffix(w, "ly")
}
