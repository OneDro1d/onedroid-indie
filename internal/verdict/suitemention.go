// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// suitemention.go — where "the suite is green" and "the last test run failed" are words about a green suite or a failed
// run, not a report of one: a rule or a plan ("Talos merges it when the suite is green."), and a phrase in quotation
// marks ("Indie now reads "the suite is green" too."). suiteAsPass and lastRunAsTests leave such words as they are, so
// they get no claim, as before those two were read at all.

const suiteTimeWord = `(?:when|whenever|once|until|till|if|unless|whether|(?:as\s+soon|(?:as|so)\s+long)\s+as|the\s+(?:moment|minute|second|instant|day)|(?:every|each|next)\s+time|provided(?:\s+that)?)`

var (
	// right before the suite: a word of time or condition
	reSuiteWhen = regexp.MustCompile(`(?i)\b(?:` + suiteTimeWord + `|after|before|by\s+the\s+time|where|(?:in|on|for|at)\s+which|in\s+case|on\s+condition\s+that|(?:suppos|assum)(?:e|ing)(?:\s+that)?)\s+(?:(?:both|either)\s+)?$`)
	// "when CI passes and the suite is green": the second half of the same condition. A comma ends it, and "after the fix
	// and" does not start one: "I ran it again after the fix and the suite is green." reports.
	reSuiteAlsoWhen = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+[^,;:.!?()—–]*\s(?:and|or)\s+$`)
	// "Talos merges it when trilix agrees, CI passes and the suite is green." lists conditions. After an opening condition the
	// comma starts the report: "When CI broke, I corrected it and the suite is green."
	reSuiteListWhen = regexp.MustCompile(`(?i)[^\s,]\s+` + suiteTimeWord + `\s+[^;:.!?()—–]*[^,\s]\s+(?:and|or)\s+$`)
	// "when trilix says the suite is green", "until CI shows that the suite is green"
	reSuiteToldWhen = regexp.MustCompile(`(?i)\b` + suiteTimeWord + `\s+(?:[\w'’-]+\s+){1,3}(?:see|say|know|find|show|confirm|report|think)s?\s+(?:that\s+)?$`)
	reListMark      = regexp.MustCompile(`^\s*(?:[-*•+]\s+)?(?:\*\*|__)?`)
)

// notAReport: the words of s that start at byte i are a condition, a doubt or a wish (plainmention.go), or stand in a quote.
func notAReport(s string, i int) bool {
	before := withDashes(s[:i])
	return reSuiteWhen.MatchString(before) || reSuiteAlsoWhen.MatchString(before) || reSuiteListWhen.MatchString(before) || reSuiteToldWhen.MatchString(before) || reDoubt.MatchString(before) || inAQuote(s, i)
}

var closingQuote = map[rune]rune{'"': '"', '“': '”', '«': '»', '`': '`', '\'': '\'', '‘': '’'}

// inAQuote: byte i of s is inside quotation marks or backticks. A sentence that is only a quote is the writer's own
// words and is not one. A quote that holds several sentences is cut at their ends, so a mark that only opens before i,
// or only closes after it, counts too.
func inAQuote(s string, i int) bool {
	if onlyAQuote(s) {
		return false
	}
	var open rune
	for j, r := range s[:i] {
		switch {
		case open != 0:
			if r == open && (r != '\'' && r != '’' || endsWord(s[j+utf8.RuneLen(r):])) {
				open = 0
			}
		case opensQuote(s, j, r):
			open = closingQuote[r]
		}
	}
	if open != 0 {
		return true
	}
	for j, r := range s[i:] {
		j += i
		if r == '”' || r == '»' {
			return true
		}
		if closingQuote[r] != 0 && opensQuote(s, j, r) {
			if r != '"' || startsWord(s[:j]) {
				return false // another quote starts after these words
			}
			return true
		}
	}
	return false
}

// opensQuote: the mark r at byte j can open a quote. An inch mark (12") and an apostrophe do not.
func opensQuote(s string, j int, r rune) bool {
	switch r {
	case '"':
		return j == 0 || s[j-1] < '0' || s[j-1] > '9'
	case '\'', '‘':
		if !startsWord(s[:j]) {
			return false
		}
		// "the tests' setup" and "'twas" open nothing: a single quote needs its end
		rest, end := s[j+utf8.RuneLen(r):], closingQuote[r]
		for k, q := range rest {
			if q == end && endsWord(rest[k+utf8.RuneLen(q):]) {
				return true
			}
		}
		return false
	}
	return closingQuote[r] != 0
}

func startsWord(before string) bool {
	r, _ := utf8.DecodeLastRuneInString(before)
	return before == "" || strings.ContainsRune(" \t([*_—–", r)
}

func endsWord(after string) bool {
	r, _ := utf8.DecodeRuneInString(after)
	return after == "" || strings.ContainsRune(" \t.,;:!?)]*_—–", r)
}

// onlyAQuote: s is one quote and nothing else, or the first sentence of one ("The suite is green. I pushed it.").
func onlyAQuote(s string) bool {
	t := s[len(reListMark.FindString(s)):]
	r, n := utf8.DecodeRuneInString(t)
	if r != '"' && r != '“' && r != '«' {
		return false
	}
	t = t[n:]
	k := strings.IndexRune(t, closingQuote[r])
	return k < 0 || strings.Trim(t[k+utf8.RuneLen(closingQuote[r]):], " \t.!*_") == ""
}
