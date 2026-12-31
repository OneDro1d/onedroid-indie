// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// runsummary.go — how many tests passed and failed, read from the summary a test runner prints and not from the log of the
// program under test. A suite that tests retries prints "try 1 of 3 failed" and passes: that 3 counts no tests.
//
// Three kinds of line are told apart:
//   - a runner's own summary with both numbers ("=== 1 failed, 2 passed in 0.03s ===", "Tests:  3 passed, 3 total",
//     "test result: ok. 3 passed; 0 failed; ..."). The last one counts, and a failure in one is not taken back by a loose
//     line after it.
//   - the end of a run whose numbers are not read here ("OK", "ok  example.com/a  0.1s", "3 passing"): what loose lines
//     said before it came from the program.
//   - a loose line: one that holds counts and nothing else ("2 failed", "Results: 10 passed, 2 failed", "Ran 28 checks,
//     2 failed", "2 failed of 28"), as scripts print them. A program can log the same, so it counts only when no runner's
//     summary comes after it. Behind a summary it counts too, for a script that ran after the tests; but not when the test
//     run is all that prints in the call and it exited 0, or it is unittest's: Python holds back what a program prints
//     until it ends, so the log of the tests stands behind "OK".
//
// Any other text with a number before "failed" is no count.

type runSummary struct {
	counted    bool
	pass, fail int
	ownFail    bool // some runner's own summary counts a failure or an error, whichever comes last
	after      bool // a loose line after a runner's summary was counted
	looseErr   bool // a line that is only a count of errors ("3 errors"), with no runner's summary after it
}

// failed: the output shows failed tests in a summary.
func (s runSummary) failed() bool { return s.ownFail || s.looseErr || s.fail > 0 }

const (
	// "3 passed", "1 failed", "2 subtests passed", "1 expected fail"
	oneCount = `\d+ [A-Za-z]+(?: [a-z]+)?`
	// the service or task a line comes from: "web-1  | ", "web:test: "
	linePrefix = `(?:[\w@./-]+\s+\| ?|[\w@./-]+:[\w@./:-]+: ?)?`
	// what stands in front of the counts of a script: "Results: ", "Total | "
	looseLabel = `(?:[a-z][a-z ]{0,30}[:|]\W*)?`
)

