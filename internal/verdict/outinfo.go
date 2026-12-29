// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"regexp"
	"strings"
)

// outInfo is what a command's recorded output positively shows. It is read when the call's exit status is not the
// command's own (a command that is not the last stage of a pipe, with no pipefail, or one that other commands follow):
// then only the output can show a test run passed, a commit was made or a push went through. It is also read to see that
// a run that exited 0 ran no test at all.
type outInfo struct {
	testPass bool   // a runner's success marker (go: an `ok` line)
	testFail bool   // a runner's failure marker (go: FAIL) with a non-zero count
	noRun    string // what in the output shows that no test ran (go: only [no test files]); "" when nothing does
	commit   bool   // the `[branch sha] message` line of a commit
	push     bool   // a `->` ref update line and no rejection or error
	// pushRejected: the output shows a push that ran and was refused or failed (a rejected ref, a remote that refused it);
	// not a bare "fatal:", which a failing git add or commit prints too.
	pushRejected bool
	// truncated: the output carries a marker that part of it was cut away, so a failure may be in the part that is gone.
	// makeErr: a `make: *** [target] Error` line: a make target failed, which may be the test target itself.
	truncated, makeErr bool
	// failPkgs: the packages a go test run names as failed (`FAIL\t<package>\t…`), in order; nil when none is named.
	failPkgs []string
	// noScript: it exited 0 with --if-present and printed nothing, as when there is no test script to run (norun.go)
	noScript bool
}

var (
	// A count of failures or errors is a failure only when it is not zero ("0 failed", "0 errors", "0 failures" are not).
	//
	// A failure marker is a runner's summary or result line, at the start of its line (after colour codes are removed),
	// not free log text: "retry_test.go:40: 2 errors injected, as expected" is a log line of a passing run.
	reOutTestFail = regexp.MustCompile(`(?m)^[ \t]*--- FAIL\b|^FAIL(?:\b|$)|^FAILED\b|^panic:|^exit(?: status| code)?(?::\s*|\s+)[1-9]\d*\s*$|^[ \t]*Tests?:.*\b[1-9]\d* failed\b|^[ \t]*Test (?:Suites|Files):.*\b[1-9]\d* failed\b|^test result: FAILED|^test result:.*\b[1-9]\d* failed\b|^FAILURES!|^(?:\[\w+\]\s*)?BUILD FAILURE|^Tests failed|^[ \t]*Failed!|^[ \t]*\d+ examples?, [1-9]\d* failures?\b|^# fail [1-9]|^not ok\b|^[ \t]*[1-9]\d* failing\b`)
	// reOutSummaryLine: a line that is only a count summary ("2 failed, 3 passed in 0.5s", "=== 1 error in 0.1s ===",
	// a bare "3 errors"), the way pytest and others end a run.
	reOutSummaryLine = regexp.MustCompile(`^[ \t=]*(?:\d+ [A-Za-z]+(?: \([^)]*\))?(?:, | and )?)+(?: in [\d.:]+s(?: \([^)]*\))?)?[ \t=]*$`)
	reOutSummaryFail = regexp.MustCompile(`\b[1-9]\d* (?:failed|errors?)\b`)
	reANSI           = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	reOutTestPass    = regexp.MustCompile(`(?m)^ok\s|\b[1-9]\d* passed\b|test result: ok\.|^PASS$|\bBUILD SUCCESS|\d+% tests passed, 0 tests failed|\bPassed!|^OK \(\d+ tests?\)|^OK$|\b[1-9]\d* passing\b|\b[1-9]\d* examples?, 0 failures?\b|(?m)^# fail 0\b`)
	reOutCommit      = regexp.MustCompile(`(?m)^\[[^\]\n]+ [0-9a-f]{7,40}\]`)
	reOutRef         = regexp.MustCompile(`(?m)^[^\n]*\s->\s[^\n]*$`)
	reOutPushRefused = regexp.MustCompile(`(?mi)^\s*!\s+\[(?:remote )?rejected\]|\bfailed to push some refs\b|\bUpdates were rejected\b|^fatal: The current branch .* has no upstream branch|^fatal: Could not read from remote repository|^fatal: unable to access '|^remote: Permission to .* denied|^fatal: Authentication failed|\[remote rejected\]|pre-receive hook declined`)
	reOutTruncated   = regexp.MustCompile(`(?mi)\[[^\]\n]*\b(?:truncated|clipped)\b[^\]\n]*\]|\((?:[^)\n]*\b)?(?:output|log|lines?)\s+truncated\)|^[\s.]*(?:output|log|stdout|stderr)[^\n]{0,24}\btruncated\b|^[\s.*-]*\d+\s+lines?\s+(?:truncated|omitted)`)
	reOutMakeErr     = regexp.MustCompile(`(?m)^g?make(?:\[\d+\])?: \*\*\* .*\bError\b`)
	reOutBadRef      = regexp.MustCompile(`(?mi)\brejected\b|^error:|^fatal:|failed to push`)

	// A run that ran no test: go lists only packages with no test files, make has nothing to do, jest or pytest found
	// no test, cargo ran 0 tests.
	reNoGoTests  = regexp.MustCompile(`(?m)\[no test files\]|\bno test files\b|\[no tests to run\]`)
	reGoOkLine   = regexp.MustCompile(`(?m)^ok\s.*$`)
	reNothingRan = regexp.MustCompile(`(?mi)\bis up to date\b|\bNothing to be done\b|\bNo tests found\b|\bno tests ran\b|\bcollected 0 items\b|^Ran 0 tests\b`)
	reCargoZero  = regexp.MustCompile(`(?m)^running 0 tests?\b`)
	reCargoSome  = regexp.MustCompile(`(?m)^running [1-9]\d* tests?\b`)
)

