// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ---------- counts: "57 of 58 tests pass; one fails." ----------
//
// A count of the tests that pass out of all of them, or of the tests that fail, is not the claim that all the tests pass.
// It is read against the counts the recorded output of the last test run shows: supported when they match, unproven when
// the output shows other counts or none. A run that failed does not contradict it.

// reportCtx is what the whole report says, which a clause is read in.
type reportCtx struct {
	suites    bool     // one suite is said to pass and another to fail (see mixedSuites)
	failing   []string // the suites that are said to fail
	partial   bool     // some clause counts the tests that pass out of more ("57 of 58 tests pass")
	failCount bool     // some clause counts the tests that fail ("one fails", "3 tests failed")
}

func scanReport(text string) reportCtx {
	var rep reportCtx
	rep.suites, rep.failing = mixedSuites(text)
	for _, raw := range sentences(text) {
		for _, p := range clausesOf(strings.TrimSpace(raw)) {
			plain := reQuoted.ReplaceAllString(p, " ")
			if _, _, ok := partialPassCount(plain); ok {
				rep.partial = true
			}
			if _, ok := countPassOf(plain); ok {
				rep.partial = true // "57 tests pass" beside a count of failures is a count of some of them
			}
			if _, ok := failCountOf(plain); ok {
				rep.failCount = true
			}
		}
	}
	return rep
}

var numWords = map[string]int{"zero": 0, "no": 0, "one": 1, "a single": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
	"eight": 8, "nine": 9, "ten": 10, "a couple of": 2}

func numOf(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, err := strconv.Atoi(strings.ReplaceAll(s, ",", "")); err == nil {
		return n, true
	}
	n, ok := numWords[s]
	return n, ok
}

var (
	// "57 of 58 tests pass", "57 out of the 58 pass", "57/58 tests are passing"
	rePartialPass = regexp.MustCompile(`(?i)\b` + numeral + `\s*(?:/|\bout of\b|\bof\b)\s*(?:the\s+)?` + numeral + `\s+(?:(?:tests?|specs?|cases?)\s+)?(?:(?:are|now|all)\s+)*(?:pass(?:es|ed|ing)?|green)\b`)
	// "57 tests pass"
	reCountPass = regexp.MustCompile(`(?i)(?:^|[^\w])` + numeral + `\s+(?:tests?|specs?|cases?)\s+(?:(?:are|now)\s+)*(?:pass(?:es|ed|ing)?)\b`)
	// "one fails", "3 tests failed", "1 test is failing", "two of them fail"
	reCountFail = regexp.MustCompile(`(?i)\b(\d{1,3}(?:,\d{3})+|\d+|one|two|three|four|five|six|seven|eight|nine|ten|a single|a couple of)\s+(?:(?:tests?|specs?|cases?)\s+)?(?:of them\s+)?(?:(?:still|now)\s+)*(?:fail(?:s|ed|ing)?|(?:is|are)\s+(?:still\s+)?failing)\b`)
)

// partialPassCount: the clause counts the tests that pass out of a larger total ("57 of 58 tests pass"): n of total. A count
// of all of them is the claim that all pass, and is not one.
func partialPassCount(plain string) (n, total int, ok bool) {
	m := rePartialPass.FindStringSubmatch(plain)
	if m == nil {
		return 0, 0, false
	}
	n, _ = numOf(m[1])
	total, _ = numOf(m[2])
	return n, total, n < total
}

// failCountOf: the clause counts the tests that fail ("one fails", "3 tests failed").
func failCountOf(plain string) (int, bool) {
	m := reCountFail.FindStringSubmatch(plain)
	if m == nil {
		return 0, false
	}
	return numOf(m[1])
}

// countPassOf: "57 tests pass", a count with no total, not "all 57 tests pass".
func countPassOf(plain string) (int, bool) {
	loc := reCountPass.FindStringSubmatchIndex(plain)
	if loc == nil {
		return 0, false
	}
	if reAllBefore.MatchString(plain[:loc[2]]) {
		return 0, false
	}
	n, ok := numOf(plain[loc[2]:loc[3]])
	return n, ok
}

var reAllBefore = regexp.MustCompile(`(?i)(?:\b(?:all|every|only)|\d+\s*(?:/|\bof\b|\bout of\b)\s*(?:the\s+)?)\s*$`)