var (
	// pytest: "1 failed, 2 passed in 0.03s", with or without the bar of "=", "3 passed, 1 warning in 65.32s (0:01:05)"
	reSumPytest = regexp.MustCompile(`^` + linePrefix + `[ \t=]*` + oneCount + `(?:, ` + oneCount + `)* in [\d.:]+s(?: \([^)]*\))?[ \t=]*$`)
	// Jest and Pest: "Tests:       1 failed, 2 passed, 3 total"; Vitest: "      Tests  1 failed | 2 passed (3)"
	reSumTests = regexp.MustCompile(`(?:^|\s)Tests(?::\s+|  +)` + oneCount + `(?:(?:, | \| )` + oneCount + `)*(?: \(\d+(?: [a-z]+)?\))?\s*$`)
	reSumCargo = regexp.MustCompile(`\btest result: (?:ok|FAILED)\. (\d+) passed; (\d+) failed\b`)
	// cargo nextest: "     Summary [   0.5s] 10 tests run: 9 passed, 1 failed, 0 skipped"; deno: "ok | 5 passed | 0 failed (12ms)"
	reSumOther = regexp.MustCompile(`^\s*Summary \[[^\]]*\]\s+\S+ tests? run: \d+ passed\b|^(?:ok|FAILED) \| \d+ passed\b.*\| \d+ failed\b`)
	// Gradle, of a run with a failure: "28 tests completed, 2 failed, 1 skipped"
	reSumGradle = regexp.MustCompile(`^\s*(\d+) tests? completed, (\d+) failed(?:, (\d+) skipped)?\s*$`)
	// Playwright: "  1 failed", the failed tests one step further in, and "  2 passed (884ms)"
	reSumPlayFail = regexp.MustCompile(`^  \d+ failed$`)
	reSumPlayPass = regexp.MustCompile(`^  \d+ passed \([\d.]+(?:ms|s|m|h)\)$`)

	// The end of a run whose counts are not read: go, unittest, Mocha, node:test, AVA, RSpec, Maven, Gradle, ctest, .NET, PHPUnit.
	reRunEnd = regexp.MustCompile(`^(?:ok|FAIL)\s+\S+\s+(?:\(cached\)|[\d.]+s)|^PASS$|^Ran \d+ tests? in |^OK(?: \([^)]*\))?$|^\s+\d+ passing(?: \([\d.]+\w+\))?$|^(?:#|ℹ) (?:pass|fail) \d+$|^\s*\d+ tests? passed$|^\d+ examples?, \d+ failures?\b|\bBUILD SUCCESS(?:FUL)?\b|\d+% tests passed, \d+ tests? failed|^\s*Passed!\s`)

	reLoosePair = regexp.MustCompile(`\b\d+ (?:passed(?: and |\W{1,5})(?:\d+ \w+\W{1,5})*\d+ failed|failed(?: and |\W{1,5})(?:\d+ \w+\W{1,5})*\d+ passed)\b`)
	reLooseLine = regexp.MustCompile(`^\W*(?:[A-Za-z][A-Za-z ]{0,30}[:|]\W*)?(?:\d+(?: [A-Za-z]+)?\W+)*\d+ (?:passed|failed)\b\W*(?:\d+(?: [A-Za-z]+)?\W*)*$`)
	// what ran, and what of it failed: "Ran 28 checks, 2 failed", "28 checks run, 2 failed, 1 skipped"
	reLooseRan = regexp.MustCompile(`(?i)^\W*` + looseLabel + `(?:(?:ran|run|executed|finished|completed) )?\d+ [a-z]+(?: [a-z]+)?(?:\W{1,5}\d+ [a-z]+)*\W{1,5}\d+ failed(?:\W{1,5}\d+ [a-z]+)*\W*$`)
	// "2 failed of 28", "2 failed out of 28 checks", "2 of 28 failed"
	reLooseOf = regexp.MustCompile(`(?i)^\W*` + looseLabel + `(\d+) (?:failed (?:out )?of \d+(?: [a-z]+)?|(?:out )?of \d+ failed)\W*$`)
	// failures and nothing else: "2 failed", "unit: 2 failed"
	reLooseFailed = regexp.MustCompile(`(?i)^\W*` + looseLabel + `\d+ failed\W*$`)
	reLooseErrors = regexp.MustCompile(`^[ \t=]*[1-9]\d* errors?[ \t=]*$`)
	reSumErrors   = regexp.MustCompile(`\b[1-9]\d* errors?\b`)
)

// summaryOf reads the counts of the whole output of a call.
func summaryOf(c *Command, out string) runSummary {
	s := readSummary(out, false, false)
	if !s.after {
		return s
	}
	if alone, passed := printsAlone(c); alone {
		return readSummary(out, true, passed)
	}
	return s
}

// printsAlone says whether a test run is all that prints in the call, and whether its own exit status is 0. The later
// stages of its pipe and commands that print nothing about tests do not count.
func printsAlone(c *Command) (alone, passed bool) {
	runs := 0
	every := func([]string) ([]string, bool) { return nil, true }
	for _, o := range shellcmd.FindFuncLenient(c.line(), every) {
		if o.Never != "" {
			continue
		}
		if _, isTest := testRunner(o.Words); isTest {
			runs++
			passed = c.OK() && o.ExitIsCall && !o.PipeNotLast
			continue
		}
		if o.Op == "|" || o.Op == "|&" {
			continue
		}
		switch baseName(o.Words[0]) {
		case "cd", "export", "unset", "set", "source", ".", "true", ":", "mkdir", "rm", "sleep", "timeout", "env", "nice", "nohup", "time", "command": // what one of the last six runs is listed too
		case "echo", "printf":
			if text := strings.Join(o.Words[1:], " "); rePyCounts.MatchString(text) || strings.Contains(text, " error") {
				return false, false
			}
		default:
			return false, false
		}
	}
	return runs == 1, passed
}

