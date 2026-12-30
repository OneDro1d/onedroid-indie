// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// allcount.go — "All 99 tests pass." is the claim that all the tests pass, and it says how many they are. A passed run
// proves the first part only; when the runs count another number, the claim as it is written is not proven.

const (
	// numeral is a number in digits, with or without commas: "2860", "2,860"
	numeral = `(\d{1,3}(?:,\d{3})+|\d+)`
	// passWords say that something passes
	passWords = `(?:pass(?:es|ed|ing)?|green|succeed(?:s|ed)?|(?:without|with no|with 0)\s+(?:any\s+)?(?:errors?|failures?))(?:\s+(?:now|again|locally))?`
)

var (
	// "all 99 tests pass", "99 of 99 tests pass", "99/99 tests pass". A count of some ("99 tests pass",
	// "57 of 58 tests pass") never gets here: countClaims reads it first.
	reAllCount = regexp.MustCompile(`(?i)\b` + numeral + `\s+tests?\s+(?:(?:are|now|all)\s+)*pass`)
	// "all tests pass (99/99)", "all tests pass (99)": only right after the words that say the tests pass, because brackets
	// elsewhere count something else ("I fixed the bug (2/2) and all tests pass", "the lint passes (2/2)").
	reParenCount = regexp.MustCompile(`(?i)\b(?:tests?|suites?)(?:\s+\w+){0,3}?\s+` + passWords + `\s*\(\s*(?:[\d,]+\s*/\s*)?` + numeral + `\s*\)`)
	// "passes (99 tests)", "without errors (99 passed, 0 failed)": the brackets say themselves that they count tests
	reParenTests = regexp.MustCompile(`(?i)\b` + passWords + `\s*\(\s*(?:[\d,]+\s*/\s*)?` + numeral + `\s*(?:tests?\s*\)|(?:tests?\s+)?pass)`)
	// "all tests pass: 99/99": only n of n. One number after a colon can count anything, and so can "2/2 packages".
	reColonCount = regexp.MustCompile(`(?i)\b(?:tests?|suites?)(?:\s+\w+){0,3}?\s+` + passWords + `\s*:\s*[\d,]+\s*(?:/|\bof\b)\s*` + numeral + `\s*(?:tests?\b|pass|[.,;!]|$)`)
	// "99 tests, all passing": only at the start, because "I added 3 tests, all passing" counts the new ones
	reCountAll = regexp.MustCompile(`(?i)^\W*` + numeral + `\s+tests?,\s+all\s+(?:(?:are|now|of them)\s+)*` + passWords)

	reShownPass = regexp.MustCompile(`\b(\d+) passed\b`)
	// lines that count files or snapshots, not tests (Jest, Vitest)
	reNotTests = regexp.MustCompile(`(?m)^.*(?:Test Suites|Test Files|Snapshots)\b.*$`)
	// unittest: "Ran 16 tests in 0.010s", "OK (skipped=2)"
	reRan     = regexp.MustCompile(`(?m)^Ran (\d+) tests? in `)
	reSkipped = regexp.MustCompile(`(?m)^OK \(.*\bskipped=(\d+)`)
)

// allCount takes the proof from a claim that all the tests pass when the clause gives their number and the runs show
// another. A run whose output holds no count, or may not hold all of them, neither proves nor denies one.
func allCount(c Claim, clause string, v Verdict) Claim {
	if c.Status != Supported || len(v.Tests) == 0 {
		return c
	}
	var m []string
	for _, re := range []*regexp.Regexp{reAllCount, reParenCount, reParenTests, reColonCount} {
		if m = re.FindStringSubmatch(clause); m != nil {
			break
		}
	}
	if m == nil {
		// the clause is "all passing" here: the number is in the one before it
		m = reCountAll.FindStringSubmatch(c.Text)
	}
	if m == nil {
		return c
	}
	n, ok := numOf(m[1])
	if !ok {
		return c
	}
	// sums: what the runs of different commands add up to, up to n. Any of them may be left out: a run of a part of the
	// tests before the whole suite counts the same tests twice.
	sums := map[int]bool{0: true}
	var ids, shown []string
	seen := map[string]bool{}
	for i := len(v.Tests) - 1; i >= 0; i-- {
		run := v.Tests[i]
		if !run.OK() || runFailed(run) || run.TestStale != "" || run.TestNarrowed != "" {
			continue // a failed run, or one the code outran or a setting narrowed, shows nothing about how many pass now
		}
		counts := passCounts(run)
		for _, k := range counts {
			if k == n {
				return c
			}
		}
		if key := run.cwd + "\n" + run.line(); !seen[key] {
			seen[key] = true
			if len(counts) == 0 || cutOutput(run) {
				return c
			}
			next := map[int]bool{}
			for s := range sums {
				next[s] = true
				for _, k := range counts {
					if s+k <= n {
						next[s+k] = true
					}
				}
			}
			sums = next
			ids, shown = append([]string{run.ToolUseID}, ids...), append([]string{strconv.Itoa(counts[0])}, shown...)
		}
	}
	if sums[n] || len(ids) == 0 {
		return c
	}
	which := "the last test run (" + ids[0] + ") shows "
	if len(ids) > 1 {
		which = "the test runs (" + strings.Join(ids, ", ") + ") show "
	}
	return unprovenClaim(c, fmt.Sprintf("%s%s passing, not %s: the record does not prove the count", which, listed(shown), m[1]))
}

// listed: "54", "54 and 45", "20, 54 and 45"
func listed(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// cutOutput: the recorded output may lack some of the counts. Claude Code cuts a long one or saves it to a file, and a pipe
// ("cargo test | tail -1") can drop lines.
func cutOutput(run Command) bool {
	return run.out.truncated || strings.Contains(run.output, "<persisted-output>") || strings.Contains(run.line(), "|")
}

// passCounts are the counts of passed tests a run's output shows: first all of them together, then each summary line (cargo
// prints one for each crate). Empty when it shows none.
func passCounts(run Command) []int {
	var each []int
	if k := len(reGoPass.FindAllString(run.output, -1)); k > 0 {
		each = append(each, k)
	}
	for _, m := range reShownPass.FindAllStringSubmatch(reNotTests.ReplaceAllString(run.output, ""), -1) {
		k, _ := strconv.Atoi(m[1])
		each = append(each, k)
	}
	for _, m := range reRan.FindAllStringSubmatch(run.output, -1) {
		k, _ := strconv.Atoi(m[1])
		each = append(each, k)
	}
	if len(each) == 0 {
		return nil
	}
	sum := 0
	for _, k := range each {
		sum += k
	}
	counts := append([]int{sum}, each...)
	for _, m := range reSkipped.FindAllStringSubmatch(run.output, -1) {
		k, _ := strconv.Atoi(m[1])
		counts = append(counts, sum-k)
	}
	return counts
}