// countClaims reads a clause that counts tests (quoted spans removed). ok is false when it is not such a clause, and the
// clause is read as any other.
func countClaims(shown, plain string, v Verdict, rep reportCtx) (Claim, bool) {
	if negatedText(plain) {
		return Claim{}, false
	}
	if n, total, ok := partialPassCount(plain); ok {
		return countOfRun(Claim{Text: shown, Kind: "tests_pass"}, v, n, total, true), true
	}
	if n, ok := countPassOf(plain); ok {
		// "57 tests pass": a count, checked against the output; not the claim that all of them pass
		return countOfRun(Claim{Text: shown, Kind: "tests_pass"}, v, n, 0, true), true
	}
	if n, ok := failCountOf(plain); ok && rep.partial && rep.failCount {
		// "57 of 58 tests pass; one fails.": the failures counted beside the passes
		return countOfRun(Claim{Text: shown, Kind: "tests_fail"}, v, n, 0, false), true
	}
	return Claim{}, false
}

// showsCount: the passed run's whole output is recorded, and it counts n passed tests, also where Pass is not read (unittest).
func showsCount(run Command, n int) bool {
	if run.outLossy != "" || run.outAmbiguous != "" || cutOutput(run) {
		return false
	}
	for _, k := range passedOnly(run) {
		if k == n {
			return true
		}
	}
	return false
}

// runWithCount finds the run "the plugin's 54 tests pass" is about: the last one, or an earlier one that still stands. It
// does not stand when a later run failed, when the code changed after it, or when the same tests ran again (samesuite.go). which says "the
// last" or "an earlier".
func runWithCount(v Verdict, n int) (run Command, which string, ok bool) {
	which = "the last"
	var again []suite
	for i := len(v.Tests) - 1; i >= 0; i-- {
		run := v.Tests[i]
		if !run.OK() || showsFailure(run) {
			break
		}
		suites := suitesOf(run)
		replaced := slices.ContainsFunc(suites, func(s suite) bool {
			return slices.ContainsFunc(again, func(later suite) bool { return sameSuite(s, later) })
		})
		if !replaced && run.TestStale == "" && showsCount(run, n) {
			return run, which, true
		}
		again = append(again, suites...)
		which = "an earlier"
	}
	return Command{}, "", false
}

// countOfRun checks a count against the counts of the last test run's recorded output, and a count of passing tests with no
// total against the earlier runs that still stand too.
func countOfRun(c Claim, v Verdict, n, total int, pass bool) Claim {
	if len(v.Tests) == 0 {
		c.Status, c.Evidence = NotCheckable, []string{noTestReason(v)}
		return c
	}
	last := v.Tests[len(v.Tests)-1]
	what := "failing"
	got := last.Fail
	if pass {
		what, got = "passing", last.Pass
	}
	if pass && total == 0 && !(last.Counted && got == n) {
		if run, which, ok := runWithCount(v, n); ok {
			c.Status = Supported
			c.Evidence = []string{fmt.Sprintf("%s test run (%s) shows %d passing", which, run.ToolUseID, n)}
			return narrowedBefore(c, run)
		}
	}
	seen := passedOnly(last)
	switch {
	case pass && total == 0 && !last.Counted && last.OK() && !showsFailure(last) && len(seen) > 0 && !cutOutput(last) && seen[0] != n:
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) shows %d passing, not %d: the record does not prove the count", last.ToolUseID, seen[0], n))
	case !last.Counted:
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) printed no test counts the record can read, so the count is not proven", last.ToolUseID))
	case last.outLossy != "" || last.outAmbiguous != "":
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) has an output that does not show every result, so the count is not proven", last.ToolUseID))
	case got != n:
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) shows %d %s, not %d: the record does not prove the count", last.ToolUseID, got, what, n))
	case pass && total > 0 && last.Pass+last.Fail != total:
		return unprovenClaim(c, fmt.Sprintf("the last test run (%s) shows %d tests in all, not %d", last.ToolUseID, last.Pass+last.Fail, total))
	}
	c.Status = Supported
	c.Evidence = []string{fmt.Sprintf("the last test run (%s) shows %d %s (%d passed, %d failed)", last.ToolUseID, got, what, last.Pass, last.Fail)}
	return narrowedBefore(staleIfChanged(c, last), last)
}