// readSummary reads the counts of an output. alone: a test run is all that printed it; passed: that run exited 0.
func readSummary(out string, alone, passed bool) runSummary {
	var s runSummary
	ended, done := false, false             // a summary came before this line; and no line after it counts, unless it is one
	own, cargo, play := false, false, false // what the counts so far come from
	beside, bare := false, false            // the failures of loose lines so far: counted beside passes; each counted in a line with nothing else
	lines := strings.Split(strings.ReplaceAll(reANSI.ReplaceAllString(out, ""), "\r", "\n"), "\n")
	for i, l := range lines {
		if reRunEnd.MatchString(l) {
			ended, done = true, done || alone && (passed || strings.HasPrefix(l, "Ran "))
			if !own {
				s, beside, bare = runSummary{}, false, false
			}
			continue
		}
		if !rePyCounts.MatchString(l) {
			if strings.Contains(l, " error") {
				s.ownFail = s.ownFail || reSumPytest.MatchString(l) && reSumErrors.MatchString(l)
				if !done && reLooseErrors.MatchString(l) {
					s.looseErr, s.after = true, s.after || ended
				}
			}
			continue
		}
		pass, fail := countsIn(l)
		of := reLooseOf.FindStringSubmatch(l)
		if of != nil {
			fail, _ = strconv.Atoi(of[1])
		}
		switch {
		case reSumCargo.MatchString(l): // one for each crate: together
			if cargo {
				pass, fail = pass+s.pass, fail+s.fail
			}
			own, cargo, play = true, true, false
		case reSumGradle.MatchString(l): // it counts what completed, not what passed
			m := reSumGradle.FindStringSubmatch(l)
			all, _ := strconv.Atoi(m[1])
			skipped, _ := strconv.Atoi(m[3])
			pass = max(all-fail-skipped, 0)
			own, cargo, play = true, false, false
		case reSumPlayFail.MatchString(l) && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "    "):
			own, cargo, play = true, false, true
		case reSumPlayPass.MatchString(l):
			if play {
				fail = s.fail
			}
			own, cargo, play = true, false, false
		case reSumPytest.MatchString(l), reSumTests.MatchString(l), reSumOther.MatchString(l):
			own, cargo, play = true, false, false
			s.ownFail = s.ownFail || reSumErrors.MatchString(l)
		case done || of == nil && !reLoosePair.MatchString(l) && !reLooseLine.MatchString(l) && !reLooseRan.MatchString(l):
			continue
		case own: // the runner's numbers stand; what a script prints after it can only add a failure
			s.fail, s.after = max(s.fail, fail), true
			continue
		default:
			s.after = s.after || ended
			if !strings.Contains(l, " passed") { // "2 failed" and "10 passed" on lines of their own
				pass = s.pass
			}
			if !strings.Contains(l, " failed") {
				fail = s.fail
			}
			// Failures beside passes are those of tests, so they stay: "10 passed, 2 failed", then the next package's "12 passed, 0 failed". Others may
			// be a log's. A line of passes and failures takes them back, and "0 failed" takes back "1 failed"; "5 files, 0 failed" is about something else.
			only := reLooseFailed.MatchString(l)
			stays := fail < s.fail && (beside || !reLoosePair.MatchString(l) && !(only && bare))
			if strings.Contains(l, " failed") && fail > 0 {
				bare = only && (bare || s.fail == 0)
			}
			if stays {
				fail = s.fail
			}
			beside = fail > 0 && (beside || pass > 0)
			s.counted, s.pass, s.fail = true, pass, fail
			continue
		}
		ended, done = true, done || alone && passed
		s.counted, s.looseErr, s.pass, s.fail = true, false, pass, fail
		s.ownFail = s.ownFail || fail > 0
	}
	return s
}

// countsIn are the numbers a summary line gives, 0 for one it does not give.
func countsIn(l string) (pass, fail int) {
	for _, m := range rePyCounts.FindAllStringSubmatch(l, -1) {
		if m[1] != "" {
			pass, _ = strconv.Atoi(m[1])
		} else {
			fail, _ = strconv.Atoi(m[2])
		}
	}
	return pass, fail
}
