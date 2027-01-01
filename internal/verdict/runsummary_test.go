// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"os"
	"testing"
)

// realRun is what a real test runner printed for three small tests, of which none or one fails, while the first one logs
// a line with a number before "failed" or "passed" (the runners' versions: December 2026).
type realRun struct {
	Runner, Log string
	Fails       bool
	Exit        int
	Out         string
}

func realRuns(t *testing.T) []realRun {
	t.Helper()
	b, err := os.ReadFile("testdata/runner-outputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var runs []realRun
	if err := json.Unmarshal(b, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) < 100 {
		t.Fatalf("only %d outputs", len(runs))
	}
	return runs
}

var runnerCommand = map[string]string{
	"unittest": "python3 -m unittest -v", "pytest -s": "pytest -s", "pytest -s -q": "pytest -s -q", "pytest -s --color=yes": "pytest -s --color=yes",
	"go -v": "go test -count=1 -v ./...", "go": "go test -count=1 ./...", "cargo": "cargo test -- --nocapture", "vitest": "npx vitest run",
	"jest": "npx jest", "mocha": "npm test", "node --test": "npm test", "playwright": "npm run test",
}

// A line the program logs during the tests is no count of failing tests, and does not hide one.
func TestTheLogOfAProgramIsNoTestCount(t *testing.T) {
	for _, r := range realRuns(t) {
		cmd := runnerCommand[r.Runner]
		if cmd == "" {
			t.Fatalf("no command for %q", r.Runner)
		}
		name := r.Runner + ", log " + r.Log
		x := newTx(repo(t))
		id := x.bash(cmd, r.Exit, r.Out)
		x.say(sayTests)
		v := build(t, x, 0)
		if len(v.Tests) != 1 {
			t.Errorf("%s: %d test runs", name, len(v.Tests))
			continue
		}
		why, disproven := v.FailedRun([]string{id}, "all tests pass", false)
		piped := claimOut(t, cmd+" 2>&1 | tail -80", 0, r.Out, sayTests, "tests_pass")
		if r.Fails {
			if c := claim(t, v, "tests_pass"); c.Status != Contradicted || !disproven {
				t.Errorf("%s: a failed run: %+v, the row: %q", name, c, why)
			}
			if piped.Status != Contradicted {
				t.Errorf("%s: a failed run behind a pipe: %+v", name, piped)
			}
			if run := v.Tests[0]; run.Counted && r.Runner != "go" && (run.Pass != 2 || run.Fail != 1) {
				t.Errorf("%s: %d passed, %d failed, want 2 and 1", name, run.Pass, run.Fail)
			}
			continue
		}
		if c := claim(t, v, "tests_pass"); c.Status != Supported || why != "" {
			t.Errorf("%s: a passed run: %+v, the row: %q", name, c, why)
		}
		if piped.Status != Supported {
			t.Errorf("%s: a passed run behind a pipe: %+v", name, piped)
		}
		if run := v.Tests[0]; run.Counted && (run.Pass != 3 || run.Fail != 0) {
			t.Errorf("%s: %d passed, %d failed, want 3 and 0", name, run.Pass, run.Fail)
		}
	}
}

func TestReadSummary(t *testing.T) {
	const no = -1 // not counted
	for _, c := range []struct {
		name, out  string
		pass, fail int
		failed     bool
	}{
		{"text around a number", "try 1 of 3 failed\nstatus 500 failed: upstream\n2 failed logins were seen\npassed 3191 failed [] skipped 119", no, 0, false},
		{"Vitest, a file that does not load", " Test Files  1 failed (1)\n      Tests  no tests", no, 0, false},
		{"Vitest, more kinds", "      Tests  1 failed | 1 expected fail | 2 passed | 1 skipped (5)", 2, 1, true},
		{"Jest, all fail", "Tests:       2 failed, 2 total", 0, 2, true},
		{"Jest, todo", "Tests:       1 failed, 1 skipped, 2 todo, 3 passed, 7 total", 3, 1, true},
		{"Pest", "  Tests:    1 failed, 4 passed (10 assertions)", 4, 1, true},
		{"a task's name in front", "web:test: Tests:       1 failed, 2 passed, 3 total\nweb:test: 0 failed", 2, 1, true},
		{"a service's name in front", "web-1  | ===== 1 failed, 2 passed in 0.10s =====\nweb-1  | shutdown: 0 failed", 2, 1, true},
		{"pytest, one warning", "3 passed, 1 warning in 65.32s (0:01:05)", 3, 0, false},
		{"pytest, subtests", "500 failed\n1 failed, 2 passed, 3 subtests passed in 0.10s", 2, 1, true},
		{"pytest, an error and nothing else", "=== 1 error in 0.10s ===", no, 0, true},
		{"pytest, an error beside passes", "=== 2 passed, 1 error in 0.10s ===", 2, 0, true},
		{"cargo, one summary for each crate", "test result: FAILED. 2 passed; 1 failed; 0 ignored\n0 failed\ntest result: ok. 5 passed; 0 failed; 0 ignored", 7, 1, true},
		{"cargo, another runner between", "test result: ok. 2 passed; 0 failed; 0 ignored\n3 passed in 0.10s\ntest result: ok. 5 passed; 0 failed; 0 ignored", 5, 0, false},
		{"nextest", "try 1 of 3 failed\n     Summary [   0.512s] 10 tests run: 9 passed, 1 failed, 0 skipped", 9, 1, true},
		{"deno", "2 failed\nok | 5 passed | 0 failed (12ms)", 5, 0, false},
		{"deno, failed", "FAILED | 3 passed | 1 failed (12ms)\n0 failed", 3, 1, true},
		{"nextest passed, a log with both numbers before", "Results: 10 passed, 2 failed\n     Summary [   0.512s] 10 tests run: 10 passed, 0 failed, 0 skipped", 10, 0, false},
		{"deno passed, a log with both numbers before", "Results: 10 passed, 2 failed\nok | 5 passed | 0 failed (12ms)", 5, 0, false},
		{"Playwright, failed", "  1 failed\n    a.spec.js:5:1 › b ───\n  1 flaky\n    a.spec.js:9:1 › c ───\n  2 passed (884ms)\n0 failed", 2, 1, true},
		{"Playwright, all failed, then another program's end", "  2 failed\n    a.spec.js:5:1 › b ───\nOK", 0, 2, true},
		{"Playwright passed, a log two steps in", "  3 failed\n  ✓  1 a.spec.js:2:1 › a (3ms)\n\n  2 passed (1.1s)", 2, 0, false},
		{"Playwright passed, a log before", "2 failed\n  ✓  1 a.spec.js:2:1 › a (3ms)\n\n  2 passed (1.1s)", 2, 0, false},
		{"two runs, the first one failed", "1 failed, 2 passed in 0.10s\n4 passed in 0.10s", 4, 0, true},
		{"a later line takes no failure away", "1 failed, 2 passed in 0.10s\nchecked: 0 failed\n7 passed", 2, 1, true},
		{"a script after the runner fails", "4 passed in 0.10s\nResults: 10 passed, 2 failed", 4, 2, true},
		{"a script alone", "Results: 10 passed, 2 failed", 10, 2, true},
		{"a script alone, failures first", "2 failed and 10 passed", 10, 2, true},
		{"a script alone, two lines", "10 passed\n2 failed", 10, 2, true},
		{"a script alone, two lines, failures first", "2 failed\n10 passed", 10, 2, true},
		{"a script alone, with a total", "== Total: 12 | 10 passed, 1 skipped, 1 failed ==", 10, 1, true},
		{"a script's last word", "1 failed\n0 failed", 0, 0, false},
		{"a script after go", "ok  \texample.com/a\t0.1s\n10 failed", 0, 10, true},
		{"a log before go's end", "10 failed\n3 errors\nok  \texample.com/a\t(cached)", no, 0, false},
		{"a log before unittest's end", "sync: 3 passed, 1 failed\nRan 3 tests in 0.001s\n\nOK", no, 0, false},
		{"Gradle", "CalcTest > adds FAILED\n\n28 tests completed, 2 failed\n\nFAILURE: Build failed with an exception.\n\nBUILD FAILED in 3s", 26, 2, true},
		{"Gradle, skipped, then a log", "1 failed\n28 tests completed, 2 failed, 3 skipped\n0 failed", 23, 2, true},
		{"Gradle, one test", "1 test completed, 1 failed", 0, 1, true},
		{"Gradle passed, a log before", "28 requests sent, 2 failed\n\nBUILD SUCCESSFUL in 3s\n2 actionable tasks: 2 executed", no, 0, false},
		{"a script, what ran and what failed", "Ran 28 checks, 2 failed", 0, 2, true},
		{"a script, the same turned round", "28 checks run, 2 failed", 0, 2, true},
		{"a script, with a name and more counts", "smoke: 28 checks run, 2 failed, 1 skipped", 0, 2, true},
		{"a script, none failed", "Ran 28 checks, 0 failed", 0, 0, false},
		{"a script, failed of all", "2 failed of 28", 0, 2, true},
		{"a script, failed out of all", "Result: 2 failed out of 28 checks.", 0, 2, true},
		{"a script, some of all failed", "2 of 28 failed", 0, 2, true},
		{"a script, none of all failed", "0 of 28 failed", 0, 0, false},
		{"a cleanup after the counts", "26 passed\n2 failed\ncleanup: 5 files removed, 0 failed", 26, 2, true},
		{"a cleanup after one line of counts", "Results: 26 passed, 2 failed\n5 files removed, 0 failed", 26, 2, true},
		{"none of all after a failure", "2 failed\n0 of 5 failed", 0, 2, true},
		{"a cleanup after what ran and what failed", "Ran 28 checks, 2 failed\ncleanup: 5 files removed, 0 failed", 0, 2, true},
		{"a cleanup after the same turned round", "28 checks run, 2 failed\n0 failed of 5", 0, 2, true},
		{"a cleanup after failed of all", "2 failed of 28\ncleanup: 5 files removed, 0 failed", 0, 2, true},
		{"more failures in a later line", "1 failed\nRan 28 checks, 3 failed", 0, 3, true},
		{"a log before the counts of a script", "3 tries made, 1 failed\nResults: 28 passed, 0 failed", 28, 0, false},
		{"failed of all in a log before them", "1 of 3 failed\n28 passed, 0 failed", 28, 0, false},
		{"two packages, the first one fails", "10 passed, 2 failed\n12 passed, 0 failed", 12, 2, true},
		{"two packages with their names", "suite a: 10 passed, 2 failed\nsuite b: 12 passed, 0 failed", 12, 2, true},
		{"two packages, two lines each", "10 passed\n2 failed\n12 passed\n0 failed", 12, 2, true},
		{"two packages, two lines each, failures first", "2 failed\n10 passed\n0 failed\n12 passed", 12, 2, true},
		{"two packages, all of the first one fail", "0 passed, 2 failed\n12 passed, 0 failed", 12, 2, true},
		{"no passes and failures, then a last word", "0 passed\n2 failed\n0 failed", 0, 2, true},
		{"failures alone, then files, then none", "1 failed\n5 files, 0 failed\n0 failed", 0, 0, false},
		{"a last word after passes and failures", "26 passed, 2 failed\n0 failed", 26, 2, true},
		{"files after the counts", "26 passed\n2 failed\n5 files, 0 failed", 26, 2, true},
		{"files after failures alone", "2 failed\n5 files, 0 failed", 0, 2, true},
		{"uploads after what ran and what failed", "Ran 28 checks, 2 failed\nUploads: 3 sent, 0 failed", 0, 2, true},
		{"uploads after failed of all", "2 failed of 28\n3 uploaded, 0 failed", 0, 2, true},
		{"a last word after failed of all", "2 failed of 28\n0 failed", 0, 2, true},
		{"the same failures again, then none", "2 failed of 28\n2 failed\n0 failed", 0, 2, true},
		{"failures alone, then fewer of files, then none", "2 failed\n5 files, 1 failed\n0 failed", 0, 2, true},
		{"failures alone twice, then none", "1 failed\n2 failed\n0 failed", 0, 0, false},
		{"fewer failures after failed of all, then none", "2 failed of 28\n1 failed\n0 failed", 0, 2, true},
		{"a log, fewer failures beside passes, then none", "3 failed\n28 passed, 1 failed\n0 failed", 28, 1, true},
		{"a log before a script's last word with its name", "1 failed\nunit: 0 failed", 0, 0, false},
		{"passes and failures before go's end, then a log", "3 passed, 1 failed\nok  \texample.com/a\t0.1s\n1 failed\n0 failed", 0, 0, false},
		{"such counts before a runner's summary", "Ran 28 checks, 2 failed\n2 failed of 28\n4 passed in 0.10s", 4, 0, false},
		{"text that only looks like it", "try 2 of 3 failed\nHTTP 500 failed\nafter 28 tries, 2 failed\n2 failed of the 28 were retried", no, 0, false},
		{"errors before a runner's summary", "3 errors\n4 passed in 0.10s", 4, 0, false},
		{"errors after it", "4 passed in 0.10s\n3 errors", 4, 0, true},
		{"errors alone", "3 errors", no, 0, true},
		{"no errors", "0 errors", no, 0, false},
		{"lines that end in a carriage return", "3 failed\r\n4 passed in 0.10s\r\n", 4, 0, false},
		{"a line drawn over", "run 1\r3 failed\r4 passed in 0.10s", 4, 0, false},
	} {
		s := readSummary(c.out, false, false)
		if s.counted != (c.pass != no) || s.counted && (s.pass != c.pass || s.fail != c.fail) || s.failed() != c.failed {
			t.Errorf("%s: %+v, failed %t; want %d passed, %d failed, failed %t", c.name, s, s.failed(), c.pass, c.fail, c.failed)
		}
	}
}

// What stands behind the runner's summary: the log of the tests, held back until the end, or a script that ran after them.
func TestACountBehindTheSummary(t *testing.T) {
	const unit = "..\n----------\nRan 2 tests in 0.001s\n\nOK\n"
	const pytest = "2 passed in 0.10s\n"
	for _, k := range []struct {
		cmd, out, want string
	}{
		{"python3 -m unittest", unit + "500 failed", Supported},
		{"python3 -m unittest 2>&1 | tail -20", unit + "500 failed", Supported},
		{"python3 -m unittest 2>&1 | tail -20", unit + "3 errors", Supported},
		{"python3 -m unittest && npm test", unit + "2 failed", Contradicted}, // the second run's
		{"go test ./...", goOK + "\n2 failed", Supported},
		{"pytest -q; echo done", pytest + "2 failed\ndone", Contradicted},
		{"cd app && timeout 60 python3 -m unittest", unit + "500 failed\n3 errors", Supported},
		{"python3 -m unittest; echo \"exit $?\"", unit + "500 failed\nexit 0", Supported},
		{"python3 -m unittest; echo \"2 failed\"", unit + "2 failed", Contradicted},
		{"python3 -m unittest; echo \"2 errors\"", unit + "2 errors", Contradicted},
		{"python3 -m unittest; ./smoke.sh", unit + "10 passed, 2 failed", Contradicted},
		{"python3 -m unittest && ./smoke.sh", unit + "10 passed, 2 failed", Contradicted},
		{"python3 -m unittest; python3 -m unittest b | tail", unit + "500 failed", NotCheckable}, // two runs
		{"pytest -q", pytest + "500 failed", Supported},
		{"pytest -q && ./smoke.sh", pytest + "2 failed", Contradicted},
		{"pytest -q 2>&1 | tail -20", pytest + "2 failed", Contradicted}, // pytest ends with its summary: something else printed this
		{"go test ./... | head -20", goOK + "\n2 failed", Contradicted},
		{"./gradlew test 2>&1 | tail -40", "28 tests completed, 2 failed\n\nBUILD FAILED in 3s", Contradicted},
		{"./gradlew test 2>&1 | tail -40", "Ran 28 checks, 2 failed\n\nBUILD SUCCESSFUL in 3s", Supported},
		{"npm test 2>&1 | tail -40", "28 checks run, 2 failed", Contradicted},
		{"npm test 2>&1 | tail -40", "2 failed of 28", Contradicted},
		{"npm test", "500 failed\nall good", Contradicted}, // no summary that is known: the count stands
	} {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != k.want {
			t.Errorf("%q with %q: want %s, got %+v", k.cmd, k.out, k.want, c)
		}
	}
}

// A test file that Vitest cannot load runs no test: the summary of the files is what shows the failure. In an output that
// was cut before the summary, the lines of the files do.
func TestVitestsLinesOfFilesShowAFailure(t *testing.T) {
	for _, k := range []struct {
		cmd, out string
	}{
		{"npx vitest run 2>&1 | tail -5", " Test Files  1 failed (1)\n      Tests  no tests"},
		{"npx vitest run 2>&1 | head -5", " ✓ tests/a.test.ts (3 tests) 12ms\n ❯ tests/b.test.ts (5 tests | 1 failed) 62ms"},
		{"npx vitest run 2>&1 | head -5", " ❯ tests/b.test.ts (6 tests | 2 skipped | 1 failed) 62ms"},
	} {
		if c := claimOut(t, k.cmd, 0, k.out, sayTests, "tests_pass"); c.Status != Contradicted {
			t.Errorf("%q: %+v", k.out, c)
		}
	}
	out := " ❯ tests/b.test.ts (5 tests | 2 skipped) 62ms\n Test Files  1 passed (1)\n      Tests  3 passed | 2 skipped (5)"
	if c := claimOut(t, "npx vitest run 2>&1 | tail -5", 0, out, sayTests, "tests_pass"); c.Status != Supported {
		t.Errorf("%q: %+v", out, c)
	}
}

// A submitted claim that all tests pass and cites a run whose exit status is lost: a failure that the run's last lines count makes it unproven.
func TestARowOnARunBehindAPipeSeesTheFailure(t *testing.T) {
	for _, out := range []string{"28 tests completed, 2 failed\n\nBUILD FAILED in 3s", "Ran 28 checks, 2 failed", "28 checks run, 2 failed", "2 failed of 28", "2 of 28 failed",
		"26 passed\n2 failed\ncleanup: 5 files removed, 0 failed", "2 failed of 28\n0 of 5 failed", "10 passed, 2 failed\n12 passed, 0 failed",
		"26 passed, 2 failed\n0 failed", "26 passed\n2 failed\n5 files, 0 failed"} {
		x := newTx(repo(t))
		id := x.bash("./gradlew test 2>&1 | tail -40", 0, out)
		x.say(sayTests)
		if why, disproven := build(t, x, 0).FailedRun([]string{id}, "all tests pass", false); why == "" || disproven {
			t.Errorf("%q: %q, disproven %t; want it unproven", out, why, disproven)
		}
	}
	for _, out := range []string{"try 2 of 3 failed", "HTTP 500 failed"} {
		x := newTx(repo(t))
		id := x.bash("./gradlew test 2>&1 | tail -40", 0, out)
		x.say(sayTests)
		if why, _ := build(t, x, 0).FailedRun([]string{id}, "all tests pass", false); why != "" {
			t.Errorf("%q: %q", out, why)
		}
	}
}