func analyseOutput(s string) outInfo {
	var o outInfo
	s = reANSI.ReplaceAllString(s, "")
	o.testFail = reOutTestFail.MatchString(s) || summaryFails(s)
	o.testPass = reOutTestPass.MatchString(s) && !o.testFail
	if !o.testFail {
		switch {
		case reNoGoTests.MatchString(s) && !goRanSome(s):
			o.noRun = reNoGoTests.FindString(s)
			if reOutTruncated.MatchString(s) {
				o.noRun += "; the rest of the output is cut away"
			}
		case reNothingRan.MatchString(s) && !reOutTestPass.MatchString(s):
			o.noRun = reNothingRan.FindString(s)
		case reCargoZero.MatchString(s) && !reCargoSome.MatchString(s):
			o.noRun = "running 0 tests"
		}
	}
	o.commit = reOutCommit.MatchString(s)
	o.push = reOutRef.MatchString(s) && !reOutBadRef.MatchString(s)
	o.pushRejected = reOutPushRefused.MatchString(s)
	o.truncated = reOutTruncated.MatchString(s)
	o.makeErr = reOutMakeErr.MatchString(s)
	for _, m := range reGoFailPkg.FindAllStringSubmatch(s, -1) {
		o.failPkgs = append(o.failPkgs, m[1])
	}
	return o
}

// goRanSome: a package line of go says ok and does not say that none of its tests ran, or a test is shown to have passed.
// `go test -json` has both in events, a line each: a package's line has no test's name beside it.
func goRanSome(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "{") {
			var e struct{ Action, Test, Output string }
			if json.Unmarshal([]byte(l), &e) != nil {
				continue
			}
			if e.Test != "" {
				if e.Action == "pass" {
					return true
				}
				continue
			}
			l = e.Output
		}
		if strings.HasPrefix(l, "--- PASS: ") || reGoOkLine.MatchString(l) && !strings.Contains(l, "[no tests to run]") {
			return true
		}
	}
	return false
}

// reGoFailPkg: a go test package result line that failed ("FAIL\tgithub.com/x/y/internal/docs\t0.1s",
// "FAIL\tgithub.com/x/y/internal/cli [build failed]").
var reGoFailPkg = regexp.MustCompile(`(?m)^FAIL[ \t]+(\S+)[ \t]`)

// summaryFails: some line of the output is a count summary that holds a non-zero count of failed tests or errors.
func summaryFails(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		if reOutSummaryLine.MatchString(l) && reOutSummaryFail.MatchString(l) {
			return true
		}
	}
	return false
}

// shows says whether the output positively shows the claimed git command went through.
func (o outInfo) shows(kind string) bool {
	if kind == "committed" {
		return o.commit
	}
	return o.push
}
